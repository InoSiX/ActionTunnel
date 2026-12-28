# Action Tunnel 1.0.18

## Remote screen
- A Refresh button connects to the screen again. It is in the title bar (on a phone held upright, in the menu) and beside the message when sharing ends or does not come up.

## Play Together
- Guests see each picture as soon as it arrives, about 30 ms sooner in testing. On an uneven link motion is less smooth; tick "Smoother picture, a little more delay" for the old behaviour.
- "Picture held" now shows the last two seconds, not the average since you joined.

## PCs away from home
- A PC on a hotspot or another network can now be reached from home with nothing to set up: while it is away it keeps one quiet connection to the Cluster Master. It works with Settings › Connection on "Direct" or "Through the Cluster Master". Both the PC and the Cluster Master need this version.
- Advice about setting a Windows network to Private is gone: Action Tunnel already accepts connections on Public networks.

## Synology, Raspberry Pi and Linux
- Folders are no longer watched one by one. Action Tunnel checks what changed when you look at folder sizes or Disk usage, and reads everything again once a day. This uses no memory while nobody is looking, needs no system limit, and ends the "File changes show up late" warning.
- A file that only grows in place shows its new size after the daily read, or at once with "Update index".
