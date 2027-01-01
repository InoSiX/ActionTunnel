package main

// ---------- router addon diagnostics ----------
//
// A report someone with an untested router can save and send: the calls the addon made, how
// the router answered, and (only when they ask) a read-only scan of the router.
//
// Identifying information is removed by keeping only what is known to be harmless, not by
// looking for what is not: field names, model and firmware, on/off words and small numbers
// stay; every other value is replaced by its kind and length ("<text 11>", "<mac>"). The
// report is scrubbed on the device, before it reaches a screen or a file.

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type routerCall struct {
	Call   string `json:"call"`
	Status int    `json:"httpStatus,omitempty"`
	Ms     int64  `json:"ms"`
	Bytes  int    `json:"bytes"`
	Error  string `json:"error,omitempty"`
	Answer any    `json:"answer,omitempty"` // scrubbed
}

type routerTrace struct {
	mu    sync.Mutex
	calls []routerCall
}

const routerTraceMax = 40

// add keeps a call; body is the answer in clear text, scrubbed before it is kept.
func (t *routerTrace) add(call string, status int, start time.Time, body []byte, err error, secrets ...string) routerCall {
	c := routerCall{Call: call, Status: status, Ms: time.Since(start).Milliseconds(), Bytes: len(body)}
	if err != nil {
		c.Error = scrubText(err.Error(), secrets...)
	}
	if len(body) > 0 {
		c.Answer = scrubBody(body)
	}
	t.mu.Lock()
	t.calls = append(t.calls, c)
	if n := len(t.calls) - routerTraceMax; n > 0 {
		t.calls = append([]routerCall(nil), t.calls[n:]...)
	}
	t.mu.Unlock()
	return c
}

func (t *routerTrace) list() []routerCall {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]routerCall{}, t.calls...)
}

type routerReport struct {
	About     string         `json:"about"`
	App       string         `json:"actionTunnel"`
	System    string         `json:"system"`
	Addon     string         `json:"addon"`
	Day       string         `json:"day"`
	Router    map[string]any `json:"router"`
	LastError string         `json:"lastError,omitempty"`
	Calls     []routerCall   `json:"calls"`
	Scan      []routerCall   `json:"scan,omitempty"`
	ScanNote  string         `json:"scanNote,omitempty"`
}

func newRouterReport(addon, base string, t *routerTrace) *routerReport {
	r := &routerReport{App: version, System: runtime.GOOS + "/" + runtime.GOARCH, Addon: addon,
		Day: time.Now().Format("2006-01-02"), Router: map[string]any{}, Calls: t.list(),
		About: "Diagnostics of an Action Tunnel router addon. Names, addresses, MACs, passwords and keys are replaced by their kind. Read it before you share it."}
	if u, err := url.Parse(base); err == nil {
		r.Router["https"], r.Router["port"] = u.Scheme == "https", u.Port()
		r.Router["byName"] = net.ParseIP(u.Hostname()) == nil
	}
	return r
}

var (
	diagMAC    = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-][0-9a-f]{2}){5}\b`)
	diagIPv4   = regexp.MustCompile(`\b(\d{1,3}\.){3}\d{1,3}\b`)
	diagIPv6   = regexp.MustCompile(`(?i)\b([0-9a-f]{1,4}:){2,7}[0-9a-f:]*[0-9a-f]\b|\b[0-9a-f]{1,4}::[0-9a-f:]*`)
	diagURL    = regexp.MustCompile(`(?i)\b(https?)://[^/\s"']+`)
	diagEmail  = regexp.MustCompile(`[^\s"'<>@]+@[^\s"'<>@]+\.[A-Za-z]{2,}`)
	diagHost   = regexp.MustCompile(`(?i)\b(lookup|host|dial \w+)\s+[^\s:"]+`)
	diagKey    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]{0,48}$`)
	diagHexRun = regexp.MustCompile(`(?i)[0-9a-f]{12}`)
	diagSecret = regexp.MustCompile(`(?i)pass|psk|pwd|secret|token|stok|sysauth|cookie|key$|pin$|serial`)
	diagDigits = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	diagHex    = regexp.MustCompile(`(?i)^[0-9a-f]{16,}$`)
	// values kept under these field names (lower case)
	diagKeepKey = map[string]bool{"model": true, "modelname": true, "model_name": true, "firmwareversion": true, "firmware_version": true,
		"firmware": true, "hardwareversion": true, "hardware_version": true, "responsecode": true, "errorcode": true, "error_code": true}
	diagWords = map[string]bool{}
)

func init() {
	for _, w := range strings.Fields("on off yes no true false enable enabled disable disabled allow block up down connected disconnected wired wireless 2.4g 5g 6g 2.4ghz 5ghz tcp udp all dhcp static pppoe black white blacklist whitelist read write load ok success failed timeout online offline host guest iot none auto") {
		diagWords[w] = true
	}
}

// scrubText cleans a sentence (an error message) of addresses and of the addon's own settings.
func scrubText(s string, secrets ...string) string {
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, x := range secrets {
		if len(x) > 2 {
			s = strings.ReplaceAll(s, x, "<removed>")
		}
	}
	s = diagURL.ReplaceAllString(s, "$1://<router>")
	s = diagEmail.ReplaceAllString(s, "<email>")
	s = diagMAC.ReplaceAllString(s, "<mac>")
	s = diagIPv4.ReplaceAllString(s, "<ip>")
	s = diagIPv6.ReplaceAllString(s, "<ipv6>")
	return diagHost.ReplaceAllString(s, "$1 <name>")
}

func scrubString(key, s string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return t
	}
	if diagKeepKey[strings.ToLower(key)] && len(t) <= 60 && !diagMAC.MatchString(t) && !diagIPv4.MatchString(t) && !strings.Contains(t, "@") {
		return t
	}
	if diagWords[strings.ToLower(t)] {
		return t
	}
	// Netgear lists devices as one string: keep its shape (count@n;ip;name;mac;…)
	for _, sep := range []string{"@", ";"} {
		if strings.Contains(t, sep) {
			p := strings.Split(t, sep)
			more := ""
			if len(p) > 12 {
				more, p = sep+"<and "+strconv.Itoa(len(p)-12)+" more>", p[:12]
			}
			for i := range p {
				p[i] = scrubString("", p[i])
			}
			return strings.Join(p, sep) + more
		}
	}
	if diagMAC.FindString(t) == t {
		return "<mac>"
	}
	if ip := net.ParseIP(t); ip != nil {
		switch {
		case ip.IsUnspecified():
			return "<ip unset>"
		case ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast():
			return "<ip private>"
		}
		return "<ip public>"
	}
	if diagDigits.MatchString(t) {
		if len(strings.TrimPrefix(t, "-")) <= 3 {
			return t
		}
		return "<number " + strconv.Itoa(len(t)) + ">"
	}
	if diagHex.MatchString(t) {
		return "<hex " + strconv.Itoa(len(t)) + ">"
	}
	return "<text " + strconv.Itoa(len([]rune(t))) + ">"
}

// scrubValue cleans a decoded answer. key is the field the value is under.
func scrubValue(key string, v any) any {
	if diagSecret.MatchString(key) {
		// the field names under it can still help (login?form=keys), the values cannot
		if m, ok := v.(map[string]any); !ok || len(m) == 0 {
			return "<hidden>"
		}
	}
	switch x := v.(type) {
	case nil, bool:
		return x
	case float64:
		if x > -1000 && x < 1000 {
			return x
		}
		return "<number>"
	case string:
		return scrubString(key, x)
	case []any:
		out := []any{}
		for i, e := range x {
			if i == 5 {
				out = append(out, "<and "+strconv.Itoa(len(x)-5)+" more>")
				break
			}
			out = append(out, scrubValue(key, e))
		}
		return out
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := map[string]any{}
		odd := 0
		for _, k := range keys {
			name := k
			// a list keyed by MAC or by name: the key itself identifies
			if !diagKey.MatchString(k) || diagHexRun.MatchString(k) || diagIPv4.MatchString(k) || diagMAC.MatchString(k) {
				odd++
				if odd > 5 {
					continue
				}
				name = "<key " + strconv.Itoa(odd) + ">"
			}
			out[name] = scrubValue(k, x[k])
		}
		return out
	}
	return "<value>"
}

// scrubBody cleans an answer of any kind: JSON, XML, or a web page (of which only the names of
// the scripts and endpoints it mentions are kept).
func scrubBody(b []byte) any {
	var v any
	if json.Unmarshal(b, &v) == nil {
		return scrubValue("", v)
	}
	s := strings.TrimSpace(string(b))
	if strings.HasPrefix(s, "<?xml") || strings.Contains(s, "Envelope") {
		if n, err := parseXMLTree(s); err == nil {
			return scrubValue("", n.value())
		}
	}
	found := diagEndpoint.FindAllString(s, -1)
	seen := map[string]bool{}
	list := []string{}
	for _, f := range found {
		if !seen[f] && !diagIPv4.MatchString(f) && !diagHexRun.MatchString(f) && len(list) < 80 {
			seen[f] = true
			list = append(list, f)
		}
	}
	sort.Strings(list)
	return map[string]any{"notJSONorXML": true, "length": len(b), "htmlPage": strings.Contains(strings.ToLower(s), "<html"), "endpoints": list}
}

var diagEndpoint = regexp.MustCompile(`admin/[a-z_0-9]+\?form=[a-z_0-9]+|\b[A-Za-z0-9_\-]{2,40}\.(?:cgi|asp|htm|js)\b|/cgi-bin/[A-Za-z0-9_/\-]{1,40}`)

// ---------- a small XML tree (the Netgear interface answers in SOAP) ----------

type xmlNode struct {
	Name string
	Text string
	Kids []*xmlNode
}

var xmlIllegal = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f]")

func parseXMLTree(s string) (*xmlNode, error) {
	d := xml.NewDecoder(strings.NewReader(xmlIllegal.ReplaceAllString(s, "")))
	d.Strict = false
	root := &xmlNode{}
	stack := []*xmlNode{root}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) > 30 {
				return root, nil
			}
			n := &xmlNode{Name: t.Name.Local}
			top.Kids = append(top.Kids, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				top.Text = strings.TrimSpace(top.Text)
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			top.Text += string(t)
		}
	}
}

// find returns the first element of that name, at any depth.
func (n *xmlNode) find(name string) *xmlNode {
	if n == nil {
		return nil
	}
	for _, k := range n.Kids {
		if k.Name == name {
			return k
		}
		if f := k.find(name); f != nil {
			return f
		}
	}
	return nil
}

func (n *xmlNode) get(name string) string {
	if f := n.find(name); f != nil {
		return f.Text
	}
	return ""
}

func (n *xmlNode) value() any {
	if len(n.Kids) == 0 {
		return n.Text
	}
	m := map[string]any{}
	for _, k := range n.Kids {
		v := k.value()
		switch old := m[k.Name].(type) {
		case nil:
			m[k.Name] = v
		case []any:
			m[k.Name] = append(old, v)
		default:
			m[k.Name] = []any{old, v}
		}
	}
	return m
}
