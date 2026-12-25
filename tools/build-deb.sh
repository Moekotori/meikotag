#!/usr/bin/env bash
# Package the tested binary, its license notices and the standard XDG launcher.
# No maintainer scripts, default MIME handlers or per-user settings are needed.
set -euo pipefail
root=$1
version=$2
arch=$3
output=$4
case $arch in amd64|arm64) ;; *) exit 1 ;; esac
pkg=$(mktemp -d "${TMPDIR:-/tmp}/meikotag-deb.XXXXXXXX")
trap 'rm -rf -- "$pkg"' EXIT
usr="$pkg/usr"
doc="$usr/share/doc/meikotag"
install -d "$pkg/DEBIAN" "$usr/bin" "$doc"
install -Dm755 "$root/MeikoTag" "$usr/lib/meikotag/meikotag"
ln -s ../lib/meikotag/meikotag "$usr/bin/meikotag"
install -Dm644 "$root/meikotag.desktop" "$usr/share/applications/meikotag.desktop"
install -Dm644 "$root/meikotag.png" "$usr/share/icons/hicolor/256x256/apps/meikotag.png"
install -Dm644 "$root/meikotag-mime.xml" "$usr/share/mime/packages/meikotag.xml"
install -Dm644 "$root/meikotag.svg" "$usr/share/icons/hicolor/scalable/apps/meikotag.svg"
cp -R "$root"/{docs,licenses,*.md} "$doc/"
install -m644 "$root/LICENSE" "$doc/copyright"
chmod 755 "$pkg"
cat > "$pkg/DEBIAN/control" <<EOF
Package: meikotag
Version: $version
Architecture: $arch
Maintainer: Moekotori <78641869+Moekotori@users.noreply.github.com>
Section: sound
Priority: optional
Installed-Size: $(du -sk "$usr" | cut -f1)
Depends: libc6 (>= 2.34), libgtk-4-1 (>= 4.14), shared-mime-info
Recommends: fonts-noto-cjk, libpulse0 | libasound2t64 | libasound2, xdg-utils
Suggests: ffmpeg, libchromaprint-tools
Homepage: https://github.com/Moekotori/meikotag
Description: Desktop audio tag and lyric editor
 Edit music metadata, cover art and timed lyrics with a local SQLite
 library. Includes batch editing, file organization and audio preview.
EOF
dpkg-deb --root-owner-group -Zxz -z2 --build "$pkg" "$output"
[[ $(dpkg-deb -f "$output" Architecture) == "$arch" ]]
[[ $(dpkg-deb -f "$output" Version) == "$version" ]]
