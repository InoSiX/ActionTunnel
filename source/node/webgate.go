package main

// ---------- Pages that stop at a check (1.0.3) ----------
//
// Some addresses do not answer with the page but with something that has to be satisfied
// first: a bot check (Cloudflare, DataDome, hCaptcha…), a site's own verification script (an
// empty page, often with status 200 and the real page's title, whose script tests the browser,
// sets a cookie and loads the page again), an age question or a consent wall. They are
// recognised by plain rules: how much of a page there is to see, the status and headers, the
// marks of known products, and what the inline scripts do. No site is listed by name.
//
// Nothing here gets around a check. A backup through the browser shows the page to the person;
// a direct download says why it stopped, and the app offers the visible browser.

import (
	"bytes"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// pageGate: what a page stopped at. Hard: the page itself is not there. Not hard: the page is
// there, with a question over it, so it is saved and only mentioned.
type pageGate struct {
	Kind string // human, script, age, consent; refused (a plain 403), assist (the person asked for the window)
	Hard bool
}

// gateFacts: what is known about a page, from its HTML or from the browser showing it.
type gateFacts struct {
	Status    int    `json:"-"`
	Mitigated bool   `json:"-"` // a header says it is a check
	Title     string `json:"title"`
	Text      string `json:"text"`    // the start of what can be read on it
	TextLen   int    `json:"textLen"` // letters that can be read on it
	Links     int    `json:"links"`
	Media     int    `json:"media"`   // pictures, videos, frames, drawings
	Fields    int    `json:"fields"`  // boxes to type in
	Code      string `json:"code"`    // scripts (the start of each) and addresses of scripts and frames
	Overlay   string `json:"overlay"` // text of a box covering the page
}

var (
	gateTitleRe = regexp.MustCompile(`(?i)just a moment|attention required|checking (if the site connection is secure|your browser|you.re human)|verify(ing)? (that )?you are (a )?human|are you a (robot|human)|ddos-guard|security (check|verification)|human verification|bot verification|access to this page has been denied|pardon our interruption`)
	gateTextRe  = regexp.MustCompile(`(?i)verify(ing)? (that )?you('| a)?re (a )?(human|not a (ro)?bot)|(confirm|prove) (that )?you('| a)?re (a )?(human|not a (ro)?bot)|i('| a)?m not a robot|are you a (robot|human)|checking your browser|unusual (traffic|activity) from|complete the (security check|captcha)|press (and|&) hold|solve (this|the) (captcha|puzzle)|enter the characters you see|needs to review the security of your connection`)
	// marks only a check page itself carries (Cloudflare also puts a small script of its own
	// on ordinary pages, which is not one of these)
	gateVendorRe = regexp.MustCompile(`(?i)_cf_chl_opt|cf-chl-|/cdn-cgi/challenge-platform/h/\w+/orchestrate|captcha-delivery\.com|px-captcha|_pxCaptcha|sec-if-cpt-container|bm-verify=|_Incapsula_Resource|awsWafCookieDomainList|AwsWafIntegration|sucuri_cloudproxy_js|anubis_challenge|/\.within\.website/|slowAES\.decrypt|/\.well-known/ddos-guard`)
	gateWidgetRe = regexp.MustCompile(`(?i)challenges\.cloudflare\.com|hcaptcha\.com|google\.com/recaptcha|recaptcha\.net|arkoselabs\.com|funcaptcha\.com|geetest\.com|mtcaptcha\.com|friendlycaptcha|captcha`)
	// what a site's own check does on an otherwise empty page: sets a cookie or loads the page again
	gateScriptRe = regexp.MustCompile(`(?i)document\.cookie\s*=|location\.(reload|replace)\s*\(|location(\.href)?\s*=|fingerprint|navigator\.webdriver`)
	gateNoJSRe   = regexp.MustCompile(`(?i)(enable|requires?|turn on) (javascript|cookies)`)
	gateAgeRe    = regexp.MustCompile(`(?i)(are you|you are|you must be|i am|i'm|at least|over) (at least |over )?(18|19|21)\b|(18|19|21) ?(\+|years? (of age|old)|or older)|(verify|confirm) your age|age (verification|check|restricted)|enter your (date of birth|birth)`)
	gateYesRe    = regexp.MustCompile(`(?i)\b(enter|yes|continue|confirm|verify|agree|leave|exit|submit)\b`)
	gateConsRe   = regexp.MustCompile(`(?i)before you continue|(accept|consent to|agree to) (all |the |our )?(use of )?(cookies|terms).{0,80}(to continue|to proceed|to access)`)
	gateBoxRe    = regexp.MustCompile(`(?i)age-?_?(gate|verif|check|confirm)`)
)

// findGate says what a page stopped at; nil: it is the page.
func findGate(f gateFacts) *pageGate {
	refused := f.Status >= 400
	thin := f.TextLen < 1500 && f.Links < 15 && f.Media < 6
	blank := f.TextLen < 60 && f.Links < 3 && f.Media == 0 && f.Fields == 0
	switch {
	case f.Mitigated:
		return &pageGate{Kind: "human", Hard: true}
	case (thin || refused) && (gateTitleRe.MatchString(f.Title) || gateVendorRe.MatchString(f.Code)):
		return &pageGate{Kind: "human", Hard: true}
	case thin && gateTextRe.MatchString(f.Text) && (refused || f.TextLen < 700 || gateWidgetRe.MatchString(f.Code)):
		return &pageGate{Kind: "human", Hard: true}
	case thin && gateWidgetRe.MatchString(f.Code) && (refused || (f.TextLen < 200 && f.Fields == 0)):
		return &pageGate{Kind: "human", Hard: true} // a sign-in form with a captcha has boxes to fill in
	case blank && !refused && gateScriptRe.MatchString(f.Code):
		return &pageGate{Kind: "script", Hard: true}
	case thin && !refused && f.TextLen < 400 && f.Links < 5 && gateNoJSRe.MatchString(f.Text) && gateScriptRe.MatchString(f.Code):
		return &pageGate{Kind: "script", Hard: true}
	case thin && !refused && gateAgeRe.MatchString(f.Text) && gateYesRe.MatchString(f.Text):
		return &pageGate{Kind: "age", Hard: true}
	case thin && !refused && gateConsRe.MatchString(f.Text):
		return &pageGate{Kind: "consent", Hard: true}
	case f.Overlay != "" && gateTextRe.MatchString(f.Overlay):
		return &pageGate{Kind: "human"}
	case f.Overlay != "" && gateAgeRe.MatchString(f.Overlay):
		return &pageGate{Kind: "age"}
	}
	return nil
}

func gateHeader(h http.Header) bool {
	return h.Get("Cf-Mitigated") != "" || h.Get("X-Amzn-Waf-Action") != ""
}

// htmlFacts reads the facts from a page's HTML (a direct download: no script has run).
func htmlFacts(body []byte, status int, h http.Header) gateFacts {
	f := gateFacts{Status: status, Mitigated: h != nil && gateHeader(h)}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return f
	}
	var text, code strings.Builder
	var plain func(n *html.Node, b *strings.Builder, max int)
	plain = func(n *html.Node, b *strings.Builder, max int) {
		if b.Len() > max || n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data + " ")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			plain(c, b, max)
		}
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			s := strings.Join(strings.Fields(n.Data), " ")
			f.TextLen += utf8.RuneCountInString(s)
			if text.Len() < 6000 && s != "" {
				text.WriteString(s + " ")
			}
		}
		if n.Type == html.ElementNode {
			if f.Overlay == "" && (gateBoxRe.MatchString(getAttr(n, "id")) || gateBoxRe.MatchString(getAttr(n, "class")) || getAttr(n, "aria-modal") == "true") {
				var b strings.Builder
				plain(n, &b, 1500)
				f.Overlay = strings.Join(strings.Fields(b.String()), " ")
			}
			switch n.Data {
			case "script":
				s := getAttr(n, "src")
				if n.FirstChild != nil {
					s = n.FirstChild.Data
				}
				code.WriteString(s[:min(len(s), 4000)] + "\n")
				return
			case "style", "template":
				return
			case "noscript": // shown only without scripts: read for "enable JavaScript", not counted
				if text.Len() < 6000 {
					plain(n, &text, 6000)
				}
				return
			case "title":
				if f.Title == "" && n.FirstChild != nil {
					f.Title = n.FirstChild.Data
				}
				return
			case "a":
				if getAttr(n, "href") != "" {
					f.Links++
				}
			case "img", "video", "audio", "canvas", "svg", "object", "embed", "picture":
				f.Media++
			case "iframe", "frame":
				f.Media++
				code.WriteString(getAttr(n, "src") + "\n")
			case "input", "textarea", "select":
				if t := getAttr(n, "type"); t != "hidden" && t != "checkbox" && t != "submit" && t != "button" {
					f.Fields++
				}
			}
			if id := getAttr(n, "id"); id != "" {
				code.WriteString(id + "\n")
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	f.Text, f.Code = text.String(), code.String()
	return f
}

// gateFactsJS: the same facts, of the page as the browser shows it.
const gateFactsJS = `(()=>{const b=document.body,q=s=>document.querySelectorAll(s);
const txt=b?(b.innerText||"").replace(/\s+/g," ").trim():"";
let code="";for(const s of q("script"))code+=(s.src||(s.textContent||"").slice(0,4000))+"\n";
for(const f of q("iframe,frame"))code+=(f.src||"")+"\n";
let n=0;for(const e of q("[id]")){code+=e.id+"\n";if(++n>300)break}
let over="";const A=innerWidth*innerHeight;
for(const e of q("dialog[open],[aria-modal=true],[role=dialog],body>*,body>*>*")){const c=getComputedStyle(e);
 if(c.display==="none"||c.visibility==="hidden"||!(c.position==="fixed"||c.position==="absolute"||e.tagName==="DIALOG"))continue;
 const r=e.getBoundingClientRect(),w=Math.min(r.right,innerWidth)-Math.max(r.left,0),h=Math.min(r.bottom,innerHeight)-Math.max(r.top,0);
 const t=(e.innerText||"").replace(/\s+/g," ").trim();
 if(w>0&&h>0&&w*h>A*0.5&&t.length>5&&t.length<1500){over=t;break}}
return {title:document.title||"",text:txt.slice(0,6000),textLen:txt.length,links:q("a[href]").length,media:q("img,video,audio,canvas,svg,object,embed,iframe,frame").length,
fields:q("input:not([type=hidden]):not([type=checkbox]):not([type=submit]):not([type=button]),textarea,select").length,code:code.slice(0,400000),overlay:over}})()`

// ask: what the person is asked to do, for a page of host.
func (g *pageGate) ask(host string) string {
	switch g.Kind {
	case "signin":
		return host + " shows a sign-in page instead of the page. Sign in, get the page showing, then press Save this page."
	case "assist":
		return host + " is open for you. Get the page to where it should be saved, then press Save this page."
	case "script":
		return host + " shows an empty page while a verification script of its own runs, and it did not let the browser through by itself."
	case "age":
		return host + " asks for your age before it shows the page."
	case "consent":
		return host + " wants an answer (cookies or terms) before it shows the page."
	}
	return host + " wants to check that a person is visiting."
}

// why: the reason a direct download stopped.
func (g *pageGate) why(host string) string {
	switch g.Kind {
	case "script":
		return host + " answered with a verification script instead of the page"
	case "age":
		return host + " asks for an age before it shows the page"
	case "consent":
		return host + " wants cookies or terms accepted before it shows the page"
	case "refused":
		return host + " refuses direct downloads"
	}
	return host + " answered with a \"prove you are human\" check instead of the page"
}

// noteGate remembers on the job what a page stopped at, so the app can offer the visible browser.
func (m *mirror) noteGate(g *pageGate, u *url.URL) {
	m.q.set(m.j, func() {
		if m.j.Gate == nil || g.Hard && !m.j.Gate.Hard {
			m.j.Gate = &JobGate{Kind: g.Kind, Hard: g.Hard, URL: u.String()}
		}
	})
}
