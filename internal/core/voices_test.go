package core

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNpyRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "v.coreml.npy")
	v := make([]float64, 256)
	for i := range v {
		v[i] = math.Sin(float64(i)) / 3
	}
	if err := writeNpy(p, v); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	// What np.save writes for 256 float64s: a 128-byte header and the data.
	if st.Size() != 128+256*8 {
		t.Fatalf("size %d", st.Size())
	}
	got, err := readNpy(p)
	if err != nil || !reflect.DeepEqual(got, v) {
		t.Fatalf("read back %v %v", err, got[:3])
	}
	if c := cosine(v, got); math.Abs(c-1) > 1e-12 {
		t.Fatalf("cosine %v", c)
	}
}

func TestWavSeconds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.wav")
	data := make([]byte, 16000*2*3) // 3 s of 16 kHz mono 16-bit
	h := []byte("RIFF\x00\x00\x00\x00WAVEfmt ")
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint32(h, 16000)
	h = binary.LittleEndian.AppendUint32(h, 32000)
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, []byte("LIST")...)
	h = binary.LittleEndian.AppendUint32(h, 4)
	h = append(h, []byte("INFO")...)
	h = append(h, []byte("data")...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))
	if err := os.WriteFile(p, append(h, data...), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := wavSeconds(p); s != 3 {
		t.Fatalf("seconds %v", s)
	}
}

func TestParseVocabLines(t *testing.T) {
	got := parseVocab("Uniswap V3\nMorpho = 莫拉、莫法\n\n  浩然＝好然, 豪然 \n = 没有词\n")
	if len(got) != 4 || got[0].word != "Uniswap V3" || len(got[0].heard) != 0 {
		t.Fatalf("%+v", got)
	}
	if got[1].word != "Morpho" || !reflect.DeepEqual(got[1].heard, []string{"莫拉", "莫法"}) {
		t.Fatalf("%+v", got[1])
	}
	if got[2].word != "浩然" || !reflect.DeepEqual(got[2].heard, []string{"好然", "豪然"}) || got[2].n != 4 {
		t.Fatalf("%+v", got[2])
	}
	if got[3].word != "" || got[3].n != 5 {
		t.Fatalf("a line without a word is skipped: %+v", got[3])
	}
}

func TestVocabRules(t *testing.T) {
	if vocabKey("ＲｅｓＮｅｔ  50") != "resnet 50" {
		t.Fatal(vocabKey("ＲｅｓＮｅｔ  50"))
	}
	if got := withHeard([]string{"好然"}, []string{"好然", " 豪然 ", "浩然", ""}, "浩然"); !reflect.DeepEqual(got, []string{"好然", "豪然"}) {
		t.Fatalf("withHeard %v", got)
	}
	for _, c := range []struct {
		heard, word string
		ok          bool
	}{{"好然", "浩然", true}, {"浩然", "浩然", false}, {"然", "浩然", false}, {"好然，", "浩然", true}, {"a.b", "ab", false}} {
		if learnable(c.heard, c.word) != c.ok {
			t.Fatalf("learnable(%q, %q) should be %v", c.heard, c.word, c.ok)
		}
	}
	pairs := fixPairs([]VocabEntry{
		{Word: "浩然", Heard: []string{"好然", "豪"}},
		{Word: "nnU-Net", Heard: []string{"N U Net", "恩恩优耐特"}},
		{Word: "郝然", Heard: []string{"好然"}},
	})
	// "好然" is heard for two words and "豪" is one character: neither is safe.
	want := []fixPair{{"N U Net", "nnU-Net"}, {"恩恩优耐特", "nnU-Net"}}
	if !reflect.DeepEqual(pairs, want) {
		t.Fatalf("fixPairs %v", pairs)
	}
}

func TestAssignSpeakersByOverlap(t *testing.T) {
	lines := []Line{
		{Idx: 0, Start: 0, End: 4, Speaker: -1},
		{Idx: 1, Start: 4, End: 9, Speaker: -1},
		{Idx: 2, Start: 9.5, End: 10, Speaker: -1},
		{Idx: 3, Start: 30, End: 31, Speaker: -1},
	}
	segs := []segment{{Start: 0, End: 5, Speaker: 0}, {Start: 5, End: 9.2, Speaker: 1}}
	got := assignSpeakers(lines, segs)
	// Line 1 is mostly voice 1; line 2 is nearest voice 1; line 3 is far from any voice.
	if !reflect.DeepEqual(got, map[int]int{0: 0, 1: 1, 2: 1}) {
		t.Fatalf("%v", got)
	}
	back := segmentsFromLines([]Line{{Start: 0, End: 2, Speaker: 0}, {Start: 2.5, End: 4, Speaker: 0}, {Start: 4, End: 6, Speaker: 1}})
	if len(back) != 2 || back[0].End != 4 || back[0].Duration != 4 || back[1].Speaker != 1 {
		t.Fatalf("%+v", back)
	}
}

func TestNameKeysFindVariants(t *testing.T) {
	if nameKey("Jia Hui") != nameKey("jiahui") || nameKey("Kai") != nameKey("kai") || nameKey("嘉慧") == nameKey("浩然") {
		t.Fatal("name keys")
	}
	if pairKey("b", "a") != "a|b" {
		t.Fatal(pairKey("b", "a"))
	}
}

func TestKindLines(t *testing.T) {
	if got := kindLine(KindDef{ID: "meeting", Name: "会议", Base: "meeting"}); got != `"meeting" (people discussing work)` {
		t.Fatal(got)
	}
	got := kindLine(KindDef{ID: "k1a2b3c", Name: "组会", Base: "meeting", Hint: "按人记进展"})
	if got != `"k1a2b3c" (组会: 按人记进展, written like a meeting)` {
		t.Fatal(got)
	}
}
