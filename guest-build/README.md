# Guest image build

The guest image is built from [jorge-huxley/try-omarchy-win](https://github.com/jorge-huxley/try-omarchy-win)'s
`win` branch guest builder, plus the patches in this directory. The release
helper checks out the exact commit in `source.lock.json`, applies every patch,
and runs the guest contract tests before building:

```bash
scripts/release/build-guest.sh --contract-only
scripts/release/build-guest.sh --output /path/to/artifacts
```

Patches 0193 to 0207 move the guest to Omarchy 4.6.0 (upstream
`v4.6.0`, `1b37ae97`), compatibility revision 83 and runtime `4.6.0-4`.
Fresh users get Chrome with Wayland IME and machine browser policies. Existing
users keep their browser and editor choices. The image ships Folio, Omaview,
Plain, Omawrite, Papers, Game Vibes, the native screensaver, icon sets and
packaged Pi. Folio's **Open in Windows** action reuses `open-in-windows`.
The existing-disk migration caches Folio before removing Nautilus, preserves
packages that depend on Nautilus, and removes the original Try Omarchy extension
only after a successful switch. The guest uses SDDM and direct kernel boot.

Patch 0205 keeps the desktop wallpaper visible while the window resizes, with
compatibility revision 81 and runtime `4.6.0-2`. The lock screen is unchanged.
Patch 0206, with compatibility revision 82 and runtime `4.6.0-3`, keeps the
VM display scale and rotation following the window size and makes the Nautilus
**Open in Windows** fallback recoverable.
Patch 0207 keeps monitor recovery from reloading Hyprland during package
replacement and waits for the new compositor if the running one was replaced.

Patches 0211 and 0212, with compatibility revision 84, make the first-boot
account form work on Omarchy 4.6. Upstream draws the form in kmscon and
records the first login for greetd. The image now ships kmscon, and after the
form the new account is signed in through SDDM. Disks created by the v0.17.0
image lack kmscon, so the initramfs carries its three package archives and the
first boot installs them offline before the form starts.

Patches 0213 and 0214 pinned `hyprgraphics`, `hyprtoolkit`,
`hyprland-guiutils` and `xdg-desktop-portal-hyprland` at the versions v0.17.0
shipped, after Arch moved the first three past the library versions Omarchy's
Hyprland package is built against and the package set stopped resolving.

Patches 0215 to 0217, with compatibility revision 85 and runtime `4.6.0-5`,
replace those pins with the real fix: the guest takes core, extra and multilib
from Omarchy's stable snapshot (`stable-mirror.omarchy.org`), as a stable
Omarchy install does, instead of rolling Arch. Patch 0215 builds and locks the
image against the snapshot (`guest/mirrorlist-x86_64`, a verbatim copy of the
pinned release's `mirrorlist-stable`, checked by the build), ships it as the
guest's mirrorlist and removes `packageCachePins` and its tooling. Patch 0216
refreshes the lock: the 28 packages the previous lock had newer than the
snapshot go back to its versions. The kernel is `linux 7.3.6.arch1-2`, as
v0.17.0 shipped. Patch 0217 moves
existing disks before login: a mirrorlist that is exactly the image's two Arch
mirrors becomes the installed Omarchy release's stable template, the Arch
package databases are removed, and a new service downloads the snapshot's once
the network is up. `omarchy refresh pacman` now keeps Omarchy's channel
mirrorlist. See [GUEST-UPGRADES.md](../docs/GUEST-UPGRADES.md).

Patches 0218 and 0219 follow Omarchy's aquamarine `0.16.0-1.4`, the same
0.16.0 source with a new GBM EGL fallback patch. The guest's rebuild carries
that patch too and becomes `0.16.0-1.4.1`, and the lock takes Chrome 159.
Patch 0220 gets the rebuild onto existing disks (compatibility revision 86).
pacman upgrades from the first repository that has a package, so before it a
disk with another build of 0.16.0 took Omarchy's unpatched `0.16.0-1.4` at its
next update; disks from v0.16.0 and older already did with v0.17.1. Update >
Omarchy now passes `try-omarchy/aquamarine` as a target in that case, and
`pacman-layer ignore` keeps an earlier build that meets runtime `4.6.0-6`'s
minimum, `aquamarine>=0.16.0-1.3`, through the first update, which still runs
the update command of the earlier image. See
[GUEST-UPGRADES.md](../docs/GUEST-UPGRADES.md).

Patch 0224 (compatibility revision 88, runtime `4.6.0-8`) ships the Omarchy 4.6
sudoers drop-ins (`omarchy-theme-splash`, `omarchy-chromium-claude`,
`omarchy-sudo-no-lecture`), `etc/tmpfiles.d/omarchy-chromium.conf`, and
`default/polkit/*.policy` (installed to `/usr/share/polkit-1/actions/` by
`sync-omarchy-system-files`), so theme changes, Claude browser extension setup,
and curated package installs no longer prompt for a password (#457).
`materialize-omarchy.sh` now fails the build if upstream `etc/sudoers.d/` adds
a drop-in not listed in `managed_configs`. For existing Omarchy 4.6 disks,
catch-up runs `repair-privilege-policies` once before login to install any
missing 4.6 sudoers drop-ins and polkit actions without overwriting local edits;
the next **Update > Omarchy** adopts the packaged sudoers rules through pacman's
backup handling.

`guest/migrations.review` records the decisions and digests for the pinned
migration inventory. The build stops if an upstream migration has no matching
review. The review distinguishes physical hardware and firmware, persistent
guest configuration, and software migrations. This matters with `-cpu host`
and the Windows battery mirror because host CPU or battery detection alone
does not establish that the real hardware is present inside the VM.

The guest keeps the private notification gate, now tracking the native
screensaver's Wayland layer. The obsolete terminal screensaver and first-run
update notification backports are retired. Upstream now mutes the Hyprland
terminal bell. The remaining backports keep the host time zone, Windows
power handling, VM night light, disk-space help, the Wayland clock refresh,
CPU animation controls and the guest pacman layer. Compatibility catch-up
still carries the reviewed 4.5.0 package-refresh payload. The package refresh
rebuilds Aquamarine `0.16.0-1.3.1` with the Windows cursor fix and the six
patches from Omarchy's signed `0.16.0-1.3` package.

Patches 0160 to 0167 move the guest to Omarchy 4.5.0 (omacom/omarchy
`v4.5.0`, ac2690cd). It is not a descendant of the 4.0.4 quattro commit, so
every backport was checked against it again. Hover-close and the Qt 6.12
palette are upstream now and are dropped; notification privacy, the host time
zone (fed through the setup form's new preset slot), first-run update urgency,
the Windows power profile and the virtio night light are re-ported; the clock,
screensaver, free-space message and bell mute rebase. Existing disks run 4.5's
new migrations on **Update > Omarchy**, while fresh users have them marked done,
so `materialize-omarchy.sh` makes the ones that install apps the image leaves
out or apply sysctl files the guest does not ship print a message instead. Each is guarded by its reviewed digest, so an upstream change
stops the build. The input-method migration keeps its shortcut defaults but
does not add Mozc or the Chinese add-ons. The kernel reboot check now matches
4.5's indented line. The image ships 4.5's XKB option (its keyboard defaults
need it), the language and sudo-timeout sudoers rules, the mise tool and agent
account declarations and the shell keep-alive drop-in, and replaces Osaka Jade
with Jade Horse and Starship as upstream did. The 4.0.x repair payloads in the
factory overlay still serve disks on the old runtime; their tests read a frozen
copy of the 4.0.4 backport registry in `tests/fixtures/omarchy-4.0.4`.

Patch 0161 leaves the 82 MiB of theme intro videos out. They play only through
OWE, which the image does not ship, and with them the compressed disk passed
GitHub's 2 GiB asset limit. Patch 0162 pins mise 2026.10.25: 4.5 builds its lazy
tool shims with `mise reshim --system`, which 2026.8.11 rejects. Patch 0163 ships
Omasnap (screenshots), Disktree (Disk Usage), vi, xorg-xsetroot and the Qt and
ffmpeg pieces 4.5 adds, in place of Tensaku and dua-cli; the runtime depends on
the four desktop packages so existing disks get them. Optional apps, OWE,
floating titlebars, extra input methods and power profiles stay out. Patch 0164
refreshes the package lock for those packages. Patch 0165 lets catch-up finish
on early preview disks that have no DKMS; the battery step stopped it there, so
no later repair ran. Patch 0166 keeps a stopped build from deleting the host's
device nodes: pacstrap mounts the kernel's devtmpfs inside the staged root, and
cleanup used to `rm -rf` through it. Patch 0167 raises the compatibility revision
to 68. Runtime `4.5.0-14` carries it all.

Patches 0168 to 0171 keep fresh and updated 4.5 disks alike. Patch 0168 lists
`[omarchy]` ahead of the Arch repositories, as 4.5 does, and lets the reorder
migration run. The Omarchy repository has no aquamarine or Hyprland, so the only
package it takes over is quickshell, whose snapshot build the 4.5 shell is made
for. It also adds qt6-imageformats, which the shell needs to decode the .webp
theme backgrounds, and patch 0169 refreshes the lock for both. Patch 0170 keeps 4.5's
new VM step from turning off animations and transparency for fresh users, since
updated disks never run it; the step is guarded by its reviewed digest. Patch
0171 has the runtime package bring the icon font, fontconfig rules, systemd user
units and the shipped fastfetch layout up to date after every install and
upgrade. No package owns those files, so a runtime update alone left updated
disks with 4.0.4's copies. A file some package owns, or a fastfetch layout an
administrator edited, is left alone.

Patch 0172 lets first-run finish. Omarchy 4.5's first-run units step also
enables OWE's daemon and installs its theme-set hook, and with OWE left out both
fail, so first-run repeated at every login and sent its welcome notifications
again. `materialize-omarchy.sh` drops those two lines, guarded by the reviewed
digests; the other units are still enabled and started, and one that fails
still fails the step. Disks updated from 4.0.4 finished first-run before and
never run it again. Patch 0173 refreshes the package lock, which brings in
Hyprland 0.57.2.

Patch 0174 copies text from Windows to the guest clipboard as
`text/plain;charset=utf-8` (#396). Left to guess, wl-copy asked libmagic, which
reads a PowerShell prompt (`PS C:\...`) as an HP-GL plotter file, so the guest
offered only `application/vnd.hp-HPGL` and nothing could paste it. wl-copy
still offers the text as `text/plain`, `UTF8_STRING`, `TEXT` and `STRING`.

Patch 0175 has the Windows audio bridge wait on one `pactl subscribe` instead
of running `pactl` four times a second, which kept QEMU, WirePlumber and
PipeWire busy at idle. It checks the default sink and source, volume and mute
when a server, sink, source or module event arrives, and every five seconds as
a safety net. A subscription that ends is restarted a second later and followed
by a full check.

Patch 0176 lets Appearance > Animations turn animations back on when the
launcher renders on the CPU. The QEMU profile still starts those sessions with
animations off, and GPU rendering keeps Omarchy's full look. Turning them on
leaves Omarchy's `animations-without-gpu` flag, as upstream does, and the
profile then leaves them on in later sessions. The toggle and the menu go by
Hyprland's real state, so a choice in `looknfeel.lua` still wins and the
notification says what happened. Compatibility revision 69 delivers both
bridges and the profile to existing disks whose `monitors.lua` is still the
default, and runtime `4.5.0-15` carries the toggle.
Patch 0177 refreshes the package lock for graphviz and hyprcursor.

Patch 0178 holds `linux-headers` with `linux`. Only the kernel was held, so
once Arch moved past the launcher's kernel (7.2.15 against 7.2.14),
**Update > Omarchy** upgraded the headers, the DKMS hooks removed the camera
and battery modules from the running kernel, and could not rebuild them for a
kernel that is not installed. After the next boot there was no Windows camera
and no battery mirror. Compatibility revision 70 adds the package to the
`IgnorePkg` line that holds `linux` on existing disks, and the initramfs puts
back the modules an Update removed, since a new revision re-extracts the
complete module tree. When a release moves the launcher to a new kernel, that
tree still brings the new kernel's DKMS modules; the held headers stay with the
installed `linux` package, so DKMS keeps building against a kernel that has its
modules. Disks that already lost the modules keep the newer headers, which
have no matching kernel, until a release boots that kernel. The camera bridge
now stops and shows as failed when its device is missing, instead of waiting
as active.
Patch 0179 refreshes the package lock, which brings in kernel 7.2.15.

Patch 0181 lets `omarchy refresh pacman` finish (#408). Channel switches and
package reinstalls run it too. Omarchy copies its stable templates over
`pacman.conf` and the mirrorlist, then runs `pacman -Syyuu`, which may
downgrade. The templates have no `[try-omarchy]` repository and no kernel hold,
and they point Arch at Omarchy's stable mirror snapshot. The transaction tried
to move the system back to that snapshot and was refused, since its aquamarine
0.15.1 breaks the runtime's dependency, and the disk was left on the snapshot
without the local repository or the hold. A reviewed patch to
`omarchy-refresh-pacman`, guarded by its digests, has the new `pacman-layer`
helper put back the `linux linux-headers` hold, `[try-omarchy]` after the Arch
repositories and the Arch mirrorlist right after Omarchy writes its templates,
before the user's `pre-refresh-pacman` hook, then syncs the package databases
after the hook, so a hook that changes servers still applies. The mirrorlist
is the one Omarchy saved as `.bak` when it lists Arch mirrors, otherwise the
image's copy in `/usr/share/try-omarchy/arch-mirrorlist`. The guest still
followed rolling Arch; since patch 0217 the refresh keeps Omarchy's channel
mirrorlist instead. The refresh and `omarchy-reinstall-pkgs` pass
`--ignore aquamarine` to their `-uu` transactions while Arch offers the same
version as the installed rebuild or an older one, so the patched build stays.
A newer Arch release still replaces it, with a Hyprland that needs it.
Compatibility revision 71 repairs disks a refused refresh already rewrote. It
restores `pacman.conf.bak` only while `pacman.conf` is still exactly one of
Omarchy's templates; an edited file keeps its edits and gets the hold and
`[try-omarchy]` added. Runtime `4.5.0-16` carries the patched commands.

Patch 0182 tells the launcher when the desktop is drawn, so it shows its
window then instead of on a timer, which with CPU rendering showed a black
window for several seconds. Agent version 7 runs the new `desktop-drawn`
helper for each launcher connection. It reads Hyprland's layers over the
compositor's own sockets until, on the first monitor, the shell's wallpaper
layer and bar are mapped and its black startup cover is gone. The shell lifts
that cover after 10 seconds even while the wallpaper is still being decoded,
so the helper then takes a scaled-down `grim` capture as the session user and
looks for a wallpaper where the bar, dock and notifications leave the screen
free; the capture stays in memory. A dark wallpaper looks like an empty
screen, so the helper reports 8 seconds after the layers anyway, and at once
when the capture fails. After a half second settle it sends `desktop drawn`,
once per session, under the agent's write lock. Launchers that do not know
the line ignore it. Compatibility revision 72 delivers the agent and the
helper to existing disks.

Patch 0183 has the lock PAM tests set the modes of their `etc` and `pam.d`
directories. They took them from the caller's umask, and under 0002 the
repair rightly refused the group-writable directory, so the contract suite
failed with Ubuntu's default umask.

Patch 0184 only rewords the QEMU profile's comment on
`quirks:skip_non_kms_dmabuf_formats` (patch 0152). Hyprland 0.57.1 made
`false` the default again, so on the image's 0.57.2 the line restates it. It
stays: catch-up writes the same fragment to existing disks, and one still on
Hyprland 0.57.0 would get the black transparent layers back on GPU rendering.

Patch 0185 closes the gap patch 0181 left before **Update > Omarchy**. The
compatibility overlay reaches a disk before login, but the patched refresh
only came with runtime `4.5.0-16`, and catch-up repaired a rewritten disk
once. Running `omarchy refresh pacman` again before the update broke the disk
again, and nothing put it back. Catch-up now runs `pacman-layer` at every
boot, ahead of its revision check. Its new `commands` step puts the image's
patched `omarchy-refresh-pacman` and `omarchy-reinstall-pkgs` over Omarchy
4.5.0's, only when they match the reviewed originals' digests, so the first
refresh already keeps the layer. The repair runs at every boot too, for
runtimes that step leaves alone, such as 4.0.4. A healthy disk is read and not
written, in about 5 ms, and the leave-alone rules are unchanged. Compatibility
revision 73 delivers it; the runtime package is unchanged.

Patch 0186 opens Ghostty where virgl offers only an OpenGL 4.2 core profile,
as on Intel UHD 770 (#383). Ghostty asks EGL for 4.3, gets BadMatch and shows
no window; with `MESA_GL_VERSION_OVERRIDE=4.3 MESA_GLSL_VERSION_OVERRIDE=430`
it draws correctly. `ghostty-gl` decides once per login: CPU rendering is left
alone, otherwise a surfaceless EGL probe finds the highest core profile the
renderer creates, and only 4.2 gets the override. The answer is kept in
`$XDG_RUNTIME_DIR`, so a new host GPU or render mode is probed again. A probe
that fails or times out (5 seconds) saves nothing and the next start probes
again; starts that race share one probe, and for ten seconds after a failure
they open Ghostty without probing. The probe needs only the render node, not
the compositor. Launchers
start Ghostty by D-Bus activation of `app-com.mitchellh.ghostty.service`, which
gets a drop-in that reads the answer. Every other start (xdg-terminal-exec, the
screensaver, a typed `ghostty`, the unit's own `ExecStart`) runs a bare
`ghostty`, so `/usr/local/bin/ghostty` links to a wrapper that applies it. A
pacman hook keeps that link only while Ghostty is installed, so Omarchy still
offers to install it, and catch-up sets it at every boot. The override reaches
Ghostty and the programs started in its windows, not the rest of the session.
Compatibility revision 74 delivers it; the runtime package is unchanged.

Patch 0188 keeps each display window's pointer on its own output (#424). With
more than one display the launcher gives every window its own virtio tablet,
bound to its head, with the serial `try-omarchy-head-N` for the window showing
`Virtual-(N+1)`. QEMU reports a window's pointer as 0 to 100% of that window
and Hyprland spreads an absolute pointer over the box around all outputs, so
with one tablet the pointer was only on screen over half of each window.
Hyprland binds tablets and touch screens to an output but not this kind of
pointer, so `head-tablets` gives each tablet a libinput calibration matrix that
maps it onto its own output, found by name, with its position, mode, scale and
rotation, as the Hyprland of the active seat0 session lays them out; a nested
Hyprland or another account's is ignored. The udev rule imports the matrix from `/run/try-omarchy/head-tablets`,
and the helper announces a tablet again when its matrix changes, since libinput
reads it only when a device is added. It looks again on Hyprland's monitor and
reload events, after a GPU hotplug (a window resize) and every five seconds.
udev starts it for the first such tablet, so one display never runs it.
Compatibility revision 75 delivers it; the runtime package is unchanged.

Patch 0190 gives each display its own synced mode. Display sync applied every
display's EDID mode through Omarchy's catch-all monitor rule in turn, so with
two displays both outputs ended at the second one's mode. QEMU recreated the
window of each output whose mode changed, the launcher put it back at its own
size, and the EDID change that followed started the next round, until the
start timed out. With several displays each output now gets its own
`hl.monitor` rule. Hyprland cannot list its monitor rules, so when Hyprland
starts or reloads, display sync runs the config Hyprland loads under Lua with
`hl.monitor` recording, through the modules it requires on the search path
Hyprland reports (Omarchy's defaults are not run), and keeps the answer for the
resizes that follow, one change at a time. Each output a rule there names, by
connector or `desc:`,
is left alone. Event handlers run once after the config, so an output they
name is seen, and Omarchy's command checks, which only look for files, run for
real. The run fails closed: reading Hyprland's state, timers, a handler that
uses its event, fails or changes the catch-all, running a command, writing a file, a config that does not end,
or a catch-all value that is not plain finite data all leave every output
alone; a module the config requires that is not there is an ordinary error it
may catch. Registration calls (binds, rules, settings, devices, start commands)
are ignored, so the stock config with the QEMU profile runs clean. A rule for one output starts from Hyprland's
defaults, so it carries every other field of the catch-all, except a mirror of
that output itself. The display panel of newer Omarchy keeps its choices by
monitor in `~/.local/state/omarchy/monitors/settings` and applies them as rules
for the connector. Windows supplies the dimensions of virtual displays, and
the panel still controls their scale, refresh, position and rotation. An output left with a rule of its own
after the other displays go away keeps following its window with only the
fields display sync set there. One display keeps the catch-all rule and the
mode recorded for config reloads. The contract tests need a Lua interpreter on
the build host, so the guest jobs install one. Compatibility
revision 76 delivers it; the runtime package is unchanged.

Patch 0192 lets Omarchy open shared files in Windows apps (#375), the guest
side of the launcher's `open-file` request from v0.14.0. `open-in-windows FILE`
sends the path relative to `/mnt/host`, base64-encoded UTF-8, on its own agent
connection and reads `ok` or `unavailable`. It gives connecting 5 seconds and
the answer 20, since the launcher answers only once Windows has started the
app; an answer that does not come says so rather than that Omarchy is not
running. The home directory link to the
share resolves to it, and links and files outside the share are refused
without a request. A nautilus-python extension in
`/usr/share/nautilus-python/extensions` adds **Open in Windows** to Files for
one regular file in the share whose type the launcher's `file-types` line
allows. The agent keeps that list in `/run/try-omarchy/file-types`, drops it
with every connection and removes it when a list is malformed; it only decides
where the entry shows and which notification follows `unavailable`, since the
launcher checks every request. Omarchy lists `nautilus-python` in its base
packages but the image did not ship it, so it joins `integrationDepends` and
runtime `4.5.0-17` brings it to existing disks on their next **Update >
Omarchy**. With it, Files also loads Omarchy's own extensions, which the image
already copies to `/etc/skel`, so images and videos gain Omarchy's Transcode
entry as on a normal install. Compatibility revision 77 delivers the command, the extension and
the agent before login. The lock gains only nautilus-python 4.2.0-1, whose
dependencies were already locked.

Patch 0157 refreshes the guest package lock, which brings in Hyprland 0.57.1,
aquamarine 0.16.0 and kernel 7.2.14. Patch 0158 re-pins the managed aquamarine
rebuild to 0.16.0 as `0.16.0-1.1` with the same cursor hotspot patch and SONAME
15, for new images. Arch's 0.16.0 had replaced the patched 0.15.1 build on
updated disks, so the cursor could go back to being drawn inside desktop
frames. Compatibility revision 67 offers the rebuild in the local repository.
Patch 0159 makes runtime `4.0.4-13` require Arch's `aquamarine>=0.16.0-1`
rather than the rebuild. pacman upgrades from the first repository that has
the package, so on a disk with the 0.15.1 rebuild a rebuild-only minimum could
not be met once Arch moved, and Update > Omarchy failed. Existing disks take
Arch's release; getting the rebuild onto them needs an explicit install step.

Patch 0156 mutes Hyprland's sound for every terminal bell (#384). Hyprland
0.57 plays one for each bell, and Foot rings it on missed Tab completions and
Backspace at an empty prompt. Each sound opens the Windows audio device; where
that fails, the VM stalls. It backports Omarchy's `bell_sound = "none"`
(basecamp/omarchy c019850d), set only on Hyprland 0.57 and later because 0.56
rejects the option. `default/` is now a backported tree. Runtime `4.0.4-12`
brings it to existing disks with their next **Update > Omarchy**.

Patch 0155 lets Omarchy's default terminal setting choose the terminal (#385).
The image used to put a Foot-only `xdg-terminal-exec` in `/usr/local/bin`,
ahead of the packaged one, so Super+Return and the Omarchy menu always opened
Foot. The packaged tool already starts with Foot in Omarchy's list, and
Omarchy's `foot.desktop` maps the app id, title and directory arguments.
Catch-up removes the shim from existing disks when it is still the unchanged
copy, delivered by compatibility revision 66.

Patch 0153 offers Hangul instead of Chewing on Korean Windows. The guest ships
fcitx5-hangul, and when the launcher passes `tryomarchy.locale=ko_KR`,
`apply-host-locale` switches fcitx5 profiles that are still the image default
to the US keyboard and Hangul. It runs at every boot before the display manager,
so no running fcitx5 writes the old profile back on exit. Two forms count as the
default: the profile from patch 0121, and the same file after fcitx5 5.1.23 saved
it on logout. Edited, missing and linked profiles stay as they are. `/etc/skel`
gets the Hangul profile too, so the first Korean session already has it, and
returns to the default when Windows changes to another language. Home
directories are never switched back, and other languages change nothing. The
trigger key is unchanged. Runtime `4.0.4-11` brings fcitx5-hangul to existing
disks with their next **Update > Omarchy**; until it is installed the profile
is left alone, and the next boot afterwards switches it. Compatibility revision
65 delivers the helper before login. Patch 0154 locks fcitx5-hangul and libhangul
and refreshes the resolved package transaction, which brings in Hyprland 0.57.0.

Patch 0152 turns off `quirks:skip_non_kms_dmabuf_formats` in the QEMU
profile. Hyprland 0.57 turned it on by default, so clients were offered only
the formats the display can scan out. Virtio GPU scans out only XRGB8888, so
Mesa dropped alpha and full-screen transparent layers, such as notifications,
covered the desktop in black on GPU rendering (#358). Hyprland 0.56 and CPU
rendering were not affected. Compatibility revision 64 delivers the profile to
existing disks whose `monitors.lua` is still the default.

Patch 0147 opens links clicked in Windows inside Omarchy, only for URL schemes
the user approved in Try Omarchy Settings. Agent version 6 starts every
connection with links disabled. Each `url-approved` snapshot from the launcher
is installed in `/run/try-omarchy`. A malformed snapshot or a failed write removes
it. The guest then reports schemes that have a default guest handler; desktop
files are scanned as the desktop user and checked with `xdg-mime`. `open-url` re-checks
the URL against the shared contract, the installed snapshot and the default
handler. It then passes the URL as one argument to `/usr/bin/xdg-open` as the
desktop user, at most once per second. Rejections show a generic notification
and log a reason code, never the URL. Agent replies and compositor health
reports take one lock, so lines on the shared socket stay whole.
Compatibility revision 62 delivers the helper and agent to existing disks.

Patch 0144 fixes provenance checks when reviewed backports touch the same file.
The build still verifies each patch's before and after digests in order.
Provenance keeps those intermediate digests, records the next backport as
`supersededBy`, requires a continuous digest chain, and verifies the installed
file against the last backport touching it. This unblocks the v0.11.0 guest
build after the Qt 6.12 palette backport in #341.

Patches 0121 and 0122 port the everyday guest fixes from Try Omarchy for Mac:
screensaver text fits the terminal and tracks its effect PID; low disk space
messages distinguish the guest disk from the PC and point to **Settings >
General > Storage > Disk capacity (GiB)**; first-run update notifications use
normal priority; power profiles show **Managed by Windows** without calling
Linux power-profile tools. Chromium receives `--enable-wayland-ime`, new fcitx5
profiles offer Chewing after the US keyboard, and Traditional Chinese text
prefers Noto CJK TC fonts.

Revision 46 retains the audio transport delivery from #278.
Compatibility revision 47 delivers reviewed payloads and applies them only to
matching default files. It keeps custom content, missing commands and symlinked
configs, seeds only missing font/input profiles, and runs once for disks that
have not reached revision 47.
Patch 0123 locks Chewing and refreshes the resolved package transaction.
Chromium flags in existing homes change only when identical to the upstream
seed. Chewing and man-db are runtime dependencies, so existing disks receive
missing packages with their next **Update > Omarchy**. Lock PAM seeding,
passwordless theme/DNS actions and man-db in factory images were already covered.
The power display is informational; the current bridge opens Try Omarchy
Settings and has no Windows power-settings action.

Patch 0124 exposes the Windows battery's design and full-charge energy, cycle
count, manufacturer, model and chemistry where its driver reports them. Energy
uses microwatt-hours, matching Linux `energy_full_design` and `energy_full`.
The state message is unchanged; older guests ignore the separate details message,
and older launchers leave the new properties unavailable. Windows details are
queried hourly, and failures or unknown values do not invent readings. Charge
limits are not mirrored.
Compatibility revision 48 delivers the bridge and battery DKMS source 1.1.0 to
existing disks. Catch-up retires 1.0.0 while preserving the launcher-delivered
module, registers the new source, and rebuilds when matching headers exist.
The force-install entry from patch 0118 remains in place for later header updates.

Patch 0130 restores notification popups using a read-only lock-state boolean
from the shell's private authentication store. Lock services remain private;
popups and their timers stay hidden and paused during startup, lock and
screensaver activity. Compatibility revision 52 delivers the matching shell
files to existing disks, preserving custom and linked files. Runtime `4.0.4-5`
includes the fix for the next **Update > Omarchy**.

Patch 0132 pauses Hyprland config autoreload while pacman replaces Omarchy
files, preventing a temporary missing-bootstrap error banner during live updates.
Compatibility revision 54 delivers the hooks and transaction guardian to existing
disks before login. The guardian restores each session's previous setting after
one explicit reload, including failed or interrupted transactions. It does not
change user config files or enable a service on the next boot. Hook failures
print a diagnostic and let the package update continue.

Patch 0091 adds a Windows audio endpoint mirror to the guest PipeWire picker.
The bridge talks over a dedicated virtio serial port, and compatibility
revision 33 delivers its user service to existing persistent disks. It needs
the host catalog and live SDL route support in the matching Windows launcher
and runtime; older launchers leave the service waiting for its port.

Patch 0093 brings the pinch touchpad's device-only rules to existing guests.
Compatibility revision 34 delivers the rules file, and catch-up appends a
guarded loader to each user's `input.lua` once, keeping the original as
`input.lua.before-try-omarchy-pinch`. libinput ignores the pinch device until
`try-omarchy-pinch-ready` confirms at boot that every desktop user's config
loads the rules; `/run/try-omarchy/pinch-gestures` says why when it does not.

Patch 0095 lists `virtio-pinch-pci` under `runtime.optionalDevices` in the
build spec. The Windows launcher attaches the pinch touchpad by default only to
guest images that declare it, so older images never receive the device.

Patch 0096 keeps the display mode that `omarchy-native-display-sync` applied
from the window's EDID across `hyprctl reload`, which every theme switch runs.
The script records the mode under `$XDG_RUNTIME_DIR/try-omarchy/display-mode`
and the QEMU profile in `monitors.lua` applies it on each config load, so the
reload no longer modesets back to "preferred" and blanks the window. A
customized `monitors.lua` keeps the older profile, so the script also applies
the EDID mode again on `configreloaded`; there the window keeps its size but
can still blank briefly. Compatibility revision 35 delivers the script and
fragment to existing guests.

Patch 0098 stages an opt-in Windows Hello sudo broker and a root-only virtio
authentication port. Compatibility revision 36 delivers the broker and udev
rule to existing persistent disks. No PAM rule is installed until the owner
enables it after guest password authentication. It requires the matching host
approval bridge; without that bridge, password authentication remains available.

Patch 0099 adds an opt-in 1Password unlock that reuses the Windows Hello
pairing: a root-only polkit agent for the installed 1Password app asks the
broker for a signed `onepassword-unlock` approval, and every other request
goes to the standard password dialog. Compatibility revision 37 delivers the
agent, dialog and unit to existing guests without enabling anything.

Patch 0100 drags dropped files into the app under the pointer: after the
files reach Downloads, a small overlay drag source asks the launcher for
`drop-drag`, and the launcher drags from it to the drop point through the
virtual tablet. Compatibility revision 38 delivers the helper to existing
guests.

Patch 0101 makes `try-omarchy-runtime` depend on the integration packages in
the spec's `integrationDepends` and raises its package release to 5, so the
next Update > Omarchy installs any that a disk created by an older image lacks.

Patch 0102 applies fixes from an independent review of the Windows Hello
broker, the 1Password agent, drop delivery and display sync (compatibility
revision 39).

Patch 0103 keeps a monitor scale that the user set in `monitors.lua` across
display sync and Hyprland config reloads. The script reads
`omarchy_monitor_scale`; a number wins over the scale guessed from the EDID,
and "auto" keeps the old behavior. The mode follows the window size, so the
scale is rounded to the closest value Hyprland accepts for that mode.
Compatibility revision 40 delivers the script and the fragment to existing
guests.

Patch 0104 turns off system service watchdogs with a top-level `service.d`
drop-in. The guest clock keeps running while Windows sleeps, so after a resume
systemd treated logind, journald and udevd as hung and restarted them under the
running desktop. Compatibility revision 41 delivers the drop-in to existing
guests.

Patch 0107 makes SSH accept only keys for the quick-start account, whose
password (`omarchy`) is public and whose sudo asks for no password. A forward
to guest port 22 can be bound to the LAN, and Arch's default sshd config allows
password login. A `Match User omarchy` drop-in in `/etc/ssh/sshd_config.d`
turns that off for this account only. New quick-start installs get it when the
account is created, and catch-up adds it once to existing quick-start disks.
The first-desktop notice now says "Quick-start login" and suggests `passwd`.
Compatibility revision 42 delivers the drop-in and scripts to existing guests.

Patch 0112 moves `try-omarchy-export` onto the Try Omarchy importer in
[`migrate/`](../migrate/README.md). The release helper builds the importer into
`/usr/local/lib/try-omarchy/try-omarchy-import.pyz` after applying the patches,
so the guest, the release asset and every export carry the same code. The
command is now a wrapper that runs `try-omarchy-import.pyz export`. The archive
holds only what the user changed in the groups they pick, the skeleton copies
of those files as merge bases, and the importer with an `import.sh` that runs
it on the new install. Keys, sign-ins and browser profiles are only included
when picked. Compatibility revision 44 delivers the wrapper and the importer to
existing guests.

Patch 0114 updates the guest to Omarchy 4.0.4. That release moves bare-metal
installs to Omarchy's own kernel through a migration that installs
`linux-omarchy` and adds it to the Limine boot menu. The guest has no bootloader
and boots the kernel the launcher supplies, so the build replaces that one
migration with a step that only prints a message. The rest of the release is
installer and hardware files the guest does not use. The runtime package becomes
`4.0.4-1`, so Update > Omarchy brings existing guests to it.

Patch 0138 skips Omarchy's Snapper setup on the ext4 guest. Migration
`1781984677` invokes that setup when snapshot services are missing, but the guest
has no Snapper or Limine bootloader. Compatibility revision 57 delivers the
same no-op setup to existing disks before login, and runtime `4.0.4-8` carries
it through package updates. The migration runner and unrelated failures remain
unchanged.

Patch 0139 fixes large Windows clipboard image stalls. Compatibility revision 58
delivers the bridge to existing disks before login, including revision-57 disks.
The receiver checks fixed-length slices for CR and frame prefixes, then streams
base64 into the decoder. This integration file is delivered by the compatibility
overlay and does not require a runtime package release bump.

Patch 0141 keeps volume sync working when the raw QEMU transport device is
chosen in Omarchy's audio panel. While the Windows endpoint mirror is active,
the bridge switches a default sink or source that points at the raw VirtIO
transport back to the mirror for the currently selected Windows device, and
leaves other guest devices alone. Compatibility revision 59 delivers the bridge
to existing disks before login, including revision-58 disks. This integration
file is delivered by the compatibility overlay and does not require a runtime
package release bump.

Patch 0116 stops the launcher's initramfs from copying `vdso/` into
`/usr/lib/modules/<version>` on the disk. `linux-headers` owns that directory,
and an unowned copy made pacman refuse the next `linux-headers` upgrade, which
failed the whole Update > Omarchy after a kernel bump. The archive already left
out `build/` for the same reason.

Patch 0117 keeps catch-up from putting the quick-start SSH rule back after the
user removed it. Catch-up records adding the rule to an older disk, but disks
created since revision 42 get the rule with the account and had no record, so
the next revision would have added it again. Catch-up now skips the step on any
disk that already ran it at revision 42 or later.

Patch 0118 stops the first Update > Omarchy after a kernel change from printing
"Installation aborted" twice. The launcher delivers its kernel's camera and
battery modules, and when matching headers arrived DKMS refused to install an
identical module. A `modules_to_force_install` entry for just those two modules
lets DKMS replace them, keeping the delivered copy and putting it back when the
headers are removed. Compatibility revision 45 delivers it to existing guests.

Patch 0119 stops Update > Omarchy from asking to reboot for a new kernel on
disks older than their launcher. Omarchy asks whenever no installed kernel
package matches the running kernel, but here the launcher supplies the kernel
and the guest's `linux` package stays held, so rebooting changed nothing. The
build turns that one check off and fails if Omarchy moves it. The runtime
package becomes `4.0.4-2` so existing guests get it.

The second command needs Docker and currently takes about ten minutes. Release
CI also boots the resulting factory image with `scripts/release/smoke-guest.py`
before it uploads anything.

What the patches change (the original graphics path was proven on hardware
2026-08-28; later additions are covered by contract, release-smoke, and nested
Windows VM tests unless noted in the release checklist):

- Compatibility revision 22 carries the packaged Neovim theme link and its
  catch-up repair to existing guests. Revision 21 delivered the corrected
  runtime repository to existing guests even when the external kernel is
  unchanged. Revision 20 carries Venus presentation workarounds into both
  the UWSM desktop and login shells, including persistent-disk upgrades.
  `VN_PERF=no_async_present` avoids the Mesa 26.2.2 acquisition/presentation lock
  deadlock reproduced on the Windows AMD renderer. The supported loader option
  `VK_LOADER_DISABLE_DYNAMIC_LIBRARY_UNLOADING=1` keeps driver code available for
  thread-exit callbacks after instance destruction. Mappings remain until process
  exit; Vulkan device resources are still explicitly destroyed. Additional Venus
  flags and explicit loader overrides are preserved. Remove these workarounds
  only after default Vulkan playback and thread teardown pass with an upstream
  correction. See the Windows laptop acceptance report for the failure traces.

- Omarchy pin bumped to the v4.0.3 release tag, staged runtime stamped 4.0.3
  (upstream's `version` file lags its tags)
- Omarchy repository packages must be signed, as in upstream 4.0.2; the builder
  trusts the vendored Omarchy packaging key by fingerprint
- All 22 upstream themes included (was 6)
- Packages: ttfx + hypridle (screensavers), vulkan-virtio (Venus ICD), plus the
  tools behind Omarchy's bound keys and menu entries (gpu-screen-recorder,
  tensaku, tesseract, zbar, qrencode, wtype, plocate, man-db, xdg-terminal-exec,
  omacalc, omawrite, omacut, herdr, hyprland-preview-share-picker)
- yay from the Omarchy repository plus the base-devel toolchain, so upstream's
  AUR entry points (omarchy-pkg-aur-add and friends) work in the guest
- Omarchy's LazyVim configuration and clang, matching the upstream editor setup
- Reviewed Omarchy fixes for notification dismissal and for keeping notification
  contents hidden while the lock screen or screensaver obscures the session
- A fixed 4096-frame PipeWire quantum for stable playback through QEMU's
  emulated Intel HDA device
- Guest cursor visible under SDL (the hidden-cursor fragment was a VNC-era assumption)
- Autologin stays permanent: a drop-in disarms upstream's one-boot autologin
  cleanup after provisioning (the VM window is the auth boundary here)
- Clipboard bridge baked in: /usr/local/bin/clipboard-bridge + a systemd user
  unit enabled for all users; carries text and PNG images both ways (host side
  is the launcher's clipboard bridge)
- /mnt/host automounts the launcher's `-share` folder (virtio-9p, condition-guarded
  so boots without a share stay clean)
- An explicit `tryomarchy.instant=1` kernel flag creates and finalizes a local
  trial account, shows its credentials once on the first desktop, and leaves
  boots without the flag on upstream's normal setup form
- `tryomarchy.sshd=1` (set by the launcher when a host port forwards to guest
  port 22) starts sshd for that boot only and authorizes the launcher-supplied
  public key; sshd config and enablement stay untouched
- The quick-start account (`omarchy`, whose password is public) accepts only
  SSH keys through a `Match User omarchy` drop-in; own accounts keep password
  login
- `try-omarchy-export` archives an allowlist of desktop configuration, the
  theme, and added packages with a restore script for a real Omarchy install
  (docs/MIGRATION.md)
- `tryomarchy.sharename=<base64>` links the `-share` folder into the home
  directory under its own name at login, pins it in the Files sidebar, and
  opens each newly selected share once so users can find it immediately; it
  removes only those managed entries on launches that share nothing
- `tryomarchy.tz=` and `tryomarchy.kb=` (set by the launcher from the Windows
  time zone and default input language) are applied at boot by a sysinit
  service when they change, so the guest clock and Hyprland's keyboard layout
  follow Windows without overriding a choice made inside the guest
- New users start with no Hyprland toggles switched on. The builder used to
  copy every toggle template into the user's toggle state, which turned "no
  gaps" and "single-window aspect ratio" on permanently and overrode the gaps,
  border, and rounding set in looknfeel.lua (#32)
- Overlay scripts have unprivileged behavioral tests under guest/tests
- The initramfs carries those launcher-integration files onto persistent disks
  created by older releases and reports userspace readiness before the Windows
  launcher commits a guest-image update. Its explicit integration revision is
  bumped whenever those files must be reapplied without a kernel version change

Patch 0047 supplies the upstream lock PAM profile in fresh images and repairs
only missing profiles on older guests. Existing administrator policies remain
intact, including during runtime package upgrades.

Existing guests can install the image's Omarchy runtime through the normal
**Update > Omarchy** action. See [guest upgrades](../docs/GUEST-UPGRADES.md) for
the delivery mechanism, recovery, and validation requirements.

If Arch has moved since the lock was written, refresh it first and review the diff.
`scripts/release/refresh-guest-lock.sh` does the whole dance: it checks out the
locked source, applies the patches, resolves the lock in Docker, and writes the
next numbered `Refresh-the-guest-package-lock` patch here when anything changed.
The `Refresh guest lock` workflow runs it every Monday and opens a draft pull request
with the package changes. If GitHub policy blocks bot PRs, its run summary links
to the generated branch for manual review; `--check` reports drift without writing a patch.

The daily **Shell canary** installs current signed Arch and Omarchy packages,
then loads the exact pinned and backported guest shell in a private headless
Wayland session for about 30 seconds. It checks bar geometry, the Omarchy menu,
and the Keybindings select menu with sample rows. `hyprctl` queries use
recorded empty compositor data and neutral night-light fixtures under Sway;
it does not test Windows GPU
rendering or live Hyprland bindings. A failure fails the scheduled run, and
GitHub emails the maintainer; the run summary lists package versions and first
errors. Inspect its run artifact, reproduce with `workflow_dispatch`, and
backport the smallest compatibility fix through the guest scripts. Only observed
harmless container warnings belong in `scripts/shell-canary/warnings.allowlist`;
QML errors always fail. Scheduled checks start after this workflow lands on
master.

```bash
scripts/release/refresh-guest-lock.sh
```

Patch 0066 limits runtime command ownership to materialized upstream commands,
bumps the runtime package to `4.0.3-4`, and preserves the two dependency-owned
Neovim helpers when upgrading older runtime packages. Database consistency is
checked during registration and guest smoke testing. See the
[runtime ownership validation](../docs/evidence/RUNTIME-OWNERSHIP-2026-09-14.md).

Patch 0069 retains the `omarchy-nvim` package skeleton when materialization
replaces `/etc/skel/.config`. The package seeds `/etc/skel/.config/nvim` and a
separate `/usr/share/omarchy-nvim/config` copy that omits
`lua/plugins/theme.lua`, which is a relative symlink to the active theme's
generated `neovim.lua`. Rebuilding the skeleton from the package directory alone
dropped that symlink, so new accounts opened Neovim without the Omarchy
colorscheme and `pacman -Qk omarchy-nvim` warned about a missing file. The seed
is now stashed across the replacement. Compatibility revision 22 adds the link
to the compat overlay for existing disks and has `catch-up` recreate it for
users who have a packaged Neovim config but no theme link, without replacing a
file they wrote themselves.

Patch 0120 removes hidden playback attenuation behind the Windows route picker.
The bridge keeps the virtio ALSA transport at 100% while its remap sinks are
active; the visible route controls guest volume. It preserves mute and restores
the previous transport channel volumes on orderly shutdown unless the owner
changed them. Compatibility revision 46 delivers the bridge to existing disks.
See [audio behavior](../docs/AUDIO-DEVICES.md) for the signal path and checks.

Patch 0126 allows Media Player to use Mesa software rendering when the launcher
boots with CPU rendering. GPU mode retains mpv defaults, and explicit command-line
options take precedence. Compatibility revision 49 delivers the wrapper to existing
guest disks.

Patch 0128 synchronizes the visible output volume and mute with the Windows
default playback endpoint through the existing audio port. While enabled, raw
null-sink monitors feed the unity-gain virtio transport so only Windows applies
master gain and mute. The original remap graph returns when sync is disabled,
the bridge disconnects or host volume state is absent for ten seconds. The current
guest volume and mute survive fallback; a capable host can enable sync again.
Compatibility revision 50 delivers the updated bridge to existing disks.

Patch 0129 ports the manual night-light shader from [Mac PR #251](https://github.com/omacom/try-omarchy/pull/251). The existing night-light menu and Super + Ctrl + N use the same serialized backend on `omarchy.qemu=1`, since virtio GPU lacks DRM CTM. It refuses to replace custom screen shaders and reads status from Hyprland. A config reload clears the manual tint and refreshes the indicator. Compatibility revision 51 updates only known command and service defaults on existing disks, preserving customized or linked files. Runtime package 4.0.4-4 owns the command, helper and shader.

Patch 0131 reports compositor IPC health over the guest agent channel every five
seconds. Each probe gives Hyprland two seconds to answer. Compatibility revision
53 delivers the agent and helper to existing disks on their next boot. Login and
logout report an inactive compositor. Launchers without health monitoring ignore
these messages; guests without heartbeats do not trigger compositor warnings.
IPC health does not certify that a frame reached the physical display.

Patch 0133 lets Update > Omarchy adopt only the two unowned night-light backend
files delivered by compatibility catch-up. It uses the updater's existing
move, retry and restoration path, retaining previous bytes for recovery and
stopping on unrelated or package-owned conflicts. Compatibility revision 55
repairs only the reviewed default conflict handler before login, including disks
that already reached revisions 51 through 54. Runtime `4.0.4-6` packages the same
handler for fresh guests.

Patch 0135 restores the one-second retry of the Windows audio catalog while
PipeWire's QEMU transport is not ready at startup. It keeps the catalog until
the routes exist, then continues the volume handshake. Compatibility revision
56 delivers the corrected bridge to existing disks, including v0.3.0 through
v0.9.0 guests and disks already at revision 55. Runtime `4.0.4-7` carries the
matching package release for fresh installations and subsequent updates.

Patch 0143 backports the [upstream Qt 6.12 palette fix](https://github.com/omacom/omarchy/pull/14553)
to every affected QML file at the pinned Omarchy commit, retaining prior guest
backports. Patch and target digests remain pinned in the backport registry.
Compatibility revision 60 delivers the repair before login, after older QML
installers, and replaces only reviewed old files. It keeps customized, missing,
linked and already-fixed files, and preserves older supported shell logic.
The notification and guest-default payloads also use the qualified palette.
Runtime `4.0.4-9` carries the corrected shell for fresh images and subsequent
updates. Rebuild the prepared v0.11.0 guest artifacts before release.

Patch 0145 lays the guest groundwork for hardware cursor delivery. It builds
checksummed aquamarine 0.15.1 with the cursor-hotspot capability/property patch
as the managed Arch package `aquamarine 0.15.1-1.1`, retaining its SONAME provide
and dependency metadata. Runtime `4.0.4-10` requests that minimum version from
the authenticated local repository on existing disks. Arch stays ahead of the
local repository: unchanged Arch packages keep the patch, and newer Arch builds
replace it normally so aquamarine/Hyprland upgrades remain possible. Re-pin the
new source, patch, build inputs and SONAME, then raise runtime/compat revisions
after a bump; see [guest upgrades](../docs/GUEST-UPGRADES.md).
Compatibility revision 61 delivers the QEMU CPU cursor-buffer profile while
preserving user configurations. The matching host cursor work and Windows SDL
acceptance remain separate. Real pacman transaction tests cover preservation,
Arch release/version bumps and a coordinated Hyprland SONAME change.

Patch 0229, with compatibility revision 90 and runtime `4.6.0-9`, makes every
display scale work in a window. Hyprland only takes a scale that divides the
mode into whole logical pixels, and the mode is the window's size, so the
display panel used to offer 1, or 1 and 2, for most windows. Display sync now
leaves out the few pixels in the way (at most 15 on each axis) for a scale
picked in the panel, stepped to with the hotkeys or set in `monitors.lua`, and
the panel offers 1, 1.25, 1.5, 1.6, 1.75, 2, 3 and 4 at any size. It needs QEMU
patch 0035, which draws the smaller picture unscaled and leaves the window at
its own size.

Patch 0230, with compatibility revision 91 and runtime `4.6.1-1`, moves the
guest to Omarchy 4.6.1 (upstream `v4.6.1`, `9cf54d39`). The packages, mirrorlist
and themes list are unchanged from 4.6.0. The nine new migrations and the three
changed ones are for physical hardware the guest does not have or for Btrfs
disks, so they change nothing here. The notification privacy backport applies
as before to a changed `Service.qml` and has new digests. Omarchy's new
NetworkManager script, which resyncs the clock when a connection comes up, is
left out: the virtual network link stays up while Windows sleeps, and the
launcher already sends the guest the host's time.

Patch 0231, with compatibility revision 92 and runtime `4.6.2-1`, moves the
guest to Omarchy 4.6.2 (upstream `v4.6.2`, `ce72105d`). The mirrorlist and
themes list are unchanged from 4.6.1, and the package lock changes only
`pi-coding-agent`, to 1.11.0. Three of the 25 new migrations run
here: the pacman keyring repair, `~/.local/bin` ahead of the system commands
over SSH, and Superwhisper's microphone setting. Nineteen are for physical
hardware. The other three set memory limits and zram, which the launcher and the
guest already manage. Several of the skipped ones wait for files from Omarchy's
settings package, which the guest does not have, and would hold up every later
migration. The new sudo rule that lets the speed test stop a Wi-Fi scan is
included; the captive portal DNS and Wi-Fi power save scripts are not, because
Windows owns the network. The night light backport shares upstream's new
argument check, so `--temperature` still works and `--help` prints usage. The
notification, night light and `omarchy refresh pacman` backports have new
digests.

Patch 0232, with compatibility revision 93 and runtime `4.6.3-1`, moves the
guest to Omarchy 4.6.3 (upstream `v4.6.3`, `470ba00c`). The package lock, the
mirrorlist and every backport digest are unchanged from 4.6.2. Both new
migrations turn Wi-Fi power save off on physical radios (Qualcomm QCC2072 and
Intel BE211), so they do not run here. The Hermes setup and removal commands
come over as upstream ships them.
