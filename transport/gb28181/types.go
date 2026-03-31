package gb28181

import (
	"strconv"
	"strings"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type DialogState struct {
	CallID         string
	LocalURI       string
	RemoteURI      string
	ContactURI     string
	LocalTag       string
	RemoteTag      string
	RemoteTarget   string
	Transport      string
	SubscriptionID string
	NextLocalCSeq  int
	InviteCSeq     int
}

type PeerState struct {
	DeviceID                string
	RemoteAddr              string
	CallbackAddr            string
	Transport               string
	LastRegisterAt          time.Time
	RegisterExpiresAt       time.Time
	LastRegisterChallengeAt time.Time
	LastRegisterChallenge   RegisterChallenge
	LastKeepaliveAt         time.Time
	LastKeepaliveStatus     string
	LastCatalogNotifyAt     time.Time
	SubscribedAt            time.Time
	SubscriptionExpiresAt   time.Time
	LastError               string
	SupportsFragmentation   bool
	SupportsBodyGzip        bool
	MaxInlineResponseBody   int64
	MaxRequestBody          int64
	SubscribeDialog         DialogState
}

type CatalogSubscription struct {
	DeviceID       string
	SubscriptionID string
	Dialog         DialogState
	ExpiresAt      time.Time
	LastRefreshAt  time.Time
}

type RemoteCatalogResource struct {
	PeerDeviceID string    `json:"peer_device_id"`
	ResourceCode string    `json:"resource_code"`
	Name         string    `json:"name,omitempty"`
	MethodList   string    `json:"method_list,omitempty"`
	ResponseMode string    `json:"response_mode,omitempty"`
	RelatedCode  string    `json:"related_code,omitempty"`
	PublishedAt  time.Time `json:"published_at"`
}

type ReverseProxyIntent struct {
	IntentID           string    `json:"intent_id"`
	PeerDeviceID       string    `json:"peer_device_id"`
	ResourceCode       string    `json:"resource_code"`
	RequestID          string    `json:"request_id,omitempty"`
	Method             string    `json:"method,omitempty"`
	RequestPath        string    `json:"request_path,omitempty"`
	PendingWindow      int       `json:"pending_window_ms,omitempty"`
	State              string    `json:"state,omitempty"`
	InviteStatus       string    `json:"invite_status,omitempty"`
	InviteRequestedAt  time.Time `json:"invite_requested_at,omitempty"`
	InviteAckedAt      time.Time `json:"invite_acked_at,omitempty"`
	PullRequestedAt    time.Time `json:"pull_requested_at,omitempty"`
	PulledAt           time.Time `json:"pulled_at,omitempty"`
	ResponseReadyAt    time.Time `json:"response_ready_at,omitempty"`
	CompletedAt        time.Time `json:"completed_at,omitempty"`
	ExpiresAt          time.Time `json:"expires_at,omitempty"`
	ResponseStatusCode int       `json:"response_status_code,omitempty"`
	ResponseReason     string    `json:"response_reason,omitempty"`
	ResponseBodyBytes  int64     `json:"response_body_bytes,omitempty"`
	LastError          string    `json:"last_error,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type PendingReverseRequest struct {
	IntentID           string                         `json:"intent_id"`
	RequestID          string                         `json:"request_id"`
	PeerDeviceID       string                         `json:"peer_device_id"`
	ResourceCode       string                         `json:"resource_code"`
	Controls           []gb28181profile.DeviceControl `json:"controls"`
	RequestDigest      string                         `json:"request_digest,omitempty"`
	ControlCount       int                            `json:"control_count"`
	PulledCount        int                            `json:"pulled_count"`
	Status             string                         `json:"status,omitempty"`
	ResponseStatusCode int                            `json:"response_status_code,omitempty"`
	ResponseReason     string                         `json:"response_reason,omitempty"`
	CreatedAt          time.Time                      `json:"created_at"`
	UpdatedAt          time.Time                      `json:"updated_at"`
	ExpiresAt          time.Time                      `json:"expires_at,omitempty"`
	LastPulledAt       time.Time                      `json:"last_pulled_at,omitempty"`
	CompletedAt        time.Time                      `json:"completed_at,omitempty"`
}

type ReverseProxyResult struct {
	IntentID        string    `json:"intent_id"`
	RequestID       string    `json:"request_id"`
	PeerDeviceID    string    `json:"peer_device_id,omitempty"`
	ResourceCode    string    `json:"resource_code,omitempty"`
	StatusCode      int       `json:"status_code,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	BodyContentType string    `json:"body_content_type,omitempty"`
	BodyLength      int64     `json:"body_length,omitempty"`
	ReceivedAt      time.Time `json:"received_at"`
	CompletedAt     time.Time `json:"completed_at"`
}

type LocalNode struct {
	NodeID            string
	DeviceID          string
	SIPIP             string
	SIPPort           int
	Transport         string
	ContactHost       string
	ContactPort       int
	DisplayName       string
	PreferredTag      string
	RegisterAuthRealm string
	ServerHeader      string
}

type ConfiguredPeer struct {
	NodeID               string
	DeviceID             string
	RemoteAddr           string
	CallbackAddr         string
	Transport            string
	RegisterAuthUsername string
	RegisterAuthPassword string
	RegisterAuthRealm    string
	RegisterChallenge    RegisterChallenge
	Description          string
}

type RegisterChallenge struct {
	Realm     string
	Nonce     string
	Algorithm string
	QOP       string
	Opaque    string
}

type PendingInvite struct {
	CallID       string
	RequestID    string
	IntentID     string
	DeviceID     string
	LocalURI     string
	RemoteURI    string
	ContactURI   string
	LocalTag     string
	RemoteTag    string
	RemoteTarget string
	Transport    string
	CSeq         int
	CreatedAt    time.Time
}

type FragmentationConfig struct {
	SIPMessageBudgetBytes int
	EnvelopeReserveBytes  int
	TargetRawChunkBytes   int
	MaxBodyBytes          int
	MaxChunks             int
	EnableGzip            bool
	GzipMinPayloadBytes   int
	ReassemblyTTL         time.Duration
	MaxActiveRequests     int
	MaxFragmentBytes      int64
}

type FragmentPlan struct {
	Mode          string
	Control       gb28181profile.DeviceControl
	EncodedBody   []byte
	Start         gb28181profile.DeviceControl
	Chunks        []gb28181profile.DeviceControl
	Commit        gb28181profile.DeviceControl
	ChunkPayloads [][]byte
}

type RequestFragmentState struct {
	RequestID          string           `json:"request_id"`
	PayloadLength      int64            `json:"payload_length"`
	ChunkTotal         int              `json:"chunk_total"`
	PayloadSHA256      string           `json:"payload_sha256,omitempty"`
	PayloadEncoding    string           `json:"payload_encoding,omitempty"`
	Chunks             map[int][]byte   `json:"chunks,omitempty"`
	FECEnabled         bool             `json:"fec_enabled,omitempty"`
	FECDataShards      int              `json:"fec_data_shards,omitempty"`
	FECParityShards    int              `json:"fec_parity_shards,omitempty"`
	FECProtectedChunks int              `json:"fec_protected_chunks,omitempty"`
	ParityGroups       map[int][][]byte `json:"parity_groups,omitempty"`
	Received           int64            `json:"received"`
	StoredBytes        int64            `json:"stored_bytes"`
	Duplicates         int              `json:"duplicates"`
	LastChunkIndex     int              `json:"last_chunk_index"`
	Committed          bool             `json:"committed"`
	CreatedAt          time.Time        `json:"created_at"`
	UpdatedAt          time.Time        `json:"updated_at"`
}

type FragmentStoreStats struct {
	ActiveRequests int    `json:"active_requests"`
	FragmentBytes  int64  `json:"fragment_bytes"`
	Rejections     uint64 `json:"rejections"`
	Evictions      uint64 `json:"evictions"`
}

type EffectiveResiliencePolicy struct {
	Mode                      string `json:"mode,omitempty"`
	Severity                  string `json:"severity,omitempty"`
	MaxHintsPerTxn            int    `json:"max_hints_per_txn"`
	MaxReplayChunksPerTxn     int    `json:"max_replay_chunks_per_txn"`
	MaxRoundsPerTxn           int    `json:"max_rounds_per_txn"`
	ReverseMaxPullsPerRequest int    `json:"reverse_max_pulls_per_request"`
	FECEnabled                bool   `json:"fec_enabled"`
	TargetRawChunkBytes       int    `json:"target_raw_chunk_bytes,omitempty"`
	InlineMessageBudgetBytes  int    `json:"inline_message_budget_bytes,omitempty"`
}

type AdaptiveResilienceWindow struct {
	WindowStart           time.Time `json:"window_start,omitempty"`
	WindowEnd             time.Time `json:"window_end,omitempty"`
	FragmentGapDelta      uint64    `json:"fragment_gap_delta"`
	MissingChunkDelta     uint64    `json:"missing_chunk_delta"`
	RepairFailureDelta    uint64    `json:"repair_failure_delta"`
	RepairHintDelta       uint64    `json:"repair_hint_delta"`
	ReplaySuppressedDelta uint64    `json:"replay_suppressed_delta"`
	ReversePendingPeak    int       `json:"reverse_pending_peak"`
	ActiveTransactionPeak int       `json:"active_transaction_peak"`
	ReverseResultPeak     int       `json:"reverse_result_peak"`
}

type GovernanceAlert struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Value   int64  `json:"value,omitempty"`
}

type ResilienceGovernanceSnapshot struct {
	GeneratedAt            time.Time                 `json:"generated_at"`
	Mode                   string                    `json:"mode"`
	Severity               string                    `json:"severity"`
	EffectivePolicy        EffectiveResiliencePolicy `json:"effective_policy"`
	AdaptiveWindow         AdaptiveResilienceWindow  `json:"adaptive_window"`
	Alerts                 []GovernanceAlert         `json:"alerts,omitempty"`
	Reliability            ReliabilitySnapshot       `json:"reliability"`
	PendingReverseTotal    int                       `json:"pending_reverse_total"`
	ReverseResultTotal     int                       `json:"reverse_result_total"`
	ActiveTransactionTotal int                       `json:"active_transaction_total"`
}

type ReverseProxyOperation struct {
	OperationID  string                 `json:"operation_id"`
	IntentID     string                 `json:"intent_id,omitempty"`
	RequestID    string                 `json:"request_id,omitempty"`
	PeerDeviceID string                 `json:"peer_device_id,omitempty"`
	ResourceCode string                 `json:"resource_code,omitempty"`
	State        string                 `json:"state,omitempty"`
	Done         bool                   `json:"done"`
	HTTPStatus   int                    `json:"http_status,omitempty"`
	Reason       string                 `json:"reason,omitempty"`
	TraceID      string                 `json:"trace_id,omitempty"`
	Intent       *ReverseProxyIntent    `json:"intent,omitempty"`
	Pending      *PendingReverseRequest `json:"pending,omitempty"`
	Result       *ReverseProxyResult    `json:"result,omitempty"`
}

type TraceBundle struct {
	LookupKey          string                    `json:"lookup_key"`
	Operation          *ReverseProxyOperation    `json:"operation,omitempty"`
	Transaction        *TunnelTransaction        `json:"transaction,omitempty"`
	ResponsePlanCached bool                      `json:"response_plan_cached"`
	RepairPlanPending  bool                      `json:"repair_plan_pending"`
	RemoteCatalog      *RemoteCatalogResource    `json:"remote_catalog,omitempty"`
	GovernanceSeverity string                    `json:"governance_severity,omitempty"`
	EffectivePolicy    EffectiveResiliencePolicy `json:"effective_policy"`
}

type ServiceConfig struct {
	KeepaliveTTL                time.Duration
	SubscriptionTTL             time.Duration
	RegisterExpires             time.Duration
	RegisterRenewBefore         time.Duration
	HeartbeatInterval           time.Duration
	RequestInitiator            string
	Fragmentation               FragmentationConfig
	MaxResponseWaiters          int
	MaxResponsePlans            int
	RepairFeedbackEnabled       bool
	RepairMaxHintsPerTxn        int
	RepairMaxReplayChunksPerTxn int
	RepairMaxRoundsPerTxn       int
	RepairAdaptiveBudget        bool
	RepairRoundBackoff          time.Duration
	ReverseRequestTTL           time.Duration
	ReverseResultTTL            time.Duration
	ReverseMaxPullsPerRequest   int
	AutoReverseInvite           bool
	FECEnabled                  bool
	FECDataShards               int
	FECParityShards             int
	AdaptiveWindow              time.Duration
	AdaptiveFragmentFloorBytes  int
	RuntimeStatePath            string
	AuthToken                   string
}

func (p *PeerState) Clone() *PeerState {
	if p == nil {
		return nil
	}
	out := *p
	return &out
}

func (c *CatalogSubscription) Clone() *CatalogSubscription {
	if c == nil {
		return nil
	}
	out := *c
	return &out
}

func trim(value string) string { return strings.TrimSpace(value) }

func lowerOrDefault(value, fallback string) string {
	if trimmed := strings.TrimSpace(strings.ToLower(value)); trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(strings.ToLower(fallback))
}

func itoa(value int) string { return strconv.Itoa(value) }

func (r RemoteCatalogResource) Clone() RemoteCatalogResource { return r }
func (r ReverseProxyIntent) Clone() ReverseProxyIntent       { return r }
func (r ReverseProxyResult) Clone() ReverseProxyResult       { return r }
func (r PendingReverseRequest) Clone() PendingReverseRequest {
	out := r
	if len(r.Controls) > 0 {
		out.Controls = append([]gb28181profile.DeviceControl(nil), r.Controls...)
	}
	return out
}
