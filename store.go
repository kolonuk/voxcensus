package main

import (
	"database/sql"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "modernc.org/sqlite"
)

func openDB(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		create table if not exists voices (id integer primary key, name text unique, created real);
		create table if not exists clips (
			id integer primary key, voice_id integer, file text, seconds real, text text,
			source text, title text, start real, end real, added real, embedding blob);
		create table if not exists jobs (
			id integer primary key, url text, title text, status text, detail text,
			created real, result text, error text);
		create table if not exists events (id integer primary key, kind text, item_id integer, at real, text text);
		create index if not exists events_item on events (kind, item_id);
		create table if not exists notices (id integer primary key, at real, text text, link text, link_text text, level text);
		create table if not exists tasks (
			id integer primary key, kind text, job_id integer, payload text,
			status text, message text, created real);
	`)
	if err != nil {
		return nil, err
	}
	// Added columns; an existing database already has them, so the errors are ignored.
	for _, stmt := range []string{
		"alter table jobs add column priority integer default 0",
		"alter table jobs add column path text default ''",
		"alter table tasks add column priority integer default 0",
		"alter table jobs add column attempts integer default 0",
		"alter table jobs add column threshold integer default 0",
		"alter table jobs add column started real default 0",
		"alter table jobs add column finished real default 0",
		"alter table tasks add column started real default 0",
		"alter table tasks add column finished real default 0",
		"alter table tasks add column attempts integer default 0",
		// Which recording a library clip came from.
		"alter table clips add column job_id integer default 0",
		"alter table clips add column job_label integer default 0",
		"alter table clips add column job_index integer default -1",
	} {
		_, _ = db.Exec(stmt)
	}
	return db, nil
}

var nameOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.\-]{0,39}$`)

// cleanName returns the name if it is safe to use as a folder name.
func cleanName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	return name, nameOK.MatchString(name)
}

func floatsToBlob(v []float32) []byte {
	b := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func blobToFloats(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}
