// Package speech runs speech-swift (github.com/soniqo/speech-swift,
// Apache-2.0) in the app's process for ActaViva: who speaks when (pyannote
// Community-1 on Core ML), speaker embeddings for voiceprints (WeSpeaker,
// ReDimNet2 and CAM++ on Core ML) and transcription (Qwen3-ASR on MLX), what
// the app ran the speech CLI and a separate ASR server for. It calls the
// library as the CLI does (Sources/AudioCLILib/DiarizeCommand.swift,
// EmbedSpeakerCommand.swift, TranscribeCommand.swift), so a diarization and
// an embedding come out as the CLI's do, and voiceprints made with it still
// match.
//
// Models download on first use, into the cache the CLI uses
// (~/Library/Caches/qwen3-speech, or $QWEN3_CACHE_DIR): what is there
// already is used as it is, without asking the network.
package speech

import (
	"context"
	"io"

	"github.com/egoist/mygo/native"
)

// Engine runs the models. Make it once and keep it: models stay loaded
// between calls (the transcription model until it has been idle a while),
// and calls that use the same model wait for each other.
//
//mygo:native
type Engine interface {
	// Diarize tells apart who speaks when in an audio file (a 16 kHz mono
	// WAV, or any file AVFoundation reads). It returns the JSON that
	// `speech diarize <path> --engine community1 --json [--num-speakers N]`
	// prints, without the lines the CLI prints before it:
	// {"segments": [{"start", "end", "duration", "speaker"}],
	// "num_speakers", "speaker_embeddings"}, in seconds rounded to the
	// millisecond, speakers numbered from 0. speakers is how many there
	// are, or 0 to let it count them.
	Diarize(ctx context.Context, path string, speakers int, progress func(p Progress) error) ([]byte, error)
	// Embed is the speaker embedding of the voice in an audio file, in the
	// space of one embedder: the vector `speech embed-speaker <path>
	// --engine <embedder> --json` prints, unrounded. It fails with
	// ErrTooShort for a clip under 2 seconds for ReDimNet2, or under 0.1
	// seconds for the others.
	Embed(ctx context.Context, path string, embedder Embedder) ([]float32, error)
	// Transcribe turns the speech of an audio file into text, with Qwen3-ASR:
	// voice activity detection cuts it where people pause, into pieces of
	// at most 10 seconds, as the library advises for long audio, and each
	// piece becomes a segment of the transcript with its time. It holds the
	// audio in memory meanwhile, 230 MB an hour.
	Transcribe(ctx context.Context, path string, opts Options, progress func(p Progress) error) (Transcript, error)
	// OpenPreview starts a local streaming recognizer with its own voice
	// activity state. Call Feed sequentially, then Close when recording ends.
	OpenPreview(ctx context.Context, opts Options) (Preview, error)
	// Models lists the models it uses and what of them is on this Mac,
	// without the network.
	Models() []Model
	// Download fetches a model of Models, by its ID or Name (a transcription
	// model with the voice activity model it needs), unless it is there
	// already.
	Download(ctx context.Context, model string) error
	// SetHub says where models download from, HubAuto until it is called.
	// A download already going on stays where it is.
	SetHub(hub Hub)
	// Load loads a model of Models as the first call using it would,
	// downloading it first, so that the call starts at once. A Core ML
	// model's first load on a Mac compiles it for the Neural Engine, which
	// takes CAM++ about a minute; macOS keeps the result for the app.
	Load(ctx context.Context, model string) error
	// OnDownload calls f as models download, those Download fetches and
	// those a call fetches on first use, until closed.
	OnDownload(f func(d Downloading)) io.Closer
	// OnLog calls f with a line for the app's log as models download, load
	// and fail, until closed.
	OnLog(f func(line string)) io.Closer
}

// Preview accepts new 16 kHz mono PCM16 samples without writing files.
type Preview interface {
	io.Closer
	Feed(ctx context.Context, pcm []byte) ([]Caption, error)
}

// Caption replaces the tentative words until Final commits the utterance.
type Caption struct {
	Text  string
	Final bool
	// Half-open sample range in the 16 kHz stream, independent of decoding latency.
	StartSample, EndSample int
}

// Hub is where models download from.
type Hub string

const (
	// HubAuto is Hugging Face, or the mirror when Hugging Face can't be
	// reached or a download from it fails.
	HubAuto Hub = "auto"
	// HubHuggingFace is huggingface.co alone (or $HF_ENDPOINT, if set).
	HubHuggingFace Hub = "huggingface"
	// HubMirror is hf-mirror.com alone, a mirror for mainland China.
	HubMirror Hub = "mirror"
)

// Embedder is a speaker embedding model, named as the speech CLI's
// --engine and voiceprint files (<id>.<embedder>.npy) name it.
type Embedder string

const (
	// WeSpeaker is WeSpeaker ResNet34-LM: 256 numbers, L2-normalized.
	WeSpeaker Embedder = "coreml"
	// ReDimNet2 is ReDimNet2-B6: 192 numbers, from clips of 2 seconds or
	// more.
	ReDimNet2 Embedder = "redimnet2"
	// CAMPlusPlus is CAM++: 192 numbers.
	CAMPlusPlus Embedder = "camplusplus"
)

// Options say how to transcribe.
type Options struct {
	// Language is the language spoken, in English as Qwen3-ASR names it
	// ("Chinese", "English", "Cantonese", "Japanese" …) or as a code ("zh",
	// "en", "yue", "ja" …); "" or "auto" has the model tell.
	Language string
	// Model is a Qwen3-ASR model: an alias ("0.6B", "0.6B-8bit", "1.7B",
	// "1.7B-4bit", as the CLI's --model) or a Hugging Face repository of
	// one. "" is DefaultModel.
	Model string
	// Context is text that helps it hear names and terms right, such as a
	// list of words.
	Context string
}

// DefaultModel is the transcription model used when Options name none:
// the smallest, Qwen3-ASR 0.6B in 4 bits (713 MB), which transcribes Chinese
// well. "0.6B-8bit" (1.0 GB) misheard a third fewer characters of the test's
// meeting.
const DefaultModel = "0.6B"

// Transcript is what Transcribe heard.
type Transcript struct {
	// Segments are in order, each a stretch of speech.
	Segments []Segment
	// Language is the language asked for, "" when the model told.
	Language string
	// Model is the repository of the model that transcribed it.
	Model string
	// Seconds is how long the audio is.
	Seconds float64
}

// Segment is a stretch of speech and what was said in it.
type Segment struct {
	// Start and End are in seconds from the start of the audio.
	Start float64
	End   float64
	Text  string
}

// Stage is what a call does.
type Stage string

const (
	// Fetching is a model downloading, on first use.
	Fetching Stage = "download"
	// Loading is a model loading.
	Loading Stage = "load"
	// Running is the audio being processed.
	Running Stage = "run"
)

// Progress is how far a call has got. A progress function may be nil; one
// returning an error stops the call, which fails with the error's message.
type Progress struct {
	Stage Stage
	// Model is the model downloading or loading, "" while running.
	Model string
	// Fraction of the stage done, 0 to 1.
	Fraction float64
	// Seconds of the audio transcribed, while Transcribe runs.
	Seconds float64
}

// Use is what a model is for.
type Use string

const (
	// Diarization tells voices apart (Diarize).
	Diarization Use = "diarize"
	// Embedding is an embedder of Embed.
	Embedding Use = "embed"
	// Activity finds speech for Transcribe to cut the audio at pauses.
	Activity Use = "vad"
	// Recognition is a transcription model.
	Recognition Use = "asr"
)

// Model is one of the models the engine uses.
type Model struct {
	// ID is its Hugging Face repository.
	ID string
	// Name is the Embedder or the transcription alias it is, or "".
	Name string
	Use  Use
	// Present is a model complete on this Mac, loading without the network.
	Present bool
	// Bytes is what it takes on disk now.
	Bytes int64
	// Size is about what it takes once downloaded.
	Size int64
	// Dir is where it is kept.
	Dir string
}

// Downloading is how a model's download goes.
type Downloading struct {
	Model string
	// Fraction downloaded, 0 to 1.
	Fraction float64
	// Done is a download finished, Error one that failed: its message.
	Done  bool
	Error string
}

var (
	// ErrUnreadable is an audio file that can't be read.
	ErrUnreadable = native.NewError("unreadable")
	// ErrTooShort is audio too short for what was asked.
	ErrTooShort = native.NewError("too_short")
	// ErrUnknownModel is a model, or an embedder, it doesn't know.
	ErrUnknownModel = native.NewError("unknown_model")
	// ErrDownload is a model that isn't on this Mac and couldn't be
	// downloaded.
	ErrDownload = native.NewError("download")
	// ErrModel is a model that is on this Mac but couldn't be loaded.
	ErrModel = native.NewError("model")
)
