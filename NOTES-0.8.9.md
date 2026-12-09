# Action Tunnel 0.8.9 (not released yet)

## New
- **QR code shortcuts on Deployment.** The Deployment page has a **QR codes** button and card, and the **Deploy On…** dialog lists them too: **Site address** (the cluster's web address as a QR code for a phone's camera; it holds no password), **Sign in as a user** (a sign-in QR code, with the same "works for", "sign-ins last" and number-of-uses settings as Admin › Users) and **Join a device** (the code a new PC, NAS or Pi joins with, or pair a phone). The Android app's Deployment screen has the same three shortcuts.
- **The master and admins make sign-in QR codes for other accounts** from these shortcuts by choosing the account (anyone allowed to make sign-in codes: the master, user managers and people who may pair devices). Only the master can make one for the master account. On Android this account choice is also in the profile menu's sign-in QR code. Codes stay listed, and revocable, under Admin › Users.

## Fixes
- **MKV and AVI videos keep playing in the Pi/Linux app**, after a seek and without one. The player stopped with "This file cannot be played here: The object is in an invalid state." a few seconds in (or right after seeking) because WebKitGTK reports the video buffer free a moment before it says it has finished the last piece, and the player sent the next piece in between. It now waits until the buffer is really free. Sound in DTS (common in Blu-ray rips) is turned into AAC as before; tested with H.264 + DTS MKV and seeks forwards and back.
- **Update and other device commands work from the DSM window.** Sending Update (or any command for another device) from Action Tunnel inside DSM failed with "SiX-NAS answered instead of …. Try again." because the DSM window's relay dropped the header that says which device a command is for, so the NAS answered for itself. The relay now passes it on (your permissions on that device are still checked).
- **The Web interface button in the DSM window's title bar no longer covers DSM's minimise, maximise and close buttons.** It now measures where DSM puts them (DSM 7 nests them deeper than the old code looked) and moves along when the window is resized or maximised; in a narrow window it shows only its icon.

## Improvements
- **Check for new releases from the title bar.** The update item now stays in the title bar as a small refresh icon when everything is up to date. Click it (or the Update button when updates are waiting) and choose **Check now** to look for a new release at once instead of waiting for the six-hourly check.
