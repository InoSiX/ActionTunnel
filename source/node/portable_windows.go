package main

import (
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

// detectPortable reads the SMBIOS table Windows keeps in the registry (the same data as
// Win32_SystemEnclosure.ChassisTypes). 0.8.7: a portable chassis type counts only with a
// battery, because some mini PCs are built on notebook boards.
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
	return portableChassis(smbiosChassis(b[8:])) && hasSystemBattery("") // after the 8-byte RawSMBIOSData header
}

// hasSystemBattery: GetSystemPowerStatus reports a battery (flag 128: no system battery,
// 255: unknown).
func hasSystemBattery(string) bool {
	var st struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	if r, _, _ := kernel32.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&st))); r == 0 {
		return false
	}
	return st.BatteryFlag != 128 && st.BatteryFlag != 255
}
