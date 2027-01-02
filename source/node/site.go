package main

// The site database: users, permissions, devices, storage connections,
// schedules, alert rules, scripts, connectors and site settings. It is
// replicated between nodes without a central server. Every record carries a
// version; the higher version wins. User records must be signed by the master
// (or by a user the master allowed to manage users), so a node cannot promote
// anyone on its own.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Record struct {
	Kind   string          `json:"k"`
	ID     string          `json:"i"`
	Ver    int64           `json:"v"`
	Origin string          `json:"o"`
	Del    bool            `json:"d,omitempty"`
	By     string          `json:"b,omitempty"`
	Sig    string          `json:"s,omitempty"`
	Data   json.RawMessage `json:"x,omitempty"`
	// Ep (0.8.4): the cluster epoch the record was written in (recovery.go). It is part of
	// the signed payload once above 0, so records written before a Master Recovery cannot
	// pass as written after it.
	Ep int `json:"e,omitempty"`
}

type SiteDB struct {
	Recs map[string]*Record `json:"recs"` // key kind/id
}

func rkey(kind, id string) string { return kind + "/" + id }

func (r *Record) payload() []byte {
	var b bytes.Buffer
	b.WriteString(r.Kind + "|" + r.ID + "|" + strconv.FormatInt(r.Ver, 10) + "|" + strconv.FormatBool(r.Del) + "|" + r.By + "|")
	if r.Ep > 0 {
		// data is JSON, so it never starts with "ep:": the two forms cannot be confused
		b.WriteString("ep:" + strconv.Itoa(r.Ep) + "|")
	}
	b.Write(r.Data)
	return b.Bytes()
}

// ---------- typed records ----------

type UserRec struct {
	Name      string              `json:"name"`
	Master    bool                `json:"master,omitempty"`
	Status    string              `json:"status"` // active, pending, disabled
	Role      string              `json:"role"`
	Perms     map[string][]string `json:"perms"`   // permission -> node IDs or "*"
	Folders   []string            `json:"folders"` // "nodeID:folder", "*:folder" or "*"
	Storage   map[string]string   `json:"storage"` // connection ID or "*" -> "r" or "rw"
	Salt      string              `json:"salt"`
	Hash      string              `json:"hash"`
	TOTP      string              `json:"totp,omitempty"`
	PubKey    string              `json:"pub"`
	PrivEnc   string              `json:"privEnc"`
	Theme     json.RawMessage     `json:"theme,omitempty"`
	Layout    json.RawMessage     `json:"layout,omitempty"`
	// Shortcuts: saved ways into remote screens (shortcuts.go); apart from Layout, so a window
	// with an older copy of the page's preferences can never write over them
	Shortcuts []Shortcut `json:"shortcuts,omitempty"`
	Created   int64               `json:"created"`
	Requested string              `json:"requested,omitempty"`
	Note      string              `json:"note,omitempty"`
	NoVPN     bool                `json:"noVpn,omitempty"` // VPN access revoked (all accounts have it by default)
	// notifications this account dismissed (0.6.2): everything up to NotesBefore, and single ones
	NotesBefore int64    `json:"notesBefore,omitempty"`
	NotesHidden []string `json:"notesHidden,omitempty"`
	// alerts this account acknowledged (0.8.6): their repeats stay hidden until they change
	NotesAcked []NoteAck `json:"notesAcked,omitempty"`
	// Avatar: the profile picture (0.7.0), a data: URL of a PNG, JPEG, GIF (animated too) or WebP
	Avatar string `json:"avatar,omitempty"`
	// PhoneBackups (0.9.3): where this account's phones keep their backups, to look at them
	PhoneBackups []PhoneBackupRef `json:"phoneBackups,omitempty"`
	// PCBackups: the folders this account's PCs are backed up into (claimPCBackup)
	PCBackups []string `json:"pcBackups,omitempty"`
}

type NodeRec struct {
	Name      string          `json:"name"`
	Kind      string          `json:"kind"` // node, agent
	OS        string          `json:"os"`
	Arch      string          `json:"arch"`
	Version   string          `json:"version"`
	Nets      []ifInfo        `json:"nets"`
	Port      int             `json:"port"`
	CertFP    string          `json:"certFp"`
	PubKey    string          `json:"pubKey,omitempty"`  // the device's certificate key, signs its calls
	NextPub   string          `json:"nextPub,omitempty"` // staged certificate's key
	NextFP    string          `json:"nextFp,omitempty"`  // staged certificate, valid after the next restart
	PublicIP  string          `json:"publicIp,omitempty"`
	DDNS      string          `json:"ddns,omitempty"`
	Folders   []string        `json:"folders"`
	SysRoots  []string        `json:"sysRoots,omitempty"` // shared folders that are a whole system disk (0.7.1)
	Caps      []string        `json:"caps"`
	Wake      string          `json:"wake"` // ready, sleep-only, not-ready, unknown
	WakeWhy   string          `json:"wakeWhy,omitempty"`
	Mode      string          `json:"mode"`
	WakeMACs  []WakeMAC       `json:"wakeMacs,omitempty"`
	Pending   []PendingChange `json:"pending,omitempty"`
	Desc      string          `json:"desc,omitempty"`
	WebUI     string          `json:"webUi,omitempty"`    // e.g. DSM's address; apps show a button for it
	PawnIO    string          `json:"pawnio,omitempty"`   // Windows: "ok" or "missing" (temperatures and fans need it)
	VNC       *VNCState       `json:"vnc,omitempty"`      // 0.8.8: its VNC server, port 5900 and sign-in (vnc.go)
	Monitors  int             `json:"monitors,omitempty"` // Windows: how many screens it has, 0 = not known
	RTC       bool            `json:"rtc,omitempty"`      // a Pi or Linux PC whose screen can be opened over WebRTC
	NetWarn   string          `json:"netWarn,omitempty"`  // e.g. Windows treats the network as Public
	VPNPub    string          `json:"vpnPub,omitempty"`   // WireGuard key, used while it holds the relay
	VPNTCP    bool            `json:"vpnTcp,omitempty"`   // its VPN also answers over TCP
	NoWake    bool            `json:"noWake,omitempty"`   // wake-on-LAN turned off for this device
	AppVer    string          `json:"appVer,omitempty"`
	PubPort   int             `json:"pubPort,omitempty"`   // outside port on the router, when not Port (0.6.2)
	Leases    []int           `json:"leases,omitempty"`    // outside ports held for this device (portlease.go)
	UPnP      string          `json:"upnp,omitempty"`      // "", "ok" or the router's error, for diagnostics (0.6.2)
	Updating  string          `json:"updating,omitempty"`  // the version being installed right now (0.6.2)
	UpdWait   string          `json:"updWait,omitempty"`   // an update waiting for the other Cluster Master (updstagger.go)
	DoubleNAT bool            `json:"doubleNat,omitempty"` // behind two routers: UPnP opens only the inner one (0.6.3)
	Laptop    bool            `json:"laptop,omitempty"`    // often away from home (0.6.3)
	Portable  bool            `json:"portable,omitempty"`  // 0.8.6: it is a laptop or tablet (0.8.7: the device type below is laptop)
	Type      string          `json:"type,omitempty"`      // 0.8.7: nas, server, desktop or laptop (set by hand or detected)
	TypeSet   bool            `json:"typeSet,omitempty"`   // 0.8.7: Type was chosen by hand
	Epoch     int             `json:"epoch,omitempty"`     // 0.8.6: the Master Recovery it has applied
	ListenIPs []string        `json:"listenIps,omitempty"` // only these adapters, when set (0.6.5)
	Holder    string          `json:"holder,omitempty"`    // the relay holder as this device sees it (0.6.5)
	// 0.8.2: the address its internet traffic leaves from, and the address connections
	// from the internet last arrived at (egress.go)
	OutIP string `json:"outIp,omitempty"`
	InIP  string `json:"inIp,omitempty"`
	// 0.9.10: static routes to other home networks (routes.go), and the adapter picked for the VPN
	Routes []RouteInfo `json:"routes,omitempty"`
	VPNIP  string      `json:"vpnIp,omitempty"`
	// the last read of the ASUS router's static route list, from the device hosting the addon
	RouterRoutes *RouteCheck `json:"routerRoutes,omitempty"`
	Linked       []string    `json:"linked,omitempty"` // away PCs that keep a link to this device (awaylink.go)
}

// siteNameForLocked: the dynamic DNS name to reach a device from outside. A device
// without its own name, behind the same router (same public IP) as one that has a
// name, is reached by that name on its own outside port (0.6.2). Caller holds a.mu.
func (a *App) ddnsForLocked(n *NodeRec) string {
	if n.DDNS != "" {
		return n.DDNS
	}
	// the site's name, for a device at home (0.6.3)
	if st := a.settings(); st.DDNS != "" && a.atHomeLocked(n) {
		return st.DDNS
	}
	if n.PublicIP == "" {
		return ""
	}
	for _, r := range a.recList("node") {
		if o := decode[NodeRec](r); o != nil && o.DDNS != "" && o.PublicIP == n.PublicIP {
			return o.DDNS
		}
	}
	return ""
}

// atHomeLocked: the device is on the home network (0.6.3). A desktop or NAS is taken to
// be at home; a laptop is at home when it reaches the internet through the same address
// as the relay holder, or shares a network with it. Caller holds a.mu.
func (a *App) atHomeLocked(n *NodeRec) bool {
	h := decode[NodeRec](a.recGet("node", a.relayHolder()))
	if h == nil || h == n {
		return true
	}
	// 0.7.5: the home network decides first. Before, a PC that is not marked as a laptop was
	// drawn at home whatever its addresses said, so a desktop on a phone's hotspot showed
	// "On the home network".
	for _, x := range n.Nets {
		for _, y := range h.Nets {
			if sameSubnet(x, y) {
				return true
			}
		}
	}
	if n.PublicIP != "" && h.PublicIP != "" {
		return n.PublicIP == h.PublicIP
	}
	if len(n.Nets) > 0 && len(h.Nets) > 0 {
		return false // both have addresses and none of them share a network
	}
	return !n.Laptop
}

func sameSubnet(x, y ifInfo) bool {
	ix, iy := net.ParseIP(x.IP).To4(), net.ParseIP(y.IP).To4()
	if ix == nil || iy == nil || x.Mask != y.Mask || x.Mask < 8 {
		return false
	}
	m := net.CIDRMask(x.Mask, 32)
	return ix.Mask(m).Equal(iy.Mask(m))
}

// announcesOutsideLocked (0.8.8): the device can be reached from outside on its own
// outside port, so devices away from home connect straight to it instead of through the
// Cluster Master: the router mapped its port by UPnP, its outside port or its own name
// was set by hand, it is set to "Direct" (a forward made by hand on the router), or it is
// the Cluster Master, which the cluster's name leads to. A device on "Home network only"
// or "Through the Cluster Master" without a mapping is not offered an outside address:
// the cluster's name and its port would only lead to the Cluster Master. Caller holds a.mu.
func (a *App) announcesOutsideLocked(id string, n *NodeRec) bool {
	switch {
	case n.Mode == "vpn":
		return false
	case id == a.relayHolder(), n.UPnP == "ok", n.PubPort > 0, n.DDNS != "", n.Mode == "direct":
		return true
	}
	return false
}

// outsidePort: the port to use with the device's public address or dynamic DNS name.
func (n *NodeRec) outsidePort() int {
	if n.PubPort > 0 && n.PubPort < 65536 {
		return n.PubPort
	}
	return n.Port
}

type WakeDevRec struct {
	Name      string `json:"name"`
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Broadcast string `json:"broadcast"`
}

type DeviceRec struct { // phones and browsers
	Name       string `json:"name"`
	Kind       string `json:"kind"` // android, web
	Owner      string `json:"owner"`
	SecretHash string `json:"secretHash"`
	Created    int64  `json:"created"`
	Expires    int64  `json:"expires,omitempty"`
	Revoked    bool   `json:"revoked,omitempty"`
	HW         string `json:"hw,omitempty"` // the app install (0.8.3): pairing again replaces the entry
	// SignedOut (0.8.3): its owner signed the phone out (Where you are signed in); it may not
	// sign in again with its saved key until someone signs in on it with a password
	SignedOut int64 `json:"signedOut,omitempty"`
	// 0.9.2: the phone itself (devdup.go). Test is set for the test build that installs beside
	// the released app; Phone is the phone's DRM ID, hashed, when the app could read one.
	Test  bool   `json:"test,omitempty"`
	Phone string `json:"phone,omitempty"`
}

type StorageRec struct {
	Name  string            `json:"name"`
	Type  string            `json:"type"` // smb, ftp, ftps, sftp, webdav, cloud, path
	Host  string            `json:"host"`
	Port  int               `json:"port"`
	Share string            `json:"share"` // share name, base path or bucket
	User  string            `json:"user"`
	Pass  string            `json:"pass"`
	Opts  map[string]string `json:"opts"`
	Via   string            `json:"via"` // node ID that should access it, or "" for any
}

type SiteSettings struct {
	RelayOrder  []string          `json:"relayOrder"`
	SvcRoles    map[string]string `json:"svcRoles,omitempty"` // 0.7.4: service role -> "secondary" (absent: the Cluster Master)
	WakeOrder   []string          `json:"wakeOrder"`
	PushKey     string            `json:"pushKey"`
	PushMode    string            `json:"pushMode"` // off, node, external
	PushNode    string            `json:"pushNode"`
	PushURL     string            `json:"pushUrl"`
	SMTP        map[string]string `json:"smtp"`
	Webhook     string            `json:"webhook"`
	Ntfy        string            `json:"ntfy"`
	NtfyContent bool              `json:"ntfyContent"`
	// AlertsTLSAny: the webhook and ntfy server may have an invalid certificate (self-signed,
	// expired), 0.6.8. The SMTP server has its own choice: SMTP["insecure"] == "1".
	AlertsTLSAny bool `json:"alertsTlsAny"`
	// RTCICE: extra STUN or TURN server addresses for remote screens (0.6.8)
	RTCICE       []string            `json:"rtcIce,omitempty"`
	RouterWake   string              `json:"routerWake"` // host:port
	Roles        map[string][]string `json:"roles"`
	SessionHours int                 `json:"sessionHours"`
	LockoutN     int                 `json:"lockoutN"`
	AuditDays    int                 `json:"auditDays"`
	WebInternet  bool                `json:"webInternet"`
	PairAnyone   bool                `json:"pairAnyone"`
	UpdateURL    string              `json:"updateUrl"`   // "" = the Action Tunnel GitHub project
	UpdateToken  string              `json:"updateToken"` // read-only GitHub token, for a private repository
	VPNOff       bool                `json:"vpnOff,omitempty"`
	// PCBackupDir: the default save folder of PC backups; each PC gets a folder of its
	// name in it, private to the account that set the backup up (userroles.go).
	PCBackupDir string `json:"pcBackupDir,omitempty"`
	// LaptopMaster (0.8.6): laptops may be the Cluster Master like any other device. Off,
	// they take the relay and the Cluster Master roles only when no other device is on.
	LaptopMaster bool `json:"laptopMaster,omitempty"`
	// AllowOtherMaster: when RelayOrder has defined Cluster Masters, allow unlisted devices
	// to take over after all listed masters have been offline for 5 minutes. Off by default
	// so undefined desktops never self-elect or open router ports via UPnP.
	AllowOtherMaster bool `json:"allowOtherMaster,omitempty"`
	MumbleOff    bool `json:"mumbleOff,omitempty"` // the Cluster Master's voice server (0.7.2)
	// VoiceTunnel (1.0): voice guest links (their voice and text chat) go through a zero-account
	// tunnel instead of the router: "" off (the default), "cloudflare", "localhostrun".
	VoiceTunnel string `json:"voiceTunnel,omitempty"`
	// NetAnnounceOff (0.9.9): the Cluster Master stops showing the devices its master
	// browser found in Windows' Network view (netannounce.go). Absent: on.
	NetAnnounceOff bool `json:"netAnnounceOff,omitempty"`
	// NetSelfAnnounceOff: Action Tunnel devices stop announcing themselves
	// (selfannounce.go)
	NetSelfAnnounceOff bool `json:"netSelfAnnounceOff,omitempty"`
	// NetAnnounceDevs (Local Network Discovery): per device, by MAC (or IP when the MAC
	// is unknown), whether it is announced and under which name. Absent: the default.
	NetAnnounceDevs map[string]AnnPref `json:"netAnnounceDevs,omitempty"`
	Deploy          []DeployLink       `json:"deploy,omitempty"` // extra packages for Deployment > Deploy On
	// the site's internet name (0.6.3): one name for the home, kept up to date by the relay holder
	DDNS      string `json:"ddns,omitempty"`
	DDNSProv  string `json:"ddnsProvider,omitempty"` // "", a service in ddns_providers.go, url
	DDNSToken string `json:"ddnsToken,omitempty"`
	DDNSURL   string `json:"ddnsUrl,omitempty"`
	DDNSUser  string `json:"ddnsUser,omitempty"` // No-IP, YDNS, Dynu sign-in name
	DDNSKey   string `json:"ddnsKey,omitempty"`  // Dynu/IPv64 API key, only for certificates
	// OutPorts (0.7.6): the router's outside ports, when they were forwarded by hand to
	// different numbers: "voice" (TCP, to 64738), "vpn" (UDP, to 47112), "turn" (UDP, remote
	// screens). Absent or 0: the same number outside as inside.
	OutPorts map[string]int `json:"outPorts,omitempty"`
	// PlayExclude is Play Together's Exclude Audio List (playexclude.go): programs whose sound
	// guests never hear. Absent: the built-in list; empty: nothing is left out.
	PlayExclude *[]string `json:"playExclude,omitempty"`
}

// outPort: the outside port for a service, as forwarded on the router (0.7.6).
func (s *SiteSettings) outPort(kind string, def int) int {
	if p := s.OutPorts[kind]; p > 0 && p < 65536 {
		return p
	}
	return def
}

// ---------- permissions ----------

type permDef struct{ Key, Group, Label string }

var permDefs = []permDef{
	{"files.read", "Files", "Browse and read"},
	{"files.write", "Files", "Write, rename, delete"},
	{"files.transfer", "Files", "Start transfers between devices"},
	{"files.download", "Files", "Download to phone or browser"},
	{"nas.use", "Storage", "Use saved storage connections"},
	{"nas.edit", "Storage", "Add or edit storage connections"},
	{"metrics.view", "Metrics", "View live metrics"},
	{"metrics.history", "Metrics", "View history"},
	{"procs.view", "Processes", "View processes"},
	{"procs.control", "Processes", "End, restart, change priority"},
	{"services.view", "Services and startup", "View services and startup apps"},
	{"services.control", "Services and startup", "Start, stop, change startup"},
	{"power.wake", "Power", "Wake"},
	{"power.sleep", "Power", "Sleep and hibernate"},
	{"power.restart", "Power", "Restart and shut down"},
	{"power.lock", "Power", "Lock and sign out"},
	{"remote.desktop", "Remote desktop", "Connect to the desktop (Remote Desktop or VNC)"},
	{"net.diag", "Network tools", "Run diagnostics"},
	{"net.change", "Network tools", "Change adapter state"},
	{"scripts.run", "Scripts", "Run saved scripts"},
	{"scripts.edit", "Scripts", "Create and edit scripts"},
	{"sched.view", "Schedules and alerts", "View"},
	{"sched.edit", "Schedules and alerts", "Create and edit"},
	{"devices.pair", "Devices", "Pair and remove devices"},
	{"devices.config", "Devices", "Configure devices and node settings"},
	{"users.manage", "Users", "Manage users and permissions"},
	{"users.approve", "Users", "Approve account requests"},
	{"logs.event", "Logs", "View Event Log"},
	{"logs.audit", "Logs", "View audit log"},
	{"connectors.view", "Connectors", "View"},
	{"connectors.control", "Connectors", "Control (add, pause, remove items)"},
	{"connectors.config", "Connectors", "Install and configure"},
	{"chat.use", "Activities", "Chat"},
	{"voice.use", "Activities", "Voice"},
	{"watch.use", "Activities", "Watch Together"},
	{"clip.use", "Activities", "Shared clipboard"},
	{"guests.invite", "Activities", "Invite guests"},
	{"backups.own", "Backups", "See their own backups"},
	{"backups.all", "Backups", "See everyone's backups"},
}

func defaultRoles() map[string][]string {
	admin := []string{}
	for _, p := range permDefs {
		admin = append(admin, p.Key)
	}
	out := map[string][]string{"admin": admin}
	for role, perms := range roleBase {
		out[role] = perms
	}
	return out
}

func permsForRole(roles map[string][]string, role string) map[string][]string {
	out := map[string][]string{}
	for _, p := range roles[role] {
		out[p] = []string{"*"}
	}
	return out
}

func (u *UserRec) can(perm, node string) bool {
	if u == nil || u.Status != "active" {
		return false
	}
	if u.Master {
		return true
	}
	for _, n := range u.Perms[perm] {
		if n == "*" || n == node {
			return true
		}
	}
	if u.legacyRole() { // an account from before roles keeps what was open to everyone
		if openBefore[perm] {
			return true
		}
		if perm == "backups.all" {
			return u.Role == "admin" || len(u.Perms["users.manage"]) > 0
		}
	}
	return false
}

func (u *UserRec) folderOK(node, folder string) bool {
	if u.Master {
		return true
	}
	for _, f := range u.Folders {
		if f == "*" || f == node+":"+folder || f == "*:"+folder || f == node+":*" {
			return true
		}
	}
	return false
}

func (u *UserRec) storageOK(id string, write bool) bool {
	if u.Master {
		return true
	}
	for _, k := range []string{id, "*"} {
		if m, ok := u.Storage[k]; ok {
			return !write || m == "rw"
		}
	}
	return false
}

// ---------- database operations (caller holds a.mu) ----------

func (a *App) recGet(kind, id string) *Record {
	r := a.db.Recs[rkey(kind, id)]
	if r == nil || r.Del {
		return nil
	}
	return r
}

func (a *App) recList(kind string) []*Record {
	out := []*Record{}
	for _, r := range a.db.Recs {
		if r.Kind == kind && !r.Del {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func decode[T any](r *Record) *T {
	if r == nil {
		return nil
	}
	var v T
	if json.Unmarshal(r.Data, &v) != nil {
		return nil
	}
	return &v
}

func (a *App) nextVer(prev *Record) int64 {
	v := time.Now().UnixNano()
	if prev != nil && prev.Ver >= v {
		v = prev.Ver + 1
	}
	return v
}

// recPut stores a record and schedules replication. signer is required for users.
func (a *App) recPut(kind, id string, data any, del bool, signer string, key ed25519.PrivateKey) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	prev := a.db.Recs[rkey(kind, id)]
	r := &Record{Kind: kind, ID: id, Ver: a.nextVer(prev), Origin: a.node.NodeID, Del: del, Data: b, Ep: a.node.Epoch}
	if key != nil {
		r.By = signer
		r.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(key, r.payload()))
	}
	if err := a.validRec(r, prev); err != nil {
		return err
	}
	a.db.Recs[rkey(kind, id)] = r
	a.noteRecStored(r)
	a.dirtyDB()
	return nil
}

func (a *App) userRec(name string) *UserRec {
	return decode[UserRec](a.recGet("user", strings.ToLower(name)))
}

func (a *App) settings() *SiteSettings {
	s := decode[SiteSettings](a.recGet("settings", "site"))
	if s == nil {
		s = &SiteSettings{}
	}
	if s.Roles == nil {
		s.Roles = defaultRoles()
	}
	if s.SessionHours == 0 {
		s.SessionHours = 24 * 7
	}
	if s.LockoutN == 0 {
		s.LockoutN = 5
	}
	if s.AuditDays == 0 {
		s.AuditDays = 180
	}
	if s.PushMode == "" {
		s.PushMode = "node"
	}
	return s
}

// kindPerm is the permission a user needs to sign each kind of replicated record.
// Records are accepted from other nodes only with a valid signature by such a user,
// so a node holding the site key cannot inject scripts, storage, connectors or settings.
var kindPerm = map[string]string{"script": "scripts.edit", "schedule": "sched.edit", "alert": "sched.edit", "storage": "nas.edit",
	"connector": "connectors.config", "settings": "devices.config", "savedjob": "files.transfer", "device": "devices.pair",
	"wakedev": "devices.config", "label": "net.diag", "vpnpeer": "", "backup": "devices.config", "inbox": "files.transfer", "website": "files.transfer", "signinqr": "devices.pair", "foldersync": "files.transfer", "webfilter": "files.transfer",
	"userscript": "scripts.edit"}

func canSome(u *UserRec, perm string) bool { return u.Master || len(u.Perms[perm]) > 0 }

// sput writes a record signed by the user behind the request.
func (a *App) sput(c *Ctx, kind, id string, data any, del bool) error {
	if c == nil || c.Sess == nil || c.Sess.Priv == nil {
		return errors.New("sign in again on this device to make this change")
	}
	return a.recPut(kind, id, data, del, c.Name, c.Sess.Priv)
}

// delSigned deletes a record (leaving an empty tombstone) and answers the request.
func (a *App) delSigned(w http.ResponseWriter, c *Ctx, kind, id string) bool {
	a.mu.Lock()
	var err error
	if a.recGet(kind, id) != nil {
		err = a.sput(c, kind, id, struct{}{}, true)
	}
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return false
	}
	okJSON(w)
	return true
}

func (a *App) signerOf(r *Record) (*UserRec, error) {
	if r.Sig == "" || r.By == "" {
		return nil, errors.New(r.Kind + " records must be signed")
	}
	su := a.userRec(r.By)
	if su == nil || su.Status != "active" {
		return nil, errors.New("unknown or disabled signer")
	}
	if err := a.verifyWith(su.PubKey, r); err != nil {
		return nil, err
	}
	return su, nil
}

// validKind checks signed, non-user records.
func (a *App) validKind(r, prev *Record) error {
	if r.Kind == "node" {
		// 0.8.4: a device revoked by a Master Recovery never comes back, under its old
		// identity or with its old certificate
		if !r.Del && a.nodeRecRevoked(r) {
			return errors.New("this device was revoked by a Master Recovery")
		}
		// a node publishes its own record; others may create it (adoption) or, if signed
		// by a user allowed to pair devices, remove it
		if r.Origin == r.ID || prev == nil || (prev.Del && !r.Del) {
			return nil
		}
		su, err := a.signerOf(r)
		if err != nil {
			return err
		}
		if !canSome(su, "devices.pair") {
			return errors.New("signer may not remove devices")
		}
		return nil
	}
	if r.Kind == "webscheme" {
		// 0.7.6: which scheme (http or https) a web page answered on, written unsigned by
		// the device that probed it, so the whole site tries the right one first
		if r.Sig == "" {
			if a.recGet("node", r.Origin) == nil && r.Origin != a.node.NodeID {
				return errors.New("unknown device")
			}
			if ws := decode[webSchemeRec](r); !r.Del && (ws == nil || (ws.Scheme != "http" && ws.Scheme != "https")) {
				return errors.New("bad web scheme")
			}
			return nil
		}
		_, err := a.signerOf(r)
		return err
	}
	if r.Kind == "webcopy" {
		// 0.7.3: a saved website copy is written by the device that downloaded it, when the
		// job ends (no one is signed in to sign it). Before 0.7.3 these were refused as an
		// unknown kind, so finished backups never appeared under Saved copies. The device
		// may write and remove its own; anyone else removes one with a signed request.
		if r.Sig == "" {
			if prev != nil && !prev.Del && prev.Origin != r.Origin {
				return errors.New("only the device that saved this copy may change it unsigned")
			}
			if a.recGet("node", r.Origin) == nil && r.Origin != a.node.NodeID {
				return errors.New("unknown device")
			}
			return nil
		}
		su, err := a.signerOf(r)
		if err != nil {
			return err
		}
		if !canSome(su, "files.transfer") {
			return errors.New("signer may not modify saved copies")
		}
		if !r.Del {
			if prev == nil || prev.Del {
				return errors.New("signer may only update or remove saved copies")
			}
			var oldWC, newWC WebCopy
			if json.Unmarshal(prev.Data, &oldWC) != nil || json.Unmarshal(r.Data, &newWC) != nil {
				return errors.New("bad webcopy record")
			}
			if oldWC.Website != newWC.Website || oldWC.Title != newWC.Title || oldWC.URL != newWC.URL ||
				oldWC.Loc != newWC.Loc || oldWC.Start != newWC.Start || oldWC.Saved != newWC.Saved ||
				oldWC.Files != newWC.Files || oldWC.Bytes != newWC.Bytes || oldWC.Node != newWC.Node ||
				oldWC.Videos != newWC.Videos {
				return errors.New("signer may only change viewer settings on saved copies")
			}
		}
		return nil
	}
	if r.Kind == "rkey" || r.Kind == "rorder" { // 0.8.4: Master Recovery (recovery.go)
		return a.validRecoveryRec(r, prev)
	}
	if r.Kind == "squse" { // 0.8.5: scans of a sign-in code with a number of uses (signinqr.go)
		return a.validSQUse(r, prev)
	}
	if r.Kind == "lockdown" { // 0.8.5: Lockdown (lockdown.go)
		return a.validLockdownRec(r, prev)
	}
	if r.Kind == "rcard" || r.Kind == "rcardx" { // 0.8.5: replacing a lost card (cardreplace.go)
		return a.validCardRec(r, prev)
	}
	if r.Kind == "ipban" { // 0.9.2: blocked internet addresses (ipban.go)
		return a.validIPBan(r, prev)
	}
	if r.Kind == "flood" { // 0.9.9: a device in attack mode (floodguard.go)
		return a.validFloodRec(r, prev)
	}
	if r.Kind == "powerlog" { // power history (powerlog.go)
		return a.validPowerLog(r, prev)
	}
	if r.Kind == "wakestat" { // 0.10.0: how long devices take to wake (waketrack.go)
		return a.validWakeStat(r, prev)
	}
	if r.Kind == "pwreset" { // 0.8.3: password reset requests (sessions.go)
		return a.validPwReset(r, prev)
	}
	perm, ok := kindPerm[r.Kind]
	if !ok {
		return errors.New("unknown record kind")
	}
	su, err := a.signerOf(r)
	if err != nil {
		return err
	}
	switch r.Kind {
	case "signinqr": // 0.7.4: sign-in QR codes, made by the master, user managers or device pairers
		if su.Master || canSome(su, "users.manage") || canSome(su, "devices.pair") {
			return nil
		}
		return errors.New("signer may not make sign-in codes")
	case "vpnpeer":
		return a.vpnPeerRule(r, prev, su)
	case "inbox":
		// the phone's owner may clear their own deliveries without transfer rights
		for _, x := range []*Record{prev, r} {
			if b := decode[InboxRec](x); x != nil && b != nil && (b.Owner == r.By || b.By == r.By) && (r.Del || canSome(su, perm)) {
				return nil
			}
		}
		if su.Master {
			return nil
		}
	case "device":
		owner := ""
		if d := decode[DeviceRec](r); d != nil {
			owner = d.Owner
		}
		if prev != nil {
			if d := decode[DeviceRec](prev); d != nil {
				owner = d.Owner
			}
		}
		if canSome(su, perm) || (prev != nil && owner == r.By) || (prev == nil && owner == r.By && canSome(su, perm)) {
			return nil
		}
		return errors.New("signer may not change this device")
	case "foldersync": // 0.7.5: like a saved job, only its owner (or the master) changes it
		owner := ""
		for _, x := range []*Record{prev, r} {
			if s := decode[FolderSyncRec](x); x != nil && s != nil && s.Owner != "" {
				owner = s.Owner
				break
			}
		}
		if su.Master || (owner == r.By && canSome(su, perm)) {
			return nil
		}
		return errors.New("only the owner can change a folder sync")
	case "savedjob":
		owner := ""
		for _, x := range []*Record{prev, r} {
			if s := decode[SavedJobRec](x); x != nil && s != nil && s.Owner != "" {
				owner = s.Owner
				break
			}
		}
		if su.Master || (owner == r.By && canSome(su, perm)) {
			return nil
		}
		return errors.New("only the owner can change a saved job")
	case "storage":
		for _, x := range []*Record{prev, r} {
			if s := decode[StorageRec](x); x != nil && s != nil && storageMasterOnly(s) && !su.Master {
				return errors.New("only the master can manage mounted-path or custom cloud storage")
			}
		}
	case "connector":
		for _, x := range []*Record{prev, r} {
			if s := decode[ConnRec](x); x != nil && s != nil && s.Type == "exec" && !su.Master {
				return errors.New("only the master can manage external addon programs")
			}
		}
	case "settings":
		if r.ID == "frontdoor" && !su.Master { // 0.8.9: the front door's certificate and pages
			return errors.New("only the master can change the front door")
		}
		if !su.Master {
			if o, n := decode[SiteSettings](prev), decode[SiteSettings](r); n != nil && n.LaptopMaster && (o == nil || !o.LaptopMaster) {
				return errors.New("only the master can let laptops be the Cluster Master")
			}
		}
		if prev != nil && !su.Master && !su.can("users.manage", "*") {
			o, n := decode[SiteSettings](prev), decode[SiteSettings](r)
			if o != nil && n != nil && (o.WebInternet != n.WebInternet || o.SessionHours != n.SessionHours || o.LockoutN != n.LockoutN ||
				o.AuditDays != n.AuditDays || o.PairAnyone != n.PairAnyone || o.UpdateURL != n.UpdateURL || o.UpdateToken != n.UpdateToken || o.VPNOff != n.VPNOff || o.PushKey != n.PushKey || !equalJSON(o.Roles, n.Roles)) {
				return errors.New("only the master or a user manager can change security settings")
			}
		}
	}
	if !canSome(su, perm) {
		return errors.New("signer lacks " + perm)
	}
	return nil
}

func storageMasterOnly(s *StorageRec) bool {
	if s.Type == "path" || s.Type == "nfs" {
		return true
	}
	if s.Type == "cloud" {
		p := s.Opts["provider"]
		return !cloudProviderAllowed(p)
	}
	return false
}

// validRec enforces the signing rules for every record kind.
func (a *App) validRec(r, prev *Record) error {
	if r.Kind != "user" {
		return a.validKind(r, prev)
	}
	if r.Del {
		return a.checkSig(r, prev)
	}
	u := decode[UserRec](r)
	if u == nil {
		return errors.New("bad user record")
	}
	if r.Sig == "" {
		// Unsigned records are allowed only as new account requests.
		if prev != nil || u.Status != "pending" || u.Master || len(u.Perms) > 0 {
			return errors.New("unsigned user record refused")
		}
		return nil
	}
	if r.By == r.ID && prev != nil {
		// A user may change their own password, two-factor, theme and layout.
		old := decode[UserRec](prev)
		if old != nil && old.Status == "active" && !old.Master && u.Master == old.Master && u.Status == old.Status && u.Role == old.Role && u.NoVPN == old.NoVPN &&
			equalJSON(u.Perms, old.Perms) && equalJSON(u.Folders, old.Folders) && equalJSON(u.Storage, old.Storage) {
			if err := a.verifyWith(old.PubKey, r); err == nil {
				return nil
			}
		}
	}
	return a.checkSig(r, prev)
}

func equalJSON(x, y any) bool {
	a, _ := json.Marshal(x)
	b, _ := json.Marshal(y)
	return bytes.Equal(a, b)
}

func (a *App) verifyWith(pub string, r *Record) error {
	pk, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(pk) != ed25519.PublicKeySize {
		return errors.New("bad public key")
	}
	sig, err := base64.StdEncoding.DecodeString(r.Sig)
	if err != nil || !ed25519.Verify(pk, r.payload(), sig) {
		return errors.New("bad signature")
	}
	return nil
}

// checkSig accepts a signature by the site root (master) key, or by an active
// user whose own record is master-signed and holds users.manage.
func (a *App) checkSig(r, prev *Record) error {
	if r.Sig == "" {
		return errors.New("user records must be signed")
	}
	if a.verifyWith(a.node.SiteRoot, r) == nil {
		return nil
	}
	sr := a.recGet("user", r.By)
	if sr == nil {
		return errors.New("unknown signer")
	}
	su := decode[UserRec](sr)
	if su == nil || su.Status != "active" {
		return errors.New("unknown or disabled signer")
	}
	if err := a.verifyWith(su.PubKey, r); err != nil {
		return err
	}
	nu := decode[UserRec](r)
	var old *UserRec
	if prev != nil && !prev.Del {
		old = decode[UserRec](prev)
	}
	// only the master changes the master, in either direction
	if (nu != nil && nu.Master) || (old != nil && old.Master) {
		if !su.Master {
			return errors.New("only the master can change the master")
		}
	}
	// the signer's own record must come from the master
	if a.verifyWith(a.node.SiteRoot, sr) != nil {
		return errors.New("signer's account is not confirmed by the master")
	}
	if su.can("users.manage", "*") {
		return nil
	}
	// a user who may only approve can turn a pending request into an account,
	// granting no more than they hold and nothing about users or devices
	if su.can("users.approve", "*") && old != nil && old.Status == "pending" {
		if r.Del {
			return nil
		}
		if nu == nil || nu.Status != "active" || nu.Master {
			return errors.New("approvers can only activate pending requests")
		}
		for p, nodes := range nu.Perms {
			if strings.HasPrefix(p, "users.") || strings.HasPrefix(p, "devices.") {
				return errors.New("approvers cannot grant user or device management")
			}
			for _, n := range nodes {
				if !su.can(p, n) {
					return errors.New("approvers cannot grant more than they hold")
				}
			}
		}
		return nil
	}
	return errors.New("signer may not manage users")
}

// merge applies records from a trusted source (setup, a backup, an import); returns how
// many were taken.
func (a *App) merge(in []*Record) int { return a.mergeFrom(in, "") }

// mergeFrom applies records received from the device from ("" for a trusted source).
// 0.8.4: recovery orders go first, so a device that missed a Master Recovery applies it
// before anything else in the same batch; if that order revoked the sender, the rest of
// its batch is dropped. Then the master's records, so records it signed with a new key
// check out.
func (a *App) mergeFrom(in []*Record, from string) int {
	var rk, ord, users, rest []*Record
	for _, r := range in {
		if r == nil || r.Kind == "" || r.ID == "" || len(r.ID) > 128 {
			continue
		}
		switch r.Kind {
		case "rkey":
			rk = append(rk, r)
		case "rorder":
			ord = append(ord, r)
		case "user":
			users = append(users, r)
		case "rcard":
			rest = append([]*Record{r}, rest...) // before the cancellations that name it
		default:
			rest = append(rest, r)
		}
	}
	n := a.mergeList(rk) // a device joining now learns the recovery key first
	sort.Slice(ord, func(i, j int) bool { return ord[i].ID < ord[j].ID })
	n += a.mergeList(ord)
	a.applyRecoveryLocked()
	if from == "" || !a.nodeRevoked(from) {
		n += a.mergeList(rk) // signed again by a new master key, after the order that made it
		sort.SliceStable(users, func(i, j int) bool {
			ui, uj := decode[UserRec](users[i]), decode[UserRec](users[j])
			return ui != nil && ui.Master && !(uj != nil && uj.Master)
		})
		n += a.mergeList(users)
		n += a.mergeList(rest)
	}
	if n > 0 {
		a.saveDB()
		a.onDBChange()
	}
	return n
}

// mergeList takes each record that is newer than this device's copy and valid. Caller holds a.mu.
func (a *App) mergeList(in []*Record) int {
	n := 0
	// 0.8.4: a version far in the future would win over every later change for good
	limit := time.Now().Add(24 * time.Hour).UnixNano()
	for _, r := range in {
		if r.Ver > limit {
			continue
		}
		k := rkey(r.Kind, r.ID)
		cur := a.db.Recs[k]
		if cur != nil && (cur.Ver > r.Ver || (cur.Ver == r.Ver && cur.Origin >= r.Origin)) {
			continue
		}
		if a.epochOK(r) != nil || a.validRec(r, cur) != nil {
			continue
		}
		a.db.Recs[k] = r
		a.noteRecStored(r)
		n++
	}
	return n
}

func (a *App) dirtyDB() {
	a.saveDB()
	select {
	case a.syncNow <- struct{}{}:
	default:
	}
	a.onDBChange()
}

func (a *App) saveDB() {
	if err := a.vault.Save("site.dat", a.db); err != nil {
		logf("cannot save the cluster database: %v", err)
	}
}

// ---------- node-to-node authentication ----------

func (a *App) peerMAC(from, ts, method, path string) string {
	return macWith(a.node.SiteKey, from, ts, method, path)
}

func macWith(key []byte, from, ts, method, path string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(from + "|" + ts + "|" + method + "|" + path))
	return hex.EncodeToString(m.Sum(nil))
}

// peerOK: a valid node signature from a live member of the site. A removed node
// keeps the key but loses access. Caller holds a.mu.
// It must also be signed by the device's own key once its record carries one; a device
// that missed a site key rotation is accepted on the previous key only with that
// signature (and is told to fetch the new key).
func (a *App) peerOK(from string, r *http.Request) bool {
	n := decode[NodeRec](a.recGet("node", from))
	if n == nil || a.nodeRevoked(from) || a.nodeRecRevoked(a.recGet("node", from)) || !a.peerSigOK(from, r) {
		return false
	}
	g := a.macOKAny(from, r.Header.Get("X-AT-TS"), r.Header.Get("X-AT-MAC"), r.Method, r.URL.Path)
	return g == a.node.KeyGen || (g >= 0 && n.PubKey != "")
}

func (a *App) peerMACOK(from, ts, mac, method, path string) bool {
	if len(a.node.SiteKey) == 0 || from == "" {
		return false
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || time.Since(time.Unix(t, 0)).Abs() > 5*time.Minute {
		return false
	}
	return hmac.Equal([]byte(mac), []byte(a.peerMAC(from, ts, method, path)))
}
