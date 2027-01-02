package main

import (
	"context"
	"html/template"
	"net/http"
)

// Web pages under a name stay open from the internet when the web interface does not
// (FrontDoorCfg.PagesHomeOnly off, the default). A visitor from outside then gets a small
// sign-in page of its own: the session it makes opens the pages under a name and nothing
// else (no screens, no API), in its own cookie.

const (
	pagesKind   = "pages"
	pagesCookie = "at_page" // at_: never passed on to a page
	fdLoginPath = "/__at/signin"
)

type pagesLoginKey struct{}

// fdPagesOnlyLocked: this caller is outside, the web interface is closed to it, and the
// pages under a name are not. Caller holds a.mu.
func (a *App) fdPagesOnlyLocked(r *http.Request) bool {
	return !privateIP(clientIP(r)) && !a.settings().WebInternet && !a.frontDoorCfgLocked().PagesHomeOnly
}

func (a *App) fdPagesOnly(r *http.Request) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fdPagesOnlyLocked(r)
}

// fdLogin: the sign-in page's POST. hLogin does the checking (blocked addresses, wrong
// password limits, two-factor, Lockdown) and makes a pages session.
func (a *App) fdLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// the header a page on another site cannot send: nobody is signed in from elsewhere
	if r.Header.Get("X-AT") != "1" || !a.fdPagesOnly(r) {
		fail(w, 403, "sign-in is not available here")
		return
	}
	a.unlessLocked(a.hLogin)(w, r.WithContext(context.WithValue(r.Context(), pagesLoginKey{}, true)))
}

func fdSignInPage(w http.ResponseWriter, title string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Strict-Transport-Security", "max-age=31536000")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusUnauthorized)
	_ = fdSignInTmpl.Execute(w, title)
}

var fdSignInTmpl = template.Must(template.New("signin").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Sign in · {{.}}</title>
<style>
:root{color-scheme:dark light}
body{margin:0;min-height:100vh;display:grid;place-items:center;font:15px/1.5 system-ui,sans-serif;background:#0f1218;color:#e7eaf0}
form{width:min(320px,calc(100vw - 48px));display:grid;gap:12px}
h1{margin:0;font-size:20px}p{margin:0;color:#8a93a3}
label{display:grid;gap:4px}
input,button{font:inherit;padding:10px 12px;border-radius:8px;border:1px solid #2b3240;background:#171b24;color:inherit}
button{background:#3b6ef6;border-color:#3b6ef6;color:#fff;cursor:pointer}
#err{color:#f08a8a;min-height:1.5em}
[hidden]{display:none}
@media (prefers-color-scheme:light){body{background:#f5f6f8;color:#161a22}input{background:#fff;border-color:#ccd2dc}}
</style></head><body>
<form id="f" method="post" action="/__at/signin">
<h1>{{.}}</h1><p>Sign in to Action Tunnel to open this page.</p>
<label>User name<input name="user" autocomplete="username" autocapitalize="none" required autofocus></label>
<label>Password<input name="password" type="password" autocomplete="current-password" required></label>
<label id="tl" hidden>Six-digit code<input name="totp" inputmode="numeric" autocomplete="one-time-code" maxlength="6"></label>
<div id="err" role="alert"></div>
<button>Sign in</button>
</form>
<script>
var f=document.getElementById("f"),E=document.getElementById("err");
f.addEventListener("submit",function(e){e.preventDefault();var b=f.querySelector("button");b.disabled=true;E.textContent="";
fetch("/__at/signin",{method:"POST",headers:{"Content-Type":"application/json","X-AT":"1"},body:JSON.stringify({user:f.user.value,password:f.password.value,totp:f.totp.value})})
.then(function(r){return r.json().catch(function(){return{}}).then(function(j){
if(r.ok){location.reload();return}
b.disabled=false;E.textContent=j.error||"sign-in failed ("+r.status+")";
if(j.totp){document.getElementById("tl").hidden=false;f.totp.focus()}})})
.catch(function(){b.disabled=false;E.textContent="no answer; try again"})});
</script></body></html>`))
