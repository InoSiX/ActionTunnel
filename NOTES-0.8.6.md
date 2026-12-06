# Action Tunnel 0.8.6

## Fixes
- **The phone goes back to the Cluster Master after it restarts.** When the Cluster Master restarted (an update), the Android app moved to whichever device answered and stayed there for good, so the network map showed the phone attached to the Secondary. The app now reuses its last address only when it is the Cluster Master's, and checks at most once a minute whether the Cluster Master answers again and moves back to it.
- The network map shows *home Wi-Fi* under a phone on the home network, instead of its VPN address (it is not in the tunnel there).
- 0.8.5 reported itself as 0.8.4 on every device ("the update did not take"). The release build now sets the version everywhere and checks it.
- **Watch Together: seeking a big file on slow Wi-Fi.** After a seek, a phone that needed more than a second to load the new spot kept jumping around with the spinner and never played. It now lands a little ahead of the room and waits there, and the room waits for its slowest player before everyone starts again (at most 6 seconds). Android also starts playing after 1 second of picture instead of 2.5.
