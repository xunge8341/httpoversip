package gb28181

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type FragmentPlanner struct{ cfg FragmentationConfig }

func DefaultFragmentationConfig() FragmentationConfig {
	return FragmentationConfig{SIPMessageBudgetBytes: 1300, EnvelopeReserveBytes: 320, TargetRawChunkBytes: 640, MaxBodyBytes: 2 * 1024 * 1024, MaxChunks: 128, EnableGzip: true, GzipMinPayloadBytes: 4 * 1024, ReassemblyTTL: 45 * time.Second, MaxActiveRequests: 2048, MaxFragmentBytes: 32 * 1024 * 1024}
}
func NewFragmentPlanner(cfg FragmentationConfig) *FragmentPlanner {
	cfg = cfg.withDefaults()
	return &FragmentPlanner{cfg: cfg}
}
func (c FragmentationConfig) withDefaults() FragmentationConfig {
	def := DefaultFragmentationConfig()
	if c.SIPMessageBudgetBytes <= 0 {
		c.SIPMessageBudgetBytes = def.SIPMessageBudgetBytes
	}
	if c.EnvelopeReserveBytes <= 0 {
		c.EnvelopeReserveBytes = def.EnvelopeReserveBytes
	}
	if c.TargetRawChunkBytes <= 0 {
		c.TargetRawChunkBytes = def.TargetRawChunkBytes
	}
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = def.MaxBodyBytes
	}
	if c.MaxChunks <= 0 {
		c.MaxChunks = def.MaxChunks
	}
	if c.GzipMinPayloadBytes <= 0 {
		c.GzipMinPayloadBytes = def.GzipMinPayloadBytes
	}
	if c.ReassemblyTTL <= 0 {
		c.ReassemblyTTL = def.ReassemblyTTL
	}
	if c.MaxActiveRequests <= 0 {
		c.MaxActiveRequests = def.MaxActiveRequests
	}
	if c.MaxFragmentBytes <= 0 {
		c.MaxFragmentBytes = def.MaxFragmentBytes
	}
	return c
}

func (p *FragmentPlanner) PlanRequest(control gb28181profile.DeviceControl) (*FragmentPlan, error) {
	if strings.TrimSpace(control.TunnelStage) == "" {
		control.TunnelStage = TunnelStageRequest
	}
	return p.planControl(control, TunnelStageRequestFragmentStart, TunnelStageRequestFragmentChunk, TunnelStageRequestFragmentCommit)
}

func (p *FragmentPlanner) PlanResponse(control gb28181profile.DeviceControl) (*FragmentPlan, error) {
	if strings.TrimSpace(control.TunnelStage) == "" {
		control.TunnelStage = TunnelStageResponseEnd
	}
	return p.planControl(control, TunnelStageResponseStart, TunnelStageResponseChunk, TunnelStageResponseEnd)
}

func (p *FragmentPlanner) planControl(control gb28181profile.DeviceControl, startStage string, chunkStage string, endStage string) (*FragmentPlan, error) {
	if p == nil {
		return nil, fmt.Errorf("nil fragment planner")
	}
	control.CmdType = firstNonEmpty(strings.TrimSpace(control.CmdType), "DeviceControl")
	control.BodyLength = int64(len(strings.TrimSpace(control.BodyBase64)))
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		return nil, fmt.Errorf("marshal control payload: %w", err)
	}
	if len(payload) > p.cfg.MaxBodyBytes {
		return nil, fmt.Errorf("control payload exceeds max body bytes: %d > %d", len(payload), p.cfg.MaxBodyBytes)
	}
	encoding := "identity"
	encodedBody := append([]byte(nil), payload...)
	if p.cfg.EnableGzip && len(payload) >= p.cfg.GzipMinPayloadBytes {
		compressed, gzipErr := gb28181profile.EncodeTransportBody(payload, "gzip")
		if gzipErr == nil && len(compressed) < len(payload) {
			encoding = "gzip"
			encodedBody = compressed
		}
	}
	if len(payload) <= p.maxSingleMessageBytes() && len(encodedBody) <= p.maxSingleMessageBytes() {
		inline := control
		inline.BodyEncoding = encoding
		return &FragmentPlan{Mode: "inline", Control: inline, EncodedBody: encodedBody}, nil
	}
	chunks, chunkPayloads, err := p.split(encodedBody)
	if err != nil {
		return nil, err
	}
	bodyHash := hashBody(encodedBody)
	base := control
	base.BodyBase64 = ""
	base.BodyLength = int64(len(encodedBody))
	base.BodySHA256 = bodyHash
	base.BodyEncoding = encoding
	base.ChunkTotal = len(chunks)
	start := base
	start.TunnelStage = startStage
	commit := base
	commit.TunnelStage = endStage
	commit.BodyLength = int64(len(encodedBody))
	plan := &FragmentPlan{Mode: "fragmented", Control: control, EncodedBody: encodedBody, Start: start, Commit: commit, Chunks: make([]gb28181profile.DeviceControl, 0, len(chunks)), ChunkPayloads: chunkPayloads}
	for index, chunk := range chunks {
		item := base
		item.TunnelStage = chunkStage
		item.ChunkIndex = index + 1
		item.ChunkOffset = int64(index * len(chunk))
		item.BodyBase64 = base64.StdEncoding.EncodeToString(chunk)
		plan.Chunks = append(plan.Chunks, item)
	}
	return plan, nil
}

func (p *FragmentPlanner) split(payload []byte) ([][]byte, [][]byte, error) {
	chunkSize := p.cfg.TargetRawChunkBytes
	if chunkSize <= 0 {
		chunkSize = 512
	}
	chunkTotal := int(math.Ceil(float64(len(payload)) / float64(chunkSize)))
	if chunkTotal <= 0 {
		chunkTotal = 1
	}
	if chunkTotal > p.cfg.MaxChunks {
		return nil, nil, fmt.Errorf("chunk total exceeds max chunks: %d > %d", chunkTotal, p.cfg.MaxChunks)
	}
	chunks, clones := make([][]byte, 0, chunkTotal), make([][]byte, 0, chunkTotal)
	for start := 0; start < len(payload); start += chunkSize {
		end := start + chunkSize
		if end > len(payload) {
			end = len(payload)
		}
		chunk := append([]byte(nil), payload[start:end]...)
		chunks = append(chunks, chunk)
		clones = append(clones, append([]byte(nil), chunk...))
	}
	return chunks, clones, nil
}
func (p *FragmentPlanner) maxSingleMessageBytes() int {
	budget := p.cfg.SIPMessageBudgetBytes - p.cfg.EnvelopeReserveBytes
	if budget < 512 {
		budget = 512
	}
	return budget
}
func hashBody(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
