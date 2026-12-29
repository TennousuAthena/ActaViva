package core

// Tags are the user's own labels on recordings, beside their kind: a
// project, a course, a client. Each has one of the soft colors.

import (
	"actaviva/internal/i18n"
	"slices"
	"sort"
	"strings"
)

// TagInfo is a tag, its color and how many recordings have it.
type TagInfo struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Count int    `json:"count"`
}

// MaxTags is how many tags one recording takes.
const MaxTags = 8

// cleanTag trims a tag and drops a leading #; "" when nothing is left.
func cleanTag(t string) string {
	t = strings.Join(strings.Fields(strings.TrimLeft(strings.TrimSpace(t), "#＃")), " ")
	for nameLen(t) > 12 {
		rs := []rune(t)
		t = strings.TrimSpace(string(rs[:len(rs)-1]))
	}
	return t
}

func cleanTags(tags []string) []string {
	out := []string{}
	for _, t := range tags {
		if t = cleanTag(t); t != "" && !slices.Contains(out, t) && len(out) < MaxTags {
			out = append(out, t)
		}
	}
	return out
}

// TagColor is a tag's color: the user's, or one picked by its name.
func TagColor(s Settings, name string) string {
	if c := s.TagColors[name]; c != "" {
		return c
	}
	return colorByName(name)
}

func saveTags(rec *Recording, tags []string) error {
	if err := UpdateRec(rec.ID, F{"tags": tags}); err != nil {
		return err
	}
	_, err := WriteFolder(rec.ID)
	changed(rec.ID)
	return err
}

// SetTags gives a recording its tags.
func SetTags(id string, tags []string) ([]string, error) {
	rec := GetRec(id)
	if rec == nil {
		return nil, i18n.Error("录音不存在")
	}
	tags = cleanTags(tags)
	return tags, saveTags(rec, tags)
}

// TagInfos are the tags in use, the most used first.
func TagInfos() []TagInfo {
	s := LoadSettings()
	count := map[string]int{}
	for _, r := range AllRecs("") {
		for _, t := range r.Tags {
			count[t]++
		}
	}
	out := []TagInfo{}
	for t, n := range count {
		out = append(out, TagInfo{Name: t, Color: TagColor(s, t), Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// RenameTag renames a tag everywhere; a name in use merges the two.
func RenameTag(old, name string) (int, error) {
	name = cleanTag(name)
	if name == "" {
		return 0, i18n.Error("请填写标签名称")
	}
	n := 0
	for _, r := range AllRecs("") {
		if !slices.Contains(r.Tags, old) {
			continue
		}
		tags := []string{}
		for _, t := range r.Tags {
			if t == old {
				t = name
			}
			tags = append(tags, t)
		}
		if err := saveTags(r, cleanTags(tags)); err != nil {
			return n, err
		}
		n++
	}
	_, err := UpdateSettings(func(s *Settings) {
		if c, ok := s.TagColors[old]; ok {
			if s.TagColors[name] == "" {
				s.TagColors[name] = c
			}
			delete(s.TagColors, old)
		}
	})
	return n, err
}

// DeleteTag takes a tag off every recording.
func DeleteTag(name string) (int, error) {
	n := 0
	for _, r := range AllRecs("") {
		if !slices.Contains(r.Tags, name) {
			continue
		}
		tags := slices.DeleteFunc(slices.Clone(r.Tags), func(t string) bool { return t == name })
		if err := saveTags(r, tags); err != nil {
			return n, err
		}
		n++
	}
	_, err := UpdateSettings(func(s *Settings) { delete(s.TagColors, name) })
	return n, err
}

// SetTagColor gives a tag another color.
func SetTagColor(name, color string) error {
	if !slices.Contains(Colors, color) {
		return i18n.Error("颜色不存在")
	}
	_, err := UpdateSettings(func(s *Settings) {
		if s.TagColors == nil {
			s.TagColors = map[string]string{}
		}
		s.TagColors[name] = color
	})
	return err
}
