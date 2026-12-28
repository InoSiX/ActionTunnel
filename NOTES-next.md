# Next release

## Synology, Raspberry Pi and Linux
- Folders are no longer watched one by one. Action Tunnel checks what changed when you look at folder sizes or Disk usage, and reads everything again once a day. This uses no memory while nobody is looking, needs no system limit, and ends the "File changes show up late" warning.
- A file that only grows in place shows its new size after the daily read, or at once with "Update index".
