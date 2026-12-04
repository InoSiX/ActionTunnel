# Action Tunnel 0.7.8

## Fixes

**qBittorrent: Remove, Remove with data and Set category did nothing**
Choosing an action from a torrent's ⋯ menu closed the menu and opened the confirmation. The menu's late "closed" signal then cancelled the confirmation at once. Every action that asks first is fixed, not only qBittorrent's.

**The screen blinked on the Files tab during transfers**
When a transfer writes into a folder you are looking at, the folder is re-read every few seconds. It used to blank to "Loading…" each time. The list now stays on screen until the new one is ready.

**Disk usage (treemap) switched folders by itself**
When you clicked into a folder, a slower answer for the previous folder could arrive afterwards and replace it. Only the folder last asked for is shown now.

**The app froze while a WebRTC screen tried to connect**
The screen window took every key press in the app from the moment it opened, even before it connected.
- Keys are now taken only once the screen is connected.
- A connection that does not come up in 25 seconds is given up. The window then offers Remote Desktop or VNC instead.
- A PC that does not answer the request in 20 seconds gets the same treatment.

**Check HTTPS was answered by the wrong device**
It ran on the device you were connected to, not on the device that hosts the addon. It now runs on the host.

**Android: the fan tile showed a car**
The icon now draws an actual fan.

## New

**ASUS router: signed in by itself**
*Open router page* now skips the router's sign-in, using the user name and password already set in the addon. The password stays on the Action Tunnel device; the browser gets only the router's session. It can be turned off in the addon's settings. If the sign-in fails, the router's own sign-in page shows as before.

**DNS troubleshooter** (Tools › DNS troubleshooter; Android: VPN screen, and the device's Reachability card)
Checks why a name does not lead where it should. It uses the site's internet name when the name is left empty.
- It asks this device's DNS, the local DNS (Pi-hole) and three public resolvers.
- It compares their answers with the site's internet address.
- It tries each address on the port.
- It checks the certificate served under the name.
- Findings include an out-of-date DDNS record, a home address published on the internet, and a local DNS that blocks or overrides the name. It also finds an IPv6 address that does not answer, missing NAT loopback, and an expired certificate or one that does not fit the name.
- On Android it also shows what the phone itself sees on its current network.

**Disk usage in Tools** (Tools › Disk usage)
- Pick any published folder to see it as a treemap, and switch folders from inside the window.
- Sizes use MB below 1 GB, GB below 1000 GB, and TB above.

**Transfers**
- The Transfers window is a real window. Its title bar has pop out, minimise to the dock, maximise and close; drag it by the title bar.
- The dock opens by itself as soon as a transfer runs. If you close it, it comes back only for a new transfer.
- The dock says what each transfer is doing right now, for example "Checking the copy of … before deleting the original".
- The dock is wider, so a speed like 999.9 MB/s fits.
- File names that do not fit scroll back and forth.

**qBittorrent**
- Every drive of the device that hosts the addon is shown as a ring with its letter, % full and used of total.
- A Category column changes a torrent's category straight from its row.
- The ⋯ menu is a small menu, as wide as its longest item.

**Remote Desktop**
- Each device has one row and one button per way in: **WebRTC** (the screen inside Action Tunnel, nothing to install), **Remote Desktop**, and **VNC**. WebRTC was the button called "Screen". The buttons are one size, on the right.
- Android: **WebRTC** is offered for Windows PCs and shows the PC's screen inside the app. It is in Remote connections and on the Home remote tile.

**Sign-in QR codes** can be valid for 10 minutes, 1 hour, 4 hours or 8 hours, as well as the longer times.

**Folder sync**
- *Include subfolders* (on by default). When it is off, only the files directly in the folders are synced, and files in subfolders are never treated as deleted.
- A pause/resume button on each sync's row. It is no longer in the edit window.

**Android footer**
- Only the tab opens or closes the Apps drawer.
- The tab is taller, so "Apps" is no longer cut off.
- The three dots that choose the apps are on the tab and show only while the drawer is open.
