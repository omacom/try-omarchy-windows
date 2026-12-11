#!/bin/bash
set -euxo pipefail
systemctl status try-omarchy-update-repository.service --no-pager
[[ $(pacman -Q try-omarchy-runtime) == "try-omarchy-runtime $BASELINE_RUNTIME" ]]
sha256sum -c "$HOME/upgrade-preserve.sha256"
# Prove the compatibility payload supplied loadable modules before any package
# update can mask a missing-module regression on the persistent disk.
sudo modprobe tun
[[ -c /dev/net/tun ]]
sudo modprobe v4l2loopback
[[ -c /dev/video42 ]]
[[ $(cat "/usr/lib/modules/$(uname -r)/.tryomarchy-complete") == "$(cat /usr/share/try-omarchy/compat-version)" ]]
for metadata in modules.order modules.builtin modules.builtin.modinfo; do
  [[ -f /usr/lib/modules/$(uname -r)/$metadata ]]
done
# Before login the disk moved to Omarchy's stable snapshot, the mirrorlist
# Omarchy's packages are built against, and once the network was up the
# snapshot's databases were downloaded in place of the newer Arch ones.
cmp /etc/pacman.d/mirrorlist /usr/share/omarchy/default/pacman/mirrorlist-stable
grep -qx 'Server = https://stable-mirror.omarchy.org/[$]repo/os/[$]arch' /etc/pacman.d/mirrorlist
grep -q . /var/lib/try-omarchy/snapshot-switch
if [[ -e /var/lib/try-omarchy/mirrorlist-before-snapshot ]]; then
  [[ $(sed -n 's/^Server = //p' /var/lib/try-omarchy/mirrorlist-before-snapshot) == \
    $'https://fastly.mirror.pkgbuild.com/$repo/os/$arch\nhttps://geo.mirror.pkgbuild.com/$repo/os/$arch' ]]
fi
timeout 300 bash -c 'while [[ -e /var/lib/try-omarchy/snapshot-sync-pending ]]; do sleep 2; done'
for repo in core extra multilib; do
  [[ -s /var/lib/pacman/sync/$repo.db ]]
done
# The upgrade resolves on those databases, and the Install menu works before
# the first update.
sudo pacman -Su --print --noprogressbar > /tmp/upgrade-plan.log 2>&1 || { cat /tmp/upgrade-plan.log; exit 1; }
if pacman -Q figlet 2>/dev/null; then exit 1; fi
omarchy-pkg-add figlet
pacman -Q figlet
sudo pacman -Rns --noconfirm figlet
# A lock deliberately owned by this test must block the transaction unchanged.
[[ ! -e /var/lib/pacman/db.lck ]]
printf 'upgrade-test-owned-lock\n' | sudo tee /var/lib/pacman/db.lck
if sudo pacman -Syu --noconfirm > /tmp/upgrade-lock-test.log 2>&1; then exit 1; fi
grep -q 'unable to lock database' /tmp/upgrade-lock-test.log
grep -qx 'upgrade-test-owned-lock' /var/lib/pacman/db.lck
sudo rm /var/lib/pacman/db.lck
bash /mnt/host/aquamarine.sh before-update
if [[ $(vercmp "$BASELINE_RUNTIME" 4.6.0) -ge 0 && $(vercmp "$CANDIDATE_RUNTIME" 4.6.0-8) -ge 0 ]]; then
  sudo test -f /etc/sudoers.d/omarchy-theme-splash
  sudo test -f /etc/sudoers.d/omarchy-chromium-claude
  sudo test -f /etc/sudoers.d/omarchy-sudo-no-lecture
  sudo visudo -c >/dev/null
  cmp /usr/share/omarchy/default/polkit/org.omarchy.pkg-add-curated.policy \
    /usr/share/polkit-1/actions/org.omarchy.pkg-add-curated.policy
fi
# Let optional reboot/orphan prompts time out without accepting them.
GUM_CONFIRM_TIMEOUT=1s omarchy-update -y > /tmp/upgrade-packages.log 2>&1 || { cat /tmp/upgrade-packages.log; exit 1; }
if grep -q "command failed to execute correctly" /tmp/upgrade-packages.log; then cat /tmp/upgrade-packages.log; exit 1; fi
# A disk that had a rebuild meeting the runtime minimum keeps one through the
# first update, which runs the earlier image's update command.
bash /mnt/host/aquamarine.sh after-update --kept
# For the record: what the update kept newer than the snapshot, and moved back.
sed 's/\x1b\[[0-9;]*m//g' /tmp/upgrade-packages.log | grep -E 'is newer than|downgrading' || true
# Matching headers hand the delivered camera and battery modules to DKMS
# without install errors.
if grep -q "Installation aborted" /tmp/upgrade-packages.log; then cat /tmp/upgrade-packages.log; exit 1; fi
# The headers stay with the held kernel. An upgrade past it made DKMS remove
# the camera and battery modules from the running kernel.
[[ $(pacman -Q linux-headers | cut -d' ' -f2) == "$(pacman -Q linux | cut -d' ' -f2)" ]]
if grep -q "Missing .* kernel modules tree" /tmp/upgrade-packages.log; then cat /tmp/upgrade-packages.log; exit 1; fi
# The launcher supplies the kernel, so the update never asks to reboot for the
# held linux package. A stand-in gum records what would have been asked.
restart_prompts=$(gum() { printf 'asked: %s\n' "$*"; return 1; }; export -f gum; omarchy-update-restart 2>&1 || true)
if grep -q "Linux kernel has been updated" <<<"$restart_prompts"; then exit 1; fi
[[ $(pacman -Q try-omarchy-runtime) == "try-omarchy-runtime $CANDIDATE_RUNTIME" ]]
[[ $(cat /usr/share/omarchy/version) == "$CANDIDATE_VERSION" ]]
sha256sum -c "$HOME/upgrade-preserve.sha256"
command -v pamixer
command -v playerctl
# The runtime declares the integration packages, so the update installed the
# one the seed removed.
pacman -Q noto-fonts-cjk
# Capture first: a failing command inside for ... in $(...) does not trip set -e.
runtime_dependencies=$(pactree -u -d 1 try-omarchy-runtime | tail -n +2)
[[ -n $runtime_dependencies ]]
for package in $runtime_dependencies; do
  pacman -Q "$package" >/dev/null
done
pacman -Qq | sort > /tmp/packages-after
# Every package survives except the ones Omarchy's own migrations retire:
# Omarchy 4.5 replaces Tensaku with Omasnap and dua-cli with Disktree.
retired_packages=(-e tensaku -e dua-cli)
if [[ $(vercmp "$CANDIDATE_VERSION" 4.6.0) -ge 0 ]]; then
  retired_packages+=(-e imv -e mpv-mpris)
  test -x /usr/local/bin/open-in-windows
  if [[ ${NAUTILUS_DEPENDENT:-0} == 1 ]]; then
    pacman -Q nautilus nautilus-python try-omarchy-test-file-manager-consumer
    if pacman -Qq folio; then exit 1; fi
    cmp /usr/share/omarchy/install/try-omarchy-nautilus-open-in-windows.py \
      /usr/share/nautilus-python/extensions/try-omarchy-open-in-windows.py
    [[ $(xdg-mime query default inode/directory) == org.gnome.Nautilus.desktop ]]
    command -v nautilus
    # The Files shortcut invokes the selected file manager through UWSM.
    bin=$(mktemp -d)
    printf '#!/bin/bash\nprintf "%%s\\n" "$*"\n' > "$bin/uwsm-app"
    chmod +x "$bin/uwsm-app"
    [[ $(PATH="$bin:$PATH" omarchy-launch-files) == "-- nautilus" ]]
    rm -r "$bin"
  else
    retired_packages+=(-e nautilus -e nautilus-python)
    pacman -Q folio
    jq -e '.actions[0].command == ["open-in-windows"]' \
      /usr/share/folio/plugins/try-omarchy-open-in-windows/manifest.json
    test ! -e /usr/share/nautilus-python/extensions/try-omarchy-open-in-windows.py
    [[ $(xdg-mime query default inode/directory) == folio.desktop ]]
  fi
  # A disk from before 4.6 keeps its Chromium; 4.6 images start on Chrome.
  if grep -qx chromium "$HOME/upgrade-packages-before.txt"; then
    [[ $(pacman -Qq chromium) == chromium ]]
    [[ $(xdg-mime query default x-scheme-handler/https) == chromium.desktop ]]
    grep -qxF -- '--enable-wayland-ime' "$HOME/.config/chromium-flags.conf"
  fi
  [[ $(xdg-mime query default image/png) == omaview.desktop ]]
  [[ $(xdg-mime query default text/markdown) == omawrite.desktop ]]
  grep -Fxq 'compression-algorithm = lzo-rle' /etc/systemd/zram-generator.conf.d/99-try-omarchy.conf
  cmp /usr/share/omarchy/default/systemd/zram-generator.conf.d/90-omarchy.conf \
    /usr/lib/systemd/zram-generator.conf.d/90-omarchy.conf
  cmp /usr/share/omarchy/default/uwsm/env.d/10-omarchy /usr/share/uwsm/env.d/10-omarchy
  if [[ $(vercmp "$CANDIDATE_RUNTIME" 4.6.0-8) -ge 0 ]]; then
    for rule in omarchy-theme-splash omarchy-chromium-claude omarchy-sudo-no-lecture; do
      sudo test -f "/etc/sudoers.d/$rule"
      [[ $(pacman -Qqo "/etc/sudoers.d/$rule") == try-omarchy-runtime ]]
      sudo test ! -e "/etc/sudoers.d/$rule.pacnew"
    done
    sudo visudo -c >/dev/null
    test -f /etc/tmpfiles.d/omarchy-chromium.conf
    cmp /usr/share/omarchy/default/polkit/org.omarchy.pkg-add-curated.policy \
      /usr/share/polkit-1/actions/org.omarchy.pkg-add-curated.policy
  fi
  if modprobe -qn ntsync; then
    [[ -c /dev/ntsync ]]
  fi
  [[ $(busctl call org.freedesktop.UPower /org/freedesktop/UPower org.freedesktop.UPower GetCriticalAction) == 's "Ignore"' ]]
  if pending=$(omarchy-migrate --pending); then printf "%s\n" "$pending"; exit 1; fi
fi
comm -23 <(sort "$HOME/upgrade-packages-before.txt") /tmp/packages-after |
  { grep -vxF "${retired_packages[@]}" || true; } > /tmp/packages-missing
[[ ! -s /tmp/packages-missing ]] || { cat /tmp/packages-missing; exit 1; }
for package in ${CANDIDATE_ADDED_PACKAGES:-}; do
  pacman -Q "$package"
done
# The image leaves these out, so the update must not bring them either.
for package in ${CANDIDATE_OMITTED_PACKAGES:-}; do
  if pacman -Q "$package" 2>/dev/null; then exit 1; fi
done
[[ -z ${CANDIDATE_MISE:-} || $(pacman -Q try-omarchy-mise) == "try-omarchy-mise $CANDIDATE_MISE-1" ]]
# Omarchy's migration puts its repository first, as fresh images ship it, so
# the disk runs Omarchy's quickshell build rather than Arch's.
[[ $(awk -F'[][]' '/^\[/ && $2 != "options" {print $2; exit}' /etc/pacman.conf) == omarchy ]]
[[ $(pacman -Q quickshell | cut -d' ' -f2) == "$(pacman -Sl omarchy | awk '$2 == "quickshell" {print $3}')" ]]
# Omarchy's files outside /usr/share/omarchy follow the runtime, as on a fresh
# image: the icon font, fontconfig rules, user units and the fastfetch default.
cmp /usr/share/omarchy/default/fonts/omarchy/omarchy.ttf /usr/share/fonts/omarchy/omarchy.ttf
cmp /usr/share/omarchy/default/fontconfig/conf.avail/50-omarchy.conf /usr/share/fontconfig/conf.avail/50-omarchy.conf
units=0
while IFS= read -r -d '' unit; do
  cmp "/usr/share/omarchy/default/systemd/user/$unit" "/usr/lib/systemd/user/$unit"
  units=$((units + 1))
done < <(cd /usr/share/omarchy/default/systemd/user && find . -type f -printf '%P\0')
((units > 0))
cmp /usr/lib/try-omarchy/omarchy-etc/fastfetch/config.jsonc /etc/fastfetch/config.jsonc
# Omarchy's look carries over: the update adds none of 4.5's VM appearance flags.
for flag in no-animations window-opaque; do
  [[ ! -e $HOME/.local/state/omarchy/toggles/hypr/$flag.lua ]]
done
sudo pacman -Dk
sha256sum -c "$HOME/upgrade-nvim.sha256"
[[ $(readlink /usr/bin/omarchy-nvim-refresh) == "$(cat "$HOME/upgrade-nvim-link")" ]]
for helper in /usr/bin/omarchy-nvim-refresh /usr/bin/omarchy-nvim-setup; do
  [[ $(pacman -Qqo "$helper") == omarchy-nvim ]]
done
sudo pacman -Qk try-omarchy-runtime
# Revision 22 puts the packaged Neovim theme link back on existing disks and
# catch-up restores it for the instant account created from the broken skeleton.
sudo pacman -Qk omarchy-nvim
expected_theme_link="../../../../.local/state/omarchy/current/theme/neovim.lua"
[[ $(readlink /etc/skel/.config/nvim/lua/plugins/theme.lua) == "$expected_theme_link" ]]
[[ $(readlink "$HOME/.config/nvim/lua/plugins/theme.lua") == "$expected_theme_link" ]]
omarchy-migrate
# Every migration completed, including the ones the guest makes inert.
if omarchy-migrate --pending; then exit 1; fi
sha256sum -c "$HOME/upgrade-preserve.sha256"
# Revision 34 loads the pinch device rules once, keeps the personal override,
# and leaves the pre-upgrade file beside it unless the skeleton already had them.
input="$HOME/.config/hypr/input.lua"
[[ -f /usr/share/try-omarchy/pinch-input.lua ]]
[[ $(grep -cx -- '-- BEGIN TRY OMARCHY PINCH DEVICE' "$input") == 1 ]]
if grep -qx 'dofile("/usr/share/try-omarchy/pinch-input.lua")' "$input"; then exit 1; fi
grep -qx 'hl.config({ input = { repeat_rate = 40 } })' "$input"
if grep -qx -- '-- BEGIN TRY OMARCHY PINCH DEVICE' "$HOME/upgrade-input-before.lua"; then
  cmp "$input" "$HOME/upgrade-input-before.lua"
else
  cmp "$HOME/.config/hypr/input.lua.before-try-omarchy-pinch" "$HOME/upgrade-input-before.lua"
fi
[[ $(cat /run/try-omarchy/pinch-gestures) == ready ]]
sudo python3 /mnt/host/pinch-udev.py
# SSH accepts only keys for the quick-start account the seed boot created.
# Catch-up adds the rule to disks from before revision 42 and records it there;
# later disks create the account with the rule and have no record.
cmp /etc/ssh/sshd_config.d/90-try-omarchy-quick-start.conf /usr/share/try-omarchy/quick-start-sshd.conf
sha256sum "$input" > "$HOME/upgrade-input-after.sha256"
# The second update runs Omarchy 4.5's own update flow, which also removes
# orphaned packages without asking. Nothing the disk had may go.
pacman -Qq | sort > /tmp/packages-before-second-update
GUM_CONFIRM_TIMEOUT=1s omarchy-update -y > /tmp/second-update.log 2>&1 || { cat /tmp/second-update.log; exit 1; }
if grep -q "command failed to execute correctly" /tmp/second-update.log; then cat /tmp/second-update.log; exit 1; fi
bash /mnt/host/aquamarine.sh after-second-update
# Once the rebuild is in, another update changes no package and is not refused.
pacman -Q > /tmp/packages-before-third-update
GUM_CONFIRM_TIMEOUT=1s omarchy-update -y > /tmp/third-update.log 2>&1 || { cat /tmp/third-update.log; exit 1; }
if grep -q "command failed to execute correctly" /tmp/third-update.log; then cat /tmp/third-update.log; exit 1; fi
pacman -Q | diff /tmp/packages-before-third-update -
bash /mnt/host/aquamarine.sh after-third-update --check
pacman -Qq | sort > /tmp/packages-after-second-update
comm -23 /tmp/packages-before-second-update /tmp/packages-after-second-update > /tmp/packages-removed-second-update
[[ ! -s /tmp/packages-removed-second-update ]] || { cat /tmp/packages-removed-second-update; exit 1; }
if omarchy-migrate --pending; then exit 1; fi
sha256sum -c "$HOME/upgrade-preserve.sha256"
systemctl --failed --no-pager
df -h /
sync
