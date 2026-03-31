package codec

import (
	"encoding/binary"
	"fmt"
)

// EncodeLengthFieldFrame 使用 4 字节大端长度头封装一帧。
func EncodeLengthFieldFrame(payload []byte) []byte {
	out := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(out[:4], uint32(len(payload)))
	copy(out[4:], payload)
	return out
}

// DecodeLengthFieldFrames 尝试从缓冲区中解析多帧。
// 注意：这只是物理分帧，不理解上层协议语义。
func DecodeLengthFieldFrames(buf []byte, maxFrameBytes int) (frames [][]byte, remain []byte, err error) {
	cursor := 0
	for {
		if len(buf[cursor:]) < 4 {
			return frames, append([]byte{}, buf[cursor:]...), nil
		}
		n := int(binary.BigEndian.Uint32(buf[cursor : cursor+4]))
		if n < 0 || (maxFrameBytes > 0 && n > maxFrameBytes) {
			return nil, nil, fmt.Errorf("codec: invalid frame size %d", n)
		}
		if len(buf[cursor+4:]) < n {
			return frames, append([]byte{}, buf[cursor:]...), nil
		}
		frame := make([]byte, n)
		copy(frame, buf[cursor+4:cursor+4+n])
		frames = append(frames, frame)
		cursor += 4 + n
		if cursor >= len(buf) {
			return frames, nil, nil
		}
	}
}
