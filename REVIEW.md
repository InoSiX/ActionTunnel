# Independent review and what was changed (0.2.0, second build)

You asked for Fable to evaluate the project. Fable could not run (this account needs usage
credits for it), so the same review brief went to the default Claude model instead. It reported
16 main findings plus some low-severity items. The fixes below were applied, then re-tested:
26 of 26 checks pass in a two-node test with Go's race detector on (no data races).

## Critical
| # | Finding | Status |
|---|---|---|
| C1 | Release signing key and Android keystore were inside the source tree | **Fixed.** Both rotated and moved out of `source/`; the first zip's keys are revoked. Updates now also refuse downgrades, and the signed manifest includes the channel and an expiry date. |
| C2 | "Leave site" or "Remove device" froze the node (logging took the main lock) | **Fixed.** Logging has its own lock. A re-adopted node no longer leaves again. Tested: remove → it leaves → re-add → it stays. |
| C3 | Job and schedule grants worked as year-long keys to the user's full authority | **Fixed.** Grants now must be scoped and are tied to their job, schedule, saved job or rule (deleting it voids the grant). They open only the file, power and script endpoints; scripts need an explicit scope. Grants are never sent in API answers. Peer job creation and job execution check every location against the grant and the owner's current permissions. |

## High
| # | Finding | Status |
|---|---|---|
| H1 | Replicated records were unsigned; removed nodes kept peer access | **Fixed.** Scripts, schedules, alerts, storage, connectors, settings, saved jobs, devices, wake devices and labels must be signed by a user holding the matching permission. Only live nodes are accepted as peers. *Not done:* rotating the site key when a node is removed. |
| H2 | "Add storage" permission gave SYSTEM-level file access and command execution | **Fixed.** Mounted-path and custom cloud storage are master-only, and paths stay inside their folder. Cloud types are allowlisted and dangerous rclone settings are refused. Saved passwords are reused only for the same server and account. New accounts get no storage access by default. |
| H3 | Windows tray channel was unauthenticated | **Fixed (HTTPS variant).** The service finds the caller's Windows session from the TCP connection owner. Results are accepted only from the session that received the command. The setup code is never sent to the tray: "Show setup code" asks for administrator rights. The tray pins the certificate fingerprint the service publishes in HKLM. *Not done:* the named-pipe redesign. |
| H4 | A standard user could pre-create the data folder and plant a vault key | **Fixed.** The folder gets owner SYSTEM and a protected DACL before first start. A vault key not protected by Windows is refused. |
| H5 | Approvers could not approve; the master could lose user management; master demotion | **Fixed** (all three). |

## Medium
| # | Finding | Status |
|---|---|---|
| M1 | Phone sessions belong to one node, so the phone is logged out when that PC sleeps | **Fixed in 0.3.** At password sign-in a paired phone receives the account key, kept in the Android Keystore. When another device answers, the phone signs in there with that key. The phone must still be paired and the account active. Signing out clears the key. |
| M2 | Pairing codes could be brute-forced or reused | **Fixed.** Lockout per address, all codes voided after repeated wrong guesses, codes normalised. |
| M3 | Adoption sent the whole site database | **Fixed.** Only users, devices and settings are sent; the rest syncs. The adopting device records the new node's certificate. *Not done:* a key-exchange protocol (PAKE). |
| M4 | Sign-in floods could exhaust memory; setup codes could be guessed | **Fixed.** Password hashing is limited to two at a time. Ten wrong setup codes make a new code. No more sleeping while holding the lock. |
| M5 | Windows junctions escaped published folders | **Fixed.** Links, junctions, alternate data streams and reserved device names are refused. |
| M6 | Wake-on-LAN could target a Wi-Fi or virtual adapter | **Fixed.** Each device remembers its physical adapters, wired first; the phone sends the packet to all of them. |
| M7 | Firewall rules too broad | **Fixed.** Private and domain networks only; discovery from the local subnet only; the any-port UDP rule is gone. |
| M8 | Security settings changeable by "configure devices"; a malformed request crashed the node | **Fixed.** Those settings need master or user management; values are clamped; the crash is fixed. |

## Low
| Finding | Status |
|---|---|
| Data races | Fixed: the Wake-on-LAN summary lock, and job snapshots in API answers |
| A duplicate answer could hang a job action | Fixed |
| Tray commands without a session went to whoever asked first | Fixed: they go to the console session |
| Installer printed the setup code too early | Fixed: it waits for the code |
| SFTP host keys | Pinned when you press Test before Save |
| Push tokens last a year and ignore device revocation | **Fixed in 0.3.** Tokens last 14 days and are renewed on connect. A site device closes streams from removed phones. Every push lists removed phones, so a gateway outside the site drops them too. |
| Site key unchanged after removing a device | **Fixed in 0.3.** Removing a device makes a new site key and sends it to the others. A device that was offline fetches the new key with a call signed by its own key. The removed device can still learn that it was removed, and nothing more. |
| Device-to-device calls proven only by the shared site key | **Fixed in 0.3.** Every call is also signed with the calling device's certificate key and checked against the key in its device record. Knowing the site key alone is no longer enough to act as a device. |

## Also fixed after a real first run
Opening the tray window before the service was installed showed "localhost refused to connect".
The window now detects a missing or stopped service and offers **Install now** or **Start the service**.
