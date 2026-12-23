# Action Tunnel 1.0.7

## Addons
- A "<" button at the left of an addon's title bar leaves it: Android addon pages (router, Pi-hole, OctoPrint, DSM; also saved websites), and web/Windows addon windows when maximised or on a narrow screen.

## Android notification
- Alerts no longer arrive as separate notifications. One notification says "All is ok - Listening" on a single line; with problems it shows how many, and expanding it lists them. It also says when the phone is not connected.

## Pi-hole

- Adding Pi-hole now opens a **configuration wizard**: it checks the chosen device first (Docker, port 53 and which program holds it), lets you pick who Pi-hole asks for names, and offers the fix that fits. Run it again any time from the addon page.
- Port 53 in use: on Linux the wizard can free it from systemd-resolved, or Pi-hole can answer on one home address only (with Docker).
- Raspberry Pi, Debian and Ubuntu install Pi-hole directly, without Docker, even when Docker is there. The wizard says what will happen on the device you choose.
- The wizard says when the helper task is already set up, and does not ask for a second one.
- Synology: Pi-hole is installed by the Action Tunnel helper task (Task Scheduler). Before, the package could not do it and reported port 53 as in use.
- Synology: if the helper task is already running, restart it (or restart the NAS) so that it can install Pi-hole.

## Diagnostics and Watch Together
- **Diagnostics** button on Activities (Chat, Voice, Watch Together, Play Together), in the Watch Together room, on the Android app, and at the foot of every page a shared link opens: shows what went wrong on that page, to **Copy** or **Save as .txt**. Passwords and invite links are left out.
- Watch Together guest links: when the browser gives up on a converted video part way ("... SourceBuffer has been removed ..."), the player now starts the stream again where the room is, and converts the picture too if it keeps breaking, instead of stopping on the error.

## Files of a sleeping device
- A loading circle and a line saying the saved file list is coming from the Cluster Master show while it loads (web, Windows, Linux, DSM, Android).

## Fixes from the Cluster Master's logs
- An update that installs but starts the old version again is no longer retried every few minutes; automatic updates try it again the next day. "Update now" is unchanged.
- A port you forwarded by hand on the router, leading to the device itself, is used as it is instead of mapping another outside port.
- A port mapping the router keeps refusing is logged once, not every 20 minutes.
- Some connections were kept open for good (a cause of "too many open files"). They are closed now, and Linux, Pi and Synology devices log what is open well before the limit.
- The web interface relay no longer logs internet scanners' failed connections.
- The note that Package Center lists an older version is added only to the first update after installing the package by hand.
- The "too many folders to watch" log line says that the index is still updated.

## Website backup

- Saved copies: clicking a link to a page that was not saved now does nothing (no white screen, no way out to the live site). The viewer's Back button works again.
- Saved copies open with the generic HTML5 video player by default, and its buttons can no longer be hidden by the saved site's styles.
- A page saved as the browser drew it (after a check) no longer shows everything twice: its own scripts are off in the copy.
- Video links show a picture again: lazy-loaded thumbnails are saved, and a preview without one shows its first frame.
- A backup now asks you when a page has an age or "are you human" question over it, or sends you to a sign-in page, instead of saving it that way.
- The download browser closes its tabs before it closes, as soon as the pages are captured.

## Remote screen
- Android app: zooming in stays sharp. Held upright, the screen's title bar keeps only sound and settings; the rest is in a ⋮ menu.
- **H.265 Smooth** holds its frame rate on a still screen, as H.264 Smooth does.
- Android app: **H.265 Smooth** works and is the default when the PC can encode it (it was greyed out because it showed a black screen).
- Screen buttons are monitors with the number inside, in the title bar and on the Remote Desktop page. The USB button left the Remote Desktop page (and the Android app's device sheet); it is in the screen's title bar and in Tools.
- **Sleep** and **Shut down** in the title bar: hold for 1 second.
- Full screen drawer: **Connect a device** (USB over IP). Universal clipboard opened there copies to the PC you are viewing.
- File transfers show how much, how fast and how long is left. Files the browser engine refuses (.lnk, desktop.ini) are saved by the Windows app; a browser puts them in a zip.
- The PC's sound plays once when several of its screens are open.
- Connecting is quicker: it no longer waits for every address server to answer.
- Windows app: double-clicking the title bar no longer maximises and undoes it at once.
- H.265 in the Windows app drops fewer frames. An H.265 picture is still only sent when the screen changes, so its frame counter follows what is on screen.

## Video bookmarks: loops

- A bookmark can have an end: press "Set end" at the moment it should end, or type it under Edit.
- A bookmark with an end has a Loop box. Ticked loops play in order, earliest first, then start over. In a room only the host's ticks move the playback.
- The bookmarks list (web, Windows, Linux, DSM) no longer blocks the video. It opens small and see-through, one line a bookmark, and can be dragged by its title. **+** expands it to add, edit and delete; who made a bookmark and when shows under Edit.
- Android has the end times and Loop boxes; its list stays a normal dialog.

## File Drop
- Send Files now picks from a one-pane file browser like the Files tab, with the chosen files listed beside it (thumbnail, name, where it is). Selections are kept from folder to folder.
- Files: select one or more files or folders in a published folder, right-click, **Create Send Link**. The File Drop dialog opens with them already chosen.

## Voice
- Shared screen sound has its own volume (0 to 200%), separate from the person's voice and remembered by name: on the shared screen, in its own window, and in the right-click menu (web, Windows, Linux, DSM, Android).
- "Stop sharing" now stays on the screen button when you share your camera (it shows "Stop camera" on the camera button).
- The open mic button no longer says "quiet".

## VNC viewer: pointer, monitors and sound
- The mouse pointer is always visible in the built-in VNC viewer, also in full screen.
- With Action Tunnel VNC on a Windows PC with several monitors, buttons in the viewer show one monitor or all of them over the same connection. Only the monitor shown is captured.
- The built-in VNC viewer plays the sound of a Windows PC (speaker button and volume). VNC itself carries no sound, so it comes over the remote screen's connection.

## Play Together
- **Play Together guest page**: one real controller no longer turns into four. Only the first controller is sent by itself (on the PC that shares, the browser saw each virtual copy as a new controller and sent that too); any other has a **Use too** button.
- Play Together: the controller preview is drawn as an Xbox controller (also on USB over IP), with **Configure buttons**, and a **Keep sending when not focused** switch (on by default).
- Play Together: full screen has a pull-down tab at the top (Exit full screen, sound, Leave), Escape also leaves it, and "Connected, waiting for the picture" no longer stays over the picture.

## Fixes and small additions
- Settings › Device › Power and wake now shows whether PawnIO is installed instead of "unknown". The missing-PawnIO hints on Home and Monitor show up again too.
- Transfers: finished transfers are removed after 30 days, oldest first, and Done has a Clear button.
- Task Manager: a Pause button freezes the process list.

## Cluster
- New **Cluster** tab (Network & Apps). Local Network Discovery moved there from Tools, with its sections rolled up when you open it.
- **Cluster › Duplicate files** checks every device of the cluster.
- **Tools › Duplicate files** checks only the chosen device, with a note that links to the whole-cluster check (it glows for 5 seconds when you arrive).
- Userscripts: add Tampermonkey-style scripts under Backups > Websites. They run by themselves on the pages their @match / @include lines name while a backup downloads through a browser (what they change is saved, and files they GM_download are saved too), and optionally when a saved copy is viewed.

## qBittorrent
- The addon's drive rings show only volumes on a Synology NAS (USB and eSATA volumes included), not the system disks; boot partitions are never shown.
- Android: new compact qBittorrent screen. Speeds sit at the right of the addon tabs; every volume has a small usage ring (those being downloaded to are highlighted); torrents are two lines with a progress ring that pauses or resumes; long text scrolls; a bottom toolbar has **Resume all**, **Pause all**, **+**, **Alt speed** and **Limits**.

## Android top bar and QR code labels
- An animated GIF profile picture now plays on Android.
- The count bubbles on the top bar (notifications, transfers, updates) are no longer cut off.
- Menu items and buttons that use a QR code now say "(QR code)".

## OctoPrint
- Only the buttons that fit the printer's state are shown (for example no Home or Preheat while the printer is not connected, no Connect while it is).
- The file list shows the 10 newest, with **Show all**.
- The webcam shows when it is set up and answering, and is hidden when it is not.

## VPN over TCP
- The VPN connects over UDP (default, faster) or TCP, for networks that block UDP. Android: **VPN › Connect over**. A PC running Action Tunnel: tick **Connect over TCP** when adding it on the VPN page, then import the file into WireGuard.
- The Cluster Master listens on TCP 47112 beside UDP 47112 (the router has to forward both).
- The VPN page no longer says it is UDP only. Its HTTPS certificate card, and Certificates on Android, start rolled up.

## Android
- Selected pills are outlined and glow, on every screen.

## User roles
- Accounts get a role when they are made: **Viewer**, **Member**, **Power User** or **Admin** (or Custom). The role's permissions are locked on; more can be added one by one.
- New permissions for chat, voice, Watch Together, the shared clipboard, guest invites and backups. Folders can be set to view only.
- Members and Power Users see only their own backups; admins and the master see all of them. Folders that hold someone's backup are closed to others, in Files too.
- Existing accounts keep everything they could do before. A role applies once you pick it under Admin › Users.
- Only the master can make an admin or hand out user and device management. Update every device: one on an older version does not enforce the new limits.
