package charger

import (
	"fmt"
	"sort"
	"time"
)

// Profile describes a charger model: hardware, firmware and the OCPP
// behaviour knobs that differ between vendors.
type Profile struct {
	Name     string `yaml:"name" json:"name"`
	Vendor   string `yaml:"vendor" json:"vendor"`
	Model    string `yaml:"model" json:"model"`
	Firmware string `yaml:"firmware" json:"firmware"`
	// Protocol overrides target.protocol for chargers of this model:
	// ocpp1.6, ocpp2.0.1 or auto (offer both, the CPMS decides).
	Protocol string `yaml:"protocol" json:"protocol,omitempty"`

	Connectors int     `yaml:"connectors" json:"connectors"`
	MaxPowerW  float64 `yaml:"max_power_w" json:"max_power_w"`
	Phases     int     `yaml:"phases" json:"phases"`
	Voltage    float64 `yaml:"voltage" json:"voltage"`
	// EVBatteryWh is the battery size of simulated vehicles.
	EVBatteryWh float64 `yaml:"ev_battery_wh" json:"ev_battery_wh"`

	MeterInterval time.Duration `yaml:"meter_interval" json:"meter_interval"`
	PingInterval  time.Duration `yaml:"ping_interval" json:"ping_interval"`
	CallTimeout   time.Duration `yaml:"call_timeout" json:"call_timeout"`
	ReconnectMin  time.Duration `yaml:"reconnect_min" json:"reconnect_min"`
	ReconnectMax  time.Duration `yaml:"reconnect_max" json:"reconnect_max"`
	BootDelay     time.Duration `yaml:"boot_delay" json:"boot_delay"`
	// FirmwareDownloadTime simulates downloads from non-HTTP locations;
	// FirmwareInstallTime is how long installing takes.
	FirmwareDownloadTime time.Duration `yaml:"firmware_download_time" json:"firmware_download_time"`
	FirmwareInstallTime  time.Duration `yaml:"firmware_install_time" json:"firmware_install_time"`

	// AuthorizeRemoteTx: send Authorize before a remotely started transaction.
	AuthorizeRemoteTx *bool `yaml:"authorize_remote_tx" json:"authorize_remote_tx,omitempty"`
	// LocalAuthorizeOffline: start sessions while offline and queue the
	// transaction messages until the CPMS is reachable again.
	LocalAuthorizeOffline *bool `yaml:"local_authorize_offline" json:"local_authorize_offline,omitempty"`
	OfflineQueueSize      int   `yaml:"offline_queue_size" json:"offline_queue_size"`
}

func boolPtr(b bool) *bool { return &b }

// Builtin returns the built-in generic profiles.
func Builtin() map[string]Profile {
	return map[string]Profile{
		"generic-ac-11": {
			Name: "generic-ac-11", Vendor: "Generic", Model: "AC11", Firmware: "1.4.2",
			Connectors: 1, MaxPowerW: 11000, Phases: 3, Voltage: 230, EVBatteryWh: 60000,
		},
		"generic-ac-22": {
			Name: "generic-ac-22", Vendor: "Generic", Model: "AC22-Duo", Firmware: "2.1.0",
			Connectors: 2, MaxPowerW: 22000, Phases: 3, Voltage: 230, EVBatteryWh: 60000,
		},
		"generic-dc-50": {
			Name: "generic-dc-50", Vendor: "Generic", Model: "DC50", Firmware: "3.1.1",
			Connectors: 1, MaxPowerW: 50000, Phases: 3, Voltage: 400, EVBatteryWh: 75000,
		},
		"generic-dc-150": {
			Name: "generic-dc-150", Vendor: "Generic", Model: "HPC150", Firmware: "3.2.0",
			Connectors: 2, MaxPowerW: 150000, Phases: 3, Voltage: 400, EVBatteryWh: 80000,
		},
	}
}

// BuiltinNames lists built-in profile names.
func BuiltinNames() []string {
	var names []string
	for k := range Builtin() {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// Merge overlays every non-zero field of o onto p.
func (p Profile) Merge(o Profile) Profile {
	if o.Name != "" {
		p.Name = o.Name
	}
	if o.Vendor != "" {
		p.Vendor = o.Vendor
	}
	if o.Model != "" {
		p.Model = o.Model
	}
	if o.Firmware != "" {
		p.Firmware = o.Firmware
	}
	if o.Protocol != "" {
		p.Protocol = o.Protocol
	}
	if o.Connectors > 0 {
		p.Connectors = o.Connectors
	}
	if o.MaxPowerW > 0 {
		p.MaxPowerW = o.MaxPowerW
	}
	if o.Phases > 0 {
		p.Phases = o.Phases
	}
	if o.Voltage > 0 {
		p.Voltage = o.Voltage
	}
	if o.EVBatteryWh > 0 {
		p.EVBatteryWh = o.EVBatteryWh
	}
	if o.MeterInterval > 0 {
		p.MeterInterval = o.MeterInterval
	}
	if o.PingInterval > 0 {
		p.PingInterval = o.PingInterval
	}
	if o.CallTimeout > 0 {
		p.CallTimeout = o.CallTimeout
	}
	if o.ReconnectMin > 0 {
		p.ReconnectMin = o.ReconnectMin
	}
	if o.ReconnectMax > 0 {
		p.ReconnectMax = o.ReconnectMax
	}
	if o.BootDelay > 0 {
		p.BootDelay = o.BootDelay
	}
	if o.FirmwareDownloadTime > 0 {
		p.FirmwareDownloadTime = o.FirmwareDownloadTime
	}
	if o.FirmwareInstallTime > 0 {
		p.FirmwareInstallTime = o.FirmwareInstallTime
	}
	if o.AuthorizeRemoteTx != nil {
		p.AuthorizeRemoteTx = o.AuthorizeRemoteTx
	}
	if o.LocalAuthorizeOffline != nil {
		p.LocalAuthorizeOffline = o.LocalAuthorizeOffline
	}
	if o.OfflineQueueSize > 0 {
		p.OfflineQueueSize = o.OfflineQueueSize
	}
	return p
}

// WithDefaults fills unset fields with sensible values.
func (p Profile) WithDefaults() Profile {
	return Profile{
		Vendor: "Generic", Model: "Virtual", Firmware: "0.0.0",
		Connectors: 1, MaxPowerW: 22000, Phases: 3, Voltage: 230, EVBatteryWh: 60000,
		MeterInterval: 15 * time.Second, PingInterval: 30 * time.Second, CallTimeout: 15 * time.Second,
		ReconnectMin: time.Second, ReconnectMax: 30 * time.Second, BootDelay: 2 * time.Second,
		FirmwareDownloadTime: 2 * time.Second, FirmwareInstallTime: 3 * time.Second,
		AuthorizeRemoteTx: boolPtr(false), LocalAuthorizeOffline: boolPtr(true), OfflineQueueSize: 1000,
	}.Merge(p)
}

// Validate checks the profile is usable.
func (p Profile) Validate() error {
	if _, err := Offer(p.Protocol); err != nil {
		return fmt.Errorf("profile %q: %w", p.Name, err)
	}
	if p.Connectors < 1 || p.Connectors > 16 {
		return fmt.Errorf("profile %q: connectors must be 1..16", p.Name)
	}
	if p.MaxPowerW <= 0 {
		return fmt.Errorf("profile %q: max_power_w must be positive", p.Name)
	}
	if p.ReconnectMax < p.ReconnectMin {
		return fmt.Errorf("profile %q: reconnect_max must be >= reconnect_min", p.Name)
	}
	return nil
}
