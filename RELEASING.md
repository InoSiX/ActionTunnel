# Releasing with GitHub Actions

The **Release** workflow (`.github/workflows/release.yml`) builds every deliverable with
`source/build.sh`, signs the Android APK and `updates/stable/manifest.json`, and commits the
result to main, where devices pick it up with "Check for updates". The signing keys live in
GitHub Actions secrets, so no keys zip is needed.

## One-time setup: the five secrets

Open the repository on GitHub: **Settings > Secrets and variables > Actions > New repository
secret**. Add each of these (names must match exactly). All values come from your
`ActionTunnel-keys` folder.

| Secret name | What it is | Where the value comes from |
|---|---|---|
| `ANDROID_KEYSTORE_B64` | The Android release keystore, as base64 text | `actiontunnel-release.jks`, converted (below) |
| `ANDROID_KEYSTORE_PASSWORD` | Keystore password | `storePassword=` line of `keystore.properties` |
| `ANDROID_KEY_ALIAS` | Key name inside the keystore | `keyAlias=` line of `keystore.properties` |
| `ANDROID_KEY_PASSWORD` | Key password | `keyPassword=` line of `keystore.properties` |
| `RELEASE_SIGNING_KEY` | The update-manifest signing key (ed25519) | Whole contents of `release-private.key` (already text) |

Copy the keystore as base64 to the clipboard (Windows PowerShell):

    [Convert]::ToBase64String([IO.File]::ReadAllBytes("C:\path\to\ActionTunnel-keys\actiontunnel-release.jks")) | Set-Clipboard

Copy the manifest key to the clipboard:

    Get-Content "C:\path\to\ActionTunnel-keys\release-private.key" -Raw | Set-Clipboard

Paste only into the GitHub secret box. GitHub never shows a secret again after saving
(you can only replace it), and masks it in workflow logs.

## Releasing

1. Write `NOTES-x.y.z.md` as usual and push it to main.
2. **Actions > Release > Run workflow** (branch: main). Enter the version (for example
   `0.8.5`) and a one-line note for devices.
3. About 15 to 25 minutes later the job pushes "Action Tunnel x.y.z: release build" to main.

The job stops before building if a secret is missing or the keystore password or alias is
wrong, and stops before committing if the manifest was not re-signed or the APK has a debug
signature, so an unsigned release cannot reach devices.

## Security notes

- The keys now exist in two places: your offline copy and GitHub's encrypted secret store.
  Keep the offline copy; GitHub cannot give the values back.
- Anyone with write access to this repository can run a workflow that reads the secrets.
  Today that is only you, so protect the account: two-factor sign-in on, and no
  collaborators or deploy keys with write access you don't need.
- The workflow only runs when started by hand on main. It has no pull-request trigger, and
  GitHub never gives secrets to workflows from forks.
- Required approval before a run ("environments" with required reviewers) is not offered
  for private repositories on personal plans, which is why the keys are repository secrets.
- If a key ever leaks, delete the secret and treat it as compromised. The manifest key is
  built into every node (`source/node/releasekey.go`), so replacing it means shipping one
  last build, signed with the old key, that carries the new public key. A leaked Android
  key means a new keystore, and phones must uninstall and reinstall the app once.
