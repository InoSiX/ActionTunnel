# Action Tunnel 0.7.3

One-stop-shop network controller, supporting 3rd party orchestration of device-device file
transfers, administrative controls and power commands housed within an encrypted tunnel.

Action Tunnel controls your PCs, NAS and transfers from one place. It has a Windows node, an
Android app and a web interface. A Synology or Raspberry Pi can run the always-on agent, and you
can host your own push gateway.

## What is in this repository

| Folder | What | Install |
|---|---|---|
| `windows/ActionTunnel-0.7.3-Setup.exe` | Windows installer: service, app and sensor helper | Run it and follow the wizard (Windows asks once for administrator rights). It updates an earlier version in place and keeps your settings. Remove it in Settings › Apps, like any program. `windows/app/` holds the same files, used by devices that update themselves. |
| `android/ActionTunnel-0.7.3.apk` | Android app (Android 10+) | Open the APK on the phone. It installs over earlier versions. |
| `synology/ActionTunnel-0.7.3-x86_64.spk` | DSM 7 package (x86-64, e.g. DS1019+) | Package Center › Manual Install. |
| `raspberry-pi-arm64/` | `.deb` for Raspberry Pi OS 64-bit, plus the bare binary: the service, and (0.8.8) the desktop app, Menu › Internet › Action Tunnel | `sudo apt install ./actiontunnel_0.7.3_arm64.deb` |
| `linux-x64/` | `.deb` for Debian/Ubuntu x64, plus the bare binary: the service and the desktop app | `sudo apt install ./actiontunnel_0.7.3_amd64.deb` |
| `updates/stable/manifest.json` | Signed list of this release's files | Read by the **Check for updates** button on every device |
| `source/` | Everything needed to rebuild | `source/build.sh` |
| `mockups/` | Design screens | — |

**Release keys in a cloud session:** `source/build.sh` looks for `ActionTunnel-keys/` next to the repository
folder. When it is missing and the environment variable `AT_KEYS_B64` is set (a base64 `tar.gz` of that
folder), it restores the keys there first, so a fresh cloud container can sign releases.

## Updates

Settings › **Updates** › **Check for updates** looks for a newer release here and offers the
package for that device: the Windows service and app, the Linux or Pi binary, the Synology
package, or the Android app (in the app: Settings › App updates). Every file is listed with its
SHA-256 in `updates/stable/manifest.json`, which is signed with the Action Tunnel release key;
devices install nothing else, and refuse downgrades.

**This repository is private.** Devices cannot read a private repository on their own. Either
make the repository public, or give the devices a read-only token:

1. On GitHub: Settings › Developer settings › Personal access tokens › **Fine-grained tokens** ›
   Generate new token. Repository access: **Only select repositories** › this repository.
   Permissions › Repository permissions › **Contents: Read-only**. Generate, and copy the token.
2. In Action Tunnel (master): Settings › Updates › *GitHub token*. Paste **only the token**. It
   starts with `github_pat_` (or `ghp_` for a classic token). Not a password, session cookie or
   SSH key. Since 0.5.0, extra text pasted around it is removed, and the page shows which kind of
   token is saved (for example `github_pat_11A…ABCD`) or that the saved value is not a token.

The token is kept on your devices and never sent to phones or browsers: downloads pass through
the device. "updates/stable/manifest.json was not found" with a token saved means GitHub does not
let that token see the repository: check *Repository access* in the token's settings.

To publish a release: run `source/build.sh` (it writes the packages and the signed manifest into
this folder), then commit and push. Devices see it within a day, or at once with the button.

## First run

1. **First device.** Open Action Tunnel and choose **Create a new cluster**. On the same PC, and in
   the Synology install wizard, no setup code is needed. A setup code is asked for only when you
   set up a headless Pi or Linux box from another computer. It has a copy button.
2. **Every other Cluster Node.** Open Action Tunnel on it. Clusters on your network are listed at the top;
   choose **Join**. For a device on another network, type the address (for example your
   dynamic DNS name) or choose **QR code** and scan the join code from Admin › Devices ›
   **Add a PC or agent** on a Cluster Node. Action Tunnel first checks that the cluster
   answers there, then asks you to sign in. In the Synology install wizard, choose
   **Join my existing cluster**.
3. **Welcome steps.** These follow automatically:
   1. Internet access, including your dynamic DNS name (an ASUS `asuscomm.com` name works as is).
   2. Wake-on-LAN.
   3. Shared folders.
   4. Your other Cluster Nodes.
   5. Pairing the phone.
4. **Pair the phone.** Go to Admin › Devices › **Pair a phone**. **Enlarge** fills the screen with
   the QR code. You can also type the code and address, or scan a photo or screenshot of the code.

Some settings need a restart: the connection mode, listening addresses, port and certificate.
Saving one of them asks **Restart now** or **Later**. The **Settings changed** banner lists every
waiting change as *before → now*, across all pages, until you restart or discard.

## AI assistants (MCP)

Every device answers the [Model Context Protocol](https://modelcontextprotocol.io) at
`https://<device>:47110/mcp`, so Claude and other AI assistants can use the cluster. Tools:
`whoami`, `list_devices`, `device_info`, `list_roots`, `list_files`, `read_file` (text, first
100 KB), `list_transfers`, `start_transfer`, `control_transfer`, `wake_device`, `power`.

The assistant acts as the account whose token it holds: the same permissions, device forwarding
and audit log as the web interface. Make a separate account with only the permissions it needs.

1. Get a token (from your home network, or with web access from the internet turned on):

   ```bash
   curl -sk https://MYPC:47110/api/login -H 'Content-Type: application/json' -d '{"user":"assistant","password":"…"}'
   ```

   Copy the `token` value. It lasts as long as a web sign-in (the cluster's session length, at most 14 days).
   Signing out with it, or disabling the account, ends it.
2. The device's certificate is self-signed and names the device's own host name (not its IP address),
   so connect by host name and trust the certificate:

   ```bash
   openssl s_client -connect MYPC:47110 </dev/null 2>/dev/null | openssl x509 > ~/actiontunnel.pem
   ```
3. Add it to Claude Code:

   ```bash
   claude mcp add --transport http actiontunnel https://MYPC:47110/mcp --header "Authorization: Bearer TOKEN"
   ```

   and start Claude Code with `NODE_EXTRA_CA_CERTS=~/actiontunnel.pem` set.

Only `Authorization: Bearer` is accepted (no browser cookies), and requests from web pages
(`Origin` header of another site) are refused.

## New in 0.7.3

- **Sign-in page:** the packages box is now its own card under the sign-in card, called
  **Deployable Packages**, rolled up until opened (open on Android). The two cards no longer
  crowd each other, and package buttons wrap their text, so the Windows installer's name no
  longer runs into its file name.
- **Website backup, "Links to follow: 0"** now saves only the page the address opens (and
  what it uses). Before, 0 was taken as "not set" and became 3, which saved most of the site.
- **Saved copies are listed again.** The device's record of a finished copy was refused, so
  Saved copies stayed empty. Removing a copy is now a signed request.
- **Viewer inside Activities › Website backup:** **View** shows the copy in the page (Back,
  First page, Pop out, Close); the pop-out window is still there. Links to pages that are not
  in the copy have a red ✕; clicking one explains why and offers the live page.
- **Network map (web and Android):** "Relay holder" is now **Cluster Master** everywhere. The
  Cluster Master is always in the middle. When the primary is offline it stays on the left
  with a red **?** and the device standing in is labelled; the secondary waits on the right
  while it is not needed. The arrows show the paths as before.
- **Android** version 0.7.3 (build 73).
- Mumla on Android and six proposed features are evaluated in `PROPOSALS-0.7.3.md`.

## New in 0.7.2

**Fixes.**
- **Files and remote screens in the Windows app** no longer fail with "<device> answered instead
  of <this PC>". A folder on another device is fetched by this device on the page's behalf, and
  the answer was labelled with the other device's name, which the 0.7.1 page refused.
- **Website backup to a NAS**: a destination that cannot be written now fails at once with the
  reason, instead of every page failing with "no such file or directory". On Synology, Action
  Tunnel runs as the DSM user *ActionTunnel*: give it Read/Write on the shared folder (Control
  Panel › Shared Folder › Edit › Permissions › System internal user). The message says so.
- **Monitor and PawnIO**: a PC with PawnIO no longer flips to "needs the PawnIO driver" whenever
  its sensor helper restarts; the last readings stay and the helper restarts within seconds. A PC
  without PawnIO gets an **Install on <PC>** button in the Monitor banner.
- **Pop-out windows** (IRC chat and others) no longer blink between clear and solid as the mouse
  moves over a see-through window: the Windows app reports the pointer from the window's bounds.
- **Edit published folders**: ticking a subfolder no longer reloads the list (it kept jumping
  back to the top); **Tick all / Untick all** added.
- **ASUS router › Open router page** in a browser opens the router in a new tab (in a frame it
  stayed blank: browsers block the device's own certificate there, and the router refuses frames).
- **OctoPrint** says what is wrong (printer switched off, OctoPrint not connected to it, lost
  after an error, connecting), instead of "not connected to OctoPrint (or busy)".
- **Android** reports its real version (0.7.2, build 72).

**Devices reach each other through the Cluster Master when they cannot directly.** Every call
between devices (commands, Files, transfers, jobs, sync) tries the direct connection first. When
it cannot be opened, the device connects to the Cluster Master, which passes the encrypted
stream on: TLS stays end to end, pinned to the far device, so the Cluster Master cannot read it.
The direct path is tried again every two minutes, so it is used again as soon as it works.

**Voice chat hosted by the Cluster Master.** The Cluster Master runs a Mumble server (TCP 64738,
always on while it holds the role, like the IRC chat). Activities › Voice › **Join cluster
voice**: no address, no password, every device joins the same server. Mumble programs can join
too, with your Action Tunnel account as user name and password. Switch it off in the site
settings if you run your own Mumble server.

**Android.** A **VPN quick-settings tile** and a **home-screen widget** switch the VPN to the
Cluster Master on and off. **More › Full interface** shows the complete web interface inside the
app (signed in, certificate pinned), so every function and setting is reachable from the phone,
including remote shell, saved jobs, labels and diagnostics; **More › Voice** joins cluster voice.

**Also new.**
- New app icon everywhere (Windows, Android, Synology, web).
- **Deploy On** shows the whole link. The master and user managers can make a link that
  **downloads and signs in** the new device's browser once, as an account they choose (24 hours,
  one use).
- Every list of five or more checkboxes has **Tick all / Untick all**.
- Monitor: rename any tile, and every temperature sensor (fans could already be renamed); the
  names show on the web, in the Windows app and on Android.
- Web chat: **Joins/leaves** is a switch like the others.
- The VPN lists each device once, by its name: a phone that makes a new key (reinstalled app)
  replaces its old entry, and the network map no longer keys VPN devices by address.
- Files at phone width shows the names (the Type and Modified columns step aside); the device
  tabs show the whole name with "this device" underneath.

## New in 0.7.1

**Fixes.** Monitor never shows one device's readings under another's: an answer from the wrong
device (a slow request finishing after you switched, or an address that moved to another device)
is refused, and the stale address is forgotten. Disk usage no longer counts /proc, /sys and /dev
(the "128 TB kcore"). The ASUS router addon reads firmware that sends broken JSON, and has a
**Refresh** button. Pairing from a screenshot or photo on Android tries harder (several sizes,
light-on-dark codes, large photos).

**Files.** Every device is listed, including the one you are using (with *Share a folder* when it
has none). A folder that is a whole system disk ("/" on a NAS) is never opened by default and shows
a warning. The folder bar is smaller, with the buttons beside it; *New folder* has a folder icon;
the extension has its own **Type** column. Double-click a picture, video, music, PDF or text file
to open it in a window of its own (also right-click › Open in a window).

**Website backup.** With "links to follow: 0" only the first page and what it uses are saved
(header links such as *next* and *amphtml* were followed before). The download rate, what was
found and saved, and **why** items were skipped (with the last ones) are shown; the list no longer
blinks. Devices without root certificates of their own (some NAS) use Mozilla's. **Saved copies**
are shown as tiles (a picture of the page and its title) or a list, and open in a plain window
that works without the internet.

**Remote screen.** Capture and encoding overlap, and one GDI call copies and scales the screen:
frame rates up to 60 instead of about 10. **Direct only** keeps the picture off the Cluster
Master's relay.

**Activities.** Chat hides *joined/left* lines (a button shows them), sends **files** (IRC programs
are offered them by DCC, and can send by DCC too) and pops out. **Voice (Mumble)**: a Mumble client
with channels, text, push-to-talk or an open microphone, in a window of its own if you like; the
device you are on connects to the Mumble server directly. Android has Chat and Website backup.

**Also.** Task Manager columns sort (click again to reverse); startup apps have proper switches.
Monitor and Home have modern tiles (rings, a performance dashboard, minimal bars, a core grid, a
spinning fan), and the tile pickers show a preview. The sign-in page offers the installers for
download on the home network. On Synology, Action Tunnel opens as a DSM window, with a **Web
interface** button in its title bar. The Windows app's right-click menu is the app's own (editing,
copying, Reload) rather than a browser's.

## New in 0.7.0

**Names.** A *site* is now a **cluster**. The device that holds the relay (the *relay holder*) is
the **Cluster Master**; the other PCs, NAS and agents are **Cluster Nodes**. Every screen, message
and the Synology wizard use the new words; nothing changes in how they work.

**Activities** (new in the menu)
- **Chat:** an IRC server on the Cluster Master. Channels (#general to start, `/join #name` for
  more), `/me`, `/topic`, links, profile pictures. Everyone shows as **USERNAME@DEVICE**, the account
  and the device they are signed in on. Any IRC program can join too: the Cluster Master, port
  **6697 (TLS)**, server password `account:password` (`account:password:123456` with two-factor
  sign-in); its nick there is `account|device`.
- **Website backup:** saved websites, each with **Save now**. The wizard asks for the address and
  where to keep the copy (by default on the Cluster Master, which also downloads). Everything the
  pages need is saved: style sheets, scripts, pictures, fonts, video and sound, HLS streams
  (`.m3u8` and their pieces) and files on other servers (CDNs); links are changed so the copy works
  offline, and *Open <site>.html* at the top opens it. When the Cluster Master cannot get the site,
  the app offers to download it from the device you are using instead.

**Files**
- Columns can be resized (drag the edge between titles; double-click resets). Size and Modified
  keep their width, so the play button and the size always show; a long name scrolls by under the
  mouse.
- **Right-click** a file: Play (video, sound), Open (pictures, text documents, PDF), Extract…
  (archives), Open on the PC, Copy to the other side, **Create compressed archive…** (also for
  several selected items), Download, Rename, Delete.
- Text documents open in a window. Pictures and videos show a preview when the mouse rests on
  them (videos need ffmpeg on the device that holds them).
- Archives use **libarchive** (`bsdtar`; built into Windows 10 and 11 as `tar.exe`, the
  `libarchive-tools` package on Linux and the Pi): create ZIP, 7z, tar.gz, tar.xz, tar.bz2 or tar;
  open 7z and RAR without 7-Zip, and tar.xz, tar.zst, iso, cab. The device that holds the files
  packs or unpacks them, and writes the result wherever you choose, even on another device.

**Transfers**
- Large files no longer sit at 99–100 %. That was Action Tunnel's own check of the copy (not a
  virus scan): it read the whole copy back across the network. The destination now checks its
  copy itself and sends only the result; the queue shows *Checking the copy…* meanwhile.
- A transfer handed to another device could run twice when that device answered slowly, leaving a
  copy stuck at "0 B of 0 B". Each job now has its ID from the start, so it is created once.
  A job still counting its files says so instead of showing 0 %.

**Remote screen (WebRTC)**
- Keys and clicks reach **games and programs run as administrator** (FFXI and others) and the
  **sign-in and lock screens**, which are now shown too (you can type the password). The service
  starts a capture agent as SYSTEM in the console session; the tray app is still the fallback.
  Keys are sent with their scan codes, which games read. *Keys › Ctrl+Alt+Del* works where Windows'
  *SoftwareSASGeneration* policy allows it.
- **Frame rate** of your choice, up to 30 fps.
- A popped-out screen has one title bar (its controls moved into the window's own).

**Power**
- Every power action you send is followed in a small panel: the delay, the wait for copies, the
  **countdown on the PC with its time left**, someone at the PC writing an answer, then done,
  failed or cancelled, with Cancel while it waits.
- When the person at the PC cancels and writes a message, the app that sent the action shows it
  as a **popup** (web, Windows and Android), besides the notification.

**Addons**
- The settings ask only for what the chosen service uses (no DSM 2-step code or API key for
  qBittorrent, and so on).
- Right after saving: **Establishing connection, please wait…** instead of an error, while the
  device starts the addon and signs in.
- **ASUS router** (stock ASUSWRT/Merlin web interface): model, firmware, internet address,
  traffic, CPU, memory, uptime, the devices it sees (wired or which Wi-Fi band); Reboot, Restart
  Wi-Fi, **Open router page** (its own web page in a window), and a rule when a device joins.
- **Pi-hole** (5 and 6), on the Cluster Master by default: queries, blocked, blocklist, clients,
  pause blocking (5 min, 30 min, 1 h, until turned on), update blocklists, restart DNS, the latest
  queries with Block / Allow, and its own page in a window.
- **OctoPrint:** the live webcam stream; a `127.0.0.1` stream or snapshot address is changed to
  the Pi's own (or set your own in the addon's settings). **Connect printer…** chooses the serial
  port, baud rate and printer profile (remembered in the addon, optionally saved in OctoPrint).
  **PSU Control** plugin: printer power on/off. **Dock**: the live camera and the print (progress,
  time left, temperatures) in the corner.
- Shortcuts can be **rearranged**: drag them in the bar, or use Arrange.

**More**
- **Profile pictures** (PNG, JPEG, WebP, and GIF that moves): Settings › My account.
- **Pop-out Monitor:** a third slider for the **tiles' background**; the window and title bar can
  go fully clear while tiles are shown, so the tiles float on the desktop.
- **Android:** a new version is offered in a dialog when the app opens: **Download and install**
  from there (Settings › App updates still works). Android's installer is used directly; if Android
  first asks to allow Action Tunnel to install apps, the update continues by itself afterwards.
- **Android:** a request to see the phone's screen shows on the phone within a second while the
  app is open (it was checked once a minute).

## New in 0.6.9

- **Phones on Monitor.** Pick a phone among the devices on Monitor: battery, storage, memory,
  network, power and heat, its connection to the site, each as a tile you can move, resize, add
  or remove (Edit). To spare the battery the phone reports **only while someone looks**: every
  10 minutes while the page is open, or at once with **Update now**. A timer next to the phone's
  name shows how old the numbers are and when the next ones come. The phone learns it through
  the site's push channel (Settings › Notifications in the app) or, while its app is open, once
  a minute.
- **A phone's screen, with control** (Remote Desktop › Phones). The phone asks the person
  holding it, then Android's own capture prompt; nothing is shared before both. Taps, swipes,
  Back, Home, Recent apps, notifications, lock and typing need the *Action Tunnel remote
  control* accessibility service, turned on once in Android's settings; without it the screen
  is shown only. WebRTC to the viewer (pion, MIT), so any modern browser and the Windows app
  work; "Stop" in the phone's notification ends it.
- **Remote shell** (Tools › Shell): PowerShell or the command prompt on Windows, bash or sh on
  Linux and Synology, as the service. Master and script editors only; every line is audited.
- **Remote Desktop** (was Remote connections): grouped *by type* or *by device*. A PC with
  several screens offers each one; each pops out into a window of its own, one per screen.
- **Pop-out windows:** two transparency sliders in the title bar, *background and title bar*
  (text and controls stay solid) and *everything*. With the mouse over the window it is solid.
- **qBittorrent:** the shortcut window pops out. **Add torrents** works like qBittorrent's
  own dialog (drop .torrent files or browse, magnet links folded below, save path, category,
  tags and options) and lists each torrent's files so some can be left out.
- **OctoPrint addon:** state, temperatures (set the targets), the job with time left, webcam,
  files (print, load, delete, upload G-code), pause, resume, cancel, preheat, cool, home, move.
  In a window over the page that pops out. Rules can notify when a print ends or fails.
- **Remote Storage** (was Cloud): *Cloud* and *Remote storage* (SMB, FTP, FTPS, SFTP, WebDAV,
  mounted paths). FTPS and WebDAV accept self-signed and expired certificates, each on its own.
  After the first good **Test**, tick the folders the site may use; only those are listed.
  **rclone runs on the relay holder only**: every other device reaches cloud storage through it.
- **Backups**, a section of its own: back up Windows PCs to a device, a cloud account or remote
  storage, on a schedule.
- **Files:** devices as icons above each side, the list below holds only that device's folders;
  icons by file type; a selected folder shows a small pie of its disk with **View**; photos and
  videos open in a viewer (Left/Right for the next one); drag files between the sides: over a
  folder they go into it, elsewhere into the folder shown, "Place in …" follows the pointer, and
  on release choose Move or Copy. Files dragged in from the computer are uploaded. Phones are a
  destination (the **To phone** button is gone).
- **DSM window:** per device, *accept its certificate when self-signed or expired* (lock icon).
- **Deployment:** boxes of one size; the Windows installer downloads as is (no zip); download
  **from GitHub** instead of through the site.
- **VPN:** *Check UDP 47112* on the relay holder: listening, router forwarding, internet name,
  and proof from devices that connected from outside.
- **Sites** in the menu: **Add site** saves another site's address; one press opens it. The
  signed-in user box is smaller, with Account and Sign out.
- Tools › Diagnostics boxes are one size. The busy ring that could stay spinning in the corner
  after one dialog replaced another is gone.

## New in 0.6.8

**Remote screen over WebRTC**
- **Remote connections › Screen** (or Remote desktop › *Screen in this window*) shows a Windows PC's
  screen inside Action Tunnel, with mouse and keyboard, in the Windows app or any modern browser.
  Nothing to install: no VNC or RDP server, no viewer.
- The PC's service holds the WebRTC connection (encrypted, DTLS); its tray app captures the screen and
  sends only frames that changed. Choose the screen (or all screens), Low / Medium / High quality, full
  screen, and send keys such as Windows key, Alt+Tab or Ctrl+Shift+Esc.
- At home and over the Action Tunnel VPN the connection is direct. Elsewhere STUN finds a path, and the
  relay holder relays it when nothing else works (TURN on UDP port + 4, 47114 by default, opened by
  UPnP). The window's title shows *direct* or *through the relay holder*.
- The person at the PC gets a notice, and the tray menu shows **Stop screen sharing** while anyone
  watches. The secure desktop (UAC prompts, the sign-in screen) cannot be shown.

**Windows app**
- **Resizing works again** from every edge and corner, at any display scaling.
- **Moving the window by its title bar works again.** The title bar is now a real Windows caption
  (WebView2 drag regions): drag, snap, and double-click to maximise.
- The window remembers its size and place. The **(a)** next to the site name is now an ⓘ icon.
- Tray menu: **Restart Action Tunnel** (Windows asks for administrator rights; the window reconnects).

**Pop-out windows**
- Monitor › pop-out button (also in a device's ⓘ dialog and in the Home tile dialogs) opens that device's
  Monitor in a window of its own. Move it, resize it, edit its tiles.
- The gear in its title bar sets **that window's own theme** and, in the Windows app, its
  **transparency** and **keep on top**. Pop-outs reopen where they were when the app starts.

**DSM window**
- A Synology's DSM opens **in an Action Tunnel window** instead of a browser tab (window icon on its
  Home card, the DSM tile, its ⓘ dialog). DSM 7.2 refuses to be shown inside another page by default
  (*Control Panel › Security › Do not allow DSM to be embedded with iFrame*). So the Windows app gives
  DSM a window of its own, which is not a frame. A browser shows DSM in a frame through the device's
  web-interface relay, which drops DSM's frame headers for that one signed-in browser. If DSM stays
  blank in a browser, accept the device's certificate once or turn that DSM option off.
- Inside DSM, Action Tunnel's window has **Full web interface**, which opens Action Tunnel in its own tab.
- In the Windows app, a DSM certificate that Windows does not trust is shown with its fingerprint:
  accept it once, or always for that address.

**Certificates**
- **Accept an invalid certificate** (self-signed or expired) can now also be chosen for the ntfy server,
  the webhook and the SMTP server (Settings › Notifications). Addons and FTPS/WebDAV storage already
  had it.

**Home and pages**
- **Each device has its own pencil** to choose its tiles; there is no page-wide layout dialog any more.
  The same goes for *Other devices*.
- Home tiles are all the same height.
- **Only the page scrolls**, not the whole window: the title bar, menu and shortcut bar stay put.
- **Busy feedback**: while an action runs, its button turns into a spinner in the theme's colour (also
  the OK button of dialogs).
- **Event log**: each event has a **Copy** button (web and Android), which copies the whole message.

**qBittorrent**
- The free-space circle shows the **disk's size** even when qBittorrent runs in Docker or on another
  device: the disk is found by its free space among the disks the site's devices report.
- qBittorrent's **blue "qb" icon** on its shortcut, its addon page, its window and its dock (web and
  Android).

**Phones**
- **Storage in use (%)** on each phone's Home tile (web and Android), in the device list and in the
  phone's details.

**Updates**
- **"Last update failed" no longer stays** once a later update, or a package installed by hand, brought
  the version in. Its critical event is removed too. Automatic updates that fail are now listed there.

## New in 0.6.3

**VPN: "no handshake"**
- **Diagnostics now show whether anything reaches the relay holder.** They include WireGuard's own log
  from the holder: handshakes received, answered or refused, with counts. *Nothing received* means the
  router or a firewall stops the packets. *Received but not answered* means a key problem. *Answered but
  nothing on the phone* means the answers are lost on the way back. Plain advice comes with it.
- **Double NAT is detected.** When the router the holder maps its ports on has a private address on its
  internet side, there is a second router in front of it. UPnP then opens UDP 47112 (and TCP 47110) only
  on the inner router, and nothing arrives from the internet. Diagnostics, Reachability, Check connection
  and the network map all say so, and name the address to forward to on the outer router.
- Adapters of containers and virtual machines (Docker's `172.17.0.1` on a Synology, Hyper-V,
  VirtualBox and others) are no longer published as home addresses. The phone used to try them.
- The app says "Trying…" until there is a handshake, not "Connected". When no address answers, it goes
  back to the internet name and tries again every minute.

**Network map** (new button in the title bar, on every device and the web)
- Devices **at home** behind the **home router**, devices **away** (laptops elsewhere, phones), and the
  internet. Lines show how traffic goes, including the router's port forwarding to each device.
- A line or device with a problem is coloured with a **!**. Tap it to see what is wrong and how to fix
  it. Every problem is also listed below the map.
- Choose **Request from** and **To** to see the route a request takes, step by step: on the home
  network, through the router's port, through the relay holder, or waking a sleeping device first.
  Each step comes with fixes where needed. **Clear** returns to the plain map.

**One internet name for the site**
- Settings › Connection › **The site's internet address** holds one name for the home (for example your
  `asuscomm.com` name). Whichever device holds the relay keeps it up to date when Action Tunnel does
  that (Duck DNS or an update address). Each device's own name is now an advanced option, for a
  device that lives elsewhere.
- **Laptops:** mark a device as a laptop. A laptop is "at home" when it reaches the internet through
  the same address as the relay holder, or shares its network; otherwise apps reach it at its own
  address, not on the home network. Phones are always treated as away unless seen on the home network.
- **Fallback relay holder:** next to the preferred one, choose which device takes over when it is off.

**A device's own web interface (DSM)**
- Choose whether DSM opens with **HTTP or HTTPS** (Settings › Connection on the Synology).
- At home the apps open its home address. Away, they open the site's internet name on the same port.
  If that does not answer (the router does not forward the DSM port), the device the app talks to
  relays it on its own port + 3 (47113, opened by UPnP) and says so. A one-time link logs that browser
  in for 8 hours, for that device only. The browser warns once about the certificate, because it is
  the Action Tunnel device's own.

**Sleeping devices**
- **Connectors:** when the device running a connector (qBittorrent) is asleep, the connector says so
  and offers **Wake**.
- **Updates:** a sleeping device offers **Wake › Install**; a Windows PC also offers **Wake › Install ›
  Sleep**. The app waits for the new version, then puts the PC back to sleep.
- **Transfers:** with a sleeping device involved, **Wake › Transfer** and **Wake › Transfer › Sleep**
  (Android: **Wake › Copy** and **Wake › Copy › Sleep**).
- **Folder index:**
  - Rebuilt when the processor is more or less idle (it waits up to two hours for a quiet moment).
  - **Update index** in Files rebuilds it now. For a sleeping device: **Wake › Index › Stay on** or
    **Wake › Index › Sleep**.
  - Every device keeps a copy of every other device's index. A device that missed one gets it from
    another device's copy, so whichever device holds the relay next, the fallback included, can show
    the folders of sleeping devices.

**Power actions on Windows**
- Every power action (sleep, hibernate, sign out, restart, shut down) shows the countdown window,
  30 seconds by default. It has **Cancel** and **Cancel with message**. Typing pauses the countdown, for
  up to 5 minutes. The person who asked gets a notification that it was cancelled, with the message.

**Apps**
- **Updates in the title bar:** an Update button appears only while this app or a device is behind the
  newest release. It lists what to update.
- **Phones on Home:** each paired phone, when it was last active, its owner and its app version.
- **App updates (Android):** **Check for updates** sits opposite the title, compact. A second check waits
  10 seconds. **Download and install** is the full width of the box.
- The device dialog updates while it is open (for example the new version after an update).
- Drop-down menus have a border.

## New in 0.6.2

**VPN: connected but nothing worked**
- The cause: the tunnel gave the phone no DNS server. With **Internet through the holder** on, the phone kept
  its mobile network's DNS server. That server is often IPv6, which the tunnel does not carry, or a
  carrier-only address that cannot be reached from home. So every name failed. Now the holder answers
  lookups itself at `100.88.0.1`, through its own resolver, so names on the home network work too. AAAA
  questions get an empty answer, so apps use IPv4 at once.
- The app keeps itself out of its own tunnel, so it can always reach the site to reconnect or switch off.
  A failed reconnect no longer leaves Android's VPN up, which used to capture all traffic while the screen
  said "Not connected" with the switch off. The switch is on whenever Android's VPN is up, and switching
  it off always takes the VPN down, at once.
- **Diagnostics** (VPN screen): one button collects the phone's side and the relay holder's side, then
  **Copy** or **Share** it. The phone's side: networks and their DNS servers, Private DNS, the tunnel
  config, handshake and traffic. The holder's side: whether it listens, the UPnP mapping, its DNS servers,
  its own internet test, and per-device counters with the last flows (DNS, TCP, UDP; failures with the
  reason).

**Devices that don't show up, or "Cannot reach the device"**
- **Several PCs behind one router:** each asked the router for the same outside port, 47110. Once one
  device held that mapping, the next device's UPnP mapping failed, and its dynamic DNS name led to the
  first device. Now a device takes the next free outside port (47110 to 47120) and publishes it, and
  every app and device uses that port.
- **Check connection** (Admin › Devices on the web; device settings › Reachability in the app): the relay
  holder tries every address of the device and says what happened at each one: no answer, refused,
  *a different device answered*, or a certificate mismatch. It adds what the device reported (connection
  mode, router mapping and the router's error) and turns it into advice. **Copy details** for support.
- Away from home, devices are reached by their **dynamic DNS name**, never their raw public IP (that is used
  only for a device with no name). A PC with no name of its own, behind the same router as one that has
  a name, uses that name with its own port.

**Android app**
- **Notifications:** swipe one away, tap ✕, or **Clear all**. Dismissals are saved with your account, so
  they also go from the web and other phones (web: ✕ per notification and **Clear all**).
- Returning to the app no longer reports failures that happened while it was away. Time in the background
  doesn't count, and the app checks for 5 seconds before showing an error. This covers "didn't wake up
  after 90 seconds", cloud sign-in and VPN address switching.
- **Home:** the ⓘ is gone. Tap the device's icon and name instead.
- **qBittorrent:** the torrent dialog's actions are a compact grid of icons with small labels, with no
  sideways scrolling. Remove is in the grid.
- **Connectors:** a connector that cannot connect (wrong address or password) can be removed from the
  phone.
- **Files:** a filter per pane (`.mkv`, `*2024*.jpg`). It filters files only; folders always stay, so you
  can still go into them. On the web too.
- **Transfers:** devices are asked at the same time. Before, one slow device made the list miss the
  phone's timeout and come back empty while the activity indicator showed a transfer. A copy that
  finished in the last five minutes also stays under **Active**.
- **Shared folders:** sharing a drive root (`C:\`) works and is named "C drive". Before, the name "C:"
  was refused.
- **Device settings:** the master (or anyone with Configure devices) gets **every** setting the device's
  own web interface has. That covers port, outside port, home network, public IP lookup, metrics,
  wake-on-LAN, transfer chunk size and speed limit, keep awake, firewall profile, update channel and
  logging. Plus its **Reachability**: router mapping, public address, dynamic DNS, **Check again**.
- **MEGA** can be added from the phone (Cloud › Add): email and password. Files are encrypted on the
  device before upload, the way MEGA's own apps do it.

**All devices**
- **Wake tracking:** whoever sends a wake-up (an app, a schedule, a transfer that needs a sleeping
  destination), the relay holder follows it for two minutes. Then everyone who may wake that device gets
  a notification: *"is awake"* or *"did not wake up"*. Apps show **Waking…** or **Didn't wake** next to
  it.
- **Updates in progress:** while a device installs an update, its dialog says so and offers no
  **Update now**; a second request is refused. The phone closes the dialog once the device is back on
  the new version.
- **PawnIO:** installing it is noticed within 10 seconds. The sensor helper restarts to load the driver
  and the status updates everywhere. Before, it stayed "missing" until the service restarted. The web
  dialog stays open and confirms the install.
- **Windows app sign-in:** the boxes were cleared every few seconds after a sign-out. The background
  polls kept running and each 401 answer redrew the sign-in screen. They stop now.
- **Clearer errors:** a request that an older device doesn't know (the "405" when editing a folder on a
  device still on 0.6.0) now says which device needs an update. A folder that DSM doesn't let Action
  Tunnel into now gives the exact steps: Control Panel › Shared Folder › Edit › Permissions › System
  internal user › ActionTunnel.

**Can the Synology package update itself?** Yes. **Update now** and automatic updates work on DSM:
the package's program folder belongs to the package's own user, so the agent swaps its binary after
checking it against the signed manifest, and restarts in place. Package Center keeps showing the version
of the last `.spk` installed by hand, because DSM's package record can only be changed by Package Center.

## New in 0.6.1

**Shared folders**
- Every published folder has an **Edit** button (Settings › Shared folders on the web; Admin ›
  Devices › device › Shared folders in the app). Change the folder's path, turn subfolders on or
  off, and choose which subfolders **inherit** the share: browse the folder and untick a subfolder
  to leave it, and everything inside it, out. Excluded subfolders are refused by the device itself
  (listings, search, reading, writing and moving), whatever their capitals. The name stays, since
  access in Admin › Users refers to it.

**Fixes**
- Android: the app no longer closes with `NetworkOnMainThreadException` when you return to it.

## New in 0.6.0

**Staying signed in**
- Updating a device no longer signs anyone out. Before the service restarts (an update, a settings
  restart, the Windows installer or a Linux/Synology package upgrade stopping it), it seals the open
  sessions with its vault key; the new version loads them once and deletes the file. The web page,
  the Windows app and the phones carry on.

**Windows installer and remote updates**
- `ActionTunnel-0.6.0-Setup.exe` replaces `Install.cmd`: a normal setup wizard, an entry in Settings ›
  Apps with an uninstaller, and the Start menu shortcut. The tray app is started as the signed-in user,
  not as the administrator.
- **Update now** (phone, web or Windows app) and automatic updates run the installer silently on the PC:
  the service downloads it, checks it against the signed manifest, starts it and is stopped by it; the
  new service starts and brings the tray app back on the desktop of whoever is signed in.

**VPN**
- Switching the VPN off in the app now always disconnects (a reconnect still running could switch it
  back on, and Android's VPN service is now stopped as well).
- **No handshake:** the Synology package did not open UDP 47112 in DSM's firewall. It does now (as a
  port rule, also offered to the router). The app tries the holder's other addresses when one doesn't
  answer within 15 seconds, and then says exactly what to check (port forwarding, UPnP, DSM firewall).
- **Internet through the relay holder** (was "Send all traffic through home") and **TCP / UDP**: choose
  which kinds of traffic may pass. The holder enforces it for that device; name lookups (DNS) always pass.

**Android app**
- **Crash reports:** a force close is recorded with what happened; on the next start the app shows it
  and offers **Send to site** (saved in `crash-reports.log` in the device's data folder and its log),
  **Share** or **Not now**. Settings › Crash reports keeps the last 20.
- Fixed the crash in Files with cloud storage: Google Drive allows two files of the same name in one
  folder, which the list could not show. The Task Manager list had the same weakness.
- **This phone in Files:** **Allow access to all files** browses the whole phone storage. Picked folders
  are now writable, so a phone folder can be a copy destination too (not only Downloads › Action Tunnel).
- **Address choice:** on Wi-Fi the app goes to the devices' home addresses first; on mobile data it skips
  them (unless the VPN is on) and uses the dynamic DNS name. Changing network finds the best address again.
- **Cloud sign-in:** "The sign-in ended. Try again." appeared while the browser was in front (Android
  pauses the app's network), even though the account was then added. The app now waits, asks the
  device that runs the sign-in, and reports the real result. The page shown after signing in says
  Action Tunnel. The provider's own consent page names rclone (the open-source tool Action Tunnel uses
  for cloud storage) unless you register your own app with the provider: **Sign-in page says "rclone"?**
  in the Add dialog takes its ID and secret.
- **Open on the PC:** select a file in a Windows PC's folder and open it there, as a double-click would:
  documents open in their app, programs (.exe, .msi, .bat…) start. The app shows which program opened
  (name, window, process ID) and offers **Close it**. Needs "Control processes" on that PC. Also in the
  web interface.
- **Power commands:** every power button acts only after being held for 3 seconds (a ring fills); shutting
  down also asks once more and says whether the PC can be woken again. Buttons can be hidden per device
  (Settings › Power buttons in the app, Home layout in the web interface; saved with your account).
- **Devices** (More): an administrator changes any device's settings from the phone: name, description,
  connection and dynamic DNS, automatic updates, and its **shared folders** (browse the device's drives,
  add, stop sharing). **Relay holder** jumps straight to the holder's settings; the relay holder's Home
  header and every device's ⓘ have a settings button. The web interface (and so the Windows app) has a
  **Relay holder** button in Settings.
- **qBittorrent** gets a screen like its own Web UI: speeds, limits and free space, filters (downloading,
  seeding, completed, paused, active, errored) and categories, search, sorting, add a magnet link or a
  .torrent file from the phone, details per torrent (seeds, peers, ratio, paths), pause/resume, force
  start, recheck, reannounce, category, speed limits, move to top, remove (with or without the files),
  and long-press to select several.
- Layout: dialogs have a frame in the theme colour; label/value rows keep a gap and scroll long values
  instead of overlapping (the device ⓘ dialog); the update dialog lines up both versions and colours the
  state; ⓘ sits right after the device name; text fields and their buttons share a line (Tools, pairing,
  device settings); clearer wording throughout.

**Is Gradle a better fit for the Android app?** It already is a Gradle project (Kotlin DSL, Android Gradle
Plugin 8.10, Gradle 8.14, Jetpack Compose), the standard setup Android Studio opens directly. Nothing to change.

## New in 0.5.0

**VPN (WireGuard)**
- The relay holder runs a WireGuard VPN on UDP 47112. It needs no driver or administrator rights:
  it is wireguard-go with a user-space network stack, and every connection a phone or PC opens is
  made again from the holder, so nothing changes on the router or the LAN.
- **Android:** More › VPN, one switch. The app registers its own key with your account, takes the
  current holder's settings and connects: at home to the holder's LAN address, away to its internet
  name. *Send all traffic through home* is optional. When the relay moves to another device, the
  app reconnects to it by itself.
- **PCs and other devices:** VPN › Add a device gives a configuration file and QR code for the free
  WireGuard app.
- Every account may use the VPN; a user manager can turn it off per account (Admin › Users) or for
  the whole site (Settings › Connection). The router port is opened by UPnP, or forward UDP 47112
  to the relay holder by hand.

**Cloud**
- **Cloud** is next to Files (web, Windows app and Android). Add an account and **sign in** with
  Google Drive, OneDrive, Dropbox, Box, pCloud or Yandex: no token to copy any more. In the Windows
  app the sign-in completes by itself; the Android app catches the answer; another browser pastes
  the address it ends on.
- rclone (MIT licence) installs itself from rclone.org when it is missing.
- Each cloud account shows its free and total space, and is a source and destination in Files.

**Transfers**
- **Transfers button:** shown only while a device copies, or a transfer is scheduled in the next seven
  days. In the Windows app it sits above your name in the side bar; on a narrow screen and on
  Android, in the title bar. It opens the running and scheduled jobs.
- **Phones in Files.** Android: *This phone* is a device in both boxes. As a source, choose a folder
  on the phone (Android asks once) and copy its files to any PC, NAS or cloud. As a destination,
  files go to Downloads › Action Tunnel. Your other phones are destinations too: the files are
  delivered when the app is open on them. Web and Windows: **To phone** in Files.
- **PC backups:** Transfers › PC backups › *Back up a PC*. Choose the PC, the target (a NAS or PC
  folder, or a cloud account), the folders (Documents, Desktop, Pictures… are suggested), how often.
  It wakes the PC, copies new and changed files and can put it back to sleep.

**Deployment**
- **Deployment** in the header (web and Windows app) and in More (Android) lists the packages in
  this repository. A package of one file downloads as is; a folder of several files downloads as a zip.
- **Deploy On…** gives a link and QR code for the new device. It downloads without signing in, for
  24 hours, through your own device (the GitHub token stays there).
- **ⓐ** next to the site name shows About: versions of every device, the latest release, licences.

**Remote connections**
- **Remote connections** (web, Windows app; Android: More › Remote): a tile per PC for Remote
  Desktop or VNC, waking it first when asleep, and tiles for devices' own web pages (DSM).
- **Get VNC:** TightVNC for Windows downloads at once; commands for Linux and the Pi; a free viewer
  (AVNC) for Android.

**Devices**
- **Home shows each device's Action Tunnel version.** Its ⓘ has **Update…**: the latest release,
  *Update now*, and the command to update by hand on that device.
- **Wake-on-LAN can be turned off per device** (Settings › Power and wake). On by default for PCs
  and Linux devices.
- **Android devices have their own icon** in Files and Admin › Devices.
- **Old entries of a device that was set up again** are marked *old entry* on Home, with a remove
  button in ⓘ. Adding the same PC again removes its old entry by itself. "Last seen" is kept across
  restarts, so a device no longer shows "never" after the NAS restarts.
- **Relay handback:** when the first device in the relay order comes back, it takes the relay back
  after it has been online for a minute (so its network and port mapping are ready), and every
  signed-in user is told why.
- **Speed test with live progress:** latency, then download and upload with a progress bar and the
  rate so far, and the reason when it stops.

**Fixes**
- **Devices did not come back properly after a wake from sleep (wake-on-LAN).** Go's monotonic
  clock stops while a PC sleeps, so the service never noticed the sleep: other devices still looked
  online from before, and nothing was refreshed. The service now uses the wall clock and Windows'
  own resume notification, refreshes addresses, presence and port mapping at once, and reopens
  network discovery. Discovery used to stop for good after one network error (common on Windows
  after a wake); it now reopens itself.
- **PCs showed as asleep or "not answering" while running.** Windows' firewall rule allowed Private
  networks only, so a PC whose network Windows calls *Public* refused every connection. Every
  connection is encrypted and pinned, so the rule now covers Public networks too, and is renewed
  each time the service starts. Settings › Connection can limit it to Private networks again.
- **Power countdown on Windows froze ("Not Responding")** and stayed on screen after the PC woke.
  The tray app created its window helper on a background thread without a message loop. Fixed;
  the countdown also closes itself after a wake.
- **Android: the bottom bar was squeezed** under the system navigation buttons and hard to press.
  It now sits above them at its full height.
- **Android: "Cannot reach" after switching apps.** Android closes an app's connections in the
  background. The app now drops them on return and retries quietly for up to ten seconds before
  reporting a problem.
- **Update token:** see *Updates* above.

## New in 0.4.0

**Joining a site**
- **Handshake before sign-in.** Join first checks the address step by step (*Name found*,
  *Port open*, *Action Tunnel answers*, *Site found*) and shows the device, version and response
  time. Only then does it ask for the user name and password. A failure names the step and what to
  check, with **Try again** and **Change the address**.
- The sign-in goes only to the device that answered the check: its certificate is pinned.
- **QR code join on Windows, Linux and NAS.** Admin › Devices › **Add a PC or agent** shows a join
  QR code. On the new device's setup screen, choose **QR code**, then use the camera, open a photo or
  screenshot, or paste one with Ctrl+V. The code holds the site's addresses and certificate, no
  password.
- **Restore from a backup** on the setup screen, for a site whose devices are all gone.

**Relay holder**
- Removing a device that holds the relay hands it to the next device in the relay order (an
  always-on agent first). It always did; now the confirmation says so, and a removed device is also
  taken out of the relay order.
- **Warning when the relay holder changes**, for any reason (removed, left, offline, not answering,
  relay order changed): a banner in the web and Android app and an alert to every signed-in user.
  If the router forwards the port by hand, the warning names the new device and its address.
- The new holder maps the router port at once, not up to ten minutes later. A device that leaves
  removes its own port mapping.
- A brief network hiccup no longer moves the relay back and forth: a new holder must hold for
  20 seconds first.

**Devices that are seen but not answering**
- A device that sends signs of life but does not accept connections now shows as **Seen, but not
  answering** (amber), with **ⓘ** listing the usual causes, instead of flickering online and offline.
  Requests to it fail at once with the reason instead of hanging.
- On Windows the service checks whether Windows treats the network as **Public**, where its firewall
  rule does not allow connections, and says so in Settings › Connection and in the device's ⓘ.
- After sleep or hibernation a device refreshes its addresses, connections and port mapping at once.
- **Android:** Sign out works at once even when no device answers. When the chosen device stops
  answering, the app switches to one that answers, and a stuck address is tried last for two
  minutes.

**Settings**
- **Updates from GitHub** (see above).
- **Automatic backups:** Settings › Backup and reset. Choose a folder on the device, how often and how
  many copies to keep, and a passphrase. **Back up now**, and download any stored backup.
- **Profile import and export:** theme, units, Home and Monitor layout, folded sections and fan names,
  as a JSON file. Works in the web, Windows and Android app.
- **Device settings import and export:** connection, internet name, power, transfer and update settings,
  to copy to another device. No keys, tokens or folders.
- **Units**, saved on your profile and shared by all apps: °C or °F, Mb/s or MB/s, sizes in 1024 or 1000
  steps, 12- or 24-hour clock. Settings › Theme and units.
- **Reachability: Check again with these settings.** It removes the old router mapping, forgets earlier
  errors and the cached public address, and runs port mapping, public address and dynamic DNS again from
  the saved settings, instead of repeating the last attempt.

**PawnIO (temperatures and fans on Windows)**
- Monitor shows a warning naming each Windows device without PawnIO, with **ⓘ** for details. Home
  shows an ⓘ on those devices.
- **Install PawnIO**: the official installer downloads on that PC and Windows asks the person there to
  confirm. Or open pawnio.eu. Settings › Power and wake shows whether it is installed.

**Fixes**
- **Unreadable text in input boxes.** Boxes without an explicit type (the join address, folder names,
  tools) showed light text on a white box. Every input now uses the theme's colours. All 25 palettes,
  light and dark, were checked for at least 4.5:1 contrast.
- **Black window on Windows.** The app window shows *Starting…*, then *Looking for the Action Tunnel
  service…* with a spinner, until the page or the **Install now** prompt appears. When the service is
  not installed, the prompt appears at once instead of after five seconds.

## New in 0.3.2

**Fixes**
- **qBittorrent "unsupported protocol scheme".** An address typed without `http://` (for example
  `192.168.24.170:8080`) now works. `http://` is added and saved, or `https://` for port 443 or 5001.
  The same applies to the Synology connector.
- **"Failed to fetch" on a connector.** The connector page answers within six seconds even when the
  service is slow or unreachable. It shows the last good view or *Connecting*, so the browser, DSM
  window or proxy no longer gives up.
- **Join button next to a discovered site did nothing.** It now opens the sign-in for that site.
  The list no longer redraws under the pointer every three seconds.
- **Joining a device that is not set up.** The message says so and offers **Create the site here**.
- **Subfolders of published folders.**
  - On a NAS, a folder the package's own account may not read now says which DSM permission to
    change, instead of "cannot open that folder".
  - Synology's `@eaDir`, `#recycle` and `#snapshot` folders are hidden.
- **NAS Monitor** no longer says it needs the Windows sensor driver.
- **Wake tile in Android Settings** shows the chosen device straight away.

**Files and folders**
- Publishing a folder has an **Include subfolders** checkbox, on by default.
- Copying a folder can leave out its subfolders (Android: the branch icon in the destination bar).
- **Android Files** is two boxes, **Source** and **Destination**.
  - Tap a box's title to choose a device. Each device shows an icon for PC, Pi, NAS, phone or cloud.
  - Choose a device, then a published folder, then its files.
  - Tap a file, or a folder's icon, to select it. Long file names scroll.
  - **OK** moves the split towards Destination. Drag the handle between the boxes at any time.
  - **Copy here** starts the transfer. There is no selection dialog any more.
  - Back steps out of folders, then returns to the previous tab.
- **More cloud services:**
  - Azure Blob
  - Google Cloud Storage
  - Nextcloud or ownCloud
  - Seafile
  - Yandex Disk
  - Jottacloud
  - OpenDrive

  They appear in Files as sources and destinations.

**Home and Monitor**
- **Home is tiles.** Each device has a header line with:
  - a device icon and the name
  - the relay-holder mark, inline
  - online status
  - a web-interface button
  - **ⓘ**, which shows the device's description

  Tiles:
  - CPU, CPU temp, memory, fan, fullest disk and network
  - live CPU, memory, network and temperature graphs
  - power buttons: sleep, hibernate, restart, shut down, lock and display off, as the device and
    your permissions allow
  - wake
  - remote desktop
  - web interface

  Clicking a tile opens its details.
- **Edit layout** (pencil icon) lists every tile or section with a checkbox.
  - The choice is saved with your account, so the Android app, web and Windows app show the same.
  - So are folded sections and fan names.
- **Monitor:**
  - Temperatures are grouped into CPU, GPU, Disks, Motherboard and Other. Each group folds away.
  - Fans can be renamed in the layout editor (Android) or the Fans tile menu (web).
  - SMART status sits beside each drive's name.
- **Synology and other NAS:**
  - No Remote Desktop or VNC.
  - A button opens DSM instead. The address is read from DSM's settings.
  - Any device can have its own web address and description: Settings › General.
- Functions a device does not have are hidden: Task Manager tabs, event log, updates and power
  actions.

**Android**
- Less height everywhere:
  - The top bar shows the site and *x of y online*, with a small icon for LAN, relay or internet.
  - The More page is a grid of icons.
  - Shorter texts and smaller labels.
- Settings › Theme is folded when you open Settings: the chosen theme and an arrow.
- The phone is paired under the name you gave it in Android's settings (About phone), with the
  model in brackets. It no longer uses only the model.

**Web and Windows app**
- On a wide or full-screen window the content is centred and kept to a readable width.
- Home tiles no longer pick up the Monitor grid's positioning.
- Icon buttons replace text buttons in page headers and connector cards.
- Fixed white text on a light accent colour in the setup steps.

## Fixed in 0.3.1

- **Synology DSM window asked for a setup code.** On DSM 7, DSM confirms who is signed in only
  when it is also given its session token (SynoToken), and 0.3.0 never sent it. The DSM window now
  sends the token, and the agent checks with DSM itself. A DSM administrator sets up Action Tunnel
  in the DSM window without any code.
- **When a code is still needed** (for example, when you opened the NAS's own address in a
  browser), it appears in a DSM notification and in Package Center › Action Tunnel › View log.
  The setup screen says where to look.

## New in 0.3.0

- **First run**
  - Joining an existing site comes first, with automatic discovery or a typed address.
  - Welcome steps follow setup.
  - No setup code on the same machine.
  - Synology install wizard and a built-in DSM window.
- **Internet access**
  - Dynamic DNS name and outside port are in the main Connection settings.
  - Pairing codes include the internet name.
  - You can stage your own certificate. Phones learn its fingerprint before the switch.
- **Windows app**
  - No Windows title bar. Moving, snapping, minimising, maximising and closing are part of the app.
  - The service runs headless.
- **Monitor**
  - A grid of 100 px squares. Pick a tile up by its title and drop it; the other tiles move out of the way.
  - Each tile has fixed sizes and its own list of line items to show or hide.
  - New widgets: gauges, hottest sensor, single sensor, network speed, clock, uptime, top
    processes, history chart, quick actions and notes.
  - The layout is saved per device.
- **Temperatures.** NVMe warning and critical limits are no longer shown as live values.
- **Remote desktop**
  - PC → PC and Android → PC, for Windows Remote Desktop or VNC, inside Action Tunnel's encrypted
    connection. Nothing is opened on the router.
  - On Windows the app opens Remote Desktop Connection directly.
  - On Android it opens the Microsoft Remote Desktop app, or a VNC viewer.
  - Settings › General › Remote desktop turns it on for a PC.
  - New permission: *Remote desktop*.
- **Connectors**
  - **Synology NAS (DSM)** connector: CPU, memory, temperature, volumes, drives and packages. It
    can start and stop packages and restart or shut down the NAS. DSM 2-step sign-in is supported.
  - qBittorrent sign-in handles real-world setups.
  - Connectors can accept an expired or self-signed certificate, with a warning.
- **Layout and setup screens**
  - Tighter spacing.
  - Copy buttons for codes and addresses.
  - The Wake-on-LAN readiness no longer flickers.
- **Security.** See REVIEW.md: device-signed node calls, site key rotation on removal, phone
  sign-in on any device, and push tied to device removal.

Default ports: TCP 47110 (app and web), UDP 47111 (discovery on the local network), UDP 47112 (VPN, on the relay holder).

## Tested here vs. not

**Tested in this Linux build environment (0.6.0):**
- The Linux build: a site set up, signed in, the service stopped with SIGTERM (as systemd and DSM do)
  and started again: the same session still works afterwards, and the saved file is gone.
- Unit tests: sessions saved and restored (expired ones dropped), the VPN's TCP/UDP choice (DNS always
  passes), and this release's manifest verifies with the release key and lists the Windows installer.
- In a browser: Home, Settings, Files and More without script errors; a power button needs the 3-second
  hold (a click only says "Keep holding").
- The APK is signed with the same certificate as 0.5.0, so it installs over it (version code 60).
- The installer builds with NSIS 3.09; the Windows service, tray app and sensor helper compile.

**Compiled but not run here (0.6.0):** the Android app on a phone (VPN switch and options, crash
reports, phone storage, qBittorrent screen, Devices, power hold), the Windows installer and silent
remote update (stopping and restarting the service, the tray coming back), opening files on a PC, and
the Synology firewall rule for UDP 47112. Test those on your hardware.

**Tested in this Linux build environment (0.5.0):**
- 35 end-to-end checks with two real nodes: site, adoption, live speed test (latency, download,
  upload), the VPN running on the relay holder, a WireGuard client using the configuration the API
  hands out and reaching the holder's web API through the tunnel (handshake shown), refused bad keys,
  update-token cleaning and the "not a token" message, wake-on-LAN off, a PC backup (published
  folders, saved job, schedule, the Transfers activity list, the copy itself), phone delivery notes,
  signed deployment links (a tampered or unsigned one is refused), and the VPN private key never
  leaving the device.
- 7 relay checks with two nodes: the preferred holder stops, the other takes over, the preferred one
  comes back and gets the relay back after a minute, with the reason announced.
- Unit test: TCP and UDP through the user-space VPN forwarder.
- In a browser: every page of the web interface (Home, Monitor, Files, Cloud, Remote connections, VPN,
  Transfers and PC backups, Tools, Deployment, Admin, Settings, More) without script errors, at
  desktop and phone width.
- The 0.4.0 Linux binary accepts this release's signed manifest and offers 0.5.0. The 0.5.0 APK is
  signed with the same certificate as 0.4.0, so it installs over it.

**Compiled but not run here (0.5.0):** the Android app (VPN switch, cloud sign-in, This phone in
Files, the bottom bar), the Windows service (power events, firewall rule) and tray app (power
countdown), Synology. Test those on your hardware.

**Tested in this Linux build environment (0.4.0), race detector on:**
- 37 end-to-end checks with four nodes:
  - the handshake: site found, not set up, refused port, not Action Tunnel, unknown name
  - join pinned to the checked certificate; a different certificate is refused
  - join QR code contents
  - relay holder change: one warning per change, shown to clients, back again when the holder goes away
  - reachability reset, update check and download against a signed manifest, tampered manifest refused
  - automatic backup, download, restore onto a fresh device and sign-in there
  - a stopped device goes offline and requests to it fail with a reason
- The 22 checks of 0.3.2 still pass.
- In a browser, no script errors: input contrast in all palettes, the handshake (failure and success),
  joining through a QR code image, Updates, Backup, units, reachability reset, join QR in Admin, phone width.
- The built Linux binary accepts this release's signed manifest.

**Compiled but not run here:** the Windows service and app (startup screen, PawnIO installer, Public
network check), the Android app on a phone (app update, profile files, sign-out, banners), the Synology
package on DSM. Test those on your hardware.

## Rebuilding

`source/build.sh` needs Go 1.24+, .NET SDK 8, NSIS 3 (`makensis`, for the Windows installer; `apt install nsis`
works on Linux), JDK 17+ with the Android SDK, python3 and dpkg-deb.
Signing keys are not in this repository. `build.sh` looks for them in `../ActionTunnel-keys/`, or where
`AT_KEYSTORE_PROPS` (Android) and `AT_RELEASE_KEY` (update manifest) point.

Third-party (`source/licenses/`): the web interface includes jsQR 1.4.0 (Apache License 2.0). The
service includes wireguard-go (MIT) and gVisor's netstack (Apache License 2.0). The Android app
includes the WireGuard tunnel library for Android (Apache License 2.0). Cloud storage uses rclone
(MIT), downloaded separately from rclone.org.
