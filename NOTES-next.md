# Action Tunnel (next release)

## Wake, then install or index
- **Wake › Install**, **Wake › Install › Sleep** and **Wake › Index** now run on the Cluster Master, not in the app. You can close the app or update the PC you are on; the steps go on, also after the Cluster Master restarts.
- You get a notification when a step fails (did not wake, could not check, install failed, not put back to sleep).
- A woken PC is held awake while it updates, indexes or takes part in a transfer, instead of dozing off after about two minutes. This works once the woken PC itself runs this version.

## Cluster Masters update together
- Updating the Primary or the Secondary Cluster Master updates both, one after the other, however the first was updated and even with automatic updates off. This starts with the first update after both run this version.

## Pop-out windows
- The tabs of the popped-out **Transfers** window (Active, Saved and scheduled, PC backups, Done) can be selected again.
- **Details** on a transfer opens again, in the pop-out, on Home and in the main window.
- Buttons in a pop-out that lead to another page (Open Files, Open File Drop) now open it in the main window.
