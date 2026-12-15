package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClipsAreCutAtTheMaximumAndPausesJoined(t *testing.T) {
	segs := []Segment{{0, 5, 0}, {5.3, 9, 0}, {30, 31, 0}} // a short pause is joined; a lone 1 s blip is too short
	clips := clipsFor(segs, 0)
	if len(clips) != 1 || clips[0].Start != 0 || clips[0].End != 9 {
		t.Fatalf("got %v", clips)
	}
	long := clipsFor([]Segment{{0, 30, 0}}, 0)
	if len(long) != 3 {
		t.Fatalf("a 30 s run should become 3 clips, got %v", long)
	}
	for _, c := range long {
		if c.Len() > clipMax+0.01 || c.Len() < clipMin {
			t.Fatalf("clip out of range: %v", c)
		}
	}
}

func TestSpeechAnotherVoiceTalksOverIsRemoved(t *testing.T) {
	segs := []Segment{{0, 20, 0}, {8, 12, 1}}
	for _, c := range clipsFor(segs, 0) {
		if c.Start < 12 && c.End > 8 {
			t.Fatalf("clip %v runs through the other voice", c)
		}
	}
}

func TestOnlyVoicesWithEnoughSpeechAreOffered(t *testing.T) {
	segs := []Segment{{0, 20, 0}, {25, 29, 1}}
	got := speakers(segs)
	if _, ok := got[0]; !ok {
		t.Fatal("the main voice should be offered")
	}
	if _, ok := got[1]; ok {
		t.Fatal("a voice with 4 s of speech should not be offered")
	}
}

func TestWeedDropsClipsThatDoNotSoundLikeTheirVoice(t *testing.T) {
	var embs [][]float32
	for i := 0; i < 10; i++ {
		embs = append(embs, []float32{1, 0.05 * float32(i%3), 0})
	}
	embs = append(embs, []float32{0, 0, 1}) // an odd one out (music, say)
	keep, centroid := weed(embs)
	for _, i := range keep {
		if i == 10 {
			t.Fatal("the odd clip should have been dropped")
		}
	}
	if cosine(centroid, []float32{1, 0, 0}) < 0.95 {
		t.Fatalf("centroid should follow the main voice: %v", centroid)
	}
}

func TestMatchNeedsASimilarEnoughVoice(t *testing.T) {
	lib := map[string][]float32{"A": {1, 0, 0}, "B": {0, 1, 0}}
	if n, _, ok := match([]float32{0.9, 0.1, 0}, lib); !ok || n != "A" {
		t.Fatalf("expected A, got %v %v", n, ok)
	}
	if _, _, ok := match([]float32{0, 0, 1}, lib); ok {
		t.Fatal("an unrelated voice should not match")
	}
	if _, _, ok := match([]float32{1, 0, 0}, nil); ok {
		t.Fatal("an empty library matches nothing")
	}
}

func TestBestSamplesPreferCloseAndLongerClips(t *testing.T) {
	spans := []Span{{0, 3}, {10, 20}, {30, 33}}
	embs := [][]float32{{1, 0}, {1, 0.01}, {0, 1}}
	got := bestSamples(spans, embs, []float32{1, 0}, 2)
	if len(got) != 2 || got[0] != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestVoiceNamesAreSafeFolderNames(t *testing.T) {
	if n, ok := cleanName("  Lenny 2 "); !ok || n != "Lenny 2" {
		t.Fatalf("got %q %v", n, ok)
	}
	for _, bad := range []string{"", "../etc", "a/b", ".hidden", "name\nline", "x" + string(make([]byte, 41))} {
		if _, ok := cleanName(bad); ok {
			t.Fatalf("%q should be refused", bad)
		}
	}
}

func TestEmbeddingBlobRoundTrips(t *testing.T) {
	in := []float32{0.5, -1.25, 3}
	out := blobToFloats(floatsToBlob(in))
	for i := range in {
		if in[i] != out[i] {
			t.Fatalf("%v != %v", in, out)
		}
	}
}

func TestWavHeaderAndSamples(t *testing.T) {
	b := wavBytes([]float32{0, 0.5, -0.5, 2}, 24000)
	if string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || string(b[36:40]) != "data" {
		t.Fatal("bad header")
	}
	if rate := binary.LittleEndian.Uint32(b[24:]); rate != 24000 {
		t.Fatalf("rate %d", rate)
	}
	if n := binary.LittleEndian.Uint32(b[40:]); n != 8 {
		t.Fatalf("data length %d", n)
	}
	last := int16(binary.LittleEndian.Uint16(b[len(b)-2:]))
	if last != 32767 { // 2.0 is clipped, not wrapped
		t.Fatalf("clipping failed: %d", last)
	}
}

func TestTidyLevelsAndPadsWithSilence(t *testing.T) {
	out := tidy([]float32{0.1, -0.2}, 1000, 0.5)
	if len(out) != 2+500 {
		t.Fatalf("length %d", len(out))
	}
	if math.Abs(float64(out[1])+0.9) > 1e-6 {
		t.Fatalf("peak should be 0.9: %v", out[1])
	}
	for _, s := range out[2:] {
		if s != 0 {
			t.Fatal("tail should be silent")
		}
	}
}

func TestSliceIsClamped(t *testing.T) {
	s := make([]float32, 100)
	if got := slice(s, 10, -5, 3); len(got) != 30 {
		t.Fatalf("got %d", len(got))
	}
	if got := slice(s, 10, 9, 50); len(got) != 10 {
		t.Fatalf("got %d", len(got))
	}
	if slice(s, 10, 20, 30) != nil {
		t.Fatal("outside the audio should be empty")
	}
	_ = bytes.MinRead
}

// ---- queue, resume and library-link behaviour ----

func testLab(t *testing.T) *Lab {
	t.Helper()
	dir := t.TempDir()
	db, err := openDB(dir + "/db.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	return &Lab{cfg: Config{DataDir: dir, VoicesDir: dir + "/voices", MaxMinutes: 180}, db: db,
		speech: newSpeech(dir, dir, "cpu"), cancelled: map[string]bool{}}
}

func jobStatus(t *testing.T, l *Lab, id int64) (string, string) {
	t.Helper()
	j, err := l.getJob(id)
	if err != nil {
		t.Fatal(err)
	}
	return j.Status, j.Detail
}

func TestInterruptedWorkIsPutBackInTheQueueAndGivenUpOnAfterThreeTries(t *testing.T) {
	l := testLab(t)
	id, _ := l.addJob("https://example.invalid/v", "", "")
	for attempt := 1; attempt <= 2; attempt++ {
		l.db.Exec("update jobs set status='running' where id=?", id)
		l.recoverInterrupted()
		if st, _ := jobStatus(t, l, id); st != "queued" {
			t.Fatalf("attempt %d: want queued, got %s", attempt, st)
		}
	}
	l.db.Exec("update jobs set status='running' where id=?", id)
	l.recoverInterrupted()
	if st, _ := jobStatus(t, l, id); st != "failed" {
		t.Fatalf("a job interrupted three times should be given up on, got %s", st)
	}
	l.retry("job", id)
	if st, _ := jobStatus(t, l, id); st != "queued" {
		t.Fatalf("retry should queue it again, got %s", st)
	}
}

func TestAnUnfinishedUploadFailsInsteadOfBeingAnalysed(t *testing.T) {
	l := testLab(t)
	id, _ := l.addJobWith("", "talk.mp4", "", "uploading")
	if _, ok := l.next(); ok {
		t.Fatal("a job that is still uploading must not be picked up")
	}
	l.recoverInterrupted()
	if st, _ := jobStatus(t, l, id); st != "failed" {
		t.Fatalf("got %s", st)
	}
}

func TestPartialDownloadsAreNotRecordings(t *testing.T) {
	l := testLab(t)
	id, _ := l.addJob("https://example.invalid/v", "", "")
	dir := l.jobDir(id)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(dir+"/source.webm.part", []byte("x"), 0o644)
	if _, err := l.sourceFile(id); err == nil {
		t.Fatal("a .part file is not a finished download")
	}
	os.WriteFile(dir+"/source.webm", []byte("x"), 0o644)
	if p, err := l.sourceFile(id); err != nil || filepath.Base(p) != "source.webm" {
		t.Fatalf("got %q %v", p, err)
	}
}

func TestQueueOrderingMoveToFrontAndCancel(t *testing.T) {
	l := testLab(t)
	a, _ := l.addJob("https://a.invalid", "A", "")
	b, _ := l.addJob("https://b.invalid", "B", "")
	c, _ := l.addJob("https://c.invalid", "C", "")
	if it, _ := l.next(); it.id != a {
		t.Fatalf("oldest first, got %d", it.id)
	}
	l.moveToFront("job", c)
	if it, _ := l.next(); it.id != c {
		t.Fatalf("moved item should be next, got %d", it.id)
	}
	l.cancel("job", c)
	if st, _ := jobStatus(t, l, c); st != "cancelled" {
		t.Fatalf("got %s", st)
	}
	if it, _ := l.next(); it.id != a {
		t.Fatalf("cancelled item must be skipped, got %d", it.id)
	}
	// a running item is asked to stop rather than dropped
	l.db.Exec("update jobs set status='running' where id=?", b)
	l.cancel("job", b)
	if !l.isCancelled(fmt.Sprintf("job:%d", b)) {
		t.Fatal("a running job should be flagged to stop")
	}
}

func TestOldLibraryClipsAreLinkedBackToTheirRecording(t *testing.T) {
	l := testLab(t)
	l.db.Exec("insert into voices (id, name, created) values (1, 'V', 0)")
	l.db.Exec("insert into clips (voice_id, file, seconds, text, start, end) values (1, 'V/20261213-j5-0001234.wav', 5, 'hi', 12.34, 17.34), (1, 'V/20261213-j6-0000100.wav', 5, 'hi', 1, 6)")
	l.linkOldClips(5)
	var five, six int
	l.db.QueryRow("select count(*) from clips where job_id=5").Scan(&five)
	l.db.QueryRow("select count(*) from clips where coalesce(job_id,0)=0").Scan(&six)
	if five != 1 || six != 1 {
		t.Fatalf("only the clip named for job 5 should be linked: %d linked, %d not", five, six)
	}
}

func TestFiledClipsAreRecognisedByTimeSoARerunKeepsThemShaded(t *testing.T) {
	filed := []filedClip{{Start: 10, End: 20, Voice: "Alice"}}
	for _, c := range []struct {
		span Span
		want string
	}{
		{Span{10, 20}, "Alice"}, // the same stretch
		{Span{9, 19}, "Alice"},  // a re-run cut it a little differently
		{Span{12, 17}, "Alice"}, // a shorter clip inside it
		{Span{18, 28}, ""},      // mostly new material
		{Span{40, 50}, ""},      // elsewhere
	} {
		if got := filedIn(filed, c.span); got != c.want {
			t.Fatalf("%v: got %q want %q", c.span, got, c.want)
		}
	}
}

func TestRerunningDetectionChangesTheCutoffAndQueuesTheRecordingAgain(t *testing.T) {
	l := testLab(t)
	l.cfg.Threshold = 0.6
	id, _ := l.addJob("https://example.invalid/v", "T", "")
	l.db.Exec("update jobs set status='ready' where id=?", id)
	os.MkdirAll(l.jobDir(id), 0o755)
	os.WriteFile(filepath.Join(l.jobDir(id), "segments.json"), []byte("[]"), 0o644)
	j, _ := l.getJob(id)
	if got := l.cutoff(j); got < 0.59 || got > 0.61 {
		t.Fatalf("the default cutoff should apply, got %v", got)
	}
	if err := l.redetect(id, 45); err != nil {
		t.Fatal(err)
	}
	j, _ = l.getJob(id)
	if j.Status != "queued" || l.cutoff(j) < 0.44 || l.cutoff(j) > 0.46 {
		t.Fatalf("status %s, cutoff %v", j.Status, l.cutoff(j))
	}
	if _, err := os.Stat(filepath.Join(l.jobDir(id), "segments.json")); err == nil {
		t.Fatal("voices found with the old cutoff must not be reused")
	}
	if err := l.redetect(id, 45); err == nil {
		t.Fatal("a recording that is already queued cannot be queued again")
	}
	l.db.Exec("update jobs set status='ready' where id=?", id)
	if err := l.redetect(id, 3); err == nil {
		t.Fatal("a cutoff outside the range should be refused")
	}
}

func TestTheRerunButtonsMoveTheCutoffAndStayInRange(t *testing.T) {
	l := testLab(t)
	l.cfg.Threshold = 0.6
	id, _ := l.addJob("https://example.invalid/v", "T", "")
	l.db.Exec("update jobs set status='ready' where id=?", id)
	h := newServer(l, "", "").routes()
	post := func(body string) {
		req := httptest.NewRequest("POST", fmt.Sprintf("/job/%d/redetect", id), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h.ServeHTTP(httptest.NewRecorder(), req)
		l.db.Exec("update jobs set status='ready' where id=?", id)
	}
	post("cutoff=60&step=-10")
	if j, _ := l.getJob(id); j.Threshold != 50 {
		t.Fatalf("split more from 60 should be 50, got %d", j.Threshold)
	}
	post("cutoff=50&step=10")
	if j, _ := l.getJob(id); j.Threshold != 60 {
		t.Fatalf("merge more from 50 should be 60, got %d", j.Threshold)
	}
	post("cutoff=90&step=10")
	if j, _ := l.getJob(id); j.Threshold != 95 {
		t.Fatalf("the cutoff stops at 95, got %d", j.Threshold)
	}
}

func TestVideoLinksCarryAStartTimeOnlyForYouTube(t *testing.T) {
	if got := videoLink("https://youtu.be/abc?is=x", 83.9); !strings.Contains(got, "t=83s") {
		t.Fatalf("got %q", got)
	}
	if got := videoLink("https://www.youtube.com/watch?v=abc", 5); !strings.Contains(got, "v=abc") || !strings.Contains(got, "t=5s") {
		t.Fatalf("got %q", got)
	}
	if got := videoLink("https://example.com/v.mp4", 5); got != "https://example.com/v.mp4" {
		t.Fatalf("got %q", got)
	}
	if videoLink("/host/media/talk.mp4", 5) != "" || videoLink("javascript:alert(1)", 0) != "" {
		t.Fatal("only web addresses should become links")
	}
}

func TestPreviewReelStaysAroundAMinuteAndSpreadsThroughTheRecording(t *testing.T) {
	var clips []Span
	for i := 0; i < 100; i++ {
		clips = append(clips, Span{float64(i * 20), float64(i*20 + 8)})
	}
	reel := reelClips(clips)
	if s := reelSeconds(clips); s < 40 || s > 75 {
		t.Fatalf("reel is %.0f s", s)
	}
	if reel[len(reel)-1].Start < clips[50].Start {
		t.Fatal("the reel should reach well into the recording, not just its start")
	}
}

func TestMatchesEndpointListsEveryLibraryVoiceMostAlikeFirst(t *testing.T) {
	l := testLab(t)
	l.db.Exec("insert into voices (id, name, created) values (1, 'Alice', 0), (2, 'Bob', 0), (3, 'Cara', 0), (4, 'Dan', 0), (5, 'Eve', 0)")
	for i, e := range [][]float32{{1, 0}, {0, 1}, {0.7, 0.7}, {-1, 0}, {0.9, 0.2}} {
		l.db.Exec("insert into clips (voice_id, file, seconds, text, embedding) values (?, 'x.wav', 5, 'x', ?)", i+1, floatsToBlob(e))
	}
	id, _ := l.addJob("https://example.invalid/v", "Talk", "")
	result, _ := json.Marshal([]JobVoice{{Label: 0, Seconds: 30, Centroid: []float32{0.95, 0.05}}})
	l.db.Exec("update jobs set status='ready', result=? where id=?", string(result), id)
	h := newServer(l, "", "").routes()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/job/%d/matches/0", id), nil))
	var got []ranked
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[0].Name != "Alice" || got[len(got)-1].Name != "Dan" {
		t.Fatalf("all five voices, closest first: %+v", got)
	}
	// the job page offers the button once there are more than three voices to show
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/job/%d", id), nil))
	if !strings.Contains(rec.Body.String(), "All 5 voices") || strings.Contains(rec.Body.String(), `id="popups"`) {
		t.Fatal("the page should have an All voices button and no popups tick box")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/job/%d/matches/9", id), nil))
	if rec.Code != 404 {
		t.Fatalf("an unknown voice should be 404, got %d", rec.Code)
	}
}

// ---- first-start setup ----

func TestSetupProgressIsAPercentageOfTheDownload(t *testing.T) {
	st := &Setup{}
	st.mu.Lock()
	st.state, st.done, st.total = "downloading", 30<<20, 120<<20
	st.mu.Unlock()
	s := st.status()
	if s.Percent != 25 || s.DoneMB != 30 || s.TotalMB != 120 || s.Ready {
		t.Fatalf("got %+v", s)
	}
	st.set("starting-models", "Starting the speech models")
	if s := st.status(); s.Percent != -1 || s.Ready {
		t.Fatalf("with nothing downloading there is no percentage: %+v", s)
	}
	st.mu.Lock()
	st.state = "ready"
	st.mu.Unlock()
	if !st.status().Ready {
		t.Fatal("ready should be reported")
	}
}

func TestCountingReaderAddsToProgress(t *testing.T) {
	st := &Setup{}
	r := countingReader{strings.NewReader(strings.Repeat("x", 1000)), st}
	io.Copy(io.Discard, r)
	if st.done != 1000 {
		t.Fatalf("counted %d", st.done)
	}
}

func TestPickWheelChoosesTheLinuxX86WheelAndItsSize(t *testing.T) {
	doc := `{"urls":[
	 {"url":"https://x/src.tar.gz","filename":"p-1.tar.gz","packagetype":"sdist","size":5},
	 {"url":"https://x/arm.whl","filename":"p-1-py3-none-manylinux_2_17_aarch64.whl","packagetype":"bdist_wheel","size":6},
	 {"url":"https://x/ok.whl","filename":"p-1-py3-none-manylinux_2_27_x86_64.whl","packagetype":"bdist_wheel","size":700}]}`
	url, size, err := pickWheel(strings.NewReader(doc))
	if err != nil || url != "https://x/ok.whl" || size != 700 {
		t.Fatalf("got %q %d %v", url, size, err)
	}
	if _, _, err := pickWheel(strings.NewReader(`{"urls":[]}`)); err == nil {
		t.Fatal("no wheel should be an error")
	}
}

func TestWheelLibrariesAreFlattenedAndOtherFilesIgnored(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"nvidia/cudnn/lib/libcudnn.so.9": "lib", "nvidia/cudnn/include/cudnn.h": "h", "x.dist-info/METADATA": "m"} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	file := filepath.Join(t.TempDir(), "w.zip")
	os.WriteFile(file, buf.Bytes(), 0o644)
	dir := filepath.Join(t.TempDir(), "out")
	if err := extractZipLibs(file, dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "libcudnn.so.9" {
		t.Fatalf("got %v", entries)
	}
}

func TestAnExistingMarkerMeansNothingIsDownloaded(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(marker(dir), nil, 0o644)
	if err := fetchLibs("cpu", dir, &Setup{}); err != nil { // would fail offline if it tried
		t.Fatalf("got %v", err)
	}
}

func TestStatusEndpointReportsTheSetupAndRecordingsCanBeQueuedMeanwhile(t *testing.T) {
	l := testLab(t)
	l.speech.setup.mu.Lock()
	l.speech.setup.state, l.speech.setup.message, l.speech.setup.done, l.speech.setup.total = "downloading", "Downloading the cpu speech libraries (1 of 1)", 10<<20, 40<<20
	l.speech.setup.mu.Unlock()
	srv := newServer(l, "", "")
	h := srv.routes()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/status", nil))
	var st SetupStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || st.Ready || st.Percent != 25 {
		t.Fatalf("got %+v %v", st, err)
	}

	// A link can be added while the libraries are still arriving, and waits its turn.
	form := strings.NewReader("url=https%3A%2F%2Fexample.invalid%2Fv")
	req := httptest.NewRequest("POST", "/add", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Requested-With", "fetch")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"link":"/queue/job/1"`) {
		t.Fatalf("adding should answer with a toast linking to the job, got %d %s", rec.Code, rec.Body.String())
	}
	if got := len(l.queue()); got != 1 {
		t.Fatalf("the recording should be waiting in the queue, got %d", got)
	}
	if l.speech.Ready() {
		t.Fatal("the speech models are not ready, so nothing may start")
	}
}

func TestClipsAreCutFromADecodedCacheWithoutDecodingAgain(t *testing.T) {
	l := testLab(t)
	id, _ := l.addJob("https://example.invalid/v", "T", "")
	os.MkdirAll(l.jobDir(id), 0o755)
	samples := make([]float32, 16000*10) // ten seconds; sample n holds n/160000
	for i := range samples {
		samples[i] = float32(i) / 160000
	}
	l.savePCM(id, samples)
	// there is no source file, so anything that tried to decode it would fail
	got, err := l.clipSamples(id, 2, 3)
	if err != nil || len(got) != 16000 {
		t.Fatalf("got %d samples, %v", len(got), err)
	}
	if got[0] < 0.19 || got[0] > 0.21 {
		t.Fatalf("the clip should start two seconds in, first sample %v", got[0])
	}
	if clip, _ := l.clipSamples(id, 9.5, 12); len(clip) != 8000 {
		t.Fatalf("a clip past the end is cut short, got %d", len(clip))
	}
}

func TestPagesUpdateByScriptNotByRefreshing(t *testing.T) {
	l := testLab(t)
	l.addJob("https://example.invalid/v", "T", "")
	h := newServer(l, "", "").routes()
	for _, path := range []string{"/", "/queue", "/job/1"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		body := rec.Body.String()
		if strings.Contains(body, "http-equiv") {
			t.Fatalf("%s refreshes the whole page", path)
		}
		if !strings.Contains(body, `data-active="1"`) || !strings.Contains(body, `id="queue-live"`) {
			t.Fatalf("%s should be marked active and have a live queue area", path)
		}
	}
}

func TestEveryPageHasATitleBarAndAGitHubLink(t *testing.T) {
	l := testLab(t)
	srv := newServer(l, "", "")
	h := srv.routes()
	for _, path := range []string{"/", "/queue", "/library", "/browse"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		body := rec.Body.String()
		if !strings.Contains(body, `<header class="bar">`) || !strings.Contains(body, ">Voxcensus</a>") {
			t.Fatalf("%s has no title bar", path)
		}
		if !strings.Contains(body, `<a href="`+srv.repoURL+`">Voxcensus on GitHub</a>`) {
			t.Fatalf("%s has no GitHub link in the footer", path)
		}
	}
	srv.repoURL = ""
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if strings.Contains(rec.Body.String(), "on GitHub") {
		t.Fatal("with no repository address there is no link")
	}
}

func TestPlayListAttributeIsNotMangledByURLEscaping(t *testing.T) {
	l := testLab(t)
	id, _ := l.addJob("https://example.invalid/v", "T", "")
	result, _ := json.Marshal([]JobVoice{{Label: 0, Seconds: 30, Clips: []Span{{0, 5}, {6, 11}}, Embs: [][]float32{{1}, {1}}, Centroid: []float32{1}, Samples: []int{0}}})
	l.db.Exec("update jobs set status='ready', result=? where id=?", string(result), id)
	rec := httptest.NewRecorder()
	newServer(l, "", "").routes().ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/job/%d", id), nil))
	body := rec.Body.String()
	// html/template percent-encodes attributes whose names look like URLs; the list must reach the script intact
	if strings.Contains(body, "%22/job/") || !strings.Contains(body, `data-clips="[&#34;/job/1/clip/0/0.wav&#34;,&#34;/job/1/clip/0/1.wav&#34;]"`) {
		t.Fatalf("the play list is damaged:\n%s", body[strings.Index(body, "playall")-80:strings.Index(body, "playall")+260])
	}
}

func TestNewPagesAndActions(t *testing.T) {
	l := testLab(t)
	h := newServer(l, "", "").routes()
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code, rec.Body.String()
	}
	post := func(path, body string) (int, string) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Requested-With", "fetch")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	for _, p := range []string{"/", "/add", "/queue", "/library"} {
		if code, body := get(p); code != 200 || strings.Contains(body, "Find the voices in") || strings.Contains(body, "tasks-panel") {
			t.Fatalf("%s: %d", p, code)
		}
	}
	if _, body := get("/"); !strings.Contains(body, ">Recordings<") || !strings.Contains(body, `href="/add"`) {
		t.Fatal("menu should offer Recordings and Add")
	}

	// A failed job shows up in the history, with a log page.
	id, _ := l.addJob("https://example.invalid/v", "", "")
	l.failJob(id, fmt.Errorf("boom"))
	if _, body := get("/queue"); !strings.Contains(body, "/queue/job/1") || !strings.Contains(body, "failed") {
		t.Fatalf("history missing: %s", body)
	}
	if code, body := get("/queue/job/1"); code != 200 || !strings.Contains(body, "Failed: boom") || !strings.Contains(body, "Added to the queue") {
		t.Fatalf("item page: %d %s", code, body)
	}
	if code, _ := get("/queue/job/999"); code != 404 {
		t.Fatal("missing item should 404")
	}
	// The failure is announced as a notice with a link.
	if _, items := l.notices(0); len(items) == 0 || items[len(items)-1].Link != "/queue/job/1" {
		t.Fatalf("notice missing: %+v", items)
	}
	if code, body := get("/api/notices?after=latest"); code != 200 || !strings.Contains(body, `"items":[]`) {
		t.Fatalf("notices: %d %s", code, body)
	}

	// Clips of a voice can be moved in bulk to another voice.
	l.db.Exec("insert into voices (name) values ('A'),('B')")
	l.db.Exec("insert into clips (voice_id, file, text, seconds, source, start, end) values (1,'A/1.wav','x',2,'s',0,2),(1,'A/2.wav','y',2,'s',3,5)")
	os.MkdirAll(filepath.Join(l.cfg.VoicesDir, "A"), 0o755)
	os.WriteFile(filepath.Join(l.cfg.VoicesDir, "A", "1.wav"), []byte("x"), 0o644)
	if code, body := get("/voice/A"); code != 200 || !strings.Contains(body, `value="B"`) || !strings.Contains(body, `value="move"`) {
		t.Fatalf("voice page lacks move: %d", code)
	}
	if code, body := post("/voice/A/clips", "ids=1&action=move&to=B"); code != 200 || !strings.Contains(body, "Moved 1 clip to B") || !strings.Contains(body, `tr[data-id=\"1\"]`) {
		t.Fatalf("move: %d %s", code, body)
	}
	var n int
	l.db.QueryRow("select count(*) from clips where voice_id=2").Scan(&n)
	if n != 1 {
		t.Fatalf("clip should now be in B, got %d", n)
	}
	if code, _ := post("/voice/A/clips", "action=move&to=B"); code != 400 {
		t.Fatal("moving nothing should be refused")
	}
}
