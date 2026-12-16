package main

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The native libraries (ONNX Runtime, sherpa-onnx and, for a GPU, CUDA and cuDNN) are
// downloaded on first start into the data volume.

const sherpaVersion = "v1.12.26"

var (
	cpuBundle  = "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + sherpaVersion + "/sherpa-onnx-" + sherpaVersion + "-linux-x64-shared.tar.bz2"
	cudaBundle = "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + sherpaVersion + "/sherpa-onnx-" + sherpaVersion + "-cuda-12.x-cudnn-9.x-linux-x64-gpu.tar.bz2"
	pypiURL    = "https://pypi.org/pypi/%s/json"
	nvidiaPkgs = []string{"nvidia-cuda-runtime-cu12", "nvidia-cublas-cu12", "nvidia-cudnn-cu12", "nvidia-cufft-cu12", "nvidia-curand-cu12"}
	// Fallback sizes for the progress bar.
	guessedSize = map[string]int64{"cpu": 29 << 20, "cuda": 234 << 20}
)

// Setup tracks the first-start download.
type Setup struct {
	mu       sync.Mutex
	state    string // starting, downloading, starting-models, ready, failed
	message  string
	done     int64
	total    int64
	provider string
	err      string
}

// SetupStatus is the JSON the page polls.
type SetupStatus struct {
	Ready    bool   `json:"ready"`
	State    string `json:"state"`
	Message  string `json:"message"`
	Percent  int    `json:"percent"` // -1 when the size is not known
	DoneMB   int    `json:"done_mb"`
	TotalMB  int    `json:"total_mb"`
	Provider string `json:"provider"`
	Error    string `json:"error,omitempty"`
}

func (s *Setup) set(state, message string) {
	s.mu.Lock()
	s.state, s.message = state, message
	if state != "downloading" {
		s.done, s.total = 0, 0
	}
	s.mu.Unlock()
}

func (s *Setup) fail(err error) {
	s.mu.Lock()
	s.state, s.err = "failed", err.Error()
	s.mu.Unlock()
}

func (s *Setup) status() SetupStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := SetupStatus{Ready: s.state == "ready", State: s.state, Message: s.message, Percent: -1,
		DoneMB: int(s.done >> 20), TotalMB: int(s.total >> 20), Provider: s.provider, Error: s.err}
	if s.total > 0 {
		st.Percent = int(100 * s.done / s.total)
		if st.Percent > 100 {
			st.Percent = 100
		}
	}
	return st
}

// countingReader counts bytes read, for the progress bar.
type countingReader struct {
	r io.Reader
	s *Setup
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.s.mu.Lock()
		c.s.done += int64(n)
		c.s.mu.Unlock()
	}
	return n, err
}

func marker(dir string) string { return filepath.Join(dir, ".fetched-"+sherpaVersion) }

// item is one file to download.
type item struct {
	name string
	url  string
	size int64
	zip  bool // a Python wheel (a zip file) rather than a .tar.bz2
}

// fetchLibs makes sure dir holds the libraries for kind ("cpu" or "cuda") and reports progress to st.
func fetchLibs(kind, dir string, st *Setup) error {
	if _, err := os.Stat(marker(dir)); err == nil {
		return nil
	}
	items, err := plan(kind, st)
	if err != nil {
		return err
	}
	var total int64
	for _, it := range items {
		total += it.size
	}
	st.mu.Lock()
	st.state, st.done, st.total = "downloading", 0, total
	st.mu.Unlock()
	tmp := dir + ".partial"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for i, it := range items {
		st.mu.Lock()
		st.message = fmt.Sprintf("Downloading %s (%d of %d)", it.name, i+1, len(items))
		st.mu.Unlock()
		if err := download(it, tmp, st); err != nil {
			return fmt.Errorf("%s: %w", it.name, err)
		}
	}
	if err := os.WriteFile(marker(tmp), []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		return err
	}
	_ = os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

// plan lists what to download, with sizes.
func plan(kind string, st *Setup) ([]item, error) {
	st.set("downloading", "Looking up what to download")
	main := item{name: "the " + kind + " speech libraries", url: cpuBundle}
	if kind == "cuda" {
		main.url = cudaBundle
	}
	main.size = headSize(main.url, guessedSize[kind])
	items := []item{main}
	if kind == "cuda" {
		for _, pkg := range nvidiaPkgs {
			url, size, err := wheelInfo(fmt.Sprintf(pypiURL, pkg))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", pkg, err)
			}
			items = append(items, item{name: pkg, url: url, size: size, zip: true})
		}
	}
	return items, nil
}

func headSize(url string, fallback int64) int64 {
	resp, err := http.Head(url)
	if err != nil {
		return fallback
	}
	resp.Body.Close()
	if resp.StatusCode == 200 && resp.ContentLength > 0 {
		return resp.ContentLength
	}
	return fallback
}

func wheelInfo(api string) (string, int64, error) {
	resp, err := http.Get(api)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", 0, fmt.Errorf("HTTP %d from PyPI", resp.StatusCode)
	}
	return pickWheel(resp.Body)
}

// pickWheel chooses the Linux x86-64 wheel of a package from PyPI's JSON.
func pickWheel(r io.Reader) (string, int64, error) {
	var doc struct {
		URLs []struct {
			URL         string `json:"url"`
			Filename    string `json:"filename"`
			PackageType string `json:"packagetype"`
			Size        int64  `json:"size"`
		} `json:"urls"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return "", 0, err
	}
	for _, u := range doc.URLs {
		if u.PackageType == "bdist_wheel" && strings.Contains(u.Filename, "manylinux") && strings.Contains(u.Filename, "x86_64") {
			return u.URL, u.Size, nil
		}
	}
	return "", 0, fmt.Errorf("no Linux x86-64 wheel found")
}

func download(it item, dir string, st *Setup) error {
	resp, err := http.Get(it.url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body := countingReader{resp.Body, st}
	if !it.zip {
		return extractTarBz2(body, dir, ".so")
	}
	f, err := os.CreateTemp("", "wheel-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := io.Copy(f, body); err != nil {
		f.Close()
		return err
	}
	f.Close()
	return extractZipLibs(f.Name(), filepath.Join(dir, "nvidia"))
}

// extractTarBz2 unpacks the files whose names contain want, flattened into dir.
func extractTarBz2(r io.Reader, dir, want string) error {
	tr := tar.NewReader(bzip2.NewReader(r))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !strings.Contains(path.Base(h.Name), want) {
			continue
		}
		dest, ok := libDest(dir, h.Name)
		if !ok {
			continue
		}
		if err := writeLib(dest, tr); err != nil {
			return err
		}
	}
}

// extractZipLibs unpacks the shared libraries from a wheel, flattened into dir.
func extractZipLibs(file, dir string) error {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer zr.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range zr.File {
		dest, ok := libDest(dir, f.Name)
		if f.FileInfo().IsDir() || !ok || !strings.Contains(filepath.Base(dest), ".so") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeLib(dest, rc)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// libDest is where an archive entry is written: directly inside dir, whatever folders
// the entry's name contains.
func libDest(dir, entry string) (string, bool) {
	name := filepath.Base(filepath.FromSlash(entry))
	dest := filepath.Join(dir, name)
	if name == "." || name == ".." || name == string(os.PathSeparator) || !strings.HasPrefix(dest, filepath.Clean(dir)+string(os.PathSeparator)) {
		return "", false
	}
	return dest, true
}

func writeLib(dest string, r io.Reader) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
