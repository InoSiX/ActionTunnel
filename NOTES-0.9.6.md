# Action Tunnel 0.9.6

## New
- **Guest File Drop.** Upload links that let people outside the cluster send you files without an account, with resume after a dropped connection, end-to-end encryption (AES-256-GCM) with an encryption status shown, and optional zero-account tunnels (localtunnel, Cloudflare, Pinggy, bore). Managed from Files and Backups.
- **Windows: dependencies install on demand.** Missing helper programs are installed when a feature needs them, with path status and indicators in the UI.
- **Wake on LAN:** shows when a device was last woken, and wake timers can be turned off per device.
- **Android voice:** watch shared screens in the app; better phone layout.
- **Windows: choose a VNC viewer** when none is found, and better detection of installed viewers.

## Changes
- Power button hold is 1 second instead of 3.
- Android: Website backup moved to Backups; voice Invite and Leave buttons are easier to see; the Home layout button sits on the first device header.
- Pop-outs: contrasting border, gear icon for settings, title bar icons fade with title bar transparency, background/tile transparency sliders only on tile pop-outs.
- Hardware-decoded video pop-outs run separately, so closing or changing them no longer restarts the app.
- Faster file transfer thumbnails (disk cache, EXIF previews).

## Fixes
- Cluster Master no longer flaps after a wake; UPnP outside ports stop hopping; NAT-loopback addresses are not cached; no duplicate sleep log lines.
- Tile rows and System info storage/network values wrap instead of squashing text.
- Android: no tab sliver above the navigation bar when the footer drawer is closed.
- Android build: voice screen compiles again (Material 3 tab row opt-in).
