# Action Tunnel (next)

## VPN
- **Faster transfers over the VPN on a Synology Cluster Master.** DSM runs Action Tunnel as an unprivileged user, so the kernel kept the VPN's UDP buffers at its stock limit (often about 208 KB) instead of the 7 MB WireGuard asks for. Bursts of packets from a File Drop or file transfer were dropped, and TCP inside the tunnel slowed to a few MB/s or stalled. In a test rig with the same limit and a 50 ms round trip, a download went from 7.5 MB/s to 51 MB/s once the limit was lifted.
  - The DSM root helper (the Task Scheduler boot-up command shown in Settings › Shared folders) now raises `net.core.rmem_max` and `wmem_max` to 7 MB when it starts, and on request from the VPN. It only raises them, never lowers them.
  - When the limit goes up after the VPN has started, the VPN reopens its socket within 10 seconds to get the larger buffers.
  - The VPN diagnostics show the limit and the kernel's drop count for UDP 47112, with advice when the limit is too low.
- The VPN's own TCP stack now auto-tunes its windows up to 8 MB, so one transfer is no longer capped at about 10 MB/s on a 100 ms path (phone away from home).
- **Remote screen from a Windows PC is faster and sharper again.**
  - The 1.0.0 change to remote screen video (hardware H.264 through ffmpeg, the new frame pipe and automatic bitrate drops) is undone: it left ghosting behind moving things and was slower. Video goes back to how it was before.
  - Kept from that change: the AV1, VP9 and VP8 encoder settings and the better encoder check, which tells you why a codec is greyed out when ffmpeg is installed but its encoder fails.
  - Fast screen capture (Desktop Duplication) now really works. A wrong interface ID made it fail every time, so every picture came from the slow GDI copy, and the status tip said "no IDXGIOutput1 (Windows 7?)". It is built into Windows 8 and later, so there is nothing to install.
  - Only one mouse pointer. The PC no longer draws its pointer into the picture when the viewer has a mouse of its own; touch screens still get the drawn pointer.
