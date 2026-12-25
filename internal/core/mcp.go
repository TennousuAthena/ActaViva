package core

// A stdio MCP server so local agents (Claude Code, Codex…) can use the
// library: search it, recall by description, read a recording, ask, list
// to-dos, queue a local file. JSON-RPC 2.0 over newline-delimited stdio.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const mcpProtocol = "2025-06-18"

var mcpTools = []map[string]any{
	{"name": "actaviva_search", "description": "Search the user's recording library (meetings, classes, voice memos, calls) for words, names or phrases. Matches what was said, known misheard forms and same-sounding Chinese. Returns recordings with the matching lines and timestamps.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}, "required": []string{"query"}}},
	{"name": "actaviva_find", "description": "Find recordings from a vague description (who was there, what it was about, what was decided, roughly when). Uses the AI service to read the library catalog.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"description": map[string]any{"type": "string"}}, "required": []string{"description"}}},
	{"name": "actaviva_list", "description": "List recent recordings with date, title, kind, people and summary.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"limit":  map[string]any{"type": "integer", "default": 20},
			"kind":   map[string]any{"type": "string", "description": "a kind id: meeting, lecture, memo, call, interview, media, other, or one the user added"},
			"person": map[string]any{"type": "string"}}}},
	{"name": "actaviva_get", "description": "Read one recording as Markdown: notes (summary, topics, conclusions, to-dos, questions, terms) and optionally the full speaker-labelled transcript.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"},
			"transcript": map[string]any{"type": "boolean", "default": false}}, "required": []string{"id"}}},
	{"name": "actaviva_ask", "description": "Ask a question answered from the user's recordings, with citations. Pass id to ask about one recording.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"question": map[string]any{"type": "string"},
			"id": map[string]any{"type": "string"}}, "required": []string{"question"}}},
	{"name": "actaviva_todos", "description": "List to-dos taken from the recordings (open by default).",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"status": map[string]any{"type": "string",
			"enum": []string{"open", "done", "all"}, "default": "open"}}}},
	{"name": "actaviva_import", "description": "Queue a local audio or video file on this Mac for transcription and notes.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"},
			"kind": map[string]any{"type": "string"}}, "required": []string{"path"}}},
}

// FormatSearch is search results as text for agents and the terminal.
func FormatSearch(res SearchResult) string {
	if len(res.Recordings) == 0 {
		return "没有找到「" + res.Query + "」。"
	}
	also := "无"
	if len(res.Forms) > 1 {
		also = strings.Join(res.Forms[1:], "、")
	}
	out := []string{fmt.Sprintf("「%s」（同时匹配：%s）", res.Query, also)}
	for i, r := range res.Recordings {
		if i >= 15 {
			break
		}
		out = append(out, fmt.Sprintf("\n## %s %s (id %s, %d 处)", day(r.RecordedAt), r.Title, r.ID, r.Total))
		for j, n := range r.Notes {
			if j >= 3 {
				break
			}
			out = append(out, "- 纪要·"+n.Field+"："+truncate(n.Text, 160))
		}
		for j, l := range r.Lines {
			if j >= 8 {
				break
			}
			who := ""
			if l.Who != "" {
				who = " " + l.Who
			}
			out = append(out, fmt.Sprintf("- [%s%s] %s", Clock(l.Start), who, truncate(l.Text, 200)))
		}
	}
	return strings.Join(out, "\n")
}

func day(iso string) string {
	if len(iso) >= 10 {
		return iso[:10]
	}
	return iso
}

// FormatAnswer is an answer with its citations as text.
func FormatAnswer(a Answer) string {
	out := []string{a.Answer, "", "引用："}
	keys := make([]string, 0, len(a.Refs))
	for k := range a.Refs {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		r := a.Refs[k]
		where := strings.TrimSpace(day(r.RecordedAt) + " " + r.Title)
		t := ""
		if r.T != nil {
			t = " " + Clock(*r.T)
		}
		out = append(out, strings.TrimRight(fmt.Sprintf("- %s: %s%s %s", k, where, t, truncate(r.Text, 100)), " "))
	}
	return strings.Join(out, "\n")
}

// FormatFind is 一句话找回来 as text.
func FormatFind(r FindResult) string {
	if len(r.Recordings) == 0 {
		return "没有找到符合描述的录音。"
	}
	out := []string{}
	for _, x := range r.Recordings {
		out = append(out, fmt.Sprintf("## %s %s (id %s)\n%s\n%s", day(x.RecordedAt), x.Title, x.ID, x.Why, x.Summary))
		for j, l := range x.Lines {
			if j >= 4 {
				break
			}
			out = append(out, fmt.Sprintf("- [%s] %s", Clock(l.Start), truncate(l.Text, 160)))
		}
	}
	return strings.Join(out, "\n")
}

// FormatList lists recordings as text.
func FormatList(limit int, kind, person string) string {
	out := []string{}
	for _, r := range AllRecs("ORDER BY recorded_at DESC") {
		if kind != "" && r.Kind != kind {
			continue
		}
		if person != "" && !contains(Names(r), person) {
			continue
		}
		if len(out) >= limit {
			break
		}
		out = append(out, fmt.Sprintf("- %s | %s | %s | %d分钟 | %s | id %s\n  %s", truncate(r.RecordedAt, 16), r.Title, r.Kind,
			int(r.Duration)/60, strings.Join(Names(r), "、"), r.ID, truncate(r.Summary, 200)))
	}
	if len(out) == 0 {
		return "库里还没有录音。"
	}
	return strings.Join(out, "\n")
}

// FormatTodos lists to-dos as text.
func FormatTodos(status string) string {
	out := []string{}
	for _, t := range AllTodos(status) {
		box := " "
		if t.Status == "done" {
			box = "x"
		}
		line := "- [" + box + "] " + t.Text
		if t.Owner != "" {
			line += "（" + t.Owner + "）"
		}
		if t.Due != "" {
			line += " 截止：" + t.Due
		}
		out = append(out, line+" — "+day(t.RecordedAt)+" "+t.Title)
	}
	if len(out) == 0 {
		return "没有待办。"
	}
	return strings.Join(out, "\n")
}

func callTool(ctx context.Context, name string, a map[string]any) (string, error) {
	s := func(k string) string { v, _ := a[k].(string); return v }
	switch name {
	case "actaviva_search":
		return FormatSearch(Search(s("query"), nil, 0)), nil
	case "actaviva_find":
		r, err := Find(ctx, s("description"))
		if err != nil {
			return "", err
		}
		return FormatFind(r), nil
	case "actaviva_list":
		limit := 20
		if f, ok := a["limit"].(float64); ok && f > 0 {
			limit = int(f)
		}
		return FormatList(limit, s("kind"), s("person")), nil
	case "actaviva_get":
		if GetRec(s("id")) == nil {
			return "没有 id 为 " + s("id") + " 的录音。", nil
		}
		t, _ := a["transcript"].(bool)
		return Markdown(s("id"), t), nil
	case "actaviva_ask":
		var ans Answer
		var err error
		if s("id") != "" {
			ans, err = AskRecording(ctx, s("id"), s("question"), nil)
		} else {
			ans, err = AskLibrary(ctx, s("question"), nil)
		}
		if err != nil {
			return "", err
		}
		return FormatAnswer(ans), nil
	case "actaviva_todos":
		st := s("status")
		if st == "" {
			st = "open"
		}
		return FormatTodos(st), nil
	case "actaviva_import":
		id, err := AddMedia(s("path"), s("kind"), "", false, 0)
		if err != nil {
			return "", err
		}
		return "已加入处理队列：id " + id + "。「记得」开着时会自动转写并写纪要。", nil
	}
	return "", fmt.Errorf("unknown tool %s", name)
}

// ServeMCP answers MCP requests on r and writes replies to w until r ends.
func ServeMCP(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal([]byte(line), &msg) != nil || len(msg.ID) == 0 || string(msg.ID) == "null" {
			continue
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
		switch msg.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			v := p.ProtocolVersion
			if v == "" {
				v = mcpProtocol
			}
			reply["result"] = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{"name": "actaviva", "version": "0.2.0"}}
		case "tools/list":
			reply["result"] = map[string]any{"tools": mcpTools}
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if p.Arguments == nil {
				p.Arguments = map[string]any{}
			}
			text, err := callTool(ctx, p.Name, p.Arguments)
			if err != nil {
				reply["result"] = map[string]any{"content": []map[string]string{{"type": "text", "text": "出错了：" + err.Error()}}, "isError": true}
			} else {
				reply["result"] = map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}
			}
		case "ping":
			reply["result"] = map[string]any{}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "method not found: " + msg.Method}
		}
		if err := enc.Encode(reply); err != nil {
			return err
		}
	}
	return sc.Err()
}

func sortStrings(xs []string) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}
