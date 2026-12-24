# Action Tunnel (next release)

## Task Manager: GPU %
- **Processes** has a **GPU** column (web, Windows, Linux and DSM), sortable like the others, and the Android list shows GPU % under each process. Windows measures any GPU; Linux needs an NVIDIA card with nvidia-smi. A device that cannot measure it shows no GPU figure.

## Play Together: the room window
- Making a link opens the room's window: pick a screen or a single window to share, and see four places. You are player 1; friends take the next open place with their first button press. **Edit** moves them (also to Unassigned), right-click removes them, and each shows the buttons pressed and their ping. Closing the window ends the link and stops the sharing.
- The room window has the voice controls of the game's channel (join, hold to talk or open mic, mute).
- A single window is captured by itself (Windows 10 1903 or newer), also while other windows cover it, and only its program's sound goes with it.
- New links default to full resolution (up to 4K). "Who it's for" is now the room's name, shown as **Play Together - name**.
- **PC that shares** is always shown, also with one Windows PC.
- Voice, Watch Together and Play Together list the live guest links, with **Copy**.

## Wake, then install or index
- **Wake › Install**, **Wake › Install › Sleep** and **Wake › Index** now run on the Cluster Master, not in the app. You can close the app or update the PC you are on; the steps go on, also after the Cluster Master restarts.
- You get a notification when a step fails (did not wake, could not check, install failed, not put back to sleep).
- A woken PC is held awake while it updates, indexes or takes part in a transfer, instead of dozing off after about two minutes. This works once the woken PC itself runs this version.

## Cluster Masters update together
- Updating the Primary or the Secondary Cluster Master updates both, one after the other, however the first was updated and even with automatic updates off. This starts with the first update after both run this version.

## Browse and download

- Backups > Websites > **Browse and download**: opens Edge, Chrome, Brave or Chromium (your choice) on the computer you are using. Press **Download this page** on any page: it is saved as you see it, as its own transfer, with a panel showing progress, while you browse on. **Saves in folder** starts at the website backups folder; **Browse** opens a one-pane file window. **Choose linked pages** marks links (green, with a tick) to save those pages too; they open from the first page's copy. A saved copy's players show their controls and stay under the page's header. A copy kept on another device (a NAS) is prepared by the device you view it on. Extensions you install in that browser stay. Sites are not told the window is automated, so their videos play, and Download also looks for a page's videos the way a background download does. **Save now** on a website opens it there too; **In background** downloads it as before.
- A saved copy's Videos page shows each video's size, largest first, and can be sorted.

- A video that a site offers at several addresses is downloaded and kept once.
- Deleting a saved copy takes out only that copy; the other ones no longer reload.

## PC backups: a default save folder
- A new PC backup goes into **save folder / PC name**. Only the account that set it up, admins and the Master can see it, also after the backup job is deleted.
- **Backups › Windows PCs** shows the default save folder, and admins can change it. Until one is set, the first backup an admin makes sets it.
- Backups you set up before stay where they are and keep running there.
- The folder picker is grouped into Drives, Folders, Whole user profiles and Already published, with an icon beside each.

## Phone backup messages
- Messages open much faster: the backup is read once and kept, without the MMS pictures the list never shows, and only the backup's message and contact folders are looked at.
- Conversations come 50 to a page and a conversation's messages 100 to a page, newest first, with **Older** and **Newer**.
- Going back from a conversation returns to the page and place you opened it from.
- Both sides of a conversation are in rounded boxes (web, Windows, Linux, DSM and Android).
- Messages and call log backups now save only what is new. Nothing is removed from the backup, also what you delete on the phone; the viewer shows all files as one list, and **Restore to this phone** reads them all. Copies made before stay and are part of the list.

## Pop-out windows
- The tabs of the popped-out **Transfers** window (Active, Saved and scheduled, PC backups, Done) can be selected again.
- **Details** on a transfer opens again, in the pop-out, on Home and in the main window.
- Buttons in a pop-out that lead to another page (Open Files, Open File Drop) now open it in the main window.

## Phone Backup photos and videos
- **Windows app:** clicking a picture or video in a phone backup now opens it in the app, with Left and Right for the next one and a Download button. It used to open a browser that said "Sign in first". The same viewer is used in the Linux app and in browsers.
- **Android app:** tap a picture to view it, and pinch or double tap to zoom. Long press it for View, Download or Share.
- **Android app:** tap a video to play it in the app, play it in another app, or download it.
- **Backing up:** a file is sent under a temporary name and gets its real name only once it is all there, so an interrupted upload no longer leaves a cut-off photo or video that looks complete. A cut-off file from an earlier version stays; the next backup saves a full copy beside it if the original is still on the phone.
- **Searching a backup** on Android no longer shows an error while you type.

## Play Together guest page
- Picture quality (codec, size, frame rate, bandwidth, loss) is shown on the page. In full screen, tick **Show quality metrics** in the drop-down for a small readout you can drag (top right at first).
- The full screen tab is bigger and less see-through.
- The picture is no longer a web video player. Drag its sides or corners to resize it (double-click resets).
- Guests are in a voice channel of their own, one per link (named "Play: …"). The shared PC sound leaves out what the Action Tunnel app itself plays, so voice is not sent twice (Windows 10 2004 or newer; voice used in another program on that PC is still picked up).

## Play Together: H.265, and one screen capture for everyone
- Each guest gets **H.265** (a sharper picture at the same data rate) when their browser and the PC's graphics card support it, and H.264 otherwise. If H.265 shows no picture, the page reconnects with H.264 by itself.
- Everyone watching the same screen now shares one capture. Before, a second viewer could not capture it on the graphics card and fell back to a slower way.

## VPN page: WireGuard for PCs
- The VPN page is one column.
- **Download WireGuard** link, and a 1-click **Install** for each online Windows or Linux PC (Raspberry Pi included).
- WireGuard is in the programs list (Deployment › Other programs, and a device's Programs).

## Tools: Cluster
- The Cluster page under Network & Apps is gone. **Tools** now has a **Cluster** tab beside the device tabs, with **Local Network Discovery** and **Duplicate files** (every published folder).
- **Duplicate files** on a device's tab still searches only that device.

## The file index is kept on disk
- The index of published folders is no longer held in memory. It lives in Action Tunnel's data folder, and Disk usage and folder sizes are read from there, also right after a restart.
- A first read pauses while the device is busy and goes on where it was, instead of starting over.
- A published folder can hold 5 million files and folders (was 1.5 million).
- When Disk usage has to read the disk, the web and desktop apps say why.
- Changes are saved once a minute; **Measure again** saves them at once.

## Task Manager: Disk is disk only
- On Windows, the **Disk** column (and Top disk on Home and Monitor) counts only disk reads and writes. Pipe traffic no longer counts, so FFmpeg no longer shows hundreds of MB/s while the remote screen runs.

## Remote screen keeps your codec choice (Windows app)
- With **Graphics card decodes video** on, the codec, picture size, sound and other choices made in a screen window are now kept. Before, the next window put the old ones back, which also stopped it from opening in H.265.
- Remote screens start in **H.265 · Smooth** wherever both ends can do it. Codecs saved before this update are cleared once; what you choose afterwards stays.

## Screens: tabs in one window
- A screen window now has a tab for each of the PC's monitors, and **+** adds a tab for one of its windows. The other monitors connect in the background, so changing tabs does not wait for a new connection. The PC captures and sends nothing for hidden tabs. A button opens the current screen in a window of its own as well.
- Needs this version on the PC being viewed too.

## Who is viewing: a quiet tab
- The loud "is viewing and controlling this screen" notification is gone. While someone views the screen (WebRTC or Action Tunnel VNC), a small tab with the app's icon sits at the middle of the right edge. Click it to see who is connected, a few figures, and **Stop sharing**. Viewers do not see it.

## VNC
- The Smooth/Eco buttons are gone from the Remote Desktop page; the choice stays in the viewer's title bar.
- The viewer marks the selected monitor more clearly and shows picture size, frames a second and Mbit/s in its title bar.
- The viewer's title bar has the USB button from the remote screen: plug a controller, drive or other USB device in to the PC.

## Turning the displays off
- On Windows, the displays-off command is now sent once instead of to every open window, which could keep one monitor flickering on and off.

## PC backup files
- **Backups › Windows PCs** has a **Backup files** pane to browse and download your PC backups. Admins and the Master see everyone's.
- The **Files** tab and file search no longer show PC backup folders, or the **Backup · …** folders a PC publishes for its backup. On Android this needs the updated app.
- Searching, disk usage and File Drop no longer reach into someone else's backup.
