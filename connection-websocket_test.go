package steam

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/paralin/go-steam/protocol"
	"github.com/paralin/go-steam/protocol/protobuf"
	"github.com/paralin/go-steam/protocol/steamlang"
)

// TestSteamDirectoryWebSocketKeepsOnlyPublicWebSocketEndpoints filters GetCMListForConnect entries.
func TestSteamDirectoryWebSocketKeepsOnlyPublicWebSocketEndpoints(t *testing.T) {
	oldTransport := http.DefaultTransport
	var requested string
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requested = request.URL.Path
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{"response":{"serverlist":[
				{"endpoint":"cm1.example:27017","type":"netfilter","realm":"steamglobal"},
				{"endpoint":"cm2.example:443","type":"websockets","realm":"steamglobal"},
				{"endpoint":"cm3.example:443","type":"websockets","realm":"steamchina"},
				{"endpoint":"cm4.example:27020","type":"websockets"}
			],"success":true,"message":""}}`)),
		}, nil
	})
	defer func() { http.DefaultTransport = oldTransport }()

	directory := new(steamDirectory)
	if err := directory.InitializeWebSocketContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if requested != "/ISteamDirectory/GetCMListForConnect/v1/" {
		t.Fatalf("requested %q", requested)
	}
	if got := strings.Join(directory.webSocketServers, ","); got != "cm2.example:443,cm4.example:27020" {
		t.Fatalf("websocket servers = %q", got)
	}
	if !directory.HasFreshWebSocketCMs() {
		t.Fatal("expected a fresh websocket list")
	}
}

// TestSteamDirectoryWebSocketRejectsListWithoutWebSockets keeps callers on the TCP fallback.
func TestSteamDirectoryWebSocketRejectsListWithoutWebSockets(t *testing.T) {
	oldTransport := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"response":{"serverlist":[{"endpoint":"cm1.example:27017","type":"netfilter"}],"success":true}}`)),
		}, nil
	})
	defer func() { http.DefaultTransport = oldTransport }()

	directory := new(steamDirectory)
	if err := directory.InitializeWebSocketContext(context.Background()); err == nil {
		t.Fatal("expected an error for a list without websocket servers")
	}
	if endpoint := directory.GetRandomWebSocketCM(); endpoint != "" {
		t.Fatalf("endpoint = %q", endpoint)
	}
}

// TestConnectWebSocketFramesOneMessagePerBinaryFrame checks the CM socket wire format and events.
func TestConnectWebSocketFramesOneMessagePerBinaryFrame(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Accept one CM socket at Steam's path and echo whatever the client sends.
	received := make(chan []byte, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cmsocket/" {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		messageType, data, err := conn.ReadMessage()
		if err != nil || messageType != websocket.BinaryMessage {
			return
		}
		received <- data
		_ = conn.WriteMessage(websocket.TextMessage, []byte("ignored"))
		_ = conn.WriteMessage(websocket.BinaryMessage, data)
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()

	oldDialer := webSocketDialer
	webSocketDialer = &websocket.Dialer{TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig}
	defer func() { webSocketDialer = oldDialer }()

	client := NewClient()
	endpoint := strings.TrimPrefix(server.URL, "https://")
	if err := client.ConnectWebSocketContext(ctx, endpoint); err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect()

	// TLS replaces channel encryption, so the client is connected before any packet.
	select {
	case event := <-client.Events():
		if _, ok := event.(*ConnectedEvent); !ok {
			t.Fatalf("first event = %T", event)
		}
	case <-ctx.Done():
		t.Fatal("no ConnectedEvent")
	}
	if !client.Connected() {
		t.Fatal("expected client to report connected")
	}

	// The frame is the bare serialized message: no length prefix and no VT01 magic.
	message := protocol.NewClientMsgProtobuf(steamlang.EMsg_ClientHeartBeat, &protobuf.CMsgClientHeartBeat{})
	client.Write(message)
	var frame []byte
	select {
	case frame = <-received:
	case <-ctx.Done():
		t.Fatal("server never received a frame")
	}
	var expected bytes.Buffer
	if err := message.Serialize(&expected); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(frame, expected.Bytes()) {
		t.Fatalf("frame = %x, want %x", frame, expected.Bytes())
	}
	packet, err := protocol.NewPacket(frame)
	if err != nil {
		t.Fatal(err)
	}
	if packet.EMsg != steamlang.EMsg_ClientHeartBeat {
		t.Fatalf("EMsg = %v", packet.EMsg)
	}

	// Disconnecting reports exactly one DisconnectedEvent for the socket.
	client.Disconnect()
	for {
		select {
		case event := <-client.Events():
			if _, ok := event.(*DisconnectedEvent); ok {
				return
			}
		case <-ctx.Done():
			t.Fatal("no DisconnectedEvent")
		}
	}
}
