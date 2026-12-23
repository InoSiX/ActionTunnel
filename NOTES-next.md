# Action Tunnel (next)


## Website backup

- Saved copies: clicking a link to a page that was not saved now does nothing (no white screen, no way out to the live site). The viewer's Back button works again.
- Saved copies open with the generic HTML5 video player by default, and its buttons can no longer be hidden by the saved site's styles.
- A page saved as the browser drew it (after a check) no longer shows everything twice: its own scripts are off in the copy.
- Video links show a picture again: lazy-loaded thumbnails are saved, and a preview without one shows its first frame.
- A backup now asks you when a page has an age or "are you human" question over it, or sends you to a sign-in page, instead of saving it that way.
- The download browser closes its tabs before it closes, as soon as the pages are captured.

## Video bookmarks: loops

- A bookmark can have an end: press "Set end" at the moment it should end, or type it under Edit.
- A bookmark with an end has a Loop box. Ticked loops play in order, earliest first, then start over. In a room only the host's ticks move the playback.
- The bookmarks list (web, Windows, Linux, DSM) no longer blocks the video: drag it by its title; it is see-through while the pointer is elsewhere.
- Android has the end times and Loop boxes; its list stays a normal dialog.

## Play Together

## File Drop
- Send Files now picks from a one-pane file browser like the Files tab, with the chosen files listed beside it (thumbnail, name, where it is). Selections are kept from folder to folder.
- Files: select one or more files or folders in a published folder, right-click, **Create Send Link**. The File Drop dialog opens with them already chosen.

## VNC viewer: pointer, monitors and sound
- The mouse pointer is always visible in the built-in VNC viewer, also in full screen.
- With Action Tunnel VNC on a Windows PC with several monitors, buttons in the viewer show one monitor or all of them over the same connection. Only the monitor shown is captured.
- The built-in VNC viewer plays the sound of a Windows PC (speaker button and volume). VNC itself carries no sound, so it comes over the remote screen's connection.

## Play Together
- **Play Together guest page**: one real controller no longer turns into four. Only the first controller is sent by itself (on the PC that shares, the browser saw each virtual copy as a new controller and sent that too); any other has a **Use too** button.
- Play Together: the controller preview is drawn as an Xbox controller (also on USB over IP), with **Configure buttons**, and a **Keep sending when not focused** switch (on by default).
- Play Together: full screen has a pull-down tab at the top (Exit full screen, sound, Leave), Escape also leaves it, and "Connected, waiting for the picture" no longer stays over the picture.

## Cluster
- New **Cluster** tab (Network & Apps). Local Network Discovery moved there from Tools, with its sections rolled up when you open it.
- **Cluster › Duplicate files** checks every device of the cluster.
- **Tools › Duplicate files** checks only the chosen device, with a note that links to the whole-cluster check (it glows for 5 seconds when you arrive).
