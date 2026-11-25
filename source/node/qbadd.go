package main

// ---------- qBittorrent: the Add dialog (0.6.9) ----------
//
// .torrent files and magnet links in one request, with qBittorrent's own options (save
// path, category, tags, subfolder, add without starting, sequential, first and last
// pieces first, skip the hash check), and the files of each .torrent to leave out. Left-out
// files get priority 0 ("do not download") before the torrent starts: it is added
// stopped, its files are set, then it is started unless "add without starting" was chosen.

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// bencEnd returns the offset just past the bencoded value starting at i.
func bencEnd(b []byte, i int) (int, error) {
	if i >= len(b) {
		return 0, errors.New("short torrent")
	}
	switch c := b[i]; {
	case c == 'i':
		j := bytes.IndexByte(b[i:], 'e')
		if j < 0 {
			return 0, errors.New("bad integer")
		}
		return i + j + 1, nil
	case c == 'l' || c == 'd':
		i++
		for i < len(b) && b[i] != 'e' {
			var err error
			if i, err = bencEnd(b, i); err != nil {
				return 0, err
			}
		}
		if i >= len(b) {
			return 0, errors.New("unterminated list")
		}
		return i + 1, nil
	case c >= '0' && c <= '9':
		j := bytes.IndexByte(b[i:], ':')
		if j < 0 {
			return 0, errors.New("bad string")
		}
		n, err := strconv.Atoi(string(b[i : i+j]))
		if err != nil || n < 0 || i+j+1+n > len(b) {
			return 0, errors.New("bad string length")
		}
		return i + j + 1 + n, nil
	}
	return 0, fmt.Errorf("unexpected %q", b[i])
}

// torrentHash: the v1 info hash (SHA-1 of the bencoded "info" dictionary).
func torrentHash(b []byte) (string, error) {
	if len(b) == 0 || b[0] != 'd' {
		return "", errors.New("not a .torrent file")
	}
	i := 1
	for i < len(b) && b[i] != 'e' {
		ke, err := bencEnd(b, i)
		if err != nil {
			return "", err
		}
		key := b[i:ke]
		ve, err := bencEnd(b, ke)
		if err != nil {
			return "", err
		}
		if bytes.HasSuffix(key, []byte(":info")) && bytes.Equal(key, []byte("4:info")) {
			h := sha1.Sum(b[ke:ve])
			return hex.EncodeToString(h[:]), nil
		}
		i = ve
	}
	return "", errors.New("the .torrent file has no info")
}

func (q *qbit) addTorrents(args map[string]string) error {
	var files []string
	var skips [][]int
	json.Unmarshal([]byte(args["files"]), &files)
	json.Unmarshal([]byte(args["skip"]), &skips)
	urls := strings.TrimSpace(args["urls"])
	if len(files) == 0 && urls == "" {
		return errors.New("add a .torrent file or a magnet link")
	}
	on := func(k string) bool { return args[k] == "true" }
	// torrents with files left out are added stopped, then started once their files are set
	hashes := map[string][]int{}
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for i, f := range files {
		data, err := base64.StdEncoding.DecodeString(f)
		if err != nil || len(data) == 0 {
			return errors.New("a .torrent file could not be read")
		}
		if i < len(skips) && len(skips[i]) > 0 {
			h, err := torrentHash(data)
			if err != nil {
				return err
			}
			hashes[h] = skips[i]
		}
		fw, _ := mw.CreateFormFile("torrents", fmt.Sprintf("upload%d.torrent", i))
		fw.Write(data)
	}
	if urls != "" {
		mw.WriteField("urls", urls)
	}
	for k, v := range map[string]string{"savepath": args["savepath"], "category": args["category"], "tags": args["tags"]} {
		if strings.TrimSpace(v) != "" {
			mw.WriteField(k, strings.TrimSpace(v))
		}
	}
	stopped := on("paused") || len(hashes) > 0
	if stopped {
		mw.WriteField("paused", "true")
		mw.WriteField("stopped", "true") // Web API 2.11
	}
	if args["root"] != "" {
		mw.WriteField("root_folder", args["root"]) // before 4.3.2
		if on("root") {
			mw.WriteField("contentLayout", "Subfolder")
		} else {
			mw.WriteField("contentLayout", "NoSubfolder")
		}
	}
	if on("sequential") {
		mw.WriteField("sequentialDownload", "true")
	}
	if on("firstLast") {
		mw.WriteField("firstLastPiecePrio", "true")
	}
	if on("skipCheck") {
		mw.WriteField("skip_checking", "true")
	}
	mw.Close()
	if !q.logged {
		if err := q.login(); err != nil {
			return err
		}
	}
	r, _ := http.NewRequest("POST", q.base+"/api/v2/torrents/add", &b)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Referer", q.base)
	resp, err := q.cl.Do(r)
	if err != nil {
		return explainNetErr(err, "qBittorrent")
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("qBittorrent refused the torrents (%d)", resp.StatusCode)
	}
	if len(hashes) == 0 {
		return nil
	}
	start := "/api/v2/torrents/resume"
	if q.newAPI() {
		start = "/api/v2/torrents/start"
	}
	var errs []string
	for h, skip := range hashes {
		ids := make([]string, len(skip))
		for i, x := range skip {
			ids[i] = strconv.Itoa(x)
		}
		ok := false
		for t := 0; t < 20 && !ok; t++ { // qBittorrent lists the files a moment after adding
			var fl []map[string]any
			if q.getJSON("/api/v2/torrents/files?hash="+h, &fl) == nil && len(fl) > 0 {
				ok = q.post("/api/v2/torrents/filePrio", url.Values{"hash": {h}, "id": {strings.Join(ids, "|")}, "priority": {"0"}}) == nil
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if !ok {
			errs = append(errs, h[:8])
		}
		if !on("paused") {
			q.post(start, url.Values{"hashes": {h}})
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("added, but the files to leave out could not be set for %s; set them in the torrent's Content tab", strings.Join(errs, ", "))
	}
	return nil
}
