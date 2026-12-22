# Action Tunnel (next)

- H.265 now works in the Windows app for a PC's screen and a phone's screen: turn on **Graphics card decodes video** in the remote screen's gear menu, then pick an H.265 choice. The app's browser crashes on H.265 sent the usual way, so the picture comes over a data connection and the app decodes it itself. Both ends need this version. **All screens** shows pictures (JPEG) when H.265 is picked.
- Play Together moved from Tools to **Activities › Play Together**, next to Watch Together. It has a picker when the cluster has more than one Windows PC, and it remembers the last one. Old Tools links open the new place.
- USB over IP: webcams in the USB list now say they may only work at low resolution, and point to Camera in Voice.

- Action Tunnel VNC: after **Connect** the Windows app used to say only "Opening VNC to …" (it knows it started a viewer, not whether it connected). Now the page asks the Pi: **VNC connected to …** once the viewer has the screen, the reason when it got there and failed (for example the Pi can't see its screen), or, after 15 seconds with nothing arriving, the address to use in another viewer and **Choose VNC viewer…**. The Pi also logs each viewer that arrives.
- Windows app: a VNC server program (TigerVNC's winvnc4.exe, TightVNC's tvnserver.exe …) is never used as the VNC viewer. If one was saved with **Choose VNC viewer…**, it is forgotten and the installed viewer opens instead; choosing one now says it is a server. Before, Connect started the server, said "Opening VNC to …" and nothing appeared.
- USB over IP: a **Windows** PC could never use a device plugged in somewhere else. It waited for its own USB program before passing on the other PC's answer, so the program waited for ever and the device stayed plugged in, unused, on the first PC.

## Phone screen sound
- Opening a phone's screen from a PC or a browser now plays what the phone plays (videos, games, music), with the same speaker button, volume and "Play the phone's sound here" switch as a PC's screen. Calls, and apps that forbid it, stay silent, as Android decides; Action Tunnel's own sound is never sent. Needs the microphone allowed for Action Tunnel on the phone (Android asks it for sound capture), and both the phone app and the device holding the session updated.
