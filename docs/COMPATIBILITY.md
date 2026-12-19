# App compatibility

Try Omarchy runs the full x86_64 Arch Linux environment used by Omarchy. It is not a reduced web demo or a compatibility layer.

## What works

- Omarchy 4.6 desktop apps, themes, menus, keybindings, live theme backgrounds, and screensavers
- Arch packages installed with `pacman` from Omarchy's frozen stable Arch snapshot
- AUR packages installed with the preinstalled `yay` helper and the included `base-devel` toolchain
- Graphical Linux applications, including Visual Studio Code and Chrome
- Web browsing and outbound networking through the Windows connection
- Live Windows audio playback and recording device switching, host volume sync, camera and microphone support, two-way text, image, file and folder clipboard sharing, direct file drops into apps, and persistent files inside the guest
- Automatic HiDPI scaling matching Windows display scale, fullscreen across one monitor or **All displays**, and Windows battery and live unused-RAM reclamation with the bundled runtime
- Approved Windows desktop apps in the Omarchy launcher, opening shared files in Windows apps (**Open in Windows**), and opening approved Windows URL schemes inside Omarchy
- Host-folder sharing through the recommended `Omarchy Shared` folder or
  `-share <folder>` when the bundled WINQ-EMU runtime is available, including CPU rendering

## Current limits

- 64-bit Windows 10 or 11 with hardware virtualization is required.
- ARM64 Windows PCs (Snapdragon and similar) are not supported: the launcher, runtime, and guest image are all x86_64, and setup stops with an explanation instead of blaming virtualization settings.
- GPU acceleration depends on the bundled WINQ-EMU runtime and compatible Windows graphics drivers. Try Omarchy falls back to CPU rendering when that path is unavailable.
- Venus (Vulkan acceleration) stays off by default on NVIDIA GPUs until driver stability is verified; VirGL OpenGL and CPU rendering remain available.
- USB management exists, but general physical-device compatibility remains unvalidated. Camera and microphone capture passed on AMD Windows 11 hardware; additional device combinations remain unverified, and arbitrary PCI passthrough is unsupported.
- Networking uses QEMU NAT with loopback and opt-in LAN port forwarding. True bridged LAN networking is not implemented.
- The bundled source-built runtime (`r31`) ships live audio routing, free-page reporting, zero-blackout fullscreen transitions, crisp 1:1 fullscreen drawing, and clean guest shutdown on launcher exit. A separately installed runtime given with `-winq` is user-managed.
- Windows Hello approval for guest `sudo` and 1Password unlock is opt-in and needs Windows Hello on the PC; see [Windows Hello for guest sudo](WINDOWS-HELLO.md). Guest password authentication always remains available.
- Live playback and recording device switching works from host Settings and Omarchy's guest audio picker and persists across guest reboots; microphone access changes apply at the next VM start.
- Approved Windows apps open on the Windows desktop with a tray action to return. Displaying a Windows app as an embedded Hyprland window is not implemented.
- Host-folder sharing is not available with an external stock QEMU fallback.
- Text and image clipboard sharing work in both directions (images travel as PNG, up to 16 MiB). File and folder clipboard transfers stream up to 100 GiB and 10,000 entries, and native Windows file drops land directly in an open Files folder or drag into the app under the pointer (falling back to Downloads if the pointer moves).
- Portable mode is experimental pending broader external-drive and second-PC testing. Accelerated saved-session/RAM resume is not supported.
- S3 Windows sleep pauses and resumes Omarchy automatically; Windows Modern Standby (S0) does not deliver a suspend notification to desktop apps.
- The launcher boots its pinned kernel and initramfs from the release image, and the guest's pacman configuration holds `linux` and `linux-headers` so `pacman -Syu` and `omarchy-update` leave them alone. Kernel updates arrive with guest-image updates, which also carry matching modules onto existing disks.
- One-command migration to a real Omarchy installation is built into Settings > Recovery > Install Omarchy and `try-omarchy-export`; see [the migration guide](MIGRATION.md). [Stopped-VM backup and restore](BACKUP.md), snapshots, rollback, disk growth, space reclaim, and installation moves are available from Settings or command-line options.

Compatibility varies with Windows, CPU, GPU, and driver combinations. When reporting a problem, include a diagnostics bundle from the tray and whether Try Omarchy selected GPU or CPU rendering.

## Games, Blender, and Godot

The guest sees a virtio GPU. WINQ-EMU forwards supported OpenGL and Vulkan
commands to the Windows GPU through VirGL and Venus; this is shared graphics
acceleration, not physical PCI passthrough. The Windows graphics driver remains
in control of the GPU. The launcher cannot expose NVIDIA CUDA/OptiX by increasing
guest RAM or installing a Linux NVIDIA driver.

| Workload | What to check |
| --- | --- |
| OpenGL / Vulkan games | Test the actual title, required extensions, and performance. A working desktop does not establish game compatibility. |
| Windows games through Wine / Proton | Translation, graphics extensions, DRM, and anti-cheat impose additional title-specific requirements. |
| Blender | Test viewport and CPU rendering separately. CUDA/OptiX rendering is unavailable through this graphics path. |
| Godot | Test the selected OpenGL or Vulkan renderer with the actual project. |

Use `vulkaninfo --summary` and `glxinfo -B` inside the graphical guest session
to inspect the rendering devices. `llvmpipe` or `lavapipe` indicates software
rendering; a GPU boot record only establishes that the VM reached userspace
using the GPU launch path. It is not an application benchmark. The cached record
can also predate a driver update; its timestamp is shown in Settings.

Maximum performance allocates more currently unused host resources, but extra
vCPUs can increase WHPX scheduling overhead. Use Manual to compare allocations
with the same workload. Guest RAM, GPU mapping space, and dedicated VRAM are
different resources: the RAM control does not allocate a percentage of GPU VRAM.

Relevant platform references: [WINQ-EMU graphics support](https://github.com/cmspam/winq-emu),
[QEMU virtio GPU backends](https://www.qemu.org/docs/master/system/devices/virtio/virtio-gpu.html),
and [Microsoft's Hyper-V GPU support limits](https://learn.microsoft.com/en-us/troubleshoot/windows-server/virtualization/troubleshoot-hyper-v-gpu-assignment-partitioning-passthrough-issues).

The [Intel / RTX 5080 acceptance record](evidence/RESOURCE-PROFILES-INTEL-NVIDIA-2026-09-20.md)
documents working OpenGL and CPU-rendering checks alongside Vulkan and Blender
viewport failures on that particular driver/runtime combination.

The later [GPU application acceptance record](evidence/GPU-APPLICATIONS-2026-09-20.md)
tests an optional Blender source patch and conservative application profile in
the same QEMU desktop: Workbench, Eevee, Cycles CPU and saved scene data pass the
small-scene checks. Godot Compatibility and a SuperTuxKart race also pass.
See [installation, build and rollback instructions](GPU-APPLICATIONS.md).
Vulkan, CUDA/OptiX and physical passthrough remain unavailable on that tested path.

The separate [WSL GPU feasibility report](WSL-GPU-EXPERIMENT.md) contains reusable
checks for other PCs and application results using Windows' WSL GPU bridge.
WSL is not a launcher backend: the tested full Hyprland desktop cannot start
against WSLg, even though individual GPU applications can work there.

Current physical evidence centers on an AMD Windows 11 laptop.
