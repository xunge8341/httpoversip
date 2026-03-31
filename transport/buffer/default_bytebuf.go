package buffer

import "fmt"

type DefaultByteBuf struct {
	block       *ByteBlock
	readerIndex int
	writerIndex int
}

func NewByteBufFromBlock(block *ByteBlock) *DefaultByteBuf {
	if block == nil {
		block = &ByteBlock{buf: make([]byte, 0)}
		block.refs.Store(1)
	}
	if block.refs.Load() == 0 {
		block.refs.Store(1)
	}
	return &DefaultByteBuf{block: block, writerIndex: block.used}
}

func (b *DefaultByteBuf) Capacity() int    { return b.block.Cap() }
func (b *DefaultByteBuf) ReaderIndex() int { return b.readerIndex }
func (b *DefaultByteBuf) WriterIndex() int { return b.writerIndex }
func (b *DefaultByteBuf) SetReaderIndex(index int) error {
	if index < 0 || index > b.writerIndex {
		return fmt.Errorf("reader index out of range: %d", index)
	}
	b.readerIndex = index
	return nil
}
func (b *DefaultByteBuf) SetWriterIndex(index int) error {
	if index < b.readerIndex || index > b.Capacity() {
		return fmt.Errorf("writer index out of range: %d", index)
	}
	b.writerIndex = index
	_ = b.block.Resize(index)
	return nil
}
func (b *DefaultByteBuf) ReadableBytes() int { return b.writerIndex - b.readerIndex }
func (b *DefaultByteBuf) WritableBytes() int { return b.Capacity() - b.writerIndex }
func (b *DefaultByteBuf) Bytes() []byte      { return b.block.Slice(b.readerIndex, b.writerIndex) }
func (b *DefaultByteBuf) Write(p []byte) (int, error) {
	if len(p) > b.WritableBytes() {
		available := b.WritableBytes()
		copy(b.block.buf[b.writerIndex:], p[:available])
		b.writerIndex = b.Capacity()
		_ = b.block.Resize(b.writerIndex)
		return available, ErrShortWrite
	}
	copy(b.block.buf[b.writerIndex:], p)
	b.writerIndex += len(p)
	_ = b.block.Resize(b.writerIndex)
	return len(p), nil
}
func (b *DefaultByteBuf) WriteByte(v byte) error {
	if b.WritableBytes() < 1 {
		return ErrShortWrite
	}
	b.block.buf[b.writerIndex] = v
	b.writerIndex++
	_ = b.block.Resize(b.writerIndex)
	return nil
}
func (b *DefaultByteBuf) ReadSlice(n int) ([]byte, error) {
	if n < 0 || n > b.ReadableBytes() {
		return nil, fmt.Errorf("read slice out of range: %d", n)
	}
	out := b.block.Slice(b.readerIndex, b.readerIndex+n)
	b.readerIndex += n
	return out, nil
}
func (b *DefaultByteBuf) Peek(n int) ([]byte, error) {
	if n < 0 || n > b.ReadableBytes() {
		return nil, fmt.Errorf("peek out of range: %d", n)
	}
	return b.block.Slice(b.readerIndex, b.readerIndex+n), nil
}
func (b *DefaultByteBuf) DiscardReadBytes() {
	if b.readerIndex == 0 {
		return
	}
	copy(b.block.buf[:b.ReadableBytes()], b.block.buf[b.readerIndex:b.writerIndex])
	b.writerIndex = b.ReadableBytes()
	b.readerIndex = 0
	_ = b.block.Resize(b.writerIndex)
}
func (b *DefaultByteBuf) Clear()   { b.readerIndex = 0; b.writerIndex = 0; b.block.Reset() }
func (b *DefaultByteBuf) Retain()  { b.block.Retain() }
func (b *DefaultByteBuf) Release() { b.block.Release() }
