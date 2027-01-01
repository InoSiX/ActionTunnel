"use strict";
// ---------- File transfer window (0.9.1): "#/pop/xfer" ----------
// A pop-out window in the look of the Windows 11 file explorer: devices and favorites at the
// left, a source and a destination pane with large icons (pictures show a thumbnail), an Info
// pane for what is selected, and a status bar with the counts and an icon size slider.
// Drag items from one pane to a folder or to the other pane to copy or move them: the devices
// move the data directly (a transfer job). Files and folders dragged in from this computer
// upload to wherever they are dropped: a folder tile, a folder in the sidebar, or the pane.
// Folder sizes come from the live file index (Entry.tree).

const XF={favShut:false,favNames:{},favPaths:{},favSeen:new Set(),bad:new Map(),roots:null,act:0,info:true,view:"grid",zoom:96,sort:"name",sortDir:1,showSize:false,del:null,favs:[],up:null,jobs:null,tree:false,tx:new Set(),tc:new Map(),
 panes:[0,1].map(()=>({loc:"",ents:[],sel:new Set(),anchor:"",hist:[],fwd:[],filter:"",gen:0,stamp:"",cached:false,err:""}))};
const XD={src:null};
try{const c=JSON.parse(localStorage.getItem("at_xfer")||"{}");["info","view","zoom","sort","sortDir","showSize","tree","favShut","favNames","favPaths"].forEach(k=>{if(c[k]!=null)XF[k]=c[k]});XF.favs=Array.isArray(c.favs)?c.favs:[];(c.locs||[]).forEach((l,i)=>{if(XF.panes[i]&&typeof l==="string")XF.panes[i].loc=l})}catch(e){}
function xfSave(){for(const k of Object.keys(XF.favNames))if(!XF.favs.includes(k))delete XF.favNames[k];for(const k of Object.keys(XF.favPaths))if(!XF.favs.includes(k))delete XF.favPaths[k];try{localStorage.setItem("at_xfer",JSON.stringify({info:XF.info,view:XF.view,zoom:XF.zoom,sort:XF.sort,sortDir:XF.sortDir,showSize:XF.showSize,tree:XF.tree,favShut:XF.favShut,favNames:XF.favNames,favPaths:XF.favPaths,favs:XF.favs,locs:XF.single?xfSavedLocs():XF.panes.map(p=>p.loc)}))}catch(e){}}
// a single-pane window keeps the two-pane window's saved places as they are
function xfSavedLocs(){try{const c=JSON.parse(localStorage.getItem("at_xfer")||"{}");return Array.isArray(c.locs)?c.locs:[]}catch(e){return[]}}
ACT.xferOpen=()=>ACT.popOut("xfer");
// 0.9.3: open the window with one item selected in each pane (Duplicate files › Open file shows
// the kept copy in the source pane and the other copy in the destination pane). The request
// goes through local storage: a window that opens reads it, one already open gets the event.
function xfFocusAsk(list){try{localStorage.setItem("at_xfer_focus",JSON.stringify({t:Date.now(),list}))}catch(e){}
 if(!IN_DSM){ACT.popOut("xfer");return}
 if(filesClassic()){localStorage.removeItem("at_xfer_focus");const f=list[0],c=f.loc.split("/");gsOpenFile({node:c[1],folder:c[2],path:"/"+c.slice(3).concat(f.name).join("/"),name:f.name});return}
 gsGo("files")}
function xfTakeFocus(){let r=null;try{r=JSON.parse(localStorage.getItem("at_xfer_focus")||"null");localStorage.removeItem("at_xfer_focus")}catch(e){}
 if(!r||!Array.isArray(r.list)||Date.now()-(+r.t||0)>60000)return false;
 r.list.slice(0,2).forEach((x,i)=>{if(!x||typeof x.loc!=="string"||!xfKnown(x.loc))return;const P=XF.panes[i];
  if(P.loc!==x.loc){P.hist.push(P.loc);P.fwd=[];P.loc=x.loc}P.filter="";P.focus=String(x.name||"")});
 XF.act=0;const q=$("#xq");if(q.isConnected)q.value="";xfSave();return true}

IC.fwd='<path d="M9 18l6-6-6-6"/>';IC.upw='<path d="M12 19V5M5 12l7-7 7 7"/>';IC.star='<path d="M12 3l2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z"/>';
IC.grid='<rect x="4" y="4" width="7" height="7" rx="1.5"/><rect x="13" y="4" width="7" height="7" rx="1.5"/><rect x="4" y="13" width="7" height="7" rx="1.5"/><rect x="13" y="13" width="7" height="7" rx="1.5"/>';
IC.ftree='<path d="M4 4h6v5H4zM14 10h6v5h-6zM14 17h6v4h-6zM7 9v10h7M7 12.5h7"/>';
// 0.9.3: the icon size slider moves in steps, like the explorer's view sizes
const XZ=[[40,"Small icons"],[64,"Medium icons"],[96,"Large icons"],[144,"Extra large icons"],[192,"Huge icons"]];
const xfZi=z=>{let k=0;XZ.forEach((x,j)=>{if(Math.abs(x[0]-z)<Math.abs(XZ[k][0]-z))k=j});return k};
XF.zoom=XZ[xfZi(XF.zoom)][0];
IC.list='<path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"/>';IC.swap='<path d="M7 7h13l-4-4M17 17H4l4 4"/>';IC.panel='<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M15 4v16"/>';

// a folder in the Windows 11 style: a back tab and a lighter front, in one colour
function xfFolder(sz,col){col=col||"#f2b84b";const id="xg"+col.replace(/\W/g,"");
 return `<svg width="${sz}" height="${sz}" viewBox="0 0 64 64" aria-hidden="true"><defs><linearGradient id="${id}" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${col}" stop-opacity="1"/><stop offset="1" stop-color="${col}" stop-opacity=".82"/></linearGradient></defs>
  <path d="M6 14a4 4 0 0 1 4-4h14l5 5h25a4 4 0 0 1 4 4v29a4 4 0 0 1-4 4H10a4 4 0 0 1-4-4z" fill="${col}" style="filter:brightness(.78)"/>
  <path d="M6 22a4 4 0 0 1 4-4h44a4 4 0 0 1 4 4v24a4 4 0 0 1-4 4H10a4 4 0 0 1-4-4z" fill="url(#${id})"/></svg>`}
// a file: a page with a folded corner, its kind's icon and the extension on it
function xfPage(sz,e){const k=fkind(e.name),col=FKCOL[k]||"#8a93a0",x=fext(e.name).toUpperCase().slice(0,5);
 return `<span class="xpage" style="width:${Math.round(sz*.78)}px;height:${sz}px;--k:${col}"><span class="xpk">${svg(k==="archive"?"archive":k==="file"?"file":k,Math.max(14,Math.round(sz*.34)))}</span>${x&&sz>=48?`<b>${esc(x)}</b>`:""}</span>`}
const xfThumbable=n=>/\.(jpe?g|png|gif)$/i.test(n);
// 0.9.3: videos get a thumbnail (a frame from 8 s in) when the device that holds them has ffmpeg
const xfVidThumb=(P,n)=>P.vthumbs&&/\.(mp4|mkv|avi|mov|wmv|m4v|webm|ts|mpg|mpeg|flv|3gp)$/i.test(n);
const xfLocRoot=loc=>{const p=(loc||"").split("/");return p[0]==="n"?p.length>=3:p[0]==="s"&&p.length>=2};
function xfLabel(loc){if(!loc)return"Home";const p=loc.split("/");if(p[0]==="n"&&p.length===2)return nodeName(p[1]);return locLabel(loc).split(" / ").pop()||loc}

// 0.9.1b / 0.9.7: distinguish a missing/wrong published path from a permission refusal
// so the user gets explicit diagnostics (and a one-click Synology grant button) instead of
// a single generic error.
const xfRootOf=loc=>{const p=(loc||"").split("/");return p[0]==="n"?p.slice(0,3).join("/"):p.slice(0,2).join("/")};
const xfBadReason=e=>{const d=e&&e.data;if(d&&(d.reason==="missing_path"||d.reason==="no_permission"))return d.reason;const m=typeof e==="string"?e:(e&&e.message)||"";if(/no permission|permission denied|access is denied/i.test(m))return"no_permission";if(/not available|cannot find|no such file|not exist|does not exist/i.test(m))return"missing_path";return""};
const xfBadMsg=e=>!!xfBadReason(e);
const xfBad=loc=>xfLocRoot(loc)?XF.bad.get(xfRootOf(loc)):undefined;
const xfBadLabel=b=>b&&b.reason==="no_permission"?"No permission":"Path not found";
function xfBadInfo(e){if(e&&typeof e==="object"&&e.reason)return e;const d=(e&&e.data)||{},reason=xfBadReason(e)||"missing_path",msg=typeof e==="string"?e:(e&&e.message)||d.error||"the folder is not available";return {reason,msg,path:d.path||"",os:d.os||"",canGrant:!!d.canGrant,hasHelper:!!d.hasHelper,hasDSMAddon:!!d.hasDSMAddon,helperCmd:d.helperCmd||""}}
function xfMark(loc,bad,err){const r=xfRootOf(loc),prev=XF.bad.get(r);if(bad){const info=xfBadInfo(err);XF.bad.set(r,info);if(!prev||prev.reason!==info.reason||prev.path!==info.path||prev.canGrant!==info.canGrant){xfSide();[0,1].forEach(i=>{const P=XF.panes[i];if(!xfLocRoot(P.loc)||xfRootOf(P.loc)===r)xfPane(i)})}}else if(prev){XF.bad.delete(r);xfSide();[0,1].forEach(i=>{const P=XF.panes[i];if(!xfLocRoot(P.loc)||xfRootOf(P.loc)===r)xfPane(i)})}}
async function xfProbe(){if(!XF.roots)return;for(const n of XF.roots.nodes){if(!n.online)continue;for(const f of n.folders){const loc=`n/${n.id}/${f}`;
 try{await api("/api/fs/list?stamp=1&loc="+encodeURIComponent(loc));xfMark(loc,false)}catch(e){if(xfBadMsg(e))xfMark(loc,true,e)}}}}
function xfBadBanner(loc,i){const r=xfRootOf(loc),info=XF.bad.get(r)||{reason:"missing_path"},p=r.split("/"),nid=p[0]==="n"?p[1]:"",dev=nid?nodeName(nid):"",f=nid?p[2]:xfLabel(r),pi=i!=null?` data-i="${i}"`:"";
 if(info.reason==="no_permission"){
  const grantBtn=info.canGrant&&nid&&can("devices.config",nid)?`<button class="xbtn pri" data-xf="grantPerm"${pi} data-loc="${esc(r)}">${svg("check",14)}Grant permission</button>`:"";
  const helperTip=info.os==="synology"&&!info.hasHelper&&info.helperCmd?`<details class="xs" style="margin-top:8px"><summary style="cursor:pointer">Option: set up the Synology root Task Scheduler helper (one-time)</summary><p style="margin:6px 0 4px">In DSM: <b>Control Panel › Task Scheduler › Create › Triggered Task › User-defined script</b> (User: <b>root</b>, Event: <b>Boot-up</b>), paste this command, save, and run it once:</p><div class="row nowrap" style="gap:6px;align-items:center"><code style="user-select:all;word-break:break-all;flex:1">${esc(info.helperCmd)}</code><button class="xbtn" type="button" data-xf="copyCmd" data-cmd="${esc(info.helperCmd)}">Copy</button></div></details>`:"";
  const manualHint=info.os==="synology"&&!info.canGrant?`<p class="xs">Link your Synology NAS in <b>Addons › Add › Synology NAS</b> (or set up the root Task Scheduler helper below) for one-click permission grants, or grant <b>ActionTunnel</b> Read/Write in DSM Control Panel › Shared Folder › Edit › Permissions › System internal user.</p>`:`<p class="xs">${info.hasHelper?"Action Tunnel's Synology root helper is active and can grant access directly.":info.hasDSMAddon?"Your Synology NAS addon is linked and can grant ActionTunnel Read/Write access via DSM.":"Grant the Action Tunnel service account read/write permission on this folder, then check again."}</p>`;
  return `<div class="xbad" role="alert">${svg("warn",28)}<div><b>No permission to open “${esc(f)}”${dev?` on ${esc(dev)}`:""}</b>
   <p>The folder exists${info.path?` at <code>${esc(info.path)}</code>`:""}, but Action Tunnel does not have permission to read it.</p>
   ${manualHint}
   <div class="row" style="gap:8px;margin-top:6px">${grantBtn}<button class="xbtn" data-xf="retry"${pi}>${svg("refresh",14)}Check again</button></div>${helperTip}</div></div>`;
 }
 return `<div class="xbad" role="alert">${svg("warn",28)}<div><b>Published path not found for “${esc(f)}”${dev?` on ${esc(dev)}`:""}</b>
  <p>${info.path?`Action Tunnel is configured to open <code>${esc(info.path)}</code>, which does not exist${dev?` on ${esc(dev)}`:""}.`:`The configured path for this shared folder does not exist${dev?` on ${esc(dev)}`:""}.`} The drive may be disconnected, the folder may have been renamed, or its volume number may have changed.</p>
  <p class="xs">Update the path in <b>Settings › Shared folders</b>${dev?` on ${esc(dev)}`:""}, or reconnect the drive.</p>
  <div class="row" style="gap:8px;margin-top:6px"><button class="xbtn" data-xf="retry"${pi}>${svg("refresh",14)}Check again</button></div></div></div>`}
function xfRefuse(loc){const r=xfRootOf(loc),info=XF.bad.get(r)||{reason:"missing_path"},p=r.split("/"),name=p[0]==="n"?p[2]:xfLabel(loc),dev=p[0]==="n"?nodeName(p[1]):"";
 if(info.reason==="no_permission"){
  dialog({title:"No permission for that folder",cancel:"Close",body:`<p class="small">Action Tunnel does not have permission to access <b>${esc(name)}</b>${dev?` on <b>${esc(dev)}</b>`:""}${info.path?` (<code>${esc(info.path)}</code>)`:""}, so nothing was copied or uploaded.</p><p class="xs muted">Open the folder to grant permission (if your Synology NAS is linked or the root helper is running), or grant ActionTunnel Read/Write access in DSM Control Panel.</p>`});
  return;
 }
 dialog({title:"Published path not found",cancel:"Close",body:`<p class="small">The configured path for <b>${esc(name)}</b>${dev?` on <b>${esc(dev)}</b>`:""}${info.path?` (<code>${esc(info.path)}</code>)`:""} does not exist right now, so nothing was copied or uploaded.</p><p class="xs muted">Reconnect the drive, or update the folder's path in Settings › Shared folders.</p>`})}

// 1.0.7: a folder chosen inside a dialog, in a single pane of the explorer. It starts at loc (which
// need not exist yet: the folder is made when something is saved in it). value() is "" while
// nothing that can be saved in is open.
function xfFolderChooser(host,roots,loc,onChange){
 const nodes=roots.nodes.filter(n=>n.folders.length),stores=roots.storage||[];
 const okLoc=l=>{const p=(l||"").split("/");return p[0]==="n"?p.length>=3&&nodes.some(n=>n.id===p[1]&&n.folders.includes(p[2])):p[0]==="s"&&stores.some(x=>x.id===p[1])};
 if(!okLoc(loc))loc=nodes.length?`n/${nodes[0].id}/${pickFolder(nodes[0])}`:stores.length?"s/"+stores[0].id:"";
 const top=l=>l.startsWith("s/")?2:3;
 const name=l=>{const p=l.split("/");if(p[0]==="s"){const x=stores.find(v=>v.id===p[1]);return [x?x.name:p[1]].concat(p.slice(2))}return [nodeName(p[1])].concat(p.slice(2))};
 let ents=[],hist=[],fwd=[],filter="",loading=false,err="",missing=false,gen=0;
 host.innerHTML=`<div class="xw wtpick-xw" style="--z:56px">
  <div class="xtop">
   <button type="button" class="xb" data-fc="back" title="Back" aria-label="Back">${svg("back",16)}</button><button type="button" class="xb" data-fc="fwd" title="Forward" aria-label="Forward">${svg("fwd",16)}</button><button type="button" class="xb" data-fc="up" title="Up" aria-label="Up">${svg("upw",16)}</button>
   <label class="xsearch">${svg("search",14)}<input type="search" data-fcq placeholder="Filter this folder…" aria-label="Filter folder"></label>
   <button type="button" class="xb" data-fc="mk" title="New folder in here" aria-label="New folder">${svg("folderplus",16)}</button><button type="button" class="xb" data-fc="refresh" title="Refresh" aria-label="Refresh">${svg("refresh",16)}</button>
  </div>
  <div class="xmid"><nav class="xside" aria-label="Shared folders"></nav>
   <div class="xpanes"><section class="xpane act"><div class="xph"><div class="xcrumbs"></div></div><div class="xbody" tabindex="0"></div></section></div></div>
  <div class="xstat"></div></div>`;
 const $f=q=>host.querySelector(q),side=$f(".xside"),cr=$f(".xcrumbs"),body=$f(".xbody"),stat=$f(".xstat"),q=$f("[data-fcq]");
 const value=()=>okLoc(loc)&&!loading&&!err?loc:"";
 const draw=()=>{
  const it=(l,ic,t)=>`<button type="button" class="xsi${loc===l||loc.startsWith(l+"/")?" on":""}" data-fcgo="${esc(l)}" title="${esc(t)}">${ic}<span class="ell">${esc(t)}</span></button>`;
  side.innerHTML=nodes.map(n=>`<div class="xsh">${esc(n.name)}${n.online?"":" (asleep)"}</div>`+n.folders.map(f=>it(`n/${n.id}/${f}`,`<span class="xsic">${xfFolder(16,isSysRoot(n,f)?"#8a93a0":"#4a9eef")}</span>`,f)).join("")).join("")+(stores.length?`<div class="xsh">Storage</div>`+stores.map(x=>it("s/"+x.id,svg(x.type==="cloud"?"cloud":"nas",16),x.name)).join(""):"");
  const p=loc.split("/"),n=top(loc),names=name(loc);
  cr.innerHTML=names.map((t,k)=>`${k?`<span class="xcs">${svg("fwd",12)}</span>`:""}${k?`<button type="button" class="xcrumb" data-fcgo="${esc(p.slice(0,n+k-1).join("/"))}">${esc(t)}</button>`:`<span class="xcrumb">${esc(t)}</span>`}`).join("");
  const vis=ents.filter(e=>!filter||e.toLowerCase().includes(filter.toLowerCase()));
  body.innerHTML=loading?'<p class="empty">Loading…</p>':err?`<p class="empty">${esc(err)}</p>`:missing?'<p class="empty">This folder is not there yet. It is made when the first page is saved.</p>':!vis.length?`<p class="empty">${ents.length?"Nothing matches the filter":"No folders in here. Files are saved right here."}</p>`:
   vis.map(e=>`<div class="xtile xt" tabindex="0" data-fcit="${esc(joinLoc(loc,e))}" title="${esc(e)}"><span class="xic" style="height:56px">${xfFolder(56)}</span><span class="xnm">${esc(e)}</span></div>`).join("");
  const v=value();
  stat.innerHTML=`<span class="ell">${v?`Saves in: <b>${esc(names.join(" › "))}</b>`:loading?"":"Open a shared folder"}</span>`;
  $f("[data-fc=mk]").disabled=!v||missing;$f("[data-fc=up]").disabled=p.length<=n;$f("[data-fc=back]").disabled=!hist.length;$f("[data-fc=fwd]").disabled=!fwd.length;
  onChange&&onChange(v)};
 const load=async()=>{const my=++gen,at=loc;err="";missing=false;ents=[];loading=!!at;draw();if(!at)return;
  try{const r=await api("/api/fs/list?loc="+encodeURIComponent(at));if(my!==gen)return;
   ents=(r.entries||[]).filter(x=>x.dir).filter(sysFilter(locNas(at))).map(x=>x.name).sort((a,b)=>a.localeCompare(b,undefined,{numeric:true,sensitivity:"base"}))}
  catch(e){if(my!==gen)return;if(at.split("/").length>top(at)&&xfBadReason(e)==="missing_path")missing=true;else err=e.message||"Could not open the folder"}
  loading=false;draw()};
 const goto_=(l,noHist)=>{if(l!==loc&&!noHist){hist.push(loc);fwd=[]}loc=l;filter="";q.value="";load()};
 host.addEventListener("click",async e=>{
  const g=e.target.closest("[data-fcgo]");if(g){e.preventDefault();goto_(g.dataset.fcgo);return}
  const t=e.target.closest("[data-fcit]");if(t){e.preventDefault();goto_(t.dataset.fcit);return}
  const b=e.target.closest("[data-fc]");if(!b||b.disabled)return;e.preventDefault();const k=b.dataset.fc;
  if(k==="back"){fwd.push(loc);goto_(hist.pop(),true)}else if(k==="fwd"){hist.push(loc);goto_(fwd.pop(),true)}
  else if(k==="up")goto_(loc.split("/").slice(0,-1).join("/"));else if(k==="refresh")load();
  else if(k==="mk"){const at=loc,n=await askFolderName();if(!n)return;try{await api("/api/fs/op","POST",{op:"mkdir",loc:at,name:n});goto_(joinLoc(at,n))}catch(x){toast(x.message,6000)}}});
 // Enter in the filter or on a folder must not press the dialog's button
 host.addEventListener("keydown",e=>{if(e.key!=="Enter")return;const t=e.target.closest("[data-fcit]");if(t){e.preventDefault();goto_(t.dataset.fcit)}else if(e.target===q)e.preventDefault()});
 q.addEventListener("input",()=>{filter=q.value;draw()});
 load();
 return {value}}
// the chooser in a window of its own, over the dialog that asked: the chosen folder, or null
function xfFolderDialog(roots,loc){return new Promise(res=>{
 const d=document.createElement("dialog");d.className="wtpick-dlg";
 d.innerHTML=`<div class="dh"><h3>Choose a folder</h3><button type="button" class="btn icon ghost" data-x aria-label="Close">${svg("x")}</button></div><div class="db"></div><div class="df"><button type="button" class="btn" data-x>Cancel</button><button type="button" class="btn pri" data-ok disabled>Use this folder</button></div>`;
 document.body.appendChild(d);
 const ok=d.querySelector("[data-ok]"),done=v=>{d.close();d.remove();res(v)};
 const c=xfFolderChooser(d.querySelector(".db"),roots,loc,v=>ok.disabled=!v);
 d.querySelectorAll("[data-x]").forEach(b=>b.onclick=()=>done(null));ok.onclick=()=>done(c.value()||null);
 d.addEventListener("cancel",e=>{e.preventDefault();done(null)});d.showModal()})}
// a folder as a person reads it: the device or storage, then the folders
function xfLocText(roots,loc){const p=(loc||"").split("/");if(p[0]==="s"){const x=(roots.storage||[]).find(v=>v.id===p[1]);return [x?x.name:p[1]].concat(p.slice(2)).join(" › ")}return loc?[nodeName(p[1])].concat(p.slice(2)).join(" › "):""}

// after 1.0.1: one folder in a single-pane window of the explorer ("#/pop/folder"), e.g. a File
// Drop job's files. The folder to show goes through local storage (a pop route can't carry a
// location): a window that opens reads it, one already open gets the storage event.
function xfOneTake(){let r=null;try{r=JSON.parse(localStorage.getItem("at_folder_focus")||"null")}catch(e){}
 if(!r||typeof r.loc!=="string"||Date.now()-(+r.t||0)>60000)return"";try{localStorage.removeItem("at_folder_focus")}catch(e){}return r.loc}
function dropOpenFolder(loc){if(!loc){toast("That folder isn't in a shared folder");return}
 if(IN_DSM){xfFocusAsk([{loc,name:""}]);return}
 try{localStorage.setItem("at_folder_focus",JSON.stringify({t:Date.now(),loc}))}catch(e){}
 ACT.popOut("folder")}
function xfOneTitle(){if(!POP)return;const t=XF.panes[0].loc?xfLabel(XF.panes[0].loc):"Files";document.title=t+" · Action Tunnel";const b=$("#popbar>b");if(b.isConnected)b.textContent=t}
VIEWS.folder=V=>{if(!POP){V.innerHTML=`<p class="empty">This opens in a window of its own.</p>`;return}return xfMount(V,true,true)};
VIEWS.xfer=V=>{if(!POP){ACT.popOut("xfer");V.innerHTML=`<p class="empty">The file transfer window opened on its own. <button class="btn" data-act="xferOpen">Open it again</button></p>`;return}return xfMount(V,true)};
// the explorer view: in its own window (pop) or in the Files tab (inline, with the switch back)
async function xfMount(V,pop,single){XF.pop=pop;XF.single=!!single;if(single){XF.act=0;XF.panes[1].loc=""}
 if(pop)document.body.classList.add("mediapop","xferpop");
 // a file dropped outside a drop place must not open in the window
 if(!XF.guard){XF.guard=1;["dragover","drop"].forEach(t=>window.addEventListener(t,e=>{if(e.dataTransfer&&[...(e.dataTransfer.types||[])].includes("Files"))e.preventDefault()}))}
 V.innerHTML='<div class="xw"><p class="empty">Loading…</p></div>';
 try{XF.roots=await api("/api/fs/roots?files=1")}catch(e){V.innerHTML=`<div class="xw"><p class="empty">${esc(e.message)}</p></div>`;return}
 if(single){const f=xfOneTake();if(f)XF.panes[0].loc=f;
  if(!XF.focusEv){XF.focusEv=1;window.addEventListener("storage",e=>{if(e.key!=="at_folder_focus"||!e.newValue||!$("#xw").isConnected||!XF.roots)return;const l=xfOneTake();if(l){xfGo(0,l);try{window.focus()}catch(err){}}})}}
 else xfTakeFocus();
 if(pop&&!single&&!XF.focusEv){XF.focusEv=1;window.addEventListener("storage",e=>{if(e.key!=="at_xfer_focus"||!e.newValue||!$("#xw").isConnected||!XF.roots)return;
  if(xfTakeFocus()){$$(".xpane").forEach(p=>p.classList.toggle("act",+p.dataset.i===0));[0,1].forEach(i=>xfLoad(i));xfSide();try{window.focus()}catch(err){}}})}
 XF.panes.forEach((P,i)=>{if(P.loc&&!xfKnown(P.loc))P.loc="";if(!P.loc&&i===0){const self=XF.roots.self||(S.me||{}).node,n=XF.roots.nodes.find(x=>x.id===self&&x.folders.length);if(n)P.loc=`n/${n.id}/${pickFolder(n)}`}});
 if(!pop&&XF.pending){const pd=XF.pending;XF.pending=null;XF.single=!!pd.single;if(pd.loc&&xfKnown(pd.loc)){const P=XF.panes[0];if(P.loc!==pd.loc){if(P.loc){P.hist.push(P.loc);if(P.hist.length>50)P.hist.shift()}P.fwd=[]}P.loc=pd.loc;P.filter="";XF.act=0;xfSave()}}
 V.innerHTML=`<div class="xw${XF.info?"":" noinfo"}${XF.single?" single":""}${pop?"":" inline"}" id="xw" style="--z:${XF.zoom}px">
  <div class="xtop">
   <button class="xb" data-xf="back" title="Back (Alt+Left)" aria-label="Back">${svg("back",16)}</button><button class="xb" data-xf="fwd" title="Forward (Alt+Right)" aria-label="Forward">${svg("fwd",16)}</button><button class="xb" data-xf="up" title="Up (Backspace)" aria-label="Up">${svg("upw",16)}</button><button class="xb" data-xf="home" title="Home: all devices" aria-label="Home">${svg("home",16)}</button>
   <button class="xb" data-xf="mkdir" title="New folder in the active pane" aria-label="New folder">${svg("folderplus",16)}</button><button class="xb" data-xf="upload" title="Upload files from this computer to the active pane" aria-label="Upload">${svg("up",16)}</button><button class="xb" data-xf="refresh" title="Refresh (F5)" aria-label="Refresh">${svg("refresh",16)}</button>
   <span class="grow"></span>
   <span class="xsys hide">${sysChkHTML()}</span><span class="xsep"></span>${pop?"":`<button class="xb" data-xf="classic" title="Back to the classic view (two lists)" aria-label="Classic view">${svg("list",16)}</button><button class="xb" data-xf="popout" title="Open in a window of its own" aria-label="Pop out">${svg("popout",16)}</button>`}<button class="xb" data-xf="tree" aria-pressed="${XF.tree}" title="Folder tree: browse every device's folders in the side bar" aria-label="Folder tree">${svg("ftree",16)}</button><button class="xb" data-xf="single" aria-pressed="${XF.single}" title="${XF.single?"Show two panes":"Show one pane"}" aria-label="${XF.single?"Two panes":"One pane"}">${svg("window",16)}</button><button class="xb" data-xf="swap" title="Swap source and destination" aria-label="Swap panes">${svg("swap",16)}</button><button class="xb" data-xf="info" aria-pressed="${XF.info}" title="Info pane" aria-label="Info pane">${svg("panel",16)}</button>${xfCanPublish()&&!pop?`<span class="xsep"></span><button class="xb xpubb" data-xf="publish" title="Publish a folder: share a folder on the selected device in Action Tunnel">${svg("pubfolder",16)}<span>Publish</span></button>`:""}
  </div>
  <div class="xmid"><nav class="xside" id="xside" aria-label="Places"></nav>
   <div class="xmain"><div class="xfilterbar"><label class="xsearch">${svg("search",13)}<input type="search" id="xq" placeholder="Filter folder…" aria-label="Filter the active pane"></label></div><div class="xpanes"><section class="xpane" id="xp0" data-i="0"></section><section class="xpane" id="xp1" data-i="1"></section></div></div>
   <aside class="xinfo" id="xinfo" aria-label="Info"></aside></div>
  <div id="xsstrip"></div><div class="xstat" id="xstat"></div></div>`;
 // after 0.9.9: Publish lives in the title bar: the bar above (Files tab) or the window's own
 if(pop&&xfCanPublish()){const slot=$("#pbtools");if(slot!==NOWHERE)slot.innerHTML=`<button class="pbpub" data-act="xfPublish" data-arg="" title="Publish a folder: share a folder on the selected device in Action Tunnel">${svg("pubfolder",16)}<span>Publish</span></button>`}
 xfSide();if(XF.tree&&XF.panes[0].loc)xfTreeOpenPath(XF.panes[0].loc);xfStatus();(XF.single?[0]:[0,1]).forEach(i=>xfLoad(i));xfWire(V);sysChkWire(V,()=>{if(XF.tc)XF.tc.clear();(XF.single?[0]:[0,1]).forEach(i=>xfLoad(i));xfSide()});xfProbe();S.timers.push(setInterval(()=>{if(!document.hidden)xfProbe()},60000));
 S.timers.push(setInterval(()=>{if(document.hidden||XD.src)return;(XF.single?[0]:[0,1]).forEach(xfWatch)},4000));
 every(3000,async()=>{if(!$("#xstat").isConnected)return;try{const r=await api("/api/jobs");XF.jobs=r.jobs.filter(j=>!j.finished);XF.sjobs=r.jobs.filter(xsKeep);xfStatus()}catch(e){}})};
function xfKnown(loc){const p=loc.split("/");if(p[0]==="n")return XF.roots.nodes.some(n=>n.id===p[1]);if(p[0]==="s")return XF.roots.storage.some(s=>s.id===p[1]);return false}

// a device with nothing shared yet offers to share, to whoever may
function xfCanShare(loc){const p=loc.split("/");return p[0]==="n"&&p.length===2&&can("devices.config",p[1])&&!((XF.roots.nodes.find(x=>x.id===p[1])||{}).folders||[]).length}
// ---- loading a pane: Home (devices and storage), a device (its shared folders), or a folder ----
async function xfLoad(i,quiet){const P=XF.panes[i],loc=P.loc,gen=++P.gen;P.err="";if(!quiet){P.sel=new Set();P.anchor="";P.find=""}
 const p=loc.split("/");
 if(!loc){P.cached=false;P.stamp="";P.ents=XF.roots.nodes.map(n=>({name:n.name,dir:true,vloc:"n/"+n.id,dev:nodeById(n.id)||n,off:!n.online,none:!n.folders.length})).concat(XF.roots.storage.map(s=>({name:s.name,dir:true,vloc:"s/"+s.id,store:s,size:0})));xfPane(i);return}
 if(p[0]==="n"&&p.length===2){const n=XF.roots.nodes.find(x=>x.id===p[1]);P.cached=false;P.stamp="";P.ents=(n?n.folders:[]).map(f=>({name:f,dir:true,vloc:`n/${p[1]}/${f}`,share:1,sys:isSysRoot(n,f)}));if(!P.ents.length)P.err=(n?n.name:"This device")+" has no shared folders yet."+(xfCanPublish()?"":" An admin can publish one.");xfPane(i);return}
 if(!quiet){P.ents=[];P.loading=true;P.vidBad=null;xfPane(i)}
 try{const r=await api("/api/fs/list?files=1&loc="+encodeURIComponent(loc));if(P.gen!==gen||P.loc!==loc)return;P.loading=false;
  const was=new Map(P.ents.map(e=>[e.name,e.size+":"+e.mod]));
  P.ents=r.entries.filter(sysFilter(locNas(loc))).sort((a,b)=>(b.dir-a.dir)||a.name.localeCompare(b.name,undefined,{numeric:true,sensitivity:"base"}));P.stamp=r.stamp||"";P.cached=!!r.cached;P.indexAt=r.indexAt;P.vthumbs=!!r.vthumbs;P.ffmpegState=r.ffmpegState||"";P.ffmpegError=r.ffmpegError||"";
  if(quiet)xfVidRecheck(i,was);
  if(r.updating)laterSizes(loc,()=>P.gen===gen&&P.loc===loc&&$("#xw").isConnected,sizes=>{if(newSizes(P.ents,sizes))xfPane(i)});
  if(P.ffmpegState==="installing")xfWatchFfmpeg(i,loc,gen);
  if(quiet)P.sel=new Set([...P.sel].filter(n=>P.ents.some(e=>e.name===n)));if(!P.cached)xfMark(loc,false)
  if(P.focus){const f=P.focus;P.focus="";if(P.ents.some(e=>e.name===f)){P.sel=new Set([f]);P.anchor=f;xfPane(i);xfFocusShow(i,f);return}}}
 catch(e){if(P.gen!==gen)return;P.loading=false;if(xfBadMsg(e)){P.ents=[];P.err=e.message;xfMark(loc,true,e);xfPane(i);return}if(quiet)return;P.ents=[];P.err=e.message}
 xfPane(i)}
// after 1.0.1: a NAS can take several minutes to fetch ffmpeg, so follow it for up to 15 min
async function xfWatchFfmpeg(i,loc,gen){const P=XF.panes[i],node=loc.split("/")[1];if(!node||P.ffWatching)return;P.ffWatching=true;
 try{for(let k=0;k<360;k++){await sleep(2500);if(P.gen!==gen||P.loc!==loc)return;
  const s=await api("/api/deps/install?id=ffmpeg",undefined,undefined,node);
  if(s.state==="done"){P.ffmpegState="";P.ffmpegMsg="";xfLoad(i,true);return}
  if(s.state==="error"){P.ffmpegState="missing";P.ffmpegError=s.error||"";xfPane(i);return}
  if(!s.state)return;
  if(s.message&&s.message!==P.ffmpegMsg){P.ffmpegMsg=s.message;const n=$(`#xp${i} .xffm`);if(n.isConnected)n.textContent=s.message}}}catch(e){}finally{P.ffWatching=false}}
async function xfWatch(i){const P=XF.panes[i];if(!xfLocRoot(P.loc)||P.cached||!P.stamp||P.watching)return;const loc=P.loc,gen=P.gen;P.watching=true;
 try{const r=await api("/api/fs/list?files=1&stamp=1&loc="+encodeURIComponent(loc));if(r.stamp&&P.gen===gen&&P.loc===loc&&r.stamp!==P.stamp){const el=$(`#xp${i} .xbody`),top=el.isConnected?el.scrollTop:0;await xfLoad(i,true);const b=$(`#xp${i} .xbody`);if(b.isConnected)b.scrollTop=top}}catch(e){}finally{P.watching=false}}
function xfGo(i,loc,noHist){const P=XF.panes[i];if(loc===P.loc){xfThumbRevoke(i);xfLoad(i);return}if(!noHist){P.hist.push(P.loc);if(P.hist.length>50)P.hist.shift();P.fwd=[]}xfThumbRevoke(i);P.loc=loc;P.filter="";if(XF.tree&&i===XF.act)xfTreeOpenPath(loc);if(i===XF.act){const q=$("#xq");if(q.isConnected)q.value=""}xfSave();xfLoad(i);xfSide()}
function xfUp(i){const P=XF.panes[i],p=P.loc.split("/");if(!P.loc)return;if(p[0]==="n"&&p.length===3){xfGo(i,"n/"+p[1]);return}if(p[0]==="s"&&p.length===2||p[0]==="n"&&p.length===2){xfGo(i,"");return}xfGo(i,p.slice(0,-1).join("/"))}
function xfFocusShow(i,name){const t=[...document.querySelectorAll(`#xp${i} [data-n]`)].find(e=>e.dataset.n===name);if(t){t.scrollIntoView({block:"center"});t.classList.add("xflash");setTimeout(()=>t.classList.remove("xflash"),2400)}if(i===0)xfInfo()}
const xfEntLoc=(P,e)=>e.vloc||joinLoc(P.loc,e.name);
function xfThumbSize(b){if(!b||b<0)return"";const mb=b/1048576,gb=b/1073741824;if(gb>=1000)return (gb/1000).toFixed(2).replace(/\.?0+$/,"")+" TB";if(gb>=1)return (gb>=100?gb.toFixed(0):gb>=10?gb.toFixed(1):gb.toFixed(2))+" GB";return (mb>=100?mb.toFixed(0):mb>=10?mb.toFixed(1):mb>0&&mb<0.1?"<0.1":mb.toFixed(1))+" MB"}
function xfFmtDur(s){s=Math.round(+s||0);if(s<=0)return"";const h=Math.floor(s/3600),m=Math.floor((s%3600)/60),sec=s%60;return h?`${h}:${String(m).padStart(2,"0")}:${String(sec).padStart(2,"0")}`:`${m}:${String(sec).padStart(2,"0")}`}
function xfSortList(list){const k=XF.sort||"name",d=XF.sortDir===-1?-1:1,byName=(a,b)=>a.name.localeCompare(b.name,undefined,{numeric:true,sensitivity:"base"});
 return list.slice().sort((a,b)=>{if(a.dir!==b.dir)return b.dir-a.dir;
  let r=0;
  if(k==="size")r=((a.dir?a.tree:a.size)||0)-((b.dir?b.tree:b.size)||0);
  else if(k==="type")r=fext(a.name).localeCompare(fext(b.name),undefined,{sensitivity:"base"});
  else if(k==="mod")r=(a.mod||0)-(b.mod||0);
  else r=byName(a,b);
  return r?r*d:byName(a,b)})}
const xfVisible=P=>{const dm=dirMatch(P.filter,P.ents.filter(e=>e.dir).map(e=>e.name));return xfSortList(P.ents.filter(e=>e.dir?dm(e.name):fileMatch(P.filter,e.name)))};

// ---- drawing a pane ----
function xfCrumbs(i){const P=XF.panes[i],p=P.loc?P.loc.split("/"):[],c=[["","Home"]];
 if(p[0]==="n"){c.push(["n/"+p[1],nodeName(p[1])]);let a="n/"+p[1];p.slice(2).forEach(x=>{a+="/"+x;c.push([a,x])})}
 else if(p[0]==="s"){const s=XF.roots.storage.find(x=>x.id===p[1]);let a="s/"+p[1];c.push([a,s?s.name:p[1]]);p.slice(2).forEach(x=>{a+="/"+x;c.push([a,x])})}
 return c.map(([l,t],k)=>`${k?`<span class="xcs">${svg("fwd",12)}</span>`:""}<button class="xcrumb" data-xgo="${esc(l)}" data-i="${i}" ${xfLocRoot(l)?`data-dloc="${esc(l)}"`:""}>${k?"":svg("home",14)}${esc(t)}</button>`).join("")}
function xfIcon(P,e,sz,i){
 if(e.dev)return `<span class="xdev${e.off?" off":""}">${svg(devIcon(e.dev),Math.round(sz*.62))}</span>`;
 if(e.store)return `<span class="xdev">${svg(e.store.type==="cloud"?"cloud":"nas",Math.round(sz*.62))}</span>`;
 if(e.dir)return xfFolder(sz,e.share?(e.sys?"#8a93a0":"#4a9eef"):undefined);
 const vt=!P.cached&&sz>=48&&xfVidThumb(P,e.name);
 const ts=XF.tstreams&&XF.tstreams[i]&&XF.tstreams[i].loc===P.loc?XF.tstreams[i]:null;
 const szb=XF.showSize&&sz>=48&&e.size>=0?`<span class="xtsz">${esc(xfThumbSize(e.size))}</span>`:"";
 const dur=vt&&ts&&ts.durs?ts.durs.get(e.name):0;
 const durb=vt&&dur?`<span class="xtdur">${esc(xfFmtDur(dur))}</span>`:vt?`<span class="xtdur" data-dur-name="${esc(e.name)}" hidden></span>`:"";
 if(!P.cached&&(xfThumbable(e.name)||vt)&&sz>=48){
  const cur=ts?ts.map.get(e.name):"";
  return `<span class="xthumb${vt?" vid":""}" style="height:${sz}px"><img decoding="async" loading="lazy" alt="" data-thumb-name="${esc(e.name)}"${cur?` src="${cur}"`:""}>${szb}${durb}${vt?`<i class="xplay">${svg("play",Math.max(12,Math.round(sz*.18)))}</i>`:""}</span>`}
 return szb?`<span class="xthumb" style="height:${sz}px">${xfPage(sz,e)}${szb}</span>`:xfPage(sz,e)}
// Stream thumbnails for a folder via SSE (/api/fs/thumbs). Caller owns the returned handle
// ({loc, map, durs, errs, stop}); stop() aborts the fetch and revokes every blob URL from RAM immediately.
function streamFolderThumbs(loc,opts){
 opts=opts||{};
 const ac=new AbortController(),map=new Map(),durs=new Map(),errs=new Map();
 const handle={loc,map,durs,errs,done:false,stop};
 let stopped=false;
 function stop(){if(stopped)return;stopped=true;handle.done=true;try{ac.abort()}catch(e){}
  map.forEach(u=>{try{URL.revokeObjectURL(u)}catch(e){}});map.clear();durs.clear();errs.clear()}
 const b64Blob=b64=>{const bin=atob(b64),len=bin.length,u8=new Uint8Array(len);for(let k=0;k<len;k++)u8[k]=bin.charCodeAt(k);return new Blob([u8],{type:"image/jpeg"})};
 const url="/api/fs/thumbs?loc="+encodeURIComponent(loc)+(opts.video?"&video=1":"")+(opts.only&&opts.only.length?"&only="+encodeURIComponent(opts.only.join(",")):"");
 (async()=>{
  try{
   const r=await fetch(url,{credentials:"same-origin",signal:ac.signal});
   if(!r.ok||!r.body||stopped)return;
   const rd=r.body.getReader(),dec=new TextDecoder();
   let buf="";
   for(;;){
    const {done,value}=await rd.read();
    if(stopped||done)break;
    buf+=dec.decode(value,{stream:true});
    let idx;
    while((idx=buf.indexOf("\n\n"))>=0){
     const block=buf.slice(0,idx);buf=buf.slice(idx+2);
     if(!block||block.startsWith("event: done"))continue;
     let data="";
     for(const ln of block.split("\n")){const t=ln.replace(/\r$/,"");if(t.startsWith("data: "))data+=t.slice(6)}
     if(!data)continue;
     let ev;try{ev=JSON.parse(data)}catch(e){continue}
     if(!ev||!ev.name)continue;
     if(ev.ok&&ev.data){
      if(stopped)break;
      const prev=map.get(ev.name);if(prev){try{URL.revokeObjectURL(prev)}catch(e){}}
      const u=URL.createObjectURL(b64Blob(ev.data));
      map.set(ev.name,u);
      if(ev.dur>0)durs.set(ev.name,ev.dur);
      while(map.size>500){const oldK=map.keys().next().value,oldU=map.get(oldK);if(oldU){try{URL.revokeObjectURL(oldU)}catch(e){}}map.delete(oldK);durs.delete(oldK)}
      if(opts.onThumb)opts.onThumb(ev.name,u,ev.dur||0);
     }else if(!ev.ok){
      errs.set(ev.name,ev.err||"no preview");
      if(opts.onError)opts.onError(ev.name,errs.get(ev.name));
     }
    }
   }
  }catch(e){}
  finally{handle.done=true;if(opts.onDone)opts.onDone()}
 })();
 return handle}
// Per-pane active-folder thumbnail streams. Leaving a folder, switching views, or closing the
// window aborts the stream and revokes every blob URL immediately so thumbnails do not stay in RAM.
XF.tstreams=[null,null];
function xfThumbRevoke(i){const s=XF.tstreams&&XF.tstreams[i];if(s){s.stop();XF.tstreams[i]=null}}
function xfThumbClearAll(){xfThumbRevoke(0);xfThumbRevoke(1)}
if(!XF.unloadWired){XF.unloadWired=1;addEventListener("pagehide",xfThumbClearAll);addEventListener("beforeunload",xfThumbClearAll)}
// Videos that got no thumbnail: say which they are, what is wrong, and show them in the pane.
const xfVidDamaged=err=>/moov atom not found|invalid data found|partial file|end of file/i.test(err);
function xfVidMark(P,name,err){const M=P.vidBad||(P.vidBad=new Map());
 if(!err||/look again/.test(err))return M.delete(name);
 const why=xfVidDamaged(err)?"":err;if(M.get(name)===why)return false;M.set(name,why);return true}
// after a quiet reload: a file that was replaced (or finished downloading) is tried again
function xfVidRecheck(i,was){const P=XF.panes[i],S=XF.tstreams[i],M=P.vidBad;if(!M)return;
 const now=new Map(P.ents.map(e=>[e.name,e.size+":"+e.mod]));
 [...M.keys()].forEach(n=>{if(now.get(n)!==was.get(n)){M.delete(n);if(S)S.errs.delete(n)}})}
// one line per problem; "" is the problem of a file that is itself incomplete or damaged
function xfVidGroups(P){const g=new Map();if(!P.vidBad)return g;
 P.ents.forEach(e=>{if(!P.vidBad.has(e.name))return;const why=P.vidBad.get(e.name);if(!g.has(why))g.set(why,[]);g.get(why).push(e.name)});return g}
function xfVidNote(i){const P=XF.panes[i];if(P.cached||!P.vthumbs)return"";
 return[...xfVidGroups(P)].map(([why,names],k)=>{const one=names.length===1,list=names.slice(0,3).map(n=>`<b>${esc(n)}</b>`).join(", ")+(names.length>3?` and ${names.length-3} more`:"");
  const text=why?`No thumbnail for ${list}: ${esc(why)}`:`${one?"1 video looks":names.length+" videos look"} incomplete or damaged: ${list}. ${one?"Its":"Their"} download, copy or recording probably stopped early. Get ${one?"the file":"the files"} again.`;
  return `<div class="xnote">${text} <button class="xlink xvshow" data-xf="vidshow" data-i="${i}" data-k="${k}">${one?"Show file":"Show files"}</button></div>`}).join("")}
// select the files and scroll to them: all in view together when they fit, else the first
function xfVidShow(i,k){const P=XF.panes[i],names=[...xfVidGroups(P).values()][k];if(!names)return;
 if(names.some(n=>!fileMatch(P.filter,n))){P.filter="";if(i===XF.act){const q=$("#xq");if(q.isConnected)q.value=""}}
 XF.act=i;P.sel=new Set(names);P.anchor=names[0];xfPane(i);xfPane(1-i);
 const body=$(`#xp${i} .xbody`),set=new Set(names),els=[...body.querySelectorAll("[data-n]")].filter(e=>set.has(e.dataset.n));if(!els.length)return;
 const rs=els.map(e=>e.getBoundingClientRect()),first=rs[0],top=Math.min(...rs.map(r=>r.top)),bottom=Math.max(...rs.map(r=>r.bottom));
 const [a,b]=bottom-top<=body.clientHeight?[top,bottom]:[first.top,first.bottom];
 body.scrollTop+=(a+b)/2-(body.getBoundingClientRect().top+body.clientHeight/2);
 els.forEach(e=>{e.classList.add("xflash");setTimeout(()=>e.classList.remove("xflash"),2400)})}
function xfThumbApply(i,name,url,err,dur){
 const pane=document.getElementById("xp"+i);if(!pane)return;
 pane.querySelectorAll("img[data-thumb-name]").forEach(im=>{
  if(im.dataset.thumbName!==name)return;
  if(url){im.src=url;if(dur>0){const db=im.parentElement&&im.parentElement.querySelector(".xtdur");if(db){db.textContent=xfFmtDur(dur);db.hidden=false}}if(xfVidThumb(XF.panes[i],name)&&xfVidMark(XF.panes[i],name,"")){const w=pane.querySelector(".xvwrap");if(w)w.innerHTML=xfVidNote(i)}return}
  const c=im.closest(".xic"),t=im.closest("[data-n]");
  if(t&&err&&!/No preview/.test(t.title))t.title+=" · No preview: "+err;
  // after 1.0.1: "look again" (ffmpeg being fetched, NAS access being given): try once more by itself
  const S=XF.tstreams&&XF.tstreams[i];if(err&&/look again/.test(err)&&S){const R=S.retried||(S.retried=new Map()),n=R.get(name)||0;if(n<10){R.set(name,n+1);(S.again||(S.again=new Set())).add(name);if(!S.againT)S.againT=setTimeout(()=>{S.againT=0;if(XF.tstreams[i]!==S)return;S.again.forEach(k=>S.errs.delete(k));S.again.clear();xfPane(i)},30000)}}
  const P=XF.panes[i];if(P&&xfVidThumb(P,name)&&xfVidMark(P,name,url?"":err)){const w=pane.querySelector(".xvwrap");if(w)w.innerHTML=xfVidNote(i)}
  if(c)c.innerHTML=c.dataset.f||""})}
function xfThumbQueue(el){
 const pane=el.closest?el.closest(".xpane"):el;if(!pane||pane.dataset.i==null)return;
 const i=+pane.dataset.i,P=XF.panes[i];
 if(!P||P.cached||XF.view==="list"||XF.zoom<48||!xfLocRoot(P.loc)){xfThumbRevoke(i);return}
 const imgs=[...pane.querySelectorAll("img[data-thumb-name]")];
 if(!imgs.length){xfThumbRevoke(i);return}
 const cur=XF.tstreams[i];
 const names=new Set(imgs.map(im=>im.dataset.thumbName));
 if(cur&&cur.loc===P.loc){
  // Reuse already-streamed thumbnails for this folder and drop any deleted ones.
  for(const k of [...cur.map.keys()]){if(!names.has(k)){try{URL.revokeObjectURL(cur.map.get(k))}catch(e){}cur.map.delete(k)}}
  const missing=[];
  imgs.forEach(im=>{
   const nm=im.dataset.thumbName;
   if(cur.map.has(nm)){im.src=cur.map.get(nm)}
   else if(cur.errs.has(nm)){xfThumbApply(i,nm,"",cur.errs.get(nm))}
   else missing.push(nm);
  });
  // If the prior stream already finished and new files appeared (e.g. upload/refresh), stream only those.
  if(cur.done&&!cur.pending&&missing.length){
   cur.pending=true;
   const loc=P.loc;
   const extra=streamFolderThumbs(loc,{
    video:!!P.vthumbs,
    only:missing,
    onThumb:(nm,u,dur)=>{
     if(XF.tstreams[i]!==cur||XF.panes[i].loc!==loc){extra.stop();return}
     const prev=cur.map.get(nm);if(prev){try{URL.revokeObjectURL(prev)}catch(e){}}
     cur.map.set(nm,u);if(dur>0)cur.durs.set(nm,dur);extra.map.delete(nm);
     xfThumbApply(i,nm,u,"",dur);
    },
    onError:(nm,err)=>{
     if(XF.tstreams[i]!==cur||XF.panes[i].loc!==loc){extra.stop();return}
     cur.errs.set(nm,err);
     xfThumbApply(i,nm,"",err);
    },
    onDone:()=>{cur.pending=false}
   });
   const origStop=cur.stop;
   cur.stop=()=>{extra.stop();origStop()};
  }
  return}
 xfThumbRevoke(i);
 const loc=P.loc;
 XF.tstreams[i]=streamFolderThumbs(loc,{
  video:!!P.vthumbs,
  onThumb:(nm,u,dur)=>{if(XF.panes[i].loc===loc)xfThumbApply(i,nm,u,"",dur)},
  onError:(nm,err)=>{if(XF.panes[i].loc===loc)xfThumbApply(i,nm,"",err)}
 })}
function xfPane(i){const P=XF.panes[i],el=$("#xp"+i);if(!el.isConnected)return;if(XF.single&&!i)xfOneTitle();const list=XF.view==="list",z=list?20:XF.zoom,vis=xfVisible(P);
 const fav=XF.favs.includes(P.loc);
 {const b=$("#xw .xsys");if(b.isConnected)b.classList.toggle("hide",!(XF.single?[0]:[0,1]).some(k=>locNas(XF.panes[k].loc)))}
 const bad=xfBad(P.loc);el.classList.toggle("act",XF.act===i);el.classList.toggle("bad",!!bad);el.dataset.dloc=xfLocRoot(P.loc)&&!P.cached?P.loc:"";
 el.innerHTML=`<div class="xph"><span class="xrole">${i?"Destination":"Source"}</span><div class="xcrumbs">${xfCrumbs(i)}</div>
  ${xfLocRoot(P.loc)?`<button class="xb sm" data-xf="fav" data-i="${i}" aria-pressed="${fav}" title="${fav?"Remove from Favorites":"Add to Favorites"}" aria-label="Favorite">${svg("star",14)}</button>`:""}
  <button class="xb sm" data-xf="send" data-i="${i}" title="${i?"Copy the selected items to the source pane":"Copy the selected items to the destination pane"}" aria-label="Copy to the other pane" ${P.sel.size&&xfLocRoot(P.loc)&&xfLocRoot(XF.panes[1-i].loc)?"":"disabled"}>${svg(i?"back":"fwd",14)}</button></div>
  ${P.cached?`<div class="xnote">This device is asleep. Showing its saved index from ${ago(P.indexAt)}. Transfers wake it first.</div>`:""}
  ${!P.cached&&P.loc.startsWith("n/")&&P.ffmpegState==="installing"?`<div class="xnote">Getting ffmpeg on ${esc(nodeName(P.loc.split("/")[1]))} for video thumbnails (<span class="xffm">${esc(P.ffmpegMsg||"starting")}</span>). They appear by themselves when it is done. <button class="xlink" data-xf="deps" data-i="${i}">Programs</button></div>`:!P.cached&&P.loc.startsWith("n/")&&P.ffmpegState==="missing"?`<div class="xnote">Video thumbnails need ffmpeg on ${esc(nodeName(P.loc.split("/")[1]))}${P.ffmpegError?`, and getting it failed: ${esc(P.ffmpegError)}`:""}. <button class="xlink" data-xf="instffmpeg" data-i="${i}">${P.ffmpegError?"Try again":"Install ffmpeg"}</button></div>`:""}${!P.cached&&P.vthumbs&&P.ffmpegError?`<div class="xnote">Getting a full ffmpeg on ${esc(nodeName(P.loc.split("/")[1]))} failed: ${esc(P.ffmpegError)}. <button class="xlink" data-xf="instffmpeg" data-i="${i}">Try again</button></div>`:""}<div class="xvwrap">${xfVidNote(i)}</div>
  ${bad?xfBadBanner(P.loc,i):""}<div class="xdz">Drop on empty space: add to ${esc(xfLabel(P.loc))} · on a folder: add into it</div><div class="xbody${list?" list":""}" tabindex="0">${bad?"":P.loading?'<p class="empty">Loading…</p>':P.err?`<p class="empty">${esc(P.err)}${xfCanShare(P.loc)?`<br><button class="btn pri sm xshare" data-act="paneShareOn" data-arg="${esc(P.loc.split("/")[1])}">Share a folder</button>`:""}</p>`:!vis.length?`<p class="empty">${P.ents.length?"Nothing matches the filter":"This folder is empty. Drop files here to upload them."}</p>`:
  (list?`<div class="xrow xhead"><span></span><span>Name</span><span>Type</span><span class="r">Size</span><span class="r">Modified</span></div>`:"")+vis.map(e=>{const sel=P.sel.has(e.name),dl=e.dir&&(e.vloc?xfLocRoot(e.vloc):!P.cached)?xfEntLoc(P,e):"",
   sz=e.dir?(e.tree?bytes(e.tree):""):bytes(e.size),fb=e.dir||e.dev||e.store?"":esc(xfPage(z,e));
   const ub=e.vloc&&xfBad(e.vloc)?" unav":"";
   return list?`<div class="xrow xt${sel?" sel":""}${ub}" data-n="${esc(e.name)}" data-i="${i}" ${dl?`data-dloc="${esc(dl)}"`:""} draggable="${!e.vloc&&!P.cached}" ${e.dir?'data-dir="1"':""} title="${esc(e.name)}"><span class="xic" data-f="${fb}">${xfIcon(P,e,z,i)}</span><span class="ell xln">${esc(e.name)}</span><span class="muted ell">${e.dev?"Device":e.store?"Storage":e.share?"Shared folder":e.dir?"Folder":esc(fext(e.name).toUpperCase()||"File")}</span><span class="r muted">${sz}</span><span class="r muted">${e.mod?day(e.mod):""}</span></div>`
    :`<div class="xtile xt${sel?" sel":""}${ub}" data-n="${esc(e.name)}" data-i="${i}" ${dl?`data-dloc="${esc(dl)}"`:""} draggable="${!e.vloc&&!P.cached}" ${e.dir?'data-dir="1"':""} title="${esc(e.name)}${sz?" · "+sz:""}"><span class="xic" style="height:${z}px" data-f="${fb}">${xfIcon(P,e,z,i)}</span><span class="xnm">${esc(e.name)}</span>${e.vloc&&xfBad(e.vloc)?'<span class="xsub xred">'+svg("warn",12)+' '+esc(xfBadLabel(xfBad(e.vloc)))+'</span>':e.off?'<span class="xsub">Asleep</span>':e.none?'<span class="xsub">No shared folders</span>'+(can("devices.config",e.dev.id)?`<button class="btn pri sm xshare" data-act="paneShareOn" data-arg="${esc(e.dev.id)}">Share a folder</button>`:""):""}</div>`}).join("")}</div>`;
 xfThumbQueue(el);
 xfFindShow(i);
 if(XF.act===i){xfInfo();xfStatus()}}

// ---- type to find: letters typed over the items go to the first name that starts with them.
// The letters light up in every name that matches; a pill at the bottom of the pane shows them.
const xfFound=P=>{const q=(P.find||"").toLowerCase();// (type-to-find goes by the start of the name; with * or ? it is a pattern, as in the filter box)
 return q?xfVisible(P).filter(e=>/[*?]/.test(q)?fileMatch(q,e.name):e.name.toLowerCase().startsWith(q)):[]};
function xfSelShow(i){const P=XF.panes[i];$$(`#xp${i} .xt`).forEach(x=>x.classList.toggle("sel",P.sel.has(x.dataset.n)));
 const sb=$(`#xp${i} [data-xf=send]`);if(sb.isConnected)sb.disabled=!(P.sel.size&&xfLocRoot(P.loc)&&xfLocRoot(XF.panes[1-i].loc));if(XF.act===i){xfInfo();xfStatus()}}
// highlights and the pill; never moves the selection, so a redraw of the pane keeps it
function xfFindShow(i){const P=XF.panes[i],el=$("#xp"+i);if(!el.isConnected)return;const q=P.find||"",hit=xfFound(P),names=new Set(hit.map(e=>e.name));
 el.querySelectorAll(".xt").forEach(t=>{const nm=t.querySelector(".xnm,.xln"),n=t.dataset.n;if(nm)nm.innerHTML=names.has(n)&&!/[*?]/.test(q)?`<mark class="xhit">${esc(n.slice(0,q.length))}</mark>${esc(n.slice(q.length))}`:esc(n)});
 let pill=el.querySelector(".xfind");if(!q){if(pill)pill.remove();return}
 if(!pill){pill=document.createElement("div");pill.className="xfind";pill.setAttribute("role","status");el.appendChild(pill)}
 const at=hit.findIndex(e=>P.sel.has(e.name));
 pill.classList.toggle("none",!hit.length);
 pill.innerHTML=`${svg("search",13)}<b>${esc(q)}</b><button data-xf="findnext" data-i="${i}" title="Next match (Down arrow)">${hit.length?(at<0?hit.length+" found":at+1+" of "+hit.length):"No match"}</button><button data-xf="findx" data-i="${i}" title="Clear (Esc)" aria-label="Clear">${svg("x",12)}</button>`}
function xfFindPick(i,k){const P=XF.panes[i],hit=xfFound(P);if(hit.length){const e=hit[(k+hit.length)%hit.length];P.sel=new Set([e.name]);P.anchor=e.name;xfSelShow(i);
  const t=[...document.querySelectorAll(`#xp${i} .xt`)].find(x=>x.dataset.n===e.name);if(t)t.scrollIntoView({block:"nearest"})}
 xfFindShow(i)}
function xfFindStep(i,d){const P=XF.panes[i],hit=xfFound(P),at=hit.findIndex(e=>P.sel.has(e.name));xfFindPick(i,at<0?0:at+d)}
function xfFindType(i,q){XF.panes[i].find=q;if(q)xfFindPick(i,0);else xfFindClear(i)}
function xfFindClear(i){const P=XF.panes[i];P.find="";P.sel.clear();P.anchor="";xfSelShow(i);xfFindShow(i)}
function xfDrawAll(){[0,1].forEach(xfPane);xfSide()}

// a favorite can be given a name of its own; its tooltip says where it is: the device and the
// folder's real path there when this account may see it (asked on the first hover), else the share path
const xfFavName=l=>XF.favNames[l]||xfLabel(l);
function xfFavTip(l){const p=l.split("/"),abs=XF.favPaths[l];if(p[0]!=="n"||!abs)return locLabel(l);return nodeName(p[1])+": "+abs}
function xfFavPath(el){const l=el.dataset.xgo;if(!l.startsWith("n/")||XF.favSeen.has(l)||xfBad(l))return;XF.favSeen.add(l);
 api("/api/fs/list?loc="+encodeURIComponent(l)).then(r=>{if(!r.abs)return;XF.favPaths[l]=r.abs;xfSave();$$("#xside .xsi.fav").forEach(b=>{if(b.dataset.xgo===l)b.title=xfFavTip(l)})}).catch(()=>XF.favSeen.delete(l))}
async function xfFavRename(l){const r=await dialog({title:"Rename favorite",ok:"Rename",fields:[{key:"name",label:"Name in Favorites",value:xfFavName(l),wide:true,help:"Only the name shown here changes, not the folder. Leave it empty to use the folder's name."}],init:d=>{const i=d.querySelector('[name="name"]');setTimeout(()=>{i.focus();i.select()})}});
 if(!r)return;const n=r.name.trim();if(n&&n!==xfLabel(l))XF.favNames[l]=n;else delete XF.favNames[l];xfSave();xfSide()}
// ---- the sidebar: Home, Favorites, devices with their shared folders, storage ----
function xfSide(){const el=$("#xside");if(!el.isConnected)return;const cur=XF.panes[XF.act].loc,self=XF.roots.self;
 const it=(loc,ic,label,extra,cls,tip)=>`<button class="xsi${cur===loc?" on":""} ${cls||""}" data-xgo="${esc(loc)}" ${xfLocRoot(loc)?`data-dloc="${esc(loc)}"`:""} title="${esc(tip||label)}">${ic}<span class="ell">${esc(label)}</span>${extra||""}</button>`;
 el.innerHTML=it("",`<span class="xsic" style="color:#f0a93b">${svg("home",16)}</span>`,"Home")+
  (XF.favs.length?`<button class="xsh xshb" data-xf="favshut" aria-expanded="${!XF.favShut}" title="${XF.favShut?"Show":"Hide"} Favorites">Favorites${svg("chev",12)}</button>`+(XF.favShut?[]:XF.favs).map(l=>it(l,`<span class="xsic" style="color:#f5c542">${svg("star",15)}</span>`,xfFavName(l),xfBad(l)?`<small class="xred" title="${esc(xfBadLabel(xfBad(l)))}">${svg("warn",14)}</small>`:"",xfBad(l)?"fav unav":"fav",xfFavTip(l))).join(""):"")+
  `<div class="xsh">Devices${XF.tree?" · folder tree":""}</div>`+(XF.tree?xfTreeHTML(cur):XF.roots.nodes.slice().sort((a,b)=>(b.id===self)-(a.id===self)).map(n=>{const nd=nodeById(n.id)||n,open=n.id===self||XF.panes.some(P=>P.loc===("n/"+n.id)||P.loc.startsWith("n/"+n.id+"/"));
   return it("n/"+n.id,`<span class="xsic">${svg(devIcon(nd),16)}</span>`,n.name,(n.id===self?'<small>this PC</small>':"")+(n.online?"":'<i class="dot off"></i>'))+(open?n.folders.map(f=>it(`n/${n.id}/${f}`,`<span class="xsic">${xfFolder(16,isSysRoot(n,f)?"#8a93a0":"#4a9eef")}</span>`,f,xfBad(`n/${n.id}/${f}`)?`<small class="xred" title="${esc(xfBadLabel(xfBad(`n/${n.id}/${f}`)))}">${svg("warn",14)}</small>`:"",xfBad(`n/${n.id}/${f}`)?"sub unav":"sub")).join(""):"")}).join(""))+
  (XF.roots.storage.length?`<div class="xsh">Storage</div>`+XF.roots.storage.map(s=>it("s/"+s.id,`<span class="xsic">${svg(s.type==="cloud"?"cloud":"nas",16)}</span>`,s.name,s.free?`<small>${bytes(s.free)} free</small>`:"")).join(""):"")}

// ---- the Info pane: a preview and the details of what is selected ----
async function xfInfo(){const el=$("#xinfo");if(!el.isConnected||!XF.info)return;const P=XF.panes[XF.act],sel=P.ents.filter(e=>P.sel.has(e.name));
 const kv=r=>`<dl class="xkv">${r.filter(x=>x&&x[1]!=="").map(([k,v])=>`<dt>${esc(k)}</dt><dd>${v}</dd>`).join("")}</dl>`;
 let h=`<div class="xih">${svg("info",14)}<b>Info</b></div>`;
 if(sel.length===1){const e=sel[0],loc=xfEntLoc(P,e),k=fkind(e.name);
  const cachedThumb=XF.tstreams&&XF.tstreams[XF.act]&&XF.tstreams[XF.act].loc===P.loc?XF.tstreams[XF.act].map.get(e.name):"";
  const pv=!e.dir&&!P.cached&&(k==="video"||xfThumbable(e.name))?`<img src="${cachedThumb||"/api/fs/thumb?loc="+encodeURIComponent(loc)}" alt="" onerror="this.replaceWith(document.createRange().createContextualFragment(this.dataset.f))" data-f="${esc(xfPage(96,e))}">`:!e.dir&&!P.cached&&k==="image"&&/\.(webp|bmp|svg|avif)$/i.test(e.name)&&e.size<=8<<20?`<img src="/api/fs/read?preview=1&loc=${encodeURIComponent(loc)}" alt="" onerror="this.replaceWith(document.createRange().createContextualFragment(this.dataset.f))" data-f="${esc(xfPage(96,e))}">`:xfIcon(P,e,96,XF.act);
  h+=`<div class="xprev">${pv}</div><div class="xiname">${esc(e.name)}</div>`+kv([["Type",e.dev?"Device":e.store?"Storage":e.share?"Shared folder":e.dir?"Folder":(fext(e.name).toUpperCase()||"File")+" file"],["Size",e.dir?(e.tree?bytes(e.tree):`<span id="xisz" class="muted">${e.vloc&&!xfLocRoot(e.vloc)?"":"…"}</span>`):bytes(e.size)+` <span class="muted">(${(e.size||0).toLocaleString()} bytes)</span>`],["Modified",e.mod?esc(when(e.mod)):""],["Location",esc(e.vloc?"":locLabel(P.loc))]]);
  if(e.dev)h+=kv([["Status",e.off?"Asleep":"Online"],["Shared folders",String((XF.roots.nodes.find(n=>"n/"+n.id===e.vloc)||{folders:[]}).folders.length)]]);
  if(e.store&&e.store.free)h+=kv([["Free",bytes(e.store.free)]]);
  el.innerHTML=h;
  // a folder the index has not measured yet: ask the device (Files' "Measuring…")
  if(e.dir&&!e.tree&&xfLocRoot(loc)&&loc.startsWith("n/")&&!P.cached){try{const u=await api("/api/fs/usage?loc="+encodeURIComponent(loc));const x=$("#xisz");if(x.isConnected){x.classList.remove("muted");x.textContent=bytes(u.total)+(u.partial?"+":"")+" · "+(u.files||0).toLocaleString()+" files"}}catch(err){const x=$("#xisz");if(x.isConnected)x.textContent=""}}
  return}
 if(sel.length>1){const tot=sel.reduce((a,e)=>a+((e.dir?e.tree:e.size)||0),0);el.innerHTML=h+`<div class="xprev multi">${xfFolder(56)}${xfPage(56,{name:"x.jpg"})}</div><div class="xiname">${sel.length} items selected</div>`+kv([["Folders",String(sel.filter(e=>e.dir).length)],["Files",String(sel.filter(e=>!e.dir).length)],["Total size",bytes(tot)+(sel.some(e=>e.dir&&!e.tree)?"+":"")]])+`<p class="xhint">Drag them to the other pane, or onto a folder, to copy or move them.</p>`;return}
 const tot=P.ents.reduce((a,e)=>a+((e.dir?e.tree:e.size)||0),0);
 el.innerHTML=h+`<div class="xprev">${!P.loc?`<span class="xdev">${svg("home",72)}</span>`:xfFolder(96,P.loc.split("/").length===2&&P.loc[0]==="n"?"#4a9eef":undefined)}</div><div class="xiname">${esc(xfLabel(P.loc))}</div>`+
  kv([xfBad(P.loc)?["Status",`<span class="xred">${svg("warn",12)} ${esc(xfBadLabel(xfBad(P.loc)))}</span>`]:null,["Items",String(P.ents.length)],["Size",xfLocRoot(P.loc)?bytes(tot)+(P.ents.some(e=>e.dir&&!e.tree)?"+":""):""],["Location",xfLocRoot(P.loc)?esc(locLabel(P.loc)):""]])+
  `<p class="xhint">Drag files from your computer onto a folder or a pane to upload them there.</p>`}

// ---- the status bar: counts, transfers and uploads, sort, size badge, view and icon size ----
function xfStatus(){const el=$("#xstat");if(!el.isConnected)return;const P=XF.panes[XF.act],sel=P.ents.filter(e=>P.sel.has(e.name)),tot=sel.reduce((a,e)=>a+((e.dir?e.tree:e.size)||0),0);
 const U=XF.up,D=XF.del,J=XF.jobs||[];xfScene();const jd=J.reduce((a,j)=>a+(j.done||0),0),jt=J.reduce((a,j)=>a+(j.total||0),0);
 const h=`<span>${P.ents.length} item${P.ents.length===1?"":"s"}</span>${sel.length?`<span class="xsep"></span><span>${sel.length} selected${tot?", "+bytes(tot):""}</span>`:""}
  ${D?`<span class="xsep"></span><span class="xprog xdelprog" title="${esc(D.name)}"><span class="spin"></span>Deleting ${D.n}/${D.total}${D.name?" · "+esc(D.name):""}<i style="--p:${D.total?Math.round(100*D.n/D.total):0}%"></i></span>`:""}
  ${U?`<span class="xsep"></span><span class="xprog" title="${esc(U.name)}">${svg("up",14)}Uploading ${U.n}/${U.files} · ${esc(U.name)}<i style="--p:${U.total?Math.round(100*U.done/U.total):0}%"></i>${Math.round(100*U.done/Math.max(1,U.total))}%<button class="xb sm" data-xf="upcancel" title="Stop uploading" aria-label="Stop uploading">${svg("x",12)}</button></span>`:""}
  ${J.length?`<span class="xsep"></span><button class="xlink" data-xf="jobs" title="Open Transfers">${svg("transfers",14)}${J.length} transfer${J.length===1?"":"s"} running${jt?" · "+Math.round(100*jd/jt)+"%":""}</button>`:""}
  <span class="grow"></span>
  <span class="xsortw"><label class="xs muted" for="xsort">Sort</label><select id="xsort" aria-label="Sort by">${[["name","Name"],["size","Size"],["type","Type"],["mod","Modified"]].map(([v,t])=>`<option value="${v}" ${XF.sort===v?"selected":""}>${t}</option>`).join("")}</select><button class="xb sm" data-xf="sortdir" title="${XF.sortDir===-1?"Descending (click for ascending)":"Ascending (click for descending)"}" aria-label="Sort direction">${XF.sortDir===-1?"↓":"↑"}</button></span>
  <span class="xsep"></span><label class="chk xchk" title="Show file size on thumbnails (MB/GB/TB)"><input type="checkbox" id="xshowsz" ${XF.showSize?"checked":""}><span>Size</span></label>
  <span class="xsep"></span>
  <button class="xb sm" data-xf="list" aria-pressed="${XF.view==="list"}" title="Details" aria-label="Details view">${svg("list",14)}</button><button class="xb sm" data-xf="grid" aria-pressed="${XF.view==="grid"}" title="Large icons" aria-label="Icons view">${svg("grid",14)}</button>
  <span class="xsep"></span><span class="xzl" id="xzl">${XF.view==="list"?"Details":XZ[xfZi(XF.zoom)][1]}</span><button class="xb sm" data-xf="zout" aria-label="Smaller icons" ${XF.view==="list"?"disabled":""}>−</button><input type="range" id="xzoom" min="0" max="${XZ.length-1}" step="1" list="xzticks" value="${xfZi(XF.zoom)}" aria-label="Icon size" aria-valuetext="${XZ[xfZi(XF.zoom)][1]}" ${XF.view==="list"?"disabled":""}><datalist id="xzticks">${XZ.map((x,k)=>`<option value="${k}" label="${x[1]}"></option>`).join("")}</datalist><button class="xb sm" data-xf="zin" aria-label="Larger icons" ${XF.view==="list"?"disabled":""}>+</button>`;
 if(el._h!==h){el._h=h;el.innerHTML=h}}
// the filing scientist above the status bar: the running upload, else the first running transfer
function xfScene(){const el=$("#xsstrip");if(!el.isConnected)return;const U=XF.up,E=XF.upEnd;let h="";
 if(U)h=xsHTML("xfup:"+U.t0,U.done/Math.max(1,U.total),U.done/Math.max(1,(Date.now()-U.t0)/1000),U.total,"run");
 else if(E&&Date.now()-E.t<5000)h=xsHTML("xfup:"+E.t0,1,0,0,"done");
 else for(const j of XF.sjobs||[]){h=xsJob(j);if(h)break}
 el.innerHTML=h;el.style.padding=h?"4px 8px 0":""}
// k: a step of XZ (0 = smallest)
function xfZoom(k){k=Math.max(0,Math.min(XZ.length-1,k));if(XZ[k][0]===XF.zoom)return;XF.zoom=XZ[k][0];xfSave();$("#xw").style.setProperty("--z",XF.zoom+"px");
 const z=$("#xzoom");if(z.isConnected){z.value=k;z.setAttribute("aria-valuetext",XZ[k][1])}const l=$("#xzl");if(l.isConnected)l.textContent=XZ[k][1];clearTimeout(XF.zt);XF.zt=setTimeout(()=>[0,1].forEach(xfPane),60)}

// ---- actions ----
function xfActivate(i){if(XF.act===i||(XF.single&&i))return;XF.act=i;$$(".xpane").forEach(p=>p.classList.toggle("act",+p.dataset.i===i));const q=$("#xq");if(q.isConnected)q.value=XF.panes[i].filter||"";xfSide();xfInfo();xfStatus()}
function xfOpen(i,e){const P=XF.panes[i];if(e.dir){if(e.dev&&e.none){toast(e.name+" has no shared folders yet");return}xfGo(i,xfEntLoc(P,e));return}if(P.cached){toast("The device is asleep; open its files once it is awake");return}
 if(!poppable(e.name)){toast(IN_DSM&&/^(video|audio|image)$/.test(fkind(e.name))?"This kind of file does not play in the DSM window. Open the full web interface or the app to play it.":"This kind of file has no viewer");return}
 if(IN_DSM){dsmOpen(P,e.name);return}
 const names=P.ents.filter(x=>!x.dir&&poppable(x.name)&&fileMatch(P.filter,x.name)).map(x=>x.name),id=Math.random().toString(36).slice(2,12);
 try{localStorage.setItem("at_media_"+id,JSON.stringify({loc:P.loc,names,k:Math.max(0,names.indexOf(e.name)),sizes:Object.fromEntries(P.ents.filter(x=>names.includes(x.name)).map(x=>[x.name,x.size]))}))}catch(err){return}
 ACT.popOut("media/"+id)}
async function xfTransfer(src,names,dst){if(xfBad(dst)){xfRefuse(dst);return}const items=names.map(n=>joinLoc(src,n));if(!canAny("files.transfer")){toast("Your account cannot transfer files",5000);return}
 const r=await moveCopyDialog(`Place in ${xfLabel(dst)}`,`<p class="small">${names.length>1?names.length+" items":`<b>${esc(names[0])}</b>`} from <b>${esc(locLabel(src))}</b><br>into <b>${esc(locLabel(dst))}</b></p><p class="xs muted">The devices move the data directly; this window can be closed while it runs.</p>`);
 if(!r)return;try{const j=await api("/api/jobs","POST",{src:items,dst,mode:r.mode,conflict:"keepboth",verify:true,wake:true});toast((r.mode==="move"?"Moving":"Copying")+" on "+(j.nodeName||"")+". The status bar shows the progress.",5000);
  XF.panes.forEach(P=>{if(P.loc===src)P.sel.clear()});XF.jobs=(XF.jobs||[]).concat([{}]);xfStatus();setTimeout(()=>[0,1].forEach(i=>xfLoad(i,true)),2500)}catch(err){toast(err.message,6000)}}
ACT.xfMkdir=async()=>{const i=XF.act,P=XF.panes[i];if(!xfLocRoot(P.loc)||P.cached){toast("Open a folder first");return}const r=await dialog({title:"New folder",fields:[{key:"name",label:"Folder name",required:true}],ok:"Create"});if(!r)return;
 try{await api("/api/fs/op","POST",{op:"mkdir",loc:P.loc,name:r.name});await xfLoad(i,true);P.sel=new Set([r.name]);xfPane(i)}catch(e){toast(e.message,6000)}};

// ---- uploads from this computer: files and whole folders, to where they were dropped ----
// The drop's items are read at once (the browser forgets them after the event); folders are
// walked afterwards. Each file is sent in 8 MB pieces and an interrupted one resumes.
async function xfWalk(ent,base,out){if(ent.isFile){await new Promise(ok=>ent.file(f=>{out.files.push({f,rel:base+f.name});ok()},()=>{out.missed=true;ok()}));return}
 if(!ent.isDirectory){out.missed=true;return}const dir=base+ent.name;out.dirs.push(dir);const rd=ent.createReader();
 for(;;){const batch=await new Promise(ok=>rd.readEntries(ok,()=>{out.missed=true;ok([])}));if(!batch.length)break;for(const c of batch)await xfWalk(c,dir+"/",out)}}
async function xfUpload(dst,list){if(xfBad(dst)){xfRefuse(dst);return}if(XF.up){toast("An upload is already running; wait for it to finish",5000);return}
 const out={files:[],dirs:[]};for(const x of list){if(x.f)out.files.push({f:x.f,rel:x.f.name});else if(x.e)await xfWalk(x.e,"",out)}
 if(!out.files.length&&!out.dirs.length)return false;
 const U=XF.up={name:"",n:0,files:out.files.length,done:0,total:out.files.reduce((a,x)=>a+x.f.size,0),stop:false,t0:Date.now()};xfStatus();let bad=0,last=0;
 try{for(const d of out.dirs){const p=d.split("/");try{await api("/api/fs/op","POST",{op:"mkdir",loc:[dst].concat(p.slice(0,-1)).join("/"),name:p[p.length-1]})}catch(e){out.missed=true}}
  for(const x of out.files){if(U.stop)break;U.n++;U.name=x.rel;const loc=joinLoc(dst,x.rel),f=x.f,base=U.done;let off=0;
   while(!U.stop&&(off<f.size||(off===0&&f.size===0))){const blob=f.slice(off,Math.min(off+(8<<20),f.size));
    const r=await fetch("/api/fs/write?loc="+encodeURIComponent(loc)+"&off="+off,{method:"PUT",headers:{"X-AT":"1"},body:blob,credentials:"same-origin"});
    if(r.status===409){const j=await r.json().catch(()=>({}));if(typeof j.size!=="number"||j.size>f.size){bad++;break}off=j.size;continue}
    if(!r.ok){const j=await r.json().catch(()=>({}));if(xfBadMsg({message:j.error,data:j})){xfMark(dst,true,{message:j.error,data:j});U.stop=true;U.gone=true;break}toast(`${x.rel}: ${j.error||"upload failed ("+r.status+")"}`,6000);bad++;break}
    off+=blob.size;U.done=base+off;if(Date.now()-last>400){last=Date.now();xfStatus()}if(f.size===0)break}
   U.done=base+f.size}}
 finally{if(!U.stop&&!bad){XF.upEnd={t:Date.now(),t0:U.t0};setTimeout(xfStatus,5100)}XF.up=null;xfStatus()}
 if(U.gone){xfRefuse(dst);return false}
 toast(U.stop?"Upload stopped":bad?`Uploaded with ${bad} problem${bad>1?"s":""}`:`Uploaded ${out.files.length} file${out.files.length===1?"":"s"} to ${xfLabel(dst)}`,5000);
 [0,1].forEach(i=>{const l=XF.panes[i].loc;if(l===dst||dst.startsWith(l+"/"))xfLoad(i,true)});
 return !U.stop&&!bad&&!out.missed}
ACT.xfUploadPick=()=>{const P=XF.panes[XF.act];if(!xfLocRoot(P.loc)||P.cached){toast("Open a folder first");return}const dst=P.loc,inp=document.createElement("input");inp.type="file";inp.multiple=true;inp.onchange=()=>xfUpload(dst,[...inp.files].map(f=>({f})));inp.click()};

// ---- events ----
function xfTileAt(t){const x=t.closest&&t.closest(".xt");if(!x)return null;const i=+x.dataset.i,P=XF.panes[i];return {i,P,el:x,e:P.ents.find(e=>e.name===x.dataset.n)}}
function xfDropAt(t){const d=t.closest&&t.closest("[data-dloc]");if(!d||!d.dataset.dloc)return null;const tile=d.classList.contains("xt")?d:null;return {loc:d.dataset.dloc,el:d,tile,pane:d.closest(".xpane")}}
function xfWire(V){const W=$("#xw");
 W.addEventListener("click",e=>{const b=e.target.closest("[data-xf]");if(b&&!b.disabled){const k=b.dataset.xf,i=b.dataset.i!=null?+b.dataset.i:XF.act,P=XF.panes[i];
   if(k==="back"){if(P.hist.length){P.fwd.push(P.loc);xfGo(i,P.hist.pop(),true)}}
   else if(k==="fwd"){if(P.fwd.length){P.hist.push(P.loc);xfGo(i,P.fwd.pop(),true)}}
   else if(k==="up")xfUp(i);else if(k==="home")xfGo(i,"");else if(k==="refresh"){xfThumbRevoke(i);xfLoad(i)}
   else if(k==="mkdir")ACT.xfMkdir();else if(k==="publish")ACT.xfPublish(b.dataset.node||"");else if(k==="upload")ACT.xfUploadPick();
   else if(k==="swap"){XF.panes.reverse();XF.tstreams.reverse();xfSave();xfDrawAll()}
   else if(k==="single"){XF.single=!XF.single;W.classList.toggle("single",XF.single);b.setAttribute("aria-pressed",XF.single);b.title=XF.single?"Show two panes":"Show one pane";b.setAttribute("aria-label",XF.single?"Two panes":"One pane");if(XF.single){if(XF.act!==0)xfActivate(0)}else{xfLoad(1);xfSide()}}
   else if(k==="info"){XF.info=!XF.info;xfSave();W.classList.toggle("noinfo",!XF.info);b.setAttribute("aria-pressed",XF.info);xfInfo()}
   else if(k==="fav"){const l=P.loc,at=XF.favs.indexOf(l);at>=0?XF.favs.splice(at,1):XF.favs.push(l);xfSave();xfPane(i);xfSide()}
   else if(k==="favshut"){XF.favShut=!XF.favShut;xfSave();xfSide()}
   else if(k==="send"){const o=XF.panes[1-i];if(P.sel.size)xfTransfer(P.loc,[...P.sel],o.loc)}
   else if(k==="list"||k==="grid"){XF.view=k;xfSave();(XF.single?[0]:[0,1]).forEach(xfPane);xfStatus()}
   else if(k==="sortdir"){XF.sortDir=XF.sortDir===-1?1:-1;xfSave();(XF.single?[0]:[0,1]).forEach(xfPane);xfStatus()}
   else if(k==="zin")xfZoom(xfZi(XF.zoom)+1);else if(k==="zout")xfZoom(xfZi(XF.zoom)-1);
   else if(k==="tree")xfTreeShow(!XF.tree);
   else if(k==="retry"){xfLoad(i);xfProbe()}
   else if(k==="findx")xfFindClear(i);else if(k==="findnext")xfFindStep(i,1);
   else if(k==="grantPerm"){const loc=b.dataset.loc||xfRootOf(P.loc),info=XF.bad.get(loc)||{},p=loc.split("/"),nid=p[0]==="n"?p[1]:"",fname=p[0]==="n"?p[2]:"";if(!nid)return;b.disabled=true;b.textContent="Granting…";api("/api/dsm/folder/grant","POST",{folder:fname,path:info.path||"",inherit:true},nid).then(r=>{toast("Permission granted via "+(r.via==="helper"?"Synology root helper":"Synology DSM"));xfMark(loc,false);xfLoad(i);xfProbe()}).catch(err=>{b.disabled=false;b.innerHTML=`${svg("check",14)}Grant permission`;toast(err.message,7000)})}
   else if(k==="copyCmd"){const cmd=b.dataset.cmd||"";if(cmd&&navigator.clipboard){navigator.clipboard.writeText(cmd).then(()=>toast("Command copied")).catch(()=>toast("Select and copy the command",4000))}}
   else if(k==="classic"){xfThumbClearAll();ACT.filesView("classic")}else if(k==="popout")ACT.popOut("xfer");else if(k==="upcancel"){if(XF.up)XF.up.stop=true}else if(k==="jobs")ACT.popOut("transfers");
   else if(k==="deps"){const n=P.loc.split("/")[1];if(n)ACT.depsOpen(n)}
   else if(k==="vidshow")xfVidShow(i,+b.dataset.k);
   else if(k==="instffmpeg"){const n=P.loc.split("/")[1];if(n){api("/api/deps/install","POST",{id:"ffmpeg"},n).then(()=>{P.ffmpegState="installing";P.ffmpegError="";xfPane(i);xfWatchFfmpeg(i,P.loc,P.gen)}).catch(err=>toast(err.message,6000))}}return}
  const tg=e.target.closest("[data-xtog]");if(tg){e.stopPropagation();xfTreeToggle(tg.dataset.xtog);return}
  const g=e.target.closest("[data-xgo]");if(g){const i=g.dataset.i!=null?+g.dataset.i:XF.act;xfActivate(i);xfGo(i,g.dataset.xgo);return}
  const pane=e.target.closest(".xpane");if(!pane)return;const i=+pane.dataset.i;xfActivate(i);const T=xfTileAt(e.target),P=XF.panes[i];
  if(!T){if(XF.marqueeMoved){XF.marqueeMoved=false;return}if(e.target.closest(".xbody")&&!e.ctrlKey&&!e.shiftKey&&P.sel.size){P.sel.clear();xfPane(i)}return}
  const vis=xfVisible(P).map(x=>x.name),n=T.e.name;
  if(e.shiftKey&&P.anchor&&vis.includes(P.anchor)){const a=vis.indexOf(P.anchor),b2=vis.indexOf(n);P.sel=new Set(vis.slice(Math.min(a,b2),Math.max(a,b2)+1))}
  else if(e.ctrlKey||e.metaKey){P.sel.has(n)?P.sel.delete(n):P.sel.add(n);P.anchor=n}else{P.sel=new Set([n]);P.anchor=n}
  $$(`#xp${i} .xt`).forEach(x=>x.classList.toggle("sel",P.sel.has(x.dataset.n)));
  const sb=$(`#xp${i} [data-xf=send]`);if(sb.isConnected)sb.disabled=!(P.sel.size&&xfLocRoot(P.loc)&&xfLocRoot(XF.panes[1-i].loc));xfInfo();xfStatus()});
 W.addEventListener("contextmenu",xfContext);
 W.addEventListener("mouseover",e=>{const f=e.target.closest(".xside .xsi.fav");if(f)xfFavPath(f)});
 W.addEventListener("dblclick",e=>{const T=xfTileAt(e.target);if(T&&T.e)xfOpen(T.i,T.e)});
 W.addEventListener("input",e=>{if(e.target.id==="xq"){const P=XF.panes[XF.act];P.filter=e.target.value;xfPane(XF.act)}else if(e.target.id==="xzoom")xfZoom(+e.target.value)});
 W.addEventListener("change",e=>{if(e.target.id==="xsort"){XF.sort=e.target.value;xfSave();(XF.single?[0]:[0,1]).forEach(xfPane);xfStatus()}else if(e.target.id==="xshowsz"){XF.showSize=e.target.checked;xfSave();(XF.single?[0]:[0,1]).forEach(xfPane);xfStatus()}});
 // mouse rubber-band (marquee) highlighting in empty space of a pane's .xbody
 W.addEventListener("pointerdown",e=>{if(e.button!==0||e.target.closest(".xt,button,input,select,a,label,.xfind"))return;const body=e.target.closest(".xbody"),pane=body&&body.closest(".xpane");if(!pane)return;
  const i=+pane.dataset.i,P=XF.panes[i];xfActivate(i);
  const br=body.getBoundingClientRect(),sx=e.clientX,sy=e.clientY,add=e.ctrlKey||e.metaKey||e.shiftKey,base=add?new Set(P.sel):new Set();
  let box=null,moved=false;
  const mv=ev=>{const dx=ev.clientX-sx,dy=ev.clientY-sy;if(!moved&&Math.hypot(dx,dy)<5)return;moved=true;
   if(!box){box=document.createElement("div");box.className="xmarquee";document.body.appendChild(box)}
   const x1=Math.max(br.left,Math.min(sx,ev.clientX)),y1=Math.max(br.top,Math.min(sy,ev.clientY));
   const x2=Math.min(br.right,Math.max(sx,ev.clientX)),y2=Math.min(br.bottom,Math.max(sy,ev.clientY));
   box.style.left=x1+"px";box.style.top=y1+"px";box.style.width=Math.max(0,x2-x1)+"px";box.style.height=Math.max(0,y2-y1)+"px";
   const hit=new Set(base);
   body.querySelectorAll(".xt").forEach(t=>{const r=t.getBoundingClientRect();if(r.right>=x1&&r.left<=x2&&r.bottom>=y1&&r.top<=y2)hit.add(t.dataset.n)});
   P.sel=hit;xfSelShow(i)};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);removeEventListener("pointercancel",up);
   if(box){box.remove();box=null}if(moved){XF.marqueeMoved=true;setTimeout(()=>{XF.marqueeMoved=false},0);xfSelShow(i)}};
  addEventListener("pointermove",mv);addEventListener("pointerup",up);addEventListener("pointercancel",up)});
 W.addEventListener("wheel",e=>{if(!e.ctrlKey||!e.target.closest(".xbody")||XF.view==="list")return;e.preventDefault();const t=Date.now();if(t-(XF.wt||0)<120)return;XF.wt=t;xfZoom(xfZi(XF.zoom)+(e.deltaY<0?1:-1))},{passive:false});
 document.onkeydown=e=>{if(!W.isConnected||e.target.closest("input,textarea,select,dialog")||$("#dlg").open||$("#fctx").isConnected)return;const i=XF.act,P=XF.panes[i];
  // type to find: keys pressed over the items (not Ctrl or Alt shortcuts, not the voice talk key)
  const talk=typeof mbHere==="function"&&MB.me&&mbHere()&&mbKeyOk(e),here=e.target===document.body||W.contains(e.target);
  if(here&&!talk&&!e.ctrlKey&&!e.metaKey&&!e.altKey&&e.key.length===1&&(e.key!==" "||P.find)){e.preventDefault();xfFindType(i,(P.find||"")+e.key);return}
  if(P.find){if(e.key==="Backspace"){e.preventDefault();xfFindType(i,P.find.slice(0,-1));return}
   if(e.key==="Escape"){e.preventDefault();xfFindClear(i);return}
   if(e.key==="ArrowDown"||e.key==="ArrowUp"&&!e.altKey){e.preventDefault();xfFindStep(i,e.key==="ArrowDown"?1:-1);return}}
  if(e.altKey&&e.key==="Enter"){e.preventDefault();xfProps(i,[...P.sel]);return}
  if(e.key==="F5"){e.preventDefault();xfLoad(i)}else if(e.key==="Backspace"||(e.altKey&&e.key==="ArrowUp")){e.preventDefault();xfUp(i)}
  else if(e.altKey&&e.key==="ArrowLeft"){e.preventDefault();W.querySelector("[data-xf=back]").click()}else if(e.altKey&&e.key==="ArrowRight"){e.preventDefault();W.querySelector("[data-xf=fwd]").click()}
  else if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==="a"){e.preventDefault();P.sel=new Set(xfVisible(P).map(x=>x.name));xfPane(i)}
  else if(e.key==="Enter"&&P.sel.size===1){const x=P.ents.find(y=>P.sel.has(y.name));if(x)xfOpen(i,x)}
  else if(e.key==="Tab"&&!e.ctrlKey&&!XF.single){e.preventDefault();xfActivate(1-i)}
  else if(e.key==="Escape"&&P.sel.size){P.sel.clear();xfPane(i)}
  else if(e.key==="Delete"&&P.sel.size&&xfLocRoot(P.loc)&&!P.cached&&!xfBad(P.loc)&&!P.ents.some(x=>P.sel.has(x.name)&&x.vloc)){e.preventDefault();xfDelete(i,[...P.sel])}
  else if(e.key==="F2"&&P.sel.size===1&&xfLocRoot(P.loc)&&!P.cached){e.preventDefault();xfRename(i,[...P.sel][0]).catch(err=>toast(err.message,6000))}};
 // dragging items between the panes, onto folders, or onto the sidebar
 W.addEventListener("dragstart",e=>{const T=xfTileAt(e.target);if(!T||!T.e||T.e.vloc||T.P.cached){e.preventDefault();return}xfActivate(T.i);
  if(!T.P.sel.has(T.e.name)){T.P.sel=new Set([T.e.name]);T.P.anchor=T.e.name;$$(`#xp${T.i} .xt`).forEach(x=>x.classList.toggle("sel",T.P.sel.has(x.dataset.n)));xfInfo();xfStatus()}
  XD.src={i:T.i,loc:T.P.loc,names:[...T.P.sel]};e.dataTransfer.effectAllowed="copyMove";e.dataTransfer.setData("text/plain",XD.src.names.join("\n"));
  const g=document.createElement("div");g.className="fdghost";g.textContent=XD.src.names.length>1?XD.src.names.length+" items":XD.src.names[0];document.body.appendChild(g);e.dataTransfer.setDragImage(g,10,10);setTimeout(()=>g.remove(),0)});
 const clear=()=>{$$("#xw .xover,#xw .xno").forEach(x=>x.classList.remove("xover","xno"));const t=document.getElementById("fdtip");if(t)t.classList.remove("xnotip")};
 const target=e=>{const d=xfDropAt(e.target);if(!d)return null;
  if(XD.src){if(d.tile&&XD.src.loc===XF.panes[+d.tile.dataset.i].loc&&XD.src.names.includes(d.tile.dataset.n))return null;if(d.loc===XD.src.loc)return null;
   if(XD.src.names.some(n=>d.loc===joinLoc(XD.src.loc,n)||d.loc.startsWith(joinLoc(XD.src.loc,n)+"/")))return null}return d};
 W.addEventListener("dragover",e=>{const ext=!XD.src&&[...(e.dataTransfer.types||[])].includes("Files");if(!XD.src&&!ext)return;
  e.preventDefault();clear();W.classList.add("dragging");clearTimeout(XF.dgt);XF.dgt=setTimeout(()=>W.classList.remove("dragging"),400);const d=target(e);if(!d){e.dataTransfer.dropEffect="none";dragTip("");return}
  if(xfBad(d.loc)){e.dataTransfer.dropEffect="none";(d.tile||d.el).classList.add("xno");dragTip("✕ "+xfBadLabel(xfBad(d.loc))+": "+xfLabel(xfRootOf(d.loc)),e.clientX,e.clientY);const t=document.getElementById("fdtip");if(t)t.classList.add("xnotip");return}
  e.dataTransfer.dropEffect=XD.src?"move":"copy";(d.tile||d.el.classList.contains("xsi")||d.el.classList.contains("xcrumb")?d.el:d.pane||d.el).classList.add("xover");
  dragTip((XD.src?"Place in ":"Upload to ")+xfLabel(d.loc),e.clientX,e.clientY)});
 W.addEventListener("dragleave",e=>{if(!e.relatedTarget||!W.contains(e.relatedTarget)){clear();dragTip("")}});
 W.addEventListener("dragend",()=>{XD.src=null;clear();dragTip("");W.classList.remove("dragging")});
 W.addEventListener("drop",e=>{e.preventDefault();clear();dragTip("");W.classList.remove("dragging");const d=target(e),src=XD.src;XD.src=null;if(!d)return;
  if(xfBad(d.loc)){xfRefuse(d.loc);return}
  if(src){xfTransfer(src.loc,src.names,d.loc);return}
  const items=[...(e.dataTransfer.items||[])].filter(x=>x.kind==="file"),list=items.map(x=>{const en=x.webkitGetAsEntry&&x.webkitGetAsEntry();return en?{e:en}:{f:x.getAsFile()}}).filter(x=>x.e||x.f);
  if(!list.length)[...(e.dataTransfer.files||[])].forEach(f=>list.push({f}));
  xfDropIn(d.loc,list,[...(e.dataTransfer.files||[])])});
}
// files and folders dropped from this computer ask Move or Copy, like drags between panes.
// Move is offered in the Windows app, which knows where they are and can recycle them.
async function xfDropIn(dst,list,files){if(!list.length)return;const paths=WV&&files.length?await wvFilePaths(files):null,can=!!paths&&paths.length===list.length;
 const what=list.length>1?list.length+" items":`<b>${esc((list[0].f||list[0].e).name)}</b>`;
 const r=await moveCopyDialog(`Upload to ${xfLabel(dst)}`,`<p class="small">${what} from this computer<br>into <b>${esc(locLabel(dst))}</b></p><p class="xs muted">Files with the same name there are replaced.${can?" Move puts the originals in the Recycle Bin once everything has arrived.":""}</p>`,!can);
 if(!r)return;const all=await xfUpload(dst,list);
 if(r.mode!=="move"||!can)return;
 if(all){WV.postMessage("win:recycle:"+JSON.stringify(paths));toast("Moved; the originals are in the Recycle Bin",5000)}
 else toast("Not everything was uploaded, so the originals were left where they are",7000)}

// ---- the folder tree (0.9.3): the side bar's devices as an expanding tree of folders ----
// Turned on by the tree button in the toolbar or "Show in the folder tree" on the right-click
// menu. A device opens to its shared folders, a folder to its subfolders (read when opened;
// a sleeping device's from its saved index). Click: open in the active pane; drop: upload or
// copy into it, as on any folder in the side bar.
function xfTreeShow(on){XF.tree=on;xfSave();const b=$("#xw [data-xf=tree]");if(b.isConnected)b.setAttribute("aria-pressed",on);if(on)xfTreeOpenPath(XF.panes[XF.act].loc);xfSide()}
function xfTreeKids(loc){const p=loc.split("/");if(p[0]==="n"&&p.length===2){const n=XF.roots.nodes.find(x=>x.id===p[1]);return n?n.folders.map(f=>`n/${n.id}/${f}`):[]}
 const c=XF.tc.get(loc);return Array.isArray(c)?c.map(x=>joinLoc(loc,x)):null}
async function xfTreeFetch(loc){if(loc.split("/").length<3||Array.isArray(XF.tc.get(loc))||XF.tc.get(loc)==="busy")return;XF.tc.set(loc,"busy");
 try{const r=await api("/api/fs/list?files=1&loc="+encodeURIComponent(loc));XF.tc.set(loc,r.entries.filter(e=>e.dir).filter(sysFilter(locNas(loc))).map(e=>e.name).sort((a,b)=>a.localeCompare(b,undefined,{numeric:true,sensitivity:"base"})))}catch(e){XF.tc.set(loc,{err:e.message})}xfSide()}
function xfTreeToggle(loc){if(XF.tx.has(loc))XF.tx.delete(loc);else{XF.tx.add(loc);xfTreeFetch(loc)}xfSide()}
// open every folder above loc (and loc's own device)
function xfTreeOpenPath(loc){if(!loc)return;const p=loc.split("/");if(p[0]!=="n")return;for(let k=2;k<p.length;k++){const a=p.slice(0,k).join("/");XF.tx.add(a);xfTreeFetch(a)}}
function xfTreeReveal(loc){if(!XF.tree)XF.tree=true;xfTreeOpenPath(loc);xfTreeShow(true);setTimeout(()=>{const el=[...$$("#xside [data-xgo]")].find(x=>x.dataset.xgo===loc);if(el){el.scrollIntoView({block:"nearest"});el.classList.add("flash");setTimeout(()=>el.classList.remove("flash"),1500)}},350)}
function xfTreeHTML(cur){const self=XF.roots.self,out=[];
 const row=(loc,depth,ic,label,extra,leaf)=>{const open=XF.tx.has(loc),c=XF.tc.get(loc);
  out.push(`<button class="xsi xtr${cur===loc?" on":""}${xfBad(loc)?" unav":""}" data-xgo="${esc(loc)}" ${xfLocRoot(loc)?`data-dloc="${esc(loc)}"`:""} style="padding-left:${4+depth*14}px" title="${esc(label)}" aria-expanded="${leaf?"":open}"><span class="xtw${open?" open":""}${leaf||(Array.isArray(c)&&!c.length)?" none":""}" data-xtog="${esc(loc)}" aria-label="${open?"Collapse":"Expand"}">${svg("fwd",12)}</span>${ic}<span class="ell">${esc(label)}</span>${extra||""}</button>`);
  if(!open)return;if(c==="busy")out.push(`<div class="xtn" style="padding-left:${22+(depth+1)*14}px"><span class="spin"></span> Loading…</div>`);else if(c&&c.err)out.push(`<div class="xtn xred" style="padding-left:${22+(depth+1)*14}px">${esc(c.err)}</div>`);
  (xfTreeKids(loc)||[]).forEach(k=>row(k,depth+1,`<span class="xsic">${xfFolder(16,depth===0?(isSysRoot(XF.roots.nodes.find(n=>"n/"+n.id===loc)||{},k.split("/")[2])?"#8a93a0":"#4a9eef"):undefined)}</span>`,k.split("/").pop(),"",false))};
 XF.roots.nodes.slice().sort((a,b)=>(b.id===self)-(a.id===self)).forEach(n=>{const nd=nodeById(n.id)||n;row("n/"+n.id,0,`<span class="xsic">${svg(devIcon(nd),16)}</span>`,n.name,(n.id===self?'<small>this PC</small>':"")+(n.online?"":'<i class="dot off"></i>'),!n.folders.length)});
 return out.join("")}
function xfTreeMenu(e,loc,fav){const A=(icon,label,fn)=>({icon,label,fn}),deep=xfLocRoot(loc),open=XF.tx.has(loc);
 xfMenu(e,[fav&&A("edit","Rename…",()=>xfFavRename(loc)),A("folder","Open in the source pane",()=>{xfActivate(0);xfGo(0,loc)}),A("folder","Open in the destination pane",()=>{xfActivate(1);xfGo(1,loc)}),null,
  loc.startsWith("n/")&&A("ftree",open?"Collapse":"Expand",()=>xfTreeToggle(loc)),A("ftree",XF.tree?"Hide the folder tree":"Show the folder tree",()=>xfTreeShow(!XF.tree)),
  deep&&A("star",XF.favs.includes(loc)?"Remove from Favorites":"Add to Favorites",()=>{const x=XF.favs.indexOf(loc);x>=0?XF.favs.splice(x,1):XF.favs.push(loc);xfSave();xfSide()}),
  deep&&loc.startsWith("n/")&&ACT.usageFs&&A("pie","Disk usage of this folder",()=>ACT.usageFs(loc)),null,A("info","Properties",()=>xfProps(XF.act,[],loc))])}

// ---- right-click (0.9.2): open, copy or move to the other pane, download, rename, delete… ----
function xfMenu(e,items){ctxClose();if(XF.single)items=items.filter(x=>!x||!/other pane/.test(x.label||""));const it=[];items.forEach(x=>{if(x===null){if(it.length&&it[it.length-1])it.push(null)}else if(x&&x.fn)it.push(x)});while(it.length&&!it[it.length-1])it.pop();if(!it.length)return;
 const m=document.createElement("div");m.id="fctx";m.className="ctxmenu";m.setAttribute("role","menu");
 m.innerHTML=it.map((x,n)=>x?`<button role="menuitem" data-n="${n}" class="${x.cls||""}">${svg(x.icon,16)}<span>${esc(x.label)}</span></button>`:'<hr>').join("");
 document.body.appendChild(m);const r=m.getBoundingClientRect();m.style.left=Math.max(4,Math.min(e.clientX,innerWidth-r.width-8))+"px";m.style.top=Math.max(4,Math.min(e.clientY,innerHeight-r.height-8))+"px";
 m.onclick=ev=>{const b=ev.target.closest("[data-n]");if(!b)return;ctxClose();Promise.resolve(it[+b.dataset.n].fn()).catch(err=>toast(err.message,6000))};
 const f=m.querySelector("button");m.dataset.t=Date.now();if(f)f.focus({preventScroll:true});
 m.onkeydown=ev=>{const bs=[...m.querySelectorAll("button")],k=bs.indexOf(document.activeElement);if(ev.key==="ArrowDown"){ev.preventDefault();(bs[k+1]||bs[0]).focus()}else if(ev.key==="ArrowUp"){ev.preventDefault();(bs[k-1]||bs[bs.length-1]).focus()}else if(ev.key==="Escape")ctxClose()}}
function xfDownload(P,names){P.ents.filter(e=>names.includes(e.name)&&!e.dir).forEach((e,k)=>setTimeout(()=>{const l=document.createElement("a");l.href="/api/fs/read?loc="+encodeURIComponent(joinLoc(P.loc,e.name));l.download=e.name;document.body.appendChild(l);l.click();l.remove()},k*400))}
async function xfRename(i,name){const P=XF.panes[i];const e=P.ents.find(x=>x.name===name),to=await renameDialog(name,!!(e&&e.dir));if(!to)return;
 await api("/api/fs/op","POST",{op:"rename",loc:joinLoc(P.loc,name),name:to});await xfLoad(i,true);P.sel=new Set([to]);xfPane(i)}
async function xfDelete(i,names){const P=XF.panes[i],loc=P.loc;
 if(!await confirmDo(`Delete ${names.length>1?names.length+" items":`<b>${esc(names[0])}</b>`} from <b>${esc(locLabel(loc))}</b>? ${names.some(n=>(P.ents.find(e=>e.name===n)||{}).dir)?"Folders are deleted with everything in them. ":""}This cannot be undone.`,"Delete",true))return;
 const bad=[];let done=0;const setDel=new Set(names);
 XF.del={name:"",n:0,total:names.length};xfStatus();
 $$(`#xp${i} .xt`).forEach(x=>{if(setDel.has(x.dataset.n))x.classList.add("xdel")});
 try{for(let k=0;k<names.length;k++){const n=names[k];XF.del={name:n,n:k+1,total:names.length};xfStatus();try{await api("/api/fs/op","POST",{op:"delete",loc:joinLoc(loc,n)});done++}catch(err){bad.push([n,err.message])}}}
 finally{XF.del=null;xfStatus();$$(`#xp${i} .xt.xdel`).forEach(x=>x.classList.remove("xdel"))}
 [0,1].forEach(k=>{if(XF.panes[k].loc===loc)xfLoad(k,true)});if(!bad.length){toast(done>1?`Deleted ${done} items`:"Deleted");return}
 dialog({title:bad.length===1&&!done?esc(bad[0][0])+" was not deleted":`${bad.length} of ${bad.length+done} not deleted`,cancel:"Close",body:`<p class="small">${done?done+" deleted. ":""}These could not be deleted:</p><ul class="small" style="margin:6px 0 8px 18px">${bad.map(([n,m])=>`<li><b>${esc(n)}</b>: ${esc(m)}</li>`).join("")}</ul><p class="xs muted">${esc(delHint(bad[0][1]))}</p>`})}
function xfJob(src,names,dst,mode){if(xfBad(dst)){xfRefuse(dst);return}return api("/api/jobs","POST",{src:names.map(n=>joinLoc(src,n)),dst,mode,conflict:"keepboth",verify:true,wake:true}).then(j=>{toast((mode==="move"?"Moving":"Copying")+" on "+(j.nodeName||"")+". The status bar shows the progress.",5000);XF.jobs=(XF.jobs||[]).concat([{}]);xfStatus();setTimeout(()=>[0,1].forEach(k=>xfLoad(k,true)),2500)})}
function xfContext(e){const tr0=e.target.closest(".xside [data-xgo]");if(tr0){e.preventDefault();xfTreeMenu(e,tr0.dataset.xgo,tr0.classList.contains("fav"));return}
 const pane=e.target.closest(".xpane");if(!pane)return;const i=+pane.dataset.i,P=XF.panes[i],O=XF.panes[1-i];e.preventDefault();xfActivate(i);
 const T=xfTileAt(e.target),real=xfLocRoot(P.loc)&&!P.cached&&!xfBad(P.loc),oth=xfLocRoot(O.loc)&&!O.cached&&!xfBad(O.loc)&&O.loc!==P.loc,tr=canAny("files.transfer"),A=(icon,label,fn,cls)=>({icon,label,fn,cls});
 if(!T||!T.e){const pl=P.loc.split("/");if(pl[0]==="n"&&pl.length===2){if(xfCanPublish())xfMenu(e,[A("pubfolder","Publish a folder…",()=>ACT.xfPublish(pl[1])),A("refresh","Refresh",()=>xfLoad(i))]);return}
  if(!xfLocRoot(P.loc))return;
  xfMenu(e,[real&&A("folderplus","New folder",()=>ACT.xfMkdir()),real&&A("up","Upload files here…",()=>ACT.xfUploadPick()),A("refresh","Refresh",()=>xfLoad(i)),null,
   A("star",XF.favs.includes(P.loc)?"Remove from Favorites":"Add to Favorites",()=>{const k=XF.favs.indexOf(P.loc);k>=0?XF.favs.splice(k,1):XF.favs.push(P.loc);xfSave();xfPane(i);xfSide()}),
   A("ftree","Show in the folder tree",()=>xfTreeReveal(P.loc)),
   P.ents.length&&A("check","Select all",()=>{P.sel=new Set(xfVisible(P).map(x=>x.name));xfPane(i)}),null,A("info","Properties",()=>xfProps(i,[]))]);return}
 const n=T.e.name;if(!P.sel.has(n)){P.sel=new Set([n]);P.anchor=n;$$(`#xp${i} .xt`).forEach(x=>x.classList.toggle("sel",P.sel.has(x.dataset.n)));xfInfo();xfStatus()}
 const sel=P.ents.filter(x=>P.sel.has(x.name)),names=sel.map(x=>x.name),one=sel.length===1?sel[0]:null,loc=one?xfEntLoc(P,one):"",k=one&&!one.dir?fkind(one.name):"";
 // after 1.0.6: a File Drop link for what is selected (published folders only, on a device that is awake)
 const send=!P.cached&&navVisible("drop")&&sel.length&&sel.every(x=>!x.dev&&!x.store&&/^n\/[^/]+\/./.test(xfEntLoc(P,x)))?A("link","Create Send Link",()=>dropSendItems(sel.map(x=>({path:xfEntLoc(P,x),name:x.name,isDir:!!x.dir,size:x.dir?(x.tree||0):x.size})))):null;
 // devices, storage and shared-folder tiles (Home and a device's page): open, favorites
 if(one&&one.vloc){xfMenu(e,[A("folder","Open",()=>xfOpen(i,one)),!XF.single&&!one.dev&&!one.store&&xfLocRoot(one.vloc)?A("folder","Open in the other pane",()=>{xfActivate(1-i);xfGo(1-i,one.vloc)}):null,
  !one.store?A("ftree","Show in the folder tree",()=>xfTreeReveal(one.vloc)):null,
  xfLocRoot(one.vloc)?A("star",XF.favs.includes(one.vloc)?"Remove from Favorites":"Add to Favorites",()=>{const x=XF.favs.indexOf(one.vloc);x>=0?XF.favs.splice(x,1):XF.favs.push(one.vloc);xfSave();xfSide()}):null,send,null,A("info","Properties",()=>xfProps(i,names))]);return}
 const files=sel.filter(x=>!x.dir),items=[];
 if(one&&one.dir)items.push(A("folder","Open",()=>xfGo(i,loc)),!XF.single?A("folder","Open in the other pane",()=>{xfActivate(1-i);xfGo(1-i,loc)}):null,!P.cached&&A("ftree","Show in the folder tree",()=>xfTreeReveal(loc)));
 if(one&&!one.dir&&!P.cached){if(poppable(one.name))items.push(A(k==="video"||k==="audio"?"play":"popout",k==="video"||k==="audio"?"Play":"Open",()=>xfOpen(i,one)));
  if(canWatch(loc,one.name))items.push(A("userplus","Watch Together",()=>wtCreate(loc)));
  if(isArchive(one.name))items.push(A("archive","Extract…",()=>archiveOpen(loc,oth?O.loc:P.loc)));
  if(WV&&(k==="video"||k==="audio")){const saved=typeof wtOpenWithSaved==="function"?wtOpenWithSaved(one.name):"";if(saved){const appName=saved.split(/[\\/]/).pop().replace(/\.exe$/i,"");items.push(A("play","Open in "+appName,()=>wtOpenWith(loc,one.name)),A("settings","Choose app on this PC…",()=>wtOpenWith(loc,one.name,{choose:true})))}else items.push(A("play","Open in an app on this PC…",()=>wtOpenWith(loc,one.name)))}
  if(openablePC(P.loc))items.push(A("pc","Open on "+openablePC(P.loc).name,()=>api("/api/fs/open","POST",{loc}).then(()=>toast("Opened on "+openablePC(P.loc).name))))}
 items.push(null);
 if(!XF.single&&real&&oth&&tr){items.push(A("copy",`Copy to ${xfLabel(O.loc)}`,()=>xfJob(P.loc,names,O.loc,"copy")),A("transfers",`Move to ${xfLabel(O.loc)}`,()=>xfJob(P.loc,names,O.loc,"move")))}
 if(files.length&&!P.cached&&canAny("files.download"))items.push(A("down",files.length>1?`Download ${files.length} files`:"Download",()=>xfDownload(P,files.map(x=>x.name))));
 items.push(send);
 if(one&&one.dir&&xfLocRoot(loc))items.push(A("star",XF.favs.includes(loc)?"Remove from Favorites":"Add to Favorites",()=>{const x=XF.favs.indexOf(loc);x>=0?XF.favs.splice(x,1):XF.favs.push(loc);xfSave();xfSide()}));
 items.push(null);
 if(one&&real)items.push(A("edit","Rename",()=>xfRename(i,one.name)));
 if(real)items.push(A("trash",sel.length>1?`Delete ${sel.length} items`:"Delete",()=>xfDelete(i,names),"crit"));
 items.push(null,A("info","Properties",()=>xfProps(i,names)));
 xfMenu(e,items)}

// ---- Properties, as in File Explorer: the selected items, or the folder the pane shows ----
const xfN=(n,w,plus)=>`${n.toLocaleString()}${plus?"+":""} ${w}${n===1&&!plus?"":"s"}`;
const xfSizeText=(n,plus)=>`${bytes(n)}${plus?"+":""} <span class="muted">(${(n||0).toLocaleString()} bytes)</span>`;
const xfDate=t=>t?esc(new Date(t*1000).toLocaleString([], {dateStyle:"full",timeStyle:"medium"})):"";
const xfTypeName=e=>e.dev?"Device":e.store?"Storage":e.share?"Shared folder":e.dir?"File folder":fext(e.name)?fext(e.name).toUpperCase()+" file":"File";
async function xfProps(i,names,at){const P=at===undefined?XF.panes[i]:{loc:at,ents:[]};let sel=P.ents.filter(e=>names.includes(e.name)),loc="",parent=P.loc;
 if(!sel.length){if(!P.loc)return;const p=P.loc.split("/"),root=p[0]==="n"&&p.length===2;
  sel=[{name:xfLabel(P.loc),dir:true,dev:root?nodeById(p[1])||{id:p[1]}:null,store:p[0]==="s"&&p.length===2,share:p[0]==="n"&&p.length===3}];loc=xfLocRoot(P.loc)?P.loc:"";parent=p.slice(0,-1).join("/")}
 const one=sel.length===1?sel[0]:null;if(one&&!loc)loc=one.vloc?(xfLocRoot(one.vloc)?one.vloc:""):xfEntLoc(P,one);
 if(one&&one.vloc)parent=one.vloc.split("/").slice(0,-1).join("/");
 const rows={},row=(k,label,v)=>{rows[k]=[label,v]},where=parent&&xfLocRoot(parent)?locLabel(parent):parent&&parent.startsWith("n/")?nodeName(parent.split("/")[1]):xfLabel("");
 const types=new Set(sel.map(xfTypeName)),dirs=sel.filter(e=>e.dir).length;
 row("type","Type",esc(types.size===1?[...types][0]:"Multiple types"));
 row("loc","Location",esc(where));
 const listed=sel.reduce((a,e)=>a+((e.dir?e.tree:e.size)||0),0),unknown=sel.some(e=>e.dir&&!e.tree);
 const ask=loc?"loc="+encodeURIComponent(loc):!one&&xfLocRoot(P.loc)&&!sel.some(e=>e.vloc)&&sel.length<=1000?"loc="+encodeURIComponent(P.loc)+sel.map(e=>"&name="+encodeURIComponent(e.name)).join(""):"";
 const live=ask&&!P.cached&&!(one&&(one.dev||one.store));
 if(one&&!one.dir){row("size","Size",xfSizeText(one.size));row("disk","Size on disk",live?"…":"")}
 else if(!(one&&(one.dev||one.store))){row("size","Size",live?"Measuring…":listed||!unknown?xfSizeText(listed,unknown):"Not known");row("disk","Size on disk",live?"…":"");
  row("has","Contains",one?(live?"…":""):`${xfN(sel.length-dirs,"file")}, ${xfN(dirs,"folder")} selected${live?" …":""}`)}
 if(one){if(one.dev&&one.dev!==true)row("status","Status",nodeById(one.dev.id)&&!nodeById(one.dev.id).online?"Asleep":"Online");
  if(one.store&&one.store.free)row("free","Free space",bytes(one.store.free));
  row("cr","Created","");row("mod","Modified",xfDate(one.mod));row("acc","Accessed","");row("attr","Attributes","");row("path","Path on the device","")}
 const html=()=>Object.values(rows).filter(r=>r[1]!=="").map(([k,v])=>`<dt>${k}</dt><dd>${v}</dd>`).join("");
 const note=P.cached?"The device is asleep: these are the details from its saved index.":"";
 dialog({title:one?esc(one.name)+" Properties":sel.length+" items Properties",cancel:"Close",body:`<div class="xprops"><div class="xprops-h">${one?xfIcon(P,{...one,name:one.name},48,i):xfPage(48,{name:"x"})}<b>${one?esc(one.name):sel.length+" items"}</b></div><dl class="xkv" id="xpr">${html()}</dl><p class="xs muted" id="xprn">${note}</p></div>`});
 const box=$("#xpr");
 // the icon of a picture or video tile is filled in by the thumbnail stream; here the plain one does
 $$("#dlg .xprops-h img[data-thumb-name]").forEach(im=>{const u=XF.tstreams&&XF.tstreams[i]&&XF.tstreams[i].map.get(im.dataset.thumbName);if(u)im.src=u;else{const c=im.closest(".xic");if(c)c.innerHTML=c.dataset.f||""}});
 if(!live)return;
 try{const r=await api("/api/fs/props?"+ask);if(!box.isConnected)return;const plus=r.partial;
  if(r.onDisk>=0){rows.disk=["Size on disk",xfSizeText(r.onDisk,plus)]}else delete rows.disk;
  if(one){if(!r.dir)rows.size=["Size",xfSizeText(r.size)];else if(r.onDisk>=0){rows.size=["Size",xfSizeText(r.size,plus)];rows.has=["Contains",`${xfN(r.files,"file",plus)}, ${xfN(r.folders,"folder",plus)}`]}
    else{delete rows.size;delete rows.has}
   rows.cr=["Created",xfDate(r.created)];rows.mod=["Modified",xfDate(r.modified)];rows.acc=["Accessed",xfDate(r.accessed)];
   rows.attr=["Attributes",[r.readOnly&&"Read-only",r.hidden&&"Hidden"].filter(Boolean).join(", ")||(r.onDisk>=0?"None":"")];rows.path=["Path on the device",esc(r.path||"")]}
  else{rows.size=["Size",xfSizeText(r.size,plus)];rows.has=["Contains",`${xfN(r.files,"file")}, ${xfN(r.folders,"folder")}`]}
  box.innerHTML=html();if(plus)$("#xprn").textContent="A + means at least this much: not everything could be counted."}
 catch(err){if(!box.isConnected)return;["size","disk","has"].forEach(k=>{if(rows[k]&&/…|Measuring/.test(rows[k][1]))delete rows[k]});box.innerHTML=html();$("#xprn").textContent="More details could not be read: "+err.message}}

// ---- the window's look: Windows 11 dark explorer ----
(()=>{const st=document.createElement("style");st.textContent=`
.xw{--xbg:#1c1f24;--xside:#22262c;--xpane:#1a1d22;--xinfo:#23272e;--xline:rgba(255,255,255,.075);--xtext:#e8eaed;--xmuted:#a3a9b2;--xhov:rgba(255,255,255,.06);--xsel:rgba(96,160,255,.20);--xselb:rgba(120,175,255,.75);background:var(--xbg)}
html.light .xw{--xbg:#f3f5f8;--xside:#eceff3;--xpane:#fbfcfd;--xinfo:#f0f2f5;--xline:rgba(0,0,0,.09);--xtext:#1b1f24;--xmuted:#5c6570;--xhov:rgba(0,0,0,.05);--xsel:rgba(0,103,192,.12);--xselb:rgba(0,103,192,.6)}
html.light .xw .xbad{color:#6b1a1a;background:rgba(220,50,50,.08)}html.light .xw .xbad b{color:#8f1d1d}html.light .xw .xbtn{color:#1b1f24;border-color:rgba(0,0,0,.2)}
body.xferpop{background:#1c1f24}html.light body.xferpop{background:#f3f5f8}
body.xferpop #popbar{background:#1c1f24;border-bottom:0}html.light body.xferpop #popbar{background:#f3f5f8}
body.popwin.xferpop main{padding:0;gap:0;flex:1 1 auto;min-height:0}body.xferpop .mainwrap{overflow:hidden}
.xw{display:grid;grid-template-rows:auto minmax(0,1fr) auto;height:calc(100vh - 40px);background:var(--xbg);color:var(--xtext);font-size:13px;user-select:none}
.xw.inline{height:calc(100vh - 96px);min-height:420px;border-radius:12px;overflow:hidden;border:1px solid var(--xline)}
.xtop{display:flex;align-items:center;gap:4px;padding:6px 10px 8px}
.xb.xpubb{width:auto;padding:0 12px;gap:6px;display:inline-flex;align-items:center;font-size:13px;font-weight:600;color:var(--accent)}.xb.xpubb:hover{background:color-mix(in srgb,var(--accent) 14%,transparent)}
body.popwin #popbar .pbtools button.pbpub{width:auto;padding:0 12px;gap:6px;display:inline-flex;align-items:center;font-size:13px;font-weight:600;color:var(--accent)}
.xb{width:34px;height:32px;border:0;border-radius:6px;background:none;color:var(--xtext);display:inline-grid;place-items:center;flex:none;cursor:pointer}
.xb:hover:not(:disabled){background:var(--xhov)}.xb:disabled{opacity:.35;cursor:default}.xb[aria-pressed=true]{background:var(--xhov);color:var(--accent)}.xb.sm{width:28px;height:26px}
.xsep{width:1px;height:18px;background:var(--xline);margin:0 6px;flex:none}
.xsys{display:flex;align-items:center;white-space:nowrap;padding:0 4px}.xsys .chk{gap:6px;margin:0}.xsys.hide,.xsys.hide+.xsep{display:none}
.xtop .grow{flex:1}
.xmain{display:grid;grid-template-rows:auto minmax(0,1fr);min-width:0;min-height:0}
.xfilterbar{display:flex;align-items:center;justify-content:center;padding:5px 10px;background:var(--xbg);border-bottom:1px solid var(--xline)}
.xsearch{flex:0 1 260px;max-width:260px;width:100%;margin:0;display:flex;align-items:center;gap:6px;height:28px;padding:0 10px;border-radius:6px;background:rgba(255,255,255,.055);border:1px solid var(--xline);border-bottom-color:color-mix(in srgb,var(--xtext) 26%,transparent);color:var(--xmuted)}
.xsearch input{flex:1;background:none;border:0;outline:0;color:var(--xtext);min-height:0;padding:0;font-size:12.5px}.xsearch:focus-within{border-bottom:2px solid var(--accent)}
.xmarquee{position:fixed;z-index:2147482000;pointer-events:none;border:1px solid var(--accent);background:color-mix(in srgb,var(--accent) 22%,transparent);border-radius:2px}
.xt.xdel{opacity:.42;pointer-events:none;filter:grayscale(.6)}
.xtsz,.xtdur{position:absolute;z-index:2;font-size:10px;line-height:1.2;padding:1px 4px;border-radius:3px;background:rgba(0,0,0,.68);color:#fff;pointer-events:none;font-variant-numeric:tabular-nums;max-width:95%;overflow:hidden;white-space:nowrap}
.xtsz{top:2px;left:2px}.xtdur{bottom:2px;right:2px}.xtdur[hidden]{display:none}
.xsortw{display:inline-flex;align-items:center;gap:4px}.xsortw label{margin:0}.xsortw select{width:auto;min-height:0;height:24px;padding:0 4px;font-size:12px;border-radius:4px;background:rgba(255,255,255,.06);color:var(--xtext);border:1px solid var(--xline)}
html.light .xw .xsortw select{background:rgba(0,0,0,.04)}
.xchk{gap:4px;margin:0;font-size:12px;color:var(--xmuted);cursor:pointer}.xchk input{margin:0}
.xmid{display:grid;grid-template-columns:minmax(150px,210px) minmax(0,1fr) 270px;min-height:0;border-top:1px solid var(--xline);border-bottom:1px solid var(--xline)}.xw.noinfo .xmid{grid-template-columns:minmax(150px,210px) minmax(0,1fr)}.xw.noinfo .xinfo{display:none}
.xside{background:var(--xside);overflow:auto;padding:8px 6px;display:flex;flex-direction:column;gap:1px;border-right:1px solid var(--xline)}
.xshb{display:flex;align-items:center;justify-content:space-between;width:100%;border-width:1px 0 0;background:none;font-family:inherit;text-align:left;cursor:pointer;flex:none}.xshb:hover{color:var(--text)}.xshb[aria-expanded="false"] svg{transform:rotate(-90deg)}
.xsh{font-size:11px;color:var(--xmuted);padding:12px 10px 4px;border-top:1px solid var(--xline);margin-top:6px}
.xsi{display:flex;align-items:center;gap:10px;height:32px;padding:0 10px;border:0;border-radius:6px;background:none;color:var(--xtext);text-align:left;font-size:13px;position:relative;min-width:0;cursor:pointer}
.xsi:hover{background:var(--xhov)}.xsi.on{background:rgba(255,255,255,.09)}.xsi.on::before{content:"";position:absolute;left:0;top:9px;bottom:9px;width:3px;border-radius:2px;background:var(--accent)}
.xsi.sub{padding-left:30px;height:28px}.xsi small{margin-left:auto;color:var(--xmuted);font-size:10px;white-space:nowrap}.xsi .ell{min-width:0;flex:1}.xsic{display:inline-flex;flex:none;color:#7fb7ff}
.xpanes{display:grid;grid-template-columns:1fr 1fr;gap:1px;background:var(--xline);min-width:0;min-height:0}
.xpane{display:flex;flex-direction:column;min-width:0;min-height:0;background:var(--xpane);position:relative}
.xpane::after{content:"";position:absolute;inset:0;pointer-events:none;border:2px solid transparent;border-radius:2px}.xpane.act::after{border-top-color:var(--accent)}.xpane.xover::after{border-color:var(--accent);background:color-mix(in srgb,var(--accent) 8%,transparent)}
.xph{display:flex;align-items:center;gap:4px;padding:6px 8px;border-bottom:1px solid var(--xline);min-width:0}
.xpane{container-type:inline-size}@container (max-width:360px){.xrole{display:none}}
.xrole{font-size:10px;text-transform:uppercase;letter-spacing:.06em;color:var(--xmuted);padding:2px 6px;border:1px solid var(--xline);border-radius:4px;flex:none}.xpane.act .xrole{color:var(--accent);border-color:color-mix(in srgb,var(--accent) 50%,transparent)}
.xcrumbs{display:flex;align-items:center;min-width:0;flex:1;overflow:hidden;white-space:nowrap}.xcs{color:var(--xmuted);display:inline-flex;flex:none}
.xcrumb{border:0;background:none;color:var(--xtext);padding:3px 6px;border-radius:5px;display:inline-flex;align-items:center;gap:6px;font-size:13px;min-width:0;overflow:hidden;text-overflow:ellipsis;cursor:pointer}.xcrumb:hover,.xcrumb.xover{background:var(--xhov)}.xcrumb{flex:0 1000 auto;white-space:nowrap}.xcrumb:last-child{font-weight:600;flex:0 1 auto}.xcs{flex:none}
.xnote{font-size:12px;color:var(--warn);overflow-wrap:anywhere;background:rgba(243,198,107,.08);padding:6px 12px;border-bottom:1px solid var(--xline)}
.xbody{flex:1;overflow:auto;padding:10px;display:grid;grid-template-columns:repeat(auto-fill,minmax(calc(var(--z) + 36px),1fr));align-content:start;gap:22px 28px;outline:0}
.xbody>.empty{grid-column:1/-1;color:var(--xmuted)}
.xtile{display:flex;flex-direction:column;align-items:center;gap:6px;padding:8px 4px 6px;border-radius:6px;border:1px solid transparent;text-align:center;min-width:0;cursor:default;justify-self:center;width:100%;max-width:calc(var(--z) + 24px)}
.xtile:hover{background:var(--xhov)}.xt.sel{background:var(--xsel);border-color:var(--xselb)}.xt.xflash{animation:xflash .8s ease-in-out 3}@keyframes xflash{50%{box-shadow:0 0 0 3px var(--accent)}}.xt.xover{background:color-mix(in srgb,var(--accent) 22%,transparent);border-color:var(--accent)}
.xic{display:flex;align-items:center;justify-content:center;width:100%}
.xnm{font-size:12.5px;line-height:1.3;max-width:100%;overflow:hidden;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;word-break:break-word}.xsub{font-size:11px;color:var(--xmuted);margin-top:-4px}
.xthumb{display:flex;align-items:center;justify-content:center;width:100%}.xthumb img{max-width:100%;max-height:100%;border-radius:4px;box-shadow:0 2px 8px rgba(0,0,0,.45);object-fit:contain}
.xpage{position:relative;display:inline-flex;flex-direction:column;align-items:center;justify-content:center;gap:4%;background:linear-gradient(180deg,#f4f6f9,#dfe4ea);border-radius:3px 18% 3px 3px;box-shadow:0 1px 3px rgba(0,0,0,.4);color:var(--k)}
.xpage::before{content:"";position:absolute;right:0;top:0;width:24%;height:18%;background:linear-gradient(225deg,transparent 50%,#b9c1cc 50%);border-radius:0 0 0 3px}
.xpage b{font-size:9px;font-weight:700;color:#fff;background:var(--k);padding:1px 4px;border-radius:3px;max-width:90%;overflow:hidden}.xpk{display:inline-flex}
.xdev{display:inline-flex;color:#8fc1ff}.xdev.off{opacity:.45}
.xbody.list{display:flex;flex-direction:column;gap:0;padding:4px 28px 4px 6px}.xbody.list .xrow:not(.xhead){flex:none;margin-top:8px}
.xpane{container-type:inline-size}.xrow{display:grid;grid-template-columns:26px minmax(0,1fr) 56px 72px 96px;align-items:center;gap:8px;height:30px;padding:0 6px;border-radius:5px;border:1px solid transparent;font-size:12.5px}
.xrow.xhead{color:var(--xmuted);font-size:11.5px;height:26px;border-bottom:1px solid var(--xline);border-radius:0;position:sticky;top:-4px;background:var(--xpane);z-index:1}.xrow .r{text-align:right}.xrow .xic{justify-content:center}
.xrow .xpage b{display:none}
@container (max-width:340px){.xrow{grid-template-columns:26px minmax(0,1fr) 72px}.xrow>:nth-child(3),.xrow>:nth-child(5){display:none}}
.xinfo{background:var(--xinfo);overflow:auto;padding:12px 14px;border-left:1px solid var(--xline)}
.xih{display:flex;align-items:center;gap:8px;color:var(--xtext);margin-bottom:12px}.xih svg{color:var(--accent)}
.xprev{display:flex;align-items:center;justify-content:center;min-height:120px;max-height:220px;margin-bottom:10px;border-radius:8px;overflow:hidden;background:rgba(0,0,0,.18)}.xprev img{max-width:100%;max-height:220px;object-fit:contain;display:block}.xprev.multi{gap:10px}
mark.xhit{background:color-mix(in srgb,var(--accent) 55%,transparent);color:inherit;border-radius:2px;padding:0}
.xfind{position:absolute;left:50%;bottom:12px;transform:translateX(-50%);z-index:2;display:flex;align-items:center;gap:8px;max-width:92%;height:34px;padding:0 6px 0 14px;border-radius:17px;background:var(--xinfo);border:1px solid color-mix(in srgb,var(--accent) 60%,transparent);box-shadow:0 6px 18px rgba(0,0,0,.35);font-size:13px;white-space:nowrap}
.xfind b{overflow:hidden;text-overflow:ellipsis;white-space:pre;min-width:0}.xfind button{border:0;background:none;color:var(--xmuted);cursor:pointer;font-size:11.5px;height:24px;min-width:24px;border-radius:12px;display:inline-grid;place-items:center;flex:none;padding:0 6px}.xfind button:hover{background:var(--xhov);color:var(--xtext)}.xfind.none{border-color:#e05252}.xfind.none button[data-xf=findnext]{color:#ff6b6b}
.xprops-h{display:flex;align-items:center;gap:12px;margin-bottom:14px;padding-bottom:12px;border-bottom:1px solid rgba(127,127,127,.25);word-break:break-word}.xprops-h>:first-child{flex:none;width:56px;display:flex;justify-content:center}.xprops .xkv{grid-template-columns:120px 1fr;gap:9px 10px;font-size:12.5px}
.xiname{font-weight:600;word-break:break-word;margin-bottom:8px}
.xkv{display:grid;grid-template-columns:96px 1fr;gap:6px 8px;margin:0 0 10px;font-size:12px}.xkv dt{color:var(--xmuted)}.xkv dd{margin:0;word-break:break-word}
.xbad{display:flex;gap:14px;align-items:flex-start;margin:12px;padding:16px 18px;border-radius:10px;background:rgba(232,72,72,.14);border:2px solid #e05252;color:#ffd9d9}.xbad>svg{color:#ff6b6b;flex:none;margin-top:2px}.xbad b{font-size:15px;color:#fff;display:block;margin-bottom:6px}.xbad p{margin:0 0 6px;font-size:12.5px;line-height:1.45}
.xbtn{display:inline-flex;align-items:center;gap:6px;margin-top:6px;padding:6px 12px;border-radius:6px;border:1px solid rgba(255,255,255,.25);background:rgba(255,255,255,.08);color:#fff;font-size:12.5px;cursor:pointer}.xbtn:hover{background:rgba(255,255,255,.16)}
.xpane.bad::after{border-color:#e05252}.xred{color:#ff6b6b!important;display:inline-flex;align-items:center;gap:3px}.xt.unav .xic{opacity:.45;filter:grayscale(.6)}.xt.unav .xnm,.xsi.unav .ell{color:#ff9b9b}.xt.xno,.xsi.xno{background:rgba(232,72,72,.18)!important;border-color:#e05252!important}
.xw.dragging .xt[data-dloc]:not(.unav){background:linear-gradient(160deg,color-mix(in srgb,var(--accent) 20%,transparent),color-mix(in srgb,var(--accent) 6%,transparent));border-color:color-mix(in srgb,var(--accent) 45%,transparent);border-style:dashed}
.xw.dragging .xpane[data-dloc]:not(.bad) .xbody{background:linear-gradient(180deg,color-mix(in srgb,var(--accent) 3%,transparent),color-mix(in srgb,var(--accent) 9%,transparent))}
.xw.dragging .xpane.xover .xbody{background:linear-gradient(180deg,color-mix(in srgb,var(--accent) 9%,transparent),color-mix(in srgb,var(--accent) 20%,transparent))}
.xw.dragging .xt.xover{background:linear-gradient(160deg,color-mix(in srgb,var(--accent) 45%,transparent),color-mix(in srgb,var(--accent) 22%,transparent))!important;border-style:solid;border-color:var(--accent)}
.xw.dragging .xsi[data-dloc]:not(.unav){background:linear-gradient(90deg,color-mix(in srgb,var(--accent) 14%,transparent),transparent)}.xw.dragging .xsi.xover{background:linear-gradient(90deg,color-mix(in srgb,var(--accent) 38%,transparent),color-mix(in srgb,var(--accent) 10%,transparent))}
.xdz{display:none}.xw.dragging .xpane[data-dloc]:not(.bad) .xdz{display:block;position:absolute;left:50%;bottom:12px;transform:translateX(-50%);padding:5px 12px;border-radius:14px;font-size:12px;pointer-events:none;color:var(--xtext);background:color-mix(in srgb,var(--accent) 22%,var(--xpane));border:1px solid color-mix(in srgb,var(--accent) 50%,transparent);text-align:center;width:max-content;max-width:90%;line-height:1.35}
.xw.dragging .xpane.xover .xdz{background:var(--accent);color:var(--on,#fff)}
#fdtip.xnotip{background:#c42b1c!important;color:#fff!important}
.xhint{font-size:11.5px;color:var(--xmuted);margin-top:8px}
.xstat{display:flex;align-items:center;gap:4px;padding:4px 12px;min-height:34px;color:var(--xmuted);font-size:12px;white-space:nowrap;overflow:hidden}
.xstat input[type=range]{width:110px;accent-color:var(--accent);min-height:0}.xzl{min-width:92px;text-align:right;padding-right:4px}
.xthumb{position:relative}.xthumb .xplay{position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);display:grid;place-items:center;padding:6px;border-radius:50%;background:rgba(0,0,0,.55);color:#fff;pointer-events:none}
.xtr{gap:6px}.xtw{display:inline-grid;place-items:center;width:16px;height:16px;flex:none;border-radius:3px;color:var(--xmuted);transition:transform .12s}.xtw:hover{background:var(--xhov);color:var(--xtext)}.xtw.open{transform:rotate(90deg)}.xtw.none{visibility:hidden}
.xtn{font-size:11.5px;color:var(--xmuted);padding:4px 8px;display:flex;gap:6px;align-items:center}.xsi.flash{animation:xflash 1.4s}@keyframes xflash{0%,60%{background:color-mix(in srgb,var(--accent) 35%,transparent)}}.xstat .grow{flex:1}
.xprog{display:inline-flex;align-items:center;gap:6px;color:var(--xtext);min-width:0;overflow:hidden}.xprog i{display:inline-block;width:90px;height:4px;border-radius:2px;background:linear-gradient(90deg,var(--accent) var(--p),rgba(255,255,255,.15) var(--p));flex:none}
.xlink{border:0;background:none;color:var(--accent);display:inline-flex;align-items:center;gap:6px;font-size:12px;cursor:pointer}
.xw{container:xw/inline-size}@container xw (max-width:860px){.xmid,.xw.noinfo .xmid{grid-template-columns:150px minmax(0,1fr)}.xinfo{display:none}.xtop{flex-wrap:wrap}.xtop .xsep{display:none}.xsearch{flex:0 1 220px;max-width:220px}}@container xw (max-width:460px){.xzl{display:none}.xstat input[type=range]{width:80px}}
@container xw (max-width:560px){.xmid,.xw.noinfo .xmid{grid-template-columns:minmax(0,1fr)}.xside{display:none}.xpanes{grid-template-columns:minmax(0,1fr);grid-template-rows:1fr 1fr}}
.xw.single .xpanes{grid-template-columns:1fr;grid-template-rows:1fr}
.xw.single #xp1{display:none}
.xw.single .xpane::after{border-top-color:transparent}
.xw.single .xrole,.xw.single [data-xf="send"],.xw.single [data-xf="swap"]{display:none}`;document.head.appendChild(st)})();

// ---- 0.9.9: publish a folder from Files (admin or higher). The device is the one the active
// pane shows (or this device on Home); the dialog can switch it. The folder is published on that
// device through POST /api/folders, which checks devices.config there.
const xfCanPublish=()=>!!(S.me&&(S.me.master||S.me.role==="admin"));
function xfPubDevice(){const P=XF.panes[XF.act],p=(P.loc||"").split("/");if(p[0]==="n"&&p[1])return p[1];return XF.roots.self||(S.me||{}).node||S.node}
ACT.xfPublish=async nid=>{if(!xfCanPublish()){toast("Only an admin can publish folders");return}
 const nodes=(XF.roots.nodes||[]).map(n=>nodeById(n.id)||n).filter(n=>n.online!==false&&can("devices.config",n.id));
 if(!nodes.length){toast("No device you may configure is online");return}
 let id=nid||xfPubDevice();if(!nodes.some(n=>n.id===id))id=nodes[0].id;
 const ph=n=>n&&n.os==="windows"?"D:\\Media":"/volume1/media";
 const browse=n=>browseBtn({abs:1,node:n,title:"Choose the folder to publish"});
 const r=await dialog({title:"Publish a folder",ok:"Publish",
  body:`<p class="small muted" style="margin-top:0">The folder can then be browsed and copied through Action Tunnel. Choose who sees it in Admin › Users.</p>
  <label class="f">Device<select name="node" id="xpbnode">${nodes.map(n=>`<option value="${esc(n.id)}" ${n.id===id?"selected":""}>${esc(n.name)}</option>`).join("")}</select></label>
  <label class="f">Folder on the device<span class="row nowrap" style="gap:6px"><input name="path" id="xpbpath" required autocomplete="off" placeholder="${esc(ph(nodes.find(n=>n.id===id)))}"><span id="xpbbr">${browse(id)}</span></span></label>
  <label class="f">Name<input name="name" id="xpbname" maxlength="40" autocomplete="off" placeholder="The name people see"></label>
  <label class="chk" title="Subfolders can be opened and copied"><input type="checkbox" name="subfolders" checked><span>Include subfolders</span></label>`,
  onOk:async(v,d)=>{const path=(v.path||"").trim();if(!path)throw new Error("Choose the folder to publish");
   let name=(v.name||"").trim();if(!name)name=xfPubName(path);
   await api("/api/folders","POST",{name,path,subfolders:!!v.subfolders},v.node);return {node:v.node,name}}});
 if(!r||!r.name)return;
 toast("Published "+r.name+" on "+nodeName(r.node));refreshSite();
 try{XF.roots=await api("/api/fs/roots?files=1")}catch(e){}
 const n=XF.roots.nodes.find(x=>x.id===r.node),f=n&&n.folders.find(x=>x===r.name||x.toLowerCase()===r.name.toLowerCase());
 if(!$("#xw").isConnected)return;const o=1-XF.act;if(!XF.panes[o].loc||XF.panes[o].loc==="n/"+r.node)xfLoad(o);if(f)xfGo(XF.act,`n/${r.node}/${f}`);else{xfLoad(XF.act);xfSide()}};
// a default name from the folder's own name ("D:\Media\Films" → "Films", "C:\" → "C drive")
function xfPubName(path){const t=path.replace(/[\\\/]+$/,"");if(/^[A-Za-z]:$/.test(t))return t[0].toUpperCase()+" drive";const s=t.split(/[\\\/]/).pop()||"";return s.replace(/[\/\\:*?"<>|]/g,"").slice(0,40)}
// the dialog follows the device choice (browse button and example path) and fills the name in
document.addEventListener("change",e=>{const t=e.target;if(!t||!t.closest)return;
 if(t.id==="xpbnode"){const br=document.getElementById("xpbbr"),pa=document.getElementById("xpbpath"),n=nodeById(t.value)||{};if(br)br.innerHTML=browseBtn({abs:1,node:t.value,title:"Choose the folder to publish"});if(pa){pa.value="";pa.placeholder=n.os==="windows"?"D:\\Media":"/volume1/media"}}
 if(t.id==="xpbpath"){const nm=document.getElementById("xpbname");if(nm&&!nm.dataset.typed)nm.value=xfPubName(t.value.trim())}});
document.addEventListener("input",e=>{const t=e.target;if(!t)return;if(t.id==="xpbname")t.dataset.typed=t.value?"1":"";else if(t.id==="xpbpath"){const nm=document.getElementById("xpbname");if(nm&&!nm.dataset.typed)nm.value=xfPubName(t.value.trim())}});
IC.pubfolder='<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><circle cx="12" cy="13" r="3.2"/><path d="M8.8 13h6.4M12 9.8c1 1 1.4 2 1.4 3.2s-.4 2.2-1.4 3.2c-1-1-1.4-2-1.4-3.2s.4-2.2 1.4-3.2z"/>';
