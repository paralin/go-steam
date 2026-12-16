package steam

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	. "github.com/paralin/go-steam/protocol"
	"github.com/pkg/errors"
)

const (
	steamWebSocketPath        = "/cmsocket/"
	maxWebSocketMessageLength = 64 * 1024 * 1024
)

// websocketConnection implements the Steam CM transport over a WebSocket.
type websocketConnection struct {
	// conn is the connected WebSocket client.
	conn *websocket.Conn
	// readTimeout bounds each complete message after authenticated heartbeat setup.
	readTimeout atomic.Int64
}

// dialWebSocketContext opens a Steam CM WebSocket transport within the caller's deadline.
func dialWebSocketContext(ctx context.Context, endpoint string) (*websocketConnection, error) {
	u, err := steamWebSocketURL(endpoint)
	if err != nil {
		return nil, err
	}
	dialer := websocket.Dialer{
		Proxy: http.ProxyFromEnvironment,
	}
	conn, resp, err := dialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, errors.Wrapf(err, "dial %s", u.Redacted())
	}
	conn.SetReadLimit(maxWebSocketMessageLength)
	return &websocketConnection{conn: conn}, nil
}

// steamWebSocketURL builds the Steam CM socket URL for a host:port endpoint.
func steamWebSocketURL(endpoint string) (*url.URL, error) {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return nil, errors.Wrap(err, "parse endpoint")
	}
	if host == "" || port == "" {
		return nil, errors.New("endpoint host and port must be set")
	}
	return &url.URL{
		Scheme: "wss",
		Host:   endpoint,
		Path:   steamWebSocketPath,
	}, nil
}

// Read receives one complete binary WebSocket message as one Steam packet.
// WebSocket CM messages do not use the TCP length/VT01 framing or channel cipher.
func (c *websocketConnection) Read() (*Packet, error) {
	for {
		if timeout := time.Duration(c.readTimeout.Load()); timeout > 0 {
			if err := c.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
				return nil, err
			}
		}
		messageType, data, err := c.conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		if messageType == websocket.TextMessage {
			return nil, errors.New("unexpected text message on Steam CM websocket")
		}
		if messageType != websocket.BinaryMessage || len(data) == 0 {
			continue
		}
		return NewPacket(data)
	}
}

// Write sends one serialized Steam message as one binary WebSocket message.
func (c *websocketConnection) Write(message []byte) error {
	return c.conn.WriteMessage(websocket.BinaryMessage, message)
}

// Close closes the WebSocket and interrupts blocked reads and writes.
func (c *websocketConnection) Close() error {
	return c.conn.Close()
}

// SetReadTimeout updates the current and subsequent message read deadlines.
func (c *websocketConnection) SetReadTimeout(timeout time.Duration) error {
	c.readTimeout.Store(int64(timeout))
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	return c.conn.SetReadDeadline(deadline)
}

// SetEncryptionKey is a no-op: WebSocket CM connections rely on TLS.
func (c *websocketConnection) SetEncryptionKey([]byte) {}

// IsEncrypted reports false because WebSocket CM connections do not use the
// TCP channel encryption handshake.
func (c *websocketConnection) IsEncrypted() bool {
	return false
}
