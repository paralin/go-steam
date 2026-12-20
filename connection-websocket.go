package steam

import (
	"context"
	"sync"
	"time"

	websocket "github.com/aperturerobotics/go-websocket"
	. "github.com/paralin/go-steam/protocol"
	"github.com/pkg/errors"
)

// webSocketReadLimit bounds one Steam message. A CM sends a large Multi as one
// frame, so this sits well above the largest batch seen in practice.
const webSocketReadLimit = 32 * 1024 * 1024

// webSocketURL returns the CM socket URL for a directory endpoint such as
// "cmp1-sea1.steamserver.net:443".
func webSocketURL(endpoint string) string { return "wss://" + endpoint + "/cmsocket/" }

// wsConnection carries one Steam message per binary WebSocket frame. TLS
// encrypts the transport, so Steam skips its channel encryption handshake and
// the session is usable as soon as the socket opens.
type wsConnection struct {
	// conn is the open WebSocket.
	conn *websocket.Conn

	// mtx guards the read timeout and the pending read's deadline.
	mtx sync.Mutex
	// readTimeout bounds each read; zero disables the deadline.
	readTimeout time.Duration
	// cancelRead ends the pending read, or is nil between reads.
	cancelRead context.CancelFunc
	// readTimer cancels the pending read when its deadline passes.
	readTimer *time.Timer
}

// dialWebSocketContext opens a WebSocket transport within the caller's dial
// deadline. The deadline covers only the handshake.
func dialWebSocketContext(ctx context.Context, url string) (*wsConnection, error) {
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(webSocketReadLimit)
	return &wsConnection{conn: conn}, nil
}

// Read receives one binary frame as a protocol packet. Steam sends only binary
// frames, so any other frame type is a protocol error.
func (c *wsConnection) Read() (*Packet, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.mtx.Lock()
	c.cancelRead = cancel
	if c.readTimeout > 0 {
		c.readTimer = time.AfterFunc(c.readTimeout, cancel)
	}
	c.mtx.Unlock()

	typ, data, err := c.conn.Read(ctx)

	c.mtx.Lock()
	if c.readTimer != nil {
		c.readTimer.Stop()
		c.readTimer = nil
	}
	c.cancelRead = nil
	c.mtx.Unlock()
	if err != nil {
		return nil, err
	}
	if typ != websocket.MessageBinary {
		return nil, errors.Errorf("unexpected WebSocket message type %v", typ)
	}
	return NewPacket(data)
}

// Write sends one message as a binary frame. This may only be used by one
// goroutine at a time.
func (c *wsConnection) Write(message []byte) error {
	return c.conn.Write(context.Background(), websocket.MessageBinary, message)
}

// Close releases the socket and interrupts blocked readers and writers.
func (c *wsConnection) Close() error {
	return c.conn.CloseNow()
}

// SetReadTimeout updates the pending read's deadline and the deadline for
// subsequent frames. An expired deadline closes the socket.
func (c *wsConnection) SetReadTimeout(timeout time.Duration) error {
	c.mtx.Lock()
	defer c.mtx.Unlock()
	c.readTimeout = timeout
	if c.cancelRead == nil {
		return nil
	}
	if c.readTimer != nil {
		c.readTimer.Stop()
		c.readTimer = nil
	}
	if timeout > 0 {
		c.readTimer = time.AfterFunc(timeout, c.cancelRead)
	}
	return nil
}

// SetEncryptionKey ignores channel keys; TLS already encrypts the socket.
func (c *wsConnection) SetEncryptionKey([]byte) {}

// IsEncrypted reports true because TLS encrypts the socket from the start.
func (c *wsConnection) IsEncrypted() bool { return true }
