# Action Tunnel 0.9.4 (not released yet)

## Fixes
- **Duplicate files no longer pairs unrelated files that only share a name.** Matching by name now needs the same size too ("File name and size"), so the many different 1.jpg, index.html and similar files that website backups and camera folders hold are no longer listed as copies of each other. The result says how many such names were left out, and "Also same name, different size" next to the match choice lists them anyway. In those sets a copy whose size differs from the kept one shows its size in orange, and Smart auto-select and Mark all never tick them for removal.
- **A phone's Monitor tiles no longer open another device's metrics check.** Before a phone's first report, each tile offered "Check metrics", which checked the PC last picked on Monitor (for example SiX-ENT) instead of the phone. The tiles now offer "Update now", which asks the phone itself for a report.
- **Pop-outs are really borderless now.** In 0.9.3 the Windows app's pop-outs (Monitor and the others with transparency controls) showed an old-style classic frame, caption buttons and a white border. They now have no frame, shadow, border line or caption buttons at all (square corners). They resize from their outer edge, maximise to the work area (not over the taskbar), and the Monitor pop-out shows no scroll bar (the mouse wheel still scrolls).
- **Android: only the Apps tab shows at the bottom when the apps drawer is closed.** A thin strip of the drawer (its top line across the screen and a sliver below it) used to show above the navigation bar; now only the pull tab is visible until you open it.

## Changes

- Wake on LAN: **Add device** (Wake on LAN page and Admin) now lists the devices on the network, from the Cluster Master's name browser right away and then a fresh scan, with name, address, MAC and maker and a filter box. Picking one fills in the name, MAC and IP (still editable, or type them in as before). Devices already added and Cluster Nodes are shown greyed.
- Remote screen, Windows/Linux/DSM apps and the browser: the video codec choices (AV1, VP9, VP8, H.264, Pictures) are now buttons in the screen's Connection settings, like on Android, instead of a closed "Auto picture" list. Choosing one reconnects right away. Codecs this PC can't send (no ffmpeg there) or this app can't show stay visible but greyed, with the reason.
- Remote screen: the title bar now always says what the PC is really sending (AV1, VP9, VP8, H.264 or JPEG pictures, with the encoder in the tooltip), and "asked for …" plus a note when the PC sent something other than what was chosen. Before, it said "H.264" for every video codec and nothing for pictures.
- In the Windows app, "Auto" is labelled "Auto (JPEG here)": Auto there means pictures (some graphics drivers stall on video); pick a video codec to get video.
- Remote screen: the connection status sits in the middle of the title bar in a fixed-width column (long text is cut short, full text in the tooltip), so the title and buttons no longer shift as it changes.

## Phone backup
- **Restore to a phone.** Open a phone backup on a phone (Backups › Phone backup › Open, or another phone's backup in the list) and tap **Restore to this phone**. Pick what to put back: call log, messages (SMS and MMS), contacts, apps, photos, videos, music, documents. It works on the same phone or on a new one restoring the old phone's backup. Nothing on the phone is replaced or removed; what is already there is skipped (calls and texts by number and time, files by name and size, apps that are installed).
  - **Call log** is written straight into the phone's call log (Android asks for the call log permission).
  - **Messages:** Android lets only the messaging app put texts on the phone, so Action Tunnel asks to be the messaging app while it restores them, then opens the default apps screen to choose your usual one again. Texts that arrive meanwhile are saved to the inbox, with a notification.
  - **Contacts** are handed to the phone's Contacts app, which imports the newest .vcf and asks which account to save them to.
  - **Apps** not on the phone are installed from the saved APKs, one Android confirmation per app; "Choose" lets you pick which. App data and sign-ins are not in the backup.
  - **Photos and videos** go back to their folders when the backup kept the phone's layout, otherwise to DCIM/Restored. **Music** goes to Music, **documents** to Documents and Download.
  - On Android 15, if Android calls the messaging app or call log setting "restricted", open the app's info page, tap ⋮ and choose "Allow restricted settings".
- The web view of a phone backup says how to restore it from the phone.
- Restoring apps needs the device that keeps the backup to run 0.9.4 (it lists the saved APK files).
