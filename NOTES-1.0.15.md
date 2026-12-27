# Action Tunnel 1.0.15

## Fixed: security
- In Voice, someone else in your room could make your PC send its screen while you were not sharing it. A PC now sends its screen directly only while you are sharing that screen from it. Other shares go through the Cluster Master as before.
- Watching a phone or browser share can no longer show the screen of the PC it connects through.
- Switching the screen or window you share now switches it for everyone watching.

## Phones and router ports
- A phone that reaches another service on an old router port now finds the cluster again.
- Each device checks its router port every minute and opens it again if the router dropped it.
