package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed ui
var uiFiles embed.FS

// appVersion is set by the release build (-X main.appVersion=v1.2.3)
var appVersion = "1.0.0"

const updateRepo = "Vakajank-cy/pakas"

var goos = runtime.GOOS

func init() { appVersion = strings.TrimPrefix(appVersion, "v") }

type Settings struct {
	Lang   string   `json:"lang"`
	Recent []string `json:"recent"`
	Format string   `json:"format"`
	Level  int      `json:"level"`
}

type App struct {
	mu    sync.Mutex
	token string
	set   Settings
	job   *job
	extra func(w http.ResponseWriter, r *http.Request) bool
	start map[string]any // what the program was started with (open an archive, extract here, make a zip)
}

func dataDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	d = filepath.Join(d, "Pakas")
	os.MkdirAll(d, 0o755)
	return d
}

func (a *App) load() {
	b, _ := os.ReadFile(filepath.Join(dataDir(), "settings.json"))
	json.Unmarshal(b, &a.set)
	if a.set.Format == "" {
		a.set.Format, a.set.Level = "zip", 2
	}
}

func (a *App) save() {
	b, _ := json.MarshalIndent(a.set, "", " ")
	os.WriteFile(filepath.Join(dataDir(), "settings.json"), b, 0o644)
}

func (a *App) addRecent(p string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := []string{p}
	for _, x := range a.set.Recent {
		if x != p && len(r) < 12 {
			if _, err := os.Stat(x); err == nil {
				r = append(r, x)
			}
		}
	}
	a.set.Recent = r
	a.save()
}

// run starts a job in the background; only one runs at a time.
func (a *App) run(kind string, total int64, f func(j *job) (string, error)) error {
	a.mu.Lock()
	if a.job != nil && a.job.p.Ended == 0 {
		a.mu.Unlock()
		return errors.New("busy")
	}
	j := &job{}
	j.p = Progress{Kind: kind, Total: total, Started: time.Now().UnixMilli()}
	a.job = j
	a.mu.Unlock()
	go func() {
		res, err := f(j)
		a.mu.Lock()
		j.p.Result = res
		if err != nil {
			j.p.Error = err.Error()
			if errors.Is(err, errPassword) {
				j.p.Error = "password"
			}
		}
		j.p.Ended = time.Now().UnixMilli()
		a.mu.Unlock()
		jobDone(j.p)
	}()
	return nil
}

func (a *App) progress() Progress {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job == nil {
		return Progress{}
	}
	p := a.job.p
	p.Done = a.job.done.Load()
	return p
}

var extFor = map[string]string{"zip": ".zip", "tar": ".tar", "tar.gz": ".tar.gz", "tar.xz": ".tar.xz", "tar.zst": ".tar.zst"}

func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(uiFiles, "ui")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	out := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	fail := func(w http.ResponseWriter, err error) {
		e := err.Error()
		if errors.Is(err, errPassword) {
			e = "password"
		} else if errors.Is(err, errFormat) {
			e = "format"
		}
		out(w, map[string]string{"error": e})
	}
	api := func(path string, f func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Zipbox") != a.token {
				http.Error(w, "forbidden", 403)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			f(w, r)
		})
	}
	type req struct {
		Path, Dest, Password, Format, Name string
		Names, Paths                       []string
		Here, Pick, On                     bool
		Level                              int
		Lang                               string
	}
	read := func(r *http.Request) req {
		var q req
		json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&q)
		return q
	}

	api("/api/state", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		st := a.start
		a.start = nil
		set := a.set
		a.mu.Unlock()
		updateMu.Lock()
		u := upd
		updateMu.Unlock()
		out(w, map[string]any{"version": appVersion, "os": goos, "settings": set, "start": st, "update": u, "shell": shellOn(), "progress": a.progress()})
	})
	api("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		a.mu.Lock()
		if q.Lang != "" {
			a.set.Lang = q.Lang
		}
		if q.Format != "" {
			a.set.Format, a.set.Level = q.Format, q.Level
		}
		a.save()
		a.mu.Unlock()
		out(w, map[string]bool{"ok": true})
	})
	api("/api/open", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		if q.Path == "" {
			q.Path = pickArchive()
			if q.Path == "" {
				out(w, map[string]bool{"cancel": true})
				return
			}
		}
		info, err := list(q.Path, q.Password)
		if err != nil {
			fail(w, err)
			return
		}
		a.addRecent(q.Path)
		out(w, info)
	})
	api("/api/extract", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		dest := q.Dest
		switch {
		case q.Here:
			dest = folderFor(q.Path)
		case q.Pick || dest == "":
			dest = pickFolder(filepath.Dir(q.Path))
			if dest == "" {
				out(w, map[string]bool{"cancel": true})
				return
			}
			if !q.Here && len(q.Names) == 0 { // whole archive into a chosen folder: keep it in its own subfolder when it has many top-level items
				if info, err := list(q.Path, q.Password); err == nil && topLevel(info) > 1 {
					dest = freeName(filepath.Join(dest, filepath.Base(folderFor(q.Path))))
				}
			}
		}
		info, _ := list(q.Path, q.Password)
		if err := a.run("extract", info.Total, func(j *job) (string, error) { return dest, extract(q.Path, dest, q.Password, q.Names, false, j) }); err != nil {
			fail(w, err)
			return
		}
		out(w, map[string]string{"dest": dest})
	})
	api("/api/test", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		info, _ := list(q.Path, q.Password)
		if err := a.run("test", info.Total, func(j *job) (string, error) { return "", extract(q.Path, "", q.Password, nil, true, j) }); err != nil {
			fail(w, err)
			return
		}
		out(w, map[string]bool{"ok": true})
	})
	api("/api/pick/files", func(w http.ResponseWriter, r *http.Request) { out(w, nonNil(pickFiles())) })
	api("/api/pick/folder", func(w http.ResponseWriter, r *http.Request) {
		if p := pickFolder(""); p != "" {
			out(w, []string{p})
			return
		}
		out(w, []string{})
	})
	api("/api/sizes", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		res := map[string]any{}
		for _, p := range q.Paths {
			files, total, _ := gather([]string{p})
			st, err := os.Stat(p)
			res[p] = map[string]any{"size": total, "files": len(files), "dir": err == nil && st.IsDir(), "ok": err == nil}
		}
		out(w, res)
	})
	api("/api/create", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		if len(q.Paths) == 0 {
			fail(w, errors.New("empty"))
			return
		}
		ext, ok := extFor[q.Format]
		if !ok {
			fail(w, errFormat)
			return
		}
		if q.Password != "" && q.Format != "zip" {
			fail(w, errors.New("password-zip"))
			return
		}
		name := strings.TrimSpace(q.Name)
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(q.Paths[0]), filepath.Ext(q.Paths[0]))
			if len(q.Paths) > 1 {
				name = filepath.Base(filepath.Dir(q.Paths[0]))
			}
		}
		name = strings.Map(func(r rune) rune {
			if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
				return '_'
			}
			return r
		}, name)
		dir := q.Dest
		if dir == "" {
			dir = filepath.Dir(q.Paths[0])
		}
		dest := freeName(filepath.Join(dir, name+ext))
		_, total, _ := gather(q.Paths)
		a.mu.Lock()
		a.set.Format, a.set.Level = q.Format, q.Level
		a.save()
		a.mu.Unlock()
		if err := a.run("create", total, func(j *job) (string, error) {
			err := create(dest, q.Format, q.Level, q.Password, q.Paths, j)
			if err == nil {
				a.addRecent(dest)
			}
			return dest, err
		}); err != nil {
			fail(w, err)
			return
		}
		out(w, map[string]string{"dest": dest})
	})
	api("/api/job", func(w http.ResponseWriter, r *http.Request) { out(w, a.progress()) })
	api("/api/cancel", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		if a.job != nil {
			a.job.cancel.Store(true)
		}
		a.mu.Unlock()
		out(w, map[string]bool{"ok": true})
	})
	api("/api/reveal", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		if _, err := os.Stat(q.Path); err == nil {
			revealPath(q.Path)
		}
		out(w, map[string]bool{"ok": true})
	})
	api("/api/shell", func(w http.ResponseWriter, r *http.Request) {
		q := read(r)
		if err := setShell(q.On); err != nil {
			fail(w, err)
			return
		}
		out(w, map[string]bool{"on": shellOn()})
	})
	api("/api/", func(w http.ResponseWriter, r *http.Request) {
		if a.extra != nil && a.extra(w, r) {
			return
		}
		http.NotFound(w, r)
	})
	return mux
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func topLevel(info Info) int {
	seen := map[string]bool{}
	for _, e := range info.Entries {
		seen[strings.SplitN(e.Name, "/", 2)[0]] = true
	}
	return len(seen)
}

// startArgs reads the command line: "Zipbox file.zip" opens it, "--x file" extracts it next to itself, "--zip paths…" packs them.
func startArgs(args []string) map[string]any {
	if len(args) == 0 {
		return nil
	}
	switch args[0] {
	case "--x":
		if len(args) > 1 {
			return map[string]any{"mode": "extract", "path": abs(args[1])}
		}
	case "--zip":
		var ps []string
		for _, p := range args[1:] {
			ps = append(ps, abs(p))
		}
		if len(ps) > 0 {
			return map[string]any{"mode": "zip", "paths": ps}
		}
	default:
		if !strings.HasPrefix(args[0], "-") {
			return map[string]any{"mode": "open", "path": abs(args[0])}
		}
	}
	return nil
}

func abs(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// httpWrap lets the Mac / Linux version notice when its window has been closed
var httpWrap = func(h http.Handler) http.Handler { return h }

func (a *App) serve() (string, error) {
	b := make([]byte, 16)
	rand.Read(b)
	a.token = hex.EncodeToString(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	go http.Serve(ln, httpWrap(a.handler()))
	return "http://" + ln.Addr().String() + "/#" + a.token, nil
}
