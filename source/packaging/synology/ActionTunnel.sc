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
dst.ports="47112/udp"
