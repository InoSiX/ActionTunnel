# Feature Outline: Guest File Drop (External Upload Links)

## Overview

Allow signed-in Action Tunnel users to generate shareable upload links for external senders who do not have an Action Tunnel account or client access. Senders open the link in any modern web browser, verify encryption, optionally enter a job title and comment, and upload any file type with per-file and whole-job progress, transfer rate, and disconnect-resume support.

Files are received by the **Cluster Master** and stored in a Cluster Master–defined destination after verifying available disk space, without exposing internal storage paths or host details to the sender.

---

## 1. Networking, Port, and Reverse Proxy

Following Action Tunnel's existing port and Front Door conventions (`source/node/frontdoor.go`, `source/node/voice_guest.go`):

- **Defined Port:** Dedicated HTTPS listener on the Cluster Master at `a.node.Port + 6` (**`47116`** by default, alongside node `47110`, VPN `47112`, and Front Door `47115`), configurable in settings.
  - Supports automatic UPnP/NAT-PMP port-forward renewal when direct port exposure is used (matching the 20-minute renewal pattern in `NOTES-0.9.4.md`).
- **Default Reverse Proxy Name (Front Door):**
  - Built-in Front Door route with default path **`/drop`** (configurable in Front Door / Guest Drop settings, and added to `fdReserved` in `frontdoor.go` so custom LAN web apps cannot collide with it).
  - External URL format: `https://<ddns-or-frontdoor-host>/drop#<token>` (or `:<port>/drop#<token>` when not on port 443).
  - **Token Hygiene:** Following `voice_guest.go` and `web/guest.html`, the secret token is placed in the URL fragment (`#`) so it is never sent in HTTP request lines or server/proxy logs. The browser strips it from `location.hash` via `history.replaceState` and transmits it only inside the upload API/WebSocket payload. Only the SHA-256 hash of the token is stored on the Cluster Master.

---

## 2. Guest Web Interface (`source/node/web/drop.html`)

Served at `GET /drop` with no Action Tunnel sign-in required (`Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `Cache-Control: no-cache`).

### Pre-Transfer UI
- **Encryption Confirmation:** Prominent status badge/indicator confirming TLS/HTTPS transport encryption and link verification before files are selected or sent.
- **Job Title:** Text input for the sender to name the upload job.
  - **Default Name:** Automatically pre-filled or defaulted on submit if left blank (e.g., `<Link Label> – YYYY-MM-DD HH:MM` or `File Drop – YYYY-MM-DD HH:MM`).
- **Optional Comment Window:** Multi-line `<textarea>` allowing the sender to attach an optional note/message for the recipient.
- **File Selection:**
  - **Browse button** (standard file picker, supporting multiple files) AND **drag-and-drop target** zone.
  - **Accepts any file type** (no extension or MIME-type filtering).
- **Pre-Transfer Window Notice:** Clear notice informing the sender that they must **keep the browser window/tab open** until the transfer completes.

### Active Transfer & Completion Feedback
- **Keep-Window-Open Reminder:**
  - Persistent banner during active upload reminding the user to keep the window open.
  - `beforeunload` browser confirmation prompt if the sender attempts to close or navigate away while a transfer is in progress.
- **Visual Progress & Metrics (Per-File and Whole-Job):**
  - **Whole-Job Summary:** Overall progress bar, percent completion (`%`), aggregate transfer rate (e.g., `MB/s` / `KB/s`), transferred vs. total bytes, and status (`Queued`, `Transferring`, `Disconnected / Paused`, `Verifying`, `Complete`, `Failed`).
  - **Individual File Rows:** Per-file progress bar, percent completion (`%`), individual transfer rate, file size, and per-file state (`Pending`, `Uploading`, `Skipped (Resumed)`, `Complete`, `Error`).
- **Completion State:** Clear visual confirmation when all files in the job are received and verified, at which point the `beforeunload` guard is released and the sender is informed they may safely close the window.

---

## 3. Resumable Transfers & Disconnect Recovery

- **Job & File Manifest:** When starting a transfer, the browser submits a job manifest (token, job title, optional comment, and list of `{name, size, lastModified, fingerprint}` where `fingerprint` is a fast partial/chunk hash or SHA-256).
- **Chunked Upload Protocol:**
  - Files are uploaded in fixed-size chunks (e.g., 4 MB chunks) with explicit chunk index / byte offset and chunk SHA-256 verification.
  - The server writes incoming chunks to a staging/partial file under the job's working directory and records committed offsets in job metadata.
- **Resume on Disconnect (Assuming Files Match):**
  - On transient network drops, the client automatically retries with backoff and queries the server for the job's current committed offsets.
  - On full disconnect, browser reload, or when returning via a **regenerated link** for an incomplete job:
    - The client sends the selected files' metadata + fingerprints to a resume-check endpoint.
    - For any file whose name, size, and fingerprint match an incomplete or completed file in the job, the server returns the verified byte offset / completed chunk bitmap; the client resumes from that offset without re-sending already-committed data.
    - Files that do not match (different size or fingerprint) are treated as new/separate entries rather than corrupting partial data.

---

## 4. Storage, Space Check, and Zero-Disclosure Rules

- **Cluster Master Destination:**
  - Files are stored under a save location configured on the Cluster Master (e.g., `<SaveRoot>/<JobID>_<SanitizedTitle>/` or `<SaveRoot>/<SanitizedTitle>/` with collision handling).
  - Job metadata (`jobId`, title, comment, creator username, timestamps, per-file status, total/received bytes, token hash, expiry) is persisted on the Cluster Master (e.g., `drop-jobs.json` or signed cluster record).
- **Available Space Check:**
  - Before accepting a job manifest (and periodically during chunk writes), the Cluster Master checks free disk space on the target filesystem against `totalJobBytes` (plus a safety margin).
  - If space is insufficient, the transfer is rejected immediately.
- **Strict Zero-Disclosure to Sender:**
  - The guest page and its API responses **must never** reveal the save path, target node name, disk/volume names, or exact free/total disk capacity to the sender.
  - On space exhaustion, the sender sees only a generic message (e.g., *"Unable to start transfer: destination storage is currently full. Please contact the person who sent you this link."*).

---

## 5. Action Tunnel Interface (`Files & Backups`)

### Navigation Placement
- Add a new button in the **`Files & Backups`** group of the side navigation (`NAV_GROUPS` in `source/node/web/core.js`, alongside `Files`, `Remote Storage`, `Backups`, and `Transfers`), e.g., **`Guest Uploads`** (or **`File Drop`**).
- Gated by file/transfer permissions (e.g., `files.transfer` / `devices.config` or dedicated `files.drop` capability).

### Management & Monitoring View
- **Save Location Selector:**
  - Control at the top of the view (for Cluster Master / authorized admins) to select and save the destination directory on the Cluster Master (using Action Tunnel's existing folder/path picker).
- **Create New Link:**
  - Action to generate a new guest upload link (with optional label and expiration), displaying the copyable URL (`https://<host>/drop#<token>`) and QR code (matching `voice_guest.go`).
  - Records the authenticated Action Tunnel user (`By: c.Name`) as the link creator.
- **Jobs List (Completed & Incomplete):**
  - Tabbed or filterable list showing **Incomplete** (active, paused, disconnected, awaiting files) and **Completed** jobs.
  - **Job Details Displayed:**
    - Job title and optional sender comment.
    - **Link creator** (the Action Tunnel user who created the link used for the job).
    - Status, created/updated timestamps, overall `%` completion, current/average transfer rate, bytes received / total bytes, and expandable per-file progress.
  - **Regenerate Link for Incomplete Jobs:**
    - Each **non-completed** job provides a **Generate Link Again** action.
    - Issuing a new link generates a fresh token (and rotates/replaces the previous token hash for that `jobId`), bound to the **existing incomplete job** so the sender can open the new link, re-select the matching files, and resume from where the transfer left off.
    - Completed jobs do not allow link regeneration (and may optionally offer a **View in Files** / **Open Folder** shortcut).

---

## 6. Suggested Implementation Plan

1. **Backend (`source/node/drop.go` + `frontdoor.go`):**
   - Data model for `dropJob`, `dropFile`, `dropLink`, persisted on the Cluster Master.
   - Dedicated port listener (`Port + 6` = `47116`) and Front Door `/drop` route (`fdReserved` entry + configurable proxy name).
   - Authenticated endpoints for settings (save location, port, proxy name), link creation/revocation, job listing, and incomplete-job link regeneration.
   - Unauthenticated guest endpoints (`/drop`, `/api/drop/init`, `/api/drop/resume`, `/api/drop/chunk`, `/api/drop/status`) with rate-limiting on invalid tokens (matching `guestFails` in `voice_guest.go`) and disk-space preflight checks.
2. **Guest Web UI (`source/node/web/drop.html`):**
   - Standalone responsive page matching `guest.html` styling, with encryption indicator, job title (with default), comment box, browse + drag-and-drop, pre-transfer & active `beforeunload` reminders, per-file/job progress + rates, and chunked resume logic.
3. **Action Tunnel Web UI (`source/node/web/core.js` + `views-drop.js`):**
   - Add navigation item under `Files & Backups`.
   - Build save-location picker, link generator, live job progress view (completed & incomplete), creator attribution, and per-job link regeneration.
