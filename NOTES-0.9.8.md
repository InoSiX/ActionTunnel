# Action Tunnel 0.9.8

## New
- **Hide NAS system folders** (on by default): @eaDir, @tmp, #recycle, #snapshot, .@__thumb, $RECYCLE.BIN and the like are hidden in Files (explorer and classic), every "Choose a folder" picker, File Drop's Send browser, Disk usage and Watch Together's file picker, and in Android Files. One checkbox in each of those places turns it off.
- **New folder** button in every folder picker and in File Drop's Send browser.
- **File Drop asks for its save folder** the first time it is used (it quietly used the app's data folder before).
- **File Drop transfers show as transfers**: a guest sending files in, or downloading what you sent, opens the Transfers dock and shows in the Transfers window like any other copy.
- **File Drop link type**: Cloudflare tunnel (recommended), localhost.run tunnel (slow fallback), or Direct link (marked Not recommended, with the reasons).

## Changes
- File Drop buttons are now **Send** (was Share Cluster Content) and **Receive** (was Create Upload Link).
- File Drop's upload jobs are compact squares (incomplete and completed kept apart); double-click one for its full details, files and actions.
- Zero-account tunnels list rolls up with **^**.
- File Drop: **localhost.run** replaces Pinggy as the no-account fallback tunnel (built-in SSH, no install; slow, marked Slow fallback).
- File Drop: live **link expiry countdown** on jobs, shares and the guest page.
- File Drop: faster transfers (8 MB chunks, 4 parallel uploads and downloads, live upload progress, larger HTTP/2 windows for internet uploads).
- Remote screen: the WebRTC video codec dropdown is back, and says when a codec is not available.

## Fixes
- Network discovery skips adapters that are not running.
- **Cloudflare: guest saw a failed upload although every file arrived.** The tunnel was closed the moment the last chunk was saved, so the guest page lost the last replies. Tunnels now stay open five minutes after a guest's last request, the last reply is sent before a tunnel is closed, a resent last chunk of a finished job is answered OK, and the guest page reports success once every byte is saved. The same fix keeps a single-use Send link's tunnel open while it is downloading.
