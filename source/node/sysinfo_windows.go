package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

func regStr(k registry.Key, name string) string {
	if s, _, err := k.GetStringValue(name); err == nil {
		return s
	}
	if n, _, err := k.GetIntegerValue(name); err == nil {
		return strconv.FormatUint(n, 10)
	}
	return ""
}

func regOpen(path string) (registry.Key, bool) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	return k, err == nil
}

func osInfo() []infoSection {
	sys := infoSection{Title: "System"}
	hw := infoSection{Title: "Hardware"}
	fw := infoSection{Title: "Firmware"}
	cpu := infoSection{Title: "Processor"}
	gfx := infoSection{Title: "Graphics"}
	if k, ok := regOpen(`SOFTWARE\Microsoft\Windows NT\CurrentVersion`); ok {
		name := regStr(k, "ProductName")
		build, _ := strconv.Atoi(regStr(k, "CurrentBuild"))
		if build >= 22000 { // Windows 11 still reports "Windows 10" here
			name = strings.Replace(name, "Windows 10", "Windows 11", 1)
		}
		sys.add("Operating system", name)
		sys.add("Version", regStr(k, "DisplayVersion"))
		b := regStr(k, "CurrentBuild")
		if u := regStr(k, "UBR"); u != "" {
			b += "." + u
		}
		sys.add("Build", b)
		sys.add("Edition", regStr(k, "EditionID"))
		sys.add("Registered to", strings.TrimSpace(regStr(k, "RegisteredOwner")+" "+regStr(k, "RegisteredOrganization")))
		if t, _, err := k.GetIntegerValue("InstallDate"); err == nil && t > 0 {
			sys.add("Installed", time.Unix(int64(t), 0).Format("2006-01-02"))
		}
		k.Close()
	}
	if k, ok := regOpen(`SYSTEM\CurrentControlSet\Services\Tcpip\Parameters`); ok {
		sys.add("Domain", regStr(k, "Domain"))
		k.Close()
	}
	if k, ok := regOpen(`HARDWARE\DESCRIPTION\System\BIOS`); ok {
		hw.add("Maker", regStr(k, "SystemManufacturer"))
		hw.add("Model", regStr(k, "SystemProductName"))
		hw.add("Family", regStr(k, "SystemFamily"))
		hw.add("SKU", regStr(k, "SystemSKU"))
		hw.add("Board", strings.TrimSpace(regStr(k, "BaseBoardManufacturer")+" "+regStr(k, "BaseBoardProduct")))
		fw.add("Vendor", regStr(k, "BIOSVendor"))
		fw.add("Version", regStr(k, "BIOSVersion"))
		fw.add("Date", regStr(k, "BIOSReleaseDate"))
		k.Close()
	}
	if k, ok := regOpen(`SYSTEM\CurrentControlSet\Control`); ok {
		if strings.Contains(strings.ToLower(regStr(k, "PEFirmwareType")), "2") {
			fw.add("Mode", "UEFI")
		} else if v := regStr(k, "PEFirmwareType"); v == "1" {
			fw.add("Mode", "Legacy BIOS")
		}
		k.Close()
	}
	if k, ok := regOpen(`SYSTEM\CurrentControlSet\Control\SecureBoot\State`); ok {
		if regStr(k, "UEFISecureBootEnabled") == "1" {
			fw.add("Secure Boot", "On")
		} else {
			fw.add("Secure Boot", "Off")
		}
		k.Close()
	}
	if k, ok := regOpen(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`); ok {
		cpu.add("Name", strings.TrimSpace(regStr(k, "ProcessorNameString")))
		if mhz := regStr(k, "~MHz"); mhz != "" {
			cpu.add("Base speed", mhz+" MHz")
		}
		cpu.add("Identifier", regStr(k, "Identifier"))
		k.Close()
	}
	// graphics adapters: the display class in the registry
	const disp = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	if k, ok := regOpen(disp); ok {
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, s := range subs {
			if len(s) != 4 {
				continue
			}
			sk, ok := regOpen(disp + `\` + s)
			if !ok {
				continue
			}
			name := regStr(sk, "DriverDesc")
			if name != "" && !strings.Contains(name, "Basic Display") && !strings.Contains(name, "Remote Display") && !strings.Contains(name, "Virtual") {
				v := name
				if mem, _, err := sk.GetIntegerValue("HardwareInformation.qwMemorySize"); err == nil && mem > 0 {
					v += fmt.Sprintf(" · %s", humanBytes(int64(mem)))
				} else if b, _, err := sk.GetBinaryValue("HardwareInformation.MemorySize"); err == nil && len(b) >= 4 {
					m := uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24
					if m > 0 {
						v += fmt.Sprintf(" · %s", humanBytes(int64(m)))
					}
				}
				if dv := regStr(sk, "DriverVersion"); dv != "" {
					v += " · driver " + dv
				}
				gfx.add("Adapter "+s, v)
			}
			sk.Close()
		}
	}
	return []infoSection{sys, hw, fw, cpu, gfx}
}
