# Action Tunnel 1.0.20

## Less work in the background
- Windows sensors are read every 2 seconds only while someone looks at Monitor, otherwise every 15.
- Phones ask the alerts connection for a keep-alive every 200 seconds instead of 25, and reconnect at once when the phone changes network.
- Of two devices that reach each other, one does the 30-second sync. A change is still sent at once.
- Sign-ins and last-seen times are written to disk when they change, not every minute.
- A device announces itself quickly when it starts, wakes or changes network, then every 30 seconds.
- Addons are asked when you look at them. In the background only an addon with an alert or rule is checked, once a minute. The ASUS router's settings copies are still looked at once a day.
- Whole disks are measured once, then again when you look at a measurement more than a day old. The saved sizes show at once while the folder is read again.
- Drive health and Wake-on-LAN readiness are read when a device is set up, and on "Check again". With a drive health alert on, drives are also read once a day.
- Router ports are asked for as lasting ones, and again on start, wake, another network or Cluster Master, a changed public address, saved router rules or a failed VPN connection. They are closed when the service stops.
- Open web pages and the Android app are told what changed (power prompts, alerts, transfers, devices, tunnels, USB) and ask only then. With an older device they keep asking as before.

## Play Together
- Guests can tick "Low-delay sound" so the game sound waits much less before playing. It may crackle on a weak link.
- In the applet, Low-delay sound also takes the shortest way to the speakers and covers short Wi-Fi pauses.
- Game sound leaves the host PC about 35 ms sooner when the whole PC is shared and Action Tunnel itself plays nothing there. While the host is in voice chat, it takes the older, slower way so voices do not go back to the guests.
- "Fastest sound" in the applet (off by default) lets the game have the speakers alone. Other apps are silent meanwhile; Action Tunnel's own voice chat is still heard.
- Guests at home no longer wait 4 seconds before connecting starts, when the relay does not answer on its internet name.
- The Play Together room opens at its final size, and its windows and screens scroll sideways in two rows, so the room stays the same height however many are open.
- "Speakers or headset" in a guest's voice settings is for the game's sound too, not only for the voices.
- With low-delay sound in the applet, the game and the others' voices no longer go back into the voice chat through a guest's microphone.
- Guests connect at once. A sharing PC with several network addresses (WSL, VMware, a VPN) could keep them waiting for many seconds, or until the attempt was given up. Voice chat, shared screens and controllers use the same fix.
- The options panel is wider and shows two columns, and connecting says "Connecting to Host".
- Sound choices are named "Program - Title Only".
- The guest page writes one line a minute about the game sound to the sharing PC's log, and shows how long the browser holds the sound.

## Remote screen
- The USB and settings drop-downs no longer run off the left edge of a narrow window (also the VNC viewer's USB list).
- The Android app no longer waits up to 4 seconds before connecting to a PC's screen when the relay does not answer on its internet name (usual at home). A phone's screen seen from a PC, the PC's sound in the VNC screen, and controllers sent over the network connect sooner too.
- The PC's sound leaves about 35 ms sooner, packed at the same quality: smaller pieces, and the speakers' own sound while Action Tunnel itself plays nothing there. A PC with VB-CABLE keeps the older way of taking the sound.
- The picture and the mouse no longer wait for the sound.
- A Refresh button connects to the screen again. It is in the title bar (on a phone held upright, in the menu) and beside the message when sharing ends or does not come up.

## Moonlight removed
- The Moonlight activity from 1.0.19 is gone. Play Together stays as it was.
- A PC that shared with it closes any router ports it left open and stops the Sunshine that Action Tunnel set up, once, at the first start.
- Sunshine, Moonlight and ViGEmBus stay installed. Remove Sunshine and Moonlight in Windows Settings › Apps if you don't use them; Play Together needs ViGEmBus for controllers.
