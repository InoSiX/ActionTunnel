# Next release

## Play Together
- Guests can tick "Low-delay sound" so the game sound waits much less before playing. It may crackle on a weak link.
- In the applet, Low-delay sound also takes the shortest way to the speakers and covers short Wi-Fi pauses.
- Game sound leaves the host PC about 35 ms sooner when the whole PC is shared and Action Tunnel itself plays nothing there. While the host is in voice chat, it takes the older, slower way so voices do not go back to the guests.
- "Fastest sound" in the applet (off by default) lets the game have the speakers alone. Other apps are silent meanwhile; Action Tunnel's own voice chat is still heard. With an open microphone and speakers, others may hear an echo.
- Guests at home no longer wait 4 seconds before connecting starts, when the relay does not answer on its internet name.
- The Play Together room opens at its final size, and its windows and screens scroll sideways in two rows, so the room stays the same height however many are open.
- "Speakers or headset" in a guest's voice settings is for the game's sound too, not only for the voices.
- With low-delay sound in the applet, the game and the others' voices no longer go back into the voice chat through a guest's microphone.
- Guests connect at once. A sharing PC with several network addresses (WSL, VMware, a VPN) could keep them waiting for many seconds, or until the attempt was given up. Voice chat, shared screens and controllers use the same fix.
- The options panel is wider and shows two columns, and connecting says "Connecting to Host".
- Sound choices are named "Program - Title Only".
