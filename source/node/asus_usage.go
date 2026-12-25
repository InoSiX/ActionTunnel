package main

// ---------- ASUS router: how much each device and program used ----------
//
// The router only keeps these figures while its Traffic Analyzer is on. ASUS does not
// document the answer and firmware versions differ, so the rows are read by what is in
// them, not by position: a MAC address if there is one, a program name, and the last two
// numbers (sent, received; bytes). A router that answers anything else shows no usage.

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type asusUse struct {
	Name     string
	Down, Up float64
}

const (
	asusUsageFor   = 5 * time.Minute
	asusUsageRetry = 30 * time.Minute // after an answer with no figures (Traffic Analyzer off)
)

type asusUsageCache struct {
	mu   sync.Mutex
	at   time.Time
	byID map[string]asusUse
	said bool
}

// appStat asks for the last 24 hours of one device ("all": every device).
func (r *asusConn) appStat(client string) ([]byte, error) {
	q := url.Values{"hook": {"bwdpi_appStat()"}, "client": {client}, "mode": {"hour"}, "dura": {"24"}, "date": {""}}
	return r.req("GET", "/appGet.cgi?"+q.Encode(), nil)
}

func asusMAC(s string) string {
	if len(s) != 17 {
		return ""
	}
	if _, err := net.ParseMAC(s); err != nil {
		return ""
	}
	return strings.ToUpper(s)
}

// asusUsageRows finds the rows (arrays holding text and numbers) anywhere in the answer and
// adds them up by MAC address (byMAC) or by program name.
func asusUsageRows(b []byte, byMAC bool) map[string]asusUse {
	out := map[string]asusUse{}
	var v any
	if json.Unmarshal(b, &v) != nil {
		m, err := asusParse(b)
		if err != nil {
			return out
		}
		x := map[string]any{}
		for k, raw := range m {
			var a any
			if json.Unmarshal(raw, &a) == nil {
				x[k] = a
			}
		}
		v = x
	}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			mac, name := "", ""
			var nums []float64
			for _, e := range x {
				switch y := e.(type) {
				case float64:
					nums = append(nums, y)
				case string:
					if m := asusMAC(y); m != "" {
						mac = m
					} else if n, err := strconv.ParseFloat(y, 64); err == nil {
						nums = append(nums, n)
					} else if name == "" {
						name = strings.TrimSpace(y)
					}
				default:
					walk(e)
				}
			}
			key := name
			if byMAC {
				key = mac
			}
			if key == "" || len(nums) < 2 {
				return
			}
			u := out[key]
			u.Name = key
			u.Up += nums[len(nums)-2]
			u.Down += nums[len(nums)-1]
			out[key] = u
		}
	}
	walk(v)
	return out
}

// usage is every device's last 24 hours, asked at most every few minutes. It is extra:
// a failure never fails the addon's view.
func (r *asusConn) usage() map[string]asusUse {
	c := &r.use
	c.mu.Lock()
	defer c.mu.Unlock()
	wait := asusUsageFor
	if len(c.byID) == 0 {
		wait = asusUsageRetry
	}
	if !c.at.IsZero() && time.Since(c.at) < wait {
		return c.byID
	}
	c.at = time.Now()
	b, err := r.appStat("all")
	if err != nil {
		c.byID = nil
		return nil
	}
	c.byID = asusUsageRows(b, true)
	if len(c.byID) == 0 && !c.said {
		c.said = true
		log.Printf("asus: no per-device usage (is Traffic Analyzer on?); the router answered %d bytes: %.200q", len(b), b)
	}
	return c.byID
}

// usageDetail is one device's programs, busiest first.
func (r *asusConn) usageDetail(mac string) (any, error) {
	if mac = asusMAC(mac); mac == "" {
		return nil, errors.New("not a device's MAC address")
	}
	b, err := r.appStat(mac)
	if err != nil {
		return nil, err
	}
	list := []asusUse{}
	for _, u := range asusUsageRows(b, false) {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Down+list[i].Up > list[j].Down+list[j].Up })
	if len(list) > 100 {
		list = list[:100]
	}
	out := []map[string]any{}
	for _, u := range list {
		out = append(out, map[string]any{"name": u.Name, "down": u.Down, "up": u.Up})
	}
	return map[string]any{"programs": out}, nil
}
