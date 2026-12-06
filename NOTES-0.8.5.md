# Action Tunnel 0.8.5

## Master Recovery, part 2

### Lockdown
- **Lock the cluster down** at once when a phone or computer is stolen and the recovery card is not at hand: Settings › My account › Lockdown (the master or a user manager, from anywhere), or *Lock the cluster down* on the sign-in screen (from the home network or the VPN, no account needed; three tries per address in ten minutes). From the internet without a signed-in account it is refused.
- On every device, including ones asleep when it started: everyone is signed out (browsers, apps, MCP tokens, sign-in codes and links, pairing codes, push streams, voice, IRC), nobody can sign in or pair, remote desktop tunnels close, the VPN, voice and IRC servers stop, and web access from the internet counts as off. Devices keep syncing with each other (only that), so the recovery order reaches all of them.
- The web interface shows only the lockdown screen, with *Use the recovery card*. The Android app goes back to its sign-in screen and stays paired.
- **Only a Master Recovery ends it.** Nobody can lift it otherwise, so someone who starts it from a stolen device hurts only themselves.

### The recovery wizard (`/#/recover`)
- Four steps: the card (type the words or scan the QR code), what to revoke, the master account, the new card.
- *Revoke every other device* is the default; *Choose which devices to revoke* lists phones and Cluster Nodes with when and from where each was last seen.
- The master password stays the same unless *set a new master password* is ticked.
- When it is done, the master is signed in on that browser, with *Pair a phone* and *Add a PC, NAS or Pi* right there.

### Lost the recovery card too
- On the Primary or Secondary Cluster Master (as chosen in Settings › Connection › The whole cluster; never a laptop), an administrator runs `actiontunnel -recover-local` (Windows: administrator Command Prompt; Synology/Linux: sudo over SSH). It prints a code that works once, for five minutes, from the home network. On a Synology NAS, the DSM window as a DSM administrator needs no code.
- With it, *Lost the recovery card too?* on the recovery page asks for a new card. Every device shows the request, and the new card replaces the old one **72 hours after each device first hears of it**. Until then the old card still works, and the request can be cancelled with the old card or with another local recovery code.
- Then run a normal Master Recovery with the new card.
- The local code never signs a recovery order and changes nothing else: a stolen device, even with administrator rights, cannot use it to take the cluster.

## Sign-in QR codes
- Two settings instead of one *Valid for*: *QR code works for* (how long it can be scanned) and *Sign-ins last* (counted from the scan; the device is signed out then). Both run from 10 minutes to 30 days, 30 minutes by default; sign-ins can also last *Forever* (until the code is revoked).
- *Number of uses*: once used up, further scans are refused, counted on every device.

## Notes
- Update every device before relying on Lockdown: a device on 0.8.4 or older ignores it.
- Not in this release (part 3): per-phone VPN server keys, keeping laptops out of the Cluster Master role.
