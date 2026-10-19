package charger

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
)

func TestVersionFromLocation(t *testing.T) {
	for loc, want := range map[string]string{
		"https://cpms/fw/ac22-2.2.0.bin":          "2.2.0",
		"ftp://fw.example.com/DC50_3.1.2-rc1.img": "3.1.2-rc1",
		"https://cpms/fw/latest.bin?token=x":      "1.0.0+update",
	} {
		if got := versionFromLocation(loc, "1.0.0"); got != want {
			t.Errorf("%s: %s, want %s", loc, got, want)
		}
	}
}

func firmwareCharger(t *testing.T, protocol string, opts mockcpms.Options) (*Charger, string) {
	t.Helper()
	opts.PingInterval = time.Second
	srv := newMock(t, opts)
	c := runCharger(t, srv, protocol)
	c.p.FirmwareInstallTime = 200 * time.Millisecond
	c.p.FirmwareDownloadTime = 100 * time.Millisecond
	return c, srv.URL
}

func postCommand(t *testing.T, base, cmd, body string) {
	t.Helper()
	resp, err := http.Post(base+"/api/chargers/CP1/"+cmd, "application/json", strings.NewReader(body))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%s: %v %v", cmd, err, resp)
	}
	resp.Body.Close()
}

func TestFirmwareUpdate(t *testing.T) {
	for _, protocol := range []string{ProtocolOCPP16, ProtocolOCPP201} {
		t.Run(protocol, func(t *testing.T) {
			c, base := firmwareCharger(t, protocol, mockcpms.Options{})
			start := time.Now()
			postCommand(t, base, "firmware", `{"version":"4.5.6"}`)
			waitFor(t, "firmware_updated", 15*time.Second, func() bool { return c.HasEvent("firmware_updated", start) })
			for _, ev := range []string{"command:update_firmware", "firmware:Downloading", "firmware_downloaded", "firmware:Downloaded",
				"firmware:Installing", "reboot", "reconnected", "firmware:Installed"} {
				if !c.HasEvent(ev, start) {
					t.Errorf("missing event %s", ev)
				}
			}
			if c.Firmware() != "4.5.6" {
				t.Fatalf("firmware %s after update", c.Firmware())
			}
			waitFor(t, "CPMS sees the new version", 3*time.Second, func() bool {
				ci := chargerInfo(t, base, "CP1")
				return ci.Firmware == "4.5.6" && ci.FirmwareStatus == "Installed"
			})
		})
	}
}

func TestFirmwareDownloadRetriesAndFails(t *testing.T) {
	c, base := firmwareCharger(t, ProtocolOCPP201, mockcpms.Options{FirmwareErrorRate: 1})
	start := time.Now()
	old := c.Firmware()
	postCommand(t, base, "firmware", `{"version":"4.5.6"}`)
	// The mock asks for 3 retries 5 s apart: 4 failed downloads.
	waitFor(t, "firmware_failed", 30*time.Second, func() bool { return c.HasEvent("firmware_failed", start) })
	n := 0
	for _, e := range c.Events(start) {
		if e.Type == "firmware:DownloadFailed" {
			n++
		}
	}
	if n != 4 || c.Firmware() != old || c.HasEvent("reboot", start) {
		t.Fatalf("download failures %d, firmware %s", n, c.Firmware())
	}
}

func TestFirmwareInstallWaitsForSession(t *testing.T) {
	c, base := firmwareCharger(t, ProtocolOCPP16, mockcpms.Options{})
	start := time.Now()
	if err := c.StartSession(SessionOptions{Duration: 2 * time.Second}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "charging", 3*time.Second, c.Charging)
	postCommand(t, base, "firmware", `{"version":"4.5.6"}`)
	waitFor(t, "firmware_updated", 20*time.Second, func() bool { return c.HasEvent("firmware_updated", start) })
	var stopped, installing time.Time
	for _, e := range c.Events(start) {
		switch e.Type {
		case "tx_stopped":
			stopped = e.At
		case "firmware:Installing":
			installing = e.At
		}
	}
	if !c.HasEvent("firmware_install_waiting", start) || stopped.IsZero() || installing.Before(stopped) {
		t.Fatalf("install did not wait for the session: stopped %v, installing %v", stopped, installing)
	}
}

func TestFirmwareFaults(t *testing.T) {
	c, base := firmwareCharger(t, ProtocolOCPP201, mockcpms.Options{})
	old := c.Firmware()

	start := time.Now()
	c.InjectFirmwareFault("install_failed")
	postCommand(t, base, "firmware", `{"version":"4.5.6"}`)
	waitFor(t, "InstallationFailed", 10*time.Second, func() bool { return c.HasEvent("firmware:InstallationFailed", start) })
	if c.Firmware() != old || c.HasEvent("reboot", start) {
		t.Fatal("failed installation changed the firmware or rebooted")
	}

	start = time.Now()
	c.InjectFirmwareFault("bricked")
	postCommand(t, base, "firmware", `{"version":"4.5.6"}`)
	waitFor(t, "bricked", 10*time.Second, func() bool { return c.HasEvent("firmware_bricked", start) })
	time.Sleep(time.Second)
	if c.Online() {
		t.Fatal("bricked charger came back")
	}
	c.ClearFirmwareFault()
	waitFor(t, "recovery", 10*time.Second, func() bool { return c.Online() && c.HasEvent("firmware_failed", start) })
	if c.Firmware() != old {
		t.Fatalf("bricked charger recovered with %s, want %s", c.Firmware(), old)
	}
}
