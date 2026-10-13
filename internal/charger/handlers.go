package charger

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/gorilla/websocket"

	"github.com/dbqm45/ev-testing/internal/metrics"
	"github.com/dbqm45/ev-testing/internal/ocpp"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
)

// ReceivedCount returns how often the charger received a CPMS command since t.
func (c *Charger) ReceivedCount(action string, since time.Time) int {
	n := 0
	for _, e := range c.events.Since(since) {
		if e.Type == "received:"+action {
			n++
		}
	}
	return n
}

// handleCall answers a CALL initiated by the Central System.
func (c *Charger) handleCall(ws *websocket.Conn, msg *ocpp.Message) {
	c.hub.Inc(metrics.CommandsReceived, 1)
	c.event("received:"+msg.Action, string(msg.Payload))

	reply := func(payload any) {
		frame, err := ocpp.Result(msg.ID, payload)
		if err == nil {
			_ = c.writeFrame(ws, frame)
		}
	}
	fail := func(code, desc string) {
		frame, _ := ocpp.Error(msg.ID, code, desc)
		_ = c.writeFrame(ws, frame)
	}
	decode := func(v any) bool {
		if err := json.Unmarshal(msg.Payload, v); err != nil {
			fail(ocpp.ErrFormationViolation, err.Error())
			return false
		}
		return true
	}
	ctx := c.lifetime()

	switch msg.Action {
	case "RemoteStartTransaction":
		var req v16.RemoteStartTransactionReq
		if !decode(&req) {
			return
		}
		id := 0
		if req.ConnectorId != nil {
			id = *req.ConnectorId
		}
		c.mu.Lock()
		conn := c.pickConnectorLocked(id)
		if conn != nil {
			c.claimLocked(conn)
			if req.ChargingProfile != nil {
				conn.limitW = c.limitFromSchedule(req.ChargingProfile.ChargingSchedule)
			}
		}
		c.mu.Unlock()
		if conn == nil {
			reply(v16.StatusConf{Status: "Rejected"})
			return
		}
		reply(v16.StatusConf{Status: "Accepted"})
		go c.runSession(conn, SessionOptions{ConnectorID: conn.ID, IDTag: req.IdTag}, true)

	case "RemoteStopTransaction":
		var req v16.RemoteStopTransactionReq
		if !decode(&req) {
			return
		}
		n := len(c.stopWhere(func(conn *Connector) bool { return conn.tx != nil && conn.tx.ID == req.TransactionId }, "Remote"))
		if n == 0 {
			reply(v16.StatusConf{Status: "Rejected"})
			return
		}
		reply(v16.StatusConf{Status: "Accepted"})

	case "Reset":
		var req v16.ResetReq
		if !decode(&req) {
			return
		}
		reply(v16.StatusConf{Status: "Accepted"})
		go func() {
			time.Sleep(200 * time.Millisecond) // let the confirmation leave
			c.Reboot(req.Type)
		}()

	case "UnlockConnector":
		var req v16.UnlockConnectorReq
		if !decode(&req) {
			return
		}
		c.mu.Lock()
		var fault string
		if req.ConnectorId >= 1 && req.ConnectorId <= len(c.connectors) {
			fault = c.connectors[req.ConnectorId-1].fault
		}
		c.mu.Unlock()
		switch {
		case req.ConnectorId < 1 || req.ConnectorId > len(c.connectors):
			reply(v16.StatusConf{Status: "NotSupported"})
		case fault == "connector_lock":
			reply(v16.StatusConf{Status: "UnlockFailed"})
		default:
			c.stopWhere(func(conn *Connector) bool { return conn.ID == req.ConnectorId }, "UnlockCommand")
			reply(v16.StatusConf{Status: "Unlocked"})
		}

	case "ChangeConfiguration":
		var req v16.ChangeConfigurationReq
		if !decode(&req) {
			return
		}
		reply(v16.StatusConf{Status: c.changeConfiguration(req.Key, req.Value)})

	case "GetConfiguration":
		var req v16.GetConfigurationReq
		if !decode(&req) {
			return
		}
		reply(c.getConfiguration(req.Key))

	case "TriggerMessage":
		var req v16.TriggerMessageReq
		if !decode(&req) {
			return
		}
		switch req.RequestedMessage {
		case "BootNotification", "Heartbeat", "StatusNotification":
			reply(v16.StatusConf{Status: "Accepted"})
			go c.Send(ctx, req.RequestedMessage)
		case "MeterValues":
			reply(v16.StatusConf{Status: "Accepted"})
			go c.triggerMeterValues()
		default:
			reply(v16.StatusConf{Status: "NotImplemented"})
		}

	case "SetChargingProfile":
		var req v16.SetChargingProfileReq
		if !decode(&req) {
			return
		}
		limit := c.limitFromSchedule(req.CsChargingProfiles.ChargingSchedule)
		c.mu.Lock()
		status := "Accepted"
		switch {
		case req.ConnectorId == 0:
			c.limitW = limit
		case req.ConnectorId > len(c.connectors):
			status = "Rejected"
		case req.CsChargingProfiles.ChargingProfilePurpose == "TxProfile" && c.connectors[req.ConnectorId-1].tx == nil:
			status = "Rejected" // TxProfile requires an active transaction
		default:
			c.connectors[req.ConnectorId-1].limitW = limit
		}
		c.mu.Unlock()
		reply(v16.StatusConf{Status: status})
		if status == "Accepted" {
			c.event("charging_profile_applied", fmt.Sprintf("connector %d limited to %.0f W", req.ConnectorId, limit))
		}

	case "ClearChargingProfile":
		c.mu.Lock()
		had := c.limitW > 0
		c.limitW = 0
		for _, conn := range c.connectors {
			had = had || conn.limitW > 0
			conn.limitW = 0
		}
		c.mu.Unlock()
		if had {
			c.event("charging_profile_cleared", "")
			reply(v16.StatusConf{Status: "Accepted"})
		} else {
			reply(v16.StatusConf{Status: "Unknown"})
		}

	case "GetCompositeSchedule":
		var req v16.GetCompositeScheduleReq
		if !decode(&req) {
			return
		}
		c.mu.Lock()
		limit := c.limitW
		if req.ConnectorId >= 1 && req.ConnectorId <= len(c.connectors) && c.connectors[req.ConnectorId-1].limitW > 0 {
			limit = c.connectors[req.ConnectorId-1].limitW
		}
		c.mu.Unlock()
		if limit <= 0 {
			reply(v16.GetCompositeScheduleConf{Status: "Rejected"})
			return
		}
		now := time.Now().UTC()
		dur := req.Duration
		reply(v16.GetCompositeScheduleConf{Status: "Accepted", ConnectorId: &req.ConnectorId, ScheduleStart: &now,
			ChargingSchedule: &v16.ChargingSchedule{Duration: &dur, ChargingRateUnit: "W",
				ChargingSchedulePeriod: []v16.ChargingSchedulePeriod{{StartPeriod: 0, Limit: limit}}}})

	case "ChangeAvailability":
		var req v16.ChangeAvailabilityReq
		if !decode(&req) {
			return
		}
		inoperative := req.Type == "Inoperative"
		status := "Accepted"
		var idle []*Connector
		c.mu.Lock()
		for _, conn := range c.connectors {
			if req.ConnectorId == 0 || conn.ID == req.ConnectorId {
				conn.unavailable = inoperative
				if conn.busy {
					status = "Scheduled"
				} else if conn.fault == "" {
					idle = append(idle, conn)
				}
			}
		}
		c.mu.Unlock()
		reply(v16.StatusConf{Status: status})
		for _, conn := range idle {
			if inoperative {
				c.setStatus(ctx, conn, v16.StatusUnavailable)
			} else {
				c.setStatus(ctx, conn, v16.StatusAvailable)
			}
		}

	case "ClearCache":
		reply(v16.StatusConf{Status: "Accepted"})
	case "GetLocalListVersion":
		reply(v16.GetLocalListVersionConf{ListVersion: 0})
	case "DataTransfer":
		reply(v16.DataTransferConf{Status: "UnknownVendorId"})
	default:
		fail(ocpp.ErrNotImplemented, "action "+msg.Action+" is not implemented by the virtual charger")
	}
}

func (c *Charger) limitFromSchedule(s v16.ChargingSchedule) float64 {
	if len(s.ChargingSchedulePeriod) == 0 {
		return 0
	}
	period := s.ChargingSchedulePeriod[0]
	if s.ChargingRateUnit == "A" {
		phases := c.p.Phases
		if period.NumberPhases != nil {
			phases = *period.NumberPhases
		}
		return period.Limit * c.p.Voltage * float64(phases)
	}
	return period.Limit
}

func (c *Charger) triggerMeterValues() {
	c.mu.Lock()
	type active struct {
		conn *Connector
		tx   *Transaction
	}
	var list []active
	for _, conn := range c.connectors {
		if conn.tx != nil {
			list = append(list, active{conn, conn.tx})
		}
	}
	c.mu.Unlock()
	for _, a := range list {
		c.mu.Lock()
		p := c.powerLocked(a.conn)
		c.mu.Unlock()
		c.sendMeterValues(c.lifetime(), a.conn, a.tx, p, time.Now())
	}
}

var readonlyKeys = map[string]bool{"NumberOfConnectors": true, "SupportedFeatureProfiles": true}

func (c *Charger) configLocked() map[string]string {
	cfg := map[string]string{
		"HeartbeatInterval":        strconv.Itoa(int(c.heartbeat / time.Second)),
		"MeterValueSampleInterval": strconv.Itoa(int(c.meterInterval / time.Second)),
		"WebSocketPingInterval":    strconv.Itoa(int(c.p.PingInterval / time.Second)),
		"NumberOfConnectors":       strconv.Itoa(len(c.connectors)),
		"SupportedFeatureProfiles": "Core,LocalAuthListManagement,RemoteTrigger,SmartCharging",
	}
	for k, v := range c.config {
		cfg[k] = v
	}
	return cfg
}

func (c *Charger) getConfiguration(keys []string) v16.GetConfigurationConf {
	c.mu.Lock()
	cfg := c.configLocked()
	c.mu.Unlock()
	var conf v16.GetConfigurationConf
	if len(keys) == 0 {
		for k := range cfg {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		v, ok := cfg[k]
		if !ok {
			conf.UnknownKey = append(conf.UnknownKey, k)
			continue
		}
		val := v
		conf.ConfigurationKey = append(conf.ConfigurationKey, v16.KeyValue{Key: k, Readonly: readonlyKeys[k], Value: &val})
	}
	return conf
}

func (c *Charger) changeConfiguration(key, value string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if readonlyKeys[key] {
		return "Rejected"
	}
	if _, ok := c.configLocked()[key]; !ok {
		return "NotSupported"
	}
	switch key {
	case "HeartbeatInterval", "MeterValueSampleInterval":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return "Rejected"
		}
		if key == "HeartbeatInterval" {
			c.heartbeat = time.Duration(n) * time.Second
		} else {
			c.meterInterval = time.Duration(n) * time.Second
		}
	case "WebSocketPingInterval":
		return "RebootRequired"
	default:
		c.config[key] = value
	}
	c.events.add("configuration_changed", key+"="+value)
	return "Accepted"
}
