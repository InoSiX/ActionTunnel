# Action Tunnel 0.7.5

## Fixes

**VPN reconnects when the connection changes (Android)**
The VPN now switches address when the phone moves between networks, for example from home Wi-Fi to mobile data, and retries until the connection is back.

There were three causes:
- It checked whether the tunnel was working only while the VPN screen or the main window was open.
- A handshake from before the network change still counted as fresh, so a tunnel pointed at the home address never switched to the internet address.
- After a failed connect, it never tried again.

Now:
- A watch runs in the background whenever the VPN is wanted.
- A handshake older than 3 minutes counts as lost.
- A network change picks the best address at once.
- A failed connect is retried after 10 seconds, waiting longer after each failure, up to 5 minutes.

**Windows app clipboard**
WebView2's own "allow clipboard" prompt took the focus away from the page. The read that had asked for the prompt then failed, so only Ctrl+V worked. The Windows app now reads and writes the clipboard itself. This applies to *Send my clipboard*, *Copy what arrives* and the remote screen's clipboard buttons.

**Network map: a PC on a phone's hotspot was drawn "on the home network"**
Why it happened:
1. If the map could not tell where a device was, it assumed that any PC not marked as a laptop was at home.
2. A phone's hotspot has no router that reports the public address, so there was nothing to compare with home.
3. After a network change, a PC kept its old home addresses in the cluster for up to 10 minutes.

Now:
- Shared home addresses decide first.
- Different public addresses mean the device is away.
- If both devices report addresses and none share a network, the device is away.
- A PC that changes network reports it within 15 seconds.

**Saved websites**
On Android they now open inside the app, and their thumbnails show on every interface. The web thumbnails had stopped appearing when Websites moved to Backups in 0.7.4.

**Router and addon pages on Android**
"Open router page" (and the Pi-hole, OctoPrint and DSM pages) opens inside the app. Before, it failed with an error. The app accepts only the cluster's own certificates.

**Text in tiles**
Values such as the router's internet address get smaller instead of being cut off.

## New

**Folder sync** (Backups › Folder sync; Android: More › Folder sync)
Keeps two to four folders on different devices or storages the same, both ways:
- The newest change wins.
- A file changed in several places since the last round keeps the newest version everywhere. The others are moved to that folder's `.at-sync-trash/<date>/`.
- Deleted files go to the same trash folder (if *Mirror deletions* is on, which it is by default). Nothing is lost by a sync.
- The checks run on the device that holds the storage role (normally the Cluster Master), by default every 15 minutes, and *Sync now* starts one at once.
- If a device is asleep, the sync waits and changes nothing.

**Universal clipboard on Android**
The clipboard button in the title bar opens it. You can send what you type or what is on your clipboard, copy items, and pin or remove them.

**Downloads on Android**
- While a download runs, its notification shows the progress, speed and time left, with a Cancel button.
- When it finishes, the notification stays until you swipe it away. It shows the size, the duration and the average speed, with *Open folder* and *Open* buttons.

**Transfers**
- Uploads and Phone Backup keep running when the app is in the background, through a foreground service with its own notification.
- While anything is being transferred, a strip under the title bar shows downloads to the phone, uploads from it and copies between devices, each with its speed and time left.
- The Transfers screen also shows the speed and time left, and the average and duration once a transfer is done.

**Phone Backup**
- The folder is named after the phone's own name, not only its model number.
- *Free up space*: the device that holds the backup checks each photo and video byte for byte (SHA-256) against the phone's copy. Only files that match are offered for removal. You confirm the list, and Android asks once more. You can keep the newest 30 or 90 days on the phone.
- *View backed-up photos* opens a browser of the backup folder with thumbnails.
- *Back up now* is a full-width button at the bottom of its box.

**Android apps footer**
A bar above the navigation, opened and closed with a tap. It holds the screens and addons you choose, in your order. The pencil edits the list.

**Other Android changes**
- A device that is offline always says so: on device chips (Monitor and Tools now list offline devices too) and on Home tiles.
- qBittorrent shows a clear OFFLINE banner, the time of its last numbers and a Wake button, and dims the stale view.
- IRC messages sit in boxes, inside a framed conversation.
- "Full interface" was removed from More.

**Addons**
OctoPrint and Synology have an *Open OctoPrint* / *Open DSM* button on every interface.

## Still open
- The VPN fix can only be fully proven on a real phone switching from Wi-Fi to mobile data. Please try it.
- Folder sync copies whole files. A file that changes while it is being copied is retried in the next round.
- Phone Backup's *Free up space* needs Android 11 or later for the system confirmation. On Android 10 it works only with *All files access*.
