package domain

// Topology 表示当前实例看到的整体节点拓扑。
// 本端与对端统一使用 Node 表达，并通过 LocalNodeID 指出本端是谁。
type Topology struct {
	LocalNodeID string `json:"local_node_id"`
	Nodes       []Node `json:"nodes"`
}

// NodeRole 表示节点角色。
type NodeRole string

const (
	NodeLocal NodeRole = "local"
	NodePeer  NodeRole = "peer"
)

// Node 表示一个节点定义。
type Node struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Role                 NodeRole `json:"role"`
	Enabled              bool     `json:"enabled"`
	DeviceID             string   `json:"device_id,omitempty"`
	SIPIP                string   `json:"sip_ip"`
	SIPPort              int      `json:"sip_port"`
	MediaIP              string   `json:"media_ip"`
	MediaPortStart       int      `json:"media_port_start"`
	MediaPortEnd         int      `json:"media_port_end"`
	HTTPBindIP           string   `json:"http_bind_ip,omitempty"`
	HTTPPortStart        int      `json:"http_port_start,omitempty"`
	HTTPPortEnd          int      `json:"http_port_end,omitempty"`
	Transport            string   `json:"transport,omitempty"`
	NetworkMode          string   `json:"network_mode,omitempty"`
	RegisterAuthUsername string   `json:"register_auth_username,omitempty"`
	RegisterAuthPassword string   `json:"register_auth_password,omitempty"`
	RegisterAuthRealm    string   `json:"register_auth_realm,omitempty"`
	Description          string   `json:"description,omitempty"`
}
