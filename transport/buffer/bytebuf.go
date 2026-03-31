package buffer

import "fmt"

var ErrShortWrite = fmt.Errorf("bytebuf short write")

type ByteBuf interface {
	Capacity() int
	ReaderIndex() int
	WriterIndex() int
	SetReaderIndex(index int) error
	SetWriterIndex(index int) error
	ReadableBytes() int
	WritableBytes() int
	Bytes() []byte
	Write(p []byte) (int, error)
	WriteByte(b byte) error
	ReadSlice(n int) ([]byte, error)
	Peek(n int) ([]byte, error)
	DiscardReadBytes()
	Clear()
	Retain()
	Release()
}

type Allocator interface{ Allocate(capacity int) ByteBuf }
