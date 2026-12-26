package core

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// An agent reads a transcript, takes two people apart in it, files the
// recording and takes the edit back.
func TestAgentManages(t *testing.T) {
	id := meeting(t)
	ctx := context.Background()
	call := func(tool string, a map[string]any) string {
		t.Helper()
		out, err := CallTool(ctx, tool, a)
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return out
	}
	revOf := func(s string) string {
		t.Helper()
		m := regexp.MustCompile(`rev ([0-9a-f]{10})`).FindStringSubmatch(s)
		if m == nil {
			t.Fatalf("no rev in %q", s)
		}
		return m[1]
	}
	read := call("actaviva_transcript", map[string]any{"id": id})
	if !strings.Contains(read, "L2 [00:05] 嘉慧：你觉得什么时候能交我周五可以交。") || !strings.Contains(read, "0 = 嘉慧") {
		t.Errorf("the transcript reads %s", read)
	}
	if part := call("actaviva_transcript", map[string]any{"id": id, "from": 2.0, "count": 1.0}); strings.Contains(part, "L1 [") || strings.Contains(part, "L3 [") || !strings.Contains(part, "from=3") {
		t.Errorf("a part reads %s", part)
	}
	if at := call("actaviva_transcript", map[string]any{"id": id, "at": "0:17"}); !strings.Contains(at, "L3–L4 / 4") {
		t.Errorf("from 0:17 it reads %s", at)
	}
	parts := []any{map[string]any{"text": "你觉得什么时候能交？"}, map[string]any{"speaker": "浩然", "text": "我周五可以交。"}}
	if _, err := CallTool(ctx, "actaviva_edit_transcript", map[string]any{"id": id, "rev": "0", "from": 2.0, "to": 2.0, "parts": parts}); err == nil {
		t.Error("edited without having read")
	}
	edited := call("actaviva_edit_transcript", map[string]any{"id": id, "rev": revOf(read), "from": 2.0, "to": 2.0, "parts": parts})
	if !strings.Contains(edited, "浩然：我周五可以交。") || revOf(edited) == revOf(read) {
		t.Errorf("the edit says %s", edited)
	}
	call("actaviva_update", map[string]any{"ids": []any{id}, "folder": "周会", "add_tags": []any{"选题"}, "kind": "会议"})
	if r := GetRec(id); r.Folder != "周会" || !contains(r.Tags, "选题") || r.Kind != "meeting" {
		t.Errorf("updated to %q %v %q", r.Folder, r.Tags, r.Kind)
	}
	if list := call("actaviva_list", map[string]any{"folder": "周会", "tag": "选题"}); !strings.Contains(list, id) {
		t.Errorf("the folder lists %s", list)
	}
	if list := call("actaviva_list", map[string]any{"unfiled": true}); strings.Contains(list, id) {
		t.Errorf("unfiled lists %s", list)
	}
	if all := call("overview", nil); !strings.Contains(all, "周会 (1)") || !strings.Contains(all, "浩然 (1)") {
		t.Errorf("the overview says %s", all)
	}
	if back := call("actaviva_undo", map[string]any{"id": id}); revOf(back) != revOf(read) {
		t.Error("undone, the transcript is another")
	}
	call("actaviva_update", map[string]any{"ids": []any{id}, "folder": ""})
	if GetRec(id).Folder != "" {
		t.Error("the recording is still in its folder")
	}
	todo := TodosOf(id)[0]
	call("actaviva_set_todo", map[string]any{"todo": float64(todo.ID), "status": "done"})
	if TodosOf(id)[0].Status != "done" {
		t.Error("the to-do is still open")
	}
}

// The settings say how much an agent may do, at once.
func TestAgentAccess(t *testing.T) {
	id := meeting(t)
	ctx := context.Background()
	all := len(ToolList())
	set := func(mode string) { _, _ = UpdateSettings(func(s *Settings) { s.Agent = mode }) }
	set("read")
	for _, x := range ToolList() {
		if x["annotations"].(map[string]any)["readOnlyHint"] != true {
			t.Errorf("%v can be used to write", x["name"])
		}
	}
	if len(ToolList()) >= all {
		t.Error("reading only lists everything")
	}
	if _, err := CallTool(ctx, "actaviva_update", map[string]any{"ids": []any{id}, "title": "x"}); err != errAgentRead || GetRec(id).Title == "x" {
		t.Errorf("a read-only agent changes a title: %v", err)
	}
	if _, err := CallTool(ctx, "actaviva_get", map[string]any{"id": id}); err != nil {
		t.Error(err)
	}
	set("off")
	if _, err := CallTool(ctx, "actaviva_get", map[string]any{"id": id}); err != errAgentOff || len(ToolList()) != 0 {
		t.Errorf("a stopped agent reads: %v", err)
	}
}

// The protocol: a greeting, the tools, a call, an error.
func TestServeMCP(t *testing.T) {
	library(t)
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"actaviva_overview"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"actaviva_get","arguments":{"id":"x"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"nope"}`}, "\n")
	var out bytes.Buffer
	if err := ServeMCP(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	replies := []map[string]any{}
	for sc := bufio.NewScanner(&out); sc.Scan(); {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, m)
	}
	if len(replies) != 5 {
		t.Fatalf("%d replies", len(replies))
	}
	if r := replies[0]["result"].(map[string]any); r["instructions"] == "" || r["serverInfo"].(map[string]any)["name"] != "actaviva" {
		t.Errorf("the greeting is %v", r)
	}
	for _, x := range replies[1]["result"].(map[string]any)["tools"].([]any) {
		tool := x.(map[string]any)
		schema := tool["inputSchema"].(map[string]any)
		for _, k := range asList(schema["required"]) {
			if schema["properties"].(map[string]any)[k.(string)] == nil {
				t.Errorf("%v requires %v, which it doesn't describe", tool["name"], k)
			}
		}
		if strings.Contains(tool["name"].(string), "delete") {
			t.Errorf("an agent can use %v", tool["name"])
		}
	}
	if r := replies[2]["result"].(map[string]any); r["isError"] != nil {
		t.Errorf("the overview says %v", r)
	}
	if r := replies[3]["result"].(map[string]any); r["isError"] != true {
		t.Errorf("a recording that isn't there gives %v", r)
	}
	if replies[4]["error"] == nil {
		t.Error("an unknown method is answered")
	}
}

func asList(v any) []any { x, _ := v.([]any); return x }
