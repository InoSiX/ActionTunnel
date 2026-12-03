# Action Tunnel 0.7.6

## Fixes

**Mumla said "wrong password" when opened from Action Tunnel**
The sign-in ticket contained colons, and Mumla cuts a password at the first colon. Tickets are now letters and digits only, and older tickets are still accepted.

**Mumla did not connect away from home**
Mumla was only given the home addresses. It now also gets the internet name (DDNS) with the router's outside voice port. The Primary Cluster Master opens TCP 64738 on the router itself (UPnP) when the outside port is the usual one.

**"Sign in again to start transfers"**
This appeared when a copy was started through another device. Requests passed between devices carried no permission for the copy. A signed grant now travels with them, and the check that showed the message is gone.

**DSM opened from a tile brought up the ASUS router window instead**
Windows in the Windows app were matched by the device that hosts them, so two addons on one device shared a window. Each page now has its own window.

**qBittorrent kept showing "Establishing connection"**
One slow or failed refresh replaced the whole view. Now:
- The last good view stays.
- The badge turns to *Reconnecting…* until the next answer.
- Changing an addon's rules or name no longer restarts its connection.

**GPU tile showed "–"**
The graphics-card name was not recognised (for example "NVIDIA GeForce …"). The tile now shows core temperature and utilisation first.

**Other fixes**
- **Hottest sensor:** text no longer cut off.
- **Tiles with a scroll bar:** values keep a gap from the scroll bar.
- **Sleeping devices:** shown as *Asleep*, not *Offline*.
- **Publish a folder:** had two Browse buttons; now one.
- **"This is the root":** the warning appears only for NAS devices.
- **Windows app Transfers window:** updates every 5 seconds without reopening it.

## Connections away from home

- **Automatic switch to the internet name:** when the phone is not on the home network (not on Wi-Fi or Ethernet in the same subnet as a device), it uses the internet name at once.
- **Outside ports:** Settings › Site › Outside ports sets the port the router forwards for each of voice, VPN and the relay (TURN), for when those are forwarded to different port numbers.
- **Web interfaces:** HTTPS and HTTP are both tried, and the one that answers is remembered for the whole site.
- **Device connection setting:** "How phones reach it from outside" is now "How other devices reach it away from home", with an explanation under each choice:
  - *Direct:* the router forwards this device's own port.
  - *Through the Cluster Master:* nothing to open on the router.
  - *VPN only.*
  - *Home network only.*
- **Certificates (Android, VPN screen):** you can choose which other certificates the app and VPN accept:
  - one from a public authority (such as Let's Encrypt) for the name,
  - a self-signed one (remembered the first time),
  - an expired one,
  - whatever the server sends.

  The devices' own certificates are fetched from the cluster automatically, as before.

## Transfers

- **Copying starts at once:**
  - Folders are listed in the background.
  - Each file is checked while the next one copies.
  - Files that fail are tried again, up to three times in all.
- **Each transfer shows the path it takes:** home network, VPN, through the relay or over the internet.
- **Transfers window:**
  - Live, with *Minimize* (it docks along the bottom) and *Pop out*.
  - Starting a transfer opens the dock by itself.
- **Prompts:** buttons are always *Cancel*, *Move*, *Copy*, on the right.
- **Dropping files on the Windows app** asks the same way. *Move* sends the originals to the Recycle Bin after the upload.
- **The open folder is watched while it is shown:**
  - Changes appear by themselves.
  - Only that folder is watched, not its subfolders.

## Remote screen

- **H.264 video over WebRTC:**
  - The PC encodes with the H.264 encoder built into Windows (Media Foundation).
  - The picture arrives as a real video stream, smoother and lighter than before.
  - If the PC cannot encode H.264, it sends pictures as before.
- **Keys:**
  - They reach the PC whenever its window is the one in front, not only while the picture has the focus.
  - In full screen the browser also passes Esc, Alt+Tab and the Windows key.
  - Keys are sent as scan codes, which games read.
- **Game mode:** locks the pointer so that mouse movement turns the camera in games.
- **Game controllers:**
  - Each one appears on the PC as an Xbox controller.
  - This needs the free ViGEmBus driver on the PC; the viewer explains this if it is missing.

## Voice

- **Microphone and speakers (Windows app and browsers):**
  - Choose them from a list; the ones in use now are selected.
  - Test each: a level bar plus hearing yourself, and a test sound.
- **Push-to-talk key:** you can change it. In the Windows app it works while another program is in front.
- **Android:**
  - Choose Phone, Speaker or Bluetooth.
  - By default it uses a connected Bluetooth headset, otherwise the speaker.

## Universal clipboard

- **Opening:** opens just below its button.
- **Filter:** by the device each item came from.
- **Text only:** a note says so.
- **Send every copy from this PC (Windows app):** a switch in the window itself.
  - Ctrl+C anywhere then sends the text by itself.
  - Copies that password managers mark as private are never sent.

## Android

- **Apps footer:**
  - The edit button is three dots at the right of the *Apps* title.
  - The footer has a border along its top and bottom.
- **Profile:**
  - The profile button shows your picture.
  - It holds QR codes for the site address, signing in as you on another device and pairing a device.
- **Speed test between devices:** under Tools.
- **Phone backup:** now in *Backups*, next to Folder sync.
- **Videos and music in Files:** *Play* opens them in the app with ComposeMediaPlayer.
- **Network map:**
  - A legend for line kinds and colours.
  - "!" on a line means a problem; tap it.
  - Every problem is listed under the map.

## Other additions

- **Network map (web):**
  - Hovering a "!" says what is wrong and how to fix it.
  - The legend explains red and "!".
  - A list under the map gathers every problem; tap one to show it.
- **System information:** for each device (Windows, Linux, DSM), from the device dialog, the Monitor page, or a double-click on a tile.
- **Double-click a tile for details:**
  - Storage tiles open a treemap with boxes sized by space used.
  - CPU, memory, temperatures, fans, GPU, network and processes show their full figures.
- **To-do list tile:**
  - Checkboxes.
  - Long items scroll inside the box.
- **Performance dashboard:** graphs stacked (CPU, memory, GPU or temperature).
- **Profile GIFs:** up to 5 MB.
- **Update dialog:** no longer shows the update command.

## Pi-hole

The Pi-hole addon now runs its own Pi-hole on the device chosen for it, which can only be the Primary or the Secondary Cluster Master.
- **Where Docker exists** (Linux, Synology Container Manager, Docker Desktop), it uses the official pihole/pihole image.
- **Otherwise,** on Raspberry Pi OS, Debian or Ubuntu, it uses Pi-hole's own unattended installer.
- **Web interface:** uses port 8053, so port 80 stays free.
- **VPN clients:** use it for DNS by themselves.
- **Devices at home:** the addon shows which address to give the router as DNS server.

Pi-hole addons made before 0.7.6 keep pointing at their own Pi-hole.

## Answers

**What does "How phones reach it from outside" do?**
It is each device's connection mode: how other devices reach it away from home.
- **Direct:** the router forwards the device's own port, by UPnP or by hand, so devices connect straight to it.
- **Through the Cluster Master:** traffic goes via the Cluster Master's relay, and nothing has to be opened on the router.
- **VPN only:** reachable only over the Action Tunnel VPN.
- **Home network only:** reachable directly only at home; away, it still goes through the Cluster Master.

It now covers every device, not only phones, and the screen explains each choice.

**Can Ctrl+C send to the universal clipboard by itself?**
Yes, on Windows PCs: turn on *Send every copy from this PC* in the clipboard window. Android does not let apps read the clipboard in the background. In a browser, pages may read it only when you ask (*Send my clipboard*).

**Why were there two Browse buttons when publishing folders?**
An older button was left in the form next to the newer field. It is removed.

## Notes

- **Remote screen video:** H.264 needs the Media Foundation H.264 encoder. Windows N editions need the Media Feature Pack; without it the PC sends pictures as before.
- **Game controllers:** need ViGEmBus installed on the PC that is being controlled.
- **Media player:** ComposeMediaPlayer is used in the Android app. The web interface and the Windows app (WebView2) play videos in their built-in player, since ComposeMediaPlayer is a Kotlin library.
