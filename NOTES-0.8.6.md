# Action Tunnel 0.8.6

## Master Recovery, part 3
- **The wizard now revokes every phone and laptop by default** (and the VPN keys of computers). The NAS, Pi and desktops at home stay in the cluster, so nothing needs reinstalling. "Revoke every other device" and "Choose which devices" are still there.
- **Laptops stay out of the Cluster Master roles.** A laptop (marked in Settings › Connection, or detected from its firmware) is never the Secondary Cluster Master and takes the relay and VPN only when no other device is on, even if it was chosen as the preferred Cluster Master. The master can allow it again: Settings › Connection › The whole cluster › Let laptops be the Cluster Master.
- **Only up-to-date devices hold the roles.** A device that has not applied the latest Master Recovery yet cannot be the Cluster Master or the Secondary.
- **A new VPN server key after a recovery.** Every device makes a new VPN key, so a saved VPN profile on a lost phone or laptop stops working. The phones you keep reconnect by themselves. Each phone already had its own key, and a revoked phone's key is removed.
- **Every voice and chat connection is closed by a recovery or a Lockdown**, including ones still signing in or not in a channel.
- **"Change these too."** When a Cluster Node was revoked, the last screen lists the passwords and tokens that node had a copy of and that only you can change: the GitHub update token, your own push server, Duck DNS, the alert email, webhook or ntfy, and addons such as the router, OctoPrint, DSM, qBittorrent and Pi-hole, and storage connections, with links. When only phones were revoked there is nothing to change, so nothing is listed.

## Alerts
- **Acknowledge an alert to stop its repeats.** Notifications and critical popups have an *Acknowledge* button (✓) on the web, in the Windows app and on Android. It hides that alert and every repeat of it for your account, on all your devices, and the phone no longer buzzes for it. Once the alert changes (another version, another error, another device) it shows again. Notifications › *Acknowledged* lists them, with how often each repeated since, and *Show again* undoes it. *Dismiss* still hides just the one.

## Fixes
- **The phone goes back to the Cluster Master after it restarts.** When the Cluster Master restarted (an update), the Android app moved to whichever device answered and stayed there for good, so the network map showed the phone attached to the Secondary. The app now reuses its last address only when it is the Cluster Master's, and checks at most once a minute whether the Cluster Master answers again and moves back to it.
- The network map shows *home Wi-Fi* under a phone on the home network, instead of its VPN address (it is not in the tunnel there).
- 0.8.5 reported itself as 0.8.4 on every device ("the update did not take"). The release build now sets the version everywhere and checks it.
- **Watch Together: seeking a big file on slow Wi-Fi.** After a seek, a phone that needed more than a second to load the new spot kept jumping around with the spinner and never played. It now lands a little ahead of the room and waits there, and the room waits for its slowest player before everyone starts again (at most 6 seconds). Android also starts playing after 1 second of picture instead of 2.5.
