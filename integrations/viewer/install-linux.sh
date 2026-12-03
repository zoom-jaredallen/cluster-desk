#!/bin/sh
set -eu
for tool in zenity python3 kubectl virtctl xdg-mime; do command -v "$tool" >/dev/null; done
dir=${XDG_DATA_HOME:-"$HOME/.local/share"}
case "$dir" in *[!a-zA-Z0-9_./-]*) echo "Use a simple XDG_DATA_HOME path" >&2; exit 1;; esac
desktop="$dir/applications/clusterdesk-viewer.desktop"
test ! -e "$desktop" && test ! -e "$dir/clusterdesk/launcher.py" || { echo "Viewer already installed" >&2; exit 1; }
mkdir -p "$dir/applications" "$dir/clusterdesk"
install -m 644 "$(dirname "$0")/launcher.py" "$dir/clusterdesk/launcher.py"
cat >"$desktop" <<END
[Desktop Entry]
Type=Application
Name=Cluster Desk viewer
Exec=python3 $dir/clusterdesk/launcher.py %u
NoDisplay=true
Terminal=false
MimeType=x-scheme-handler/clusterdesk;
END
xdg-mime default clusterdesk-viewer.desktop x-scheme-handler/clusterdesk
