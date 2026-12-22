# Action Tunnel (next)

- Website backups now **block ads and trackers** with [EasyList](https://easylist.to): they are not downloaded, the backup's browser does not load them, and saved pages hide the empty ad boxes. The device doing the backup fetches the list the first time and checks for a newer one every day. At the top of **Website backup**: turn filters off or on (on to start with), **Update lists**, and **Add filter list** for your own list (an address, a file or pasted rules; it is checked to be in Adblock Plus format). Each website also has its own **Block ads and trackers** box.
- Remote screen: **VP9, VP8 and AV1** encoded on the PC's processor now cost it less, and VP9 at 60 answers much sooner; **VP9 at 30** (up to 1920x1080) uses about a quarter less.
- H.265 now works in the Windows app for a PC's screen and a phone's screen: turn on **Graphics card decodes video** in the remote screen's gear menu, then pick **H.265 · Smooth** (60) or **H.265 · Eco** (30). H.265 sends a picture only when the screen changes; **H.264 Eco** now repeats it a few times after a change, so a key press no longer waits half a second to show. H.265 is greyed out, with the reason, wherever it can't run (including a phone with no H.265 encoder); in the Windows app a **(?)** button says what H.265 gains and how to turn it on. The app's browser crashes on H.265 sent the usual way, so the picture comes over a data connection and the app decodes it itself. Both ends need this version. **All screens** shows pictures (JPEG) when H.265 is picked.
- Play Together moved from Tools to **Activities › Play Together**, next to Watch Together. It has a picker when the cluster has more than one Windows PC, and it remembers the last one. Old Tools links open the new place.
- USB over IP: webcams in the USB list now say they may only work at low resolution, and point to Camera in Voice.

- Action Tunnel VNC: after **Connect** the Windows app used to say only "Opening VNC to …" (it knows it started a viewer, not whether it connected). Now the page asks the Pi: **VNC connected to …** once the viewer has the screen, the reason when it got there and failed (for example the Pi can't see its screen), or, after 15 seconds with nothing arriving, the address to use in another viewer and **Choose VNC viewer…**. The Pi also logs each viewer that arrives.
- Windows app: a VNC server program (TigerVNC's winvnc4.exe, TightVNC's tvnserver.exe …) is never used as the VNC viewer. If one was saved with **Choose VNC viewer…**, it is forgotten and the installed viewer opens instead; choosing one now says it is a server. Before, Connect started the server, said "Opening VNC to …" and nothing appeared.
- USB over IP: a **Windows** PC could never use a device plugged in somewhere else. It waited for its own USB program before passing on the other PC's answer, so the program waited for ever and the device stayed plugged in, unused, on the first PC.

## Wake-ups by a scheduled task
- When a PC was woken by a scheduled task or wake timer, the message now has a **Change or disable wake tasks** link: on the Home banner, in Power history and in Notifications (the phone app lists the tasks right there). Clicking the Windows notification on that PC opens the same page.

## Phone screen sound
- Opening a phone's screen from a PC or a browser now plays what the phone plays (videos, games, music), with the same speaker button, volume and "Play the phone's sound here" switch as a PC's screen. Calls, and apps that forbid it, stay silent, as Android decides; Action Tunnel's own sound is never sent. Needs the microphone allowed for Action Tunnel on the phone (Android asks it for sound capture), and both the phone app and the device holding the session updated.

## Task Manager, Startup apps and Services
- On a wide window each process has **Restart**, **End task**, **End tree** and **Priority** buttons and no ⋯ menu. Narrower screens keep the menu.
- Process rows are all the same height; a long name ends in "…" (hover to see it).
- **Startup apps** on a Raspberry Pi or other Linux device is no longer empty: services, desktop autostart entries, desktop session lines, crontab `@reboot` lines and `/etc/rc.local` (shown only). **Show Raspberry Pi OS services** (off) adds what came with the system.
- **Show Windows services** (off) on Startup apps and on Services adds Windows' own (Microsoft) services. Added services are always shown, on Startup apps too.
- Fixed: a switched-off Startup folder entry showed as On after reloading.

## Buttons that ran off the window
- **Voice** in its own window: buttons now move to a second line in a narrow window instead of being cut off.
- **Watch Together**: the player bar does the same, so Invite, Settings and Full screen stay on screen.

## Files
- **Hide NAS system folders** is only shown while a NAS (a Synology or network storage) is being browsed: the source or the destination. Folders starting with "@" are only hidden on a NAS, so on a PC or a phone they are always listed.

## Local Network Discovery
- Devices shown in Windows' Network view: **Device webpage** now opens a details page with the device's own IP and MAC address, maker, model and a link to its web page. Windows' properties take **MAC address** and **IP address** from the Cluster Master, which serves the entry; an announcement can't change that. **Serial number** now holds the device's real MAC (computers showed a made-up ID, and Action Tunnel's version as firmware).
- The Cluster Master asks each device who made it and which model it is (UPnP, mDNS, its web page, the Shelly, WLED and Roku status addresses). A chip maker such as Espressif is shown as the chip, not as the manufacturer. An unknown maker says **Unknown**, no longer "Action Tunnel".
- **Manufacturer webpage** links to the maker's site (the device's own link, or a built-in list; nothing is looked up online). **Model webpage** and **Model number** are filled only when the device names them; without a model number Windows shows the IP address there, as before.
- Web pages are also found on ports 8080, 8123, 8000, 8443, 5000, 5001, 81, 8888, 9000 and 3000.
- **Edit details** on a device corrects its manufacturer, model or web page. The device list shows them too.

## Voice: removing someone is shown to everyone
- Removing someone from voice now tells everyone who was removed, by whom and the reason. Before, the Windows, Linux, DSM and web apps only said they "left", and Android put the line in the Chat tab without any sign. The removed person is told too, and is no longer brought back by a Watch Together room. Guests who leave because their link ended are shown that reason.
