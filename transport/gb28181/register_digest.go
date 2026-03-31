package gb28181

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"math/rand"
	"strings"
	"time"
)

func parseRegisterDigestChallenge(raw string) RegisterChallenge {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.Contains(strings.ToLower(trimmed), "digest") {
		return RegisterChallenge{}
	}
	if idx := strings.Index(strings.ToLower(trimmed), "digest"); idx >= 0 {
		trimmed = strings.TrimSpace(trimmed[idx+6:])
	}
	parts := strings.Split(trimmed, ",")
	out := RegisterChallenge{}
	for _, part := range parts {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(kv[0]))
		value := strings.Trim(strings.TrimSpace(kv[1]), `"`)
		switch key {
		case "realm":
			out.Realm = value
		case "nonce":
			out.Nonce = value
		case "algorithm":
			out.Algorithm = value
		case "qop":
			out.QOP = value
		case "opaque":
			out.Opaque = value
		}
	}
	if out.Algorithm == "" {
		out.Algorithm = "MD5"
	}
	return out
}

func buildRegisterAuthorization(peer ConfiguredPeer, method, uri string, cseq int) string {
	username := strings.TrimSpace(peer.RegisterAuthUsername)
	if username == "" {
		username = strings.TrimSpace(peer.DeviceID)
	}
	realm := strings.TrimSpace(peer.RegisterChallenge.Realm)
	if realm == "" {
		realm = strings.TrimSpace(peer.RegisterAuthRealm)
	}
	nonce := strings.TrimSpace(peer.RegisterChallenge.Nonce)
	if username == "" || realm == "" || nonce == "" || strings.TrimSpace(peer.RegisterAuthPassword) == "" {
		return ""
	}
	algorithm := firstNonEmptyString(strings.TrimSpace(peer.RegisterChallenge.Algorithm), "MD5")
	qop := strings.TrimSpace(peer.RegisterChallenge.QOP)
	if idx := strings.Index(qop, ","); idx >= 0 {
		qop = strings.TrimSpace(qop[:idx])
	}
	if qop == "" {
		qop = "auth"
	}
	nc := fmt.Sprintf("%08x", maxIntRegister(cseq, 1))
	cnonce := randomHex(8)
	ha1 := md5Hex(fmt.Sprintf("%s:%s:%s", username, realm, peer.RegisterAuthPassword))
	ha2 := md5Hex(fmt.Sprintf("%s:%s", strings.ToUpper(strings.TrimSpace(method)), strings.TrimSpace(uri)))
	response := md5Hex(fmt.Sprintf("%s:%s:%s:%s:%s:%s", ha1, nonce, nc, cnonce, qop, ha2))
	parts := []string{
		fmt.Sprintf(`Digest username="%s"`, username),
		fmt.Sprintf(`realm="%s"`, realm),
		fmt.Sprintf(`nonce="%s"`, nonce),
		fmt.Sprintf(`uri="%s"`, strings.TrimSpace(uri)),
		fmt.Sprintf(`response="%s"`, response),
		fmt.Sprintf(`algorithm=%s`, algorithm),
		fmt.Sprintf(`cnonce="%s"`, cnonce),
		fmt.Sprintf(`nc=%s`, nc),
		fmt.Sprintf(`qop=%s`, qop),
	}
	if opaque := strings.TrimSpace(peer.RegisterChallenge.Opaque); opaque != "" {
		parts = append(parts, fmt.Sprintf(`opaque="%s"`, opaque))
	}
	return strings.Join(parts, ", ")
}

func buildDigestChallengeHeader(realm string) string {
	trimmedRealm := strings.TrimSpace(realm)
	if trimmedRealm == "" {
		trimmedRealm = "httpoversip"
	}
	return fmt.Sprintf(`Digest realm="%s", nonce="%s", algorithm=MD5, qop="auth"`, trimmedRealm, randomHex(12))
}

func md5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = byte(r.Intn(256))
	}
	return hex.EncodeToString(buf)
}

func maxIntRegister(values ...int) int {
	max := 0
	for _, v := range values {
		if v > max {
			max = v
		}
	}
	return max
}
