# Action Tunnel 1.0.24

## Play Together
- A guest who leaves the room, or is removed, now takes their virtual controller off the host PC. A guest whose connection is lost has it taken out a few seconds after the PC gives up on the connection, and gets it back on reconnecting. The other players keep their player numbers.

## Play Together: streaming stats in the room window
- Under the players, the room window shows what each connected guest receives: codec, picture size, frame rate, bandwidth, lost packets and how long their browser holds a picture, plus the total bandwidth with two or more guests. The figures come from the guest's page every 2 seconds.
- A guest who joined before the update has to reload their page for their figures to appear.

## Fixes
- Action Tunnel could crash and restart itself while updating its file index on Windows. It happened when the index's short-term memory filled up (large drives).
