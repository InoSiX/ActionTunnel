# Action Tunnel 0.7.9

## Fixes

**WebRTC: the screen ended at once on the PC, and the app froze**
- The PC now says why a screen ended, both in its tray notice and in the viewer's window. Before, it just said "Screen sharing has ended".
- The PC's capture program could start before the service had noted which Windows session it belonged to. When that happened, the service turned it away and the screen ended at once. The session is now noted before the program starts. A refusal is also written to the log.
- Inside the Windows app, the screen now arrives as pictures (JPEG) by default. With some graphics drivers, decoding the PC's video (H.264) froze the app's browser, and with it the whole app. Browsers still get video. A new **Picture** choice in the screen window's title bar picks Video or Pictures.
- When the screen is connected but no picture comes for 12 seconds, the window says so. It offers to retry with pictures, or to use Remote Desktop or VNC.
- A screen that is given up also ends on the PC straight away.

**Delete gave no answer when it failed** (Files and Disk usage)
- Files now tries every selected item. It lists those it could not delete, with the reason and what to do: in use by a program, no permission, already gone, read-only disk, or device offline.
- Disk usage shows the same explanation inside its window.

**The Transfers window had a large empty area**
It is now as tall as its transfers. If you resize it by hand, it keeps your size.

## New

**Watch together** (Tools › Media player; Android: More › Media player)
- **Create room** asks for a video or music file in a published folder. Browse into subfolders and pick it.
- *Watch together* in the media viewer's bar makes a room for the file on screen.
- Whoever creates the room is its host and plays, pauses and seeks for everyone. The others follow in step, within about a second and a half. They control only their own volume (and mute).
- If the host leaves, the next person in the room takes over. The host can also end the room for everyone.
- The room's window has its own chat channel, named after the file (for example `#watch-movie-night`). The channel exists only while someone is in the room. When the last person leaves, the channel and its lines are gone. IRC programs see it too.
- **Voice** in the window uses a channel of the same name on the cluster's Mumble server, also removed when empty. The voice controls are hold to talk and mute. A settings button offers push to talk or open mic, the push-to-talk key, and mic sensitivity.
- **Pop out** moves your seat into a window of its own, voice included. It is not a second seat in the room.
- On a phone (and in narrow windows), chat, voice and the people in the room wait behind a small **‹** tab at the side of the picture. Tap it to slide them out.

**Disk usage**
- Tools › Disk usage groups the published folders by device. Each device has its own bordered box, with the device's icon and name in the border.
- The usage view is a window with the usual title bar: pop out (where you were), maximise and close. Drag it by the title bar or resize it, and the treemap redraws to fit.
- Right-click (long press) › **Move to…**: pick a published folder and an optional subfolder. The item is copied, checked, then deleted here, with progress in Transfers.

**VNC connects by itself**
In the Windows app, *VNC › Connect* opens the VNC viewer installed on the PC: TightVNC, TigerVNC, RealVNC or UltraVNC, or any program set to open `vnc://` links. Without one, the address is shown with an *Open in my VNC viewer* link and the names of viewers that would open by themselves.

**Remote Desktop page**
The buttons line up in one column on the right, all the same size. Each has a fixed space for its small icon button (pop out, about). A PC with several screens lists them one under the other instead of wrapping.

**Transfers dock**
The path is on a line of its own, and it scrolls when it is too long.

**Android**
- Remote connections: the choices are plain **WebRTC**, **Microsoft Remote Desktop** and **VNC**.
- Remote control of the phone is on by default where Android allows it. If the app has been given permission to change secure settings (once, over adb: `adb shell pm grant app.actiontunnel android.permission.WRITE_SECURE_SETTINGS`), it turns on its own accessibility service when a screen is requested. Otherwise the request's buttons are **Turn on control** (which opens the accessibility settings), **Watch only** and **Decline**.
- VPN: **Diagnostics** and **DNS & certificate** are two buttons of the same size, side by side.
- DNS troubleshooter: **Copy** puts the whole result on the clipboard as text: findings, resolvers, connections, certificate, and what the phone saw.
