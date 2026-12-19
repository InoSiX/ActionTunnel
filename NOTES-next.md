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
