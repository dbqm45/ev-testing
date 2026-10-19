package charger

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/dbqm45/ev-testing/internal/ocpp"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
	v201 "github.com/dbqm45/ev-testing/internal/ocpp/v201"
)

// Protocol selection values accepted by Options.Protocol, fleet targets and
// charger profiles.
const (
	ProtocolOCPP16  = v16.Protocol
	ProtocolOCPP201 = v201.Protocol
	// ProtocolAuto offers every supported version during the WebSocket
	// handshake (newest first) and speaks whatever the CPMS selects.
	ProtocolAuto = "auto"
)

// Offer returns the WebSocket subprotocols a charger configured with
// protocol offers to the CPMS, in order of preference. An empty value means
// OCPP 1.6J.
func Offer(protocol string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "", "ocpp1.6", "1.6", "ocpp16":
		return []string{v16.Protocol}, nil
	case "ocpp2.0.1", "2.0.1", "ocpp201":
		return []string{v201.Protocol}, nil
	case ProtocolAuto:
		return []string{v201.Protocol, v16.Protocol}, nil
	}
	return nil, fmt.Errorf("unsupported protocol %q (supported: %s, %s, %s)", protocol, v16.Protocol, v201.Protocol, ProtocolAuto)
}

// adapter translates the charger's protocol independent behaviour into the
// messages of one OCPP version. The charger model (connectors, sessions,
// faults, smart charging limits) is shared; connector statuses are kept in
// OCPP 1.6 vocabulary internally and mapped by the adapter.
type adapter interface {
	name() string
	// formatError is the CALLERROR code for an unparsable message.
	formatError() string

	boot(ctx context.Context, c *Charger, reason string) (status string, interval int, err error)
	heartbeat(ctx context.Context, c *Charger) error
	// status reports a connector (0 = whole charger) status. force sends it
	// even when the CPMS already knows it.
	status(ctx context.Context, c *Charger, connectorID int, force bool)
	authorize(ctx context.Context, c *Charger, idTag string) (string, error)
	// startTx reports a new transaction. It returns the authorization
	// status, or ErrQueued when the message waits in the offline queue.
	startTx(ctx context.Context, c *Charger, conn *Connector, tx *Transaction) (string, error)
	meterValues(ctx context.Context, c *Charger, conn *Connector, tx *Transaction, s meterSample) error
	// chargingState reports a change of the charging state of a running
	// transaction (internal status Charging / SuspendedEV / SuspendedEVSE).
	chargingState(ctx context.Context, c *Charger, conn *Connector, tx *Transaction, status string)
	stopTx(ctx context.Context, c *Charger, conn *Connector, tx *Transaction, s meterSample, reason string) error
	dataTransfer(ctx context.Context, c *Charger) (string, error)
	// firmwareStatus sends FirmwareStatusNotification (statuses the version
	// does not know are skipped).
	firmwareStatus(ctx context.Context, c *Charger, status string, requestID int) error

	// handle answers a CALL initiated by the CPMS.
	handle(c *Charger, msg *ocpp.Message, r *responder)
	// invalidPayload is a transaction message with a wrongly typed field,
	// used by the invalid_payload probe.
	invalidPayload() (action string, payload any)
}

// meterSample is one reading of a connector's meter.
type meterSample struct {
	at       time.Time
	energyWh float64
	powerW   float64
	soc      float64
	context  string // Sample.Periodic | Transaction.Begin | Transaction.End | Trigger
}

func adapterFor(subprotocol string) adapter {
	if subprotocol == v201.Protocol {
		return proto201{}
	}
	return proto16{}
}

type adapterBox struct{ a adapter }

// adapter returns the protocol spoken on the current (or last) connection.
func (c *Charger) adapter() adapter { return c.proto.Load().a }

// Protocol returns the OCPP version negotiated on the current or last
// connection, or the preferred one before the first connection.
func (c *Charger) Protocol() string { return c.adapter().name() }

// ProtocolSetting returns the configured protocol selection (ocpp1.6,
// ocpp2.0.1 or auto).
func (c *Charger) ProtocolSetting() string {
	if len(c.offer) > 1 {
		return ProtocolAuto
	}
	return c.offer[0]
}

// responder answers one CPMS initiated CALL.
type responder struct {
	c   *Charger
	msg *ocpp.Message
	ad  adapter
	ws  *websocket.Conn
}

func (r *responder) reply(payload any) {
	frame, err := ocpp.Result(r.msg.ID, payload)
	if err == nil {
		_ = r.c.writeFrame(r.ws, frame)
	}
}

func (r *responder) fail(code, desc string) {
	frame, _ := ocpp.Error(r.msg.ID, code, desc)
	_ = r.c.writeFrame(r.ws, frame)
}

// decode unmarshals the request payload and answers with a format error when
// it does not fit.
func (r *responder) decode(v any) bool {
	if err := json.Unmarshal(r.msg.Payload, v); err != nil {
		r.fail(r.ad.formatError(), err.Error())
		return false
	}
	return true
}
