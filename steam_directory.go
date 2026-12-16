package steam

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/aperturerobotics/fastjson"
	"github.com/paralin/go-steam/netutil"
	"github.com/pkg/errors"
)

// InitializeSteamDirectory fetches Steam's WebSocket and TCP CM directories within fifteen seconds each.
// It succeeds when either list is usable; Connect prefers WebSocket CMs.
func InitializeSteamDirectory() error {
	wsErr := steamDirectoryCache.InitializeWebSocketContext(context.Background())
	tcpErr := steamDirectoryCache.Initialize()
	if wsErr == nil || tcpErr == nil {
		return nil
	}
	return tcpErr
}

// webSocketDirectoryTTL is how long a WebSocket CM list is reused before rediscovery.
const webSocketDirectoryTTL = 30 * time.Minute

// steamDirectoryCache shares discovered addresses across authenticated clients.
var steamDirectoryCache = &steamDirectory{}

// steamDirectory guards the current CM address list.
type steamDirectory struct {
	// mtx guards servers; network I/O never holds this lock.
	mtx sync.RWMutex
	// servers contains parsed addresses from the latest successful discovery.
	servers []*netutil.PortAddr
	// webSocketServers contains "host:port" WebSocket CM endpoints from GetCMListForConnect.
	webSocketServers []string
	// webSocketFetchedAt records when webSocketServers was last replaced.
	webSocketFetchedAt time.Time
}

// Initialize fetches the directory with the default bounded discovery lifetime.
func (sd *steamDirectory) Initialize() error { return sd.InitializeContext(context.Background()) }

// InitializeContext fetches and validates Steam's public CM address list.
func (sd *steamDirectory) InitializeContext(ctx context.Context) error {
	// Bound discovery independently from the lifetime of a connected Steam client.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.steampowered.com/ISteamDirectory/GetCMList/v1/?cellId=0", nil)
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

	// Parse actual addresses before replacing the last useful directory snapshot.
	var parser fastjson.Parser
	value, err := parser.ParseBytes(body)
	if err != nil {
		return err
	}
	if value.GetUint("response", "result") != 1 {
		return errors.New("Steam directory request failed")
	}
	var servers []*netutil.PortAddr
	for _, entry := range value.GetArray("response", "serverlist") {
		address, err := entry.StringBytes()
		if err != nil {
			return err
		}
		parsed := netutil.ParsePortAddr(string(address))
		if parsed == nil {
			return errors.New("Steam directory returned an invalid address")
		}
		servers = append(servers, parsed)
	}
	if len(servers) == 0 {
		return errors.New("Steam directory returned no servers")
	}
	sd.mtx.Lock()
	sd.servers = servers
	sd.mtx.Unlock()
	return nil
}

// GetRandomCM returns a parsed address from an initialized directory.
func (sd *steamDirectory) GetRandomCM() *netutil.PortAddr {
	sd.mtx.RLock()
	defer sd.mtx.RUnlock()
	return sd.servers[rand.IntN(len(sd.servers))]
}

// IsInitialized reports whether discovery has supplied usable CM addresses.
func (sd *steamDirectory) IsInitialized() bool {
	sd.mtx.RLock()
	defer sd.mtx.RUnlock()
	return len(sd.servers) != 0
}

// InitializeWebSocketContext fetches Steam's WebSocket CM endpoints from GetCMListForConnect.
// The legacy GetCMList TCP servers still accept sockets but no longer complete logons.
func (sd *steamDirectory) InitializeWebSocketContext(ctx context.Context) error {
	// Bound discovery independently from the lifetime of a connected Steam client.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.steampowered.com/ISteamDirectory/GetCMListForConnect/v1/?cellid=0&format=json", nil)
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

	// Keep only public WebSocket endpoints before replacing the last useful snapshot.
	var parser fastjson.Parser
	value, err := parser.ParseBytes(body)
	if err != nil {
		return err
	}
	if !value.GetBool("response", "success") {
		return errors.New("Steam directory request failed")
	}
	var servers []string
	for _, entry := range value.GetArray("response", "serverlist") {
		if string(entry.GetStringBytes("type")) != "websockets" {
			continue
		}
		if realm := string(entry.GetStringBytes("realm")); realm != "" && realm != "steamglobal" {
			continue
		}
		if endpoint := string(entry.GetStringBytes("endpoint")); endpoint != "" {
			servers = append(servers, endpoint)
		}
	}
	if len(servers) == 0 {
		return errors.New("Steam directory returned no websocket servers")
	}
	sd.mtx.Lock()
	sd.webSocketServers = servers
	sd.webSocketFetchedAt = time.Now()
	sd.mtx.Unlock()
	return nil
}

// HasFreshWebSocketCMs reports whether a WebSocket CM list was discovered within the TTL.
func (sd *steamDirectory) HasFreshWebSocketCMs() bool {
	sd.mtx.RLock()
	defer sd.mtx.RUnlock()
	return len(sd.webSocketServers) != 0 && time.Since(sd.webSocketFetchedAt) < webSocketDirectoryTTL
}

// GetRandomWebSocketCM returns a WebSocket CM endpoint, or "" when none was ever discovered.
// A stale list is still used, so a directory outage does not strand connected clients on TCP.
func (sd *steamDirectory) GetRandomWebSocketCM() string {
	sd.mtx.RLock()
	defer sd.mtx.RUnlock()
	if len(sd.webSocketServers) == 0 {
		return ""
	}
	return sd.webSocketServers[rand.IntN(len(sd.webSocketServers))]
}
