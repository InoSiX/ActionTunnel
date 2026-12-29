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

// 0.7.8: every drive of the device that hosts the addon, each a ring with its letter, % full
// and used of total. The host's metrics are asked at most every 30 s, only while this is shown.
function driveSVG(d,size){const used=d.total-d.free,p=d.total?used/d.total:0,r=size/2-7,C=2*Math.PI*r,l=C*p;
 const col=p>0.95?"var(--crit)":p>0.85?"var(--warn)":"var(--accent)",nm=String(d.name||"").replace(/\\$/,"").slice(0,12),cx=size/2;
 return `<svg width="${size}" height="${size}" viewBox="0 0 ${size} ${size}" role="img" aria-label="${esc(nm)}: ${Math.round(100*p)}% full, ${esc(bytes(used))} of ${esc(bytes(d.total))}"><title>${esc(nm+(d.label?" "+d.label:""))}: ${bytes(d.free)} free</title>
 <circle cx="${cx}" cy="${cx}" r="${r}" fill="none" stroke="var(--line)" stroke-width="9"/><circle cx="${cx}" cy="${cx}" r="${r}" fill="none" stroke="${col}" stroke-width="9" stroke-linecap="round" stroke-dasharray="${l} ${C-l}" transform="rotate(-90 ${cx} ${cx})"/>
 <text x="50%" y="${cx-22}" text-anchor="middle" font-size="13" font-weight="700" fill="currentColor">${esc(nm)}</text>
 <text x="50%" y="${cx+1}" text-anchor="middle" font-size="17" font-weight="700" fill="${col}">${Math.round(100*p)}%</text>
 <text x="50%" y="${cx+18}" text-anchor="middle" font-size="10.5" fill="currentColor">${esc(bytes(used))}</text>
 <text x="50%" y="${cx+31}" text-anchor="middle" font-size="10" fill="var(--muted)">of ${esc(bytes(d.total))}</text></svg>`}
// Only volumes are places to save to: where the host has /volumeN folders (a Synology NAS,
// with its USB and eSATA volumes) the system's own disks are left out; boot partitions always are.
function qbVolumes(l){const d=l.filter(x=>x.total>0&&!/^\/boot(\/|$)/.test(x.name)),v=d.filter(x=>/^\/volume(USB|SATA)?\d/.test(x.name));return v.length?v:d}
const QBD={};
function qbDrives(c,el){const h=c.host,x=QBD[h];
 if((!x||Date.now()-x.t>30000)&&!(x&&x.busy)){QBD[h]=Object.assign(x||{disks:[]},{busy:true});
  api("/api/metrics",undefined,undefined,h).then(m=>{QBD[h]={t:Date.now(),disks:qbVolumes((m&&m.disks)||[])};const b=el&&el.querySelector(".qbdisks");if(b)b.innerHTML=qbDisksHTML(c)}).catch(()=>{QBD[h]={t:Date.now(),disks:[]}})}
 return QBD[h]&&QBD[h].disks||[]}
function qbDisksHTML(c,v){const l=(QBD[c.host]&&QBD[c.host].disks)||[];
 return l.length?`<div class="row" style="gap:8px;flex-wrap:wrap;justify-content:flex-end">${l.map(d=>driveSVG(d,116)).join("")}</div>`:(v?qbFree(v):"")}

// the whole screen into el; c is the addon record, v its view
function qbitView(el,c,v){S.cview={c,v};const id=c.id,ctl=can("connectors.control",c.host),r=v.raw||{},items=v.items||[];
 const sel=QB.sel[id]&&items.find(i=>i.id===QB.sel[id]);if(QB.sel[id]&&!sel)QB.sel[id]="";
 const cnt=k=>items.filter(i=>i.state===k).length;
 const so=QB.sort[id]||"progress";const sorted=items.slice().sort((a,b)=>so==="name"?String(a.cells.name).localeCompare(b.cells.name):so==="size"?b.raw.size-a.raw.size:so==="down"?b.raw.dl-a.raw.dl:a.raw.progress-b.raw.progress);
 if(!el.querySelector(".qbw")){el.innerHTML=`<div class="qbw col" style="gap:12px"><div class="qbhead"></div><div class="qbacts row"></div><div class="qblist scroll"></div><div class="qbdet"></div></div>`;
  el.addEventListener("click",e=>{const tr=e.target.closest("[data-qbsel]");if(tr&&!e.target.closest("button,select")){QB.sel[id]=QB.sel[id]===tr.dataset.qbsel?"":tr.dataset.qbsel;QB.tab[id]=QB.tab[id]||"general";qbitView(el,c,S.cview.v);qbDetail(el,c)}
   const tb=e.target.closest("[data-qbtab]");if(tb){QB.tab[id]=tb.dataset.qbtab;qbDetail(el,c)}
   const sh=e.target.closest("[data-qbsort]");if(sh){QB.sort[id]=sh.dataset.qbsort;qbitView(el,c,S.cview.v)}
   const fp=e.target.closest("[data-qbprio]");if(fp)qbPrio(el,c,fp)});
  // 0.7.8: the category of a torrent, changed in its row
  el.addEventListener("change",async e=>{const s=e.target.closest("[data-qbcat]");if(!s)return;s.disabled=true;
   try{await api("/api/connector/action","POST",{id:c.id,action:"category",items:[s.dataset.qbcat],args:{category:s.value}},c.host);toast(s.value?"Category: "+s.value:"Category removed")}catch(er){toast(er.message)}finally{s.disabled=false}})}
 el.querySelector(".qbhead").innerHTML=`<div class="row between" style="align-items:center;gap:14px"><div class="grid" style="flex:1;grid-template-columns:repeat(auto-fill,minmax(120px,1fr))">
   <div class="tile"><span class="lbl">Down</span><b>${rate(r.dl||0)}</b></div><div class="tile"><span class="lbl">Up</span><b>${rate(r.ul||0)}</b></div>
   <div class="tile"><span class="lbl">Downloading</span><b>${cnt("Downloading")}</b></div><div class="tile"><span class="lbl">Seeding</span><b>${cnt("Seeding")}</b></div>
   <div class="tile"><span class="lbl">Alternative speed</span><b>${r.altSpeed?"On":"Off"}</b></div></div><div class="qbdisks">${(qbDrives(c,el),qbDisksHTML(c,v))}</div></div>`;
 el.querySelector(".qbacts").innerHTML=ctl?(v.actions||[]).filter(a=>a.id!=="addFile").map(a=>a.id==="add"?`<button class="btn sm pri" data-act="qbAdd" data-arg="${esc(id)}">${svg("plus",14)}Add torrents</button>`:`<button class="btn sm" data-act="connAct" data-arg="${esc(a.id)}">${esc(a.label)}</button>`).join(""):"";
 const th=(k,l)=>`<th style="cursor:pointer" data-qbsort="${k}">${l}${so===k?" ▾":""}</th>`;
 const ae=document.activeElement;if(!(ae&&ae.matches&&ae.matches(".qbcat")&&el.contains(ae)))el.querySelector(".qblist").innerHTML=`<table class="small"><thead><tr>${th("name","Name")}${th("size","Size")}${th("progress","Progress")}<th>State</th>${th("down","Down")}<th>Up</th><th>ETA</th><th>Ratio</th><th>Category</th><th></th></tr></thead><tbody>
  ${sorted.map(i=>{const x=i.raw;return `<tr data-qbsel="${esc(i.id)}" style="cursor:pointer;${i.id===QB.sel[id]?"background:var(--raised);outline:2px solid var(--accent);outline-offset:-2px":""}"><td class="ell" style="max-width:320px" title="${esc(i.cells.name)}">${esc(i.cells.name)}</td><td>${bytes(x.size)}</td>
   <td style="min-width:110px"><div class="col" style="gap:2px"><span class="xs">${qbPct(x.progress)}</span>${barHTML(100*x.progress,100,101)}</div></td><td><span class="pill ${i.state==="Error"?"crit":i.state==="Downloading"?"acc":i.state==="Seeding"?"good":""}">${esc(i.state)}</span></td>
   <td>${rate(x.dl)}</td><td>${rate(x.ul)}</td><td>${x.progress>=1?"–":qbEta(x.eta)}</td><td>${(x.ratio||0).toFixed(2)}</td>
   <td>${ctl?`<select class="qbcat" data-qbcat="${esc(i.id)}" aria-label="Category" title="Category">${["",...new Set([...(r.categories||[]),x.category||""].filter(Boolean))].map(k=>`<option value="${esc(k)}" ${k===(x.category||"")?"selected":""}>${esc(k||"(none)")}</option>`).join("")}</select>`:esc(x.category||"")}</td>
   <td class="r" style="white-space:nowrap">${ctl?`<button class="btn sm" data-act="connItem" data-arg="${i.state==="Paused"?"resume":"pause"}" data-item="${esc(i.id)}">${i.state==="Paused"?"Resume":"Pause"}</button> <button class="btn sm ghost" data-act="connItemMore" data-item="${esc(i.id)}" aria-label="More">⋯</button>`:""}</td></tr>`}).join("")||'<tr><td colspan="10" class="empty">No torrents</td></tr>'}</tbody></table>`;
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
// 0.7.4: standard window buttons (icons only): pop out, minimise (to the dock), maximise, close
const AWI={min:'<svg width="12" height="12" viewBox="0 0 12 12"><path d="M1 6h10" stroke="currentColor"/></svg>',max:'<svg width="12" height="12" viewBox="0 0 12 12"><rect x="1.5" y="1.5" width="9" height="9" fill="none" stroke="currentColor"/></svg>',restore:'<svg width="12" height="12" viewBox="0 0 12 12"><rect x="1.5" y="3.5" width="7" height="7" fill="none" stroke="currentColor"/><path d="M3.5 3.5v-2h7v7h-2" fill="none" stroke="currentColor"/></svg>',close:'<svg width="12" height="12" viewBox="0 0 12 12"><path d="M1.5 1.5l9 9M10.5 1.5l-9 9" stroke="currentColor"/></svg>'};
function awBtns(win){return `<button class="awbtn" data-aw="pop" title="Pop out into a window of its own" aria-label="Pop out">${svg("popout",14)}</button>${win?`<button class="awbtn" data-aw="min" title="Minimise to the dock" aria-label="Minimise">${AWI.min}</button><button class="awbtn" data-aw="max" title="Maximise" aria-label="Maximise">${AWI.max}</button>`:`<button class="awbtn" data-aw="expand" title="Restore the window" aria-label="Restore">${AWI.restore}</button>`}<button class="awbtn x" data-aw="close" title="Close" aria-label="Close">${AWI.close}</button>`}
function awTitle(c){const h=nodeById(c.host);return `${c.name} · addon on ${h?h.name:c.hostName||"the Cluster Master"}`}
function openAddonWindow(c,mode){closeAddonWindow(c.id,true);let st={};try{st=JSON.parse(localStorage.getItem("at_aw_"+c.id)||"{}")}catch(e){}
 const w=document.createElement("div");w.className="awin";w.setAttribute("role","dialog");w.setAttribute("aria-label",awTitle(c));
 const pos=clampWin(st.x!=null?st.x:Math.max(16,innerWidth/2-450),st.y!=null?st.y:80,st.w||900,st.h||Math.min(640,innerHeight-120));
 Object.assign(w.style,{left:pos.x+"px",top:pos.y+"px",width:pos.w+"px",height:pos.h+"px"});
 w.innerHTML=`<header class="awh"><button class="awbtn awback" data-aw="back" title="Back" aria-label="Back">${svg("back",20)}</button><span class="awt">${addonIcon(c,18)}<b class="ell">${esc(awTitle(c))}</b></span><span class="awctl">${awBtns(true)}</span></header><div class="awb"><p class="empty">Loading…</p></div>`;
 if(st.max)w.classList.add("awmax");
 document.body.appendChild(w);const rec=AW[c.id]={w,c,mode:"win",t:0};
 const save=()=>{try{{const m=w.classList.contains("awmax"),o=m?(JSON.parse(localStorage.getItem("at_aw_"+c.id)||"{}")):{x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight};o.max=m;localStorage.setItem("at_aw_"+c.id,JSON.stringify(o))}}catch(e){}};
 // move by the title bar
 const hd=w.querySelector(".awh");
 hd.addEventListener("pointerdown",e=>{if(e.target.closest("button")||e.button>0)return;e.preventDefault();
  if(w.classList.contains("awmax")){const fx=(e.clientX)/innerWidth;w.classList.remove("awmax");w.style.left=Math.max(0,e.clientX-w.offsetWidth*fx)+"px";w.style.top="0px";save()}
  const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;w.classList.add("moving");try{hd.setPointerCapture(e.pointerId)}catch(_){}
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);w.classList.remove("moving");save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 new ResizeObserver(()=>{clearTimeout(rec.rs);rec.rs=setTimeout(save,400)}).observe(w);
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>x.style.zIndex=40);w.style.zIndex=41});
 const max=()=>{w.classList.toggle("awmax");save()};
 hd.addEventListener("dblclick",e=>{if(!e.target.closest("button"))max()});
 w.querySelector("[data-aw=close]").onclick=w.querySelector("[data-aw=back]").onclick=()=>closeAddonWindow(c.id);
 w.querySelector("[data-aw=min]").onclick=()=>openAddonDock(c);
 w.querySelector("[data-aw=max]").onclick=max;
 w.querySelector("[data-aw=pop]").onclick=()=>{closeAddonWindow(c.id);ACT.popOut("addon/"+c.id)};
 const tick=async()=>{if(!AW[c.id]||AW[c.id].w!==w)return;const body=w.querySelector(".awb"),h=nodeById(c.host);
  if(h&&!h.online){body.innerHTML=`<div class="banner warn"><span class="grow">${esc(h.name)} runs ${esc(c.name)} and is asleep.</span>${can("power.wake",h.id)?`<button class="btn pri sm" data-act="wake" data-arg="${esc(h.id)}">${svg("bolt",16)}Wake ${esc(h.name)}</button>`:""}</div>`;return}
  try{const v=await api("/api/connector?id="+c.id,undefined,undefined,c.host);addonBody(body,c,v)}
  catch(e){body.innerHTML=`<p class="warn">${esc(e.message)}</p>`}};
 tick();rec.t=setInterval(()=>{if(!document.hidden)tick()},10000);try{localStorage.setItem("at_awmode_"+c.id,"win")}catch(e){}}
function closeAddonWindow(id,keep){const r=AW[id];if(r){clearInterval(r.t);r.w.remove();delete AW[id]}if(!keep)try{localStorage.removeItem("at_awmode_"+id)}catch(e){}}
// the dock: a small panel in the bottom-right corner, only the active downloads
function openAddonDock(c){closeAddonWindow(c.id,true);const w=document.createElement("div");w.className="adock"+(c.type==="octoprint"?" opdock":"");w.setAttribute("role","status");w.setAttribute("aria-label",awTitle(c));
 w.innerHTML=`<header class="awh"><span class="awt">${addonIcon(c,16)}<b class="ell">${esc(c.name)}</b><span class="xs muted ell">· ${esc((nodeById(c.host)||{}).name||c.hostName||"")}</span></span><span class="awctl">${awBtns(false)}</span></header><div class="awb"><p class="xs muted">Loading…</p></div>`;
 w.querySelector(".awh").addEventListener("dblclick",e=>{if(!e.target.closest("button"))openAddonWindow(c)});
 let dk=document.getElementById("adocks");if(!dk){dk=document.createElement("div");dk.id="adocks";document.body.appendChild(dk)}dk.appendChild(w);const rec=AW[c.id]={w,c,mode:"dock",t:0};
 w.querySelector("[data-aw=close]").onclick=()=>closeAddonWindow(c.id);w.querySelector("[data-aw=expand]").onclick=()=>openAddonWindow(c);w.querySelector("[data-aw=pop]").onclick=()=>{closeAddonWindow(c.id);ACT.popOut("addon/"+c.id)};
 const tick=async()=>{if(!AW[c.id]||AW[c.id].w!==w)return;const b=w.querySelector(".awb");
  try{const v=await api("/api/connector?id="+c.id,undefined,undefined,c.host);if(v.status!=="connected"){b.innerHTML=`<p class="xs ${v.status==="connecting"?"muted":"warn"}">${v.status==="connecting"?'<span class="spin"></span> ':""}${esc(v.error||cap(v.status))}</p>`;return}
   if(c.type==="octoprint"){octoDock(b,c,v);return}
   if(c.type!=="qbittorrent"){awDockGeneric(b,c,v);return}
   const all=v.items||[],dl=all.filter(i=>i.state==="Downloading"),seed=all.filter(i=>i.state==="Seeding").length;
   b.innerHTML=dl.length?`<p class="xs muted">↓ ${rate((v.raw||{}).dl||0)} · ↑ ${rate((v.raw||{}).ul||0)}</p>`+dl.map(i=>`<div class="col" style="gap:2px;padding:4px 0"><div class="row between nowrap small"><span class="ell" title="${esc(i.cells.name)}">${esc(i.cells.name)}</span><span class="xs">${qbPct(i.raw.progress)}</span></div>${barHTML(100*i.raw.progress,100,101)}<span class="xs muted">${rate(i.raw.dl)} · ${qbEta(i.raw.eta)} left</span></div>`).join("")
    :`<div class="row nowrap" style="gap:8px;padding:6px 0"><span class="good">${svg("check",18)}</span><div><b class="small">${all.length?"All downloads are done":"Nothing is downloading"}</b><p class="xs muted">${seed?"Now seeding "+seed+" torrent"+(seed>1?"s":""):"Idle"}</p></div></div>`}
  catch(e){b.innerHTML=`<p class="xs warn">${esc(e.message)}</p>`}};
 tick();rec.t=setInterval(()=>{if(!document.hidden)tick()},10000);try{localStorage.setItem("at_awmode_"+c.id,"dock")}catch(e){}}
// any other addon docked: its first figures, a compact grid (0.7.4)
function awDockGeneric(b,c,v){const t=(v.tiles||[]).slice(0,6);b.innerHTML=t.length?`<div class="adgrid">${t.map(x=>`<div><span class="xs muted ell">${esc(x.label)}</span><b class="small ell" title="${esc(x.value)}">${esc(x.value)}</b></div>`).join("")}</div>`:`<p class="xs good">${svg("check",14)} Connected</p>`}
// windows and docks come back after a reload
async function restoreAddonWindows(){if(!canAny("connectors.view"))return;let l=[];try{l=Object.keys(localStorage).filter(k=>k.startsWith("at_awmode_"))}catch(e){return}if(!l.length)return;
 if(!S.conns2||!S.conns2.connectors){try{S.conns2=await api("/api/connectors");S.conns2.t=Date.now()}catch(e){return}}
 l.forEach(k=>{const id=k.slice(10),c=(S.conns2.connectors||[]).find(x=>x.id===id);if(!c){try{localStorage.removeItem(k)}catch(e){}return}if(AW[id])return;localStorage.getItem(k)==="dock"?openAddonDock(c):openAddonWindow(c)})}

// ---------- Add torrents (0.6.9) ----------
// Like qBittorrent's own dialog: drop .torrent files (or browse), magnet links folded away
// below, where to save, category and tags, and qBittorrent's options. Each .torrent file's
// contents are listed so files can be left out before the download starts.
function bdecode(u8){let i=0,steps=0;const len=u8.length,MAX_STEPS=200000,MAX_DEPTH=64,td=new TextDecoder();
 const rd=(depth)=>{if(++steps>MAX_STEPS||depth>MAX_DEPTH)throw new Error("invalid torrent");if(i>=len)throw new Error("unexpected end");
  const start=i,c=u8[i];
  if(c===105){i++;let j=i;while(j<len&&u8[j]!==101)j++;if(j>=len||j===i)throw new Error("bad int");const s=td.decode(u8.subarray(i,j));if(!/^-?\d+$/.test(s))throw new Error("bad int");i=j+1;return +s}
  if(c===108){i++;const l=[];while(i<len&&u8[i]!==101){const p=i;l.push(rd(depth+1));if(i<=p)throw new Error("stalled")}if(i>=len)throw new Error("unterminated list");i++;return l}
  if(c===100){i++;const o={};while(i<len&&u8[i]!==101){const p=i,kb=rd(depth+1);if(!(kb instanceof Uint8Array))throw new Error("bad key");const k=td.decode(kb);o[k]=k==="pieces"?(rd(depth+1),null):rd(depth+1);if(i<=p)throw new Error("stalled")}if(i>=len)throw new Error("unterminated dict");i++;return o}
  if(c<48||c>57)throw new Error("bad token");
  let j=i;while(j<len&&u8[j]!==58)j++;if(j>=len||j===i)throw new Error("bad string");
  const ls=td.decode(u8.subarray(i,j));if(!/^\d+$/.test(ls))throw new Error("bad length");
  const n=+ls;if(!Number.isSafeInteger(n)||n<0||j+1+n>len)throw new Error("bad length");
  const b=u8.subarray(j+1,j+1+n);i=j+1+n;if(i<=start)throw new Error("stalled");return b};
 const str=b=>b instanceof Uint8Array?td.decode(b):String(b||"");
 const t=rd(0);if(!t||typeof t!=="object"||Array.isArray(t)||t instanceof Uint8Array)throw new Error("invalid torrent");
 const info=t.info&&typeof t.info==="object"&&!Array.isArray(t.info)&&!(t.info instanceof Uint8Array)?t.info:{};
 const name=str(info["name.utf-8"]||info.name)||"torrent";
 const files=Array.isArray(info.files)?info.files.map(f=>({path:(Array.isArray(f["path.utf-8"]||f.path)?(f["path.utf-8"]||f.path):[]).map(str).join("/"),size:+f.length||0})):[{path:name,size:+info.length||0}];
 return {name,files}}
ACT.qbAdd=async a=>{const c=((S.conns2||{}).connectors||[]).find(x=>x.id===a)||(S.cview&&S.cview.c);if(!c)return;const v=(S.cview&&S.cview.c&&S.cview.c.id===c.id?S.cview.v:null)||await api("/api/connector?id="+c.id,undefined,undefined,c.host);
 const r=v.raw||{},cats=r.categories||[];let picked=[];
 const list=()=>picked.length?picked.map((t,ti)=>`<details class="fold card" style="padding:8px 10px" ${picked.length===1?"open":""}><summary><b class="ell small">${esc(t.name)}</b><span class="xs muted">${t.files.length} file${t.files.length>1?"s":""} · ${bytes(t.files.reduce((s,f)=>s+f.size,0))}</span><button type="button" class="btn icon ghost sm" data-qbrm="${ti}" aria-label="Remove">${svg("x",14)}</button><span class="chev">${svg("chev",14)}</span></summary>
   ${t.files.length>1?`<div class="row" style="gap:6px;margin:6px 0"><button type="button" class="btn sm" data-qball="${ti}">All</button><button type="button" class="btn sm" data-qbnone="${ti}">None</button></div>`:""}
   <div class="vscroll" style="max-height:30vh">${t.files.map((f,fi)=>`<label class="chk small" style="padding:3px 0"><input type="checkbox" data-qbf="${ti}:${fi}" ${t.skip.has(fi)?"":"checked"}><span class="ell grow" title="${esc(f.path)}">${esc(f.path)}</span><span class="xs muted">${bytes(f.size)}</span></label>`).join("")}</div></details>`).join(""):"";
 const res=await dialog({title:"Add torrents",ok:"Add",body:`
  <label class="qbdrop" id="qbdrop" tabindex="0"><input type="file" accept=".torrent,application/x-bittorrent" multiple class="hide" id="qbfile"><span>Drop .torrent files here or <u>browse</u></span></label>
  <div id="qbpicked" class="col" style="gap:6px"></div>
  <details class="fold card" style="padding:10px 12px" id="qbmag"><summary>${svg("link",16)}<span>Magnet links or URLs</span><span class="chev">${svg("chev",14)}</span></summary><textarea name="urls" placeholder="One per line" style="margin-top:8px;min-height:80px"></textarea><p class="xs muted">The files of a magnet link are known only once it starts: leave some out afterwards in its Content tab.</p></details>
  <label class="f">Save to<input name="savepath" value="${esc(r.savePath||"")}" placeholder="qBittorrent's default"></label>
  <div class="row end"><label class="f">Category<select name="category"><option value="">(none)</option>${cats.map(x=>`<option>${esc(x)}</option>`).join("")}</select></label><label class="f">Tags (comma separated)<input name="tags"></label></div>
  <label class="chk"><input type="checkbox" name="root" checked><span>Put the files in a folder named after the torrent</span></label>
  <label class="chk"><input type="checkbox" name="paused"><span>Add without starting</span></label>
  <label class="chk"><input type="checkbox" name="sequential"><span>Download in sequential order</span></label>
  <label class="chk"><input type="checkbox" name="firstLast"><span>Download first and last pieces first</span></label>
  <label class="chk"><input type="checkbox" name="skipCheck"><span>Skip hash check</span></label>`,
  init:d=>{const box=d.querySelector("#qbpicked"),draw=()=>{box.innerHTML=list()};
   const add=async fl=>{for(const f of fl){if(!/\.torrent$/i.test(f.name)&&f.type!=="application/x-bittorrent")continue;try{const buf=new Uint8Array(await f.arrayBuffer());const t=bdecode(buf);t.b64=await fileB64(f);t.skip=new Set();picked.push(t)}catch(e){toast(f.name+": not a .torrent file")}}draw()};
   const dz=d.querySelector("#qbdrop"),fi=d.querySelector("#qbfile");fi.onchange=()=>{add([...fi.files]);fi.value=""};
   dz.addEventListener("keydown",e=>{if(e.key==="Enter"||e.key===" "){e.preventDefault();fi.click()}});
   ["dragenter","dragover"].forEach(ev=>dz.addEventListener(ev,e=>{e.preventDefault();dz.classList.add("over")}));["dragleave","drop"].forEach(ev=>dz.addEventListener(ev,()=>dz.classList.remove("over")));
   dz.addEventListener("drop",e=>{e.preventDefault();add([...e.dataTransfer.files])});
   box.addEventListener("change",e=>{const x=e.target.closest("[data-qbf]");if(!x)return;const [ti,fi2]=x.dataset.qbf.split(":").map(Number);x.checked?picked[ti].skip.delete(fi2):picked[ti].skip.add(fi2)});
   box.addEventListener("click",e=>{const rm=e.target.closest("[data-qbrm]");if(rm){e.preventDefault();picked.splice(+rm.dataset.qbrm,1);draw();return}
    const al=e.target.closest("[data-qball],[data-qbnone]");if(al){const ti=+(al.dataset.qball||al.dataset.qbnone);picked[ti].skip=al.dataset.qball!=null?new Set():new Set(picked[ti].files.map((_,i)=>i));draw()}})},
  onOk:async v=>{if(!picked.length&&!(v.urls||"").trim())throw new Error("Add a .torrent file or a magnet link");
   if(picked.some(t=>t.skip.size===t.files.length))throw new Error("Every file of a torrent is left out: keep at least one");
   const args={files:JSON.stringify(picked.map(t=>t.b64)),skip:JSON.stringify(picked.map(t=>[...t.skip])),urls:(v.urls||"").trim(),savepath:v.savepath,category:v.category,tags:v.tags,
    root:String(!!v.root),paused:String(!!v.paused),sequential:String(!!v.sequential),firstLast:String(!!v.firstLast),skipCheck:String(!!v.skipCheck)};
   await api("/api/connector/action","POST",{id:c.id,action:"addTorrents",args},c.host);toast(picked.length+((v.urls||"").trim()?1:0)>1?"Torrents added":"Torrent added")}})};

// the OctoPrint dock (0.7.0): the live camera, then the print: state, progress, time left,
// temperatures. The camera stays connected; only the numbers below it are redrawn.
function octoDock(b,c,v){const r=v.raw||{},t=r.temps||{},fl=r.flags||{},printing=fl.printing||/^Printing/.test(r.state),paused=fl.paused||/^Paus/.test(r.state);
 if(!b.querySelector(".odcam")){b.innerHTML=`<div class="odcam"></div><div class="odm"></div>`}
 const cw=b.querySelector(".odcam"),k=String(!!r.webcam)+(r.stream&&OP.live[c.id]!==false);if(cw.dataset.k!==k){cw.dataset.k=k;cw.innerHTML=octoCamHTML(c,r,true)}
 if(r.webcam&&!(r.stream&&OP.live[c.id]!==false)&&(!OP.camT[c.id]||Date.now()-OP.camT[c.id]>4000))octoSnap(c);
 const T=x=>x?`${Math.round(x.actual)}${x.target>0?" / "+Math.round(x.target):""} °C`:"–";
 b.querySelector(".odm").innerHTML=`<div class="row between nowrap small" style="margin-top:6px"><b class="${/error|offline|closed/i.test(r.state)?"crit":printing?"acc":""}">${esc(r.state||"?")}</b>${r.psu===true||r.psu===false?`<span class="xs ${r.psu?"acc":"muted"}" title="Printer power (PSU Control)">${svg("bolt",12)}${r.psu?"On":"Off"}</span>`:""}</div>
  ${r.file?`<div class="col" style="gap:3px;margin-top:4px"><div class="row between nowrap xs"><span class="ell" title="${esc(r.file)}">${esc(r.file)}</span><b class="num">${(r.progress||0).toFixed(1)}%</b></div>${barHTML(r.progress||0,100,101)}
   <div class="row between xs muted"><span>${dur(r.elapsed||0)} printing</span><span>${r.left>0?dur(r.left)+" left · "+new Date(Date.now()+r.left*1000).toLocaleTimeString([],Object.assign({hour:"2-digit",minute:"2-digit"},hc())):paused?"paused":""}</span></div></div>`:""}
  <div class="row between xs" style="margin-top:4px"><span>Hotend <b>${T(t.tool0)}</b></span><span>Bed <b>${T(t.bed)}</b></span></div>`}
