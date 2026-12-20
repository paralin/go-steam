package steam

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSteamDirectoryInitializeReturnsHTTPStatusBeforeJSONDecode(t *testing.T) {
	oldTransport := http.DefaultTransport
	body := &trackingReadCloser{r: strings.NewReader("not json"), maxChunk: 1}
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Status:     "502 Bad Gateway",
			Header:     make(http.Header),
			Body:       body,
		}, nil
	})
	defer func() { http.DefaultTransport = oldTransport }()

	err := new(steamDirectory).Initialize()
	if err == nil {
		t.Fatal("expected status error")
	}
	if err.Error() != "got non-200 response from Steam: status=502 body=not json" {
		t.Fatalf("error = %q", err)
	}
	if !body.sawEOF {
		t.Fatal("expected response body to be fully drained")
	}
	if !body.closed {
		t.Fatal("expected response body to be closed")
	}
}

func TestSteamDirectoryInitializeDrainsSuccessfulResponseBody(t *testing.T) {
	oldTransport := http.DefaultTransport
	body := &trackingReadCloser{
		r:        strings.NewReader(directoryBody("cmp1-sea1.steamserver.net:443") + strings.Repeat(" ", 4096)),
		maxChunk: 1,
	}
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       body,
		}, nil
	})
	defer func() { http.DefaultTransport = oldTransport }()

	if err := new(steamDirectory).Initialize(); err != nil {
		t.Fatal(err)
	}
	if !body.sawEOF {
		t.Fatal("expected response body to be fully drained")
	}
	if !body.closed {
		t.Fatal("expected response body to be closed")
	}
}

// TestSteamDirectoryPickFollowsRetiredServers checks that each pick reads the
// directory again, so a CM Steam retires after the first discovery is not
// dialed forever, and that a failed read keeps the last good snapshot.
func TestSteamDirectoryPickFollowsRetiredServers(t *testing.T) {
	oldTransport := http.DefaultTransport
	defer func() { http.DefaultTransport = oldTransport }()
	serve := func(status int, server string) {
		http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
			body := directoryBody(server)
			return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})
	}

	dir := new(steamDirectory)
	serve(http.StatusOK, "cmp1-sea1.steamserver.net:443")
	if got := dir.pick(context.Background()); got != "cmp1-sea1.steamserver.net:443" {
		t.Fatalf("first pick = %s", got)
	}
	serve(http.StatusOK, "cmp2-sea1.steamserver.net:443")
	if got := dir.pick(context.Background()); got != "cmp2-sea1.steamserver.net:443" {
		t.Fatalf("pick after the directory changed = %s", got)
	}
	serve(http.StatusBadGateway, "cmp3-sea1.steamserver.net:443")
	if got := dir.pick(context.Background()); got != "cmp2-sea1.steamserver.net:443" {
		t.Fatalf("pick after a failed refresh = %s", got)
	}
}

// TestSteamDirectoryKeepsOnlyWebSockets checks that TCP entries never reach
// pick, since Steam refuses logons on TCP CMs.
func TestSteamDirectoryKeepsOnlyWebSockets(t *testing.T) {
	oldTransport := http.DefaultTransport
	defer func() { http.DefaultTransport = oldTransport }()
	body := `{"response":{"serverlist":[` +
		`{"endpoint":"162.254.193.6:27017","type":"netfilter"},` +
		`{"endpoint":"cmp1-ord1.steamserver.net:443","type":"websockets"},` +
		`{"endpoint":"cmp1-ord1.steamserver.net:443","type":"websockets"}` +
		`],"success":true,"message":""}}`
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	dir := new(steamDirectory)
	if err := dir.Initialize(); err != nil {
		t.Fatal(err)
	}
	if len(dir.endpoints) != 1 || dir.endpoints[0] != "cmp1-ord1.steamserver.net:443" {
		t.Fatalf("endpoints = %v", dir.endpoints)
	}
}

// directoryBody renders a GetCMListForConnect response listing WebSocket CMs.
func directoryBody(endpoints ...string) string {
	var entries []string
	for _, endpoint := range endpoints {
		entries = append(entries, `{"endpoint":"`+endpoint+`","type":"websockets","realm":"steamglobal"}`)
	}
	return `{"response":{"serverlist":[` + strings.Join(entries, ",") + `],"success":true,"message":""}}`
}

type trackingReadCloser struct {
	r        *strings.Reader
	maxChunk int
	sawEOF   bool
	closed   bool
}

func (b *trackingReadCloser) Read(p []byte) (int, error) {
	if b.maxChunk > 0 && len(p) > b.maxChunk {
		p = p[:b.maxChunk]
	}
	n, err := b.r.Read(p)
	if err == io.EOF {
		b.sawEOF = true
	}
	return n, err
}

func (b *trackingReadCloser) Close() error {
	b.closed = true
	return nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}
