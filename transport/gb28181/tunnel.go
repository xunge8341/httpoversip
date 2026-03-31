package gb28181

const (
	TunnelStageRequest               = "Request"
	TunnelStageRequestIntentNotify   = "RequestIntentNotify"
	TunnelStageRequestIntentPull     = "RequestIntentPull"
	TunnelStageRequestFragmentStart  = "RequestFragmentStart"
	TunnelStageRequestFragmentChunk  = "RequestFragmentChunk"
	TunnelStageRequestFragmentCommit = "RequestFragmentCommit"
	TunnelStageRequestFragmentAbort  = "RequestFragmentAbort"
	TunnelStageRequestRepairHint     = "RequestRepairHint"
	TunnelStageResponseStart         = "ResponseStart"
	TunnelStageResponseChunk         = "ResponseChunk"
	TunnelStageResponseEnd           = "ResponseEnd"
	TunnelStageResponseRepairHint    = "ResponseRepairHint"
	TunnelStageKeepalive             = "Keepalive"
	TunnelStageSubscribe             = "Subscribe"
	TunnelStageNotify                = "Notify"
)
