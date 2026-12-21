"use strict";
// Network map (0.6.5): the site's encrypted network. Apps away from home come in at the site
// address; the router passes the ports to the Cluster Master, which passes commands on to the
// devices at home, unless a device has its own open port (direct). The Cluster Master also serves
// the VPN and hands out 100.88.x.x addresses. Pick a device to see the path a command takes to it,
// from away and from home; every link with a problem says what is wrong and how to fix it.
const MAP={data:null,sel:null,z:{k:1,x:0,y:0},role:{}};
VIEWS.map=async V=>{
 V.innerHTML=head("Network map","How commands travel through your cluster's encrypted network")+`<section class="card"><div id="mapsvg" style="overflow-x:auto"><p class="empty">Loading…</p></div><div id="maplegend"></div></section><div id="mapinfo" class="col" style="gap:12px"></div>`;
 await mapLoad();every(15000,async()=>{if(S.view==="map")await mapLoad(true)})};
async function mapLoad(quiet){try{MAP.data=await api("/api/netmap")}catch(e){if(!quiet)$("#mapsvg").innerHTML=`<p class="crit small">${esc(e.message)}</p>`;return}mapDraw()}
const MCOL={ok:"var(--good)",warn:"var(--warn)",bad:"var(--crit)",off:"var(--line)"};
const MKIND={entry:{w:4,dash:"",lab:"Router forwards the cluster's ports"},relay:{w:3,dash:"",lab:"Cluster Master passes commands on"},direct:{w:3,dash:"10 5",lab:"Straight in on the device's own port"},vpn:{w:2.5,dash:"2 5",lab:"VPN tunnel (WireGuard)"},app:{w:1.5,dash:"",lab:"App connection"},lan:{w:1.5,dash:"",lab:"On the home network"}};
const MICON={entry:"globe",agent:"nas",laptop:"pc",phone:"phone",node:"pc",vpn:"lock",apps:"phone"};
function mapSelPath(){const d=MAP.data,s=MAP.sel;if(!d||!s||!s.node)return null;const n=d.nodes.find(x=>x.id===s.node);return n&&n.paths?n.paths:null}
function mapDraw(){const d=MAP.data,box=$("#mapsvg");if(!d||box===NOWHERE)return;
 const W=Math.max(680,Math.min(1160,box.clientWidth||900)),pos={};
 const row=(l,y,x0,x1)=>l.forEach((n,i)=>pos[n.id]={x:x0+(x1-x0)*(i+1)/(l.length+1),y});
 // 0.7.3: the Cluster Master is always in the middle. The primary keeps its place on its left
 // while another device stands in for it (offline: a red "?"), and the secondary waits on its
 // right until it is needed; then it moves to the middle and the primary shows on its left.
 const M=d.holder,lId=d.primary&&d.primary!==M?d.primary:"",rId=d.secondary&&d.secondary!==M&&d.secondary!==lId?d.secondary:"";
 MAP.role={};MAP.role[M]="master";if(lId)MAP.role[lId]="primary";if(rId)MAP.role[rId]="secondary";
 const inRow=id=>id===M||id===lId||id===rId;
 const away=d.nodes.filter(n=>n.group==="away"&&!inRow(n.id)),homeDev=d.nodes.filter(n=>n.group==="home"&&!inRow(n.id));
 row(away,70,0,W);pos.entry={x:W/2,y:200};
 const gap=Math.max(170,Math.min(300,W*0.26));
 pos[M]={x:W/2,y:340};if(lId)pos[lId]={x:W/2-gap,y:340};if(rId)pos[rId]={x:W/2+gap,y:340};
 const per=Math.max(3,Math.floor(W/170));for(let r=0;r*per<homeDev.length;r++)row(homeDev.slice(r*per,r*per+per),490+r*130,0,W);
 const H=490+Math.max(1,Math.ceil(homeDev.length/per))*130-40;
 const paths=mapSelPath()||[],hot=new Set();paths.forEach(p=>{for(let i=0;i+1<p.hops.length;i++){hot.add(p.hops[i]+">"+p.hops[i+1]);hot.add(p.hops[i+1]+">"+p.hops[i])}});
 const isHot=l=>hot.has(l.from+">"+l.to);
 const markers=Object.entries(MCOL).concat([["acc","var(--accent)"]]).map(([k,c])=>`<marker id="ar-${k}" viewBox="0 0 10 10" refX="9" refY="5" markerUnits="userSpaceOnUse" markerWidth="11" markerHeight="11" orient="auto-start-reverse"><path d="M0 0L10 5L0 10z" fill="${c}"/></marker>`).join("");
 const lines=d.links.map((l,i)=>{const a=pos[l.from],b=pos[l.to];if(!a||!b)return"";const k=MKIND[l.kind]||MKIND.app,h=isHot(l),c=h?"var(--accent)":l.kind==="vpn"&&l.state==="ok"?"var(--accent)":MCOL[l.state]||MCOL.ok;
  // stop short of the circles so the arrow heads show
  const dx=b.x-a.x,dy=b.y-a.y,len=Math.hypot(dx,dy)||1,r=30,ax=a.x+dx/len*r,ay=a.y+dy/len*r,bx=b.x-dx/len*r,by=b.y-dy/len*r;
  // VPN tunnels bow sideways so they do not hide the path through the site address
  const curve=l.kind==="vpn"?` Q ${(ax+bx)/2+(a.x<W/2?-90:90)} ${(ay+by)/2} ${bx} ${by}`:` L ${bx} ${by}`;
  const mx=l.kind==="vpn"?(ax+bx)/2+(a.x<W/2?-45:45):(ax+bx)/2,my=(ay+by)/2;
  return `<g class="mlink" data-li="${i}" style="cursor:pointer"><path d="M ${ax} ${ay}${curve}" fill="none" stroke="${c}" stroke-width="${h?k.w+2.5:k.w}" ${k.dash||l.state==="off"?`stroke-dasharray="${k.dash||"5 5"}"`:""} marker-end="url(#ar-${h?"acc":l.state||"ok"})" opacity="${MAP.sel&&!h&&paths.length?.35:1}"/>
  <path d="M ${ax} ${ay}${curve}" fill="none" stroke="transparent" stroke-width="16"/>
  ${l.label&&(l.kind!=="relay")?`<text x="${mx+(l.tunnel?16:l.issue?14:6)}" y="${my+(l.issue?4:-6)}" font-size="10" fill="currentColor" opacity=".85">${esc(l.label)}</text>`:""}
  ${l.tunnel?`<g transform="translate(${mx-(l.issue?24:9)} ${my-9})"><circle cx="9" cy="9" r="11" fill="var(--surface)" stroke="var(--accent)" stroke-width="1.5"/><svg x="2" y="2" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="var(--accent)" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">${IC.lock}</svg><title>Inside the VPN tunnel</title></g>`:""}
  ${l.issue?`<circle cx="${mx}" cy="${my}" r="8" fill="${MCOL[l.state]||MCOL.warn}"/><text x="${mx}" y="${my+4}" font-size="11" text-anchor="middle" fill="#fff" font-weight="700" class="bd">!</text>`:""}<title>${esc((l.issue?(l.state==="bad"?"Problem: ":"Needs attention: ")+l.issue+(l.fix?"\nFix: "+l.fix:"")+"\n\n":"")+(l.text||(MKIND[l.kind]||{}).lab||""))}</title></g>`}).join("");
 let extra="";paths.forEach(p=>{for(let i=0;i+1<p.hops.length;i++){const a=p.hops[i],b=p.hops[i+1];if(d.links.some(l=>(l.from===a&&l.to===b)||(l.from===b&&l.to===a)))continue;const P=pos[a],Q=pos[b];if(!P||!Q)continue;
  const dx=Q.x-P.x,dy=Q.y-P.y,len=Math.hypot(dx,dy)||1;extra+=`<path d="M ${P.x+dx/len*30} ${P.y+dy/len*30} L ${Q.x-dx/len*30} ${Q.y-dy/len*30}" stroke="var(--accent)" stroke-width="4" stroke-dasharray="8 4" fill="none" marker-end="url(#ar-acc)"/>`}});
 const reachTxt={holder:"Cluster Master",relay:"via Cluster Master",direct:"own open port",own:"own address",none:"not reachable from away"};
 const nodes=d.nodes.map(n=>{const p=pos[n.id];if(!p)return"";const iss=(n.issues||[]).length,isH=n.id===d.holder,sel=MAP.sel&&MAP.sel.node===n.id,onP=paths.some(x=>x.hops.includes(n.id)),R=isH?32:24;
  const role=MAP.role[n.id]||"",lost=role==="primary"&&!n.online,back=role==="primary"&&n.online;
  const roleSub=isH?(d.primary&&d.primary!==n.id?"CLUSTER MASTER (STAND-IN)":"CLUSTER MASTER"):lost?"PRIMARY · OFFLINE":back?"PRIMARY · RETURNING":role==="secondary"?"SECONDARY · STANDBY":"";
  const roleCol=isH?"var(--accent)":lost?"var(--crit)":back?"var(--warn)":"currentColor";
  const sub=n.kind==="entry"?(n.addr||"no address"):roleSub?roleSub:n.vpnIp&&n.kind!=="node"&&n.kind!=="agent"?"VPN "+n.vpnIp:reachTxt[n.reach]||(n.addr||"");
  return `<g class="mnode" data-ni="${esc(n.id)}" style="cursor:pointer">${isH?`<circle cx="${p.x}" cy="${p.y}" r="${R+8}" fill="none" stroke="var(--accent)" stroke-width="1.5" stroke-dasharray="3 4" opacity=".7"/>`:""}
  <circle cx="${p.x}" cy="${p.y}" r="${R}" fill="var(--surface)" stroke="${sel||onP?"var(--accent)":lost?"var(--crit)":iss?"var(--warn)":n.online?"var(--good)":"var(--line)"}" stroke-width="${sel?4:onP?3:2}" ${lost?'stroke-dasharray="5 4"':""}/>
  <svg x="${p.x-12}" y="${p.y-12}" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" opacity="${n.online||n.seen?1:.45}">${IC[isH?"hub":MICON[n.kind]||"pc"]||""}</svg>
  <text x="${p.x}" y="${p.y+R+16}" font-size="12" text-anchor="middle" fill="currentColor" font-weight="600">${esc(n.name.split(" (")[0].slice(0,24))}${n.asleep?`<tspan fill="var(--accent)" font-style="italic" font-weight="700"> zzz</tspan><title>Asleep</title>`:""}</text>
  ${sub?`<text x="${p.x}" y="${p.y+R+30}" font-size="10" text-anchor="middle" fill="${roleSub?roleCol:"currentColor"}" opacity="${roleSub&&role!=="secondary"?1:.65}" font-weight="${roleSub?700:400}" letter-spacing="${roleSub?1:0}">${esc(sub)}</text>`:""}
  ${isH&&!(d.vpn||{}).off?`<text x="${p.x}" y="${p.y+R+44}" font-size="10" text-anchor="middle" fill="currentColor" opacity=".65">VPN ${esc(d.vpn.server)} · hands out 100.88.x.x</text>`:""}
  ${lost?`<circle cx="${p.x+R-4}" cy="${p.y-R+4}" r="10" fill="var(--crit)"/><text x="${p.x+R-4}" y="${p.y-R+9}" font-size="14" text-anchor="middle" fill="#fff" font-weight="800" class="bd">?</text><title>The primary Cluster Master is offline; ${esc(d.holderName)} stands in until it is back.</title>`
   :iss?`<circle cx="${p.x+R-6}" cy="${p.y-R+6}" r="8" fill="var(--warn)"/><text x="${p.x+R-6}" y="${p.y-R+10}" font-size="11" text-anchor="middle" fill="#fff" font-weight="700" class="bd">!</text>`:""}</g>`}).join("");
 const boxes=`<rect x="8" y="12" width="${W-16}" height="120" rx="14" fill="none" stroke="var(--line)" stroke-dasharray="4 4"/><text x="20" y="30" font-size="11" fill="currentColor" opacity=".6" letter-spacing="1">AWAY FROM HOME</text>
  <text x="${W/2+40}" y="196" font-size="11" fill="currentColor" opacity=".6" letter-spacing="1">INTERNET · CLUSTER ADDRESS</text>
  <rect x="8" y="270" width="${W-16}" height="${H-250}" rx="14" fill="none" stroke="var(--line)"/><text x="20" y="290" font-size="11" fill="currentColor" opacity=".6" letter-spacing="1">AT HOME (BEHIND THE ROUTER)</text>`;
 box.style.position="relative";
 box.innerHTML=`<div class="mapzoom" role="group" aria-label="Zoom"><button class="btn icon sm" type="button" data-mz="in" title="Zoom in" aria-label="Zoom in">${svg("plus",16)}</button><button class="btn icon sm" type="button" data-mz="out" title="Zoom out" aria-label="Zoom out"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M5 12h14"/></svg></button><button class="btn sm" type="button" data-mz="fit" title="Show everything">Fit</button></div>
  <svg viewBox="0 0 ${W} ${H+30}" width="100%" style="min-width:640px;max-height:80vh;touch-action:none;cursor:grab" role="img" aria-label="Network map"><defs>${markers}</defs><g id="mapvp">${boxes}${lines}${extra}${nodes}</g></svg>`;
 // a soft background behind every label, so it reads over the lines (0.6.6)
 box.querySelectorAll("svg text:not(.bd)").forEach(t=>{try{const b=t.getBBox();if(!b.width)return;const r=document.createElementNS("http://www.w3.org/2000/svg","rect");
  Object.entries({x:b.x-3,y:b.y-1,width:b.width+6,height:b.height+2,rx:4,fill:"var(--surface)","fill-opacity":".82"}).forEach(([k,v])=>r.setAttribute(k,v));t.parentNode.insertBefore(r,t)}catch(e){}});
 mapZoomWire(box,W,H+30);
 // narrower than the map: start in the middle, where the Cluster Master is
 if(!box._mid&&box.scrollWidth>box.clientWidth){box._mid=1;box.scrollLeft=(box.scrollWidth-box.clientWidth)/2}
 box.querySelectorAll(".mlink").forEach(g=>g.onclick=()=>{MAP.sel={link:+g.dataset.li};mapDraw();const mi=$("#mapinfo");if(mi!==NOWHERE&&mi.scrollIntoView)mi.scrollIntoView({behavior:"smooth",block:"nearest"})});
 box.querySelectorAll(".mnode").forEach(g=>g.onclick=()=>{const id=g.dataset.ni;MAP.sel=MAP.sel&&MAP.sel.node===id?null:{node:id};mapDraw()});
 $("#maplegend").innerHTML=`<div class="row small muted" style="gap:14px;flex-wrap:wrap;margin-top:8px">${Object.entries(MKIND).map(([k,v])=>`<span class="row nowrap" style="gap:6px"><svg width="34" height="8"><line x1="0" y1="4" x2="34" y2="4" stroke="currentColor" stroke-width="${v.w}" ${v.dash?`stroke-dasharray="${v.dash}"`:""}/></svg>${esc(v.lab)}</span>`).join("")}
  <span class="row nowrap" style="gap:6px"><span style="color:var(--accent)">${svg("lock",14)}</span>inside the VPN tunnel</span><span class="row nowrap" style="gap:6px"><span class="dot on"></span>works</span><span class="row nowrap" style="gap:6px"><span class="dot warn"></span>needs attention</span><span class="row nowrap" style="gap:6px"><span class="dot" style="background:var(--crit)"></span>problem: not working</span><span class="row nowrap" style="gap:6px"><svg width="18" height="18"><circle cx="9" cy="9" r="8" fill="var(--crit)"/><text x="9" y="13" font-size="11" text-anchor="middle" fill="#fff" font-weight="700">!</text></svg>a problem on this line or device: tap it for what is wrong and how to fix it</span><span class="row nowrap" style="gap:6px"><span class="dot off"></span>off / not connected</span></div><p class="xs muted">Tap a device to see the path a command takes to it. Tap a line for what travels over it. Zoom with the wheel, a pinch or the buttons; drag to move around.</p>`;
 mapInfo()}
function mapInfo(){const d=MAP.data,el=$("#mapinfo");if(!d||el===NOWHERE)return;let h="";const nm=id=>(d.nodes.find(n=>n.id===id)||{name:id}).name;
 const stc=s=>s==="bad"?"crit":s==="warn"?"warn":s==="off"?"muted":"good";
 // 0.7.6: every "!" on the map, listed with what is wrong and the fix, without hunting for it
 const probs=d.links.map((l,i)=>({l,i})).filter(x=>x.l.issue).sort((a,b)=>(b.l.state==="bad")-(a.l.state==="bad"));
 const nprobs=d.nodes.filter(n=>(n.issues||[]).length);
 if(probs.length||nprobs.length)h+=`<section class="card"><h3>${probs.length+nprobs.length} thing${probs.length+nprobs.length===1?"":"s"} to look at</h3>${probs.map(({l,i})=>`<div class="banner ${l.state==="bad"?"crit":"warn"}" style="margin-top:8px;cursor:pointer" data-mlpick="${i}"><span class="grow small"><b>${esc(nm(l.from))} → ${esc(nm(l.to))}: ${esc(l.issue)}</b>${l.fix?"<br>Fix: "+esc(l.fix):""}</span></div>`).join("")}${nprobs.map(n=>`<div class="banner warn" style="margin-top:8px;cursor:pointer" data-mpick="${esc(n.id)}"><span class="grow small"><b>${esc(n.name)}</b>: ${n.issues.map(esc).join(" · ")}</span></div>`).join("")}</section>`;
 // what was selected
 if(MAP.sel&&MAP.sel.link!==undefined){const l=d.links[MAP.sel.link];if(l)h+=`<section class="card"><h3>${esc(nm(l.from))} → ${esc(nm(l.to))}</h3><p class="small">${esc(l.text||MKIND[l.kind].lab)}</p>${l.issue?`<div class="banner ${l.state==="bad"?"crit":"warn"}"><span class="grow small"><b>${esc(l.issue)}</b>${l.fix?"<br>Fix: "+esc(l.fix):""}</span></div>`:l.state==="ok"?'<p class="small good">Works.</p>':""}</section>`}
 if(MAP.sel&&MAP.sel.node){const n=d.nodes.find(x=>x.id===MAP.sel.node);if(n){h+=`<section class="card"><div class="row between"><h3>${esc(n.name)}</h3><span class="small muted">${n.addr?esc(n.addr):""}${n.vpnIp?" · VPN "+esc(n.vpnIp):""}${n.kind==="entry"||n.kind==="apps"?"":n.online?" · online":n.seen?" · on, but not answering":n.asleep?" · asleep (zzz)":" · asleep or offline"}</span></div>
  ${(n.roles||[]).length?`<ul class="small">${n.roles.map(r=>`<li>${esc(r)}</li>`).join("")}</ul>`:""}
  ${(n.paths||[]).map(p=>`<div class="col" style="gap:2px;padding:8px 0;border-top:1px solid var(--line)"><span class="xs muted">A COMMAND ${p.from==="away"?"FROM AWAY":"FROM HOME"}</span><p class="small ${stc(p.state)==="good"?"":stc(p.state)}">${["App"].concat(p.hops.map(nm)).map(esc).join(' <span class="muted">→</span> ')}</p><p class="small">${esc(p.text)}</p>${p.fix?`<p class="small muted">Fix: ${esc(p.fix)}</p>`:""}</div>`).join("")}
  ${(n.issues||[]).map(x=>`<p class="small warn">${esc(x)}</p>`).join("")}
  ${["node","agent","laptop"].includes(n.kind)?`<button class="btn sm" style="align-self:flex-start" data-act="nodeDiag" data-arg="${esc(n.id)}">Check connection</button>`:""}</section>`}}
 // the whole configuration at a glance
 const devs=d.nodes.filter(n=>(n.paths||[]).length);
 const vpn=d.vpn||{};
 h+=`<section class="card"><h3>How commands reach each device</h3><div class="scroll"><table class="small"><thead><tr><th>Device</th><th>From away</th><th>From home</th></tr></thead><tbody>${devs.map(n=>{const a=n.paths.find(p=>p.from==="away"),o=n.paths.find(p=>p.from==="home");
   const cell=p=>p?`<span class="${stc(p.state)==="good"?"":stc(p.state)}">${p.hops.length<2&&p.from==="home"?"Straight to it on the home network":(p.from==="away"?"App → ":"")+p.hops.map(nm).map(x=>esc(x.split(" (")[0])).join(" → ")}</span>`:'<span class="muted">—</span>';
   return `<tr style="cursor:pointer" data-mpick="${esc(n.id)}"><td><b>${esc(n.name)}</b>${n.id===d.holder?' <span class="pill acc">Cluster Master</span>':""}${n.id===d.primary&&n.id!==d.holder?(n.online?' <span class="pill warn">Primary · returning</span>':' <span class="pill crit">Primary · offline</span>'):""}${n.id===d.secondary&&n.id!==d.holder?' <span class="pill">Secondary</span>':""}</td><td>${cell(a)}</td><td>${cell(o)}</td></tr>`}).join("")}</tbody></table></div>
  <dl class="kv" style="margin-top:10px"><dt>Cluster address</dt><dd>${d.entry?esc(d.entry):'<span class="crit">none</span>'}</dd><dt>Cluster Master</dt><dd>${esc(d.holderName)}${d.primary&&d.primary!==d.holder?` <span class="crit small">(standing in: the primary, ${esc(nm(d.primary))}, is ${(d.nodes.find(n=>n.id===d.primary)||{}).online?"back and takes over within a minute":"offline"})</span>`:""}</dd>${d.secondary?`<dt>Secondary</dt><dd>${esc(nm(d.secondary))}${d.secondary===d.holder?" (in use)":" (stands by)"}</dd>`:""}
  <dt>VPN</dt><dd>${vpn.off?"Turned off for the cluster":vpn.running?`<span class="good">Running on ${esc(d.holderName)}</span>, UDP ${vpn.port}. It hands out addresses in ${esc(vpn.net)} (${vpn.clients} registered); ${esc(vpn.server)} is the Cluster Master itself.`:vpn.known?`<span class="crit">Not running</span>${vpn.err?": "+esc(vpn.err):""}`:"Unknown (the Cluster Master did not answer)"}</dd></dl></section>`;
 const seen=new Set(),all=[].concat(...d.nodes.map(n=>(n.issues||[]).map(x=>[n.name,x])),d.links.filter(l=>l.issue).map(l=>[nm(l.from)+" → "+nm(l.to),l.issue+(l.fix?" Fix: "+l.fix:"")])).filter(([w,x])=>{const k=x.split(" Fix:")[0];if(seen.has(k))return false;seen.add(k);return true});
 const cf=d.conflicts||[];if(cf.length)h+=`<section class="card"><h3>Clashing configurations (${cf.length})</h3>${cf.map(c=>`<div class="banner ${c.level==="bad"?"crit":"warn"}">${svg("warn",18)}<span class="grow small"><b>${esc(c.text)}</b>${c.fix?"<br>Fix: "+esc(c.fix):""}</span></div>`).join("")}</section>`;
 if(!all.length)h+=`<section class="card"><p class="small good">No problems found.</p></section>`;
 el.innerHTML=h;el.querySelectorAll("[data-mlpick]").forEach(r=>r.onclick=()=>{MAP.sel={link:+r.dataset.mlpick};mapDraw();scrollTo({top:0,behavior:"smooth"})});el.querySelectorAll("[data-mpick]").forEach(r=>r.onclick=()=>{MAP.sel={node:r.dataset.mpick};mapDraw();scrollTo({top:0,behavior:"smooth"})})}

// zoom and pan (0.6.6): wheel or pinch zooms around the pointer, dragging the background moves
function mapZoomWire(box,W,H){const sv=box.querySelector("svg"),vp=box.querySelector("#mapvp"),Z=MAP.z;
 const apply=()=>{Z.k=Math.max(0.5,Math.min(5,Z.k));vp.setAttribute("transform",`translate(${Z.x} ${Z.y}) scale(${Z.k})`)};apply();
 const pt=e=>{const r=sv.getBoundingClientRect();return {x:(e.clientX-r.left)*W/r.width,y:(e.clientY-r.top)*H/r.height}};
 const zoomAt=(p,f)=>{const k=Math.max(0.5,Math.min(5,Z.k*f)),q=k/Z.k;Z.x=p.x-(p.x-Z.x)*q;Z.y=p.y-(p.y-Z.y)*q;Z.k=k;apply()};
 sv.addEventListener("wheel",e=>{e.preventDefault();zoomAt(pt(e),e.deltaY<0?1.15:1/1.15)},{passive:false});
 const ptrs=new Map();let pan=null,pinch=null;
 sv.addEventListener("pointerdown",e=>{if(e.target.closest(".mnode,.mlink"))return;sv.setPointerCapture(e.pointerId);ptrs.set(e.pointerId,pt(e));
  if(ptrs.size===1)pan={p:pt(e),x:Z.x,y:Z.y};else if(ptrs.size===2){const [a,b]=[...ptrs.values()];pinch={d:Math.hypot(a.x-b.x,a.y-b.y),k:Z.k,c:{x:(a.x+b.x)/2,y:(a.y+b.y)/2}};pan=null}});
 sv.addEventListener("pointermove",e=>{if(!ptrs.has(e.pointerId))return;ptrs.set(e.pointerId,pt(e));
  if(pinch&&ptrs.size>=2){const [a,b]=[...ptrs.values()],d=Math.hypot(a.x-b.x,a.y-b.y);zoomAt(pinch.c,(pinch.k*d/pinch.d)/Z.k)}
  else if(pan){const p=pt(e);Z.x=pan.x+p.x-pan.p.x;Z.y=pan.y+p.y-pan.p.y;apply();sv.style.cursor="grabbing"}});
 const up=e=>{ptrs.delete(e.pointerId);if(ptrs.size<2)pinch=null;if(!ptrs.size){pan=null;sv.style.cursor="grab"}};sv.addEventListener("pointerup",up);sv.addEventListener("pointercancel",up);
 box.querySelectorAll("[data-mz]").forEach(b=>b.onclick=()=>{const m=b.dataset.mz;if(m==="fit"){Z.k=1;Z.x=0;Z.y=0;apply()}else zoomAt({x:W/2,y:H/2},m==="in"?1.3:1/1.3)})}
