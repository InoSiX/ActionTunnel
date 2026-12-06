# Action Tunnel 0.8.7

## Fixes
- **Windows devices write their log again.** The Windows service never wrote anything to `actiontunnel.log` (it tried the missing console first and gave up), so Cluster Master changes and errors were only in memory. The file now gets every line.
- **The log says why the preferred Cluster Master is not the Cluster Master.** Each handoff was already logged with its time and reason; now, while the device first in Settings › Connection › The whole cluster is not holding the role, every device logs why from its own point of view: it counts as a laptop (marked, or from its firmware), it has not applied the latest Master Recovery, it is offline or said it was going to sleep, a call to it failed (which call and the error), or it is back and inside the minute before it takes over (and how often that minute started over). The line is written when the reason changes and every ten minutes while it lasts.
- A handoff caused by the laptop or Master Recovery rule now says so, instead of "the relay order was changed".
