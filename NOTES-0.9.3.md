# Action Tunnel 0.9.3 (not released yet)

## Router addon
- **Router settings copies on a schedule you choose.** The ASUS router addon's Backups window has "Copy the settings file automatically": Off, every day, every 3 days, every week (the default), every 2 weeks or every 30 days. While it is on, a copy is also taken when the router's port forwarding changes. A copy is always taken before a restore and with Back up now, whatever the schedule.
- **Delete saved copies.** Each router settings file and each older port forwarding list copy has a Delete button.
- **Starred fallback copies.** Click the star (☆/★) next to a settings file to keep it as a fallback: the newest 10 copies without a star stay, and starred copies are never deleted automatically, only when you delete them. At least one copy always has the star: the first copy taken gets it (on a router already backed up by 0.9.2, the oldest copy kept), and the last star can't be taken off or deleted while other copies remain; star another copy first. Starring, deleting and the schedule need the connectors.config permission, like a restore.
