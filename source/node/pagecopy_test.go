package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// A style sheet's saved name ends in .css whatever its address is.
func TestSavedStyleSheetName(t *testing.T) {
	m := &mirror{local: map[string]string{}}
	for raw, ctype := range map[string]string{"https://w.org/load.php?only=styles": "text/css", "https://fonts.example/css2?family=A": "text/css; charset=utf-8", "https://w.org/a.css": "text/css"} {
		u, _ := url.Parse(raw)
		if p := m.localPath(u, strings.Split(ctype, ";")[0]); !strings.HasSuffix(p, ".css") {
			t.Errorf("%s saved as %s", raw, p)
		}
	}
}

// What a page's script built is read back from its saved markup with everything where it was:
// a button in a button and a block in a paragraph do not move the rest of the page, and what a
// component draws in its shadow root is kept.
func TestPageMarkupKeepsStructure(t *testing.T) {
	testBrowser(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<!doctype html><html><head><title>x</title></head><body><div id="columns"><div id="primary"><div id="player"></div><div id="below">t</div></div><div id="secondary">s</div></div><my-card></my-card>
<script>const el=(t,p)=>p.appendChild(document.createElement(t));
const a=el("div",player),b=el("button",el("div",a));el("button",el("div",b)).textContent="x";
el("div",el("p",a)).textContent="y";
el("my-card",document.body);document.querySelector("my-card").attachShadow({mode:"open"}).innerHTML="<b>inside</b>";</script></body></html>`)
	}))
	defer site.Close()
	ctx := context.Background()
	b, err := startBrowser(findBrowser())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var target struct {
		TargetID string `json:"targetId"`
	}
	var sess struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.call(ctx, "", "Target.createTarget", map[string]any{"url": site.URL}, &target); err != nil {
		t.Fatal(err)
	}
	if err := b.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &sess); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	expr := `new Promise(r=>{const go=()=>document.readyState==="complete"&&document.querySelector("#player button")?r(` + pageMarkupJS + `):setTimeout(go,50);go()})`
	if err := b.call(ctx, sess.SessionID, "Runtime.evaluate", map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true}, &res); err != nil {
		t.Fatal(err)
	}
	out := res.Result.Value
	doc, err := html.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	for id, parent := range map[string]string{"below": "primary", "secondary": "columns", "player": "primary"} {
		if n := byID(doc, id); n == nil || getAttr(n.Parent, "id") != parent {
			t.Errorf("#%s is not in #%s:\n%s", id, parent, out)
		}
	}
	for _, want := range []string{`<span data-at-tag="button">`, `<div data-at-tag="p">`, `<template shadowrootmode="open"><b>inside</b></template>`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
}
