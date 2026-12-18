//go:build !unix

package main

import "errors"

func dsmHelperReachable(dataDir string) bool { return false }

func dsmHelperCall(dataDir string, req dsmHelperReq) (dsmHelperResp, error) {
	return dsmHelperResp{}, errors.New("DSM root helper is only supported on Synology DSM (Linux)")
}

func runDSMHelper(dataDir string) error {
	return errors.New("actiontunnel -dsm-helper is only supported on Synology DSM (Linux)")
}
