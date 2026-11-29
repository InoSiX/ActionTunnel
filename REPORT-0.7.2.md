# Action Tunnel 0.7.2 — test report: how devices transmit data

Prepared while building 0.7.2. It covers how data moves between the apps and the devices, a
three-device test with and without the Cluster Master as a relay, what the UI checks found, the
web/Windows/Android parity review, and the OctoPrint plugin evaluation you asked for.

## What could and could not be tested here

This was done in a Linux cloud container, so there is **no Windows machine** to install the
Windows package on. What was done instead:

| Part | How it was tested |
|---|---|
| The service (`ActionTunnel.exe` on Windows) | The same Go code built for Linux, three instances running at once (below). The Windows build was compiled, not run. |
| The Windows app | It is the web interface inside a WebView2 window. The same pages were driven in Chromium (Playwright) at desktop and phone widths. The app's own C# (window, tray, pop-outs) was compiled, not run. |
| The web interface | Signed in on one device and used to reach the other two, as you would from outside. |
| Android | Compiled. The new tile, widget and full interface were not run on a phone. |

So the networking and UI results below are real, but anything Windows-specific (sensor helper,
PawnIO, WebView2 pop-out transparency, firewall rules) is checked by reading and compiling only.

## Test setup

Three nodes on one host, each running as its own user, so traffic between two of them could be
blocked with firewall rules (`iptables` owner matches) while both could still reach the third:

| Node | Role | Port |
|---|---|---|
| Node-A | Cluster Master (relay holder), hosts chat and voice | 47110 |
| Node-B | Ordinary node; the "client" side: the browser and the test scripts sign in here | 47120 |
| Node-C | Ordinary node | 47130 |

Each published a `Share` folder holding a 20 MB random file. Scenario 1 left everything open
(direct). Scenario 2 blocked B→C and C→B, so B and C could reach each other only through A.
Scenario 3 removed the block again to check that the direct path comes back.

## How data moves

```
 browser / Windows app / Android app
        │  HTTPS (session cookie or token)
        ▼
  the device the app is connected to (Node-B here)
        │  HTTPS between devices, TLS pinned to the far device's certificate
        │  + cluster-key MAC + device signature + the user's signed assertion
        ▼
  the device that holds the data or runs the command (Node-C)
```

- **Every device listens on one HTTPS port** (47110 by default). Its certificate is self-signed
  and identified by its SHA-256 fingerprint, recorded in the cluster's device records. Devices,
  phones and the Windows app accept only those fingerprints (pinning), never a name or CA.
- **A call to another device** carries three proofs: a MAC with the cluster key (the device is in
  the cluster), the calling device's own signature (which device it is), and the **user's signed
  assertion** (ed25519, valid 2 minutes, for that one device, method and path). The far device
  checks the user's permissions itself, so a compromised device cannot act beyond the user.
- **Two kinds of call**:
  - *Addressed to a device* (Monitor, Task Manager, power, remote screen setup): the page sends
    `X-AT-Node`, its device forwards the call, the answer is labelled with the device that
    answered (`X-AT-Responder`).
  - *Routed by location* (Files: `/api/fs/*`): the path names the device, e.g.
    `n/<device>/Share/…`. The connected device fetches it and answers **in its own name**. In
    0.7.1 this answer was labelled with the far device's name, and the page refused it:
    **that was the "SiX-MegaServer answered instead of SiX-PC" error** in the Windows app. Fixed.
- **Downloads and previews** stream through the connected device (256 KB chunks, no temp file).
- **Copy jobs run on the device that starts them.** A job from C to A started on B moves the
  bytes C → B → A (the queue shows "on Node-B"). See recommendation 1.
- **Records** (users, devices, settings, jobs, addons…) sync between devices every 30 seconds;
  each is signed by the user who changed it.
- **Chat**: the apps long-poll `/api/chat` on the Cluster Master; IRC programs use TLS 6697.
- **Voice (new)**: the page talks to its own device over a WebSocket; that device holds a Mumble
  TLS connection to the Cluster Master (port 64738), with a 5-minute ticket signed by the
  cluster key instead of a password. Voice is Opus inside that connection.
- **Remote screen**: WebRTC (direct when possible, TURN on the Cluster Master otherwise).
- **VPN**: WireGuard over UDP 47112 to the Cluster Master.

### New in 0.7.2: through the Cluster Master when a device cannot connect directly

Before 0.7.2, when B could not open a connection to C, everything addressed to C failed, even
with the Cluster Master able to reach both. Now the connection itself falls back:

1. B tries C directly (4-second limit).
2. If that fails, B opens a TLS connection to the Cluster Master (pinned to *its* certificate),
   signs a request `GET /api/peer/hop?to=C`, and the Cluster Master connects to C and splices the
   bytes (HTTP 101, then raw TCP).
3. B then runs **its own TLS session to C through that stream**, pinned to C's certificate. The
   Cluster Master only sees encrypted bytes.
4. For two minutes B goes straight to the hop; after that, idle hop connections are closed and
   the next call tries direct again. The log says when a device switches either way.

This sits under every device-to-device call (commands, Files, downloads, jobs, sync, presence),
so nothing else had to change.

## Results

Times are from one host over loopback, so they show that each step works and roughly what it
costs, not real network speed.

| Function, from Node-B's session | Direct | B↔C blocked (via A), 0.7.1 code | B↔C blocked (via A), 0.7.2 | Direct again |
|---|---|---|---|---|
| Monitor readings of C (addressed) | OK, 3 ms | **failed (502)** | OK, 5 ms | OK, 4 ms |
| Files: list C's folder (by location) | OK, 2 ms | from the saved index only | OK, 2 ms | OK, 2 ms |
| Download 20 MB from C (SHA-256 checked) | OK, 104 ms | **failed (502)** | OK, 82 ms | OK, 102 ms |
| Monitor readings of A | OK, 3 ms | OK | OK, 3 ms | OK, 3 ms |
| Files: list A's folder | OK | OK | OK | OK |
| Download 20 MB from A (checked) | OK, 87 ms | OK | OK, 82 ms | OK, 104 ms |
| Copy job C → A with verify, started on B | OK, ~1 s | **failed: "Node-C is asleep"** | OK, ~1 s | OK, ~1 s |
| Chat message to the Cluster Master | OK, 2 ms | OK | OK, 2 ms | OK, 2 ms |
| Voice: B talks, C hears (server on A) | OK | OK | OK | OK |

- Every location-routed answer now comes back as Node-B (`X-AT-Responder`), which the page
  accepts, and every addressed answer as the device asked. No answer under the wrong name.
- Logs confirmed the path: "Node-C is not reachable directly …; going through the Cluster
  Master" while blocked, then "Node-B answers directly again" about 90 seconds after unblocking.
- Voice: two clients joined the Cluster Master's server through their own devices with no
  address or password typed; a frame sent by B arrived at C tagged with B's session.
- Sign-in links: a link made for an account signed a fresh browser in once; a second use was
  refused; a plain link still only downloads.
- Voice server switch: turning it off in Settings made the page report it off within seconds.

## UI checks (web interface, which is also the Windows app)

All pages were opened signed in, at 1366×860 and 390×844, checking for elements past the screen
edge, clipped text and script errors.

| Found | Fixed |
|---|---|
| Files at phone width: the **Name column collapsed to nothing** (fixed Type/Size/Modified widths took all the room) | Type and Modified step aside below 520 px; names show |
| Device tabs cut to "Node-B (thi…" / "SiX-PC (this d…" | The name gets the room; "this device" on a second line |
| Deploy On share dialog showed links cut to "…?…" | The whole link wraps, with Copy |
| Settings page: one 403 in the console (a call the page makes for an optional section) | Harmless; left as is |
| The shortcut-bar handle overlaps the right edge of fields at phone width | Not changed (cosmetic) |

No other overflow or clipping was flagged by the automated check.

## Parity: web and Windows app vs. Android

The Windows app *is* the web interface, so they match. Android had native screens for the most
used parts, but about 60 of the web interface's functions had no Android screen at all: remote
shell, voice, saved jobs and schedules, labels, two-factor setup, disk usage and delete, file
search, network tools (speed, connections, adapters), diagnostics bundle and logs, pairing other
phones, adopting and removing devices, config export/import, PC backups, certificate import and
others.

0.7.2 closes that gap with **More › Full interface**: the cluster's web interface inside the
Android app, laid out for the phone, signed in with the app's own session and accepting only the
cluster's pinned certificates (so it works away from home exactly as the app does). **More ›
Voice** opens it on cluster voice with the microphone. Native Android additions this release:
the VPN tile and widget, temperature renaming, sign-in links in Deployment, and the PawnIO fix.

Still native-only gaps worth doing later: a native voice screen (Opus), and native screens for
the items above if you use them often from the phone.

## OctoPrint plugins: evaluation (nothing built)

What OctoPrint offers to an outside program:

- **Which plugins are installed**: `GET /api/plugin/pluginmanager/plugins` (needs an admin API
  key) lists them with versions. Easy to show.
- **Plugin APIs**: plugins that implement OctoPrint's *SimpleApiPlugin* answer
  `GET /api/plugin/<id>` and accept commands with `POST /api/plugin/<id>`; *BlueprintPlugin*s
  have their own routes under `/plugin/<id>/`. The addon already uses one this way (PSU Control,
  for the printer power switch).
- **Plugin settings**: in `GET/POST /api/settings` under `plugins.<id>`.
- **Plugin screens**: these are Knockout.js templates injected into OctoPrint's own page (tabs,
  sidebar panels, navbar items). They cannot be lifted out and shown on their own.

So:

| Approach | Effort | Result |
|---|---|---|
| List installed plugins (name, version, enabled) in the addon | Small | Useful overview |
| "Open in OctoPrint" per plugin: the existing router-page window, opened at that plugin's tab (`#tab_plugin_<id>`) | Small | Every plugin's own screen, one click away |
| Native cards for a few popular plugins through their APIs (e.g. Bed Visualizer mesh, DisplayLayerProgress layer/height, PrintTimeGenius estimate, Spoolman/Filament Manager spool, Octolapse status, Obico/Spaghetti Detective state) | Medium per plugin | Their data in the addon, phone and dock |
| Generic, automatic import of any plugin's UI | Not feasible | Their UIs only exist inside OctoPrint's page |

Recommendation: the first two together, then native cards only for the plugins you actually run
(the installed list tells which).

The "not connected to OctoPrint (or busy)" message is replaced by the actual state: printer
switched off, powered but not connected (press Connect printer), lost after an error, or
connecting. The addon's tab and shortcut now show your OctoPrint server's own icon, fetched from
your instance (the drawn mark stays as a fallback).

## Recommendations

1. **Run a copy job on its source or destination device** when both ends are other devices. Today
   a C→A job started from B streams through B (twice the traffic, and B must stay awake).
2. **Show the path in the app**: the service knows when it is going through the Cluster Master
   (`hopping()`); Monitor or the network map could show "via Node-A" on the device.
3. **Voice on Android natively** if you use it often (the full interface works, a native screen
   would use less battery).
4. **Test on real Windows** before relying on: the pop-out transparency fix (pointer from the
   window's bounds), the new firewall rule for chat and voice (TCP 6697 and 64738, home network
   and VPN only), and the PawnIO install button.
