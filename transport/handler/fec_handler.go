package handler

import (
	"fmt"

	"httpoversip/transport"
	fecmath "httpoversip/transport/common/fec_math"
)

const (
	attrFECPresent       = "fec_present"
	attrFECShards        = "fec_shards"
	attrFECRepairMissing = "fec_missing_indexes"
)

type FECHandler struct {
	dataShards   int
	parityShards int
	codec        *fecmath.RSCodec
}

func NewFECHandler(dataShards, parityShards int) *FECHandler {
	codec, _ := fecmath.NewRSCodec(dataShards, parityShards)
	return &FECHandler{dataShards: dataShards, parityShards: parityShards, codec: codec}
}
func (h *FECHandler) Name() string { return "fec_handler" }
func (h *FECHandler) Handle(_ *transport.Context, packet *transport.Packet) error {
	if packet == nil {
		return nil
	}
	packet.EnsureInitialized()
	if h.codec == nil {
		return nil
	}
	switch transport.AttrString(packet.Attrs, transport.AttrFECMode) {
	case "encode":
		return h.encode(packet)
	case "repair":
		return h.repair(packet)
	}
	return nil
}

func (h *FECHandler) encode(packet *transport.Packet) error {
	_, shards := buildFECShards(packet.Payload, h.dataShards, h.parityShards)
	if err := h.codec.Encode(shards); err != nil {
		return err
	}
	present := make([]bool, len(shards))
	for i := range present {
		present[i] = true
	}
	packet.Attrs[transport.AttrFECState] = "protected"
	packet.Attrs[attrFECShards] = cloneShardMatrix(shards)
	packet.Attrs[attrFECPresent] = present
	return nil
}

func (h *FECHandler) repair(packet *transport.Packet) error {
	rawShards, ok := packet.Attrs[attrFECShards].([][]byte)
	if !ok || len(rawShards) != h.dataShards+h.parityShards {
		return fmt.Errorf("fec shards are missing or invalid")
	}
	present, ok := packet.Attrs[attrFECPresent].([]bool)
	if !ok || len(present) != len(rawShards) {
		return fmt.Errorf("fec present bitmap is missing or invalid")
	}
	shards := cloneShardMatrix(rawShards)
	presentCopy := append([]bool(nil), present...)
	if missing, ok := packet.Attrs[attrFECRepairMissing].([]int); ok {
		for _, index := range missing {
			if index < 0 || index >= len(shards) {
				continue
			}
			presentCopy[index] = false
			for i := range shards[index] {
				shards[index][i] = 0
			}
		}
	}
	if err := h.codec.Reconstruct(shards, presentCopy); err != nil {
		return err
	}
	packet.Payload = rebuildFECPayload(shards[:h.dataShards])
	packet.Attrs[transport.AttrFECState] = "repaired"
	packet.Attrs["fec_recovered"] = true
	packet.Attrs[attrFECShards] = shards
	return nil
}

func buildFECShards(payload []byte, dataShards int, parityShards int) (int, [][]byte) {
	total := dataShards + parityShards
	shardSize := 1
	if dataShards > 0 {
		shardSize = (len(payload) + dataShards - 1) / dataShards
		if shardSize <= 0 {
			shardSize = 1
		}
	}
	shards := make([][]byte, total)
	for i := 0; i < total; i++ {
		shards[i] = make([]byte, shardSize)
	}
	for i := 0; i < dataShards; i++ {
		begin := i * shardSize
		end := begin + shardSize
		if begin >= len(payload) {
			break
		}
		if end > len(payload) {
			end = len(payload)
		}
		copy(shards[i], payload[begin:end])
	}
	return shardSize, shards
}

func rebuildFECPayload(data [][]byte) []byte {
	out := make([]byte, 0)
	for _, shard := range data {
		out = append(out, shard...)
	}
	for len(out) > 0 && out[len(out)-1] == 0 {
		out = out[:len(out)-1]
	}
	return out
}

func cloneShardMatrix(in [][]byte) [][]byte {
	out := make([][]byte, len(in))
	for i := range in {
		out[i] = append([]byte(nil), in[i]...)
	}
	return out
}
