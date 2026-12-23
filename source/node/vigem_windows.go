//go:build windows

package main

import "golang.org/x/sys/windows/registry"

// vbCableInstalled: the VB-CABLE driver's service is registered.
func vbCableInstalled() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\VBAudioVACMME`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// vigemInstalled: the ViGEmBus driver's service is registered.
func vigemInstalled() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\ViGEmBus`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}
