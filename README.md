# Action Tunnel 0.4.0

One-stop-shop network controller, supporting 3rd party orchestration of device-device file
transfers, administrative controls and power commands housed within an encrypted tunnel.

Action Tunnel controls your PCs, NAS and transfers from one place. It has a Windows node, an
Android app and a web interface. A Synology or Raspberry Pi can run the always-on agent, and you
can host your own push gateway.

## What is in this repository

| Folder | What | Install |
|---|---|---|
| `windows/` | Windows service, app and sensor helper | Right-click `windows\Install.cmd` › **Run as administrator**. Open Action Tunnel from the Start menu or the tray icon. `Uninstall.cmd` removes it. |
| `android/ActionTunnel-0.4.0.apk` | Android app (Android 10+) | Open the APK on the phone. It installs over earlier versions. |
| `synology/ActionTunnel-0.4.0-x86_64.spk` | DSM 7 package (x86-64, e.g. DS1019+) | Package Center › Manual Install. |
| `raspberry-pi-arm64/` | `.deb` for Raspberry Pi OS 64-bit, plus the bare binary | `sudo apt install ./actiontunnel_0.4.0_arm64.deb` |
| `linux-x64/` | `.deb` for Debian/Ubuntu x64, plus the bare binary | `sudo apt install ./actiontunnel_0.4.0_amd64.deb` |
| `updates/stable/manifest.json` | Signed list of this release's files | Read by the **Check for updates** button on every device |
| `source/` | Everything needed to rebuild | `source/build.sh` |
| `mockups/` | Design screens | — |

## Updates

Settings › **Updates** › **Check for updates** looks for a newer release here and offers the
package for that device: the Windows service and app, the Linux or Pi binary, the Synology
package, or the Android app (in the app: Settings › App updates). Every file is listed with its
SHA-256 in `updates/stable/manifest.json`, which is signed with the Action Tunnel release key;
devices install nothing else, and refuse downgrades.

**This repository is private.** Devices cannot read a private repository on their own. Either
make the repository public, or create a fine-grained GitHub token with read-only access to this
repository's **Contents** and enter it once in Settings › Updates › *GitHub token* (master only).
The token is kept on your devices and never sent to phones or browsers: downloads pass through
the device.

To publish a release: run `source/build.sh` (it writes the packages and the signed manifest into
this folder), then commit and push. Devices see it within a day, or at once with the button.

## First run

1. **First device.** Open Action Tunnel and choose **Create a new site**. On the same PC, and in
   the Synology install wizard, no setup code is needed. A setup code is asked for only when you
   set up a headless Pi or Linux box from another computer. It has a copy button.
2. **Every other device.** Open Action Tunnel on it. Sites on your network are listed at the top;
   choose **Join**. For a device on another network, type the address (for example your
   dynamic DNS name) or choose **QR code** and scan the join code from Admin › Devices ›
   **Add a PC or agent** on a device of the site. Action Tunnel first checks that the site
   answers there, then asks you to sign in. In the Synology install wizard, choose
   **Join my existing site**.
3. **Welcome steps.** These follow automatically:
   1. Internet access, including your dynamic DNS name (an ASUS `asuscomm.com` name works as is).
   2. Wake-on-LAN.
   3. Shared folders.
   4. Your other devices.
   5. Pairing the phone.
4. **Pair the phone.** Go to Admin › Devices › **Pair a phone**. **Enlarge** fills the screen with
   the QR code. You can also type the code and address, or scan a photo or screenshot of the code.

Some settings need a restart: the connection mode, listening addresses, port and certificate.
Saving one of them asks **Restart now** or **Later**. The **Settings changed** banner lists every
waiting change as *before → now*, across all pages, until you restart or discard.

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

Default ports: TCP 47110 (app and web), UDP 47111 (discovery on the local network).

## Tested here vs. not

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

`source/build.sh` needs Go 1.24+, .NET SDK 8, JDK 17+ with the Android SDK, python3 and dpkg-deb.
Signing keys are not in this repository. `build.sh` looks for them in `../ActionTunnel-keys/`, or where
`AT_KEYSTORE_PROPS` (Android) and `AT_RELEASE_KEY` (update manifest) point.

Third-party: the web interface includes jsQR 1.4.0 (Apache License 2.0, `source/licenses/`).
