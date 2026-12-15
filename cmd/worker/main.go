// voxcensus-worker runs the speech models behind a small HTTP interface on the
// loopback address. It is a separate program so the web page can start before the
// native libraries are downloaded, and survive a crash in them.
package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
)

// Segment is a stretch of one voice talking.
type Segment struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speaker int     `json:"speaker"`
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// samples reads a request body of little-endian float32 audio samples.
func samples(r *http.Request) ([]float32, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	out := make([]float32, len(raw)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return out, nil
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	provider := env("PROVIDER", "cpu")
	sp := newSpeech(env("MODELS_DIR", "/models"), provider)
	if err := sp.check(); err != nil {
		log.Fatal(err)
	}
	// Load the models before reporting ready. A missing GPU library may end the
	// process, and the web program then falls back to the CPU.
	if _, err := sp.Embed(make([]float32, 16000*2)); err != nil && sp.embedder == nil {
		log.Fatalf("the speech models could not start on %s: %v", provider, err)
	}

	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]string{"provider": provider}, nil)
	})
	m.HandleFunc("POST /diarize", func(w http.ResponseWriter, r *http.Request) {
		x, err := samples(r)
		if err != nil {
			reply(w, nil, err)
			return
		}
		th, _ := strconv.ParseFloat(r.URL.Query().Get("threshold"), 32)
		segs, err := sp.Diarize(x, float32(th))
		out := make([]Segment, len(segs))
		for i, s := range segs {
			out[i] = Segment{Start: s.Start, End: s.End, Speaker: s.Speaker}
		}
		reply(w, out, err)
	})
	m.HandleFunc("POST /embed", func(w http.ResponseWriter, r *http.Request) {
		x, err := samples(r)
		if err != nil {
			reply(w, nil, err)
			return
		}
		emb, err := sp.Embed(x)
		reply(w, map[string]any{"embedding": emb}, err)
	})
	m.HandleFunc("POST /transcribe", func(w http.ResponseWriter, r *http.Request) {
		x, err := samples(r)
		if err != nil {
			reply(w, nil, err)
			return
		}
		text, err := sp.Transcribe(x)
		reply(w, map[string]string{"text": text}, err)
	})
	addr := env("WORKER_ADDR", "127.0.0.1:8099")
	log.Printf("speech worker on %s (%s)", addr, provider)
	log.Fatal(http.ListenAndServe(addr, m))
}
