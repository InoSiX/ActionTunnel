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

## Getting around
- **Back and forward buttons** next to the cluster name in the title bar (web, Windows, Linux and DSM apps). They follow the pages you opened, like a browser's, grey out when there is nowhere to go, and their tooltip names the page they lead to. Alt+Left/Right and a mouse's back button do the same.
- **Settings keeps its row of tabs on every page.** Notifications, My account, Theme and units and Backup and reset now sit under their own **You** tab, next to Cluster and the devices, so the top row no longer disappears when one of them is opened.

## Home
- **No more Programs pill** in each device's header. When programs Action Tunnel uses are missing, the device's (i) button turns into a warning sign with the number missing (a spinner while one installs), and the missing programs and the Install button are now at the top of its dialog.

## System information
- **Copy pastes as a table in Excel.** Copy now puts two versions on the clipboard: the same text as before for Notepad, and a table (section headings, then name and value in two columns) that Excel and Word paste into cells. Values are pasted as text, so sizes and dates are not changed by Excel.
