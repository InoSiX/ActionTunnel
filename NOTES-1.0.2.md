# Action Tunnel 1.0.2

## Remote screen sound
- **The PC's sound now comes with its remote screen.** What the PC plays on its speakers goes to the viewer as stereo Opus on its own WebRTC track, with any picture choice (AV1, VP9, VP8, H.264 or JPEG pictures). The PC's own speakers keep playing. Until now the remote screen carried no sound at all; only Voice screen share did.
  - The screen window's title bar has a speaker button (mute and unmute) and a volume slider, kept for next time. The gear menu has "Play the PC's sound here" to turn it off (it reconnects).
  - The Android app has the same: a speaker button in the top bar, and Sound on/off and a volume slider in Connection settings. The sound plays as media, so the phone's volume keys work too.
  - When the browser waits for a click before playing sound, the speaker button says so and starts it when clicked.
  - The PC follows a change of default speakers or headphones within about 2 seconds. Sound is captured in the Windows tray app and in the agent that also shows the sign-in screen, so no ffmpeg is needed.

## File Drop
- **The Receive save folder is a shared folder.** Change Folder opens a single-pane browser in the look of the Files tab, showing the Cluster Master's published folders, with New folder. "Another folder…" still picks any folder on the Cluster Master; it is then published as a shared folder named **File Drop**. A save folder chosen before this is published the same way the first time the File Drop page opens. The page shows it as e.g. **Media › Inbox**, and a click opens it.
- **Send and Receive jobs.** Every guest who opens a Send link is now a job too (one per guest), next to the Receive jobs, so the job lists read **Incomplete Send & Receive Jobs** and **Completed Send & Receive Jobs**, and each job says whether it is a Send or a Receive.
- **Clear** next to each list removes the completed or incomplete jobs in one go. Files stay where they are; a job that is transferring right now is kept, and a cleared incomplete Receive job's link stops working.
- **The other person's address.** Each job keeps the IP address of the person at the other end (through a Cloudflare tunnel, the address Cloudflare reports), on its tile and in its details with a copy button.
- **Open Folder** on a completed job opens its files in a window of their own: a single-pane file window (the Files explorer with one pane).

## Video thumbnails on a Synology
- A Synology now gets a full ffmpeg by itself the first time Files shows a folder with videos. DSM's own ffmpeg can't read H.264 or HEVC and can't make pictures, so it never made a thumbnail. Linux devices without ffmpeg get one by themselves too, like Windows already did.
- The ffmpeg download is unpacked by the app itself (DSM has no xz, so unpacking failed there).
- Files says why a video has no thumbnail: ffmpeg being fetched, the fetch failing (with a Try again button), a format the device can't read, or Action Tunnel not being allowed to read the file (with where to give it Read in DSM).
- When a thumbnail can't read a file because DSM leaves Action Tunnel out of that shared folder, Action Tunnel gives itself access to the whole share the same way Files' "Give access" does (the DSM permission helper, or the linked Synology NAS addon), and the thumbnails come a moment later. Without either one, the tile says where to set it up.
- Video thumbnail failures are written to the log.

## Screen share sound from the Windows app
- Sharing the whole screen from the Windows app (or Edge) with "Share audio" ticked sent no sound: the app only trusted the browser's "voice chat kept out" setting when the browser reported it back, and WebView2 can leave it out. Now the setting we asked for counts unless the browser says it is off.
- Diagnostics show more for screen sound: on the sharer, the surface, the sound track's settings and how many sound packets went out; on viewers, how many arrived and the sound player's state.
- Shared screens on phones without WebCodecs video (Firefox for Android) could turn grey with a strip of picture at the top for a few seconds: the decoder showed pictures it made up after a lost frame. Now those are not shown; the last good picture stays up and a keyframe is asked for at once. Diagnostics count these. The Voice connection also has more room for screen pictures now that screen sound shares it.

## Remote screen speed (AV1, VP9, VP8)
- **ffmpeg now captures the screen itself.** Until now the Windows app copied every picture at full size to memory, scaled it and piped it raw to ffmpeg (about 440 MB/s at 2560x1440, 30 frames a second), where the colours were converted on the processor before encoding. Now ffmpeg captures with Desktop Duplication (ddagrab), so:
  - With a graphics card encoder (NVIDIA NVENC, Intel Quick Sync, AMD AMF) the picture stays on the card from capture to encoder, scaled and converted there.
  - On a PC without a graphics card of its own (software VP9, AV1, VP8), ffmpeg reads the picture once and scales it with all its threads, with nothing piped in between.
  - A frame is only made when the screen or the pointer changed.
  - Several ways are tried in order (scaling on the card needs a recent ffmpeg); the first that works is kept. When none does, or for "all screens at once", the lock and sign-in screens, or a rotated screen, the app captures pictures itself as before.
- **Quick recovery after a lost packet.** The viewer's request for a fresh key frame now gets one in a moment (a second ffmpeg starts and takes over at its first frame). It used to wait for the next 2-second key frame, so a loss smeared the picture for up to 2 seconds. Regular key frames now come every 10 seconds.
- VP9 on the processor uses cyclic-refresh adaptive quantization (as real-time video calls do).
- The status line's tip says "Capture and encoding: ffmpeg on the PC" with the path used and the size sent.

## Website backup
- **Hide elements icon:** the button that hides elements on a saved copy now uses an eye icon with a no symbol over it instead of a trash can.
- **Same controls inline and popped out:** the saved-copy viewer inside Backups › Websites now includes all the controls from the pop-out title bar (saved files tree, generic HTML5 video player toggle, scripts & popups, hidden elements, and hide picker), with popup blocking and fullscreen support.
- **Videos play in their player, with a generic HTML5 player option:** multi-page backups now match each page's downloaded video(s) from `Videos.html` by saved path instead of only matching the root URL; the viewer keeps working local and MSE players intact while reattaching broken or detached `<video>` sources in place. A new toolbar button swaps the page's video player for a generic HTML5 player (and back), with Left/Right arrow keys seeking ±10 seconds and Up/Down adjusting volume.
- **Show in Files shortcut:** now opens Files directly to the backup's folder in a single-pane layout (with a toolbar button to toggle between one and two panes).
