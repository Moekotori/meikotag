#!/usr/bin/env bash
# Install for the current desktop user. Leave MIME defaults unchanged.
set -euo pipefail
cd "$(dirname "$0")"
data=${XDG_DATA_HOME:-"$HOME/.local/share"}
[[ "$data" == /* && "$data" != *$'\n'* && "$data" != *$'\r'* ]] || { echo "Invalid XDG_DATA_HOME" >&2; exit 1; }
dir="$data/meikotag/bin"
apps="$data/applications"
icons="$data/icons/hicolor/256x256/apps"
scalable="$data/icons/hicolor/scalable/apps"
mime="$data/mime"
install -d "$dir" "$apps" "$icons" "$scalable" "$mime/packages"
tmp=$(mktemp -d "$dir/.install.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
install -m 755 MeikoTag "$tmp/meikotag"
install -m 644 meikotag.png "$icons/meikotag.png"
install -m 644 meikotag.svg "$scalable/meikotag.svg"
install -m 644 meikotag-mime.xml "$mime/packages/meikotag.xml"
# Escape both the desktop entry value and the Exec argument, including % fields.
escaped=$(printf '%s' "$dir" | sed -e 's/[\\"$`]/\\&/g' -e 's/\\/\\\\/g' -e 's/%/%%/g')
while IFS= read -r line; do
    case "$line" in
        Exec=*)
            # GIO checks the first word for existence before expanding %%.
            # Use a fixed program in this case, never a shell command.
            if [[ $dir == *%* ]]; then
                printf 'Exec=/usr/bin/env -C "%s" ./meikotag --desktop -- %%F\n' "$escaped"
            else
                printf 'Exec="%s/meikotag" --desktop -- %%F\n' "$escaped"
            fi ;;
        *) printf '%s\n' "$line" ;;
    esac
done < meikotag.desktop > "$tmp/meikotag.desktop"
mv -fT "$tmp/meikotag" "$dir/meikotag"
install -m 644 "$tmp/meikotag.desktop" "$apps/meikotag.desktop"
if command -v update-mime-database >/dev/null; then update-mime-database "$mime"; fi
if command -v update-desktop-database >/dev/null; then update-desktop-database "$apps"; fi
echo "$dir/meikotag"
