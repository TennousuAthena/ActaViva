package main

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"actaviva/internal/core"
)

const usage = `ActaViva：本机 AI 录音纪要库

用法：actaviva <命令> [参数]

  list [--limit N] [--folder 名称] [--tag 标签]
                                      最近的录音
  search <关键词> [--json]             搜索原话、误识写法和同音字
  find <描述>                          按描述查找录音（AI）
  show <id> [--transcript] [--json]    查看录音的纪要（和原文）
  ask <问题> [--rec <id>]              向录音库或某条录音提问
  todos [--all]                       待办
  import <文件或文件夹…> [--kind K] [--speakers N] [--folder 名称]
  import-transcripts <文件夹>          导入 mlx-audio-transcription 已有的转写
  reprocess <id> [--from notes|transcribe|…]
  process                             在终端中处理队列（ActaViva 未运行时使用）
  mcp                                 供 Agent 使用的 MCP 服务（stdio）
  call [工具] [参数 JSON]              调用 MCP 工具；不带参数时列出全部工具

不带命令运行时打开桌面窗口。录音库：%s
`

var cliCommands = map[string]bool{"list": true, "search": true, "find": true, "show": true, "ask": true, "todos": true,
	"import": true, "import-transcripts": true, "reprocess": true, "process": true, "mcp": true, "call": true, "help": true,
	"-h": true, "--help": true, "version": true, "--version": true}

// cliFlags is what each command takes after its name.
var cliFlags = map[string][]string{
	"list": {"limit", "folder", "tag"}, "search": {"json"}, "show": {"json", "transcript"}, "ask": {"rec"},
	"todos": {"all"}, "import": {"kind", "speakers", "folder"}, "import-transcripts": {"kind"}, "reprocess": {"from"},
}

// unknownCommand tells a mistyped command from what opens the app: a file, a link, an option of the system's.
func unknownCommand(arg string) bool {
	if arg == "" || strings.HasPrefix(arg, "-") || strings.Contains(arg, "://") || strings.ContainsAny(arg, `/\.`) {
		return false
	}
	_, err := os.Stat(arg)
	return err != nil
}

// runCLI runs a command when args start with one; otherwise the app opens.
func runCLI(args []string) (handled bool, code int) {
	cmd := args[0]
	if !cliCommands[cmd] {
		if unknownCommand(cmd) {
			fmt.Fprintln(os.Stderr, tr("未知的命令：%s", cmd))
			fmt.Fprint(os.Stderr, tr(usage, core.Home))
			return true, 2
		}
		return false, 0
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Print(tr(usage, core.Home))
		return true, 0
	}
	if cmd == "version" || cmd == "--version" {
		fmt.Println("actaviva " + core.Version)
		return true, 0
	}
	pos, flags := splitArgs(args[1:])
	if cmd != "mcp" && cmd != "call" {
		for name := range flags {
			if !slices.Contains(cliFlags[cmd], name) {
				fmt.Fprintln(os.Stderr, tr("未知的参数：--%s", name))
				return true, 2
			}
		}
		for _, name := range []string{"limit", "speakers"} {
			if v, ok := flags[name]; ok {
				if n, err := strconv.Atoi(v); err != nil || n <= 0 {
					fmt.Fprintln(os.Stderr, tr("参数 --%s 的值无效：%s", name, v))
					return true, 2
				}
			}
		}
	}
	if err := core.Open(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true, 1
	}
	defer core.Close()
	// The app, when it is open, shows what is changed here.
	core.OnChange = core.Touch
	core.OnLibraryChange = func() { core.Touch("") }
	switch args[0] {
	case "import", "mcp", "call":
		startMedia()
	case "process", "reprocess":
		startMedia()
		startSpeech()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fail := func(err error) (bool, int) {
		fmt.Fprintln(os.Stderr, tr("错误："), err)
		return true, 1
	}
	need := func(n int) bool {
		if len(pos) < n {
			fmt.Print(tr(usage, core.Home))
			return false
		}
		return true
	}
	switch cmd {
	case "mcp":
		if err := core.ServeMCP(ctx, os.Stdin, os.Stdout); err != nil {
			return fail(err)
		}
	case "call":
		if len(pos) == 0 {
			for _, t := range core.ToolList() {
				fmt.Printf("%s  %s\n    %s\n", t["name"], t["title"], t["description"])
				raw, _ := json.Marshal(t["inputSchema"])
				fmt.Printf("    %s\n", raw)
			}
			break
		}
		a := map[string]any{}
		if len(pos) > 1 {
			if err := json.Unmarshal([]byte(pos[1]), &a); err != nil {
				return fail(i18n.Error("参数应为 JSON 对象：%v", err))
			}
		}
		out, err := core.CallTool(ctx, pos[0], a)
		if err != nil {
			return fail(err)
		}
		fmt.Println(out)
	case "list":
		limit := 30
		if v, err := strconv.Atoi(flags["limit"]); err == nil && v > 0 {
			limit = v
		}
		n := 0
		for _, r := range core.AllRecs("ORDER BY recorded_at DESC") {
			if f, ok := flags["folder"]; ok && !core.InFolder(r.Folder, f) {
				continue
			}
			if t := flags["tag"]; t != "" && !containsStr(r.Tags, t) {
				continue
			}
			if n++; n > limit {
				break
			}
			fmt.Printf("%s  %-16.16s  %3dmin  %-9s %-10s %s\n", r.ID, r.RecordedAt, int(r.Duration)/60, r.Kind, r.Status, r.Title)
		}
	case "search":
		if !need(1) {
			return true, 2
		}
		res := core.Search(strings.Join(pos, " "), nil, 0)
		if _, ok := flags["json"]; ok {
			printJSON(res)
		} else {
			fmt.Println(core.FormatSearch(res))
		}
	case "find":
		if !need(1) {
			return true, 2
		}
		r, err := core.Find(ctx, strings.Join(pos, " "))
		if err != nil {
			return fail(err)
		}
		fmt.Println(core.FormatFind(r))
	case "show":
		if !need(1) {
			return true, 2
		}
		rec := core.GetRec(pos[0])
		if rec == nil {
			return fail(i18n.Error("没有 id 为 %s 的录音", pos[0]))
		}
		if _, ok := flags["json"]; ok {
			printJSON(map[string]any{"recording": rec, "lines": core.GetLines(pos[0])})
		} else {
			_, t := flags["transcript"]
			fmt.Print(core.Markdown(pos[0], t))
		}
	case "ask":
		if !need(1) {
			return true, 2
		}
		var ans core.Answer
		var err error
		if id := flags["rec"]; id != "" {
			ans, err = core.AskRecording(ctx, id, strings.Join(pos, " "), nil)
		} else {
			ans, err = core.AskLibrary(ctx, strings.Join(pos, " "), nil)
		}
		if err != nil {
			return fail(err)
		}
		fmt.Println(core.FormatAnswer(ans))
	case "todos":
		status := "open"
		if _, ok := flags["all"]; ok {
			status = "all"
		}
		fmt.Println(core.FormatTodos(status))
	case "import":
		if !need(1) {
			return true, 2
		}
		n, _ := strconv.Atoi(flags["speakers"])
		folder, filed := flags["folder"], false
		added, known := 0, 0
		for _, p := range pos {
			files := []string{p}
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				files = nil
				entries, _ := os.ReadDir(p)
				for _, e := range entries {
					if !e.IsDir() && core.MediaExts[strings.ToLower(filepath.Ext(e.Name()))] {
						files = append(files, filepath.Join(p, e.Name()))
					}
				}
			}
			for _, f := range files {
				if abs, err := filepath.Abs(f); err == nil && len(core.AllRecs("WHERE source_path=?", abs)) > 0 {
					fmt.Printf("%-12s  %s\n", tr("已在录音库中"), filepath.Base(f))
					known++
					continue
				}
				id, err := core.AddMedia(f, flags["kind"], "", false, n)
				if err != nil {
					fmt.Fprintln(os.Stderr, tr("%s：%s", f, err))
					continue
				}
				if folder != "" && !filed {
					if folder, err = core.EnsureFolder(folder); err != nil {
						return fail(err)
					}
					filed = true
				}
				core.FileNew([]string{id}, folder)
				fmt.Printf("%s  %s\n", id, filepath.Base(f))
				added++
			}
		}
		if added == 0 {
			if known > 0 {
				return true, 0
			}
			return true, 1
		}
		fmt.Println(tr("已加入队列，ActaViva 运行时会自动处理（或运行 actaviva process）"))
	case "import-transcripts":
		if !need(1) {
			return true, 2
		}
		if st, err := os.Stat(pos[0]); err != nil || !st.IsDir() {
			return fail(i18n.Error("找不到文件夹：%s", pos[0]))
		}
		picks, bad := core.ScanTranscripts(pos[0]), false
		for _, p := range core.BadTranscripts(pos[0]) {
			fmt.Fprintln(os.Stderr, tr("%s：%s", filepath.Base(p), tr("无法读取")))
			bad = true
		}
		if len(picks) == 0 && !bad {
			return fail(i18n.Error("未找到可导入的转写"))
		}
		defer func() {
			if bad && code == 0 {
				code = 1
			}
		}()
		for _, p := range picks {
			id, err := core.AddTranscript(p, flags["kind"])
			switch {
			case err != nil:
				bad = true
				fmt.Fprintln(os.Stderr, tr("%s：%s", filepath.Base(p), err))
			case id == "":
				fmt.Printf("%-12s  %s\n", tr("已在录音库中"), filepath.Base(p))
			default:
				fmt.Printf("%s  %s\n", id, filepath.Base(p))
			}
		}
	case "reprocess":
		if !need(1) {
			return true, 2
		}
		from := flags["from"]
		if from == "" {
			from = "notes"
		}
		if err := core.Requeue(pos[0], from); err != nil {
			return fail(err)
		}
		fmt.Print(tr("%s 从「%s」重新处理\n", pos[0], core.StageName(from)))
	case "process":
		seen := map[string]bool{}
		trackBusy := func() []*core.Recording {
			busy := core.AllRecs("WHERE status IN ('queued','processing')")
			for _, r := range busy {
				seen[r.ID] = true
			}
			return busy
		}
		trackBusy()
		if err := core.Queue.Start(); err != nil {
			return fail(err)
		}
		defer core.Queue.Stop()
		select {
		case <-core.Queue.Scanned():
		case <-ctx.Done():
			return true, 130
		}
		for {
			busy := trackBusy()
			if len(busy) == 0 {
				break
			}
			parts := []string{}
			for i, b := range busy {
				if i >= 4 {
					break
				}
				parts = append(parts, fmt.Sprintf("%s %s %d%%", truncateTitle(b.Title), core.StageName(b.Stage), int(b.Progress*100)))
			}
			fmt.Printf("\r  %s   ", strings.Join(parts, " | "))
			select {
			case <-ctx.Done():
				fmt.Println()
				return true, 130
			case <-time.After(3 * time.Second):
			}
		}
		failed := false
		for _, r := range core.AllRecs("WHERE status='failed' OR notes_status='failed' ORDER BY created_at") {
			if !seen[r.ID] {
				continue
			}
			if !failed {
				fmt.Fprintln(os.Stderr, tr("\n处理失败："))
				failed = true
			}
			fmt.Fprintf(os.Stderr, "%s  %s: %s\n", r.ID, r.Title, r.Error)
		}
		if failed {
			return true, 1
		}
		fmt.Println(tr("\n队列已处理完毕"))
	}
	return true, 0
}

func truncateTitle(s string) string {
	rs := []rune(s)
	if len(rs) > 14 {
		return string(rs[:14])
	}
	return s
}

// splitArgs separates positional arguments from --flags (with or without values).
func splitArgs(args []string) ([]string, map[string]string) {
	pos, flags := []string{}, map[string]string{}
	valued := map[string]bool{"limit": true, "kind": true, "speakers": true, "rec": true, "from": true, "folder": true, "tag": true}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		name := strings.TrimPrefix(a, "--")
		if k, v, ok := strings.Cut(name, "="); ok {
			flags[k] = v
			continue
		}
		if valued[name] && i+1 < len(args) {
			flags[name] = args[i+1]
			i++
			continue
		}
		flags[name] = ""
	}
	return pos, flags
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	_ = enc.Encode(v)
}
