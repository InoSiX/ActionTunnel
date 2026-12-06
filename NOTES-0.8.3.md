# Action Tunnel 0.8.3

## Signing in

- **Updates no longer sign you out.** Sign-ins are saved within seconds of any change instead of only on a clean stop, and they are kept however long the device was off. On Synology, stopping the package now waits for Action Tunnel to save before it is ended.
- **Stay signed in**: a checkbox on the sign-in screen (on by default). Browsers then stay signed in for 30 days after their last use; without it, the sign-in ends when the browser closes. The apps always stay signed in.
- **Where you are signed in** (Settings › Account, and Profile in the Android app): every browser, app and phone signed in to your account, on every device that answers, with Sign out for each one and "Sign out everywhere else". A phone you sign out has to sign in again with your password.
- **Forgot your password?** on the sign-in screen: choose a new password there. It takes effect once the master or a user manager approves the request (Admin › Users), and the user is then signed out everywhere. Approving can also turn off two-factor sign-in for someone who lost their authenticator.
- **Recovery email for the master account** (Settings › Account): the master password cannot be reset by anyone else, so the master can keep a one-time recovery link in their mailbox. Opening it from the home network emails a 6-digit code that works for 3 minutes; the code and a new password reset the master password. Every attempt raises an alert and sends an email. Needs email set up (Settings › Notifications).

## Android

- **Sign in with a QR code**: the sign-in screen accepts the sign-in QR codes from Profile › QR codes and Admin › Users, from the camera or from a photo.
- Phones: one entry per app install. Reinstalling the app or pairing it again replaces its old entry instead of adding another; old copies left from earlier versions are marked "Old copy" in Admin › Devices, with "Remove old copies".
- Remote Desktop: fills in the Windows user name in Windows App, uses a fixed local port for each PC, and can keep the Windows password, copied to the clipboard when connecting.
