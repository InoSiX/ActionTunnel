[ActionTunnel]
title="Action Tunnel"
desc="Action Tunnel agent and web interface"
port_forward="yes"
dst.ports="47110/tcp"

[ActionTunnelDiscovery]
title="Action Tunnel discovery"
desc="Finds Action Tunnel devices on the local network"
port_forward="no"
dst.ports="47111/udp"

[ActionTunnelVPN]
title="Action Tunnel VPN"
desc="WireGuard VPN served by the Cluster Master"
port_forward="yes"
dst.ports="47112/tcp,udp"

[ActionTunnelChat]
title="Action Tunnel chat and voice"
desc="IRC (6697) and Mumble voice (64738) hosted by the Cluster Master"
port_forward="no"
dst.ports="6697,64738/tcp"

[ActionTunnelVoiceUDP]
title="Action Tunnel voice (UDP)"
desc="Mumble voice (64738/udp) hosted by the Cluster Master"
port_forward="no"
dst.ports="64738/udp"

[ActionTunnelWebUIRelay]
title="Action Tunnel Web UI relay"
desc="Relays device web interfaces through the Cluster Master"
port_forward="no"
dst.ports="47113/tcp"

[ActionTunnelTURN]
title="Action Tunnel TURN relay"
desc="Relays remote-screen WebRTC connections through the Cluster Master"
port_forward="yes"
dst.ports="47114/udp"

[ActionTunnelFrontDoor]
title="Action Tunnel front door"
desc="One HTTPS address with a trusted certificate (forward outside port 443 here)"
port_forward="yes"
dst.ports="47115/tcp"
