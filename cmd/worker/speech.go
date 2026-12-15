package main

import (
	"fmt"
	"os"
	"runtime"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-linux"
)

// The speech models, run with sherpa-onnx: speaker diarization, speaker embedding and Whisper.

type Speech struct {
	segModel, embModel                    string
	whisperEnc, whisperDec, whisperTokens string
	provider                              string // "cpu" or "cuda"

	mu       sync.Mutex
	embedder *sherpa.SpeakerEmbeddingExtractor
	asr      *sherpa.OfflineRecognizer
}

func newSpeech(models, provider string) *Speech {
	if provider == "" {
		provider = "cpu"
	}
	return &Speech{
		provider:      provider,
		segModel:      models + "/segmentation/model.onnx",
		embModel:      models + "/embedding/model.onnx",
		whisperEnc:    models + "/whisper/encoder.onnx",
		whisperDec:    models + "/whisper/decoder.onnx",
		whisperTokens: models + "/whisper/tokens.txt",
	}
}

func threads() int {
	n := runtime.NumCPU() / 2
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	return n
}

func (s *Speech) check() error {
	for _, p := range []string{s.segModel, s.embModel, s.whisperEnc, s.whisperDec, s.whisperTokens} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("model file missing: %s", p)
		}
	}
	return nil
}

// Diarize reports who spoke when in 16 kHz mono audio. A higher threshold merges more voices.
func (s *Speech) Diarize(samples []float32, threshold float32) ([]Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := sherpa.OfflineSpeakerDiarizationConfig{}
	cfg.Segmentation.Pyannote.Model = s.segModel
	cfg.Segmentation.NumThreads = threads()
	cfg.Segmentation.Provider = s.provider
	cfg.Embedding.Model = s.embModel
	cfg.Embedding.NumThreads = threads()
	cfg.Embedding.Provider = s.provider
	cfg.Clustering.NumClusters = -1
	cfg.Clustering.Threshold = threshold
	cfg.MinDurationOn = 0.3
	cfg.MinDurationOff = 0.4
	sd := sherpa.NewOfflineSpeakerDiarization(&cfg)
	if sd == nil {
		return nil, fmt.Errorf("could not start the speaker model (check %s)", s.segModel)
	}
	defer sherpa.DeleteOfflineSpeakerDiarization(sd)
	if len(samples) == 0 {
		return nil, fmt.Errorf("no audio")
	}
	var out []Segment
	for _, g := range sd.Process(samples) {
		out = append(out, Segment{Start: float64(g.Start), End: float64(g.End), Speaker: g.Speaker})
	}
	return out, nil
}

// Embed returns a voice vector for a clip.
func (s *Speech) Embed(samples []float32) ([]float32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.embedder == nil {
		cfg := sherpa.SpeakerEmbeddingExtractorConfig{Model: s.embModel, NumThreads: threads(), Provider: s.provider}
		s.embedder = sherpa.NewSpeakerEmbeddingExtractor(&cfg)
		if s.embedder == nil {
			return nil, fmt.Errorf("could not start the voice-comparison model")
		}
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty clip")
	}
	st := s.embedder.CreateStream()
	defer sherpa.DeleteOnlineStream(st)
	st.AcceptWaveform(16000, samples)
	st.InputFinished()
	if !s.embedder.IsReady(st) {
		return nil, fmt.Errorf("clip too short to describe")
	}
	return s.embedder.Compute(st), nil
}

// Transcribe returns the English words in a clip.
func (s *Speech) Transcribe(samples []float32) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.asr == nil {
		cfg := sherpa.OfflineRecognizerConfig{}
		cfg.FeatConfig.SampleRate = 16000
		cfg.FeatConfig.FeatureDim = 80
		cfg.ModelConfig.Whisper.Encoder = s.whisperEnc
		cfg.ModelConfig.Whisper.Decoder = s.whisperDec
		cfg.ModelConfig.Whisper.Language = "en"
		cfg.ModelConfig.Whisper.Task = "transcribe"
		cfg.ModelConfig.Whisper.TailPaddings = -1
		cfg.ModelConfig.Tokens = s.whisperTokens
		cfg.ModelConfig.NumThreads = threads()
		cfg.ModelConfig.Provider = s.provider
		s.asr = sherpa.NewOfflineRecognizer(&cfg)
		if s.asr == nil {
			return "", fmt.Errorf("could not start the speech-to-text model")
		}
	}
	st := sherpa.NewOfflineStream(s.asr)
	defer sherpa.DeleteOfflineStream(st)
	st.AcceptWaveform(16000, samples)
	s.asr.Decode(st)
	return trim(st.GetResult().Text), nil
}

func trim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\n') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\n') {
		s = s[:len(s)-1]
	}
	return s
}
