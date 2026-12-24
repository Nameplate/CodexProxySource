package shared

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
)

//go:embed recent.sql
var RecentSQL string

//go:embed advice.json
var adviceJSON []byte

type rule struct {
	Endpoint, Proxy, HTTP string
	WebSocket             []string
	WebSocketPrefix       string
	Advice                string
}

var advice []rule

func init() {
	if err := json.Unmarshal(adviceJSON, &advice); err != nil {
		panic(err)
	}
}

func Recommend(endpoint, proxy, http, ws string) string {
	for _, r := range advice {
		if (r.Endpoint == "" || r.Endpoint == endpoint) &&
			(r.Proxy == "" || r.Proxy == proxy) &&
			(r.HTTP == "" || r.HTTP == http) &&
			(r.WebSocket == nil || slices.Contains(r.WebSocket, ws)) &&
			strings.HasPrefix(ws, r.WebSocketPrefix) {
			return r.Advice
		}
	}
	return ""
}
