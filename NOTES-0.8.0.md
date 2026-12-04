# Action Tunnel 0.8.0

## Remote screen (WebRTC)

**Faster capture, and the lock screen**
- The PC now captures its screen with DXGI Desktop Duplication, the method Windows' own remote tools use. It used GDI before: GDI reads the whole desktop back from the graphics card and scales it on the processor, 30–90 ms a picture on a large screen. That is what held pictures (JPEG) near 10 frames a second, whatever was chosen. GDI stays as the fallback (rotated screens, *All screens*, Windows 7).
- Duplication runs in the SYSTEM agent, so the lock and sign-in screens are captured too. GDI showed them black.
- Up to three pictures are encoded at once, in order. Before, only one was.
- The window's status line says what holds the rate down: the PC's capture, its encoding, the network path, or this device's drawing. Hover over it, or open the gear, for the numbers: capture and encoding time, pictures sent per second against the rate chosen, and pictures skipped because the path was full.

**Video (H.264) froze the Windows app**
- The app's browser now decodes video on the processor, not the graphics card. With some drivers, the card's H.264 decoder hung the whole app. The processor decodes 1080p60 easily. The gear menu has a **Graphics card decodes video** switch that brings the old behaviour back after a restart.

**Always a window of its own**
- In the Windows app and in browsers (Linux, Raspberry Pi, DSM), a remote screen never opens inside the page. It always opens in a window of its own. So does the Shell.
- The title bar has the same buttons as other pop-outs: minimise, maximise, close.
- Quality, frame rate, picture (video or JPEG) and path are under a gear in the title bar. They drop down from it.
- A PC with several screens has a button for each screen (1, 2, … All) in the title bar.
- Each screen has one window. Asking again for a screen that is already open brings its window to the front.
- Phone screens open in a window of their own too.

## Remote Desktop page
- The page now updates by itself when a device wakes, sleeps or changes. Before, it kept showing a device as asleep until you left the page and came back.

## Update button
- The title bar's **Update** button also compares against the newest version any device in the cluster runs. Before, it only used the release list. That list is read a minute after start, then every 6 hours. A failed read now retries after 10 minutes, not 6 hours.

## VNC
- TightVNC refused connections with "Sorry, loopback connections are not enabled". The tunnel's end on the controlled PC now reaches the VNC server through the PC's own network address, not 127.0.0.1.

## Media player (watch together)
- It is now under **Activities › Media player**, on Android too. It used to be in Tools / More.
- Outside the phone app, a room is always a window of its own, with its chat and voice.
- A room can open before anything is chosen. Everyone sees what they are waiting for ("Waiting for *host* to choose what to play"). The host can change what plays at any time (the folder button), from the published folders.
- More controls: back and forward 10 seconds, speed (for everyone), picture in picture.
- Clicking the picture plays or pauses (host).
- Keys: Space or K play/pause, ← → 10 seconds, ↑ ↓ volume, M mute, F full screen, B add a bookmark. Space is left alone when it is your push-to-talk key.
- People in the room are shown with a microphone that lights up while they talk.
- In full screen, chat and voice float over the picture as separate panels. They stay faint until the pointer is over them.
- **Bookmarks**: the bookmark button (faint until the pointer is over it) lists the video's bookmarks and adds one at the current time, with a note. The host can jump to a bookmark for everyone. Bookmarks are kept in a hidden file next to the video, named after it (`Movie.mkv` → `.Movie.bookmarks`; also marked hidden on Windows). Files does not list it.
- Voice uses your voice settings: push to talk or open microphone, chosen once. Everything is in one settings dialog: how you are heard, microphone, voice-activation level, speakers and push-to-talk key. There used to be two.
- Voice keeps itself in the room's channel. If it drops out, for example after the host leaves, it rejoins by itself.

## Android
- The app drawer's tab: only the tab itself is solid now. The strip to its left and right shows the page behind it.
- DNS troubleshooter: the certificate check failed with "Domain specific configurations require that hostname aware checkServerTrusted… is used". That came from the check, not the server, and is fixed. It also says whether the certificate is one of the cluster's own, which the app trusts.

## Not yet
- The Android media player is still the web interface inside the app, now under Activities. A native player is not part of this release.
- VPN away from home: not changed yet. The DNS troubleshooter tested the site's TCP port (47111), which answers. The VPN uses WireGuard on UDP 47112, which it does not test. This needs a look at the Cluster Master and the router, on the real hardware.
