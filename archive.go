package main

// The archive engine: open, list, test, extract and create archives.
// Reads: zip (also with a password), 7z (also with a password), rar, tar, tar.gz, tar.bz2, tar.xz, tar.zst, gz, bz2, xz, zst.
// Writes: zip (optionally AES-256 with a password), tar, tar.gz, tar.xz, tar.zst.

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/flate"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/klauspost/compress/zstd"
	"github.com/nwaples/rardecode/v2"
	"github.com/ulikunitz/xz"
	yzip "github.com/yeka/zip"
)

var (
	errPassword  = errors.New("password")
	errCancelled = errors.New("cancelled")
	errFormat    = errors.New("format")
)

// Entry is one file or folder inside an archive.
type Entry struct {
	Name  string `json:"name"` // always with forward slashes
	Size  int64  `json:"size"`
	Comp  int64  `json:"comp"` // packed size when known
	Mod   int64  `json:"mod"`
	Dir   bool   `json:"dir"`
	Enc   bool   `json:"enc"`
	index int
}

// Info describes an opened archive.
type Info struct {
	Path    string  `json:"path"`
	Format  string  `json:"format"`
	Size    int64   `json:"size"`  // archive file size
	Total   int64   `json:"total"` // unpacked size
	Files   int     `json:"files"`
	Enc     bool    `json:"enc"`
	Entries []Entry `json:"entries"`
}

// Progress of the running job, read by the page.
type Progress struct {
	Kind    string `json:"kind"` // extract, create, test
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	File    string `json:"file"`
	Files   int    `json:"files"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended"`
	Error   string `json:"error"`
	Result  string `json:"result"` // folder or archive made
	Bad     []string `json:"bad"`  // files that failed the test
}

type job struct {
	p      Progress
	done   atomic.Int64
	cancel atomic.Bool
}

func (j *job) count(n int) { j.done.Add(int64(n)) }

type countWriter struct {
	w io.Writer
	j *job
}

func (c countWriter) Write(b []byte) (int, error) {
	if c.j.cancel.Load() {
		return 0, errCancelled
	}
	n, err := c.w.Write(b)
	c.j.count(n)
	return n, err
}

type countReader struct {
	r io.Reader
	j *job
}

func (c countReader) Read(b []byte) (int, error) {
	if c.j.cancel.Load() {
		return 0, errCancelled
	}
	n, err := c.r.Read(b)
	c.j.count(n)
	return n, err
}

// formatOf decides the archive type from the name, then from the first bytes.
func formatOf(p string) string {
	n := strings.ToLower(p)
	for _, f := range [][2]string{{".tar.gz", "tar.gz"}, {".tgz", "tar.gz"}, {".tar.bz2", "tar.bz2"}, {".tbz2", "tar.bz2"}, {".tbz", "tar.bz2"},
		{".tar.xz", "tar.xz"}, {".txz", "tar.xz"}, {".tar.zst", "tar.zst"}, {".tzst", "tar.zst"}, {".tar", "tar"}} {
		if strings.HasSuffix(n, f[0]) {
			return f[1]
		}
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := make([]byte, 262)
	k, _ := io.ReadFull(f, h)
	h = h[:k]
	switch {
	case len(h) >= 4 && string(h[:4]) == "PK\x03\x04", len(h) >= 4 && string(h[:4]) == "PK\x05\x06":
		return "zip"
	case len(h) >= 6 && string(h[:6]) == "7z\xBC\xAF\x27\x1C":
		return "7z"
	case len(h) >= 7 && string(h[:7]) == "Rar!\x1A\x07\x00", len(h) >= 8 && string(h[:8]) == "Rar!\x1A\x07\x01\x00":
		return "rar"
	case len(h) >= 2 && h[0] == 0x1f && h[1] == 0x8b:
		return "gz"
	case len(h) >= 3 && string(h[:3]) == "BZh":
		return "bz2"
	case len(h) >= 6 && string(h[:6]) == "\xFD7zXZ\x00":
		return "xz"
	case len(h) >= 4 && string(h[:4]) == "\x28\xB5\x2F\xFD":
		return "zst"
	case len(h) >= 262 && string(h[257:262]) == "ustar":
		return "tar"
	}
	switch filepath.Ext(n) {
	case ".zip", ".jar", ".apk", ".ipa", ".docx", ".xlsx", ".pptx", ".odt", ".epub", ".nupkg", ".vsix", ".aar", ".whl":
		return "zip"
	case ".7z":
		return "7z"
	case ".rar":
		return "rar"
	}
	return ""
}

// decompressor wraps a compressed stream (for .tar.* and single files).
func decompressor(kind string, r io.Reader) (io.Reader, func(), error) {
	switch kind {
	case "gz":
		g, err := gzip.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		return g, func() { g.Close() }, nil
	case "bz2":
		return bzip2.NewReader(r), func() {}, nil
	case "xz":
		x, err := xz.NewReader(r)
		return x, func() {}, err
	case "zst":
		z, err := zstd.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		return z, z.Close, nil
	}
	return r, func() {}, nil
}

func tarKind(format string) (bool, string) {
	if format == "tar" {
		return true, ""
	}
	if strings.HasPrefix(format, "tar.") {
		return true, strings.TrimPrefix(format, "tar.")
	}
	return false, ""
}

// cleanName makes an entry name safe: no "..", no drive letters, no leading slash.
func cleanName(n string) string {
	n = strings.ReplaceAll(n, `\`, "/")
	n = path.Clean("/" + n)
	n = strings.TrimPrefix(n, "/")
	if i := strings.Index(n, ":"); i >= 0 && i < 3 {
		n = strings.TrimLeft(n[i+1:], "/")
	}
	if n == "." || n == ".." || strings.HasPrefix(n, "../") {
		return ""
	}
	return n
}

// list reads the table of contents.
func list(p, password string) (Info, error) {
	st, err := os.Stat(p)
	if err != nil {
		return Info{}, err
	}
	info := Info{Path: p, Format: formatOf(p), Size: st.Size()}
	var es []Entry
	switch info.Format {
	case "zip":
		z, err := yzip.OpenReader(p)
		if err != nil {
			return info, err
		}
		defer z.Close()
		for i, f := range z.File {
			es = append(es, Entry{Name: cleanName(f.Name), Size: int64(f.UncompressedSize64), Comp: int64(f.CompressedSize64), Mod: f.ModTime().Unix(), Dir: f.FileInfo().IsDir(), Enc: f.IsEncrypted(), index: i})
		}
	case "7z":
		z, err := sevenzip.OpenReaderWithPassword(p, password)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "password") || strings.Contains(err.Error(), "encrypted") {
				return info, errPassword
			}
			return info, err
		}
		defer z.Close()
		for i, f := range z.File {
			es = append(es, Entry{Name: cleanName(f.Name), Size: int64(f.UncompressedSize), Mod: f.Modified.Unix(), Dir: f.FileInfo().IsDir(), index: i})
		}
	case "rar":
		r, err := rardecode.OpenReader(p, rardecode.Password(password))
		if err != nil {
			return info, rarErr(err)
		}
		defer r.Close()
		for i := 0; ; i++ {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return info, rarErr(err)
			}
			es = append(es, Entry{Name: cleanName(h.Name), Size: h.UnPackedSize, Comp: h.PackedSize, Mod: h.ModificationTime.Unix(), Dir: h.IsDir, Enc: h.Encrypted, index: i})
		}
	case "gz", "bz2", "xz", "zst":
		name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		var size int64 = -1
		if info.Format == "gz" { // the size of the original is in the last 4 bytes (if under 4 GB)
			if f, err := os.Open(p); err == nil {
				if gz, err := gzip.NewReader(f); err == nil && gz.Name != "" {
					name = filepath.Base(gz.Name)
				}
				b := make([]byte, 4)
				if _, err := f.ReadAt(b, st.Size()-4); err == nil {
					size = int64(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
				}
				f.Close()
			}
		}
		es = append(es, Entry{Name: name, Size: size, Comp: st.Size(), Mod: st.ModTime().Unix()})
	default:
		if ok, kind := tarKind(info.Format); ok {
			f, err := os.Open(p)
			if err != nil {
				return info, err
			}
			defer f.Close()
			r, done, err := decompressor(kind, bufio.NewReaderSize(f, 1<<20))
			if err != nil {
				return info, err
			}
			defer done()
			tr := tar.NewReader(r)
			for i := 0; ; i++ {
				h, err := tr.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					return info, err
				}
				if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeRegA {
					continue
				}
				es = append(es, Entry{Name: cleanName(h.Name), Size: h.Size, Mod: h.ModTime.Unix(), Dir: h.Typeflag == tar.TypeDir, index: i})
			}
		} else {
			return info, errFormat
		}
	}
	for _, e := range es {
		if e.Name == "" {
			continue
		}
		if !e.Dir {
			info.Files++
			if e.Size > 0 {
				info.Total += e.Size
			}
		}
		if e.Enc {
			info.Enc = true
		}
		info.Entries = append(info.Entries, e)
	}
	sort.SliceStable(info.Entries, func(a, b int) bool { return info.Entries[a].Name < info.Entries[b].Name })
	return info, nil
}

func rarErr(err error) error {
	if err == rardecode.ErrArchivedFileEncrypted || err == rardecode.ErrArchiveEncrypted || err == rardecode.ErrBadPassword {
		return errPassword
	}
	return err
}

// wanted says whether an entry is in the chosen set (a chosen folder takes everything inside it).
func wanted(name string, pick map[string]bool) bool {
	if len(pick) == 0 {
		return true
	}
	for p := name; p != "" && p != "."; p = path.Dir(p) {
		if pick[p] {
			return true
		}
		if !strings.Contains(p, "/") {
			break
		}
	}
	return false
}

// writeOut saves one file under dest, refusing names that would end up outside it.
func writeOut(dest, name string, mod time.Time, r io.Reader, j *job) error {
	name = cleanName(name)
	if name == "" {
		return nil
	}
	target := filepath.Join(dest, filepath.FromSlash(name))
	if !strings.HasPrefix(target, filepath.Clean(dest)+string(os.PathSeparator)) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	j.p.File = name
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	_, err = io.Copy(countWriter{f, j}, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(target)
		return err
	}
	if !mod.IsZero() {
		os.Chtimes(target, mod, mod)
	}
	j.p.Files++
	return nil
}

func mkdirIn(dest, name string) {
	if name = cleanName(name); name != "" {
		os.MkdirAll(filepath.Join(dest, filepath.FromSlash(name)), 0o755)
	}
}

// extract unpacks the archive (or the chosen entries) into dest. With test=true nothing is written: every file is only read and checked.
func extract(p, dest, password string, names []string, test bool, j *job) error {
	pick := map[string]bool{}
	for _, n := range names {
		pick[cleanName(n)] = true
	}
	if !test {
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return err
		}
	}
	save := func(name string, mod time.Time, r io.Reader) error {
		if test {
			j.p.File = name
			_, err := io.Copy(countWriter{io.Discard, j}, r)
			if err != nil && err != errCancelled {
				j.p.Bad = append(j.p.Bad, name)
				return nil
			}
			j.p.Files++
			return err
		}
		return writeOut(dest, name, mod, r, j)
	}
	switch format := formatOf(p); format {
	case "zip":
		z, err := yzip.OpenReader(p)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, f := range z.File {
			if j.cancel.Load() {
				return errCancelled
			}
			name := cleanName(f.Name)
			if name == "" || !wanted(name, pick) {
				continue
			}
			if f.FileInfo().IsDir() {
				if !test {
					mkdirIn(dest, name)
				}
				continue
			}
			if f.IsEncrypted() {
				if password == "" {
					return errPassword
				}
				f.SetPassword(password)
			}
			rc, err := f.Open()
			if err != nil {
				if f.IsEncrypted() {
					return errPassword
				}
				return err
			}
			err = save(name, f.ModTime(), rc)
			rc.Close()
			if err != nil {
				if f.IsEncrypted() && !errors.Is(err, errCancelled) {
					return errPassword
				}
				return err
			}
		}
	case "7z":
		z, err := sevenzip.OpenReaderWithPassword(p, password)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, f := range z.File {
			if j.cancel.Load() {
				return errCancelled
			}
			name := cleanName(f.Name)
			if name == "" || !wanted(name, pick) {
				continue
			}
			if f.FileInfo().IsDir() {
				if !test {
					mkdirIn(dest, name)
				}
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			err = save(name, f.Modified, rc)
			rc.Close()
			if err != nil {
				return err
			}
		}
	case "rar":
		r, err := rardecode.OpenReader(p, rardecode.Password(password))
		if err != nil {
			return rarErr(err)
		}
		defer r.Close()
		for {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return rarErr(err)
			}
			name := cleanName(h.Name)
			if name == "" || !wanted(name, pick) {
				continue
			}
			if h.IsDir {
				if !test {
					mkdirIn(dest, name)
				}
				continue
			}
			if err := save(name, h.ModificationTime, r); err != nil {
				return rarErr(err)
			}
		}
	case "gz", "bz2", "xz", "zst":
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		r, done, err := decompressor(format, bufio.NewReaderSize(f, 1<<20))
		if err != nil {
			return err
		}
		defer done()
		name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if g, ok := r.(*gzip.Reader); ok && g.Name != "" {
			name = filepath.Base(g.Name)
		}
		return save(name, time.Time{}, r)
	default:
		ok, kind := tarKind(format)
		if !ok {
			return errFormat
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		r, done, err := decompressor(kind, bufio.NewReaderSize(f, 1<<20))
		if err != nil {
			return err
		}
		defer done()
		tr := tar.NewReader(r)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			name := cleanName(h.Name)
			if name == "" || !wanted(name, pick) {
				continue
			}
			switch h.Typeflag {
			case tar.TypeDir:
				if !test {
					mkdirIn(dest, name)
				}
			case tar.TypeReg, tar.TypeRegA:
				if err := save(name, h.ModTime, tr); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// ---------- creating archives ----------

type srcFile struct {
	path, name string
	info       fs.FileInfo
}

// gather lists every file under the chosen files and folders, with the name it gets inside the archive.
func gather(paths []string) ([]srcFile, int64, error) {
	var out []srcFile
	var total int64
	for _, p := range paths {
		p = filepath.Clean(p)
		base := filepath.Dir(p)
		err := filepath.Walk(p, func(fp string, fi fs.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			rel, _ := filepath.Rel(base, fp)
			out = append(out, srcFile{fp, filepath.ToSlash(rel), fi})
			if !fi.IsDir() {
				total += fi.Size()
			}
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

// create packs the files into dest. level: 1 fast, 2 normal, 3 best.
func create(dest, format string, level int, password string, paths []string, j *job) error {
	files, total, err := gather(paths)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("empty")
	}
	j.p.Total = total
	tmp := dest + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(out, 1<<20)
	fail := func(e error) error { out.Close(); os.Remove(tmp); return e }
	switch format {
	case "zip":
		if password != "" { // AES-256, which 7-Zip, WinRAR and macOS Archive Utility can open
			zw := yzip.NewWriter(bw)
			for _, f := range files {
				if j.cancel.Load() {
					return fail(errCancelled)
				}
				if f.info.IsDir() {
					continue
				}
				w, err := zw.Encrypt(f.name, password, yzip.AES256Encryption)
				if err != nil {
					return fail(err)
				}
				if err := copyFileTo(w, f, j); err != nil {
					return fail(err)
				}
			}
			if err := zw.Close(); err != nil {
				return fail(err)
			}
			break
		}
		zw := zip.NewWriter(bw)
		lv := map[int]int{1: flate.BestSpeed, 2: flate.DefaultCompression, 3: flate.BestCompression}[level]
		zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, lv) })
		for _, f := range files {
			if j.cancel.Load() {
				return fail(errCancelled)
			}
			h, _ := zip.FileInfoHeader(f.info)
			h.Name, h.Method = f.name, zip.Deflate
			if f.info.IsDir() {
				h.Name += "/"
				h.Method = zip.Store
			}
			w, err := zw.CreateHeader(h)
			if err != nil {
				return fail(err)
			}
			if !f.info.IsDir() {
				if err := copyFileTo(w, f, j); err != nil {
					return fail(err)
				}
			}
		}
		if err := zw.Close(); err != nil {
			return fail(err)
		}
	case "tar", "tar.gz", "tar.xz", "tar.zst":
		var cw io.WriteCloser = nopCloser{bw}
		switch format {
		case "tar.gz":
			cw, _ = gzip.NewWriterLevel(bw, map[int]int{1: gzip.BestSpeed, 2: gzip.DefaultCompression, 3: gzip.BestCompression}[level])
		case "tar.xz":
			cfg := xz.WriterConfig{DictCap: map[int]int{1: 1 << 20, 2: 8 << 20, 3: 64 << 20}[level]}
			if cw, err = cfg.NewWriter(bw); err != nil {
				return fail(err)
			}
		case "tar.zst":
			if cw, err = zstd.NewWriter(bw, zstd.WithEncoderLevel(map[int]zstd.EncoderLevel{1: zstd.SpeedFastest, 2: zstd.SpeedDefault, 3: zstd.SpeedBestCompression}[level])); err != nil {
				return fail(err)
			}
		}
		tw := tar.NewWriter(cw)
		for _, f := range files {
			if j.cancel.Load() {
				return fail(errCancelled)
			}
			h, err := tar.FileInfoHeader(f.info, "")
			if err != nil {
				return fail(err)
			}
			h.Name = f.name
			if f.info.IsDir() {
				h.Name += "/"
			}
			h.Uname, h.Gname = "", ""
			if err := tw.WriteHeader(h); err != nil {
				return fail(err)
			}
			if !f.info.IsDir() {
				if err := copyFileTo(tw, f, j); err != nil {
					return fail(err)
				}
			}
		}
		if err := tw.Close(); err != nil {
			return fail(err)
		}
		if err := cw.Close(); err != nil {
			return fail(err)
		}
	default:
		return fail(errFormat)
	}
	if err := bw.Flush(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(dest)
	return os.Rename(tmp, dest)
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func copyFileTo(w io.Writer, f srcFile, j *job) error {
	in, err := os.Open(f.path)
	if err != nil {
		return fmt.Errorf("%s: %w", f.name, err)
	}
	defer in.Close()
	j.p.File = f.name
	_, err = io.Copy(w, countReader{in, j})
	j.p.Files++
	return err
}

// freeName returns p, or "p (2)", "p (3)"… when p already exists.
func freeName(p string) string {
	if _, err := os.Stat(p); err != nil {
		return p
	}
	ext := ""
	base := p
	for _, e := range []string{".tar.gz", ".tar.xz", ".tar.zst", ".zip", ".tar"} {
		if strings.HasSuffix(strings.ToLower(p), e) {
			ext, base = p[len(p)-len(e):], p[:len(p)-len(e)]
		}
	}
	for i := 2; ; i++ {
		q := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(q); err != nil {
			return q
		}
	}
}

// folderFor is where "Extract here" puts an archive: a folder named after it next to it.
func folderFor(archive string) string {
	b := filepath.Base(archive)
	for _, e := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".tgz", ".tbz2", ".txz", ".tzst"} {
		if strings.HasSuffix(strings.ToLower(b), e) {
			b = b[:len(b)-len(e)]
		}
	}
	b = strings.TrimSuffix(b, filepath.Ext(b))
	return freeName(filepath.Join(filepath.Dir(archive), b))
}
