package main

import (
	"strings"
	"testing"
)

func TestNetsShareSubnet(t *testing.T) {
	home := []ifInfo{{IP: "192.168.1.50", Mask: 24}}
	sameHome := []ifInfo{{IP: "192.168.1.20", Mask: 24}}
	elsewhere := []ifInfo{{IP: "10.0.0.5", Mask: 24}}
	if !netsShareSubnet(home, sameHome) {
		t.Error("192.168.1.0/24 pair should share a subnet")
	}
	if netsShareSubnet(home, elsewhere) {
		t.Error("192.168.1.0/24 and 10.0.0.0/24 should not share a subnet")
	}
}

func adviceJoin(a []string) string { return strings.Join(a, "\n") }

// The headline case: the only device that can see the target is on the target's own LAN
// (e.g. the relay holder). The check must NOT claim success; it must ask for an outside test.
func TestSiteAdvice_OnlyLanVantage(t *testing.T) {
	vs := []vantageResult{
		{Node: "self", Self: true, SameLAN: true},
		{Node: "holder", SameLAN: true, Probes: []diagProbe{{Kind: "lan", OK: true, Result: "answers"}}},
	}
	adv := adviceJoin(siteDiagAdvice("Office PC", vs, siteDiagFacts{outside: 47110, pub: "203.0.113.9", ddns: "office.duckdns.org", mode: "direct"}))
	if !strings.Contains(adv, "same home network") || !strings.Contains(adv, "mobile data") {
		t.Fatalf("expected an outside-test prompt, got:\n%s", adv)
	}
	if strings.Contains(adv, "answers as it should") {
		t.Fatalf("must not report all-good when only a LAN vantage saw it:\n%s", adv)
	}
}

// An off-network device fails on the public path while LAN works: pinpoint the broken forward.
func TestSiteAdvice_InboundBroken(t *testing.T) {
	vs := []vantageResult{
		{Node: "self", Self: true, SameLAN: true},
		{Node: "holder", SameLAN: true, Probes: []diagProbe{{Kind: "lan", OK: true}}},
		{Node: "phone", SameLAN: false, Probes: []diagProbe{{Kind: "public", OK: false, Result: "no answer"}, {Kind: "ddns", OK: false, Result: "no answer"}}},
	}
	adv := adviceJoin(siteDiagAdvice("Office PC", vs, siteDiagFacts{outside: 47110, pub: "203.0.113.9", ddns: "office.duckdns.org", mode: "direct"}))
	if !strings.Contains(adv, "not forwarding") || !strings.Contains(adv, "47110") {
		t.Fatalf("expected a port-forward diagnosis, got:\n%s", adv)
	}
}

// An off-network device reaches the public path: confirmed good.
func TestSiteAdvice_OutsideOK(t *testing.T) {
	vs := []vantageResult{
		{Node: "self", Self: true, SameLAN: true},
		{Node: "phone", SameLAN: false, Probes: []diagProbe{{Kind: "public", OK: true, Result: "answers"}}},
	}
	adv := adviceJoin(siteDiagAdvice("Office PC", vs, siteDiagFacts{outside: 47110, pub: "203.0.113.9", mode: "direct"}))
	if !strings.Contains(adv, "reachable from the internet") {
		t.Fatalf("expected a success verdict, got:\n%s", adv)
	}
}

func TestSiteAdvice_DDNSStale(t *testing.T) {
	vs := []vantageResult{
		{Node: "phone", SameLAN: false, Probes: []diagProbe{{Kind: "public", OK: true}}},
	}
	adv := adviceJoin(siteDiagAdvice("Office PC", vs, siteDiagFacts{outside: 47110, pub: "203.0.113.9",
		ddns: "office.duckdns.org", ddnsResolved: "198.51.100.7", ddnsStale: true, mode: "direct"}))
	if !strings.Contains(adv, "stale") || !strings.Contains(adv, "198.51.100.7") {
		t.Fatalf("expected a stale-DDNS note, got:\n%s", adv)
	}
}

func TestSiteAdvice_LanOnlyMode(t *testing.T) {
	vs := []vantageResult{{Node: "phone", SameLAN: false, Probes: []diagProbe{{Kind: "lan", OK: true}}}}
	adv := adviceJoin(siteDiagAdvice("NAS", vs, siteDiagFacts{mode: "lan"}))
	if !strings.Contains(adv, "Home network only") {
		t.Fatalf("expected the lan-only explanation, got:\n%s", adv)
	}
}
