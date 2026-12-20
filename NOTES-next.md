# Action Tunnel (next)

## VPN
- **Faster transfers over the VPN on a Synology Cluster Master.** DSM runs Action Tunnel as an unprivileged user, so the kernel kept the VPN's UDP buffers at its stock limit (often about 208 KB) instead of the 7 MB WireGuard asks for. Bursts of packets from a File Drop or file transfer were dropped, and TCP inside the tunnel slowed to a few MB/s or stalled. In a test rig with the same limit and a 50 ms round trip, a download went from 7.5 MB/s to 51 MB/s once the limit was lifted.
  - The DSM root helper (the Task Scheduler boot-up command shown in Settings › Shared folders) now raises `net.core.rmem_max` and `wmem_max` to 7 MB when it starts, and on request from the VPN. It only raises them, never lowers them.
  - When the limit goes up after the VPN has started, the VPN reopens its socket within 10 seconds to get the larger buffers.
  - The VPN diagnostics show the limit and the kernel's drop count for UDP 47112, with advice when the limit is too low.
- The VPN's own TCP stack now auto-tunes its windows up to 8 MB, so one transfer is no longer capped at about 10 MB/s on a 100 ms path (phone away from home).

## Updates
- **Wake › Install no longer stalls on a PC that just woke.** Right after waking, a PC often has no internet for a few seconds, so its update check failed; the app read that as "already up to date" and stopped, leaving the PC awake and not updated.
  - The app now asks again every 10 seconds for up to 3 minutes until the update server answers, and retries the install up to 3 times.
  - The wait for the PC to wake is at least 5 minutes, or twice its usual wake time, instead of a fixed 3.
  - With Wake › Install › Sleep, the PC now goes back to sleep by itself about 90 seconds after the restart, so the app that started it can be closed. (A PC still on an older version is put to sleep by the app, as before.) It also goes back to sleep when there was nothing to install or the install could not start.
