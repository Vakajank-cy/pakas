module pakas

go 1.25.0

require (
	github.com/bodgit/sevenzip v1.6.5
	github.com/klauspost/compress v1.21.0
	github.com/nwaples/rardecode/v2 v2.4.6
	github.com/ulikunitz/xz v0.5.18
	github.com/wailsapp/go-webview2 v0.0.0-00010101000000-000000000000
	github.com/yeka/zip v0.0.0-20231116150916-03d6312748a9
	golang.org/x/sys v0.40.0
)

require (
	github.com/andybalholm/brotli v1.2.2 // indirect
	github.com/bodgit/plumbing v1.3.0 // indirect
	github.com/bodgit/windows v1.0.1 // indirect
	github.com/hashicorp/golang-lru/v2 v2.0.7 // indirect
	github.com/jchv/go-winloader v0.0.0-20210711035445-715c2860da7e // indirect
	github.com/pierrec/lz4/v4 v4.1.27 // indirect
	github.com/spf13/afero v1.15.0 // indirect
	github.com/stangelandcl/ppmd v0.1.1 // indirect
	go4.org v0.0.0-20260112195520-a5071408f32f // indirect
	golang.org/x/crypto v0.46.0 // indirect
	golang.org/x/text v0.40.0 // indirect
)

replace (
	github.com/jchv/go-winloader => ./third_party/go-winloader
	github.com/wailsapp/go-webview2 => ./third_party/go-webview2
)
