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
