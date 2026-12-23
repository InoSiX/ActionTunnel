//go:build !unix

package main

import (
	"errors"
	"time"
)

func dsmHelperReachable(dataDir string) bool { return false }

func dsmHelperCall(dataDir string, req dsmHelperReq) (dsmHelperResp, error) {
	return dsmHelperResp{}, errors.New("DSM root helper is only supported on Synology DSM (Linux)")
}

func dsmHelperCallFor(dataDir string, req dsmHelperReq, _ time.Duration) (dsmHelperResp, error) {
	return dsmHelperCall(dataDir, req)
}

func runDSMHelper(dataDir string) error {
	return errors.New("actiontunnel -dsm-helper is only supported on Synology DSM (Linux)")
}
