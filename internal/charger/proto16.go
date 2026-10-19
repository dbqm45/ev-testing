package charger

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/dbqm45/ev-testing/internal/ocpp"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
)

// proto16 speaks OCPP 1.6J.
type proto16 struct{}

func (proto16) name() string        { return v16.Protocol }
func (proto16) formatError() string { return ocpp.ErrFormationViolation }

func (proto16) boot(ctx context.Context, c *Charger, _ string) (string, int, error) {
	p := c.p
	req := &v16.BootNotificationReq{
		ChargePointVendor: p.Vendor, ChargePointModel: p.Model, FirmwareVersion: c.Firmware(),
		ChargePointSerialNumber: "SN-" + c.opts.ID, MeterType: "Virtual", MeterSerialNumber: "MTR-" + c.opts.ID,
	}
	var conf v16.BootNotificationConf
	err := c.doCall(ctx, "BootNotification", req, &conf)
	return conf.Status, conf.Interval, err
}

func (proto16) heartbeat(ctx context.Context, c *Charger) error {
	var conf v16.HeartbeatConf
	return c.doCall(ctx, "Heartbeat", &v16.HeartbeatReq{}, &conf)
}

func (proto16) status(ctx context.Context, c *Charger, connectorID int, _ bool) {
	req := &v16.StatusNotificationReq{ConnectorId: connectorID, ErrorCode: v16.ErrNoError, Status: v16.StatusAvailable}
	now := time.Now().UTC()
	req.Timestamp = &now
	c.mu.Lock()
	if connectorID > 0 {
		conn := c.connectors[connectorID-1]
		req.Status, req.ErrorCode, req.VendorErrorCode = conn.status, conn.errorCode, conn.vendorError
	} else if c.anyFaultLocked() {
		req.Status = v16.StatusFaulted
		req.ErrorCode = v16.ErrOtherError
	}
	c.mu.Unlock()
	_ = c.doCall(ctx, "StatusNotification", req, nil)
}

func (proto16) authorize(ctx context.Context, c *Charger, idTag string) (string, error) {
	var conf v16.AuthorizeConf
	err := c.doCall(ctx, "Authorize", &v16.AuthorizeReq{IdTag: idTag}, &conf)
	return conf.IdTagInfo.Status, err
}

func (proto16) startTx(ctx context.Context, c *Charger, conn *Connector, tx *Transaction) (string, error) {
	req := &v16.StartTransactionReq{ConnectorId: conn.ID, IdTag: tx.IDTag, MeterStart: tx.MeterStart, Timestamp: tx.Started.UTC()}
	var conf v16.StartTransactionConf
	err := c.txCall(ctx, "StartTransaction", false, func() any { return req }, &conf, func(raw json.RawMessage) {
		var late v16.StartTransactionConf
		if json.Unmarshal(raw, &late) == nil {
			c.mu.Lock()
			tx.ID = strconv.Itoa(late.TransactionId)
			c.mu.Unlock()
			c.event("tx_confirmed", fmt.Sprintf("offline transaction got id %d", late.TransactionId))
		}
	})
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	tx.ID = strconv.Itoa(conf.TransactionId)
	c.mu.Unlock()
	return conf.IdTagInfo.Status, nil
}

// txIDInt returns the CPMS assigned transaction id, 0 while unknown.
func txIDInt(c *Charger, tx *Transaction) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	id, _ := strconv.Atoi(tx.ID)
	return id
}

func (proto16) meterValues(ctx context.Context, c *Charger, conn *Connector, tx *Transaction, s meterSample) error {
	mv := v16.MeterValue{Timestamp: s.at, SampledValue: []v16.SampledValue{
		{Value: strconv.FormatFloat(s.energyWh, 'f', 0, 64), Measurand: "Energy.Active.Import.Register", Unit: "Wh", Context: s.context},
		{Value: strconv.FormatFloat(s.powerW, 'f', 0, 64), Measurand: "Power.Active.Import", Unit: "W", Context: s.context},
		{Value: strconv.FormatFloat(s.soc, 'f', 0, 64), Measurand: "SoC", Unit: "Percent", Context: s.context},
	}}
	return c.txCall(ctx, "MeterValues", true, func() any {
		id := txIDInt(c, tx)
		if id == 0 {
			return nil
		}
		return &v16.MeterValuesReq{ConnectorId: conn.ID, TransactionId: &id, MeterValue: []v16.MeterValue{mv}}
	}, nil, nil)
}

func (proto16) chargingState(context.Context, *Charger, *Connector, *Transaction, string) {
	// OCPP 1.6 reports charging state changes with StatusNotification only.
}

func (proto16) stopTx(ctx context.Context, c *Charger, _ *Connector, tx *Transaction, s meterSample, reason string) error {
	return c.txCall(ctx, "StopTransaction", false, func() any {
		id := txIDInt(c, tx)
		if id == 0 {
			return nil
		}
		return &v16.StopTransactionReq{TransactionId: id, IdTag: tx.IDTag, MeterStop: int(s.energyWh), Timestamp: s.at, Reason: reason}
	}, nil, nil)
}

func (proto16) dataTransfer(ctx context.Context, c *Charger) (string, error) {
	var conf v16.DataTransferConf
	err := c.doCall(ctx, "DataTransfer", &v16.DataTransferReq{VendorId: "evtest", MessageId: "ping"}, &conf)
	return conf.Status, err
}

func (proto16) firmwareStatus(ctx context.Context, c *Charger, status string, _ int) error {
	if !v16.FirmwareStatuses[status] {
		return nil // 2.0.1-only status (DownloadScheduled, InstallScheduled, InstallRebooting, InvalidSignature)
	}
	return c.doCall(ctx, "FirmwareStatusNotification", &v16.FirmwareStatusNotificationReq{Status: status}, nil)
}

func (proto16) invalidPayload() (string, any) {
	return "StartTransaction", map[string]any{"connectorId": "one"}
}

func (proto16) handle(c *Charger, msg *ocpp.Message, r *responder) {
	switch msg.Action {
	case "RemoteStartTransaction":
		var req v16.RemoteStartTransactionReq
		if !r.decode(&req) {
			return
		}
		id := 0
		if req.ConnectorId != nil {
			id = *req.ConnectorId
		}
		limit := 0.0
		if req.ChargingProfile != nil {
			limit = limitFromSchedule16(c, req.ChargingProfile.ChargingSchedule)
		}
		start, ok := c.remoteStart(id, req.IdTag, limit, nil)
		if !ok {
			r.reply(v16.StatusConf{Status: "Rejected"})
			return
		}
		r.reply(v16.StatusConf{Status: "Accepted"})
		start()

	case "RemoteStopTransaction":
		var req v16.RemoteStopTransactionReq
		if !r.decode(&req) {
			return
		}
		if !c.remoteStop(strconv.Itoa(req.TransactionId)) {
			r.reply(v16.StatusConf{Status: "Rejected"})
			return
		}
		r.reply(v16.StatusConf{Status: "Accepted"})

	case "Reset":
		var req v16.ResetReq
		if !r.decode(&req) {
			return
		}
		r.reply(v16.StatusConf{Status: "Accepted"})
		c.remoteReset(req.Type)

	case "UnlockConnector":
		var req v16.UnlockConnectorReq
		if !r.decode(&req) {
			return
		}
		switch c.unlock(req.ConnectorId, true) {
		case unlockUnknown:
			r.reply(v16.StatusConf{Status: "NotSupported"})
		case unlockFailed:
			r.reply(v16.StatusConf{Status: "UnlockFailed"})
		default:
			r.reply(v16.StatusConf{Status: "Unlocked"})
		}

	case "ChangeConfiguration":
		var req v16.ChangeConfigurationReq
		if !r.decode(&req) {
			return
		}
		if req.Key == "AuthorizationKey" {
			c.event("command:configuration", "AuthorizationKey=(hidden)")
			r.reply(v16.StatusConf{Status: c.setAuthorizationKey(req.Value)})
			return
		}
		c.event("command:configuration", req.Key+"="+req.Value)
		r.reply(v16.StatusConf{Status: c.changeConfiguration(req.Key, req.Value)})

	case "GetConfiguration":
		var req v16.GetConfigurationReq
		if !r.decode(&req) {
			return
		}
		r.reply(getConfiguration16(c, req.Key))

	case "TriggerMessage":
		var req v16.TriggerMessageReq
		if !r.decode(&req) {
			return
		}
		if c.trigger(req.RequestedMessage) {
			r.reply(v16.StatusConf{Status: "Accepted"})
		} else {
			r.reply(v16.StatusConf{Status: "NotImplemented"})
		}

	case "SetChargingProfile":
		var req v16.SetChargingProfileReq
		if !r.decode(&req) {
			return
		}
		limit := limitFromSchedule16(c, req.CsChargingProfiles.ChargingSchedule)
		if c.setChargingLimit(req.ConnectorId, req.CsChargingProfiles.ChargingProfilePurpose == "TxProfile", limit) {
			r.reply(v16.StatusConf{Status: "Accepted"})
		} else {
			r.reply(v16.StatusConf{Status: "Rejected"})
		}

	case "ClearChargingProfile":
		if c.clearChargingLimits() {
			r.reply(v16.StatusConf{Status: "Accepted"})
		} else {
			r.reply(v16.StatusConf{Status: "Unknown"})
		}

	case "GetCompositeSchedule":
		var req v16.GetCompositeScheduleReq
		if !r.decode(&req) {
			return
		}
		limit := c.compositeLimit(req.ConnectorId)
		if limit <= 0 {
			r.reply(v16.GetCompositeScheduleConf{Status: "Rejected"})
			return
		}
		now := time.Now().UTC()
		dur := req.Duration
		r.reply(v16.GetCompositeScheduleConf{Status: "Accepted", ConnectorId: &req.ConnectorId, ScheduleStart: &now,
			ChargingSchedule: &v16.ChargingSchedule{Duration: &dur, ChargingRateUnit: "W",
				ChargingSchedulePeriod: []v16.ChargingSchedulePeriod{{StartPeriod: 0, Limit: limit}}}})

	case "ChangeAvailability":
		var req v16.ChangeAvailabilityReq
		if !r.decode(&req) {
			return
		}
		r.reply(v16.StatusConf{Status: c.changeAvailability(req.ConnectorId, req.Type == "Inoperative")})

	case "UpdateFirmware":
		var req v16.UpdateFirmwareReq
		if !r.decode(&req) {
			return
		}
		c.event("command:update_firmware", req.Location)
		fr := FirmwareRequest{Location: req.Location, RetrieveAt: req.RetrieveDate}
		if req.Retries != nil {
			fr.Retries = *req.Retries
		}
		if req.RetryInterval != nil {
			fr.RetryInterval = time.Duration(*req.RetryInterval) * time.Second
		}
		r.reply(v16.UpdateFirmwareConf{})
		c.updateFirmware(fr)

	case "ClearCache":
		r.reply(v16.StatusConf{Status: "Accepted"})
	case "GetLocalListVersion":
		r.reply(v16.GetLocalListVersionConf{ListVersion: 0})
	case "DataTransfer":
		r.reply(v16.DataTransferConf{Status: "UnknownVendorId"})
	default:
		r.fail(ocpp.ErrNotImplemented, "action "+msg.Action+" is not implemented by the virtual charger")
	}
}

func limitFromSchedule16(c *Charger, s v16.ChargingSchedule) float64 {
	if len(s.ChargingSchedulePeriod) == 0 {
		return 0
	}
	period := s.ChargingSchedulePeriod[0]
	return c.limitInW(s.ChargingRateUnit, period.Limit, period.NumberPhases)
}

func getConfiguration16(c *Charger, keys []string) v16.GetConfigurationConf {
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
