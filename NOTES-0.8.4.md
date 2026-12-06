# Action Tunnel 0.8.4 (draft)

## Master Recovery with a recovery card (replaces the recovery email)

- **Recovery card** (Settings › My account › Recovery key, and the first step after creating a cluster): 12 words and a QR code to print or write down. Only the master makes it, once. Devices keep only its public key; the words themselves are never stored anywhere.
- **Master Recovery** (`/#/recover` on any device you keep, or *Use the recovery card* on the sign-in screen; from the home network, the VPN, a paired phone, or the internet when web access from the internet is on):
  1. Type the 12 words or scan the card.
  2. Tick the phones, Cluster Nodes and computer VPN keys to revoke. Laptops and all phones are ticked by default.
  3. Type the master password. It stays the same; tick *Set a new master password* only if it is forgotten or was saved on a lost device. Two-factor sign-in for the master can be turned off here too.
  4. Print the new card (the one just used stops working), then *Recover the cluster*.
- What a recovery does, on every device, including ones that were asleep (they apply it within seconds of waking, before anything else they receive):
  - Everyone is signed out: browsers, apps, MCP tokens, sign-in QR codes and links, pairing codes, voice and IRC connections.
  - Revoked phones can no longer sign in, with their saved key or a password, and their VPN keys stop at once. They can be paired again later.
  - Revoked Cluster Nodes are removed and refused by every other device, under their old identity and certificate, and leave the cluster when they next connect. The cluster key is replaced. To add one back, reinstall Action Tunnel on it.
  - The master account gets a new key, because the old one may be on a lost device. Everything the old key signed is signed again with the new one, including the master's schedules, folder syncs and addon rules, so they keep working.
  - Anything a stolen device wrote into a device that was asleep is set aside (`quarantine.dat`) when that device wakes, and is never passed on.
  - The push key is replaced (unless an external push gateway is used), and web access from the internet is turned off if ticked.
- Under the hood: the card's words derive (Argon2id with the cluster ID) an Ed25519 key that signs a *recovery order*. Each order is accepted only for the next *cluster epoch* and only with a signature by the current card, names the next card, and lists every signed record that existed when it was made. Records carry their epoch in the signed data. Sessions, requests between devices and forwarded requests are tied to the epoch.
- Wrong cards count like wrong passwords: five, then ten minutes' wait for that address, and an alert.
- **Removed: the recovery email for the master account** (0.8.3). Its record, which held the master key sealed with the emailed secret, is deleted from every device on update. The admin-approved *Forgot your password?* for other accounts stays.

## Notes

- **Update every device before using a recovery.** A device on 0.8.3 or older does not understand recovery orders and stops syncing with recovered devices until it is updated.
- A lost card cannot be replaced without it yet. To replace a card you still have, run a recovery and revoke nothing (everyone signs in once more). A way back for the owner who lost the card too (on the Cluster Master's own screen) is planned.
- Planned next: *Lockdown* (stop everything at once from a signed-in device or the home network, before you have the card), a step-by-step wizard, per-phone VPN server keys, and keeping laptops out of the Cluster Master role.
