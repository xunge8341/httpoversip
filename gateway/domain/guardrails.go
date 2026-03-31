package domain

type Guardrails struct {
	RejectLoopbackTarget            bool     `json:"reject_loopback_target"`
	AllowPrivateAddress             bool     `json:"allow_private_address,omitempty"`
	IgnoreLoopbackPlaceholderValues []string `json:"ignore_loopback_placeholder_values,omitempty"`
	StartupReachabilityPolicy       string   `json:"startup_reachability_policy,omitempty"`
	RouteMergePolicy                string   `json:"route_merge_policy,omitempty"`
	AllowEnvOverride                bool     `json:"allow_env_override"`
	AllowDuplicateProxyMappingBind  bool     `json:"allow_duplicate_proxy_mapping_bind"`
	AllowDuplicateResourceCode      bool     `json:"allow_duplicate_resource_code"`
	NormalizeRules                  struct {
		TrimTargetTrailingSlash     bool `json:"trim_target_trailing_slash"`
		NormalizeEmptyTargetToBlank bool `json:"normalize_empty_target_to_blank"`
		DedupeMethods               bool `json:"dedupe_methods"`
		SortMethods                 bool `json:"sort_methods"`
		IgnoreDisabledProxyMappings bool `json:"ignore_disabled_proxy_mappings"`
		RequireResourceCodeExists   bool `json:"require_resource_code_exists"`
	} `json:"normalize_rules"`
}
