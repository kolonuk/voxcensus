package main

import (
	"archive/zip"
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	lab      *Lab
	user     string
	password string
	repoURL  string // shown as a link in the footer
}

func newServer(l *Lab, user, password string) *Server {
	return &Server{lab: l, user: user, password: password, repoURL: env("REPO_URL", "https://github.com/kolonuk/voxcensus")}
}

// page is what every template can read.
type page map[string]any

func (s *Server) render(w http.ResponseWriter, body string, data page) {
	t := template.Must(template.New("layout").Parse(layout))
	template.Must(t.Parse(queuePanel))
	template.Must(t.Parse(historyPanel))
	template.Must(t.Parse(tBrowseFragment))
	template.Must(t.Parse(body))
	q := s.lab.queue()
	data["Queue"], data["QueueLen"], data["Provider"], data["Active"] = q, len(q), s.lab.providerName(), len(q) > 0
	data["RepoURL"] = s.repoURL
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		fmt.Fprintf(w, "<p>page error: %v</p>", err)
	}
}

func (s *Server) message(w http.ResponseWriter, code int, msg string) {
	w.WriteHeader(code)
	s.render(w, tMessage, page{"Message": msg})
}

func (l *Lab) providerName() string {
	if l.speech.Provider() == "cuda" {
		return "GPU"
	}
	return "CPU"
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || s.user == "" {
			next.ServeHTTP(w, r)
			return
		}
		u, p, ok := r.BasicAuth()
		if ok && subtle.ConstantTimeCompare([]byte(u), []byte(s.user)) == 1 &&
			subtle.ConstantTimeCompare([]byte(p), []byte(s.password)) == 1 {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="Voxcensus"`)
		http.Error(w, "Login required", http.StatusUnauthorized)
	})
}

func (s *Server) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	m.HandleFunc("GET /{$}", s.home)
	m.HandleFunc("GET /queue", s.queuePage)
	m.HandleFunc("GET /queue/{kind}/{id}", s.itemPage)
	m.HandleFunc("GET /add", s.addPage)
	m.HandleFunc("GET /api/notices", s.apiNotices)
	m.HandleFunc("POST /voice/{name}/clips", s.voiceClips)
	m.HandleFunc("POST /queue/{kind}/{id}/top", s.queueTop)
	m.HandleFunc("POST /queue/{kind}/{id}/cancel", s.queueCancel)
	m.HandleFunc("GET /browse", s.browse)
	m.HandleFunc("GET /api/status", s.apiStatus)
	m.HandleFunc("POST /add", s.add)
	m.HandleFunc("GET /job/{id}", s.job)
	m.HandleFunc("GET /job/{id}/audio/{name}", s.jobAudio)
	m.HandleFunc("GET /job/{id}/reel/{file}", s.jobReel)
	m.HandleFunc("GET /job/{id}/matches/{label}", s.jobMatches)
	m.HandleFunc("GET /job/{id}/clip/{label}/{file}", s.jobClip)
	m.HandleFunc("POST /job/{id}/assign", s.assign)
	m.HandleFunc("POST /job/{id}/delete", s.jobDelete)
	m.HandleFunc("POST /job/{id}/redetect", s.redetect)
	m.HandleFunc("POST /retry/{kind}/{id}", s.retryItem)
	m.HandleFunc("GET /library", s.library)
	m.HandleFunc("GET /voice/{name}", s.voice)
	m.HandleFunc("GET /voice/{name}/zip", s.voiceZip)
	m.HandleFunc("POST /voice/{name}/delete", s.voiceDelete)
	m.HandleFunc("GET /clip/{file}", s.clipAudio)
	return s.auth(m)
}

// ---- helpers --------------------------------------------------------------

func jobName(j Job) string {
	switch {
	case j.Title != "":
		return j.Title
	case j.URL != "":
		return j.URL
	case j.Path != "":
		return filepath.Base(j.Path)
	}
	return "Uploaded file"
}

// videoLink links to a moment in a video (YouTube only); other web addresses are returned unchanged.
func videoLink(source string, start float64) string {
	u, err := neturl.Parse(source)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if strings.HasSuffix(host, "youtube.com") || host == "youtu.be" {
		q := u.Query()
		q.Set("t", fmt.Sprintf("%ds", int(start)))
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func clockText(sec float64) string {
	s := int(sec)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, (s%3600)/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func percent(x float64) int {
	if x < 0 {
		return 0
	}
	return int(x*100 + 0.5)
}

func class(sim float64) string {
	switch {
	case sim >= 0.7:
		return "good"
	case sim >= 0.5:
		return ""
	}
	return "warn"
}

type ranked struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Class   string `json:"class"`
}

// closest lists the library voices a voice vector most resembles.
func closest(vec []float32, profiles map[string][]float32, n int) []ranked {
	var out []ranked
	for name, p := range profiles {
		sim := cosine(vec, p)
		out = append(out, ranked{Name: name, Percent: percent(sim), Class: class(sim)})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Percent > out[b].Percent })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (s *Server) hostPath(rel string) (string, bool) {
	root, err := filepath.EvalSymlinks(s.lab.cfg.HostRoot)
	if err != nil {
		return "", false
	}
	abs, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Clean("/"+rel)))
	if err != nil {
		return "", false
	}
	if abs != root && !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
		return "", false
	}
	return abs, true
}

var mediaExt = map[string]bool{".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".webm": true, ".m4v": true,
	".wmv": true, ".ts": true, ".mp3": true, ".m4a": true, ".flac": true, ".wav": true, ".ogg": true, ".opus": true, ".aac": true}

// ---- pages ----------------------------------------------------------------

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID                          int64
		Name, Status, Detail, Class string
	}
	var rows []row
	if q, err := s.lab.db.Query("select id from jobs order by id desc limit 15"); err == nil {
		var ids []int64
		for q.Next() {
			var id int64
			if q.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		q.Close()
		for _, id := range ids {
			j, err := s.lab.getJob(id)
			if err != nil {
				continue
			}
			rw := row{ID: j.ID, Name: jobName(j), Status: j.Status, Detail: j.Detail}
			switch j.Status {
			case "ready":
				rw.Class = "good"
			case "failed":
				rw.Class, rw.Detail = "bad", j.Err
			case "cancelled":
				rw.Class = "warn"
			}
			if len(rw.Detail) > 90 {
				rw.Detail = rw.Detail[:90]
			}
			rows = append(rows, rw)
		}
	}
	s.render(w, tRecordings, page{"Jobs": rows})
}

// ---- toasts and actions ------------------------------------------------------

// reply answers an action: JSON for a background request, a redirect or error page otherwise.
type toast struct {
	Text     string `json:"text"`
	Link     string `json:"link,omitempty"`
	LinkText string `json:"linkText,omitempty"`
	Level    string `json:"level,omitempty"`
}

type answer struct {
	Toast    *toast   `json:"toast,omitempty"`
	Reset    bool     `json:"reset,omitempty"`
	Remove   []string `json:"remove,omitempty"`
	Redirect string   `json:"redirect,omitempty"`
}

func wantsJSON(r *http.Request) bool { return r.Header.Get("X-Requested-With") == "fetch" }

func (s *Server) reply(w http.ResponseWriter, r *http.Request, code int, a answer, fallback string) {
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(a)
		return
	}
	if code >= 400 && a.Toast != nil {
		s.message(w, code, a.Toast.Text)
		return
	}
	if a.Redirect != "" {
		fallback = a.Redirect
	}
	http.Redirect(w, r, fallback, http.StatusSeeOther)
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, code int, msg string) {
	s.reply(w, r, code, answer{Toast: &toast{Text: msg, Level: "bad"}}, backTo(r))
}

func queued(link, what string) answer {
	return answer{Toast: &toast{Text: what, Link: link, LinkText: "View in the queue", Level: "good"}}
}

func (s *Server) queuePage(w http.ResponseWriter, r *http.Request) {
	s.render(w, tQueue, page{"History": s.lab.history(60)})
}

// itemPage shows one job or task and its log.
func (s *Server) itemPage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	kind := r.PathValue("kind")
	it, ok := s.lab.item(kind, id)
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	related := fmt.Sprintf("/job/%d", it.JobID)
	if kind == "job" {
		related = fmt.Sprintf("/job/%d", it.ID)
	}
	s.render(w, tItem, page{"Item": it, "Events": s.lab.events(kind, id), "Related": related})
}

func (s *Server) apiNotices(w http.ResponseWriter, r *http.Request) {
	var after int64
	if v := r.URL.Query().Get("after"); v == "latest" {
		_ = s.lab.db.QueryRow("select coalesce(max(id),0) from notices").Scan(&after)
	} else {
		after, _ = strconv.ParseInt(v, 10, 64)
	}
	latest, items := s.lab.notices(after)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"latest": latest, "items": items})
}

func (s *Server) queueTop(w http.ResponseWriter, r *http.Request) {
	if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil {
		s.lab.moveToFront(r.PathValue("kind"), id)
	}
	s.reply(w, r, 200, answer{Toast: &toast{Text: "Moved to the front of the queue"}}, "/queue")
}

func (s *Server) queueCancel(w http.ResponseWriter, r *http.Request) {
	if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil {
		s.lab.cancel(r.PathValue("kind"), id)
	}
	s.reply(w, r, 200, answer{Toast: &toast{Text: "Cancelled", Level: "warn"}}, "/queue")
}

func backTo(r *http.Request) string {
	if ref := r.Referer(); ref != "" {
		if u, err := neturl.Parse(ref); err == nil && u.Path != "" {
			return u.Path
		}
	}
	return "/queue"
}

func (s *Server) addPage(w http.ResponseWriter, r *http.Request) { s.render(w, tAdd, page{}) }

func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	abs, ok := s.hostPath(rel)
	if !ok {
		s.message(w, 404, "That folder is not available.")
		return
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		s.message(w, 404, "That folder cannot be read.")
		return
	}
	type item struct{ Name, Path, RawPath, Size string }
	var dirs, files []item
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.ToSlash(filepath.Join("/", rel, e.Name()))
		st, err := os.Stat(filepath.Join(abs, e.Name()))
		if err != nil {
			continue
		}
		if st.IsDir() {
			dirs = append(dirs, item{Name: e.Name(), Path: neturl.QueryEscape(p)})
		} else if mediaExt[strings.ToLower(filepath.Ext(e.Name()))] {
			files = append(files, item{Name: e.Name(), RawPath: p, Size: fmt.Sprintf("%.0f MB", float64(st.Size())/1e6)})
		}
	}
	up := ""
	if filepath.Clean("/"+rel) != "/" {
		up = neturl.QueryEscape(filepath.ToSlash(filepath.Dir(filepath.Clean("/" + rel))))
	}
	s.browsed(w, r, page{"Where": filepath.ToSlash(filepath.Join("/", rel)), "Up": up, "Dirs": dirs, "Files": files})
}

// browsed renders a folder, as a fragment when requested.
func (s *Server) browsed(w http.ResponseWriter, r *http.Request, data page) {
	if r.URL.Query().Get("fragment") != "" {
		t := template.Must(template.New("browse").Parse(tBrowseFragment))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = t.ExecuteTemplate(w, "browse", data)
		return
	}
	s.render(w, tBrowse, data)
}

func (s *Server) add(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<30)
	if err := r.ParseMultipartForm(32 << 20); err != nil && err != http.ErrNotMultipart {
		s.fail(w, r, 400, "That upload could not be read.")
		return
	}
	added := func(id int64, name string) {
		a := queued(fmt.Sprintf("/queue/job/%d", id), "Added: "+truncate(name, 60))
		a.Reset = true
		s.reply(w, r, 200, a, "/queue")
	}
	if rel := r.FormValue("hostpath"); rel != "" {
		abs, ok := s.hostPath(rel)
		if st, err := os.Stat(abs); !ok || err != nil || st.IsDir() || !mediaExt[strings.ToLower(filepath.Ext(abs))] {
			s.fail(w, r, 400, "That file is not available.")
			return
		}
		id, err := s.lab.addJob("", filepath.Base(abs), abs)
		if err != nil {
			s.fail(w, r, 500, err.Error())
			return
		}
		added(id, filepath.Base(abs))
		return
	}
	if file, header, err := r.FormFile("file"); err == nil {
		defer file.Close()
		id, err := s.lab.addJobWith("", header.Filename, "", "uploading")
		if err != nil {
			s.fail(w, r, 500, err.Error())
			return
		}
		dir := s.lab.jobDir(id)
		_ = os.MkdirAll(dir, 0o755)
		ext := strings.ToLower(filepath.Ext(header.Filename))
		if len(ext) > 8 || !regexp.MustCompile(`^\.[a-z0-9]*$`).MatchString(ext) {
			ext = ".bin"
		}
		out, err := os.Create(filepath.Join(dir, "source"+ext))
		if err == nil {
			_, err = io.Copy(out, file)
			out.Close()
		}
		if err != nil {
			s.lab.failJob(id, err)
			s.fail(w, r, 500, err.Error())
			return
		}
		s.lab.setJob(id, "queued", "Waiting its turn")
		added(id, header.Filename)
		return
	}
	url := strings.TrimSpace(r.FormValue("url"))
	if !regexp.MustCompile(`^https?://`).MatchString(url) {
		s.fail(w, r, 400, "Paste a link starting with http:// or https://, choose a file, or pick one on the server.")
		return
	}
	id, err := s.lab.addJob(url, "", "")
	if err != nil {
		s.fail(w, r, 500, err.Error())
		return
	}
	added(id, url)
}

func jobID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	j, err := s.lab.getJob(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data := page{"ID": j.ID, "Name": jobName(j), "Status": j.Status, "Detail": j.Detail, "Error": j.Err}
	if j.URL != "" {
		data["Link"] = videoLink(j.URL, 0)
	}
	switch j.Status {
	case "queued", "running":
		data["Waiting"] = j.Status == "queued"
		for i, q := range s.lab.queue() {
			if q.Kind == "job" && q.ID == id {
				data["Position"] = i
			}
		}
		s.render(w, tRunning, data)
		return
	case "failed", "cancelled":
		if j.Status == "cancelled" {
			data["Error"] = "This recording was cancelled."
		}
		s.render(w, tFailed, data)
		return
	}
	var voices []JobVoice
	_ = json.Unmarshal([]byte(j.Result), &voices)
	s.lab.linkOldClips(id)
	filed := s.lab.filedFrom(id)
	profiles := s.lab.libraryProfiles()
	type clip struct {
		Index       int
		Length, At  string
		Best, Added string
		BestPercent int
		Link        string
	}
	type sample struct{ File, Length string }
	type vview struct {
		Label, Number, AddedCount int
		Length, ReelLength        string
		Preselect                 string
		Closest                   []ranked
		More                      bool
		LibraryCount              int
		PlayList                  string
		Clips                     []clip
		Samples                   []sample
	}
	var views []vview
	for _, v := range voices {
		vv := vview{Label: v.Label, Number: v.Label + 1, Length: lengthText(v.Seconds), ReelLength: lengthText(reelSeconds(v.Clips))}
		vv.Closest = closest(v.Centroid, profiles, 3)
		vv.LibraryCount, vv.More = len(profiles), len(profiles) > 3
		if len(vv.Closest) > 0 && float64(vv.Closest[0].Percent)/100 >= matchSim {
			vv.Preselect = vv.Closest[0].Name
		}
		for i, c := range v.Clips {
			cv := clip{Index: i, Length: lengthText(c.Len()), At: "at " + clockText(c.Start), Added: filedIn(filed, c)}
			if cv.Added != "" {
				vv.AddedCount++
			}
			if i < len(v.Embs) {
				if top := closest(v.Embs[i], profiles, 1); len(top) > 0 {
					cv.Best, cv.BestPercent = top[0].Name, top[0].Percent
				}
			}
			if j.URL != "" {
				cv.Link = videoLink(j.URL, c.Start)
			}
			vv.Clips = append(vv.Clips, cv)
		}
		for k, ci := range v.Samples {
			vv.Samples = append(vv.Samples, sample{fmt.Sprintf("v%d_s%d.wav", v.Label, k), lengthText(v.Clips[ci].Len())})
		}
		urls := make([]string, len(v.Clips))
		for i := range v.Clips {
			urls[i] = fmt.Sprintf("/job/%d/clip/%d/%d.wav", id, v.Label, i)
		}
		pl, _ := json.Marshal(urls)
		vv.PlayList = string(pl)
		views = append(views, vv)
	}
	var names []string
	if q, err := s.lab.db.Query("select name from voices order by name"); err == nil {
		for q.Next() {
			var n string
			if q.Scan(&n) == nil {
				names = append(names, n)
			}
		}
		q.Close()
	}
	data["Voices"], data["Names"] = views, names
	data["Cutoff"] = int(s.lab.cutoff(j)*100 + 0.5)
	s.render(w, tReady, data)
}

var sampleName = regexp.MustCompile(`^v\d+_s\d+\.wav$`)

func (s *Server) jobAudio(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(r)
	name := r.PathValue("name")
	if !ok || !sampleName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	serveWav(w, r, filepath.Join(s.lab.jobDir(id), name))
}

func serveWav(w http.ResponseWriter, r *http.Request, path string) {
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, filepath.Base(path), st.ModTime(), f)
}

func (s *Server) jobVoice(r *http.Request, label int) (*JobVoice, int64, bool) {
	id, ok := jobID(r)
	if !ok {
		return nil, 0, false
	}
	j, err := s.lab.getJob(id)
	if err != nil || j.Result == "" {
		return nil, 0, false
	}
	var voices []JobVoice
	_ = json.Unmarshal([]byte(j.Result), &voices)
	for i := range voices {
		if voices[i].Label == label {
			return &voices[i], id, true
		}
	}
	return nil, 0, false
}

// reelClips picks clips spread through the recording, up to about a minute.
func reelClips(clips []Span) []Span {
	const target = 60.0
	if total(clips) <= target {
		return clips
	}
	step := total(clips) / target
	var out []Span
	var sum float64
	for i := 0; i < len(clips) && sum < target; i += int(step + 0.5) {
		out = append(out, clips[i])
		sum += clips[i].Len() + 0.5
	}
	return out
}

func reelSeconds(clips []Span) float64 {
	var t float64
	for _, c := range reelClips(clips) {
		t += c.Len() + 0.5
	}
	return t
}

func (s *Server) jobReel(w http.ResponseWriter, r *http.Request) {
	label, err := strconv.Atoi(strings.TrimSuffix(r.PathValue("file"), ".wav"))
	v, id, ok := s.jobVoice(r, label)
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	var reel []float32
	gap := make([]float32, 8000)
	for _, c := range reelClips(v.Clips) {
		part, err := s.lab.clipSamples(id, c.Start, c.End)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		reel = append(append(reel, part...), gap...)
	}
	serveBytes(w, r, fmt.Sprintf("reel%d.wav", label), wavBytes(reel, 16000))
}

// serveBytes serves audio from memory with range support.
func serveBytes(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func (s *Server) jobClip(w http.ResponseWriter, r *http.Request) {
	label, err1 := strconv.Atoi(r.PathValue("label"))
	idx, err2 := strconv.Atoi(strings.TrimSuffix(r.PathValue("file"), ".wav"))
	v, id, ok := s.jobVoice(r, label)
	if err1 != nil || err2 != nil || !ok || idx < 0 || idx >= len(v.Clips) {
		http.NotFound(w, r)
		return
	}
	c := v.Clips[idx]
	part, err := s.lab.clipSamples(id, c.Start, c.End)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	serveBytes(w, r, fmt.Sprintf("c%d_%d.wav", label, idx), wavBytes(part, 16000))
}

func (s *Server) assign(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	label, _ := strconv.Atoi(r.FormValue("label"))
	existing := r.FormValue("existing")
	name := existing
	if name == "" {
		name = r.FormValue("new_name")
	}
	name, valid := cleanName(name)
	var clips []int
	for _, c := range r.Form["clips"] {
		if n, err := strconv.Atoi(c); err == nil {
			clips = append(clips, n)
		}
	}
	// Optionally keep only clips close enough to the chosen library voice.
	if minSim, err := strconv.Atoi(r.FormValue("min_sim")); err == nil && existing != "" {
		if profile, ok := s.lab.libraryProfiles()[existing]; ok {
			if v, _, found := s.jobVoice(r, label); found {
				var kept []int
				for _, i := range clips {
					if i >= 0 && i < len(v.Embs) && cosine(v.Embs[i], profile) >= float64(minSim)/100 {
						kept = append(kept, i)
					}
				}
				clips = kept
			}
		}
	}
	if !valid || len(clips) == 0 {
		s.fail(w, r, 400, "Choose a voice, or type a new name using letters, digits, spaces, dashes or dots, and keep at least one clip (with a minimum match, none may have been close enough).")
		return
	}
	tid, err := s.lab.queueTask("assign", id, assignPayload{Label: label, Name: name, Clips: clips})
	if err != nil {
		s.fail(w, r, 500, err.Error())
		return
	}
	s.lab.logf("task", tid, "Queued: add %s to %s", plural(len(clips), "clip"), name)
	s.reply(w, r, 200, queued(fmt.Sprintf("/queue/task/%d", tid), fmt.Sprintf("Adding %s to %s", plural(len(clips), "clip"), name)), fmt.Sprintf("/job/%d", id))
}

func (s *Server) jobDelete(w http.ResponseWriter, r *http.Request) {
	if id, ok := jobID(r); ok {
		_ = os.RemoveAll(s.lab.jobDir(id))
		_, _ = s.lab.db.Exec("delete from jobs where id=?", id)
		s.lab.notify("Recording removed", "", "", "")
	}
	s.reply(w, r, 200, answer{Redirect: "/"}, "/")
}

func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	type v struct {
		Name, Length string
		Clips        int
	}
	var out []v
	if q, err := s.lab.db.Query("select v.name, count(c.id), coalesce(sum(c.seconds),0) from voices v left join clips c on c.voice_id=v.id group by v.id order by v.name"); err == nil {
		for q.Next() {
			var x v
			var sec float64
			if q.Scan(&x.Name, &x.Clips, &sec) == nil {
				x.Length = lengthText(sec)
				out = append(out, x)
			}
		}
		q.Close()
	}
	s.render(w, tLibrary, page{"Voices": out})
}

func (s *Server) voiceID(name string) (int64, bool) {
	var id int64
	if _, ok := cleanName(name); !ok {
		return 0, false
	}
	return id, s.lab.db.QueryRow("select id from voices where name=?", name).Scan(&id) == nil
}

func (s *Server) voice(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	vid, ok := s.voiceID(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	profiles := s.lab.libraryProfiles()
	type c struct {
		ID                         int64
		Text, Length, Source, Link string
		Percent, OtherPercent      int
		Class, Other               string
	}
	var clips []c
	var sum float64
	q, err := s.lab.db.Query("select id, text, seconds, coalesce(nullif(title,''), source), source, start, embedding from clips where voice_id=? order by id", vid)
	if err == nil {
		for q.Next() {
			var x c
			var sec, start float64
			var src string
			var b []byte
			if q.Scan(&x.ID, &x.Text, &sec, &x.Source, &src, &start, &b) != nil {
				continue
			}
			x.Length, sum = lengthText(sec), sum+sec
			if len(x.Source) > 60 {
				x.Source = x.Source[:60]
			}
			x.Link = videoLink(src, start)
			if x.Link != "" {
				x.Source += " at " + clockText(start)
			}
			if len(b) > 0 {
				emb := blobToFloats(b)
				own := cosine(emb, profiles[name])
				x.Percent, x.Class = percent(own), class(own)
				for other, p := range profiles {
					if other == name {
						continue
					}
					if sim := cosine(emb, p); sim >= matchSim && sim > own+0.05 && percent(sim) > x.OtherPercent {
						x.Other, x.OtherPercent = other, percent(sim)
					}
				}
			}
			clips = append(clips, x)
		}
		q.Close()
	}
	urls := make([]string, len(clips))
	for i, c := range clips {
		urls[i] = fmt.Sprintf("/clip/%d.wav", c.ID)
	}
	pl, _ := json.Marshal(urls)
	var others []string
	if q, err := s.lab.db.Query("select name from voices where name != ?", name); err == nil {
		for q.Next() {
			var n string
			if q.Scan(&n) == nil {
				others = append(others, n)
			}
		}
		q.Close()
	}
	sort.Strings(others)
	s.render(w, tVoice, page{"Name": name, "Clips": clips, "Length": lengthText(sum), "PlayList": string(pl), "Others": others})
}

func (s *Server) voiceZip(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	vid, ok := s.voiceID(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"`, name))
	zw := zip.NewWriter(w)
	defer zw.Close()
	q, err := s.lab.db.Query("select file from clips where voice_id=?", vid)
	if err != nil {
		return
	}
	var files []string
	for q.Next() {
		var f string
		if q.Scan(&f) == nil {
			files = append(files, f)
		}
	}
	q.Close()
	for _, f := range files {
		for _, p := range []string{f, strings.TrimSuffix(f, ".wav") + ".txt"} {
			if data, err := os.ReadFile(filepath.Join(s.lab.cfg.VoicesDir, p)); err == nil {
				if fw, err := zw.Create(filepath.Base(p)); err == nil {
					fw.Write(data)
				}
			}
		}
	}
}

func (s *Server) voiceDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if vid, ok := s.voiceID(name); ok {
		_ = os.RemoveAll(filepath.Join(s.lab.cfg.VoicesDir, name))
		_, _ = s.lab.db.Exec("delete from clips where voice_id=?", vid)
		_, _ = s.lab.db.Exec("delete from voices where id=?", vid)
	}
	s.lab.notify("Voice deleted: "+name, "", "", "")
	s.reply(w, r, 200, answer{Redirect: "/library"}, "/library")
}

var clipFile = regexp.MustCompile(`^(\d+)\.wav$`)

func (s *Server) clipPath(id int64) (string, bool) {
	var file string
	if s.lab.db.QueryRow("select file from clips where id=?", id).Scan(&file) != nil {
		return "", false
	}
	full := filepath.Clean(filepath.Join(s.lab.cfg.VoicesDir, file))
	if !strings.HasPrefix(full, filepath.Clean(s.lab.cfg.VoicesDir)+string(os.PathSeparator)) {
		return "", false
	}
	return full, true
}

func (s *Server) clipAudio(w http.ResponseWriter, r *http.Request) {
	m := clipFile.FindStringSubmatch(r.PathValue("file"))
	if m == nil {
		http.NotFound(w, r)
		return
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	path, ok := s.clipPath(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	serveWav(w, r, path)
}

// voiceClips moves or deletes the ticked clips of a library voice.
func (s *Server) voiceClips(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := s.voiceID(name); !ok {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	var ids []int64
	for _, v := range r.Form["ids"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		s.fail(w, r, 400, "Tick the clips first.")
		return
	}
	action := r.FormValue("action")
	var to string
	var toID int64
	if action == "move" {
		var okName, okVoice bool
		to, okName = cleanName(r.FormValue("to"))
		toID, okVoice = s.voiceID(to)
		if okVoice {
			// Use the stored name, not the submitted text, to build paths.
			okVoice = s.lab.db.QueryRow("select name from voices where id=?", toID).Scan(&to) == nil
		}
		if !okName || !okVoice || to == name {
			s.fail(w, r, 400, "Choose the voice to move the clips to.")
			return
		}
	} else if action != "delete" {
		s.fail(w, r, 400, "Unknown action.")
		return
	}
	var done []string
	failed := 0
	for _, id := range ids {
		var owner string
		if s.lab.db.QueryRow("select v.name from clips c join voices v on v.id=c.voice_id where c.id=?", id).Scan(&owner) != nil || owner != name {
			continue
		}
		path, ok := s.clipPath(id)
		if action == "delete" {
			if ok {
				_ = os.Remove(path)
				_ = os.Remove(strings.TrimSuffix(path, ".wav") + ".txt")
			}
			_, _ = s.lab.db.Exec("delete from clips where id=?", id)
		} else {
			if !ok {
				failed++
				continue
			}
			dest := filepath.Join(s.lab.cfg.VoicesDir, to, filepath.Base(path))
			if !strings.HasPrefix(dest, filepath.Clean(s.lab.cfg.VoicesDir)+string(os.PathSeparator)) {
				failed++
				continue
			}
			_ = os.MkdirAll(filepath.Dir(dest), 0o755)
			if err := os.Rename(path, dest); err != nil {
				failed++
				continue
			}
			_ = os.Rename(strings.TrimSuffix(path, ".wav")+".txt", strings.TrimSuffix(dest, ".wav")+".txt")
			_, _ = s.lab.db.Exec("update clips set voice_id=?, file=? where id=?", toID, to+"/"+filepath.Base(dest), id)
		}
		done = append(done, fmt.Sprintf(`tr[data-id="%d"]`, id))
	}
	a := answer{Remove: done}
	switch {
	case action == "delete":
		a.Toast = &toast{Text: fmt.Sprintf("Deleted %s", plural(len(done), "clip")), Level: "warn"}
	case len(done) > 0:
		a.Toast = &toast{Text: fmt.Sprintf("Moved %s to %s", plural(len(done), "clip"), to), Link: "/voice/" + neturl.PathEscape(to), LinkText: "Open " + to, Level: "good"}
	}
	if failed > 0 {
		a.Toast = &toast{Text: fmt.Sprintf("%s could not be moved", plural(failed, "clip")), Level: "bad"}
	}
	if a.Toast == nil {
		a.Toast = &toast{Text: "Nothing changed"}
	}
	s.reply(w, r, 200, a, "/voice/"+neturl.PathEscape(name))
}

func (s *Server) retryItem(w http.ResponseWriter, r *http.Request) {
	if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil {
		s.lab.retry(r.PathValue("kind"), id)
		s.reply(w, r, 200, queued(fmt.Sprintf("/queue/%s/%d", r.PathValue("kind"), id), "Queued again"), backTo(r))
		return
	}
	http.NotFound(w, r)
}

// jobMatches lists every library voice a detected voice resembles, most alike first.
func (s *Server) jobMatches(w http.ResponseWriter, r *http.Request) {
	label, err := strconv.Atoi(r.PathValue("label"))
	v, _, ok := s.jobVoice(r, label)
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(closest(v.Centroid, s.lab.libraryProfiles(), 1<<30))
}

// apiStatus reports whether the speech models are ready, and download progress.
func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.lab.speech.Status())
}

// redetect finds a recording's voices again with a new cutoff.
func (s *Server) redetect(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	cutoff, err := strconv.Atoi(r.FormValue("cutoff"))
	if err != nil {
		s.message(w, 400, "Enter the cutoff as a whole number of percent.")
		return
	}
	if step, err := strconv.Atoi(r.FormValue("step")); err == nil {
		cutoff += step
		if cutoff < minCutoff {
			cutoff = minCutoff
		}
		if cutoff > maxCutoff {
			cutoff = maxCutoff
		}
	}
	if err := s.lab.redetect(id, cutoff); err != nil {
		s.fail(w, r, 400, err.Error())
		return
	}
	s.reply(w, r, 200, queued(fmt.Sprintf("/queue/job/%d", id), fmt.Sprintf("Finding the voices again at %d%%", cutoff)), fmt.Sprintf("/job/%d", id))
}
