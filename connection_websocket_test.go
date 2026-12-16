package steam

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	protocol "github.com/paralin/go-steam/protocol"
	steampb "github.com/paralin/go-steam/protocol/protobuf"
	steamlang "github.com/paralin/go-steam/protocol/steamlang"
)

func TestSteamWebSocketURL(t *testing.T) {
	u, err := steamWebSocketURL("cmp2-fra1.steamserver.net:443")
	if err != nil {
		t.Fatalf("steamWebSocketURL returned error: %v", err)
	}
	if got, want := u.String(), "wss://cmp2-fra1.steamserver.net:443/cmsocket/"; got != want {
		t.Fatalf("URL = %q, want %q", got, want)
	}

	for _, endpoint := range []string{"", "host-only", ":443", "host:"} {
		if _, err := steamWebSocketURL(endpoint); err == nil {
			t.Fatalf("steamWebSocketURL(%q) returned nil error", endpoint)
		}
	}
}

func TestWebSocketConnectionReadWrite(t *testing.T) {
	payload := serializedClientHello(t)
	received := make(chan []byte, 1)
	release := make(chan struct{})
	upgrader := websocket.Upgrader{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		messageType, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if messageType != websocket.BinaryMessage {
			received <- nil
			return
		}
		received <- append([]byte(nil), data...)

		// Empty binary messages are ignored and fragmented messages are reassembled.
		if err := conn.WriteMessage(websocket.BinaryMessage, nil); err != nil {
			return
		}
		writer, err := conn.NextWriter(websocket.BinaryMessage)
		if err != nil {
			return
		}
		split := len(payload) / 2
		if _, err := writer.Write(payload[:split]); err != nil {
			_ = writer.Close()
			return
		}
		if _, err := writer.Write(payload[split:]); err != nil {
			_ = writer.Close()
			return
		}
		if err := writer.Close(); err != nil {
			return
		}
		<-release
	}))
	defer server.Close()
	defer close(release)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + steamWebSocketPath
	rawConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial test websocket: %v", err)
	}
	conn := &websocketConnection{conn: rawConn}
	defer conn.Close()

	if err := conn.Write(payload); err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	select {
	case got := <-received:
		if !bytes.Equal(got, payload) {
			t.Fatalf("server received %x, want %x", got, payload)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not receive the WebSocket message")
	}

	packet, err := conn.Read()
	if err != nil {
		t.Fatalf("Read returned error: %v", err)
	}
	if packet.EMsg != steamlang.EMsg_ClientHello {
		t.Fatalf("EMsg = %v, want %v", packet.EMsg, steamlang.EMsg_ClientHello)
	}
	if !packet.IsProto {
		t.Fatal("packet is not marked as proto")
	}
}

func TestWebSocketConnectionRejectsTextMessage(t *testing.T) {
	release := make(chan struct{})
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if err := conn.WriteMessage(websocket.TextMessage, []byte("not a steam packet")); err != nil {
			return
		}
		<-release
	}))
	defer server.Close()
	defer close(release)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + steamWebSocketPath
	rawConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial test websocket: %v", err)
	}
	conn := &websocketConnection{conn: rawConn}
	defer conn.Close()
	if err := conn.SetReadTimeout(5 * time.Second); err != nil {
		t.Fatalf("SetReadTimeout returned error: %v", err)
	}

	if _, err := conn.Read(); err == nil || !strings.Contains(err.Error(), "text message") {
		t.Fatalf("Read error = %v, want text message error", err)
	}
}

func TestStartWebSocketSessionSendsHelloThenLogon(t *testing.T) {
	client := NewClient()
	conn := &captureWSConnection{
		writes: make(chan []byte, 4),
		closed: make(chan struct{}),
	}
	client.startWebSocketSession(context.Background(), conn)
	defer func() {
		client.Disconnect()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Wait(ctx); err != nil {
			t.Errorf("Wait returned error: %v", err)
		}
	}()

	select {
	case event := <-client.Events():
		if _, ok := event.(*ConnectedEvent); !ok {
			t.Fatalf("first event = %T, want *ConnectedEvent", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ConnectedEvent was not emitted")
	}

	client.Write(protocol.NewClientMsgProtobuf(steamlang.EMsg_ClientLogon, &steampb.CMsgClientLogon{}))

	hello := readCapturedWrite(t, conn.writes)
	logon := readCapturedWrite(t, conn.writes)
	if hello.emsg != steamlang.EMsg_ClientHello {
		t.Fatalf("first message EMsg = %v, want %v", hello.emsg, steamlang.EMsg_ClientHello)
	}
	if logon.emsg != steamlang.EMsg_ClientLogon {
		t.Fatalf("second message EMsg = %v, want %v", logon.emsg, steamlang.EMsg_ClientLogon)
	}

	packet, err := protocol.NewPacket(hello.data)
	if err != nil {
		t.Fatalf("parse ClientHello packet: %v", err)
	}
	body := new(steampb.CMsgClientHello)
	packet.ReadProtoMsg(body)
	if got, want := body.GetProtocolVersion(), uint32(steamlang.MsgClientLogon_CurrentProtocol); got != want {
		t.Fatalf("ClientHello protocol version = %d, want %d", got, want)
	}
}

type capturedWSWrite struct {
	emsg steamlang.EMsg
	data []byte
}

func readCapturedWrite(t *testing.T, writes <-chan []byte) capturedWSWrite {
	t.Helper()
	select {
	case data := <-writes:
		if len(data) < 4 {
			t.Fatalf("captured message is too short: %x", data)
		}
		rawEMsg := binary.LittleEndian.Uint32(data[:4])
		return capturedWSWrite{
			emsg: steamlang.NewEMsg(rawEMsg),
			data: data,
		}
	case <-time.After(5 * time.Second):
		t.Fatal("connection did not receive a message")
		return capturedWSWrite{}
	}
}

type captureWSConnection struct {
	writes    chan []byte
	closed    chan struct{}
	closeOnce sync.Once
}

func (c *captureWSConnection) Read() (*protocol.Packet, error) {
	<-c.closed
	return nil, io.EOF
}

func (c *captureWSConnection) Write(message []byte) error {
	c.writes <- append([]byte(nil), message...)
	return nil
}

func (c *captureWSConnection) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
	})
	return nil
}

func (c *captureWSConnection) SetReadTimeout(time.Duration) error {
	return nil
}

func (c *captureWSConnection) SetEncryptionKey([]byte) {}

func (c *captureWSConnection) IsEncrypted() bool {
	return false
}

func serializedClientHello(t *testing.T) []byte {
	t.Helper()
	version := uint32(steamlang.MsgClientLogon_CurrentProtocol)
	msg := protocol.NewClientMsgProtobuf(steamlang.EMsg_ClientHello, &steampb.CMsgClientHello{
		ProtocolVersion: &version,
	})
	var buf bytes.Buffer
	if err := msg.Serialize(&buf); err != nil {
		t.Fatalf("serialize ClientHello: %v", err)
	}
	return buf.Bytes()
}
