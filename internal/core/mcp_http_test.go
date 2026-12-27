package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type httpCall struct {
	method, body string
	headers      map[string]string
}

// over sends one request to the server over HTTP, with the key unless a
// header says otherwise ("-" for none).
func over(t *testing.T, at string, c httpCall) (int, map[string]any, http.Header) {
	t.Helper()
	if c.method == "" {
		c.method = http.MethodPost
	}
	r, err := http.NewRequest(c.method, at, strings.NewReader(c.body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Authorization", "Bearer secret")
	for k, v := range c.headers {
		if r.Header.Del(k); v != "-" {
			r.Header.Set(k, v)
		}
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s is not JSON", raw)
		}
	}
	return res.StatusCode, m, res.Header
}

func codeOf(m map[string]any) float64 {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(float64)
	return c
}

func agentServer(t *testing.T) string {
	t.Helper()
	s := httptest.NewServer(AgentHandler(func() string { return "secret" }))
	t.Cleanup(s.Close)
	return s.URL
}

const modernMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

// An agent from before 2026-07-28 shakes hands, then lists and calls.
func TestHTTPLegacy(t *testing.T) {
	id := meeting(t)
	at := agentServer(t)
	st, m, h := over(t, at, httpCall{body: `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{}}}`})
	res, _ := m["result"].(map[string]any)
	if st != 200 || res["protocolVersion"] != "2025-06-18" || res["instructions"] == nil || h.Get("Mcp-Session-Id") != "" {
		t.Errorf("the handshake gives %d %v", st, m)
	}
	if st, m, _ = over(t, at, httpCall{body: `{"jsonrpc":"2.0","method":"notifications/initialized"}`}); st != 202 || m != nil {
		t.Errorf("a notification gives %d %v", st, m)
	}
	old := map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	st, m, _ = over(t, at, httpCall{headers: old, body: `{"jsonrpc":"2.0","id":"a","method":"tools/list"}`})
	res, _ = m["result"].(map[string]any)
	if st != 200 || m["id"] != "a" || len(asList(res["tools"])) != len(ToolList()) || res["resultType"] != nil {
		t.Errorf("the tools are %d %v", st, m["error"])
	}
	st, m, _ = over(t, at, httpCall{headers: old, body: `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"actaviva_update","arguments":{"ids":["` + id + `"],"folder":"周会"}}}`})
	if st != 200 || GetRec(id).Folder != "周会" {
		t.Errorf("a call gives %d %v", st, m)
	}
	if st, m, _ = over(t, at, httpCall{headers: old, body: `{"jsonrpc":"2.0","id":3,"method":"nope"}`}); st != 200 || codeOf(m) != rpcNoMethod {
		t.Errorf("an unknown method gives %d %v", st, m)
	}
	// A version nobody speaks, and one newer than those that shake hands.
	if _, m, _ = over(t, at, httpCall{body: `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`}); m["result"].(map[string]any)["protocolVersion"] != mcpLegacy[0] {
		t.Errorf("a version of the future gives %v", m)
	}
	if st, m, _ = over(t, at, httpCall{headers: map[string]string{"MCP-Protocol-Version": "1999-01-01"}, body: `{"jsonrpc":"2.0","id":0,"method":"tools/list"}`}); st != 400 || codeOf(m) != rpcUnsupported {
		t.Errorf("a version of the past gives %d %v", st, m)
	}
}

// One of 2026-07-28 says its version in every request, in the body and in
// the headers, which have to agree.
func TestHTTPModern(t *testing.T) {
	id := meeting(t)
	at := agentServer(t)
	head := func(method, name string) map[string]string {
		h := map[string]string{"MCP-Protocol-Version": mcpModern, "Mcp-Method": method}
		if name != "" {
			h["Mcp-Name"] = name
		}
		return h
	}
	st, m, _ := over(t, at, httpCall{headers: head("server/discover", ""), body: `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{` + modernMeta + `}}`})
	res, _ := m["result"].(map[string]any)
	if st != 200 || res["resultType"] != "complete" || asList(res["supportedVersions"])[0] != mcpModern || res["ttlMs"] == nil || res["cacheScope"] == nil {
		t.Errorf("discovery gives %d %v", st, m)
	}
	st, m, _ = over(t, at, httpCall{headers: head("tools/list", ""), body: `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{` + modernMeta + `}}`})
	res, _ = m["result"].(map[string]any)
	if st != 200 || res["resultType"] != "complete" || res["ttlMs"] == nil || res["cacheScope"] != "private" || len(asList(res["tools"])) == 0 {
		t.Errorf("the tools are %d %v", st, m["error"])
	}
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"actaviva_transcript","arguments":{"id":"` + id + `"},` + modernMeta + `}}`
	for _, name := range []string{"actaviva_transcript", "=?base64?YWN0YXZpdmFfdHJhbnNjcmlwdA==?="} {
		if st, m, _ = over(t, at, httpCall{headers: head("tools/call", name), body: call}); st != 200 || !strings.Contains(m["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string), "L2 [00:05] 嘉慧") {
			t.Errorf("reading a transcript gives %d %v", st, m)
		}
	}
	for _, c := range []struct {
		what    string
		headers map[string]string
		body    string
		status  int
		code    float64
	}{
		{"another name", head("tools/call", "actaviva_get"), call, 400, rpcHeaders},
		{"no name", head("tools/call", ""), call, 400, rpcHeaders},
		{"another method", head("tools/list", "actaviva_transcript"), call, 400, rpcHeaders},
		{"no version in the headers", nil, call, 400, rpcHeaders},
		{"no version in the body", head("tools/list", ""), `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, 400, rpcParams},
		{"no capabilities", head("tools/list", ""), `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`, 400, rpcParams},
		{"an unknown version", map[string]string{"MCP-Protocol-Version": "2099-01-01", "Mcp-Method": "tools/list"}, strings.ReplaceAll(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{`+modernMeta+`}}`, mcpModern, "2099-01-01"), 400, rpcUnsupported},
		{"an unknown method", head("ping", ""), `{"jsonrpc":"2.0","id":1,"method":"ping","params":{` + modernMeta + `}}`, 404, rpcNoMethod},
	} {
		if st, m, _ := over(t, at, httpCall{headers: c.headers, body: c.body}); st != c.status || codeOf(m) != c.code || m["id"] != 1.0 {
			t.Errorf("%s gives %d %v", c.what, st, m)
		}
	}
}

// Nobody gets in without the key, no web page at all, and only messages do.
func TestHTTPRefuses(t *testing.T) {
	library(t)
	at := agentServer(t)
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for _, c := range []struct {
		what   string
		call   httpCall
		status int
	}{
		{"no key", httpCall{body: list, headers: map[string]string{"Authorization": "-"}}, 401},
		{"a wrong key", httpCall{body: list, headers: map[string]string{"Authorization": "Bearer secre"}}, 401},
		{"an empty key", httpCall{body: list, headers: map[string]string{"Authorization": "Bearer "}}, 401},
		{"a web page", httpCall{body: list, headers: map[string]string{"Origin": "https://example.com"}}, 403},
		{"a sandboxed page", httpCall{body: list, headers: map[string]string{"Origin": "null"}}, 403},
		{"a page named like this computer", httpCall{body: list, headers: map[string]string{"Origin": "http://localhost.example.com"}}, 403},
		{"a page of this computer", httpCall{body: list, headers: map[string]string{"Origin": "http://localhost:6274"}}, 200},
		{"a stream", httpCall{method: http.MethodGet}, 405},
		{"ending a session", httpCall{method: http.MethodDelete}, 405},
		{"a form", httpCall{body: list, headers: map[string]string{"Content-Type": "text/plain"}}, 415},
		{"no JSON", httpCall{body: "{"}, 400},
		{"several at once", httpCall{body: "[" + list + "]"}, 400},
		{"no id to answer", httpCall{body: `{"jsonrpc":"2.0","id":null,"method":"tools/list"}`}, 400},
	} {
		if st, m, _ := over(t, at, c.call); st != c.status {
			t.Errorf("%s gives %d %v", c.what, st, m)
		}
	}
	s := httptest.NewServer(AgentHandler(func() string { return "" }))
	defer s.Close()
	if st, _, _ := over(t, s.URL, httpCall{body: list, headers: map[string]string{"Authorization": "Bearer "}}); st != 401 {
		t.Errorf("a server without a key lets in: %d", st)
	}
}

// What the settings allow holds over HTTP too, at once.
func TestHTTPAccess(t *testing.T) {
	id := meeting(t)
	at := agentServer(t)
	_, _ = UpdateSettings(func(s *Settings) { s.Agent = "read" })
	_, m, _ := over(t, at, httpCall{body: `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"actaviva_update","arguments":{"ids":["` + id + `"],"title":"x"}}}`})
	if m["result"].(map[string]any)["isError"] != true || GetRec(id).Title == "x" {
		t.Errorf("a read-only agent changes a title: %v", m)
	}
}

// Agents editing one transcript at once: one of them gets it, the others are
// told to read it again, and nothing is lost.
func TestAgentsAtOnce(t *testing.T) {
	id := meeting(t)
	rev := transcriptRev(GetLines(id))
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	seen := false
	OnChange = func(string) { mu.Lock(); seen = seen || ByAgent(); mu.Unlock() }
	defer func() { OnChange = nil }()
	for range 8 {
		wg.Go(func() {
			_, err := CallTool(context.Background(), "actaviva_edit_transcript", map[string]any{"id": id, "rev": rev, "from": 2.0, "to": 2.0,
				"parts": []any{map[string]any{"text": "你觉得什么时候能交？"}, map[string]any{"speaker": "浩然", "text": "我周五可以交。"}}})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				won++
			}
		})
	}
	wg.Wait()
	if won != 1 || len(GetLines(id)) != 5 {
		t.Errorf("%d edits went in: %q", won, texts(id))
	}
	if !seen || ByAgent() {
		t.Error("the window isn't told that an agent changes things")
	}
	checkLines(t, id)
}

// An edit made from lines someone changed meanwhile is refused as a whole.
func TestEditRace(t *testing.T) {
	id := meeting(t)
	all := GetLines(id)
	if err := SetLineText(id, 3, "好的。"); err != nil {
		t.Fatal(err)
	}
	rec := GetRec(id)
	if _, err := swapLines(rec, all, 0, 1, []Line{{Start: 0, End: 4, Text: "x"}}, [][]int{{0}}, rec.Speakers, NowISO(), &lineEdit{}, 0); err != errStale {
		t.Errorf("a stale edit gives %v", err)
	}
	if got := texts(id); got[0] != all[0].Text || got[3] != "好的。" {
		t.Errorf("the lines are %q", got)
	}
}
