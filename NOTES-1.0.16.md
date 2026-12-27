# Action Tunnel 1.0.16

## Voice chat over WebRTC
- In the Windows app, the web page and guest links, voices now come straight from the voice server over WebRTC, each person as a sound stream of their own. The browser evens out network delays and fills in lost bits, as it does in Play Together.
- The voice server opens one UDP port on the router (49200-49399, UPnP) while anyone is connected this way.
- If WebRTC cannot connect, voice works as before. The phone app still uses the previous route, and everyone can talk with everyone.
