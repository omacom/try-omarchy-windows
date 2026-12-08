#!/bin/bash
# Record which aquamarine the disk runs, and with --check require the guest's
# patched rebuild from the local try-omarchy repository. A newer aquamarine
# source version from the signed repositories may replace the rebuild, with
# the Hyprland built against it; another build of the same source may not.
set -uo pipefail
label=$1
echo "== aquamarine at $label"
cat /usr/share/try-omarchy/compat-version
pacman -Q aquamarine try-omarchy-runtime hyprland
LC_ALL=C pacman -Qi aquamarine | grep -E '^(Version|Packager|Build Date) '
echo "-- every repository's aquamarine"
pacman -Sl | awk '$2 == "aquamarine"'
echo "-- local try-omarchy repository"
pacman -Sl try-omarchy
echo "-- pacman-layer ignore: $(/usr/local/lib/try-omarchy/pacman-layer ignore 2>&1)"
[[ ${2:-} == --check ]] || exit 0
set -e
installed=$(pacman -Q aquamarine | cut -d' ' -f2)
ours=$(pacman -Sl try-omarchy | awk '$2 == "aquamarine" {print $3}')
[[ -n $ours ]]
newest_source=${ours%-*}
while read -r repository version; do
  [[ $repository == try-omarchy ]] && continue
  if (( $(vercmp "${version%-*}" "$newest_source") > 0 )); then
    newest_source=${version%-*}
  fi
done < <(pacman -Sl | awk '$2 == "aquamarine" {print $1, $3}')
if [[ $newest_source == "${ours%-*}" ]]; then
  [[ $installed == "$ours" ]] || { echo "aquamarine $installed is not the guest's rebuild $ours"; exit 1; }
  # Held while another repository offers a build: the next update keeps it.
  if pacman -Sl | awk '$2 == "aquamarine" && $1 != "try-omarchy" {found = 1} END {exit !found}'; then
    /usr/local/lib/try-omarchy/pacman-layer ignore | tr , '\n' | grep -qx aquamarine
  fi
else
  [[ ${installed%-*} == "$newest_source" ]]
fi
# Hyprland resolves every symbol against the installed aquamarine.
LD_BIND_NOW=1 Hyprland --version >/dev/null
