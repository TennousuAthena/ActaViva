package main

import (
	"encoding/json"
	"strings"
	"testing"
)

type agentConfig struct {
	Servers map[string]struct {
		Type, URL, Command string
		Args               []string
		Headers            map[string]string
	} `json:"mcpServers"`
}

// What connects an agent is the configuration MCP clients take, whole when
// copied, and an address that isn't this computer's isn't written into it.
func TestAgentConfig(t *testing.T) {
	read := func(raw string) agentConfig {
		t.Helper()
		var c agentConfig
		if err := json.Unmarshal([]byte(raw), &c); err != nil || len(c.Servers) != 1 {
			t.Fatalf("%s: %v", raw, err)
		}
		return c
	}
	x := read(networkConfig("127.0.0.1", 17373, "av_key")).Servers["actaviva"]
	if x.Type != "http" || x.URL != "http://127.0.0.1:17373/mcp" || x.Headers["Authorization"] != "Bearer av_key" {
		t.Errorf("over the network it is %+v", x)
	}
	if x := read(networkConfig(`evil"; rm`, 17373, "k")).Servers["actaviva"]; x.URL != "http://127.0.0.1:17373/mcp" {
		t.Errorf("a made-up address gives %s", x.URL)
	}
	raw, err := Library{}.AgentConfig()
	if err != nil {
		t.Fatal(err)
	}
	if x := read(raw).Servers["actaviva"]; x.Command == "" || len(x.Args) != 1 || x.Args[0] != "mcp" {
		t.Errorf("by a command it is %+v", x)
	}
	for _, h := range agentHosts() {
		if strings.HasPrefix(h, "127.") || strings.HasPrefix(h, "169.254.") || strings.HasPrefix(h, "198.18.") {
			t.Errorf("%s isn't an address others reach", h)
		}
	}
}
