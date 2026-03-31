package gb28181

type Meta struct {
	MessageType  string
	Method       string
	RequestURI   string
	StatusCode   int
	CmdType      string
	SN           string
	DeviceID     string
	Subject      Subject
	TunnelStage  string
	RequestID    string
	BodyEncoding string
	ChunkIndex   int
	ChunkTotal   int
}
