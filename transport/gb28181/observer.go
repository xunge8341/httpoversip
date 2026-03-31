package gb28181

// Observer 接收 GB28181 peer 生命周期事件。
//
// 该接口用于把协议域状态投影到外部组件，避免 service 反向依赖 gateway/session 等包。
type Observer interface {
	OnPeerRegistered(peer PeerState)
	OnPeerUnregistered(deviceID string)
}
