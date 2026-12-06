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

## Fixes
- **Windows devices write their log again.** The Windows service never wrote anything to `actiontunnel.log` (it tried the missing console first and gave up), so Cluster Master changes and errors were only in memory.
