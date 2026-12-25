# Action Tunnel 1.0.11

## A remote screen that shows nothing recovers by itself
- If no picture leaves the viewed PC within 4 seconds, its screen capture is started again. If there is still none, H.265 changes to H.264 and every other codec to JPEG pictures, and the viewer says why. H.265 used to wait for the screen to change, sometimes for half a minute.
- If H.265 cannot get through the video channel (Windows and Android apps), H.264 is used instead after 6 seconds.
- The viewed PC's log now records a timeline for every screen session: when the viewer and the capture connected, each step up to the first picture and how long it took, and when the viewer first showed it (or showed nothing for 12 seconds).

## Logs are kept by day
- The service log is now one file a day, in the data folder under **logs**. Days older than 30 are deleted; change it on the device's **This device** settings, **Keep logs (days)**. Whatever the setting, the oldest days also go if the log passes 500 MB.
- **Download logs** holds the newest days, up to 8 MB.
