package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"runtime/debug"
	"sort"
)

// The queue, history, per-item logs and notices shown on the queue page and in toasts.

// QueueItem is one job or task, waiting, running or finished.
type QueueItem struct {
	Kind     string // "job" or "task"
	ID       int64
	JobID    int64
	Title    string // the recording
	Type     string // what is being done to it
	Status   string // queued, running, ready, done, failed, cancelled
	Detail   string
	Priority int
	Created  float64
	Started  float64
	Finished float64
	Link     string // the page for this item, with its log
}

func (q QueueItem) Active() bool { return q.Status == "queued" || q.Status == "running" }

const itemTitle = `coalesce(nullif(j.title,''), nullif(j.url,''), nullif(j.path,''), 'Uploaded file')`

// items lists jobs and tasks whose status is one of statuses, as QueueItems.
func (l *Lab) items(where string, args ...any) []QueueItem {
	var out []QueueItem
	jobs, err := l.db.Query(`select j.id, `+itemTitle+`, j.status, coalesce(j.detail,''), coalesce(j.error,''),
		coalesce(j.priority,0), j.created, coalesce(j.started,0), coalesce(j.finished,0), coalesce(j.threshold,0)
		from jobs j where j.status in `+where, args...)
	if err == nil {
		for jobs.Next() {
			it := QueueItem{Kind: "job", Type: "Find the voices"}
			var errText string
			var cutoff int
			if jobs.Scan(&it.ID, &it.Title, &it.Status, &it.Detail, &errText, &it.Priority, &it.Created, &it.Started, &it.Finished, &cutoff) == nil {
				it.JobID, it.Link = it.ID, fmt.Sprintf("/queue/job/%d", it.ID)
				if cutoff > 0 {
					it.Type = fmt.Sprintf("Find the voices (cutoff %d%%)", cutoff)
				}
				if it.Status == "failed" && errText != "" {
					it.Detail = errText
				}
				out = append(out, it)
			}
		}
		jobs.Close()
	}
	tasks, err := l.db.Query(`select t.id, t.job_id, t.payload, t.status, coalesce(t.message,''), coalesce(t.priority,0), t.created,
		coalesce(t.started,0), coalesce(t.finished,0), `+itemTitle+`
		from tasks t join jobs j on j.id = t.job_id where t.status in `+where, args...)
	if err == nil {
		for tasks.Next() {
			it := QueueItem{Kind: "task"}
			var payload string
			if tasks.Scan(&it.ID, &it.JobID, &payload, &it.Status, &it.Detail, &it.Priority, &it.Created, &it.Started, &it.Finished, &it.Title) == nil {
				var p assignPayload
				_ = json.Unmarshal([]byte(payload), &p)
				it.Type = fmt.Sprintf("Add %s to %s", plural(len(p.Clips), "clip"), p.Name)
				it.Link = fmt.Sprintf("/queue/task/%d", it.ID)
				out = append(out, it)
			}
		}
		tasks.Close()
	}
	return out
}

// queue lists what is running and waiting, in the order it will be done.
func (l *Lab) queue() []QueueItem {
	items := l.items("('queued','running')")
	sort.SliceStable(items, func(a, b int) bool {
		ra, rb := items[a].Status == "running", items[b].Status == "running"
		if ra != rb {
			return ra
		}
		if items[a].Priority != items[b].Priority {
			return items[a].Priority > items[b].Priority
		}
		return items[a].Created < items[b].Created
	})
	return items
}

// history lists finished work, newest first.
func (l *Lab) history(limit int) []QueueItem {
	items := l.items("('ready','done','failed','cancelled')")
	when := func(i QueueItem) float64 {
		if i.Finished > 0 {
			return i.Finished
		}
		return i.Created
	}
	sort.SliceStable(items, func(a, b int) bool { return when(items[a]) > when(items[b]) })
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

// item finds one job or task for its page.
func (l *Lab) item(kind string, id int64) (QueueItem, bool) {
	for _, it := range l.items("('queued','running','ready','done','failed','cancelled','uploading')") {
		if it.Kind == kind && it.ID == id {
			return it, true
		}
	}
	return QueueItem{}, false
}

// ---- the log of each job or task -------------------------------------------

type Event struct {
	At   float64
	Text string
}

// logf records a step of a job or task, for its page, and in the container log.
func (l *Lab) logf(kind string, id int64, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	_, _ = l.db.Exec("insert into events (kind, item_id, at, text) values (?,?,?,?)", kind, id, now(), text)
	log.Printf("%s %d: %s", kind, id, text)
}

func (l *Lab) events(kind string, id int64) []Event {
	var out []Event
	rows, err := l.db.Query("select at, text from events where kind=? and item_id=? order by id", kind, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		if rows.Scan(&e.At, &e.Text) == nil {
			out = append(out, e)
		}
	}
	return out
}

// ---- notices: finished work, for toasts on any open page ---------------------

type Notice struct {
	ID       int64  `json:"id"`
	Text     string `json:"text"`
	Link     string `json:"link,omitempty"`
	LinkText string `json:"linkText,omitempty"`
	Level    string `json:"level,omitempty"`
}

func (l *Lab) notify(text, link, linkText, level string) {
	_, _ = l.db.Exec("insert into notices (at, text, link, link_text, level) values (?,?,?,?,?)", now(), text, link, linkText, level)
}

// notices returns the notices after the given id, and the newest id.
func (l *Lab) notices(after int64) (int64, []Notice) {
	var latest sql.NullInt64
	_ = l.db.QueryRow("select max(id) from notices").Scan(&latest)
	out := []Notice{}
	rows, err := l.db.Query("select id, text, coalesce(link,''), coalesce(link_text,''), coalesce(level,'') from notices where id > ? order by id limit 20", after)
	if err == nil {
		for rows.Next() {
			var n Notice
			if rows.Scan(&n.ID, &n.Text, &n.Link, &n.LinkText, &n.Level) == nil {
				out = append(out, n)
			}
		}
		rows.Close()
	}
	return latest.Int64, out
}

// safely runs work and turns a panic in it into an error.
func safely(work func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v\n%s", r, debug.Stack())
		}
	}()
	return work()
}

// plural formats a count with its noun: "1 clip", "3 clips".
func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
