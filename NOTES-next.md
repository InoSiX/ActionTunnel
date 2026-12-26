# Next release

- File Drop Send: the "I'm Done" button is gone from the recipient page. Your job tiles say Sent,
  Received, Saved or Assumed received, and show the recipient's own progress. When their browser
  cannot confirm the save, the link closes 15 minutes after the last byte.
- File Drop Send: a resumed or partial download no longer counts as finished just because it
  fetched the end of the file.

## File Drop, Send files
- Video thumbnails show in the file picker again. They were missing because pictures were asked for before the folder listing had said it could make them for videos.

## Raspberry Pi and Linux PCs (test build)
- Remote Desktop has a WebRTC button for a Raspberry Pi or Linux PC with a desktop and ffmpeg.
  H.264 video with mouse and keyboard; the Pi 4 uses its encoder chip, the Pi 5 its CPU. No sound,
  clipboard, controllers or file drop yet. VNC is unchanged.
