package main

import "sync"

// dropBgWG tracks File Drop's background work (alerts, index refreshes), so
// tests can wait for it before their temp folders are removed.
var dropBgWG sync.WaitGroup

func dropBg(f func()) {
	dropBgWG.Add(1)
	go func() {
		defer dropBgWG.Done()
		f()
	}()
}

func dropBgWait() { dropBgWG.Wait() }
