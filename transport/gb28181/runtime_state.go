package gb28181

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type persistedRuntimeState struct {
	Version        int                                       `json:"version"`
	SavedAt        time.Time                                 `json:"saved_at"`
	Fragments      map[string]RequestFragmentState           `json:"fragments,omitempty"`
	ResponsePlans  map[string]cachedResponsePlan             `json:"response_plans,omitempty"`
	RepairPlans    map[string][]gb28181profile.DeviceControl `json:"repair_plans,omitempty"`
	RemoteCatalog  map[string]RemoteCatalogResource          `json:"remote_catalog,omitempty"`
	ReverseIntents map[string]ReverseProxyIntent             `json:"reverse_intents,omitempty"`
	PendingReverse map[string]PendingReverseRequest          `json:"pending_reverse,omitempty"`
	ReverseResults map[string]ReverseProxyResult             `json:"reverse_results,omitempty"`
	Transactions   map[string]TunnelTransaction              `json:"transactions,omitempty"`
	Reliability    ReliabilitySnapshot                       `json:"reliability,omitempty"`
}

func (s *Service) loadRuntimeState() error {
	if s == nil || strings.TrimSpace(s.cfg.RuntimeStatePath) == "" {
		return nil
	}
	body, err := os.ReadFile(strings.TrimSpace(s.cfg.RuntimeStatePath))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var state persistedRuntimeState
	if err := json.Unmarshal(body, &state); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fragments != nil {
		s.fragments.RestoreStates(state.Fragments)
	}
	if state.ResponsePlans != nil {
		s.responsePlans = state.ResponsePlans
	}
	if state.RepairPlans != nil {
		s.repairPlans = state.RepairPlans
	}
	if state.RemoteCatalog != nil {
		s.remoteCatalog = state.RemoteCatalog
	}
	if state.ReverseIntents != nil {
		s.reverseIntents = state.ReverseIntents
	}
	if state.PendingReverse != nil {
		s.pendingReverse = state.PendingReverse
	}
	if state.ReverseResults != nil {
		s.reverseResults = state.ReverseResults
	}
	if state.Transactions != nil {
		s.transactions = map[string]*TunnelTransaction{}
		for key, item := range state.Transactions {
			copyItem := item
			s.transactions[key] = &copyItem
		}
	}
	if s.reliability != nil {
		s.reliability.mu.Lock()
		s.reliability.snapshot = state.Reliability
		s.reliability.mu.Unlock()
	}
	return nil
}

func (s *Service) persistRuntimeState() error {
	if s == nil || strings.TrimSpace(s.cfg.RuntimeStatePath) == "" {
		return nil
	}
	state := s.snapshotRuntimeState()
	path := strings.TrimSpace(s.cfg.RuntimeStatePath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Service) snapshotRuntimeState() persistedRuntimeState {
	state := persistedRuntimeState{Version: 1, SavedAt: time.Now().UTC()}
	if s == nil {
		return state
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.fragments != nil {
		state.Fragments = s.fragments.SnapshotStates()
	}
	if len(s.responsePlans) > 0 {
		state.ResponsePlans = map[string]cachedResponsePlan{}
		for key, item := range s.responsePlans {
			copied := cachedResponsePlan{UpdatedAt: item.UpdatedAt}
			if len(item.Controls) > 0 {
				copied.Controls = append([]gb28181profile.DeviceControl(nil), item.Controls...)
			}
			state.ResponsePlans[key] = copied
		}
	}
	if len(s.repairPlans) > 0 {
		state.RepairPlans = map[string][]gb28181profile.DeviceControl{}
		for key, controls := range s.repairPlans {
			state.RepairPlans[key] = append([]gb28181profile.DeviceControl(nil), controls...)
		}
	}
	cloneRemoteCatalog := func() map[string]RemoteCatalogResource {
		if len(s.remoteCatalog) == 0 {
			return nil
		}
		out := map[string]RemoteCatalogResource{}
		for key, item := range s.remoteCatalog {
			out[key] = item.Clone()
		}
		return out
	}
	state.RemoteCatalog = cloneRemoteCatalog()
	if len(s.reverseIntents) > 0 {
		state.ReverseIntents = map[string]ReverseProxyIntent{}
		for key, item := range s.reverseIntents {
			state.ReverseIntents[key] = item.Clone()
		}
	}
	if len(s.pendingReverse) > 0 {
		state.PendingReverse = map[string]PendingReverseRequest{}
		for key, item := range s.pendingReverse {
			state.PendingReverse[key] = item.Clone()
		}
	}
	if len(s.reverseResults) > 0 {
		state.ReverseResults = map[string]ReverseProxyResult{}
		for key, item := range s.reverseResults {
			state.ReverseResults[key] = item.Clone()
		}
	}
	if len(s.transactions) > 0 {
		state.Transactions = map[string]TunnelTransaction{}
		keys := make([]string, 0, len(s.transactions))
		for key := range s.transactions {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if item := s.transactions[key]; item != nil {
				state.Transactions[key] = *item
			}
		}
	}
	if s.reliability != nil {
		state.Reliability = s.reliability.Snapshot()
	}
	return state
}
