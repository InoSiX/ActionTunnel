//go:build linux

package main

import "syscall"

// hideFile (0.8.2): the leading dot hides a video's bookmarks on Linux, but a Windows PC that opens
// the folder over SMB (a Synology share) shows dot files unless the share hides them. Samba keeps a
// file's DOS attributes in the "user.DOSATTRIB" extended attribute and reads the plain "0x.." form
// too, so the file is marked hidden (0x2) and archive (0x20) there as well. Where the file system has
// no extended attributes this does nothing, and the dot still hides it from Linux and macOS.
func hideFile(p string) { syscall.Setxattr(p, "user.DOSATTRIB", []byte("0x22\x00"), 0) }

// showFile: nothing to undo before rewriting; the attribute stays with the file.
func showFile(string) {}
