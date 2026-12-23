package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	comdlg32           = windows.NewLazySystemDLL("comdlg32.dll")
	pGetOpenFileNameW  = comdlg32.NewProc("GetOpenFileNameW")
	pSHBrowseForFolder = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromID   = shell32.NewProc("SHGetPathFromIDListW")
	pCoTaskMemFreeP    = ole32.NewProc("CoTaskMemFree")
	pSHChangeNotify    = shell32.NewProc("SHChangeNotify")
)

type openFileName struct {
	StructSize      uint32
	Owner           uintptr
	Instance        uintptr
	Filter          *uint16
	CustomFilter    *uint16
	MaxCustFilter   uint32
	FilterIndex     uint32
	File            *uint16
	MaxFile         uint32
	FileTitle       *uint16
	MaxFileTitle    uint32
	InitialDir      *uint16
	Title           *uint16
	Flags           uint32
	FileOffset      uint16
	FileExtension   uint16
	DefExt          *uint16
	CustData        uintptr
	FnHook          uintptr
	TemplateName    *uint16
	PvReserved      uintptr
	DwReserved      uint32
	FlagsEx         uint32
}

func filterString(parts ...string) *uint16 {
	b, _ := windows.UTF16FromString(strings.Join(parts, "\x00") + "\x00")
	return &b[0]
}

// openDialog shows the Windows "Open" window on the UI thread.
func openDialog(multi bool, filter *uint16) []string {
	ch := make(chan []string, 1)
	onUI(func() {
		buf := make([]uint16, 65536)
		ofn := openFileName{Owner: hwnd, Filter: filter, File: &buf[0], MaxFile: uint32(len(buf)), Title: u16("Zipbox"),
			Flags: 0x00080000 | 0x00001000 | 0x00000800 | 0x00000008} // EXPLORER | FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR
		if multi {
			ofn.Flags |= 0x00000200 // ALLOWMULTISELECT
		}
		ofn.StructSize = uint32(unsafe.Sizeof(ofn))
		r, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
		if r == 0 {
			ch <- nil
			return
		}
		// one file: the full path; several: the folder, then the names, separated by zeros
		var parts []string
		start := 0
		for i, c := range buf {
			if c == 0 {
				if i == start {
					break
				}
				parts = append(parts, windows.UTF16ToString(buf[start:i]))
				start = i + 1
			}
		}
		if len(parts) <= 1 {
			ch <- parts
			return
		}
		var out []string
		for _, n := range parts[1:] {
			out = append(out, filepath.Join(parts[0], n))
		}
		ch <- out
	})
	return <-ch
}

var archiveExts = []string{".zip", ".7z", ".rar", ".tar", ".gz", ".tgz", ".bz2", ".tbz2", ".xz", ".txz", ".zst", ".tzst", ".jar", ".apk", ".ipa"}

func pickArchive() string {
	pat := "*" + strings.Join(archiveExts, ";*")
	r := openDialog(false, filterString(L("Archyvai", "Archives"), pat, L("Visi failai", "All files"), "*.*"))
	if len(r) == 0 {
		return ""
	}
	return r[0]
}

func pickFiles() []string {
	return openDialog(true, filterString(L("Visi failai", "All files"), "*.*"))
}

type browseInfo struct {
	Owner       uintptr
	Root        uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	Callback    uintptr
	LParam      uintptr
	Image       int32
}

func pickFolder(start string) string {
	ch := make(chan string, 1)
	onUI(func() {
		name := make([]uint16, 260)
		bi := browseInfo{Owner: hwnd, DisplayName: &name[0], Title: u16(L("Pasirink aplanką", "Choose a folder")), Flags: 0x0001 | 0x0040}
		pidl, _, _ := pSHBrowseForFolder.Call(uintptr(unsafe.Pointer(&bi)))
		if pidl == 0 {
			ch <- ""
			return
		}
		defer pCoTaskMemFreeP.Call(pidl)
		path := make([]uint16, 1024)
		pSHGetPathFromID.Call(pidl, uintptr(unsafe.Pointer(&path[0])))
		ch <- windows.UTF16ToString(path)
	})
	return <-ch
}

func revealPath(p string) {
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		exec.Command("explorer.exe", "/select,", p).Start()
		return
	}
	exec.Command("explorer.exe", p).Start()
}

func jobDone(p Progress) {
	if hwnd != 0 {
		pFlashWindow.Call(hwnd, 1)
	}
}

// ---------- right-click menu ----------

var shellLang = "en"

func shellText(key string) string {
	t := map[string]map[string]string{
		"open":    {"lt": "Atidaryti su Zipbox", "en": "Open with Zipbox", "ru": "Открыть в Zipbox"},
		"extract": {"lt": "Išskleisti čia (Zipbox)", "en": "Extract here (Zipbox)", "ru": "Распаковать сюда (Zipbox)"},
		"zip":     {"lt": "Suspausti į ZIP (Zipbox)", "en": "Compress to ZIP (Zipbox)", "ru": "Сжать в ZIP (Zipbox)"},
	}[key]
	if v := t[shellLang]; v != "" {
		return v
	}
	return t["en"]
}

const classes = `Software\Classes`

func setVerb(base, verb, label, cmd, icon string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, classes+`\`+base+`\shell\`+verb, registry.SET_VALUE)
	if err != nil {
		return err
	}
	k.SetStringValue("MUIVerb", label)
	k.SetStringValue("Icon", icon)
	k.Close()
	c, _, err := registry.CreateKey(registry.CURRENT_USER, classes+`\`+base+`\shell\`+verb+`\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.SetStringValue("", cmd)
}

func delTree(path string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err == nil {
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, s := range subs {
			delTree(path + `\` + s)
		}
	}
	registry.DeleteKey(registry.CURRENT_USER, path)
}

func shellOn() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, classes+`\*\shell\Pakas.Zip`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// setShell adds (or removes) "Open with Zipbox", "Extract here" and "Compress to ZIP" to the right-click menu, only for this user.
func setShell(on bool) error {
	exe, _ := os.Executable()
	q := `"` + exe + `"`
	if !on {
		delTree(classes + `\*\shell\Pakas.Zip`)
		delTree(classes + `\Directory\shell\Pakas.Zip`)
		delTree(classes + `\Pakas.Archive`)
		for _, e := range archiveExts {
			delTree(classes + `\SystemFileAssociations\` + e + `\shell\Pakas.Open`)
			delTree(classes + `\SystemFileAssociations\` + e + `\shell\Pakas.Extract`)
			if k, err := registry.OpenKey(registry.CURRENT_USER, classes+`\`+e+`\OpenWithProgids`, registry.SET_VALUE); err == nil {
				k.DeleteValue("Pakas.Archive")
				k.Close()
			}
		}
		pSHChangeNotify.Call(0x08000000, 0, 0, 0)
		return nil
	}
	if err := setVerb("*", "Pakas.Zip", shellText("zip"), q+` --zip "%1"`, exe); err != nil {
		return err
	}
	setVerb("Directory", "Pakas.Zip", shellText("zip"), q+` --zip "%1"`, exe)
	// a file type so Zipbox is offered in "Open with"
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, classes+`\Pakas.Archive`, registry.SET_VALUE); err == nil {
		k.SetStringValue("", "Zipbox archive")
		k.Close()
	}
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, classes+`\Pakas.Archive\DefaultIcon`, registry.SET_VALUE); err == nil {
		k.SetStringValue("", exe+",0")
		k.Close()
	}
	setVerb("Pakas.Archive", "open", shellText("open"), q+` "%1"`, exe)
	for _, e := range archiveExts {
		setVerb(`SystemFileAssociations\`+e, "Pakas.Open", shellText("open"), q+` "%1"`, exe)
		setVerb(`SystemFileAssociations\`+e, "Pakas.Extract", shellText("extract"), q+` --x "%1"`, exe)
		if k, _, err := registry.CreateKey(registry.CURRENT_USER, classes+`\`+e+`\OpenWithProgids`, registry.SET_VALUE); err == nil {
			k.SetStringValue("Pakas.Archive", "")
			k.Close()
		}
	}
	pSHChangeNotify.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED
	return nil
}
