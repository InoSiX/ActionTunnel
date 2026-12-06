package main

import "golang.org/x/sys/windows/registry"

// detectPortable reads the SMBIOS table Windows keeps in the registry (the same data as
// Win32_SystemEnclosure.ChassisTypes).
func detectPortable() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\mssmbios\Data`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue("SMBiosData")
	if err != nil || len(b) < 8 {
		return false
	}
	return portableChassis(smbiosChassis(b[8:])) // after the 8-byte RawSMBIOSData header
}
