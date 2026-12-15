package main

import (
	"math"
	"sort"
)

// Clip selection. No models needed.

// gapJoin is the longest pause that stays inside one clip. Set with GAP_JOIN_MS.
var gapJoin = 1.5

const (
	clipMin        = 3.0  // seconds
	clipMax        = 12.0 // seconds
	minVoiceTotal  = 8.0  // seconds of clear speech needed to offer a voice
	keepPercentile = 25   // drop the clips least like their own voice
	matchSim       = 0.45 // cosine similarity at which two voices are "the same"
)

// Segment is a stretch of one voice talking, as the diarizer reports it.
type Segment struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speaker int     `json:"speaker"`
}

type Span struct{ Start, End float64 }

func (s Span) Len() float64 { return s.End - s.Start }

// clipsFor cuts a voice's segments into clips: joins short pauses, removes overlap with other voices, and splits to between clipMin and clipMax.
func clipsFor(segs []Segment, speaker int) []Span {
	var mine, others []Span
	for _, s := range segs {
		if s.End <= s.Start {
			continue
		}
		if s.Speaker == speaker {
			mine = append(mine, Span{s.Start, s.End})
		} else {
			others = append(others, Span{s.Start, s.End})
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].Start < mine[j].Start })
	var runs []Span
	for _, m := range mine {
		if n := len(runs); n > 0 && m.Start-runs[n-1].End <= gapJoin {
			if m.End > runs[n-1].End {
				runs[n-1].End = m.End
			}
		} else {
			runs = append(runs, m)
		}
	}
	// Cut out parts where another voice talks.
	var clean []Span
	for _, r := range runs {
		pieces := []Span{r}
		for _, o := range others {
			var next []Span
			for _, p := range pieces {
				if o.End <= p.Start || o.Start >= p.End {
					next = append(next, p)
					continue
				}
				if o.Start > p.Start {
					next = append(next, Span{p.Start, o.Start})
				}
				if o.End < p.End {
					next = append(next, Span{o.End, p.End})
				}
			}
			pieces = next
		}
		clean = append(clean, pieces...)
	}
	var out []Span
	for _, c := range clean {
		n := int(math.Ceil(c.Len() / clipMax))
		if n < 1 {
			n = 1
		}
		step := c.Len() / float64(n)
		for i := 0; i < n; i++ {
			sp := Span{round2(c.Start + float64(i)*step), round2(c.Start + float64(i+1)*step)}
			if sp.Len() >= clipMin {
				out = append(out, sp)
			}
		}
	}
	return out
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

func total(spans []Span) float64 {
	var t float64
	for _, s := range spans {
		t += s.Len()
	}
	return t
}

// speakers lists the voices worth offering, most speech first, with the clips of each.
func speakers(segs []Segment) map[int][]Span {
	seen := map[int]bool{}
	for _, s := range segs {
		seen[s.Speaker] = true
	}
	out := map[int][]Span{}
	for sp := range seen {
		if clips := clipsFor(segs, sp); total(clips) >= minVoiceTotal {
			out[sp] = clips
		}
	}
	return out
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		if i >= len(b) {
			break
		}
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func mean(vs [][]float32) []float32 {
	if len(vs) == 0 {
		return nil
	}
	out := make([]float32, len(vs[0]))
	for _, v := range vs {
		for i := range out {
			out[i] += v[i]
		}
	}
	for i := range out {
		out[i] /= float32(len(vs))
	}
	return out
}

// weed returns the indexes of clips close to the voice's average, dropping music, overlap and noise.
func weed(embs [][]float32) (keep []int, centroid []float32) {
	if len(embs) == 0 {
		return nil, nil
	}
	centroid = mean(embs)
	sims := make([]float64, len(embs))
	for i, e := range embs {
		sims[i] = cosine(e, centroid)
	}
	floor := math.Inf(-1)
	if len(embs) >= 8 {
		sorted := append([]float64(nil), sims...)
		sort.Float64s(sorted)
		floor = sorted[len(sorted)*keepPercentile/100]
	}
	for i, s := range sims {
		if s >= floor {
			keep = append(keep, i)
		}
	}
	var kept [][]float32
	for _, i := range keep {
		kept = append(kept, embs[i])
	}
	return keep, mean(kept)
}

// bestSamples picks up to n clips closest to the voice's average, preferring longer ones slightly.
func bestSamples(spans []Span, embs [][]float32, centroid []float32, n int) []int {
	idx := make([]int, len(spans))
	score := make([]float64, len(spans))
	for i := range spans {
		idx[i] = i
		score[i] = cosine(embs[i], centroid) + math.Min(spans[i].Len(), 10)*0.01
	}
	sort.Slice(idx, func(a, b int) bool { return score[idx[a]] > score[idx[b]] })
	if len(idx) > n {
		idx = idx[:n]
	}
	return idx
}

// match finds the library voice a centroid most resembles, if it resembles any enough.
func match(centroid []float32, library map[string][]float32) (name string, sim float64, ok bool) {
	for n, c := range library {
		if s := cosine(centroid, c); !ok || s > sim {
			name, sim, ok = n, s, true
		}
	}
	if !ok || sim < matchSim {
		return "", 0, false
	}
	return name, sim, true
}
