package domain

import (
	"strings"
	"time"
)

// PublishMode 表示资源是否以及如何向上级目录发布。
type PublishMode string

const (
	PublishModeCatalog         PublishMode = "catalog"
	PublishModeLocalOnly       PublishMode = "local_only"
	PublishModeReversePostOnly PublishMode = "reverse_post_only"
)

// Resource 表示下级本地资源真源。
// 它描述“资源是谁、如何访问、如何发布”，但不替代 mapping_id 驱动的执行骨架。
type Resource struct {
	ID           string       `json:"id"`
	ResourceCode string       `json:"resource_code"`
	Name         string       `json:"name"`
	Enabled      bool         `json:"enabled"`
	RelatedCode  string       `json:"related_code,omitempty"`
	TargetURL    string       `json:"target_url,omitempty"`
	Methods      []string     `json:"methods,omitempty"`
	ResponseMode ResponseMode `json:"response_mode,omitempty"`
	PublishMode  PublishMode  `json:"publish_mode,omitempty"`
	Description  string       `json:"description,omitempty"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

func (r *Resource) Normalize() {
	if r == nil {
		return
	}
	r.ID = strings.TrimSpace(r.ID)
	r.ResourceCode = strings.TrimSpace(r.ResourceCode)
	r.Name = strings.TrimSpace(r.Name)
	r.RelatedCode = strings.TrimSpace(r.RelatedCode)
	r.TargetURL = strings.TrimSpace(r.TargetURL)
	r.Description = strings.TrimSpace(r.Description)
	r.ResponseMode = NormalizeResponseMode(r.ResponseMode)
	if strings.TrimSpace(string(r.PublishMode)) == "" {
		r.PublishMode = PublishModeCatalog
	}
	methods := make([]string, 0, len(r.Methods))
	seen := map[string]struct{}{}
	for _, method := range r.Methods {
		trimmed := strings.ToUpper(strings.TrimSpace(method))
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		methods = append(methods, trimmed)
	}
	r.Methods = methods
}

func (r Resource) HasExecutionTarget() bool {
	return strings.TrimSpace(r.TargetURL) != ""
}

func (r Resource) ShouldPublishCatalog() bool {
	switch PublishMode(strings.TrimSpace(string(r.PublishMode))) {
	case PublishModeLocalOnly:
		return false
	case PublishModeCatalog, PublishModeReversePostOnly, "":
		return true
	default:
		return true
	}
}
