package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// What connects an agent over the network is whole when copied, and an
// address that isn't this computer's isn't written into it.
func TestNetworkSetup(t *testing.T) {
	x := networkSetup("127.0.0.1", 17373, "av_key")
	if x.URL != "http://127.0.0.1:17373/mcp" || !strings.HasSuffix(x.Claude, `--transport http actaviva http://127.0.0.1:17373/mcp --header "Authorization: Bearer av_key"`) {
		t.Errorf("Claude Code connects with %s", x.Claude)
	}
	if want := "[mcp_servers.actaviva]\nurl = \"http://127.0.0.1:17373/mcp\"\nhttp_headers = { Authorization = \"Bearer av_key\" }"; x.Codex != want {
		t.Errorf("Codex connects with %s", x.Codex)
	}
	var c struct {
		Servers map[string]struct {
			Type, URL string
			Headers   map[string]string
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(x.JSON), &c); err != nil || c.Servers["actaviva"].URL != x.URL || c.Servers["actaviva"].Headers["Authorization"] != "Bearer av_key" || c.Servers["actaviva"].Type != "http" {
		t.Errorf("others connect with %s (%v)", x.JSON, err)
	}
	if x := networkSetup(`evil"; rm`, 17373, "k"); x.URL != "http://127.0.0.1:17373/mcp" {
		t.Errorf("a made-up address gives %s", x.URL)
	}
	for _, h := range agentHosts() {
		if strings.HasPrefix(h, "127.") || strings.HasPrefix(h, "169.254.") || strings.HasPrefix(h, "198.18.") {
			t.Errorf("%s isn't an address others reach", h)
		}
	}
}
