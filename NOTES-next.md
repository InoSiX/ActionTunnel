# Next release

## Search, menus and connection checks
- One search box: Home's own box and shortcut buttons are gone. The title bar search (Ctrl+K) also wakes, monitors and opens devices.
- "Why can't I reach it?" on offline or failing devices, on the web and on Android, shows each way to the device and which one fails.
- On phones the bottom bar has Remote Desktop where Storage was, and More is grouped like the menu on the computer. A bottom bar you customized is kept.
- Back now closes a dialog left open, such as File Drop's folder picker.
- Activities no longer shows how to connect outside programs: the IRC note under Chat's channels and the Mumble address line under Voice are gone.
- The Tools tab "Wake-on-LAN" is now "Wake diagnostics".

- Play Together: the guest's brightness slider no longer puts a filter over the video. The level is now
  applied while each picture is drawn, which costs far less. It was and is only on the guest's own
  screen: the sharing PC and the stream are not touched.
- Remote Desktop and VNC: full screen has a close button that closes the whole window. Drag it to any
  edge; the place is remembered.
- The sharing tab at the edge of the sharing PC's screen no longer turns into a black box for viewers
  after it has been hidden and shown again.


## Router addons
- New: Netgear router and TP-Link router (Archer AX style) addons, both experimental: they have only been tried
  against simulated routers. Status, devices, block and unblock, guest Wi-Fi and reboot; TP-Link also Wi-Fi off
  and on; Netgear also a firmware check. Anything that can cut the network off asks you to type a word first.
- Both have a Diagnostics button that makes a report to send when something is wrong, with an optional
  read-only scan of the router. Names, addresses, passwords and keys are removed before you see it.

## Home page (web and desktop apps)
- Critical alerts (a crash, a failed update, an attack, Lockdown) now appear at the top of Now Happening on the Home page, under All and Attention, for a week or until dismissed or acknowledged. Before, they only showed as a popup and under the bell.
- The highlighted device has a Power section: Sleep, Hibernate, Restart, Shut down, Lock, Display off and More (delay), or Wake on LAN and History while it is off.
- Cluster map: the device you are connected to has a glowing outline and a "Connected" tag.
- Cluster map: round buttons to sleep an awake device or wake one that is asleep or off.

## Files
- The filing scientist has no background any more, shuts the drawer at 100 %, then wipes his brow and polishes his glasses while the transfer finishes up.
- The File window no longer has him along the bottom: uploads and transfers show him in the Transfers dialog.
- The File window's Sort box is a normal size again, and video thumbnails show their length, including ones made earlier.

## Windows Network view
- Every Action Tunnel computer and NAS now announces itself, the Cluster Master included, with its own name,
  MAC, IP address and web page (WS-Discovery or SSDP, plus Bonjour/Avahi DNS-SD). A Windows PC with network
  discovery on is left to Windows. Phones do not announce themselves yet.
- The Cluster Master announces only the devices that stay silent. Both are tick boxes under Tools > Local Network
  Discovery, and each device can still be left out or renamed there.

