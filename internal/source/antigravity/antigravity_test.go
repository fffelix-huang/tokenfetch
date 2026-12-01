package antigravity

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fffelix-huang/tokenfetch/internal/source/antigravity/agytest"
	"github.com/fffelix-huang/tokenfetch/internal/usage"
)

var (
	t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	t1 = t0.Add(10 * time.Second)
	t2 = t0.Add(time.Minute)
)

func fixture(t *testing.T) (*Source, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "conversations", "conv-1.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	agytest.Write(t, path, agytest.Conv{
		Cascade: "conv-1", Workspace: "/home/user/my app", Branch: "main", Created: t0,
		Steps: map[int]time.Time{0: t1, 2: t2},
		Gens: []agytest.Gen{
			{Model: "gemini-4-carbon", ID: "r1", Step: 0, Input: 100, Output: 30, Thk: 20, CacheRead: 900},
			{Step: 1}, // cancelled: no usage, no model
			{Model: "gemini-4-neon", ID: "r2", Step: 2, Input: 5, Output: 7, CacheWrite: 3},
			{Model: "gemini-4-carbon", ID: "r3", Step: 9, Input: 1}, // unknown step: trajectory time
			{ID: "r4", Step: 2, Input: 1},                           // usage without model
		},
	})
	return &Source{Roots: []string{root}}, path
}

func TestReadFile(t *testing.T) {
	src, path := fixture(t)
	files, err := src.Files()
	require.NoError(t, err)
	assert.Equal(t, []string{path}, files)

	evs, bad, err := src.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, 1, bad, "usage without a model")
	require.Len(t, evs, 3)

	assert.Equal(t, usage.Event{
		Provider: Provider, MessageID: "r1", Timestamp: t1, Model: "gemini-4-carbon",
		Project: "/home/user/my app", Session: "conv-1", GitBranch: "main",
		Tokens: usage.Tokens{Input: 100, Output: 30, CacheRead: 900},
	}, evs[0], "output already includes thinking")
	assert.Equal(t, t2, evs[1].Timestamp)
	assert.Equal(t, usage.Tokens{Input: 5, Output: 7, CacheWrite5m: 3}, evs[1].Tokens)
	assert.Equal(t, t0, evs[2].Timestamp, "falls back to the conversation's creation time")
}

func TestReadFileGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	require.NoError(t, os.WriteFile(path, []byte("not a database"), 0o644))
	_, _, err := (&Source{}).ReadFile(path)
	assert.Error(t, err)
}

func TestMsgInvalid(t *testing.T) {
	m := msg{0x0a, 0x05, 'a'} // length 5, 1 byte left
	assert.False(t, m.valid())
	assert.Equal(t, "", m.str(1))
	assert.Zero(t, msg(nil).uint(1))
}
