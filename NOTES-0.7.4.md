# Action Tunnel 0.7.4: release notes and evaluations

## What is new

**Sign-in and roles**
- Sign-in QR codes for another user, made only by the master or someone who may pair devices. The enlarged QR sits above everything else.
- Cluster Master roles can be split. VPN, chat, voice, storage, websites, clipboard and addons can each run on the primary or the secondary master (Settings › Site › Roles). All of them stay on the primary by default.

**Clipboard and settings**
- Universal Clipboard with a history of 100 items in a pop-out tile. On Android, *Share › Action Tunnel* sends text to it.
- Settings sync sends only what changed (see the evaluation below). The exchange is still recorded at log level.

**Addons, Synology and OctoPrint**
- Addon windows can be dragged and have minimise, maximise and close. Minimised windows dock as icons. "Open page" is gone.
- Synology DSM and OctoPrint open in an in-app window, with a pop-out button.

**Updates and backups**
- The update dialog has a Refresh button.
- Deployment offers the latest builds and warns when GitHub has a newer one.
- Deleting a backup page also deletes its files.
- Website backup is now under Backups, with an *Add a website* wizard.

**Devices and network**
- Shutdown and sleep are reported, with the statuses "Shutdown" and "???".
- The speed test runs from a source to a destination and shows the route.
- A Wake On LAN tab.
- Browse buttons wherever a folder is asked for.
- Links to the official PawnIO, TightVNC and ffmpeg downloads when they are missing.

**Remote desktop and shell**
- One tile per device: its screens (each can pop out), RDP/VNC, the web page or DSM, a shell, and Wake.
- Clipboard works both ways in the remote screen.
- The agent turns on Windows' *SoftwareSASGeneration* policy so that Ctrl+Alt+Del works.
- The remote shell has a Terminal mode, so full-screen programs and key prompts work. It uses a PTY on Linux and ConPTY on Windows, with Action Tunnel's own terminal emulator.

**Android**
- Monitor has a "This phone" entry and selects it first.
- Storage figures stay visible while a device is offline.
- Tabs start on an online device. The back button sits left of the folder path. Home tiles have borders.
- Every permission request is explained in a dialog first. *All files access* is asked on first run after sign-in.
- Phone Backup: photos and videos go to a folder in the cluster. It runs on Wi-Fi (or on any network if you choose), optionally only while charging, and skips files it has already sent.
- PC users can browse the phone's files. The owner turns this on in Settings › This phone, and it works while the app is open or listening.
- Viewing the phone's screen warns that the app must be open. View-only mode says why input is blocked.
- Voice hands over to Mumla. If Mumla is missing, the app offers to install it; if it is installed, the app connects directly with a 12-hour ticket that is tied to the device.
- A notice when the accessibility service needed for screen control is not available.

**Logging**
- Each device-to-device hop is logged with the bytes sent each way and its duration.

### Still open
- H.264 video for the remote screen. It is JPEG frames today.
- A native Opus voice screen on Android. Mumla and the in-app voice page cover voice for now.
- A "free up space" option in Phone Backup.
- Browsing a phone's files needs its app to be open or listening for alerts. This is an Android limit: a phone can only call out, so nothing can call it.

## Evaluations

### #14 Relay: byte-level splicing or API-level relay
When one device reaches another through a third, the middle device already splices the encrypted connection byte for byte (since 0.7.2). It cannot read the traffic. 0.7.4 logs each hop when it opens and when it closes, with the bytes each way and the duration, so the exchange stays visible at log level.

Web browsers cannot open raw sockets, so the web interface still goes through the API relay. Every such request is authenticated and is audited on the device that answers it. Splicing does not cut overhead there: the relay copies the same number of bytes either way.

A byte-level path could later carry large downloads in the Android app. **Decision:** keep the current design and keep the logging.

### #15 Using a subdomain of the home network for the VPN
100.88.0.0/16 sits in the carrier-grade NAT range, which home routers almost never use, so it does not clash with the home network.

Giving VPN clients addresses from the home LAN itself, such as 192.168.1.200–220, would need two things:
- The VPN holder answering ARP for those addresses (proxy ARP). Windows and DSM do not support this cleanly.
- Agreement with the router's DHCP server, so that it never hands out the same addresses.

If either is wrong, two devices share an address and both lose their connection. **Recommendation:** keep 100.88.0.0/16. Devices on the home network are already reachable through the tunnel. The range can be made configurable later if a network does clash.

### #21 Why opening a file on another PC needs "Control processes"
Opening a file *on* a PC means that PC starts a program, such as Word for a .docx file. Starting a program there is exactly what "Control processes" allows. A file can also *be* a program, such as a .exe, .bat or shortcut, so "open this file" can run anything. That is why the same permission guards it. To only *look* at a file, use the preview or download it; those need just "Read" on the shared folder.

### #23 Deleting from Disk usage on Monitor
Disk usage looks at whole disks, not only published folders, so deleting there is limited to the master. Even the master cannot delete:
- the root of a volume;
- system folders: `/bin /boot /dev /etc /lib /lib64 /proc /root /run /sbin /sys /usr /var/lib /var/packages /usr/syno`, and `Windows` and `Program Files`;
- Action Tunnel's own folders.

Deletions in shared folders follow the normal "Write, rename, delete" permission. Every deletion is audited.

### #35 OctoPrint plugins
Copying plugin pages into Action Tunnel would leave copies that fall behind when OctoPrint or a plugin updates. That was your concern. The addon therefore shows OctoPrint's own interface in an in-app window, served by OctoPrint itself, with a pop-out button. Plugins appear and update there as they do in OctoPrint.

OctoPrint must allow embedding (Settings › Server › "Allow embedding"). Without it, use the pop-out.

### Delta settings sync
Before 0.7.4, every device sent its whole record database to every other device every 30 seconds, changed or not. Now the two devices first compare a single hash of every record's key and version, which is a few dozen bytes. They swap version lists only when the hashes differ, and then only the records the other side lacks, or has older, are sent. A changed setting therefore travels once, as that one record. Devices on 0.7.3 or older still get the full exchange. Each exchange is still recorded at log level, with counts for same, delta and full.

## Third-party software and licences
The rule: Apache-2.0 code may be bundled; anything else is offered as a link to the official source, or not used.

| Component | Licence | How it is used |
|---|---|---|
| rclone | MIT | Link; place `rclone.exe` next to ActionTunnel.exe |
| TightVNC | GPL | Link to the official download |
| ffmpeg | LGPL/GPL | Link to the official download |
| PawnIO | GPL | Installed from the official installer, with the Windows prompt |
| Mumla | GPL | Installed from its store page; started by intent only |
| xterm.js | MIT | **Not used**; Action Tunnel has its own terminal emulator (`web/term.js`) |
