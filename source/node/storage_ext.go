package main

// ---------- remote storage (0.6.9) ----------
//
// Certificates: FTPS and WebDAV over HTTPS can accept a self-signed certificate, an
// expired one, or both, each chosen on its own. Folders: after the first connection the
// person picks which of the server's folders the site may use; only those are listed
// and reachable. Cloud: rclone runs on the relay holder only; every other device reaches
// cloud storage through it.

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"strings"
	"time"
)

// storageTLS: the certificate check chosen for this storage connection.
func storageTLS(r *StorageRec, host string) *tls.Config {
	o := r.Opts
	if o["insecure"] == "1" && o["selfsigned"] == "" && o["expired"] == "" { // before 0.6.9: accept any
		return &tls.Config{ServerName: host, InsecureSkipVerify: true}
	}
	self, exp := o["selfsigned"] == "1" || o["insecure"] == "1", o["expired"] == "1"
	if !self && !exp {
		return &tls.Config{ServerName: host}
	}
	return &tls.Config{ServerName: host, InsecureSkipVerify: true, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		return checkCert(raw, host, self, exp)
	}}
}

// checkCert verifies the server's chain, forgiving only what was allowed.
func checkCert(raw [][]byte, host string, selfOK, expOK bool) error {
	if len(raw) == 0 {
		return errors.New("the server sent no certificate")
	}
	certs := []*x509.Certificate{}
	for _, b := range raw {
		c, err := x509.ParseCertificate(b)
		if err != nil {
			return err
		}
		certs = append(certs, c)
	}
	leaf := certs[0]
	now := time.Now()
	expired := now.After(leaf.NotAfter) || now.Before(leaf.NotBefore)
	if expired && !expOK {
		return errors.New("the server's certificate has expired (or is not valid yet); allow expired certificates for this storage to connect anyway")
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	opts := x509.VerifyOptions{DNSName: host, Intermediates: inter}
	if expired {
		opts.CurrentTime = leaf.NotBefore.Add(time.Minute)
	}
	_, err := leaf.Verify(opts)
	if err == nil {
		return nil
	}
	var ua x509.UnknownAuthorityError
	var hn x509.HostnameError
	if errors.As(err, &ua) || errors.As(err, &hn) || leaf.Issuer.String() == leaf.Subject.String() {
		if selfOK {
			return nil // self-signed (or issued by a private authority): allowed for this storage
		}
		return errors.New("the server's certificate is self-signed or issued by an unknown authority; allow self-signed certificates for this storage to connect anyway")
	}
	return err
}

// storageFolders: the folders the site may use ("" = all), from opts["folders"].
func storageFolders(r *StorageRec) []string {
	out := []string{}
	for _, f := range strings.Split(r.Opts["folders"], "\n") {
		if f = strings.Trim(strings.TrimSpace(f), "/"); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// folderStore shows only the chosen folders of a storage connection.
type folderStore struct {
	Store
	allow map[string]bool
}

func limitFolders(st Store, r *StorageRec) Store {
	l := storageFolders(r)
	if len(l) == 0 {
		return st
	}
	m := map[string]bool{}
	for _, f := range l {
		m[f] = true
	}
	return &folderStore{Store: st, allow: m}
}

func (s *folderStore) ok(p string) error {
	p = strings.Trim(cleanRel(p), "/")
	if p == "" {
		return nil
	}
	top, _, _ := strings.Cut(p, "/")
	if s.allow[top] {
		return nil
	}
	// a chosen folder deeper down ("media/films"): allow it and what is inside it
	for f := range s.allow {
		if p == f || strings.HasPrefix(p, f+"/") || strings.HasPrefix(f, p+"/") {
			return nil
		}
	}
	return errors.New("that folder is not made available on this cluster (Remote Storage › the connection › Folders)")
}

func (s *folderStore) List(p string) ([]Entry, error) {
	if err := s.ok(p); err != nil {
		return nil, err
	}
	l, err := s.Store.List(p)
	if err != nil {
		return l, err
	}
	pp := strings.Trim(cleanRel(p), "/")
	out := []Entry{}
	for _, e := range l {
		full := e.Name
		if pp != "" {
			full = pp + "/" + e.Name
		}
		if s.ok(full) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *folderStore) Stat(p string) (Entry, error) {
	if err := s.ok(p); err != nil {
		return Entry{}, err
	}
	return s.Store.Stat(p)
}
func (s *folderStore) Open(p string, off int64) (io.ReadCloser, error) {
	if err := s.ok(p); err != nil || strings.Trim(cleanRel(p), "/") == "" {
		if err == nil {
			err = errors.New("not a file")
		}
		return nil, err
	}
	return s.Store.Open(p, off)
}
func (s *folderStore) Create(p string, off int64) (io.WriteCloser, error) {
	if err := s.writeOK(p); err != nil {
		return nil, err
	}
	return s.Store.Create(p, off)
}
func (s *folderStore) Mkdir(p string) error {
	if err := s.writeOK(p); err != nil {
		return err
	}
	return s.Store.Mkdir(p)
}
func (s *folderStore) Remove(p string) error {
	if err := s.writeOK(p); err != nil {
		return err
	}
	return s.Store.Remove(p)
}
func (s *folderStore) Rename(from, to string) error {
	if err := s.writeOK(from); err != nil {
		return err
	}
	if err := s.writeOK(to); err != nil {
		return err
	}
	return s.Store.Rename(from, to)
}

// writeOK: changes only inside a chosen folder, never the chosen folders themselves
func (s *folderStore) writeOK(p string) error {
	p = strings.Trim(cleanRel(p), "/")
	for f := range s.allow {
		if strings.HasPrefix(p, f+"/") {
			return nil
		}
	}
	return errors.New("only the inside of the folders made available on this cluster can be changed")
}

// storageVia: the device that reaches a storage connection. Chosen by hand, or, for cloud
// storage, the relay holder: rclone is needed there only (0.6.9).
func (a *App) storageViaLocked(r *StorageRec) string {
	if r.Via != "" {
		return r.Via
	}
	if r.Type == "cloud" {
		return a.roleHolder("storage")
	}
	return ""
}
