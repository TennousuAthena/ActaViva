package main

// Agents (设置 › Agent): what they may do, the MCP server over HTTP while
// the app is open, and how to connect one, by a command or over the network.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"actaviva/internal/core"
)

// MARK: - The server over HTTP

var agents = struct {
	sync.Mutex
	server *http.Server
	addr   string // where it listens
	err    string // why it doesn't
}{}

// serveAgents has the MCP server listen as the settings say: for programs of
// this computer, for others on its networks too, or not at all.
func serveAgents() {
	agents.Lock()
	defer agents.Unlock()
	s := core.LoadSettings()
	want := ""
	if s.Agent != "off" && s.AgentNet != "off" {
		want = net.JoinHostPort("127.0.0.1", strconv.Itoa(agentPort(s)))
		if s.AgentNet == "lan" {
			want = net.JoinHostPort("", strconv.Itoa(agentPort(s)))
		}
	}
	if want != "" && want == agents.addr {
		return
	}
	stopAgentsLocked()
	if want == "" {
		return
	}
	ln, err := net.Listen("tcp", want)
	if err != nil {
		log.Printf("agents: %v", err)
		agents.err = tr("端口 %d 已被占用", agentPort(s))
		return
	}
	core.AgentKey() // there from the start
	mux := http.NewServeMux()
	mux.Handle("/mcp", core.AgentHandler(core.AgentKey))
	// A question to the AI service can take minutes, so replies have no limit.
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	agents.server, agents.addr = srv, want
	log.Printf("agents: listening on %s", ln.Addr())
	go func() { _ = srv.Serve(ln) }()
}

// stopAgents drains active MCP HTTP requests before core.Close. Returns false
// if ctx expires while a request handler is still running.
func stopAgents(ctx context.Context) bool {
	agents.Lock()
	srv := agents.server
	agents.server, agents.addr, agents.err = nil, "", ""
	agents.Unlock()
	if srv == nil {
		return true
	}
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
		return false
	}
	return true
}

func stopAgentsLocked() {
	if agents.server != nil {
		_ = agents.server.Close()
	}
	agents.server, agents.addr, agents.err = nil, "", ""
}

func agentPort(s core.Settings) int {
	if s.AgentPort > 0 {
		return s.AgentPort
	}
	return core.AgentPort
}

// agentHosts are the addresses other computers may reach this one by, the
// network it is plugged into first, then virtual ones, then its own name.
func agentHosts() []string {
	near, far := []string{}, []string{}
	ifs, _ := net.Interfaces()
	shared := netip.MustParsePrefix("100.64.0.0/10")
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() && !shared.Contains(p.Addr()) {
				continue
			}
			if i.Flags&net.FlagBroadcast != 0 {
				near = append(near, p.Addr().String())
			} else {
				far = append(far, p.Addr().String())
			}
		}
	}
	out := append(near, far...)
	if h, err := os.Hostname(); err == nil && strings.HasSuffix(h, ".local") {
		out = append(out, h)
	}
	return out
}

// MARK: - For the page

// SetAgentAccess says what agents may do: "" reads and manages, "read" only
// reads, "off" neither.
func (Library) SetAgentAccess(mode string) error {
	if mode != "" && mode != "read" && mode != "off" {
		return i18n.Error("未知的权限")
	}
	_, err := core.UpdateSettings(func(s *core.Settings) { s.Agent = mode })
	serveAgents()
	return err
}

// AgentNetwork is how agents reach the library over the network.
type AgentNetwork struct {
	// Mode is "" for programs of this computer, "lan" for others too, "off".
	Mode string `json:"mode"`
	Port int    `json:"port"`
	// Error says why it doesn't listen although it should.
	Error string `json:"error"`
	// Hosts are the addresses to reach it by.
	Hosts   []string `json:"hosts"`
	KeyHint string   `json:"key_hint"`
}

// AgentNetwork says how agents reach the library over the network now.
func (Library) AgentNetwork() AgentNetwork {
	s := core.LoadSettings()
	n := AgentNetwork{Mode: s.AgentNet, Port: agentPort(s), Hosts: []string{"127.0.0.1"}, KeyHint: core.MaskKey(core.AgentKey())}
	if s.AgentNet == "lan" {
		if h := agentHosts(); len(h) > 0 {
			n.Hosts = h
		}
	}
	agents.Lock()
	n.Error = agents.err
	agents.Unlock()
	return n
}

// SetAgentNetwork says who reaches the library over the network, and at
// which port.
func (l Library) SetAgentNetwork(mode string, port int) (AgentNetwork, error) {
	if mode != "" && mode != "lan" && mode != "off" {
		return l.AgentNetwork(), i18n.Error("未知的访问范围")
	}
	if port < 1024 || port > 65535 {
		return l.AgentNetwork(), i18n.Error("端口应在 1024 到 65535 之间")
	}
	if port == core.AgentPort {
		port = 0
	}
	_, err := core.UpdateSettings(func(s *core.Settings) { s.AgentNet, s.AgentPort = mode, port })
	serveAgents()
	return l.AgentNetwork(), err
}

// ResetAgentKey replaces the key; agents connected with the old one are out.
func (l Library) ResetAgentKey() (AgentNetwork, error) {
	if core.NewAgentKey() == "" {
		return l.AgentNetwork(), i18n.Error("无法保存密钥")
	}
	return l.AgentNetwork(), nil
}

// AgentConfig is what connects an agent by a command it starts, as the
// mcpServers entry MCP clients take.
func (Library) AgentConfig() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return mcpServers("\"command\": "+quoted(exe), "\"args\": [\"mcp\"]"), nil
}

// AgentNetworkConfig is what connects one over the network, at one of
// Hosts, with the key masked; CopyAgentNetworkConfig copies it whole.
func (Library) AgentNetworkConfig(host string) string {
	return networkConfig(host, agentPort(core.LoadSettings()), core.MaskKey(core.AgentKey()))
}

// CopyAgentNetworkConfig copies what connects an agent over the network,
// with the key, which never goes to the page.
func (Library) CopyAgentNetworkConfig(host string) error {
	return mygo.Clipboard.Write(transfer.TextData(networkConfig(host, agentPort(core.LoadSettings()), core.AgentKey())))
}

// CopyAgentKey copies the key alone, for clients that ask for it apart.
func (Library) CopyAgentKey() error { return mygo.Clipboard.Write(transfer.TextData(core.AgentKey())) }

func networkConfig(host string, port int, key string) string {
	if host != "127.0.0.1" && !slices.Contains(agentHosts(), host) {
		host = "127.0.0.1"
	}
	at := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/mcp"
	return mcpServers("\"type\": \"http\"", "\"url\": "+quoted(at), "\"headers\": { \"Authorization\": "+quoted("Bearer "+key)+" }")
}

// mcpServers is the configuration of one server, actaviva, by its fields.
func mcpServers(fields ...string) string {
	return "{\n  \"mcpServers\": {\n    \"actaviva\": {\n      " + strings.Join(fields, ",\n      ") + "\n    }\n  }\n}"
}

func quoted(s string) string { raw, _ := json.Marshal(s); return string(raw) }
