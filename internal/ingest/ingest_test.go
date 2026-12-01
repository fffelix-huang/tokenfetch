package ingest

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fffelix-huang/tokenfetch/internal/report"
	"github.com/fffelix-huang/tokenfetch/internal/source/antigravity"
	"github.com/fffelix-huang/tokenfetch/internal/source/antigravity/agytest"
	"github.com/fffelix-huang/tokenfetch/internal/source/claudecode"
	"github.com/fffelix-huang/tokenfetch/internal/source/codex"
	"github.com/fffelix-huang/tokenfetch/internal/store"
	"github.com/fffelix-huang/tokenfetch/internal/usage"
)

const (
	partial = `{"type":"assistant","timestamp":"2026-09-16T14:58:33Z","sessionId":"s1","cwd":"/p","message":{"id":"msg_1","model":"claude-opus-5","usage":{"input_tokens":2,"output_tokens":5}}}`
	final   = `{"type":"assistant","timestamp":"2026-09-16T14:58:35Z","sessionId":"s1","cwd":"/p","message":{"id":"msg_1","model":"claude-opus-5","usage":{"input_tokens":2,"output_tokens":300}}}`
	other   = `{"type":"assistant","timestamp":"2026-09-16T16:10:00Z","sessionId":"s2","cwd":"/q","message":{"id":"msg_2","model":"claude-opus-5","usage":{"input_tokens":10,"output_tokens":10}}}`
)

func setup(t *testing.T) (*store.Store, []usage.Source, string) {
	t.Helper()
	root := t.TempDir()
	log := filepath.Join(root, "projects", "-p", "s1.jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(log), 0o755))
	st, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	require.NoError(t, err)
	t.Cleanup(func() { st.Close() })
	return st, []usage.Source{&claudecode.Source{Roots: []string{root}}}, log
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	require.NoError(t, err)
	defer f.Close()
	_, err = f.WriteString(s)
	require.NoError(t, err)
}

func build(t *testing.T, st *store.Store, loc *time.Location) *report.Report {
	t.Helper()
	rng, _ := report.NewRange("all", time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC))
	rep, err := report.Build(st, rng, loc)
	require.NoError(t, err)
	return rep
}

func TestIncrementalDedup(t *testing.T) {
	st, srcs, log := setup(t)

	// Unterminated line must not be consumed yet.
	appendTo(t, log, partial+"\n"+final[:40])
	_, err := Run(st, srcs)
	require.NoError(t, err)
	rep := build(t, st, time.UTC)
	require.EqualValues(t, 5, rep.Tokens.Output, "after partial write")
	require.EqualValues(t, 1, rep.Messages, "after partial write")

	appendTo(t, log, final[40:]+"\n"+other+"\n")
	stats, err := Run(st, srcs)
	require.NoError(t, err)
	assert.EqualValues(t, 2, stats.Events, "second run should parse only appended lines")
	rep = build(t, st, time.UTC)
	assert.EqualValues(t, 310, rep.Tokens.Output)
	assert.EqualValues(t, 2, rep.Messages)
	assert.EqualValues(t, 2, rep.Sessions)

	// Unchanged file: nothing rescanned.
	stats, _ = Run(st, srcs)
	assert.Zero(t, stats.FilesScanned, "unchanged file rescanned")
}

func TestHalfHourTimezoneBuckets(t *testing.T) {
	st, srcs, log := setup(t)
	appendTo(t, log, final+"\n"+other+"\n")
	_, err := Run(st, srcs)
	require.NoError(t, err)
	ist := time.FixedZone("IST", 5*3600+30*60)
	rep := build(t, st, ist)
	// 14:58Z = 20:28 IST, 16:10Z = 21:40 IST
	assert.EqualValues(t, 302, rep.HourOfDay[20].Total)
	assert.EqualValues(t, 20, rep.HourOfDay[21].Total)
	assert.EqualValues(t, 20, rep.PeakHour)
	// 2026-09-16 is a Wednesday.
	assert.EqualValues(t, 302, rep.Heatmap[2][20].Total, "heatmap Wed 20h")
}

// Codex logs the model and cwd once per turn; a record appended after an
// incremental run must still get them from the already-ingested prefix.
func TestContextReplayAcrossRuns(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "sessions", "2026", "09", "16", "rollout.jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(log), 0o755))
	st, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	require.NoError(t, err)
	t.Cleanup(func() { st.Close() })
	srcs := []usage.Source{&codex.Source{Roots: []string{root}}}

	appendTo(t, log, `{"timestamp":"2026-09-16T14:00:00Z","type":"session_meta","payload":{"id":"s1","cwd":"/p","git":{"branch":"main"}}}`+"\n"+
		`{"timestamp":"2026-09-16T14:00:01Z","type":"turn_context","payload":{"turn_id":"t1","model":"gpt-6-luna"}}`+"\n"+
		`{"timestamp":"2026-09-16T14:00:02Z","type":"token_usage_record","payload":{"response_id":"r1","turn_id":"t1","usage":{"input_tokens":100,"cached_input_tokens":40,"output_tokens":10,"total_tokens":110}}}`+"\n")
	_, err = Run(st, srcs)
	require.NoError(t, err)

	appendTo(t, log, `{"timestamp":"2026-09-16T14:00:03Z","type":"token_usage_record","payload":{"response_id":"r2","turn_id":"t1","usage":{"input_tokens":200,"output_tokens":20,"total_tokens":220}}}`+"\n")
	stats, err := Run(st, srcs)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.Events, "prefix replay adds no events")

	rep := build(t, st, time.UTC)
	require.Len(t, rep.Models, 1)
	assert.Equal(t, "gpt-6-luna", rep.Models[0].Name)
	assert.EqualValues(t, 2, rep.Models[0].Messages, "both responses carry the turn's model")
	require.Len(t, rep.Projects, 1)
	assert.Equal(t, "/p", rep.Projects[0].Name)
	require.Len(t, rep.Harnesses, 1)
	assert.Equal(t, codex.Provider, rep.Harnesses[0].Name)
	assert.EqualValues(t, 60+40+10+200+20, rep.Total)
}

func TestFileSourceRereadAndRewind(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "conversations", "c1.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(db), 0o755))
	st, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	require.NoError(t, err)
	t.Cleanup(func() { st.Close() })
	srcs := []usage.Source{&antigravity.Source{Roots: []string{root}}}
	at := time.Date(2026, 9, 16, 14, 0, 0, 0, time.UTC)
	conv := agytest.Conv{Cascade: "c1", Workspace: "/p", Created: at, Steps: map[int]time.Time{0: at},
		Gens: []agytest.Gen{{Model: "gemini-4-carbon", ID: "r1", Input: 10, Output: 5}}}
	agytest.Write(t, db, conv)

	stats, err := Run(st, srcs)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.Events)
	stats, err = Run(st, srcs)
	require.NoError(t, err)
	assert.Zero(t, stats.FilesScanned, "unchanged database is skipped")

	// A -wal change alone means new rows.
	appendTo(t, db+"-wal", "x")
	stats, err = Run(st, srcs)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.FilesScanned)
	assert.Equal(t, 1, stats.Events, "re-read whole; upsert keeps one row")

	// Rewind: r1 deleted, r2 added. r1 was billed and stays.
	conv.Gens = []agytest.Gen{{Model: "gemini-4-carbon", ID: "r2", Input: 1, Output: 1}}
	agytest.Write(t, db, conv)
	_, err = Run(st, srcs)
	require.NoError(t, err)
	rep := build(t, st, time.UTC)
	require.Len(t, rep.Harnesses, 1)
	assert.Equal(t, antigravity.Provider, rep.Harnesses[0].Name)
	assert.EqualValues(t, 2, rep.Messages)
	assert.EqualValues(t, 10+5+1+1, rep.Total)
}
