# Action Tunnel (next release)

## Wake, then install or index
- **Wake › Install**, **Wake › Install › Sleep** and **Wake › Index** now run on the Cluster Master, not in the app. You can close the app or update the PC you are on; the steps go on, also after the Cluster Master restarts.
- You get a notification when a step fails (did not wake, could not check, install failed, not put back to sleep).
- A woken PC is held awake while it updates, indexes or takes part in a transfer, instead of dozing off after about two minutes. This works once the woken PC itself runs this version.

## Cluster Masters update together
- Updating the Primary or the Secondary Cluster Master updates both, one after the other, however the first was updated and even with automatic updates off. This starts with the first update after both run this version.

## PC backups: one default place, private per account
- New PC backups go into **Action Tunnel PC Backups / your name / PC name**. Only that account, admins and the Master can see what is in it.
- **Backups › Windows PCs** shows the default location, and admins can change it. Until one is set, the first backup an admin makes sets it.
- Backups you set up before stay where they are and keep running there.
- The folder picker is grouped into Drives, Folders, Whole user profiles and Already published, with an icon beside each.

## Play Together guest page
- Picture quality (codec, size, frame rate, bandwidth, loss) is shown on the page. In full screen, tick **Show quality metrics** in the drop-down for a small readout you can drag (top right at first).
- The full screen tab is bigger and less see-through.
- The picture is no longer a web video player. Drag its sides or corners to resize it (double-click resets).
- Guests are in a voice channel of their own, one per link (named "Play: …"). The shared PC sound leaves out what the Action Tunnel app itself plays, so voice is not sent twice (Windows 10 2004 or newer; voice used in another program on that PC is still picked up).
