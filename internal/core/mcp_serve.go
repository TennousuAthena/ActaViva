package core

// How agents reach the tools of mcp.go: over a program's standard input and
// output (ServeMCP), or over HTTP (AgentHandler), which the app serves while
// it is open. Both speak the current protocol, where every request stands
// alone and says its version, and the ones before it, which begin with a
// handshake (modelcontextprotocol.io/specification/2026-07-28).

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	mcpModern = "2026-07-28"
	mcpMeta   = "io.modelcontextprotocol/"
	// mcpMost is the most bytes a message takes.
	mcpMost = 16 << 20
)

// mcpLegacy are the versions that begin with a handshake, newest first.
var mcpLegacy = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

func mcpVersions() []string { return append([]string{mcpModern}, mcpLegacy...) }

// Errors of JSON-RPC and of the protocol.
const (
	rpcParse       = -32700
	rpcInvalid     = -32600
	rpcNoMethod    = -32601
	rpcParams      = -32602
	rpcHeaders     = -32020
	rpcUnsupported = -32022
)

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
	status  int    // over HTTP
}

type mcpMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// asks says whether the message wants an answer: a notification has no id.
func (m mcpMessage) asks() bool { return len(m.ID) > 0 && string(m.ID) != "null" }

// version is the protocol version a request says it speaks, "" for one from
// before they did; complete says the rest it has to say is there too.
func (m mcpMessage) version() (v string, complete bool) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(m.Params, &p)
	_ = json.Unmarshal(p.Meta[mcpMeta+"protocolVersion"], &v)
	var can map[string]any
	return v, json.Unmarshal(p.Meta[mcpMeta+"clientCapabilities"], &can) == nil && can != nil
}

func unsupported(v string) *rpcError {
	return &rpcError{Code: rpcUnsupported, Message: "Unsupported protocol version", status: http.StatusBadRequest,
		Data: map[string]any{"supported": mcpVersions(), "requested": v}}
}

func serverInfo() map[string]any {
	return map[string]any{"name": "actaviva", "title": "ActaViva", "version": Project().Build}
}

// answer runs a request and gives its reply, and the status it has over HTTP.
func (m mcpMessage) answer(ctx context.Context) (map[string]any, int) {
	v, complete := m.version()
	modern := v != ""
	var res map[string]any
	var bad *rpcError
	switch {
	case modern && v != mcpModern:
		bad = unsupported(v)
	case modern && !complete:
		bad = &rpcError{Code: rpcParams, Message: "Missing _meta field " + mcpMeta + "clientCapabilities", status: http.StatusBadRequest}
	default:
		res, bad = m.run(ctx, modern)
	}
	if bad != nil {
		return map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": bad}, bad.status
	}
	if modern {
		res["resultType"] = "complete"
		res["_meta"] = map[string]any{mcpMeta + "serverInfo": serverInfo()}
	}
	return map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res}, http.StatusOK
}

func (m mcpMessage) run(ctx context.Context, modern bool) (map[string]any, *rpcError) {
	can := map[string]any{"tools": map[string]any{}}
	switch {
	case m.Method == "server/discover" && modern:
		return map[string]any{"supportedVersions": mcpVersions(), "capabilities": can, "instructions": mcpInstructions,
			"ttlMs": 3600_000, "cacheScope": "private"}, nil
	case m.Method == "initialize" && !modern:
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(m.Params, &p)
		v := p.ProtocolVersion
		if !slices.Contains(mcpLegacy, v) {
			v = mcpLegacy[0]
		}
		return map[string]any{"protocolVersion": v, "capabilities": can, "serverInfo": serverInfo(), "instructions": mcpInstructions}, nil
	case m.Method == "ping" && !modern:
		return map[string]any{}, nil
	case m.Method == "tools/list":
		res := map[string]any{"tools": ToolList()}
		if modern { // the user can change what agents may do at any time
			res["ttlMs"], res["cacheScope"] = 0, "private"
		}
		return res, nil
	case m.Method == "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		text, err := CallTool(ctx, p.Name, p.Arguments)
		if err != nil {
			text = tr("错误：") + err.Error()
		}
		res := map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}
		if err != nil {
			res["isError"] = true
		}
		return res, nil
	}
	bad := &rpcError{Code: rpcNoMethod, Message: "Method not found: " + m.Method, status: http.StatusOK}
	if modern {
		bad.status = http.StatusNotFound
	}
	return nil, bad
}

// ServeMCP answers MCP requests on r, one a line, and writes replies to w
// until r ends.
func ServeMCP(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), mcpMost)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for sc.Scan() {
		var m mcpMessage
		if json.Unmarshal(sc.Bytes(), &m) != nil || !m.asks() {
			continue
		}
		reply, _ := m.answer(ctx)
		if err := enc.Encode(reply); err != nil {
			return err
		}
	}
	return sc.Err()
}

// MARK: - Over HTTP

// AgentHandler is the MCP server over HTTP (Streamable HTTP, one JSON reply
// per request). Every request needs the key, as a bearer token.
func AgentHandler(key func() string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A web page has no business here, whatever name it reached this by.
		if !localOrigin(r.Header.Get("Origin")) {
			refuse(w, http.StatusForbidden, rpcInvalid, "Origin not allowed")
			return
		}
		given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if k := key(); k == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(given)), []byte(k)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="actaviva"`)
			refuse(w, http.StatusUnauthorized, rpcInvalid, tr("密钥无效，请在 ActaViva 的 设置 › Agent 中重新复制"))
			return
		}
		if r.Method != http.MethodPost { // no streams, no sessions
			w.Header().Set("Allow", http.MethodPost)
			refuse(w, http.StatusMethodNotAllowed, rpcInvalid, "Method not allowed")
			return
		}
		if t, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); !strings.EqualFold(strings.TrimSpace(t), "application/json") {
			refuse(w, http.StatusUnsupportedMediaType, rpcInvalid, "Content-Type must be application/json")
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpMost))
		if err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				refuse(w, http.StatusRequestEntityTooLarge, rpcInvalid, "Message too large")
			} else {
				refuse(w, http.StatusBadRequest, rpcParse, "Could not read the message")
			}
			return
		}
		if raw = bytes.TrimSpace(raw); len(raw) > 0 && raw[0] == '[' {
			refuse(w, http.StatusBadRequest, rpcInvalid, "Send one message at a time")
			return
		}
		var m mcpMessage
		if json.Unmarshal(raw, &m) != nil {
			refuse(w, http.StatusBadRequest, rpcParse, "Parse error")
			return
		}
		if m.Method == "" || string(m.ID) == "null" {
			refuse(w, http.StatusBadRequest, rpcInvalid, "Invalid request")
			return
		}
		if !m.asks() {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if bad := m.checkHeaders(r.Header); bad != nil {
			writeReply(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": bad})
			return
		}
		reply, status := m.answer(r.Context())
		writeReply(w, status, reply)
	})
}

// checkHeaders checks that what a request's headers say of it, for anything
// between, is what its body says.
func (m mcpMessage) checkHeaders(h http.Header) *rpcError {
	mismatch := func(name, header, body string) *rpcError {
		return &rpcError{Code: rpcHeaders, Message: fmt.Sprintf("Header mismatch: %s is %q, the body says %q", name, header, body)}
	}
	said := h.Get("MCP-Protocol-Version")
	v, _ := m.version()
	if v == "" {
		switch {
		case said == "" || slices.Contains(mcpLegacy, said):
			return nil // from before the headers
		case said != mcpModern:
			return unsupported(said)
		}
		return &rpcError{Code: rpcParams, Message: "Missing _meta field " + mcpMeta + "protocolVersion"}
	}
	if said != v {
		return mismatch("MCP-Protocol-Version", said, v)
	}
	if v != mcpModern {
		return unsupported(v)
	}
	if x := h.Get("Mcp-Method"); x != m.Method {
		return mismatch("Mcp-Method", x, m.Method)
	}
	if m.Method == "tools/call" {
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if x, ok := headerText(h.Get("Mcp-Name")); !ok || x != p.Name {
			return mismatch("Mcp-Name", h.Get("Mcp-Name"), p.Name)
		}
	}
	return nil
}

// headerText reads a header's value: plain, or =?base64?…?= for what a
// header can't hold.
func headerText(s string) (string, bool) {
	in, ok := strings.CutPrefix(s, "=?base64?")
	if !ok || !strings.HasSuffix(in, "?=") {
		return s, true
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(in, "?="))
	return string(raw), err == nil
}

// localOrigin says whether a request comes from no web page, or from one of
// this computer.
func localOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

func refuse(w http.ResponseWriter, status, code int, message string) {
	writeReply(w, status, map[string]any{"jsonrpc": "2.0", "error": rpcError{Code: code, Message: message}})
}

func writeReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// MARK: - Agents at work in this process

var (
	// agentWrites has agents change the library one at a time.
	agentWrites sync.Mutex
	agentBusy   atomic.Int32
)

// ByAgent says whether an agent is changing the library in this process now,
// for the window to read again what it shows.
func ByAgent() bool { return agentBusy.Load() > 0 }
