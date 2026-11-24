"use strict";
// Network map (0.6.3): devices at home and away, the home router, the internet and the links
// between them. A link with a problem is coloured and can be clicked for what is wrong and how to
// fix it. Choosing who asks and who answers draws the route a request takes.
const MAP={data:null,from:"",to:"",sel:null};
VIEWS.map=async V=>{
 V.innerHTML=head("Network map","How your devices reach each other and the internet")+`<section class="card"><div class="row end" id="mapctl"></div><div id="mapsvg" style="overflow-x:auto"><p class="empty">Loading…</p></div><div id="mapinfo" class="col" style="gap:8px"></div></section>`;
 await mapLoad();every(15000,async()=>{if(S.view==="map")await mapLoad(true)})};
async function mapLoad(quiet){let q="";if(MAP.from&&MAP.to)q=`?from=${encodeURIComponent(MAP.from)}&to=${encodeURIComponent(MAP.to)}`;
 try{MAP.data=await api("/api/netmap"+q)}catch(e){if(!quiet)$("#mapsvg").innerHTML=`<p class="crit small">${esc(e.message)}</p>`;return}mapDraw()}
function mapDraw(){const d=MAP.data;if(!d||$("#mapsvg")===NOWHERE)return;
 const pick=d.nodes.filter(n=>n.kind!=="internet"&&n.kind!=="gateway");
 const opt=sel=>`<option value="">—</option>`+pick.map(n=>`<option value="${esc(n.id)}" ${n.id===sel?"selected":""}>${esc(n.name.split(" (")[0])}</option>`).join("");
 $("#mapctl").innerHTML=`<label class="f">Request from<select id="mfrom">${opt(MAP.from)}</select></label><label class="f">To<select id="mto">${opt(MAP.to)}</select></label><button class="btn" type="button" id="mclear">Clear</button>`;
 $("#mfrom").onchange=e=>{MAP.from=e.target.value;mapLoad()};$("#mto").onchange=e=>{MAP.to=e.target.value;mapLoad()};
 $("#mclear").onclick=()=>{MAP.from=MAP.to="";MAP.sel=null;mapLoad()};
 // layout: away on top, then the internet, the home router, and the home devices in rows
 const W=Math.max(640,Math.min(1100,($("#mapsvg").clientWidth||900))),pos={};
 const away=d.nodes.filter(n=>n.group==="away"),home=d.nodes.filter(n=>n.group==="home"&&n.kind!=="gateway");
 const row=(l,y)=>l.forEach((n,i)=>pos[n.id]={x:W*(i+1)/(l.length+1),y});
 row(away,60);pos.internet={x:W/2,y:170};pos.gateway={x:W/2,y:275};
 const per=6;for(let r=0;r*per<home.length;r++)row(home.slice(r*per,r*per+per),390+r*110);
 const H=390+Math.ceil(Math.max(home.length,1)/per)*110;
 const col={ok:"var(--good)",warn:"var(--warn)",bad:"var(--crit)",off:"var(--line)"};
 const route=d.route&&d.route.path||[],onRoute=(a,b)=>{for(let i=0;i+1<route.length;i++){if((route[i]===a&&route[i+1]===b)||(route[i]===b&&route[i+1]===a))return true}return false};
 const lines=d.links.map((l,i)=>{const a=pos[l.from],b=pos[l.to];if(!a||!b)return"";const hot=onRoute(l.from,l.to),mx=(a.x+b.x)/2,my=(a.y+b.y)/2;
  return `<g class="mlink" data-li="${i}" style="cursor:${l.issue?"pointer":"default"}"><line x1="${a.x}" y1="${a.y}" x2="${b.x}" y2="${b.y}" stroke="${hot?"var(--accent)":col[l.state]||col.ok}" stroke-width="${hot?5:2}" ${l.state==="off"?'stroke-dasharray="5 5"':""}/>
  <line x1="${a.x}" y1="${a.y}" x2="${b.x}" y2="${b.y}" stroke="transparent" stroke-width="16"/>${l.label&&l.kind==="port"?`<text x="${a.x+(b.x-a.x)*.62+8}" y="${a.y+(b.y-a.y)*.62}" font-size="10" text-anchor="start" fill="currentColor" opacity=".7">${esc(l.label)}</text>`:""}
  ${l.issue?`<circle cx="${mx}" cy="${my}" r="8" fill="${col[l.state]}"/><text x="${mx}" y="${my+4}" font-size="11" text-anchor="middle" fill="#fff" font-weight="700">!</text>`:""}</g>`}).join("");
 // route steps between devices not linked directly (through the internet or the relay)
 let extra="";for(let i=0;i+1<route.length;i++){const a=route[i],b=route[i+1];if(d.links.some(l=>(l.from===a&&l.to===b)||(l.from===b&&l.to===a)))continue;const p=pos[a],q=pos[b];if(p&&q)extra+=`<line x1="${p.x}" y1="${p.y}" x2="${q.x}" y2="${q.y}" stroke="var(--accent)" stroke-width="5" stroke-dasharray="8 4"/>`}
 const icon={internet:"globe",gateway:"hub",agent:"nas",laptop:"pc",phone:"phone",node:"pc"};
 const nodes=d.nodes.map(n=>{const p=pos[n.id];if(!p)return"";const iss=(n.issues||[]).length;const hot=route.includes(n.id);
  return `<g class="mnode" data-ni="${esc(n.id)}" style="cursor:pointer"><circle cx="${p.x}" cy="${p.y}" r="24" fill="var(--surface)" stroke="${hot?"var(--accent)":iss?"var(--warn)":n.online?"var(--good)":"var(--line)"}" stroke-width="${hot?4:2}"/>
  <svg x="${p.x-11}" y="${p.y-11}" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" opacity="${n.online||n.seen?1:.45}">${IC[icon[n.kind]||"pc"]||""}</svg>
  <text x="${p.x}" y="${p.y+40}" font-size="12" text-anchor="middle" fill="currentColor" font-weight="600">${esc(n.name.split(" (")[0].slice(0,22))}</text>
  <text x="${p.x}" y="${p.y+54}" font-size="10" text-anchor="middle" fill="currentColor" opacity=".6">${esc(n.addr||(n.relay?"relay holder":""))}${n.relay&&n.addr?" · relay":""}</text>
  ${iss?`<circle cx="${p.x+18}" cy="${p.y-18}" r="8" fill="var(--warn)"/><text x="${p.x+18}" y="${p.y-14}" font-size="11" text-anchor="middle" fill="#fff" font-weight="700">!</text>`:""}</g>`}).join("");
 const boxes=`<rect x="8" y="12" width="${W-16}" height="100" rx="14" fill="none" stroke="var(--line)" stroke-dasharray="4 4"/><text x="20" y="30" font-size="11" fill="currentColor" opacity=".6" letter-spacing="1">AWAY</text>
  <rect x="8" y="${pos.gateway.y-35}" width="${W-16}" height="${H-pos.gateway.y+40}" rx="14" fill="none" stroke="var(--line)"/><text x="20" y="${pos.gateway.y-17}" font-size="11" fill="currentColor" opacity=".6" letter-spacing="1">AT HOME</text>`;
 $("#mapsvg").innerHTML=`<svg viewBox="0 0 ${W} ${H+20}" width="100%" style="min-width:600px;max-height:75vh" role="img" aria-label="Network map">${boxes}${lines}${extra}${nodes}</svg>`;
 $("#mapsvg").querySelectorAll(".mlink").forEach(g=>g.onclick=()=>{MAP.sel={link:+g.dataset.li};mapInfo()});
 $("#mapsvg").querySelectorAll(".mnode").forEach(g=>g.onclick=()=>{MAP.sel={node:g.dataset.ni};mapInfo()});
 mapInfo()}
function mapInfo(){const d=MAP.data,el=$("#mapinfo");if(!d||el===NOWHERE)return;let h="";
 if(d.route&&d.route.steps){h+=`<h3>Route</h3><ol class="small">${d.route.steps.map(s=>`<li class="${s.state==="bad"?"crit":s.state==="warn"?"warn":""}">${esc(s.text)}${s.fix?`<br><span class="muted">Fix: ${esc(s.fix)}</span>`:""}</li>`).join("")}</ol>`}
 if(MAP.sel&&MAP.sel.link!==undefined){const l=d.links[MAP.sel.link];h+=l.issue?`<div class="banner ${l.state==="bad"?"crit":"warn"}"><span class="grow small"><b>${esc(l.issue)}</b>${l.fix?"<br>"+esc(l.fix):""}</span></div>`:`<p class="small good">This link works (${esc(l.label||l.kind)}).</p>`}
 if(MAP.sel&&MAP.sel.node){const n=d.nodes.find(x=>x.id===MAP.sel.node);if(n){h+=`<div class="card"><b>${esc(n.name)}</b><p class="small muted">${n.group==="home"?"At home":n.group==="away"?"Away":""}${n.addr?" · "+esc(n.addr):""}${n.online?" · online":n.seen?" · on, but not answering":" · asleep or offline"}</p>${(n.issues||[]).map(x=>`<p class="small warn">${esc(x)}</p>`).join("")||'<p class="small good">No problems.</p>'}
  ${n.kind!=="internet"&&n.kind!=="gateway"&&n.kind!=="phone"?`<button class="btn sm" data-act="nodeDiag" data-arg="${esc(n.id)}">Check connection</button>`:""}</div>`}}
 // every problem on the map, so none is missed
 const all=[].concat(...d.nodes.map(n=>(n.issues||[]).map(x=>[n.name,x])),d.links.filter(l=>l.issue).map(l=>[(d.nodes.find(n=>n.id===l.from)||{}).name+" → "+(d.nodes.find(n=>n.id===l.to)||{}).name,l.issue+(l.fix?" "+l.fix:"")]));
 h+=all.length?`<h3>Problems (${all.length})</h3>${all.map(([w,x])=>`<p class="small"><b>${esc(w)}:</b> ${esc(x)}</p>`).join("")}`:'<p class="small good">No problems found.</p>';
 el.innerHTML=h}
