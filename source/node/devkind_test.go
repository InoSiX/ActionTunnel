package main

import (
	"strings"
	"testing"
)

func TestDevKindNames(t *testing.T) {
	cases := []struct {
		name, vendor string
		nb           bool
		want         string
	}{
		{"LEVD3-Dimmer-2A10", "", false, KindDimmer},
		{"LEVDS-FanSpd-A597", "", false, KindFan},
		{"LEVDS-Bridge-E31A", "", false, KindHub},
		{"Stairs_Light_Plug", "", false, KindPlug},
		{"Ender3Pro-Plug", "", false, KindPlug},
		{"Banson_Desk_LEDs", "", false, KindLights},
		{"Game_Room_TV_LEDs", "", false, KindLights},
		{"Samsung-TV", "", false, KindTV},
		{"Anthony-s-S25", "", false, KindPhone},
		{"Bansari-s-Z-Fold8-Ultra", "", false, KindPhone},
		{"Chamberlain-MyQ", "", false, KindGarage},
		{"TeslaWallConnector_36EC1F", "", false, KindEV},
		{"Rachio", "", false, KindSprinkler},
		{"VivintPanel", "", false, KindSecurity},
		{"Nest-Doorbell-Wired", "", false, KindCamera},
		{"Nest-Connect-0621", "", false, KindHub},
		{"Google-Home-Mini", "", false, KindSpeaker},
		{"GamingDenonReceiver", "", false, KindAV},
		{"GE_OPAL_ICE_MAKER", "", false, KindAppliance},
		{"ESP_6647B0", "", false, KindSmartHome},
		{"Tuya Smart Inc", "", false, KindSmartHome},
		{"GT-AX6000", "", false, KindRouter},
		{"RT-AC66U", "", false, KindRouter},
		{"SiX-NAS (DS1019+)", "", false, KindNAS},
		{"SiX-Printer (HP Smart Tank 7300 series)", "", false, KindPrinter},
		{"OctoPrint instance on octoprint-ffcp", "", false, Kind3DPrinter},
		{"Ender3Pro-RPi.six-router", "", false, Kind3DPrinter},
		{"SiX-MegaPC.six-router", "", false, KindComputer},
		{"SiX-Pi", "", false, KindComputer},
		{"09AB01AC331704NM", "", false, KindThermostat},
		{"SIX-PC", "", true, KindComputer},
		{"SIX-NAS", "", true, KindNAS},
		{"SIX-ENT", "", true, KindComputer},
		{"Swann communications Pty Ltd", "", false, KindCamera},
		{"BHiB4jfe4eodDgp", "Espressif", false, KindSmartHome},
		{"Watch", "", false, KindPhone},
		{"Google", "Google", false, KindSmartHome},
		{"dhcpcd-6 8 2 Linux-3 8 13  armv", "Google", false, KindSmartHome},
		{"wlan0", "", false, KindDevice},
		{"Family Room", "Sonos", false, KindSpeaker},
	}
	for _, c := range cases {
		if got := devKind(c.name, c.vendor, c.nb); got != c.want {
			t.Errorf("devKind(%q, %q, %v) = %q, want %q", c.name, c.vendor, c.nb, got, c.want)
		}
	}
}

func TestOUIVendor(t *testing.T) {
	if v := ouiVendor("00:11:32:aa:bb:cc"); v != "Synology" {
		t.Errorf("Synology OUI: %q", v)
	}
	if v := ouiVendor("d8:3a:dd:00:00:01"); v == "" {
		t.Errorf("Raspberry Pi OUI missing")
	}
	if v := ouiVendor("02:11:32:aa:bb:cc"); v != "" {
		t.Errorf("locally administered MAC got a maker: %q", v)
	}
	if kindCategory(KindPlug) != "Network.HomeAutomation" || kindCategory(KindDevice) != "Other" {
		t.Error("categories")
	}
}

// Every kind must map to a category File Explorer knows; anything else shows under
// "Other Devices" there.
func TestExplorerCategory(t *testing.T) {
	want := map[string]string{
		KindComputer: "Computers", KindPhone: "Phones", KindNAS: "Storage", KindPrinter: "Printers", Kind3DPrinter: "Printers",
		KindRouter: "NetworkInfrastructure", KindTV: "MediaDevices", KindSpeaker: "MediaDevices", KindAV: "MediaDevices",
		KindConsole: "Gaming", KindCamera: "Cameras", KindSecurity: "HomeSecurity",
		KindPlug: "HomeAutomation", KindDimmer: "HomeAutomation", KindSwitch: "HomeAutomation", KindFan: "HomeAutomation",
		KindLights: "HomeAutomation", KindHub: "HomeAutomation", KindThermostat: "HomeAutomation", KindGarage: "HomeAutomation",
		KindSprinkler: "HomeAutomation", KindEV: "HomeAutomation", KindAppliance: "HomeAutomation", KindSmartHome: "HomeAutomation",
		KindDevice: "Other",
	}
	for k, w := range want {
		if got := explorerCategory(k); got != w {
			t.Errorf("explorerCategory(%q) = %q, want %q", k, got, w)
		}
	}
	x := ssdpDescription(&annDev{UUID: "u", Name: "Plug", Kind: KindPlug, Category: explorerCategory(KindPlug)})
	for _, w := range []string{
		`pnpx/2005/11">HomeAutomation</pnpx:X_deviceCategory>`,
		`devicefoundation">Network.HomeAutomation</df:X_deviceCategory>`,
	} {
		if !strings.Contains(x, w) {
			t.Errorf("description lacks %s:\n%s", w, x)
		}
	}
}
