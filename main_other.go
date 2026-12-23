//go:build !windows

package main

// Zipbox on a Mac or Linux computer: the same page in its own window.

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"
)

var app *App

func main() {
	cleanupOldUpdate()
	app = &App{}
	app.load()
	lang := "en"
	if v := strings.ToLower(os.Getenv("LANG")); strings.HasPrefix(v, "lt") {
		lang = "lt"
	} else if strings.HasPrefix(v, "ru") || strings.HasPrefix(v, "uk") || strings.HasPrefix(v, "be") {
		lang = "ru"
	}
	if app.set.Lang != "" {
		lang = app.set.Lang
	}
	app.start = startArgs(os.Args[1:])
	app.extra = extraAPI
	url, err := app.serve()
	if err != nil {
		os.Stderr.WriteString("Zipbox: " + err.Error() + "\n")
		os.Exit(1)
	}
	go updateLoop()
	closed := openAppWindow(strings.Replace(url, "/#", "/?lang="+lang+"#", 1), dataDir()+"/window", 980, 700)
	<-closed
	// a job that is still running is finished first
	for app.progress().Started != 0 && app.progress().Ended == 0 {
		time.Sleep(time.Second)
	}
}

func extraAPI(w http.ResponseWriter, r *http.Request) bool {
	out := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
	switch r.URL.Path {
	case "/api/update/check":
		info := checkForUpdate(updateRepo, appVersion, assetRx)
		updateMu.Lock()
		upd = info
		updateMu.Unlock()
		out(info)
	case "/api/update/install":
		updateMu.Lock()
		page := upd.Page
		updateMu.Unlock()
		if page == "" {
			page = "https://github.com/" + updateRepo + "/releases/latest"
		}
		openPath(page)
		out(map[string]bool{"ok": true})
	default:
		return false
	}
	return true
}

func updateLoop() {
	time.Sleep(20 * time.Second)
	for {
		info := checkForUpdate(updateRepo, appVersion, assetRx)
		if info.Error == "" {
			updateMu.Lock()
			upd = info
			updateMu.Unlock()
		}
		time.Sleep(12 * time.Hour)
	}
}
