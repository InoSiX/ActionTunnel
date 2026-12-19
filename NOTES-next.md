# Action Tunnel, next release (not released yet)

## Settings › Cluster › Connection
- **Front door status updates by itself.** After turning the front door on, the card could stay on "Not listening (starting)" although it had already started: the Cluster Master only noticed the change on its 30-second round, and the page read the status once. The Cluster Master now acts on a front door change at once (also one saved on another device), the status says "Starting…" and refreshes every 3 seconds for up to a minute until the front door listens and the router port is open, without touching what is being typed below. Two starts at the same moment no longer report a false "address in use" error.
- **Front Door (Reverse Proxy).** The card is now called Front Door (Reverse Proxy).
- **Internet name (DDNS).** The card is now called Internet name (DDNS) and explains in plain words what it does (one name that always points to the home's changing internet address; Action Tunnel uses it in pairing codes, the VPN, voice and guest links, and checks it, but does not create it).
- **Outside ports explained.** The router does the forwarding; these boxes only tell Action Tunnel the number picked there when it differs, with an example. Leave them empty when the number is the same or Action Tunnel opened the port itself.
- **Master only and Keeps /name explained** under Web pages under a name, and as tooltips on the column headings.

## Dual NIC (Split Functions)
- "Split functions between them" and the "Adapters by function" card are now **Dual NIC (Split Functions)**.
- **Saving moves the router's mappings at once.** Changing an adapter's function now renews the UPnP mappings for the adapter picked (dropping the old adapter's) and makes the front door map its port again, which points Action Tunnel's ASUS Virtual Server rule at the new address. Before, this waited for the next round (up to 20 minutes). With a Secondary Cluster Master, the ASUS rule can now move between the device's own two adapters (it was refused as "leads to … whose front door still answers"). Forwards set by hand on the router are still left alone.

## VPN
- **The first try connects.** The phone's VPN often failed its first address and only connected on the second, 20 to 30 seconds later. It guessed home or away from how the app happened to reach the site: at home after mobile data, or with the app on the internet name, it tried the internet name first (which home routers often don't loop back for UDP); away with an old "LAN" guess it tried the home address first. Now, on Wi-Fi, the phone asks the Cluster Master's own port at each of its home addresses before connecting (at most 1.5 seconds): addresses that answer go first, the one on the phone's own network before one behind a router; if none answers, the internet name goes first. On mobile data the internet name goes first.
- **Faster switch when an address doesn't answer.** The phone looks for the handshake every 2 seconds and moves to the next address after 10 seconds (was 15 seconds, checked every 10, so up to 30).
- **The VPN adapter first.** On a Cluster Master with Dual NIC, the adapter picked for the VPN is tried first at home.
- VPN › Diagnostics shows the order the phone tries.

## Static routes (other home networks)
- **Detected.** Each device reads its own routing table (Windows and Linux/NAS) and keeps the routes that lead through a gateway to another private network (a second router, a lab or camera network). The device that hosts the ASUS router addon also reads the router's own static routes (LAN › Route), every 10 minutes.
- **Best route between devices.** A device now tries another one's home addresses in the best order: one on a network it is on itself first, then one a static route leads to, then the rest (before, in the other device's own order, 3 seconds each).
- **The VPN passes them.** Networks reached by the Cluster Master's own static routes or the router's are added to the VPN's home networks, so a phone away from home reaches them too.
- **Settings › Cluster › Connection › Other home networks (static routes)** lists what was found, by device, with "router" and "VPN" marks.

## Synology NAS addon
- **The 2-step code is asked when DSM wants it.** A DSM account with 2-step verification no longer needs a code typed into the addon settings (where it went stale). When DSM asks for one, the addon page shows a code box with **Remember** (on by default): with Remember, DSM trusts Action Tunnel on the device that runs the addon and the code is not asked again; without it, the code is asked again when DSM ends the session. While a code is needed, the addon does not keep signing in (DSM blocks addresses that do). **Forget** under the table drops the remembered device.
- **Certificate pinned instead of "Certificate not verified".** Click the pill (or "Check and trust this certificate" on a certificate error) to see the certificate the service shows, with its SHA-256 fingerprint, and trust it. Action Tunnel then accepts exactly that certificate from that address and refuses any other, even with "Accept an invalid certificate" on. The pin is kept on the device that runs the addon only. Works for every addon with an https address.
- **Volume boxes.** Each volume is a box above the table: total size (GB under 1 TB, TB from 1 TB), state, used/free bar, the hottest drive's temperature and its drives. Clicking it opens the volume's folders as a tree (DSM File Station). Volumes and drives are no longer rows of the table; new tiles show drive health and apps running.
- **Apps table.** Columns: App, State, CPU, RAM, Disk (read/write per second), Version. DSM does not count network traffic per app, so there is no network column. The Kind column and the ⋯ button (it only repeated Start/Stop) are gone; ⋯ stays for addons whose rows have more than one action.
- **Sleep.** A Synology NAS cannot be put to sleep on command; the Sleep button sets how long the drives wait idle before they sleep (DSM's HDD hibernation), with Shut down as the way to turn it fully off.
