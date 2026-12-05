# Action Tunnel 0.8.1

## AI assistants (MCP)

- Every device now answers the Model Context Protocol at `https://<device>:47110/mcp`, so Claude and other AI assistants can use the cluster: list devices and their details, browse folders and read text files, start, pause, resume and cancel transfers, wake devices, and send power commands.
- The assistant signs in with a session token from `POST /api/login` (`Authorization: Bearer …`). It acts as that account: the same permissions, forwarding to other devices and audit log as the web interface. Make a separate account with only the permissions it needs.
- Browser cookies are not accepted there, and requests from other web pages are refused.
- Setup steps for Claude Code are in the README, under *AI assistants (MCP)*.
