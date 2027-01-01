# Action Tunnel 1.0.24

## Play Together
- The room page is redesigned, with separate dialogs for creating a room and for sharing its invite.
- The guest's brightness slider no longer puts a filter over the video. The level is now
  applied while each picture is drawn, which costs far less. It was and is only on the guest's own
  screen: the sharing PC and the stream are not touched.
- A guest who leaves the room, or is removed, now takes their virtual controller off the host PC. A guest whose connection is lost has it taken out a few seconds after the PC gives up on the connection, and gets it back on reconnecting. The other players keep their player numbers.

## Play Together: streaming stats in the room window
- Under the players, the room window shows what each connected guest receives: codec, picture size, frame rate, bandwidth, lost packets and how long their browser holds a picture, plus the total bandwidth with two or more guests. The figures come from the guest's page every 2 seconds.
- A guest who joined before the update has to reload their page for their figures to appear.

## Fixes
- Action Tunnel could crash and restart itself while updating its file index on Windows. It happened when the index's short-term memory filled up (large drives).

## Remote Desktop and VNC
- Remote Desktop and VNC: full screen has a close button that closes the whole window. Drag it to any
  edge; the place is remembered.
- The sharing tab at the edge of the sharing PC's screen no longer turns into a black box for viewers
  after it has been hidden and shown again.

## Monitor
- New "Fancy" gamer-style tiles under Choose tiles.

## Search, menus and connection checks
- One search box: Home's own box and shortcut buttons are gone. The title bar search (Ctrl+K) also wakes, monitors and opens devices.
- "Why can't I reach it?" on offline or failing devices, on the web and on Android, shows each way to the device and which one fails.
- On phones the bottom bar has Remote Desktop where Storage was, and More is grouped like the menu on the computer. A bottom bar you customized is kept.
- Back now closes a dialog left open, such as File Drop's folder picker.
- Activities no longer shows how to connect outside programs: the IRC note under Chat's channels and the Mumble address line under Voice are gone.
- The Tools tab "Wake-on-LAN" is now "Wake diagnostics".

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
