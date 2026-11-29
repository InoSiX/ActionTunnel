# Open questions (saved for later; defaults chosen so work could continue)

| # | Question | Default used for now |
|---|----------|----------------------|
| 1 | Product name: "Windows" is a Microsoft trademark. What should ship? | "Action Tunnel" everywhere |
| 2 | Second agent platform after Synology: Raspberry Pi or QNAP? | Raspberry Pi (.deb, arm64 binary already built) |
| 3 | Windows versions: 10/11 only, or Windows Server too? | 10 22H2 and 11; Server 2019+ untested |
| 4 | Minimum Android version | Android 10 (API 29) |
| 5 | Who may pair devices? | Master plus anyone given "Pair devices" |
| 6 | One phone managing several sites? | Yes, built in |
| 7 | Bundle the PawnIO sensor driver, or separate download? | Not bundled. 0.4.0 can start the official installer from GitHub (namazso/PawnIO.Setup) on the PC, with the Windows prompt |
| 8 | Firebase (FCM) push, or only the self-hosted gateway? | Self-hosted gateway only (plus ntfy, webhook, email). FCM needs your own Firebase project and a rebuilt app |
| 9 | Update server: where will signed releases be hosted? | GitHub InoSiX/ActionTunnel (0.4.0). The repository is private: make it public, or give devices a read-only token in Settings › Updates |
| 10 | Code-signing certificate for the Windows installer and binaries | Unsigned; SmartScreen will warn until signed |
| 11 | Play Store: replace the generated release keystore with your own? | A generated keystore signs this build; use your own for the store |
| 12 | Licensing model (free tier / paid remote access) | Not implemented |
| 13 | rclone for cloud storage: bundle rclone.exe with the installer? | Not bundled; put rclone.exe next to ActionTunnel.exe |
| 15 | VPN address range for phones and PCs | 100.88.0.0/16 inside the tunnel (unlikely to clash with home networks); UDP 47112 |
| 16 | Windows firewall on Public networks | Allowed by default since 0.5.0 (encrypted, pinned); Settings › Connection limits it to Private |
| 17 | VNC server to offer on Windows | TightVNC 2.8.85 (GPL, free). RealVNC or UltraVNC could replace it |
| 14 | Relay: byte-level splicing (end-to-end TLS through the relay) vs. the current API-level relay where the relay holder, a trusted site member, forwards authenticated requests | API-level relay |
| 18 | Cloud sign-in pages name "rclone": register Action Tunnel apps with Google, Microsoft and Dropbox? | Not registered. The Add dialog accepts your own app ID and secret; without them the consent page says rclone |
| 19 | The Windows installer is unsigned: SmartScreen warns on first run, and Windows shows "Unknown publisher" | Unsigned (see 10). Sign `ActionTunnel-x.y.z-Setup.exe` with your certificate before publishing |
| 20 | "All files access" (MANAGE_EXTERNAL_STORAGE) is restricted on Google Play | Fine for the APK from GitHub; for the Play Store, keep only picked folders |
| 21 | Opening files on a PC from another device needs which permission? | "Control processes" on that PC (starting a program is the same power) |
| 22 | Remote desktop over WebRTC | **Done in 0.6.8** with JPEG frames over a WebRTC data channel (pion/webrtc in the service, capture and input in the tray app, TURN on the relay holder). Open: H.264 video through Media Foundation for lower bandwidth; Android viewer; clipboard |
| 23 | Deleting from a whole disk (Disk usage on Monitor) | Master only; volume roots, system and program folders and Action Tunnel's own folders are refused. Published folders follow the normal "Write, rename, delete" permission |
| 24 | Phone screen control: Android allows input only through an accessibility service; Google Play restricts those to accessibility uses | APK from GitHub: fine. For the Play Store, the control part may need to be dropped (view-only stays) |
| 25 | Phone as a *source* in Files (browsing the phone's own files from a PC) | Not done: the phone is a destination; its files are sent from the app (Files › This phone) |
| 26 | Remote shell has no terminal emulation (no full-screen programs, no prompts that wait for a key) | Line-based shell over HTTPS long polling |

| 27 | Chat: should IRC programs from outside the home reach port 6697 (UPnP / router forwarding)? | Not forwarded. Home network and the Action Tunnel VPN only; the apps reach the chat through the cluster from anywhere |
| 28 | Remote screen agent as SYSTEM (0.7.0) reaches elevated programs and the sign-in screen. Ctrl+Alt+Del needs Windows' *SoftwareSASGeneration* policy | Policy left as it is; Keys › Ctrl+Alt+Del works only where an administrator allowed it |
| 29 | Website backup: respect robots.txt? | Not checked: it saves sites the person chooses, at a modest pace (4 at a time). Pages built by scripts after loading are saved as delivered |
| 30 | Video previews in Files need ffmpeg on the device that holds the video | Not bundled; pictures work everywhere |
| 31 | Mumble voice: also in the Android app (native Opus)? | 0.7.2: through More › Voice (the full interface inside the app, with the microphone). A native screen is still open |
| 32 | Synology: the DSM window is now a DSM application (main.js). Keep the old iframe "legacy" entry as a fallback? | Replaced; the full web interface is one click away in the window's title bar |

| 33 | Voice server on the Cluster Master (0.7.2): port 64738 also from outside the home? | Home network and VPN only (Windows firewall rule limited to them; no router forwarding). The apps reach it through their own device |
| 34 | Sign-in links (0.7.2) for another account cannot carry that account's key | Such a session works on the device that made the link; other devices need that person's password once. Links for your own account work everywhere |
| 35 | OctoPrint plugins in the addon | Evaluated, not built: see REPORT-0.7.2.md |
