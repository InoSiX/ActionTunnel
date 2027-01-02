"use strict";
// 0.9.2: the search box in the title bar. Finds tabs, settings and files (files from the
// folder indexes on the Cluster Master, /api/search/files). Four results show at a time and
// the list scrolls; each says where it comes from.

const GS={items:[],sel:0,q:"",t:0,seq:0,files:[],filesQ:"",busy:false};

// settings: [tab, what, words that also find it, advanced]
const GS_SET=[
 ["general","Device name","rename computer pc"],["general","Description","note info"],["general","Web interface address","web ui url"],
 ["general","Show a notification on this PC when someone signs in","sign in alert"],["general","Role","agent node",1],
 ["general","Sampling every (seconds) while watched","metrics interval",1],["general","Keep metric history (days)","history",1],["general","Logging","log level debug detailed",1],
 ["general","Start with Windows","startup boot autostart"],["general","Universal clipboard","copy paste share"],["general","Certificate","fingerprint tls ssl https"],
 ["general","Diagnostics","logs download support"],["general","Remote desktop","rdp vnc"],
 ["connection","Away from home","address port internet how this device is reached"],["connection","At home","local network listen adapters"],
 ["connection","Dual NIC (Split Functions)","adapters by function dual nic lan1 lan2 network card split"],["masters","Cluster Masters","cluster master relay"],
 ["masters","Preferred Cluster Master","primary relay holder"],["masters","Fallback Cluster Master","secondary relay"],["masters","Split services between the Cluster Masters","roles secondary"],
 ["masters","Let laptops be the Cluster Master","laptop"],["connection","Device type","nas server desktop laptop"],
 ["connection","Open the port on the router automatically","upnp nat-pmp port forward"],["connection","Outside port on the router","external port forward"],
 ["cluster","Internet name (DDNS)","domain hostname ddns dynamic dns internet name of the cluster"],["cluster","Duck DNS token","duckdns dynamic dns"],["cluster","HTTPS certificate","ssl tls lets encrypt router ddns cert"],["connection","Own internet name","domain"],
 ["connection","Public IP lookup address","ip wan"],["cluster","Exclude Audio List (Play Together)","discord voip call sound mute guests"],["cluster","VPN for the cluster's accounts","wireguard vpn"],["cluster","Voice chat (Mumble) served by the Cluster Master","mumble voice"],
 ["cluster","Allow the web interface from the internet","remote web https",1],["cluster","Outside ports","port forward"],["cluster","Blocked internet addresses","ip ban"],["connection","Accept connections on networks Windows calls Public too","public network firewall"],
 ["cluster","Front Door (Reverse Proxy)","front door reverse proxy 443 https certificate lets encrypt"],["connection","Reachability test","port check test"],["connection","Home network","lan router"],
 ["folders","Published folders","shared folders share"],
 ["power","Sleep and shut-down behaviour","sleep shutdown countdown"],["power","Wake-on-LAN: let the cluster wake this device","wol wake magic packet"],
 ["power","Keep this device awake while transfers and scheduled jobs run","awake"],["power","Temperature and fan sensors","temperature fan pawnio"],["power","Adapters","network adapter"],
 ["power","Global transfer bandwidth limit","bandwidth speed limit",1],["power","Wake packet port","wol",1],["power","rclone program","cloud rclone",1],
 ["notifications","Push to phones","push alerts phone notifications"],["notifications","Push gateway","push"],["notifications","Run your own push server","push server"],
 ["notifications","Other ways to deliver alerts","email smtp ntfy webhook"],["notifications","SMTP server","email mail"],["notifications","ntfy topic address","ntfy"],
 ["notifications","Webhook","json post"],["notifications","This browser","browser notifications"],
 ["account","Profile picture","avatar photo"],["account","Change password","password"],["account","Two-factor sign-in","2fa totp authenticator"],
 ["account","Where you are signed in","sessions devices sign out"],["account","Recovery key","master recovery card"],["account","Lockdown","lock"],
 ["theme","Theme","colours colors dark light"],["theme","Mode","dark light"],["theme","Palette","colours colors accent"],["theme","Units","bytes bits celsius fahrenheit"],
 ["updates","Version","update"],["updates","Update source","github channel"],["updates","Install updates on this device automatically","auto update"],
 ["backup","Automatic backups","backup schedule"],["backup","Export configuration","export"],["backup","Import configuration","import restore"],
 ["backup","Destroy the cluster","delete reset"],["backup","Leave the cluster","remove"]];
const GS_SETTAB={cluster:"Cluster › Connection",masters:"Cluster › Cluster Masters",general:"General",connection:"Connection",folders:"Shared folders",power:"Power and wake",notifications:"Notifications",account:"My account",theme:"Theme and units",updates:"Updates",backup:"Backup and reset"};
function gsSetOK(t){if(t==="cluster"||t==="masters")return can("devices.config","*");if(["general","connection","folders","power","updates"].includes(t))return canAny("devices.config");if(t==="backup")return S.me.master||canAny("users.manage");return true}

// sub-tabs: [view, tab, name, visible]
function gsSubTabs(){const cv=()=>S.me.master||canAny("users.manage")||canAny("devices.pair");return[
 ["tasks","processes","Processes"],["tasks","services","Services"],["tasks","startup","Startup apps"],
 ["cloud","cloud","Cloud"],["cloud","remote","Remote storage"],
 ["backups","pcs","Windows PCs"],["backups","phones","Phone backups"],["backups","websites","Websites"],["backups","sync","Folder sync"],
 ["transfers","active","Active transfers",1],["transfers","scheduled","Saved and scheduled",1],["transfers","backups","PC backups",1],["transfers","done","Done transfers",1],
 ["tools","network","Diagnostics"],["tools","cluster/lan","Local Network Discovery",canAny("net.diag")||can("devices.config","*")],["tools","cluster/dupes","Duplicate files (whole cluster)",canAny("files.read")],["tools","adapters","Adapters and connections"],["tools","wol","Wake diagnostics"],["tools","usage","Disk usage"],["tools","dupes","Duplicate files",canAny("files.read")],["tools","usb","USB over IP",canAny("remote.desktop")],["tools","dnsfix","DNS troubleshooter"],["tools","shell","Shell"],["tools","scripts","Scripts"],["tools","logs","Logs and updates"],
 ["activities","chat","Chat"],["activities","voice","Voice (Mumble)"],["activities","media","Watch Together",canAny("files.read")],["activities","play","Play Together",canAny("remote.desktop")],
 ["admin","users","Users",canAny("users.manage")||canAny("users.approve")||cv()],["admin","devices","Devices",canAny("devices.pair")||canAny("devices.config")],["admin","storage","Storage",canAny("nas.edit")],
 ["admin","schedules","Schedules",canAny("sched.view")],["admin","alerts","Alert rules",canAny("sched.view")],["admin","audit","Audit log",canAny("logs.audit")]]
 .filter(x=>(x[0]==="transfers"||navVisible(x[0]))&&x[3]!==false&&x[3]!==0)}

// what the box can find without asking: tabs, title bar items, settings
function gsLocal(){const navName=k=>(NAV.find(n=>n[0]===k)||[,k])[1],out=[];
 NAV.forEach(n=>{if(navVisible(n[0])||n[0]==="transfers")out.push({kind:"tab",name:n[1],area:"Tabs",icon:n[0],go:n[0]})});
 out.push({kind:"tab",name:"Network map",area:"Title bar",icon:"hub",go:"map",kw:"map devices"},{kind:"tab",name:"Universal clipboard",area:"Title bar",icon:"clipboard",act:"clipOpen",kw:"copy paste"},
  {kind:"tab",name:"Notifications",area:"Title bar",icon:"bell",act:"notes",kw:"alerts"},{kind:"tab",name:"Updates",area:"Title bar",icon:"refresh",act:"updAll",kw:"new version"},{kind:"tab",name:"About Action Tunnel",area:"Title bar",icon:"info",act:"about",kw:"version"});
 gsSubTabs().forEach(x=>out.push({kind:"tab",name:x[2],area:"Tabs › "+navName(x[0]),icon:x[0],go:x[0]+"/"+x[1]}));
 Object.keys(GS_SETTAB).filter(gsSetOK).forEach(t=>out.push({kind:"tab",name:GS_SETTAB[t],area:"Tabs › Settings",icon:"settings",go:"settings/"+t}));
 // things to do, such as waking a sleeping PC (views-home.js)
 if(typeof hhOmniItems==="function")hhOmniItems().forEach(x=>out.push({kind:"do",name:x.label.replace(" → "," "),area:"Actions › "+x.group,icon:GS_DOICON[x.group]||"bolt",fn:x.fn,kw:x.group==="Power"?"wake on lan wol turn power on":x.group==="Jump"?"screen rdp vnc control":""}));
 GS_SET.forEach(x=>{if(gsSetOK(x[0]))out.push({kind:"set",name:x[1],area:"Settings › "+GS_SETTAB[x[0]],icon:"settings",go:"settings/"+x[0],kw:x[2],adv:!!x[3]})});
 return out}

const GS_DOICON={Monitor:"monitor",Jump:"pc",Files:"folder",Web:"window",Power:"bolt"};

// lower is better; -1 when a word is missing
function gsRank(it,words){const n=it.name.toLowerCase(),k=(it.kw||"").toLowerCase();let best=9;
 for(const w of words){const i=n.indexOf(w);let r;if(i===0)r=n===w?0:1;else if(i>0)r=/[\s›(\-]/.test(n[i-1])?2:3;else if(k.includes(w))r=4;else return -1;best=Math.min(best,r)}
 return best*100+Math.min(n.length,99)+(it.kind==="set"?1:0)}

function gsFind(q){const words=q.toLowerCase().split(/\s+/).filter(Boolean);if(!words.length)return[];
 return gsLocal().map(it=>({it,r:gsRank(it,words)})).filter(x=>x.r>=0).sort((a,b)=>a.r-b.r).slice(0,30).map(x=>x.it)}

function gsMount(){const tb=$(".tb .tbdrag");if(!tb||$("#gsbox").isConnected)return;
 tb.insertAdjacentHTML("afterend",`<div class="gs" id="gsbox" role="combobox" aria-haspopup="listbox" aria-owns="gsres" aria-expanded="false">
  <label class="gsin">${svg("search",15)}<input id="gsq" type="search" autocomplete="off" spellcheck="false" placeholder="Search, or wake a PC" aria-label="Search tabs, settings and files, or wake a PC" aria-controls="gsres" title="Search (Ctrl+K)"></label>
  <div id="gsres" class="gsres hide" role="listbox" aria-label="Results"></div></div><span class="tbdrag" style="flex:1;align-self:stretch"></span>`); // 0.9.3: a spacer on each side keeps the box centred
 const i=$("#gsq");
 i.addEventListener("input",()=>gsInput(i.value));
 i.addEventListener("focus",()=>{if(i.value.trim())gsInput(i.value)});
 i.addEventListener("keydown",e=>{const n=GS.items.length;
  if(e.key==="ArrowDown"||e.key==="ArrowUp"){e.preventDefault();if(!n)return;GS.sel=(GS.sel+(e.key==="ArrowDown"?1:n-1))%n;gsDraw(true)}
  else if(e.key==="Enter"){e.preventDefault();if(GS.items[GS.sel])gsOpen(GS.items[GS.sel])}
  else if(e.key==="Escape"){if(i.value){i.value="";gsInput("")}else i.blur();gsClose()}});
 $("#gsres").addEventListener("mousedown",e=>e.preventDefault()); // keep the focus in the box
 $("#gsres").addEventListener("click",e=>{const r=e.target.closest("[data-gs]");if(r)gsOpen(GS.items[+r.dataset.gs])});
 document.addEventListener("mousedown",e=>{if(!e.target.closest("#gsbox"))gsClose()});
 i.addEventListener("blur",()=>setTimeout(()=>{if(document.activeElement!==i)gsClose()},150));
 if(!GS.key){GS.key=1;document.addEventListener("keydown",e=>{if((e.ctrlKey||e.metaKey)&&!e.altKey&&e.key.toLowerCase()==="k"){const q=$("#gsq");if(q.isConnected&&q.offsetParent){e.preventDefault();q.focus();q.select()}}})}}

function gsInput(v){const q=v.trim();GS.q=q;GS.sel=0;clearTimeout(GS.t);
 if(!q){GS.items=[];gsClose();return}
 GS.local=gsFind(q);if(GS.filesQ!==q)GS.files=[];gsMerge();
 if(q.length<2)return;GS.busy=true;gsDraw();
 GS.t=setTimeout(()=>gsFiles(q),250)}

async function gsFiles(q){const my=++GS.seq,u="/api/search/files?q="+encodeURIComponent(q);let r;
 try{r=await api(u)}catch(e){try{r=await api(u+"&local=1")}catch(e2){r={results:[],err:e2.message}}} // the Cluster Master did not answer: this device's copies
 if(my!==GS.seq||GS.q!==q)return;GS.busy=false;GS.filesQ=q;GS.ferr=r.err||"";
 GS.files=(r.results||[]).map(f=>({kind:"file",name:f.name,f,icon:f.dir?"folder":"file",area:"Files › "+f.device+" › "+f.folder+(f.path.lastIndexOf("/")>0?f.path.slice(0,f.path.lastIndexOf("/")):""),off:!f.online}));
 gsMerge()}

// tabs and settings first (they are few), then files
function gsMerge(){const cur=GS.items[GS.sel];GS.items=(GS.local||[]).concat(GS.files);
 const k=cur?GS.items.indexOf(cur):-1;GS.sel=k>=0?k:Math.min(GS.sel,Math.max(0,GS.items.length-1));gsDraw()}

const GS_KIND={tab:"Tab",set:"Setting",file:"File",do:"Action"};
function gsMark(name){const words=GS.q.toLowerCase().split(/\s+/).filter(Boolean),l=name.toLowerCase(),on=new Array(name.length).fill(false);
 words.forEach(w=>{let i=l.indexOf(w);if(i>=0)for(let k=i;k<i+w.length;k++)on[k]=true});
 let out="",open=false;for(let k=0;k<name.length;k++){if(on[k]!==open){out+=on[k]?"<mark>":"</mark>";open=on[k]}out+=esc(name[k])}return out+(open?"</mark>":"")}

function gsDraw(scroll){const box=$("#gsres");if(!box.isConnected)return;
 if(!GS.q){gsClose();return}
 box.innerHTML=GS.items.length?GS.items.map((it,i)=>`<div class="gsr${i===GS.sel?" on":""}" role="option" id="gsr${i}" aria-selected="${i===GS.sel}" data-gs="${i}" title="${esc(it.area+" › "+it.name)}">
   <span class="gsic">${svg(it.icon,18)}</span><span class="gst"><b class="ell">${gsMark(it.name)}</b><span class="ell xs muted">${esc(it.area)}${it.off?" · asleep (saved index)":""}${it.f&&!it.f.dir&&it.f.size?" · "+bytes(it.f.size):""}</span></span><span class="gsk">${GS_KIND[it.kind]}</span></div>`).join("")
  +(GS.busy?`<div class="gsnote xs muted"><span class="spin"></span> Searching files…</div>`:GS.ferr?`<div class="gsnote xs muted">Files: ${esc(GS.ferr)}</div>`:"")
  :`<div class="gsnote small muted">${GS.busy?'<span class="spin"></span> Searching…':"Nothing found"+(GS.ferr?". Files: "+esc(GS.ferr):"")}</div>`;
 box.classList.remove("hide");$("#gsbox").setAttribute("aria-expanded","true");
 const a=$("#gsr"+GS.sel);$("#gsq").setAttribute("aria-activedescendant",a.isConnected?a.id:"");if(scroll&&a.isConnected)a.scrollIntoView({block:"nearest"})}

function gsClose(){const b=$("#gsres");if(b.isConnected)b.classList.add("hide");const x=$("#gsbox");if(x.isConnected)x.setAttribute("aria-expanded","false")}

function gsGo(h){if(location.hash==="#/"+h)route();else go(h)}
async function gsOpen(it){gsClose();const q=$("#gsq");if(q.isConnected){q.value="";GS.q="";q.blur()}
 if(it.fn){it.fn();return}
 if(it.act){ACT[it.act]&&ACT[it.act]("",$("#"+({clipOpen:"clipbtn",notes:"bell",updAll:"updbtn",about:"aboutbtn"}[it.act]||"")));return}
 if(it.kind==="file"){gsOpenFile(it.f);return}
 if(it.adv&&!S.adv){S.adv=true;try{localStorage.setItem("at_adv","1")}catch(e){}}
 gsGo(it.go);if(it.kind==="set")gsFlash(it.name)}

// after the settings page draws: scroll to the card or field and light it up
async function gsFlash(name){const want=name.toLowerCase();
 for(let k=0;k<40;k++){await new Promise(r=>setTimeout(r,150));
  const els=[...document.querySelectorAll("#view h3, #view label, #view .lbl, #view dt, #view b")].filter(e=>e.offsetParent);
  const el=els.find(e=>e.textContent.trim().toLowerCase().startsWith(want))||els.find(e=>e.textContent.toLowerCase().includes(want));
  if(el){const t=el.closest("label,.field")||el.closest("section.card")||el;t.scrollIntoView({block:"center",behavior:"smooth"});t.classList.remove("gsflash");void t.offsetWidth;t.classList.add("gsflash");setTimeout(()=>t.classList.remove("gsflash"),2600);return}}}

// a file: its folder opens in Files with it selected; a folder opens itself
async function gsOpenFile(f){const base=`n/${f.node}/${f.folder}`,cut=f.path.lastIndexOf("/");
 const loc=f.dir?base+f.path:base+(cut>0?f.path.slice(0,cut):""),name=f.dir?"":f.name;
 if(filesClassic()){F.panes[0].loc=loc;gsGo("files");return}
 const P=XF.panes[0];P.hist.push(P.loc);P.fwd=[];P.loc=loc;P.filter="";XF.act=0;xfSave();gsGo("files");
 if(!name)return;
 for(let k=0;k<60;k++){await new Promise(r=>setTimeout(r,150));
  if(P.loc!==loc)return;if(P.ents&&P.ents.some(e=>e.name===name)&&$("#xp0 .xbody").isConnected){P.sel=new Set([name]);P.anchor=name;xfPane(0);
   const t=[...document.querySelectorAll("#xp0 [data-n]")].find(e=>e.dataset.n===name);if(t)t.scrollIntoView({block:"center"});return}}}
