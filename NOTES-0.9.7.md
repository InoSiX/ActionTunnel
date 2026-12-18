# Action Tunnel 0.9.7

## New
- **Android voice: share your phone screen** into a voice channel (with a Stop sharing notification); sturdier shared-screen viewer.
- **Voice status bar** docked at the bottom, auto-disconnect after 20 minutes of silence, and an Android voice notification.
- **Monitor: PC name tile** with live preview, smooth fan spin, single-tile pop-out.

## Changes
- File Drop is hosted only by the Cluster Master; Cloudflare Quick Tunnel is now the default, and tunnels close when no link uses them. Localtunnel and Bore were removed (warning page / no encryption).
- File Drop port is kept open with UPnP and checked regularly.
- Cluster Master service ports are never taken by other devices through UPnP.
- Pop-out monitor border and title bar hide when the window is not focused.
- Monitor edit dialog layout fixes.
