package main

// Backup capture (spec-roadtrip-backup-and-rehydrate-a-beat-fired-lean-
// container-captures-the-whole-volume-proves-it-and-every-kate-is-born-from-
// a-proven-backup). Four keeper routes under /driver/backup/: a cheap
// fingerprint of the data directory, a capture (a manifest of every file with
// its sha256, the database as a copy SQLite made itself and every file outside
// media/ and photo-holding/ copied as it was), each file of a capture by its
// hash, and a release. docs/OPERATIONS.md, "Backup", is the
// contract.

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	backupHold    = 2 * time.Hour
	backupMaxHeld = 2
	backupDBName  = "roadtrip.sqlite3"
	backupBufSize = 64 << 10

	// A side file is copied into the capture only up to these bounds; past
	// them it is served from the live file, as a photo is.
	backupCopyMax   = 8 << 20
	backupCopyTotal = 32 << 20
)

// backupLive is whether a file is served from the live file rather than a
// copy: photo bytes, which are written once and only ever moved or deleted.
func backupLive(rel string) bool {
	return strings.HasPrefix(rel, "media/") || strings.HasPrefix(rel, photoHoldDir+"/")
}

type backupFile struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`

	abs   string
	mtime time.Time
}

type backupDB struct {
	Path           string           `json:"path"`
	SHA256         string           `json:"sha256"`
	Bytes          int64            `json:"bytes"`
	IntegrityCheck string           `json:"integrity_check"`
	Tables         map[string]int64 `json:"tables"`
}

type backupManifest struct {
	Capture     string       `json:"capture"`
	At          string       `json:"at"`
	Commit      string       `json:"commit"`
	Fingerprint string       `json:"fingerprint"`
	DB          backupDB     `json:"db"`
	Files       []backupFile `json:"files"`
}

type backupCapture struct {
	manifest backupManifest
	taken    time.Time
	dir      string // $DATA_DIR/tmp/backup-<id>: the database copy and the side files
	bySHA    map[string]backupFile
}

// backupKeeper holds the captures not yet released: at most backupMaxHeld,
// each for backupHold, the oldest dropped first.
type backupKeeper struct {
	mu   sync.Mutex
	held []*backupCapture
	now  func() time.Time
}

var backupKeeperInit sync.Mutex

func (a *App) backupKeeper() *backupKeeper {
	backupKeeperInit.Lock()
	defer backupKeeperInit.Unlock()
	if a.backups == nil {
		a.backups = &backupKeeper{now: time.Now}
	}
	return a.backups
}

func (k *backupKeeper) dropLocked(c *backupCapture) {
	for i, h := range k.held {
		if h == c {
			k.held = append(k.held[:i], k.held[i+1:]...)
			break
		}
	}
	if err := os.RemoveAll(c.dir); err != nil {
		log.Printf("backup: could not remove the copies of %s: %v", c.manifest.Capture, err)
	}
}

func (k *backupKeeper) sweepLocked() {
	now := k.now()
	for _, c := range append([]*backupCapture(nil), k.held...) {
		if now.Sub(c.taken) >= backupHold {
			k.dropLocked(c)
		}
	}
}

func (k *backupKeeper) add(c *backupCapture) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sweepLocked()
	k.held = append(k.held, c)
	for len(k.held) > backupMaxHeld {
		k.dropLocked(k.held[0])
	}
}

func (k *backupKeeper) get(id string) (*backupCapture, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sweepLocked()
	for _, c := range k.held {
		if c.manifest.Capture == id {
			return c, true
		}
	}
	return nil, false
}

func (k *backupKeeper) release(id string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sweepLocked()
	for _, c := range k.held {
		if c.manifest.Capture == id {
			k.dropLocked(c)
			return true
		}
	}
	return false
}

// liveDBFiles is the live database file and its -wal, -shm and -journal,
// relative to the data directory; empty when the database is elsewhere.
func (a *App) liveDBFiles() map[string]bool {
	var seq int
	var name, file string
	if err := a.store.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil || file == "" {
		return nil
	}
	dir, err1 := filepath.EvalSymlinks(a.dataDir)
	f, err2 := filepath.EvalSymlinks(file)
	if err1 != nil || err2 != nil {
		dir, f = a.dataDir, file
	}
	rel, err := filepath.Rel(dir, f)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil
	}
	rel = filepath.ToSlash(rel)
	return map[string]bool{rel: true, rel + "-wal": true, rel + "-shm": true, rel + "-journal": true}
}

// backupWalk calls fn for every regular file under the data directory but
// tmp/, lost+found/, the directories in skip and the live database's files,
// with its path relative to the data directory.
func (a *App) backupWalk(skip map[string]bool, fn func(rel, abs string, fi fs.FileInfo) error) error {
	live := a.liveDBFiles()
	return filepath.WalkDir(a.dataDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && p != a.dataDir {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(a.dataDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "tmp" || rel == "lost+found" || skip[rel] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || live[rel] {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		return fn(rel, p, fi)
	})
}

// writeValue writes one column value to h in a form that cannot run into the
// next value: a type letter, then the value, with lengths for text and blobs.
func writeValue(h io.Writer, v any) {
	switch x := v.(type) {
	case nil:
		io.WriteString(h, "N|")
	case int64:
		io.WriteString(h, "I"+strconv.FormatInt(x, 10)+"|")
	case float64:
		io.WriteString(h, "F"+strconv.FormatUint(math.Float64bits(x), 16)+"|")
	case string:
		io.WriteString(h, "S"+strconv.Itoa(len(x))+":"+x)
	case []byte:
		io.WriteString(h, "B"+strconv.Itoa(len(x))+":")
		h.Write(x)
	case bool:
		io.WriteString(h, "T"+strconv.FormatBool(x)+"|")
	case time.Time:
		io.WriteString(h, "D"+x.UTC().Format(time.RFC3339Nano)+"|")
	default:
		fmt.Fprintf(h, "X%T:%v|", x, x)
	}
}

// dbTables is every table of db but SQLite's own, by name.
func dbTables(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// dbDigest writes every row of every table, in rowid order, to h and counts
// the tables and rows.
func dbDigest(db *sql.DB, h io.Writer) (tables int, rows int64, err error) {
	names, err := dbTables(db)
	if err != nil {
		return 0, 0, err
	}
	for _, n := range names {
		io.WriteString(h, "table "+n+"\n")
		rs, err := db.Query(`SELECT * FROM ` + quoteIdent(n) + ` ORDER BY rowid`)
		if err != nil {
			return 0, 0, fmt.Errorf("%s: %w", n, err)
		}
		cols, err := rs.Columns()
		if err != nil {
			rs.Close()
			return 0, 0, err
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rs.Next() {
			if err := rs.Scan(ptrs...); err != nil {
				rs.Close()
				return 0, 0, err
			}
			for _, v := range vals {
				writeValue(h, v)
			}
			io.WriteString(h, "\n")
			rows++
		}
		err = rs.Err()
		rs.Close()
		if err != nil {
			return 0, 0, err
		}
	}
	return len(names), rows, nil
}

// tokensDigest is the tokens file as registered: last_used_at is left out,
// because a client using its token is not a change to back up.
func tokensDigest(abs string) (string, error) {
	raw, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	var doc struct {
		Tokens []ClientToken `json:"tokens"`
	}
	if json.Unmarshal(raw, &doc) == nil {
		for i := range doc.Tokens {
			doc.Tokens[i].LastUsedAt = nil
		}
		raw, _ = json.Marshal(doc.Tokens)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type backupPrint struct {
	Fingerprint string `json:"fingerprint"`
	Commit      string `json:"commit"`
	At          string `json:"at"`
	DB          struct {
		Tables int   `json:"tables"`
		Rows   int64 `json:"rows"`
	} `json:"db"`
	Files struct {
		Count int   `json:"count"`
		Bytes int64 `json:"bytes"`
	} `json:"files"`
}

// fingerprint digests every row of the live database and, for every file it
// covers, the path, size and modification time; tokens.json by its content
// without last_used_at. melt/, tmp/ and lost+found/ are not covered.
func (a *App) fingerprint() (backupPrint, error) {
	var p backupPrint
	h := sha256.New()
	tables, rows, err := dbDigest(a.store.db, h)
	if err != nil {
		return p, fmt.Errorf("database: %w", err)
	}
	p.DB.Tables, p.DB.Rows = tables, rows
	io.WriteString(h, "files\n")
	err = a.backupWalk(map[string]bool{"melt": true}, func(rel, abs string, fi fs.FileInfo) error {
		p.Files.Count++
		p.Files.Bytes += fi.Size()
		if rel == tokensFile {
			d, err := tokensDigest(abs)
			if err != nil {
				return err
			}
			io.WriteString(h, rel+"\x00"+d+"\n")
			return nil
		}
		fmt.Fprintf(h, "%s\x00%d\x00%d\n", rel, fi.Size(), fi.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return p, fmt.Errorf("files: %w", err)
	}
	p.Fingerprint = hex.EncodeToString(h.Sum(nil))
	p.Commit = buildCommit
	p.At = a.backupKeeper().now().UTC().Format(time.RFC3339)
	return p, nil
}

// copyFile copies abs into dir, hashing the bytes as they are written, and
// names the copy by its sha256. A file that grows past limit while it is read
// is not copied: whole is false and nothing is left behind.
func copyFile(abs, dir string, limit int64, buf []byte) (dst, sum string, n int64, whole bool, err error) {
	in, err := os.Open(abs)
	if err != nil {
		return "", "", 0, false, err
	}
	defer in.Close()
	out, err := os.CreateTemp(dir, ".copy-*")
	if err != nil {
		return "", "", 0, false, err
	}
	tmp := out.Name()
	defer os.Remove(tmp) // a no-op once it is renamed
	h := sha256.New()
	n, err = io.CopyBuffer(io.MultiWriter(out, h), io.LimitReader(in, limit+1), buf)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", "", 0, false, err
	}
	if n > limit {
		return "", "", n, false, nil
	}
	sum = hex.EncodeToString(h.Sum(nil))
	dst = filepath.Join(dir, sum)
	if err := os.Rename(tmp, dst); err != nil {
		return "", "", 0, false, err
	}
	return dst, sum, n, true, nil
}

func hashFile(abs string, buf []byte) (string, int64, error) {
	f, err := os.Open(abs)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.CopyBuffer(h, f, buf)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// checkCopy opens a database copy and answers its integrity_check and the
// row count of each table.
func checkCopy(path string) (string, map[string]int64, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return "", nil, err
	}
	defer db.Close()
	rows, err := db.Query(`PRAGMA integrity_check`)
	if err != nil {
		return "", nil, err
	}
	var lines []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return "", nil, err
		}
		lines = append(lines, s)
	}
	rows.Close()
	names, err := dbTables(db)
	if err != nil {
		return "", nil, err
	}
	counts := map[string]int64{}
	for _, n := range names {
		var c int64
		if err := db.QueryRow(`SELECT count(*) FROM ` + quoteIdent(n)).Scan(&c); err != nil {
			return "", nil, err
		}
		counts[n] = c
	}
	return strings.Join(lines, "; "), counts, nil
}

func newCaptureID(now time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b)
}

// capture builds a manifest: the fingerprint first, so a write that lands
// during the capture moves the next fingerprint and is captured next time;
// then the database as a copy SQLite makes itself (VACUUM INTO); then every
// file, hashed as a stream: a side file from a copy made now, within the
// bounds, and a photo from the live file.
func (a *App) capture() (*backupCapture, error) {
	k := a.backupKeeper()
	fp, err := a.fingerprint()
	if err != nil {
		return nil, err
	}
	now := k.now()
	id := newCaptureID(now)
	tmp := filepath.Join(a.dataDir, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	c := &backupCapture{taken: now, dir: filepath.Join(tmp, "backup-"+id), bySHA: map[string]backupFile{}}
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(c.dir)
		}
	}()
	dbCopy := filepath.Join(c.dir, backupDBName)
	if _, err := a.store.db.Exec(`VACUUM INTO '` + strings.ReplaceAll(dbCopy, "'", "''") + `'`); err != nil {
		return nil, fmt.Errorf("vacuum into: %w", err)
	}
	ic, tables, err := checkCopy(dbCopy)
	if err != nil {
		return nil, fmt.Errorf("database copy: %w", err)
	}
	buf := make([]byte, backupBufSize)
	sum, n, err := hashFile(dbCopy, buf)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(dbCopy)
	if err != nil {
		return nil, err
	}
	dbFile := backupFile{Path: backupDBName, Bytes: n, SHA256: sum, abs: dbCopy, mtime: fi.ModTime()}
	files := []backupFile{dbFile}
	var copied int64
	err = a.backupWalk(nil, func(rel, abs string, fi fs.FileInfo) error {
		if rel == backupDBName {
			return nil
		}
		if !backupLive(rel) {
			room := min(int64(backupCopyMax), backupCopyTotal-copied)
			if fi.Size() <= room {
				cp, sum, n, whole, err := copyFile(abs, c.dir, room, buf)
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				if err != nil {
					return err
				}
				if whole {
					copied += n
					files = append(files, backupFile{Path: rel, Bytes: n, SHA256: sum, abs: cp, mtime: fi.ModTime()})
					return nil
				}
			}
			log.Printf("backup capture %s: %s (%d bytes) is past the copy bound, served from the live file", id, rel, fi.Size())
		}
		sum, n, err := hashFile(abs, buf)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if n != fi.Size() {
			// written while it was read: take the size that was hashed
			if after, err := os.Stat(abs); err == nil {
				fi = after
			}
		}
		files = append(files, backupFile{Path: rel, Bytes: n, SHA256: sum, abs: abs, mtime: fi.ModTime()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("files: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	for _, f := range files {
		if _, dup := c.bySHA[f.SHA256]; !dup {
			c.bySHA[f.SHA256] = f
		}
	}
	c.manifest = backupManifest{Capture: id, At: now.UTC().Format(time.RFC3339), Commit: buildCommit,
		Fingerprint: fp.Fingerprint, Files: files,
		DB: backupDB{Path: backupDBName, SHA256: sum, Bytes: n, IntegrityCheck: ic, Tables: tables}}
	k.add(c)
	ok = true
	return c, nil
}

func backupJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, v)
}

// backupFingerprint is GET /driver/backup/fingerprint.
func (a *App) backupFingerprint(w http.ResponseWriter, r *http.Request) {
	p, err := a.fingerprint()
	if err != nil {
		log.Printf("backup fingerprint: %v", err)
		http.Error(w, "could not read the data directory", http.StatusInternalServerError)
		return
	}
	backupJSON(w, p)
}

// backupCaptureTake is POST /driver/backup/capture: the manifest.
func (a *App) backupCaptureTake(w http.ResponseWriter, r *http.Request) {
	c, err := a.capture()
	if err != nil {
		log.Printf("backup capture: %v", err)
		http.Error(w, "could not capture", http.StatusInternalServerError)
		return
	}
	var total int64
	for _, f := range c.manifest.Files {
		total += f.Bytes
	}
	log.Printf("backup capture %s: %d files, %d bytes, database integrity %s", c.manifest.Capture,
		len(c.manifest.Files), total, c.manifest.DB.IntegrityCheck)
	backupJSON(w, c.manifest)
}

// backupBlob is GET /driver/backup/capture/{id}/blob/{sha256}: the bytes of
// that file, only when they still hash to it.
func (a *App) backupBlob(w http.ResponseWriter, r *http.Request) {
	c, ok := a.backupKeeper().get(r.PathValue("id"))
	if !ok {
		http.Error(w, "no such capture: unknown, released or expired", http.StatusNotFound)
		return
	}
	want := r.PathValue("sha256")
	bf, ok := c.bySHA[want]
	if !ok {
		http.Error(w, "that capture holds no file with that hash", http.StatusNotFound)
		return
	}
	changed := func() {
		log.Printf("backup blob: %s changed since capture %s", bf.Path, c.manifest.Capture)
		http.Error(w, "that file changed since the capture: take a new capture", http.StatusConflict)
	}
	f, err := os.Open(bf.abs)
	if err != nil {
		if os.IsNotExist(err) {
			changed()
			return
		}
		http.Error(w, "could not read that file", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() != bf.Bytes {
		changed()
		return
	}
	buf := make([]byte, backupBufSize)
	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, buf); err != nil || hex.EncodeToString(h.Sum(nil)) != want {
		changed()
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "could not read that file", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(bf.Bytes, 10))
	w.Header().Set("Cache-Control", "no-store")
	h.Reset()
	n, err := io.CopyBuffer(io.MultiWriter(w, h), io.LimitReader(f, bf.Bytes), buf)
	if err != nil || n != bf.Bytes || !sameSum(h, want) {
		// the file changed while it was sent: cut the response short so the
		// client never holds other bytes under this hash
		log.Printf("backup blob: %s changed while it was sent", bf.Path)
		panic(http.ErrAbortHandler)
	}
}

func sameSum(h hash.Hash, want string) bool { return hex.EncodeToString(h.Sum(nil)) == want }

// backupRelease is POST /driver/backup/capture/{id}/release.
func (a *App) backupRelease(w http.ResponseWriter, r *http.Request) {
	if !a.backupKeeper().release(r.PathValue("id")) {
		http.Error(w, "no such capture: unknown, released or expired", http.StatusNotFound)
		return
	}
	backupJSON(w, map[string]string{"status": "released"})
}

// logPath is a request's path as the request log prints it: a blob's hash
// is left out, so the log never holds the list of a capture's files.
func logPath(p string) string {
	if strings.HasPrefix(p, "/driver/backup/capture/") {
		if i := strings.Index(p, "/blob/"); i >= 0 {
			return p[:i+len("/blob/")] + "-"
		}
	}
	return p
}
