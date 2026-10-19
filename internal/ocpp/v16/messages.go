// Package v16 contains OCPP 1.6J message payloads.
package v16

import "time"

// Protocol is the WebSocket subprotocol name of OCPP 1.6J.
const Protocol = "ocpp1.6"

// Registration status values (BootNotification.conf).
const (
	RegistrationAccepted = "Accepted"
	RegistrationPending  = "Pending"
	RegistrationRejected = "Rejected"
)

// Authorization status values (IdTagInfo).
const (
	AuthAccepted     = "Accepted"
	AuthBlocked      = "Blocked"
	AuthExpired      = "Expired"
	AuthInvalid      = "Invalid"
	AuthConcurrentTx = "ConcurrentTx"
)

// ChargePointStatus values (StatusNotification.req).
const (
	StatusAvailable     = "Available"
	StatusPreparing     = "Preparing"
	StatusCharging      = "Charging"
	StatusSuspendedEVSE = "SuspendedEVSE"
	StatusSuspendedEV   = "SuspendedEV"
	StatusFinishing     = "Finishing"
	StatusReserved      = "Reserved"
	StatusUnavailable   = "Unavailable"
	StatusFaulted       = "Faulted"
)

// ChargePointErrorCode values (StatusNotification.req).
const (
	ErrNoError              = "NoError"
	ErrConnectorLockFailure = "ConnectorLockFailure"
	ErrEVCommunicationError = "EVCommunicationError"
	ErrGroundFailure        = "GroundFailure"
	ErrHighTemperature      = "HighTemperature"
	ErrInternalError        = "InternalError"
	ErrOtherError           = "OtherError"
	ErrOverCurrentFailure   = "OverCurrentFailure"
	ErrOverVoltage          = "OverVoltage"
	ErrPowerMeterFailure    = "PowerMeterFailure"
	ErrPowerSwitchFailure   = "PowerSwitchFailure"
	ErrReaderFailure        = "ReaderFailure"
	ErrUnderVoltage         = "UnderVoltage"
)

type BootNotificationReq struct {
	ChargePointVendor       string `json:"chargePointVendor"`
	ChargePointModel        string `json:"chargePointModel"`
	ChargePointSerialNumber string `json:"chargePointSerialNumber,omitempty"`
	ChargeBoxSerialNumber   string `json:"chargeBoxSerialNumber,omitempty"`
	FirmwareVersion         string `json:"firmwareVersion,omitempty"`
	Iccid                   string `json:"iccid,omitempty"`
	Imsi                    string `json:"imsi,omitempty"`
	MeterType               string `json:"meterType,omitempty"`
	MeterSerialNumber       string `json:"meterSerialNumber,omitempty"`
}

type BootNotificationConf struct {
	Status      string    `json:"status"`
	CurrentTime time.Time `json:"currentTime"`
	Interval    int       `json:"interval"`
}

type HeartbeatReq struct{}

type HeartbeatConf struct {
	CurrentTime time.Time `json:"currentTime"`
}

type IdTagInfo struct {
	Status      string     `json:"status"`
	ExpiryDate  *time.Time `json:"expiryDate,omitempty"`
	ParentIdTag string     `json:"parentIdTag,omitempty"`
}

type AuthorizeReq struct {
	IdTag string `json:"idTag"`
}

type AuthorizeConf struct {
	IdTagInfo IdTagInfo `json:"idTagInfo"`
}

type StartTransactionReq struct {
	ConnectorId   int       `json:"connectorId"`
	IdTag         string    `json:"idTag"`
	MeterStart    int       `json:"meterStart"`
	ReservationId *int      `json:"reservationId,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
}

type StartTransactionConf struct {
	IdTagInfo     IdTagInfo `json:"idTagInfo"`
	TransactionId int       `json:"transactionId"`
}

type StopTransactionReq struct {
	IdTag           string       `json:"idTag,omitempty"`
	MeterStop       int          `json:"meterStop"`
	Timestamp       time.Time    `json:"timestamp"`
	TransactionId   int          `json:"transactionId"`
	Reason          string       `json:"reason,omitempty"`
	TransactionData []MeterValue `json:"transactionData,omitempty"`
}

type StopTransactionConf struct {
	IdTagInfo *IdTagInfo `json:"idTagInfo,omitempty"`
}

type SampledValue struct {
	Value     string `json:"value"`
	Context   string `json:"context,omitempty"`
	Format    string `json:"format,omitempty"`
	Measurand string `json:"measurand,omitempty"`
	Phase     string `json:"phase,omitempty"`
	Location  string `json:"location,omitempty"`
	Unit      string `json:"unit,omitempty"`
}

type MeterValue struct {
	Timestamp    time.Time      `json:"timestamp"`
	SampledValue []SampledValue `json:"sampledValue"`
}

type MeterValuesReq struct {
	ConnectorId   int          `json:"connectorId"`
	TransactionId *int         `json:"transactionId,omitempty"`
	MeterValue    []MeterValue `json:"meterValue"`
}

type MeterValuesConf struct{}

type StatusNotificationReq struct {
	ConnectorId     int        `json:"connectorId"`
	ErrorCode       string     `json:"errorCode"`
	Info            string     `json:"info,omitempty"`
	Status          string     `json:"status"`
	Timestamp       *time.Time `json:"timestamp,omitempty"`
	VendorId        string     `json:"vendorId,omitempty"`
	VendorErrorCode string     `json:"vendorErrorCode,omitempty"`
}

type StatusNotificationConf struct{}

type DataTransferReq struct {
	VendorId  string `json:"vendorId"`
	MessageId string `json:"messageId,omitempty"`
	Data      string `json:"data,omitempty"`
}

type DataTransferConf struct {
	Status string `json:"status"`
	Data   string `json:"data,omitempty"`
}

// --- Central System initiated ---

type RemoteStartTransactionReq struct {
	ConnectorId     *int             `json:"connectorId,omitempty"`
	IdTag           string           `json:"idTag"`
	ChargingProfile *ChargingProfile `json:"chargingProfile,omitempty"`
}

type RemoteStopTransactionReq struct {
	TransactionId int `json:"transactionId"`
}

// StatusConf is the common "status only" confirmation used by many
// Central System initiated messages.
type StatusConf struct {
	Status string `json:"status"`
}

type ResetReq struct {
	Type string `json:"type"` // Hard | Soft
}

type UnlockConnectorReq struct {
	ConnectorId int `json:"connectorId"`
}

type ChangeConfigurationReq struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type KeyValue struct {
	Key      string  `json:"key"`
	Readonly bool    `json:"readonly"`
	Value    *string `json:"value,omitempty"`
}

type GetConfigurationReq struct {
	Key []string `json:"key,omitempty"`
}

type GetConfigurationConf struct {
	ConfigurationKey []KeyValue `json:"configurationKey,omitempty"`
	UnknownKey       []string   `json:"unknownKey,omitempty"`
}

type TriggerMessageReq struct {
	RequestedMessage string `json:"requestedMessage"`
	ConnectorId      *int   `json:"connectorId,omitempty"`
}

type ChargingSchedulePeriod struct {
	StartPeriod  int     `json:"startPeriod"`
	Limit        float64 `json:"limit"`
	NumberPhases *int    `json:"numberPhases,omitempty"`
}

type ChargingSchedule struct {
	Duration               *int                     `json:"duration,omitempty"`
	StartSchedule          *time.Time               `json:"startSchedule,omitempty"`
	ChargingRateUnit       string                   `json:"chargingRateUnit"` // A | W
	ChargingSchedulePeriod []ChargingSchedulePeriod `json:"chargingSchedulePeriod"`
	MinChargingRate        *float64                 `json:"minChargingRate,omitempty"`
}

type ChargingProfile struct {
	ChargingProfileId      int              `json:"chargingProfileId"`
	TransactionId          *int             `json:"transactionId,omitempty"`
	StackLevel             int              `json:"stackLevel"`
	ChargingProfilePurpose string           `json:"chargingProfilePurpose"`
	ChargingProfileKind    string           `json:"chargingProfileKind"`
	RecurrencyKind         string           `json:"recurrencyKind,omitempty"`
	ValidFrom              *time.Time       `json:"validFrom,omitempty"`
	ValidTo                *time.Time       `json:"validTo,omitempty"`
	ChargingSchedule       ChargingSchedule `json:"chargingSchedule"`
}

type SetChargingProfileReq struct {
	ConnectorId        int             `json:"connectorId"`
	CsChargingProfiles ChargingProfile `json:"csChargingProfiles"`
}

type ClearChargingProfileReq struct {
	Id                     *int   `json:"id,omitempty"`
	ConnectorId            *int   `json:"connectorId,omitempty"`
	ChargingProfilePurpose string `json:"chargingProfilePurpose,omitempty"`
	StackLevel             *int   `json:"stackLevel,omitempty"`
}

type GetCompositeScheduleReq struct {
	ConnectorId      int    `json:"connectorId"`
	Duration         int    `json:"duration"`
	ChargingRateUnit string `json:"chargingRateUnit,omitempty"`
}

type GetCompositeScheduleConf struct {
	Status           string            `json:"status"`
	ConnectorId      *int              `json:"connectorId,omitempty"`
	ScheduleStart    *time.Time        `json:"scheduleStart,omitempty"`
	ChargingSchedule *ChargingSchedule `json:"chargingSchedule,omitempty"`
}

type ChangeAvailabilityReq struct {
	ConnectorId int    `json:"connectorId"`
	Type        string `json:"type"` // Inoperative | Operative
}

type GetLocalListVersionConf struct {
	ListVersion int `json:"listVersion"`
}

type UpdateFirmwareReq struct {
	Location      string    `json:"location"`
	RetrieveDate  time.Time `json:"retrieveDate"`
	Retries       *int      `json:"retries,omitempty"`
	RetryInterval *int      `json:"retryInterval,omitempty"`
}

type UpdateFirmwareConf struct{}

// FirmwareStatus values (FirmwareStatusNotification.req).
var FirmwareStatuses = map[string]bool{"Downloaded": true, "DownloadFailed": true, "Downloading": true, "Idle": true,
	"InstallationFailed": true, "Installing": true, "Installed": true}

type FirmwareStatusNotificationReq struct {
	Status string `json:"status"`
}

// SecurityEventNotificationReq is part of the OCPP 1.6 security extension.
type SecurityEventNotificationReq struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	TechInfo  string    `json:"techInfo,omitempty"`
}

// Required lists mandatory payload fields of Charge Point initiated requests.
// The mock Central System uses it to answer malformed requests with
// OccurenceConstraintViolation, as the specification requires.
var Required = map[string][]string{
	"BootNotification":              {"chargePointVendor", "chargePointModel"},
	"Heartbeat":                     {},
	"Authorize":                     {"idTag"},
	"StartTransaction":              {"connectorId", "idTag", "meterStart", "timestamp"},
	"StopTransaction":               {"meterStop", "timestamp", "transactionId"},
	"MeterValues":                   {"connectorId", "meterValue"},
	"StatusNotification":            {"connectorId", "errorCode", "status"},
	"DataTransfer":                  {"vendorId"},
	"DiagnosticsStatusNotification": {"status"},
	"FirmwareStatusNotification":    {"status"},
	"SecurityEventNotification":     {"type", "timestamp"},
}
