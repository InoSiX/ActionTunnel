//go:build !linux

package main

func virtualFS(p string) bool { return false }
