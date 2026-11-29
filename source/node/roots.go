package main

// Mozilla's root certificates (from the certifi bundle), used only when the device has none
// of its own: some NAS systems keep theirs where Go does not look, and then every https site
// fails, website backups included (0.7.1).

import (
	"crypto/x509"
	_ "embed"
)

//go:embed cacert.pem
var mozillaRoots []byte

func init() {
	p := x509.NewCertPool()
	if p.AppendCertsFromPEM(mozillaRoots) {
		x509.SetFallbackRoots(p)
	}
}
