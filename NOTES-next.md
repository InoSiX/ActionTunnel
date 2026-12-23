# Action Tunnel (next)

- Watch Together guest links: when the browser gives up on a converted video part way ("... SourceBuffer has been removed ..."), the player now starts the stream again where the room is, and converts the picture too if it keeps breaking, instead of stopping on the error.
- **Play Together guest page**: one real controller no longer turns into four. Only the first controller is sent by itself (on the PC that shares, the browser saw each virtual copy as a new controller and sent that too); any other has a **Use too** button.
- Play Together: the controller preview is drawn as an Xbox controller (also on USB over IP), with **Configure buttons**, and a **Keep sending when not focused** switch (on by default).
- Play Together: full screen has a pull-down tab at the top (Exit full screen, sound, Leave), Escape also leaves it, and "Connected, waiting for the picture" no longer stays over the picture.
