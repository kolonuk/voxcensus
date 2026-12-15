package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Speech downloads the native libraries, runs the worker process that holds the
// speech models, restarts it if it dies, and talks to it.
type Speech struct {
	setup     *Setup
	models    string
	dataDir   string
	workerBin string
	addr      string
	want      string // "cpu" or "cuda", as asked for

	ready    atomic.Bool
	provider atomic.Value // string: what the running worker uses
	client   *http.Client
}

func newSpeech(models, dataDir, want string) *Speech {
	if want != "cuda" {
		want = "cpu"
	}
	s := &Speech{setup: &Setup{state: "starting", message: "Starting"}, models: models, dataDir: dataDir,
		workerBin: env("WORKER_BIN", "/usr/local/bin/voxcensus-worker"), addr: env("WORKER_ADDR", "127.0.0.1:8099"), want: want,
		client: &http.Client{}} // no timeout: long recordings take minutes
	s.provider.Store("")
	return s
}

func (s *Speech) Ready() bool { return s.ready.Load() }

// Provider is "cpu" or "cuda" once the worker is running, else "".
func (s *Speech) Provider() string { v, _ := s.provider.Load().(string); return v }

func (s *Speech) Status() SetupStatus { return s.setup.status() }

// Start downloads what is needed and runs the worker in the background.
func (s *Speech) Start() { go s.run() }

func (s *Speech) run() {
	provider := s.want
	for {
		s.ready.Store(false)
		done, err := s.bring(provider)
		if err != nil {
			log.Printf("speech models on %s: %v", provider, err)
			if provider == "cuda" {
				provider = "cpu"
				s.setup.set("starting", "The GPU could not be used, so the CPU will be (reason: "+err.Error()+")")
				continue
			}
			s.setup.fail(err)
			time.Sleep(30 * time.Second)
			continue
		}
		s.provider.Store(provider)
		s.setup.mu.Lock()
		s.setup.state, s.setup.message, s.setup.err, s.setup.provider = "ready", "", "", provider
		s.setup.mu.Unlock()
		s.ready.Store(true)
		log.Printf("speech models ready on %s", provider)
		err = <-done
		s.ready.Store(false)
		log.Printf("the speech worker stopped (%v); restarting it", err)
		s.setup.set("starting-models", "Restarting the speech models")
		time.Sleep(3 * time.Second)
	}
}

// bring gets the libraries for provider, starts the worker and waits for it to answer.
// The returned channel receives the worker's exit.
func (s *Speech) bring(provider string) (chan error, error) {
	libs := filepath.Join(s.dataDir, "libs", provider)
	if err := fetchLibs(provider, libs, s.setup); err != nil {
		return nil, err
	}
	s.setup.set("starting-models", "Starting the speech models")
	cmd := exec.Command(s.workerBin)
	cmd.Env = append(os.Environ(), "PROVIDER="+provider, "MODELS_DIR="+s.models, "WORKER_ADDR="+s.addr,
		"LD_LIBRARY_PATH="+libs+":"+filepath.Join(libs, "nvidia"))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			return nil, fmt.Errorf("the speech worker stopped while starting (%v)", err)
		default:
		}
		if resp, err := s.client.Get("http://" + s.addr + "/health"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return done, nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return nil, errors.New("the speech worker did not start in time")
}

// ---- talking to the worker ----------------------------------------------------

func floatsToBytes(samples []float32) []byte {
	b := make([]byte, len(samples)*4)
	for i, f := range samples {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func (s *Speech) post(path string, samples []float32, out any) error {
	if !s.Ready() {
		return errors.New("the speech models are not ready yet")
	}
	resp, err := s.client.Post("http://"+s.addr+path, "application/octet-stream", bytes.NewReader(floatsToBytes(samples)))
	if err != nil {
		return fmt.Errorf("the speech worker did not answer: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		return errors.New(strings.TrimSpace(string(msg)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Diarize reports who spoke when in 16 kHz mono audio. A higher threshold merges
// more voices.
func (s *Speech) Diarize(samples []float32, threshold float32) ([]Segment, error) {
	var out []Segment
	err := s.post(fmt.Sprintf("/diarize?threshold=%g", threshold), samples, &out)
	return out, err
}

// Embed returns a voice vector for a clip.
func (s *Speech) Embed(samples []float32) ([]float32, error) {
	var out struct {
		Embedding []float32 `json:"embedding"`
	}
	err := s.post("/embed", samples, &out)
	return out.Embedding, err
}

// Transcribe returns the English words in a clip.
func (s *Speech) Transcribe(samples []float32) (string, error) {
	var out struct {
		Text string `json:"text"`
	}
	err := s.post("/transcribe", samples, &out)
	return out.Text, err
}
