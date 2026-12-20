# Action Tunnel (next)

## Remote screen sound
- **The PC's sound now comes with its remote screen.** What the PC plays on its speakers goes to the viewer as stereo Opus on its own WebRTC track, with any picture choice (AV1, VP9, VP8, H.264 or JPEG pictures). The PC's own speakers keep playing. Until now the remote screen carried no sound at all; only Voice screen share did.
  - The screen window's title bar has a speaker button (mute and unmute) and a volume slider, kept for next time. The gear menu has "Play the PC's sound here" to turn it off (it reconnects).
  - The Android app has the same: a speaker button in the top bar, and Sound on/off and a volume slider in Connection settings. The sound plays as media, so the phone's volume keys work too.
  - When the browser waits for a click before playing sound, the speaker button says so and starts it when clicked.
  - The PC follows a change of default speakers or headphones within about 2 seconds. Sound is captured in the Windows tray app and in the agent that also shows the sign-in screen, so no ffmpeg is needed.

## ASUS router features marked
- Features that only work with an ASUS router now carry an **ASUS router** badge: solid when an ASUS router addon is set up, dashed when none is. Where none is set up, the ASUS-only choice is greyed out and a short note points to Addons and says what is used instead.
  - Marked: the cluster's HTTPS certificate copied from the router (and the VPN's), the front door's port forward when UPnP is refused, the Dual NIC note, static routes read from the router, and DHCP names from the router (Tools › Network names).
  - Add addon › ASUS router lists everything the addon turns on.
  - Front door examples show a DuckDNS name instead of an asuscomm.com one when no ASUS router is set up.
- **Fix:** without an ASUS router addon, the cluster's HTTPS certificate now defaults to a free one from Let's Encrypt instead of "copy from the router", which could never work. A saved choice is kept. Nothing is asked of the certificate authority until the cluster has an internet name.

## VPN
- **Faster transfers over the VPN on a Synology Cluster Master.** DSM runs Action Tunnel as an unprivileged user, so the kernel kept the VPN's UDP buffers at its stock limit (often about 208 KB) instead of the 7 MB WireGuard asks for. Bursts of packets from a File Drop or file transfer were dropped, and TCP inside the tunnel slowed to a few MB/s or stalled. In a test rig with the same limit and a 50 ms round trip, a download went from 7.5 MB/s to 51 MB/s once the limit was lifted.
  - The DSM root helper (the Task Scheduler boot-up command shown in Settings › Shared folders) now raises `net.core.rmem_max` and `wmem_max` to 7 MB when it starts, and on request from the VPN. It only raises them, never lowers them.
  - When the limit goes up after the VPN has started, the VPN reopens its socket within 10 seconds to get the larger buffers.
  - The VPN diagnostics show the limit and the kernel's drop count for UDP 47112, with advice when the limit is too low.
- The VPN's own TCP stack now auto-tunes its windows up to 8 MB, so one transfer is no longer capped at about 10 MB/s on a 100 ms path (phone away from home).

## Internet name and HTTPS certificate
- **More free dynamic DNS services.** Settings › Cluster › Connection › Internet name (DDNS), and a laptop's own name, can now be kept up to date by Duck DNS, deSEC, Dynu, dynv6, IPv64, FreeMyIP, Cloudflare (your own domain), No-IP, FreeDNS (afraid.org) or YDNS, besides a custom update address. Picking one shows what it offers for free, what to copy from it, and Sign up / Sign in / Keys buttons that open its pages. The Android app has the same list.
- **The certificate through the same sign-in.** For the services whose API can set TXT records (Duck DNS, deSEC, Dynu, dynv6, IPv64, FreeMyIP, Cloudflare), the cluster's certificate from Let's Encrypt (or ZeroSSL, Google) proves the name through that service, with no router port open and wildcard names allowed. "Automatic" tries it first; "Through the internet name's DNS service" uses only it; a "Get the HTTPS certificate through …" button sets this up in one click. No-IP, FreeDNS and YDNS have no such API on their free plans, so their certificate still comes by port 443 or 80.
  - The sign-in is kept like the Duck DNS token always was: in the cluster's signed settings, shown as "saved" only, left out of diagnostics, and listed among the secrets to change after a recovery. Dynu and IPv64 need a second key for certificates (Dynu's API key, IPv64's account API key), because their IP update password cannot set TXT records.

## Local Network Discovery
- **Device kinds.** Every device now gets a kind (smart plug, light dimmer, light switch, fan controller, lights or LED controller, smart home hub, thermostat, camera or doorbell, TV, smart speaker, AV receiver, phone, NAS, printer, 3D printer, router, garage door, sprinkler, EV charger, appliance, computer…) instead of only Device or Computer. It is guessed from the device's name and its maker; the maker comes from the IEEE MAC address registry (about 40,000 makers, built into the app) or the ASUS router's client list.
- Windows' Network view gets each device's kind as its PnP-X category (and maker and model), so File Explorer can group them by Category instead of "Unspecified".
- The kind and maker also show on "Devices on this network".
- "Announced to the home network": both lists (with and without a web page) now have the same columns at the same widths, and Select all / Deselect all sit on the left above the checkboxes.
## Updates
- **Wake › Install no longer stalls on a PC that just woke.** Right after waking, a PC often has no internet for a few seconds, so its update check failed; the app read that as "already up to date" and stopped, leaving the PC awake and not updated.
  - The app now asks again every 10 seconds for up to 3 minutes until the update server answers, and retries the install up to 3 times.
  - The wait for the PC to wake is at least 5 minutes, or twice its usual wake time, instead of a fixed 3.
  - With Wake › Install › Sleep, the PC now goes back to sleep by itself about 90 seconds after the restart, so the app that started it can be closed. (A PC still on an older version is put to sleep by the app, as before.) It also goes back to sleep when there was nothing to install or the install could not start.
## File Drop
- **Guest uploads no longer fail with "Unable to prepare transfer destination."** The save folder check only made the folder, which passes for an existing folder Action Tunnel can't write in (common on a Synology NAS, where DSM runs the package as the ActionTunnel user with no write permission on a shared folder until it's granted).
  - File Drop now proves it can write in the folder, both when you choose it and before each upload. On a Synology NAS it first tries to give itself Read/Write on that folder through the root helper or the linked NAS addon.
  - If it still can't write, the guest sees that the receiving device can't save files right now, and you get an alert saying which folder and how to fix it. The File Drop page shows the same warning.
- **Phones that can only use Direct Save are told so up front.** When a browser has no save-file picker, can't hold the file in memory, and its private storage is too small (iPhone Safari gives a page about 1 GB), the download page says Direct Save is the only option, explains that it's still HTTPS but not end-to-end encrypted through the tunnel service, and makes Direct Save the main button for those files.
- **Request a Direct link.** On a Cloudflare or localhost.run Send link, a guest whose browser can only use Direct Save can tap **Request a Direct Link**. The person who made the link gets an alert, and the File Drop page shows the request with Approve and Decline. Approving makes a one-use Direct copy of the link (your DDNS address, no tunnel service, same expiry), copies it for you, and the guest's page shows **Open Direct Link** within a few seconds.
- **Remote screen from a Windows PC is faster and sharper again.**
  - The 1.0.0 change to remote screen video (hardware H.264 through ffmpeg, the new frame pipe and automatic bitrate drops) is undone: it left ghosting behind moving things and was slower. Video goes back to how it was before.
  - Kept from that change: the AV1, VP9 and VP8 encoder settings and the better encoder check, which tells you why a codec is greyed out when ffmpeg is installed but its encoder fails.
  - Fast screen capture (Desktop Duplication) now really works. A wrong interface ID made it fail every time, so every picture came from the slow GDI copy, and the status tip said "no IDXGIOutput1 (Windows 7?)". It is built into Windows 8 and later, so there is nothing to install.
  - Only one mouse pointer. The PC no longer draws its pointer into the picture when the viewer has a mouse of its own; touch screens still get the drawn pointer.

- **The Receive save folder is a shared folder.** Change Folder opens a single-pane browser in the look of the Files tab, showing the Cluster Master's published folders, with New folder. "Another folder…" still picks any folder on the Cluster Master; it is then published as a shared folder named **File Drop**. A save folder chosen before this is published the same way the first time the File Drop page opens. The page shows it as e.g. **Media › Inbox**, and a click opens it.
- **Send and Receive jobs.** Every guest who opens a Send link is now a job too (one per guest), next to the Receive jobs, so the job lists read **Incomplete Send & Receive Jobs** and **Completed Send & Receive Jobs**, and each job says whether it is a Send or a Receive.
- **Clear** next to each list removes the completed or incomplete jobs in one go. Files stay where they are; a job that is transferring right now is kept, and a cleared incomplete Receive job's link stops working.
- **The other person's address.** Each job keeps the IP address of the person at the other end (through a Cloudflare tunnel, the address Cloudflare reports), on its tile and in its details with a copy button.
- **Open Folder** on a completed job opens its files in a window of their own: a single-pane file window (the Files explorer with one pane).

## Watch Together, voice and screen share in phone web browsers
Checked on emulated iPhone (Safari, Chrome), Android Chrome and Android Firefox, on the guest link page and the signed-in web page.
- **iPhone: videos that never started.** iPhones load nothing until a video is played, so a guest saw a black picture with no button. After a moment the page now tries to play and shows **Join the playback** when the phone wants a tap.
- **iPhone: MKV, AVI and other files that need converting now play.** iPhones have no MediaSource, only ManagedMediaSource (iOS 17.1 and later), so the convert-as-it-plays fallback failed with "cannot be played". It now uses ManagedMediaSource, pauses the stream when the phone asks, and restarts from the right place if the phone drops buffered video. Older iPhones get a clear "update to iOS 17.1" message.
- **Sound but a black picture (HEVC/H.265 the phone or browser cannot decode)** is now converted to H.264 automatically in web browsers (Chrome, Firefox, Safari), as Dolby/DTS sound already was. The Windows and Linux apps keep their HEVC advice.
- **Safari: sound it cannot decode** (no sound track listed) is now checked with the device and converted, as on Chrome and Firefox.
- Full screen works on iPhone (the video's own full screen) in rooms, guest pages and shared screens (the tile fills the window). The volume slider is hidden on iPhone, where only the phone's buttons change it.
- Watch Together rooms open in the page itself on phone and tablet browsers (a pop-up window was blocked or opened as a bare tab).
- **Voice works in Firefox for Android and on iPhones before iOS 26.** They have no WebCodecs audio, so voice showed "This browser cannot send or play voice". Opus now comes from a small built-in WebAssembly copy of libopus (opus.wasm, 320 KB) where the browser has none: talking, hearing and a shared screen's sound.
- **Shared screens show in Firefox for Android.** It has no video decoder for them; a built-in WebAssembly H.264 decoder (Cisco OpenH264, h264.wasm, 360 KB) now shows them there.
- A **Tap to hear voice** button appears when the phone holds voice's sound back until a tap (Safari, Firefox). The microphone no longer waits forever on that.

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
