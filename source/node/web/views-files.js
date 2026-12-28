"use strict";
// Task Manager, Files, Transfers

// ---------- Task Manager ----------
const TM={paused:"",gpu:false,procs:[],svcs:[],start:[],startOS:"Windows",showOS:{services:false,startup:false},q:"",sort:"cpu",self:0,dir:{}};
// 0.7.1: every column can be sorted; a second click reverses it
const TMS={processes:{k:"cpu",d:-1},services:{k:"display",d:1},startup:{k:"name",d:1}};
function tmSort(tab,l,get){const s=TMS[tab];return l.sort((a,b)=>{const x=get(a,s.k),y=get(b,s.k);return (typeof x==="number"&&typeof y==="number"?x-y:String(x).localeCompare(String(y),undefined,{numeric:true,sensitivity:"base"}))*s.d})}
function tmTh(tab,k,label,cls){const s=TMS[tab],on=s.k===k;return `<th class="sortable ${cls||""}" data-act="tmsort" data-arg="${tab}:${k}" aria-sort="${on?(s.d>0?"ascending":"descending"):"none"}" tabindex="0">${label}<span class="sarr">${on?(s.d>0?"▲":"▼"):""}</span></th>`}
VIEWS.tasks=V=>{
 const t=S.sub||"processes",n=nodeById(S.node);
 // Pause holds the list of the device it was pressed on; another device or tab runs live again
 if(TM.paused!==S.node||t!=="processes")TM.paused="";
 V.innerHTML=head("Task Manager","Processes, services and startup apps",(t==="processes"?`<button class="btn ${TM.paused?"on":""}" data-act="tmpause" aria-pressed="${!!TM.paused}">${tmPauseLabel()}</button>`:"")+`<input type="search" placeholder="Filter" aria-label="Filter" data-input="tmq" value="${esc(TM.q)}" style="width:220px">`)+
  nodeChips(x=>can("procs.view",x.id)||can("services.view",x.id))+tabs([["processes","Processes"],["services","Services"],["startup","Startup apps"]],t)+`<section class="card tight"><div class="scroll" id="tm"><p class="empty">Loading…</p></div></section>`;
 if(!n||!n.online){$("#tm").innerHTML=`<p class="empty">${esc(n?n.name:"")} is asleep or offline.</p>`;return}
 if(t==="processes"){if(!can("procs.view")){$("#tm").innerHTML='<p class="empty">Your account cannot view processes here.</p>';return}if(TM.paused)drawProcs();every(3000,async()=>{if(TM.paused)return;try{const r=await nodeApi("/api/processes?gpu=1");if(TM.paused)return;TM.procs=r.procs;TM.gpu=!!r.hasGPU;TM.self=r.self;if(S.view==="tasks")drawProcs()}catch(e){$("#tm").innerHTML=`<p class="empty">${esc(e.message)}</p>`}})}
 else if(t==="services")loadSvcs();else loadStartup()};
function tmPauseLabel(){return TM.paused?svg("play",16)+"Resume":svg("pause",16)+"Pause"}
ACT.tmpause=(a,b)=>{TM.paused=TM.paused?"":S.node;b.innerHTML=tmPauseLabel();b.classList.toggle("on",!!TM.paused);b.setAttribute("aria-pressed",String(!!TM.paused))};
ACT.tmq=v=>{TM.q=v.toLowerCase();const t=S.sub||"processes";t==="processes"?drawProcs():t==="services"?drawSvcs():drawStartup()};
ACT.tmsort=a=>{const [tab,k]=a.split(":"),s=TMS[tab];if(s.k===k)s.d=-s.d;else{s.k=k;s.d=/^(cpu|gpu|mem|disk|enabled)$/.test(k)?-1:1}tab==="processes"?drawProcs():tab==="services"?drawSvcs():drawStartup()};
function drawProcs(){const q=TM.q,ctl=can("procs.control"),gpu=TM.gpu;
 // a device that cannot measure the GPU has no column for it
 if(!gpu&&TMS.processes.k==="gpu")TMS.processes={k:"cpu",d:-1};
 const l=TM.procs.filter(p=>!q||p.name.toLowerCase().includes(q)||String(p.pid).includes(q)||(p.user||"").toLowerCase().includes(q));
 tmSort("processes",l,(p,k)=>k==="user"?(p.user||""):p[k]);
 $("#tm").innerHTML=`<table class="tmt tmp"><thead><tr>${tmTh("processes","name","Name")}${tmTh("processes","pid","PID")}${tmTh("processes","user","User")}${tmTh("processes","cpu","CPU","r cpuc")}${gpu?tmTh("processes","gpu","GPU","r gpuc"):""}${tmTh("processes","mem","Memory","r memc")}${tmTh("processes","disk","Disk","r diskc")}<th class="actc"></th></tr></thead><tbody>`+
 l.slice(0,400).map(p=>`<tr><td title="${esc(p.name)} · PID ${p.pid}${p.user?" · "+esc(p.user):""}"><b>${esc(p.name)}</b>${p.prio&&p.prio!=="normal"?` <span class="pill xs">${esc(p.prio)}</span>`:""}</td><td class="muted">${p.pid}</td><td class="muted small">${esc(p.user||"")}</td><td class="r num ${p.cpu>50?"warn":""}">${p.cpu.toFixed(1)}%</td>${gpu?`<td class="r num ${p.gpu>50?"warn":""}">${(p.gpu||0).toFixed(1)}%</td>`:""}<td class="r num">${bytes(p.mem)}</td><td class="r small diskc">${p.disk?rate(p.disk):"0"}</td>
 <td class="r" style="white-space:nowrap">${p.pid===TM.self?'<span class="muted small tmbig">This app</span>':p.protected?'<span class="muted small tmbig">Protected</span>':ctl?`<button class="btn sm tmbig" data-act="proc" data-arg="restart" data-pid="${p.pid}" data-name="${esc(p.name)}">Restart</button> <button class="btn sm tmbig" data-act="proc" data-arg="kill" data-pid="${p.pid}" data-name="${esc(p.name)}">End task</button> <button class="btn sm tmwide" data-act="proc" data-arg="tree" data-pid="${p.pid}" data-name="${esc(p.name)}">End tree</button> <button class="btn sm tmwide" data-act="procprio" data-pid="${p.pid}" data-name="${esc(p.name)}" data-prio="${esc(p.prio||"normal")}">Priority</button> <button class="btn sm ghost tmmore" data-act="procmore" data-pid="${p.pid}" data-name="${esc(p.name)}" aria-label="More actions for ${esc(p.name)}">⋯</button>`:""}</td></tr>`).join("")+`</tbody></table><p class="muted small" style="padding:8px 10px">${TM.procs.length} processes${l.length>400?" · showing 400":""}</p>`}
ACT.proc=async(a,b)=>{const nm=b.dataset.name,pid=+b.dataset.pid;const verb={kill:"End",tree:"End the whole tree of",restart:"Restart"}[a];
 if(!await confirmDo(`${verb} <b>${esc(nm)}</b> (PID ${pid}) on ${esc(nodeName(S.node))}?`,verb,a!=="restart"))return;
 await nodeApi("/api/processes/action","POST",{pid,action:a});toast(a==="restart"?"Restarted "+nm:"Ended "+nm)};
const TM_PRIOS=[["idle","Low"],["below","Below normal"],["normal","Normal"],["above","Above normal"],["high","High"]];
ACT.procprio=async(a,b)=>{const r=await dialog({title:"Priority · "+b.dataset.name+" · PID "+b.dataset.pid,fields:[{key:"value",label:"Priority",type:"select",value:b.dataset.prio,options:TM_PRIOS}],ok:"Apply"});
 if(!r)return;await nodeApi("/api/processes/action","POST",{pid:+b.dataset.pid,action:"priority",value:r.value});toast("Done")};
ACT.procmore=async(a,b)=>{const r=await dialog({title:b.dataset.name+" · PID "+b.dataset.pid,fields:[{key:"action",label:"Action",type:"select",value:"priority",options:[["kill","End task"],["restart","Restart"],["tree","End process tree"],["priority","Change priority"]]},
 {key:"value",label:"Priority",type:"select",value:"normal",options:TM_PRIOS}],ok:"Apply"});
 if(!r)return;if(r.action!=="priority")return ACT.proc(r.action,b);await nodeApi("/api/processes/action","POST",{pid:+b.dataset.pid,action:r.action,value:r.value});toast("Done")};
// 1.0.5: the operating system's own entries are left out until asked for
ACT.tmos=()=>{const t=S.sub==="services"?"services":"startup";TM.showOS[t]=!TM.showOS[t];t==="services"?drawSvcs():drawStartup()};
function tmOSButton(tab,label,hidden){const on=TM.showOS[tab];return `<div class="row tmbar"><button class="btn sm ${on?"on":""}" data-act="tmos" aria-pressed="${on}">${on?"Hide":"Show"} ${label}</button>${!on&&hidden?`<span class="xs muted">${hidden} hidden</span>`:""}</div>`}
async function loadSvcs(){try{const r=await nodeApi("/api/services");TM.svcs=r.services;drawSvcs()}catch(e){$("#tm").innerHTML=`<p class="empty">${esc(e.message)}</p>`}}
function pins(){S.prefs.pins=S.prefs.pins||{};return S.prefs.pins[S.node]||[]}
function drawSvcs(){const q=TM.q,ctl=can("services.control"),pn=pins(),win=TM.svcs.some(s=>s.os);
 // a pinned service stays in view whoever made it
 const own=s=>s.os&&!TM.showOS.services&&!pn.includes(s.name),hidden=TM.svcs.filter(own).length;
 const l=TM.svcs.filter(s=>!own(s)).filter(s=>!q||s.display.toLowerCase().includes(q)||s.name.toLowerCase().includes(q));tmSort("services",l,(s,k)=>s[k]||"");l.sort((a,b)=>(pn.includes(b.name)-pn.includes(a.name)));
 $("#tm").innerHTML=(win?tmOSButton("services","Windows services",hidden):"")+`<table class="tmt"><thead><tr><th></th>${tmTh("services","display","Service")}${tmTh("services","state","State")}${tmTh("services","start","Startup")}<th></th></tr></thead><tbody>`+l.map(s=>`<tr><td><button class="btn sm ghost" data-act="pin" data-arg="${esc(s.name)}" aria-label="Pin" title="Pin">${pn.includes(s.name)?"★":"☆"}</button></td>
 <td><b>${esc(s.display)}</b><div class="xs muted">${esc(s.name)}</div></td><td><span class="pill ${s.state==="running"?"good":""}">${esc(cap(s.state))}</span></td>
 <td>${ctl?`<select data-change="svcstart" data-name="${esc(s.name)}" style="min-height:32px;width:auto">${["auto","delayed","manual","disabled"].map(o=>`<option ${o===s.start?"selected":""} value="${o}">${{auto:"Automatic",delayed:"Automatic (delayed)",manual:"Manual",disabled:"Disabled"}[o]}</option>`).join("")}${["boot","system"].includes(s.start)?`<option selected>${s.start}</option>`:""}</select>`:esc(s.start)}</td>
 <td class="r" style="white-space:nowrap">${ctl?(s.state==="running"?`<button class="btn sm" data-act="svc" data-arg="restart" data-name="${esc(s.name)}">Restart</button> <button class="btn sm" data-act="svc" data-arg="stop" data-name="${esc(s.name)}">Stop</button>`:`<button class="btn sm" data-act="svc" data-arg="start" data-name="${esc(s.name)}">Start</button>`):""}</td></tr>`).join("")+`</tbody></table>`+(l.length?"":`<p class="empty">${q?"No service matches.":"No added services. Show Windows services to see the rest."}</p>`)}
ACT.pin=async a=>{const p=pins();const i=p.indexOf(a);i>=0?p.splice(i,1):p.push(a);S.prefs.pins[S.node]=p;drawSvcs();await savePrefs()};
ACT.svc=async(a,b)=>{if(a!=="start"&&!await confirmDo(`${cap(a)} the service <b>${esc(b.dataset.name)}</b>?`,cap(a)))return;await nodeApi("/api/services/action","POST",{name:b.dataset.name,action:a});toast("Done");loadSvcs()};
ACT.svcstart=async(v,t)=>{await nodeApi("/api/services/action","POST",{name:t.dataset.name,action:"startType",start:v});toast("Startup type changed")};
async function loadStartup(){try{const r=await nodeApi("/api/startup?all=1");TM.start=r.items;TM.startOS=r.os||"Windows";drawStartup()}catch(e){$("#tm").innerHTML=`<p class="empty">${esc(e.message)}</p>`}}
function drawStartup(){const q=TM.q,ctl=can("services.control"),os=TM.startOS,win=os==="Windows",show=TM.showOS.startup;
 // on Windows the button is about Microsoft's services only; elsewhere about everything the system ships
 const own=s=>s.os&&!show,hidden=TM.start.filter(own).length;
 const l=TM.start.filter(s=>!own(s)).filter(s=>!q||s.name.toLowerCase().includes(q)||(s.command||"").toLowerCase().includes(q));tmSort("startup",l,(s,k)=>k==="enabled"?(s.enabled?1:0):(s[k]||""));
 const bar=!TM.start.some(s=>s.os)?"":win?tmOSButton("startup","Windows services",hidden):`<div class="row tmbar"><label class="chk small"><input type="checkbox" data-change="tmos" ${show?"checked":""}> Show ${esc(os)} services</label>${hidden?`<span class="xs muted">${hidden} hidden</span>`:""}</div>`;
 $("#tm").innerHTML=bar+(l.length?`<table class="tmt"><thead><tr>${tmTh("startup","name","Name")}${tmTh("startup","source","Source")}${tmTh("startup","scope","For")}${tmTh("startup","enabled",win?"Starts with Windows":"Starts with the device")}</tr></thead><tbody>`+l.map(s=>`<tr><td><b>${esc(s.name)}</b><div class="xs muted mono cmd" title="${esc(s.command)}">${esc(s.command)}</div></td><td class="small">${esc(s.source)}</td><td class="small muted">${esc(s.scope)}</td>
 <td>${ctl&&!s.locked?`<label class="swl"><span class="sw"><input type="checkbox" role="switch" data-change="startup" data-id="${esc(s.id)}" ${s.enabled?"checked":""} aria-label="${esc(s.name)} starts by itself"><i></i></span><span class="small swt">${s.enabled?"On":"Off"}</span></label>`:s.enabled?"On":"Off"}</td></tr>`).join("")+`</tbody></table>`:'<p class="empty">No startup apps on this device.</p>')}
ACT.startup=async(v,t)=>{const lb=t.closest(".swl"),tx=lb&&lb.querySelector(".swt"),it=TM.start.find(x=>x.id===t.dataset.id);
 if(!t.checked&&it&&it.os&&!await confirmDo(`<b>${esc(it.name)}</b> is part of ${esc(TM.startOS)}. Turning it off can stop the device from working properly after a restart.${it.source==="Service"&&TM.startOS==="Windows"?" It becomes a manual service; switch it back on the Services tab.":""}`,"Turn off")){t.checked=true;return}
 try{await nodeApi("/api/startup/action","POST",{id:t.dataset.id,enable:t.checked});if(it)it.enabled=t.checked;if(tx)tx.textContent=t.checked?"On":"Off";toast(t.checked?"It starts by itself again":"It no longer starts by itself")}catch(e){t.checked=!t.checked;toast(e.message,6000)}};

// ---------- Files ----------
const F={roots:null,panes:[{loc:"",ents:[],sel:new Set(),cached:false,gen:0},{loc:"",ents:[],sel:new Set(),cached:false,gen:0}]};
function locLabel(loc){if(!loc)return"";const p=loc.split("/");if(p[0]==="p"){const ph=((F.roots||{}).phones||[]).find(x=>x.id===p[1]);return ph?ph.name:"Phone"}if(p[0]==="n")return [nodeName(p[1])].concat(p.slice(2)).join(" / ");const s=(S.site.storage||[]).find(x=>x.id===p[1]);return [s?s.name:p[1]].concat(p.slice(2)).join(" / ")}
const joinLoc=(a,b)=>a.replace(/\/+$/,"")+"/"+b;
// 0.9.2: the Files tab shows the explorer view (views-xfer.js) unless the classic two-list
// view is chosen; the choice is kept in this browser
const filesClassic=()=>{try{return localStorage.getItem("at_files_view")==="classic"}catch(e){return false}};
ACT.filesView=a=>{try{localStorage.setItem("at_files_view",a)}catch(e){}route()};
VIEWS.files=async V=>{if(!filesClassic())return xfMount(V,false);
 const single=!!F.single;F.single=false;
 V.innerHTML=head("Files",single?"Browse saved files or download to this computer":"Copy between devices and storage, or download to this computer",`<span id="selinfo" class="small muted"></span><span id="fsys" class="hide">${sysChkHTML()}</span><button class="btn" data-act="filesView" data-arg="explorer" title="Switch to the explorer view: large icons, a sidebar, an Info pane, drag and drop">${svg("grid",16)}Explorer view</button><button class="btn" data-act="xferOpen" title="The explorer view in a window of its own">${svg("popout",16)}Pop out</button>${xfCanPublish()?`<button class="btn" data-act="filesPublish" title="Publish a folder on a device">${svg("pubfolder",16)}Publish a folder</button>`:""}${single?"":`<button class="btn" data-act="savejob">Save as job</button><button class="btn pri" data-act="copyto" id="copybtn" disabled>Copy</button>`}`)+
 (single?`<section class="card pane" id="pane0"></section>`:`<div class="cols2"><section class="card pane" id="pane0"></section><section class="card pane" id="pane1"></section></div>`)+`<div id="fqueue"></div>`;
 const ps=single?[0]:[0,1];
 sysChkWire(V,()=>ps.forEach(i=>{if(F.panes[i].loc)loadPane(i)}));
 try{F.roots=await api("/api/fs/roots?files=1")}catch(e){V.innerHTML+=`<div class="banner crit">${esc(e.message)}</div>`;return}
 for(const i of ps){if(!F.panes[i].loc){const self=F.roots.self||(S.me||{}).node,first=i===0?F.roots.nodes.find(n=>n.id===self&&n.folders.length)||F.roots.nodes.find(n=>n.id===S.node&&n.folders.length)||F.roots.nodes.find(n=>n.folders.some(f=>!isSysRoot(n,f)))||F.roots.nodes.find(n=>n.folders.length):null;
  // 0.7.1: a folder that is a whole system disk ("/" on a NAS) is never chosen by itself
  const all=[],roots=[];F.roots.nodes.forEach(n=>n.folders.forEach(f=>(isSysRoot(n,f)?roots:all).push(`n/${n.id}/${f}`)));F.roots.storage.forEach(s=>all.push(`s/${s.id}`));
  F.panes[i].loc=first?`n/${first.id}/${pickFolder(first)}`:(all.find(x=>x!==F.panes[0].loc)||all[0]||roots[0]||"")}
  loadPane(i)}
 drawQueue();
 // 0.7.6: each pane watches the folder it shows (that folder only, not below it) and reloads
 // when something there changes; the selection is kept
 S.timers.push(setInterval(()=>{if(S.view!=="files"||document.hidden||FD.src)return;ps.forEach(watchPane)},4000))};
async function watchPane(i){const P=F.panes[i];if(!P||!P.loc||P.cached||!P.stamp||P.loc.startsWith("p/")||P.watching)return;const loc=P.loc,gen=P.gen;P.watching=true;
 try{const r=await api("/api/fs/list?files=1&stamp=1&loc="+encodeURIComponent(loc));if(r.stamp&&P.gen===gen&&P.loc===loc&&r.stamp!==P.stamp){const keep=new Set(P.sel),top=($("#pane"+i+" .filelist")||{}).scrollTop||0;
  await loadPane(i,true);if(P.loc===loc){P.sel=new Set([...keep].filter(n=>P.ents.some(e=>e.name===n)));drawPane(i);const fl=$("#pane"+i+" .filelist");if(fl!==NOWHERE)fl.scrollTop=top}}}catch(e){}finally{P.watching=false}}
// a sleeping device's files come from the index the Cluster Master saved, which takes a moment
function loadingLine(loc){const p=String(loc||"").split("/"),n=p[0]==="n"&&F.roots&&F.roots.nodes.find(x=>x.id===p[1]);
 return `<p class="empty" role="status"><span class="spin"></span> ${n&&!n.online?`${esc(n.name)} is asleep. Getting its saved file list from the Cluster Master…`:"Loading…"}</p>`}
// a sleeping device's files come from the index the Cluster Master saved, which takes a moment
function loadingLine(loc){const p=String(loc||"").split("/"),n=p[0]==="n"&&F.roots&&F.roots.nodes.find(x=>x.id===p[1]);
 return `<p class="empty" role="status"><span class="spin"></span> ${n&&!n.online?`${esc(n.name)} is asleep. Getting its saved file list from the Cluster Master…`:"Loading…"}</p>`}
const isSysRoot=(n,f)=>((n&&n.sysRoots)||[]).includes(f);
const pickFolder=n=>n.folders.find(f=>!isSysRoot(n,f))||n.folders[0];
function rootOptions(cur){const o=[];F.roots.nodes.forEach(n=>n.folders.forEach(f=>o.push([`n/${n.id}/${f}`,`${n.name} / ${f}${n.online?"":" (asleep)"}`])));F.roots.storage.forEach(s=>o.push([`s/${s.id}`,`${s.name} (${s.type==="cloud"?"cloud":s.type.toUpperCase()})${s.free?" · "+bytes(s.free)+" free":""}`]));
 const root=cur.split("/").slice(0,cur.startsWith("n/")?3:2).join("/");return o.map(x=>`<option value="${esc(x[0])}" ${x[0]===root?"selected":""}>${esc(x[1])}</option>`).join("")}
async function loadPane(i,quiet){const P=F.panes[i],el=$("#pane"+i);if(el===NOWHERE)return;const gen=++P.gen,loc=P.loc;P.sel=new Set();P.info=null;
 {const b=$("#fsys");if(b.isConnected)b.classList.toggle("hide",!F.panes.some((p,k)=>$("#pane"+k).isConnected&&locNas(p.loc)))}
 if(loc.startsWith("p/"))return phonePane(i);
 {const p=loc.split("/");if(p[0]==="n"&&p.length===2){const n=F.roots.nodes.find(x=>x.id===p[1])||{name:"This device"};
  el.innerHTML=paneHead(i)+`<div class="empty col" style="gap:10px;align-items:center"><p>${esc(n.name)} has no shared folders yet${p[1]===F.roots.self?" (this is the device you are using)":""}. Share a folder on it to copy files to or from it.</p>${can("devices.config",p[1])?`<button class="btn pri" data-act="paneShareOn" data-arg="${esc(p[1])}">${svg("folder",16)}Share a folder on ${esc(n.name)}</button>`:'<p class="xs muted">An administrator can share one in Settings › Shared folders.</p>'}</div>`;return}}
 if(!loc){el.innerHTML=`<p class="empty">Nothing to browse yet. Publish a folder in Settings › Shared folders, or add storage in Admin › Storage.</p>`;return}
 // 0.7.8: a refresh because the folder changed (a transfer writing into it) keeps the list on
 // screen until the new one is ready: it used to blank to "Loading…" every few seconds
 if(!quiet)el.innerHTML=paneHead(i)+`<div class="filelist">${loadingLine(loc)}</div>`;
 try{const r=await api("/api/fs/list?files=1&loc="+encodeURIComponent(loc));if(P.gen!==gen||P.loc!==loc)return;
  P.ents=r.entries.filter(sysFilter(locNas(loc)));P.stamp=r.stamp||"";P.cached=!!r.cached;P.indexAt=r.indexAt;const pp=loc.split("/");P.sysRoot=!!r.sysRoot||(pp[0]==="n"&&isSysRoot(F.roots.nodes.find(x=>x.id===pp[1]),pp[2]));
  // 0.7.6: the warning is for a NAS's system disk only; a Windows PC's C:\ is browsed like any folder
  if(P.sysRoot&&pp[0]==="n"){const nn=nodeById(pp[1]);if(!nn||!isNas(nn))P.sysRoot=false}drawPane(i)
  if(r.updating)laterSizes(loc,()=>P.gen===gen&&el.isConnected,sizes=>{if(!newSizes(P.ents,sizes))return;
   el.querySelectorAll('tr[data-dir]').forEach(tr=>{const e=P.ents.find(x=>x.name===tr.dataset.ent);if(e&&e.tree)tr.cells[3].textContent=bytes(e.tree)});paneActions(i)})}
 catch(e){if(quiet||P.gen!==gen||P.loc!==loc)return;const fl=el.querySelector(".filelist");if(fl)fl.innerHTML=`<p class="empty">${esc(e.message)}</p>`}}
// folder sizes are shown as saved at once; while the device checks them (r.updating), the
// list is asked again and the new totals are put in
async function laterSizes(loc,alive,apply){for(let n=0;n<40;n++){await new Promise(f=>setTimeout(f,1500));if(!alive())return;
 let r;try{r=await api("/api/fs/list?files=1&loc="+encodeURIComponent(loc))}catch(e){return}
 if(!alive())return;apply(r.entries);if(!r.updating)return}}
function newSizes(ents,fresh){const t=new Map(fresh.filter(e=>e.dir).map(e=>[e.name,e.tree||0]));let changed=false;
 for(const e of ents)if(e.dir&&t.has(e.name)&&(e.tree||0)!==t.get(e.name)){e.tree=t.get(e.name);changed=true}
 return changed}
// ---- devices above each pane (0.6.9): icon and name; the list below holds only that device's folders ----
function paneDevs(){const d=[],self=F.roots.self;F.roots.nodes.slice().sort((a,b)=>(b.id===self)-(a.id===self)).forEach(n=>{const nd=nodeById(n.id)||n;d.push({key:"n/"+n.id,name:n.name,self:n.id===self,icon:devIcon(nd),off:!n.online,none:!n.folders.length})});
 F.roots.storage.forEach(x=>d.push({key:"s/"+x.id,name:x.name,icon:x.type==="cloud"?"cloud":"nas"}));(F.roots.phones||[]).forEach(x=>d.push({key:"p/"+x.id,name:x.name.split(" (")[0],icon:"android",phone:1}));return d}
const devKey=loc=>{const p=(loc||"").split("/");return p[0]==="n"?"n/"+p[1]:p.slice(0,2).join("/")};
function paneHead(i){const P=F.panes[i],p=P.loc.split("/"),base=p.slice(0,p[0]==="n"?3:2),rest=p.slice(base.length);let acc=base.join("/");const dk=devKey(P.loc);
 const fold=p[0]==="n"?(F.roots.nodes.find(n=>n.id===p[1])||{folders:[]}).folders:[];
 return `<div class="fdevs" role="radiogroup" aria-label="Device">${paneDevs().map(d=>`<button class="fdev" role="radio" aria-checked="${d.key===dk}" data-act="paneDev" data-pane="${i}" data-arg="${esc(d.key)}" title="${esc(d.name)}${d.self?" (this device)":""}${d.off?" (asleep)":""}">${svg(d.icon,18)}<span class="ell">${esc(d.name)}</span>${d.self?"<small>this device</small>":""}${d.off?'<i class="dot off"></i>':""}</button>`).join("")}</div><div class="row fbar">
 <button class="btn icon sm fup" data-act="paneUp" data-arg="${i}" title="Up" aria-label="Up">${svg("back",16)}</button>${p[0]==="n"&&!fold.length?`<div class="fsel fsel-static muted">No shared folders</div>`:p[0]==="n"?`<select class="fsel" data-change="paneRoot" data-pane="${i}" aria-label="Folder">${fold.map(f=>`<option value="${esc("n/"+p[1]+"/"+f)}" ${f===p[2]?"selected":""}>${esc(f)}${isSysRoot(F.roots.nodes.find(n=>n.id===p[1]),f)?" (whole disk)":""}</option>`).join("")}</select>`:`<div class="fsel fsel-static">${esc(locLabel(base.join("/")))}</div>`}
 <div class="row ftools" style="gap:4px"><button class="btn icon sm" data-act="paneRefresh" data-arg="${i}" title="Refresh" aria-label="Refresh">${svg("refresh",16)}</button>
 <button class="btn icon sm" data-act="paneMkdir" data-arg="${i}" title="New folder" aria-label="New folder">${svg("folderplus",16)}</button><button class="btn icon sm" data-act="paneUpload" data-arg="${i}" title="Upload" aria-label="Upload">${svg("up",16)}</button><button class="btn icon sm" data-act="paneSearch" data-arg="${i}" title="Search" aria-label="Search">${svg("search",16)}</button><button class="btn icon sm" data-act="usageFs" data-arg="${esc(P.loc)}" title="Disk usage: what fills this folder" aria-label="Disk usage" ${p[0]==="n"?"":"disabled"}>${svg("pie",16)}</button><button class="btn icon sm" data-act="paneIndex" data-arg="${i}" title="Update index" aria-label="Update index" ${p[0]==="n"?"":"disabled"}>${svg("restart",16)}</button></div></div>
 <div class="crumbs"><button data-act="paneCd" data-pane="${i}" data-arg="${esc(acc)}">${esc(locLabel(acc))}</button>${rest.map(x=>{acc+="/"+x;return `/<button data-act="paneCd" data-pane="${i}" data-arg="${esc(acc)}">${esc(x)}</button>`}).join("")}</div>`}
ACT.paneDev=(a,b)=>{const i=+b.dataset.pane,P=F.panes[i];if(devKey(P.loc)===a&&P.loc.split("/").length>2)return;const p=a.split("/");
 if(p[0]==="n"){const n=F.roots.nodes.find(x=>x.id===p[1]);if(!n)return;P.loc=n.folders.length?`n/${p[1]}/${pickFolder(n)}`:`n/${p[1]}`}else P.loc=a;loadPane(i)};
ACT.paneShareOn=a=>{S.node=a;try{localStorage.setItem("at_node",a)}catch(e){}go("settings/folders")};
IC.folderplus='<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M12 10.5v5M9.5 13h5"/>';
// generic icons by file type (0.6.9)
IC.video='<rect x="3" y="5" width="13" height="14" rx="2"/><path d="M16 10l5-3v10l-5-3z"/>';IC.audio='<path d="M9 18V5l11-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="17" cy="16" r="3"/>';
IC.doc='<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z"/><path d="M14 3v5h5M8 13h8M8 17h6"/>';IC.code='<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z"/><path d="M14 3v5h5M10 12l-2 2 2 2M14 12l2 2-2 2"/>';
IC.sheet='<rect x="4" y="3" width="16" height="18" rx="1"/><path d="M4 9h16M4 15h16M10 3v18"/>';IC.app='<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M7 6.5h.01M10 6.5h.01"/>';
IC.disk='<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.5"/>';
const FKIND=[["image",/\.(jpe?g|png|gif|webp|bmp|heic|heif|tiff?|svg|avif|raw|cr2|nef|arw|dng)$/i],["video",/\.(mp4|mkv|avi|mov|wmv|m4v|webm|ts|mpe?g|flv|3gp)$/i],["audio",/\.(mp3|flac|wav|aac|ogg|opus|m4a|wma)$/i],["archive",/\.(zip|7z|rar|r\d{2,3}|tar|gz|tgz|bz2|xz|zst)$/i],["disk",/\.(iso|img|vhdx?|vmdk|dmg)$/i],["sheet",/\.(xlsx?|ods|csv|tsv)$/i],["doc",/\.(pdf|docx?|odt|rtf|txt|md|pptx?|odp|epub|log)$/i],["code",/\.(js|ts|go|py|cs|java|kt|c|cpp|h|rs|rb|php|sh|ps1|bat|cmd|json|ya?ml|xml|html?|css|ini|conf|toml|sql)$/i],["app",/\.(exe|msi|apk|deb|rpm|spk|appx|msix|dll)$/i]];
const fkind=n=>(FKIND.find(k=>k[1].test(n))||["file"])[0];
const FKCOL={image:"#59b36b",video:"#c0607d",audio:"#b07cd8",archive:"#e0a33a",disk:"#d4805a",sheet:"#3f9b5f",doc:"#6f86d6",code:"#3fb3b0",app:"#8a8fd8",file:"var(--muted)"};
const ficon=(e,s)=>e.dir?`<span style="color:var(--accent);display:inline-flex">${svg("folder",s)}</span>`:(k=>`<span style="color:${FKCOL[k]};display:inline-flex">${svg(k==="archive"?"archive":k==="file"?"file":k,s)}</span>`)(fkind(e.name));
// 0.9.2: inside the Synology DSM window (Action Tunnel in DSM's own web GUI, through the package's
// relay) only what the browser shows by itself opens: common pictures, plain music files, PDF
// and text. Video and the rest have no player there. The web interface is unchanged.
const IN_DSM=!!window.AT_BASE;
const DSM_PLAYS=/\.(jpe?g|png|gif|webp|bmp|svg|avif|ico|mp3|wav|ogg|oga|opus|m4a|aac|flac)$/i;
const viewable=n=>/^(image|video|audio)$/.test(fkind(n))&&(!IN_DSM||DSM_PLAYS.test(n));
// the address of a file read, also inside the DSM window (where window.open is not rewritten)
const fsReadUrl=(loc,pv)=>{const u="/api/fs/read?"+(pv?"preview=1&":"")+"loc="+encodeURIComponent(loc);return IN_DSM&&window.AT_FIX?window.AT_FIX(u):u};
// a file opened inside the DSM window: on the page itself (no pop-out windows there)
function dsmOpen(P,name){const loc=joinLoc(P.loc,name),e=P.ents.find(x=>x.name===name);
 if(viewable(name))ACT.fview(name,{dataset:{inline:1},P});else if(/\.pdf$/i.test(name))open(fsReadUrl(loc,true),"_blank","noopener,noreferrer");else textView(loc,e)}
// 0.7.1: the extension has a column of its own; the name shows without it
const fext=n=>{const m=/\.((tar\.(gz|bz2|xz|zst))|[^./\s]{1,8})$/i.exec(n);return m&&m.index>0?m[1]:""};
const fstem=n=>{const x=fext(n);return x?n.slice(0,-x.length-1):n};
// what opens in the media pop-out: pictures, video, music, PDF and text
const poppable=n=>viewable(n)||/\.pdf$/i.test(n)||(isText(n)&&!/^(archive|app|disk)$/.test(fkind(n)));
function drawPane(i){const P=F.panes[i],el=$("#pane"+i);
 el.innerHTML=paneHead(i)+(P.sysRoot?`<div class="banner crit small"><span class="grow"><b>This is the root of a system disk.</b> Moving, renaming or deleting files here can stop ${esc(locLabel(P.loc.split("/").slice(0,2).join("/"))||"the device")} from working. Share a narrower folder (Settings › Shared folders) for everyday copies.</span></div>`:"")+(P.cached?`<div class="banner warn small"><span class="grow">This device is asleep. Showing the saved index from ${ago(P.indexAt)}. Copies wake it first.</span></div>`:"")+
 `<div class="row" style="margin:6px 0"><input type="search" class="grow" data-pfilter="${i}" value="${esc(P.filter||"")}" placeholder="Filter files, e.g. .mkv or *2024*.jpg (folders stay)" aria-label="Filter files"></div>`+
 `<div class="filelist"><table class="ftable"><colgroup><col style="width:30px"><col><col style="width:${fcol("ext")}px"><col style="width:${fcol("size")}px"><col style="width:${fcol("mod")}px"></colgroup><thead><tr><th><input type="checkbox" data-change="paneAll" data-pane="${i}" aria-label="Select all" ${(()=>{const v=paneVisible(P),n=v.filter(e=>P.sel.has(e.name)).length;return n&&n===v.length?"checked":n?"data-mixed":""})()}></th><th>Name<span class="colrs" data-col="ext" title="Drag to resize"></span></th><th>Type<span class="colrs" data-col="size" title="Drag to resize"></span></th><th class="r">Size<span class="colrs" data-col="mod" title="Drag to resize"></span></th><th class="r">Modified</th></tr></thead><tbody>`+
 (P.ents.length?P.ents.map((e,k)=>`<tr class="${P.sel.has(e.name)?"sel":""}" draggable="${!P.cached}" data-ent="${esc(e.name)}" data-pane="${i}" ${e.dir?'data-dir="1"':`data-fn="${esc(e.name)}"`} ${!(e.dir?dirMatch(P.filter,P.ents.filter(x=>x.dir).map(x=>x.name))(e.name):fileMatch(P.filter,e.name))?'style="display:none"':""}><td><input type="checkbox" data-change="paneSel" data-pane="${i}" data-name="${esc(e.name)}" ${P.sel.has(e.name)?"checked":""} aria-label="Select ${esc(e.name)}"></td>
 <td><div class="fname">${ficon(e,18)}${e.dir?`<a href="#" data-act="paneCd" data-pane="${i}" data-arg="${esc(joinLoc(P.loc,e.name))}"><span>${esc(e.name)}</span></a>`:`<span>${esc(fstem(e.name))}</span>`}${!e.dir&&!P.cached&&viewable(e.name)?`<button class="btn icon ghost sm fplay" style="flex:none" data-act="fview" data-pane="${i}" data-arg="${esc(e.name)}" title="View" aria-label="View ${esc(e.name)}">${svg("play",14)}</button>`:""}</div></td>
 <td class="small muted ell">${e.dir?"Folder":esc(fext(e.name).toUpperCase())}</td><td class="r small muted">${e.dir?(e.tree?bytes(e.tree):""):bytes(e.size)}</td><td class="r small muted">${day(e.mod)}</td></tr>`).join(""):`<tr><td colspan="5" class="empty">Empty folder</td></tr>`)+`</tbody></table></div>`+
 `<div class="row small" id="pact${i}"></div><div id="pinfo${i}"></div>`;paneActions(i)}
// the file filter (0.6.2): only files are filtered; folders always show, so you can go into them
// with * or ?, the pattern is the whole name, or the name without its extension: *room finds Backroom.mp4
function fileMatch(f,name){f=(f||"").trim().toLowerCase();if(!f)return true;name=name.toLowerCase();
 if(!/[*?]/.test(f))return name.includes(f);
 const rx=new RegExp("^"+f.split("*").map(x=>x.split("?").map(y=>y.replace(/[.+^${}()|[\]\\]/g,"\\$&")).join(".")).join(".*")+"$");return rx.test(name)||rx.test(name.replace(/\.[^.]*$/,""))}
// folders stay, so you can go into them; but when a pattern does name folders, only those stay
function dirMatch(f,dirs){return/[*?]/.test(f||"")&&dirs.some(n=>fileMatch(f,n))?n=>fileMatch(f,n):()=>true}
document.addEventListener("input",e=>{const t=e.target;if(!t.dataset||t.dataset.pfilter===undefined)return;const i=+t.dataset.pfilter,P=F.panes[i];P.filter=t.value;
 const el=$("#pane"+i);const dm=dirMatch(P.filter,P.ents.filter(e=>e.dir).map(e=>e.name));
 el.querySelectorAll("tr[data-ent]").forEach(r=>{const show=r.dataset.dir?dm(r.dataset.ent):fileMatch(P.filter,r.dataset.ent);r.style.display=show?"":"none";
  if(!show&&P.sel.has(r.dataset.ent)){P.sel.delete(r.dataset.ent);r.classList.remove("sel");const c=r.querySelector("input");if(c)c.checked=false}});paneActions(i)});
function paneActions(i){const P=F.panes[i],n=P.sel.size,el=$("#pact"+i);if(el===NOWHERE)return;folderInfo(i);
 const files=P.ents.filter(e=>P.sel.has(e.name)&&!e.dir);
 el.innerHTML=n?`<span class="muted">${n} selected · ${bytes(P.ents.filter(e=>P.sel.has(e.name)).reduce((a,e)=>a+((e.dir?e.tree:e.size)||0),0))}</span>
 ${files.length&&!P.cached&&canAny("files.download")?`<button class="btn sm" data-act="paneDownload" data-arg="${i}">${svg("down",16)}Download</button>`:""}
 ${files.length===1&&n===1&&!P.cached&&openablePC(P.loc)?`<button class="btn sm" data-act="paneOpenPC" data-arg="${i}" title="Open it on that PC, as a double-click there would">${svg("play",16)}Open on ${esc(openablePC(P.loc).name)}</button>`:""}
 ${files.length===1&&n===1&&isArchive(files[0].name)?`<button class="btn sm" data-act="paneArchive" data-arg="${i}">${svg("archive",16)}Open archive</button>`:""}
 ${files.length===1&&/\.(png|jpe?g|gif|webp|txt|log|md|json|csv|pdf|mp4|mp3)$/i.test(files[0].name)&&(!IN_DSM||poppable(files[0].name))?`<button class="btn sm" data-act="panePreview" data-arg="${i}">${svg("eye",16)}Preview</button>`:""}
 ${n===1&&!P.cached?`<button class="btn sm" data-act="paneRename" data-arg="${i}">Rename</button>`:""}${!P.cached?`<button class="btn sm danger" data-act="paneDelete" data-arg="${i}">Delete</button>`:""}`:"";
 const s0=F.panes[0].sel.size,s1=F.panes[1].sel.size,b=$("#copybtn");if(b){b.disabled=!(s0||s1)||!canAny("files.transfer");b.textContent=s0?"Copy to right →":s1?"← Copy to left":"Copy"}
 const si=$("#selinfo");if(si)si.textContent=""}
// a folder selected (0.6.9): a small pie of what it takes on its disk, and View below it (the disk usage window)
async function folderInfo(i){const P=F.panes[i],box=$("#pinfo"+i);if(box===NOWHERE)return;const sel=[...P.sel],e=sel.length===1&&P.ents.find(x=>x.name===sel[0]);
 if(!e||!e.dir||!P.loc.startsWith("n/")||P.cached){box.innerHTML="";return}const loc=joinLoc(P.loc,e.name);if(box.dataset.loc===loc&&box.innerHTML)return;box.dataset.loc=loc;
 box.innerHTML=`<div class="finfo"><span class="spin"></span><span class="xs muted">Measuring ${esc(e.name)}…</span></div>`;
 let u;try{u=await api("/api/fs/usage?loc="+encodeURIComponent(loc))}catch(err){if(box.dataset.loc===loc)box.innerHTML=`<p class="xs muted">${esc(err.message)}</p>`;return}
 if(box.dataset.loc!==loc||!P.sel.has(e.name))return;const tot=u.volTotal||0,free=u.volFree||0,other=Math.max(0,tot-free-u.total);
 box.innerHTML=`<div class="finfo">${pieSVG(tot?[{v:u.total,color:"var(--accent)",label:e.name},{v:other,color:"#7c8a99",label:"Rest of the disk"},{v:free,color:"var(--line)",label:"Free"}]:[{v:1,color:"var(--accent)",label:e.name}],64,tot?(u.total&&100*u.total/tot<1?"<1%":Math.round(100*u.total/tot)+"%"):"")}
  <div class="col" style="gap:2px;min-width:0"><b class="small ell">${esc(e.name)}</b><span class="xs">${bytes(u.total)}${u.partial?"+":""} · ${(u.files||0).toLocaleString()} files</span>${tot?`<span class="xs muted">of a ${bytes(tot)} disk · ${bytes(free)} free</span>`:""}
  <button class="btn sm" data-act="usageFs" data-arg="${esc(loc)}" style="align-self:flex-start;margin-top:4px">${svg("pie",14)}View</button></div></div>`}
ACT.paneRoot=(v,t)=>{F.panes[+t.dataset.pane].loc=v;loadPane(+t.dataset.pane)};
ACT.paneCd=(a,b)=>{F.panes[+b.dataset.pane].loc=a;loadPane(+b.dataset.pane)};
ACT.paneUp=a=>{const P=F.panes[+a],p=P.loc.split("/"),min=p[0]==="n"?3:2;if(p.length>min){P.loc=p.slice(0,-1).join("/");loadPane(+a)}};
ACT.paneRefresh=a=>loadPane(+a);
ACT.paneSel=(v,t)=>{const P=F.panes[+t.dataset.pane];t.checked?P.sel.add(t.dataset.name):P.sel.delete(t.dataset.name);t.closest("tr").classList.toggle("sel",t.checked);
 const o=F.panes[1-(+t.dataset.pane)];if(t.checked&&o.sel.size){o.sel.clear();if($("#pane"+(1-(+t.dataset.pane)))!==NOWHERE)drawPane(1-(+t.dataset.pane))}paneActions(+t.dataset.pane)};
// 0.7.7: the box in the header shows the state (all, some, none): before, it was drawn unticked
// after "all", so a second click ticked everything again instead of unticking it
const paneVisible=P=>(P.ents||[]).filter(e=>(P.filter||"").trim()?!e.dir&&fileMatch(P.filter,e.name):true);
ACT.paneAll=(v,t)=>{const P=F.panes[+t.dataset.pane],vis=paneVisible(P),all=vis.length&&vis.every(e=>P.sel.has(e.name));
 P.sel=all?new Set():new Set(vis.map(e=>e.name));drawPane(+t.dataset.pane)};
new MutationObserver(()=>document.querySelectorAll("input[data-mixed]").forEach(x=>{x.indeterminate=true;x.removeAttribute("data-mixed")})).observe(document.documentElement,{childList:true,subtree:true});
ACT.paneMkdir=async a=>{const r=await dialog({title:"New folder",fields:[{key:"name",label:"Folder name",required:true}],ok:"Create"});if(!r)return;await api("/api/fs/op","POST",{op:"mkdir",loc:F.panes[+a].loc,name:r.name});loadPane(+a)};
ACT.paneRename=async a=>{const P=F.panes[+a],nm=[...P.sel][0];const e=P.ents.find(x=>x.name===nm),to=await renameDialog(nm,!!(e&&e.dir));if(!to)return;await api("/api/fs/op","POST",{op:"rename",loc:joinLoc(P.loc,nm),name:to});loadPane(+a)};
ACT.paneDelete=async a=>{const P=F.panes[+a];if(!await confirmDo(`Delete ${P.sel.size} item(s) from ${esc(locLabel(P.loc))}? This cannot be undone.`,"Delete",true))return;
 // 0.7.9: every item is tried; what could not be deleted is listed with the reason
 const bad=[];let done=0;for(const nm of P.sel){try{await api("/api/fs/op","POST",{op:"delete",loc:joinLoc(P.loc,nm)});done++}catch(e){bad.push([nm,e.message])}}
 loadPane(+a);if(!bad.length){toast("Deleted");return}
 dialog({title:bad.length===1&&!done?esc(bad[0][0])+" was not deleted":`${bad.length} of ${bad.length+done} not deleted`,cancel:"Close",body:`<p class="small">${done?done+" deleted. ":""}These could not be deleted:</p><ul class="small" style="margin:6px 0 8px 18px">${bad.map(([n,m])=>`<li><b>${esc(n)}</b>: ${esc(m)}</li>`).join("")}</ul><p class="xs muted">${esc(delHint(bad[0][1]))}</p>`})};
ACT.paneDownload=a=>{const P=F.panes[+a];P.ents.filter(e=>P.sel.has(e.name)&&!e.dir).forEach((e,k)=>setTimeout(()=>{const l=document.createElement("a");l.href="/api/fs/read?loc="+encodeURIComponent(joinLoc(P.loc,e.name));l.download=e.name;document.body.appendChild(l);l.click();l.remove()},k*400))};
ACT.panePreview=a=>{const P=F.panes[+a],nm=[...P.sel][0];if(IN_DSM){dsmOpen(P,nm);return}open(fsReadUrl(joinLoc(P.loc,nm),true),"_blank","noopener,noreferrer")};
ACT.paneSearch=async a=>{const P=F.panes[+a];await dialog({title:"Search in "+locLabel(P.loc),wide:true,fields:[{key:"q",label:"Name contains",required:true}],ok:"Search",
 onOk:async(v,d)=>{const r=await api("/api/fs/search?files=1&loc="+encodeURIComponent(P.loc)+"&q="+encodeURIComponent(v.q));
  d.querySelector("#sres")?.remove();d.querySelector(".db").insertAdjacentHTML("beforeend",`<div id="sres" class="filelist"><table><tbody>${r.results.map(x=>`<tr><td>${svg(x.dir?"folder":"file",16)} <a href="#" data-act="paneJump" data-pane="${a}" data-arg="${esc(joinLoc(P.loc,(x.path||"").replace(/^\//,"").split("/").slice(0,-1).join("/")))}">${esc(x.path)}</a></td><td class="r small muted">${x.dir?"":bytes(x.size)}</td></tr>`).join("")||'<tr><td class="empty">No matches</td></tr>'}</tbody></table></div>`);return false}})};
ACT.paneJump=(a,b)=>{$("#dlg").close();F.panes[+b.dataset.pane].loc=a.replace(/\/$/,"");loadPane(+b.dataset.pane)};
ACT.paneUpload=a=>{const inp=document.createElement("input");inp.type="file";inp.multiple=true;inp.onchange=()=>uploadFiles(+a,[...inp.files]);inp.click()};
// 0.7.6: every transfer prompt has its buttons in the same order, at the right: Cancel, Move, Copy
function moveCopyDialog(title,body,noMove){return dialog({title,body,ok:"Copy",
 mid:`<button class="btn" type="button" id="fdmove" ${noMove?'disabled title="A browser cannot remove the originals from this computer; use Copy"':""}>Move</button>`,
 init:d=>{const m=d.querySelector("#fdmove");if(m)m.onclick=ev=>{ev.preventDefault();d.dataset.mode="move";d.querySelector("#dok").click()}},onOk:(v,d)=>({mode:d.dataset.mode||"copy"})})}
// the Windows app knows where dropped files are on the computer (WebView2 hands them over)
function wvFilePaths(files){return new Promise(ok=>{if(!WV||!WV.postMessageWithAdditionalObjects){ok(null);return}const id=String(++WVCLIP.n);WVCLIP.w[id]=t=>{try{ok(JSON.parse(t))}catch(e){ok(null)}};
 try{WV.postMessageWithAdditionalObjects("win:paths:"+id,files)}catch(e){delete WVCLIP.w[id];ok(null);return}setTimeout(()=>{if(WVCLIP.w[id]){delete WVCLIP.w[id];ok(null)}},3000)})}
async function uploadFiles(i,files){const P=F.panes[i];for(const f of files){const loc=joinLoc(P.loc,f.name);let off=0;const chunk=8<<20;
 while(off<f.size||(off===0&&f.size===0)){const blob=f.slice(off,Math.min(off+chunk,f.size));
  const r=await fetch("/api/fs/write?loc="+encodeURIComponent(loc)+"&off="+off,{method:"PUT",headers:{"X-AT":"1"},body:blob,credentials:"same-origin"});
  if(r.status===409){const j=await r.json();off=j.size;continue}if(!r.ok){const j=await r.json().catch(()=>({}));toast("Upload failed: "+(j.error||r.status),6000);return false}
  off+=blob.size;toast(`Uploading ${f.name}: ${Math.round(100*off/Math.max(1,f.size))}%`,2000);if(f.size===0)break}}
 toast("Upload finished");loadPane(i);return true}
function copySpec(){const s=F.panes[0].sel.size?0:1,P=F.panes[s],D=F.panes[1-s];return {src:[...P.sel].map(n=>joinLoc(P.loc,n)),dst:D.loc,srcLabel:locLabel(P.loc),dstLabel:locLabel(D.loc),side:s}}
const jobFields=(v)=>[{key:"mode",label:"Mode",type:"select",value:v.mode||"copy",options:[["copy","Copy"],["move","Move (delete the original after a verified copy)"],["sync","One-way sync (copy new and changed files)"]]},
 {key:"conflict",label:"If a file already exists",type:"select",value:v.conflict||"skip",options:[["skip","Skip it"],["overwrite","Overwrite"],["keepboth","Keep both"],["newer","Keep the newer one"]]},
 {key:"verify",label:"Check every file by hash after copying",type:"check",value:v.verify!==false},{key:"wake",label:"Wake sleeping devices first",type:"check",value:v.wake!==false},
 {key:"sleepAfter",label:"Put devices I woke back to sleep when done",type:"check",value:!!v.sleepAfter},{key:"bwKb",label:"Bandwidth limit (KB/s, 0 = none)",type:"number",value:v.bwKb||0,adv:true}];
ACT.copyto=async()=>{const sp=copySpec();if(!sp.src.length)return;
 if(sp.dst.startsWith("p/"))return sendToPhone(sp);if(sp.src[0].startsWith("p/")){toast("A phone's own files are opened in the Action Tunnel app on the phone",6000);return}const asleep=[F.panes[0].cached,F.panes[1].cached].some(Boolean);
 await dialog({title:"Transfer "+sp.src.length+" item(s)",body:`<p class="small">From <b>${esc(sp.srcLabel)}</b><br>to <b>${esc(sp.dstLabel)}</b></p>${asleep?'<div class="banner warn small">A device here is asleep. It is woken first, then the job checks the paths still exist.</div>':""}<p class="small muted">The devices move the data directly; this browser can be closed while it runs.</p>`,
 fields:jobFields({sleepAfter:asleep}).filter(f=>f.key!=="mode"&&(!asleep||(f.key!=="wake"&&f.key!=="sleepAfter"))).concat([{key:"sync",label:"One-way sync: copy only new and changed files",type:"check",value:false,adv:true}]),ok:"Copy",
 mid:`<button class="btn" type="button" id="xfmove" title="Delete the originals after a verified copy">Move</button>`,
 extra:asleep?`<button class="btn" type="button" id="wakexfer" title="Wake the device, transfer, and leave it awake">Wake › Copy, stay awake</button>`:"",
 init:d=>{d.querySelector("#xfmove").onclick=ev=>{ev.preventDefault();d.dataset.mode="move";d.querySelector("#dok").click()};const b=d.querySelector("#wakexfer");if(b)b.onclick=async e=>{e.preventDefault();const v=formValues(d.querySelector("#dform"));v.wake=true;v.sleepAfter=false;v.mode=v.sync?"sync":"copy";delete v.sync;try{const j=await api("/api/jobs","POST",Object.assign({src:sp.src,dst:sp.dst},v));toast("Waking, then transferring on "+(j.nodeName||""));d.close();F.panes[sp.side].sel.clear();drawPane(sp.side);drawQueue()}catch(err){const x=d.querySelector("#derr");x.textContent=err.message;x.classList.remove("hide")}}},
 onOk:async(v,d)=>{v.mode=d.dataset.mode||(v.sync?"sync":"copy");delete v.sync;if(asleep){v.wake=true;v.sleepAfter=true}const j=await api("/api/jobs","POST",Object.assign({src:sp.src,dst:sp.dst},v));toast((asleep?"Waking, then transferring on ":"Transfer started on ")+(j.nodeName||"")+(asleep?"; back to sleep when done":""));F.panes[sp.side].sel.clear();drawPane(sp.side);drawQueue()}})};
ACT.savejob=async()=>{const sp=copySpec();if(!sp.src.length){toast("Select files or folders first");return}
 await dialog({title:"Save as job",body:`<p class="small">From <b>${esc(sp.srcLabel)}</b> to <b>${esc(sp.dstLabel)}</b>. Saved jobs run on demand or from a schedule (Admin › Schedules).</p>`,
 fields:[{key:"name",label:"Job name",required:true,value:"Copy to "+sp.dstLabel}].concat(jobFields({mode:"sync"})),ok:"Save",onOk:async v=>{await api("/api/savedjobs","POST",Object.assign({src:sp.src,dst:sp.dst},v));toast("Saved")}})};
async function drawQueue(){const el=$("#fqueue");if(el===NOWHERE)return;try{const j=await api("/api/jobs");const l=j.jobs.filter(x=>!x.finished||x.finished>Date.now()/1000-3600).slice(0,8);
 el.innerHTML=l.length?`<section class="card"><div class="row between"><h3>Queue</h3><span class="small muted">Devices are kept awake while jobs run</span></div>${l.map(jobRow).join("")}</section>`:""}catch(e){}}

// ---------- Transfers ----------
// 1.0.3: numbers of a transfer. A website backup finds files as it goes, so its total is an
// estimate ("about") until the end, and it is never at 100% while it still works.
function xferPct(j){const p=j.total?100*j.done/j.total:0;return j.finished?p:Math.min(p,j.mode==="website"?99:100)}
function xferNums(j){if(j.mode==="website"&&!j.finished&&!(j.done>0))return "nothing received yet";return `${pct(xferPct(j))} · ${bytes(j.done)} of ${j.totalEst&&!j.finished?"about ":""}${bytes(j.total)}`}
function xferLeft(j){return j.speed>0&&j.total>j.done&&j.phase!=="joining"?" · "+(j.totalEst?"about ":"")+dur((j.total-j.done)/j.speed)+" left":""}
function jobRow(j){const p=xferPct(j),st=j.status;
 // 0.9.8: a File Drop send or receive (a guest's browser on the other end): shown, not controlled from here
 if(j.source==="filedrop")return `<div class="col trow" style="gap:6px"><div class="row between nowrap"><div class="grow" style="min-width:0"><b class="mq"><span>${esc(j.name)}</span></b><p class="small muted ell">${esc(j.path||"File Drop")} · on ${esc(j.nodeName)}</p></div><span class="pill acc">${esc(cap(st))}</span></div>
  ${barHTML(p,100,101)}<div class="row between small muted"><span>${pct(p)} · ${bytes(j.done)} of ${bytes(j.total)} · ${j.filesDone}/${j.files} files${j.current?" · "+esc(j.current):""}</span><span>${j.speed?rate(j.speed)+(j.total>j.done?" · "+dur((j.total-j.done)/j.speed)+" left":""):""}</span></div>
  <div class="row" style="gap:6px"><button class="btn sm" data-act="go" data-arg="drop">${svg("share",14)}Open File Drop</button></div></div>`;
 const route=`${esc((j.src||[]).map(locLabel).join(", ").slice(0,90))} → ${esc(locLabel(j.dst))}`;
 const att=j.attention?`<div class="banner warn"><div class="grow"><b>${esc(j.attention.msg)}</b></div>${j.attention.kind==="human"?`<button class="btn sm pri" data-act="webHuman" data-id="${esc(j.id)}" data-node="${esc(j.node)}" data-url="${esc(j.attention.url||"")}" data-nodename="${esc(j.nodeName||"")}">Open the page</button>`:""}${j.attention.kind==="install"?`<button class="btn sm pri" data-act="webToolInstall" data-node="${esc(j.node)}">Install yt-dlp</button>`:""}${(j.attention.options||[]).map(o=>`<button class="btn sm ${o==="cancel"?"danger":""}" data-act="jobans" data-arg="${esc(o)}" data-id="${esc(j.id)}" data-node="${esc(j.node)}" data-item="${esc(j.attention.item||"")}">${{choose:"Choose path",skip:"Skip item",cancel:"Cancel",retry:"Try again"}[o]||esc(o)}</button>`).join("")}</div>`:"";
 const acts=j.finished?`<button class="btn sm" data-act="jobact" data-arg="rerun" data-id="${esc(j.id)}" data-node="${esc(j.node)}">Run again</button><button class="btn sm ghost" data-act="jobact" data-arg="remove" data-id="${esc(j.id)}" data-node="${esc(j.node)}">Remove</button>`
  :`${st==="paused"?`<button class="btn sm" data-act="jobact" data-arg="resume" data-id="${esc(j.id)}" data-node="${esc(j.node)}">${svg("play",14)}Resume</button>`:`<button class="btn sm" data-act="jobact" data-arg="pause" data-id="${esc(j.id)}" data-node="${esc(j.node)}">${svg("pause",14)}Pause</button>`}${st==="queued"?`<button class="btn sm ghost" data-act="jobact" data-arg="up" data-id="${esc(j.id)}" data-node="${esc(j.node)}" aria-label="Move up">↑</button>`:""}<button class="btn sm danger" data-act="jobact" data-arg="cancel" data-id="${esc(j.id)}" data-node="${esc(j.node)}">Cancel</button>`;
 const pill={running:"acc",done:"good",failed:"crit",attention:"warn",canceled:"",queued:"",waiting:"acc",paused:"warn"}[st]||"";
 return `<div class="col trow" style="gap:6px">${att}<div class="row between nowrap"><div class="grow" style="min-width:0"><b class="mq"><span>${esc(j.name)}</span></b><p class="small muted" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${route} · on ${esc(j.nodeName)}</p>${j.path?`<p class="xs muted" title="How the data travels">${svg("hub",12)} ${esc(j.path)}</p>`:""}</div><span class="pill ${pill}">${esc(cap(st))}</span></div>
 ${!j.finished||st==="done"?barHTML(p,100,101):""}<div class="row between small muted"><span>${!j.finished&&!j.total&&!j.files?esc(j.current||(st==="queued"?"Waiting for its turn (two transfers run at a time on a device)":"Getting ready…")):`${xferNums(j)} · ${j.filesDone}/${j.files} files${j.skipped?` · ${j.skipped} skipped`:""}${j.resumed?" · resumed from partial file":""}`}</span><span>${j.phase==="verifying"&&!j.finished?`<span class="spin"></span> Checking the copy of ${esc(j.current||"")} on the destination`:j.phase==="joining"&&!j.finished?`<span class="spin"></span> Joining the pieces of ${esc(j.current||"a video")}`:st==="running"&&j.speed?rate(j.speed)+xferLeft(j)+(j.mode==="website"&&j.current?" · "+esc(j.current):""):j.finished?when(j.finished):esc(j.current||"")}</span></div>
 ${j.error?`<p class="small crit">${esc(j.error)}</p>`:""}<div class="row" style="gap:6px">${acts}<button class="btn sm ghost" data-act="joblog" data-id="${esc(j.id)}">Details</button></div></div>`}
S.jobs=[];
VIEWS.transfers=V=>{const t=S.sub||"active";
 V.innerHTML=head("Transfers","Jobs run on the devices themselves; this page only shows them")+tabs([["active","Active"],["scheduled","Saved and scheduled"],["backups","PC backups"],["done","Done"]],t)+`<section class="card" id="jl"><p class="empty">Loading…</p></section>`;
 if(t==="scheduled")return drawSaved();
 if(t==="backups")return drawBackups();
 every(3000,async()=>{try{const r=await api("/api/jobs");S.jobs=r.jobs;if(S.view!=="transfers")return;const l=r.jobs.filter(j=>t==="done"?!!j.finished:!j.finished);
  const att=l.filter(j=>j.status==="attention").length;$("#jl").innerHTML=(t==="done"&&l.length?`<div class="row between"><span class="small muted">Finished transfers are removed after 30 days, oldest first.</span><button class="btn sm ghost danger" data-act="jobsclear">${svg("trash",14)}Clear</button></div>`:"")+(t==="active"&&att?`<p class="small warn">${att} need${att===1?"s":""} attention</p>`:"")+(l.length?l.map(jobRow).join(""):`<p class="empty">${t==="done"?"No finished transfers yet.":`Nothing running. Start a copy from Files.<br><button class="btn pri sm" data-act="go" data-arg="files" style="margin-top:10px">Open Files</button>`}</p>`);if(window.marquee)marquee($("#jl"))}catch(e){}})};
ACT.jobact=async(a,b)=>{if(a==="cancel"&&!await confirmDo("Cancel this transfer? Files already copied stay where they are.","Cancel transfer",true))return;await api("/api/jobs/action","POST",{id:b.dataset.id,node:b.dataset.node,action:a});toast("Done");drawQueue()};
ACT.jobans=async(a,b)=>{let path="";if(a==="choose"){const r=await dialog({title:"Choose the new path",body:`<p class="small">The item <span class="mono">${esc(b.dataset.item)}</span> is missing. Enter its new location (same folder or storage, a path inside it).</p>`,fields:[{key:"path",label:"New location",value:b.dataset.item,wide:true}],ok:"Use this path"});if(!r)return;path=r.path}
 await api("/api/jobs/action","POST",{id:b.dataset.id,node:b.dataset.node,action:a,path});toast("Sent")};
// each device keeps its own jobs, so each one holding finished transfers is asked to clear them
ACT.jobsclear=async()=>{if(!await confirmDo("Clear all finished transfers from the list? Copied files are not touched.","Clear",true))return;
 const nodes=[...new Set((S.jobs||[]).filter(j=>j.finished).map(j=>j.node))];
 const r=await Promise.allSettled(nodes.map(node=>api("/api/jobs/action","POST",{node,action:"clear"})));
 const bad=r.findIndex(x=>x.status==="rejected");toast(bad<0?"Cleared":nodeName(nodes[bad])+": "+r[bad].reason.message,6000);route()};
ACT.joblog=async(a,b)=>{const id=a||b.dataset.id;
 // the list this row came from may not be S.jobs (Home, the floating Transfers window)
 let j=(S.jobs||[]).find(x=>x.id===id);if(!j){S.jobs=(await api("/api/jobs")).jobs;j=S.jobs.find(x=>x.id===id)}
 if(!j){toast("This transfer is no longer in the list");return}dialog({title:j.name,wide:true,cancel:"Close",body:`<dl class="kv"><dt>From</dt><dd>${(j.src||[]).map(x=>esc(locLabel(x))).join("<br>")}</dd><dt>To</dt><dd>${esc(locLabel(j.dst))}</dd><dt>Runs on</dt><dd>${esc(j.nodeName)}</dd><dt>Started by</dt><dd>${esc(j.owner)} (${esc(j.source||"user")})</dd><dt>Mode</dt><dd>${esc(j.mode)} · if exists: ${esc(j.conflict)} · hash check ${j.verify?"on":"off"}</dd></dl><pre>${esc((j.log||[]).join("\n"))||"No log yet"}</pre>`})};
async function drawSaved(){try{const [s,sc]=await Promise.all([api("/api/savedjobs"),canAny("sched.view")?api("/api/schedules"):Promise.resolve({schedules:[]})]);
 $("#jl").innerHTML=`<h3>Saved jobs</h3>${s.jobs.length?s.jobs.map(x=>`<div class="row between trow"><div class="grow"><b>${esc(x.spec.name)}</b><p class="small muted">${esc((x.spec.src||[]).map(locLabel).join(", "))} → ${esc(locLabel(x.spec.dst))} · ${esc(x.spec.mode)}</p></div><button class="btn sm" data-act="runsaved" data-arg="${esc(x.id)}">${svg("play",14)}Run now</button><button class="btn sm ghost danger" data-act="delsaved" data-arg="${esc(x.id)}">Delete</button></div>`).join(""):'<p class="small muted">None yet. In Files, select items and choose Save as job.</p>'}
 <h3 style="margin-top:12px">Schedules</h3>${sc.schedules.length?sc.schedules.map(x=>`<div class="row between trow"><div><b>${esc(x.sched.name)}</b><p class="small muted">${esc(schedText(x.sched.when))} · next ${x.next>0?when(x.next):"–"}</p></div><span class="pill ${x.sched.enabled?"good":""}">${x.sched.enabled?"On":"Off"}</span></div>`).join(""):'<p class="small muted">No schedules. Add them in Admin › Schedules.</p>'}`}catch(e){$("#jl").innerHTML=`<p class="empty">${esc(e.message)}</p>`}}
ACT.runsaved=async a=>{const j=await api("/api/savedjobs/run","POST",{id:a});toast("Started on "+(j.nodeName||""));go("transfers")};
ACT.delsaved=async a=>{if(await confirmDo("Delete this saved job?","Delete",true)){await api("/api/savedjobs?id="+a,"DELETE");drawSaved()}};
function schedText(w){if(!w)return"";const D=["Sun","Mon","Tue","Wed","Thu","Fri","Sat"];switch(w.type){case"daily":return"Every day at "+w.time;case"weekly":return(w.days||[]).map(d=>D[d]).join(", ")+" at "+w.time;case"interval":return"Every "+w.every+" min";case"once":return"Once, "+when(w.at);case"idle":return"When idle for "+w.idle+" min"}return w.type}

// open a file on the Windows PC it lives on, then offer to close what opened
function openablePC(loc){const p=(loc||"").split("/");if(p[0]!=="n")return null;const n=nodeById(p[1]);return n&&n.os==="windows"&&n.online&&can("procs.control",n.id)?n:null}
ACT.paneOpenPC=async a=>{const P=F.panes[+a],nm=[...P.sel][0],pc=openablePC(P.loc);toast("Opening "+nm+" on "+pc.name+"…");
 const r=await api("/api/fs/open","POST",{loc:joinLoc(P.loc,nm)});
 const info=r.pid?`<dl class="kv"><dt>App</dt><dd>${esc(r.name)}</dd>${r.title?`<dt>Window</dt><dd>${esc(r.title)}</dd>`:""}<dt>Process ID</dt><dd>${r.pid}</dd></dl>${r.new?"":`<p class="small warn">${esc(r.name)} was already running, so the file opened in it. Closing it closes everything open in ${esc(r.name)}.</p>`}`:`<p class="small muted">Windows didn't say which app opened it. Close it from Tasks if you need to.</p>`;
 const close=r.pid&&!r.exited;
 if(await dialog({title:"Opened on "+pc.name,body:`<p><b>${esc(r.file||nm)}</b></p>${info}`,cancel:close?"Leave it open":"OK",ok:close?"Close "+r.name:null,okDanger:true}))
  {await api("/api/processes/action","POST",{pid:r.pid,action:"kill"},pc.id);toast("Closed "+r.name+" on "+pc.name)}};

// Update index (0.6.3): now on an awake device; a sleeping one is woken first, then stays on or goes back to sleep
async function indexNode(id,wake,sleepAfter,i){const n=nodeById(id)||{name:id};
 if(wake){const r=await api("/api/waketask","POST",{id,kind:"index",sleep:!!sleepAfter});toast(r.message,10000);return} // the Cluster Master runs it (waketask.go)
 toast("Indexing "+n.name+"…");const r=await api("/api/index/refresh","POST",{},id);toast(n.name+" indexed: "+r.entries+" items",6000);loadPane(i)}
ACT.paneIndex=async a=>{const i=+a,id=F.panes[i].loc.split("/")[1],n=nodeById(id)||{name:id};
 if(n.online){indexNode(id,false,false,i).catch(e=>toast(e.message));return}
 dialog({title:"Update the index of "+n.name,cancel:"Cancel",body:`<p class="small">${esc(n.name)} is asleep. Wake it to read its folders again.</p>`,
  extra:`<button class="btn pri" type="button" id="ix1">Wake › Index › Stay on</button><button class="btn" type="button" id="ix2">Wake › Index › Sleep</button>`,
  init:d=>{d.querySelector("#ix1").onclick=e=>{e.preventDefault();d.close();indexNode(id,true,false,i).catch(x=>toast(x.message))};d.querySelector("#ix2").onclick=e=>{e.preventDefault();d.close();indexNode(id,true,true,i).catch(x=>toast(x.message))}}})};

// ---------- archives (0.6.6) ----------
// See inside a .zip, .tar(.gz/.bz2), .gz (and .7z/.rar where 7-Zip is installed), tick what to
// take out, and pick where it goes: any device or storage. The device that holds the archive
// extracts it and sends the files there, as a transfer.
// 0.7.7: RAR volumes too (name.part2.rar, name.r00): any of them opens the whole set
const isArchive=n=>/\.(zip|tar|tgz|tbz2?|txz|tzst|gz|xz|7z|rar|r\d{2,3}|iso|cab|cpio|lzh)$/i.test(n)||/\.tar\.(gz|bz2|xz|zst)$/i.test(n);
ACT.paneArchive=a=>{const P=F.panes[+a],f=P.ents.find(e=>P.sel.has(e.name)&&!e.dir);if(f)archiveOpen(joinLoc(P.loc,f.name),F.panes[1-(+a)].loc||P.loc)};
async function archiveOpen(loc,dstDefault){const name=loc.split("/").pop(),stem=name.replace(/\.part\d+\.rar$/i,"").replace(/\.(tar\.(gz|bz2|xz|zst)|tgz|tbz2?|txz|tzst|zip|tar|gz|xz|7z|rar|r\d{2,3}|iso|cab|cpio|lzh)$/i,"");
 const sel=new Set();let ents=[];
 dialog({title:name,wide:true,ok:"Extract",body:`<div id="arcl"><p class="small"><span class="spin"></span> Reading the archive on ${esc(locLabel(loc.split("/").slice(0,3).join("/")))}…</p></div>
  <h4 style="margin-top:10px">Extract to</h4><div class="row end"><label class="f grow">Device or storage<select id="arcroot">${rootOptions(dstDefault)}</select></label><label class="f grow">Folder in it (empty = its top)<input id="arcsub" value="${esc(dstDefault.split("/").slice(dstDefault.startsWith("n/")?3:2).join("/"))}" placeholder="e.g. Downloads"></label></div>
  <label class="chk"><input type="checkbox" id="arcnew" checked><span>Into a new folder named <b>${esc(stem)}</b></span></label>
  <div class="row end">${fieldHTML({key:"conflict",label:"When a file already exists",type:"select",value:"skip",options:[["skip","Skip it"],["overwrite","Replace it"],["keepboth","Keep both"],["newer","Replace if the archive's is newer"]]})}</div>
  <p class="xs muted">${esc(locLabel(loc.split("/").slice(0,3).join("/")))} does the work: it reads the archive and sends the files to the destination, even on another device.</p>`,
  init:async d=>{const L=d.querySelector("#arcl");let r;try{r=await api("/api/fs/archive?loc="+encodeURIComponent(loc))}catch(e){L.innerHTML=`<div class="banner crit"><span class="grow small">${esc(e.message)}</span></div>`;return}
   ents=r.entries;const files=ents.filter(e=>!e.dir).length;
   // the top-level entries: ticking all of them chooses everything (0.7.7)
   const tops=ents.filter(e=>!e.name.includes("/")).map(e=>e.name);
   const draw=()=>{const covered=n=>[...sel].some(s=>n===s||n.startsWith(s+"/"));const cnt=ents.filter(e=>!e.dir&&(sel.size===0||covered(e.name)));
    L.innerHTML=`<div class="row between small"><span>${files.toLocaleString()} files · ${mb(r.total)} unpacked${r.more?" · showing the first 20,000":""}</span><span class="muted">${sel.size?`${cnt.length} chosen · ${mb(cnt.reduce((a,e)=>a+Math.max(0,e.size),0))}`:"Nothing ticked: everything is extracted"}</span></div>
    <div class="filelist" style="max-height:44vh" data-nochkall><table class="small"><thead><tr><th style="width:28px"><input type="checkbox" data-aeall ${sel.size&&tops.every(t=>sel.has(t))?"checked":sel.size?"data-mixed":""} aria-label="Choose everything"></th><th>Name</th><th class="r">Size</th><th class="r">Changed</th></tr></thead><tbody>${ents.map((e,k)=>{const depth=e.name.split("/").length-1,base=e.name.split("/").pop(),on=covered(e.name);
     return `<tr><td style="width:28px"><input type="checkbox" data-ae="${k}" ${on?"checked":""} ${on&&!sel.has(e.name)?"disabled":""} aria-label="Choose ${esc(e.name)}"></td><td style="padding-left:${8+depth*16}px"><div class="fname">${svg(e.dir?"folder":"file",16)}<span>${esc(base)}</span></div></td><td class="r muted">${e.dir?"":e.size<0?"?":mb(e.size)}</td><td class="r muted">${e.mod?day(e.mod):""}</td></tr>`}).join("")}</tbody></table></div>`};
   draw();L.addEventListener("change",e=>{if(e.target.closest("[data-aeall]")){const all=tops.length&&tops.every(t=>sel.has(t));sel.clear();if(!all)tops.forEach(t=>sel.add(t));draw();return}const x=e.target.closest("[data-ae]");if(!x)return;const n=ents[+x.dataset.ae].name;x.checked?sel.add(n):sel.delete(n);
    if(x.checked)[...sel].forEach(s=>{if(s!==n&&s.startsWith(n+"/"))sel.delete(s)});draw()})},
  onOk:async(v,d)=>{const root=d.querySelector("#arcroot").value,sub=d.querySelector("#arcsub").value.trim().replace(/^\/+|\/+$/g,"");
   const dst=[root,sub,d.querySelector("#arcnew").checked?stem:""].filter(Boolean).join("/");
   await api("/api/jobs","POST",{mode:"extract",src:[loc],dst,entries:[...sel],conflict:v.conflict,wake:true});
   toast("Extracting on "+locLabel(loc.split("/").slice(0,3).join("/"))+". Follow it in Transfers.",6000);pollActivity&&pollActivity()}})}

// ---------- a phone in Files (0.6.9) ----------
// A phone is a destination: what is copied to it waits on the site, and the phone downloads
// it into Downloads/Action Tunnel the next time its app is open. Its own files are opened
// in the app on the phone (Files › This phone), so as a source it lists what waits for it.
// 0.7.4: the phone's own files too, when its owner allowed browsing (read only, the app must be open)
const phoneTabs=(i,cur)=>`<div class="row" style="gap:6px;margin:6px 0">${[["files","Files on the phone"],["inbox","Waiting for the phone"]].map(([k,l])=>`<button class="btn sm ${cur===k?"pri":"ghost"}" data-act="phoneTab" data-arg="${k}" data-pane="${i}">${l}</button>`).join("")}</div>`;
ACT.phoneTab=(k,b)=>{const P=F.panes[+b.dataset.pane];P.ptab=k;P.ppath="";phonePane(+b.dataset.pane)};
ACT.phoneGo=(p,b)=>{const P=F.panes[+b.dataset.pane];P.ppath=p;phonePane(+b.dataset.pane)};
async function phoneFiles(i,dev,ph){const P=F.panes[i],el=$("#pane"+i),path=P.ppath||"";
 el.innerHTML=paneHead(i)+phoneTabs(i,"files")+`<div class="filelist"><p class="empty"><span class="spin"></span> Asking ${esc(ph.name.split(" (")[0])}… the Action Tunnel app must be open on the phone.</p></div>`;
 let r;try{r=await api(`/api/phonefs?dev=${encodeURIComponent(dev)}&op=list&path=${encodeURIComponent(path)}`)}catch(e){if(P.ppath!==path)return;el.querySelector(".filelist").innerHTML=`<div class="banner warn small">${svg("warn",16)}<span class="grow">${esc(e.message)}</span><button class="btn sm" data-act="phoneGo" data-arg="${esc(path)}" data-pane="${i}">Try again</button></div>`;return}
 if((P.ppath||"")!==path||P.ptab!=="files")return;
 const up=path.includes("/")?path.slice(0,path.lastIndexOf("/")):"",parts=path?path.split("/"):[];
 const rows=!path?(r.roots||[]).map(x=>`<tr><td><button class="lnk fname" data-act="phoneGo" data-arg="${esc(x.key)}" data-pane="${i}">${svg("folder",18)}<span>${esc(x.name)}</span></button></td><td></td><td></td></tr>`):
  (r.entries||[]).map(e=>{const p=path+"/"+e.name;return e.dir?`<tr><td><button class="lnk fname" data-act="phoneGo" data-arg="${esc(p)}" data-pane="${i}">${svg("folder",18)}<span>${esc(e.name)}</span></button></td><td></td><td class="r small muted">${e.mod?ago(e.mod):""}</td></tr>`
   :`<tr><td><a class="fname" href="/api/phonefs?dev=${encodeURIComponent(dev)}&op=read&path=${encodeURIComponent(p)}" download="${esc(e.name)}" title="Download from the phone">${ficon(e,18)}<span>${esc(e.name)}</span></a></td><td class="r small">${bytes(e.size)}</td><td class="r small muted">${e.mod?ago(e.mod):""}</td></tr>`});
 const crumb=path?`<div class="row small" style="gap:4px;margin:4px 0"><button class="btn sm ghost" data-act="phoneGo" data-arg="${esc(up)}" data-pane="${i}" title="Up">${svg("up",14)}</button><span class="muted ell">${esc(ph.name.split(" (")[0])} › ${parts.map((x,k)=>k===0?esc(((r.roots||[]).find(o=>o.key===x)||{}).name||x):esc(x)).join(" › ")}</span></div>`:"";
 el.querySelector(".filelist").outerHTML=crumb+`<div class="filelist"><table><thead><tr><th>Name</th><th class="r">Size</th><th class="r">Changed</th></tr></thead><tbody>${rows.length?rows.join(""):`<tr><td colspan="3" class="empty">${path?"Empty folder":"Nothing shared on the phone yet. On the phone, pick folders in Files › This phone, or turn on all-files access."}</td></tr>`}</tbody></table></div><p class="xs muted">Read only. Click a file to download it from the phone.</p>`}
async function phonePane(i){const P=F.panes[i],el=$("#pane"+i),gen=P.gen,loc=P.loc,dev=loc.split("/")[1],ph=(F.roots.phones||[]).find(x=>x.id===dev)||{name:"Phone"};
 if(P.ptab==="files")return phoneFiles(i,dev,ph);
 el.innerHTML=paneHead(i)+`<div class="filelist"><p class="empty">Loading…</p></div>`;P.ents=[];
 let r;try{r=await api("/api/inbox?device="+encodeURIComponent(dev))}catch(e){if(P.gen!==gen||P.loc!==loc)return;el.querySelector(".filelist").innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 if(P.gen!==gen||P.loc!==loc)return;
 const items=(r.items||[]).flatMap(x=>x.items.map(it=>({it,by:x.by,at:x.created,id:x.id})));
 el.querySelector(".filelist").outerHTML=phoneTabs(i,"inbox")+`<div class="banner small"><span class="grow">Copy files here and <b>${esc(ph.name)}</b> downloads them into Downloads/Action Tunnel the next time its app is open. To send files from the phone, use Files › This phone in the app.</span></div>
  <div class="filelist fdrop" data-pane="${i}"><table><thead><tr><th>Waiting for the phone</th><th class="r">Sent</th></tr></thead><tbody>${items.length?items.map(x=>`<tr><td><div class="fname">${ficon({name:x.it},18)}<span title="${esc(locLabel(x.it))}">${esc(x.it.split("/").pop())}</span></div></td><td class="r small muted">${ago(x.at)}</td></tr>`).join(""):'<tr><td colspan="2" class="empty">Nothing waiting. Copy or drag files here.</td></tr>'}</tbody></table></div><div class="row small" id="pact${i}"></div><div id="pinfo${i}"></div>`;
 paneActions(i)}
async function sendToPhone(sp){const dev=sp.dst.split("/")[1];if(!await confirmDo(`Send ${sp.src.length} item(s) from <b>${esc(sp.srcLabel)}</b> to <b>${esc(sp.dstLabel)}</b>? The phone downloads them the next time its app is open.`,"Send"))return;
 const r=await api("/api/inbox","POST",{device:dev,items:sp.src});toast("Sent to "+r.phone);F.panes[sp.side].sel.clear();drawPane(sp.side);loadPane(1-sp.side)}

// ---------- viewer (0.6.9): photos and videos in the folder, Left and Right for the next ----------
ACT.fview=(a,b)=>{const i=+b.dataset.pane;
 // 0.8.2b: video and music open in the media player window (as a double-click does), from the play button and right-click › Play too
 if(!IN_DSM&&!b.dataset.inline&&/^(video|audio)$/.test(fkind(a))&&poppable(a)){mediaPop(i,a);return}
 const P=b.P||F.panes[i],list=P.ents.filter(e=>!e.dir&&viewable(e.name)&&fileMatch(P.filter,e.name));let k=Math.max(0,list.findIndex(e=>e.name===a));
 let v=document.getElementById("fviewer");if(v)v.remove();v=document.createElement("div");v.id="fviewer";v.setAttribute("role","dialog");v.setAttribute("aria-label","Viewer");v.tabIndex=-1;document.body.appendChild(v);
 const src=e=>"/api/fs/read?preview=1&loc="+encodeURIComponent(joinLoc(P.loc,e.name));
 const show=()=>{const e=list[k],kind=fkind(e.name);
  v.innerHTML=`<div class="fvtop"><span class="ell"><b>${esc(e.name)}</b> <span class="muted small">${k+1} of ${list.length} · ${bytes(e.size)}</span></span><span class="row nowrap" style="gap:4px"><a class="btn sm ghost" href="${src(e).replace("preview=1&","")}" download="${esc(e.name.split("/").pop())}" title="Download">${svg("download",16)}</a><button class="btn sm ghost" data-fv="x" aria-label="Close">${svg("x",18)}</button></span></div>
   <div class="fvbody">${kind==="image"?`<img src="${src(e)}" alt="${esc(e.name)}">`:kind==="video"?`<video src="${src(e)}" controls autoplay playsinline></video>`:`<audio src="${src(e)}" controls autoplay></audio>`}</div>
   ${list.length>1?`<button class="fvnav prev" data-fv="p" aria-label="Previous">${svg("back",28)}</button><button class="fvnav next" data-fv="n" aria-label="Next">${svg("back",28)}</button>`:""}`;
  const im=v.querySelector(".fvbody img,.fvbody video");if(im)im.onerror=()=>{v.querySelector(".fvbody").innerHTML='<p style="color:#eee">This file can\'t be shown here. Use the download button above.</p>'};
  // the next picture loads ahead
  const nx=list[(k+1)%list.length];if(nx&&fkind(nx.name)==="image"){const im=new Image();im.src=src(nx)}};
 const close=()=>{v.remove();removeEventListener("keydown",key,true)};
 const step=d=>{k=(k+d+list.length)%list.length;show()};
 const key=e=>{if(!document.getElementById("fviewer")||e.target.closest&&e.target.closest(".wtbmp"))return;if(e.key==="ArrowRight"){e.preventDefault();step(1)}else if(e.key==="ArrowLeft"){e.preventDefault();step(-1)}else if(e.key==="Escape"){e.preventDefault();close()}};
 v.addEventListener("click",e=>{const b=e.target.closest("[data-fv]");if(b){const x=b.dataset.fv;x==="x"?close():step(x==="n"?1:-1)}else if(e.target===v||e.target.classList.contains("fvbody"))close()});
 let tx=0;v.addEventListener("touchstart",e=>{tx=e.touches[0].clientX},{passive:true});v.addEventListener("touchend",e=>{const dx=e.changedTouches[0].clientX-tx;if(Math.abs(dx)>60)step(dx<0?1:-1)});
 addEventListener("keydown",key,true);show();v.focus()};

// ---------- drag and drop between the panes (0.6.9) ----------
// Drag files or folders from one pane: over a folder, they go into that folder; anywhere
// else in a pane, into the folder it shows. A label follows the pointer: "Place in …".
// On release, choose Move or Copy. Files dragged in from the computer are uploaded.
const FD={src:null};
function dragTip(t,x,y){let el=document.getElementById("fdtip");if(!t){if(el)el.remove();return}if(!el){el=document.createElement("div");el.id="fdtip";document.body.appendChild(el)}el.textContent=t;el.style.left=(x+16)+"px";el.style.top=(y+18)+"px"}
function dropTarget(e){const pane=e.target.closest(".pane");if(!pane)return null;const i=+pane.id.slice(4),P=F.panes[i];if(!P||!P.loc)return null;
 const tr=e.target.closest("tr[data-dir]");const name=tr?tr.dataset.ent:"";
 if(tr&&FD.src&&FD.src.pane===i&&FD.src.names.includes(name))return {i,loc:P.loc,label:locLabel(P.loc).split(" / ").pop(),self:true};
 return tr?{i,loc:joinLoc(P.loc,name),label:name,tr}:{i,loc:P.loc,label:P.loc.startsWith("p/")?locLabel(P.loc):(P.loc.split("/").length>(P.loc.startsWith("n/")?3:2)?P.loc.split("/").pop():locLabel(P.loc))}}
document.addEventListener("dragstart",e=>{const tr=e.target.closest&&e.target.closest(".pane tr[data-ent]");if(!tr)return;const i=+tr.dataset.pane,P=F.panes[i];
 if(!P.sel.has(tr.dataset.ent)){P.sel=new Set([tr.dataset.ent]);$$(`#pane${i} tr.sel`).forEach(r=>r.classList.remove("sel"));tr.classList.add("sel")}
 FD.src={pane:i,loc:P.loc,names:[...P.sel]};e.dataTransfer.effectAllowed="copyMove";e.dataTransfer.setData("text/plain",FD.src.names.join("\n"));
 const g=document.createElement("div");g.className="fdghost";g.textContent=FD.src.names.length>1?FD.src.names.length+" items":FD.src.names[0];document.body.appendChild(g);e.dataTransfer.setDragImage(g,10,10);setTimeout(()=>g.remove(),0)});
document.addEventListener("dragover",e=>{if(S.view!=="files"||e.target.closest&&e.target.closest("#xw"))return;const t=dropTarget(e),ext=!FD.src&&[...(e.dataTransfer.types||[])].includes("Files");
 $$(".pane tr.fdover").forEach(r=>r.classList.remove("fdover"));if(!t||(!FD.src&&!ext)||t.self){dragTip("");return}
 if(FD.src&&t.loc===FD.src.loc&&!t.tr){dragTip("");return}
 e.preventDefault();e.dataTransfer.dropEffect=FD.src?"move":"copy";if(t.tr)t.tr.classList.add("fdover");dragTip("Place in "+t.label,e.clientX,e.clientY)});
document.addEventListener("dragleave",e=>{if(!e.relatedTarget)dragTip("")});
document.addEventListener("dragend",()=>{FD.src=null;dragTip("");$$(".pane tr.fdover").forEach(r=>r.classList.remove("fdover"))});
document.addEventListener("drop",async e=>{if(S.view!=="files"||e.target.closest&&e.target.closest("#xw"))return;const t=dropTarget(e);dragTip("");$$(".pane tr.fdover").forEach(r=>r.classList.remove("fdover"));if(!t||t.self)return;
 if(!FD.src){const fl=[...(e.dataTransfer.files||[])];if(!fl.length)return;e.preventDefault();if(t.loc.startsWith("p/")){toast("Copy files to the phone from a device or storage");return}
  // 0.7.6: files from the computer ask too. Move is offered in the Windows app, which can put
  // the originals in the Recycle Bin once every upload has finished; a browser cannot.
  const paths=WV?await wvFilePaths(fl):null;
  const r=await moveCopyDialog(`Upload to ${t.label}`,`<p class="small">${fl.length>1?fl.length+" files":`<b>${esc(fl[0].name)}</b>`} from this computer<br>into <b>${esc(locLabel(t.loc))}</b></p>${paths?'<p class="xs muted">Move puts the originals in the Recycle Bin once the upload has finished.</p>':""}`,!paths);
  if(!r)return;const P=F.panes[t.i],keep=P.loc;P.loc=t.loc;const ok=await uploadFiles(t.i,fl);if(t.tr){P.loc=keep;loadPane(t.i)}
  if(ok&&r.mode==="move"&&paths&&paths.length===fl.length){WV.postMessage("win:recycle:"+JSON.stringify(paths));toast("Uploaded; the originals are in the Recycle Bin",5000)}return}
 e.preventDefault();const src=FD.src;FD.src=null;if(t.loc===src.loc)return;
 const items=src.names.map(n=>joinLoc(src.loc,n));
 if(t.loc.startsWith("p/")){await sendToPhone({src:items,dst:t.loc,srcLabel:locLabel(src.loc),dstLabel:locLabel(t.loc),side:src.pane});return}
 if(src.loc.startsWith("p/"))return;
 const r=await moveCopyDialog(`Place in ${t.label}`,`<p class="small">${src.names.length>1?src.names.length+" items":`<b>${esc(src.names[0])}</b>`} from <b>${esc(locLabel(src.loc))}</b><br>into <b>${esc(locLabel(t.loc))}</b></p>`);
 if(!r)return;try{const j=await api("/api/jobs","POST",{src:items,dst:t.loc,mode:r.mode,conflict:"keepboth",verify:true,wake:true});toast((r.mode==="move"?"Moving":"Copying")+" on "+(j.nodeName||"")+". Follow it in Transfers.",5000);F.panes[src.pane].sel.clear();drawQueue();setTimeout(()=>{loadPane(0);loadPane(1)},2500)}catch(err){toast(err.message,6000)}});

// ---------- Files 0.7.0: columns, names, right-click, text, archives, previews ----------
// Column widths: Size and Modified keep the width they are given (dragged at the right edge
// of the column before them), so a long name never pushes them away; the name takes the rest.
const FCOL_DEF={ext:64,size:96,mod:108};let FCOLS={};try{FCOLS=JSON.parse(localStorage.getItem("at_fcols")||"{}")}catch(e){}
const fcol=k=>Math.max(56,Math.min(420,FCOLS[k]||FCOL_DEF[k]));
document.addEventListener("pointerdown",e=>{const h=e.target.closest(".ftable .colrs");if(!h)return;e.preventDefault();e.stopPropagation();const k=h.dataset.col,x0=e.clientX,w0=fcol(k);
 const set=w=>{FCOLS[k]=w;document.querySelectorAll(".ftable").forEach(t=>{const c=t.querySelectorAll("col");c[{ext:2,size:3,mod:4}[k]].style.width=fcol(k)+"px"})};
 const mv=ev=>set(Math.max(56,Math.min(420,w0-(ev.clientX-x0))));
 const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);document.body.classList.remove("colresizing");try{localStorage.setItem("at_fcols",JSON.stringify(FCOLS))}catch(_){}};
 document.body.classList.add("colresizing");addEventListener("pointermove",mv);addEventListener("pointerup",up)},true);
document.addEventListener("dblclick",e=>{const h=e.target.closest(".ftable .colrs");if(!h)return;delete FCOLS[h.dataset.col];try{localStorage.setItem("at_fcols",JSON.stringify(FCOLS))}catch(_){}drawPane(0);drawPane(1)});
// a name too long for its column scrolls by while the mouse is over it
document.addEventListener("mouseover",e=>{const sp=e.target.closest(".filelist .fname > span, .filelist .fname a > span");if(!sp||sp.dataset.sc)return;const over=sp.scrollWidth-sp.clientWidth;if(over<=4)return;
 sp.dataset.sc="1";sp.classList.add("fscroll");const inner=document.createElement("i");inner.textContent=sp.textContent;sp.textContent="";sp.appendChild(inner);
 inner.style.setProperty("--sx",-over-8+"px");inner.style.animationDuration=Math.max(3,over/40)+"s";
 const off=()=>{sp.removeEventListener("mouseleave",off);sp.textContent=inner.textContent;sp.classList.remove("fscroll");delete sp.dataset.sc};sp.addEventListener("mouseleave",off)});

// what a file is, for the right-click menu
const TEXTRE=/\.(txt|log|md|markdown|json|csv|tsv|ini|cfg|conf|config|xml|ya?ml|toml|nfo|srt|ass|vtt|bat|cmd|ps1|sh|bash|js|ts|py|go|c|h|cpp|cs|java|kt|rs|html?|css|sql|reg|properties|gitignore|env)$/i;
const isText=n=>TEXTRE.test(n)||!/\.[^./]+$/.test(n);
function ctxClose(){const m=document.getElementById("fctx");if(m)m.remove()}
document.addEventListener("contextmenu",e=>{const tr=e.target.closest(".filelist tr[data-ent]");if(!tr)return;const i=+tr.dataset.pane,P=F.panes[i];if(!P||P.loc.startsWith("p/"))return;e.preventDefault();ctxClose();clearTimeout(FT.t);FT.row=tr;const th=document.getElementById("fthumb");if(th)th.remove();
 const nm=tr.dataset.ent;if(!P.sel.has(nm)){P.sel=new Set([nm]);$("#pane"+i).querySelectorAll("tr[data-ent]").forEach(r=>{const on=r.dataset.ent===nm;r.classList.toggle("sel",on);const c=r.querySelector("input");if(c)c.checked=on});paneActions(i)}
 const sel=P.ents.filter(x=>P.sel.has(x.name)),one=sel.length===1?sel[0]:null,files=sel.filter(x=>!x.dir),k=one&&!one.dir?fkind(one.name):"",it=[];
 const add=(icon,label,fn,cls)=>it.push({icon,label,fn,cls});
 if(one&&one.dir)add("folder","Open folder",()=>ACT.paneCd(joinLoc(P.loc,one.name),{dataset:{pane:i}}));
 if(one&&!one.dir&&!P.cached){
  if((k==="video"||k==="audio")&&viewable(one.name))add("play","Play",()=>ACT.fview(one.name,{dataset:{pane:i}}));
  if(k==="image"&&viewable(one.name))add("image","Open",()=>ACT.fview(one.name,{dataset:{pane:i}}));
  if(isText(one.name)&&!/^(image|video|audio|archive|app|disk)$/.test(k))add("doc","Open",()=>textView(joinLoc(P.loc,one.name),one));
  if(/\.pdf$/i.test(one.name))add("doc","Open",()=>IN_DSM?dsmOpen(P,one.name):mediaPop(i,one.name));
  if(canWatch(P.loc,one.name))add("userplus","Watch Together",()=>wtCreate(joinLoc(P.loc,one.name)));
  if(poppable(one.name)&&!IN_DSM)add("popout","Open in a window",()=>mediaPop(i,one.name));
  if(isArchive(one.name))add("archive","Extract…",()=>archiveOpen(joinLoc(P.loc,one.name),F.panes[1-i].loc||P.loc));
  if(WV&&(k==="video"||k==="audio"))add("play","Open in an app on this PC…",()=>wtOpenWith(joinLoc(P.loc,one.name),one.name));
  if(openablePC(P.loc))add("pc","Open on "+openablePC(P.loc).name,()=>ACT.paneOpenPC(String(i)))}
 if(it.length)it.push(null);
 if(!P.cached&&canAny("files.transfer")&&F.panes[1-i].loc)add("transfers",(i?"← Copy to left":"Copy to right →"),()=>{F.panes[1-i].sel=new Set();ACT.copyto()});
 if(!P.cached&&canAny("files.transfer"))add("archive",sel.length>1?`Create compressed archive of ${sel.length} items…`:"Create compressed archive…",()=>packDialog(i));
 if(files.length&&!P.cached&&canAny("files.download"))add("down","Download",()=>ACT.paneDownload(String(i)));
 if(!P.cached&&navVisible("drop")&&sel.length&&sel.every(x=>/^n\/[^/]+\/./.test(joinLoc(P.loc,x.name))))add("link","Create Send Link",()=>dropSendItems(sel.map(x=>({path:joinLoc(P.loc,x.name),name:x.name,isDir:!!x.dir,size:x.dir?(x.tree||0):x.size}))));
 if(sel.length===1&&!P.cached){it.push(null);add("edit","Rename",()=>ACT.paneRename(String(i)))}
 if(!P.cached)add("trash","Delete",()=>ACT.paneDelete(String(i)),"crit");
 const m=document.createElement("div");m.id="fctx";m.className="ctxmenu";m.setAttribute("role","menu");
 m.innerHTML=it.map((x,n)=>x?`<button role="menuitem" data-n="${n}" class="${x.cls||""}">${svg(x.icon,16)}<span>${esc(x.label)}</span></button>`:'<hr>').join("");
 document.body.appendChild(m);const r=m.getBoundingClientRect();m.style.left=Math.min(e.clientX,innerWidth-r.width-8)+"px";m.style.top=Math.min(e.clientY,innerHeight-r.height-8)+"px";
 m.onclick=ev=>{const b=ev.target.closest("[data-n]");if(!b)return;ctxClose();Promise.resolve(it[+b.dataset.n].fn()).catch(err=>toast(err.message))};
 const f=m.querySelector("button");m.dataset.t=Date.now();if(f)f.focus({preventScroll:true});
 m.onkeydown=ev=>{const bs=[...m.querySelectorAll("button")],k2=bs.indexOf(document.activeElement);if(ev.key==="ArrowDown"){ev.preventDefault();(bs[k2+1]||bs[0]).focus()}else if(ev.key==="ArrowUp"){ev.preventDefault();(bs[k2-1]||bs[bs.length-1]).focus()}else if(ev.key==="Escape")ctxClose()}});
document.addEventListener("pointerdown",e=>{if(!e.target.closest("#fctx"))ctxClose()});addEventListener("blur",ctxClose);
document.addEventListener("scroll",e=>{const m=document.getElementById("fctx");if(m&&!m.contains(e.target)&&Date.now()-(+m.dataset.t||0)>400)ctxClose()},true);

// a text file, read in a window (0.7.0)
async function textView(loc,e){const name=loc.split("/").pop(),url="/api/fs/read?preview=1&loc="+encodeURIComponent(loc),big=e&&e.size>4<<20;
 await dialog({title:name,wide:true,cancel:"Close",extra:`<a class="btn" href="${url.replace("preview=1&","")}" download="${esc(name)}">${svg("download",16)}Download</a>`,
  body:`<p class="xs muted">${esc(locLabel(loc.split("/").slice(0,-1).join("/")))}${e?" · "+bytes(e.size):""}${big?" · the first 4 MB":""}</p><pre class="ftext" tabindex="0"><span class="spin"></span></pre><label class="row xs muted" style="gap:6px;margin-top:6px"><input type="checkbox" data-wrap checked>Wrap long lines</label>`,
  init:async d=>{const pre=d.querySelector(".ftext"),w=d.querySelector("[data-wrap]");w.onchange=()=>{pre.style.whiteSpace=w.checked?"pre-wrap":"pre";pre.style.wordBreak=w.checked?"break-word":"normal"};try{const r=await fetch(url,{credentials:"same-origin",headers:big?{Range:"bytes=0-4194303"}:{}});if(!r.ok)throw new Error((await r.json().catch(()=>({}))).error||"Could not read it ("+r.status+")");
   let t=await r.text();if(t.length>4<<20)t=t.slice(0,4<<20);pre.textContent=t||"(empty)"}catch(err){pre.innerHTML=`<span class="crit">${esc(err.message)}</span>`}}})}

// packing files into one archive (0.7.0): the device that holds them does it, with libarchive
async function packDialog(i){const P=F.panes[i],sel=[...P.sel];if(!sel.length)return;const src=sel.map(n=>joinLoc(P.loc,n));
 const base=sel.length===1?sel[0].replace(/\.[^.]+$/,""):(P.loc.split("/").pop()||"Archive"),dev=locLabel(P.loc.split("/").slice(0,P.loc.startsWith("n/")?3:2).join("/"));
 const r=await dialog({title:"Create compressed archive",ok:"Create",body:`<p class="small muted">${sel.length} item${sel.length>1?"s":""} from ${esc(locLabel(P.loc))}. ${esc(dev)} packs ${sel.length>1?"them":"it"} with libarchive and writes the archive where you choose, even on another device.</p>`,
  fields:[{key:"name",label:"Archive name",value:base,required:true},{key:"format",label:"Format",type:"select",value:"zip",options:[["zip","ZIP (opens everywhere)"],["7z","7z (smallest)"],["tgz","tar.gz"],["txz","tar.xz"],["tbz","tar.bz2"],["tar","tar (not compressed)"],["store","ZIP without compression (fastest)"]]},
   {key:"root",label:"Save on",type:"select",value:P.loc,options:[]},{key:"sub",label:"Folder in it (empty = its top)",browse:{base:"f_root"},value:P.loc.split("/").slice(P.loc.startsWith("n/")?3:2).join("/")},
   {key:"conflict",label:"If it already exists",type:"select",value:"keepboth",options:[["keepboth","Keep both (add a number)"],["overwrite","Replace it"]]}],
  init:d=>{d.querySelector('[name="root"]').innerHTML=rootOptions(P.loc)},
  onOk:async v=>{const ext={zip:".zip",store:".zip","7z":".7z",tgz:".tar.gz",txz:".tar.xz",tbz:".tar.bz2",tar:".tar"}[v.format];let nm=v.name.trim().replace(/[\\/]/g,"_");if(!nm.toLowerCase().endsWith(ext))nm+=ext;
   const dst=[v.root,v.sub.trim().replace(/^\/+|\/+$/g,""),nm].filter(Boolean).join("/");
   await api("/api/jobs","POST",{mode:"compress",format:v.format,src,dst,conflict:v.conflict,wake:true});return {nm}}});
 if(r){toast("Packing "+r.nm+" on "+dev+". Follow it in the queue below.",6000);drawQueue()}}

// a picture or video under the mouse shows a small preview after a moment (0.7.0)
const FT={t:0,row:null};
document.addEventListener("mouseover",e=>{if(e.target.closest("#fthumb.fhelp"))return;const tr=e.target.closest(".filelist tr[data-fn]");if(tr===FT.row)return;FT.row=tr;clearTimeout(FT.t);const old=document.getElementById("fthumb");if(old)old.remove();if(!tr)return;
 const i=+tr.dataset.pane,P=F.panes[i],nm=tr.dataset.fn,k=fkind(nm);if(!P||P.cached||!(k==="image"||k==="video")||!/\.(jpe?g|png|gif|mp4|mkv|avi|mov|wmv|m4v|webm|ts|mpe?g|flv|3gp)$/i.test(nm))return;
 FT.t=setTimeout(()=>{if(FT.row!==tr||document.getElementById("fctx"))return;const b=document.createElement("div");b.id="fthumb";b.innerHTML=`<span class="spin"></span>`;document.body.appendChild(b);
  const r=tr.getBoundingClientRect(),place=()=>{const w=b.offsetWidth,h=b.offsetHeight;b.style.left=Math.min(innerWidth-w-8,Math.max(8,r.left+80))+"px";b.style.top=(r.bottom+h+8>innerHeight?Math.max(8,r.top-h-6):r.bottom+6)+"px"};place();
  const img=new Image();img.alt=nm;img.onload=()=>{if(FT.row!==tr){b.remove();return}b.innerHTML="";b.appendChild(img);place()};img.onerror=async()=>{
   // 0.7.4: a video without ffmpeg on its device explains why, with where to get it
   if(k==="video"){try{const r=await fetch(img.src,{credentials:"same-origin"});const t=await r.text();if(/ffmpeg/i.test(t)&&FT.row===tr){b.classList.add("fhelp");b.innerHTML=missingTool("ffmpeg",P.loc.split("/")[0]==="n"?nodeName(P.loc.split("/")[1]):"");place();return}}catch(_){}}
   b.remove()};
  img.src="/api/fs/thumb?loc="+encodeURIComponent(joinLoc(P.loc,nm))},450)});

// double-click a file (0.7.1): pictures, video, music, PDF and text open in a window of their own
document.addEventListener("dblclick",e=>{const tr=e.target.closest(".filelist tr[data-fn]");if(!tr||e.target.closest("input,button,a"))return;const i=+tr.dataset.pane,P=F.panes[i];if(!P||P.cached)return;
 const nm=tr.dataset.fn;if(poppable(nm)){e.preventDefault();mediaPop(i,nm)}else if(isArchive(nm))archiveOpen(joinLoc(P.loc,nm),F.panes[1-i].loc||P.loc);else toast(IN_DSM&&/^(video|audio|image)$/.test(fkind(nm))?"This kind of file does not play in the DSM window. Open the full web interface or the app to play it.":"This kind of file has no viewer. Right-click it for more.")});

// 0.9.9: the classic view opens the same Publish dialog as the explorer view
ACT.filesPublish=async()=>{if(!XF.roots){try{XF.roots=await api("/api/fs/roots")}catch(e){toast(e.message);return}}await ACT.xfPublish(S.node);F.roots=XF.roots;[0,1].forEach(i=>{if(F.panes[i].loc)loadPane(i)})};
