package charger

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/dbqm45/ev-testing/internal/ocpp"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
	v201 "github.com/dbqm45/ev-testing/internal/ocpp/v201"
)

// proto201 speaks OCPP 2.0.1. Every connector of the virtual charger is
// modelled as its own EVSE with a single connector (evseId = connector id,
// connectorId = 1). Transactions are reported with TransactionEvent and
// identified by a charger generated id; hardware faults additionally raise
// a NotifyEvent.
type proto201 struct{}

func (proto201) name() string        { return v201.Protocol }
func (proto201) formatError() string { return ocpp.ErrFormatViolation }

func (proto201) boot(ctx context.Context, c *Charger, reason string) (string, int, error) {
	p := c.p
	req := &v201.BootNotificationRequest{Reason: reason, ChargingStation: v201.ChargingStation{
		VendorName: p.Vendor, Model: p.Model, FirmwareVersion: c.Firmware(), SerialNumber: "SN-" + c.opts.ID}}
	var resp v201.BootNotificationResponse
	err := c.doCall(ctx, "BootNotification", req, &resp)
	return resp.Status, resp.Interval, err
}

func (proto201) heartbeat(ctx context.Context, c *Charger) error {
	var resp v201.HeartbeatResponse
	return c.doCall(ctx, "Heartbeat", &v201.HeartbeatRequest{}, &resp)
}

// connectorStatus201 maps the internal (OCPP 1.6) status.
func connectorStatus201(status string) string {
	switch status {
	case v16.StatusAvailable:
		return v201.ConnectorAvailable
	case v16.StatusUnavailable:
		return v201.ConnectorUnavailable
	case v16.StatusFaulted:
		return v201.ConnectorFaulted
	case v16.StatusReserved:
		return v201.ConnectorReserved
	}
	return v201.ConnectorOccupied // Preparing, Charging, Suspended*, Finishing
}

func (proto201) status(ctx context.Context, c *Charger, connectorID int, force bool) {
	if connectorID == 0 {
		return // OCPP 2.0.1 has no charging station wide connector status
	}
	c.mu.Lock()
	conn := c.connectors[connectorID-1]
	wire := connectorStatus201(conn.status)
	if !force && conn.wireStatus == wire {
		c.mu.Unlock()
		return
	}
	conn.wireStatus = wire
	errorCode, vendorError, fault := conn.errorCode, conn.vendorError, conn.fault
	c.mu.Unlock()
	req := &v201.StatusNotificationRequest{Timestamp: time.Now().UTC(), ConnectorStatus: wire, EvseId: connectorID, ConnectorId: 1}
	if err := c.doCall(ctx, "StatusNotification", req, nil); err != nil {
		c.mu.Lock()
		conn.wireStatus = "" // report again on the next change
		c.mu.Unlock()
		return
	}
	if wire == v201.ConnectorFaulted && fault != "" {
		techInfo := vendorError
		if techInfo == "" {
			techInfo = fault
		}
		one := 1
		ev := v201.EventData{EventId: int(c.notifySeq.Add(1)), Timestamp: time.Now().UTC(), Trigger: "Alerting",
			ActualValue: "true", TechCode: errorCode, TechInfo: techInfo, EventNotificationType: "HardWiredNotification",
			Component: v201.Component{Name: "Connector", Evse: &v201.EVSE{Id: connectorID, ConnectorId: &one}},
			Variable:  v201.Variable{Name: "Problem"}}
		_ = c.doCall(ctx, "NotifyEvent", &v201.NotifyEventRequest{GeneratedAt: time.Now().UTC(), EventData: []v201.EventData{ev}}, nil)
	}
}

func idToken201(tag string) v201.IdToken { return v201.IdToken{IdToken: tag, Type: "ISO14443"} }

func (proto201) authorize(ctx context.Context, c *Charger, idTag string) (string, error) {
	var resp v201.AuthorizeResponse
	err := c.doCall(ctx, "Authorize", &v201.AuthorizeRequest{IdToken: idToken201(idTag)}, &resp)
	return resp.IdTokenInfo.Status, err
}

// newTransactionID returns a random UUID (transaction ids are at most 36
// characters and must be unique per charging station).
func newTransactionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func nextSeqNo(c *Charger, tx *Transaction) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := tx.seqNo
	tx.seqNo++
	return n
}

func meterValue201(s meterSample) []v201.MeterValue {
	return []v201.MeterValue{{Timestamp: s.at, SampledValue: []v201.SampledValue{
		{Value: float64(int64(s.energyWh)), Measurand: "Energy.Active.Import.Register", Context: s.context, UnitOfMeasure: &v201.UnitOfMeasure{Unit: "Wh"}},
		{Value: float64(int64(s.powerW)), Measurand: "Power.Active.Import", Context: s.context, UnitOfMeasure: &v201.UnitOfMeasure{Unit: "W"}},
		{Value: float64(int64(s.soc)), Measurand: "SoC", Context: s.context, UnitOfMeasure: &v201.UnitOfMeasure{Unit: "Percent"}},
	}}}
}

// txEvent builds a TransactionEvent; offline marks events that happened
// while the CSMS was unreachable.
func txEvent(c *Charger, conn *Connector, tx *Transaction, eventType, trigger string, at time.Time) *v201.TransactionEventRequest {
	one := 1
	c.mu.Lock()
	id := tx.ID
	c.mu.Unlock()
	return &v201.TransactionEventRequest{EventType: eventType, Timestamp: at.UTC(), TriggerReason: trigger,
		SeqNo: nextSeqNo(c, tx), Offline: !c.Online(), TransactionInfo: v201.Transaction{TransactionId: id},
		Evse: &v201.EVSE{Id: conn.ID, ConnectorId: &one}}
}

func (proto201) startTx(ctx context.Context, c *Charger, conn *Connector, tx *Transaction) (string, error) {
	c.mu.Lock()
	tx.ID = newTransactionID()
	c.mu.Unlock()
	trigger := "Authorized"
	if tx.RemoteStartID != nil {
		trigger = "RemoteStart"
	}
	req := txEvent(c, conn, tx, v201.EventStarted, trigger, tx.Started)
	req.TransactionInfo.ChargingState = v201.ChargingStateEVConnected
	req.TransactionInfo.RemoteStartId = tx.RemoteStartID
	tok := idToken201(tx.IDTag)
	req.IdToken = &tok
	req.MeterValue = meterValue201(meterSample{at: tx.Started.UTC(), energyWh: float64(tx.MeterStart), context: "Transaction.Begin"})
	var resp v201.TransactionEventResponse
	err := c.txCall(ctx, "TransactionEvent", false, func() any { return req }, &resp, func(raw json.RawMessage) {
		c.event("tx_confirmed", "offline transaction "+req.TransactionInfo.TransactionId+" delivered")
	})
	if err != nil {
		return "", err
	}
	if resp.IdTokenInfo != nil {
		return resp.IdTokenInfo.Status, nil
	}
	return v201.AuthAccepted, nil
}

func (proto201) meterValues(ctx context.Context, c *Charger, conn *Connector, tx *Transaction, s meterSample) error {
	trigger := "MeterValuePeriodic"
	if s.context == "Trigger" {
		trigger = "Trigger"
	}
	req := txEvent(c, conn, tx, v201.EventUpdated, trigger, s.at)
	req.MeterValue = meterValue201(s)
	return c.txCall(ctx, "TransactionEvent", true, func() any { return req }, nil, nil)
}

func (proto201) chargingState(ctx context.Context, c *Charger, conn *Connector, tx *Transaction, status string) {
	req := txEvent(c, conn, tx, v201.EventUpdated, "ChargingStateChanged", time.Now())
	switch status {
	case v16.StatusCharging:
		req.TransactionInfo.ChargingState = v201.ChargingStateCharging
	case v16.StatusSuspendedEV:
		req.TransactionInfo.ChargingState = v201.ChargingStateSuspendedEV
	default:
		req.TransactionInfo.ChargingState = v201.ChargingStateSuspendedEVSE
	}
	_ = c.txCall(ctx, "TransactionEvent", false, func() any { return req }, nil, nil)
}

// stopReasons201 maps internal stop reasons (OCPP 1.6 vocabulary) to the
// 2.0.1 stoppedReason and triggerReason.
var stopReasons201 = map[string][2]string{
	"Local":          {"Local", "StopAuthorized"},
	"Remote":         {"Remote", "RemoteStop"},
	"DeAuthorized":   {"DeAuthorized", "Deauthorized"},
	"HardReset":      {"ImmediateReset", "ResetCommand"},
	"SoftReset":      {"Reboot", "ResetCommand"},
	"EmergencyStop":  {"EmergencyStop", "AbnormalCondition"},
	"EVDisconnected": {"EVDisconnected", "EVCommunicationLost"},
	"UnlockCommand":  {"Other", "UnlockCommand"},
	"Other":          {"Other", "AbnormalCondition"},
}

func (proto201) stopTx(ctx context.Context, c *Charger, conn *Connector, tx *Transaction, s meterSample, reason string) error {
	r, ok := stopReasons201[reason]
	if !ok {
		r = [2]string{"Other", "AbnormalCondition"}
	}
	req := txEvent(c, conn, tx, v201.EventEnded, r[1], s.at)
	req.TransactionInfo.StoppedReason = r[0]
	req.MeterValue = meterValue201(s)
	return c.txCall(ctx, "TransactionEvent", false, func() any { return req }, nil, nil)
}

func (proto201) dataTransfer(ctx context.Context, c *Charger) (string, error) {
	var resp v201.DataTransferResponse
	err := c.doCall(ctx, "DataTransfer", &v201.DataTransferRequest{VendorId: "evtest", MessageId: "ping"}, &resp)
	return resp.Status, err
}

func (proto201) firmwareStatus(ctx context.Context, c *Charger, status string, requestID int) error {
	req := &v201.FirmwareStatusNotificationRequest{Status: status}
	if status != FwIdle {
		req.RequestId = &requestID
	}
	return c.doCall(ctx, "FirmwareStatusNotification", req, nil)
}

func (proto201) invalidPayload() (string, any) {
	return "TransactionEvent", map[string]any{"eventType": "Started", "timestamp": "not-a-date",
		"triggerReason": "Authorized", "seqNo": "one", "transactionInfo": map[string]any{"transactionId": "evtest-probe"}}
}

func limitFromProfile201(c *Charger, p *v201.ChargingProfile) float64 {
	if p == nil || len(p.ChargingSchedule) == 0 || len(p.ChargingSchedule[0].ChargingSchedulePeriod) == 0 {
		return 0
	}
	s := p.ChargingSchedule[0]
	period := s.ChargingSchedulePeriod[0]
	return c.limitInW(s.ChargingRateUnit, period.Limit, period.NumberPhases)
}

func (proto201) handle(c *Charger, msg *ocpp.Message, r *responder) {
	status := func(s string) { r.reply(v201.StatusResponse{Status: s}) }
	switch msg.Action {
	case "RequestStartTransaction":
		var req v201.RequestStartTransactionRequest
		if !r.decode(&req) {
			return
		}
		evse := 0
		if req.EvseId != nil {
			evse = *req.EvseId
		}
		start, ok := c.remoteStart(evse, req.IdToken.IdToken, limitFromProfile201(c, req.ChargingProfile), &req.RemoteStartId)
		if !ok {
			r.reply(v201.RequestStartTransactionResponse{Status: "Rejected"})
			return
		}
		r.reply(v201.RequestStartTransactionResponse{Status: "Accepted"})
		start()

	case "RequestStopTransaction":
		var req v201.RequestStopTransactionRequest
		if !r.decode(&req) {
			return
		}
		if c.remoteStop(req.TransactionId) {
			status("Accepted")
		} else {
			status("Rejected")
		}

	case "Reset":
		var req v201.ResetRequest
		if !r.decode(&req) {
			return
		}
		if req.EvseId != nil {
			status("Rejected") // resetting a single EVSE is not supported
			return
		}
		status("Accepted")
		if req.Type == "OnIdle" {
			c.remoteReset("soft")
		} else {
			c.remoteReset("hard")
		}

	case "UnlockConnector":
		var req v201.UnlockConnectorRequest
		if !r.decode(&req) {
			return
		}
		if req.ConnectorId != 1 {
			c.event("command:unlock", strconv.Itoa(req.EvseId))
			status(unlockUnknown)
			return
		}
		status(c.unlock(req.EvseId, false))

	case "SetChargingProfile":
		var req v201.SetChargingProfileRequest
		if !r.decode(&req) {
			return
		}
		purpose := req.ChargingProfile.ChargingProfilePurpose
		if c.setChargingLimit(req.EvseId, purpose == "TxProfile", limitFromProfile201(c, &req.ChargingProfile)) {
			status("Accepted")
		} else {
			status("Rejected")
		}

	case "ClearChargingProfile":
		if c.clearChargingLimits() {
			status("Accepted")
		} else {
			status("Unknown")
		}

	case "GetCompositeSchedule":
		var req v201.GetCompositeScheduleRequest
		if !r.decode(&req) {
			return
		}
		limit := c.compositeLimit(req.EvseId)
		if limit <= 0 {
			r.reply(v201.GetCompositeScheduleResponse{Status: "Rejected"})
			return
		}
		r.reply(v201.GetCompositeScheduleResponse{Status: "Accepted", Schedule: &v201.CompositeSchedule{
			EvseId: req.EvseId, Duration: req.Duration, ScheduleStart: time.Now().UTC(), ChargingRateUnit: "W",
			ChargingSchedulePeriod: []v201.ChargingSchedulePeriod{{StartPeriod: 0, Limit: limit}}}})

	case "TriggerMessage":
		var req v201.TriggerMessageRequest
		if !r.decode(&req) {
			return
		}
		message := req.RequestedMessage
		if message == "TransactionEvent" {
			message = "MeterValues"
		}
		if c.trigger(message) {
			status("Accepted")
		} else {
			status("NotImplemented")
		}

	case "ChangeAvailability":
		var req v201.ChangeAvailabilityRequest
		if !r.decode(&req) {
			return
		}
		evse := 0
		if req.Evse != nil {
			evse = req.Evse.Id
		}
		status(c.changeAvailability(evse, req.OperationalStatus == "Inoperative"))

	case "GetVariables":
		var req v201.GetVariablesRequest
		if !r.decode(&req) {
			return
		}
		model := c.deviceModel()
		var resp v201.GetVariablesResponse
		for _, d := range req.GetVariableData {
			res := v201.GetVariableResult{Component: d.Component, Variable: d.Variable, AttributeType: d.AttributeType}
			v, st := lookupVariable(model, d.Component, d.Variable)
			switch {
			case st != "Accepted":
			case d.AttributeType != "" && d.AttributeType != "Actual":
				st = "NotSupportedAttributeType"
			case v.writeOnly:
				st = "Rejected"
			}
			if st == "Accepted" {
				value := v.value
				res.AttributeValue = &value
			}
			res.AttributeStatus = st
			resp.GetVariableResult = append(resp.GetVariableResult, res)
		}
		r.reply(resp)

	case "SetVariables":
		var req v201.SetVariablesRequest
		if !r.decode(&req) {
			return
		}
		model := c.deviceModel()
		var resp v201.SetVariablesResponse
		for _, d := range req.SetVariableData {
			res := v201.SetVariableResult{Component: d.Component, Variable: d.Variable, AttributeType: d.AttributeType}
			v, st := lookupVariable(model, d.Component, d.Variable)
			switch {
			case st != "Accepted":
			case d.AttributeType != "" && d.AttributeType != "Actual":
				st = "NotSupportedAttributeType"
			case !v.writable:
				st = "Rejected"
			case v.key == "BasicAuthPassword":
				c.event("command:configuration", "SecurityCtrlr.BasicAuthPassword=(hidden)")
				st = c.setPasswordByCPMS(d.AttributeValue)
			default:
				c.event("command:configuration", fmt.Sprintf("%s.%s=%s", d.Component.Name, d.Variable.Name, d.AttributeValue))
				if st = c.changeConfiguration(v.key, d.AttributeValue); st == "NotSupported" {
					st = "UnknownVariable"
				}
			}
			res.AttributeStatus = st
			resp.SetVariableResult = append(resp.SetVariableResult, res)
		}
		r.reply(resp)

	case "GetBaseReport":
		var req v201.GetBaseReportRequest
		if !r.decode(&req) {
			return
		}
		c.event("command:get_report", fmt.Sprintf("GetBaseReport %s, requestId %d", req.ReportBase, req.RequestId))
		vars, ok := baseReport(c.deviceModel(), req.ReportBase)
		if !ok {
			status("NotSupported")
			return
		}
		status("Accepted")
		go c.sendReport(req.RequestId, vars)

	case "GetReport":
		var req v201.GetReportRequest
		if !r.decode(&req) {
			return
		}
		c.event("command:get_report", fmt.Sprintf("GetReport, requestId %d", req.RequestId))
		vars := customReport(c.deviceModel(), req)
		if len(vars) == 0 {
			status("EmptyResultSet")
			return
		}
		status("Accepted")
		go c.sendReport(req.RequestId, vars)

	case "UpdateFirmware":
		var req v201.UpdateFirmwareRequest
		if !r.decode(&req) {
			return
		}
		c.event("command:update_firmware", req.Firmware.Location)
		fr := FirmwareRequest{Location: req.Firmware.Location, RetrieveAt: req.Firmware.RetrieveDateTime, RequestID: req.RequestId}
		if req.Firmware.InstallDateTime != nil {
			fr.InstallAt = *req.Firmware.InstallDateTime
		}
		if req.Retries != nil {
			fr.Retries = *req.Retries
		}
		if req.RetryInterval != nil {
			fr.RetryInterval = time.Duration(*req.RetryInterval) * time.Second
		}
		if c.updateFirmware(fr) {
			status("AcceptedCanceled")
		} else {
			status("Accepted")
		}

	case "ClearCache":
		status("Accepted")
	case "GetLocalListVersion":
		r.reply(v201.GetLocalListVersionResponse{VersionNumber: 0})
	case "DataTransfer":
		r.reply(v201.DataTransferResponse{Status: "UnknownVendorId"})
	default:
		r.fail(ocpp.ErrNotImplemented, "action "+msg.Action+" is not implemented by the virtual charger")
	}
}
