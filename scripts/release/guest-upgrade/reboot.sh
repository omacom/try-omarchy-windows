#!/bin/bash
set -euxo pipefail
systemctl is-active try-omarchy-update-repository.service
systemctl is-active try-omarchy-system-ownership.service
[[ $(pacman -Q try-omarchy-runtime) == "try-omarchy-runtime $CANDIDATE_RUNTIME" ]]
[[ $(cat /usr/share/omarchy/version) == "$CANDIDATE_VERSION" ]]
# The disk runs the guest's patched aquamarine, held against Omarchy's build.
# An older image booting the disk does not change that.
bash /mnt/host/aquamarine.sh reboot --check
sha256sum -c "$HOME/upgrade-preserve.sha256"
# The disk stays on Omarchy's stable snapshot, also when an older image boots it.
grep -qx 'Server = https://stable-mirror.omarchy.org/[$]repo/os/[$]arch' /etc/pacman.d/mirrorlist
# The update left the camera and battery modules for the running kernel.
lsmod | grep -q '^try_omarchy_battery '
[[ -c /dev/video42 ]]
# Later boots, including the older image, neither duplicate nor drop the
# pinch loader or the personal override.
sha256sum -c "$HOME/upgrade-input-after.sha256"
for path in /etc /usr /usr/lib /usr/share; do
  [[ $(stat -c '%u:%g' "$path") == 0:0 ]]
done
sudo pacman -Dk
sha256sum -c "$HOME/upgrade-nvim.sha256"
[[ $(readlink /usr/bin/omarchy-nvim-refresh) == "$(cat "$HOME/upgrade-nvim-link")" ]]
for helper in /usr/bin/omarchy-nvim-refresh /usr/bin/omarchy-nvim-setup; do
  [[ $(pacman -Qqo "$helper") == omarchy-nvim ]]
done
sudo pacman -Qk try-omarchy-runtime
sudo pacman -Qk omarchy-nvim
expected_theme_link="../../../../.local/state/omarchy/current/theme/neovim.lua"
[[ $(readlink /etc/skel/.config/nvim/lua/plugins/theme.lua) == "$expected_theme_link" ]]
[[ $(readlink "$HOME/.config/nvim/lua/plugins/theme.lua") == "$expected_theme_link" ]]
sudo systemctl restart try-omarchy-update-repository.service
systemctl is-active try-omarchy-update-repository.service
[[ ! -e /var/lib/pacman/db.lck ]]
sync
