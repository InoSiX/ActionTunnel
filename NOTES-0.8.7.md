# Action Tunnel 0.8.7

## Device type
- **Every device has a type: NAS, server, desktop or laptop.** It is detected (a Synology is always a NAS; a device counts as a laptop only when its firmware says portable *and* it has a battery; anything else is a desktop) and can be set by hand on each device in Settings › Connection › Device type, which always wins. 0.8.6 trusted the firmware alone, and a Synology whose board reports "Notebook" (chassis type 10) was treated as a laptop: it lost the Cluster Master role to a desktop and never took it back.
- Among the devices not placed in the relay order by hand, a NAS or server now comes before a desktop, and a laptop last.
- The Cluster Master lists show each device's type next to its name.

## Why the Cluster Master was not handed back
- **The apps say it.** While the preferred Cluster Master is not holding the role, a banner (web, Windows app, Android) and Settings › Connection › The whole cluster say which device holds it, since when, why, and what to do: it counts as a laptop, it has not applied the latest Master Recovery, calls to it fail, or it is back and inside the minute before it takes over.
- **An alert, "Cluster Master not handed back"**, from the device holding the role once this has lasted three minutes for a reason other than the preferred device being off. Once per reason.
- **The log says it too**, on every device, from its own point of view (the failed call and its error, how often the one-minute wait started over), when the reason changes and every ten minutes while it lasts.
- A handoff caused by the laptop or Master Recovery rule now says so, instead of "the relay order was changed".

## Watch Together and the file viewer play AVI, MKV and more on Windows
- **Files the Windows app's player cannot open now play anyway.** The app's player (WebView2, as in Chrome and Edge) opens MP4 and WebM only, so an AVI or MKV stopped with "DEMUXER_ERROR_COULD_NOT_OPEN". Now Action Tunnel turns such a file into MP4 while it plays. Where the player can take the picture and sound as they are (H.264 in an MKV, for instance) they are only repackaged; what it cannot take (DivX/Xvid pictures, AC-3, DTS or MP3-in-AVI sound) is converted. Seeking, the length, bookmarks and Watch Together's shared timing work as with an MP4. Browsers get the same.
- The work is done by **ffmpeg** on the device you watch on (a PC, not the NAS), reading the file through the cluster as the player would. The first time it is needed on a device without ffmpeg, the app offers to download it (free, about 200 MB, from github.com/BtbN/FFmpeg-Builds) and installs it in Action Tunnel's data folder. While it does, the player shows its progress: how much has downloaded of how much, the speed and the time left, then the unpacking; the video starts by itself when it is done. ffmpeg found on the system or from a Synology ffmpeg package is used too, also for video previews in Files.

## Voice chat on Android, in the app (no more Mumla)
- **Voice runs inside the Android app**, the same way it does in the Windows app and the web pages. The phone no longer opens Mumla, and keeps talking with the screen locked or another app in front. The notification has Mute, Deafen and Leave.
- **The Voice screen looks like the Windows app's**: the channels with the people in each (a dot lights up while someone talks), the messages and a box to write in, and one row with the talk button, settings, Mute and Deafen. Tap a channel to join it, or hold it to message it, add a channel inside it, or remove it. Tap a person to set their volume on your phone (0 to 200%), mute them on your phone, ignore their messages, or send them a private message.
- **Admins can moderate**: the master and accounts that manage users can mute or deafen someone for everyone, move them to another channel, or remove them from voice with a reason.
- **Voice settings** (the gear): push to talk, voice activity or continuous; tap to talk instead of holding; the volume-down key as the talk button; a beep when talking starts and stops; voice activity sensitivity with a live microphone meter, and how long it keeps sending after you stop; which microphone, a microphone boost, echo cancellation, noise suppression and automatic gain; five quality levels; call or media audio; voice volume; others quieter while you talk; chat message notifications, reading messages aloud, and sounds when people join or leave.
- **Watch Together rooms have a Voice tab**, next to Chat and People, on every platform.

## Voice rooms and guest links
- **Three rooms are always there**: Room 1, Room 2 and Room 3, so groups can keep apart. They are never removed.
- **Guest links let friends join from a web browser**, with no Action Tunnel and no account. On Android, Voice › Invite makes a link (shown as a QR code too, with Copy and Share) that lasts from 1 hour to 7 days and can start guests in a chosen room. Friends open it in Chrome, Edge or Safari, type a name and talk. Guests show as "Name (guest)" and cannot make channels. Ending a link also removes anyone who joined with it. The link uses the cluster's internet name (DDNS) or public address and its forwarded port. The browser may warn about the certificate the first time.

## Fixes
- **Windows devices write their log again.** The Windows service never wrote anything to `actiontunnel.log` (it tried the missing console first and gave up), so Cluster Master changes and errors were only in memory.
- **Voice no longer drops every 20 seconds** on Android. The phone's keep-alive check and the voice being sent could mix on the encrypted connection, which then broke and reconnected. Voice also keeps one player running the whole time it is connected, so Android no longer takes call audio away during quiet moments, and the first words after a pause are no longer cut off.
