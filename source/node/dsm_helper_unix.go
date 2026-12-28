//go:build unix

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	dsmSynoACLTool = "/usr/syno/bin/synoacltool"
	dsmSynoShare   = "/usr/syno/sbin/synoshare"
)

// dsmHelperReachable checks whether the local root helper is listening on its Unix socket.
func dsmHelperReachable(dataDir string) bool {
	resp, err := dsmHelperCall(dataDir, dsmHelperReq{Op: "ping"})
	return err == nil && resp.OK
}

// dsmHelperCall sends one JSON request to the root helper over the Unix socket.
func dsmHelperCall(dataDir string, req dsmHelperReq) (dsmHelperResp, error) {
	return dsmHelperCallFor(dataDir, req, 30*time.Second)
}

// dsmHelperCallFor waits up to wait for the answer (installing Pi-hole takes minutes).
func dsmHelperCallFor(dataDir string, req dsmHelperReq, wait time.Duration) (dsmHelperResp, error) {
	var resp dsmHelperResp
	sock := dsmHelperSocketPath(dataDir)
	conn, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return resp, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(wait))
	b, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return resp, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return resp, err
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return resp, err
	}
	return resp, nil
}

// runDSMHelper runs the privileged Synology DSM helper loop (started as root
// via DSM Task Scheduler). It listens on <dataDir>/dsm-helper.sock with
// permissions restricted to the ActionTunnel package user.
func runDSMHelper(dataDir string) error {
	if os.Geteuid() != 0 {
		return errors.New("actiontunnel -dsm-helper must be run as root (for example via DSM Task Scheduler)")
	}
	if dataDir == "" {
		dataDir = dsmDefaultVar
	}
	sock := dsmHelperSocketPath(dataDir)
	// If a healthy helper is already running on this socket, exit cleanly (idempotent for Task Scheduler re-runs).
	if dsmHelperReachable(dataDir) {
		fmt.Println("Action Tunnel DSM helper is already running on", sock)
		return nil
	}
	os.Remove(sock)
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		return err
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	defer func() {
		ln.Close()
		os.Remove(sock)
	}()
	// Restrict socket access strictly to ActionTunnel (and root).
	if u, err := user.Lookup("ActionTunnel"); err == nil {
		uid, _ := strconv.Atoi(u.Uid)
		gid, _ := strconv.Atoi(u.Gid)
		os.Chown(sock, uid, gid)
		os.Chmod(sock, 0o600)
	} else {
		os.Chmod(sock, 0o600)
	}
	// the VPN needs larger UDP buffers than DSM allows an unprivileged package (vpn_udpbuf.go)
	if err := raiseUDPBufLimits(); err != nil {
		fmt.Println("Action Tunnel DSM helper: cannot raise UDP buffer limits:", err)
	}
	// large drives have more folders than DSM lets one program watch (inotify_limit.go)
	if err := raiseInotifyWatchLimit(); err != nil {
		fmt.Println("Action Tunnel DSM helper: cannot raise the watched folder limit:", err)
	}
	fmt.Println("Action Tunnel DSM helper listening on", sock)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			continue
		}
		go handleDSMHelperConn(conn)
	}
}

func handleDSMHelperConn(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var req dsmHelperReq
	if err := json.Unmarshal(line, &req); err != nil {
		writeDSMHelperResp(conn, dsmHelperResp{OK: false, Error: "invalid request"})
		return
	}
	if req.Op == "pihole_up" {
		conn.SetDeadline(time.Now().Add(20 * time.Minute))
	}
	writeDSMHelperResp(conn, execDSMHelperReq(req))
}

func writeDSMHelperResp(conn net.Conn, resp dsmHelperResp) {
	b, _ := json.Marshal(resp)
	conn.Write(append(b, '\n'))
}

func execDSMHelperReq(req dsmHelperReq) dsmHelperResp {
	switch req.Op {
	case "ping":
		return dsmHelperResp{OK: true, Version: version}
	case "pihole_check", "pihole_up":
		return helperPihole(req)
	case "udp_buffers":
		// fixed values, no input: lift the kernel's UDP buffer limits for the VPN
		if err := raiseUDPBufLimits(); err != nil {
			return dsmHelperResp{OK: false, Error: err.Error()}
		}
		return dsmHelperResp{OK: true}
	case "inotify_watches":
		// a fixed value, no input
		if err := raiseInotifyWatchLimit(); err != nil {
			return dsmHelperResp{OK: false, Error: err.Error()}
		}
		return dsmHelperResp{OK: true}
	case "grant_perm":
		cleanPath, err := validateDSMVolumePath(req.Path)
		if err != nil {
			return dsmHelperResp{OK: false, Error: err.Error()}
		}
		fi, err := os.Stat(cleanPath)
		if err != nil || !fi.IsDir() {
			return dsmHelperResp{OK: false, Error: fmt.Sprintf("folder %q does not exist on this NAS", cleanPath)}
		}
		out, err := exec.Command(dsmSynoACLTool, "-add", cleanPath, dsmACLPerms).CombinedOutput()
		if err != nil {
			return dsmHelperResp{OK: false, Error: fmt.Sprintf("synoacltool failed: %s (%v)", strings.TrimSpace(string(out)), err)}
		}
		if req.Inherit {
			// Best-effort propagation to existing subfolders.
			exec.Command(dsmSynoACLTool, "-enforce-inherit", cleanPath).Run()
		}
		return dsmHelperResp{OK: true, Path: cleanPath}
	case "create_share":
		name, err := validateDSMShareName(req.Name)
		if err != nil {
			return dsmHelperResp{OK: false, Error: err.Error()}
		}
		volPath, err := validateDSMVolumeRoot(req.VolPath)
		if err != nil {
			return dsmHelperResp{OK: false, Error: err.Error()}
		}
		if fi, err := os.Stat(volPath); err != nil || !fi.IsDir() {
			return dsmHelperResp{OK: false, Error: fmt.Sprintf("volume %q does not exist on this NAS", volPath)}
		}
		fullPath := volPath + "/" + name
		rwUsers := strings.TrimSpace(req.RWUsers)
		if rwUsers == "" {
			rwUsers = "@administrators"
		}
		out, err := exec.Command(dsmSynoShare, "--add", name, req.Desc, fullPath, "", rwUsers, "", "1", "0").CombinedOutput()
		if err != nil {
			return dsmHelperResp{OK: false, Error: fmt.Sprintf("synoshare failed: %s (%v)", strings.TrimSpace(string(out)), err)}
		}
		out, err = exec.Command(dsmSynoACLTool, "-add", fullPath, dsmACLPerms).CombinedOutput()
		if err != nil {
			return dsmHelperResp{OK: false, Error: fmt.Sprintf("share created at %s, but granting ActionTunnel ACL failed: %s (%v)", fullPath, strings.TrimSpace(string(out)), err)}
		}
		return dsmHelperResp{OK: true, Path: fullPath}
	default:
		return dsmHelperResp{OK: false, Error: "unknown helper operation"}
	}
}
