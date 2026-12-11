package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"unicode/utf8"
)

// ---------- MCP server (0.8.1) ----------
//
// POST /mcp speaks the Model Context Protocol (JSON-RPC 2.0 over Streamable HTTP, without
// server-sent events), so AI assistants such as Claude can use the cluster: list devices,
// browse and read files, start and control transfers, wake devices and send power commands.
//
// The caller signs in like the phone app: "Authorization: Bearer <session token>" from
// POST /api/login. Every tool call is replayed through the node's own routes with that
// token, so permissions, node forwarding and the audit log apply exactly as in the web
// interface. Cookies are not accepted here, so a web page cannot call it for a signed-in browser.

var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const mcpMaxText = 100 << 10 // tool output passed back to the assistant, at most

const mcpCutMark = "\n…(cut off)"

type mcpReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
	run         func(a *App, h http.Handler, r *http.Request, args map[string]any) (string, error)
}

func mcpObj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func mcpStr(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func mcpEnum(desc string, vals ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": vals}
}

var (
	mcpRO    = map[string]any{"readOnlyHint": true, "openWorldHint": false}
	mcpChg   = map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false}
	mcpDestr = map[string]any{"readOnlyHint": false, "destructiveHint": true, "openWorldHint": false}
)

const locHelp = "A location: n/<device id>/<shared folder>/<path inside it>, or s/<storage connection id>/<path>. " +
	"Use list_roots to find device ids, shared folders and storage connections."

var mcpTools = []*mcpTool{
	{Name: "whoami", Title: "Who am I", Description: "The signed-in account, its permissions, and the device answering.",
		InputSchema: mcpObj(map[string]any{}), Annotations: mcpRO,
		run: func(a *App, h http.Handler, r *http.Request, _ map[string]any) (string, error) {
			return mcpCall(h, r, "GET", "/api/me", "", nil)
		}},
	{Name: "list_devices", Title: "List devices", Description: "Every device in the cluster (PCs, NAS, Raspberry Pi, phones) with its id, kind, OS, version and whether it is online, plus wake-on-LAN-only devices.",
		InputSchema: mcpObj(map[string]any{}), Annotations: mcpRO,
		run: func(a *App, h http.Handler, r *http.Request, _ map[string]any) (string, error) {
			out, err := mcpCall(h, r, "GET", "/api/site", "", nil)
			if err != nil {
				return "", err
			}
			return trimSite(out), nil
		}},
	{Name: "device_info", Title: "Device information", Description: "Hardware and system details of one device: CPU, memory, disks, temperatures, uptime.",
		InputSchema: mcpObj(map[string]any{"device": mcpStr("Device id from list_devices.")}, "device"), Annotations: mcpRO,
		run: func(a *App, h http.Handler, r *http.Request, in map[string]any) (string, error) {
			return mcpCall(h, r, "GET", "/api/sysinfo", argStr(in, "device"), nil)
		}},
	{Name: "list_roots", Title: "List file roots", Description: "The devices, shared folders and cloud storage connections this account can browse.",
		InputSchema: mcpObj(map[string]any{}), Annotations: mcpRO,
		run: func(a *App, h http.Handler, r *http.Request, _ map[string]any) (string, error) {
			return mcpCall(h, r, "GET", "/api/fs/roots", "", nil)
		}},
	{Name: "list_files", Title: "List files", Description: "The files and folders in one folder. " + locHelp,
		InputSchema: mcpObj(map[string]any{"location": mcpStr(locHelp)}, "location"), Annotations: mcpRO,
		run: func(a *App, h http.Handler, r *http.Request, in map[string]any) (string, error) {
			return mcpCall(h, r, "GET", "/api/fs/list?loc="+url.QueryEscape(argStr(in, "location")), "", nil)
		}},
	{Name: "read_file", Title: "Read a text file", Description: "The start of a text file (up to 100 KB). Binary files are refused. " + locHelp,
		InputSchema: mcpObj(map[string]any{"location": mcpStr(locHelp)}, "location"), Annotations: mcpRO,
		run: func(a *App, h http.Handler, r *http.Request, in map[string]any) (string, error) {
			hdr := http.Header{"Range": {fmt.Sprintf("bytes=0-%d", mcpMaxText-1)}}
			out, err := mcpCall(h, r, "GET", "/api/fs/read?preview=1&loc="+url.QueryEscape(argStr(in, "location")), "", hdr)
			if err != nil {
				return "", err
			}
			// cloud storage ignores the range, so the reply may be cut (in mid-character) instead
			body, cut := strings.CutSuffix(out, mcpCutMark)
			body = trimPartialRune(body)
			if !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
				return "", fmt.Errorf("this is not a text file")
			}
			if cut {
				body += mcpCutMark
			}
			return body, nil
		}},
	{Name: "list_transfers", Title: "List transfers", Description: "Running and finished file transfers on every device, with progress and any question waiting for an answer.",
		InputSchema: mcpObj(map[string]any{}), Annotations: mcpRO,
		run: func(a *App, h http.Handler, r *http.Request, _ map[string]any) (string, error) {
			return mcpCall(h, r, "GET", "/api/jobs", "", nil)
		}},
	{Name: "start_transfer", Title: "Start a transfer", Description: "Copy, move or sync files between devices and storage. Sources and destination are locations. " + locHelp,
		InputSchema: mcpObj(map[string]any{
			"sources":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Files or folders to transfer (locations)."},
			"destination": mcpStr("The folder to put them in (a location)."),
			"mode":        mcpEnum("copy (default), move (removes the sources afterwards), or sync (makes the destination match).", "copy", "move", "sync"),
			"conflict":    mcpEnum("When a file already exists: skip (default), overwrite, keepboth, or newer.", "skip", "overwrite", "keepboth", "newer"),
			"verify":      map[string]any{"type": "boolean", "description": "Check every file's hash after copying."},
			"wake":        map[string]any{"type": "boolean", "description": "Wake the destination device first if it is asleep."},
		}, "sources", "destination"), Annotations: mcpDestr,
		run: func(a *App, h http.Handler, r *http.Request, in map[string]any) (string, error) {
			spec := JobSpec{Dst: argStr(in, "destination"), Mode: argStr(in, "mode"), Conflict: argStr(in, "conflict"), Verify: argBool(in, "verify"), WakeDst: argBool(in, "wake")}
			if spec.Mode == "" {
				spec.Mode = "copy"
			}
			if spec.Conflict == "" {
				spec.Conflict = "skip"
			}
			if l, ok := in["sources"].([]any); ok {
				for _, v := range l {
					if s, ok := v.(string); ok {
						spec.Src = append(spec.Src, s)
					}
				}
			}
			b, _ := json.Marshal(spec)
			return mcpCall(h, r, "POST", "/api/jobs", "", nil, b)
		}},
	{Name: "control_transfer", Title: "Control a transfer", Description: "Pause, resume or cancel a transfer from list_transfers.",
		InputSchema: mcpObj(map[string]any{
			"id":     mcpStr("The transfer's id."),
			"device": mcpStr("The device running it (its node field in list_transfers)."),
			"action": mcpEnum("What to do.", "pause", "resume", "cancel"),
		}, "id", "action"), Annotations: mcpChg,
		run: func(a *App, h http.Handler, r *http.Request, in map[string]any) (string, error) {
			b, _ := json.Marshal(map[string]string{"ID": argStr(in, "id"), "Node": argStr(in, "device"), "Action": argStr(in, "action")})
			return mcpCall(h, r, "POST", "/api/jobs/action", "", nil, b)
		}},
	{Name: "wake_device", Title: "Wake a device", Description: "Send wake-on-LAN to a sleeping or switched-off device.",
		InputSchema: mcpObj(map[string]any{"device": mcpStr("Device id from list_devices (a cluster device or a wake-on-LAN-only device).")}, "device"), Annotations: mcpChg,
		run: func(a *App, h http.Handler, r *http.Request, in map[string]any) (string, error) {
			b, _ := json.Marshal(map[string]string{"ID": argStr(in, "device")})
			return mcpCall(h, r, "POST", "/api/wake", "", nil, b)
		}},
	{Name: "power", Title: "Power command", Description: "Sleep, hibernate, shut down, restart, lock, sign out or turn off the display of a device, or cancel a pending command. Shutdown and restart close everything open on that device.",
		InputSchema: mcpObj(map[string]any{
			"device": mcpStr("Device id from list_devices."),
			"action": mcpEnum("The command.", "sleep", "hibernate", "shutdown", "restart", "lock", "signout", "displayoff", "cancel"),
			"delay":  map[string]any{"type": "integer", "description": "Seconds to wait first (the person at the device can cancel). Default 0.", "minimum": 0},
		}, "device", "action"), Annotations: mcpDestr,
		run: func(a *App, h http.Handler, r *http.Request, in map[string]any) (string, error) {
			d, _ := in["delay"].(float64)
			if d < 0 || d != math.Trunc(d) {
				return "", fmt.Errorf("delay must be a whole number of seconds, 0 or more")
			}
			b, _ := json.Marshal(map[string]any{"Action": argStr(in, "action"), "Delay": int(d), "Client": "MCP"})
			return mcpCall(h, r, "POST", "/api/power", argStr(in, "device"), nil, b)
		}},
}

func argStr(in map[string]any, k string) string { s, _ := in[k].(string); return strings.TrimSpace(s) }
func argBool(in map[string]any, k string) bool  { b, _ := in[k].(bool); return b }

// trimPartialRune drops a UTF-8 sequence cut off at the end of a ranged read.
func trimPartialRune(s string) string {
	for i := 0; i < 3 && len(s) > 0 && !utf8.ValidString(s); i++ {
		s = s[:len(s)-1]
	}
	return s
}

// trimSite keeps the fields an assistant needs from /api/site.
func trimSite(raw string) string {
	var in struct {
		Nodes []map[string]any `json:"nodes"`
		Wake  []map[string]any `json:"wake"`
	}
	if json.Unmarshal([]byte(raw), &in) != nil || in.Nodes == nil {
		return raw
	}
	keep := []string{"id", "name", "kind", "os", "version", "online", "self", "relay", "laptop", "desc", "waking", "lastSeen", "noWake"}
	nodes := []map[string]any{}
	for _, n := range in.Nodes {
		if n["staleOf"] != nil && n["staleOf"] != "" {
			continue
		}
		o := map[string]any{}
		for _, k := range keep {
			if v, ok := n[k]; ok && v != nil && v != "" && v != false {
				o[k] = v
			}
		}
		nodes = append(nodes, o)
	}
	b, _ := json.Marshal(map[string]any{"devices": nodes, "wakeOnLanOnly": in.Wake})
	return string(b)
}

// mcpCall replays one API request through the node's own routes, as the MCP caller.
// The reply is kept to mcpMaxText: once that much has arrived the replayed request is
// cancelled, so a large file (cloud storage streams the whole file) is never held in memory.
func mcpCall(h http.Handler, orig *http.Request, method, path, node string, hdr http.Header, body ...[]byte) (string, error) {
	var rd io.Reader = http.NoBody
	if len(body) > 0 {
		rd = bytes.NewReader(body[0])
	}
	ctx, cancel := context.WithCancel(orig.Context())
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, method, path, rd)
	req.RemoteAddr = orig.RemoteAddr
	req.Host = orig.Host
	req.Header.Set("Authorization", orig.Header.Get("Authorization"))
	req.Header.Set("User-Agent", orig.Header.Get("User-Agent"))
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if node != "" {
		req.Header.Set("X-AT-Node", node)
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	rec := &mcpRecorder{hdr: http.Header{}, max: mcpMaxText, cancel: cancel}
	h.ServeHTTP(rec, req)
	out := rec.buf.Bytes()
	if rec.cut {
		if strings.Contains(strings.ToLower(rec.hdr.Get("Content-Type")), "json") && !strings.HasPrefix(path, "/api/fs/read") {
			b, _ := json.Marshal(map[string]any{
				"truncated": true,
				"error":     fmt.Sprintf("response exceeded %d bytes and was truncated", mcpMaxText),
			})
			out = b
		} else {
			out = append(out[:len(out):len(out)], []byte(mcpCutMark)...)
		}
	}
	if rec.code == 0 {
		rec.code = 200
	}
	if rec.code >= 300 {
		var e struct{ Error string }
		if json.Unmarshal(out, &e) == nil && e.Error != "" {
			return "", fmt.Errorf("%s", e.Error)
		}
		return "", fmt.Errorf("HTTP %d: %s", rec.code, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

var errMCPFull = errors.New("enough for the assistant")

// mcpRecorder keeps at most max bytes of a replayed reply, then refuses further writes and
// cancels the request, which stops a file copy or a forwarded download early.
type mcpRecorder struct {
	hdr    http.Header
	code   int
	buf    bytes.Buffer
	max    int
	cut    bool
	cancel context.CancelFunc
}

func (m *mcpRecorder) Header() http.Header { return m.hdr }
func (m *mcpRecorder) Flush()              {}
func (m *mcpRecorder) WriteHeader(code int) {
	if m.code == 0 {
		m.code = code
	}
}
func (m *mcpRecorder) Write(p []byte) (int, error) {
	if m.code == 0 {
		m.code = 200
	}
	room := m.max - m.buf.Len()
	if len(p) <= room {
		return m.buf.Write(p)
	}
	m.buf.Write(p[:room])
	m.cut = true
	m.cancel()
	return room, errMCPFull
}

func mcpResult(id json.RawMessage, result any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

func mcpError(id json.RawMessage, code int, msg string) map[string]any {
	if id == nil {
		id = json.RawMessage("null")
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}}
}

func (a *App) hMCP(w http.ResponseWriter, r *http.Request, h http.Handler) {
	// browsers send Origin; MCP clients do not. Refuse pages trying to reach it (DNS rebinding).
	if o := r.Header.Get("Origin"); o != "" {
		if u, err := url.Parse(o); err != nil || u.Host != r.Host {
			fail(w, 403, "requests from web pages are not accepted")
			return
		}
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		w.Header().Set("WWW-Authenticate", `Bearer realm="Action Tunnel"`)
		fail(w, 401, "sign in first: send Authorization: Bearer <token> (the token from POST /api/login)")
		return
	}
	if c, code, msg := a.authenticate(r); c == nil {
		if code == 401 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Action Tunnel", error="invalid_token"`)
		}
		fail(w, code, msg)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, 400, mcpError(nil, -32700, "cannot read the request"))
		return
	}
	var req mcpReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, mcpError(nil, -32700, "parse error"))
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		// a JSON-RPC response from the client (we never send requests to it), or nonsense
		if req.ID != nil && req.Method == "" {
			w.WriteHeader(202)
			return
		}
		writeJSON(w, 400, mcpError(req.ID, -32600, "invalid request"))
		return
	}
	if req.ID == nil { // a notification: nothing to answer
		w.WriteHeader(202)
		return
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		ver := mcpVersions[0]
		for _, v := range mcpVersions {
			if v == p.ProtocolVersion {
				ver = v
			}
		}
		a.mu.Lock()
		site := a.node.SiteName
		a.mu.Unlock()
		writeJSON(w, 200, mcpResult(req.ID, map[string]any{
			"protocolVersion": ver,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "actiontunnel", "title": "Action Tunnel", "version": version},
			"instructions": "Action Tunnel cluster \"" + site + "\". Start with list_devices or list_roots to find device ids and locations. " +
				"Power commands and moves change real machines and files: say what you are about to do first.",
		}))
	case "ping":
		writeJSON(w, 200, mcpResult(req.ID, map[string]any{}))
	case "tools/list":
		writeJSON(w, 200, mcpResult(req.ID, map[string]any{"tools": mcpTools}))
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			writeJSON(w, 200, mcpError(req.ID, -32602, "invalid params"))
			return
		}
		var t *mcpTool
		for _, x := range mcpTools {
			if x.Name == p.Name {
				t = x
			}
		}
		if t == nil {
			writeJSON(w, 200, mcpError(req.ID, -32602, "unknown tool: "+p.Name))
			return
		}
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		if need, ok := t.InputSchema["required"].([]string); ok {
			for _, k := range need {
				if mcpBlank(p.Arguments[k]) {
					writeJSON(w, 200, mcpResult(req.ID, toolText("missing argument: "+k, true)))
					return
				}
			}
		}
		out, err := t.run(a, h, r, p.Arguments)
		if err != nil {
			writeJSON(w, 200, mcpResult(req.ID, toolText(err.Error(), true)))
			return
		}
		if out == "" {
			out = `{"ok":true}`
		}
		writeJSON(w, 200, mcpResult(req.ID, toolText(out, false)))
	default:
		writeJSON(w, 200, mcpError(req.ID, -32601, "method not found: "+req.Method))
	}
}

// mcpBlank: a required argument that is absent, null, an empty or blank string, or an empty list.
// A blank device would otherwise address the device answering (a power command included).
func mcpBlank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func toolText(s string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": s}}, "isError": isErr}
}
