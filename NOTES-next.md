# Next release

## USB over IP
- Nothing is ever plugged in by itself. Opening a remote screen, Remote Desktop or VNC window no longer plugs in the devices used last time, so this computer's mouse no longer moves to the other one without a click. The "Plug the same ones in next time" option is gone.
## Pop-out windows
- Windows app: pop-out windows can be resized from any edge or corner again, with larger corner areas. The window now follows the pointer itself.
- A remote screen's connection figures sit just right of the window title (the VNC screen's too).
- The remote screen's pull-down tab is bigger: in full screen on PC and web, and on Android.
- The remote screen's monitor selector follows monitors turning on or off, without a reconnect.
- Windows app and web: **Ctrl+Alt+Right** goes to the next screen (not "All"). Change it or turn it off in the screen's connection settings.
- Android: changing screens is near instant, as in the Windows app: the other screens stay connected and held.
- Android: the connection settings have a **Mouse** choice: **Pointer** (the mouse jumps to your finger, as before) or **Trackpad**.
- Viewing a file (Windows, Linux and web): the previous and next arrows, with the file's number between them, are in the middle of the title bar, and Watch together and Download sit beside the settings button. The row under the picture is gone.
- Windows app: picture in picture turns the window itself into a small one on top of the others, titled with the media's name (it scrolls when too long) instead of localhost and the port. The restore button or a double-click on the title brings it back.
## Watching a shared screen
- The bars over a shared screen hide when you stop moving the pointer (3 s on PC and web, 5 s on Android) and come back on a move or a tap.
- Windows app: in a popped-out screen, mute, volume and the connection figures are in the title bar.
- Android full screen: mute and the connection figures are in the top bar.
- Android: the "Share your screen" choices scroll in landscape.
- Android: the Voice page scrolls in landscape instead of squashing the buttons.
- Voice: the 20-minute quiet cut-off no longer ends a screen or camera share that someone is watching.
# Action Tunnel next

## Android video player
- The title and controls lie over the video, upright and in full screen, so showing them no longer shrinks the picture. They hide after 5 seconds without a touch while it plays; tap to bring them back. They stay while paused, and for music.

## Share picker (voice and Play Together)

- The Windows app has its own picker: Windows and Screens tabs with small previews. Ctrl+click shares two side-by-side screens together.
- Video options in the dialog; shares start at H.265 (H.264 where a viewer cannot play it), Smooth, 60 fps.
- While sharing, "Share settings" on this computer changes screen or window, size, frame rate, mode, video and sound without viewers reloading.
- Play Together: the room window uses the same picker and picture settings. A change of video reaches people who join afterwards; two screens are sent to guests as H.264.
- A plain browser still shows its own screen picker.

## One video codec, and changing it without reconnecting

- Remote screen: changing between H.264 and H.265 (Smooth or Eco) no longer reconnects. The picture pauses for a moment. AV1, VP9, VP8, JPEG and a phone's screen still reconnect.
- Play Together: "Use one video codec for everyone" (on to start with). H.265 while every guest can play it; everyone changes to H.264 while one who cannot is in. Off, each guest gets the best their browser plays. The host's video choice now reaches connected guests at once.
- Voice screen share: the same checkbox in the share dialog and share settings. Off, when only some viewers play H.265 the sharing device sends H.264 and H.265 together (more graphics load and upload). Not with Android's Classic 15.
## Wake-up warnings

- A phone that sends the wake packet itself now tells the cluster, so the woken PC no longer warns about it.
- The warning shows what Windows' `powercfg /lastwake` reported.
- Every wake-up warning links to the list of tasks and services that can wake the PC.
- Android: the Synology NAS addon screen is redesigned. Wake, Sleep, Restart and Shut down sit together with same-size buttons; running and stopped apps have their own roll-up boxes with CPU, RAM and disk per app; Remove is gone from the phone. Sleep now opens the drive sleep setting (it failed with "unknown action" before), and a 2-step code can be entered on the phone.
- Home tiles and the Monitor Wake on LAN widget offer Sleep while the device is awake.
## Android: OctoPrint screen

- Camera under the title bar, edge to edge, when the printer has one.
- Only the buttons that fit the printer's state, all one size; print files roll up. G-code upload from the phone works.
- With PSU Control on OctoPrint, printer power is one icon in the title bar (green on, red off).
- Android, ASUS router addon: full screen with Router Page in the title bar; Connected devices rolled up.
- ASUS router addon: what each device used in the last 24 hours, and per program (needs the router's Traffic Analyzer on; not yet checked against a real router).
## Smooth and Eco mean the same everywhere

- Smooth: steady at the chosen frame rate. Eco: sends only when the screen changes, up to 30 fps. Labels only; saved choices behave as before.
- Android remote screen, Frame rate: "Smooth · 60 fps", "Smooth · 30 fps" (was Eco), "Eco · up to 30 fps" (was Data saver), "Smooth · by quality". The Picture list no longer says Smooth.
- Phone screen and Voice share: "Smooth 60" is now "60 fps", because a phone slows down on a still screen.
- Action Tunnel VNC: "Smooth" and "Eco" are now "Up to 30 fps" and "Up to 10 fps", because both send only changes.
