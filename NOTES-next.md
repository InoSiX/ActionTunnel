# Action Tunnel (next)

## VPN
- **Faster transfers over the VPN on a Synology Cluster Master.** DSM runs Action Tunnel as an unprivileged user, so the kernel kept the VPN's UDP buffers at its stock limit (often about 208 KB) instead of the 7 MB WireGuard asks for. Bursts of packets from a File Drop or file transfer were dropped, and TCP inside the tunnel slowed to a few MB/s or stalled. In a test rig with the same limit and a 50 ms round trip, a download went from 7.5 MB/s to 51 MB/s once the limit was lifted.
  - The DSM root helper (the Task Scheduler boot-up command shown in Settings › Shared folders) now raises `net.core.rmem_max` and `wmem_max` to 7 MB when it starts, and on request from the VPN. It only raises them, never lowers them.
  - When the limit goes up after the VPN has started, the VPN reopens its socket within 10 seconds to get the larger buffers.
  - The VPN diagnostics show the limit and the kernel's drop count for UDP 47112, with advice when the limit is too low.
- The VPN's own TCP stack now auto-tunes its windows up to 8 MB, so one transfer is no longer capped at about 10 MB/s on a 100 ms path (phone away from home).

## File Drop
- **Guest uploads no longer fail with "Unable to prepare transfer destination."** The save folder check only made the folder, which passes for an existing folder Action Tunnel can't write in (common on a Synology NAS, where DSM runs the package as the ActionTunnel user with no write permission on a shared folder until it's granted).
  - File Drop now proves it can write in the folder, both when you choose it and before each upload. On a Synology NAS it first tries to give itself Read/Write on that folder through the root helper or the linked NAS addon.
  - If it still can't write, the guest sees that the receiving device can't save files right now, and you get an alert saying which folder and how to fix it. The File Drop page shows the same warning.
- **Phones that can only use Direct Save are told so up front.** When a browser has no save-file picker, can't hold the file in memory, and its private storage is too small (iPhone Safari gives a page about 1 GB), the download page says Direct Save is the only option, explains that it's still HTTPS but not end-to-end encrypted through the tunnel service, and makes Direct Save the main button for those files.
- **Request a Direct link.** On a Cloudflare or localhost.run Send link, a guest whose browser can only use Direct Save can tap **Request a Direct Link**. The person who made the link gets an alert, and the File Drop page shows the request with Approve and Decline. Approving makes a one-use Direct copy of the link (your DDNS address, no tunnel service, same expiry), copies it for you, and the guest's page shows **Open Direct Link** within a few seconds.
