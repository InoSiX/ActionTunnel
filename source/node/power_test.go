package main

import "testing"

func TestParseLastWake(t *testing.T) {
	adapters := []WolAdapter{{Name: "Ethernet", Wired: true}}

	t.Run("wake timer", func(t *testing.T) {
		out := `Wake History Count - 1
Wake History [0]
  Wake Source Count - 1
  Wake Source [0]
    Type: Wake Timer
    Owner: [SERVICE] \Device\HarddiskVolume4\Windows\System32\svchost.exe (SystemEventsBroker)
    Owner Supplied Reason: Windows will execute scheduled task.`
		got := parseLastWake(out, adapters)
		if got.Kind != "timer" || got.Source != "Wake timer" || got.Detail != "Windows will execute scheduled task." {
			t.Fatalf("unexpected timer parse: %+v", got)
		}
	})

	t.Run("wol adapter", func(t *testing.T) {
		out := `Wake History Count - 1
Wake History [0]
  Wake Source Count - 1
  Wake Source [0]
    Type: Device
    Instance Path: PCI\VEN_10EC&DEV_8125\1234
    Friendly Name: Realtek PCIe 2.5GbE Family Controller
    Description: Realtek PCIe 2.5GbE Family Controller`
		got := parseLastWake(out, adapters)
		if got.Kind != "wol" || got.Source != "Wake-on-LAN packet" || got.Detail != "Realtek PCIe 2.5GbE Family Controller" {
			t.Fatalf("unexpected wol parse: %+v", got)
		}
	})

	t.Run("power button", func(t *testing.T) {
		out := `Wake History Count - 1
Wake History [0]
  Wake Source Count - 1
  Wake Source [0]
    Type: Fixed Feature
    Power Button`
		got := parseLastWake(out, adapters)
		if got.Kind != "button" || got.Source != "Power button" {
			t.Fatalf("unexpected button parse: %+v", got)
		}
	})

	t.Run("unknown", func(t *testing.T) {
		got := parseLastWake("Wake History Count - 0\n", adapters)
		if got.Kind != "unknown" {
			t.Fatalf("unexpected unknown parse: %+v", got)
		}
	})
}

func TestParseWakeTimers(t *testing.T) {
	if got := parseWakeTimers("    Current AC Power Setting Index: 0x00000000\n"); got != "off" {
		t.Fatalf("expected off, got %q", got)
	}
	if got := parseWakeTimers("    Current AC Power Setting Index: 0x00000001\n"); got != "on" {
		t.Fatalf("expected on, got %q", got)
	}
	if got := parseWakeTimers("    Current AC Power Setting Index: 0x00000002\n"); got != "important" {
		t.Fatalf("expected important, got %q", got)
	}
}
