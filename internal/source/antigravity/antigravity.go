// Package antigravity reads Antigravity CLI (agy) conversations
// (~/.gemini/antigravity-cli/conversations/<cascade_id>.db).
//
// Each conversation is a SQLite database of undocumented protobuf blobs; see
// CLAUDE.md for the field map. A subagent is its own conversation. Rewinding
// deletes the generations after the rewind point; the store keeps them.
package antigravity

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"

	"github.com/fffelix-huang/tokenfetch/internal/usage"
)

const Provider = "antigravity"

type Source struct {
	// Roots are agy app data dirs (containing conversations/).
	Roots []string
}

// New returns a source over ~/.gemini/antigravity-cli (agy's default app data dir).
func New() *Source {
	home, _ := os.UserHomeDir()
	return &Source{Roots: []string{filepath.Join(home, ".gemini", "antigravity-cli")}}
}

func (s *Source) Name() string { return Provider }

func (s *Source) Files() ([]string, error) {
	var files []string
	for _, root := range s.Roots {
		m, err := filepath.Glob(filepath.Join(root, "conversations", "*.db"))
		if err != nil {
			return nil, err
		}
		files = append(files, m...)
	}
	return files, nil
}

// Companions: agy writes in WAL mode, so new rows may only touch the -wal file.
func (s *Source) Companions(path string) []string { return []string{path + "-wal"} }

// conversation is what one database says about every generation in it.
type conversation struct {
	session, project, branch string
	created                  time.Time
	steps                    map[int64]time.Time // step idx -> created at
}

func (s *Source) ReadFile(path string) ([]usage.Event, int, error) {
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	conv := conversation{session: strings.TrimSuffix(filepath.Base(path), ".db"), steps: map[int64]time.Time{}}
	var traj []byte
	err = db.QueryRow("SELECT data FROM trajectory_metadata_blob LIMIT 1").Scan(&traj)
	if err != nil && err != sql.ErrNoRows {
		return nil, 0, err
	}
	conv.readTrajectory(msg(traj))
	if err := conv.readSteps(db); err != nil {
		return nil, 0, err
	}

	rows, err := db.Query("SELECT data FROM gen_metadata ORDER BY idx")
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var events []usage.Event
	bad := 0
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, 0, err
		}
		ev, ok, err := conv.generation(msg(data))
		switch {
		case err != nil:
			bad++
		case ok:
			events = append(events, ev)
		}
	}
	return events, bad, rows.Err()
}

// readTrajectory: 1 = workspace {1 = file URI, 4 = git branch}, 2 = created
// at, 6 = cascade id, 7 = workspace file URI.
func (c *conversation) readTrajectory(t msg) {
	if !t.valid() {
		return
	}
	if id := t.str(6); id != "" {
		c.session = id
	}
	ws := t.sub(1)
	c.project = fileURIPath(ws.str(1))
	if c.project == "" {
		c.project = fileURIPath(t.str(7))
	}
	c.branch = ws.str(4)
	c.created = timestamp(t.sub(2))
}

// readSteps: steps.metadata field 1 = created at.
func (c *conversation) readSteps(db *sql.DB) error {
	rows, err := db.Query("SELECT idx, metadata FROM steps")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var idx int64
		var meta []byte
		if err := rows.Scan(&idx, &meta); err != nil {
			return err
		}
		if m := msg(meta); m.valid() {
			if ts := timestamp(m.sub(1)); !ts.IsZero() {
				c.steps[idx] = ts
			}
		}
	}
	return rows.Err()
}

// generation decodes one gen_metadata row. Field 1 = generation:
//
//	4  usage {2 input (uncached), 3 output (incl. thinking 9), 4 cache write,
//	         5 cache read, 7 message id, 11 response id, 12 provider message id}
//	19 raw model id (no effort suffix; 21 is the display name)
//	20 repeated {1 key, 2 value}; last_step_index -> steps.idx
//
// ok=false without an error for generations that carry no usage (cancelled
// or failed requests).
func (c *conversation) generation(row msg) (usage.Event, bool, error) {
	if !row.valid() {
		return usage.Event{}, false, fmt.Errorf("undecodable gen_metadata")
	}
	g := row.sub(1)
	u := g.sub(4)
	t := usage.Tokens{
		Input:        int64(u.uint(2)),
		Output:       int64(u.uint(3)),
		CacheWrite5m: int64(u.uint(4)),
		CacheRead:    int64(u.uint(5)),
	}
	if t.Total() == 0 {
		return usage.Event{}, false, nil
	}
	ev := usage.Event{
		Provider:  Provider,
		Model:     g.str(19),
		Project:   c.project,
		Session:   c.session,
		GitBranch: c.branch,
		Tokens:    t,
	}
	for _, f := range []protowire.Number{7, 11, 12} {
		if ev.MessageID = u.str(f); ev.MessageID != "" {
			break
		}
	}
	ev.Timestamp = c.created
	for _, kv := range g.repeated(20) {
		if p := msg(kv); p.str(1) == "last_step_index" {
			if i, err := strconv.ParseInt(p.str(2), 10, 64); err == nil {
				if ts, ok := c.steps[i]; ok {
					ev.Timestamp = ts
				}
			}
		}
	}
	if ev.Model == "" || ev.MessageID == "" || ev.Timestamp.IsZero() {
		return usage.Event{}, false, fmt.Errorf("generation without model, id or time")
	}
	return ev, true, nil
}

// timestamp decodes a google.protobuf.Timestamp {1 seconds, 2 nanos}.
func timestamp(m msg) time.Time {
	sec := m.uint(1)
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(int64(sec), int64(m.uint(2))).UTC()
}

func fileURIPath(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return u.Path
}
