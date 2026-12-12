# Action Tunnel 0.9.1 (not released yet)

## Files and disk usage
- **Folder sizes everywhere, at once.** Each device reads its published folders once, at low priority, and keeps every folder's total size. After that Windows and Linux tell it what changed (one recursive watch on Windows, inotify on Linux) and only the changed items are read again, every few seconds. The file list shows each folder's size, and Disk usage of a published folder opens instantly instead of measuring.
- **The index never competes with real work.** Full reads run at the lowest processor and disk priority, wait while the processor is busy, and stop after two busy minutes to be tried later. A full read happens on start, after Windows or Linux report lost change notices (a very large burst), and once a day while the device is quiet (half-hourly where change notices are not available, such as when Linux runs out of folder watches).
- **Sizes are what the files take on disk.** On Linux sparse files count their real blocks, and a file with several hard links is counted once.
- **Sleeping devices too.** Disk usage of a published folder on a device that is asleep is shown from its saved index (as of when it was saved), for everyone allowed to browse that folder.
- **Whole disks for administrators (Tools › Disk usage › Whole disks).** Each device measures its whole disks once a day while it is quiet (folders only, with their totals; folders under 1 MB are counted in their parent). The Primary Cluster Master, and the Secondary when it is chosen by hand in the relay order (not when picked automatically), keep a copy for every device, so a device's disks can be looked at while it is asleep or offline. Saved copies are information only: nothing can be deleted or moved from them. "Measure again" on a device that is online measures it live as before.

## File transfer window
- **A pop-out window for moving files between devices (Files › Transfer window).** It looks like the Windows 11 file explorer: devices, their shared folders, storage and your favorites at the left, a source and a destination pane with large icons (pictures show a thumbnail), an Info pane with a preview and the details of what is selected (folder sizes from the file index), and a status bar with the counts, running transfers and an icon size slider (Ctrl + mouse wheel works too). There is also a details view.
- **Drag to transfer.** Drag items from one pane to the other, onto a folder in either pane, or onto a folder in the sidebar, then choose Copy or Move. The devices move the data directly, so the window can be closed while it runs. The arrow in each pane's header copies the selection to the other pane.
- **Drop files from your computer.** Files and whole folders dragged in from the computer upload to wherever they are dropped: a folder tile, a sidebar folder, or the open folder of a pane. Progress shows in the status bar, with a button to stop.
- Keys: Backspace goes up, Alt + arrows go back and forward, Tab switches panes, Ctrl + A selects all, Enter opens, F5 refreshes.

## Network fixes
- **UPnP searches from every home-network adapter.** A device with several network cards (or a VPN adapter) now finds the router through each of them, which fixes the yellow warning on PCs where the search went out the wrong card.
- **Devices no longer take the Cluster Master's outside ports.** A device that once mapped one of the Cluster Master's ports through UPnP lets it go and picks another.
- **Open router page works on the home network.** The ASUS "open router page" link uses this device's own relay port when you are at home.
- **Front door falls back to the ASUS router's port forward**, for the hand-off too.
