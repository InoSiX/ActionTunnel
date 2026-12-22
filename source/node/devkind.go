package main

// devkind.go: what sort of device an address is (smart plug, light dimmer, TV, NAS…),
// guessed from its name and its maker. The maker comes from the IEEE MAC prefix
// registry (ouidata/oui.tsv.gz, built by ouidata/gen.py) or the router's client list.
// The kind is shown on Local Network Discovery and sent to Windows as the PnP-X
// device category, so File Explorer › Network can group devices by Category.
// Explorer knows a fixed list of category names (explorerCategory); anything else,
// also Microsoft's newer dotted names (kindCategory), lands under "Other Devices".

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"regexp"
	"strings"
	"sync"
)

//go:embed ouidata/oui.tsv.gz
var ouiGz []byte

var ouiTable = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	zr, err := gzip.NewReader(bytes.NewReader(ouiGz))
	if err != nil {
		return m
	}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		if p, n, ok := strings.Cut(sc.Text(), "\t"); ok {
			m[p] = n
		}
	}
	return m
})

// ouiVendor: the maker the IEEE registry lists for a MAC's first three bytes. Locally
// administered (randomised, "private Wi-Fi address") MACs have none.
func ouiVendor(mac string) string {
	h := strings.ToUpper(strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.TrimSpace(mac)))
	if len(h) < 6 {
		return ""
	}
	if b := h[1]; b == '2' || b == '6' || b == 'A' || b == 'E' {
		return ""
	}
	return ouiTable()[h[:6]]
}

// routerVendors: makers the ASUS addon's client list gave, by MAC (lower case).
var routerVendors sync.Map

func noteRouterVendor(mac, vendor string) {
	mac, vendor = strings.ToLower(strings.TrimSpace(mac)), strings.TrimSpace(vendor)
	if mac == "" || vendor == "" || vendor == "<nil>" {
		return
	}
	routerVendors.Store(mac, vendor)
}

// devVendor: the best maker name for a MAC: the short list in tools.go, then the IEEE
// registry, then what the router says.
func devVendor(mac string) string {
	if v := macVendor(mac); v != "" {
		return v
	}
	if v := ouiVendor(mac); v != "" {
		return v
	}
	if v, ok := routerVendors.Load(strings.ToLower(strings.TrimSpace(mac))); ok {
		return v.(string)
	}
	return ""
}

// Device kinds, as shown to people, with their PnP-X category for Windows.
const (
	KindComputer   = "Computer"
	KindPhone      = "Phone or tablet"
	KindNAS        = "Network storage (NAS)"
	KindPrinter    = "Printer"
	Kind3DPrinter  = "3D printer"
	KindRouter     = "Router or Wi-Fi"
	KindTV         = "TV or streamer"
	KindSpeaker    = "Smart speaker"
	KindAV         = "AV receiver"
	KindConsole    = "Game console"
	KindCamera     = "Camera or doorbell"
	KindPlug       = "Smart plug"
	KindDimmer     = "Light dimmer"
	KindSwitch     = "Light switch"
	KindFan        = "Fan controller"
	KindLights     = "Lights or LED controller"
	KindHub        = "Smart home hub"
	KindThermostat = "Thermostat"
	KindSecurity   = "Security panel"
	KindGarage     = "Garage door"
	KindSprinkler  = "Sprinkler controller"
	KindEV         = "EV charger"
	KindAppliance  = "Appliance"
	KindSmartHome  = "Smart home device"
	KindDevice     = "Device" // nothing to go on
)

// explorerCategory: the category File Explorer › Network groups a kind under
// (pnpx:X_deviceCategory). Explorer only knows these exact names, checked on Windows
// 10 22H2: Computers, Input, Printers, Scanners, FAX, MFP, Cameras, Storage,
// NetworkInfrastructure, Displays, MediaDevices, Gaming, Phones, HomeAutomation,
// HomeSecurity, Other. It shows them as "Home Automation", "Network Infrastructure"
// and so on; no other group can be made. One name only: a list is not split.
func explorerCategory(kind string) string {
	switch kind {
	case KindComputer:
		return "Computers"
	case KindPhone:
		return "Phones"
	case KindNAS:
		return "Storage"
	case KindPrinter, Kind3DPrinter:
		return "Printers"
	case KindRouter:
		return "NetworkInfrastructure"
	case KindTV, KindSpeaker, KindAV:
		return "MediaDevices"
	case KindConsole:
		return "Gaming"
	case KindCamera:
		return "Cameras"
	case KindSecurity:
		return "HomeSecurity"
	case KindPlug, KindDimmer, KindSwitch, KindFan, KindLights, KindHub, KindThermostat,
		KindGarage, KindSprinkler, KindEV, KindAppliance, KindSmartHome:
		return "HomeAutomation"
	}
	return "Other"
}

// kindCategory: the same in Microsoft's dotted device category list (Device Foundation,
// df:X_deviceCategory), which Devices and Printers reads. Explorer › Network does not.
func kindCategory(kind string) string {
	switch kind {
	case KindComputer:
		return "Computer"
	case KindPhone:
		return "Communication.Phone.Cell"
	case KindNAS:
		return "Storage.Network"
	case KindPrinter:
		return "PrintFax.Printer"
	case Kind3DPrinter:
		return "PrintFax.Printer.3D"
	case KindRouter:
		return "Network.Router.Wireless"
	case KindTV:
		return "Display.TV Multimedia.DMR"
	case KindSpeaker:
		return "Audio.Speakers.Wireless"
	case KindAV:
		return "Multimedia"
	case KindConsole:
		return "Multimedia.GameConsole"
	case KindCamera:
		return "Imaging.Camera"
	case KindPlug, KindDimmer, KindSwitch, KindFan, KindLights, KindHub, KindThermostat, KindSecurity,
		KindGarage, KindSprinkler, KindEV, KindAppliance, KindSmartHome:
		return "Network.HomeAutomation"
	}
	return "Other"
}

type kindRule struct {
	re   *regexp.Regexp
	kind string
}

func kr(re, kind string) kindRule { return kindRule{regexp.MustCompile(`(?i)` + re), kind} }

// nameKinds: the device's own name says what it is. Checked in order; the first
// match wins, so the narrow words (fan, dimmer, doorbell) come before the wide ones.
var nameKinds = []kindRule{
	kr(`plug|outlet|socket|kasa|wemo|power.?strip|\bhs1\d\d|\bkp\d{3}`, KindPlug),
	kr(`octoprint|ender ?\d|prusa|bambu|creality|voron|klipper|3d.?print`, Kind3DPrinter),
	kr(`printer|laserjet|officejet|deskjet|smart.?tank|epson|brother|canon|^hp[a-f0-9]{6}|^npi[a-f0-9]{6}`, KindPrinter),
	kr(`fan.?spd|fan.?speed|ceiling.?fan|\bfan\b`, KindFan),
	kr(`dimmer|^levd\d|^ddl\d`, KindDimmer),
	kr(`doorbell|camera|\bcam\b|cam\d|webcam|nvr|dvr|arlo|wyze|reolink|eufy|blink|swann|hikvision|amcrest|ring-?(doorbell|cam)`, KindCamera),
	kr(`xbox|playstation|\bps[345]\b|nintendo|steam.?deck`, KindConsole),
	kr(`light.?switch|\bswitch\b.*(light|lamp)|(light|lamp).*switch|lutron|caseta|decora`, KindSwitch),
	kr(`\bleds?\b|_leds?|leds?_|-leds?|wled|govee|nanoleaf|lifx|\bhue\b|bulb|lamp|strip.?light|light.?strip|lights?\b`, KindLights),
	kr(`tesla.?wall|wall.?connector|wallbox|chargepoint|juicebox|ev.?charg|emporia.?ev|grizzl`, KindEV),
	kr(`rachio|sprinkler|irrigation|rain.?bird|b-?hyve|orbit`, KindSprinkler),
	kr(`myq|garage|chamberlain|liftmaster|tailwind|meross.?garage`, KindGarage),
	kr(`vivint|simplisafe|alarm|\badt\b|qolsys|2gig|ring.?(alarm|base)|security.?panel`, KindSecurity),
	kr(`thermostat|ecobee|honeywell|\bnest\b$|^nest-?(thermostat|learning|[0-9a-f]{4}$)|\bsensi\b|mysa|^09a[a-z]\d\d[a-z]{2}`, KindThermostat),
	kr(`google.?home|home.?mini|nest.?(mini|audio|hub)|\becho\b|echo.?dot|alexa|sonos|homepod|speaker|soundbar|bose|\bjbl\b`, KindSpeaker),
	kr(`receiver|denon|marantz|yamaha.?rx|onkyo|\bavr\b|heos`, KindAV),
	kr(`\btv\b|_tv|tv_|-tv|tv-|roku|chromecast|fire.?tv|firestick|shield|apple.?tv|bravia|vizio|hisense|webos|tizen|\blgtv`, KindTV),
	kr(`bridge|\bhub\b|-hub|hub-|smartthings|hubitat|homey|home.?assistant|\bhass\b|homebridge|nest.?connect|nest.?wifi|zigbee|z-?wave|\bthread\b`, KindHub),
	kr(`ice.?maker|fridge|refrigerator|freezer|washer|dryer|dishwasher|oven|\brange\b|microwave|whirlpool|ge_|roomba|vacuum|roborock|ecovacs|dreame|miele|purifier|humidifier|kettle|coffee|water.?heater`, KindAppliance),
	kr(`diskstation|\bds\d{3,4}|\brs\d{3,4}|synology|qnap|truenas|unraid|\bnas\b|-nas\b|nas-|\bnas\d`, KindNAS),
	kr(`router|\brt-|\bgt-|\btuf-|\bzen.?wifi|\bax\d{3,5}|netgear|orbi|eero|\bdeco\b|unifi|ubnt|\buap\b|access.?point|mesh|archer|linksys|velop|openwrt|pfsense|opnsense|modem|gateway|extender|repeater`, KindRouter),
	kr(`iphone|ipad|\bwatch\b|galaxy|pixel|oneplus|android|phone|tablet|\bs\d\d(-|\b|$)|-s\d\d|fold\d|flip\d|z-?fold|z-?flip|\bmoto|redmi|xiaomi-?\d`, KindPhone),
	kr(`^dhcpcd-.*\barm`, KindSmartHome), // a gadget that sends no name, only its DHCP client's
	kr(`\bpc\b|-pc\b|pc\d*$|desktop|laptop|notebook|server|workstation|imac|macbook|mac-?mini|mac-?pro|raspberry|rpi|-pi\b|\bpi\d?\b|thinkpad|surface|\bnuc\b|\brog\b|gaming|ubuntu|debian|linux|win-|windows`, KindComputer),
	kr(`^esp[_-]|esp32|esp8266|tasmota|shelly|sonoff|tuya|smartlife|broadlink|meross|\bwiz\b|sengled|tplink|tp-link|govee|switchbot|aqara`, KindSmartHome),
}

// vendorKinds: the maker says what it is, when the name did not. Matched against the
// start of the lower-case maker name.
var vendorKinds = []struct{ prefix, kind string }{
	{"leviton", KindDimmer}, {"lutron", KindSwitch}, {"signify", KindLights}, {"philips lighting", KindLights},
	{"lifx", KindLights}, {"nanoleaf", KindLights}, {"govee", KindLights}, {"sengled", KindLights}, {"wiz connected", KindLights},
	{"belkin", KindPlug}, {"allterco", KindPlug}, {"shelly", KindPlug}, {"meross", KindPlug}, {"itead", KindPlug},
	{"tuya", KindSmartHome}, {"espressif", KindSmartHome}, {"broadlink", KindSmartHome}, {"hangzhou broadlink", KindSmartHome},
	{"google", KindSmartHome}, {"nest labs", KindSmartHome}, // Pixel phones use random MACs
	{"switchbot", KindSmartHome}, {"lumi united", KindSmartHome}, {"universal electronics", KindSmartHome},
	{"ecobee", KindThermostat}, {"resideo", KindThermostat}, {"ademco", KindThermostat}, {"mysa", KindThermostat},
	{"vivint", KindSecurity}, {"alarm.com", KindSecurity}, {"2gig", KindSecurity}, {"adt", KindSecurity}, {"simplisafe", KindSecurity}, {"qolsys", KindSecurity},
	{"swann", KindCamera}, {"arlo", KindCamera}, {"wyze", KindCamera}, {"reolink", KindCamera}, {"amcrest", KindCamera},
	{"hikvision", KindCamera}, {"hangzhou hikvision", KindCamera}, {"dahua", KindCamera}, {"zhejiang dahua", KindCamera},
	{"hangzhou ezviz", KindCamera}, {"blink by amazon", KindCamera}, {"ring", KindCamera}, {"axis communications", KindCamera},
	{"rachio", KindSprinkler}, {"rain bird", KindSprinkler}, {"orbit irrigation", KindSprinkler},
	{"chamberlain", KindGarage}, {"tesla", KindEV}, {"wallbox", KindEV}, {"chargepoint", KindEV}, {"enel x", KindEV},
	{"sonos", KindSpeaker}, {"bose", KindSpeaker}, {"d&m holdings", KindAV}, {"sound united", KindAV}, {"onkyo", KindAV},
	{"roku", KindTV}, {"vizio", KindTV}, {"hisense", KindTV}, {"tcl", KindTV},
	{"sony interactive", KindConsole}, {"nintendo", KindConsole},
	{"irobot", KindAppliance}, {"ge appliances", KindAppliance}, {"whirlpool", KindAppliance}, {"haier", KindAppliance},
	{"ecovacs", KindAppliance}, {"roborock", KindAppliance}, {"dreame", KindAppliance}, {"miele", KindAppliance},
	{"synology", KindNAS}, {"qnap", KindNAS}, {"western digital", KindNAS},
	{"seiko epson", KindPrinter}, {"brother industries", KindPrinter}, {"canon", KindPrinter}, {"xerox", KindPrinter},
	{"ubiquiti", KindRouter}, {"netgear", KindRouter}, {"eero", KindRouter}, {"arris", KindRouter}, {"sagemcom", KindRouter},
	{"technicolor", KindRouter}, {"linksys", KindRouter}, {"mikrotik", KindRouter}, {"routerboard", KindRouter},
	{"raspberry pi", KindComputer}, {"micro-star", KindComputer}, {"asrock", KindComputer}, {"giga-byte", KindComputer},
	{"gigabyte", KindComputer}, {"supermicro", KindComputer}, {"intel corporate", KindComputer}, {"dell", KindComputer},
	{"lenovo", KindComputer}, {"vmware", KindComputer}, {"virtualbox", KindComputer}, {"hyper-v", KindComputer},
	{"oneplus", KindPhone}, {"motorola mobility", KindPhone}, {"beijing xiaomi mobile", KindPhone}, {"htc", KindPhone},
}

// devKindOf: devKind by name and maker, then, when that says little, by the model the
// device named.
func devKindOf(name, mac string, info devInfo, computer bool) string {
	vendor := devVendor(mac)
	if vendor == "" || isChipMaker(vendor) && info.Maker != "" {
		vendor = info.Maker
	}
	k := devKind(name, vendor, computer)
	if (k == KindDevice || k == KindSmartHome) && info.Model != "" {
		if m := devKind(info.Model, "", computer); m != KindDevice {
			return m
		}
	}
	return k
}

// devKind: the best guess at what a device is. name is the name found (router
// nickname, DHCP, mDNS, NetBIOS, DNS), vendor the maker, computer whether it answers
// NetBIOS (Windows file sharing, Samba).
func devKind(name, vendor string, computer bool) string {
	n := strings.TrimSpace(name)
	// host.domain (SiX-MegaPC.six-router): the domain says nothing about the device
	if h, _, ok := strings.Cut(n, "."); ok && h != "" && !strings.ContainsAny(n, " ()") && (h[0] < '0' || h[0] > '9') {
		n = h
	}
	if n != "" && !uuidRE.MatchString(n) {
		for _, r := range nameKinds {
			if r.re.MatchString(n) {
				// a NetBIOS answer means a computer, unless the name says it is a
				// printer or a NAS (both answer NetBIOS too)
				if computer && r.kind != KindPrinter && r.kind != KindNAS && r.kind != KindComputer && r.kind != Kind3DPrinter {
					return KindComputer
				}
				return r.kind
			}
		}
	}
	if computer {
		return KindComputer
	}
	v := strings.ToLower(strings.TrimSpace(vendor))
	for _, k := range vendorKinds {
		if strings.HasPrefix(v, k.prefix) {
			return k.kind
		}
	}
	return KindDevice
}
