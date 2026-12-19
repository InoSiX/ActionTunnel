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

## File Drop
- **Send link tunnels close after the download.** A Send link with unlimited uses (the default) kept its Cloudflare tunnel open for the whole life of the link, 72 hours by default, unless the guest pressed "I'm Done". Now the link and its tunnel close as soon as the guest's page has saved every file. Tick "Keep the link and tunnel open until it expires" in the Send dialog for a link meant for several people.
- A download that has sent nothing for 10 minutes no longer keeps a tunnel open.
- **Faster Send links.** New File Drop setting "Parallel downloads per file for Send links" (1 to 16, default 6, was a fixed 4; phones still use at most 2). The guest page gets the number from the Cluster Master, which turns away more than that plus 2 at once from one guest.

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

## Files
- **Publish is in the title bar.** In the Files tab it is a labelled Publish button at the right end of the explorer's top bar; in the file transfer window it sits in the window's own title bar. The "Publish a folder…" link under the devices in the side bar is gone (right-click on a device's page still offers it).
- **Thumbnails.** The Copies window of Duplicate files never loaded its thumbnails; it does now (pictures, and videos where the device has ffmpeg). In the file transfer window a slow or stuck thumbnail (for example from a busy NAS) no longer holds up the rest: each gets 45 seconds, then the next goes. Loaded thumbnails are kept while the window is open, so a pane that redraws shows them at once, and a file with no preview says why when the mouse rests on it. A NAS writing its own thumbnails into @eaDir no longer makes the open folder redraw every few seconds.

## Duplicate files
- **Copies window: one title bar.** In the Windows app the window had a second title bar above its own when not maximised; it is now frameless like the file transfer window.
- **No browsing in the Copies window.** Each column stays at its copy's folder. Clicking a folder copies its path (the real path on the device for admins, else Shared folder/sub); the copy button in each column's header and right-click do the same.
- **Open the files.** Double-click a file to open it in Action Tunnel when it has a viewer (pictures, videos, music, PDF, text), or else on its PC. Right-click offers Open/Play in Action Tunnel, Open on this PC (or on the PC that holds it), Open in an app on this PC for video and music, Download and Copy file path.
- **Ignore files smaller than** starts at 10 MB.
