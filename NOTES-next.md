# Action Tunnel (next)

- Play Together moved from Tools to **Activities › Play Together**, next to Watch Together. It has a picker when the cluster has more than one Windows PC, and it remembers the last one. Old Tools links open the new place.
- USB over IP: webcams in the USB list now say they may only work at low resolution, and point to Camera in Voice.

- Action Tunnel VNC: after **Connect** the Windows app used to say only "Opening VNC to …" (it knows it started a viewer, not whether it connected). Now the page asks the Pi: **VNC connected to …** once the viewer has the screen, the reason when it got there and failed (for example the Pi can't see its screen), or, after 15 seconds with nothing arriving, the address to use in another viewer and **Choose VNC viewer…**. The Pi also logs each viewer that arrives.
- Windows app: a VNC server program (TigerVNC's winvnc4.exe, TightVNC's tvnserver.exe …) is never used as the VNC viewer. If one was saved with **Choose VNC viewer…**, it is forgotten and the installed viewer opens instead; choosing one now says it is a server. Before, Connect started the server, said "Opening VNC to …" and nothing appeared.
- USB over IP: a **Windows** PC could never use a device plugged in somewhere else. It waited for its own USB program before passing on the other PC's answer, so the program waited for ever and the device stayed plugged in, unused, on the first PC.

## Phone screen sound
- Opening a phone's screen from a PC or a browser now plays what the phone plays (videos, games, music), with the same speaker button, volume and "Play the phone's sound here" switch as a PC's screen. Calls, and apps that forbid it, stay silent, as Android decides; Action Tunnel's own sound is never sent. Needs the microphone allowed for Action Tunnel on the phone (Android asks it for sound capture), and both the phone app and the device holding the session updated.

## Task Manager, Startup apps and Services
- On a wide window each process has **Restart**, **End task**, **End tree** and **Priority** buttons and no ⋯ menu. Narrower screens keep the menu.
- Process rows are all the same height; a long name ends in "…" (hover to see it).
- **Startup apps** on a Raspberry Pi or other Linux device is no longer empty: services, desktop autostart entries, desktop session lines, crontab `@reboot` lines and `/etc/rc.local` (shown only). **Show Raspberry Pi OS services** (off) adds what came with the system.
- **Show Windows services** (off) on Startup apps and on Services adds Windows' own (Microsoft) services. Added services are always shown, on Startup apps too.
- Fixed: a switched-off Startup folder entry showed as On after reloading.
