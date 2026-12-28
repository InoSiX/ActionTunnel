# Action Tunnel 1.0.17

## New: warnings when a system limit holds Action Tunnel back
- A device whose system limits slow or break something now says so: an alert, and a banner on Home (web, Windows, Linux, DSM and Android) with "How to fix". A Synology NAS gets DSM steps.
- It watches the network buffer size, the Synology helper task having stopped, the watched-folder limit and the open file limit. A buffer Action Tunnel may raise itself is raised without asking.
