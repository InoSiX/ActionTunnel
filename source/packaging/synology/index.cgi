#!/bin/sh
# Action Tunnel's window inside DSM: relays to the agent on this NAS.
exec /var/packages/ActionTunnel/target/bin/actiontunnel -cgi -data /var/packages/ActionTunnel/var
