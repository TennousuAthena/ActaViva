package core

import (
	"actaviva/internal/i18n"
	"actaviva/internal/sqlite"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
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

// TodoOwners splits a joint assignment into its named participants. An empty
// result is an unassigned task, independent of the interface language.
func TodoOwners(owner string) []string {
	names := []string{}
	if strings.EqualFold(strings.TrimSpace(owner), "n/a") {
		return names
	}
	for _, field := range strings.FieldsFunc(owner, func(r rune) bool { return strings.ContainsRune("、,，/", r) }) {
		name := strings.TrimSpace(field)
		switch strings.ToLower(name) {
		case "", "未指定", "對方", "对方", "待定", "无", "無", "不详", "不詳", "unassigned", "unspecified", "unknown", "tbd", "none": // i18n:off
			continue
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// NoteHeadings gives the conclusion and question headings for a template.
func NoteHeadings(kind string) (string, string) {
	return tr(cmp.Or(conclusionsLabel[kind], "结论")), tr(cmp.Or(questionsLabel[kind], "待定问题"))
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
	_, err := WriteFolder(row.S("rec_id"))
	changed(row.S("rec_id"))
	return err
}

func tclock(t *float64) string {
	if t == nil {
		return ""
	}
	return " [" + Clock(*t) + "]"
}

// Markdown is a recording as one Markdown file with frontmatter.
func Markdown(id string, transcript bool) string {
	// Read one revision, even while another process installs a transcript.
	var rec *Recording
	var lines []Line
	var todos []TodoRow
	err := DB.Tx(func(tx *sqlite.Tx) error {
		var err error
		rec, err = recordingTx(tx, id)
		if err != nil {
			return err
		}
		rows, err := TxQ(tx, "SELECT * FROM lines WHERE rec_id=? ORDER BY idx", id)
		if err != nil {
			return err
		}
		lines = linesOf(rows)
		rows, err = TxQ(tx, "SELECT * FROM todos WHERE rec_id=? AND status!='dismissed' ORDER BY t", id)
		if err != nil {
			return err
		}
		for _, r := range rows {
			todos = append(todos, todoOf(r))
		}
		return nil
	})
	if err != nil {
		return ""
	}
	n := rec.Notes
	kind := knownKind(rec.Kind)
	if kind == "" && n != nil {
		kind = knownKind(n.Kind)
	}
	who := People(rec, lines)
	minutes := int(math.Round(rec.Duration / 60))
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
	meta = append(meta, Minutes(rec.Duration))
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
			label, _ := NoteHeadings(kind)
			out = append(out, "## "+label, "")
			for _, c := range n.Conclusions {
				out = append(out, "- "+c.Text+tclock(c.T))
			}
			out = append(out, "")
		}
		if len(todos) > 0 {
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
			_, label := NoteHeadings(kind)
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
				out = append(out, fmt.Sprintf("**[%s] %s**  %s", Clock(start), SpeakerLabel(cur, rec.Speakers, owner), joinSpoken(buf)), "")
			} else {
				out = append(out, fmt.Sprintf("**[%s]** %s", Clock(start), joinSpoken(buf)), "")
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

// Render consecutive speech fragments without gluing words or inserting
// spaces into CJK text. Explicit whitespace always wins.
func joinSpoken(parts []string) string {
	var b strings.Builder
	var last rune
	for _, s := range parts {
		if s == "" {
			continue
		}
		first, _ := utf8.DecodeRuneInString(s)
		if wordBoundary(last, first) {
			b.WriteByte(' ')
		}
		b.WriteString(s)
		last, _ = utf8.DecodeLastRuneInString(s)
	}
	return b.String()
}
func wordBoundary(a, b rune) bool {
	word := func(r rune) bool {
		return (unicode.IsLetter(r) || unicode.IsDigit(r)) && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}
	return (word(a) || strings.ContainsRune(".,!?:;)]”", a)) && word(b)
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
func WriteFolder(id string) (path string, err error) {
	exportMu.Lock()
	defer exportMu.Unlock()
	folder := exportDir(LoadSettings().Export.Folder)
	if folder == "" {
		return "", nil
	}
	defer func() { err = exportStatus(id, err) }()
	lock, err := libraryLock("export")
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err = os.MkdirAll(folder, 0755); err != nil {
		return "", err
	}
	index := exportIndex(folder)
	path, err = writeMarkdown(id, folder, index, exportOwners(index))
	if path != "" {
		if e := saveExportIndex(index); e != nil {
			return path, e
		}
	}
	return path, err
}

var errManualExport = i18n.Error("已保留手动修改的文件，新内容已另存")

func exportStatus(id string, err error) error {
	if err != nil && !errors.Is(err, errManualExport) {
		err = i18n.Error("修改已保存，自动导出失败，请检查文件夹后重试")
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if r, e := DB.X("UPDATE recordings SET export_error=? WHERE id=? AND export_error<>?", msg, id, msg); e == nil && r.Changes > 0 {
		changed(id)
	}
	return err
}
func exportOwners(index map[string]string) map[string]string {
	owned := map[string]string{}
	for k, v := range index {
		if !strings.HasPrefix(k, "_") {
			owned[v] = k
		}
	}
	return owned
}

// ExportAll writes to the requested destination before making it automatic.
// Continue past a failed file and report the number that actually succeeded.
func ExportAll(folder string) (int, error) {
	exportMu.Lock()
	defer exportMu.Unlock()
	lock, err := libraryLock("export")
	if err != nil {
		return 0, err
	}
	defer lock.Close()
	folder, err = PrepareExportFolder(folder)
	if err != nil {
		return 0, err
	}
	index := exportIndex(folder)
	owned := exportOwners(index)
	n, failed, conflicts := 0, 0, 0
	rows, err := DB.Q("SELECT id,export_error FROM recordings WHERE status='ready' ORDER BY created_at,id")
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		id := r.S("id")
		path, e := writeMarkdown(id, folder, index, owned)
		if r.S("export_error") != "" || e != nil {
			_ = exportStatus(id, e)
		}
		if errors.Is(e, errManualExport) {
			conflicts++
			n++
			continue
		}
		if err := e; err != nil {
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
	if conflicts > 0 {
		return n, errManualExport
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
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), target)
}

func writeMarkdown(id, folder string, index, owned map[string]string) (string, error) {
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
	text := Markdown(id, true)
	if text == "" {
		return "", errNoRec
	}
	previous, key := index[id], "_digest:"+id
	if !filepath.IsLocal(previous) || filepath.Base(previous) != previous {
		previous = ""
	}
	conflict := false
	// A legacy index without a digest proves only the filename. Adopt it
	// only when its bytes match the current export exactly.
	if previous != "" {
		p := filepath.Join(folder, previous)
		old, e := os.ReadFile(p)
		if e != nil && !os.IsNotExist(e) {
			return "", e
		}
		if e == nil && string(old) != text && digest(old) != index[key] {
			conflict = true
			owned[previous] = "manual"
		}
	}
	name := desired
	for k := 2; ; k++ {
		target := filepath.Join(folder, name)
		owner := owned[name]
		if owner == "" || owner == id {
			old, e := os.ReadFile(target)
			if os.IsNotExist(e) {
				if err := createExport(target, []byte(text)); err != nil {
					return "", err
				}
				break
			}
			if e != nil {
				return "", e
			}
			if string(old) == text {
				break
			}
			if owner == id && digest(old) == index[key] {
				if err := replaceExport(target, []byte(text)); err != nil {
					return "", err
				}
				break
			}
			if owner == id {
				conflict = true
			}
		}
		name = fmt.Sprintf("%s %d.md", strings.TrimSuffix(desired, ".md"), k)
	}
	target := filepath.Join(folder, name)
	if previous != "" && previous != name && !conflict {
		old := filepath.Join(folder, previous)
		if info, err := os.Stat(old); err == nil {
			now, _ := os.Stat(target)
			if now == nil || !os.SameFile(info, now) {
				if h, e := fileHash(old); e != nil || h != index[key] {
					conflict = true
				} else if e = os.Remove(old); e != nil {
					return "", e
				}
			}
		}
		delete(owned, previous)
	}
	index[id], index[key], owned[name] = name, digest([]byte(text)), id
	if conflict {
		return target, errManualExport
	}
	return target, nil
}

// An unrelated file created after the existence check must survive.
func createExport(target string, raw []byte) error {
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// Minutes formats a recording duration in the library and Markdown exports.
func Minutes(seconds float64) string {
	n := int(math.Round(seconds / 60))
	if n < 1 {
		return tr("不到 1 分钟")
	}
	return tr("%d 分钟", n)
}
