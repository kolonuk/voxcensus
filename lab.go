package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Config holds the settings read from the environment.
type Config struct {
	DataDir, VoicesDir, ModelsDir, HostRoot string
	MaxMinutes                              int
	Threshold                               float32
	YtDlp                                   string
}

type Lab struct {
	cfg    Config
	db     *sql.DB
	speech *Speech

	mu        sync.Mutex
	cancelled map[string]bool // "job:3" or "task:7": asked to stop while running

	pcmMu sync.Mutex // one decode of a recording at a time
}

var errCancelled = errors.New("cancelled")

// JobVoice is one voice found in a recording.
type JobVoice struct {
	Label    int         `json:"label"`
	Seconds  float64     `json:"seconds"`
	Clips    []Span      `json:"clips"`
	Embs     [][]float32 `json:"embs"`    // one voice vector per clip, for matching against the library
	Samples  []int       `json:"samples"` // indexes into Clips
	Centroid []float32   `json:"centroid"`
}

type Job struct {
	ID                                            int64
	URL, Title, Status, Detail, Result, Err, Path string
	Created                                       float64
	Priority                                      int
	Threshold                                     int // voice separation cutoff in percent for this recording; 0 means the default
}

func (l *Lab) jobDir(id int64) string { return filepath.Join(l.cfg.DataDir, "jobs", fmt.Sprint(id)) }

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func (l *Lab) addJob(url, title, path string) (int64, error) {
	return l.addJobWith(url, title, path, "queued")
}

// addJobWith creates a job in the given state. An upload starts as "uploading".
func (l *Lab) addJobWith(url, title, path, status string) (int64, error) {
	detail := "Waiting its turn"
	if status == "uploading" {
		detail = "Uploading"
	}
	r, err := l.db.Exec("insert into jobs (url, title, path, status, detail, created) values (?,?,?,?,?,?)",
		url, title, path, status, detail, now())
	if err != nil {
		return 0, err
	}
	id, _ := r.LastInsertId()
	l.logf("job", id, "Added to the queue (%s)", firstNonEmpty(url, path, title, "uploaded file"))
	return id, nil
}

func (l *Lab) queueTask(kind string, jobID int64, payload any) (int64, error) {
	b, _ := json.Marshal(payload)
	r, err := l.db.Exec("insert into tasks (kind, job_id, payload, status, message, created) values (?,?,?,?,?,?)",
		kind, jobID, string(b), "queued", "Waiting its turn", now())
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (l *Lab) getJob(id int64) (Job, error) {
	var j Job
	err := l.db.QueryRow(`select id, coalesce(url,''), coalesce(title,''), status, coalesce(detail,''),
		coalesce(result,''), coalesce(error,''), coalesce(path,''), created, coalesce(priority,0), coalesce(threshold,0) from jobs where id=?`, id).
		Scan(&j.ID, &j.URL, &j.Title, &j.Status, &j.Detail, &j.Result, &j.Err, &j.Path, &j.Created, &j.Priority, &j.Threshold)
	return j, err
}

func (l *Lab) setJob(id int64, status, detail string) {
	_, _ = l.db.Exec("update jobs set status=?, detail=? where id=?", status, detail, id)
}

func (l *Lab) failJob(id int64, err error) {
	msg := err.Error()
	if len(msg) > 400 {
		msg = msg[:400]
	}
	_, _ = l.db.Exec("update jobs set status='failed', detail='Failed', error=?, finished=? where id=?", msg, now(), id)
	l.logf("job", id, "Failed: %s", msg)
	l.notify("Could not find the voices: "+firstLine(msg), fmt.Sprintf("/queue/job/%d", id), "See why", "bad")
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}

// ---- queue management ----------------------------------------------------

func (l *Lab) isCancelled(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cancelled[key]
}

func (l *Lab) clearCancel(key string) {
	l.mu.Lock()
	delete(l.cancelled, key)
	l.mu.Unlock()
}

func (l *Lab) table(kind string) string {
	if kind == "task" {
		return "tasks"
	}
	return "jobs"
}

// moveToFront makes a waiting item the next one done.
func (l *Lab) moveToFront(kind string, id int64) {
	var top int
	_ = l.db.QueryRow(`select max(coalesce((select max(priority) from jobs where status='queued'),0),
		coalesce((select max(priority) from tasks where status='queued'),0))`).Scan(&top)
	_, _ = l.db.Exec(fmt.Sprintf("update %s set priority=? where id=? and status='queued'", l.table(kind)), top+1, id)
	l.logf(kind, id, "Moved to the front of the queue")
}

// cancel stops a waiting item at once. A running one stops at its next step.
func (l *Lab) cancel(kind string, id int64) {
	res, _ := l.db.Exec(fmt.Sprintf("update %s set status='cancelled', finished=? where id=? and status='queued'", l.table(kind)), now(), id)
	if n, _ := res.RowsAffected(); n > 0 {
		l.logf(kind, id, "Cancelled before it started")
		if kind == "task" {
			_, _ = l.db.Exec("update tasks set message='Cancelled' where id=?", id)
		} else {
			_, _ = l.db.Exec("update jobs set detail='Cancelled' where id=?", id)
		}
		return
	}
	l.mu.Lock()
	l.cancelled[fmt.Sprintf("%s:%d", kind, id)] = true
	l.mu.Unlock()
	l.logf(kind, id, "Stop requested; it will stop at the next step")
}

// ---- library ---------------------------------------------------------------

// libraryProfiles returns each library voice's profile: the average of its clips' voice vectors.
func (l *Lab) libraryProfiles() map[string][]float32 {
	out := map[string][]float32{}
	rows, err := l.db.Query("select v.name, c.embedding from clips c join voices v on v.id = c.voice_id where c.embedding is not null")
	if err != nil {
		return out
	}
	defer rows.Close()
	by := map[string][][]float32{}
	for rows.Next() {
		var name string
		var b []byte
		if rows.Scan(&name, &b) == nil && len(b) > 0 {
			by[name] = append(by[name], blobToFloats(b))
		}
	}
	for n, v := range by {
		out[n] = mean(v)
	}
	return out
}

// ---- analysis --------------------------------------------------------------

func (l *Lab) download(id int64, url string) (string, error) {
	dir := l.jobDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	args := []string{"--no-playlist", "-f", "bestaudio/best", "--no-warnings", "--print", "title", "--no-simulate",
		"--match-filter", fmt.Sprintf("duration < %d", l.cfg.MaxMinutes*60),
		"-o", filepath.Join(dir, "source.%(ext)s"), url}
	var out, errb bytes.Buffer
	cmd := exec.Command(l.cfg.YtDlp, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if i := strings.LastIndex(msg, "ERROR:"); i >= 0 {
			msg = msg[i:]
		}
		return "", fmt.Errorf("the download failed (%s); try downloading the video yourself and uploading the file", msg)
	}
	if title := strings.TrimSpace(strings.SplitN(out.String(), "\n", 2)[0]); title != "" {
		_, _ = l.db.Exec("update jobs set title=? where id=?", title, id)
	}
	return l.sourceFile(id)
}

// sourceFile is the recording a job works on.
func (l *Lab) sourceFile(id int64) (string, error) {
	if j, err := l.getJob(id); err == nil && j.Path != "" {
		if _, err := os.Stat(j.Path); err != nil {
			return "", fmt.Errorf("the file %s is no longer there", j.Path)
		}
		return j.Path, nil
	}
	all, _ := filepath.Glob(filepath.Join(l.jobDir(id), "source.*"))
	var files []string
	for _, f := range all {
		// Skip partial downloads.
		if ext := filepath.Ext(f); ext != ".part" && ext != ".ytdl" && ext != ".temp" {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return "", fmt.Errorf("nothing was downloaded: the video may be longer than %d minutes, private, or blocked; try uploading the file instead", l.cfg.MaxMinutes)
	}
	return files[0], nil
}

// analyse finds the voices in a job's recording.
func (l *Lab) analyse(id int64) error {
	key := fmt.Sprintf("job:%d", id)
	stopped := func() error {
		if l.isCancelled(key) {
			return errCancelled
		}
		return nil
	}
	j, err := l.getJob(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.jobDir(id), 0o755); err != nil {
		return err
	}
	source, err := l.sourceFile(id)
	if err != nil && j.URL != "" {
		l.setJob(id, "running", "Downloading the soundtrack")
		source, err = l.download(id, j.URL)
	}
	if err != nil {
		return err
	}
	if err := stopped(); err != nil {
		return err
	}
	l.logf("job", id, "Reading the recording (%s)", filepath.Base(source))
	l.setJob(id, "running", "Reading the recording")
	wav, err := decode(source, 16000)
	if err != nil {
		return err
	}
	l.savePCM(id, wav)
	l.logf("job", id, "Read %s of audio", lengthText(float64(len(wav))/16000))
	if err := stopped(); err != nil {
		return err
	}
	l.setJob(id, "running", fmt.Sprintf("Finding the voices (%s of audio)", lengthText(float64(len(wav))/16000)))
	// Keep the result of this slow step so a restart can resume after it.
	checkpoint := filepath.Join(l.jobDir(id), "segments.json")
	var segs []Segment
	if b, err := os.ReadFile(checkpoint); err == nil && json.Unmarshal(b, &segs) == nil && len(segs) > 0 {
		l.setJob(id, "running", "Resuming (the voices were already found)")
		l.logf("job", id, "Using the voices already found (%d stretches of speech)", len(segs))
	} else {
		l.logf("job", id, "Separating the voices at a cutoff of %d%%", int(l.cutoff(j)*100+0.5))
		began := time.Now()
		if segs, err = l.speech.Diarize(wav, l.cutoff(j)); err != nil {
			return err
		}
		l.logf("job", id, "Found %d stretches of speech in %s", len(segs), time.Since(began).Round(time.Second))
		if b, err := json.Marshal(segs); err == nil {
			_ = os.WriteFile(checkpoint, b, 0o644)
		}
	}
	if err := stopped(); err != nil {
		return err
	}
	found := speakers(segs)
	if len(found) == 0 {
		return fmt.Errorf("no voice had enough clear speech (try a recording with longer stretches of one person talking)")
	}
	l.setJob(id, "running", "Comparing the voices")
	var voices []JobVoice
	for sp, clips := range found {
		embs := make([][]float32, len(clips))
		for i, c := range clips {
			if embs[i], err = l.speech.Embed(slice(wav, 16000, c.Start, c.End)); err != nil {
				return err
			}
		}
		keep, centroid := weed(embs)
		var kClips []Span
		var kEmbs [][]float32
		for _, i := range keep {
			kClips, kEmbs = append(kClips, clips[i]), append(kEmbs, embs[i])
		}
		if total(kClips) < minVoiceTotal {
			continue
		}
		voices = append(voices, JobVoice{Label: sp, Seconds: round2(total(kClips)), Clips: kClips, Embs: kEmbs,
			Centroid: centroid, Samples: bestSamples(kClips, kEmbs, centroid, 3)})
		l.logf("job", id, "A voice: %s of clear speech in %d clips", lengthText(total(kClips)), len(kClips))
	}
	if len(voices) == 0 {
		return fmt.Errorf("voices were heard but no clean stretch was long enough to use")
	}
	if err := stopped(); err != nil {
		return err
	}
	sort.Slice(voices, func(a, b int) bool { return voices[a].Seconds > voices[b].Seconds })
	for n := range voices {
		voices[n].Label = n
		for k, ci := range voices[n].Samples {
			c := voices[n].Clips[ci]
			if err := writeWav(filepath.Join(l.jobDir(id), fmt.Sprintf("v%d_s%d.wav", n, k)),
				slice(wav, 16000, c.Start, c.End), 16000); err != nil {
				return err
			}
		}
	}
	b, _ := json.Marshal(voices)
	_, err = l.db.Exec("update jobs set status='ready', detail='Ready', result=?, error='', finished=? where id=?", string(b), now(), id)
	if err == nil {
		l.logf("job", id, "Done: %s found", plural(len(voices), "voice"))
		l.notify(fmt.Sprintf("%s found in %s", plural(len(voices), "voice"), jobName(j)), fmt.Sprintf("/job/%d", id), "Open the recording", "good")
	}
	return err
}

type assignPayload struct {
	Label int    `json:"label"`
	Name  string `json:"name"`
	Clips []int  `json:"clips"`
}

// assign files the chosen clips of one voice under a library voice.
func (l *Lab) assign(taskID, jobID int64, p assignPayload) error {
	key := fmt.Sprintf("task:%d", taskID)
	progress := func(msg string) { _, _ = l.db.Exec("update tasks set message=? where id=?", msg, taskID) }
	l.logf("task", taskID, "Adding %s to %s", plural(len(p.Clips), "clip"), p.Name)
	j, err := l.getJob(jobID)
	if err != nil {
		return err
	}
	var voices []JobVoice
	if err := json.Unmarshal([]byte(j.Result), &voices); err != nil {
		return err
	}
	var voice *JobVoice
	for i := range voices {
		if voices[i].Label == p.Label {
			voice = &voices[i]
		}
	}
	name, ok := cleanName(p.Name)
	if voice == nil || !ok {
		return fmt.Errorf("that voice or name is not valid")
	}
	source, err := l.sourceFile(jobID)
	if err != nil {
		return fmt.Errorf("the recording has been removed, so its clips can no longer be added")
	}
	wav16, err := decode(source, 16000)
	if err != nil {
		return err
	}
	wav24, err := decode(source, 24000)
	if err != nil {
		return err
	}
	var voiceID int64
	if err := l.db.QueryRow("select id from voices where name=?", name).Scan(&voiceID); err != nil {
		r, err := l.db.Exec("insert into voices (name, created) values (?,?)", name, now())
		if err != nil {
			return err
		}
		voiceID, _ = r.LastInsertId()
	}
	folder := filepath.Join(l.cfg.VoicesDir, name)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	source2 := j.URL
	if source2 == "" {
		source2 = j.Path
	}
	added, skipped, failed := 0, 0, 0
	for n, ci := range p.Clips {
		if ci < 0 || ci >= len(voice.Clips) {
			continue
		}
		if l.isCancelled(key) {
			progress(fmt.Sprintf("Cancelled after adding %s to %s", plural(added, "clip"), name))
			return errCancelled
		}
		progress(fmt.Sprintf("Adding clip %d of %d", n+1, len(p.Clips)))
		c := voice.Clips[ci]
		at := clockText(c.Start)
		if v := filedIn(l.filedFrom(jobID), c); v != "" {
			skipped++
			l.logf("task", taskID, "Skipped the clip at %s: already in the library (%s)", at, v)
			continue
		}
		piece := slice(wav16, 16000, c.Start, c.End)
		text, err := l.speech.Transcribe(piece)
		if err != nil {
			if !l.speech.Ready() {
				return err
			}
			failed++
			l.logf("task", taskID, "Could not write down the clip at %s: %v", at, err)
			continue
		}
		if len(text) < 3 {
			skipped++
			l.logf("task", taskID, "Skipped the clip at %s: nothing intelligible was said", at)
			continue
		}
		var emb []float32
		if ci < len(voice.Embs) {
			emb = voice.Embs[ci]
		} else if emb, err = l.speech.Embed(piece); err != nil {
			failed++
			l.logf("task", taskID, "Could not describe the voice of the clip at %s: %v", at, err)
			continue
		}
		stem := fmt.Sprintf("%s-j%d-%07d", time.Now().Format("20060102"), jobID, int(c.Start*100))
		if err := writeWav(filepath.Join(folder, stem+".wav"), tidy(slice(wav24, 24000, c.Start, c.End), 24000, 0.4), 24000); err != nil {
			failed++
			l.logf("task", taskID, "Could not save the clip at %s: %v", at, err)
			continue
		}
		if err := os.WriteFile(filepath.Join(folder, stem+".txt"), []byte(text+"\n"), 0o644); err != nil {
			failed++
			l.logf("task", taskID, "Could not save the words of the clip at %s: %v", at, err)
			continue
		}
		if _, err := l.db.Exec("insert into clips (voice_id, file, seconds, text, source, title, start, end, added, embedding, job_id, job_label, job_index) values (?,?,?,?,?,?,?,?,?,?,?,?,?)",
			voiceID, name+"/"+stem+".wav", c.Len(), text, source2, j.Title, c.Start, c.End, now(), floatsToBlob(emb), jobID, p.Label, ci); err != nil {
			failed++
			l.logf("task", taskID, "Could not record the clip at %s: %v", at, err)
			continue
		}
		added++
		l.logf("task", taskID, "Added the clip at %s: %s", at, truncate(text, 80))
	}
	summary := fmt.Sprintf("Added %s to %s", plural(added, "clip"), name)
	if skipped+failed > 0 {
		summary += fmt.Sprintf(" (%d skipped, %d failed: see the log)", skipped, failed)
	}
	progress(summary)
	l.logf("task", taskID, "%s", summary)
	if added == 0 && failed > 0 {
		return fmt.Errorf("none of the clips could be added")
	}
	link := "/voice/" + neturl.PathEscape(name)
	level := "good"
	if failed > 0 {
		level = "warn"
	}
	l.notify(summary, link, "Open "+name, level)
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ---- the worker --------------------------------------------------------------

type nextItem struct {
	kind    string
	id      int64
	jobID   int64
	payload string
}

// next picks the waiting job or task with the highest priority, oldest first.
func (l *Lab) next() (nextItem, bool) {
	var best nextItem
	bestPrio, bestCreated, found := 0, 0.0, false
	consider := func(it nextItem, prio int, created float64) {
		if !found || prio > bestPrio || (prio == bestPrio && created < bestCreated) {
			best, bestPrio, bestCreated, found = it, prio, created, true
		}
	}
	if rows, err := l.db.Query("select id, coalesce(priority,0), created from jobs where status='queued'"); err == nil {
		for rows.Next() {
			var id int64
			var prio int
			var created float64
			if rows.Scan(&id, &prio, &created) == nil {
				consider(nextItem{kind: "job", id: id}, prio, created)
			}
		}
		rows.Close()
	}
	if rows, err := l.db.Query("select id, job_id, payload, coalesce(priority,0), created from tasks where status='queued'"); err == nil {
		for rows.Next() {
			var it nextItem
			var prio int
			var created float64
			it.kind = "task"
			if rows.Scan(&it.id, &it.jobID, &it.payload, &prio, &created) == nil {
				consider(it, prio, created)
			}
		}
		rows.Close()
	}
	return best, found
}

// work runs queued tasks and jobs, one at a time.
func (l *Lab) work() {
	l.recoverInterrupted()
	for {
		if !l.speech.Ready() {
			time.Sleep(2 * time.Second)
			continue
		}
		it, ok := l.next()
		if !ok {
			time.Sleep(2 * time.Second)
			continue
		}
		key := fmt.Sprintf("%s:%d", it.kind, it.id)
		if it.kind == "task" {
			_, _ = l.db.Exec("update tasks set status='running', started=? where id=?", now(), it.id)
			var p assignPayload
			err := json.Unmarshal([]byte(it.payload), &p)
			if err == nil {
				err = safely(func() error { return l.assign(it.id, it.jobID, p) })
			}
			switch {
			case errors.Is(err, errCancelled):
				_, _ = l.db.Exec("update tasks set status='cancelled', finished=? where id=?", now(), it.id)
				l.logf("task", it.id, "Cancelled")
			case err != nil:
				l.logf("task", it.id, "Failed: %v", err)
				_, _ = l.db.Exec("update tasks set status='failed', message=?, finished=? where id=?", firstLine(err.Error()), now(), it.id)
				l.notify("Could not add the clips: "+firstLine(err.Error()), fmt.Sprintf("/queue/task/%d", it.id), "See why", "bad")
			default:
				_, _ = l.db.Exec("update tasks set status='done', finished=? where id=?", now(), it.id)
			}
		} else {
			_, _ = l.db.Exec("update jobs set started=? where id=?", now(), it.id)
			l.setJob(it.id, "running", "Starting")
			l.logf("job", it.id, "Started")
			err := safely(func() error { return l.analyse(it.id) })
			switch {
			case errors.Is(err, errCancelled):
				_, _ = l.db.Exec("update jobs set status='cancelled', detail='Cancelled', result='', finished=? where id=?", now(), it.id)
				l.logf("job", it.id, "Cancelled")
			case err != nil:
				l.failJob(it.id, err)
			}
		}
		l.clearCancel(key)
	}
}

func lengthText(sec float64) string {
	s := int(sec + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%dh %02dm", s/3600, (s%3600)/60)
	}
	if s >= 60 {
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", s)
}

// linkOldClips fills in the source recording of clips that lack it, using the job number in the file name.
func (l *Lab) linkOldClips(jobID int64) {
	_, _ = l.db.Exec("update clips set job_id=? where coalesce(job_id,0)=0 and file like ?", jobID, fmt.Sprintf("%%-j%d-%%", jobID))
}

const maxAttempts = 3

// recoverInterrupted requeues work cut off by a restart. Work interrupted
// maxAttempts times is marked failed.
func (l *Lab) recoverInterrupted() {
	_, _ = l.db.Exec(`update jobs set status='failed', detail='Failed', error='Interrupted by restarts too many times; try again, or try a shorter recording.'
		where status='running' and coalesce(attempts,0) >= ?`, maxAttempts-1)
	_, _ = l.db.Exec("update jobs set status='queued', detail='Resuming after a restart', attempts=coalesce(attempts,0)+1 where status='running'")
	_, _ = l.db.Exec(`update tasks set status='failed', message='Interrupted by restarts too many times; try again.'
		where status='running' and coalesce(attempts,0) >= ?`, maxAttempts-1)
	_, _ = l.db.Exec("update tasks set status='queued', message='Resuming after a restart', attempts=coalesce(attempts,0)+1 where status='running'")
	// Unfinished uploads cannot be resumed.
	_, _ = l.db.Exec("update jobs set status='failed', detail='Failed', error='The upload was interrupted; upload the file again.' where status='uploading'")
}

// retry queues a failed or cancelled job or task again.
func (l *Lab) retry(kind string, id int64) {
	if kind == "task" {
		_, _ = l.db.Exec("update tasks set status='queued', message='Waiting its turn', attempts=0, finished=null where id=? and status in ('failed','cancelled')", id)
		l.logf(kind, id, "Queued again")
		return
	}
	_, _ = l.db.Exec("update jobs set status='queued', detail='Waiting its turn', error='', attempts=0, finished=null where id=? and status in ('failed','cancelled')", id)
	l.logf(kind, id, "Queued again")
}

// pcmCache is the recording decoded to 16 kHz mono float32, so clips can be cut without decoding again.
func (l *Lab) pcmCache(id int64) string { return filepath.Join(l.jobDir(id), "pcm16k.f32") }

// savePCM stores samples decoded during analysis.
func (l *Lab) savePCM(id int64, samples []float32) {
	l.pcmMu.Lock()
	defer l.pcmMu.Unlock()
	if _, err := os.Stat(l.pcmCache(id)); err == nil {
		return
	}
	tmp := l.pcmCache(id) + ".tmp"
	if os.WriteFile(tmp, floatsToBytes(samples), 0o644) == nil {
		_ = os.Rename(tmp, l.pcmCache(id))
	}
}

// clipSamples returns the part of a job's recording between two times (16 kHz mono).
func (l *Lab) clipSamples(id int64, start, end float64) ([]float32, error) {
	if _, err := os.Stat(l.pcmCache(id)); err != nil {
		src, err := l.sourceFile(id)
		if err != nil {
			return nil, err
		}
		l.pcmMu.Lock()
		_, statErr := os.Stat(l.pcmCache(id))
		l.pcmMu.Unlock()
		if statErr != nil {
			wav, err := decode(src, 16000)
			if err != nil {
				return nil, err
			}
			l.savePCM(id, wav)
		}
	}
	f, err := os.Open(l.pcmCache(id))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, _ := f.Stat()
	total := st.Size() / 4
	a, b := int64(start*16000), int64(end*16000)
	if a < 0 {
		a = 0
	}
	if b > total {
		b = total
	}
	if a >= b {
		return nil, nil
	}
	buf := make([]byte, (b-a)*4)
	if _, err := f.ReadAt(buf, a*4); err != nil {
		return nil, err
	}
	out := make([]float32, b-a)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*4:]))
	}
	return out, nil
}

// cutoff is the recording's own voice cutoff if set, else the default. Higher merges more voices.
func (l *Lab) cutoff(j Job) float32 {
	if j.Threshold >= minCutoff && j.Threshold <= maxCutoff {
		return float32(j.Threshold) / 100
	}
	return l.cfg.Threshold
}

const (
	minCutoff = 5
	maxCutoff = 95
)

// redetect queues a recording to have its voices found again with a different cutoff.
// Clips already in the library are untouched.
func (l *Lab) redetect(id int64, percent int) error {
	if percent < minCutoff || percent > maxCutoff {
		return fmt.Errorf("the cutoff must be between %d%% and %d%%", minCutoff, maxCutoff)
	}
	j, err := l.getJob(id)
	if err != nil {
		return err
	}
	if j.Status != "ready" && j.Status != "failed" && j.Status != "cancelled" {
		return fmt.Errorf("this recording is busy")
	}
	_ = os.Remove(filepath.Join(l.jobDir(id), "segments.json"))
	_, err = l.db.Exec(`update jobs set status='queued', detail=?, error='', attempts=0, threshold=? where id=?`,
		fmt.Sprintf("Waiting its turn (finding the voices again at %d%%)", percent), percent, id)
	if err == nil {
		l.logf("job", id, "Finding the voices again with a cutoff of %d%%", percent)
	}
	return err
}

// filedClip is a library clip from a recording, and the voice it is in.
type filedClip struct {
	Start, End float64
	Voice      string
}

func (l *Lab) filedFrom(jobID int64) []filedClip {
	var out []filedClip
	rows, err := l.db.Query("select c.start, c.end, v.name from clips c join voices v on v.id=c.voice_id where c.job_id=?", jobID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var f filedClip
		if rows.Scan(&f.Start, &f.End, &f.Voice) == nil {
			out = append(out, f)
		}
	}
	return out
}

// filedIn returns the library voice a span has been filed under, if it mostly overlaps a filed clip.
func filedIn(filed []filedClip, c Span) string {
	for _, f := range filed {
		overlap := math.Min(f.End, c.End) - math.Max(f.Start, c.Start)
		if overlap > 0.5*math.Min(f.End-f.Start, c.Len()) {
			return f.Voice
		}
	}
	return ""
}
