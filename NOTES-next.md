# Action Tunnel (next)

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
- **Remote screen from a Windows PC is faster and sharper again.**
  - The 1.0.0 change to remote screen video (hardware H.264 through ffmpeg, the new frame pipe and automatic bitrate drops) is undone: it left ghosting behind moving things and was slower. Video goes back to how it was before.
  - Kept from that change: the AV1, VP9 and VP8 encoder settings and the better encoder check, which tells you why a codec is greyed out when ffmpeg is installed but its encoder fails.
  - Fast screen capture (Desktop Duplication) now really works. A wrong interface ID made it fail every time, so every picture came from the slow GDI copy, and the status tip said "no IDXGIOutput1 (Windows 7?)". It is built into Windows 8 and later, so there is nothing to install.
  - Only one mouse pointer. The PC no longer draws its pointer into the picture when the viewer has a mouse of its own; touch screens still get the drawn pointer.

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
