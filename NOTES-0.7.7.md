# Action Tunnel 0.7.7

## Fixes

**The ASUS router page opened over HTTPS although its address said HTTP**
Before opening a web page, Action Tunnel tried HTTP and HTTPS and took HTTPS whenever both answered, then remembered that for the whole site. An address written with `http://` or `https://` now opens with that scheme whenever it answers; the other one is tried only when it does not. If the HTTPS page still appears, the router itself is sending the browser on to HTTPS: *Check HTTPS* says so, and on an ASUS router it is set in Administration › System › Local Access Config › Authentication Method.

**Android update dialog: buttons overlapped the text**
The buttons are now stacked. *Update* in the title-bar dialog downloads and installs the app directly, with progress, instead of opening another page.

**Pictures sent from Android in voice chat did not show in the Windows app**
The voice server refused messages over 5000 characters, and the Windows app removed pictures from messages. Pictures up to 1 MB now pass and show; click one to enlarge it.

**Tick all did not tick everything, and unticking did not untick everything**
Fixed in every list. The header box also shows whether everything is ticked.

## New

**HTTPS check**
- *Check HTTPS* on each addon (router, NAS, Pi-hole, OctoPrint). The device that hosts the addon checks:
  - what HTTP and HTTPS answer, and any redirect to HTTPS;
  - the certificate: who issued it, which names it covers (and whether the address is one of them), when it expires, whether it is self-signed and whether browsers would trust it;
  - TLS version, key and fingerprint.
  Each problem comes with advice.
- VPN diagnostics also check the site's own certificate and the ASUS routers hosted by the Cluster Master.

**Top apps tiles**
Four new tiles for Home and Monitor (Android: Home): the 5 apps using the most CPU, GPU, network and disk, with their %. Network and disk also show the amount per second.
- Data is measured only while a tile is on screen and stops a minute after nothing asks. Home also asks only for the metrics its tiles show, instead of every device's data.
- Network per app counts TCP. GPU per app on Linux needs an NVIDIA card. On Windows, network per app needs Action Tunnel running as a service.

**Tile previews**
In the Home and Monitor layout dialogs, hovering a tile shows a preview of it in a bubble beside the pointer.

**To-do list**
- The list has a title.
- Each item can have notes: double-click or right-click its text.

**RAR archives**
RAR volume sets (`name.part1.rar`, `name.r00`, `name.r01`, …) are recognised for extraction; any part opens the whole set.

**File transfers**
Table headers stay in place while the list scrolls.

**Voice in the Windows app**
- *Pop out* moves the running voice session into its own window (no second connection), sized to fit all its controls without scroll bars.
- Push-to-talk key: any key or mouse button (middle, back, forward).
- Voice activation level for open mic, with a live level meter.

**Chat**
The master and users who manage users can delete chat messages (web: the delete button on a message; Android: long-press).

**Android**
The Apps drawer handle is drawn as a folder tab.
