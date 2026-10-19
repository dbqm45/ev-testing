package charger

import (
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

// handleCall answers a CALL initiated by the Central System. Every command
// is recorded as "received:<Action>" (the action name on the wire) and the
// common ones additionally as a protocol independent "command:<name>"
// event, so scenarios work with every OCPP version.
func (c *Charger) handleCall(ws *websocket.Conn, msg *ocpp.Message) {
	c.hub.Inc(metrics.CommandsReceived, 1)
	c.event("received:"+msg.Action, string(msg.Payload))
	ad := c.adapter()
	ad.handle(c, msg, &responder{c: c, msg: msg, ad: ad, ws: ws})
}

// --- protocol independent command implementations ---

// remoteStart claims a connector for a remotely started session. The
// returned start function begins the session; call it after the answer has
// been sent so the CPMS sees the confirmation before the transaction.
func (c *Charger) remoteStart(connectorID int, idTag string, limitW float64, remoteStartID *int) (start func(), ok bool) {
	c.event("command:remote_start", idTag)
	c.mu.Lock()
	conn := c.pickConnectorLocked(connectorID)
	if conn != nil {
		c.claimLocked(conn)
		if limitW > 0 {
			conn.limitW = limitW
		}
	}
	c.mu.Unlock()
	if conn == nil {
		return nil, false
	}
	o := SessionOptions{ConnectorID: conn.ID, IDTag: idTag, remoteStartID: remoteStartID}
	return func() { go c.runSession(conn, o, true) }, true
}

// remoteStop ends the transaction with the given id.
func (c *Charger) remoteStop(txID string) bool {
	c.event("command:remote_stop", txID)
	return len(c.stopWhere(func(conn *Connector) bool { return conn.tx != nil && conn.tx.ID == txID }, "Remote")) > 0
}

// remoteReset reboots the charger shortly after the answer left.
func (c *Charger) remoteReset(kind string) {
	c.event("command:reset", kind)
	go func() {
		time.Sleep(200 * time.Millisecond) // let the confirmation leave
		c.reboot(kind, "RemoteReset")
	}()
}

// Results of unlock.
const (
	unlockOK      = "Unlocked"
	unlockFailed  = "UnlockFailed"
	unlockUnknown = "UnknownConnector"
	unlockOngoing = "OngoingAuthorizedTransaction"
)

// unlock releases the cable of a connector. With stopTx a running session
// is ended first (OCPP 1.6); otherwise a running transaction prevents the
// unlock (OCPP 2.0.1).
func (c *Charger) unlock(connectorID int, stopTx bool) string {
	c.event("command:unlock", strconv.Itoa(connectorID))
	c.mu.Lock()
	if connectorID < 1 || connectorID > len(c.connectors) {
		c.mu.Unlock()
		return unlockUnknown
	}
	conn := c.connectors[connectorID-1]
	fault, tx := conn.fault, conn.tx
	c.mu.Unlock()
	switch {
	case fault == "connector_lock":
		return unlockFailed
	case tx != nil && !stopTx:
		return unlockOngoing
	}
	c.stopWhere(func(conn *Connector) bool { return conn.ID == connectorID }, "UnlockCommand")
	return unlockOK
}

// setChargingLimit applies a charging profile limit to a connector (0 = the
// whole charger). txProfile profiles require a running transaction.
func (c *Charger) setChargingLimit(connectorID int, txProfile bool, limitW float64) bool {
	c.event("command:charging_profile", fmt.Sprintf("connector %d, %.0f W", connectorID, limitW))
	c.mu.Lock()
	ok := true
	switch {
	case connectorID == 0:
		c.limitW = limitW
	case connectorID < 0 || connectorID > len(c.connectors):
		ok = false
	case txProfile && c.connectors[connectorID-1].tx == nil:
		ok = false
	default:
		c.connectors[connectorID-1].limitW = limitW
	}
	c.mu.Unlock()
	if ok {
		c.event("charging_profile_applied", fmt.Sprintf("connector %d limited to %.0f W", connectorID, limitW))
	}
	return ok
}

// clearChargingLimits removes all charging profiles. It reports whether any
// profile was installed.
func (c *Charger) clearChargingLimits() bool {
	c.event("command:clear_charging_profile", "")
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
	}
	return had
}

// compositeLimit returns the effective limit of a connector in W (0 = none).
func (c *Charger) compositeLimit(connectorID int) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	limit := c.limitW
	if connectorID >= 1 && connectorID <= len(c.connectors) && c.connectors[connectorID-1].limitW > 0 {
		limit = c.connectors[connectorID-1].limitW
	}
	return limit
}

// limitW converts a schedule period limit into W.
func (c *Charger) limitInW(unit string, limit float64, phases *int) float64 {
	if unit == "A" {
		n := c.p.Phases
		if phases != nil {
			n = *phases
		}
		return limit * c.p.Voltage * float64(n)
	}
	return limit
}

// changeAvailability switches connectors (0 = all) between operative and
// inoperative. It answers "Scheduled" when a session delays the change.
func (c *Charger) changeAvailability(connectorID int, inoperative bool) string {
	c.event("command:availability", fmt.Sprintf("connector %d inoperative=%v", connectorID, inoperative))
	status := "Accepted"
	var idle []*Connector
	c.mu.Lock()
	for _, conn := range c.connectors {
		if connectorID == 0 || conn.ID == connectorID {
			conn.unavailable = inoperative
			if conn.busy {
				status = "Scheduled"
			} else if conn.fault == "" {
				idle = append(idle, conn)
			}
		}
	}
	c.mu.Unlock()
	go func() {
		ctx := c.lifetime()
		time.Sleep(50 * time.Millisecond) // after the answer
		for _, conn := range idle {
			if inoperative {
				c.setStatus(ctx, conn, v16.StatusUnavailable)
			} else {
				c.setStatus(ctx, conn, v16.StatusAvailable)
			}
		}
	}()
	return status
}

// trigger sends a message requested by TriggerMessage. Message names are
// protocol independent: BootNotification, Heartbeat, StatusNotification,
// MeterValues.
func (c *Charger) trigger(message string) bool {
	c.event("command:trigger", message)
	switch message {
	case "BootNotification", "Heartbeat", "StatusNotification":
		go func() {
			time.Sleep(50 * time.Millisecond)
			c.Send(c.lifetime(), message)
		}()
		return true
	case "FirmwareStatusNotification":
		go func() {
			time.Sleep(50 * time.Millisecond)
			status, id := c.FirmwareStatus()
			c.sendFirmwareStatus(c.lifetime(), status, id)
		}()
		return true
	case "MeterValues":
		go func() {
			time.Sleep(50 * time.Millisecond)
			c.triggerMeterValues()
		}()
		return true
	}
	return false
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

// --- configuration (OCPP 1.6 keys; OCPP 2.0.1 variables map onto them) ---

var readonlyKeys = map[string]bool{"NumberOfConnectors": true, "SupportedFeatureProfiles": true, "SecurityProfile": true}

func (c *Charger) configLocked() map[string]string {
	cfg := map[string]string{
		"HeartbeatInterval":        strconv.Itoa(int(c.heartbeat / time.Second)),
		"MeterValueSampleInterval": strconv.Itoa(int(c.meterInterval / time.Second)),
		"WebSocketPingInterval":    strconv.Itoa(int(c.p.PingInterval / time.Second)),
		"NumberOfConnectors":       strconv.Itoa(len(c.connectors)),
		"SupportedFeatureProfiles": "Core,FirmwareManagement,LocalAuthListManagement,RemoteTrigger,SmartCharging",
		"SecurityProfile":          strconv.Itoa(c.opts.Security.Profile),
	}
	for k, v := range c.config {
		cfg[k] = v
	}
	return cfg
}

// configValue returns a configuration key.
func (c *Charger) configValue(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.configLocked()[key]
	return v, ok
}

// changeConfiguration returns Accepted, Rejected, RebootRequired or
// NotSupported (unknown key).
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
