package charger

import (
	"fmt"
	"strconv"
	"time"

	v201 "github.com/dbqm45/ev-testing/internal/ocpp/v201"
)

// reportItemsPerMessage is DeviceDataCtrlr.ItemsPerMessage[GetReport]: the
// number of variables per NotifyReport message.
const reportItemsPerMessage = 20

// dmVariable is one variable of the OCPP 2.0.1 device model with its
// current value. Writable variables are backed by a charger configuration
// key (shared with OCPP 1.6 ChangeConfiguration).
type dmVariable struct {
	component string
	evse      int // 0 = not EVSE specific
	connector int // with evse: 0 = the EVSE itself
	variable  string
	instance  string
	value     string
	dataType  string
	unit      string
	values    string  // valuesList of OptionList / MemberList
	maxLimit  float64 // 0 = none
	writable  bool
	writeOnly bool   // e.g. passwords: never reported, GetVariables is rejected
	key       string // configuration key of a writable variable
}

func (v dmVariable) componentType() v201.Component {
	c := v201.Component{Name: v.component}
	if v.evse > 0 {
		c.Evse = &v201.EVSE{Id: v.evse}
		if v.connector > 0 {
			id := v.connector
			c.Evse.ConnectorId = &id
		}
	}
	return c
}

// matches reports whether v is the variable a request names. An EVSE is
// matched only when the request names it, as the specification requires.
func (v dmVariable) matchesComponent(c v201.Component) bool {
	if v.component != c.Name {
		return false
	}
	evse, connector := 0, 0
	if c.Evse != nil {
		evse = c.Evse.Id
		if c.Evse.ConnectorId != nil {
			connector = *c.Evse.ConnectorId
		}
	}
	return v.evse == evse && v.connector == connector
}

func (v dmVariable) matchesVariable(name, instance string) bool {
	return v.variable == name && v.instance == instance
}

func (v dmVariable) reportData() v201.ReportData {
	mutability := "ReadOnly"
	switch {
	case v.writeOnly:
		mutability = "WriteOnly"
	case v.writable:
		mutability = "ReadWrite"
	}
	attr := v201.VariableAttribute{Type: "Actual", Mutability: mutability, Persistent: true}
	if !v.writeOnly {
		value := v.value
		attr.Value = &value
	}
	ch := &v201.VariableCharacteristics{DataType: v.dataType, Unit: v.unit, ValuesList: v.values}
	if v.maxLimit > 0 {
		limit := v.maxLimit
		ch.MaxLimit = &limit
	}
	return v201.ReportData{Component: v.componentType(), Variable: v201.Variable{Name: v.variable, Instance: v.instance},
		VariableAttribute: []v201.VariableAttribute{attr}, VariableCharacteristics: ch}
}

func boolString(b bool) string { return strconv.FormatBool(b) }

// deviceModel returns a snapshot of the charger's device model: the
// charging station, every EVSE and connector, and the controllers whose
// variables a CSMS commonly reads or sets.
func (c *Charger) deviceModel() []dmVariable {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.p
	cfg := c.configLocked()
	var out []dmVariable
	add := func(v dmVariable) { out = append(out, v) }
	ro := func(comp, name, dataType, value string) {
		add(dmVariable{component: comp, variable: name, dataType: dataType, value: value})
	}
	rw := func(comp, name, dataType, unit, key string) {
		add(dmVariable{component: comp, variable: name, dataType: dataType, unit: unit, value: cfg[key], writable: true, key: key})
	}

	faulted := c.anyFaultLocked()
	stationState := v201.ConnectorAvailable
	if faulted {
		stationState = v201.ConnectorFaulted
	}
	ro("ChargingStation", "Model", "string", p.Model)
	ro("ChargingStation", "VendorName", "string", p.Vendor)
	ro("ChargingStation", "AvailabilityState", "OptionList", stationState)
	ro("ChargingStation", "Available", "boolean", "true")
	ro("ChargingStation", "Problem", "boolean", boolString(faulted))
	ro("ChargingStation", "SupplyPhases", "integer", strconv.Itoa(p.Phases))
	ro("Controller", "FirmwareVersion", "string", c.firmware)
	ro("Controller", "SerialNumber", "string", "SN-"+c.opts.ID)

	connectorType := "cType2"
	if p.MaxPowerW > 43000 {
		connectorType = "cCCS2"
	}
	for _, conn := range c.connectors {
		state := connectorStatus201(conn.status)
		available := boolString(!conn.unavailable && conn.fault == "")
		problem := boolString(conn.fault != "")
		power := p.MaxPowerW
		if conn.limitW > 0 && conn.limitW < power {
			power = conn.limitW
		}
		if c.limitW > 0 && c.limitW < power {
			power = c.limitW
		}
		evse := func(name, dataType, value string) {
			add(dmVariable{component: "EVSE", evse: conn.ID, variable: name, dataType: dataType, value: value})
		}
		evse("AvailabilityState", "OptionList", state)
		evse("Available", "boolean", available)
		evse("Problem", "boolean", problem)
		evse("SupplyPhases", "integer", strconv.Itoa(p.Phases))
		add(dmVariable{component: "EVSE", evse: conn.ID, variable: "Power", dataType: "decimal", unit: "W",
			value: strconv.FormatFloat(power, 'f', 0, 64), maxLimit: p.MaxPowerW})
		connector := func(name, dataType, value string) {
			add(dmVariable{component: "Connector", evse: conn.ID, connector: 1, variable: name, dataType: dataType, value: value})
		}
		connector("AvailabilityState", "OptionList", state)
		connector("Available", "boolean", available)
		connector("Problem", "boolean", problem)
		connector("ConnectorType", "string", connectorType)
	}

	rw("OCPPCommCtrlr", "HeartbeatInterval", "integer", "s", "HeartbeatInterval")
	rw("OCPPCommCtrlr", "WebSocketPingInterval", "integer", "s", "WebSocketPingInterval")
	ro("OCPPCommCtrlr", "MessageTimeout", "integer", strconv.Itoa(int(p.CallTimeout/time.Second)))
	ro("SampledDataCtrlr", "Enabled", "boolean", "true")
	rw("SampledDataCtrlr", "TxUpdatedInterval", "integer", "s", "MeterValueSampleInterval")
	add(dmVariable{component: "SampledDataCtrlr", variable: "TxUpdatedMeasurands", dataType: "MemberList",
		values: "Energy.Active.Import.Register,Power.Active.Import,SoC", value: cfg["MeterValuesSampledData"],
		writable: true, key: "MeterValuesSampledData"})
	ro("AuthCtrlr", "Enabled", "boolean", "true")
	rw("AuthCtrlr", "AuthorizeRemoteStart", "boolean", "", "AuthorizeRemoteTxRequests")
	rw("AuthCtrlr", "LocalAuthorizeOffline", "boolean", "", "LocalAuthorizeOffline")
	rw("TxCtrlr", "EVConnectionTimeOut", "integer", "s", "ConnectionTimeOut")
	rw("TxCtrlr", "StopTxOnInvalidId", "boolean", "", "StopTransactionOnInvalidId")
	ro("SecurityCtrlr", "SecurityProfile", "integer", strconv.Itoa(c.opts.Security.Profile))
	ro("SecurityCtrlr", "Identity", "string", c.opts.ID)
	ro("SecurityCtrlr", "OrganizationName", "string", c.opts.Security.Organization)
	add(dmVariable{component: "SecurityCtrlr", variable: "BasicAuthPassword", dataType: "string",
		writable: true, writeOnly: true, key: "BasicAuthPassword"})
	ro("SmartChargingCtrlr", "Enabled", "boolean", "true")
	add(dmVariable{component: "SmartChargingCtrlr", variable: "RateUnit", dataType: "MemberList", values: "A,W", value: "A,W"})
	for _, inst := range []string{"GetReport", "GetVariables", "SetVariables"} {
		add(dmVariable{component: "DeviceDataCtrlr", variable: "ItemsPerMessage", instance: inst, dataType: "integer",
			value: strconv.Itoa(reportItemsPerMessage)})
	}
	return out
}

// lookupVariable finds the variable a Get/SetVariables entry names. status
// is Accepted, UnknownComponent or UnknownVariable.
func lookupVariable(model []dmVariable, comp v201.Component, variable v201.Variable) (dmVariable, string) {
	status := "UnknownComponent"
	for _, v := range model {
		if !v.matchesComponent(comp) {
			continue
		}
		status = "UnknownVariable"
		if v.matchesVariable(variable.Name, variable.Instance) {
			return v, "Accepted"
		}
	}
	return dmVariable{}, status
}

// baseReport selects the variables of a GetBaseReport.
func baseReport(model []dmVariable, base string) ([]dmVariable, bool) {
	var out []dmVariable
	for _, v := range model {
		switch base {
		case v201.ReportFullInventory:
			out = append(out, v)
		case v201.ReportConfigurationInventory:
			if v.writable {
				out = append(out, v)
			}
		case v201.ReportSummaryInventory:
			switch v.variable {
			case "AvailabilityState", "Available", "Problem":
				out = append(out, v)
			}
		default:
			return nil, false
		}
	}
	return out, true
}

// customReport selects the variables of a GetReport: components that have
// every requested criterion variable (Active, Available, Enabled, Problem)
// set to true, narrowed to the requested components and variables.
func customReport(model []dmVariable, req v201.GetReportRequest) []dmVariable {
	type compKey struct {
		name            string
		evse, connector int
	}
	key := func(v dmVariable) compKey { return compKey{v.component, v.evse, v.connector} }
	flags := map[compKey]map[string]string{}
	for _, v := range model {
		if flags[key(v)] == nil {
			flags[key(v)] = map[string]string{}
		}
		flags[key(v)][v.variable] = v.value
	}
	var out []dmVariable
	for _, v := range model {
		ok := true
		for _, criterion := range req.ComponentCriteria {
			ok = ok && flags[key(v)][criterion] == "true"
		}
		if ok && len(req.ComponentVariable) > 0 {
			ok = false
			for _, cv := range req.ComponentVariable {
				if v.component != cv.Component.Name {
					continue
				}
				if cv.Component.Evse != nil && !v.matchesComponent(cv.Component) {
					continue
				}
				if cv.Variable != nil && !v.matchesVariable(cv.Variable.Name, cv.Variable.Instance) {
					continue
				}
				ok = true
				break
			}
		}
		if ok {
			out = append(out, v)
		}
	}
	return out
}

// sendReport delivers a report as NotifyReport messages of at most
// reportItemsPerMessage variables, after the answer to the request left.
func (c *Charger) sendReport(requestID int, vars []dmVariable) {
	ctx := c.lifetime()
	// The CSMS may ask right after BootNotification, before the charger
	// considers itself online; wait for that briefly.
	deadline := time.Now().Add(c.p.CallTimeout)
	for !c.Online() && time.Now().Before(deadline) && ctx.Err() == nil {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	messages := (len(vars) + reportItemsPerMessage - 1) / reportItemsPerMessage
	for i := 0; i < messages; i++ {
		part := vars[i*reportItemsPerMessage : min((i+1)*reportItemsPerMessage, len(vars))]
		req := &v201.NotifyReportRequest{RequestId: requestID, GeneratedAt: time.Now().UTC(), SeqNo: i, Tbc: i < messages-1}
		for _, v := range part {
			req.ReportData = append(req.ReportData, v.reportData())
		}
		if err := c.doCall(ctx, "NotifyReport", req, nil); err != nil {
			c.event("report_failed", fmt.Sprintf("requestId %d, message %d/%d: %v", requestID, i+1, messages, err))
			return
		}
	}
	c.event("report_sent", fmt.Sprintf("requestId %d: %d variables in %d messages", requestID, len(vars), messages))
}
