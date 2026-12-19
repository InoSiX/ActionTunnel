# Action Tunnel 1.0.0

## Settings › Cluster › Connection
- **Front door status updates by itself.** After turning the front door on, the card could stay on "Not listening (starting)" although it had already started: the Cluster Master only noticed the change on its 30-second round, and the page read the status once. The Cluster Master now acts on a front door change at once (also one saved on another device), the status says "Starting…" and refreshes every 3 seconds for up to a minute until the front door listens and the router port is open, without touching what is being typed below. Two starts at the same moment no longer report a false "address in use" error.
- **Front Door (Reverse Proxy).** The card is now called Front Door (Reverse Proxy).
- **Internet name (DDNS).** The card is now called Internet name (DDNS) and explains in plain words what it does (one name that always points to the home's changing internet address; Action Tunnel uses it in pairing codes, the VPN, voice and guest links, and checks it, but does not create it).
- **Outside ports explained.** The router does the forwarding; these boxes only tell Action Tunnel the number picked there when it differs, with an example. Leave them empty when the number is the same or Action Tunnel opened the port itself.
- **Master only and Keeps /name explained** under Web pages under a name, and as tooltips on the column headings.

## Dual NIC (Split Functions)
- "Split functions between them" and the "Adapters by function" card are now **Dual NIC (Split Functions)**.
- **Saving moves the router's mappings at once.** Changing an adapter's function now renews the UPnP mappings for the adapter picked (dropping the old adapter's) and makes the front door map its port again, which points Action Tunnel's ASUS Virtual Server rule at the new address. Before, this waited for the next round (up to 20 minutes). With a Secondary Cluster Master, the ASUS rule can now move between the device's own two adapters (it was refused as "leads to … whose front door still answers"). Forwards set by hand on the router are still left alone.

## Getting around
- **Back and forward buttons** next to the cluster name in the title bar (web, Windows, Linux and DSM apps). They follow the pages you opened, like a browser's, grey out when there is nowhere to go, and their tooltip names the page they lead to. Alt+Left/Right and a mouse's back button do the same.
- **Settings keeps its row of tabs on every page.** Notifications, My account, Theme and units and Backup and reset now sit under their own **You** tab, next to Cluster and the devices, so the top row no longer disappears when one of them is opened.

## Home
- **No more Programs pill** in each device's header. When programs Action Tunnel uses are missing, the device's (i) button turns into a warning sign with the number missing (a spinner while one installs), and the missing programs and the Install button are now at the top of its dialog.

## System information
- **Copy pastes as a table in Excel.** Copy now puts two versions on the clipboard: the same text as before for Notepad, and a table (section headings, then name and value in two columns) that Excel and Word paste into cells. Values are pasted as text, so sizes and dates are not changed by Excel.

## Tools › Local Network Discovery
- **Renamed.** Tools › Devices on the network is now **Local Network Discovery** (title bar search too).
- **Choose what is announced.** A new "Announced to the home network" card lists every device the Cluster Master can show in Windows' Network view, split into devices **with a web page** and **without one**, each list with Select all / Deselect all. Untick a device to keep it out of Windows' Network view. The on/off switch for announcing moved to this card.
- **Sensible defaults.** Devices without a web page whose name is only a UUID (cast targets, smart plugs and the like) start unticked; everything else starts ticked. Devices that already show in Windows by themselves are listed but can't be ticked.
- **Announced name column.** Type another name for any device; it starts as the Name found. Computers keep their network name so \\NAME still opens in Explorer, and the typed name becomes their description.
- **Less scanning.** The Cluster Master now asks every address for its name every 30 minutes instead of every 5. In between it asks only addresses that just joined the network (new in its ARP table) every 5 minutes, so a new device still appears quickly. Web pages are checked once every six hours per device.

## Voice
- **Screen share with sound.** Sharing a screen in voice now sends its sound too (Chrome/Edge, the Windows app, and the Android app). The voice chat itself is always left out, so nobody hears themselves again: the browser leaves the voice page's own sound out of a whole-screen share (restrictOwnAudio), a shared tab never has it, and Android captures other apps' sound only. If a browser cannot leave the voice out, the share goes on without sound and says why. Viewers get a 🔊 button on each shared screen (and a menu item on Android) to turn that screen's sound off or on; it follows the person's volume. "Send the sound of my shared screen" can be turned off in voice settings.
- **See what you share.** While sharing, a small preview of your shared screen floats in a corner of the app. Drag it by its title bar, make it small (–), double-click to make it larger, or close it (sharing goes on; right-click your own name › Show the preview of my screen brings it back). It shows whether sound is going out, and a click on 🔊 pauses the sound. It can be turned off in voice settings. On Android the bar above the channel shows the sound state with a Mute sound button.
- **Guest links by /voice.** With the front door on, guest links are `https://<internet name>/voice#…` (the router's HTTPS port and the trusted certificate) instead of the name with a port number; Watch Together guest links also drop the port. `/voice` still opens the Voice screen for anyone without a link. Voice through the front door has no extra hop: the front door serves the same voice connection itself, so there is no added latency.
- **Zero-account tunnel for guest links (off by default).** Settings › Cluster › Local Network › "Guest links for voice and chat": Cloudflare Quick Tunnel or localhost.run. When on, new Invite links (voice and its text chat) go through the tunnel and need no router port. The tunnel runs on the voice server's device only while such a link is in force and reaches only the guest page, its files and its voice connection. Its address changes when that device restarts, so links made before then stop working.

## File Drop
- **Send link tunnels close after the download.** A Send link with unlimited uses (the default) kept its Cloudflare tunnel open for the whole life of the link, 72 hours by default, unless the guest pressed "I'm Done". Now the link and its tunnel close as soon as the guest's page has saved every file. Tick "Keep the link and tunnel open until it expires" in the Send dialog for a link meant for several people.
- A download that has sent nothing for 10 minutes no longer keeps a tunnel open.
- **Faster Send links.** New File Drop setting "Parallel downloads per file for Send links" (1 to 16, default 6, was a fixed 4; phones still use at most 2). The guest page gets the number from the Cluster Master, which turns away more than that plus 2 at once from one guest.
## VPN
- **The first try connects.** The phone's VPN often failed its first address and only connected on the second, 20 to 30 seconds later. It guessed home or away from how the app happened to reach the site: at home after mobile data, or with the app on the internet name, it tried the internet name first (which home routers often don't loop back for UDP); away with an old "LAN" guess it tried the home address first. Now, on Wi-Fi, the phone asks the Cluster Master's own port at each of its home addresses before connecting (at most 1.5 seconds): addresses that answer go first, the one on the phone's own network before one behind a router; if none answers, the internet name goes first. On mobile data the internet name goes first.
- **Faster switch when an address doesn't answer.** The phone looks for the handshake every 2 seconds and moves to the next address after 10 seconds (was 15 seconds, checked every 10, so up to 30).
- **The VPN adapter first.** On a Cluster Master with Dual NIC, the adapter picked for the VPN is tried first at home.
- VPN › Diagnostics shows the order the phone tries.

## Static routes (other home networks)
- **Detected.** Each device reads its own routing table (Windows and Linux/NAS) and keeps the routes that lead through a gateway to another private network (a second router, a lab or camera network). The device that hosts the ASUS router addon also reads the router's own static routes (LAN › Route), every 10 minutes.
- **Best route between devices.** A device now tries another one's home addresses in the best order: one on a network it is on itself first, then one a static route leads to, then the rest (before, in the other device's own order, 3 seconds each).
- **The VPN passes them.** Networks reached by the Cluster Master's own static routes or the router's are added to the VPN's home networks, so a phone away from home reaches them too.
- **Settings › Cluster › Connection › Other home networks (static routes)** lists what was found, by device, with "router" and "VPN" marks.

## Synology NAS addon
- **The 2-step code is asked when DSM wants it.** A DSM account with 2-step verification no longer needs a code typed into the addon settings (where it went stale). When DSM asks for one, the addon page shows a code box with **Remember** (on by default): with Remember, DSM trusts Action Tunnel on the device that runs the addon and the code is not asked again; without it, the code is asked again when DSM ends the session. While a code is needed, the addon does not keep signing in (DSM blocks addresses that do). **Forget** under the table drops the remembered device.
- **Certificate pinned instead of "Certificate not verified".** Click the pill (or "Check and trust this certificate" on a certificate error) to see the certificate the service shows, with its SHA-256 fingerprint, and trust it. Action Tunnel then accepts exactly that certificate from that address and refuses any other, even with "Accept an invalid certificate" on. The pin is kept on the device that runs the addon only. Works for every addon with an https address.
- **Volume boxes.** Each volume is a box above the table: total size (GB under 1 TB, TB from 1 TB), state, used/free bar, the hottest drive's temperature and its drives. Clicking it opens the volume's folders as a tree (DSM File Station). Volumes and drives are no longer rows of the table; new tiles show drive health and apps running.
- **Apps table.** Columns: App, State, CPU, RAM, Disk (read/write per second), Version. DSM does not count network traffic per app, so there is no network column. The Kind column and the ⋯ button (it only repeated Start/Stop) are gone; ⋯ stays for addons whose rows have more than one action.
- **Sleep.** A Synology NAS cannot be put to sleep on command; the Sleep button sets how long the drives wait idle before they sleep (DSM's HDD hibernation), with Shut down as the way to turn it fully off.

## Files
- **Publish is in the title bar.** In the Files tab it is a labelled Publish button at the right end of the explorer's top bar; in the file transfer window it sits in the window's own title bar. The "Publish a folder…" link under the devices in the side bar is gone (right-click on a device's page still offers it).
- **Thumbnails.** The Copies window of Duplicate files never loaded its thumbnails; it does now (pictures, and videos where the device has ffmpeg). In the file transfer window a slow or stuck thumbnail (for example from a busy NAS) no longer holds up the rest: each gets 45 seconds, then the next goes. Loaded thumbnails are kept while the window is open, so a pane that redraws shows them at once, and a file with no preview says why when the mouse rests on it. A NAS writing its own thumbnails into @eaDir no longer makes the open folder redraw every few seconds.

## Duplicate files
- **Copies window: one title bar.** In the Windows app the window had a second title bar above its own when not maximised; it is now frameless like the file transfer window.
- **No browsing in the Copies window.** Each column stays at its copy's folder. Clicking a folder copies its path (the real path on the device for admins, else Shared folder/sub); the copy button in each column's header and right-click do the same.
- **Open the files.** Double-click a file to open it in Action Tunnel when it has a viewer (pictures, videos, music, PDF, text), or else on its PC. Right-click offers Open/Play in Action Tunnel, Open on this PC (or on the PC that holds it), Open in an app on this PC for video and music, Download and Copy file path.
- **Ignore files smaller than** starts at 10 MB.
## Monitor and widgets
- **Number over its unit.** When a reading and its unit don't fit on one line (a fan over 999 rpm in a narrow tile), the unit now goes under the number and both lines are centred, in every Monitor tile, instead of the unit breaking off on its own. In a "name … value" row the name shortens (…) first. A big single value that needs two lines gets smaller until it fits. The Android Home tiles do the same.
- **Phones on Monitor.** While a phone has not reported yet, its tiles show a loading animation and one line above them says the phone is being asked (it is asked at once), instead of a red error in every tile. Phone tiles reflow their lines at any size instead of being shrunk. Double-clicking a phone tile opens that phone's readings (it opened System info of a PC). Wi-Fi signal (with Excellent/Good/Fair/Weak) and link speed show again: the phone's app lost them while the VPN was on, because it only looked at the VPN network.
- **Wake on LAN widget.** New look: a power button that is red when the device is off, yellow (pulsing) while it wakes and green once it is awake, pressed and rest animations, with the device's name and state beside it. A new widget starts unconfigured, a circle with a + that picks the device. On the phone's home screen there is now a 2x1 **Action Tunnel - WoL** widget doing the same: its title is the device's name once picked, it picks from Cluster Nodes and saved wake devices (long-press › settings to change it), and it follows the device until it answers (3 minutes at most).
- **VPN widget.** The phone's home screen VPN widget uses the same power button: red off, yellow connecting, green online.

## Wake-on-LAN: how long a wake takes
- **Timed.** Each time a device is woken, the Cluster Master times how long it takes from the wake packet to the device being online, and keeps the last 10 times for that device (shared with the whole cluster). Only real wake-ups count (a device that was already on is not timed).
- **Told when you wake.** "Wake sent… SiX-PC typically takes about 27 seconds to respond (last 6 wake-ups)." on the web, Windows, Linux, DSM and Android apps; the Wake on LAN widget's question says it too. The "is awake" notification says how long it took and how long it usually takes. Apps wait up to twice the usual time (at least 90 seconds) before saying it didn't wake.
- **Waking pill counts down.** "Waking… 0:23" counts down the device's average wake time, then shows "Waking… any moment". Devices not timed yet show "Waking…" as before. Devices saved only for Wake-on-LAN (no Action Tunnel on them) are not timed, since nothing tells the cluster they are up.

## Sleep that was ignored
- **Noticed.** After a sleep or hibernate request a device watches its own clock. If it is still awake 75 seconds later, the sleep was ignored: it lists what keeps it awake and sends a notification ("SiX-PC did not go to sleep… Keeping it awake: chrome.exe (Playing video); Remote Desktop (anthony) is connected."). The power status panel shows "Waiting for SiX-PC to go to sleep…" and then "Did not go to sleep" with the reason.
- **What it finds.** On Windows: power requests from apps, services and drivers (powercfg /requests), connected Remote Desktop sessions, a PC that only has Modern Standby, Action Tunnel copies and its own screen viewers. On Linux/Pi: systemd sleep inhibitors.
- **Told again on the next try.** For 12 hours after an ignored sleep (or until a sleep works), pressing Sleep or Hibernate first says it may be ignored again and lists what holds the device awake right now.
- **Admins can close the apps.** An admin (who may also end processes on that device) gets a tick box per app on the list: "Close chrome.exe first, then sleep at once". The apps are ended, then the device sleeps with no countdown. System programs (svchost, explorer, the audio engine and the like), drivers, services and Action Tunnel itself are never offered.

## Primary and Secondary Cluster Master
- **Heartbeat.** The Primary and Secondary Cluster Masters check each other every 5 seconds. Three missed beats in a row hand over at once (no extra 20-second wait), and single failed calls no longer flip the role while beats still answer. Shown under Secondary readiness.

## Videos with Dolby or DTS sound
- **Sound plays.** MP4/MKV files with AC-3, E-AC-3, DTS or TrueHD sound used to play the picture alone in the Windows, Linux and web player. The player now notices a video with no sound and converts the sound to AAC on the fly. Same in Watch Together. On Android the Files player and Watch Together decode these sounds themselves.

## Remote screen
- **Smoother picture.** AV1 detection fixed, hardware H.264 used where available, and the quality adjusts to the connection.

## Website backups
- **Cleaner copies.** Pop-ups and scripts that get in the way are blocked, thumbnails no longer flicker, videos stay attached, saved videos can be skipped through, removed page parts stay removed, and the default depth is 0. The size of a copy is shown as a file tree.

## Skins
- **Skin kit.** Author guide updated (three rounds), the checker matches the app, and the guard that undoes a broken skin is more forgiving (parts one scroll away, new title bar parts, the update button is protected).
