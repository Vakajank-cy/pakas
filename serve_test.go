package main

import (
	"os"
	"testing"
	"time"
)

// PAKAS_SERVE=file go test -run TestServe: runs the page for a browser test.
func TestServe(t *testing.T) {
	if os.Getenv("PAKAS_SERVE") == "" {
		t.Skip()
	}
	app := &App{}
	app.load()
	app.start = startArgs([]string{os.Getenv("PAKAS_OPEN")})
	url, err := app.serve()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(os.Getenv("PAKAS_SERVE"), []byte(url), 0o644)
	time.Sleep(3 * time.Minute)
}
