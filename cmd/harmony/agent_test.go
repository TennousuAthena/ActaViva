//go:build harmony

package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
	"actaviva/internal/mobile"
)

func testLibrary(t *testing.T) {
	t.Helper()
	home, voice, loc, lang := core.Home, core.VoiceprintDir, time.Local, i18n.Lang()
	for _, name := range []string{"TMPDIR", "GODEBUG", "SSL_CERT_DIR", "ACTAVIVA_NO_FFMPEG"} {
		t.Setenv(name, os.Getenv(name))
	}
	t.Cleanup(func() { core.Close(); core.Home, core.VoiceprintDir, time.Local = home, voice, loc; i18n.Set(lang) })
	if err := mobile.OpenOnce(request{Home: t.TempDir(), Locale: "en", UTCOffset: 480}); err != nil {
		t.Fatal(err)
	}
}

func mustCall(t *testing.T, method string, r request) any {
	t.Helper()
	reply, err := run(context.Background(), method, r)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return reply
}

func TestLocalAgentLifecycle(t *testing.T) {
	testLibrary(t)
	if _, err := run(context.Background(), "agentCopy", request{}); err == nil {
		t.Fatal("session active by default")
	}
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := port.Addr().(*net.TCPAddr).Port
	port.Close()
	mustCall(t, "agentSet", request{Index: n, Value: "read"})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { _, err := localAgent(ctx, "agentListen", request{}); done <- err }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	var info core.F
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		info = mustCall(t, "agentInfo", request{}).(core.F)
		if info["mode"] == "read" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if info["mode"] != "read" {
		t.Fatal("agent did not start")
	}
	endpoint := info["url"].(string)
	key := core.LoadSettings().AgentKey
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") || key == "" || !strings.Contains(mustCall(t, "agentCopy", request{}).(string), key) {
		t.Fatal("wrong copied configuration")
	}
	post := func(token string) int {
		req, _ := http.NewRequestWithContext(t.Context(), "POST", endpoint, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if post("wrong") != 401 || post(key) != 200 {
		t.Fatal("authorization failed")
	}
	mustCall(t, "agentRotate", request{})
	if post(key) != 401 {
		t.Fatal("old key accepted")
	}
	mustCall(t, "agentSet", request{Value: "off"})
	if _, err := run(context.Background(), "agentCopy", request{}); err == nil {
		t.Fatal("disabled agent returned a key")
	}
}
