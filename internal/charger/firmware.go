package charger

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

// Firmware statuses (OCPP 2.0.1 FirmwareStatusEnumType; the OCPP 1.6
// adapter sends only the statuses 1.6 knows).
const (
	FwIdle               = "Idle"
	FwDownloadScheduled  = "DownloadScheduled"
	FwDownloading        = "Downloading"
	FwDownloaded         = "Downloaded"
	FwDownloadFailed     = "DownloadFailed"
	FwInvalidSignature   = "InvalidSignature"
	FwInstallScheduled   = "InstallScheduled"
	FwInstalling         = "Installing"
	FwInstallRebooting   = "InstallRebooting"
	FwInstalled          = "Installed"
	FwInstallationFailed = "InstallationFailed"
)

// Firmware faults injectable with the firmware_fault scenario action.
var firmwareFaults = map[string]string{
	"download_failed":   "every download attempt fails",
	"invalid_signature": "the downloaded firmware fails signature verification",
	"install_failed":    "installation fails, the old firmware stays",
	"bricked":           "the charger does not come back after the reboot until the fault is cleared",
}

// FirmwareFaultKinds lists injectable firmware faults.
func FirmwareFaultKinds() []string {
	out := make([]string, 0, len(firmwareFaults))
	for k := range firmwareFaults {
		out = append(out, k)
	}
	return out
}

// FirmwareRequest is an UpdateFirmware request of either OCPP version.
type FirmwareRequest struct {
	Location      string
	RetrieveAt    time.Time
	InstallAt     time.Time // OCPP 2.0.1 installDateTime; zero = after download
	Retries       int
	RetryInterval time.Duration
	RequestID     int // OCPP 2.0.1
}

type firmwareJob struct {
	req       FirmwareRequest
	cancel    context.CancelFunc
	status    string
	version   string
	installed bool // rebooted into the new firmware; Installed is reported after boot
	done      bool
}

// FirmwareBusy reports whether a firmware update is still in progress
// (including the reboot into the new firmware).
func (c *Charger) FirmwareBusy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fw != nil && !c.fw.done
}

func (c *Charger) finishFirmwareJob(job *firmwareJob) {
	c.mu.Lock()
	job.done = true
	c.mu.Unlock()
}

// Firmware returns the installed firmware version.
func (c *Charger) Firmware() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.firmware
}

// FirmwareStatus returns the status of the last firmware update (Idle when
// there was none).
func (c *Charger) FirmwareStatus() (status string, requestID int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fw == nil {
		return FwIdle, 0
	}
	return c.fw.status, c.fw.req.RequestID
}

// InjectFirmwareFault makes the next firmware updates fail (see
// FirmwareFaultKinds) until ClearFirmwareFault.
func (c *Charger) InjectFirmwareFault(kind string) error {
	if _, ok := firmwareFaults[kind]; !ok {
		return fmt.Errorf("unknown firmware fault %q", kind)
	}
	c.mu.Lock()
	c.fwFault = kind
	c.mu.Unlock()
	c.event("firmware_fault:"+kind, firmwareFaults[kind])
	return nil
}

// ClearFirmwareFault removes an injected firmware fault; a bricked charger
// recovers (with its old firmware).
func (c *Charger) ClearFirmwareFault() {
	c.mu.Lock()
	had := c.fwFault
	c.fwFault = ""
	c.mu.Unlock()
	if had != "" {
		c.event("firmware_fault_cleared", had)
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}
}

func (c *Charger) bricked() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fwFault == "bricked" && c.fw != nil && c.fw.status == FwInstallRebooting
}

// firmwareVersionRe finds a version in a firmware file name.
var firmwareVersionRe = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?(?:[-+][0-9A-Za-z.]+)?`)

// versionFromLocation derives the new firmware version from the file name,
// e.g. https://cpms/fw/ac22-2.2.0.bin -> 2.2.0.
func versionFromLocation(location, current string) string {
	base := path.Base(strings.SplitN(location, "?", 2)[0])
	base = strings.TrimSuffix(base, path.Ext(base))
	if v := firmwareVersionRe.FindString(base); v != "" {
		return v
	}
	return current + "+update"
}

// updateFirmware starts a firmware update. It reports whether a running
// update was canceled for it.
func (c *Charger) updateFirmware(req FirmwareRequest) (canceled bool) {
	ctx, cancel := context.WithCancel(c.lifetime())
	c.mu.Lock()
	if c.fw != nil && c.fw.cancel != nil && !c.fw.installed && c.fw.status != FwInstalled &&
		c.fw.status != FwInstallationFailed && c.fw.status != FwDownloadFailed && c.fw.status != FwInvalidSignature {
		c.fw.cancel()
		canceled = true
	}
	job := &firmwareJob{req: req, cancel: cancel, status: FwIdle, version: versionFromLocation(req.Location, c.firmware)}
	c.fw = job
	c.mu.Unlock()
	go c.runFirmwareJob(ctx, job)
	return canceled
}

func (c *Charger) setFirmwareStatus(ctx context.Context, job *firmwareJob, status string) {
	c.mu.Lock()
	if c.fw != job {
		c.mu.Unlock()
		return
	}
	job.status = status
	c.mu.Unlock()
	c.event("firmware:"+status, job.req.Location)
	c.sendFirmwareStatus(ctx, status, job.req.RequestID)
}

func (c *Charger) sendFirmwareStatus(ctx context.Context, status string, requestID int) {
	if c.Online() {
		_ = c.adapter().firmwareStatus(ctx, c, status, requestID)
	}
}

func (c *Charger) firmwareFault() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fwFault
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (c *Charger) runFirmwareJob(ctx context.Context, job *firmwareJob) {
	req := job.req
	defer func() {
		c.mu.Lock()
		if job.status != FwInstallRebooting { // otherwise finished after the reboot
			job.done = true
		}
		c.mu.Unlock()
	}()
	if !sleepCtx(ctx, 100*time.Millisecond) { // the answer to UpdateFirmware goes first
		return
	}
	if wait := time.Until(req.RetrieveAt); wait > 0 {
		c.setFirmwareStatus(ctx, job, FwDownloadScheduled)
		if !sleepCtx(ctx, wait) {
			return
		}
	}
	interval := req.RetryInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	attempts := max(req.Retries, 0) + 1
	var err error
	for i := 0; i < attempts; i++ {
		if i > 0 && !sleepCtx(ctx, interval) {
			return
		}
		c.setFirmwareStatus(ctx, job, FwDownloading)
		if err = c.downloadFirmware(ctx, req.Location); err == nil {
			break
		}
		if ctx.Err() != nil {
			return
		}
		c.setFirmwareStatus(ctx, job, FwDownloadFailed)
	}
	if err != nil {
		c.event("firmware_failed", fmt.Sprintf("download failed after %d attempt(s): %v", attempts, err))
		return
	}
	c.setFirmwareStatus(ctx, job, FwDownloaded)
	if c.firmwareFault() == "invalid_signature" {
		c.setFirmwareStatus(ctx, job, FwInvalidSignature)
		c.event("firmware_failed", "invalid signature")
		return
	}

	if wait := time.Until(req.InstallAt); wait > 0 {
		c.setFirmwareStatus(ctx, job, FwInstallScheduled)
		if !sleepCtx(ctx, wait) {
			return
		}
	}
	// Never interrupt a charging session for an update: wait until every
	// connector is free.
	if c.Busy() {
		c.setFirmwareStatus(ctx, job, FwInstallScheduled)
		c.event("firmware_install_waiting", "waiting for running sessions to end")
		for c.Busy() {
			if !sleepCtx(ctx, 500*time.Millisecond) {
				return
			}
		}
	}
	c.setFirmwareStatus(ctx, job, FwInstalling)
	if !sleepCtx(ctx, c.p.FirmwareInstallTime) {
		return
	}
	if c.firmwareFault() == "install_failed" {
		c.setFirmwareStatus(ctx, job, FwInstallationFailed)
		c.event("firmware_failed", "installation failed, keeping "+c.Firmware())
		return
	}
	c.setFirmwareStatus(ctx, job, FwInstallRebooting)
	c.mu.Lock()
	old := c.firmware
	if c.fwFault != "bricked" {
		c.firmware = job.version
		job.installed = true
	}
	c.mu.Unlock()
	if c.firmwareFault() == "bricked" {
		c.event("firmware_bricked", fmt.Sprintf("%s -> %s: no boot after reboot", old, job.version))
	}
	c.reboot("hard", "FirmwareUpdate")
}

// downloadFirmware fetches http(s) locations through the charger's network
// link (so network faults affect it) and simulates any other scheme.
func (c *Charger) downloadFirmware(ctx context.Context, location string) error {
	if c.firmwareFault() == "download_failed" {
		sleepCtx(ctx, c.p.FirmwareDownloadTime)
		return fmt.Errorf("download failed (injected)")
	}
	if !strings.HasPrefix(location, "http://") && !strings.HasPrefix(location, "https://") {
		if !sleepCtx(ctx, c.p.FirmwareDownloadTime) {
			return ctx.Err()
		}
		return nil
	}
	dctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{DialContext: c.link.Dial, TLSClientConfig: c.opts.Security.TLS}}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, location, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil {
		return err
	}
	c.event("firmware_downloaded", fmt.Sprintf("%d bytes from %s", n, location))
	return nil
}

// reportFirmwareAfterBoot reports Installed once the charger is back online
// with the new firmware.
func (c *Charger) reportFirmwareAfterBoot(ctx context.Context) {
	c.mu.Lock()
	job := c.fw
	rebooted := job != nil && job.status == FwInstallRebooting
	installed := rebooted && job.installed
	c.mu.Unlock()
	if rebooted {
		defer c.finishFirmwareJob(job)
	}
	switch {
	case installed:
		c.setFirmwareStatus(ctx, job, FwInstalled)
		c.event("firmware_updated", "running "+job.version)
	case rebooted: // bricked and recovered
		c.setFirmwareStatus(ctx, job, FwInstallationFailed)
		c.event("firmware_failed", "did not boot the new firmware; recovered with "+c.Firmware())
	}
}
