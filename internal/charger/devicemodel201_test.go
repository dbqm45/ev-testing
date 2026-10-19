package charger

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
	v201 "github.com/dbqm45/ev-testing/internal/ocpp/v201"
)

func TestBaseReportSelection(t *testing.T) {
	c := New(Options{ID: "CP1", Protocol: ProtocolOCPP201, Profile: Profile{Connectors: 2}})
	model := c.deviceModel()
	full, ok := baseReport(model, v201.ReportFullInventory)
	if !ok || len(full) != len(model) {
		t.Fatalf("FullInventory: %d of %d", len(full), len(model))
	}
	config, _ := baseReport(model, v201.ReportConfigurationInventory)
	for _, v := range config {
		if !v.writable {
			t.Errorf("ConfigurationInventory contains read-only %s.%s", v.component, v.variable)
		}
	}
	summary, _ := baseReport(model, v201.ReportSummaryInventory)
	if len(summary) == 0 || len(config) == 0 || len(summary) >= len(full) {
		t.Fatalf("summary %d, config %d, full %d", len(summary), len(config), len(full))
	}
	if _, ok := baseReport(model, "Bogus"); ok {
		t.Fatal("unknown report base accepted")
	}
	evses := 0
	for _, v := range full {
		if v.component == "EVSE" && v.variable == "Power" {
			evses++
		}
	}
	if evses != 2 {
		t.Fatalf("expected one EVSE per connector, got %d", evses)
	}
}

func TestCustomReportAndLookup(t *testing.T) {
	c := New(Options{ID: "CP1", Protocol: ProtocolOCPP201, Profile: Profile{Connectors: 2}})
	c.connectors[1].fault = "ground_fault"
	model := c.deviceModel()

	problem := customReport(model, v201.GetReportRequest{ComponentCriteria: []string{"Problem"}})
	for _, v := range problem {
		if !(v.component == "ChargingStation" || v.evse == 2) {
			t.Errorf("component without a problem reported: %s evse %d", v.component, v.evse)
		}
	}
	if len(problem) == 0 {
		t.Fatal("faulted EVSE not reported")
	}

	one := 1
	hb := customReport(model, v201.GetReportRequest{ComponentVariable: []v201.ComponentVariable{
		{Component: v201.Component{Name: "OCPPCommCtrlr"}, Variable: &v201.Variable{Name: "HeartbeatInterval"}},
		{Component: v201.Component{Name: "Connector", Evse: &v201.EVSE{Id: 1, ConnectorId: &one}}},
	}})
	if len(hb) != 5 { // HeartbeatInterval + 4 variables of connector 1
		t.Fatalf("expected 5 variables, got %d", len(hb))
	}
	if got := customReport(model, v201.GetReportRequest{ComponentVariable: []v201.ComponentVariable{{Component: v201.Component{Name: "Nope"}}}}); len(got) != 0 {
		t.Fatal("unknown component reported")
	}

	if _, st := lookupVariable(model, v201.Component{Name: "EVSE"}, v201.Variable{Name: "Power"}); st != "UnknownComponent" {
		t.Errorf("EVSE without id: %s", st)
	}
	if v, st := lookupVariable(model, v201.Component{Name: "EVSE", Evse: &v201.EVSE{Id: 2}}, v201.Variable{Name: "Available"}); st != "Accepted" || v.value != "false" {
		t.Errorf("faulted EVSE available: %s %q", st, v.value)
	}
	if _, st := lookupVariable(model, v201.Component{Name: "AuthCtrlr"}, v201.Variable{Name: "Nope"}); st != "UnknownVariable" {
		t.Errorf("unknown variable: %s", st)
	}
	if _, st := lookupVariable(model, v201.Component{Name: "DeviceDataCtrlr"}, v201.Variable{Name: "ItemsPerMessage", Instance: "GetReport"}); st != "Accepted" {
		t.Errorf("instance variable: %s", st)
	}
}

func chargerInfo(t *testing.T, base, id string) mockcpms.ChargerInfo {
	t.Helper()
	resp, err := http.Get(base + "/api/chargers")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list []mockcpms.ChargerInfo
	json.NewDecoder(resp.Body).Decode(&list)
	for _, ci := range list {
		if ci.ID == id {
			return ci
		}
	}
	return mockcpms.ChargerInfo{}
}

func TestBaseReportDelivered201(t *testing.T) {
	c, srv := newTestChargerWith(t, ProtocolOCPP201, nil)
	start := time.Now()
	resp, err := http.Post(srv.URL+"/api/chargers/CP1/report", "application/json", strings.NewReader(`{"type":"FullInventory"}`))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("report: %v %v", err, resp)
	}
	waitFor(t, "report_sent", 5*time.Second, func() bool { return c.HasEvent("report_sent", start) })
	if !c.HasEvent("command:get_report", start) {
		t.Fatal("command:get_report not recorded")
	}
	waitFor(t, "complete report at the CPMS", 3*time.Second, func() bool {
		r := chargerInfo(t, srv.URL, "CP1").Report
		return r != nil && r.Complete
	})
	r := chargerInfo(t, srv.URL, "CP1").Report
	if r.Variables != len(c.deviceModel()) || r.Messages != (r.Variables+reportItemsPerMessage-1)/reportItemsPerMessage || r.Messages < 2 {
		t.Fatalf("report %+v, device model has %d variables", r, len(c.deviceModel()))
	}

	resp, err = http.Post(srv.URL+"/api/chargers/CP1/report", "application/json", strings.NewReader(`{"type":"Everything"}`))
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]string
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if st["status"] != "NotSupported" {
		t.Fatalf("unknown report base: %v", st)
	}
}

// Many CSMS ask for the device model right after BootNotification, before
// the charger has finished its own boot sequence.
func TestBaseReportOnBoot(t *testing.T) {
	srv := newMock(t, mockcpms.Options{PingInterval: time.Second, BaseReportOnBoot: true})
	c := runCharger(t, srv, ProtocolOCPP201)
	waitFor(t, "report_sent", 5*time.Second, func() bool { return c.HasEvent("report_sent", time.Time{}) })
	if c.HasEvent("report_failed", time.Time{}) {
		t.Fatalf("report failed: %v", c.Events(time.Time{}))
	}
	waitFor(t, "complete report at the CPMS", 3*time.Second, func() bool {
		r := chargerInfo(t, srv.URL, "CP1").Report
		return r != nil && r.Complete
	})
}
