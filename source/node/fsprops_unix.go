//go:build !windows && !linux

package main

import (
	"os"
	"strings"
)

func clusterSize(string) int64 { return 0 }

func fileMeta(_ string, fi os.FileInfo, _ int64) itemMeta {
	return itemMeta{onDisk: fi.Size(), readOnly: fi.Mode().Perm()&0222 == 0, hidden: strings.HasPrefix(fi.Name(), ".")}
}
