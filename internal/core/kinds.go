package core

// Kinds of recording. The library starts with seven; the user can rename,
// add and remove them. Each kind is written after one of the seven built-in
// templates (Base), which picks what the notes stress, and may carry a hint
// of its own for the notes.

import (
	"actaviva/internal/i18n"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strings"
)

// KindDef is one kind of recording. Icon and Color are how the page shows
// it: one of the page's kind icons and one of its soft colors.
type KindDef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Base  string `json:"base"`
	Hint  string `json:"hint"`
	Icon  string `json:"icon,omitempty"`
	Color string `json:"color,omitempty"`
}

// KindInfo is a kind and how many recordings have it.
type KindInfo struct {
	KindDef
	Count   int  `json:"count"`
	BuiltIn bool `json:"built_in"`
}

var builtinKinds = []KindDef{
	{ID: "meeting", Name: "会议", Base: "meeting"}, {ID: "lecture", Name: "课堂", Base: "lecture"},
	{ID: "memo", Name: "速记", Base: "memo"}, {ID: "call", Name: "通话", Base: "call"},
	{ID: "interview", Name: "访谈", Base: "interview"}, {ID: "media", Name: "视频/播客", Base: "media"},
	{ID: "other", Name: "其他", Base: "other"},
}

// kindLooks are the built-in kinds' icons and colors; a kind of the user's
// starts with its template's icon.
var kindLooks = map[string][2]string{
	"meeting": {"users", "blue"}, "lecture": {"teacher", "green"}, "memo": {"note", "yellow"},
	"call": {"call", "orange"}, "interview": {"mic", "purple"}, "media": {"film", "pink"}, "other": {"folder", "gray"},
}

// Colors are the soft colors kinds and tags come in.
var Colors = []string{"blue", "green", "yellow", "orange", "purple", "pink", "teal", "red", "gray"}

var lookRe = regexp.MustCompile(`^[a-z0-9-]{1,24}$`)

// colorByName gives a name one of the colors, the same every time.
func colorByName(name string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return Colors[int(h.Sum32()%uint32(len(Colors)-1))] // not gray: that's 其他's
}

func withLook(k KindDef) KindDef {
	look, builtIn := kindLooks[k.ID]
	if !builtIn {
		look = kindLooks[k.Base]
		look[1] = colorByName(k.ID)
	}
	if k.Icon == "" {
		k.Icon = look[0]
	}
	if k.Color == "" {
		k.Color = look[1]
	}
	return k
}

var kindEN = map[string]string{
	"meeting": "meeting", "lecture": "class or lecture", "memo": "voice memo", "call": "phone call",
	"interview": "interview", "media": "published video, podcast or talk", "other": "recording",
}

var kindRuleEN = map[string]string{
	"meeting": "people discussing work", "lecture": "a class or teaching", "memo": "one person noting thoughts or plans",
	"call": "a phone call", "interview": "an interview", "media": "a video, podcast or talk made for an audience",
	"other": "anything else",
}

// KindList is the library's kinds, in the user's order.
func KindList() []KindDef {
	list := LoadSettings().Kinds
	if list == nil {
		list = builtinKinds
	}
	out := make([]KindDef, len(list))
	for i, k := range list {
		k.Name = kindNameNow(k)
		out[i] = withLook(k)
	}
	return out
}

// kindNameNow is a kind's name; a built-in one that kept its own is said in
// the language the app shows.
func kindNameNow(k KindDef) string {
	for _, b := range builtinKinds {
		if b.ID == k.ID && i18n.Is(k.Name, b.Name) {
			return tr(b.Name)
		}
	}
	return k.Name
}

// KindOf finds a kind by its id.
func KindOf(id string) (KindDef, bool) {
	for _, k := range KindList() {
		if k.ID == id {
			return k, true
		}
	}
	return KindDef{}, false
}

// KindName is the name of a kind, "" for none or an unknown one.
func KindName(id string) string {
	k, _ := KindOf(id)
	return k.Name
}

// BaseKind is the built-in template a kind is written after, "" when unknown.
func BaseKind(id string) string {
	if k, ok := KindOf(id); ok {
		return k.Base
	}
	return ""
}

func knownKind(k string) string {
	if _, ok := KindOf(k); ok {
		return k
	}
	return ""
}

// kindFromModel reads the kind a model wrote: an id, or a kind's name.
func kindFromModel(s string) string {
	s = strings.TrimSpace(s)
	for _, k := range KindList() {
		if strings.EqualFold(k.ID, s) || k.Name == s {
			return k.ID
		}
	}
	return ""
}

func isBase(b string) bool {
	_, ok := kindEN[b]
	return ok
}

// KindInfos are the kinds with how many recordings each has.
func KindInfos() []KindInfo {
	count := map[string]int{}
	rows, _ := DB.Q("SELECT kind, count(*) AS c FROM recordings GROUP BY kind")
	for _, r := range rows {
		count[r.S("kind")] = int(r.I("c"))
	}
	out := []KindInfo{}
	for _, k := range KindList() {
		out = append(out, KindInfo{KindDef: k, Count: count[k.ID], BuiltIn: isBase(k.ID)})
	}
	return out
}

func cleanKindName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", i18n.Error("请填写类型名称")
	}
	if nameLen(name) > 12 {
		return "", i18n.Error("类型名称最多 12 个字")
	}
	return name, nil
}

func saveKinds(list []KindDef) error {
	_, err := UpdateSettings(func(s *Settings) { s.Kinds = list })
	return err
}

// AddKind adds a kind of recording written after base.
func AddKind(name, base, hint string) (KindDef, error) {
	name, err := cleanKindName(name)
	if err != nil {
		return KindDef{}, err
	}
	if !isBase(base) {
		base = "meeting"
	}
	list := KindList()
	for _, k := range list {
		if k.Name == name {
			return KindDef{}, i18n.Error("「%s」已存在", name)
		}
	}
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	k := withLook(KindDef{ID: "k" + hex.EncodeToString(b), Name: name, Base: base, Hint: strings.TrimSpace(hint)})
	return k, saveKinds(append(list, k))
}

// UpdateKind renames a kind, or changes its template or hint. The built-in
// kinds keep their own template.
func UpdateKind(id, name, base, hint string) error {
	name, err := cleanKindName(name)
	if err != nil {
		return err
	}
	list := KindList()
	found := false
	for i, k := range list {
		if k.ID != id && k.Name == name {
			return i18n.Error("「%s」已存在", name)
		}
		if k.ID == id {
			found = true
			list[i].Name = name
			list[i].Hint = strings.TrimSpace(hint)
			if !isBase(id) && isBase(base) {
				list[i].Base = base
			}
		}
	}
	if !found {
		return i18n.Error("类型不存在")
	}
	return saveKinds(list)
}

// DeleteKind removes a kind; its recordings become moveTo.
func DeleteKind(id, moveTo string) (int, error) {
	list := KindList()
	if len(list) <= 1 {
		return 0, i18n.Error("至少保留一个类型")
	}
	kept := []KindDef{}
	for _, k := range list {
		if k.ID != id {
			kept = append(kept, k)
		}
	}
	if len(kept) == len(list) {
		return 0, i18n.Error("类型不存在")
	}
	if moveTo == id {
		return 0, i18n.Error("请选择其他类型")
	}
	valid := moveTo == "auto"
	for _, k := range kept {
		valid = valid || k.ID == moveTo
	}
	if !valid {
		return 0, i18n.Error("目标类型不存在")
	}
	res, err := DB.X("UPDATE recordings SET kind=?, updated_at=? WHERE kind=?", moveTo, NowISO(), id)
	if err != nil {
		return 0, err
	}
	if err := saveKinds(kept); err != nil {
		return 0, err
	}
	rows, _ := DB.Q("SELECT id FROM recordings WHERE kind=?", moveTo)
	for _, r := range rows {
		changed(r.S("id"))
	}
	return int(res.Changes), nil
}

// SetKindLook gives a kind another icon or color.
func SetKindLook(id, icon, color string) error {
	if !lookRe.MatchString(icon) || !slices.Contains(Colors, color) {
		return i18n.Error("图标或颜色不存在")
	}
	list := KindList()
	for i, k := range list {
		if k.ID == id {
			list[i].Icon, list[i].Color = icon, color
			return saveKinds(list)
		}
	}
	return i18n.Error("类型不存在")
}

// MoveKind moves a kind up (-1) or down (+1) the list.
func MoveKind(id string, by int) error {
	list := KindList()
	for i, k := range list {
		if k.ID == id {
			j := i + by
			if j < 0 || j >= len(list) {
				return nil
			}
			list[i], list[j] = list[j], list[i]
			return saveKinds(list)
		}
	}
	return i18n.Error("类型不存在")
}

// kindLine is how a kind is described to the model that picks one.
func kindLine(k KindDef) string {
	if isBase(k.ID) {
		return fmt.Sprintf(`"%s" (%s)`, k.ID, kindRuleEN[k.ID])
	}
	what := k.Name
	if k.Hint != "" {
		what += ": " + k.Hint
	}
	return fmt.Sprintf(`"%s" (%s, written like a %s)`, k.ID, what, kindEN[k.Base])
}
