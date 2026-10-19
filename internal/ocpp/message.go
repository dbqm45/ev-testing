// Package ocpp implements OCPP-J RPC framing (CALL / CALLRESULT / CALLERROR)
// shared by all protocol versions.
package ocpp

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Message type numbers defined by OCPP-J.
const (
	TypeCall       = 2
	TypeCallResult = 3
	TypeCallError  = 4
)

// CALLERROR codes defined by OCPP-J 1.6 (section 4.2.3). The misspelling of
// "Occurence" is part of the specification.
const (
	ErrNotImplemented               = "NotImplemented"
	ErrNotSupported                 = "NotSupported"
	ErrInternalError                = "InternalError"
	ErrProtocolError                = "ProtocolError"
	ErrSecurityError                = "SecurityError"
	ErrFormationViolation           = "FormationViolation"
	ErrPropertyConstraintViolation  = "PropertyConstraintViolation"
	ErrOccurenceConstraintViolation = "OccurenceConstraintViolation"
	ErrTypeConstraintViolation      = "TypeConstraintViolation"
	ErrGenericError                 = "GenericError"
)

// CALLERROR codes renamed or added by OCPP 2.0.1 (OCPP-J 2.0.1 section 4.3).
const (
	ErrFormatViolation               = "FormatViolation"
	ErrOccurrenceConstraintViolation = "OccurrenceConstraintViolation"
	ErrMessageTypeNotSupported       = "MessageTypeNotSupported"
	ErrRpcFrameworkError             = "RpcFrameworkError"
)

// Message is a decoded OCPP-J frame.
type Message struct {
	Type             int
	ID               string
	Action           string          // CALL only
	Payload          json.RawMessage // CALL and CALLRESULT
	ErrorCode        string          // CALLERROR only
	ErrorDescription string          // CALLERROR only
}

// Parse decodes a raw OCPP-J frame. When the frame is malformed but the
// message ID could be read, the partially decoded message is returned along
// with the error so the receiver can answer with a CALLERROR.
func Parse(data []byte) (*Message, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("frame is not a JSON array: %w", err)
	}
	if len(raw) < 3 {
		return nil, errors.New("frame has fewer than 3 elements")
	}
	m := &Message{}
	if err := json.Unmarshal(raw[0], &m.Type); err != nil {
		return nil, fmt.Errorf("invalid message type: %w", err)
	}
	if err := json.Unmarshal(raw[1], &m.ID); err != nil {
		return nil, fmt.Errorf("invalid message id: %w", err)
	}
	switch m.Type {
	case TypeCall:
		if len(raw) != 4 {
			return m, errors.New("CALL must have exactly 4 elements")
		}
		if err := json.Unmarshal(raw[2], &m.Action); err != nil {
			return m, fmt.Errorf("invalid action: %w", err)
		}
		m.Payload = raw[3]
	case TypeCallResult:
		m.Payload = raw[2]
	case TypeCallError:
		if len(raw) < 4 {
			return m, errors.New("CALLERROR must have at least 4 elements")
		}
		if err := json.Unmarshal(raw[2], &m.ErrorCode); err != nil {
			return m, fmt.Errorf("invalid error code: %w", err)
		}
		_ = json.Unmarshal(raw[3], &m.ErrorDescription)
	default:
		return m, fmt.Errorf("unknown message type %d", m.Type)
	}
	return m, nil
}

// Call encodes a CALL frame.
func Call(id, action string, payload any) ([]byte, error) {
	return json.Marshal([]any{TypeCall, id, action, orEmpty(payload)})
}

// Result encodes a CALLRESULT frame.
func Result(id string, payload any) ([]byte, error) {
	return json.Marshal([]any{TypeCallResult, id, orEmpty(payload)})
}

// Error encodes a CALLERROR frame.
func Error(id, code, description string) ([]byte, error) {
	return json.Marshal([]any{TypeCallError, id, code, description, struct{}{}})
}

func orEmpty(p any) any {
	if p == nil {
		return struct{}{}
	}
	return p
}

// CallError is returned to callers when the peer answered with a CALLERROR.
type CallError struct {
	Code        string
	Description string
}

func (e *CallError) Error() string {
	if e.Description == "" {
		return "CALLERROR " + e.Code
	}
	return fmt.Sprintf("CALLERROR %s: %s", e.Code, e.Description)
}
