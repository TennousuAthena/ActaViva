package core

// People: everyone named in the recordings or remembered by their voice,
// with the avatar the user gave them.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Person is someone heard in the library.
type Person struct {
	Name         string  `json:"name"`
	Recordings   int     `json:"recordings"`
	Seconds      float64 `json:"seconds"`
	Last         string  `json:"last"`
	Voiceprint   string  `json:"voiceprint"`
	VoiceSeconds float64 `json:"voice_seconds"`
	Samples      int     `json:"samples"`
	TodosOpen    int     `json:"todos_open"`
	Me           bool    `json:"me"`
	// Avatar is the JSON the page draws the avatar from; "" for the default.
	Avatar string `json:"avatar"`
}

// isNobody says a speaker label names nobody in particular.
func isNobody(name string) bool {
	return name == "" || i18n.Is(name, "未知") || i18n.Is(name, "未识别") || unnamed.MatchString(name)
}

func avatars() map[string]string {
	out := map[string]string{}
	rows, _ := DB.Q("SELECT name, avatar FROM people WHERE avatar<>''")
	for _, r := range rows {
		out[r.S("name")] = r.S("avatar")
	}
	return out
}

// talkTime is how long each voice of each recording speaks ("<rec>#<speaker>").
func talkTime() map[string]float64 {
	out := map[string]float64{}
	rows, _ := DB.Q("SELECT rec_id, speaker, sum(end-start) AS s FROM lines WHERE speaker>=0 GROUP BY rec_id, speaker")
	for _, r := range rows {
		out[r.S("rec_id")+"#"+r.S("speaker")] = r.F("s")
	}
	return out
}

// PeopleList is everyone, me first, then by how many recordings they are in.
func PeopleList() []Person {
	s := LoadSettings()
	owner := s.OwnerName
	agg := map[string]*Person{}
	get := func(name string) *Person {
		p := agg[name]
		if p == nil {
			p = &Person{Name: name}
			agg[name] = p
		}
		return p
	}
	talk := talkTime()
	for _, rec := range AllRecs("ORDER BY recorded_at DESC") {
		seen := map[string]bool{}
		for k, v := range rec.Speakers {
			name := v
			if v == "用户" {
				name = owner
			}
			if isNobody(name) {
				continue
			}
			p := get(name)
			if !seen[name] {
				p.Recordings++
				seen[name] = true
			}
			p.Seconds += talk[rec.ID+"#"+k]
			if rec.RecordedAt > p.Last {
				p.Last = rec.RecordedAt
			}
		}
	}
	for _, vid := range VoiceIDs() {
		p := get(VoiceName(vid))
		p.Voiceprint = vid
		p.VoiceSeconds = wavSeconds(voiceWav(vid))
		if p.Samples = len(Samples(vid)); p.Samples == 0 {
			p.Samples = 1
		}
	}
	get(owner)
	todo := map[string]int{}
	tr, _ := DB.Q("SELECT owner, count(*) AS c FROM todos WHERE status='open' GROUP BY owner")
	for _, r := range tr {
		todo[r.S("owner")] = int(r.I("c"))
	}
	av := avatars()
	out := make([]Person, 0, len(agg))
	for _, p := range agg {
		p.TodosOpen = todo[p.Name]
		p.Me = p.Name == owner
		p.Avatar = av[p.Name]
		out = append(out, *p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Me != out[j].Me {
			return out[i].Me
		}
		if out[i].Recordings != out[j].Recordings {
			return out[i].Recordings > out[j].Recordings
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// PersonRec is a recording someone speaks in.
type PersonRec struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	RecordedAt string  `json:"recorded_at"`
	Kind       string  `json:"kind"`
	Speaker    int     `json:"speaker"`
	Seconds    float64 `json:"seconds"`
	// Score is how sure the voiceprint was, when it named the voice.
	Score   float64 `json:"score"`
	ByVoice bool    `json:"by_voice"`
}

// PersonDetail is a person with their recordings and voiceprint.
type PersonDetail struct {
	Person
	Recs  []PersonRec  `json:"recs"`
	Voice *VoiceDetail `json:"voice"`
}

// PersonInfo is everything about one person.
func PersonInfo(name string) (PersonDetail, error) {
	var me *Person
	for _, p := range PeopleList() {
		if p.Name == name {
			p := p
			me = &p
		}
	}
	if me == nil {
		return PersonDetail{}, fmt.Errorf("未找到「%s」", name)
	}
	out := PersonDetail{Person: *me, Recs: []PersonRec{}}
	owner := LoadSettings().OwnerName
	talk := talkTime()
	for _, rec := range AllRecs("ORDER BY recorded_at DESC") {
		for k, v := range rec.Speakers {
			if v == "用户" {
				v = owner
			}
			if v != name {
				continue
			}
			sp, _ := strconv.Atoi(k)
			r := PersonRec{ID: rec.ID, Title: rec.Title, RecordedAt: rec.RecordedAt, Kind: rec.Kind, Speaker: sp, Seconds: talk[rec.ID+"#"+k]}
			if m, ok := rec.Voices[k].(map[string]any); ok {
				if vid, _ := m["name"].(string); vid != "" && VoiceName(vid) == name {
					r.ByVoice = true
					r.Score, _ = m["score"].(float64)
				}
			}
			out.Recs = append(out.Recs, r)
		}
	}
	if me.Voiceprint != "" {
		out.Voice = Voice(me.Voiceprint, voiceEmbeddings())
	}
	return out, nil
}

// MARK: - Avatars

// SetAvatar keeps the avatar the page drew for someone ("" for the default).
func SetAvatar(name, avatar string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return i18n.Error("请填写名字")
	}
	if avatar != "" && !json.Valid([]byte(avatar)) {
		return i18n.Error("头像格式无效")
	}
	old := ""
	if row, _ := DB.Q1("SELECT avatar FROM people WHERE name=?", name); row != nil {
		old = row.S("avatar")
	}
	_, err := DB.X(`INSERT INTO people(name, avatar, created_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET avatar=excluded.avatar`, name, avatar, NowISO())
	if err == nil {
		dropUnusedPhoto(old, avatar)
	}
	return err
}

func photoOf(avatar string) string {
	var a struct {
		Photo string `json:"photo"`
	}
	_ = json.Unmarshal([]byte(avatar), &a)
	return a.Photo
}

// dropUnusedPhoto removes a photo the new avatar no longer shows.
func dropUnusedPhoto(old, now string) {
	p := photoOf(old)
	if p == "" || p == photoOf(now) || strings.ContainsAny(p, `/\`) {
		return
	}
	if row, _ := DB.Q1("SELECT count(*) AS c FROM people WHERE instr(avatar, ?) > 0", p); row != nil && row.I("c") > 0 {
		return
	}
	_ = os.Remove(filepath.Join(AvatarsDir(), p))
}

// SaveAvatarPhoto makes a 512 px square-fitting JPEG of an image for an
// avatar, and returns its file name.
func SaveAvatarPhoto(src string) (string, error) {
	if err := os.MkdirAll(AvatarsDir(), 0o755); err != nil {
		return "", err
	}
	name := NewID() + ".jpg"
	out, err := program(context.Background(), "sips", "-s", "format", "jpeg", "-s", "formatOptions", "85", "-Z", "512", src,
		"--out", filepath.Join(AvatarsDir(), name)).CombinedOutput()
	if err != nil {
		return "", i18n.Error("无法读取图片：%s", truncate(string(out), 200))
	}
	return name, nil
}

// AvatarPath is where an avatar photo is, "" when the name isn't one.
func AvatarPath(file string) string {
	if file == "" || strings.ContainsAny(file, `/\`) || strings.HasPrefix(file, ".") {
		return ""
	}
	return filepath.Join(AvatarsDir(), file)
}

// mergePersonRow moves a person's row to a new name; when the new name has
// one, it keeps that avatar unless it has none.
func mergePersonRow(old, new string) {
	from, _ := DB.Q1("SELECT * FROM people WHERE name=?", old)
	if from == nil {
		return
	}
	to, _ := DB.Q1("SELECT * FROM people WHERE name=?", new)
	if to == nil {
		_, _ = DB.X("UPDATE people SET name=? WHERE name=?", new, old)
		return
	}
	avatar, vp := to.S("avatar"), to.S("voiceprint")
	if avatar == "" {
		avatar = from.S("avatar")
	}
	if vp == "" {
		vp = from.S("voiceprint")
	}
	_, _ = DB.X("UPDATE people SET avatar=?, voiceprint=? WHERE name=?", avatar, vp, new)
	_, _ = DB.X("DELETE FROM people WHERE name=?", old)
	if avatar != from.S("avatar") {
		dropUnusedPhoto(from.S("avatar"), avatar)
	}
}

// MARK: - Who may be the same person

// Suggestion is two people who may be one: by their names ("name") or by
// how alike their voiceprints are ("voice").
type Suggestion struct {
	A     string  `json:"a"`
	B     string  `json:"b"`
	Why   string  `json:"why"`
	Score float64 `json:"score"`
}

// nameKey is how names compare: width, case, spaces and punctuation don't count.
func nameKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKC.String(s))
}

func pairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

// MergeSuggestions are the people who may be one, the most likely first.
// The one with the voiceprint (or in more recordings) comes first: it is
// the one to keep.
func MergeSuggestions() []Suggestion {
	people := PeopleList()
	dismissed := map[string]bool{}
	for _, k := range LoadSettings().DismissedMerges {
		dismissed[k] = true
	}
	rank := func(p Person) int {
		r := p.Recordings
		if p.Voiceprint != "" {
			r += 1000
		}
		if p.Me {
			r += 100000
		}
		return r
	}
	out := []Suggestion{}
	seen := map[string]bool{}
	add := func(a, b Person, why string, score float64) {
		k := pairKey(a.Name, b.Name)
		if seen[k] || dismissed[k] {
			return
		}
		seen[k] = true
		if rank(b) > rank(a) {
			a, b = b, a
		}
		out = append(out, Suggestion{A: a.Name, B: b.Name, Why: why, Score: score})
	}
	for i := range people {
		for j := i + 1; j < len(people); j++ {
			if nameKey(people[i].Name) == nameKey(people[j].Name) {
				add(people[i], people[j], "name", 1)
			}
		}
	}
	embs := voiceEmbeddings()
	byVoice := map[string]Person{}
	for _, p := range people {
		if p.Voiceprint != "" {
			byVoice[p.Voiceprint] = p
		}
	}
	for vid, p := range byVoice {
		for _, s := range SimilarVoices(vid, embs) {
			if s.Score >= SimilarAt {
				if q, ok := byVoice[s.Voice]; ok {
					add(p, q, "voice", s.Score)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// DismissMerge says two people are not one; they aren't suggested again.
func DismissMerge(a, b string) error {
	k := pairKey(a, b)
	_, err := UpdateSettings(func(s *Settings) {
		for _, d := range s.DismissedMerges {
			if d == k {
				return
			}
		}
		s.DismissedMerges = append(s.DismissedMerges, k)
	})
	return err
}
