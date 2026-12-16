package steam

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	. "github.com/paralin/go-steam/protocol"
	"github.com/pkg/errors"
)

// webSocketHandshakeTimeout bounds the TLS and HTTP upgrade of a CM socket.
const webSocketHandshakeTimeout = 15 * time.Second

// webSocketCloseTimeout bounds the courtesy close frame sent before dropping the socket.
const webSocketCloseTimeout = time.Second

// webSocketDialer opens CM sockets; tests replace it to trust a local TLS server.
var webSocketDialer = &websocket.Dialer{
	Proxy:            http.ProxyFromEnvironment,
	HandshakeTimeout: webSocketHandshakeTimeout,
}

// webSocketConnection carries exactly one Steam message per binary frame.
// TLS replaces Steam's channel encryption, so no session key is ever negotiated.
type webSocketConnection struct {
	// conn is the upgraded CM socket.
	conn *websocket.Conn
	// readTimeout bounds each complete frame after authenticated heartbeat setup.
	readTimeout atomic.Int64
}

// webSocketURL returns the CM socket URL for a directory "host:port" endpoint.
func webSocketURL(endpoint string) string {
	return "wss://" + endpoint + "/cmsocket/"
}

// dialWebSocketContext opens a WebSocket transport within the caller's dial deadline.
func dialWebSocketContext(ctx context.Context, endpoint string) (*webSocketConnection, error) {
	conn, resp, err := webSocketDialer.DialContext(ctx, webSocketURL(endpoint), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, errors.Wrapf(err, "dial Steam websocket %s", endpoint)
	}
	return &webSocketConnection{conn: conn}, nil
}

// Read receives one complete Steam message, skipping non-binary frames.
func (c *webSocketConnection) Read() (*Packet, error) {
	for {
		// Renew the liveness deadline only after the preceding complete frame arrived.
		if timeout := time.Duration(c.readTimeout.Load()); timeout > 0 {
			if err := c.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
				return nil, err
			}
		}
		messageType, data, err := c.conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		if messageType != websocket.BinaryMessage {
			continue
		}
		return NewPacket(data)
	}
}

// Write sends one message as a binary frame. This may only be used by one goroutine at a time.
func (c *webSocketConnection) Write(message []byte) error {
	return c.conn.WriteMessage(websocket.BinaryMessage, message)
}

// Close sends a best-effort close frame, then releases the socket and interrupts blocked I/O.
func (c *webSocketConnection) Close() error {
	// WriteControl is safe to call concurrently with the writer goroutine.
	_ = c.conn.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		time.Now().Add(webSocketCloseTimeout),
	)
	return c.conn.Close()
}

// SetReadTimeout updates the current read and the deadline for subsequent frames.
func (c *webSocketConnection) SetReadTimeout(timeout time.Duration) error {
	c.readTimeout.Store(int64(timeout))
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	return c.conn.SetReadDeadline(deadline)
}

// SetEncryptionKey ignores channel keys because TLS already protects the socket.
func (c *webSocketConnection) SetEncryptionKey([]byte) {}

// IsEncrypted reports that TLS protects the socket from the first frame.
func (c *webSocketConnection) IsEncrypted() bool { return true }
