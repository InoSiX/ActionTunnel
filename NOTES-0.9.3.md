# Action Tunnel 0.9.3 (not released yet)

## Look
- **Tabs with lists and grids use the whole window.** Home, Monitor, Task Manager, Files, Remote Storage, Backups, Remote Desktop, Transfers, Tools, Activities, Addons, Admin and the network map no longer stop at 1240 pixels wide in a big window; they widen with it. Settings, Deployment, VPN and Wake on LAN keep their compact width, since they are forms.
- **Choosing a device looks like tabs.** Where a page offers more than one device (Monitor, Task Manager, Tools, Settings), the device names are now tabs, and everything for the chosen device sits in a bordered panel under them, like a tabbed window. With only one device the page looks as before.
- **The search box is in the middle of the title bar.** On a wide window it is centred on the window; on a narrower one it sits centred between the title and the buttons.
- **Top apps tiles say what they measure.** The Top CPU, Top GPU, Top network and Top disk apps widgets on Monitor now show a title ("Top CPU", "Top GPU", "Top Network", "Top Disk"), or the name you gave the tile.

## Pop-out windows
- **See-through windows stay see-through until you use them.** A transparent pop-out now turns solid only while the pointer is over it *and* it is the active window. Passing the pointer over it, or over one sitting behind another window, leaves it see-through; click it to use it.
- **No border at all.** Pop-outs with the transparency controls (Monitor, addons, Transfers, File transfer, Watch Together, voice, chat, the clipboard) have no visible frame in the Windows app: no Windows 11 frame line, no drop shadow and no strip above the title bar, solid or see-through. They still resize from their outermost pixels (the pointer shows the resize arrows there) and snap and maximise as before. Pictures, videos and saved websites keep a normal window.
- **Drag from any empty space.** Press and move on any empty part of a pop-out (between tiles, the space around controls, a tile's empty area) to move the window; the pointer is a grabbing hand there. A plain click still clicks, and text, buttons, sliders and lists work as before. In Monitor's Edit mode tiles still move tiles.
- **Monitor pop-out: only tiles in the window.** System info, Check metrics, Edit, Options, the edit-mode buttons (Add tile, Choose tiles, Reset, Done) and the PawnIO warning are small buttons in the title bar, so the window holds nothing but tiles.

## Router addon
- **Router settings copies on a schedule you choose.** The ASUS router addon's Backups window has "Copy the settings file automatically": Off, every day, every 3 days, every week (the default), every 2 weeks or every 30 days. While it is on, a copy is also taken when the router's port forwarding changes. A copy is always taken before a restore and with Back up now, whatever the schedule.
- **Delete saved copies.** Each router settings file and each older port forwarding list copy has a Delete button.
- **Starred fallback copies.** Click the star (☆/★) next to a settings file to keep it as a fallback: the newest 10 copies without a star stay, and starred copies are never deleted automatically, only when you delete them. At least one copy always has the star: the first copy taken gets it (on a router already backed up by 0.9.2, the oldest copy kept), and the last star can't be taken off or deleted while other copies remain; star another copy first. Starring, deleting and the schedule need the connectors.config permission, like a restore.
