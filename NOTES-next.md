# Action Tunnel (next)

## VPN
- **Faster transfers over the VPN on a Synology Cluster Master.** DSM runs Action Tunnel as an unprivileged user, so the kernel kept the VPN's UDP buffers at its stock limit (often about 208 KB) instead of the 7 MB WireGuard asks for. Bursts of packets from a File Drop or file transfer were dropped, and TCP inside the tunnel slowed to a few MB/s or stalled. In a test rig with the same limit and a 50 ms round trip, a download went from 7.5 MB/s to 51 MB/s once the limit was lifted.
  - The DSM root helper (the Task Scheduler boot-up command shown in Settings › Shared folders) now raises `net.core.rmem_max` and `wmem_max` to 7 MB when it starts, and on request from the VPN. It only raises them, never lowers them.
  - When the limit goes up after the VPN has started, the VPN reopens its socket within 10 seconds to get the larger buffers.
  - The VPN diagnostics show the limit and the kernel's drop count for UDP 47112, with advice when the limit is too low.
- The VPN's own TCP stack now auto-tunes its windows up to 8 MB, so one transfer is no longer capped at about 10 MB/s on a 100 ms path (phone away from home).

## Local Network Discovery
- **Device kinds.** Every device now gets a kind (smart plug, light dimmer, light switch, fan controller, lights or LED controller, smart home hub, thermostat, camera or doorbell, TV, smart speaker, AV receiver, phone, NAS, printer, 3D printer, router, garage door, sprinkler, EV charger, appliance, computer…) instead of only Device or Computer. It is guessed from the device's name and its maker; the maker comes from the IEEE MAC address registry (about 40,000 makers, built into the app) or the ASUS router's client list.
- Windows' Network view gets each device's kind as its PnP-X category (and maker and model), so File Explorer can group them by Category instead of "Unspecified".
- The kind and maker also show on "Devices on this network".
- "Announced to the home network": both lists (with and without a web page) now have the same columns at the same widths, and Select all / Deselect all sit on the left above the checkboxes.
