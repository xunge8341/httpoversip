package api

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// AuthPolicy 定义 API 边界上的最小认证策略。
// 当前阶段仅提供 Bearer Token，后续再向细粒度授权演进。
type AuthPolicy struct {
	BearerToken string
	ExemptPaths map[string]struct{}
}

// WrapBearerAuth 为 HTTP Handler 增加统一 Bearer Token 校验。
func WrapBearerAuth(next http.Handler, policy AuthPolicy) http.Handler {
	if next == nil {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}
	token := strings.TrimSpace(policy.BearerToken)
	if token == "" {
		return next
	}
	exempt := make(map[string]struct{}, len(policy.ExemptPaths))
	for path := range policy.ExemptPaths {
		trimmed := strings.TrimSpace(path)
		if trimmed == "" {
			continue
		}
		exempt[trimmed] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := exempt[r.URL.Path]; ok {
			next.ServeHTTP(w, r)
			return
		}
		presented := bearerToken(r.Header.Get("Authorization"))
		if presented == "" || subtle.ConstantTimeCompare([]byte(presented), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="httpoversip"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearerToken(header string) string {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(strings.ToLower(trimmed), "bearer ") {
		return ""
	}
	return strings.TrimSpace(trimmed[len("Bearer "):])
}
