//go:build harmony

package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"actaviva/internal/core"
)

// The sandbox exposes no shell command. A user can grant a local MCP client
// access for this app session. Never listen on a LAN interface or at launch.
func localAgent(ctx context.Context, method string, r request) (any, error) {
	parent := os.Getppid()
	marker := filepath.Join(core.Home, "agent.running")
	s := core.LoadSettings()
	port := s.AgentPort
	if port == 0 {
		port = core.AgentPort
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	running := func() bool {
		b, e := os.ReadFile(marker)
		return e == nil && string(b) == strconv.Itoa(parent) && s.AgentNet == "loopback" && s.Agent != "off" && s.AgentKey != ""
	}
	switch method {
	case "agentSet":
		if r.Value != "off" && r.Value != "read" && r.Value != "manage" {
			return nil, os.ErrInvalid
		}
		if r.Value == "off" {
			s.Agent = "off"
			s.AgentNet = "off"
		} else {
			if r.Index != 0 && (r.Index < 1024 || r.Index > 65535) {
				return nil, os.ErrInvalid
			}
			if running() && r.Index != port {
				return nil, os.ErrInvalid
			}
			s.Agent = "read"
			if r.Value == "manage" {
				s.Agent = ""
			}
			s.AgentNet = "loopback"
			s.AgentPort = r.Index
			if s.AgentKey == "" {
				s.AgentKey = core.NewAgentKey()
				if s.AgentKey == "" {
					return nil, os.ErrPermission
				}
			}
		}
		if _, err := core.UpdateSettings(func(v *core.Settings) { v.Agent, v.AgentNet, v.AgentPort = s.Agent, s.AgentNet, s.AgentPort }); err != nil {
			return nil, err
		}
		return localAgent(ctx, "agentInfo", r)
	case "agentListen":
		if s.AgentNet != "loopback" || s.Agent == "off" || s.AgentKey == "" {
			return nil, os.ErrPermission
		}
		l, err := net.Listen("tcp4", address)
		if err != nil {
			return nil, err
		}
		defer l.Close()
		if err = os.WriteFile(marker, []byte(strconv.Itoa(parent)), 0600); err != nil {
			return nil, err
		}
		defer os.Remove(marker)
		enabled := func() string {
			now := core.LoadSettings()
			if os.Getppid() != parent || now.AgentNet != "loopback" || now.Agent == "off" || s.AgentPort != now.AgentPort {
				return ""
			}
			return now.AgentKey
		}
		mux := http.NewServeMux()
		mux.Handle("/mcp", core.AgentHandler(enabled))
		server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 25 * time.Second, IdleTimeout: 45 * time.Second}
		// Stop accepting first, then let the connection goroutines leave the
		// shared settings and database before the bridge closes the library.
		var connections sync.WaitGroup
		server.ConnState = func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				connections.Add(1)
			case http.StateClosed, http.StateHijacked:
				connections.Done()
			}
		}
		done := make(chan error, 1)
		go func() { defer close(done); done <- server.Serve(l) }()
		defer func() { _ = server.Close(); <-done; connections.Wait() }()
		tick := time.NewTicker(400 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return true, nil
			case <-tick.C:
				if enabled() == "" {
					return true, nil
				}
			case err := <-done:
				return nil, err
			}
		}
	case "agentRotate":
		if !running() || core.NewAgentKey() == "" {
			return nil, os.ErrPermission
		}
		return localAgent(ctx, "agentInfo", r)
	case "agentCopy":
		if !running() {
			return nil, os.ErrPermission
		}
		data, err := json.MarshalIndent(core.F{"mcpServers": core.F{"actaviva": core.F{"url": "http://" + address + "/mcp", "headers": core.F{"Authorization": "Bearer " + s.AgentKey}}}}, "", "  ")
		return string(data), err
	}
	mode := "off"
	if running() {
		mode = "read"
		if s.Agent == "" {
			mode = "manage"
		}
	}
	return core.F{"mode": mode, "port": port, "url": "http://" + address + "/mcp"}, nil
}
