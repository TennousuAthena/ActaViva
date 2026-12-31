package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"actaviva/internal/i18n"
)

const TinyModel = "TinyASR"
const tinyRevision = "0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239"
const tinyVAD = "silero_vad.onnx.gz"
const tinyLID = "tinylid.bin.gz"

// HF LFS object IDs for the compressed files at tinyRevision, never main.
type tinyAsset struct {
	size int64
	sha  string
}

var tinyAssets = map[string]tinyAsset{
	"silero_vad.onnx.gz":       {1936861, "4f4fd094f7d05a852d037c5c190c91fd2c0b87047f4f788da63ad7322e7fbc13"},
	"tinylid.bin.gz":           {3877996, "40237963d6012b31ac8a62a3efe887f0a1a1a07ed6dd99bf0b3e48b739029876"},
	"zh.tzf.gz":                {37248428, "533cd1ccf30fc6f4e0308dfa81f80f0323bacc51a927c1850a24e7a8e176bb59"},
	"en-ru-uk.tzf.gz":          {33400935, "5215d4e6c90b9c119f1267862d83833ba5b6ea9c28c5df4ebefe4265e26f2f53"},
	"yue.tzf.gz":               {39728127, "8e7cce5aed5c546930259bb7f0eb5073b72194c2a403775b5b30e00c32fec29e"},
	"ja.tzf.gz":                {38764152, "a45ae9ceefd835f445129186d305162ee40a2c7603b2c8bd762e4a51cbb303d7"},
	"ko.tzf.gz":                {37771646, "90628502ceb88b0d06f7d47a0d01f2a2c5be7ff5df940050c8a58837396a24f0"},
	"ar.tzf.gz":                {31288180, "ab77dcb6a17fd2b4b0d0ecf1534f6b1147ab28dbabcd6e5a4c4340bdd5eeb4e3"},
	"pl-cs-sk.tzf.gz":          {31813763, "66ecf9a7b787e9dc77e8b1eb56357e38f309101ea8c531825b34961f8da891fd"},
	"nl-sv-no-da-is-af.tzf.gz": {38278216, "f3953e13b986071c11fc333ae6d9ca973fc0a67e9364fb5203e4ac7082e8d234"},
	"hu-fi-et.tzf.gz":          {37774766, "1a9748a89206e1dd0d34111d36e9c26e6ce81118da9258287601adcaaebca353"},
	"fr-de.tzf.gz":             {32274593, "bad824503ae2250abab9004e36e863746e540209e01200a2294314e185a6b226"},
	"el.tzf.gz":                {35845004, "d3f8672c1908d2bcc34c92ee33b32ea89deea0c0e94559b923d5b4a7f3cc2361"},
	"hi-mr-ur.tzf.gz":          {31845582, "e3e961db0dfb0fc7508b70015280a1e7aae97d5a458840ca08b7d475e59a94ed"},
	"id-ms.tzf.gz":             {31307736, "5f4dc3a9a59b4ffbac3dfcef3cbd487c1859cb3967f38c1400e7a85230ae7eac"},
	"en-es-it-pt.tzf.gz":       {32201841, "7f2dcfcf16abd076769291aff538afa48ae08697c1ec69b90c7b9896f28b2e20"},
	"bg-sr-hr-bs-sl-mk.tzf.gz": {36792910, "5a0818f88129b4ca15a6e5684901329a056661d9b8b8025d69ac8bb242d9d189"},
	"fa.tzf.gz":                {35815690, "88dce8f9af55e337f325834222808017fe5764a35e5a8ac52375b4779808e71f"},
	"ro-sq.tzf.gz":             {36809390, "3ded1e7a2330cf38ebabbf1521d90f91ab6f3c32fbf01be009910fc190546d91"},
	"th-lo.tzf.gz":             {36804870, "0293cfe94a3a344c308365e348570427d6436f7bcc737da961d69eedc4c2b7d8"},
	"tr-az.tzf.gz":             {31313496, "8c24de3262e4615cb0734a32be7ebf9e48eaddf60d9a9bfd4f95d16bb0691a78"},
	"vi.tzf.gz":                {36794068, "57435cb0ccc03aabd571b15fe550dcb5474f7abc75d4e7f541aaa7d5cf6d25fe"},
}

var tinyCodes = map[string]string{
	"zh":  "zh.tzf.gz",
	"en":  "en-ru-uk.tzf.gz",
	"ru":  "en-ru-uk.tzf.gz",
	"yue": "yue.tzf.gz",
	"ja":  "ja.tzf.gz",
	"ko":  "ko.tzf.gz",
	"ar":  "ar.tzf.gz",
	"pl":  "pl-cs-sk.tzf.gz",
	"cs":  "pl-cs-sk.tzf.gz",
	"nl":  "nl-sv-no-da-is-af.tzf.gz",
	"sv":  "nl-sv-no-da-is-af.tzf.gz",
	"da":  "nl-sv-no-da-is-af.tzf.gz",
	"hu":  "hu-fi-et.tzf.gz",
	"fi":  "hu-fi-et.tzf.gz",
	"fr":  "fr-de.tzf.gz",
	"de":  "fr-de.tzf.gz",
	"el":  "el.tzf.gz",
	"hi":  "hi-mr-ur.tzf.gz",
	"id":  "id-ms.tzf.gz",
	"ms":  "id-ms.tzf.gz",
	"es":  "en-es-it-pt.tzf.gz",
	"it":  "en-es-it-pt.tzf.gz",
	"pt":  "en-es-it-pt.tzf.gz",
	"mk":  "bg-sr-hr-bs-sl-mk.tzf.gz",
	"fa":  "fa.tzf.gz",
	"ro":  "ro-sq.tzf.gz",
	"th":  "th-lo.tzf.gz",
	"tr":  "tr-az.tzf.gz",
	"vi":  "vi.tzf.gz",
}

func tinyCode(lang string) string {
	id := NormalizeLanguage(lang)
	if id == "Cantonese" {
		return "yue"
	}
	return langByID[id].iso1
}

func tinyDialect(code string) string {
	if code == "zh" {
		if i18n.Lang() == i18n.Hant {
			return "zh-Hant"
		}
		return "zh-Hans"
	}
	return code
}

func tinyPath(file string) string {
	return filepath.Join(Home, "models", TinyModel, tinyRevision, file)
}

// tinyInstalledSignature identifies the exact set of installed TinyASR packs so
// a checkpoint written while a language was missing is invalidated once new
// packs are added.
func tinyInstalledSignature() string {
	var files []string
	for file := range tinyAssets {
		if IsTinyPack(file) && tinyPresent(file) {
			files = append(files, file)
		}
	}
	slices.Sort(files)
	return strings.Join(files, ",")
}

func tinyPresent(file string) bool {
	a, ok := tinyAssets[file]
	if !ok {
		return false
	}
	s, err := os.Lstat(tinyPath(file))
	return err == nil && s.Mode().IsRegular() && s.Size() == a.size
}

func tinyFiles(pack string) []string { return []string{tinyVAD, tinyLID, pack} }

type TinyPack struct {
	File, Label          string
	Size                 int64
	Present, Recommended bool
}

// TinyPacks lists each physical pack once. Size includes the shared files
// only if they still need downloading. A language setting beats the locale.
func TinyPacks(language, locale string) []TinyPack {
	if NormalizeLanguage(language) == "" {
		language = locale
		if strings.HasPrefix(strings.ToLower(locale), "zh-") && strings.HasSuffix(strings.ToLower(locale), "-hk") {
			language = "Cantonese"
		}
	}
	recommended := tinyCodes[tinyCode(language)]
	var packs []TinyPack
	seen := map[string]int{}
	for _, l := range RecognitionLanguages() {
		file := tinyCodes[tinyCode(l.ID)]
		if file == "" {
			continue
		}
		if i, ok := seen[file]; ok {
			packs[i].Label += " / " + l.Name
			continue
		}
		p := TinyPack{File: file, Label: l.Name, Recommended: file == recommended, Present: true}
		for _, f := range tinyFiles(file) {
			if !tinyPresent(f) {
				p.Present = false
				p.Size += tinyAssets[f].size
			}
		}
		if p.Present {
			p.Size = tinyAssets[file].size
		}
		seen[file] = len(packs)
		packs = append(packs, p)
	}
	return packs
}

func IsTinyPack(file string) bool {
	_, ok := tinyAssets[file]
	return ok && strings.HasSuffix(file, ".tzf.gz")
}

func DeleteTinyPack(file string) error {
	if !IsTinyPack(file) {
		return i18n.Error("模型不存在")
	}
	if err := os.Remove(tinyPath(file)); err != nil && !os.IsNotExist(err) {
		return i18n.Error("无法删除语言包")
	}
	return nil
}

var errTinyData = errors.New("invalid TinyASR resource")

func IsTinyDataError(err error) bool {
	return errors.Is(err, errTinyData)
}

func tinyVerify(r io.Reader, a tinyAsset) error {
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(r, a.size+1))
	if err != nil {
		return err
	}
	if n != a.size || fmt.Sprintf("%x", hash.Sum(nil)) != a.sha {
		return errTinyData
	}
	return nil
}

type tinyReadCounter struct {
	r io.Reader
	n *int64
}

func (c *tinyReadCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += int64(n)
	return n, err
}

// Keep the original signed-off gzip, checking it again before feeding any
// bytes to a native parser. Stream-verify while inflating to avoid holding
// both the compressed archive and decompressed payload in memory at once.
func tinyRead(file string) ([]byte, error) {
	a, ok := tinyAssets[file]
	if !ok {
		return nil, errTinyData
	}
	f, err := os.Open(tinyPath(file))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hash := sha256.New()
	var total int64
	counted := &tinyReadCounter{r: io.TeeReader(io.LimitReader(f, a.size+1), hash), n: &total}
	z, err := gzip.NewReader(counted)
	if err != nil {
		return nil, errTinyData
	}
	defer z.Close()
	var data bytes.Buffer
	data.Grow(int(a.size * 2))
	n, err := io.Copy(&data, io.LimitReader(z, 96<<20))
	if err != nil || n == 0 || n == 96<<20 {
		return nil, errTinyData
	}
	if _, err := io.Copy(io.Discard, counted); err != nil {
		return nil, err
	}
	if total != a.size || fmt.Sprintf("%x", hash.Sum(nil)) != a.sha {
		return nil, errTinyData
	}
	return data.Bytes(), nil
}

type tinyCounter struct {
	ctx     context.Context
	written int64
	next    int64
	notify  func(int64)
}

func (c *tinyCounter) Write(p []byte) (int, error) {
	if c.ctx != nil && c.ctx.Err() != nil {
		return 0, c.ctx.Err()
	}
	c.written += int64(len(p))
	if c.written >= c.next {
		c.notify(c.written)
		c.next = c.written + 256*1024
	}
	return len(p), nil
}

func tinyInstall(ctx context.Context, r io.Reader, path string, a tinyAsset, notify func(int64)) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".partial-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = tinyVerify(io.TeeReader(r, io.MultiWriter(tmp, &tinyCounter{ctx: ctx, notify: notify})), a)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return os.Rename(tmp.Name(), path)
}

type tinyDownloadPolicy struct {
	headerTimeout  time.Duration
	slowWindow     time.Duration
	minBytesPerSec int64
	stallTimeout   time.Duration
	tick           time.Duration
}

// defaultTinyDownloadPolicy fails over quickly under "auto" when huggingface.co
// hangs on headers or trickles at unusable speed, while letting a slow but
// steady last/explicit source complete as long as bytes keep arriving.
var defaultTinyDownloadPolicy = tinyDownloadPolicy{
	headerTimeout:  8 * time.Second,
	slowWindow:     10 * time.Second,
	minBytesPerSec: 50 * 1024, // 50 KB/s (~500 KB per 10s window)
	stallTimeout:   30 * time.Second,
}

func (p tinyDownloadPolicy) normalized() tinyDownloadPolicy {
	if p.headerTimeout <= 0 {
		p.headerTimeout = defaultTinyDownloadPolicy.headerTimeout
	}
	if p.slowWindow <= 0 {
		p.slowWindow = defaultTinyDownloadPolicy.slowWindow
	}
	if p.minBytesPerSec <= 0 {
		p.minBytesPerSec = defaultTinyDownloadPolicy.minBytesPerSec
	}
	if p.stallTimeout <= 0 {
		p.stallTimeout = defaultTinyDownloadPolicy.stallTimeout
	}
	if p.tick <= 0 {
		t := min(p.stallTimeout/4, p.slowWindow/4)
		if t > time.Second {
			t = time.Second
		}
		if t < 5*time.Millisecond {
			t = 5 * time.Millisecond
		}
		p.tick = t
	}
	return p
}

var (
	errTinySlow  = errors.New("TinyASR source too slow")
	errTinyStall = errors.New("TinyASR download stalled")
)

const (
	tinyAbortNone int32 = iota
	tinyAbortHeader
	tinyAbortSlow
	tinyAbortStall
)

type tinyWatchReader struct {
	r        io.Reader
	start    time.Time
	bytes    *atomic.Int64
	lastNano *atomic.Int64
}

func (w *tinyWatchReader) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if n > 0 {
		w.bytes.Add(int64(n))
		w.lastNano.Store(int64(time.Since(w.start)))
	}
	return n, err
}

func downloadTinyFile(ctx context.Context, client *http.Client, host, file string, a tinyAsset, hasFallback bool, policy tinyDownloadPolicy, report func(int64)) error {
	url := "https://" + host + "/TelegramMessenger/TinyASR/resolve/" + tinyRevision + "/models/" + file
	if WaveLoopbackOnly {
		url = "http://127.0.0.1:18443/packs/" + file
	}
	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")

	var abortReason atomic.Int32
	headerWait := policy.stallTimeout
	if hasFallback && policy.headerTimeout < headerWait {
		headerWait = policy.headerTimeout
	}
	headerTimer := time.AfterFunc(headerWait, func() {
		if abortReason.CompareAndSwap(tinyAbortNone, tinyAbortHeader) {
			cancelAttempt()
		}
	})
	resp, err := client.Do(req)
	headerTimer.Stop()

	if ctx.Err() != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return ctx.Err()
	}
	if abortReason.Load() == tinyAbortHeader {
		if resp != nil {
			resp.Body.Close()
		}
		if hasFallback {
			return errTinySlow
		}
		return errTinyStall
	}
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http %d", resp.StatusCode)
	}

	var received atomic.Int64
	var lastNano atomic.Int64
	start := time.Now()
	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		ticker := time.NewTicker(policy.tick)
		defer ticker.Stop()
		windowStart := start
		var windowBytes int64
		for {
			select {
			case <-stopWatch:
				return
			case <-attemptCtx.Done():
				return
			case t := <-ticker.C:
				elapsedTotal := t.Sub(start)
				last := time.Duration(lastNano.Load())
				if elapsedTotal-last >= policy.stallTimeout {
					if abortReason.CompareAndSwap(tinyAbortNone, tinyAbortStall) {
						cancelAttempt()
					}
					return
				}
				if hasFallback && t.Sub(windowStart) >= policy.slowWindow {
					cur := received.Load()
					delta := cur - windowBytes
					elapsed := t.Sub(windowStart).Seconds()
					if delta == 0 {
						if abortReason.CompareAndSwap(tinyAbortNone, tinyAbortStall) {
							cancelAttempt()
						}
						return
					}
					if elapsed > 0 && float64(delta) < float64(policy.minBytesPerSec)*elapsed {
						if abortReason.CompareAndSwap(tinyAbortNone, tinyAbortSlow) {
							cancelAttempt()
						}
						return
					}
					windowStart = t
					windowBytes = cur
				}
			}
		}
	}()

	err = tinyInstall(attemptCtx, &tinyWatchReader{r: resp.Body, start: start, bytes: &received, lastNano: &lastNano}, tinyPath(file), a, report)
	close(stopWatch)
	<-watchDone

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		return nil
	}
	switch abortReason.Load() {
	case tinyAbortSlow:
		return errTinySlow
	case tinyAbortStall:
		return errTinyStall
	default:
		return err
	}
}

// Serialize explicit requests for shared files. A cancelled waiter performs
// no network I/O. This client never receives a token, cookies or user keys.
var tinyDownloads = make(chan struct{}, 1)

func DownloadTinyPack(ctx context.Context, pack, hub string, progress func(float64)) error {
	return downloadTinyPackWithPolicy(ctx, pack, hub, progress, nil, defaultTinyDownloadPolicy)
}

func downloadTinyPack(ctx context.Context, pack, hub string, progress func(float64), transport http.RoundTripper) error {
	return downloadTinyPackWithPolicy(ctx, pack, hub, progress, transport, defaultTinyDownloadPolicy)
}

func downloadTinyPackWithPolicy(ctx context.Context, pack, hub string, progress func(float64), transport http.RoundTripper, policy tinyDownloadPolicy) error {
	if !IsTinyPack(pack) {
		return i18n.Error("模型不存在")
	}
	select {
	case tinyDownloads <- struct{}{}:
		defer func() { <-tinyDownloads }()
	case <-ctx.Done():
		return ctx.Err()
	}
	policy = policy.normalized()
	hosts := []string{"huggingface.co", "hf-mirror.com"}
	if hub == "mirror" {
		hosts = hosts[1:]
	} else if hub == "huggingface" {
		hosts = hosts[:1]
	}
	var todo []string
	var total, done int64
	for _, file := range tinyFiles(pack) {
		if tinyPresent(file) {
			f, err := os.Open(tinyPath(file))
			if err == nil {
				err = tinyVerify(f, tinyAssets[file])
				f.Close()
				if err == nil {
					continue
				}
			}
		}
		todo = append(todo, file)
		total += tinyAssets[file].size
	}
	// No fixed wall-clock client.Timeout: headerTimeout, slowWindow and
	// stallTimeout detect hung/unusable transfers without killing a slow
	// but steady download on the last available source.
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if WaveLoopbackOnly || req.URL.Scheme != "https" || req.URL.User != nil || len(via) > 8 {
			return errTinyData
		}
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		return nil
	}}
	var maxFraction float64
	report := func(n int64) {
		if progress == nil || total <= 0 {
			return
		}
		f := float64(done+n) / float64(total)
		if f > 1 {
			f = 1
		}
		if f > maxFraction {
			maxFraction = f
			progress(f)
		}
	}
	for _, file := range todo {
		a := tinyAssets[file]
		var err error
		skipFailedBeforeWinner := false
		backtrackHost := ""
		winnerIdx := -1
		for i, host := range hosts {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			hasFallback := i < len(hosts)-1
			err = downloadTinyFile(ctx, client, host, file, a, hasFallback, policy, report)
			if err == nil {
				winnerIdx = i
				break
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, errTinySlow) {
				skipFailedBeforeWinner = true
				if backtrackHost == "" {
					backtrackHost = host
				}
			} else if errors.Is(err, errTinyStall) {
				skipFailedBeforeWinner = true
			}
		}
		// If every fallback failed, retry a source abandoned only for being
		// slow (header > 8s or transfer < 50 KB/s with data flowing) once
		// with no speed floor — only the 30s stall timeout applies.
		if err != nil && backtrackHost != "" && ctx.Err() == nil {
			err = downloadTinyFile(ctx, client, backtrackHost, file, a, false, policy, report)
			if err == nil {
				hosts = []string{backtrackHost}
				done += a.size
				report(0)
				continue
			}
		}
		if err != nil {
			return err
		}
		if winnerIdx > 0 && skipFailedBeforeWinner {
			hosts = hosts[winnerIdx:]
		}
		done += a.size
		report(0)
	}
	return nil
}
