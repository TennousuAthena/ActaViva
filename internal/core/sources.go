package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"actaviva/internal/sqlite"
)

// The lock file is stable across atomic replacements of settings and indexes.
func libraryLock(name string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(Home, "."+name+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockExclusive(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func sourceKey(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return filepath.Clean(path)
}
func fileStamp(info os.FileInfo) string {
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}
func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func digest(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }

// Keep all legacy duplicates. A partial unique index on just one of them
// would free the key as soon as that one was deleted. Guard new writes in
// SQLite so the last surviving copy keeps the claim, across processes.
func (s *Store) migrateSources() error {
	return s.Tx(func(tx *sqlite.Tx) error {
		rows, err := TxQ(tx, "SELECT id,source_path FROM recordings WHERE source_path<>'' AND source_key=''")
		if err != nil {
			return err
		}
		for _, r := range rows {
			if _, err = tx.Execute("UPDATE recordings SET source_key=? WHERE id=?", sourceKey(r.S("source_path")), r.S("id")); err != nil {
				return err
			}
		}
		for _, stmt := range []string{
			`CREATE INDEX IF NOT EXISTS idx_source ON recordings(source_key,audio_track)`,
			`CREATE TRIGGER IF NOT EXISTS claim_source BEFORE INSERT ON recordings WHEN NEW.source_key<>'' AND EXISTS (SELECT 1 FROM recordings WHERE source_key=NEW.source_key AND audio_track=NEW.audio_track) BEGIN SELECT RAISE(ABORT,'duplicate source'); END`,
			`CREATE TRIGGER IF NOT EXISTS change_source BEFORE UPDATE OF source_key,audio_track ON recordings WHEN NEW.source_key<>'' AND (OLD.source_key<>NEW.source_key OR OLD.audio_track<>NEW.audio_track) AND EXISTS (SELECT 1 FROM recordings WHERE source_key=NEW.source_key AND audio_track=NEW.audio_track AND id<>NEW.id) BEGIN SELECT RAISE(ABORT,'duplicate source'); END`,
		} {
			if _, err = tx.Execute(stmt); err != nil {
				return err
			}
		}
		return nil
	})
}
func knownTrack(path string, track int) (string, error) {
	r, err := DB.Q1("SELECT id FROM recordings WHERE source_key=? AND audio_track=? ORDER BY rowid LIMIT 1", sourceKey(path), track)
	return r.S("id"), err
}

// Claim the directory exclusively before creating any bytes in it. Older
// references may have a database row but no directory yet.
func reserveRecording() (string, error) { return reserveID(NewID) }
func reserveID(next func() string) (string, error) {
	for range 64 {
		id := next()
		if err := os.Mkdir(RecDir(id), 0700); err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		row, err := DB.Q1("SELECT id FROM recordings WHERE id=?", id)
		if err == nil && row == nil {
			return id, nil
		}
		_ = os.Remove(RecDir(id))
		if err != nil {
			return "", err
		}
	}
	return "", os.ErrExist
}

// MoveLibrary leaves the old root until the first successful transaction.
// Never rebase a user reference, even when its basename matches a source.
func (s *Store) rebaseLibrary() error {
	marker := filepath.Join(Home, ".moved-from")
	b, err := os.ReadFile(marker)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	from := string(b)
	if !filepath.IsAbs(from) {
		return os.ErrInvalid
	}
	err = s.Tx(func(tx *sqlite.Tx) error {
		rows, e := TxQ(tx, "SELECT id,source_path FROM recordings WHERE source_path<>''")
		if e != nil {
			return e
		}
		for _, r := range rows {
			id, path := r.S("id"), r.S("source_path")
			if !filepath.IsLocal(id) || filepath.Base(id) != id || filepath.Dir(path) != filepath.Join(from, "recordings", id) {
				continue
			}
			moved := filepath.Join(RecDir(id), filepath.Base(path))
			if !isFile(moved) {
				continue
			}
			if _, e = tx.Execute("UPDATE recordings SET source_path=?,source_key=? WHERE id=?", moved, sourceKey(moved), id); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.Remove(marker)
}

// Inbox imports keep the input until both a durable copy and its database
// row exist. One small journal bridges the two filesystems' commit points.
type inboxCopy struct{ ID, Name, Stamp, Hash string }

func inboxJournal() string { return filepath.Join(Home, ".inbox-pending.json") }
func (s *Store) recoverInbox() error {
	if !isFile(inboxJournal()) {
		return nil
	}
	lock, err := libraryLock("inbox")
	if err != nil {
		return err
	}
	defer lock.Close()
	return s.finishInbox()
}
func (s *Store) finishInbox() error {
	raw, err := os.ReadFile(inboxJournal())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var j inboxCopy
	if json.Unmarshal(raw, &j) != nil || j.ID == "." || j.Name == "." || !filepath.IsLocal(j.ID) || filepath.Base(j.ID) != j.ID || !filepath.IsLocal(j.Name) || filepath.Base(j.Name) != j.Name || j.Hash == "" {
		// Preserve an unreadable journal and both files for inspection.
		return os.Rename(inboxJournal(), inboxJournal()+".damaged-"+NewID())
	}
	src := filepath.Join(InboxDir(), j.Name)
	dst := filepath.Join(RecDir(j.ID), "source"+strings.ToLower(filepath.Ext(src)))
	r, err := s.Q1("SELECT source_path,source_hash FROM recordings WHERE id=?", j.ID)
	if err != nil {
		return err
	}
	claimed := filepath.Join(InboxDir(), "."+j.ID+".claimed")
	if r == nil {
		// Nothing committed. Remove the duplicate only while the original
		// still exists, otherwise offer the surviving copy on the next scan.
		if h, e := fileHash(src); e == nil && h == j.Hash {
			_ = os.Remove(dst)
		} else if h, e := fileHash(dst); e == nil && h == j.Hash {
			if err = j.restore(dst); err != nil {
				return err
			}
		}
		_ = os.Remove(RecDir(j.ID))
	} else if r.S("source_path") == dst && r.S("source_hash") == j.Hash {
		// There might already be a claim if the process stopped immediately
		// after renaming. In that case never claim the next delivery too.
		if _, e := os.Lstat(claimed); os.IsNotExist(e) {
			info, e := os.Stat(src)
			if e != nil && !os.IsNotExist(e) {
				return e
			}
			if e == nil && fileStamp(info) == j.Stamp {
				if h, e := fileHash(src); e != nil {
					return e
				} else if h == j.Hash {
					if err = os.Rename(src, claimed); err != nil {
						return err
					}
				}
			}
		} else if e != nil {
			return e
		}
	}
	if info, e := os.Stat(claimed); e == nil {
		got, e := fileHash(claimed)
		if e != nil {
			return e
		}
		saved, e := fileHash(dst)
		if r != nil && r.S("source_path") == dst && e == nil && got == j.Hash && saved == got && fileStamp(info) == j.Stamp {
			if err = os.Remove(claimed); err != nil {
				return err
			}
		} else if err = j.restore(claimed); err != nil {
			return err
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	return os.Remove(inboxJournal())
}

// A link never overwrites an existing delivery. If interrupted between the
// link and the unlink, the next run recognizes the same file and finishes.
func (j inboxCopy) restore(path string) error {
	for n := 0; ; n++ {
		name := j.ID + filepath.Ext(j.Name)
		if n > 0 {
			name = fmt.Sprintf("%s-%d%s", j.ID, n, filepath.Ext(j.Name))
		}
		target := filepath.Join(InboxDir(), name)
		if err := os.Link(path, target); err != nil {
			if !os.IsExist(err) {
				return err
			}
			a, err := os.Stat(path)
			if err != nil {
				return err
			}
			b, err := os.Stat(target)
			if err != nil || !os.SameFile(a, b) {
				continue
			}
		}
		return os.Remove(path)
	}
}
