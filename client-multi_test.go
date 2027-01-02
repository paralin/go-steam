package steam

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"strings"
	"testing"

	. "github.com/paralin/go-steam/protocol"
	. "github.com/paralin/go-steam/protocol/protobuf"
	. "github.com/paralin/go-steam/protocol/steamlang"
)

// multiTestHandler records packets dispatched through handleMulti.
type multiTestHandler struct {
	// packets holds every packet delivered to HandlePacket.
	packets []*Packet
}

// HandlePacket records packet for assertions.
func (h *multiTestHandler) HandlePacket(packet *Packet) {
	h.packets = append(h.packets, packet)
}

// buildMultiPacket wraps a CMsgMulti body inside a valid Steam protobuf packet.
func buildMultiPacket(t *testing.T, msg *CMsgMulti) *Packet {
	t.Helper()
	var buf bytes.Buffer
	if err := NewClientMsgProtobuf(EMsg_Multi, msg).Serialize(&buf); err != nil {
		t.Fatalf("serialize CMsgMulti: %v", err)
	}
	pkt, err := NewPacket(buf.Bytes())
	if err != nil {
		t.Fatalf("parse CMsgMulti packet: %v", err)
	}
	return pkt
}

// gzipBytes compresses raw using gzip.
func gzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	gw := gzip.NewWriter(&out)
	if _, err := gw.Write(raw); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return out.Bytes()
}

// TestHandleMultiValidGzip verifies that compressed EMSG_MULTI payloads within
// the 16 MiB cap are decompressed and dispatched to registered handlers.
func TestHandleMultiValidGzip(t *testing.T) {
	// Build a single inner protobuf packet and frame it as a multi body.
	var inner bytes.Buffer
	if err := NewClientMsgProtobuf(EMsg_ClientHeartBeat, &CMsgClientHeartBeat{}).Serialize(&inner); err != nil {
		t.Fatalf("serialize inner packet: %v", err)
	}
	var framed bytes.Buffer
	if err := binary.Write(&framed, binary.LittleEndian, uint32(inner.Len())); err != nil {
		t.Fatalf("write inner length: %v", err)
	}
	framed.Write(inner.Bytes())
	compressed := gzipBytes(t, framed.Bytes())

	// Dispatch the compressed multi packet through a fresh client.
	client := NewClient()
	handler := &multiTestHandler{}
	client.RegisterPacketHandler(handler)
	pkt := buildMultiPacket(t, &CMsgMulti{
		SizeUnzipped: new(uint32(framed.Len())),
		MessageBody:  compressed,
	})
	client.handleMulti(pkt)

	// Confirm the inner packet was dispatched and no error event was emitted.
	if len(handler.packets) != 1 || handler.packets[0].EMsg != EMsg_ClientHeartBeat {
		t.Fatalf("dispatched packets = %d, want 1 ClientHeartBeat", len(handler.packets))
	}
	select {
	case ev := <-client.Events():
		t.Fatalf("unexpected event: %v", ev)
	default:
	}
}

// TestHandleMultiRejectsOversizedHeader verifies that EMSG_MULTI rejects
// payloads whose declared size_unzipped exceeds 16 MiB without decompressing.
func TestHandleMultiRejectsOversizedHeader(t *testing.T) {
	// Construct a packet declaring an unzipped size one byte past the cap.
	client := NewClient()
	handler := &multiTestHandler{}
	client.RegisterPacketHandler(handler)
	pkt := buildMultiPacket(t, &CMsgMulti{
		SizeUnzipped: new(uint32(maxMultiUnzippedBytes + 1)),
		MessageBody:  gzipBytes(t, []byte("small")),
	})
	client.handleMulti(pkt)

	// Confirm no inner packets ran and an error event reported the limit.
	if len(handler.packets) != 0 {
		t.Fatalf("dispatched %d packets, want 0", len(handler.packets))
	}
	select {
	case ev := <-client.Events():
		err, ok := ev.(error)
		if !ok || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("event = %T (%v), want limit error", ev, ev)
		}
	default:
		t.Fatal("expected error event for oversized size_unzipped")
	}
}

// TestHandleMultiRejectsOversizedStream verifies that EMSG_MULTI rejects a gzip
// bomb whose declared size_unzipped is small but whose stream exceeds 16 MiB.
func TestHandleMultiRejectsOversizedStream(t *testing.T) {
	// Compress a zero-filled payload one byte past the 16 MiB cap.
	oversized := make([]byte, maxMultiUnzippedBytes+1)
	compressed := gzipBytes(t, oversized)

	// Lie about size_unzipped so only the streaming LimitReader catches it.
	client := NewClient()
	handler := &multiTestHandler{}
	client.RegisterPacketHandler(handler)
	pkt := buildMultiPacket(t, &CMsgMulti{
		SizeUnzipped: new(uint32(1024)),
		MessageBody:  compressed,
	})
	client.handleMulti(pkt)

	// Confirm no inner packets ran and an error event reported the limit.
	if len(handler.packets) != 0 {
		t.Fatalf("dispatched %d packets, want 0", len(handler.packets))
	}
	select {
	case ev := <-client.Events():
		err, ok := ev.(error)
		if !ok || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("event = %T (%v), want limit error", ev, ev)
		}
	default:
		t.Fatal("expected error event for oversized decompressed stream")
	}
}
