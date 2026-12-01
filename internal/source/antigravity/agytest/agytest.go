// Package agytest writes synthetic Antigravity conversation databases for tests.
package agytest

import (
	"database/sql"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"
)

// Gen is one generation (gen_metadata row). Zero tokens = a cancelled request.
type Gen struct {
	Model, ID                                 string
	Step                                      int // last_step_index
	Input, Output, CacheWrite, CacheRead, Thk uint64
}

// Conv is one conversation database.
type Conv struct {
	Cascade, Workspace, Branch string
	Created                    time.Time
	Steps                      map[int]time.Time
	Gens                       []Gen
}

func bytesField(b []byte, n protowire.Number, v []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(b, n, protowire.BytesType), v)
}

func varintField(b []byte, n protowire.Number, v uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(b, n, protowire.VarintType), v)
}

func ts(t time.Time) []byte {
	return varintField(varintField(nil, 1, uint64(t.Unix())), 2, uint64(t.Nanosecond()))
}

func kv(k, v string) []byte { return bytesField(bytesField(nil, 1, []byte(k)), 2, []byte(v)) }

// GenBlob encodes g the way agy stores gen_metadata.data.
func GenBlob(g Gen) []byte {
	var u []byte
	if g.Input+g.Output+g.CacheWrite+g.CacheRead > 0 {
		u = varintField(u, 1, 1437)
		for _, f := range []struct {
			n protowire.Number
			v uint64
		}{{2, g.Input}, {3, g.Output}, {4, g.CacheWrite}, {5, g.CacheRead}, {9, g.Thk}, {10, g.Output - g.Thk}} {
			if f.v > 0 {
				u = varintField(u, f.n, f.v)
			}
		}
		u = bytesField(u, 7, []byte(g.ID))
		u = bytesField(u, 11, []byte(g.ID))
	}
	m := varintField(nil, 3, 1437)
	if u != nil {
		m = bytesField(m, 4, u)
	}
	if g.Model != "" {
		m = bytesField(m, 19, []byte(g.Model))
	}
	m = bytesField(m, 20, kv("trajectory_source", "CORTEX_TRAJECTORY_SOURCE_CLI"))
	m = bytesField(m, 20, kv("last_step_index", strconv.Itoa(g.Step)))
	m = bytesField(m, 21, []byte(g.Model+" (Medium)"))
	out := bytesField(nil, 2, []byte{1, 2})
	out = bytesField(out, 4, []byte("gen-"+g.ID))
	return bytesField(out, 1, m)
}

// Write creates path with c's tables and rows.
func Write(t *testing.T, path string, c Conv) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	defer db.Close()
	for _, q := range []string{
		"CREATE TABLE IF NOT EXISTS steps (idx integer PRIMARY KEY, step_type integer NOT NULL DEFAULT 0, metadata blob)",
		"CREATE TABLE IF NOT EXISTS gen_metadata (idx integer PRIMARY KEY, data blob, size integer NOT NULL DEFAULT 0)",
		"CREATE TABLE IF NOT EXISTS trajectory_metadata_blob (id text DEFAULT 'main' PRIMARY KEY, data blob)",
		"DELETE FROM steps", "DELETE FROM gen_metadata", "DELETE FROM trajectory_metadata_blob",
	} {
		_, err := db.Exec(q)
		require.NoError(t, err)
	}
	ws := bytesField(nil, 1, []byte("file://"+c.Workspace))
	ws = bytesField(ws, 4, []byte(c.Branch))
	traj := bytesField(nil, 1, ws)
	traj = bytesField(traj, 2, ts(c.Created))
	traj = bytesField(traj, 6, []byte(c.Cascade))
	_, err = db.Exec("INSERT INTO trajectory_metadata_blob (data) VALUES (?)", traj)
	require.NoError(t, err)
	for idx, at := range c.Steps {
		_, err := db.Exec("INSERT INTO steps (idx, metadata) VALUES (?, ?)", idx, bytesField(nil, 1, ts(at)))
		require.NoError(t, err)
	}
	for i, g := range c.Gens {
		_, err := db.Exec("INSERT INTO gen_metadata (idx, data) VALUES (?, ?)", i, GenBlob(g))
		require.NoError(t, err)
	}
}
