# Action Tunnel 0.9.3 (not released yet)

## Look
- **Tabs with lists and grids use the whole window.** Home, Monitor, Task Manager, Files, Remote Storage, Backups, Remote Desktop, Transfers, Tools, Activities, Addons, Admin and the network map no longer stop at 1240 pixels wide in a big window; they widen with it. Settings, Deployment, VPN and Wake on LAN keep their compact width, since they are forms.
- **Choosing a device looks like tabs.** Where a page offers more than one device (Monitor, Task Manager, Tools, Settings), the device names are now tabs, and everything for the chosen device sits in a bordered panel under them, like a tabbed window. With only one device the page looks as before.
- **The search box is in the middle of the title bar.** On a wide window it is centred on the window; on a narrower one it sits centred between the title and the buttons.
- **Top apps tiles say what they measure.** The Top CPU, Top GPU, Top network and Top disk apps widgets on Monitor now show a title ("Top CPU", "Top GPU", "Top Network", "Top Disk"), or the name you gave the tile.

## Router addon
- **Router settings copies on a schedule you choose.** The ASUS router addon's Backups window has "Copy the settings file automatically": Off, every day, every 3 days, every week (the default), every 2 weeks or every 30 days. While it is on, a copy is also taken when the router's port forwarding changes. A copy is always taken before a restore and with Back up now, whatever the schedule.
- **Delete saved copies.** Each router settings file and each older port forwarding list copy has a Delete button.
- **Starred fallback copies.** Click the star (☆/★) next to a settings file to keep it as a fallback: the newest 10 copies without a star stay, and starred copies are never deleted automatically, only when you delete them. At least one copy always has the star: the first copy taken gets it (on a router already backed up by 0.9.2, the oldest copy kept), and the last star can't be taken off or deleted while other copies remain; star another copy first. Starring, deleting and the schedule need the connectors.config permission, like a restore.
