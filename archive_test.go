package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTree(t *testing.T) string {
	d := filepath.Join(t.TempDir(), "photos")
	os.MkdirAll(filepath.Join(d, "trip", "day 1"), 0o755)
	os.WriteFile(filepath.Join(d, "readme.txt"), []byte(strings.Repeat("Labas, pasauli! ", 2000)), 0o644)
	os.WriteFile(filepath.Join(d, "trip", "day 1", "ąčę.txt"), []byte("lietuviškos raidės"), 0o644)
	os.WriteFile(filepath.Join(d, "trip", "data.bin"), bytes.Repeat([]byte{1, 2, 3, 250}, 50000), 0o644)
	return d
}

func TestRoundTripAllFormats(t *testing.T) {
	src := makeTree(t)
	for _, f := range []string{"zip", "tar", "tar.gz", "tar.xz", "tar.zst"} {
		for _, pw := range []string{"", "slaptas"} {
			if pw != "" && f != "zip" {
				continue
			}
			out := filepath.Join(t.TempDir(), "a."+f)
			j := &job{}
			if err := create(out, f, 2, pw, []string{src}, j); err != nil {
				t.Fatalf("%s create: %v", f, err)
			}
			if got := formatOf(out); got != f {
				t.Fatalf("formatOf %s = %s", f, got)
			}
			info, err := list(out, pw)
			if err != nil {
				t.Fatalf("%s list: %v", f, err)
			}
			if info.Files != 3 || info.Enc != (pw != "") {
				t.Fatalf("%s: files %d enc %v", f, info.Files, info.Enc)
			}
			if pw != "" {
				if err := extract(out, t.TempDir(), "", nil, false, &job{}); err != errPassword {
					t.Fatalf("no password: %v", err)
				}
				if err := extract(out, t.TempDir(), "wrong", nil, false, &job{}); err != errPassword {
					t.Fatalf("wrong password: %v", err)
				}
			}
			dst := t.TempDir()
			if err := extract(out, dst, pw, nil, false, &job{}); err != nil {
				t.Fatalf("%s extract: %v", f, err)
			}
			b, err := os.ReadFile(filepath.Join(dst, "photos", "trip", "day 1", "ąčę.txt"))
			if err != nil || string(b) != "lietuviškos raidės" {
				t.Fatalf("%s content: %q %v", f, b, err)
			}
			tj := &job{}
			if err := extract(out, "", pw, nil, true, tj); err != nil || len(tj.p.Bad) > 0 || tj.p.Files != 3 {
				t.Fatalf("%s test: %v %v %d", f, err, tj.p.Bad, tj.p.Files)
			}
			// only one folder
			dst2 := t.TempDir()
			if err := extract(out, dst2, pw, []string{"photos/trip/day 1"}, false, &job{}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dst2, "photos", "readme.txt")); err == nil {
				t.Fatalf("%s: extracted a file that was not chosen", f)
			}
			if _, err := os.Stat(filepath.Join(dst2, "photos", "trip", "day 1", "ąčę.txt")); err != nil {
				t.Fatalf("%s: chosen file missing", f)
			}
		}
	}
}

func TestSevenZip(t *testing.T) {
	info, err := list("testdata/plain.7z", "")
	if err != nil || info.Files != 2 {
		t.Fatalf("list 7z: %v %+v", err, info)
	}
	dst := t.TempDir()
	if err := extract("testdata/plain.7z", dst, "", nil, false, &job{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "src7", "inner", "b.txt")); string(b) != "inner file\n" {
		t.Fatalf("7z content %q", b)
	}
	if err := extract("testdata/secret.7z", t.TempDir(), "labas", nil, false, &job{}); err != nil {
		t.Fatalf("7z with password: %v", err)
	}
	if err := extract("testdata/secret.7z", t.TempDir(), "blogas", nil, false, &job{}); err == nil {
		t.Fatal("7z wrong password accepted")
	}
}

func TestSafeNames(t *testing.T) {
	for in, want := range map[string]string{"../../etc/passwd": "etc/passwd", `C:\Windows\x.dll`: "Windows/x.dll", "/abs/file": "abs/file", "a/../../b": "b", "ok/file.txt": "ok/file.txt"} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFolderFor(t *testing.T) {
	d := t.TempDir()
	if got := folderFor(filepath.Join(d, "backup.tar.gz")); got != filepath.Join(d, "backup") {
		t.Fatal(got)
	}
	os.Mkdir(filepath.Join(d, "photos"), 0o755)
	if got := folderFor(filepath.Join(d, "photos.zip")); got != filepath.Join(d, "photos (2)") {
		t.Fatal(got)
	}
}
