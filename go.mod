module meikotag

go 1.27.3

toolchain go1.27.5

require (
	github.com/egoist/mygo v1.0.0-beta.14
	github.com/go-text/typesetting v0.3.5
	github.com/mattn/go-sqlite3 v1.14.55
	github.com/pion/opus v0.2.0
	go.senan.xyz/taglib v0.15.1
	golang.org/x/image v0.46.0
	golang.org/x/sys v0.50.0
	golang.org/x/text v0.43.0
)

require (
	github.com/cloudflare/circl v1.6.2 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/icza/bitio v1.1.0 // indirect
	github.com/jfreymuth/oggvorbis v1.0.6 // indirect
	github.com/mewkiz/flac v1.0.14 // indirect
	github.com/mewkiz/pkg v0.0.0-20250417130911-3f050ff8c56d // indirect
	github.com/mewpkg/term v0.0.0-20241026122259-37a80af23985 // indirect
	github.com/tetratelabs/wazero v1.11.1-0.20260428013916-2bbd517b7633 // indirect
	github.com/tphakala/go-aac v0.7.1 // indirect
	github.com/tphakala/go-mp3 v0.4.0 // indirect
	github.com/tphakala/simd v1.16.0 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/net v0.59.0 // indirect
)

ignore (
	./build
	./scratch
)
