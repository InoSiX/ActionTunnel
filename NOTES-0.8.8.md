# Action Tunnel 0.8.8

## A desktop app for Raspberry Pi and Linux
- **Action Tunnel has an app on the Pi and Linux desktop**, like the Windows app: Menu › Internet › **Action Tunnel** opens it in a window of its own. It has a tray icon (Open Action Tunnel, Open in my browser, Show setup code, Restart Action Tunnel, Start at sign-in, Start minimised to the tray), starts at sign-in in the tray, and closing the window keeps it in the tray. Before, the `.deb` installed only the background service, with nothing in the menu, so after installing it looked as if nothing had happened.
- It works like the Windows app: pop-out windows (Monitor, Voice, Chat…) open as windows of their own, can stay on top and be see-through; DSM and addon pages open in their own windows; copy and paste go through the system clipboard; "Move from this computer" puts the originals in the Trash; Files › Open in an app on this PC plays a video in VLC, mpv, Celluloid or another player, with seeking; VNC and Remote Desktop open in Remmina, FreeRDP or a VNC viewer when one is installed; downloads go to the Downloads folder.
- It connects only to this device's own service, by the certificate the service publishes in `/run/actiontunnel/cert-fingerprint` (readable by everyone, writable only by root), as the Windows app does through the registry.
- It uses the system's GTK and WebKitGTK (`gir1.2-webkit2-4.1`). Raspberry Pi OS with desktop has GTK; if WebKitGTK is missing, the app asks once to install it (about 50 MB, administrator password) and meanwhile opens the web interface in the browser. A Pi or server with no desktop is unchanged: the package installs nothing extra.
- HEVC (H.265) videos need `gstreamer1.0-libav`; the player says so when a video has sound but no picture.

## Full screen in the media player and remote screens
- **Full screen covers the whole screen again**, in the Windows app and the Pi/Linux app, for the media player (Watch Together and Files' viewer) and the WebRTC remote screen. Windows now tells the taskbar the window is full screen (as browsers do) so the taskbar no longer stays over the picture, the window loses its rounded corners while full screen, and a window that was maximised first still ends up covering its monitor. The Pi/Linux app makes the window itself full screen when the page asks.
- **An Exit Fullscreen button** sits at the far left of the picture while full screen: small and see-through, solid when the pointer is over it. It always works, even on a remote screen where Esc goes to the remote PC (Keyboard Lock).

## Monitor tiles fit every size
- **More tiles can be resized**, and each lays itself out for the size it is given: the Fan tile works as 1×1 or 2×1 (fan and RPM side by side), the Clock goes from 1×1 to 4×2 with the time growing to fill it and the date shortening on small tiles, and the Performance dashboard comes as low as 3×2 (rings beside the graphs on wide, low tiles). Network speed, Up for, Single sensor, Hottest sensor, the rings and gauges, Minimal bars, CPU core grid (cells stay close to square), History chart, Quick actions, Note, To-do list, the Top apps tiles, CPU, Memory, Fans, GPU and the phone tiles got more sizes too. Memory, Battery, Storage and Phone memory at one square high show the value and its bar on one line.
- **No more scroll bars that do not scroll**: tiles that show a fixed set of values (Clock, Performance dashboard, Fan, gauges, rings and the like) scale their content to the tile instead, and a list gets a scroll bar only when it really overflows. The CPU tile's per-core bars no longer push a sideways scroll bar on 2-square-wide tiles.
- The Size menu lists sizes smallest first and marks the default; "Next size" steps through them in that order.

## Fixes
- The media player's play/pause button now shows what the video is really doing. It used to show Pause when a video opened but did not start (for example on the Pi), and stayed wrong until the video was played or paused.
