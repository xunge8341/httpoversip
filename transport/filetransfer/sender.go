package filetransfer

import (
	"context"
	"fmt"
	"io"
	"net"

	"httpoversip/transport/rtpfile"
)

type PacketSendEvent struct {
	SequenceNo    uint32
	Offset        uint64
	PayloadLength int
	Flags         uint8
	WireBytes     int
}

// PacketSendObserver is called synchronously after a packet is successfully emitted.
type PacketSendObserver func(PacketSendEvent)

type Sender struct {
	PayloadBytes int
	onPacketSent PacketSendObserver
}

func NewSender(payloadBytes int) *Sender {
	if payloadBytes <= 0 {
		payloadBytes = 1200
	}
	if payloadBytes > 1200 {
		payloadBytes = 1200
	}
	return &Sender{PayloadBytes: payloadBytes}
}

func (s *Sender) SetPacketObserver(fn PacketSendObserver) {
	if s == nil {
		return
	}
	s.onPacketSent = fn
}

func (s *Sender) Send(ctx context.Context, remoteAddr string, sessionID string, transferID string, src io.Reader) (int64, int64, error) {
	if s == nil {
		s = NewSender(1200)
	}
	conn, err := net.Dial("udp", remoteAddr)
	if err != nil {
		return 0, 0, fmt.Errorf("dial udp: %w", err)
	}
	defer conn.Close()

	buf := make([]byte, s.PayloadBytes)
	var totalBytes int64
	var packets int64
	var seq uint32
	var offset uint64
	start := true

	for {
		if err := ctx.Err(); err != nil {
			return totalBytes, packets, err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			flags := uint8(0)
			if start {
				flags |= rtpfile.FlagStart
			}
			if readErr == io.EOF {
				flags |= rtpfile.FlagEnd
			}
			packet := rtpfile.Packet{
				Flags:                flags,
				TransferSessionToken: rtpfile.EncodeToken(sessionID),
				RTPTransferToken:     rtpfile.EncodeToken(transferID),
				SequenceNo:           seq,
				Offset:               offset,
				Payload:              append([]byte(nil), buf[:n]...),
			}
			wire, err := packet.MarshalBinary()
			if err != nil {
				return totalBytes, packets, err
			}
			if _, err := conn.Write(wire); err != nil {
				return totalBytes, packets, fmt.Errorf("udp write: %w", err)
			}
			if s.onPacketSent != nil {
				s.onPacketSent(PacketSendEvent{SequenceNo: seq, Offset: offset, PayloadLength: n, Flags: flags, WireBytes: len(wire)})
			}
			totalBytes += int64(n)
			packets++
			seq++
			offset += uint64(n)
			start = false
		}
		if readErr == io.EOF {
			if totalBytes == 0 {
				packet := rtpfile.Packet{Flags: rtpfile.FlagStart | rtpfile.FlagEnd, TransferSessionToken: rtpfile.EncodeToken(sessionID), RTPTransferToken: rtpfile.EncodeToken(transferID)}
				wire, err := packet.MarshalBinary()
				if err != nil {
					return totalBytes, packets, err
				}
				if _, err := conn.Write(wire); err != nil {
					return totalBytes, packets, fmt.Errorf("udp write: %w", err)
				}
				if s.onPacketSent != nil {
					s.onPacketSent(PacketSendEvent{SequenceNo: 0, Offset: 0, PayloadLength: 0, Flags: rtpfile.FlagStart | rtpfile.FlagEnd, WireBytes: len(wire)})
				}
				packets++
			}
			return totalBytes, packets, nil
		}
		if readErr != nil {
			return totalBytes, packets, readErr
		}
	}
}
