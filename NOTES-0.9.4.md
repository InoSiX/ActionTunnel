# Action Tunnel 0.9.4 (not released yet)

## Phone backup
- **Restore to a phone.** Open a phone backup on a phone (Backups › Phone backup › Open, or another phone's backup in the list) and tap **Restore to this phone**. Pick what to put back: call log, messages (SMS and MMS), contacts, apps, photos, videos, music, documents. It works on the same phone or on a new one restoring the old phone's backup. Nothing on the phone is replaced or removed; what is already there is skipped (calls and texts by number and time, files by name and size, apps that are installed).
  - **Call log** is written straight into the phone's call log (Android asks for the call log permission).
  - **Messages:** Android lets only the messaging app put texts on the phone, so Action Tunnel asks to be the messaging app while it restores them, then opens the default apps screen to choose your usual one again. Texts that arrive meanwhile are saved to the inbox, with a notification.
  - **Contacts** are handed to the phone's Contacts app, which imports the newest .vcf and asks which account to save them to.
  - **Apps** not on the phone are installed from the saved APKs, one Android confirmation per app; "Choose" lets you pick which. App data and sign-ins are not in the backup.
  - **Photos and videos** go back to their folders when the backup kept the phone's layout, otherwise to DCIM/Restored. **Music** goes to Music, **documents** to Documents and Download.
  - On Android 15, if Android calls the messaging app or call log setting "restricted", open the app's info page, tap ⋮ and choose "Allow restricted settings".
- The web view of a phone backup says how to restore it from the phone.
- Restoring apps needs the device that keeps the backup to run 0.9.4 (it lists the saved APK files).
