package codec

import "bytes"

// DecodeDelimitedFrames 按分隔符提取完整帧。
// 适用于文本协议或简单边界协议。
func DecodeDelimitedFrames(buf []byte, delimiter []byte) (frames [][]byte, remain []byte) {
	if len(delimiter) == 0 {
		return nil, buf
	}
	cursor := 0
	for {
		idx := bytes.Index(buf[cursor:], delimiter)
		if idx < 0 {
			return frames, append([]byte{}, buf[cursor:]...)
		}
		end := cursor + idx
		frame := make([]byte, end-cursor)
		copy(frame, buf[cursor:end])
		frames = append(frames, frame)
		cursor = end + len(delimiter)
		if cursor >= len(buf) {
			return frames, nil
		}
	}
}
