// Action Tunnel node 0.3.2.
// One codebase for the Windows node, the always-on agent (Synology, Raspberry Pi,
// any Linux box) and the self-hosted push gateway.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"embed"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	version       = "1.0.23"
	defaultPort   = 47110
	discoveryPort = 47111
)

//go:embed web
var webFS embed.FS

type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// NoSub publishes only the files directly in the folder; subfolders are included by default
	NoSub bool `json:"noSub,omitempty"`
	// Exclude lists subfolders (slash-separated, relative to Path) that do not inherit the
	// folder's publishing: they and everything below them are hidden and refused.
	Exclude []string `json:"exclude,omitempty"`
}

// excludedPath reports whether rel (slash-separated, relative to the folder) is an excluded
// subfolder or lies inside one. Names compare without case, so an exclusion cannot be
// sidestepped on case-insensitive disks (Windows, most NAS shares).
func excludedPath(exclude []string, rel string) bool {
	lr := foldRel(rel)
	if lr == "" {
		return false
	}
	for _, e := range exclude {
		le := foldRel(e)
		if le != "" && (lr == le || strings.HasPrefix(lr, le+"/")) {
			return true
		}
	}
	return false
}

// foldRel normalises a relative path for comparison: lower case, and trailing dots and
// spaces dropped from each name (Windows opens "Private." and "Private " as "Private").
func foldRel(p string) string {
	parts := strings.Split(cleanRel(p), "/")
	for i, s := range parts {
		parts[i] = strings.ToLower(strings.TrimRight(s, ". "))
	}
	return strings.Join(parts, "/")
}

// cleanExcludes tidies a list of excluded subfolders: relative, slash-separated, no
// duplicates, and none inside another excluded one.
func cleanExcludes(in []string) ([]string, error) {
	out := []string{}
	for _, e := range in {
		e = strings.TrimSpace(strings.ReplaceAll(e, "\\", "/"))
		if e == "" {
			continue
		}
		if strings.HasPrefix(e, "/") || strings.Contains(e, ":") {
			return nil, errors.New("excluded subfolders are given relative to the folder, for example Private or Photos/2019")
		}
		for _, part := range strings.Split(e, "/") {
			if part == ".." {
				return nil, errors.New("excluded subfolders must be inside the folder")
			}
		}
		if e = cleanRel(e); e != "" {
			out = append(out, e)
		}
	}
	if len(out) > 500 {
		return nil, errors.New("too many excluded subfolders (500 at most)")
	}
	sort.Slice(out, func(i, j int) bool {
		return len(out[i]) < len(out[j]) || (len(out[i]) == len(out[j]) && out[i] < out[j])
	})
	kept := []string{}
	for _, e := range out {
		if !excludedPath(kept, e) {
			kept = append(kept, e)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return strings.ToLower(kept[i]) < strings.ToLower(kept[j]) })
	return kept, nil
}

type NodeConf struct {
	Former   *formerSite `json:"former,omitempty"` // the cluster that removed this device (rejoin.go)
	CutOff   *cutOffMark `json:"cutOff,omitempty"` // refused by the cluster (cutoff.go)
	LastSync int64       `json:"lastSync,omitempty"`
	NodeID   string      `json:"nodeId"`
	Name     string      `json:"name"`
	Kind     string      `json:"kind"`
	Port     int         `json:"port"`
	SiteID   string      `json:"siteId"`
	SiteName string      `json:"siteName"`
	SiteKey  []byte      `json:"siteKey"`
	SiteRoot string      `json:"siteRoot"`
	KeyGen   int         `json:"keyGen"`
	PrevKeys [][]byte    `json:"prevKeys,omitempty"`
	// Epoch (0.8.4): the last Master Recovery this device applied (recovery.go)
	Epoch int `json:"epoch,omitempty"`
	// CardSeen (0.8.5): when this device first saw each request to replace a lost recovery
	// card; the wait is counted from here, whatever time the request claims (cardreplace.go)
	CardSeen    map[string]int64 `json:"cardSeen,omitempty"`
	Folders     []Folder         `json:"folders"`
	Desc        string           `json:"desc,omitempty"`        // shown behind the (i) of the device
	WebUI       string           `json:"webUi,omitempty"`       // the device's own web interface, overrides the detected one
	WebUIScheme string           `json:"webUiScheme,omitempty"` // Synology: "http" or "https" for DSM; "" = as DSM is set up (0.6.3)
	Laptop      bool             `json:"laptop,omitempty"`      // often away from home: reached by its own address, not the home network (0.6.3)
	DeviceType  string           `json:"deviceType,omitempty"`  // 0.8.7: nas, server, desktop or laptop set by hand; "" = detected (portable.go)

	Mode      string   `json:"mode"` // lan, direct, vpn, relay
	ListenIPs []string `json:"listenIps"`
	UPnP      bool     `json:"upnp"`
	// NetDefaults (0.8.8): 1 once UPnP was turned on and "Home network only" moved to
	// "Direct" by default, so a later choice of the user is never overridden again
	NetDefaults int    `json:"netDefaults,omitempty"`
	DDNSProv    string `json:"ddnsProvider"` // duckdns, url
	DDNSDomain  string `json:"ddnsDomain"`
	PublicPort  int    `json:"publicPort,omitempty"` // router's outside port, when it differs from Port
	LeasePort   int    `json:"leasePort,omitempty"`  // the outside ports leased to this device (portlease.go)
	LeaseWeb    int    `json:"leaseWeb,omitempty"`   // for its own port and its web interface relay
	DDNSToken   string `json:"ddnsToken"`
	DDNSURL     string `json:"ddnsUrl"`
	DDNSUser    string `json:"ddnsUser,omitempty"`
	PublicIPURL string `json:"publicIpUrl"`
	HomeNet     string `json:"homeNet"`

	SampleSec     int                      `json:"sampleSec"`
	HistoryDays   int                      `json:"historyDays"`
	LogDays       int                      `json:"logDays"` // service log: days kept
	KeepAwake     bool                     `json:"keepAwake"`
	KeepAwakeOff  bool                     `json:"keepAwakeOff,omitempty"`
	WarnSec       int                      `json:"warnSec"`
	WakePort      int                      `json:"wakePort"`
	WakeRepeat    int                      `json:"wakeRepeat"`
	ChunkKB       int                      `json:"chunkKb"`
	BwLimitKB     int                      `json:"bwLimitKb"`
	RclonePath    string                   `json:"rclonePath"`
	AutoUpdate    bool                     `json:"autoUpdate"`
	ClipUser      string                   `json:"clipUser,omitempty"`  // 0.7.4: whose universal clipboard this PC shares
	ClipApply     bool                     `json:"clipApply,omitempty"` // put received items on this PC's clipboard
	ClipAuto      bool                     `json:"clipAuto,omitempty"`  // send what is copied on this PC by itself
	UpdateChan    string                   `json:"updateChannel"`
	LogLevel      string                   `json:"logLevel"`
	NotifyConn    bool                     `json:"notifyConnect"`
	PushGateway   bool                     `json:"pushGateway"`
	TokenOverride map[string]string        `json:"tokenOverride,omitempty"`
	Pending       map[string]PendingChange `json:"pending,omitempty"`
	NextFP        string                   `json:"nextFp,omitempty"`
	NextPub       string                   `json:"nextPub,omitempty"`
	WakeMACs      []WakeMAC                `json:"wakeMacs,omitempty"`
	FwPrivateOnly bool                     `json:"fwPrivateOnly,omitempty"` // Windows: accept connections on Private networks only
	NicRoles      map[string]string        `json:"nicRoles,omitempty"`      // 0.9.3: the adapter's address for each function (discovery.go)
	NoWake        bool                     `json:"noWake,omitempty"`        // wake-on-LAN turned off for this device
	WakeTimersOff bool                     `json:"wakeTimersOff,omitempty"` // disable OS wake timers on this device
	VPN           VPNConf                  `json:"vpn,omitempty"`
	PresetSites   []string                 `json:"-"`

	// VPNRelay: this PC connects to the VPN over TCP (vpn_tcp.go)
	VPNRelay *VPNRelayConf `json:"vpnRelay,omitempty"`
}

type failRec struct {
	n     int
	until time.Time
	last  time.Time
}

type App struct {
	mu        sync.Mutex
	node      NodeConf
	db        SiteDB
	vault     *Vault
	dir       string
	exeDir    string
	setupCode string
	cert      tls.Certificate
	certFP    string

	sessions  map[string]*Session
	fails     map[string]*failRec
	webFails  map[string]*webFail // 0.9.2: failed web sign-ins from the internet (ipban.go)
	pairs     map[string]pairCode
	syncNow   chan struct{}
	syncAt    map[string]syncTimes // when each peer last asked us, and we it (sync2.go)
	links     awayLinks // awaylink.go
	online    map[string]time.Time // node ID -> last contact
	addrs     map[string]string    // node ID -> last working host:port
	beacons   map[string]beacon    // unpaired nodes seen on the LAN
	dsmKey    string
	sitesSeen map[string]*siteSeen // sites seen on the LAN while this device is not set up

	// 0.8.8: the cluster database is being got again after it was found damaged (main), and
	// the devices of this cluster seen by a signed beacon that the empty database does not
	// know yet: it syncs with those, without the certificate check it has no record for
	rebuilding atomic.Bool
	bootPeers  map[string]bool

	met    *Metrics
	jobs   *JobQueue
	notes  []Note
	helper *HelperQueue
	power  *PowerState
	conns  map[string]*connRuntime
	// 0.8.9: the front door (frontdoor.go): the request handler and its routes
	rootH http.Handler
	mux   *http.ServeMux
	// chat (0.7.0): the IRC hub, on the Cluster Master
	chatOnce sync.Once
	// the voice server on the Cluster Master (0.7.2)
	mumbleMu sync.Mutex
	mumbleS  *mumbleServer
	chatH    *chatHub
	ix       *ixStore
	push     *PushHub
	alertSt  map[string]*alertState
	logBuf   []string
	pubIP    string
	stopCh   chan struct{}

	unreach     map[string]time.Time // node ID -> last failed attempt to reach it (cleared on success)
	netKick     chan bool            // runs the reachability loop now; true = reset first
	lastHolder          string               // relay holder last seen by holderWatch
	resumedAt           time.Time            // when onResume last ran, for wake-up settle window
	allMastersDownSince time.Time            // when all defined RelayOrder masters first appeared offline
	masterAskAt         time.Time            // last time this device asked LAN peers if they see the master(s)
	masterNoneLogged    bool                 // whether "no defined Cluster Master online" was logged
	upSince             map[string]time.Time // when each device last came online, for handing the relay back
	candHolder  string               // holder being confirmed by holderWatch
	candSince   time.Time
	relayChg    relayChange       // last relay holder change, shown to clients
	hb          holdBack          // 0.8.7: why the chosen primary does not hold the relay (holdlog.go)
	beat        beatState         // heartbeat: Primary/Secondary heartbeat (heartbeat.go)
	stag        staggerState      // one Cluster Master updates at a time (updstagger.go)
	rc          *recovState       // 0.8.4: the recovery chain, read from the database (recovery.go)
	strand      strandState       // devices that refuse this one (rejoin.go)
	knocks      map[string]*knock // removed devices still trying (cutoff.go); under mu
	rejoin      rejoinRun         // this device asking to be let back in
	rejoins     rejoinList        // removed devices asking this cluster
	lockApplied int               // 0.8.5: epoch+1 of the Lockdown this device has applied (lockdown.go)
	cardGen     int               // 0.8.5: changes when a card replacement record is stored (cardreplace.go)
}

var app *App

// bestEffort: a writer whose errors are ignored (a console that may not exist).
type bestEffort struct{ w io.Writer }

func (b bestEffort) Write(p []byte) (int, error) {
	b.w.Write(p)
	return len(p), nil
}

// logMu guards logBuf only. logf is called while a.mu is held (saveDB, leaveLocked),
// so it must never take a.mu.
var logMu sync.Mutex

func logf(f string, v ...any) {
	s := fmt.Sprintf(f, v...)
	log.Print(s)
	if app != nil {
		logMu.Lock()
		app.logBuf = append(app.logBuf, time.Now().Format("2006-01-02 15:04:05 ")+s)
		if len(app.logBuf) > 500 {
			app.logBuf = app.logBuf[len(app.logBuf)-500:]
		}
		logMu.Unlock()
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func randDigits(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		d, _ := rand.Int(rand.Reader, big.NewInt(10))
		s += d.String()
	}
	return s
}

func (a *App) saveNode() {
	setNicRoles(a.node.NicRoles) // 0.9.3
	if err := a.vault.Save("node.dat", a.node); err != nil {
		logf("cannot save node settings: %v", err)
	}
}

func (a *App) inSite() bool { return a.node.SiteID != "" }

func (a *App) defaults() {
	n := &a.node
	if n.NodeID == "" {
		n.NodeID = randHex(8)
	}
	if n.Name == "" {
		n.Name, _ = os.Hostname()
	}
	if n.Port == 0 {
		n.Port = defaultPort
	}
	if n.Kind == "" {
		n.Kind = "node"
		if runtime.GOOS != "windows" {
			n.Kind = "agent"
		}
	}
	// 0.8.8: UPnP is on by default and every device announces its own outside port, so
	// devices away from home reach it directly instead of through the Cluster Master.
	// Before, new devices started as "Home network only" with UPnP off. This runs once:
	// "Through the Cluster Master" and "Only on the adapters I pick" are kept as chosen.
	if n.NetDefaults < 1 {
		n.NetDefaults = 1
		n.UPnP = true
		if n.Mode == "" || n.Mode == "lan" {
			n.Mode = "direct"
		}
	}
	if n.Mode == "" {
		n.Mode = "direct"
	}
	if n.SampleSec == 0 {
		n.SampleSec = 2
	}
	if n.HistoryDays == 0 {
		n.HistoryDays = 30
	}
	if n.LogDays == 0 {
		n.LogDays = logDaysDefault
	}
	serviceLog.setKeep(n.LogDays)
	if n.WarnSec == 0 {
		n.WarnSec = 30
	}
	if n.WakePort == 0 {
		n.WakePort = 9
	}
	if n.WakeRepeat == 0 {
		n.WakeRepeat = 3
	}
	if n.ChunkKB == 0 {
		n.ChunkKB = 1024
	}
	if n.UpdateChan == "" {
		n.UpdateChan = "stable"
	}
}

// migrate imports a 0.1.x config.json (plain JSON) on first start of 0.2.
func (a *App) migrate() {
	p := filepath.Join(a.dir, "config.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var old struct {
		NodeID, Name string
		Port         int
		Folders      []Folder
	}
	if jsonUnmarshal(b, &old) == nil {
		a.node.NodeID, a.node.Name, a.node.Port, a.node.Folders = old.NodeID, old.Name, old.Port, old.Folders
	}
	os.Rename(p, p+".v01-backup")
	logf("imported settings from version 0.1; the account must be created again (0.2 uses a new, encrypted account store)")
}

func main() {
	dataDir := flag.String("data", defaultDataDir(), "folder for configuration and certificate")
	port := flag.Int("port", 0, "port to listen on (default 47110, or the saved one)")
	install := flag.Bool("install", false, "install as a system service, open the firewall (run as administrator)")
	uninstall := flag.Bool("uninstall", false, "remove the service and firewall rules")
	agent := flag.Bool("agent", false, "run as the always-on agent (no process or power functions)")
	pushOnly := flag.Bool("push-gateway", false, "run only the push gateway (for a server outside the home)")
	pushKey := flag.String("push-key", "", "push key shown in Settings > Notifications (push gateway mode)")
	showVer := flag.Bool("version", false, "print the version")
	vncHelper := flag.String("vnc-helper", "", "serve one VNC viewer from this desktop session (used by the service)")
	showCode := flag.Bool("show-code", false, "show the first-time setup code (administrator)")
	recLocal := flag.Bool("recover-local", false, "lost the recovery card: a code to ask for a new one on this Cluster Master (administrator)")
	cgi := flag.Bool("cgi", false, "relay one request from the Synology DSM window (used by the package)")
	wizard := flag.Bool("firstrun-from-env", false, "store the Synology install wizard's answers (used by the package)")
	dsmHelper := flag.Bool("dsm-helper", false, "run the privileged Synology DSM folder/ACL helper (started as root via Task Scheduler)")
	flag.Parse()
	if *vncHelper != "" {
		vncRunHelper(*vncHelper)
		return
	}
	if *cgi || strings.HasSuffix(os.Args[0], ".cgi") {
		runCGI(*dataDir)
		return
	}
	if *dsmHelper {
		if err := runDSMHelper(*dataDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *wizard {
		if err := writeFirstRunFromEnv(*dataDir); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}
	attachConsole()
	if *recLocal {
		runRecoverLocal(*dataDir)
		return
	}
	if *showCode {
		b, err := os.ReadFile(filepath.Join(*dataDir, "setup-code.txt"))
		if err != nil {
			showMessage("Action Tunnel", "No setup code: this device is already set up, or the service has not started yet.")
		} else {
			code := strings.TrimSpace(string(b))
			note := ""
			if runtime.GOOS == "windows" && setClipboard(code) { // on Linux the text would go when this exits
				note = " (copied to the clipboard)"
			}
			showMessage("Action Tunnel", "Setup code: "+code+note+"\n\nPaste it in Action Tunnel on another device to add this PC to your cluster. On this PC itself no code is needed.")
		}
		return
	}
	if *showVer {
		fmt.Println("Action Tunnel", version)
		return
	}
	if *pushOnly {
		runPushGateway(*port, *pushKey, *dataDir)
		return
	}
	if *install || *uninstall {
		exe, _ := os.Executable()
		var err error
		p := *port
		if p == 0 {
			p = defaultPort
		}
		if *install {
			err = installService(exe, *dataDir, p)
		} else {
			err = uninstallService()
		}
		if err != nil {
			fmt.Println("Failed:", err)
			os.Exit(1)
		}
		fmt.Println("Done.")
		return
	}
	runMaybeService(func(stop chan struct{}) { run(*dataDir, *port, *agent, stop) })
}

func run(dataDir string, port int, agent bool, stop chan struct{}) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatalf("cannot create data folder %s: %v", dataDir, err)
	}
	secureDataDir(dataDir)
	crashed := captureCrashes(dataDir)
	// 0.8.7: the file first, and the console only when there is one. A Windows service
	// has no console: io.MultiWriter stopped at the failed console write, so nothing
	// ever reached the log file on Windows.
	serviceLog = newDayLog(dataDir) // one file a day (logfiles.go)
	log.SetOutput(io.MultiWriter(serviceLog, bestEffort{os.Stdout}))
	applyGoMemoryLimit()
	exe := installedExe()
	go cleanOldExes()
	a := &App{dir: dataDir, exeDir: filepath.Dir(exe), sessions: map[string]*Session{}, fails: map[string]*failRec{}, pairs: map[string]pairCode{},
		syncNow: make(chan struct{}, 1), online: map[string]time.Time{}, unreach: map[string]time.Time{}, netKick: make(chan bool, 1), addrs: map[string]string{}, beacons: map[string]beacon{},
		db: SiteDB{Recs: map[string]*Record{}}, conns: map[string]*connRuntime{}, alertSt: map[string]*alertState{}, stopCh: stop, sitesSeen: map[string]*siteSeen{}}
	theApp = a
	hopApp.Store(a)
	go hopJanitor()
	app = a
	v, err := openVault(dataDir)
	if err != nil {
		log.Fatalf("%v", err)
	}
	a.vault = v
	a.ix = newIxStore(a.dir, v.key)
	if err := v.Load("node.dat", &a.node); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("cannot read node settings: %v", err)
	}
	setNicRoles(a.node.NicRoles) // 0.9.3: functions split between adapters
	if a.node.NodeID == "" {
		a.migrate()
	}
	log.Printf("Action Tunnel %s starting", version) // 0.8.8: which program a failed start was
	if err := v.Load("site.dat", &a.db); err != nil && !errors.Is(err, os.ErrNotExist) {
		// 0.8.8: a damaged cluster database (a crash while it was being saved) used to stop the
		// service at every start. It is set aside and this device starts with an empty one,
		// which it fills again from the other devices of the cluster (found on the network by
		// their beacons; sync.go). Only a device that belongs to a cluster can do that.
		if !a.inSite() {
			log.Fatalf("cannot read the cluster database: %v (this device is not in a cluster, so it cannot get it again)", err)
		}
		bad := filepath.Join(dataDir, "site.dat.damaged-"+time.Now().Format("20060102-150405"))
		if rerr := os.Rename(filepath.Join(dataDir, "site.dat"), bad); rerr != nil {
			log.Fatalf("cannot read the cluster database: %v (and cannot set it aside: %v)", err, rerr)
		}
		log.Printf("the cluster database could not be read (%v); set aside as %s; getting it again from the other devices", err, filepath.Base(bad))
		a.db = SiteDB{Recs: map[string]*Record{}}
		a.rebuilding.Store(true)
	}
	if a.db.Recs == nil {
		a.db.Recs = map[string]*Record{}
	}
	if agent {
		a.node.Kind = "agent"
	}
	if port != 0 {
		a.node.Port = port
	}
	a.defaults()
	if a.inSite() {
		a.strand.restore(a.node.CutOff)
	}
	a.dropOldRecovery()     // 0.8.4: the recovery email is gone
	a.applyRecoveryLocked() // an order saved but not yet applied (stopped in between)
	a.applyLockdownLocked()
	a.saveNode()

	if !a.inSite() {
		a.setupCode = randDigits(8)
		os.WriteFile(filepath.Join(a.dir, "setup-code.txt"), []byte(a.setupCode+"\n"), 0o600)
		if isDSM() { // where a DSM administrator can see it without opening any folder
			logf("Setup code: %s (only needed when setting up from another computer)", a.setupCode)
			go dsmNotify("Action Tunnel setup code: " + a.setupCode)
		}
	}
	a.cert, err = a.ensureCert()
	if err != nil {
		log.Fatalf("cannot prepare the certificate: %v", err)
	}
	fp := sha256.Sum256(a.cert.Certificate[0])
	a.certFP = hex.EncodeToString(fp[:])
	publishFingerprint(a.certFP)

	a.met = newMetrics(a)
	a.jobs = newJobQueue(a)
	a.helper = newHelperQueue()
	a.power = &PowerState{awakeKick: make(chan struct{}, 1)}
	a.push = newPushHub()
	a.loadNotes()
	a.loadSessions()
	go a.sessionSaver()

	if runtime.GOOS == "linux" {
		a.writeDSMKey()
	}
	if !a.inSite() {
		go a.firstRun()
	}
	go a.met.run()
	go a.discovery()
	go a.syncLoop()
	go a.linkLoop() // while away from home (awaylink.go)
	go a.moonGone() // what 1.0.19's Moonlight activity left behind (moon_gone.go)
	go usbStartup(a.dir) // usbip_windows.go: unbinds devices an earlier run left shared
	go a.housekeeping()
	go a.jobs.run()
	go a.scheduler()
	go a.alertLoop()
	go a.limitsLoop()
	go a.connectorLoop()
	go a.ircLoop()
	go a.mumbleLoop()
	a.vncBuiltinStart()    // after 1.0.3: Action Tunnel VNC's settings (and its network listener when on)
	go a.voiceTunnelLoop() // 1.0: guest links through a zero-account tunnel (off by default)
	go a.guestTunnelLoop() // Watch Together & Chat guest tunnels (off by default)
	go a.deskWatch()
	go a.indexLoop()
	go a.diskIndexLoop()
	go a.netLoop()
	go a.eventWatch()
	go a.nameBrowseLoop()
	go a.netAnnounceLoop() // 0.9.9: the names in Windows' Network view (netannounce.go)
	go a.netChangeLoop()
	go a.folderSyncLoop()
	go a.holderWatch()
	go a.heartbeatLoop() // heartbeat: Primary/Secondary heartbeat, 3 misses hand over
	go a.stagLoop()      // updstagger.go: router hand-off hold
	go a.updateLoop()
	go a.checkUpdateResult()
	siteDiskMatch = a.matchDisk
	go a.turnLoop()
	go a.reportCrash(crashed)
	go a.backupLoop()
	go a.adblockLoop() // filter lists for website backups, refreshed daily
	go a.resumeWatch()
	go a.keepAwakeLoop()
	go a.resumeWakeTasks()
	go a.latestLoop()
	go a.appletFillLoop()
	go a.webUIRelayLoop()
	go a.frontDoorLoop()                                        // 0.8.9
	go a.dropPortLoop()                                         // guest file drop dedicated port (default Port+6 = 47116)
	go a.clusterCertLoop()                                      // 0.9.3: the cluster's HTTPS certificate (clustercert.go)
	go func() { time.Sleep(45 * time.Second); a.rtcCodecs() }() // 0.9.3: which of AV1/VP9/VP8 ffmpeg can send here
	go a.frontDoorHandoffLoop()                                 // the Secondary takes the front door when the Primary is down
	go firewallAtStart(a)
	go a.vpnLoop()
	if a.node.VPNRelay != nil {
		if err := a.startVPNRelay(); err != nil {
			logf("VPN: the local port for TCP is taken: %v", err)
		}
	}
	go a.relaunchTray()
	go a.seenLoop()
	go a.memoryWatchLoop()

	fmt.Printf("Action Tunnel %s on %s (%s)\n", version, a.node.Name, a.node.Kind)
	fmt.Printf("Open in a browser:  https://localhost:%d\n", a.node.Port)
	for _, n := range localNets() {
		fmt.Printf("From other Cluster Nodes: https://%s:%d\n", n.IP, a.node.Port)
	}
	if a.setupCode != "" {
		fmt.Printf("\nFirst-time setup code: %s\n(also saved in %s)\n\n", a.setupCode, filepath.Join(a.dir, "setup-code.txt"))
	}
	srvs := a.listen()
	go a.departLoop()
	a.clipLoad()
	go a.clipFollow()
	if stop != nil {
		<-stop
		// 0.8.3: the sessions first: whatever stops this service may not wait long
		a.saveSessions()
		a.announceDeparture(getStopWhy(), 2*time.Second) // 0.7.4: "shut down", not "asleep"
		if getStopWhy() != "restart" {
			a.closePorts(2 * time.Second) // they do not expire by themselves
		}
		for _, s := range srvs {
			s.Close()
		}
		a.jobs.saveNow()
		a.met.saveHistory()
		a.saveSessions()
		return
	}
	select {}
}

// listenAddrs returns the host:port addresses to bind. When ListenIPs is set, it binds
// loopback plus those addresses; otherwise all interfaces.
func listenAddrs(mode string, listenIPs []string, port int) []string {
	ps := strconv.Itoa(port)
	if len(listenIPs) > 0 {
		addrs := []string{net.JoinHostPort("127.0.0.1", ps)}
		for _, ip := range listenIPs {
			addrs = append(addrs, net.JoinHostPort(ip, ps))
		}
		return addrs
	}
	// VPN mode without chosen addresses keeps listening everywhere: binding only to the VPN
	// adapters found at start would lock out the LAN and peers when the VPN comes up later
	return []string{":" + ps}
}

func (a *App) listen() []*http.Server {
	tc := withClusterCert(a.cert) // 0.9.3: the cluster's certificate when a request names its internet name
	addrs := listenAddrs(a.node.Mode, a.node.ListenIPs, a.node.Port)
	var out []*http.Server
	h := a.routes()
	a.mu.Lock()
	a.rootH = h
	a.mu.Unlock()
	go a.floodLoop() // 0.9.9: flood guard (floodguard.go)
	for _, ad := range addrs {
		s := &http.Server{Addr: ad, Handler: a.floodWrap(h), TLSConfig: tc, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 256 << 10, ErrorLog: log.New(io.Discard, "", 0)}
		out = append(out, s)
		go func(s *http.Server) {
			ln, err := a.guardListen(s.Addr)
			if err == nil {
				err = s.ServeTLS(ln, "", "")
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				logf("cannot listen on %s: %v", s.Addr, err)
				if len(addrs) == 1 {
					os.Exit(1)
				}
			}
		}(s)
	}
	return out
}

func (a *App) routes() http.Handler {
	m := http.NewServeMux()
	a.mux = m
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(b)
	})
	m.HandleFunc("GET /assets/{name}", hAsset)
	// open
	m.HandleFunc("GET /guest", a.hGuestPage)            // 0.8.7: a voice guest link
	m.HandleFunc("GET /voice", a.hGuestPage)            // 1.0: a voice guest link by its /voice address (signed-in people go on to the Voice screen)
	m.HandleFunc("GET /api/guest/voice", a.hGuestVoice) // 0.8.7: its voice (the link's token inside)
	m.HandleFunc("GET /api/guest/voice/meta", a.hGuestVoiceMeta)
	m.HandleFunc("POST /api/guest/voice/claim", a.hGuestVoiceClaim)
	m.HandleFunc("POST /api/guest/voice/login", a.hGuestVoiceLogin)
	m.HandleFunc("GET /guest/chat", a.hChatGuestPage)
	m.HandleFunc("GET /chat", a.hChatGuestPage)
	m.HandleFunc("GET /api/guest/chat/{op}", a.hGuestChat)
	m.HandleFunc("POST /api/guest/chat/{op}", a.hGuestChat)
	m.HandleFunc("GET /api/peer/cguest/{op}", a.peer(a.hPeerChatGuest))
	m.HandleFunc("POST /api/peer/cguest/{op}", a.peer(a.hPeerChatGuest))
	m.HandleFunc("GET /api/peer/tunnels", a.peer(a.hPeerTunnels))
	m.HandleFunc("GET /api/peer/unlimited", a.peer(a.hPeerUnlimited))
	m.HandleFunc("GET /drop", a.dropMasterOnly(a.hDropPage)) // guest file drop page (Cluster Master only)
	m.HandleFunc("POST /api/drop/verify", a.dropMasterOnly(a.hDropVerify))
	m.HandleFunc("POST /api/drop/init", a.dropMasterOnly(a.hDropInit))
	m.HandleFunc("POST /api/drop/chunk", a.dropMasterOnly(a.hDropChunk))
	m.HandleFunc("POST /api/drop/complete", a.dropMasterOnly(a.hDropComplete))
	m.HandleFunc("POST /api/drop/share/status", a.dropMasterOnly(a.hDropShareStatus))
	m.HandleFunc("GET /api/drop/file", a.dropMasterOnly(a.hDropFileDownload))
	m.HandleFunc("GET /guest/applet/ActionTunnelApplet.exe", a.hGuestApplet)
	m.HandleFunc("GET /guest/play/ActionTunnelPlay.exe", a.hGuestApplet)
	m.HandleFunc("GET /api/peer/applet", a.peer(a.hPeerGuestApplet))
	m.HandleFunc("GET /portable/ActionTunnelRemote.exe", a.hPortableExe)
	m.HandleFunc("GET /guest/play", a.hPlayGuestPage)       // after 1.0.2: a Play Together guest link
	m.HandleFunc("POST /api/guest/play/{op}", a.hGuestPlay) // join, offer (the screen), voice, leave
	m.HandleFunc("POST /api/peer/pguest/{op}", a.peer(a.hPeerPlayGuest))
	m.HandleFunc("GET /guest/desk", a.hDeskGuestPage) // a remote desktop link (guestdesk.go)
	m.HandleFunc("POST /api/guest/desk/{op}", a.hGuestDesk)
	m.HandleFunc("POST /api/peer/dguest/{op}", a.peer(a.hPeerDeskGuest))
	m.HandleFunc("GET /guest/watch", a.hWatchGuestPage)      // 0.9.5: a Watch Together guest link
	m.HandleFunc("GET /api/guest/watch/{op}", a.hGuestWatch) // its room, chat, picture and voice ticket
	m.HandleFunc("POST /api/guest/watch/{op}", a.hGuestWatch)
	m.HandleFunc("GET /api/peer/wguest/{op}", a.peer(a.hPeerWatchGuest))
	m.HandleFunc("GET /guest/usb", a.hUsbGuestPage)       // after 1.0.2: a USB over IP guest link (usbip_guest.go)
	m.HandleFunc("GET /api/guest/usb/{op}", a.hGuestUsb)  // its WebSocket
	m.HandleFunc("POST /api/guest/usb/{op}", a.hGuestUsb) // join, rtc, leave
	m.HandleFunc("GET /api/peer/uguest/{op}", a.peer(a.hPeerUsbGuest))
	m.HandleFunc("POST /api/peer/uguest/{op}", a.peer(a.hPeerUsbGuest))
	m.HandleFunc("GET /api/peer/usb/guest", a.peer(a.hPeerUsbGuestStream))
	m.HandleFunc("POST /api/peer/usb/rtc", a.peer(a.hPeerUsbRTC))
	m.HandleFunc("POST /api/peer/usb/guestend", a.peer(a.hPeerUsbGuestEnd))
	m.HandleFunc("POST /api/peer/wguest/{op}", a.peer(a.hPeerWatchGuest))
	m.HandleFunc("GET /api/peer/wmedia", a.peer(a.hPeerWatchMedia))
	m.HandleFunc("POST /api/peer/wguestend", a.peer(a.hPeerWatchGuestEnd))
	m.HandleFunc("GET /api/peer/voicehere", a.peer(a.hPeerVoiceHere))
	watchGuestGone = a.wgVoiceEnd
	m.HandleFunc("GET /api/status", a.hStatus)
	m.HandleFunc("GET /api/peer/hop", a.hPeerHop) // checks the peer, its epoch and Lockdown itself
	m.HandleFunc("GET /api/peer/link", a.hPeerLink) // awaylink.go, checked the same way
	m.HandleFunc("GET /api/peer/linkdata", a.hPeerLinkData)
	m.HandleFunc("POST /api/setup", a.hSetup)
	m.HandleFunc("GET /api/setup/sites", a.hSetupSites)
	m.HandleFunc("POST /api/setup/join", a.hSetupJoin)
	m.HandleFunc("POST /api/setup/probe", a.hSetupProbe)
	m.HandleFunc("POST /api/setup/restore", a.hSetupRestore)
	m.HandleFunc("POST /api/site/admit", a.unlessLocked(a.hAdmit))
	m.HandleFunc("POST /api/site/rejoin", a.unlessLocked(a.hRejoinAsk))
	m.HandleFunc("POST /api/setup/rejoin", a.hSetupRejoin)
	m.HandleFunc("GET /api/setup/logs", a.hSetupLogs)
	m.HandleFunc("GET /api/device/check", a.hDeviceCheck)
	m.HandleFunc("POST /api/join", a.hJoin)
	m.HandleFunc("POST /api/login", a.unlessLocked(a.hLogin))
	m.HandleFunc("POST /api/login/device", a.unlessLocked(a.hLoginDevice))
	m.HandleFunc("POST /api/login/invite", a.unlessLocked(a.hLoginInvite))
	m.HandleFunc("POST /api/login/qr", a.unlessLocked(a.hLoginQR))
	m.HandleFunc("POST /api/lockdown", a.hLockdown) // 0.8.5
	m.HandleFunc("POST /api/logout", a.hLogout)
	// MCP for AI assistants (0.8.1): signs in with a Bearer token, then replays calls through m
	m.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) { a.hMCP(w, r, m) })
	m.HandleFunc("POST /api/account/request", a.unlessLocked(a.hAccountRequest))
	m.HandleFunc("POST /api/pair", a.unlessLocked(a.hPair))
	m.HandleFunc("GET /api/push/stream", a.unlessLocked(a.hPushStream))
	m.HandleFunc("POST /api/push/send", a.unlessLocked(a.hPushSend))
	// node to node
	m.HandleFunc("POST /api/peer/sync", a.peer(a.hPeerSync))
	m.HandleFunc("POST /api/peer/remap", a.peer(a.hPeerRemap))
	m.HandleFunc("POST /api/peer/sync2", a.peer(a.hPeerSync2))
	m.HandleFunc("POST /api/peer/sitekey", a.hPeerSiteKey)
	m.HandleFunc("POST /api/peer/sitekey/fetch", a.hPeerSiteKeyFetch)
	m.HandleFunc("POST /api/peer/jobcreate", a.peer(a.hPeerJobCreate))
	m.HandleFunc("POST /api/peer/wake", a.peer(a.hPeerWake))
	m.HandleFunc("POST /api/peer/bye", a.peer(a.hPeerBye))
	m.HandleFunc("POST /api/peer/powerprompt", a.peer(a.hPeerPowerPrompt))
	m.HandleFunc("POST /api/peer/wakesent", a.peer(a.hPeerWakeSent))
	m.HandleFunc("POST /api/peer/heartbeat", a.peer(a.hPeerHeartbeat))
	m.HandleFunc("POST /api/peer/beatdown", a.peer(a.hPeerBeatDown))
	m.HandleFunc("GET /api/peer/masters", a.peer(a.hPeerMasters))
	m.HandleFunc("POST /api/peer/updclaim", a.peer(a.hPeerUpdClaim))
	m.HandleFunc("GET /api/peer/fdcert", a.peer(a.hPeerFDCert))           // the front door certificate, for the Secondary
	m.HandleFunc("GET /api/peer/clustercert", a.peer(a.hPeerClusterCert)) // 0.9.3: the cluster's certificate, for the other Cluster Master
	m.HandleFunc("POST /api/peer/clip", a.peer(a.hPeerClip))
	m.HandleFunc("GET /api/peer/clip", a.peer(a.hPeerClipGet))
	m.HandleFunc("POST /api/peer/wipe", a.peer(a.hPeerWipe))
	m.HandleFunc("GET /api/peer/vpnstate", a.peer(a.hPeerVPNState))
	m.HandleFunc("GET /api/peer/names", a.peer(a.hPeerNames))
	m.HandleFunc("POST /api/peer/phonemetrics", a.peer(a.hPeerPhoneMetrics))
	m.HandleFunc("POST /api/peer/phonewatch", a.peer(a.hPeerPhoneWatch))
	m.HandleFunc("POST /api/peer/waketrack", a.peer(a.hPeerWakeTrack))
	m.HandleFunc("POST /api/peer/waketask", a.peer(a.hPeerWakeTask))
	m.HandleFunc("POST /api/peer/keepawake", a.peer(a.hPeerKeepAwake))
	m.HandleFunc("POST /api/peer/indexkick", a.peer(a.hPeerIndexKick))
	m.HandleFunc("GET /api/peer/index", a.peer(a.hPeerIndex))
	m.HandleFunc("GET /api/peer/diskindex", a.peer(a.hPeerDiskIndex))
	m.HandleFunc("GET /api/peer/speed", a.peer(a.hPeerSpeed))
	m.HandleFunc("POST /api/peer/speed", a.peer(a.hPeerSpeedUp))
	m.HandleFunc("GET /api/peer/notes", a.peer(a.hPeerNotes))
	m.HandleFunc("GET /api/peer/disks", a.peer(a.hPeerDisks))
	m.HandleFunc("GET /api/peer/audit", a.peer(a.hPeerAudit))
	m.HandleFunc("GET /api/peer/jobs", a.peer(a.hPeerJobs))
	m.HandleFunc("GET /api/peer/dropactivity", a.peer(a.hPeerDropActivity))
	m.HandleFunc("GET /api/peer/dropfs", a.peer(a.hPeerDropFS))
	// local session helper (tray app)
	m.HandleFunc("GET /api/local/helper", a.hHelperPoll)
	m.HandleFunc("POST /api/local/clip", a.hLocalClip)
	m.HandleFunc("POST /api/local/helper", a.hHelperResult)
	m.HandleFunc("GET /api/local/rtc", a.hRTCHelper)
	m.HandleFunc("GET /api/local/viewers", a.hViewers)
	m.HandleFunc("POST /api/local/viewers/stop", a.hViewersStop)
	m.HandleFunc("POST /api/local/rtcdrop", a.hRTCDropTray)
	m.HandleFunc("POST /api/local/rtcdrop/next", a.hRTCDropNext)

	site := func(perm string, h ctxHandler) http.HandlerFunc { return a.api(perm, false, h) }
	node := func(perm string, h ctxHandler) http.HandlerFunc { return a.api(perm, true, h) }

	m.HandleFunc("GET /api/me", site("", a.hMe))
	m.HandleFunc("POST /api/me/password", site("", a.hMyPassword))
	m.HandleFunc("POST /api/me/totp", site("", a.hMyTOTP))
	m.HandleFunc("POST /api/me/prefs", site("", a.hMyPrefs))
	m.HandleFunc("GET /api/me/shortcuts", site("", a.hShortcuts))
	m.HandleFunc("POST /api/me/shortcuts", site("", a.hShortcutSave))
	m.HandleFunc("POST /api/me/avatar", site("", a.hMyAvatar))
	m.HandleFunc("GET /api/chat", node("", a.hChat))
	m.HandleFunc("GET /api/clip", node("", a.hClip))
	m.HandleFunc("POST /api/clip", node("", a.hClipSend))
	m.HandleFunc("DELETE /api/clip", node("", a.hClipDel))
	m.HandleFunc("POST /api/clip/pin", node("", a.hClipPin))
	m.HandleFunc("GET /api/websites", site("", a.hWebsites))
	m.HandleFunc("POST /api/websites", site("files.transfer", a.hWebsiteSave))
	m.HandleFunc("DELETE /api/websites", site("files.transfer", a.hWebsiteDel))
	m.HandleFunc("GET /api/webbrowse", site("", a.hBrowseInfo)) // Browse and download (webbrowse.go)
	m.HandleFunc("POST /api/webbrowse", site("files.transfer", a.hBrowseOpen))
	m.HandleFunc("GET /api/websites/userscripts", site("", a.hUserScripts)) // userscript.go
	m.HandleFunc("POST /api/websites/userscripts", site("scripts.edit", a.hUserScriptsSave))
	m.HandleFunc("GET /api/websites/filters", site("", a.hWebFilters))
	m.HandleFunc("POST /api/websites/filters", site("files.transfer", a.hWebFiltersSave))
	m.HandleFunc("GET /api/websites/human", node("", a.hWebHumanState))
	m.HandleFunc("POST /api/websites/human", node("", a.hWebHumanAct))
	m.HandleFunc("POST /api/chat", node("", a.hChatSend))
	m.HandleFunc("DELETE /api/chat", node("", a.hChatDelete)) // 0.7.7
	m.HandleFunc("GET /api/watch", node("", a.hWatch))        // 0.7.9: watch together
	m.HandleFunc("POST /api/watch", node("files.read", a.hWatch))
	m.HandleFunc("GET /api/watch/room", node("", a.hWatchRoom))
	m.HandleFunc("POST /api/watch/ctl", node("", a.hWatchCtl))
	m.HandleFunc("GET /api/watch/guests", node("", a.hWatchGuests)) // 0.9.5: guest links to a room
	m.HandleFunc("POST /api/watch/guests", node("", a.hWatchGuests))
	m.HandleFunc("DELETE /api/watch/guests", node("", a.hWatchGuests))
	m.HandleFunc("GET /api/chat/guests", site("", a.hChatGuests))
	m.HandleFunc("POST /api/chat/guests", site("", a.hChatGuests))
	m.HandleFunc("DELETE /api/chat/guests", site("", a.hChatGuests))
	m.HandleFunc("GET /api/guest/unlimited", site("", a.hGuestUnlimited))
	m.HandleFunc("DELETE /api/guest/unlimited", site("", a.hGuestUnlimitedDel))
	m.HandleFunc("GET /api/tunnels/status", site("", a.hTunnelsStatus))
	m.HandleFunc("POST /api/tunnels/stop", site("", a.hTunnelsStop))
	m.HandleFunc("GET /api/watch/marks", site("", a.hWatchMarks)) // 0.8.0: a video's bookmarks
	m.HandleFunc("POST /api/watch/marks", site("", a.hWatchMarks))
	m.HandleFunc("POST /api/chat/file", node("", a.hChatFileUp))
	m.HandleFunc("GET /api/mumble", site("", a.hMumble))
	m.HandleFunc("GET /api/mumble/info", site("", a.hMumbleInfo))
	m.HandleFunc("GET /api/mumble/mumla", site("", a.hMumla))
	m.HandleFunc("GET /api/voice/guests", site("", a.hVoiceGuests)) // 0.8.7: guest links
	m.HandleFunc("POST /api/voice/guests", site("", a.hVoiceGuests))
	m.HandleFunc("DELETE /api/voice/guests", site("", a.hVoiceGuests))
	m.HandleFunc("GET /api/drop/admin", site("files.transfer", a.hDropAdmin))
	m.HandleFunc("POST /api/drop/config", site("devices.config", a.hDropConfigSave))
	m.HandleFunc("POST /api/drop/link", site("files.transfer", a.hDropLinkCreate))
	m.HandleFunc("POST /api/drop/regen", site("files.transfer", a.hDropLinkRegen))
	m.HandleFunc("DELETE /api/drop/job", site("files.transfer", a.hDropJobDelete))
	m.HandleFunc("POST /api/drop/jobs/clear", site("files.transfer", a.hDropJobsClear))
	m.HandleFunc("GET /api/drop/browse", site("files.transfer", a.hDropBrowse))
	m.HandleFunc("POST /api/drop/mkdir", site("files.transfer", a.hDropMkdir))
	m.HandleFunc("POST /api/drop/share", site("files.transfer", a.hDropShareCreate))
	m.HandleFunc("DELETE /api/drop/share", site("files.transfer", a.hDropShareDelete))
	m.HandleFunc("POST /api/drop/share/direct/answer", site("files.transfer", a.hDropShareDirectAnswer))
	m.HandleFunc("POST /api/drop/tunnel/start", site("files.transfer", a.hDropTunnelStart))
	m.HandleFunc("POST /api/drop/tunnel/stop", site("files.transfer", a.hDropTunnelStop))
	m.HandleFunc("POST /api/drop/tunnel/install", site("devices.config", a.hDropTunnelInstall))
	m.HandleFunc("GET /api/chat/file", node("", a.hChatFileGet))
	m.HandleFunc("GET /api/avatar", site("", a.hAvatar))
	m.HandleFunc("GET /api/site", site("", a.hSite))
	m.HandleFunc("GET /api/power/prompts", site("", a.hPowerPrompts))
	m.HandleFunc("GET /api/power/history", site("", a.hPowerHistory))
	m.HandleFunc("GET /api/ipbans", site("users.manage", a.hIPBans))                         // 0.9.2: blocked internet addresses (ipban.go)
	m.HandleFunc("POST /api/ipbans/lift", site("users.manage", a.hIPBanLift))                // lift a block
	m.HandleFunc("GET /api/floodguard", site("users.manage", a.hFloodGuard))                 // 0.9.9: flood guard (floodguard.go)
	m.HandleFunc("POST /api/floodguard/end", site("users.manage", a.hFloodGuardEnd))         // end attack mode everywhere
	m.HandleFunc("GET /api/frontdoor", node("devices.config", a.hFrontDoor))                 // 0.8.9: the front door (frontdoor.go)
	m.HandleFunc("POST /api/frontdoor", site("devices.config", a.hFrontDoorSave))            // its settings (the master)
	m.HandleFunc("POST /api/frontdoor/fetch", node("devices.config", a.hFrontDoorFetch))     // the router's certificate, now
	m.HandleFunc("GET /api/clustercert", node("devices.config", a.hClusterCert))             // 0.9.3: the cluster's HTTPS certificate (clustercert.go)
	m.HandleFunc("POST /api/clustercert", site("devices.config", a.hClusterCertSave))        // its source (the master)
	m.HandleFunc("POST /api/clustercert/fetch", node("devices.config", a.hClusterCertFetch)) // copy from the router now
	m.HandleFunc("GET /api/vpn", site("", a.hVPN))
	m.HandleFunc("POST /api/vpn/peer", site("", a.hVPNPeer))
	m.HandleFunc("DELETE /api/vpn/peer", site("", a.hVPNPeerDel))
	m.HandleFunc("GET /api/vpn/diag", site("", a.hVPNDiag))
	m.HandleFunc("GET /api/vpn/portcheck", node("", a.hVPNPortCheck))
	m.HandleFunc("POST /api/vpn/repair", site("", a.hVPNRepair))
	m.HandleFunc("GET /api/net/routes", site("", a.hNetRoutes)) // 0.9.10: static routes on the home network (routes.go)
	m.HandleFunc("POST /api/net/routes/refresh", site("", a.hNetRoutesRefresh))
	m.HandleFunc("GET /api/diag/node", site("", a.hDiagNode))
	m.HandleFunc("GET /api/diag/site", site("net.diag", a.hDiagSite))
	m.HandleFunc("GET /api/diag/bundle", site("users.manage", a.hDiagBundle))
	m.HandleFunc("GET /api/diag/logs", node("users.manage", a.hDiagLogs))
	m.HandleFunc("GET /api/diag/metrics", node("metrics.view", a.hDiagMetrics))
	m.HandleFunc("GET /api/diag/memory", node("users.manage", a.hDiagMemory))
	m.HandleFunc("GET /api/diag/pprof/", node("users.manage", a.hDiagPprof))
	m.HandleFunc("GET /api/diag/pprof/{kind}", node("users.manage", a.hDiagPprof))
	m.HandleFunc("POST /api/phone/metrics", site("", a.hPhoneMetrics))
	m.HandleFunc("POST /api/phone/watch", site("", a.hPhoneWatch))
	m.HandleFunc("GET /api/phone/report", site("", a.hPhoneReport))
	m.HandleFunc("GET /api/phone/want", site("", a.hPhoneWant))
	m.HandleFunc("POST /api/phonertc/offer", site("", a.hPhoneRTCOffer))
	m.HandleFunc("POST /api/phonertc/answer", node("", a.hPhoneRTCAnswer))
	m.HandleFunc("PUT /api/phonertc/frame", node("", a.hPhoneRTCFrame))
	m.HandleFunc("GET /api/phonertc/want", node("", a.hPhoneRTCWant))
	m.HandleFunc("GET /api/phonertc/caps", site("", a.hPhoneRTCCaps))
	m.HandleFunc("GET /api/phonertc/input", node("", a.hPhoneRTCInput))
	m.HandleFunc("POST /api/phonertc/stop", node("", a.hPhoneRTCStop))
	m.HandleFunc("POST /api/peer/phonescreen", a.peer(a.hPeerPhoneScreen))
	m.HandleFunc("POST /api/peer/phonefs", a.peer(a.hPeerPhoneFs))
	m.HandleFunc("GET /api/phonefs", site("", a.hPhoneFs))
	m.HandleFunc("POST /api/phonefs/answer", node("", a.hPhoneFsAnswer))
	m.HandleFunc("PUT /api/phonefs/data", node("", a.hPhoneFsData))
	m.HandleFunc("GET /api/peer/diagprobe", a.peer(a.hPeerDiagProbe))
	m.HandleFunc("POST /api/webui/ticket", site("", a.hWebUITicket))
	m.HandleFunc("POST /api/webui/resolve", site("", a.hWebUIResolve))
	m.HandleFunc("POST /api/webui/diag", node("", a.hWebUIDiag)) // 0.7.7: HTTP/HTTPS and certificate check; 0.7.8: run by the device it is sent to (the addon's host)
	m.HandleFunc("GET /api/sysinfo", node("metrics.view", a.hSysInfo))
	m.HandleFunc("GET /api/netmap", site("", a.hNetMap))
	m.HandleFunc("POST /api/index/refresh", node("files.read", a.hIndexRefresh))
	m.HandleFunc("POST /api/site/settings", site("devices.config", a.hSiteSettings))
	m.HandleFunc("GET /api/site/joinqr", site("devices.pair", a.hJoinQR))
	m.HandleFunc("GET /api/site/qr", site("", a.hSiteQR)) // 0.8.9: the site address as a QR code
	m.HandleFunc("GET /api/roles", site("", a.hRoles))
	m.HandleFunc("GET /api/signinqr", site("", a.hSigninQRList))
	m.HandleFunc("POST /api/signinqr", site("", a.hSigninQRMake))
	m.HandleFunc("DELETE /api/signinqr", site("", a.hSigninQRDel))
	m.HandleFunc("GET /api/users", site("", a.hUsers))
	m.HandleFunc("POST /api/users", site("users.manage", a.hUserSave))
	m.HandleFunc("POST /api/users/approve", site("users.approve", a.hUserApprove))
	m.HandleFunc("POST /api/users/decline", site("users.approve", a.hUserDecline))
	m.HandleFunc("DELETE /api/users", site("users.manage", a.hUserDelete))
	m.HandleFunc("POST /api/pair/code", site("devices.pair", a.hPairCode))
	m.HandleFunc("GET /api/pair/qr", site("devices.pair", a.hPairQR))
	m.HandleFunc("POST /api/devices/revoke", site("", a.hDeviceRevoke))
	m.HandleFunc("POST /api/devices/prune", site("devices.pair", a.hDevicePrune))
	m.HandleFunc("POST /api/wakedev", site("devices.config", a.hWakeDevAdd))
	m.HandleFunc("DELETE /api/wakedev", site("devices.config", a.hWakeDevDel))
	m.HandleFunc("POST /api/nodes/remove", site("devices.pair", a.hNodeRemove))
	m.HandleFunc("POST /api/nodes/adopt", site("devices.pair", a.hNodeAdopt))
	m.HandleFunc("POST /api/rejoin/start", site("devices.pair", a.hRejoinStart))
	m.HandleFunc("POST /api/rejoin/cancel", site("devices.pair", a.hRejoinCancel))
	m.HandleFunc("POST /api/rejoin/approve", site("devices.pair", a.hRejoinDecide))
	m.HandleFunc("POST /api/rejoin/deny", site("devices.pair", a.hRejoinDecide))
	m.HandleFunc("POST /api/wake", site("", a.hWake))
	m.HandleFunc("POST /api/wake/sent", site("", a.hWakeSent))
	m.HandleFunc("POST /api/waketask", site("", a.hWakeTask))
	m.HandleFunc("GET /api/notifications", site("", a.hNotes))
	m.HandleFunc("POST /api/notifications/read", site("", a.hNotesRead))
	m.HandleFunc("POST /api/notifications/ack", site("", a.hNotesAck))
	m.HandleFunc("GET /api/audit", site("logs.audit", a.hAudit))
	m.HandleFunc("GET /api/push/token", site("", a.hPushToken))
	m.HandleFunc("POST /api/config/export", site("users.manage", a.hExport))
	m.HandleFunc("POST /api/config/import", site("users.manage", a.hImport))
	m.HandleFunc("POST /api/labels", site("net.diag", a.hLabel))
	// storage, schedules, alerts, scripts, saved jobs, connectors (site records)
	m.HandleFunc("POST /api/storage", site("nas.edit", a.hStorageSave))
	m.HandleFunc("DELETE /api/storage", site("nas.edit", a.hStorageDel))
	m.HandleFunc("POST /api/storage/test", node("nas.edit", a.hStorageTest))
	m.HandleFunc("GET /api/schedules", site("sched.view", a.hSchedules))
	m.HandleFunc("POST /api/schedules", site("sched.edit", a.hScheduleSave))
	m.HandleFunc("DELETE /api/schedules", site("sched.edit", a.hScheduleDel))
	m.HandleFunc("POST /api/schedules/run", site("sched.edit", a.hScheduleRun))
	m.HandleFunc("GET /api/alerts", site("sched.view", a.hAlerts))
	m.HandleFunc("POST /api/alerts", site("sched.edit", a.hAlertSave))
	m.HandleFunc("DELETE /api/alerts", site("sched.edit", a.hAlertDel))
	m.HandleFunc("GET /api/scripts", site("", a.hScripts))
	m.HandleFunc("POST /api/scripts", site("scripts.edit", a.hScriptSave))
	m.HandleFunc("DELETE /api/scripts", site("scripts.edit", a.hScriptDel))
	m.HandleFunc("GET /api/savedjobs", site("", a.hSavedJobs))
	m.HandleFunc("POST /api/savedjobs", site("files.transfer", a.hSavedJobSave))
	m.HandleFunc("DELETE /api/savedjobs", site("files.transfer", a.hSavedJobDel))
	m.HandleFunc("POST /api/savedjobs/run", site("files.transfer", a.hSavedJobRun))
	m.HandleFunc("GET /api/connectors", site("connectors.view", a.hConnectors))
	m.HandleFunc("POST /api/connectors", site("connectors.config", a.hConnectorSave))
	m.HandleFunc("DELETE /api/connectors", site("connectors.config", a.hConnectorDel))
	// files (location-routed)
	m.HandleFunc("GET /api/fs/roots", site("", a.hFsRoots))
	m.HandleFunc("GET /api/fs/dirs", node("devices.config", a.hFsDirs))
	m.HandleFunc("POST /api/fs/dirs", node("devices.config", a.hFsMkdirAbs))
	m.HandleFunc("GET /api/fs/list", site("", a.hFsList))
	m.HandleFunc("GET /api/fs/read", site("", a.hFsRead))
	m.HandleFunc("GET /api/fs/play", site("", a.hFsPlay))
	m.HandleFunc("GET /api/fs/thumb", site("", a.hFsThumb))
	m.HandleFunc("GET /api/fs/thumbs", site("", a.hFsThumbs))
	m.HandleFunc("GET /api/fs/props", site("", a.hFsProps))
	m.HandleFunc("GET /api/fs/hash", site("", a.hFsHash))
	m.HandleFunc("GET /api/foldersync", node("", a.hFolderSyncs))
	m.HandleFunc("POST /api/foldersync", site("files.transfer", a.hFolderSyncSave))
	m.HandleFunc("DELETE /api/foldersync", site("files.transfer", a.hFolderSyncDel))
	m.HandleFunc("POST /api/foldersync/run", node("files.transfer", a.hFolderSyncRun))
	m.HandleFunc("POST /api/foldersync/pause", site("files.transfer", a.hFolderSyncPause)) // 0.7.8
	m.HandleFunc("PUT /api/fs/write", site("", a.hFsWrite))
	m.HandleFunc("POST /api/fs/op", site("", a.hFsOp))
	m.HandleFunc("GET /api/fs/search", site("", a.hFsSearch))
	m.HandleFunc("GET /api/search/files", site("", a.hSearchFiles)) // 0.9.2: the title bar search
	m.HandleFunc("POST /api/dupes/scan", site("", a.hDupeStart))    // 0.9.2: duplicate files
	m.HandleFunc("GET /api/dupes/scan", site("", a.hDupeStatus))
	m.HandleFunc("DELETE /api/dupes/scan", site("", a.hDupeStop))
	m.HandleFunc("POST /api/dupes/hash", site("", a.hDupeHash))
	m.HandleFunc("GET /api/fs/usage", site("", a.hFsUsage))
	m.HandleFunc("GET /api/fs/archive", site("", a.hFsArchive))
	m.HandleFunc("GET /api/disk/usage", node("users.manage", a.hDiskUsage))
	m.HandleFunc("POST /api/disk/delete", node("users.manage", a.hDiskDelete))
	m.HandleFunc("GET /api/jobs", site("", a.hJobs))
	m.HandleFunc("POST /api/jobs", site("files.transfer", a.hJobCreate))
	m.HandleFunc("POST /api/jobs/action", site("", a.hJobAction))
	// node-scoped (proxied to the target node)
	m.HandleFunc("GET /api/metrics", node("metrics.view", a.hMetrics))
	m.HandleFunc("GET /api/history", node("metrics.history", a.hHistory))
	m.HandleFunc("POST /api/recheck", node("metrics.view", a.hRecheck))
	m.HandleFunc("GET /api/processes", node("procs.view", a.hProcs))
	m.HandleFunc("GET /api/top", node("procs.view", a.hTop)) // the busiest apps, measured only while asked (0.7.7)
	m.HandleFunc("POST /api/processes/action", node("procs.control", a.hProcAction))
	m.HandleFunc("GET /api/services", node("services.view", a.hServices))
	m.HandleFunc("POST /api/services/action", node("services.control", a.hServiceAction))
	m.HandleFunc("GET /api/startup", node("services.view", a.hStartup))
	m.HandleFunc("POST /api/startup/action", node("services.control", a.hStartupAction))
	m.HandleFunc("POST /api/power", node("", a.hPower))
	m.HandleFunc("GET /api/power", node("", a.hPowerState))
	m.HandleFunc("GET /api/power/sleepcheck", node("", a.hSleepCheck))
	m.HandleFunc("GET /api/wol/readiness", node("metrics.view", a.hWolReadiness))
	m.HandleFunc("POST /api/wol/fix", node("devices.config", a.hWolFix))
	m.HandleFunc("GET /api/tools/wol", node("metrics.view", a.hWolDiag))
	m.HandleFunc("POST /api/tools/wol/wake-disable", node("devices.config", a.hWolWakeDisable))
	m.HandleFunc("GET /api/node/settings", node("devices.config", a.hNodeSettings))
	m.HandleFunc("POST /api/node/settings", node("devices.config", a.hNodeSettingsSave))
	m.HandleFunc("GET /api/node/pending", node("devices.config", a.hPending))
	m.HandleFunc("POST /api/node/apply", node("devices.config", a.hPendingApply))
	m.HandleFunc("POST /api/node/cert", node("devices.config", a.hCertImport))
	m.HandleFunc("GET /api/browse", node("devices.config", a.hBrowse))
	m.HandleFunc("GET /api/webcopies", a.api("", false, a.hWebCopies))
	m.HandleFunc("DELETE /api/webcopies", a.api("files.transfer", false, a.hWebCopyDel))
	m.HandleFunc("POST /api/webcopies/open", a.api("", false, a.hWebCopyOpen))
	m.HandleFunc("POST /api/webcopies/hide", a.api("files.transfer", false, a.hWebCopyHide))
	m.HandleFunc("POST /api/webcopies/scripts", a.api("files.transfer", false, a.hWebCopyScripts))
	m.HandleFunc("GET /api/webcopies/tree", a.api("", false, a.hWebCopyTree))
	m.HandleFunc("GET /webcopy/", a.hWebCopyServe)
	m.HandleFunc("POST /api/folders", node("devices.config", a.hFolderAdd))
	m.HandleFunc("DELETE /api/folders", node("devices.config", a.hFolderDel))
	m.HandleFunc("PUT /api/folders", node("devices.config", a.hFolderEdit))
	m.HandleFunc("GET /api/dsm/helper/status", node("devices.config", a.hDSMHelperStatus))
	m.HandleFunc("POST /api/dsm/folder/grant", node("devices.config", a.hDSMFolderGrant))
	m.HandleFunc("POST /api/dsm/share/create", node("devices.config", a.hDSMShareCreate))
	m.HandleFunc("GET /api/fs/shares", node("files.read", a.hShares))
	m.HandleFunc("POST /api/tools/ping", node("net.diag", a.hPing))
	m.HandleFunc("POST /api/tools/trace", node("net.diag", a.hTrace))
	m.HandleFunc("POST /api/tools/dns", node("net.diag", a.hDNS))
	m.HandleFunc("POST /api/tools/dnsfix", node("net.diag", a.hDNSFix)) // 0.7.8: DNS troubleshooter
	m.HandleFunc("POST /api/tools/port", node("net.diag", a.hPort))
	m.HandleFunc("POST /api/tools/scan", node("net.diag", a.hPortScan))
	m.HandleFunc("POST /api/tools/lanscan", node("net.diag", a.hLanScan))
	m.HandleFunc("GET /api/names", site("net.diag", a.hNames))
	m.HandleFunc("POST /api/tools/speed", node("net.diag", a.hSpeed))
	m.HandleFunc("GET /api/tools/speed", node("net.diag", a.hSpeedStatus))
	m.HandleFunc("GET /api/tools/connections", node("net.diag", a.hConnections))
	m.HandleFunc("GET /api/tools/adapters", node("net.diag", a.hAdapters))
	m.HandleFunc("POST /api/tools/adapter", node("net.change", a.hAdapterAction))
	m.HandleFunc("GET /api/tools/reach", node("net.diag", a.hReach))
	m.HandleFunc("POST /api/tools/reach/reset", node("devices.config", a.hReachReset))
	m.HandleFunc("GET /api/discover", node("nas.edit", a.hDiscover))
	m.HandleFunc("POST /api/scripts/run", node("scripts.run", a.hScriptRun))
	m.HandleFunc("GET /api/shell/kinds", node("", a.hShellKinds))
	m.HandleFunc("POST /api/shell/start", node("", a.hShellStart))
	m.HandleFunc("POST /api/shell/write", node("", a.hShellWrite))
	m.HandleFunc("GET /api/shell/read", node("", a.hShellRead))
	m.HandleFunc("POST /api/shell/close", node("", a.hShellClose))
	m.HandleFunc("POST /api/shell/resize", node("", a.hShellResize))
	m.HandleFunc("GET /api/eventlog", node("logs.event", a.hEventLog))
	m.HandleFunc("GET /api/updates", node("logs.event", a.hUpdates))
	m.HandleFunc("GET /api/applog", node("logs.event", a.hAppLog))
	m.HandleFunc("GET /api/connector", node("connectors.view", a.hConnector))
	m.HandleFunc("POST /api/connector/action", node("connectors.control", a.hConnectorAction))
	m.HandleFunc("GET /api/connector/detail", node("connectors.view", a.hConnectorDetail))
	m.HandleFunc("GET /api/connector/stream", node("connectors.view", a.hConnectorStream))
	m.HandleFunc("GET /api/connector/icon", node("connectors.view", a.hConnectorIcon))
	m.HandleFunc("GET /api/update/check", node("", a.hUpdateCheck)) // version info only; installing needs devices.config
	m.HandleFunc("POST /api/update/apply", node("devices.config", a.hUpdateApply))
	m.HandleFunc("GET /api/update/download", node("", a.hUpdateDownload))
	m.HandleFunc("GET /api/backup", node("users.manage", a.hBackupGet))
	m.HandleFunc("POST /api/backup", node("users.manage", a.hBackupSave))
	m.HandleFunc("GET /api/backup/file", node("users.manage", a.hBackupFile))
	m.HandleFunc("POST /api/sensors/pawnio", node("devices.config", a.hPawnIOInstall))
	m.HandleFunc("POST /api/node/leave", node("users.manage", a.hLeave))
	m.HandleFunc("POST /api/site/destroy", node("users.manage", a.hSiteDestroy))
	m.HandleFunc("GET /api/tunnel", node("remote.desktop", a.hTunnel))
	m.HandleFunc("GET /api/usb", node("remote.desktop", a.hUsb))               // after 1.0.2: USB over IP (usbip.go)
	m.HandleFunc("POST /api/usb/share", node("remote.desktop", a.hUsbShare))   // share a device plugged in here
	m.HandleFunc("DELETE /api/usb/share", node("remote.desktop", a.hUsbShare)) // stop
	m.HandleFunc("GET /api/usb/sessions", node("remote.desktop", a.hUsbSessions))
	m.HandleFunc("POST /api/usb/padfwd", node("remote.desktop", a.hUsbPadFwd)) // a controller sent as a virtual one
	m.HandleFunc("GET /api/usb/import", node("remote.desktop", a.hUsbImport))  // at-tunnel from the device's node
	m.HandleFunc("GET /api/usb/links", site("", a.hUsbLinks))                  // guest links (usbip_guest.go)
	m.HandleFunc("POST /api/usb/links", site("", a.hUsbLinks))
	m.HandleFunc("DELETE /api/usb/links", site("", a.hUsbLinks))
	m.HandleFunc("POST /api/rdp/open", site("", a.hRDPOpen))
	m.HandleFunc("GET /api/rdp/status", node("remote.desktop", a.hRDPStatus))
	m.HandleFunc("GET /api/rtc/config", node("remote.desktop", a.hRTCConfig))
	m.HandleFunc("POST /api/rtc/offer", node("remote.desktop", a.hRTCOffer))
	m.HandleFunc("POST /api/rtc/identify", node("remote.desktop", a.hRTCIdentify))
	m.HandleFunc("POST /api/rtc/close", node("remote.desktop", a.hRTCClose))
	m.HandleFunc("POST /api/rtc/drop", node("remote.desktop", a.hRTCDrop))
	m.HandleFunc("GET /api/rtc/drop", node("remote.desktop", a.hRTCDropState))
	m.HandleFunc("PUT /api/rtc/drop/file", node("remote.desktop", a.hRTCDropPut))
	m.HandleFunc("GET /api/rtc/drop/out", node("remote.desktop", a.hRTCDropOut))
	m.HandleFunc("GET /api/rtc/drop/list", node("remote.desktop", a.hRTCDropList))
	m.HandleFunc("POST /api/rtc/drop/end", node("remote.desktop", a.hRTCDropEnd))
	m.HandleFunc("GET /api/play", node("remote.desktop", a.hPlay)) // after 1.0.2: Play Together links on this PC
	m.HandleFunc("GET /api/desk", node("remote.desktop", a.hDesk)) // remote desktop links of this PC
	m.HandleFunc("POST /api/desk", node("remote.desktop", a.hDesk))
	m.HandleFunc("DELETE /api/desk", node("remote.desktop", a.hDesk))
	m.HandleFunc("GET /api/play/host", node("remote.desktop", a.hPlayHost))
	m.HandleFunc("POST /api/play/host", node("remote.desktop", a.hPlayHost))
	m.HandleFunc("POST /api/play", node("remote.desktop", a.hPlay))
	m.HandleFunc("DELETE /api/play", node("remote.desktop", a.hPlay))
	m.HandleFunc("POST /api/rdp/enable", node("devices.config", a.hRDPEnable))
	m.HandleFunc("GET /api/vnc/setup", node("remote.desktop", a.hVNCSetupGet)) // 0.8.8: VNC state, Pi VNC / Pi Connect job
	m.HandleFunc("POST /api/vnc/setup", node("devices.config", a.hVNCSetup))
	m.HandleFunc("GET /api/vnc/builtin", node("remote.desktop", a.hVNCBuiltinGet)) // after 1.0.3: Action Tunnel VNC (atvnc.go)
	m.HandleFunc("POST /api/vnc/builtin", node("devices.config", a.hVNCBuiltinSet))
	// 0.5.0
	m.HandleFunc("GET /api/activity", site("", a.hActivity))
	m.HandleFunc("GET /api/events", site("", a.hEvents))
	m.HandleFunc("POST /api/peer/changed", a.peer(a.hPeerChanged))
	m.HandleFunc("POST /api/rclone/install", node("", a.hRcloneInstall))
	m.HandleFunc("POST /api/ffmpeg/install", node("", a.hFfmpegInstall))
	m.HandleFunc("GET /api/ffmpeg/install", node("", a.hFfmpegStatus))
	m.HandleFunc("GET /api/pihole/setup", node("connectors.config", a.hPiSetup)) // Pi-hole configuration wizard
	m.HandleFunc("POST /api/pihole/setup", node("connectors.config", a.hPiSetupFix))
	m.HandleFunc("GET /api/deps/catalog", site("", a.hDepsCatalog)) // 0.8.8: third-party programs
	m.HandleFunc("GET /api/deps", node("", a.hDeps))
	m.HandleFunc("POST /api/deps/install", node("devices.config", a.hDepInstall))
	m.HandleFunc("GET /api/deps/install", node("", a.hDepInstallStatus))
	m.HandleFunc("POST /api/cloud/login", node("nas.edit", a.hCloudLogin))
	m.HandleFunc("GET /api/cloud/login", node("", a.hCloudLoginStatus))
	m.HandleFunc("POST /api/cloud/login/answer", node("", a.hCloudLoginAnswer))
	m.HandleFunc("GET /api/storage/about", site("", a.hStorageAbout))
	m.HandleFunc("GET /api/pcbackup/folders", site("", a.hPCBackupFolders))
	m.HandleFunc("GET /api/pcbackup/paths", node("devices.config", a.hBackupPaths))
	m.HandleFunc("GET /api/deploy", site("", a.hDeploy))
	m.HandleFunc("GET /api/deploy/link", site("", a.hDeployLink))
	m.HandleFunc("GET /api/deploy/dl", a.hDeployDownload)
	m.HandleFunc("GET /api/public/packages", a.hPublicPackages)
	m.HandleFunc("GET /api/vnc/packages", site("", a.hVNCPackages))
	m.HandleFunc("GET /api/vnc/ws", site("", a.hVNCWeb)) // the in-browser VNC screen (vncweb.go)
	m.HandleFunc("GET /api/inbox", site("", a.hInbox))
	m.HandleFunc("POST /api/inbox", site("files.transfer", a.hInboxAdd))
	m.HandleFunc("POST /api/inbox/done", site("", a.hInboxDone))
	a.routes06(m, site, node)
	a.routesSessions(m, site)
	a.routesPhoneBackup(m, site)
	a.routesRecovery(m, site)
	a.routesCard(m) // 0.8.5

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		// 1.0 skins: a skin's board shows views as panes, each the view's own pop-out page in a
		// frame of the main window. Frames stay limited to this same address; other sites still
		// cannot frame the app.
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		if r.Header.Get("X-AT-From") != "" {
			a.mu.Lock()
			h.Set("X-AT-KeyGen", strconv.Itoa(a.node.KeyGen))
			a.mu.Unlock()
		}
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; font-src 'self' data:")
		if la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && !privateIP(clientIP(r)) {
			noteInboundHTTP(la, r.RemoteAddr) // 0.8.2: which of its addresses the router forwards to
		}
		// 0.8.2: a paired phone's own session opens the page from anywhere, as its API calls
		// already do: the app's remote screen, media rooms and voice are this page
		if !privateIP(clientIP(r)) && r.URL.Path == "/" && !a.settings0().WebInternet && !a.appSessionCookie(r) {
			http.Error(w, "The web interface is not available from the internet on this cluster. Use the app, or turn this on in Settings.", 403)
			return
		}
		m.ServeHTTP(w, r)
	})
}

// appSessionCookie: the request carries a live session of a paired phone that has not been
// removed from the cluster (the app's full interface sets it as its cookie).
func (a *App) appSessionCookie(r *http.Request) bool {
	ck, err := r.Cookie("at_session")
	if err != nil || ck.Value == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[ck.Value]
	if s == nil || s.Kind != "app" || time.Now().After(s.Exp) {
		return false
	}
	dv := decode[DeviceRec](a.recGet("device", s.Device))
	return !a.devRevoked(s.Device, dv) && s.Epoch == a.node.Epoch
}

func (a *App) settings0() *SiteSettings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings()
}

// hAsset: GET /assets/{name}, the web interface's files.
func hAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	b, err := webFS.ReadFile("web/" + name)
	if err != nil || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	ct := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".webp": "image/webp", ".wasm": "application/wasm", ".txt": "text/plain; charset=utf-8", ".md": "text/markdown; charset=utf-8", ".json": "application/json", ".py": "text/plain; charset=utf-8"}[filepath.Ext(name)]
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

var _, cgnatNet, _ = net.ParseCIDR("100.64.0.0/10")

func privateIP(s string) bool {
	ip := net.ParseIP(s)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// carrier-grade NAT range used by Tailscale and other VPNs
	return cgnatNet.Contains(ip)
}

var theApp *App

func isLoopback(r *http.Request) bool {
	ip := net.ParseIP(clientIP(r))
	return ip != nil && ip.IsLoopback()
}

func trimLower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
