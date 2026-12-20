package steam

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	websocket "github.com/aperturerobotics/go-websocket"
	"github.com/paralin/go-steam/protocol"
	"github.com/paralin/go-steam/protocol/protobuf"
	"github.com/paralin/go-steam/protocol/steamlang"
)

// TestWebSocketSessionConnectsBeforePackets checks that a WebSocket session
// reports ConnectedEvent before any packet, without the channel encryption
// handshake, and carries one Steam message per binary frame each way.
func TestWebSocketSessionConnectsBeforePackets(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// The fake CM sends one message, then echoes the first frame it receives.
	var frame bytes.Buffer
	if err := protocol.NewClientMsgProtobuf(steamlang.EMsg_ClientHeartBeat, &protobuf.CMsgClientHeartBeat{}).Serialize(&frame); err != nil {
		t.Fatal(err)
	}
	sent := frame.Bytes()
	received := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cmsocket/" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if err := conn.Write(ctx, websocket.MessageBinary, sent); err != nil {
			return
		}
		if _, data, err := conn.Read(ctx); err == nil {
			received <- data
		}
		<-ctx.Done()
	}))
	defer server.Close()

	client := NewClient()
	url := "ws://" + strings.TrimPrefix(server.URL, "http://") + "/cmsocket/"
	if err := client.connectWebSocket(ctx, ctx, url); err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect()

	// No packet handler is registered, so the next event must be ConnectedEvent.
	select {
	case event := <-client.Events():
		if _, ok := event.(*ConnectedEvent); !ok {
			t.Fatalf("first event = %T, want *ConnectedEvent", event)
		}
	case <-ctx.Done():
		t.Fatal("no ConnectedEvent")
	}

	client.Write(protocol.NewClientMsgProtobuf(steamlang.EMsg_ClientLogon, &protobuf.CMsgClientLogon{}))
	select {
	case data := <-received:
		packet, err := protocol.NewPacket(data)
		if err != nil {
			t.Fatal(err)
		}
		if packet.EMsg != steamlang.EMsg_ClientLogon {
			t.Fatalf("server received %v", packet.EMsg)
		}
	case <-ctx.Done():
		t.Fatal("server received no frame")
	}
}
