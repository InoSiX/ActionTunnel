# Action Tunnel 1.0.9

## A device that was cut off says so
- A device the rest of the cluster refuses (removed, or revoked by a Master Recovery, while it was off) no longer shows its old copy as if nothing happened. **Home** says what happened, what each device answered, when it last synced and what is paused, with **Ask to rejoin**, **Download logs**, **Check for updates** and **Leave**. **View old copy** shows the old pages, greyed.
- While it is refused it runs no VPN, voice, chat, File Drop or front door, asks the router for no ports and never takes the Cluster Master role. Nothing is erased, and it starts held back after a restart too.
- A revoked device now learns of the revocation however long it was away: it checks the order against the recovery key it already has, locks itself, and shows what is closed, what is still yours and **Ask to rejoin**.
- **Admin › Devices** lists removed or revoked devices that are still trying to connect, with version, address and last attempt, and sends a notification.
- Cut-off devices no longer show as "Asleep".

## Phones
- The sign-in screen says by itself that the phone was revoked or removed, without a password being tried, with **Pair again**; its saved sign-in is dropped and the VPN switched off.
- The app prefers a device that is not cut off, and warns when the one it talks to is.

- When the app can't reach the cluster it says the screen shows old data, and from when, with **Retry**.
- A sleeping device's tile says so when your account can't wake it, instead of showing a Wake button that does nothing.
- The phone notifies you once when a newer app is available, whatever your role (with push alerts on).

## Voice screen share
- Computers get **Quality** (Low, Medium, High) and **Frames per second** for what they share, in Voice settings. Low is 1280 pixels wide, Medium 1920 (as before), High 2560 at 30 frames a second. For games, pick 30 frames a second or more. A browser share changes at once; the Windows app's Native GPU capture at the next share.
- Screen sharing in Voice uses **H.265** by itself while everyone watching can play it (less upload for the same picture) and goes back to H.264 the moment someone who cannot joins, without anyone reconnecting. It needs a sharer whose browser, PC or phone can encode H.265.
- A shared screen shows the same figures as the remote screen, for the sharer and every viewer: codec, size, frames a second (shown and sent), data rate and what is holding it back.

## Roles
- The role shown as "Member (family)" is now just **Member**.
- Device permissions (wake, files, monitoring, processes, services, power) can be limited to chosen devices, including ones a role includes. Devices added later are not in a chosen list.
- Android: waking asks the cluster before the phone sends its own wake packet, so a permission just taken away applies even if the screen is out of date. With no answer from the cluster, the last saved permissions decide.

## Older versions
- A device still on 1.0.3 or earlier shows no warning of its own: update it first. A revoked one locks itself as soon as the other devices run this version.

## USB over IP
- **Webcams shared from a Windows PC now work.** usbipd-win 5.3.0 has a fault with them; Action Tunnel carries a fixed copy and puts it in place by itself when no shared device is in use (the original stays beside it as `usbipd.exe.original`). A newer usbipd-win is left as it is.
- A controller the Windows app sends as a virtual Xbox 360 controller now shows as **Plugged in** in every device list (remote screen windows, Tools, phones), with **Unplug**. Before, the list still offered to plug it in.
- The full screen drawer lists virtual controllers in use on the PC.

## Watch Together and Play Together guest pages
- The two pages opened from an invite link now put shared things in the same place: **Leave** top right; **Mute** and **Full screen** under the picture; **Voice** at the top of the side column (same width, same buttons); the join and "you left" cards look and sit the same.
- Play Together: there is now a volume slider like Watch Together's, "Sound on/off" now reads **Mute/Unmute**, and the "you left" card has **Join again**.
- Android app, Watch Together room: a phone held upright now has the volume slider too (on the line with the time).
- Play Together room window: a **Sound** list picks what guests hear: automatic, everything on the PC, one program only, or nothing. It can be changed while people play.
- Voice screen share in the Windows app: the app now captures the sound itself and leaves Action Tunnel out, so viewers' voices no longer come back to them. A **Sound** list (at the start and while sharing) can send one program only, or nothing. The Native GPU share now has sound too. Sound played inside Action Tunnel is not part of a share.
- Remote screen sound also leaves Action Tunnel's own sound (the voice chat) out.
- Android app, Files video and music player: a mute button and a volume slider.
- Android app, Files video and music player, now with the controls of the web and desktop player: 10 seconds back and forward, speed, bookmarks and loops, picture in picture, and full screen with controls that hide while it plays.
- Android app, bookmarks in Watch Together rooms can now be edited and deleted.

## Window tabs
- A tab of one window that drew nothing ("No picture") now shows that part of the screen instead, and a minimized or closed window is named as such.

## All screens
- **All** in the remote screen now captures and encodes on the graphics card like a single screen, with H.264 and H.265, when every screen runs from the same card and none is rotated. Otherwise it works as before.
- In a browser or the Windows app, each screen in **All** now gets the full Quality width. H.264 stops at 4096 wide, so the viewer changes to H.265 for All when both ends have it and says why; otherwise it says how wide All is sent and why.

## Controllers over USB
- The remote screen and VNC title bars get a **Controller** button while a controller is connected to that PC. It opens the controller popup again (for a raw USB controller, the USB list).
- The controller popup has a **Pop out** button that opens it in a window of its own (Windows app).
- A **USB over IP** dock sits at the bottom of Action Tunnel while something is connected to or from this device, or that you plugged in from here, with **Unplug**. On phones it sits above the navigation.

## Play Together: keyboard, and saved controller layouts
- A guest can tick **Play with the keyboard, as an Xbox controller**. Their keys move their own virtual controller; no keystroke reaches the host PC. WASD is the left stick, IJKL the right stick, arrows the D-pad, Space A, C B, R X, F Y, Q/E the bumpers, U/O the triggers, Enter Menu, Backspace View. **Change the keys** remaps them.
- The button layout and keys are remembered in the browser. **Export layout** and **Import layout** carry them to another browser or Action Tunnel address (also on the USB guest page and the controller popup).

## Remote screen on Android
- A **screen selector** is in the title bar when the PC has more than one screen: a button for each, and **All**. It switches without reconnecting (H.265 reconnects).
- The title bar now lies over the picture instead of pushing it down, and the remote screen is always full screen (swipe from an edge for the phone's own bars). The tab under the bar rolls it up and down; a touch on the picture while it is open only rolls it up. The **Screen** drop-down in Connection settings is gone.
