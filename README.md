<p align="center"><img src="icon.png" width="110" alt="Zipbox icon"></p>

<h1 align="center">Zipbox</h1>

<p align="center"><b>My own archive app, like 7-Zip but simple and modern.</b><br>
Opens ZIP, 7Z, RAR, TAR, GZ, BZ2, XZ and ZST. Creates ZIP (also with an AES-256 password) and TAR.GZ, TAR.XZ, TAR.ZST.<br>
Windows, Mac and Linux. Lithuanian, English and Russian. Free and open source.</p>

<p align="center"><a href="https://github.com/Vakajank-cy/pakas/releases/latest">Download</a></p>

<p align="center"><img src="docs/archive.png" width="680" alt="An archive opened in Zipbox"></p>

## What it does

1. **Opens** ZIP (and JAR, APK, IPA, DOCX…), 7Z, RAR, TAR, TAR.GZ, TAR.BZ2, TAR.XZ, TAR.ZST and single GZ, BZ2, XZ, ZST files.
2. **Password-protected archives**: ZIP (ZipCrypto and AES), 7Z and RAR.
3. **Browse folders** inside the archive with a path bar, sizes and dates.
4. **Search** every file in the archive by name.
5. **Extract all** to a folder you choose, **Extract here** (into a folder named after the archive) or **Extract only selected** files and folders.
6. **Test** an archive: every file is read and checked, damaged files are listed.
7. **Create** ZIP, TAR.GZ, TAR.XZ, TAR.ZST or TAR from files and folders.
8. **Three compression levels**: fast, normal, best.
9. **AES-256 password** for new ZIP files (opens in 7-Zip, WinRAR and on a Mac).
10. **Progress** with speed, time left and the current file, and **Cancel**.
11. **Archive details**: format, file count, packed and unpacked size, compression ratio.
12. **Recent archives** on the start screen.
13. **Right-click menu** (Windows): "Open with Zipbox", "Extract here", "Compress to ZIP", and Zipbox in "Open with".
14. **Safe extraction**: names like `../../file` or `C:\Windows\…` can never write outside the chosen folder.
15. **Never overwrites** your archives or folders by accident: `photos (2)`, `photos (3)`…
16. Lithuanian letters and other Unicode names work in every format.
17. Updates itself (Windows) and runs without installation.

## Download

| Computer | File |
| --- | --- |
| Windows 10 / 11 | `Zipbox.exe` (no installation) |
| Mac | `Zipbox-x.y.z-mac-arm64.zip` (Apple chip) or `-mac-x64.zip` (Intel) |
| Linux | `.AppImage` or `.deb` |

From the command line: `Zipbox archive.7z` opens it, `Zipbox --x archive.zip` extracts it next to itself, `Zipbox --zip folder` makes `folder.zip`.

## How it works

One Go program with the window from my other apps (WebView2 on Windows, an app window on Mac and Linux). Archives are read with
[bodgit/sevenzip](https://github.com/bodgit/sevenzip), [nwaples/rardecode](https://github.com/nwaples/rardecode), [yeka/zip](https://github.com/yeka/zip),
[ulikunitz/xz](https://github.com/ulikunitz/xz) and [klauspost/compress](https://github.com/klauspost/compress), plus Go's own zip, tar, gzip and bzip2.
Writing 7Z and RAR is not possible with these libraries, so Zipbox makes ZIP and TAR archives.

```bash
go test ./...      # creates, lists, tests and extracts every format, with and without a password
GOOS=windows go build -ldflags "-H windowsgui" -o Zipbox.exe .
```

## Lietuviškai

**Zipbox** – mano archyvų programa, kaip 7-Zip, tik paprastesnė: atidaro ZIP, 7Z, RAR, TAR, GZ, XZ, ZST (ir su slaptažodžiu), leidžia naršyti, ieškoti, išskleisti viską ar tik pažymėtus failus, patikrinti archyvą ir sukurti naują ZIP (su AES-256 slaptažodžiu) ar TAR.GZ / TAR.XZ / TAR.ZST. Windows dešinio pelės klavišo meniu: „Išskleisti čia“ ir „Suspausti į ZIP“.

## License

[MIT](LICENSE) © 2026 Vakaris Jonas Jankauskas
