package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

// decode reads any audio or video file as mono float32 samples at the given rate,
// using ffmpeg.
func decode(path string, rate int) ([]float32, error) {
	cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-i", path,
		"-vn", "-ac", "1", "-ar", fmt.Sprint(rate), "-f", "f32le", "-")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg could not read %s: %v: %s", filepath.Base(path), err, errb.String())
	}
	raw := out.Bytes()
	samples := make([]float32, len(raw)/4)
	for i := range samples {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return samples, nil
}

// slice returns the part of samples between two times, clamped to what exists.
func slice(samples []float32, rate int, start, end float64) []float32 {
	a, b := int(start*float64(rate)), int(end*float64(rate))
	if a < 0 {
		a = 0
	}
	if b > len(samples) {
		b = len(samples)
	}
	if a >= b {
		return nil
	}
	return samples[a:b]
}

// wavBytes encodes mono 16-bit PCM.
func wavBytes(samples []float32, rate int) []byte {
	data := make([]byte, len(samples)*2)
	for i, s := range samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		binary.LittleEndian.PutUint16(data[i*2:], uint16(int16(math.Round(float64(s)*32767))))
	}
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+len(data)))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(data)))
	buf.Write(data)
	return buf.Bytes()
}

func writeWav(path string, samples []float32, rate int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, wavBytes(samples, rate), 0o644)
}

// tidy evens out the level and adds a short silence at the end.
func tidy(samples []float32, rate int, tail float64) []float32 {
	var peak float32
	for _, s := range samples {
		if a := float32(math.Abs(float64(s))); a > peak {
			peak = a
		}
	}
	out := make([]float32, 0, len(samples)+int(tail*float64(rate)))
	scale := float32(1)
	if peak > 0.01 {
		scale = 0.9 / peak
	}
	for _, s := range samples {
		out = append(out, s*scale)
	}
	return append(out, make([]float32, int(tail*float64(rate)))...)
}
