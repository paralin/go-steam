package steam

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/aperturerobotics/fastjson"
	"github.com/pkg/errors"
)

// steamDirectoryURL lists the CMs Steam wants clients to connect to. Since
// December 2026 it lists only WebSocket endpoints: TCP CMs still accept a
// socket and the encryption handshake but answer ClientLogon with
// ServiceUnavailable.
const steamDirectoryURL = "https://api.steampowered.com/ISteamDirectory/GetCMListForConnect/v1/?cellid=0"

// InitializeSteamDirectory fetches Steam's CM directory within fifteen seconds.
func InitializeSteamDirectory() error { return steamDirectoryCache.Initialize() }

// steamDirectoryCache shares discovered endpoints across clients.
var steamDirectoryCache = &steamDirectory{}

// steamDirectory guards the current WebSocket CM endpoint list.
type steamDirectory struct {
	// mtx guards endpoints; network I/O never holds this lock.
	mtx sync.RWMutex
	// endpoints holds host:port WebSocket CMs from the latest successful
	// discovery, without duplicates.
	endpoints []string
}

// Initialize fetches the directory with the default bounded discovery lifetime.
func (sd *steamDirectory) Initialize() error { return sd.InitializeContext(context.Background()) }

// InitializeContext fetches Steam's CM list and keeps its WebSocket endpoints.
// A failed fetch leaves the previous snapshot in place.
func (sd *steamDirectory) InitializeContext(ctx context.Context) error {
	// Bound discovery independently from the lifetime of a connected Steam client.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, steamDirectoryURL, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024+1))
	if err != nil {
		return err
	}
	if len(body) > 1024*1024 {
		return errors.New("Steam directory response exceeds one MiB")
	}
	if response.StatusCode != http.StatusOK {
		return errors.Errorf("got non-200 response from Steam: status=%d body=%s", response.StatusCode, string(body))
	}

	// Parse the WebSocket endpoints before replacing the last useful snapshot.
	var parser fastjson.Parser
	value, err := parser.ParseBytes(body)
	if err != nil {
		return err
	}
	if !value.GetBool("response", "success") {
		return errors.New("Steam directory request failed")
	}
	var endpoints []string
	seen := make(map[string]bool)
	for _, entry := range value.GetArray("response", "serverlist") {
		endpoint := string(entry.GetStringBytes("endpoint"))
		if string(entry.GetStringBytes("type")) != "websockets" || endpoint == "" || seen[endpoint] {
			continue
		}
		seen[endpoint] = true
		endpoints = append(endpoints, endpoint)
	}
	if len(endpoints) == 0 {
		return errors.New("Steam directory returned no WebSocket servers")
	}
	sd.mtx.Lock()
	sd.endpoints = endpoints
	sd.mtx.Unlock()
	return nil
}

// pick fetches the directory again and returns a random WebSocket CM from the
// latest successful discovery, or from the built-in CMWebSockets when none has
// succeeded. Steam retires CMs while a process runs, so each connection
// attempt reads the current directory rather than one from process start; a
// failed fetch keeps the previous snapshot. Each call costs one directory
// request of a few KiB, bounded by ctx and fifteen seconds.
func (sd *steamDirectory) pick(ctx context.Context) string {
	_ = sd.InitializeContext(ctx)
	sd.mtx.RLock()
	defer sd.mtx.RUnlock()
	if len(sd.endpoints) != 0 {
		return sd.endpoints[rand.IntN(len(sd.endpoints))]
	}
	return CMWebSockets[rand.IntN(len(CMWebSockets))]
}
