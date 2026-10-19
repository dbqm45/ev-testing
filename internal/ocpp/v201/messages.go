// Package v201 contains the OCPP 2.0.1 message payloads used by the virtual
// charging station and the mock CSMS. Only the subset needed for the core,
// transaction, remote control, smart charging and device model use cases is
// modelled.
package v201

import "time"

// Protocol is the WebSocket subprotocol name of OCPP 2.0.1.
const Protocol = "ocpp2.0.1"

// RegistrationStatusEnumType (BootNotificationResponse).
const (
	RegistrationAccepted = "Accepted"
	RegistrationPending  = "Pending"
	RegistrationRejected = "Rejected"
)

// AuthorizationStatusEnumType (IdTokenInfo).
const (
	AuthAccepted     = "Accepted"
	AuthBlocked      = "Blocked"
	AuthExpired      = "Expired"
	AuthInvalid      = "Invalid"
	AuthUnknown      = "Unknown"
	AuthConcurrentTx = "ConcurrentTx"
)

// ConnectorStatusEnumType (StatusNotificationRequest).
const (
	ConnectorAvailable   = "Available"
	ConnectorOccupied    = "Occupied"
	ConnectorReserved    = "Reserved"
	ConnectorUnavailable = "Unavailable"
	ConnectorFaulted     = "Faulted"
)

// TransactionEventEnumType.
const (
	EventStarted = "Started"
	EventUpdated = "Updated"
	EventEnded   = "Ended"
)

// ChargingStateEnumType.
const (
	ChargingStateCharging      = "Charging"
	ChargingStateEVConnected   = "EVConnected"
	ChargingStateSuspendedEV   = "SuspendedEV"
	ChargingStateSuspendedEVSE = "SuspendedEVSE"
	ChargingStateIdle          = "Idle"
)

type Modem struct {
	Iccid string `json:"iccid,omitempty"`
	Imsi  string `json:"imsi,omitempty"`
}

type ChargingStation struct {
	SerialNumber    string `json:"serialNumber,omitempty"`
	Model           string `json:"model"`
	VendorName      string `json:"vendorName"`
	FirmwareVersion string `json:"firmwareVersion,omitempty"`
	Modem           *Modem `json:"modem,omitempty"`
}

type BootNotificationRequest struct {
	ChargingStation ChargingStation `json:"chargingStation"`
	Reason          string          `json:"reason"` // PowerUp | RemoteReset | ScheduledReset | Triggered | ...
}

type StatusInfo struct {
	ReasonCode     string `json:"reasonCode"`
	AdditionalInfo string `json:"additionalInfo,omitempty"`
}

type BootNotificationResponse struct {
	CurrentTime time.Time   `json:"currentTime"`
	Interval    int         `json:"interval"`
	Status      string      `json:"status"`
	StatusInfo  *StatusInfo `json:"statusInfo,omitempty"`
}

type HeartbeatRequest struct{}

type HeartbeatResponse struct {
	CurrentTime time.Time `json:"currentTime"`
}

type StatusNotificationRequest struct {
	Timestamp       time.Time `json:"timestamp"`
	ConnectorStatus string    `json:"connectorStatus"`
	EvseId          int       `json:"evseId"`
	ConnectorId     int       `json:"connectorId"`
}

type StatusNotificationResponse struct{}

type IdToken struct {
	IdToken string `json:"idToken"`
	Type    string `json:"type"` // Central | ISO14443 | ISO15693 | KeyCode | Local | MacAddress | NoAuthorization | eMAID
}

type IdTokenInfo struct {
	Status              string     `json:"status"`
	CacheExpiryDateTime *time.Time `json:"cacheExpiryDateTime,omitempty"`
	ChargingPriority    *int       `json:"chargingPriority,omitempty"`
}

type AuthorizeRequest struct {
	IdToken IdToken `json:"idToken"`
}

type AuthorizeResponse struct {
	IdTokenInfo IdTokenInfo `json:"idTokenInfo"`
}

type EVSE struct {
	Id          int  `json:"id"`
	ConnectorId *int `json:"connectorId,omitempty"`
}

type SampledValue struct {
	Value         float64        `json:"value"`
	Context       string         `json:"context,omitempty"`
	Measurand     string         `json:"measurand,omitempty"`
	Phase         string         `json:"phase,omitempty"`
	Location      string         `json:"location,omitempty"`
	UnitOfMeasure *UnitOfMeasure `json:"unitOfMeasure,omitempty"`
}

type UnitOfMeasure struct {
	Unit       string `json:"unit,omitempty"`
	Multiplier int    `json:"multiplier,omitempty"`
}

type MeterValue struct {
	Timestamp    time.Time      `json:"timestamp"`
	SampledValue []SampledValue `json:"sampledValue"`
}

type Transaction struct {
	TransactionId     string `json:"transactionId"`
	ChargingState     string `json:"chargingState,omitempty"`
	TimeSpentCharging *int   `json:"timeSpentCharging,omitempty"`
	StoppedReason     string `json:"stoppedReason,omitempty"`
	RemoteStartId     *int   `json:"remoteStartId,omitempty"`
}

type TransactionEventRequest struct {
	EventType          string       `json:"eventType"`
	Timestamp          time.Time    `json:"timestamp"`
	TriggerReason      string       `json:"triggerReason"`
	SeqNo              int          `json:"seqNo"`
	Offline            bool         `json:"offline,omitempty"`
	NumberOfPhasesUsed *int         `json:"numberOfPhasesUsed,omitempty"`
	TransactionInfo    Transaction  `json:"transactionInfo"`
	IdToken            *IdToken     `json:"idToken,omitempty"`
	Evse               *EVSE        `json:"evse,omitempty"`
	MeterValue         []MeterValue `json:"meterValue,omitempty"`
}

type TransactionEventResponse struct {
	TotalCost        *float64     `json:"totalCost,omitempty"`
	ChargingPriority *int         `json:"chargingPriority,omitempty"`
	IdTokenInfo      *IdTokenInfo `json:"idTokenInfo,omitempty"`
}

type MeterValuesRequest struct {
	EvseId     int          `json:"evseId"`
	MeterValue []MeterValue `json:"meterValue"`
}

type MeterValuesResponse struct{}

type Component struct {
	Name     string `json:"name"`
	Instance string `json:"instance,omitempty"`
	Evse     *EVSE  `json:"evse,omitempty"`
}

type Variable struct {
	Name     string `json:"name"`
	Instance string `json:"instance,omitempty"`
}

type EventData struct {
	EventId               int       `json:"eventId"`
	Timestamp             time.Time `json:"timestamp"`
	Trigger               string    `json:"trigger"` // Alerting | Delta | Periodic
	ActualValue           string    `json:"actualValue"`
	TechCode              string    `json:"techCode,omitempty"`
	TechInfo              string    `json:"techInfo,omitempty"`
	Cleared               bool      `json:"cleared,omitempty"`
	EventNotificationType string    `json:"eventNotificationType"`
	Component             Component `json:"component"`
	Variable              Variable  `json:"variable"`
}

type NotifyEventRequest struct {
	GeneratedAt time.Time   `json:"generatedAt"`
	Tbc         bool        `json:"tbc,omitempty"`
	SeqNo       int         `json:"seqNo"`
	EventData   []EventData `json:"eventData"`
}

type NotifyEventResponse struct{}

type DataTransferRequest struct {
	MessageId string `json:"messageId,omitempty"`
	Data      any    `json:"data,omitempty"`
	VendorId  string `json:"vendorId"`
}

type DataTransferResponse struct {
	Status string `json:"status"`
	Data   any    `json:"data,omitempty"`
}

// --- CSMS initiated ---

// StatusResponse is the common "status only" response.
type StatusResponse struct {
	Status     string      `json:"status"`
	StatusInfo *StatusInfo `json:"statusInfo,omitempty"`
}

type RequestStartTransactionRequest struct {
	EvseId          *int             `json:"evseId,omitempty"`
	RemoteStartId   int              `json:"remoteStartId"`
	IdToken         IdToken          `json:"idToken"`
	ChargingProfile *ChargingProfile `json:"chargingProfile,omitempty"`
	GroupIdToken    *IdToken         `json:"groupIdToken,omitempty"`
}

type RequestStartTransactionResponse struct {
	Status        string `json:"status"`
	TransactionId string `json:"transactionId,omitempty"`
}

type RequestStopTransactionRequest struct {
	TransactionId string `json:"transactionId"`
}

type ResetRequest struct {
	Type   string `json:"type"` // Immediate | OnIdle
	EvseId *int   `json:"evseId,omitempty"`
}

type UnlockConnectorRequest struct {
	EvseId      int `json:"evseId"`
	ConnectorId int `json:"connectorId"`
}

type TriggerMessageRequest struct {
	RequestedMessage string `json:"requestedMessage"`
	Evse             *EVSE  `json:"evse,omitempty"`
}

type ChargingSchedulePeriod struct {
	StartPeriod  int     `json:"startPeriod"`
	Limit        float64 `json:"limit"`
	NumberPhases *int    `json:"numberPhases,omitempty"`
}

type ChargingSchedule struct {
	Id                     int                      `json:"id"`
	StartSchedule          *time.Time               `json:"startSchedule,omitempty"`
	Duration               *int                     `json:"duration,omitempty"`
	ChargingRateUnit       string                   `json:"chargingRateUnit"` // A | W
	MinChargingRate        *float64                 `json:"minChargingRate,omitempty"`
	ChargingSchedulePeriod []ChargingSchedulePeriod `json:"chargingSchedulePeriod"`
}

type ChargingProfile struct {
	Id                     int                `json:"id"`
	StackLevel             int                `json:"stackLevel"`
	ChargingProfilePurpose string             `json:"chargingProfilePurpose"` // ChargingStationMaxProfile | TxDefaultProfile | TxProfile | ChargingStationExternalConstraints
	ChargingProfileKind    string             `json:"chargingProfileKind"`    // Absolute | Recurring | Relative
	RecurrencyKind         string             `json:"recurrencyKind,omitempty"`
	ValidFrom              *time.Time         `json:"validFrom,omitempty"`
	ValidTo                *time.Time         `json:"validTo,omitempty"`
	TransactionId          string             `json:"transactionId,omitempty"`
	ChargingSchedule       []ChargingSchedule `json:"chargingSchedule"`
}

type SetChargingProfileRequest struct {
	EvseId          int             `json:"evseId"`
	ChargingProfile ChargingProfile `json:"chargingProfile"`
}

type ClearChargingProfileRequest struct {
	ChargingProfileId *int `json:"chargingProfileId,omitempty"`
}

type GetCompositeScheduleRequest struct {
	Duration         int    `json:"duration"`
	ChargingRateUnit string `json:"chargingRateUnit,omitempty"`
	EvseId           int    `json:"evseId"`
}

type CompositeSchedule struct {
	EvseId                 int                      `json:"evseId"`
	Duration               int                      `json:"duration"`
	ScheduleStart          time.Time                `json:"scheduleStart"`
	ChargingRateUnit       string                   `json:"chargingRateUnit"`
	ChargingSchedulePeriod []ChargingSchedulePeriod `json:"chargingSchedulePeriod"`
}

type GetCompositeScheduleResponse struct {
	Status   string             `json:"status"`
	Schedule *CompositeSchedule `json:"schedule,omitempty"`
}

type ChangeAvailabilityRequest struct {
	OperationalStatus string `json:"operationalStatus"` // Inoperative | Operative
	Evse              *EVSE  `json:"evse,omitempty"`
}

type GetVariableData struct {
	AttributeType string    `json:"attributeType,omitempty"`
	Component     Component `json:"component"`
	Variable      Variable  `json:"variable"`
}

type GetVariablesRequest struct {
	GetVariableData []GetVariableData `json:"getVariableData"`
}

type GetVariableResult struct {
	AttributeStatus string    `json:"attributeStatus"` // Accepted | Rejected | UnknownComponent | UnknownVariable | NotSupportedAttributeType
	AttributeType   string    `json:"attributeType,omitempty"`
	AttributeValue  *string   `json:"attributeValue,omitempty"`
	Component       Component `json:"component"`
	Variable        Variable  `json:"variable"`
}

type GetVariablesResponse struct {
	GetVariableResult []GetVariableResult `json:"getVariableResult"`
}

type SetVariableData struct {
	AttributeType  string    `json:"attributeType,omitempty"`
	AttributeValue string    `json:"attributeValue"`
	Component      Component `json:"component"`
	Variable       Variable  `json:"variable"`
}

type SetVariablesRequest struct {
	SetVariableData []SetVariableData `json:"setVariableData"`
}

type SetVariableResult struct {
	AttributeType   string    `json:"attributeType,omitempty"`
	AttributeStatus string    `json:"attributeStatus"` // Accepted | Rejected | UnknownComponent | UnknownVariable | NotSupportedAttributeType | RebootRequired
	Component       Component `json:"component"`
	Variable        Variable  `json:"variable"`
}

type SetVariablesResponse struct {
	SetVariableResult []SetVariableResult `json:"setVariableResult"`
}

// --- Firmware ---

type Firmware struct {
	Location           string     `json:"location"`
	RetrieveDateTime   time.Time  `json:"retrieveDateTime"`
	InstallDateTime    *time.Time `json:"installDateTime,omitempty"`
	SigningCertificate string     `json:"signingCertificate,omitempty"`
	Signature          string     `json:"signature,omitempty"`
}

type UpdateFirmwareRequest struct {
	Retries       *int     `json:"retries,omitempty"`
	RetryInterval *int     `json:"retryInterval,omitempty"`
	RequestId     int      `json:"requestId"`
	Firmware      Firmware `json:"firmware"`
}

type FirmwareStatusNotificationRequest struct {
	Status    string `json:"status"`
	RequestId *int   `json:"requestId,omitempty"`
}

type SecurityEventNotificationRequest struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	TechInfo  string    `json:"techInfo,omitempty"`
}

// --- Device model reports ---

// ReportBaseEnumType values (GetBaseReportRequest).
const (
	ReportConfigurationInventory = "ConfigurationInventory"
	ReportFullInventory          = "FullInventory"
	ReportSummaryInventory       = "SummaryInventory"
)

type GetBaseReportRequest struct {
	RequestId  int    `json:"requestId"`
	ReportBase string `json:"reportBase"`
}

type ComponentVariable struct {
	Component Component `json:"component"`
	Variable  *Variable `json:"variable,omitempty"`
}

type GetReportRequest struct {
	RequestId         int                 `json:"requestId"`
	ComponentCriteria []string            `json:"componentCriteria,omitempty"` // Active | Available | Enabled | Problem
	ComponentVariable []ComponentVariable `json:"componentVariable,omitempty"`
}

type VariableAttribute struct {
	Type       string  `json:"type,omitempty"` // Actual | Target | MinSet | MaxSet
	Value      *string `json:"value,omitempty"`
	Mutability string  `json:"mutability,omitempty"` // ReadOnly | WriteOnly | ReadWrite
	Persistent bool    `json:"persistent"`
	Constant   bool    `json:"constant"`
}

type VariableCharacteristics struct {
	Unit               string   `json:"unit,omitempty"`
	DataType           string   `json:"dataType"` // string | decimal | integer | dateTime | boolean | OptionList | SequenceList | MemberList
	MaxLimit           *float64 `json:"maxLimit,omitempty"`
	ValuesList         string   `json:"valuesList,omitempty"`
	SupportsMonitoring bool     `json:"supportsMonitoring"`
}

type ReportData struct {
	Component               Component                `json:"component"`
	Variable                Variable                 `json:"variable"`
	VariableAttribute       []VariableAttribute      `json:"variableAttribute"`
	VariableCharacteristics *VariableCharacteristics `json:"variableCharacteristics,omitempty"`
}

type NotifyReportRequest struct {
	RequestId   int          `json:"requestId"`
	GeneratedAt time.Time    `json:"generatedAt"`
	Tbc         bool         `json:"tbc,omitempty"`
	SeqNo       int          `json:"seqNo"`
	ReportData  []ReportData `json:"reportData,omitempty"`
}

type NotifyReportResponse struct{}

type GetLocalListVersionResponse struct {
	VersionNumber int `json:"versionNumber"`
}

// Required lists mandatory payload fields of Charging Station initiated
// requests, used by the mock CSMS to answer malformed requests with
// OccurrenceConstraintViolation.
var Required = map[string][]string{
	"BootNotification":           {"chargingStation", "reason"},
	"Heartbeat":                  {},
	"StatusNotification":         {"timestamp", "connectorStatus", "evseId", "connectorId"},
	"Authorize":                  {"idToken"},
	"TransactionEvent":           {"eventType", "timestamp", "triggerReason", "seqNo", "transactionInfo"},
	"MeterValues":                {"evseId", "meterValue"},
	"NotifyEvent":                {"generatedAt", "seqNo", "eventData"},
	"DataTransfer":               {"vendorId"},
	"FirmwareStatusNotification": {"status"},
	"LogStatusNotification":      {"status"},
	"SecurityEventNotification":  {"type", "timestamp"},
	"NotifyReport":               {"requestId", "generatedAt", "seqNo"},
}

// GetToken returns the token value (empty for a nil token).
func (t *IdToken) GetToken() string {
	if t == nil {
		return ""
	}
	return t.IdToken
}
