# Next release
- Voice: Opus now sends a backup copy of each piece of speech in the next one, so small losses over UDP should no longer sound robotic (phones still send none).
- Voice: a UDP or TCP mark next to names. Guests see only their own; signed-in people see everyone's.
- Voice: a call that fell back to TCP now tries UDP again by itself, without leaving and rejoining.
- Watch Together guest links: Windows guests can open the room in the desktop applet, from the join screen or from "Open in Applet" at the top of the room.
- Play Together: a guest who set the brightness away from 100% no longer sees the picture flicker.
- Play Together: the guest's Diagnostics report now records the stream's timing (gaps between pictures, freezes, losses, route, and how often the PC's picture really changed), to pin down stutter.
- Play Together: guests no longer hear Discord and other call programs on the sharing PC. The list (Settings, Cluster, Exclude Audio List) can be edited.
- Play Together guest page: Brightness, full screen quality metrics and Smoother picture are now in a Picture section instead of under Game sound.
- Play Together guest page: when frames keep dropping, a pill at the top left of the picture says why (host PC, network or this device).
