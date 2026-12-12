//go:build !linux && !windows

package main

import "io/fs"

func statExtra(fi fs.FileInfo) (disk int64, id fileID, multi bool) { return fi.Size(), id, false }

func runLowPriority(fn func()) { fn() }

// no change notices here: the folders are read again when the processor is quiet
func startTreeWatch(t *liveTree) treeWatcher { return nil }

func devOf(fi fs.FileInfo) uint64 { return 0 }
