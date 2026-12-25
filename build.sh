#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
host=$(go env GOHOSTOS)
native=$(go env GOHOSTARCH)
system=$host
arch=$native
case "${MEIKOTAG_TARGET:-native}" in
    native) ;;
    linux-amd64|linux-arm64) system=linux; arch=${MEIKOTAG_TARGET#linux-} ;;
    macos-universal) system=darwin ;;
    *) echo "Unknown MEIKOTAG_TARGET" >&2; exit 1 ;;
esac
if [[ "$host" != linux && "$host" != darwin ]]; then
    echo "Use build.ps1 for Windows" >&2; exit 1
fi
if [[ "$system" == darwin ]]; then arches=(arm64 amd64); else arches=("$arch"); fi
version=$(sed -n 's/^const Version = "\([0-9.]*\)"$/\1/p' internal/uiapp/style.go)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Invalid app version" >&2; exit 1; }
if [[ ${GITHUB_REF_TYPE:-} == tag && ${GITHUB_REF_NAME:-} != "v$version" ]]; then
    echo "Tag and app version differ" >&2
    exit 1
fi
export CGO_ENABLED=1 GOOS="$host" GOARCH="$native"
mkdir -p build
stage=$(mktemp -d "${TMPDIR:-/tmp}/meikotag.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
stage=$(cd "$stage" && pwd -P)
go mod download github.com/egoist/mygo
source_dir=$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)
go run ./tools/mygo "$source_dir" "$stage/mygo" "$system" "${arches[@]}"
modfile="$stage/native.mod"
cp go.mod "$modfile"
cp go.sum "$stage/native.sum"
go mod edit "-modfile=$modfile" "-replace=github.com/egoist/mygo=$stage/mygo"
tags=sqlite_fts5,meiko_native
if [[ ${1:-} == --test ]]; then
    [[ "$system" == "$host" && "$arch" == "$native" ]] || { echo "Run tests on the target system" >&2; exit 1; }
    go test "-modfile=$modfile" -tags "$tags" -timeout 20s \
        -run '^Test(ModuleBoundaries|UnixPathIndex|UnixLyricCase|LinkedRenameSelection|Containers|FailedReplacePreservesUndo|StableRelease|DownloadSources|AboutEchoVisibility|EditingModeRestored|WelcomeEchoDiscovery|EchoSelection|EchoStandaloneSaves|EchoGuardedRequest|EchoFailedRequest|EchoCompletion|EchoCompletionRejectsPartialSelection|ReviewUndoBPM|SteamRejectsCommunity|ShortcutCellSave|ShortcutListAndDialogs|FinderOpen|Desktop.*|Exclusive|StagedPathReplacedWithSameStamp|CoverExportStaged|CoverAndExport|MovedMissingAndReturn|UnmarkedUnicodeLyrics)$' \
        . ./tools ./internal/echo ./internal/filemove ./internal/lyrics ./internal/organize ./internal/library ./internal/media ./internal/update ./internal/uiapp
fi
root="$stage/MeikoTag"
mkdir -p "$root/docs"
cp -R LICENSE licenses THIRD_PARTY.md PERFORMANCE.md "$root/"
cp docs/audio-formats.md "$root/docs/"
for doc in README.md GUIDE.md; do
    sed -e '/^!\[.*\](docs\//d' -e '/^<p align="center"><img src=/d' "$doc" > "$root/$doc"
done
logo=internal/uiapp/assets/logo.png
compile() {
    local cpu=$1 output=$2 cc=${CC:-cc} ld="-s -w"
    local cflags=${CGO_CFLAGS:--O2 -g} linkflags=${CGO_LDFLAGS:--O2 -g}
    if [[ "$system" == darwin && "$host" == darwin ]]; then
        cc=clang
        export MACOSX_DEPLOYMENT_TARGET=13.0
    elif [[ "$system" != "$host" || "$cpu" != "$native" || ${MEIKOTAG_TARGET:-native} != native ]]; then
        local target=x86_64
        [[ "$cpu" == arm64 ]] && target=aarch64
        if [[ "$system" == darwin ]]; then
            cc="zig cc -target $target-macos.13.0"
            ld="$ld -linkmode=internal"
        else
            cc="zig cc -target $target-linux-gnu.2.31"
        fi
        cflags="-O2 -g0"
        linkflags="-O2 -g0"
    fi
    GOOS="$system" GOARCH="$cpu" CC="$cc" CGO_CFLAGS="$cflags" CGO_LDFLAGS="$linkflags" \
        go build "-modfile=$modfile" -trimpath -tags "$tags" -ldflags "$ld" -o "$output" .
}
case "$system" in
    linux)
        case "$arch" in
            amd64) cpu=x64 ;;
            arm64) cpu=arm64 ;;
            *) echo "Unsupported Linux architecture: $arch" >&2; exit 1 ;;
        esac
        compile "$arch" "$root/MeikoTag"
        cp "$logo" "$root/meikotag.png"
        cp resources/meikotag.desktop resources/meikotag-mime.xml "$root/"
        cp internal/uiapp/assets/logo.svg "$root/meikotag.svg"
        cp tools/install-linux.sh "$root/install.sh"
        chmod 755 "$root/install.sh"
        name="MeikoTag-linux-$cpu.tar.gz"
        tar -C "$stage" -czf "$stage/$name" MeikoTag
        tar -tzf "$stage/$name" >/dev/null
        if command -v dpkg-deb >/dev/null; then
            deb="MeikoTag-linux-$cpu.deb"
            bash tools/build-deb.sh "$root" "$version" "$arch" "$stage/$deb"
            cp "$stage/$deb" "build/$deb"
            echo "build/$deb"
        fi
        ;;
    darwin)
        app="$root/MeikoTag.app"
        contents="$app/Contents"
        icons="$stage/MeikoTag.iconset"
        mkdir -p "$contents/MacOS" "$contents/Resources" "$icons"
        sed "s/@VERSION@/$version/g" resources/Info.plist > "$contents/Info.plist"
        compile arm64 "$stage/arm64"
        compile amd64 "$stage/x86_64"
        exe="$contents/MacOS/MeikoTag"
        name=MeikoTag-macos-universal.zip
        if [[ "$host" == darwin ]]; then
            plutil -lint "$contents/Info.plist"
            for size in 16 32 128 256 512; do
                sips -z "$size" "$size" "$logo" --out "$icons/icon_${size}x${size}.png" >/dev/null
                sips -z "$((size*2))" "$((size*2))" "$logo" --out "$icons/icon_${size}x${size}@2x.png" >/dev/null
            done
            iconutil -c icns "$icons" -o "$contents/Resources/MeikoTag.icns"
            lipo -create "$stage/arm64" "$stage/x86_64" -output "$exe"
            lipo "$exe" -verify_arch arm64 x86_64
            codesign --force --sign - --timestamp=none "$app"
            codesign --verify --strict --all-architectures "$app"
            ditto -c -k --keepParent "$root" "$stage/$name"
        else
            # Local cross-build for testing. Releases are always built on a Mac.
            python3 -c 'import plistlib,sys; plistlib.load(open(sys.argv[1], "rb"))' "$contents/Info.plist"
            for size in 16 32 128 256 512 1024; do
                rsvg-convert -w "$size" -h "$size" -o "$icons/$size.png" internal/uiapp/assets/logo.svg
            done
            png2icns "$contents/Resources/MeikoTag.icns" "$icons"/*.png
            llvm-lipo -create "$stage/arm64" "$stage/x86_64" -output "$exe"
            llvm-lipo "$exe" -verify_arch arm64 x86_64
            rcodesign sign --timestamp-url none "$app"
            llvm-lipo "$exe" -verify_arch arm64 x86_64
            test -s "$contents/_CodeSignature/CodeResources" && test -x "$exe" || exit 1
            (cd "$stage" && zip -qr "$name" MeikoTag)
        fi
        ;;
    *) echo "Use build.ps1 for Windows" >&2; exit 1 ;;
esac
cp "$stage/$name" "build/$name"
echo "build/$name"
