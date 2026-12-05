//go:build !windows && !linux

package main

// the leading dot hides the file (0.8.0)
func hideFile(string) {}
func showFile(string) {}
