# Updating an existing guest

The launcher can deliver a newer Omarchy runtime without replacing the writable
VM disk. After updating the launcher and guest image, open **Update > Omarchy**
inside the guest to install it. Resetting the installation is not required.

The authenticated image carries the local package repository in its initramfs.
At boot, a service checks the payload hashes, copies new package archives, and
replaces the repository database atomically. It does not run pacman or modify its
lock. Old archives remain available to transactions that read the previous
repository. An older image cannot lower the repository's runtime version.

The normal Omarchy updater installs the runtime and its dependencies through
pacman. Besides Omarchy's own files, the runtime depends on the packages the
Try Omarchy integration needs (`integrationDepends` in the guest spec: GTK and
gtk4-layer-shell, python-gobject, polkit, openssl, socat, jq, wl-clipboard, the
fcitx5 input packages, CJK fonts and a few tools). When a newer image adds one,
the runtime's package release goes up, so the next update installs it on disks
created by older images. Apps a user removed on purpose are not on that list
and stay removed. System configuration shipped by the runtime uses pacman's backup
handling, so local edits can be retained with a `.pacnew` file for review.
Personal files stay on the existing disk. The launcher continues to supply the
external kernel and matching modules; the guest's linux and linux-headers
packages stay held. Disks from before compatibility revision 70 held only
linux, so an update could move the headers past the running kernel and DKMS
then removed the camera and battery modules. Revision 70 adds the headers to
the hold, and its initramfs puts those modules back.

Compatibility revision 54 installs pacman hooks before the desktop starts on
existing disks. When a transaction replaces Omarchy files, the pre-transaction
hook pauses config autoreload in every running Hyprland instance. A temporary
systemd service records each instance's previous value and watches pacman's
process identity. Revision 83 also pauses Omarchy's monitor recovery until
package replacement finishes. A guardian restarted after setup reuses the
saved state while pacman runs.

If the running executable still matches the installed Hyprland, the guardian
reloads the completed config and restores the previous autoreload setting.
After an executable replacement, the next compositor loads the new config on
reboot. The same cleanup runs when pacman exits without its post-transaction
hook. State lives under `/run`. Headless transactions need no guardian.

Both hooks print diagnostics and allow the package update to continue on
setup or cleanup failure. Failed setup asks the guardian to restore partially
paused sessions. The pre-hook waits at most five seconds for readiness.

Compatibility revision 55 repairs the default package-conflict handler before
login so **Update > Omarchy** can adopt the night-light helper and shader that
compatibility catch-up delivered before the runtime package owned them. It
accepts only those two unowned paths, rechecks pacman ownership, and keeps their
previous contents under `/var/lib/omarchy/replaced`. If the retry fails before
installing either file, the handler restores its previous copy. Unrelated
conflicts and files owned by another package still stop the update. Customized
or linked conflict handlers are preserved. Runtime `4.0.4-6` carries the same
repair for fresh installations and subsequent updates.

Compatibility revision 56 delivers the audio bridge that retries the Windows
device catalog until PipeWire's QEMU transport is ready. Existing v0.3.0 through
v0.9.0 disks and revision-55 disks receive the corrected file before login,
without requiring **Update > Omarchy** or a kernel change. Fresh images include
the same bridge. Runtime `4.0.4-7` advances the package release for subsequent
runtime updates.

Compatibility revision 57 delivers a guest-specific `install/config/snapper.sh`
before login. The guest uses ext4 and has neither Snapper nor a Limine bootloader,
so this setup step prints a message and completes without changing snapshot
configuration or services. Omarchy migration `1781984677` can then finish even
on disks where its completion marker is missing. Other migrations still fail
normally on errors. Runtime `4.0.4-8` includes the same setup step for fresh
installations and subsequent updates. Resetting the disk is not required.

Compatibility revision 58 delivers the clipboard bridge before login on existing
disks, including revision-57 installations. Large Windows clipboard images use
fixed-length frame checks and stream through the base64 decoder instead of
stalling in shell suffix matching. Fresh images carry the same bridge. The bridge
is supplied by the compatibility overlay, so no runtime package bump or
**Update > Omarchy** is required. Resetting the disk is not required.

Compatibility revision 59 delivers the audio bridge that keeps volume sync
working when the raw QEMU transport device is chosen in Omarchy's audio panel.
Existing disks, including revision-58 installations, receive the corrected
bridge before login. While the Windows endpoint mirror is active, a default
sink or source that points at the raw VirtIO transport is switched back to the
mirror for the Windows device that is currently selected; other guest devices
are left alone. Fresh images carry the same bridge, which the compatibility
overlay supplies without a runtime package bump or **Update > Omarchy**.

Compatibility revision 60 repairs the shell palette before login after Qt 6.12
is installed. It fixes the missing top bar and black Win+K / Win+Space menus on
existing disks, including revision-59 installations. The repair runs after
older shell repairs and rewrites only files matching reviewed old digests;
customized, missing, linked and already-fixed files are kept. Older reviewed
variants receive only the palette namespace change, keeping their shell logic.
Fresh images carry the same qualified palette references. Runtime `4.0.4-9`
packages the fix for subsequent **Update > Omarchy** transactions. The prepared
v0.11.0 guest artifacts must be rebuilt from this fix before release.

Compatibility revision 61 delivers the QEMU CPU cursor-buffer profile before
login. Catch-up refreshes only an unchanged default monitor configuration and
keeps user edits and symlinks. It also offers the patched aquamarine archive in
the authenticated local repository. The next **Update > Omarchy** installs
runtime `4.0.4-10` and its minimum `aquamarine>=0.15.1-1.1` dependency; no package
transaction runs during boot publication.

The managed rebuild keeps Arch's package name, dependencies and SONAME provide.
The local repository is after the signed repositories. On Omarchy 4.6,
**Update > Omarchy**, `omarchy refresh pacman`, and `omarchy-reinstall-pkgs`
keep the installed Try Omarchy rebuild when the signed repositories offer a
different package revision of the same Aquamarine source. A newer source
version can replace it together with a matching Hyprland. The cursor can
return to being drawn within desktop frames until the rebuild is re-pinned for
that source. The host cursor presentation fix is separate.

To re-pin, refresh the guest transaction lock, review the hotspot patch on the
new upstream source, and update `supplyChain.aquamarine` source, patch and
builder digests, Arch version, SONAME and provide. Use the new Arch version plus
`.1` as the local package version, raise the runtime package release and compat
revision, and repeat contract, real pacman transaction and image build/boot
checks. The build fails if source, build-tool pins, metadata or SONAME drift.

For a new Omarchy pkgrel of the same source, raise the compat revision too,
and set `runtimeMinimum` to the release the previous rebuild came from.
pacman upgrades from the first repository that has the package, so a plain
`-Su` would take Omarchy's build over the newer rebuild in the local
repository. `pacman-layer upgrade` passes `try-omarchy/aquamarine` as an
explicit target while the disk has another build of the same source, so
Update > Omarchy installs the rebuild. Update commands from earlier images
only pass `pacman-layer ignore`, which also holds a build of the same source
that meets the runtime's minimum: the first update keeps the disk's earlier
rebuild and installs the new runtime, and the next update installs the new
rebuild. A disk whose build is below the minimum takes Omarchy's build in that
first update, as earlier images did, and the rebuild in the next. Compatibility
revision 86 does this for the 0.16.0-1.4.1 re-pin (runtime `4.6.0-6`, minimum
`aquamarine>=0.16.0-1.3`).

Compatibility revision 68 moves existing disks to Omarchy 4.5.0. The next
**Update > Omarchy** installs runtime `4.5.0-14`, mise 2026.10.25 and the new
desktop packages (Omasnap, Disktree, vi, xorg-xsetroot, qt6-imageformats),
then runs Omarchy's migrations. Those replace Tensaku with Omasnap and dua-cli
with Disktree, turn earlier mise wrappers into lazy shims, and list `[omarchy]`
ahead of the Arch repositories, which installs Omarchy's quickshell build.
Migrations for apps the image leaves out (OWE, Hype, Monologue, Signed, Gliff,
floating titlebars, Mozc and the Chinese add-ons), the kernel switch and the BBR
and ARP sysctls print a message and change nothing, so updated and fresh disks
have the same packages. The runtime package also brings Omarchy's icon font,
fontconfig rules, systemd user units and the shipped fastfetch layout up to
date, since no package owns them. Animations and transparency stay on for both.
Omarchy 4.5 also removes orphaned packages without asking during later updates;
packages the guest needs are explicit or runtime dependencies, so they are not
orphans. The upgrade smoke runs a second update to check that nothing is
removed.

Compatibility revision 71 keeps the guest's pacman setup through
`omarchy refresh pacman`, which channel switches and package reinstalls also
run. Omarchy's refresh replaces `pacman.conf` and the mirrorlist with its
stable templates, which have no `[try-omarchy]` repository, no kernel hold
and Omarchy's stable mirror snapshot in place of the Arch mirrors. Its
`-Syyuu` then tried to downgrade the system, was refused, and left the disk
on that snapshot. With runtime `4.5.0-16` the refresh puts the hold, the local
repository and the Arch mirrors back before the user's `pre-refresh-pacman`
hook, then syncs the package databases after the hook, so the transaction
completes without downgrading anything. The Arch mirrors are the ones Omarchy
saved in `mirrorlist.bak` when they are the guest's own, otherwise the image's
copy. Disks a refused refresh already rewrote are repaired before login: when
`pacman.conf` has no `[try-omarchy]` and the mirrorlist lists only Omarchy's
mirrors, catch-up restores the Arch mirrors and the local repository and
hold. It puts back `pacman.conf.bak` when that is the guest's own and
`pacman.conf` is still exactly Omarchy's template; a `pacman.conf` edited since
keeps its edits and only gets the missing pieces. Any other `pacman.conf` or mirrorlist is left alone, and no package
transaction runs during boot. The next **Update > Omarchy** then installs the
new runtime as usual. Until compatibility revision 85 the guest kept following
rolling Arch rather than Omarchy's stable snapshot.

Compatibility revision 72 delivers agent version 7 and its `desktop-drawn`
helper, which tell the launcher once per session that the shell's wallpaper
and bar are on screen, checked with a small screen capture. The launcher shows its window on that report. Disks
are updated before login on their first boot with a launcher that carries the
revision, so they report on that same boot. Older launchers ignore the line.

Compatibility revision 73 covers the time before that **Update > Omarchy**.
On a disk still on an older 4.5.0 runtime, catch-up replaces Omarchy's
refresh and reinstall commands with the patched ones before login, only when
they are exactly Omarchy's reviewed originals, so `omarchy refresh pacman`
keeps the guest's setup at once. The repair above now runs at every boot
instead of once, so a disk that an unpatched refresh rewrote again is put back
on its next start. A healthy or otherwise configured disk is not written, and
no package transaction runs during boot.

Compatibility revision 74 lets Ghostty open on hosts whose renderer offers
only OpenGL 4.2, one short of the 4.3 Ghostty needs. Ghostty gets a 4.3
override there, whether it is installed already or later, and wherever it is
started from; other apps and other hosts keep the real version. Nothing is
written to the user's files or to files a package owns.

Compatibility revision 75 keeps each display window's pointer on its own
screen when Omarchy uses more than one display. Every window has its own
pointer device, and the guest maps each one onto its own output wherever the
outputs are placed and whatever their size, scale or rotation. One display is
unchanged.

Compatibility revision 76 gives each display its own mode when Omarchy uses
more than one display, so each output keeps its own window's size instead of
all of them taking the last display's mode. An output the user configured in
Hyprland's config or in the display panel is left alone. One display is
unchanged.

Compatibility revision 77 adds `open-in-windows` for shared files whose type
is allowed in Windows Settings. The command works on existing disks from
their first start with a launcher that carries the revision. The proposed
`4.5.0-17` runtime and its Nautilus Files integration were never published.

Compatibility revision 78 introduces runtime `4.6.0-1`. After **Update >
Omarchy**, the Files migration downloads Folio before removing Nautilus and
`nautilus-python`. A download failure leaves the old file manager and any
existing action available for retry. When another package needs Nautilus,
the migration leaves Nautilus and its dependent packages installed, installs
the Nautilus **Open in Windows** action, and continues the update. The action
needs `nautilus-python`. If the package is listed, the migration retries a
failed install once. A missing package or a second failure lets the update
continue with Nautilus and prints `omarchy-pkg-add nautilus-python`, which
turns the action on later.
Other disks switch to Folio and remove only the unchanged, unowned Try Omarchy Nautilus
extension. Both file managers use the file types allowed in Windows Settings.

Compatibility revision 84 repairs first boots that chose **My own username and
password** on a disk created by the v0.17.0 image. Omarchy 4.6 draws the setup
form in kmscon, which that image left out, so the window stayed empty. The
initramfs now carries the kmscon, kmscon-terminfo and libtsm archives of the
current image. While setup is still pending and kmscon is missing, the first
boot installs them with `pacman -U`, without a network, and then starts the
form. If that fails, the window says how to continue with `-instant` or
`-fresh` instead of staying empty. After the form, the new account is signed in
through SDDM, because Omarchy 4.6 records the first login for greetd only.
Disks that already have an account are unchanged, and no **Update > Omarchy**
is needed.

Compatibility revision 85 moves the guest from rolling Arch to Omarchy's stable
snapshot, `https://stable-mirror.omarchy.org/$repo/os/$arch`, which Omarchy
builds its own packages against and a stable Omarchy install uses for core,
extra and multilib. Every earlier image shipped the builder's two Arch mirrors
(`fastly.mirror.pkgbuild.com` and `geo.mirror.pkgbuild.com`), and when Arch
moved past the Hyprland libraries Omarchy's packages need, **Update > Omarchy**
was refused on every disk. New images are built against the snapshot and ship
its mirrorlist.

On an existing disk, catch-up runs `pacman-layer switch` at every boot until it
has decided once. A mirrorlist whose active servers are exactly those two Arch
mirrors, in that order, is replaced by the installed Omarchy release's own
`/usr/share/omarchy/default/pacman/mirrorlist-stable`, keeping its owner and
mode. Every Omarchy release since 4.0.1 ships that file with the same line, so
the image carries no copy of its own. The old list is kept in
`/var/lib/try-omarchy/mirrorlist-before-snapshot`. The core, extra and multilib
databases are removed first: the snapshot's are older than databases synced
from Arch, so a plain `pacman -Sy` would otherwise keep Arch's. `omarchy.db`
and the local repository's database stay. Any other mirrorlist, a linked one,
or one already on Omarchy's mirrors is left alone. So is a disk whose
`pacman.conf` takes Omarchy's packages from the rc or edge channel, since the
stable snapshot is not what those are built against; `omarchy refresh pacman
rc` (or `edge`) gives it that channel's mirrorlist. Either way
`/var/lib/try-omarchy/snapshot-switch` records the decision, so a list the user
puts back afterwards is not replaced again. If Omarchy's template is missing,
nothing is decided and the next boot tries again. `pacman.conf` is never
touched and no package transaction runs during boot.

After a switch, `try-omarchy-snapshot-sync.service` downloads the snapshot's
databases (`pacman -Sy`, nothing installed or upgraded) once the network is
up, so **Install** works before the first update. It retries for a few minutes
and then again at the next boot until it succeeds. It does not hold up the
desktop.

The next **Update > Omarchy** then completes. Packages a disk took from Arch
that are newer than the snapshot stay installed, with a "local is newer"
warning, until the snapshot passes them. `omarchy refresh pacman`, channel
switches and package reinstalls allow downgrades and move them back to the
snapshot's versions, as on any stable Omarchy install. Omarchy's keyring step
installs the snapshot's `archlinux-keyring` once on disks whose keyring was
newer; keys are only added by that, never removed. The kernel hold and the
patched aquamarine are kept on every path.

`omarchy refresh pacman` keeps the channel mirrorlist Omarchy writes (stable,
rc or edge) instead of putting the Arch mirrors back. It still restores the
kernel hold and `[try-omarchy]`. The repair before login acts when
`pacman.conf` has no `[try-omarchy]` while the mirrorlist names only Omarchy's
mirrors, which is what an unpatched refresh leaves. It adds the hold and the
local repository back, restores `pacman.conf.bak` only while `pacman.conf` is
still exactly Omarchy's template, and never writes the mirrorlist. Since a
switched disk names only Omarchy's mirrors, this now also applies to a disk
whose owner removed `[try-omarchy]` by hand while on the Arch mirrors: the
repository and the hold come back at the next boot. Runtime
`4.6.0-5` carries the reviewed refresh patch with its comment updated, so
`refresh-pacman-guest-layer` has new patch and `bin/omarchy-refresh-pacman`
after digests in the guest spec, and the 4.5.0 copy that catch-up installs on
older runtimes has a new reviewed digest in `pacman-layer`. The image no longer
ships `/usr/share/try-omarchy/arch-mirrorlist`; older disks keep their copy,
unused.

Going back to an older launcher keeps the snapshot: its repair acts only on a
`pacman.conf` without `[try-omarchy]`. Only an `omarchy refresh pacman` run
under that older launcher puts the Arch mirrors back, and the switch does not
run again afterwards. To return to Arch's mirrors by hand, copy the saved list
over `/etc/pacman.d/mirrorlist` and run `sudo pacman -Syy`.

Omarchy's stable snapshot is a single host with no fallback, as on a stable
Omarchy install; while it is down, updates fail.

Compatibility revision 88 repairs the Omarchy 4.6 privilege policies omitted
from earlier 4.6 images (`try-omarchy-runtime` `4.6.0-1` through `4.6.0-7`).
Before login, catch-up installs any missing `omarchy-theme-splash`,
`omarchy-chromium-claude`, and `omarchy-sudo-no-lecture` drop-ins under
`/etc/sudoers.d/` (validating each with `visudo` and gating the command rules on
their installed binaries) and any missing `/usr/share/omarchy/default/polkit/*.policy`
actions under `/usr/share/polkit-1/actions/`, leaving existing files, symlinks,
and package-owned policies alone. That stops theme changes, Claude browser
extension setup, and curated package installs from asking for a password before
**Update > Omarchy** runs. Runtime `4.6.0-8` packages the same sudoers drop-ins
(with pacman `backup` handling so identical repaired files are adopted without a
`.pacnew` and customized local edits are preserved alongside a `.pacnew`), adds
`/etc/tmpfiles.d/omarchy-chromium.conf`, and keeps `/usr/share/polkit-1/actions/`
in sync through `sync-omarchy-system-files`.

New users get Chrome. Existing users keep their current browser and editor.
Chrome and Chromium both get native Wayland IME flags through **Install >
Browser**, and the update adds the flag to existing profiles.

The display panel saves its scale and refresh choices per display. Each SDL
window supplies the active pixel dimensions. Resize it in Windows to change
the resolution. The panel hides its resolution picker for these displays and
still offers refresh rates advertised for the active size. Display sync uses the
nearest valid scale for those dimensions when Hyprland cannot use the exact
saved scale. The panel's position and rotation still apply. A scale that does
not fit the current window is saved and applies once the window size allows
it. After a scale or rotation change a single display keeps following the
window size, even when display sync cannot read the user's monitor config.
With two or more displays and an unreadable config, display sync leaves every
output alone.

Fresh and upgraded disks use Omarchy's signed theme backgrounds and live
loops. Both paths install the UWSM environment that puts the agent account
dispatchers on the session PATH. Zram uses half of guest RAM up to 8192 MiB,
with the guest's `lzo-rle` compression and reclaim settings. Upgrades refresh
shipped copies of `/etc/profile.d/omarchy.sh` and `10-faster-shutdown.conf`
and preserve local edits.

### Omarchy 4.6 differences in a Windows-hosted VM

- Theme intro videos are optional. Shipping them alongside Chrome and the live loops exceeded GitHub’s 2 GiB release-asset limit.
- Local model servers, Fantasi and Flowtunes are left out because the guest exposes a VirtIO GPU rather than supported model hardware. The local-model command explains the limitation and agents can still use remote endpoints.
- The guest keeps its ext4 disk, SDDM login and launcher-supplied kernel and initramfs. The encrypted installer, live ISO, UEFI Secure Boot, snapshot boot, greetd transition, and bare-metal splash and shutdown services depend on a different boot and disk layout.
- UPower reports the mirrored battery to the power panel. Windows still handles critical battery actions.
- Windows manages the physical CPU, GPU, battery control, firmware, lid, suspend, Wi-Fi, and PCI devices. Hardware migrations and the native low-memory and reclaim switches are excluded. The guest keeps its QEMU device policies.
- RealtimeKit is excluded pending audio acceptance with the Windows HDA bridge. The guest keeps its existing PipeWire scheduling and transport quantum.
- CUPS socket migration is skipped because the factory has no CUPS service configured. Papers and Ghostscript are installed for document viewing and rendering.
- Windows and the launcher handle host touchpad gestures. Omarchy's defaults and the guest's two-finger pinch integration remain available to events forwarded to the VM.
- The installation edition and China ISO presets belong to the bare-metal installer. Region, language, timezone, and formats remain available in the guest.
- Fortnite's Secure Boot and IOMMU requirements and vendor-specific graphics modules are outside the virtual hardware. The guest retains Omarchy's software gaming defaults and loads `ntsync` only with a kernel that provides it.

If repository publication fails, inspect:

```sh
journalctl -u try-omarchy-update-repository.service
```

Fix the reported cause, such as insufficient disk space, then retry:

```sh
sudo systemctl restart try-omarchy-update-repository.service
```

A failed package transaction must be diagnosed through the normal updater. The
publisher never removes `/var/lib/pacman/db.lck`. Keep a stopped-VM backup before
release-candidate testing. This update mechanism is not a backup or a rollback of
an already installed desktop.

Older previews also copied the build account's ownership onto some system paths.
A boot service repairs only the paths supplied by the image overlays, without
following symlinks or recursing into personal files. It also normalizes unchanged
bundled icon filenames to the names expected by desktop files. This prevents
system and icon-cache hooks from failing during package updates.

## Validation

On a Linux machine with KVM, use verified release artifacts and a newly built
candidate. Decompress the baseline `rootfs.ext4.zst` first. The work directory
must be new, and the test retains its disposable disk and logs for inspection:

```sh
python3 scripts/release/smoke-guest-upgrade.py \
  /path/to/older-release /path/to/candidate /path/to/new-test-directory
```

The test provisions an older image, seeds preservation fixtures, upgrades it,
reboots it, boots it with the older external image, and returns to the candidate.
It checks package versions, user files, an edited system configuration, installed
packages, busy-lock handling, repair services, and repeated publication. It does
not modify either input image. Network access is required for the normal signed
Arch repository updates.


The guest contract suite tests corrupt and incomplete payloads, interrupted
publication, retry, repeated publication, downgrade rejection, archive conflicts,
and unsafe filesystem paths. Release validation must also boot a copy of a real
older image, perform the package upgrade, and reboot with preservation fixtures.
Windows launcher rollback and graphical acceptance remain separate release gates.

### Candidate validation, 2026-09-12

Baseline: the published `v0.0.14-preview` factory image, with its checksums
verified against the launcher's pinned checksum list. Candidate: guest patch
0046 on top of the Omarchy 4.0.3 work in #91, runtime `4.0.3-2` and compatibility
revision 14.

Passed on a disposable 24 GiB disk under QEMU/KVM:

- Provisioned the actual 4.0.2 image and seeded a document, user configuration,
  and modified system configuration with recorded checksums.
- Booted the candidate without changing the installed runtime first.
- Confirmed a test-owned pacman lock blocks an update and remains untouched.
- Ran the complete `omarchy-update -y` command successfully. Optional prompts
  timed out without being accepted. Package hooks reported no execution errors.
- Verified runtime `4.0.3-2`, media-tool dependencies, all previously explicit
  packages, and unchanged preservation fixtures. Repeated migrations succeeded.
- Rebooted the upgraded disk, booted it with the old external kernel/initramfs,
  and returned to the candidate. Each boot retained 4.0.3 and the fixtures.
- Confirmed repository publication can be repeated, system ownership is repaired,
  and the package database is unlocked after the update.

A separate fresh-image boot passed browser-policy repair and passwordless theme
policy checks, icon-cache generation, package availability, kernel-module
matching, and the readiness service. All 70 guest behavioral tests and 13 release
script tests passed, as did reconstruction from the complete guest patch series.

This is headless guest validation. It does not complete the Windows signing,
Hyper-V, interactive desktop, or launcher update/rollback acceptance gates.

## Package-lock interruption test

To investigate #90 independently of a launcher update, use the published release
artifacts verified against the launcher's pinned `SHA256SUMS`. Decompress the
factory image with `zstd -d --long=28 --sparse rootfs.ext4.zst -o rootfs.ext4`.
On a Linux host with KVM, run:

```sh
python3 scripts/release/smoke-package-recovery.py \
  /path/to/verified-release /path/to/new-evidence-directory
```

The runner copies the factory image to a new disposable 24 GiB disk and retains
that disk and four serial logs. Allow enough host space for the image and package
updates. Network access is needed for the fresh guest's normal Omarchy updater.
It checks the initial lock state, runs the updater, then installs a local fixture
package whose pre-transaction hook pauses while pacman holds its real lock. A
competing transaction must fail without changing the lock. The test kills only
that fixture's systemd service, powers the VM off, and reboots. On the next boot
`try-omarchy-pacman-lock.service` removes the orphaned lock on its own and logs
the reason, so the fixture then installs normally with no manual lock deletion.
User-file hashes must match, and package-database diagnostics and their exit
status must remain identical to the post-update baseline. Existing database
errors are printed and retained, not treated as a clean integrity result.

The recovery only removes a lock it can prove orphaned: a regular file, no
pacman/alpm process running, no process holding it open, and an mtime older than
the current boot. An active transaction's lock is never touched, and anything
ambiguous is left in place and logged.

The fixture scripts still deliberately kill a package transaction; never run them
directly on a host or a valued guest. This covers a controlled interruption
before package writes, the orphaned-lock auto-recovery, and the following normal
transaction. It does not cover power loss during extraction, a partially
installed system update, Windows launcher rollback, or the original reporter's
unknown interruption. Passing it does not establish those other cases.

## On-demand factory images (unreleased)

Feature-aware launchers stage kernel, initramfs, guest metadata and Windows
runtime updates without requesting `rootfs.ext4` or `rootfs.ext4.zst`. Creation
and explicit reset acquire the exact selected release's template, authenticated
by the complete pinned SHA256SUMS. Standard raw disks are independent after
creation. Portable disks retain their original backing until verified detachment
succeeds before publishing any new runtime or guest payload.

Component rollback restores the previous boot files, runtime and their recorded
pins. An independent disk stays independent, and rollback needs no new factory
image. This does not undo completed guest pacman transactions. The v0.9 portable
launcher's first hop remains unchanged and still acquires a full payload. Its
full previous installation is retained for automatic legacy-launcher recovery.
Manual downgrade of a template-free installation to a mandatory-template
launcher is unsupported; use its full compatible backup or distribution.

Legacy full installations can grow using their verified original template and
reset offline using the factory hash recorded in their receipt, even without
cached SHA256SUMS. A small raw disk with uncertain completeness now stops with
a recovery error instead of being automatically rebuilt. Its bytes are kept. Restore verified
original metadata or a backup, or explicitly use Start fresh to retain the old
disk while preparing a replacement.
