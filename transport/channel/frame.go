package channel

import "time"

// Frame 是 channel 层统一的收发单元。
//
// 设计约束：
//   - 业务负载与控制负载共用同一条 IO 主链。
//   - ACK 控制帧允许单条确认，也允许批量确认，减少安全边界场景下
//     SIP/MESSAGE 可靠控制报文的确认风暴。
//   - AckOnly=true 时，Payload 为空，AckFor/AckSeqs 表示确认序号集合。
//   - AckSeqs 为空且 AckFor>0 时，表示单条 ACK；AckSeqs 非空时，表示批量 ACK。
//
// 说明：
//   - RTP 数据面仍走 UDP best-effort；这里的 ACK 主要服务于可靠控制面。
//   - 在“内外侧 SIP 双向、RTP UDP”的网络模式下，ACK 聚合能明显减少控制面抖动。
type Frame struct {
	Sequence     uint64
	Priority     int
	CreatedAt    time.Time
	Deadline     time.Time
	Reliable     bool
	AckOnly      bool
	AckFor       uint64
	AckSeqs      []uint64
	Payload      []byte
	Protocol     string
	Codec        string
	ContentType  string
	TraceID      string
	SessionID    string
	ResourceCode string
	MappingID    string
	LocalAddr    string
	PeerAddr     string
	Transport    string
	Attrs        map[string]any
}
