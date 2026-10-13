package charger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/dbqm45/ev-testing/internal/metrics"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
)

// Connector is one outlet of a charger.
type Connector struct {
	ID          int
	status      string
	errorCode   string
	vendorError string
	fault       string
	unavailable bool
	busy        bool // a session owns the connector
	tx          *Transaction
	energyWh    float64
	soc         float64
	suspended   bool
	limitW      float64
	stop        chan string
	done        chan struct{}
}

// Transaction is an ongoing charging transaction. ID is 0 while the
// StartTransaction is still queued offline.
type Transaction struct {
	ID         int
	LocalID    int
	IDTag      string
	Started    time.Time
	MeterStart int
}

// SessionOptions control a locally started charging session.
type SessionOptions struct {
	ConnectorID int           // 0 = first available connector
	IDTag       string        // empty = charger default tag
	Duration    time.Duration // 0 = until stopped
	StartSoC    float64       // initial EV state of charge, percent
}

// ConnectorStatus is a read-only view of a connector.
type ConnectorStatus struct {
	ID            int     `json:"id"`
	Status        string  `json:"status"`
	ErrorCode     string  `json:"error_code"`
	TransactionID int     `json:"transaction_id,omitempty"`
	EnergyWh      float64 `json:"energy_wh"`
	SoC           float64 `json:"soc"`
	LimitW        float64 `json:"limit_w,omitempty"`
}

// Connectors returns the status of all connectors.
func (c *Charger) Connectors() []ConnectorStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]ConnectorStatus, len(c.connectors))
	for i, conn := range c.connectors {
		out[i] = ConnectorStatus{ID: conn.ID, Status: conn.status, ErrorCode: conn.errorCode,
			EnergyWh: conn.energyWh, SoC: conn.soc, LimitW: conn.limitW}
		if conn.tx != nil {
			out[i].TransactionID = conn.tx.ID
		}
	}
	return out
}

// HasStatus reports whether any connector is in the given status.
func (c *Charger) HasStatus(status string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, conn := range c.connectors {
		if conn.status == status {
			return true
		}
	}
	return false
}

// Charging reports whether a transaction is running.
func (c *Charger) Charging() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, conn := range c.connectors {
		if conn.tx != nil {
			return true
		}
	}
	return false
}

// Faulted reports whether a hardware fault is active.
func (c *Charger) Faulted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.anyFaultLocked()
}

func (c *Charger) anyFaultLocked() bool {
	for _, conn := range c.connectors {
		if conn.fault != "" {
			return true
		}
	}
	return false
}

// StartSession plugs in an EV and presents an RFID tag.
func (c *Charger) StartSession(o SessionOptions) error {
	c.mu.Lock()
	conn := c.pickConnectorLocked(o.ConnectorID)
	if conn == nil {
		c.mu.Unlock()
		return ErrNoConnector
	}
	c.claimLocked(conn)
	c.mu.Unlock()
	if o.IDTag == "" {
		o.IDTag = c.opts.IDTag
	}
	go c.runSession(conn, o, false)
	return nil
}

func (c *Charger) pickConnectorLocked(id int) *Connector {
	for _, conn := range c.connectors {
		if (id == 0 || conn.ID == id) && !conn.busy && conn.fault == "" && !conn.unavailable {
			return conn
		}
	}
	return nil
}

func (c *Charger) claimLocked(conn *Connector) {
	conn.busy = true
	conn.stop = make(chan string, 1)
	conn.done = make(chan struct{})
	conn.suspended = false
}

// StopSession ends running sessions (connector 0 = all) as if the driver
// stopped charging.
func (c *Charger) StopSession(connectorID int) int {
	return len(c.stopWhere(func(conn *Connector) bool { return connectorID == 0 || conn.ID == connectorID }, "Local"))
}

func (c *Charger) stopAll(reason string) []chan struct{} {
	return c.stopWhere(func(*Connector) bool { return true }, reason)
}

func (c *Charger) stopWhere(match func(*Connector) bool, reason string) []chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	var waits []chan struct{}
	for _, conn := range c.connectors {
		if conn.busy && match(conn) {
			select {
			case conn.stop <- reason:
			default:
			}
			waits = append(waits, conn.done)
		}
	}
	return waits
}

// SuspendEV makes the vehicles pause charging (SuspendedEV).
func (c *Charger) SuspendEV(suspend bool) {
	ctx := c.lifetime()
	c.mu.Lock()
	var changed []*Connector
	for _, conn := range c.connectors {
		if conn.tx != nil && conn.suspended != suspend && conn.fault == "" {
			conn.suspended = suspend
			changed = append(changed, conn)
		}
	}
	c.mu.Unlock()
	for _, conn := range changed {
		if suspend {
			c.setStatus(ctx, conn, v16.StatusSuspendedEV)
		} else {
			c.setStatus(ctx, conn, v16.StatusCharging)
		}
	}
}

func (c *Charger) setStatus(ctx context.Context, conn *Connector, status string) {
	c.mu.Lock()
	if conn.status == status {
		c.mu.Unlock()
		return
	}
	conn.status = status
	c.mu.Unlock()
	c.event("status:"+status, fmt.Sprintf("connector %d", conn.ID))
	if c.Online() {
		c.sendStatus(ctx, conn.ID)
	}
}

func (c *Charger) runSession(conn *Connector, o SessionOptions, remote bool) {
	ctx := c.lifetime()
	defer close(conn.done)
	plugged := time.Now()
	c.mu.Lock()
	if o.StartSoC > 0 {
		conn.soc = o.StartSoC
	} else {
		conn.soc = 10 + rand.Float64()*50
	}
	c.mu.Unlock()
	c.setStatus(ctx, conn, v16.StatusPreparing)

	if !remote || *c.p.AuthorizeRemoteTx {
		var conf v16.AuthorizeConf
		err := c.doCall(ctx, "Authorize", &v16.AuthorizeReq{IdTag: o.IDTag}, &conf)
		switch {
		case err == nil && conf.IdTagInfo.Status == v16.AuthAccepted:
			c.event("authorize_accepted", o.IDTag)
		case err == nil:
			c.event("authorize_rejected", fmt.Sprintf("%s: %s", o.IDTag, conf.IdTagInfo.Status))
			c.hub.Inc(metrics.SessionsRejected, 1)
			c.endSession(ctx, conn)
			return
		case (errors.Is(err, ErrOffline) || errors.Is(err, ErrTimeout) || errors.Is(err, ErrConnLost)) && *c.p.LocalAuthorizeOffline:
			c.event("authorize_offline", "accepted locally: "+err.Error())
		default:
			c.event("authorize_failed", err.Error())
			c.hub.Inc(metrics.SessionsFailed, 1)
			c.endSession(ctx, conn)
			return
		}
	}

	c.mu.Lock()
	c.nextLocalTx++
	tx := &Transaction{LocalID: c.nextLocalTx, IDTag: o.IDTag, Started: time.Now(), MeterStart: int(conn.energyWh)}
	c.mu.Unlock()
	startReq := &v16.StartTransactionReq{ConnectorId: conn.ID, IdTag: tx.IDTag, MeterStart: tx.MeterStart, Timestamp: tx.Started.UTC()}
	var conf v16.StartTransactionConf
	err := c.txCall(ctx, "StartTransaction", func() any { return startReq }, &conf, func(raw json.RawMessage) {
		var late v16.StartTransactionConf
		if json.Unmarshal(raw, &late) == nil {
			c.mu.Lock()
			tx.ID = late.TransactionId
			c.mu.Unlock()
			c.event("tx_confirmed", fmt.Sprintf("offline transaction got id %d", late.TransactionId))
		}
	})
	switch {
	case err == nil:
		c.mu.Lock()
		tx.ID = conf.TransactionId
		c.mu.Unlock()
		if conf.IdTagInfo.Status != v16.AuthAccepted {
			c.event("tx_rejected", conf.IdTagInfo.Status)
			c.hub.Inc(metrics.SessionsRejected, 1)
			c.stopTransaction(ctx, conn, tx, "DeAuthorized")
			c.endSession(ctx, conn)
			return
		}
	case errors.Is(err, ErrQueued) && *c.p.LocalAuthorizeOffline:
		c.event("tx_started_offline", "StartTransaction queued")
	default:
		if errors.Is(err, ErrQueued) {
			err = ErrOffline
		}
		c.event("tx_start_failed", err.Error())
		c.hub.Inc(metrics.SessionsFailed, 1)
		c.endSession(ctx, conn)
		return
	}
	c.mu.Lock()
	conn.tx = tx
	c.mu.Unlock()
	c.hub.Inc(metrics.SessionsStarted, 1)
	c.hub.ObserveSessionStart(time.Since(plugged))
	c.event("tx_started", fmt.Sprintf("connector %d, transaction %d", conn.ID, tx.ID))
	c.setStatus(ctx, conn, v16.StatusCharging)

	reason := c.chargeLoop(ctx, conn, tx, o.Duration)
	c.stopTransaction(ctx, conn, tx, reason)
	c.hub.Inc(metrics.SessionsCompleted, 1)
	c.endSession(ctx, conn)
}

func (c *Charger) chargeLoop(ctx context.Context, conn *Connector, tx *Transaction, maxDur time.Duration) string {
	c.mu.Lock()
	interval := c.meterInterval
	c.mu.Unlock()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var deadline <-chan time.Time
	if maxDur > 0 {
		t := time.NewTimer(maxDur)
		defer t.Stop()
		deadline = t.C
	}
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return "Other"
		case r := <-conn.stop:
			return r
		case <-deadline:
			return "Local"
		case now := <-ticker.C:
			dt := now.Sub(last)
			last = now
			c.mu.Lock()
			power := c.powerLocked(conn)
			conn.energyWh += power * dt.Hours()
			conn.soc += power * dt.Hours() / c.p.EVBatteryWh * 100
			full := conn.soc >= 100 && !conn.suspended
			if conn.soc >= 100 {
				conn.soc = 100
				conn.suspended = true
			}
			c.mu.Unlock()
			if full {
				c.setStatus(ctx, conn, v16.StatusSuspendedEV)
			}
			c.sendMeterValues(ctx, conn, tx, power, now)
		}
	}
}

// powerLocked returns the current charging power in W.
func (c *Charger) powerLocked(conn *Connector) float64 {
	if conn.suspended || conn.fault != "" {
		return 0
	}
	p := c.p.MaxPowerW
	if conn.limitW > 0 && conn.limitW < p {
		p = conn.limitW
	}
	if c.limitW > 0 && c.limitW < p {
		p = c.limitW
	}
	// Vehicles never draw exactly the offered power.
	return p * (0.93 + rand.Float64()*0.05)
}

func (c *Charger) sendMeterValues(ctx context.Context, conn *Connector, tx *Transaction, power float64, at time.Time) {
	c.mu.Lock()
	energy, soc := conn.energyWh, conn.soc
	c.mu.Unlock()
	mv := v16.MeterValue{Timestamp: at.UTC(), SampledValue: []v16.SampledValue{
		{Value: strconv.FormatFloat(energy, 'f', 0, 64), Measurand: "Energy.Active.Import.Register", Unit: "Wh", Context: "Sample.Periodic"},
		{Value: strconv.FormatFloat(power, 'f', 0, 64), Measurand: "Power.Active.Import", Unit: "W", Context: "Sample.Periodic"},
		{Value: strconv.FormatFloat(soc, 'f', 0, 64), Measurand: "SoC", Unit: "Percent", Context: "Sample.Periodic"},
	}}
	err := c.txCall(ctx, "MeterValues", func() any {
		c.mu.Lock()
		id := tx.ID
		c.mu.Unlock()
		if id == 0 {
			return nil
		}
		return &v16.MeterValuesReq{ConnectorId: conn.ID, TransactionId: &id, MeterValue: []v16.MeterValue{mv}}
	}, nil, nil)
	if err == nil {
		c.event("meter_values_ok", fmt.Sprintf("%.0f Wh, %.0f W", energy, power))
	}
}

func (c *Charger) stopTransaction(ctx context.Context, conn *Connector, tx *Transaction, reason string) {
	c.mu.Lock()
	faulted := conn.fault != ""
	meterStop := int(conn.energyWh)
	c.mu.Unlock()
	if !faulted {
		c.setStatus(ctx, conn, v16.StatusFinishing)
	}
	stopAt := time.Now().UTC()
	err := c.txCall(ctx, "StopTransaction", func() any {
		c.mu.Lock()
		id := tx.ID
		c.mu.Unlock()
		if id == 0 {
			return nil
		}
		return &v16.StopTransactionReq{TransactionId: id, IdTag: tx.IDTag, MeterStop: meterStop, Timestamp: stopAt, Reason: reason}
	}, nil, nil)
	detail := fmt.Sprintf("transaction %d, reason %s", tx.ID, reason)
	if err != nil {
		detail += " (" + err.Error() + ")"
	}
	c.event("tx_stopped", detail)
}

func (c *Charger) endSession(ctx context.Context, conn *Connector) {
	c.mu.Lock()
	conn.tx = nil
	conn.suspended = false
	faulted, unavailable := conn.fault != "", conn.unavailable
	c.mu.Unlock()
	if !faulted {
		// The driver needs a moment to unplug.
		select {
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
		}
		if unavailable {
			c.setStatus(ctx, conn, v16.StatusUnavailable)
		} else {
			c.setStatus(ctx, conn, v16.StatusAvailable)
		}
	}
	c.mu.Lock()
	conn.busy = false
	c.mu.Unlock()
}

// Hardware faults that can be injected, mapped to OCPP 1.6 error codes.
var faults = map[string]struct{ code, vendor, stopReason string }{
	"overtemperature":  {v16.ErrHighTemperature, "", "Other"},
	"ground_fault":     {v16.ErrGroundFailure, "", "Other"},
	"overcurrent":      {v16.ErrOverCurrentFailure, "", "Other"},
	"overvoltage":      {v16.ErrOverVoltage, "", "Other"},
	"undervoltage":     {v16.ErrUnderVoltage, "", "Other"},
	"connector_lock":   {v16.ErrConnectorLockFailure, "", "Other"},
	"emergency_stop":   {v16.ErrOtherError, "EmergencyStop", "EmergencyStop"},
	"meter_failure":    {v16.ErrPowerMeterFailure, "", "Other"},
	"relay_failure":    {v16.ErrPowerSwitchFailure, "RelayWelded", "Other"},
	"cp_error":         {v16.ErrOtherError, "ControlPilotError", "Other"},
	"ev_communication": {v16.ErrEVCommunicationError, "", "EVDisconnected"},
	"reader_failure":   {v16.ErrReaderFailure, "", "Other"},
	"internal_error":   {v16.ErrInternalError, "", "Other"},
}

// FaultKinds lists injectable hardware faults.
func FaultKinds() []string {
	out := make([]string, 0, len(faults))
	for k := range faults {
		out = append(out, k)
	}
	return out
}

// InjectFault puts connectors (0 = all) into Faulted state and aborts
// running transactions.
func (c *Charger) InjectFault(kind string, connectorID int) error {
	f, ok := faults[kind]
	if !ok {
		return fmt.Errorf("unknown fault %q", kind)
	}
	ctx := c.lifetime()
	c.hub.Inc(metrics.FaultsInjected, 1)
	c.event("fault:"+kind, f.code)
	var affected []*Connector
	c.mu.Lock()
	for _, conn := range c.connectors {
		if connectorID == 0 || conn.ID == connectorID {
			conn.fault, conn.errorCode, conn.vendorError = kind, f.code, f.vendor
			affected = append(affected, conn)
			if conn.busy {
				select {
				case conn.stop <- f.stopReason:
				default:
				}
			}
		}
	}
	c.mu.Unlock()
	for _, conn := range affected {
		c.setStatus(ctx, conn, v16.StatusFaulted)
	}
	return nil
}

// ClearFault clears hardware faults on all connectors.
func (c *Charger) ClearFault() {
	ctx := c.lifetime()
	var cleared []*Connector
	c.mu.Lock()
	for _, conn := range c.connectors {
		if conn.fault != "" {
			conn.fault, conn.errorCode, conn.vendorError = "", v16.ErrNoError, ""
			cleared = append(cleared, conn)
		}
	}
	c.mu.Unlock()
	if len(cleared) > 0 {
		c.event("fault_cleared", "")
	}
	for _, conn := range cleared {
		c.mu.Lock()
		busy := conn.busy
		c.mu.Unlock()
		if !busy {
			c.setStatus(ctx, conn, v16.StatusAvailable)
		}
	}
}
