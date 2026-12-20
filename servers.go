package steam

import (
	"math/rand"
	"time"

	"github.com/paralin/go-steam/netutil"
)

// CMWebSockets lists worldwide WebSocket CMs, as host:port, for Connect to
// use before any directory fetch succeeds.
//
// Regenerate with:
// curl -fsSL "https://api.steampowered.com/ISteamDirectory/GetCMListForConnect/v1/?cellid=<cell>" | jq -r '.response.serverlist[].endpoint'
var CMWebSockets = []string{
	"cmp1-sea1.steamserver.net:443",
	"cmp2-sea1.steamserver.net:443",
	"cmp1-lax1.steamserver.net:443",
	"cmp2-lax1.steamserver.net:443",
	"cmp1-ord1.steamserver.net:443",
	"cmp2-ord1.steamserver.net:443",
	"cmp1-iad1.steamserver.net:443",
	"cmp2-iad1.steamserver.net:443",
	"cmp1-atl3.steamserver.net:443",
	"cmp2-atl3.steamserver.net:443",
	"cmp1-dfw2.steamserver.net:443",
	"cmp2-dfw2.steamserver.net:443",
	"cmp1-ams1.steamserver.net:443",
	"cmp1-fra1.steamserver.net:443",
	"cmp2-fra1.steamserver.net:443",
	"cmp1-fra2.steamserver.net:443",
	"cmp2-fra2.steamserver.net:443",
	"cmp2-sto2.steamserver.net:443",
	"cmp1-gru1.steamserver.net:443",
	"cmp2-gru1.steamserver.net:443",
	"cmp1-hkg1.steamserver.net:443",
	"cmp2-sgp1.steamserver.net:443",
	"cmp1-tyo3.steamserver.net:443",
}

// CMServers contains a list of worldwide TCP servers for ConnectTo. Steam
// no longer completes a logon on a TCP CM; Connect uses CMWebSockets.
//
// Regenerate with:
// curl -fsSL "https://api.steampowered.com/ISteamDirectory/GetCMList/v1/?cellId=0" | jq -r '.response.serverlist[]'
var CMServers = []string{
	"205.196.6.134:27017",
	"205.196.6.148:27017",
	"162.254.195.66:27017",
	"162.254.195.71:27017",
	"162.254.194.36:27017",
	"162.254.194.52:27017",
	"162.254.193.102:27017",
	"162.254.193.74:27017",
	"162.254.199.163:27017",
	"162.254.199.181:27017",
	"162.254.192.100:27017",
	"162.254.192.101:27017",
	"162.254.196.83:27017",
	"162.254.196.68:27017",
	"162.254.196.84:27017",
	"162.254.196.67:27017",
	"185.25.182.20:27017",
	"185.25.182.52:27017",
	"155.133.248.39:27017",
	"155.133.248.38:27017",
	"155.133.246.51:27017",
	"155.133.246.35:27017",
	"162.254.197.38:27017",
	"155.133.226.76:27017",
	"162.254.197.40:27017",
	"162.254.197.54:27017",
	"155.133.226.78:27017",
	"155.133.226.74:27017",
	"155.133.226.75:27017",
	"162.254.197.39:27017",
	"162.254.198.44:27017",
	"162.254.198.104:27017",
	"162.254.198.46:27017",
	"155.133.252.40:27017",
	"155.133.252.54:27017",
	"155.133.252.39:27017",
	"146.66.155.54:27017",
	"146.66.155.38:27017",
	"155.133.230.50:27017",
	"155.133.230.34:27017",
	"45.121.184.21:27017",
	"45.121.184.22:27017",
	"45.121.184.23:27017",
	"45.121.184.20:27017",
	"103.28.54.169:27017",
	"103.28.54.187:27017",
	"103.28.54.173:27017",
	"103.28.54.181:27017",
	"103.28.54.185:27017",
	"103.28.54.171:27017",
	"103.28.54.162:27017",
	"103.28.54.178:27017",
	"103.28.54.165:27017",
	"155.133.227.50:27017",
	"155.133.227.55:27017",
	"155.133.227.34:27017",
	"155.133.227.39:27017",
	"103.10.124.124:27017",
	"103.10.124.123:27017",
	"103.10.124.125:27017",
	"103.10.124.122:27017",
	"155.133.255.100:27017",
	"155.133.255.164:27017",
	"155.133.249.180:27017",
	"155.133.249.164:27017",
	"103.10.125.42:27017",
	"103.10.125.24:27017",
	"155.133.238.195:27017",
	"155.133.238.179:27017",
	"155.133.244.34:27017",
	"155.133.244.50:27017",
	"155.133.225.20:27017",
	"155.133.225.21:27017",
	"146.66.152.44:27017",
	"146.66.152.38:27017",
	"146.66.152.43:27017",
	"146.66.152.39:27017",
	"155.133.224.23:27017",
	"155.133.224.22:27017",
	"185.25.183.36:27017",
	"185.25.183.52:27017",
}

// GetRandomCM returns a random server from a built-in IP list.
//
// Steam no longer completes a logon on a TCP CM; prefer Client.Connect(),
// which uses WebSocket CMs from the Steam Directory.
func GetRandomCM() *netutil.PortAddr {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	addr := netutil.ParsePortAddr(CMServers[rng.Int31n(int32(len(CMServers)))])
	if addr == nil {
		panic("invalid address in CMServers slice")
	}
	return addr
}
