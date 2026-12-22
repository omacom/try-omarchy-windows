# Testing a Windows release candidate

Use a separate data folder and a copy of any existing guest. Keep the original
backup untouched. Follow [RELEASING.md](RELEASING.md) for running a signed draft
candidate against locally served, authenticated assets.

For maintainer release rounds, use [the repeatable acceptance routine](RELEASE-ACCEPTANCE.md).
The full checklist below supports deeper checks and additional hardware reports.

## Hardware testing

Record the published baseline used for the test and the exact candidate hashes.
Reports on earlier previews remain useful, but must not be recorded as acceptance
of unreleased master changes. Maintainers pin signed candidates and exact
launcher/runtime/guest hashes before combined candidate rounds.

Most useful additional hosts: Intel or NVIDIA graphics, full Hyper-V enabled,
Core Ultra, Windows 10, and physical monitors with different scaling. The existing
AMD Windows 11 evidence is recorded in
[the v20 laptop acceptance](evidence/V1-LAPTOP-2026-09-19.md).

For an initial report, record the details below and test boot, GPU/CPU rendering,
keyboard focus, clipboard, video/audio, shutdown and relaunch. If available, add
sleep/resume, mixed-DPI movement and headphone switching. Report only what you
actually tested; one host need not complete every checklist. Maintainers should
run destructive interruption tests only on disposable copies.

## Report details

Copy this into the relevant issue. Mark untested items as untested.

```text
Launcher version and SHA256:
Runtime archive SHA256:
Guest release; fresh install or upgraded from:
Windows edition, version, and build:
CPU:
GPU and driver version:
RAM:
Physical machine or nested VM:
Full Hyper-V enabled; WSL2 installed:
Data filesystem and drive free space:
GPU rendering or CPU fallback:
Results and steps for any failure:
```

Use diagnostics from the tray or `TryOmarchy.exe -diagnostics` for failures.
Do not upload the guest disk or a full backup.

## Everyday use

- [ ] Fresh install at the default location and another local drive. Use the
  Windows folder picker for install location and sharing, including a long path.
- [ ] On a copied install, confirm that malformed preferences offer repair,
  declining leaves them unchanged, and accepting preserves the original file
  before restoring defaults without changing guest files.
- [ ] Cancel a download, relaunch, and finish setup without a broken install.
- [ ] New setup defaults to "Choose my username and password". Both that path
  and Quick start reach the desktop; existing installs keep their account choice.
- [ ] Quick-start SSH rejects password login and accepts the authorized key,
  including after upgrading an existing quick-start guest. Accounts you created
  yourself keep password login.
- [ ] GPU rendering, then CPU fallback, both reach the desktop.
- [ ] Keyboard and Windows key work only in the intended window; host shortcuts
  still work after switching away. Windows handles Win+L itself. Win+G and
  Win+Alt+G reach Omarchy in order; Xbox Game Bar may also open (Esc closes it).
- [ ] Text clipboard works in both directions, including Unicode, trailing
  newlines, copying an earlier value again, and reconnecting after a guest reboot.
- [ ] Shared files can be read and written from both sides.
- [ ] File/folder clipboard and transfer windows work in both directions with
  Unicode names, empty directories and matching file hashes; originals remain intact.
- [ ] Audio playback, device switching, and video work. Note microphone activity
  at idle and when an app starts and stops recording.
- [ ] Resize, fullscreen, and movement between monitors with different scaling.
- [ ] Guest reboot, poweroff, relaunch, Windows sleep, and resume.
- [ ] **Disconnect network** in the tray: Omarchy shows no connection and web
  pages fail, while the shared folder and sound still work and the window can
  still be resized. Leave it for 15 minutes, copying text in Windows meanwhile;
  no display recovery prompt appears. After **Reconnect network**, browsing and
  the clipboard in both directions work again. Restart Omarchy while
  disconnected; it comes back connected and the tray offers **Disconnect
  network**.
- [ ] At least one hour of use without the launcher exiting or input forwarding
  stopping. Report idle CPU after five minutes without animation.
- [ ] RDP and VNC sessions, including Ctrl+Alt+G as the input fallback.
- [ ] Image clipboard: a Windows screenshot pastes into an Omarchy app, and an
  image copied in Omarchy pastes into a Windows app. Text keeps working after.
- [ ] The guest clock matches Windows after a sleep and resume, and the desktop
  keyboard layout and time zone match the Windows ones on a non-US machine,
  including AltGr and dead keys.
- [ ] Close the VM window at a moved, non-maximized size; the next launch opens
  it there. Unplug the monitor it was on; the next launch opens maximized.
- [ ] `TryOmarchy.exe -reclaim` after deleting a large file in Omarchy;
  after shutdown the disk file is smaller and Windows free space never fell
  below 4 GiB during the pass. Repeat with Settings showing the new size.
- [ ] Settings: Rendering set to CPU and back to Automatic takes effect on the
  next launch; Guest CPUs shows the automatic choice for this PC.
- [ ] Remove Try Omarchy from Apps & features on a copied install; the folder,
  its shortcuts, and its entry are gone and the original install still runs.

## Physical battery details

Use the matching launcher and revision 48 guest on both a fresh install and a
copy of an existing disk. In Omarchy, run:

```sh
upower -i /org/freedesktop/UPower/devices/battery_BAT0
cat /sys/class/power_supply/BAT0/energy_full_design
cat /sys/class/power_supply/BAT0/energy_full
cat /sys/class/power_supply/BAT0/cycle_count
cat /sys/class/power_supply/BAT0/manufacturer
cat /sys/class/power_supply/BAT0/model_name
cat /sys/class/power_supply/BAT0/technology
cat /usr/share/try-omarchy/compat-version
dkms status -m try-omarchy-battery
```

- [ ] Compare UPower `energy-full-design` and `energy-full` with Windows
  `powercfg /batteryreport` design and full-charge capacity divided by 1000
  (Wh). Sysfs uses mWh multiplied by 1000 (microwatt-hours). UPower `capacity`
  should reflect full-charge/design health, separately from `percentage`.
- [ ] Confirm vendor, model, charge cycles and technology match values Windows
  reports. Unsupported readings stay unavailable; zero/unknown capacities and
  cycle counts must not appear as real readings.
- [ ] Open Omarchy's battery panel and confirm its health/cycles agree with
  UPower. Unplug/reconnect AC and sleep/resume Windows; charge percentage and
  charging state must still follow Windows. No charge-limit value is mirrored.
- [ ] On the upgraded disk, confirm revision 48 and only DKMS source 1.1.0.
  Run the normal **Update > Omarchy** with matching headers and confirm the
  battery module still loads, without the identical-module installation error.
- [ ] On a desktop PC without a battery, confirm `upower -e` has no BAT0 and
  Omarchy shows no laptop battery panel, while AC state and boot remain normal.

## Hardware matrix facts to record

The nested test VM cannot answer these; every physical report should.

- GPU vendor, driver version, and whether the desktop came up on GPU or CPU
  rendering (`render-probe.json` in the data folder records the result).
- Idle CPU of `qemu-system-x86_64w.exe` in Task Manager five minutes after the
  desktop settles, with and without a video playing.
- Whether the Windows microphone indicator lights at launch before any app
  records, and whether it lights when one does.
- Display scaling in use, and whether text in Omarchy is crisp at 125 percent
  and above; whether moving the window between monitors with different
  scaling leaves it usable.
- Whether audio follows a headphone plug-in mid-session.
- Whether the guest browses with the machine's VPN connected.

## Data and update recovery

Create a few identifiable files before each test and compare them afterwards.
Use the copied guest for interruption and low-space tests.

- [ ] A copied pre-transfer installation updates through its original signed
  feed into the Omacom candidate. Record starting and target versions, release
  URLs and redirects, signature verification, and preserved files. Force a
  rollback and confirm the copied installation still boots. Local candidate
  tests do not replace checking the public URLs after publication.
- [ ] An existing guest upgrades without replacing its OS, account, or files.
- [ ] Interrupt the first updated boot before readiness, then relaunch. Previous
  launcher and payloads return and the existing files remain readable.
- [ ] A preview that misses the bridge installs the bridge first, then stable
  on its next update check. Test direct stable install and stable-to-stable too.
- [ ] Grow the disk, verify capacity inside Omarchy with `df -h /`, and check the
  files. Lowering the preference and rolling back the launcher never shrink it.
- [ ] From Settings, back up a stopped VM, cancel an operation, and restore a
  separate copy. Verify its Start Omarchy and Settings shortcuts point to that
  copy, then boot it and compare the guest files.
- [ ] Reset from Settings after taking a backup. Confirm first-run setup on the
  next launch and that the previous disk is retained under `vm/before-reset-*`.
  Check keyboard navigation, file pickers, progress, and scaling of the controls.
- [ ] Low host free space produces a useful error and leaves the existing guest
  usable after space is freed.
- [ ] Configuration export restores the selected theme, personal configuration,
  and added packages on a separate fresh Omarchy installation.

- [ ] In portable mode, reset with `-portable -fresh`, reach a new guest, and
  verify that `vm/before-reset-*` retains the previous QCOW2 disk and identity.
  With Omarchy closed and the matching original factory payload restored,
  returning that retained pair to `vm` should recover the previous guest.

## Installation moves

Use a disposable copy and the candidate launcher throughout. Record source and
destination filesystem, allocated size, logical disk capacity, elapsed time,
launcher hash, and guest/runtime hashes.

- [ ] Move default to another drive, custom to custom, and back to default.
  Include same-volume moves, Unicode/spaces, and long paths. Retain unrelated
  installation files and recovery folders; shared folders stay external.
- [ ] Start from Desktop, Start menu, a downloaded candidate, and explicit
  `-dir` pointing at the old location. Each must use the moved guest. Open
  Settings from the old executable, then clean up the previous location.
- [ ] Confirm logical capacity and file checksums, sparse allocation, timestamps,
  Apps & features registration, and absence of unnecessary payload downloads.
- [ ] Cancel copying and terminate the helper during copying, directory
  publication, shortcut/registry updates, and retained-copy cleanup. Restart the
  candidate and verify recovery without booting a stale disk.
- [ ] Try low space, a disconnected drive, an occupied destination, links,
  additional NTFS data streams, a pending update, and a running/orphaned guest.
  Errors must keep data intact and identify the remaining recovery action.
- [ ] Keep a second Settings window open during a move. It must neither save to
  the old location nor recreate removed files. Uninstall after cleanup, then
  reinstall from the downloaded candidate without stale redirects.
- [ ] Move an independent restored copy while another installation owns the
  default pointer. Its default selection and shortcuts must remain unchanged.
- [ ] Check Settings at the smallest supported display size and scaling, keyboard
  navigation, full-path visibility, progress, and cancellation.

## Hardware coverage

Track results for Intel and AMD CPUs, integrated and discrete Intel/AMD/NVIDIA
GPUs, Windows Home and Pro, and each advertised Windows version. Include a
physical system with full Hyper-V enabled and a lower-memory host. A nested VM
helps with automation but cannot replace physical GPU and hypervisor coverage.
This matrix guides ongoing compatibility work and bug reports; completing every
row is not required before publication.

The runtime-specific checks remain in [RUNTIME-VALIDATION.md](RUNTIME-VALIDATION.md).
