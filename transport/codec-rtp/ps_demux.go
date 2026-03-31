package codecrtp

type PSUnitKind string

const (
	PSUnitUnknown      PSUnitKind = "unknown"
	PSUnitPackHeader   PSUnitKind = "pack_header"
	PSUnitSystemHeader PSUnitKind = "system_header"
	PSUnitProgramMap   PSUnitKind = "program_stream_map"
	PSUnitPES          PSUnitKind = "pes"
)

type PSUnit struct {
	Kind     PSUnitKind
	StreamID uint8
	Offset   int
	Data     []byte
}

func SplitPSPES(payload []byte) [][]byte {
	units := DemuxPS(payload)
	out := make([][]byte, 0, len(units))
	for _, unit := range units {
		out = append(out, append([]byte{}, unit.Data...))
	}
	return out
}

func DemuxPS(payload []byte) []PSUnit {
	out := make([]PSUnit, 0, 8)
	starts := make([]int, 0, 8)
	for i := 0; i+3 < len(payload); i++ {
		if isStartCode(payload, i) {
			starts = append(starts, i)
		}
	}
	for idx, start := range starts {
		end := len(payload)
		if idx+1 < len(starts) {
			end = starts[idx+1]
		}
		code := payload[start+3]
		out = append(out, PSUnit{Kind: classifyPSUnit(code), StreamID: code, Offset: start, Data: append([]byte{}, payload[start:end]...)})
	}
	return out
}

func isStartCode(payload []byte, idx int) bool {
	return idx+3 < len(payload) && payload[idx] == 0x00 && payload[idx+1] == 0x00 && payload[idx+2] == 0x01
}

func classifyPSUnit(streamID byte) PSUnitKind {
	switch streamID {
	case 0xBA:
		return PSUnitPackHeader
	case 0xBB:
		return PSUnitSystemHeader
	case 0xBC:
		return PSUnitProgramMap
	default:
		if streamID >= 0xBD && streamID <= 0xEF {
			return PSUnitPES
		}
		return PSUnitUnknown
	}
}
