"use strict";
// qBittorrent (0.6.6): the addon's own screen, used on the Addons page and in its floating
// window. Pick a torrent to see the tabs of qBittorrent's Web UI (General, Trackers, Peers,
// Content, HTTP sources). The floating window can be moved, resized, and docked as a small
// panel in the bottom-right corner that lists only what is downloading.

// a donut chart: parts [{v, color, label}]
function pieSVG(parts,size,center){const tot=parts.reduce((a,p)=>a+Math.max(0,p.v||0),0)||1,r=size/2-6,C=2*Math.PI*r;let off=0;
 return `<svg width="${size}" height="${size}" viewBox="0 0 ${size} ${size}" role="img" aria-label="${esc(parts.map(p=>p.label+" "+Math.round(100*(p.v||0)/tot)+"%").join(", "))}"><circle cx="${size/2}" cy="${size/2}" r="${r}" fill="none" stroke="var(--line)" stroke-width="10"/>
 ${parts.map(p=>{const l=C*Math.max(0,p.v||0)/tot,s=`<circle cx="${size/2}" cy="${size/2}" r="${r}" fill="none" stroke="${p.color}" stroke-width="10" stroke-dasharray="${l} ${C-l}" stroke-dashoffset="${-off}" transform="rotate(-90 ${size/2} ${size/2})"><title>${esc(p.label)}</title></circle>`;off+=l;return s}).join("")}
 ${center?`<text x="50%" y="50%" text-anchor="middle" dominant-baseline="central" font-size="${size/7}" font-weight="700" fill="currentColor">${esc(center)}</text>`:""}</svg>`}
const PIE=["var(--accent)","#e0a33a","#59b36b","#c0607d","#6f86d6","#3fb3b0","#b07cd8","#d4805a","#8aa04d","#7c8a99"];

const QB={sel:{},tab:{},detail:{},sort:{}};
const qbEta=s=>s>=8640000||s<0?"∞":dur(s);
const qbPct=p=>(Math.round((p||0)*1000)/10)+"%";
function qbFree(v){const r=v.raw||{},free=r.free||0,tot=r.diskTotal||0;
 if(tot>free)return `<div class="row nowrap" style="gap:10px;align-items:center">${pieSVG([{v:tot-free,color:"var(--accent)",label:"Used"},{v:free,color:"var(--line)",label:"Free"}],76,Math.round(100*free/tot)+"%")}<div class="col" style="gap:0"><span class="lbl">Free space</span><b>${bytes(free)}</b><span class="xs muted">of ${bytes(tot)} · ${bytes(tot-free)} used</span></div></div>`;
 return `<div class="row nowrap" style="gap:10px;align-items:center">${pieSVG([{v:1,color:"var(--accent)",label:"Free"}],76,"")}<div class="col" style="gap:0"><span class="lbl">Free space</span><b>${bytes(free)}</b><span class="xs muted" title="qBittorrent runs on another computer, so the disk's total size is not known">disk size unknown</span></div></div>`}

// the whole screen into el; c is the addon record, v its view
function qbitView(el,c,v){S.cview={c,v};const id=c.id,ctl=can("connectors.control",c.host),r=v.raw||{},items=v.items||[];
 const sel=QB.sel[id]&&items.find(i=>i.id===QB.sel[id]);if(QB.sel[id]&&!sel)QB.sel[id]="";
 const cnt=k=>items.filter(i=>i.state===k).length;
 const so=QB.sort[id]||"progress";const sorted=items.slice().sort((a,b)=>so==="name"?String(a.cells.name).localeCompare(b.cells.name):so==="size"?b.raw.size-a.raw.size:so==="down"?b.raw.dl-a.raw.dl:a.raw.progress-b.raw.progress);
 if(!el.querySelector(".qbw")){el.innerHTML=`<div class="qbw col" style="gap:12px"><div class="qbhead"></div><div class="qbacts row"></div><div class="qblist scroll"></div><div class="qbdet"></div></div>`;
  el.addEventListener("click",e=>{const tr=e.target.closest("[data-qbsel]");if(tr&&!e.target.closest("button")){QB.sel[id]=QB.sel[id]===tr.dataset.qbsel?"":tr.dataset.qbsel;QB.tab[id]=QB.tab[id]||"general";qbitView(el,c,S.cview.v);qbDetail(el,c)}
   const tb=e.target.closest("[data-qbtab]");if(tb){QB.tab[id]=tb.dataset.qbtab;qbDetail(el,c)}
   const sh=e.target.closest("[data-qbsort]");if(sh){QB.sort[id]=sh.dataset.qbsort;qbitView(el,c,S.cview.v)}
   const fp=e.target.closest("[data-qbprio]");if(fp)qbPrio(el,c,fp)})}
 el.querySelector(".qbhead").innerHTML=`<div class="row between" style="align-items:center;gap:14px"><div class="grid" style="flex:1;grid-template-columns:repeat(auto-fill,minmax(120px,1fr))">
   <div class="tile"><span class="lbl">Down</span><b>${rate(r.dl||0)}</b></div><div class="tile"><span class="lbl">Up</span><b>${rate(r.ul||0)}</b></div>
   <div class="tile"><span class="lbl">Downloading</span><b>${cnt("Downloading")}</b></div><div class="tile"><span class="lbl">Seeding</span><b>${cnt("Seeding")}</b></div>
   <div class="tile"><span class="lbl">Alternative speed</span><b>${r.altSpeed?"On":"Off"}</b></div></div>${qbFree(v)}</div>`;
 el.querySelector(".qbacts").innerHTML=ctl?(v.actions||[]).map(a=>`<button class="btn sm ${a.id==="add"?"pri":""}" data-act="connAct" data-arg="${esc(a.id)}">${esc(a.label)}</button>`).join(""):"";
 const th=(k,l)=>`<th style="cursor:pointer" data-qbsort="${k}">${l}${so===k?" ▾":""}</th>`;
 el.querySelector(".qblist").innerHTML=`<table class="small"><thead><tr>${th("name","Name")}${th("size","Size")}${th("progress","Progress")}<th>State</th>${th("down","Down")}<th>Up</th><th>ETA</th><th>Ratio</th><th></th></tr></thead><tbody>
  ${sorted.map(i=>{const x=i.raw;return `<tr data-qbsel="${esc(i.id)}" style="cursor:pointer;${i.id===QB.sel[id]?"background:var(--raised);outline:2px solid var(--accent);outline-offset:-2px":""}"><td class="ell" style="max-width:320px" title="${esc(i.cells.name)}">${esc(i.cells.name)}</td><td>${bytes(x.size)}</td>
   <td style="min-width:110px"><div class="col" style="gap:2px"><span class="xs">${qbPct(x.progress)}</span>${barHTML(100*x.progress,100,101)}</div></td><td><span class="pill ${i.state==="Error"?"crit":i.state==="Downloading"?"acc":i.state==="Seeding"?"good":""}">${esc(i.state)}</span></td>
   <td>${rate(x.dl)}</td><td>${rate(x.ul)}</td><td>${x.progress>=1?"–":qbEta(x.eta)}</td><td>${(x.ratio||0).toFixed(2)}</td>
   <td class="r" style="white-space:nowrap">${ctl?`<button class="btn sm" data-act="connItem" data-arg="${i.state==="Paused"?"resume":"pause"}" data-item="${esc(i.id)}">${i.state==="Paused"?"Resume":"Pause"}</button> <button class="btn sm ghost" data-act="connItemMore" data-item="${esc(i.id)}" aria-label="More">⋯</button>`:""}</td></tr>`}).join("")||'<tr><td colspan="9" class="empty">No torrents</td></tr>'}</tbody></table>`;
 if(!QB.sel[id])el.querySelector(".qbdet").innerHTML='<p class="xs muted">Select a torrent for its details: General, Trackers, Peers, Content and HTTP sources.</p>'}

const QBTABS=[["general","General"],["trackers","Trackers"],["peers","Peers"],["content","Content"],["http","HTTP sources"]];
async function qbDetail(el,c){const id=c.id,h=QB.sel[id],box=el.querySelector(".qbdet");if(!box)return;if(!h){box.innerHTML="";return}
 const tab=QB.tab[id]||"general",it=((S.cview&&S.cview.v.items)||[]).find(i=>i.id===h)||{cells:{}};
 const tabs=`<div class="tabs" role="tablist">${QBTABS.map(t=>`<button role="tab" aria-selected="${t[0]===tab}" data-qbtab="${t[0]}">${t[1]}</button>`).join("")}</div>`;
 if(!box.querySelector(".qbtabs")||box.dataset.h!==h)box.innerHTML=`<section class="card" style="padding:12px"><div class="row between"><b class="ell">${esc(it.cells.name||h)}</b><span class="xs muted mono">${esc(h.slice(0,16))}…</span></div><div class="qbtabs"></div><div class="qbtab scroll" style="max-height:44vh"><p class="small muted"><span class="spin"></span> Loading…</p></div></section>`;
 box.dataset.h=h;box.querySelector(".qbtabs").innerHTML=tabs;
 let d;try{d=(await api(`/api/connector/detail?id=${encodeURIComponent(id)}&item=${encodeURIComponent(h)}&tab=${tab}`,undefined,undefined,c.host)).data}catch(e){box.querySelector(".qbtab").innerHTML=`<p class="small warn">${esc(e.message)}</p>`;return}
 if(QB.sel[id]!==h||(QB.tab[id]||"general")!==tab)return;
 const T=box.querySelector(".qbtab"),kv=l=>`<dl class="kv">${l.filter(x=>x[1]!==undefined&&x[1]!==null&&x[1]!=="").map(([k,v])=>`<dt>${esc(k)}</dt><dd>${v}</dd>`).join("")}</dl>`,tsx=t=>t>0?when(t):"–";
 switch(tab){
  case"general":{const g=d||{};T.innerHTML=`<div class="cols2" style="display:grid;grid-template-columns:1fr 1fr;gap:12px">${kv([["Time active",dur(g.time_elapsed||0)],["ETA",qbEta(g.eta)],["Connections",`${g.nb_connections} (${g.nb_connections_limit} max)`],["Downloaded",`${bytes(g.total_downloaded)} (${bytes(g.total_downloaded_session)} this session)`],["Uploaded",`${bytes(g.total_uploaded)} (${bytes(g.total_uploaded_session)} this session)`],["Seeds",`${g.seeds} (${g.seeds_total} total)`],["Peers",`${g.peers} (${g.peers_total} total)`],["Wasted",bytes(g.total_wasted)],["Share ratio",(g.share_ratio||0).toFixed(2)],["Reannounce in",dur(g.reannounce||0)],["Last seen complete",tsx(g.last_seen)]])}
   ${kv([["Download speed",`${rate(g.dl_speed)} (${rate(g.dl_speed_avg)} average)`],["Upload speed",`${rate(g.up_speed)} (${rate(g.up_speed_avg)} average)`],["Download limit",g.dl_limit>0?rate(g.dl_limit):"none"],["Upload limit",g.up_limit>0?rate(g.up_limit):"none"],["Total size",bytes(g.total_size)],["Pieces",`${g.pieces_num} × ${bytes(g.piece_size)} (have ${g.pieces_have})`],["Added on",tsx(g.addition_date)],["Completed on",tsx(g.completion_date)],["Created by",esc(g.created_by||"")],["Created on",tsx(g.creation_date)],["Save path",`<span class="mono">${esc(g.save_path||"")}</span>`],["Comment",esc(g.comment||"")]])}</div>`;break}
  case"trackers":T.innerHTML=`<table class="small"><thead><tr><th>URL</th><th>Status</th><th>Peers</th><th>Seeds</th><th>Leeches</th><th>Message</th>${can("connectors.control",c.host)?"<th></th>":""}</tr></thead><tbody>${(d||[]).map(t=>`<tr><td class="mono" style="word-break:break-all">${esc(t.url)}</td><td>${esc(["Disabled","Not contacted","Working","Updating","Not working"][t.status]||t.status)}</td><td>${t.num_peers<0?"–":t.num_peers}</td><td>${t.num_seeds<0?"–":t.num_seeds}</td><td>${t.num_leeches<0?"–":t.num_leeches}</td><td>${esc(t.msg||"")}</td>${can("connectors.control",c.host)?`<td>${/^\*\*/.test(t.url)?"":`<button class="btn sm ghost" data-act="qbTracker" data-arg="${esc(t.url)}" data-cid="${esc(id)}">Remove</button>`}</td>`:""}</tr>`).join("")}</tbody></table>${can("connectors.control",c.host)?`<button class="btn sm" data-act="qbTrackerAdd" data-cid="${esc(id)}" style="margin-top:8px">${svg("plus",14)}Add trackers</button>`:""}`;break;
  case"peers":T.innerHTML=(d||[]).length?`<table class="small"><thead><tr><th>Address</th><th>Country</th><th>Client</th><th>Flags</th><th>Connection</th><th>Progress</th><th>Down</th><th>Up</th><th>Downloaded</th><th>Uploaded</th><th>Relevance</th></tr></thead><tbody>${d.map(p=>`<tr><td class="mono">${esc(p.addr)}</td><td>${esc(p.country||"")}</td><td>${esc(p.client||"")}</td><td class="mono" title="${esc(p.flags_desc||"")}">${esc(p.flags||"")}</td><td>${esc(p.connection||"")}</td><td>${qbPct(p.progress)}</td><td>${rate(p.dl_speed||0)}</td><td>${rate(p.up_speed||0)}</td><td>${bytes(p.downloaded||0)}</td><td>${bytes(p.uploaded||0)}</td><td>${qbPct(p.relevance)}</td></tr>`).join("")}</tbody></table>`:'<p class="small muted">No peers connected right now.</p>';break;
  case"content":{const pr={0:"Do not download",1:"Normal",6:"High",7:"Maximum"},ctl=can("connectors.control",c.host);
   T.innerHTML=`<table class="small"><thead><tr><th>Name</th><th>Size</th><th>Progress</th><th>Priority</th><th>Remaining</th><th>Availability</th></tr></thead><tbody>${(d||[]).map((f,i)=>`<tr><td class="ell" style="max-width:360px" title="${esc(f.name)}">${esc(f.name)}</td><td>${bytes(f.size)}</td><td style="min-width:100px"><span class="xs">${qbPct(f.progress)}</span>${barHTML(100*f.progress,100,101)}</td>
    <td>${ctl?`<select data-qbprio="${f.index!=null?f.index:i}" data-cid="${esc(id)}">${Object.entries(pr).map(([k,l])=>`<option value="${k}" ${+k===f.priority?"selected":""}>${l}</option>`).join("")}</select>`:esc(pr[f.priority]||f.priority)}</td><td>${bytes(f.size*(1-f.progress))}</td><td>${f.availability<0?"–":(f.availability||0).toFixed(2)}</td></tr>`).join("")}</tbody></table>`;
   T.querySelectorAll("[data-qbprio]").forEach(s=>s.onchange=()=>qbPrio(el,c,s));break}
  case"http":T.innerHTML=(d||[]).length?(d||[]).map(w=>`<p class="small mono" style="word-break:break-all">${esc(w.url)}</p>`).join(""):'<p class="small muted">No HTTP sources (web seeds).</p>';break}}
async function qbPrio(el,c,s){if(s.tagName!=="SELECT")return;try{await api("/api/connector/action","POST",{id:c.id,action:"filePrio",items:[QB.sel[c.id]],args:{ids:s.dataset.qbprio,priority:s.value}},c.host);toast("Priority changed")}catch(e){toast(e.message)}}
ACT.qbTracker=async(a,b)=>{const c=S.cview.c;if(!await confirmDo(`Remove the tracker <span class="mono">${esc(a)}</span>?`,"Remove",true))return;await api("/api/connector/action","POST",{id:c.id,action:"removeTracker",items:[QB.sel[c.id]],args:{url:a}},c.host);toast("Removed")};
ACT.qbTrackerAdd=async()=>{const c=S.cview.c;const r=await dialog({title:"Add trackers",fields:[{key:"urls",label:"Tracker URLs, one per line",type:"textarea",wide:true}],ok:"Add"});if(!r||!r.urls.trim())return;await api("/api/connector/action","POST",{id:c.id,action:"addTrackers",items:[QB.sel[c.id]],args:{urls:r.urls.trim()}},c.host);toast("Added")};

// ---------- the floating window and the dock ----------
// A plain panel, not a modal dialog: the page underneath stays usable.
const AW={};
function awTitle(c){const h=nodeById(c.host);return `${c.name} · addon on ${h?h.name:c.hostName||"the relay holder"}`}
function openAddonWindow(c,mode){closeAddonWindow(c.id,true);let st={};try{st=JSON.parse(localStorage.getItem("at_aw_"+c.id)||"{}")}catch(e){}
 const w=document.createElement("div");w.className="awin";w.setAttribute("role","dialog");w.setAttribute("aria-label",awTitle(c));
 Object.assign(w.style,{left:(st.x!=null?st.x:Math.max(16,innerWidth/2-450))+"px",top:(st.y!=null?st.y:80)+"px",width:(st.w||900)+"px",height:(st.h||Math.min(640,innerHeight-120))+"px"});
 w.innerHTML=`<header class="awh"><span class="awt">${svg("connectors",16)}<b>${esc(awTitle(c))}</b></span><span class="row nowrap" style="gap:4px"><button class="btn sm ghost" data-aw="dock" title="Dock: only what is downloading, in the corner">Dock</button><button class="btn sm ghost" data-aw="page" title="Open on the Addons page">Open page</button><button class="btn icon ghost sm" data-aw="close" aria-label="Close">${svg("x",16)}</button></span></header><div class="awb"><p class="empty">Loading…</p></div>`;
 document.body.appendChild(w);const rec=AW[c.id]={w,c,mode:"win",t:0};
 const save=()=>{try{localStorage.setItem("at_aw_"+c.id,JSON.stringify({x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight}))}catch(e){}};
 // move by the title bar
 w.querySelector(".awh").addEventListener("pointerdown",e=>{if(e.target.closest("button"))return;e.preventDefault();const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;w.classList.add("moving");
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);w.classList.remove("moving");save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 new ResizeObserver(()=>{clearTimeout(rec.rs);rec.rs=setTimeout(save,400)}).observe(w);
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>x.style.zIndex=40);w.style.zIndex=41});
 w.querySelector("[data-aw=close]").onclick=()=>closeAddonWindow(c.id);
 w.querySelector("[data-aw=page]").onclick=()=>{closeAddonWindow(c.id);go("connectors/"+c.id)};
 w.querySelector("[data-aw=dock]").onclick=()=>openAddonDock(c);
 const tick=async()=>{if(!AW[c.id]||AW[c.id].w!==w)return;const body=w.querySelector(".awb"),h=nodeById(c.host);
  if(h&&!h.online){body.innerHTML=`<div class="banner warn"><span class="grow">${esc(h.name)} runs ${esc(c.name)} and is asleep.</span>${can("power.wake",h.id)?`<button class="btn pri sm" data-act="wake" data-arg="${h.id}">${svg("bolt",16)}Wake ${esc(h.name)}</button>`:""}</div>`;return}
  try{const v=await api("/api/connector?id="+c.id,undefined,undefined,c.host);if(c.type==="qbittorrent"&&v.status==="connected"&&v.raw){qbitView(body,c,v);if(QB.sel[c.id])qbDetail(body,c)}else{drawConn(c,v,body);const cb=body.querySelector(".row[style*=border-top]");if(cb)cb.remove()}}
  catch(e){body.innerHTML=`<p class="warn">${esc(e.message)}</p>`}};
 tick();rec.t=setInterval(tick,5000);try{localStorage.setItem("at_awmode_"+c.id,"win")}catch(e){}}
function closeAddonWindow(id,keep){const r=AW[id];if(r){clearInterval(r.t);r.w.remove();delete AW[id]}if(!keep)try{localStorage.removeItem("at_awmode_"+id)}catch(e){}}
// the dock: a small panel in the bottom-right corner, only the active downloads
function openAddonDock(c){closeAddonWindow(c.id,true);const w=document.createElement("div");w.className="adock";w.setAttribute("role","status");w.setAttribute("aria-label",awTitle(c));
 w.innerHTML=`<header class="awh"><span class="awt">${svg("download",14)}<b>${esc(c.name)}</b><span class="xs muted ell">· ${esc((nodeById(c.host)||{}).name||c.hostName||"")}</span></span><span class="row nowrap" style="gap:2px"><button class="btn icon ghost sm" data-aw="expand" title="Open the full window" aria-label="Open the full window">${svg("chevup",16)}</button><button class="btn icon ghost sm" data-aw="close" aria-label="Close">${svg("x",14)}</button></span></header><div class="awb"><p class="xs muted">Loading…</p></div>`;
 let dk=document.getElementById("adocks");if(!dk){dk=document.createElement("div");dk.id="adocks";document.body.appendChild(dk)}dk.appendChild(w);const rec=AW[c.id]={w,c,mode:"dock",t:0};
 w.querySelector("[data-aw=close]").onclick=()=>closeAddonWindow(c.id);w.querySelector("[data-aw=expand]").onclick=()=>openAddonWindow(c);
 const tick=async()=>{if(!AW[c.id]||AW[c.id].w!==w)return;const b=w.querySelector(".awb");
  try{const v=await api("/api/connector?id="+c.id,undefined,undefined,c.host);if(v.status!=="connected"){b.innerHTML=`<p class="xs warn">${esc(v.error||cap(v.status))}</p>`;return}
   const all=v.items||[],dl=all.filter(i=>i.state==="Downloading"),seed=all.filter(i=>i.state==="Seeding").length;
   b.innerHTML=dl.length?`<p class="xs muted">↓ ${rate((v.raw||{}).dl||0)} · ↑ ${rate((v.raw||{}).ul||0)}</p>`+dl.map(i=>`<div class="col" style="gap:2px;padding:4px 0"><div class="row between nowrap small"><span class="ell" title="${esc(i.cells.name)}">${esc(i.cells.name)}</span><span class="xs">${qbPct(i.raw.progress)}</span></div>${barHTML(100*i.raw.progress,100,101)}<span class="xs muted">${rate(i.raw.dl)} · ${qbEta(i.raw.eta)} left</span></div>`).join("")
    :`<div class="row nowrap" style="gap:8px;padding:6px 0"><span class="good">${svg("check",18)}</span><div><b class="small">${all.length?"All downloads are done":"Nothing is downloading"}</b><p class="xs muted">${seed?"Now seeding "+seed+" torrent"+(seed>1?"s":""):"Idle"}</p></div></div>`}
  catch(e){b.innerHTML=`<p class="xs warn">${esc(e.message)}</p>`}};
 tick();rec.t=setInterval(tick,4000);try{localStorage.setItem("at_awmode_"+c.id,"dock")}catch(e){}}
// windows and docks come back after a reload
async function restoreAddonWindows(){if(!canAny("connectors.view"))return;let l=[];try{l=Object.keys(localStorage).filter(k=>k.startsWith("at_awmode_"))}catch(e){return}if(!l.length)return;
 if(!S.conns2||!S.conns2.connectors){try{S.conns2=await api("/api/connectors");S.conns2.t=Date.now()}catch(e){return}}
 l.forEach(k=>{const id=k.slice(10),c=(S.conns2.connectors||[]).find(x=>x.id===id);if(!c){try{localStorage.removeItem(k)}catch(e){}return}if(AW[id])return;localStorage.getItem(k)==="dock"?openAddonDock(c):openAddonWindow(c)})}
