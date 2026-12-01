// Package ingest incrementally copies source logs into the store.
package ingest

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/fffelix-huang/tokenfetch/internal/store"
	"github.com/fffelix-huang/tokenfetch/internal/usage"
)

type Stats struct {
	FilesScanned int
	Events       int
	BadLines     int
}

// Run ingests every source file that changed since the last run. Line sources
// are read from the stored offset and only newline-terminated lines are
// consumed, so a line being written is picked up next run; file sources are
// re-read whole. Events of deleted logs (or of rows a source deleted, e.g. an
// Antigravity rewind) stay stored: Claude Code prunes old transcripts.
func Run(st *store.Store, sources []usage.Source) (Stats, error) {
	var stats Stats
	states, err := st.FileStates()
	if err != nil {
		return stats, err
	}
	// One transaction per file: a failure keeps the files already done, and a
	// long --rebuild doesn't hold the write lock against a concurrent run.
	for _, src := range sources {
		files, err := src.Files()
		if err != nil {
			return stats, err
		}
		for _, path := range files {
			cur, err := stat(src, path)
			if err != nil {
				continue
			}
			prev, seen := states[path]
			if seen && cur.Size == prev.Size && cur.MTime.Equal(prev.MTime) {
				continue
			}
			offset := prev.Offset
			if cur.Size < offset {
				offset = 0 // truncated or replaced: reparse; upserts are idempotent
			}
			if err := ingestOne(st, src, path, offset, cur, &stats); err != nil {
				return stats, err
			}
		}
	}
	return stats, nil
}

// stat is the file's change fingerprint: a file source's companions (SQLite
// -wal) add their size and may bring a later mtime.
func stat(src usage.Source, path string) (store.FileState, error) {
	info, err := os.Stat(path)
	if err != nil {
		return store.FileState{}, err
	}
	fs := store.FileState{Size: info.Size(), MTime: info.ModTime()}
	if s, ok := src.(usage.FileSource); ok {
		for _, c := range s.Companions(path) {
			if ci, err := os.Stat(c); err == nil {
				fs.Size += ci.Size()
				if ci.ModTime().After(fs.MTime) {
					fs.MTime = ci.ModTime()
				}
			}
		}
	}
	return fs, nil
}

// ingestOne commits one file's new events together with its offset, so the
// two never disagree. Stats count only committed work. A file source whose
// file can't be read (e.g. locked) is skipped and retried next run.
func ingestOne(st *store.Store, src usage.Source, path string, offset int64, cur store.FileState, stats *Stats) error {
	tx, err := st.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var fs Stats
	newOffset := offset
	switch s := src.(type) {
	case usage.FileSource:
		events, bad, err := s.ReadFile(path)
		if err != nil {
			return nil
		}
		fs.BadLines = bad
		for _, ev := range events {
			if err := tx.Upsert(ev); err != nil {
				return err
			}
			fs.Events++
		}
		newOffset = cur.Size
	case usage.LineSource:
		if newOffset, err = ingestFile(tx, s, path, offset, &fs); err != nil {
			return err
		}
	default:
		return fmt.Errorf("source %s is neither a line nor a file source", src.Name())
	}
	cur.Offset = newOffset
	if err := tx.SetFileState(path, cur); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	stats.FilesScanned++
	stats.Events += fs.Events
	stats.BadLines += fs.BadLines
	return nil
}

func ingestFile(tx *store.Tx, src usage.LineSource, path string, offset int64, stats *Stats) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return offset, nil // vanished between Stat and Open
	}
	defer f.Close()
	parser := src.NewParser()
	// A context parser re-reads the already-ingested prefix for state only;
	// its events are stored already.
	cp, replay := parser.(usage.ContextParser)
	pos := offset
	if replay {
		pos = 0
	}
	if _, err := f.Seek(pos, io.SeekStart); err != nil {
		return offset, err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return offset, nil // drop unterminated tail
		}
		if err != nil {
			return offset, err
		}
		pos += int64(len(line))
		line = bytes.TrimSpace(line)
		if pos <= offset {
			if len(line) > 0 {
				cp.Context(line)
			}
			continue
		}
		offset = pos
		if len(line) == 0 {
			continue
		}
		ev, ok, err := parser.ParseLine(line)
		if err != nil {
			stats.BadLines++
			continue
		}
		if !ok {
			continue
		}
		if err := tx.Upsert(ev); err != nil {
			return offset, err
		}
		stats.Events++
	}
}
