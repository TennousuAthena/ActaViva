package main

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// High-frequency meter events carry a revision, never the entire meeting.
// All mutable fields below are protected by live.Mutex. Speakers and AI run
// separately so a slow model cannot hold up captions, capture or Stop.
type LiveDocument struct {
	Session    int               `json:"session"`
	Title      string            `json:"title"`
	Revision   int               `json:"revision"`
	Lines      []core.LiveLine   `json:"lines"`
	Topics     []core.LiveBranch `json:"topics"`
	Model      string            `json:"model"`
	Reach      core.Reach        `json:"reach"`
	Summarized int               `json:"summarized"`
	Waiting    bool              `json:"waiting"`
	Updating   bool              `json:"updating"`
	Failed     bool              `json:"failed"`
	// Completed sections precede the model's rolling window. Never send
	// them again or replace them with raw captions as the window advances.
	settled []core.LiveBranch
}
type liveClip struct {
	index int
	pcm   []byte
}
type meeting struct {
	LiveDocument
	ctx                 context.Context
	close               context.CancelFunc
	worker              chan liveClip
	samples             []byte
	end, start, deltaAt float64
	pending             string
	aiCancel            context.CancelFunc
	scheduled           bool
	selection           string
	next                time.Time
}

var sessionID atomic.Int32

func newMeeting(target core.LiveSummary) *meeting {
	ctx, cancel := context.WithCancel(context.Background())
	m := &meeting{LiveDocument: LiveDocument{Session: int(sessionID.Add(1)), Revision: 1, Lines: []core.LiveLine{}, Topics: []core.LiveBranch{}}, ctx: ctx, close: cancel, worker: make(chan liveClip, 6)}
	m.selection, m.Model, m.Reach = target.Selection, target.Label, target.Reach
	go m.recognize()
	return m
}
func (m *meeting) current() bool {
	return live.preview != nil && live.preview.book == m && m.ctx.Err() == nil
}
func (m *meeting) recognize() {
	var speakers core.LiveVoices
	var brief liveClip
	neural := voicesReady()
	for {
		select {
		case <-m.ctx.Done():
			return
		case clip := <-m.worker:
			speaker, name := speakers.Identify(m.ctx, clip.pcm, neural, nil)
			if speaker < 0 {
				if neural && len(clip.pcm) >= 24000 && len(clip.pcm) < 48000 {
					brief = clip
				}
				continue
			}
			// A new speaker can open with a very short phrase. Once we have
			// a reference, retry that one clip acoustically, never by proximity.
			match := false
			if brief.pcm != nil && brief.index+1 == clip.index {
				id, _ := speakers.Identify(m.ctx, brief.pcm, neural, nil)
				match = id == speaker
			}
			brief = liveClip{}
			live.Lock()
			if m.current() {
				if match {
					m.Lines[clip.index-1].Speaker = speaker
				}
				m.Lines[clip.index].Speaker = speaker
				if name != "" {
					for i := range m.Lines {
						if m.Lines[i].Speaker == speaker {
							m.Lines[i].Name = name
						}
					}
				}
				m.Revision++
			}
			live.Unlock()
		}
	}
}

// A short rolling PCM window is sufficient for the voice of the next clause.
func (m *meeting) audio(pcm []byte) {
	if m == nil || len(pcm) == 0 {
		return
	}
	m.end += float64(len(pcm)) / 32000
	m.samples = append(m.samples, pcm...)
	// A ten-second utterance can be up to eight seconds behind capture.
	if len(m.samples) > 24*32000 {
		m.samples = m.samples[len(m.samples)-20*32000:]
	}
	if m.pending != "" && m.end-m.deltaAt >= 1.45 {
		m.commit(m.pending)
	}
}
func (m *meeting) delta(text string) {
	if m == nil {
		return
	}
	m.pending += text
	m.deltaAt = m.end
	if strings.ContainsAny(text, "。？！!?；;\n") || strings.HasSuffix(strings.TrimSpace(text), ".") || utf8.RuneCountInString(m.pending) >= 110 || m.end-m.start >= 12 {
		m.commit(m.pending)
	}
}
func (m *meeting) commit(text string) {
	if m != nil {
		m.commitRange(text, m.start, m.end)
	}
}

// Use the audio the recognizer actually decoded. A slow decode must not
// claim the next speaker's first seconds or shift a link in the saved map.
func (m *meeting) commitRange(text string, first, stop float64) {
	m.pending = ""
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	end := max(m.start, min(stop, m.end))
	start := min(end, max(m.start, first, end-12))
	pos := func(t float64) int {
		return max(0, len(m.samples)-2*int(math.Round(16000*(m.end-t))))
	}
	raw := m.samples[pos(start):pos(end)]
	// Trim only leading quiet frames. Timestamps are on the recording clock,
	// not wall time, and exclude pause padding sent to the recognizer.
	for len(raw) > 640 && !voicedFrame(raw[:640]) {
		raw = raw[640:]
		start += 0.02
	}
	if len(raw) < 640 {
		start = min(end, max(m.start, first))
	}
	idx := len(m.Lines)
	m.Lines = append(m.Lines, core.LiveLine{Index: idx, Start: min(start, end), End: end, Text: text, Speaker: -1})
	m.Revision++
	m.start = end
	if len(raw) >= 16000 {
		select {
		case m.worker <- liveClip{idx, slices.Clone(raw)}:
		default:
		}
	}
	m.schedule()
}
func voicedFrame(p []byte) bool {
	var e float64
	for i := 0; i+1 < len(p); i += 2 {
		x := float64(int16(uint16(p[i]) | uint16(p[i+1])<<8))
		e += x * x
	}
	return e > float64(len(p)/2)*140*140
}
func (m *meeting) schedule() {
	if m.selection == "" || m.scheduled || m.Summarized == len(m.Lines) || m.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.aiCancel = cancel
	m.scheduled = true
	selection := m.selection
	retry := m.Waiting
	if m.next.IsZero() {
		// Group the first few fragments instead of sending just the greeting.
		m.next = time.Now().Add(3 * time.Second)
	}
	go func(after time.Duration) {
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(after):
		}
		for {
			wake := core.LiveSummaryWait(selection, retry)
			if wake == nil {
				break
			}
			live.Lock()
			if !m.current() || selection != m.selection {
				live.Unlock()
				return
			}
			if !m.Waiting {
				m.Waiting = true
				m.Failed = false
				m.Revision++
			}
			live.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}
		}
		live.Lock()
		if !m.current() || selection != m.selection {
			live.Unlock()
			return
		}
		count := len(m.Lines)
		m.Waiting, m.Failed, m.Updating = false, false, true
		m.next = time.Now().Add(15 * time.Second)
		m.Revision++
		start := max(0, count-28)
		lines := slices.Clone(m.Lines[start:])
		prior := m.LiveDocument
		previous := m.Summarized
		if previous < start {
			// Speaker matching can still update these lines during inference.
			prior.Lines = slices.Clone(m.Lines[:start])
		}
		live.Unlock()
		topics, err := core.SummarizeLive(ctx, selection, lines)
		var settled []core.LiveBranch
		if err == nil {
			settled = prior.beforeWindow(previous, start)
		}
		live.Lock()
		defer live.Unlock()
		if !m.current() || selection != m.selection {
			return
		}
		m.Updating = false
		m.scheduled = false
		m.Revision++
		if err == core.ErrLiveSummaryQueued {
			m.Waiting = true
			m.next = time.Now().Add(time.Second)
			m.schedule()
			return
		}
		m.Failed = err != nil
		if err == nil {
			m.Topics, m.settled = topics, settled
			m.Summarized = count
		} else {
			m.next = time.Now().Add(15 * time.Second)
		}
		// Keep earlier results on failure. Extract new clauses locally and
		// only retry the same service when there is new speech.
		if count < len(m.Lines) {
			m.schedule()
		}
	}(time.Until(m.next))
}
func (m *meeting) document() LiveDocument {
	d := m.LiveDocument
	d.Lines = slices.Clone(d.Lines)
	return d
}

// Freeze the evidence that left the window, splitting a branch if needed.
// A gap longer than one batch is covered by local excerpts.
func (d LiveDocument) beforeWindow(previous, start int) []core.LiveBranch {
	out := slices.Clone(d.settled)
	for _, b := range d.Topics {
		past := core.LiveBranch{Title: b.Title}
		for _, point := range b.Points {
			if point.Index < start {
				past.Points = append(past.Points, point)
			}
		}
		if len(past.Points) > 0 {
			out = append(out, past)
		}
	}
	if previous < start {
		out = append(out, core.LiveOutline(d.Lines[previous:start])...)
	}
	return out
}

func (d *LiveDocument) outline(n int) {
	if n == 0 {
		d.Topics = core.LiveOutline(d.Lines)
		return
	}
	var topics []core.LiveBranch
	for _, part := range [][]core.LiveBranch{d.settled, d.Topics, core.LiveOutline(d.Lines[n:])} {
		for _, branch := range part {
			if i := len(topics) - 1; i >= 0 && topics[i].Title == branch.Title && len(topics[i].Points)+len(branch.Points) <= 10 {
				topics[i].Points = slices.Concat(topics[i].Points, branch.Points)
			} else {
				topics = append(topics, branch)
			}
		}
	}
	d.Topics = topics
}
func (Library) LiveDocument(session int) LiveDocument {
	live.Lock()
	p := live.preview
	if p == nil || p.book == nil || p.book.Session != session {
		live.Unlock()
		return LiveDocument{}
	}
	d := p.book.document()
	live.Unlock()
	d.outline(d.Summarized)
	return d
}

// A change of recipient ends live requests for this recording. An in-flight
// reply cannot overwrite the map. The next recording uses the new settings.
func liveSummaryChanged(selection string) {
	live.Lock()
	defer live.Unlock()
	if live.preview == nil || live.preview.book == nil {
		return
	}
	m := live.preview.book
	if m.selection == "" || m.selection == selection {
		return
	}
	if m.aiCancel != nil {
		m.aiCancel()
	}
	m.selection, m.Model, m.Reach = "", "", core.Reach{}
	m.Waiting, m.Updating, m.scheduled, m.Failed = false, false, false, false
	m.Revision++
}

// RenameLive applies only to the session the person was editing.
func (Library) RenameLive(session int, title string) error {
	title = strings.TrimSpace(title)
	live.Lock()
	defer live.Unlock()
	if live.dir == "" || live.preview == nil || live.preview.book == nil || live.preview.book.Session != session {
		return i18n.Error("当前未在录音")
	}
	m := live.preview.book
	if m.Title == title {
		return nil
	}
	if err := core.NameLive(live.dir, title); err != nil {
		return err
	}
	m.Title = title
	m.Revision++
	return nil
}

func (Library) RecordingMap(id string) []core.LiveBranch { return core.SavedLiveOutline(id) }
