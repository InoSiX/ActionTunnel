# Action Tunnel (next)

## VPN
- **Faster transfers over the VPN on a Synology Cluster Master.** DSM runs Action Tunnel as an unprivileged user, so the kernel kept the VPN's UDP buffers at its stock limit (often about 208 KB) instead of the 7 MB WireGuard asks for. Bursts of packets from a File Drop or file transfer were dropped, and TCP inside the tunnel slowed to a few MB/s or stalled. In a test rig with the same limit and a 50 ms round trip, a download went from 7.5 MB/s to 51 MB/s once the limit was lifted.
  - The DSM root helper (the Task Scheduler boot-up command shown in Settings › Shared folders) now raises `net.core.rmem_max` and `wmem_max` to 7 MB when it starts, and on request from the VPN. It only raises them, never lowers them.
  - When the limit goes up after the VPN has started, the VPN reopens its socket within 10 seconds to get the larger buffers.
  - The VPN diagnostics show the limit and the kernel's drop count for UDP 47112, with advice when the limit is too low.
- The VPN's own TCP stack now auto-tunes its windows up to 8 MB, so one transfer is no longer capped at about 10 MB/s on a 100 ms path (phone away from home).

## Internet name and HTTPS certificate
- **More free dynamic DNS services.** Settings › Cluster › Connection › Internet name (DDNS), and a laptop's own name, can now be kept up to date by Duck DNS, deSEC, Dynu, dynv6, IPv64, FreeMyIP, Cloudflare (your own domain), No-IP, FreeDNS (afraid.org) or YDNS, besides a custom update address. Picking one shows what it offers for free, what to copy from it, and Sign up / Sign in / Keys buttons that open its pages. The Android app has the same list.
- **The certificate through the same sign-in.** For the services whose API can set TXT records (Duck DNS, deSEC, Dynu, dynv6, IPv64, FreeMyIP, Cloudflare), the cluster's certificate from Let's Encrypt (or ZeroSSL, Google) proves the name through that service, with no router port open and wildcard names allowed. "Automatic" tries it first; "Through the internet name's DNS service" uses only it; a "Get the HTTPS certificate through …" button sets this up in one click. No-IP, FreeDNS and YDNS have no such API on their free plans, so their certificate still comes by port 443 or 80.
  - The sign-in is kept like the Duck DNS token always was: in the cluster's signed settings, shown as "saved" only, left out of diagnostics, and listed among the secrets to change after a recovery. Dynu and IPv64 need a second key for certificates (Dynu's API key, IPv64's account API key), because their IP update password cannot set TXT records.
