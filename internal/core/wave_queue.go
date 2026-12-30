package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"actaviva/internal/i18n"
)

// WaveQueue is set for a mobile host that stores canonical mono PCM16 as the
// playback file. Never replace the source or run the desktop folder watcher.
var WaveQueue, WaveLoopbackOnly bool
var waveOffline atomic.Bool

func WaveNetwork(online bool) {
	waveOffline.Store(!online)
	if online {
		Queue.Kick()
	}
}

// WaveTiny is selected independently of installation. An absent language
// pack never enables a network fallback or uploads a saved recording.
func WaveTiny(a ASRSettings) bool {
	return WaveQueue && TinySelected(a)
}
func TinyReady(lang string) bool {
	if !tinyPreviewAvailable() {
		return false
	}
	if NormalizeLanguage(lang) == "" {
		return tinyPresent(tinyLID)
	}
	return tinyPresent(tinyCodes[tinyCode(lang)])
}

func queueWave(f F) {
	if !WaveQueue {
		return
	}
	stages := map[string]string{"prepare": "done"}
	settings := LoadSettings()
	a := settings.ASR
	if WaveTiny(a) && TinyReady(settings.Language) {
		pinWave(stages, settings)
	} else if a.Provider == "builtin" || a.BaseURL == "" {
		// A later change of service must not automatically upload old audio.
		for _, stage := range Stages[1 : len(Stages)-1] {
			stages[stage] = "skipped"
		}
	} else {
		pinWave(stages, settings)
	}
	f["stages"], f["status"] = stages, "queued"
}

// Pin recipient scopes in the same SQLite update as the queued stages. A
// settings change during a network outage must not reroute waiting audio.
func pinWave(stages map[string]string, s Settings) {
	stages["waveAudio"] = s.ASR.Notice().Accepted(s.ASR.Consent)
	stages["waveNotes"] = s.waveNotesScope()
	delete(stages, "waveLocal")
	if WaveTiny(s.ASR) {
		stages["waveLocal"] = TinyModel
	}
}
func (s Settings) waveNotesScope() string {
	if len(s.LLMs) == 0 {
		return ""
	}
	first := max(0, s.service(s.LLMUses[UseNotes]))
	scopes := []string{s.LLMs[first].Consent}
	if s.LLMBackup {
		for i, v := range s.LLMs {
			if i != first {
				scopes = append(scopes, v.Consent)
			}
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(scopes, "\n")))
	return hex.EncodeToString(sum[:])
}

// Android's XML cleartext restriction doesn't cover Go sockets. Check the
// address at selection time and constrain the actual connection as well.
func AllowedWaveURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && (IsLocalURL(raw) || ReachOf(ProviderOf("custom"), raw, "").Where == "device")
}
func localDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	for _, addr := range ips {
		ip := addr.IP
		if !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || sharedNet.Contains(ip)) {
			continue
		}
		var c net.Conn
		c, err = dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
		if err == nil {
			return c, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return nil, i18n.Error("公网地址须使用 HTTPS")
}

var nearbyHTTP = &http.Transport{DialContext: localDial, IdleConnTimeout: 30 * time.Second}

type modelTransport struct{}

func (modelTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !WaveQueue {
		return http.DefaultTransport.RoundTrip(r)
	}
	if WaveLoopbackOnly && !IsLocalURL(r.URL.String()) {
		return nil, i18n.Error("地址无效")
	}
	if !AllowedWaveURL(r.URL.String()) {
		return nil, i18n.Error("公网地址须使用 HTTPS")
	}
	if r.Method == http.MethodPost {
		if run := waveRunOf(r.Context()); run != nil {
			// Persist intent before any bytes leave. A process can die after the
			// provider charged for work but before the response reached us.
			if err := commitPart(markerPath(run.id, run.stage), run.part); err != nil {
				return nil, err
			}
		}
	}
	if r.URL.Scheme == "http" {
		return nearbyHTTP.RoundTrip(r)
	}
	return http.DefaultTransport.RoundTrip(r)
}

type postMarker struct{}

func markerPath(id, stage string) string { return filepath.Join(RecDir(id), "pending-"+stage) }
func recoverWavePosts() error {
	for _, r := range AllRecs("WHERE status IN ('processing','queued')") {
		if r.Stage != "transcribe" && r.Stage != "notes" {
			continue
		}
		if NextStage(r) == r.Stage && isFile(markerPath(r.ID, r.Stage)) {
			if partCommitted(r.ID, r.Stage) {
				_ = os.Remove(markerPath(r.ID, r.Stage))
				continue
			}
			if err := UpdateRec(r.ID, F{"status": "failed", "error": tr("上次发送未确认，请核对后重试。")}); err != nil {
				return err
			}
		}
	}
	return nil
}
func waveSource(r *Recording) (string, error) {
	path := filepath.Join(RecDir(r.ID), "audio.wav")
	if r.AudioFile != "audio.wav" || !usableWAV(path) {
		return "", i18n.Error("无法读取此音频")
	}
	return path, nil
}

// Text consent for a mobile session excludes the desktop live-text grant.
func approvedWaveText(v LLMService) bool {
	n := v.Notice()
	base := strings.TrimSpace(v.BaseURL)
	if base == "" {
		base = v.Service().BaseURL
	}
	return n.Scope != "" && v.Consent == "harmony-text:"+n.Scope && AllowedWaveURL(base) && (strings.HasPrefix(base, "https://") || v.Provider == "custom")
}
