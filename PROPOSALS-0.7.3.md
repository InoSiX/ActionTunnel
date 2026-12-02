# Action Tunnel 0.7.3: Mumla evaluation and the six feature proposals

This covers the two items in the 0.7.3 request that are decisions rather than fixes: Mumla on
Android, and the six product proposals. The fixes themselves (sign-in page, website backup,
saved-copy viewer, network map) are listed at the end.

## Mumla for Android voice

**Recommendation: don't embed Mumla. Hand calls off to Mumla if it is installed, and build the
native voice screen on Android's own Opus codec.**

| | Embed Mumla / Humla | Hand off to an installed Mumla | Native screen on Android's Opus codec |
|---|---|---|---|
| Licence | Mumla and its Humla library are **GPL-3.0**. Linking them in would make the whole APK GPL-3.0. Action Tunnel is Apache-2.0 | None: a separate app | None: Opus is in the platform |
| Work | Large: Humla brings its own native Opus/CELT/Speex builds, a service, and its own server/certificate handling | Small: one button that opens a `mumble://` link | Medium: re-use the existing voice WebSocket on the device, encode and decode with `MediaCodec` "audio/opus" (encoder and decoder are in Android 10, our minimum) |
| Sign-in | Would need the cluster ticket wired into Humla | `mumble://account:ticket@host:64738/` works, because the server already accepts a ticket as the password (`mumble_server.go`, `authenticate`) | Already done: the device signs a ticket |
| Away from home | Port 64738 is home network/VPN only (question 33) | Same: only with the Action Tunnel VPN on | Works anywhere: audio goes through the device the app already talks to |
| Catches | Licence | Tickets last 5 minutes, so Mumla cannot reconnect after a drop without a new link. Mumla asks once to trust the self-signed certificate | Echo cancellation: use `AcousticEchoCanceler` and `VOICE_COMMUNICATION` audio |

Suggested order: (1) an **Open in Mumla** button now, with a longer-lived per-phone ticket (for
example 12 hours, bound to that phone's device ID) so Mumla can reconnect; (2) the native
screen, which replaces the WebView voice page and closes open question 31.

Not built in this change: it needs a phone to test the `mumble://` hand-off and the audio
path, and the ticket lifetime is your call.

## The six proposals

Each rated by what Action Tunnel already has, what is new, and the size of the job. **S** is
about a release, **M** two releases, **L** three or more.

### 1. Universal clipboard and Quick-Drop: **M**
- **Have:** the phone inbox (`inbox.go`, sending files to a phone), the chat file upload to
  the Cluster Master, push notifications (own gateway, ntfy), relaying through the Cluster
  Master from anywhere.
- **New:** a "drop" record (text, link, code or file reference) addressed to a device or
  account; a share-sheet target on Android ("Send to Action Tunnel"); a tray-menu entry and
  hotkey on Windows; on Linux and NAS, a drop folder. 2FA codes should expire after 60 seconds
  and never be stored in synced records, only passed device-to-device.
- **Caution:** automatic clipboard *sync* in the background is blocked by Android 10+ (apps
  cannot read the clipboard unless they are in front). Make it one-tap "send", not silent sync.

### 2. Automatic phone photo backup: **M**
- **Have:** the Android app's file upload to published folders, `thumbs.go` (thumbnails),
  Files viewer.
- **New:** a WorkManager job (Wi-Fi + charging constraints) reading MediaStore; deduplication
  by SHA-256 kept in a small index next to the destination; a date timeline view in Files;
  "free up space" that deletes only files confirmed present (size and hash) on the
  destination, through Android's `createDeleteRequest` confirmation.
- **Caution:** Play Store policy on background media access; "All files access" is not needed
  for MediaStore photos.

### 3. Cluster Apps (LAN web apps as tiles): **M**
- **Have:** `webui_proxy.go` already relays a device's own web interface (DSM) from outside
  with a one-time link and an 8-hour cookie bound to one device. That is most of the
  mechanism.
- **New:** an "app" record (name, LAN URL, icon, who may open it); generalise the proxy from
  "this device's DSM" to "any LAN URL that this device can reach"; one proxy port per app or
  one port with host-based routing; per-app permission in Admin.
- **Caution:** apps that hard-code their own URL or use WebSockets (Home Assistant, Proxmox
  noVNC) need WebSocket pass-through and `Host`/`Origin` rewriting; test each named app.
  This is also the riskiest proposal security-wise: every proxied app becomes reachable
  from the internet behind Action Tunnel's sign-in, so the sign-in must be enforced at the
  proxy for every request, not only the first.

### 4. Cluster Recipes (When → If → Do): **L**
- **Have:** schedules with steps (`SchedRec`: When + Steps), threshold alerts (`AlertRec`),
  presence, Wake-on-LAN, power, scripts, transfers, and the OctoPrint, qBittorrent and
  Pi-hole connectors.
- **New:** an event bus (today alerts poll, schedules fire on time only), event sources
  (connector state changes, presence changes, job finished, SMART/temperature), conditions,
  and a builder UI. The schedule's step runner can execute the "Do" part.
- **Suggestion:** ship it as "schedules can also start on an event": one new trigger type at
  a time, starting with the three examples given.

### 5. Expiring guest share links: **S**, the best first pick
- **Have:** signed tickets for saved-website viewing (`webTicket`, cluster-key MAC, expiry),
  streaming downloads through the Cluster Master, the Deployment invite link pattern.
- **New:** a "share" record (location, expiry, optional PIN, download cap, created by), a
  public `/s/<id>` page on the Cluster Master with a PIN form, a download counter, and
  revoke. Saved website copies can use the existing viewer.
- **Caution:** rate-limit PIN attempts per link; the page must be reachable from outside
  (it is, through the cluster address).

### 6. Split cluster roles and the weekly Cluster Pulse: **M** (roles), **S** (pulse)
- **Roles:** today one device (the Cluster Master) holds VPN, chat, voice and relay together,
  picked by `relayOrderFull`. Splitting needs a role → order map in settings, each service
  checking its own role holder instead of `relayHolder()` (VPN, chat, Mumble,
  `storage_ext`), and the map showing several holders. The relay role must stay with the
  device the router forwards to.
- **Pulse:** the data exists (uptime from presence, SMART in metrics, storage usage, job
  history). It needs a weekly schedule, a summary builder, and delivery through the
  existing push and chat. Start here: it is small and visible.

### Suggested order
1. **#5 Guest share links** (S): builds on tickets that already exist, useful at once.
2. **#6 Cluster Pulse** (S), then role pinning (M).
3. **#3 Cluster Apps** (M): the proxy exists; needs the security work above.
4. **#1 Quick-Drop** (M), **#2 Photo backup** (M): both mostly on Android.
5. **#4 Recipes** (L): the largest; grow it from schedules.

## Fixed in this change

- **Sign-in page:** the package box is now a separate card **below** the sign-in card
  ("Deployable Packages"), rolled up by default except on Android. The sign-in page placed
  the two cards side by side because the page was a flex row; it is a column now, with
  space between them. The Windows button's long label and file name ran into each other
  because buttons never wrap; package buttons now put the file name and size on a second
  line.
- **Website backup "Links to follow: 0" saved the whole site:** 0 was taken as "not given"
  and replaced by 3, both in the form (`x.depth||3`) and on the device (`if Depth == 0`).
  0 now means "only this page and what it uses".
- **Saved copies never appeared:** the device wrote the saved-copy record unsigned, and the
  record check refused it as an unknown kind, silently. Fixed; removing a copy is now a
  signed request.
- **Viewer in Activities › Website backup:** **View** opens the copy inside the page, with
  Back, First page, Pop out and Close; the pop-out window is still there. Links to pages
  that are not in the copy show a red ✕, and clicking one explains it and offers the live
  page instead of leaving the copy.
- **Network map (web and Android):** "Relay holder" is now "Cluster Master" throughout. The
  Cluster Master is always in the middle. When the primary is offline it stays on the left
  with a red **?**, and the stand-in is labelled. The secondary waits on the right while not
  in use. The arrows work as before.
