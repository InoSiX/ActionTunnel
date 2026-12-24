# Action Tunnel (next release)

## Wake, then install or index
- **Wake › Install**, **Wake › Install › Sleep** and **Wake › Index** now run on the Cluster Master, not in the app. You can close the app or update the PC you are on; the steps go on, also after the Cluster Master restarts.
- You get a notification when a step fails (did not wake, could not check, install failed, not put back to sleep).
- A woken PC is held awake while it updates, indexes or takes part in a transfer, instead of dozing off after about two minutes. This works once the woken PC itself runs this version.

## Cluster Masters update together
- Updating the Primary or the Secondary Cluster Master updates both, one after the other, however the first was updated and even with automatic updates off. This starts with the first update after both run this version.

## Play Together: H.265, and one screen capture for everyone
- Each guest gets **H.265** (a sharper picture at the same data rate) when their browser and the PC's graphics card support it, and H.264 otherwise. If H.265 shows no picture, the page reconnects with H.264 by itself.
- Everyone watching the same screen now shares one capture. Before, a second viewer could not capture it on the graphics card and fell back to a slower way.
