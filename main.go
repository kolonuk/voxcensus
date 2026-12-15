// voxcensus finds the voices in a recording and builds a library of voice samples.
// See README.md.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return n
	}
	return fallback
}

func main() {
	// "voxcensus -diagnose FILE" prints how a recording splits into voices and clips.
	if len(os.Args) == 3 && os.Args[1] == "-diagnose" {
		gapJoin = float64(envInt("GAP_JOIN_MS", 1500)) / 1000
		diagnose(os.Args[2])
		return
	}
	gapJoin = float64(envInt("GAP_JOIN_MS", 1500)) / 1000
	cfg := Config{
		DataDir:    env("DATA_DIR", "/data"),
		VoicesDir:  env("VOICES_DIR", "/voices"),
		ModelsDir:  env("MODELS_DIR", "/models"),
		HostRoot:   env("HOST_ROOT", "/host"),
		MaxMinutes: envInt("MAX_MINUTES", 180),
		Threshold:  float32(envInt("DIARIZE_THRESHOLD_PERCENT", 60)) / 100,
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "jobs"), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(cfg.VoicesDir, 0o755); err != nil {
		log.Fatal(err)
	}
	cfg.YtDlp = prepareYtDlp(cfg.DataDir)

	db, err := openDB(filepath.Join(cfg.DataDir, "voicelab.db"))
	if err != nil {
		log.Fatal(err)
	}
	lab := &Lab{cfg: cfg, db: db, speech: newSpeech(cfg.ModelsDir, cfg.DataDir, env("PROVIDER", "cpu")), cancelled: map[string]bool{}}
	lab.speech.Start()
	go lab.work()

	addr := ":" + env("PORT", "8091")
	log.Printf("voxcensus on %s, library at %s", addr, cfg.VoicesDir)
	srv := newServer(lab, os.Getenv("UI_USER"), os.Getenv("UI_PASSWORD"))
	log.Fatal(http.ListenAndServe(addr, srv.routes()))
}

// prepareYtDlp keeps an up-to-date copy of yt-dlp in the data volume. A failed
// update is not fatal.
func prepareYtDlp(dataDir string) string {
	bin := filepath.Join(dataDir, "bin", "yt-dlp")
	if _, err := os.Stat(bin); err != nil {
		_ = os.MkdirAll(filepath.Dir(bin), 0o755)
		if data, err := os.ReadFile("/usr/local/bin/yt-dlp"); err == nil {
			_ = os.WriteFile(bin, data, 0o755)
		} else {
			return "/usr/local/bin/yt-dlp"
		}
	}
	go func() {
		out, err := exec.Command(bin, "-U").CombinedOutput()
		if err != nil {
			log.Printf("could not update yt-dlp: %v: %s", err, out)
		}
	}()
	return bin
}

// diagnose prints the voices and clips found in a recording.
func diagnose(path string) {
	wav, err := decode(path, 16000)
	if err != nil {
		log.Fatal(err)
	}
	sp := newSpeech(env("MODELS_DIR", "/models"), env("DATA_DIR", "/data"), env("PROVIDER", "cpu"))
	sp.Start()
	for !sp.Ready() {
		st := sp.Status()
		fmt.Printf("\rwaiting for the speech models: %s %d%%   ", st.Message, st.Percent)
		time.Sleep(time.Second)
	}
	fmt.Println()
	th := float32(envInt("DIARIZE_THRESHOLD_PERCENT", 60)) / 100
	segs, err := sp.Diarize(wav, th)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%.0f s of audio, %d segments, threshold %.2f\n", float64(len(wav))/16000, len(segs), th)
	by := map[int][]Segment{}
	for _, s := range segs {
		by[s.Speaker] = append(by[s.Speaker], s)
	}
	for id, list := range by {
		var tot, longest float64
		short := 0
		for _, s := range list {
			l := s.End - s.Start
			tot += l
			if l > longest {
				longest = l
			}
			if l < 3 {
				short++
			}
		}
		clips := clipsFor(segs, id)
		fmt.Printf("speaker %d: %d segments, %.0f s total, longest %.1f s, %d under 3 s -> %d clips, %.0f s kept\n",
			id, len(list), tot, longest, short, len(clips), total(clips))
	}
}
