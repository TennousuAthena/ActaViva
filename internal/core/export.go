package core

import (
	"actaviva/internal/i18n"
	"cmp"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
)

var conclusionsLabel = map[string]string{"meeting": "结论", "call": "结论", "lecture": "要点回顾", "media": "要点回顾",
	"interview": "要点回顾", "memo": "主要想法"}
var questionsLabel = map[string]string{"meeting": "待定问题", "call": "待定问题", "interview": "待定问题", "lecture": "复习题",
	"media": "复习题", "memo": "遗留问题"}

func q(s string) string {
	raw, _ := json.Marshal(s)
	return strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(string(raw), `\u003c`, "<"), `\u003e`, ">"), `\u0026`, "&")
}

// People are the named voices of a recording, most talkative first.
func People(rec *Recording, lines []Line) []string {
	owner := LoadSettings().OwnerName
	secs := map[string]float64{}
	for _, l := range lines {
		if l.Speaker >= 0 {
			secs[SpeakerLabel(l.Speaker, rec.Speakers, owner)] += l.End - l.Start
		}
	}
	names := make([]string, 0, len(secs))
	for n := range secs {
		names = append(names, n)
	}
	sort.SliceStable(names, func(i, j int) bool { return secs[names[i]] > secs[names[j]] })
	return names
}

// DeepLink opens the recording in the app, at a second when t >= 0.
func DeepLink(id string, t float64) string {
	if t >= 0 {
		return fmt.Sprintf("actaviva://r/%s?t=%d", id, int(t))
	}
	return "actaviva://r/" + id
}

// TodoRow is a to-do as the library keeps it.
type TodoRow struct {
	ID         int64    `json:"id"`
	RecID      string   `json:"rec_id"`
	Text       string   `json:"text"`
	Owner      string   `json:"owner"`
	Due        string   `json:"due"`
	T          *float64 `json:"t"`
	Evidence   []int    `json:"evidence"`
	Status     string   `json:"status"`
	CreatedAt  string   `json:"created_at"`
	DoneAt     string   `json:"done_at"`
	Title      string   `json:"title,omitempty"`
	RecordedAt string   `json:"recorded_at,omitempty"`
	Kind       string   `json:"kind,omitempty"`
}

func todoOf(r Row) TodoRow {
	t := TodoRow{ID: r.I("id"), RecID: r.S("rec_id"), Text: UnquoteMeIn(r.S("text")), Owner: r.S("owner"), Due: r.S("due"), T: r.FPtr("t"),
		Status: r.S("status"), CreatedAt: r.S("created_at"), DoneAt: r.S("done_at"), Title: r.S("title"),
		RecordedAt: r.S("recorded_at"), Kind: r.S("kind"), Evidence: []int{}}
	_ = json.Unmarshal([]byte(r.S("evidence")), &t.Evidence)
	return t
}

// TodosOf are a recording's to-dos in time order.
func TodosOf(id string) []TodoRow {
	rows, _ := DB.Q("SELECT * FROM todos WHERE rec_id=? AND status!='dismissed' ORDER BY t", id)
	out := []TodoRow{}
	for _, r := range rows {
		out = append(out, todoOf(r))
	}
	return out
}

// AllTodos lists to-dos with their recordings: status "open", "done" or "all"
// (both; the ones that weren't to-dos, "dismissed", stay out).
func AllTodos(status string) []TodoRow {
	where, a := "WHERE t.status=?", []any{status}
	if status == "all" {
		where, a = "WHERE t.status!='dismissed'", nil
	}
	rows, _ := DB.Q("SELECT t.*, r.title, r.recorded_at, r.kind FROM todos t JOIN recordings r ON r.id=t.rec_id "+where+
		" ORDER BY r.recorded_at DESC, t.t", a...)
	out := []TodoRow{}
	for _, r := range rows {
		out = append(out, todoOf(r))
	}
	return out
}

// SetTodo ticks a to-do off ("done"), opens it again ("open") or says it
// isn't one ("dismissed").
func SetTodo(id int64, status string) error {
	if status != "open" && status != "done" && status != "dismissed" {
		return i18n.Error("未知的状态")
	}
	row, _ := DB.Q1("SELECT rec_id FROM todos WHERE id=?", id)
	if row == nil {
		return i18n.Error("待办不存在")
	}
	done := ""
	if status != "open" {
		done = NowISO()
	}
	if _, err := DB.X("UPDATE todos SET status=?, done_at=? WHERE id=?", status, done, id); err != nil {
		return err
	}
	_, _ = WriteFolder(row.S("rec_id"))
	changed(row.S("rec_id"))
	return nil
}

func tclock(t *float64) string {
	if t == nil {
		return ""
	}
	return " [" + Clock(*t) + "]"
}

// Markdown is a recording as one Markdown file with frontmatter.
func Markdown(id string, transcript bool) string {
	rec := GetRec(id)
	if rec == nil {
		return ""
	}
	lines := GetLines(id)
	n := rec.Notes
	kind := knownKind(rec.Kind)
	if kind == "" && n != nil {
		kind = knownKind(n.Kind)
	}
	who := People(rec, lines)
	minutes := int(rec.Duration) / 60
	owner := LoadSettings().OwnerName
	quoted := make([]string, len(who))
	for i, p := range who {
		quoted[i] = q(p)
	}
	tags := []string{q("actaviva")}
	for _, t := range rec.Tags {
		tags = append(tags, q(t))
	}
	notesState := "none"
	if n != nil {
		notesState = "final"
	}
	out := []string{"---", "actaviva: 1", "id: " + q(id), "title: " + q(rec.Title), "recorded: " + q(rec.RecordedAt),
		fmt.Sprintf("minutes: %d", minutes), "kind: " + q(cmp.Or(kind, "other")), "people: [" + strings.Join(quoted, ", ") + "]",
		"notes: " + q(notesState), "tags: [" + strings.Join(tags, ", ") + "]", "link: " + q(DeepLink(id, -1)), "---", "",
		"# " + rec.Title, ""}
	if rec.Folder != "" {
		out = slices.Insert(out, slices.Index(out, "kind: "+q(cmp.Or(kind, "other")))+1, "folder: "+q(rec.Folder))
	}
	meta := []string{}
	if t, ok := ParseTime(rec.RecordedAt); ok {
		meta = append(meta, t.Format("2006-01-02 15:04"))
	}
	meta = append(meta, tr("%d 分钟", minutes))
	if name := KindName(kind); name != "" {
		meta = append(meta, name)
	}
	if len(who) > 0 {
		meta = append(meta, listed(who))
	}
	out = append(out, strings.Join(meta, " · "), "")
	if n != nil {
		if n.Summary != "" {
			out = append(out, tr("## 摘要"), "", n.Summary, "")
		}
		if n.Polished != "" {
			out = append(out, tr("## 整理稿"), "", n.Polished, "")
		}
		if len(n.Topics) > 0 {
			out = append(out, tr("## 议题"), "")
			for _, t := range n.Topics {
				out = append(out, fmt.Sprintf("### [%s] %s", Clock(t.Start), t.Title), "")
				if t.Summary != "" {
					out = append(out, t.Summary, "")
				}
				for _, p := range t.Points {
					out = append(out, "- "+p.Text+tclock(p.T))
				}
				if fb := t.Fishbone; fb != nil {
					out = append(out, "", tr("**拆解：")+fb.Question+"**", "")
					for _, b := range fb.Branches {
						out = append(out, "- "+labeled(b.Label, b.Detail))
					}
				}
				out = append(out, "")
			}
		}
		if len(n.Conclusions) > 0 {
			label := tr(conclusionsLabel[kind])
			if label == "" {
				label = tr("结论")
			}
			out = append(out, "## "+label, "")
			for _, c := range n.Conclusions {
				out = append(out, "- "+c.Text+tclock(c.T))
			}
			out = append(out, "")
		}
		if todos := TodosOf(id); len(todos) > 0 {
			out = append(out, tr("## 待办"), "")
			for _, t := range todos {
				box := " "
				if t.Status == "done" {
					box = "x"
				}
				extra := []string{}
				for _, x := range []string{t.Owner, t.Due} {
					if x != "" {
						extra = append(extra, x)
					}
				}
				line := "- [" + box + "] " + t.Text
				if len(extra) > 0 {
					line += inBrackets(strings.Join(extra, tr("，")))
				}
				out = append(out, line+tclock(t.T))
			}
			out = append(out, "")
		}
		if len(n.Questions) > 0 {
			label := tr(questionsLabel[kind])
			if label == "" {
				label = tr("待定问题")
			}
			out = append(out, "## "+label, "")
			for _, x := range n.Questions {
				out = append(out, "- "+x.Text)
			}
			out = append(out, "")
		}
		if len(n.Terms) > 0 {
			out = append(out, tr("## 术语和人名"), "", tr("| 名称 | 说明 | 误识为 |"), "|---|---|---|")
			for _, t := range n.Terms {
				out = append(out, fmt.Sprintf("| %s | %s | %s |", t.Name, t.Note, listed(t.Heard)))
			}
			out = append(out, "")
		}
	}
	if transcript && len(lines) > 0 {
		out = append(out, tr("## 原文"), "")
		voices := hasVoices(lines)
		var buf []string
		cur, start := -2, 0.0
		flush := func() {
			if len(buf) == 0 {
				return
			}
			if voices {
				out = append(out, fmt.Sprintf("**[%s] %s**  %s", Clock(start), SpeakerLabel(cur, rec.Speakers, owner), strings.Join(buf, "")), "")
			} else {
				out = append(out, fmt.Sprintf("**[%s]** %s", Clock(start), strings.Join(buf, "")), "")
			}
			buf = nil
		}
		for _, l := range lines {
			if len(buf) == 0 || (voices && l.Speaker != cur) || (!voices && len(buf) >= 6) {
				flush()
				cur, start = l.Speaker, l.Start
			}
			buf = append(buf, l.Text)
		}
		flush()
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}

func exportIndexPath() string { return filepath.Join(Home, "export-index.json") }

// Exports share an index, including when both notes workers finish together.
var exportMu sync.Mutex

func exportDir(folder string) string {
	folder = strings.TrimSpace(folder)
	if strings.HasPrefix(folder, "~/") {
		home, _ := os.UserHomeDir()
		folder = filepath.Join(home, folder[2:])
	}
	return folder
}

// PrepareExportFolder checks the destination before making it automatic,
// including a write on disk when the library has no recordings to export.
func PrepareExportFolder(folder string) (string, error) {
	folder = exportDir(folder)
	if folder == "" {
		return "", i18n.Error("请先选择导出文件夹")
	}
	if isFile(folder) {
		return "", i18n.Error("导出路径不是文件夹")
	}
	if err := os.MkdirAll(folder, 0o755); err == nil {
		if f, err := os.CreateTemp(folder, ".actaviva-check-*"); err == nil {
			closeErr := f.Close()
			if err := os.Remove(f.Name()); err == nil && closeErr == nil {
				return folder, nil
			}
		}
	}
	return "", i18n.Error("无法写入导出文件夹，请检查文件夹权限和磁盘空间")
}

// WriteFolder saves a recording's Markdown into the export folder, if one is set.
func WriteFolder(id string) (string, error) {
	exportMu.Lock()
	defer exportMu.Unlock()
	folder := exportDir(LoadSettings().Export.Folder)
	if folder == "" {
		return "", nil
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	index := exportIndex(folder)
	path, err := writeMarkdown(id, folder, index)
	if err != nil || path == "" {
		return path, err
	}
	return path, saveExportIndex(index)
}

// ExportAll writes to the requested destination before making it automatic.
// Continue past a failed file and report the number that actually succeeded.
func ExportAll(folder string) (int, error) {
	exportMu.Lock()
	defer exportMu.Unlock()
	folder, err := PrepareExportFolder(folder)
	if err != nil {
		return 0, err
	}
	index := exportIndex(folder)
	n, failed := 0, 0
	rows, err := DB.Q("SELECT id FROM recordings WHERE status='ready' ORDER BY created_at,id")
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		id := r.S("id")
		if path, err := writeMarkdown(id, folder, index); err != nil {
			failed++
			log.Printf("%s: export failed: %v", id, err)
		} else if path != "" {
			n++
		}
	}
	same := exportDir(LoadSettings().Export.Folder) == folder
	if failed > 0 {
		if same {
			if err := saveExportIndex(index); err != nil {
				log.Printf("export index: %v", err)
			}
		}
		return n, i18n.Error("已导出 %d 条，%d 条失败，请检查目标文件及写入权限", n, failed)
	}
	if err := saveExportIndex(index); err != nil {
		return n, i18n.Error("已导出 %d 条，无法保存导出索引", n)
	}
	if !same {
		if _, err := UpdateSettings(func(s *Settings) { s.Export.Folder = folder }); err != nil {
			return n, i18n.Error("已导出 %d 条，无法保存导出设置", n)
		}
	}
	return n, nil
}

func exportIndex(folder string) map[string]string {
	index := map[string]string{}
	if raw, err := os.ReadFile(exportIndexPath()); err == nil {
		_ = json.Unmarshal(raw, &index)
	}
	if index["_folder"] != folder {
		index = map[string]string{"_folder": folder}
	}
	return index
}

func saveExportIndex(index map[string]string) error {
	raw, err := json.MarshalIndent(index, "", " ")
	if err != nil {
		return err
	}
	return replaceExport(exportIndexPath(), raw)
}

func replaceExport(target string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(target), ".actaviva-export-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), target)
}

func writeMarkdown(id, folder string, index map[string]string) (string, error) {
	rec := GetRec(id)
	if rec == nil {
		return "", nil
	}
	base := tr("日期不详")
	if t, ok := ParseTime(rec.RecordedAt); ok {
		base = t.Format("2006-01-02 1504")
	}
	desired := base + ".md"
	if safe := SafeFilename(rec.Title); safe != "" {
		desired = base + " " + safe + ".md"
	}
	owned := map[string]string{}
	for k, v := range index {
		if k != "_folder" {
			owned[v] = k
		}
	}
	text := Markdown(id, true)
	taken := func(name string) bool {
		owner, ok := owned[name]
		if ok {
			return owner != id
		}
		path := filepath.Join(folder, name)
		if !isFile(path) {
			return false
		}
		// A previous attempt can have written this exact file before a
		// later recording failed and the folder change was abandoned.
		old, err := os.ReadFile(path)
		return err != nil || string(old) != text
	}
	name := desired
	for k := 2; taken(name); k++ {
		name = fmt.Sprintf("%s %d.md", strings.TrimSuffix(desired, ".md"), k)
	}
	target := filepath.Join(folder, name)
	if old, err := os.ReadFile(target); err != nil || string(old) != text {
		if err := replaceExport(target, []byte(text)); err != nil {
			return "", err
		}
	}
	if old := index[id]; old != "" && old != name {
		_ = os.Remove(filepath.Join(folder, old))
	}
	index[id] = name
	return target, nil
}
