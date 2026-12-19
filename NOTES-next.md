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

## Tools › Local Network Discovery
- **Renamed.** Tools › Devices on the network is now **Local Network Discovery** (title bar search too).
- **Choose what is announced.** A new "Announced to the home network" card lists every device the Cluster Master can show in Windows' Network view, split into devices **with a web page** and **without one**, each list with Select all / Deselect all. Untick a device to keep it out of Windows' Network view. The on/off switch for announcing moved to this card.
- **Sensible defaults.** Devices without a web page whose name is only a UUID (cast targets, smart plugs and the like) start unticked; everything else starts ticked. Devices that already show in Windows by themselves are listed but can't be ticked.
- **Announced name column.** Type another name for any device; it starts as the Name found. Computers keep their network name so \\NAME still opens in Explorer, and the typed name becomes their description.
- **Less scanning.** The Cluster Master now asks every address for its name every 30 minutes instead of every 5. In between it asks only addresses that just joined the network (new in its ARP table) every 5 minutes, so a new device still appears quickly. Web pages are checked once every six hours per device.
