# Action Tunnel (next)

- Watch Together guest links on iPhone and other phones: fixed guests being thrown out of the room after a short drop, the picture staying black after getting back in, and a slow video restarting over and over instead of playing. Videos kept on a NAS share or cloud storage now answer the way iPhones ask for them. The guest page reports playback trouble into the device's log.
- Tools > Shell: Ctrl+V, Shift+Insert and right-click now paste into the terminal (before, only
  Ctrl+Shift+V did). Right-click copies instead when text is selected.
- USB over IP: a shared mouse or keyboard shows a see-through bar with Disconnect; Ctrl+Alt+Shift+U (also on the shared keyboard itself) unplugs it on both ends.
- USB over IP on Windows: fixed usbip-win2 retrying dropped or failed connections in the background (devices flickering in the USBip app), and unplug now only detaches its own port.
- usbip-win2 installs without a desktop shortcut.

- Remote Desktop and VNC from a browser: a computer that is in the cluster but showing another device's web page is no longer told it "is not on a device in the cluster". The message says which device served the page and has a button that opens this computer's own Action Tunnel page, where the connection can start.
- VNC from the Windows app: the "VNC to …" window no longer appears after the viewer has connected to a Raspberry Pi still on 1.0.4.
- VNC in the browser: in the Windows app and any browser, VNC (from the VNC **Connect** button or Remote desktop) now opens a screen inside the page, with nothing to install and no need for the computer's own page. It has Full screen, Ctrl+Alt+Del, a keyboard button for phones, Smooth / Eco for Raspberry Pis, and asks for a password where the VNC server wants one. **My VNC viewer** (in the Windows app and on a computer's own page) opens your installed viewer as before.
- Windows PCs have Action Tunnel VNC built in too, so TightVNC is not needed. It shows every monitor, follows the sign-in screen and UAC prompts, and takes Ctrl+Alt+Del. Where no VNC server is installed it is on; where TightVNC (or another) is installed, that one keeps answering until you pick **Action Tunnel VNC** from the (i) next to VNC.

- Remote screen: saving a folder the PC sends no longer goes round between choosing a folder and Save. The Windows app uses Windows' own folder window, the folders are recreated as on the PC, and a file this computer will not take is named instead of starting over.
- Remote screen: the file drop tab on the PC is just the upload icon, and it is headed "Transfer to host".

## Remote Desktop page and Voice webcam label

- Remote Desktop: the buttons are back in line (a leftover merge conflict in the page's styles had broken them in 1.0.5): each (i) is left of its buttons, buttons stretch evenly and a PC's screens share one row. Screens are shown as monitors, not the heartbeat line.
- Voice: a shared webcam is labelled "webcam" ("Webcam" mark, "name's webcam") instead of "screen", and has no screen-sound buttons. Needs the Cluster Master and the sharer's device updated.
- USB over IP: when the other device cannot plug a shared device in (for example a program here has it open), Use there now says so instead of reporting success.
- Xbox controllers plugged in to a Windows PC: "Use there" in the Windows app sends them as a virtual Xbox 360 controller (read with XInput, so they work with the window in the background; "Keep sending when not focused" switch). The remote screen no longer sends the same controller a second time.
- Controller links and the app show a drawing of the controller with the pressed buttons lit, and let you rearrange the buttons. The "keep this page in front" warning stands out.
- USB over IP lists show drives, controllers and other input, security keys, card readers and dongles; everything else is under "More devices".
- Action Tunnel VNC on Windows takes the screen with Desktop Duplication (as the remote screen does), so Smooth holds its rate on large and multiple monitors. It falls back to the slower GDI copy where that is not possible (a rotated monitor).
- Files: folders are spaced further apart and no longer stretch across the whole column, so there is more empty space to drop files into the folder you are looking at.

## Android Watch Together

- The room's player controls no longer pile up on a phone held upright (the time was shown one character per line). The time has its own line; the volume slider shows only on wide screens (use the phone's volume keys or Mute).
- The room has an Invite button: guest links with a QR code, Share and Copy, who is in by each link, Remove and End link, and the zero-account tunnel choice.

## File Drop

- Send: pick from the published folders of every device, not only the Cluster Master's drives (another device has to be on, and updated, while the guest downloads).
- A tunnel Send link now closes 2 minutes after everything was sent even if the guest page never confirms it.
- The upload page warns that the link closes after sending, and no longer offers to pick more files once it has closed.

## Voice on phones: stays connected in the background

- Phone browsers: while in voice (guest page or signed in), the microphone is kept ready so the page stays connected when you switch apps or turn the screen off. Nothing is sent unless you talk. "Stay connected when you leave this page" in voice settings turns it off. Not used in Watch Together.
- Coming back checks the connection and rejoins at once if the phone cut it; a guest page the phone reloaded joins again by itself (invite links).
- Signed-in voice keeps retrying after a failed reconnect.

## Voice cameras on phones
- iPhone (and Android browser) camera pictures now turn with the phone: they were reaching viewers sideways.
- On phones and tablets, Camera starts at once. The list of lenses is gone (picking from it did not connect on iPhone); "Switch camera" in the preview changes front and back.
- The Android app can share its camera in Voice (front or back, portrait or landscape). It stops when you leave the app or lock the phone.

## Guest links and pages
- Invite dialogs (voice, chat, Watch Together) start at the cluster's zero-account tunnel setting; before, "Off" in the dialog overrode it.
- A voice link made with a tunnel no longer dies after a minute when the setting is off; unlimited voice links can create accounts and sign in through the tunnel.
- cloudflared is downloaded before the 25 s tunnel wait, and api.trycloudflare.com in its errors is not taken for the tunnel's address.
- A tunnel that does not start is said plainly above the direct link.
- Pages opened from sent links show the activity name, not Action Tunnel; the top voice room is "Lobby".
- Voice guest page fits phone screens.

## Voice and Watch Together chat

- Web addresses in chat are links that open in your browser: IRC chat, voice chat and Watch Together, in the apps, on the web and on the guest pages.
- The master and accounts that manage users can delete a message in voice chat and in a Watch Together room's chat (the bin next to it; on Android, hold the message). It goes from everyone's screen, guests included.
- Watch Together: your own name now lights up in "In the room" while you talk.

## Sharing a phone's screen
- **Sharper picture** for the same data: the phone now sends H.264 in the High profile (Constrained High) where its encoder has it, in Remote Desktop and in Voice.
- A **still screen** sends almost nothing: the last picture is repeated a few times so it sharpens, then once a second. Before, it was sent 55 times a second (about 2 Mbit/s).
- Voice: a new choice, **Fast capture · Full size 60**, shares at the screen's full resolution. In Remote Desktop, the **High** picture quality already does.
- Remote Desktop: **H.265 · Smooth** is now the picture you start with, for a PC or a phone, where the other end can encode it and yours can play it (browser and Windows app). A choice made before is kept. The Windows app started a PC on JPEG pictures before.
- Android app: H.265 is greyed out when viewing a PC. It showed a black screen there.
- Update the phone app and the device that shows the picture together.

## Remote screen viewer
- **Picture size** choices: fit, stretch or zoom to fill (the browser and Windows app also keep "Original size", still the default). Scaled on the device you watch from. In the gear menu (Android: Connection settings).
- **Full screen** (browser and Windows app): a small tab at the top centre opens a drawer with **Exit full screen**, **Universal clipboard** (opens on the device you watch from), the picture size, and the USB over IP devices in use on that PC, each with Disconnect.
- Firefox: H.265 now says why it is greyed. Firefox cannot receive H.265 in a remote screen.


## Remote screen sound while the TV is off

- A PC on a TV or AV receiver gave no remote sound while the TV was off. With VB-CABLE (a virtual speaker, from vb-audio.com) installed, Action Tunnel now makes it the default output while someone listens, plays the sound on the old output too, and puts the old default back afterwards.
- Without VB-CABLE nothing changes. It appears in the device's program list with how to install it.
- While listening, the PC's own speakers get stereo (no surround or Dolby passthrough).


## HTTPS at home

- Typing an `http://` address for an Action Tunnel page now redirects to `https://` instead of showing an error.
- Browser links and QR codes (site address, sign-in, Deploy On) give your trusted internet name first when it answers from home, so they open without a certificate warning.
