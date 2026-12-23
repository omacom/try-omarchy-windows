# Using Try Omarchy for Windows

This guide covers setup, everyday controls, storage, and advanced options. For hardware and graphics limits, see [app compatibility](COMPATIBILITY.md).

## Install and update

Download [TryOmarchy.exe](https://github.com/omacom/try-omarchy-windows/releases/latest/download/TryOmarchy.exe) (~10 MB, [SHA256](https://github.com/omacom/try-omarchy-windows/releases/latest/download/TryOmarchy.exe.sha256)) and open it. First run asks where to store the virtual machine, graphics runtime, and downloads. Use the default Local AppData location or choose another local drive or folder. If Windows Hypervisor Platform is not enabled, setup asks permission to enable it and restarts once. Choose how to sign in before the downloads begin. Your own account is preselected and uses Omarchy's setup form to pick a username and password. The quick start skips that form and signs in as `omarchy` / `omarchy`. The app then downloads the GPU runtime (a portable [WINQ-EMU](https://github.com/cmspam/winq-emu) tree, ~17 MB) and the Omarchy image (~1.9 GB), both SHA256-verified, and starts Omarchy. Later launches open Settings before boot unless you choose a direct-launch shortcut.

Setup keeps Cancel visible and supports Tab, Shift+Tab, Enter and Escape. The
progress bar moves while a phase has no known total and shows measured progress
when the download size is known. Cancel asks before removing unfinished setup
files and keeps an existing working installation. If setup fails, use the error
to check connection, disk space or folder access, then reopen Try Omarchy to
retry. Copy a persistent error when contacting support through About.

While Omarchy starts, the setup window stays up with the starter keys and the
Omarchy window appears once its desktop and wallpaper are drawn, usually 40 to
60 seconds after launch. Cancel at that point shuts Omarchy down. The first
start with your own account shows the window right away instead, so Omarchy's
setup form can be filled in, and so do restarts from inside Omarchy.

Releases are Authenticode-signed by **Brandon South** through Azure Artifact Signing with a Microsoft identity-verified certificate. Windows shows that name as the verified publisher. Check it in the file's Properties > Digital Signatures tab or run `Get-AuthenticodeSignature .\TryOmarchy.exe` in PowerShell; the SignerCertificate subject should read `CN=Brandon South`. A publisher change will be announced in the changelog.

After the first successful setup, Try Omarchy offers optional Start-menu and Desktop shortcuts. Start-menu installs include a separate settings shortcut. They point to a stable copy of the signed launcher in the chosen data folder, so the original download can be moved or deleted. Opening a newer downloaded release refreshes that stable copy.

While Omarchy is running, the Try Omarchy tray icon can reopen its window, open the active shared folder, disconnect and reconnect its network, open Settings, create a diagnostics bundle, or request a clean shutdown.

Settings can also make the primary Start-menu and Desktop shortcuts start
Omarchy immediately. The separate Settings shortcut remains available.

Try Omarchy checks for updates when it starts. Release metadata is signed with a separate Ed25519 update key, and its authenticated hashes cover the signed launcher and the guest payload manifest. New files are fully downloaded and verified before they replace anything. The previous launcher, bundled runtime, and factory image remain available until the updated VM reaches a healthy boot, while `vm\disk.raw` is left untouched. If the first boot fails or is interrupted, the next launch restores the previous files automatically. `-no-update` stops the check for newer releases, but the launcher still brings the guest image and runtime to the versions built into it, downloading them in the background after Omarchy starts if they differ. To keep other versions, also pass them with `-release` and `-sums-sha256` (and `-runtime-release` and `-runtime-sums-sha256` for the runtime).

For the full guest OS update, open **Update > Omarchy** inside the guest after updating the launcher. Existing files and the writable guest disk are preserved; launcher rollback does not roll back guest package transactions. See [updating an existing guest](GUEST-UPGRADES.md).

The app always runs its own verified runtime. To test another WINQ-EMU build, start the launcher with `-winq` and that folder, for example `-winq D:\WINQ-EMU`. A folder at `C:\WINQ-EMU` is no longer picked up on its own. Stock QEMU from the old bootstrap is only used if the bundled runtime can't be downloaded.

## Essential keys

- **Windows key** acts as Super, but only while the Try Omarchy window is focused. Everywhere else it stays your normal Windows key, so the Start menu and Win+Shift+S keep working.
- **Win+G** and **Win+Alt+G** reach Omarchy's window grouping, but Windows' Xbox Game Bar reacts to them too and no app can stop it. If the Game Bar overlay opens, press Esc to get the keyboard back.
- **Ctrl+Alt+F** fullscreens the VM window itself on your Windows desktop (SUPER+F, below, is the in-Omarchy one).
- **Ctrl+Alt+G** grabs or releases raw keyboard input. If the host steals a shortcut you meant for Omarchy, grab first. Same trick if you're driving the VM over VNC or RDP and focus gets weird.
- **Alt+Tab** switches windows inside Omarchy while its window is focused. Use the right Alt key (**Right Alt+Tab**) or **Ctrl+Alt+Tab** for the Windows task switcher, also from full screen, or click another Windows window. If you would rather Alt+Tab always go to Windows, turn off **Send Alt+Tab to Omarchy** in Settings > General. The change applies right away.
- **Ctrl+Alt+End** sends Ctrl+Alt+Delete to Omarchy, where it closes all windows. Windows keeps Ctrl+Alt+Delete for its own security screen and no app can pass it through, the same reason Hyper-V uses Ctrl+Alt+End. Over Remote Desktop, Ctrl+Alt+End opens the remote PC's security screen instead.
- Hyprland is keyboard-first by design and the first hour is the adjustment period. Learn two keys and the rest follows: **SUPER+SPACE** opens the Omarchy menu, **SUPER+K** opens the keybinding viewer with every binding and its description. The everyday starters: SUPER+RETURN opens a terminal, SUPER+W closes the focused window, SUPER+F fullscreens it.

## Install location

New standard installs ask for a data location before downloading anything. The
default is `%LOCALAPPDATA%\TryOmarchy`. Choosing another local drive or folder
creates a `TryOmarchy` folder there and keeps a small
`%LOCALAPPDATA%\TryOmarchy\data-location.json` pointer so direct launches can
find it. Standard installs require an NTFS or ReFS local drive because the
virtual disk uses sparse files. Network locations are not supported. Existing
installs stay where they are, and an explicit `-dir PATH` still wins for that
launch. Portable mode continues to support exFAT through the `data` and
`payload` folders beside the executable.

## Settings

[Moving an existing installation](MOVING.md) is available from Settings.

Settings has General, Devices, Advanced, Recovery and Apps pages, camera selection,
camera/microphone switches, and About and launcher updates. See
[desktop controls](DESKTOP-CONTROLS.md) for behavior and validation.
[Audio device choices](AUDIO-DEVICES.md) switch live and persist
across guest reboots. The **Allow microphone access** setting still applies at
the next VM start.

`settings.json` in the chosen data folder keeps the choices that survive a
relaunch. These core VM settings have matching flags, and a flag given on the
command line wins for that launch:

```json
{
  "schemaVersion": 1,
  "fullscreen": false,
  "fullscreenDisplay": "",
  "memoryMiB": 0,
  "cpus": 0,
  "share": "",
  "shareDisabled": false,
  "sharedFolderPrompted": true,
  "forwards": ["tcp:2222:22"],
  "sshKey": "",
  "render": "auto"
}
```

`fullscreen` is the Immersive mode (`-fullscreen`). The General page's
**Fullscreen display** choice directs fullscreen output to the primary monitor
(empty), a specific Windows monitor, or **All displays** (`"all"`), which
places a fullscreen Omarchy display on every connected Windows monitor arranged
to match Windows Display Settings. If a selected single monitor is
disconnected, that launch uses the primary monitor and retains the choice for
when it reconnects. The matching flag is `-fullscreen-display`. By default,
Omarchy also matches your Windows display scaling on HiDPI screens unless you
set a scale in Omarchy's display panel or `~/.config/hypr/monitors.lua`.
`memoryMiB` overrides the
automatic guest RAM sizing (`-memory`, 0 keeps it automatic), `cpus` overrides
the automatic vCPU count (`-cpus`, 0 keeps it automatic), `share` remembers
the Windows folder shared into Omarchy (`-share`), `shareDisabled` turns that
folder off without forgetting it, and `forwards` are loopback port
forwards (`-forward`), and `sshKey` is the public key file to authorize when a
forward targets sshd (`-ssh-key`), and `render` picks the rendering path
(`-render`). Open Settings from the tray, the Start menu, or
`TryOmarchy.exe -settings`. Save, Cancel and Help stay visible while pages
scroll. CPU/RAM, graphics, storage, shared-folder, camera, microphone-enable and
LAN/SSH startup choices take effect on the next start. Audio endpoint choices
are sent to a running guest, and approved-app, Alt-Tab and local-forward choices
update live. Audio failures are reported; saving a route does not guarantee an
unavailable device can be used.

`render` is `auto` by default: the launcher tries GPU rendering and, when this
PC cannot run it, remembers that in `render-probe.json` so later launches go
straight to CPU rendering instead of repeating the failed attempts. It retries
the GPU path when the runtime or the display drivers change, and once a day.
`gpu` retries every launch; `cpu` never tries it (`-nogpu` means the same).

Automatic sizing gives the guest all logical processors but two, between two
and eight, and a third of the machine's RAM between 4 and 8 GiB (6 GiB with GPU
rendering, the same as before), reduced to what Windows can spare at launch.

### CPU and RAM profiles

Open **Settings > General > Resource profile** before starting Omarchy:

- **Balanced** keeps the automatic sizing above.
- **Maximum performance** samples Windows CPU activity for 750 ms and reads
  available physical RAM immediately before starting the VM. It gives Omarchy
  the unused capacity after leaving additional Windows headroom: at least two
  logical processors (one eighth of the host on larger machines), and at least
  4 GiB RAM (one eighth of physical RAM on larger machines). RAM is rounded down
  to 256 MiB steps. The supported limits remain 64 vCPUs and 64 GiB RAM.
- **Manual** shows the CPU count and RAM fields together. Automatic profiles hide
  these fields and retain their manual values for when you switch back. RAM is entered in
  GiB; either field can be 0 to use Balanced sizing for that resource. Requests
  exceeding the host CPU count or leaving less than 2 GiB physical RAM for
  Windows are rejected with an explanation.

Settings shows an estimate using the host state when the window opens. Maximum
performance measures again on launch. These are boot-time capacities: Windows
and Omarchy still share processor scheduling, and the launcher does not pin
cores, guarantee an FPS increase, or continuously resize a running VM. Save,
shut down, and relaunch to apply a change. Windows must retain headroom for
new applications, QEMU, and graphics resources.

If CPU measurement fails, or the PC has more than 64 logical processors,
Maximum performance uses the Balanced CPU count. An unavailable memory query
uses Balanced RAM sizing. A successful query showing insufficient free RAM
stops Maximum performance with an explanation instead of allocating that RAM.
The existing QEMU low-memory retry can still reduce an allocation if conditions
change after measurement; the effective allocation is recorded in `vm/shell.log`.

The profile is saved separately in `resources.json` so older launchers can
still read `settings.json` after rollback. Old CPU/RAM choices are preserved
and select Manual until a profile is chosen. Presets retain those manual values
for later use. Backups and snapshots include the profile.

For one launch, use `-resource-profile maximum-performance`, `balanced`, or
`manual`. Explicit `-cpus` and `-memory` flags override their individual
resources within any profile; `-memory` still takes **MiB**. For example:

```powershell
TryOmarchy.exe -resource-profile maximum-performance
TryOmarchy.exe -resource-profile manual -cpus 16 -memory 24576
```

**Graphics:** Settings > Advanced reports the last successful boot's rendering
path. GPU mode shares Windows' GPU through VirGL OpenGL and Venus Vulkan; it
does not assign the physical GPU to Linux. NVIDIA CUDA/OptiX and native PCI GPU
passthrough are not provided by this runtime. See [application and graphics
limits](COMPATIBILITY.md) before relying on a particular game or renderer.

Optional [Blender, Godot and SuperTuxKart launch profiles](GPU-APPLICATIONS.md)
document tested OpenGL paths, a separately built Blender compatibility patch,
installation and rollback. These are experimental application profiles, not a
change to the bundled graphics runtime or a claim of universal GPU support.

The guest follows the Windows time zone, default keyboard layout, and display
language. Each is applied inside Omarchy when it changes on the Windows side,
so a layout, zone, or language chosen inside the guest stays until Windows
changes. `-timezone`, `-keyboard`, and `-locale` override this for a launch:
`keep` leaves the guest alone, or give an IANA zone such as `Europe/Berlin`,
an XKB layout such as `de` or `us:intl`, or a locale such as `de_DE`. The
language takes effect at the next login inside Omarchy.

## Disk capacity

Open Settings and set **Disk capacity (GiB)**, or launch with `-disk-size 64`.
Standard installs accept 24 to 1024 GiB; 0 keeps the release default. The next
launch grows an existing disk in place and preserves its files. Lowering the
setting never shrinks the disk. A fresh guest uses at least the factory image's
required capacity.

Capacity is a limit, not space reserved on Windows. The sparse disk uses host
storage as you add files. Settings shows the current capacity and free space on
the Windows drive. Keep important files backed up outside the guest.

Deleting files inside Omarchy does not shrink the disk file by itself. While
Omarchy is running, `TryOmarchy.exe -reclaim` asks it to write zeros over its
free space, up to what the Windows drive can spare beyond a 4 GiB reserve and
at most 8 GiB per pass, and the disk file shrinks the next time Omarchy shuts
down. Run it again for another pass if a lot was deleted. The tray includes Reclaim disk space and Reclaim status.

This preference is saved separately in `storage.json` so older launchers can
still read their settings after rollback. An explicit `-disk-size` applies only
to that launch. Portable QCOW2 disks keep their existing capacity.

## SSH and port forwarding

Nothing listens by default. To reach Omarchy from Windows tools, forward a
loopback port:

```
TryOmarchy.exe -ssh 2222
```

That forwards `127.0.0.1:2222` to Omarchy's sshd for this session only and
asks the guest to start sshd for that boot. Nothing on your network can reach
it. Your `~/.ssh/id_ed25519.pub` (or `id_ecdsa.pub`, `id_rsa.pub`) is authorized
for the Omarchy account automatically; pass `-ssh-key PATH` to pick another
public key, or use none and log in with the password you chose in Omarchy.
The quick-start account only accepts keys over SSH, since its password is
public.
Then:

```
ssh -p 2222 <omarchy-user>@127.0.0.1
```

The same alias works for `scp`, Git, and VS Code Remote SSH. Other services
use `-forward tcp:8080:80` or `-forward udp:5000:5000` (repeatable); the guest
service must listen on its network interface, not only on its own localhost.
From Omarchy, `windows.host:<port>` (10.0.2.2) reaches a service on Windows without any
mapping.

Forwards saved under **Settings > Advanced > Port forwards** behave the same
way. While Omarchy is running, adding or removing a local forward takes effect
within a couple of seconds, with no restart. LAN forwards, which need a Windows
firewall rule, and forwards to guest port 22, which need sshd started at boot,
change at the next launch. Forwards given with `-forward` or `-ssh` on the
command line replace the saved list for that session and do not change live. Key-only or permanent SSH is Omarchy's own choice: run
`omarchy-setup-security-sshd` inside the guest. A fresh disk (`-fresh`) gets a
new host key, so remove the old `[127.0.0.1]:2222` entry from `known_hosts`
if ssh complains.

## Working offline

**Disconnect network** in the Try Omarchy tray menu takes Omarchy off the
network while it keeps running, as if you had unplugged a cable. Nothing inside
Omarchy can reach the internet or your local network until you choose
**Reconnect network**. Windows itself stays online. The item is available once
Omarchy has finished starting.

The shared folder, sound, camera and Windows Hello do not use the network and
keep working. These use Omarchy's connection to Windows, so they pause too:

- the clipboard and file drops, in both directions
- links and files opened in the other system, and approved Windows apps
- port forwards, including SSH
- the Windows battery reading, and setting the clock after Windows sleeps
- Reclaim disk space

They come back by themselves within about a minute of reconnecting. A transfer
that was under way has to be started again. Omarchy always starts connected, so
restarting it also ends the disconnection.

## Taking your setup to a real Omarchy install

Install Omarchy next to Windows on the same PC, then run one command in the
new install:

```
curl -fsSL https://tryomarchy.com/import | bash
```

It reads the trial straight off the Windows drive and brings over your
settings, themes, apps, files and projects, and if you pick them, your
browser profile and sign-ins. BitLocker and Fast Startup have to be off, and
Omarchy shut down, before installing. **Settings > Recovery >
Install Omarchy...** checks these, helps turn them off and shows the steps. The
[migration guide](MIGRATION.md) has the details.

To replace Windows or move to another computer, run `try-omarchy-export`
inside the trial first and restore the archive on the new install.

## Offline portable mode

The launcher also accepts `-portable` for an experimental, persistent USB
layout. In this mode it reads an authenticated release payload beside the
executable, makes no setup-time network requests, stores all guest state on the
removable drive, and uses a compact QCOW2 overlay that survives Windows drive
letter changes and works on exFAT. The independently pinned `SHA256SUMS` digest,
install receipts, cancellation handling, and atomic file publication apply to
the portable path too.

See the [portable USB guide](PORTABLE_USB.md) for the expected layout and
host requirements. Bundle preparation and additional host launchers are kept
out of this core Windows change so they can be reviewed separately.

Or skip the app and drive QEMU from PowerShell: `scripts\bootstrap.ps1` then `scripts\launch-omarchy.ps1` (elevated).

## VM backups

Backup, restore, and reset controls are available in Settings for stopped
standard installs. Restore creates a separate copy. Command-line options
are also available. See the [backup guide](BACKUP.md) for usage,
storage requirements, and current limitations.

## FAQ

### Isn't this just QEMU in disguise?

Yes. The app uses QEMU on WHPX and handles VM devices, graphics, input, setup, and supervision. It keeps the guest and its data in the folder you choose.

### Why is the download only ~10 MB?

TryOmarchy.exe is just the launcher. On first run it fetches the GPU runtime (~84 MB) and the Omarchy image (~2 GB), SHA256-verifies both, and caches them in the data folder you chose. After that, launches work offline.

### Why not just use a live USB?

A live USB requires rebooting and needs extra setup to keep changes between sessions. Try Omarchy runs beside your Windows apps and keeps its files between launches.

### What are the quick-start credentials?

The quick-start account is named `omarchy` and its lock-screen password is `omarchy`. Sudo does not ask for a password on this account. Run `passwd` in Omarchy to set your own password. SSH accepts only keys for this account, because its password is public. Try Omarchy does not enable SSH or expose inbound network ports unless you ask for a forward with `-ssh` or `-forward`. Those bind to `127.0.0.1` unless you choose a LAN forward, which other devices on your network can reach.

### How do I remove Try Omarchy?

Close Omarchy, then use **Remove Try Omarchy** in Settings, the Try Omarchy
entry in Windows Apps & features, or `TryOmarchy.exe -uninstall`. It offers a
full backup first, then removes the shortcuts, the Apps & features entry, the
saved data location, and the data folder with the launcher, runtime, image,
and writable virtual disk. Windows shared folders and the original downloaded
`TryOmarchy.exe` are kept; delete those by hand if you no longer want them.

Removing the data folder by hand still works; the Apps & features entry then
stays until you remove it from there.

### I have the full Hyper-V feature set installed. Will it conflict?

WHPX and Hyper-V share the same Windows hypervisor and are designed to coexist. GPU boot, camera capture, file drop, guest reboot, and shutdown passed with the full Hyper-V role enabled on an AMD/Radeon Windows 11 laptop. Intel/Core Ultra, NVIDIA, and simultaneous workloads in another Hyper-V VM remain unverified.

## Reporting a problem

Choose **Create diagnostics...** from the tray while Omarchy is running, or run
`TryOmarchy.exe -diagnostics`. It writes one zip under the chosen data
folder's `diagnostics` directory with the launcher and QEMU logs, the
guest's console output, redacted settings, install and update state, the guest
manifest, and machine facts (Windows build, CPU, memory). It includes no disk
images or home-folder files. Folder paths, account, computer and display
names, private network addresses and SSH keys are removed from every file, so
the zip can be attached to a
[bug report](https://github.com/omacom/try-omarchy-windows/issues/new/choose)
as is. Include the launcher version, Windows version, GPU and driver when known, and
what you expected to happen.

## Factory images and offline reset

With a launcher that supports template-free installations, ordinary updates
download boot components and the Windows runtime.
Your independent writable disk can start offline without a cached factory image.
Creating a new disk or choosing Start fresh obtains the exact selected release's
factory image and verifies it before replacing your system. A matching local
image allows offline reset. Otherwise connect to the internet and retry; failed
or cancelled acquisition keeps your existing system.

Template-free backups require a launcher that supports them to restore. Keep a full
compatible installation if you need an older launcher. Portable factory-backed
disks must retain their original backing file until the launcher has verified
an independent conversion. Never replace that file with a newer factory image.
