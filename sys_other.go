//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var isMac = runtime.GOOS == "darwin"

func zenity(args ...string) string {
	for _, p := range []string{"zenity", "kdialog"} {
		if _, err := exec.LookPath(p); err != nil {
			continue
		}
		if p == "kdialog" {
			// kdialog has other flags; only the common cases are mapped
			m := map[string][]string{"--file-selection": {"--getopenfilename"}, "--directory": {"--getexistingdirectory"}}
			var ka []string
			for _, a := range args {
				if v, ok := m[a]; ok {
					ka = append(ka, v...)
				}
			}
			args = ka
		}
		b, err := exec.Command(p, args...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	return ""
}

func osa(script string) string {
	b, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func pickArchive() string {
	if isMac {
		return osa(`POSIX path of (choose file with prompt "Zipbox")`)
	}
	return zenity("--file-selection", "--title=Zipbox")
}

func pickFiles() []string {
	var s string
	if isMac {
		s = osa(`set fs to choose file with prompt "Zipbox" with multiple selections allowed
set out to ""
repeat with f in fs
set out to out & POSIX path of f & linefeed
end repeat
return out`)
	} else {
		s = strings.ReplaceAll(zenity("--file-selection", "--multiple", "--separator=\n", "--title=Zipbox"), "\r", "")
	}
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func pickFolder(start string) string {
	if isMac {
		return strings.TrimSuffix(osa(`POSIX path of (choose folder with prompt "Zipbox")`), "/")
	}
	return zenity("--file-selection", "--directory", "--title=Zipbox")
}

func revealPath(p string) {
	if isMac {
		exec.Command("open", "-R", p).Start()
		return
	}
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		p = filepath.Dir(p)
	}
	exec.Command("xdg-open", p).Start()
}

func shellOn() bool          { return false }
func setShell(on bool) error { return nil }
func jobDone(p Progress)     {}
