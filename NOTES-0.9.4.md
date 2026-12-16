# Action Tunnel 0.9.4 (not released yet)

## Fixes
- **A phone's Monitor tiles no longer open another device's metrics check.** Before a phone's first report, each tile offered "Check metrics", which checked the PC last picked on Monitor (for example SiX-ENT) instead of the phone. The tiles now offer "Update now", which asks the phone itself for a report.
- **Pop-outs are really borderless now.** In 0.9.3 the Windows app's pop-outs (Monitor and the others with transparency controls) showed an old-style classic frame, caption buttons and a white border. They now have no frame, shadow, border line or caption buttons at all (square corners). They resize from their outer edge, maximise to the work area (not over the taskbar), and the Monitor pop-out shows no scroll bar (the mouse wheel still scrolls).

## Changes

- Wake on LAN: **Add device** (Wake on LAN page and Admin) now lists the devices on the network, from the Cluster Master's name browser right away and then a fresh scan, with name, address, MAC and maker and a filter box. Picking one fills in the name, MAC and IP (still editable, or type them in as before). Devices already added and Cluster Nodes are shown greyed.
- Remote screen, Windows/Linux/DSM apps and the browser: the video codec choices (AV1, VP9, VP8, H.264, Pictures) are now buttons in the screen's Connection settings, like on Android, instead of a closed "Auto picture" list. Choosing one reconnects right away. Codecs this PC can't send (no ffmpeg there) or this app can't show stay visible but greyed, with the reason.
- Remote screen: the title bar now always says what the PC is really sending (AV1, VP9, VP8, H.264 or JPEG pictures, with the encoder in the tooltip), and "asked for …" plus a note when the PC sent something other than what was chosen. Before, it said "H.264" for every video codec and nothing for pictures.
- In the Windows app, "Auto" is labelled "Auto (JPEG here)": Auto there means pictures (some graphics drivers stall on video); pick a video codec to get video.
- Remote screen: the connection status sits in the middle of the title bar in a fixed-width column (long text is cut short, full text in the tooltip), so the title and buttons no longer shift as it changes.
