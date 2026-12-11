# Action Tunnel 0.9.0 (not released yet)

## Security
Fixes from a full review of the code (first drafts by Gemini, reviewed and tested before merging).

- **Windows app: only Action Tunnel's own page can use the app's Windows features.** The window that shows the web interface passes requests such as "open this file with a program", "move to the Recycle Bin" or "read the clipboard" to Windows. It now does that only for the Action Tunnel page on this PC (HTTPS, this PC's own port), and never for other pages such as a NAS's DSM window, which no longer gets the clipboard or these features at all.
- **Windows app: links that open outside the app are only web addresses.** A page could ask the app to open `file:`, network-share or search links; now only `http` and `https` links go to your browser (the same on Pi/Linux).
- **Windows and Pi/Linux apps: "Open in an app on this PC" starts only a video player.** Only players the app found itself or that you chose with Browse in its own file picker are started. A player you picked before this version needs to be chosen with Browse once more. The local addresses the player reads from expire after 6 hours unused, and are cleared when you sign out or quit.
- **Windows app: the PawnIO sensor-driver installer is checked before it starts.** It must come from PawnIO's GitHub releases and carry a valid digital signature; it is downloaded to a new private temporary folder each time.
- **Windows app: stricter certificate checks for this PC's own service.** The pinned certificate is accepted only for this PC's Action Tunnel port, not for other local ports.
- **Pi/Linux app: VNC and Remote Desktop open only local tunnel addresses** (127.0.0.1 and a port), so a crafted address cannot pass options to the viewer program.
- **Recovery card replacement requests are signed in full.** A request for a new recovery card (and its cancellation) made with a local recovery code was signed in a way that, with the usual device keys, covered only its first few bytes. Requests are now signed over all of their content. While any device in the cluster still runs 0.8.9 or older, the old form is still written and accepted so those devices keep understanding it (each use is logged). Once every device runs 0.9.0, the old form is refused.
- **Lockdown is enforced on more paths.** While the cluster is locked down, devices can no longer relay connections for each other through the Cluster Master, admit new devices, accept password-reset requests or send push alerts, and the router-page relay (web interfaces of other devices) stops. Remote shells close at once, and also when a Master Recovery starts.
- **Lockdown from the local network needs a recovery card.** Without a signed-in session, Lockdown can now only be started when a recovery card is set up (it is the only way to lift it). A signed-in master can still lock down as before.
- **Fewer chances to guess passwords.** Account requests and sign-in QR codes now count wrong attempts per address like password sign-in does, and Master Recovery checks the recovery phrase before the master password and counts wrong passwords too. Passwords are hashed without holding up the rest of the service, so a flood of requests no longer freezes it.
- **Mumble voice: names come from the signed-in account.** A voice app can no longer pick a display name that pretends to be someone else, or disconnect another person by using their name; reconnecting only replaces your own earlier connection.
- **Sign-in QR codes cannot be stretched past their end** by a phone sending a later end time.
- **Remote shells no longer write what you type to the audit log** (only that input was sent), and access is checked again on every read and write, so removing someone's permission ends their open shell.
- The list of web sign-ins (Admin) no longer shows the first characters of each sign-in token; ending a sign-in from that list works as before.
- The local recovery code file (recover-local.txt) is now readable only by the service's own account, and one code can no longer be used twice by two requests at the same moment.
- After a Master Recovery, the list of things to change by hand now says plainly that an external push server's key was not changed and has to be changed there.
- **Web interface: names, addresses and links from devices and settings can no longer inject code into the page.** Every link and picture address is checked (only web addresses, the app's own pages and pictures), and names and IDs are escaped everywhere they are shown. The page's security policy also forbids plug-ins and changing the page's base address.
- **OctoPrint webcam: only pictures and video streams are passed on** from the printer, never a page or script.
- **Web pages of other devices and add-ons open without access back to Action Tunnel's page** (new tabs and windows are cut off from it, and add-on pages other than DSM run in a sandbox). DSM and add-on windows no longer get to read the clipboard (pasting by hand still works).
- **The recovery phrase leaves the screen and memory sooner**: after copying it, printing the card or finishing a recovery, it is cleared from the page.
- **Shell history no longer keeps lines that look like they hold a password or token**, and keeps 50 lines instead of 100.
- **VPN clients can no longer reach services that only listen on the device itself** (127.0.0.1) or link-local addresses. Action Tunnel's own page over the VPN still works: it is reached on the device's network address.
- **Website Backup and the voice bridge cannot be pointed at the device's own internal services.** They refuse loopback, link-local (including cloud metadata) and multicast addresses, also after redirects. Sites and Mumble servers on your network and on the internet work as before.
- **Saved website copies cannot be used to read files outside the copy** (a crafted address with encoded backslashes), and they are not served during Lockdown.
- **File preview no longer works as a download for users without download permission.** Without it, only text and pictures can be previewed, and only their first 2 MB. Users who may download see no change.
- **Moving or copying files into a folder now checks that you may write there**, also when a transfer asks where a missing file went.
- **Synology DSM window: tighter checks.** The DSM sign-in shortcut is only accepted from the NAS itself, the sign-in cache also checks the browser's cookie, and the window talks to the agent only if the agent shows this NAS's own certificate. Very large DSM pages are refused instead of filling memory.
- **Damaged or huge pictures can no longer exhaust memory** when making thumbnails (over 100 megapixels is refused), and file indexes received from other devices are size-limited.
- **No more injection through names and settings:** chat (IRC) messages and channel names, e-mail alert sender and subject, storage connection fields (user, password, share), archive file names given to 7-Zip, Linux service and network adapter names, schedule and folder-sync IDs, and UPnP router answers are all checked or cleaned before use.
- **Archives built with the system's tar (zip/tar from Files) only contain the files you chose**, never folders that are excluded or hidden from you, and no links that point elsewhere.
- **The TURN relay used by remote desktop only relays to normal addresses**, and stops during Lockdown.
- **Push alerts to a gateway in your own cluster check the gateway's certificate.**
- Temporary files that hold passwords for cloud storage are created in Action Tunnel's own folder, readable only by the service.
- **Android app updates are checked before they install.** The app checks the release signature of the update information (Android 13 and newer; older Android still checks the checksum), and refuses a downloaded APK that is for another app, is not newer than the installed one, or is signed with a different certificate. Updating from a 0.8.8 server keeps working.
- **Android: signing out, switching cluster or a Lockdown closes the phone's local Remote Desktop and media tunnels**, and media links stop working after 6 hours without use.
- **Android: screen sharing turns on the control service only after you tap Allow**, and turns it back off afterwards if the app turned it on.
- **Android: Quick Settings tiles (VPN, Wake) ask you to unlock the phone first** when it is locked.
- **Android: confirmation with fingerprint or face falls back to the screen lock** when the sensor is unavailable, instead of letting the action through. Phones without any screen lock keep working as before.
- Android: app web pages can no longer open local files.

## Fixes
- **Android: the VPN stays off after you turn it off**; a network change could bring it back.
- Android: if Android's key store fails for a moment at start, saved clusters are kept (Retry, or Start over to pair again) instead of being erased.
- Android: large PDFs open page by page instead of running out of memory; chat attachments are sent without loading the whole file into memory; shared text over 256 KB shows a message.
- Android: fewer battery drains and leaks: screen sharing encodes only the frames it sends, screens stop refreshing in the background, voice no longer restarts audio after you leave, remote desktop ends the session on the PC when closed, and push reconnects reuse one connection pool.
- Android: downloads stop cleanly at Android 15's background time limit, phone backup stops when Android asks it to, and the app no longer crashes when Android refuses a background start at boot or when screen capture cannot start.
- Android: a request retried after signing in again keeps its headers and time limit.
- **UPnP port forwarding no longer drops a working mapping** when one renewal with the router fails.
- Folder size view (Usage): two views of the same folder with different exclusions no longer share one cached result.
- Deleting from the disk usage view checks the real location behind a linked folder before deleting.
- **"Keep this device awake while transfers and scheduled jobs run" can be turned off.** The switch always came back on and the device was kept awake regardless.
- A background notice (a power command that was cancelled) no longer closes a dialog you have open; it waits until you close it.
- Floating windows (DSM, add-ons, transfers, remote desktop) saved at a position outside a now smaller screen open back on screen.
- If the page cannot load your session at start, it shows a message with a Reload button instead of a blank page.
- Remote desktop (WebRTC) windows end the session on the device when closed, even while still connecting, and the gamepad check runs only while a gamepad is connected.
- Files: switching folders quickly no longer shows the listing of the folder you left.
- DSM window: DSM pages that use older request types and live connections now work through the relay.
- Opening a .torrent file that is damaged shows an error instead of freezing the page.
- **Updating or removing Action Tunnel on Windows closes the app gently first.** The installer used to end the tray app at once, which skips the app's orderly browser shutdown (the cause of a rare bluescreen, VIDEO_SCHEDULER_INTERNAL_ERROR). Now it asks the app to close, waits up to 10 seconds, and only then ends it. (From 0.9.0 on; an older app that does not understand the request is ended after the wait.)
- **Uninstalling only removes Action Tunnel's own folder**: it checks the folder really holds Action Tunnel before deleting it.
- **Media players can read the end of MP4 and MKV files** ("bytes=-N" ranges), so VLC and mpv open them faster and seek properly from "Open in an app on this PC".
- **Programs in folders with spaces** (such as C:\Program Files\…) start with the right arguments from the app, and Windows script errors with non-English characters show correctly.
