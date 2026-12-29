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
  search <关键词> [--json] [--rec ID] [--offset N] [--line-offset N]
                                      搜索标题、原话、纪要和同音字
  find <描述>                          按描述查找录音（AI）
  show <id> [--transcript] [--json]    查看录音的纪要（和原文）
  ask <问题> [--rec <id>]              向录音库或某条录音提问
  todos [--all]                       待办
  import <文件或文件夹…> [--kind K] [--speakers N] [--folder 名称] [--track N]
  import-transcripts <文件夹>          导入 JSON 转写文件
  history <id>                        查看原文和纪要的历史版本（JSON）
  restore-settings                    从备份恢复损坏的设置
  --version                           显示版本号
  reprocess <id> [--from notes|transcribe|…]
  process                             在终端中处理队列（ActaViva 未运行时使用）
  mcp                                 供 Agent 使用的 MCP 服务（stdio）
  call [工具] [参数 JSON]              调用 MCP 工具；不带参数时列出全部工具

不带命令运行时打开桌面窗口。录音库：%s
`

type commandSpec struct {
	minArgs, maxArgs int // -1 for any number of files or words
	flags            string
}

var cliCommands = map[string]commandSpec{
	"list": {0, 0, "limit folder tag"}, "search": {1, -1, "json offset line-offset rec"}, "find": {1, -1, ""}, "show": {1, 1, "transcript json"},
	"ask": {1, -1, "rec"}, "todos": {0, 0, "all"}, "import": {1, -1, "kind speakers folder track"},
	"import-transcripts": {1, 1, "kind"}, "reprocess": {1, 1, "from"}, "process": {}, "mcp": {}, "call": {0, 2, ""},
	"restore-settings": {}, "history": {1, 1, ""}, "help": {}, "-h": {}, "--help": {}, "version": {}, "--version": {},
}

func runCLI(args []string) int {
	cmd := args[0]
	pos, flags, err := splitArgs(cmd, args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, tr("错误："), err)
		fmt.Fprintln(os.Stderr, "actaviva --help")
		return 2
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Print(tr(usage, core.Home))
		return 0
	}
	if cmd == "version" || cmd == "--version" {
		fmt.Println("actaviva " + core.Project().Build)
		return 0
	}
	if err := core.Open(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer core.Close()
	// The app, when it is open, shows what is changed here.
	core.OnChange = core.Touch
	core.OnLibraryChange = func() { core.Touch("") }
	switch args[0] {
	case "import", "mcp", "call":
		startMedia()
	case "process":
		startMedia()
		startSpeech()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, tr("错误："), err)
		return 1
	}
	switch cmd {
	case "restore-settings":
		if err := core.RestoreSettings(); err != nil {
			return fail(err)
		}
		core.Touch("")
	case "history":
		rows, err := core.TranscriptHistory(pos[0])
		if err != nil {
			return fail(err)
		}
		printJSON(rows)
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
		off, _ := strconv.Atoi(flags["offset"])
		line, _ := strconv.Atoi(flags["line-offset"])
		var ids []string
		if flags["rec"] != "" {
			ids = []string{flags["rec"]}
		}
		res := core.SearchPage(strings.Join(pos, " "), ids, 40, off, 60, line)
		if _, ok := flags["json"]; ok {
			printJSON(res)
		} else {
			fmt.Println(core.FormatSearch(res))
		}
	case "find":
		r, err := core.Find(ctx, strings.Join(pos, " "))
		if err != nil {
			return fail(err)
		}
		fmt.Println(core.FormatFind(r))
	case "show":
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
		n, _ := strconv.Atoi(flags["speakers"])
		track, _ := strconv.Atoi(flags["track"])
		track = max(0, track-1)
		folder := flags["folder"]
		if folder != "" {
			var err error
			if folder, err = core.EnsureFolder(folder); err != nil {
				return fail(err)
			}
		}
		added, known, failed := 0, 0, 0
		for _, p := range pos {
			files := []string{p}
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				files = nil
				entries, err := os.ReadDir(p)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					failed++
					continue
				}
				for _, e := range entries {
					if !e.IsDir() && core.MediaExts[strings.ToLower(filepath.Ext(e.Name()))] {
						files = append(files, filepath.Join(p, e.Name()))
					}
				}
			}
			for _, f := range files {
				if id := core.KnownMediaTrack(f, track); id != "" {
					fmt.Printf("%s  %s  %s\n", id, tr("已在录音库中"), filepath.Base(f))
					known++
					continue
				}
				id, err := core.AddMediaTrack(f, flags["kind"], "", false, n, track)
				if err != nil {
					fmt.Fprintln(os.Stderr, tr("%s：%s", f, err))
					failed++
					continue
				}
				core.FileNew([]string{id}, folder)
				fmt.Printf("%s  %s\n", id, filepath.Base(f))
				added++
			}
		}
		if added > 0 {
			fmt.Println(tr("已加入队列，ActaViva 运行时会自动处理（或运行 actaviva process）"))
		}
		if failed > 0 {
			return 1
		}
		if added+known == 0 {
			return fail(i18n.Error("未找到可导入的音视频文件"))
		}
	case "import-transcripts":
		paths, err := core.ScanTranscripts(pos[0])
		if err != nil {
			return fail(err)
		}
		failed := false
		for _, p := range paths {
			id, err := core.AddTranscript(p, flags["kind"])
			switch {
			case err != nil:
				failed = true
				fmt.Fprintln(os.Stderr, tr("%s：%s", filepath.Base(p), err))
			case id == "":
				fmt.Printf("%-12s  %s\n", tr("已在录音库中"), filepath.Base(p))
			default:
				fmt.Printf("%s  %s\n", id, filepath.Base(p))
			}
		}
		if failed {
			return 1
		}
	case "reprocess":
		from := flags["from"]
		if from == "" {
			from = "notes"
		}
		if err := core.Requeue(pos[0], from); err != nil {
			return fail(err)
		}
		fmt.Print(tr("%s 从「%s」重新处理\n", pos[0], core.StageName(from)))
	case "process":
		if err := core.Queue.StartBatch(); err != nil {
			return fail(err)
		}
		defer core.Queue.Stop()
		for {
			busy := core.AllRecs("WHERE status IN ('queued','processing')")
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
				return 130
			case <-time.After(3 * time.Second):
			}
		}
		if failed, scanErr := core.Queue.BatchFailures(); len(failed) > 0 || scanErr != nil {
			fmt.Println()
			if scanErr != nil {
				fmt.Fprintln(os.Stderr, scanErr)
			}
			if len(failed) > 0 {
				fmt.Fprintln(os.Stderr, tr("\n处理失败："))
			}
			for _, r := range failed {
				reason := r.Error
				if reason == "" {
					reason = tr("纪要生成失败")
				}
				fmt.Fprintln(os.Stderr, tr("%s：%s", r.ID+"  "+r.Title, reason))
			}
			return 1
		}
		fmt.Println(tr("\n队列已处理完毕"))
	}
	return 0
}

func truncateTitle(s string) string {
	rs := []rune(s)
	if len(rs) > 14 {
		return string(rs[:14])
	}
	return s
}

// Validate before opening the library, loading models or making changes.
func splitArgs(cmd string, args []string) ([]string, map[string]string, error) {
	spec, ok := cliCommands[cmd]
	if !ok {
		return nil, nil, i18n.Error("未知命令：%s", cmd)
	}
	allowed := strings.Fields(spec.flags)
	pos, flags := []string{}, map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") {
			pos = append(pos, a)
			continue
		}
		name, v, given := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if !slices.Contains(allowed, name) {
			return nil, nil, i18n.Error("未知选项：%s", a)
		}
		if _, dup := flags[name]; dup {
			return nil, nil, i18n.Error("选项重复：--%s", name)
		}
		switch name {
		case "all", "transcript", "json":
			if given {
				return nil, nil, i18n.Error("选项 --%s 不接受参数", name)
			}
		default:
			if !given && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				v = args[i]
			}
			if strings.TrimSpace(v) == "" {
				return nil, nil, i18n.Error("选项 --%s 需要参数", name)
			}
		}
		switch name {
		case "offset", "line-offset":
			if n, err := strconv.Atoi(v); err != nil || n < 0 {
				return nil, nil, i18n.Error("选项 --%s 需要非负整数", name)
			}
		case "speakers", "limit", "track":
			if n, err := strconv.Atoi(v); err != nil || n <= 0 {
				return nil, nil, i18n.Error("选项 --%s 需要正整数", name)
			}
		case "from":
			if !slices.Contains(core.Stages, v) {
				return nil, nil, i18n.Error("未知的处理阶段：%s", v)
			}
		}
		flags[name] = v
	}
	if len(pos) < spec.minArgs || spec.maxArgs >= 0 && len(pos) > spec.maxArgs {
		return nil, nil, i18n.Error("命令 %s 的参数数量有误", cmd)
	}
	return pos, flags, nil
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	_ = enc.Encode(v)
}
