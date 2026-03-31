package transport

type QoS struct {
	Reliable bool
	Priority int
}

func DeriveQoS(packet *Packet) QoS {
	qos := QoS{Priority: 10}
	if packet == nil {
		return qos
	}
	qos.Reliable = AttrBool(packet.Attrs, AttrReliable)
	switch AttrString(packet.Attrs, AttrPriority) {
	case "control":
		qos.Priority = 1
	case "retransmit":
		qos.Priority = 2
	case "video_keyframe":
		qos.Priority = 3
	default:
		qos.Priority = AttrInt(packet.Attrs, AttrPriority, 10)
	}
	return qos
}

func ApplyQoSDefaults(packet *Packet) {
	if packet == nil {
		return
	}
	packet.EnsureInitialized()
	qos := DeriveQoS(packet)
	SetAttrIfAbsent(packet.Attrs, AttrPriority, qos.Priority)
	SetAttrIfAbsent(packet.Attrs, AttrReliable, qos.Reliable)
}
