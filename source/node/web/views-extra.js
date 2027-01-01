"use strict";
// 0.5.0: Transfers button, About, Remote Storage (Cloud before 0.6.9), Deployment, VPN, Remote connections, PC backups,
// sending files to a phone, device version and update.

IC.vpn='<path d="M12 3l8 3v6c0 4.5-3.4 8.2-8 9-4.6-.8-8-4.5-8-9V6z"/><path d="M9 12h6M12 9v6"/>';
IC.deploy='<path d="M12 3v12M7 10l5 5 5-5"/><path d="M4 17v3h16v-3"/>';
IC.remote='<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4M9 10l2 2 4-4"/>';
IC.backup='<path d="M4 12a8 8 0 1 0 2.3-5.7M4 4v5h5"/><path d="M12 8v4l3 2"/>';IC.backups=IC.backup;
IC.share='<circle cx="6" cy="12" r="2.5"/><circle cx="18" cy="6" r="2.5"/><circle cx="18" cy="18" r="2.5"/><path d="M8.2 10.8l7.6-3.6M8.2 13.2l7.6 3.6"/>';
IC.android='<path d="M6 10a6 6 0 0 1 12 0v7a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1z"/><path d="M8 5L6.5 3M16 5l1.5-2M9.5 8.5h.01M14.5 8.5h.01M3.5 11v5M20.5 11v5"/>';

// ---------- Transfers button (shown only while something runs or is scheduled) ----------
S.activity={count:0,active:[],scheduled:[]};
async function pollActivity(){try{const r=await api("/api/activity");S.activity=r;const b=$("#actbtn"),nb=$("#navact");
 nb.classList.toggle("hide",!r.count);$("#navactn").textContent=r.count;nb.title=r.active.length?`${r.active.length} running, ${r.scheduled.length} scheduled`:`${r.scheduled.length} scheduled`;
 b.classList.toggle("hide",!r.count);b.innerHTML=`${svg("transfers",18)}<span class="small">${r.active.length?r.active.length+" running":r.scheduled.length+" scheduled"}</span>`;
 b.title=r.active.length?`${r.active.length} transfer${r.active.length===1?"":"s"} running`:`${r.scheduled.length} transfer${r.scheduled.length===1?"":"s"} scheduled`;xferAuto();
 if(typeof maybeOpenHumanCheck==="function")(r.active||[]).forEach(j=>{if(j.attention&&j.attention.kind==="human"&&((j.client&&j.client===S.cid)||(!j.client&&S.me&&j.owner===S.me.user)))maybeOpenHumanCheck(j)})}catch(e){}}
// 0.7.6: the Transfers window updates itself every 5 seconds while it is open (it was a
// snapshot before: the Windows app showed nothing new until it was closed and opened again).
// It can be minimised to a dock along the bottom, or popped out into a window of its own.
function actBody(r){return `<h4 class="lbl">Running and queued</h4>${r.active.length?r.active.map(jobRow).join(""):'<p class="small muted">Nothing is running.</p>'}
   <h4 class="lbl" style="margin-top:12px">Scheduled (next 7 days)</h4>${r.scheduled.length?r.scheduled.map(s=>`<div class="li trow"><span>${s.backup?svg("backup",16):svg("transfers",16)} <b>${esc(s.name)}</b><br><span class="xs muted">${esc(s.jobs.join(", "))}</span></span><span class="small">${when(s.next)}</span></div>`).join(""):'<p class="small muted">Nothing scheduled.</p>'}`}
// 0.7.8: the Transfers window is a window like the addons' (move it by its title bar; pop out,
// minimise to the dock, maximise and close are in the title bar), not a dialog. It opens docked
// by itself as soon as a transfer runs, and the dock shows what each one is doing right now.
ACT.activity=()=>xferWindow();
function xferWindow(){if(POP)return;const x=$("#xferdock");if(x!==NOWHERE){clearInterval(x._t);x.remove()}
 let w=document.getElementById("xferwin");if(w){w.style.zIndex=41;return}
 let st={};try{st=JSON.parse(localStorage.getItem("at_xferwin")||"{}")}catch(e){}
 w=document.createElement("div");w.className="awin";w.id="xferwin";w.setAttribute("role","dialog");w.setAttribute("aria-label","Transfers");
 const pos=clampWin(st.x!=null?st.x:innerWidth/2-380,st.y!=null?st.y:80,st.w||760,st.h||420);
 Object.assign(w.style,{left:pos.x+"px",top:pos.y+"px",width:pos.w+"px",maxHeight:(innerHeight-100)+"px"});if(st.h&&st.hs)w.style.height=Math.min(st.h,Math.max(160,innerHeight-40))+"px"; // 0.7.9: as tall as its transfers unless resized by hand
 w.classList.add("awfit");
 if(st.max)w.classList.add("awmax");
 w.innerHTML=`<header class="awh"><span class="awt"><span class="acc" style="display:flex">${svg("transfers",18)}</span><b class="ell">Transfers</b></span><span class="awctl">${awBtns(true)}</span></header>
  <div class="awb"><div class="row" style="justify-content:flex-end;margin-bottom:4px"><button class="btn sm" type="button" data-act="actAll">All transfers</button></div><div id="actlive">${actBody(S.activity)}</div></div>`;
 document.body.appendChild(w);
 const save=()=>{try{const m=w.classList.contains("awmax"),o=m?JSON.parse(localStorage.getItem("at_xferwin")||"{}"):{x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight,hs:!!w.style.height};o.max=m;localStorage.setItem("at_xferwin",JSON.stringify(o))}catch(e){}};
 const hd=w.querySelector(".awh");
 hd.addEventListener("pointerdown",e=>{if(e.target.closest("button")||e.button>0)return;e.preventDefault();if(w.classList.contains("awmax"))return;
  const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;w.classList.add("moving");
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);w.classList.remove("moving");save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 const max=()=>{w.classList.toggle("awmax");save()};hd.addEventListener("dblclick",e=>{if(!e.target.closest("button"))max()});
 new ResizeObserver(()=>{clearTimeout(w._rs);w._rs=setTimeout(save,400)}).observe(w);
 const end=()=>{clearInterval(w._t);w.remove()};
 w.querySelector("[data-aw=close]").onclick=()=>{end();XFER.closed=xferIds()};
 w.querySelector("[data-aw=min]").onclick=()=>{end();xferDock()};
 w.querySelector("[data-aw=max]").onclick=max;
 w.querySelector("[data-aw=pop]").onclick=()=>{end();ACT.popOut("transfers")};
 w._t=setInterval(async()=>{if(!document.body.contains(w)){clearInterval(w._t);return}const el=w.querySelector("#actlive");
  await pollActivity();const rows=await xferLinger(w,S.activity.active||[]);if(!document.activeElement||!el.contains(document.activeElement)){el.innerHTML=actBody({...S.activity,active:rows});marquee(el)}},3000);
 marquee(w)}
ACT.xferMin=()=>{const w=document.getElementById("xferwin");if(w){clearInterval(w._t);w.remove()}xferDock()};
// what a transfer is doing right now, in a few words (the dock had only the bar and the path)
function xferNow(j){if(j.attention)return "Needs attention: "+j.attention.msg;
 if(j.source==="filedrop")return (/^drop-send/.test(j.id)?"Sending ":"Receiving ")+(j.current||"files")+(j.path?" · "+j.path.replace(/^(Guest (upload|download)|Send|Receive) /,""):"");
 if(j.phase==="verifying")return (/^Checking/.test(j.current||"")?j.current.replace(/…$/,""):"Checking the copy"+(j.current?" of "+j.current:""))+(j.mode==="move"?" before deleting the original":"")+"…";
 if(j.phase==="joining")return "Joining the pieces of "+(j.current||"a video")+"…";
 if(j.phase==="deleting")return "Deleting the originals"+(j.current?": "+j.current:"");
 if(j.status==="queued")return "Waiting for its turn";if(j.status==="waiting")return j.current||"Waiting for the device";if(j.status==="paused")return "Paused";
 return j.current?(j.status==="running"?(j.mode!=="website"?"Copying ":/^(Opening|Waking) /.test(j.current)?"":"Downloading ")+j.current:j.current):"Getting ready…"}
// an upload from the File window is not a transfer job, so it gets its own block in the dock
function xferUpRow(){if(typeof XF==="undefined")return "";const U=XF.up,E=XF.upEnd;
 if(U){const p=Math.round(100*U.done/Math.max(1,U.total)),bps=U.done/Math.max(1,(Date.now()-U.t0)/1000);
  return `<div class="col xdr trow" style="gap:3px"><div class="row between nowrap small" style="gap:8px"><b class="ell grow">Uploading</b><span class="xspd">${rate(bps)}</span></div>
  ${xsHTML("xfup:"+U.t0,U.done/Math.max(1,U.total),bps,U.total,"run")}${barHTML(p,100,101)}<span class="xs mq"><span>${esc(U.name)}</span></span>
  <div class="row between small muted"><span>${p}% · ${bytes(U.done)} of ${bytes(U.total)} · ${U.n}/${U.files} files</span><button class="btn sm" type="button" data-upstop>Stop</button></div></div>`}
 if(E&&Date.now()-E.t<10000)return `<div class="col xdr trow" style="gap:3px"><b class="small">Uploaded ${E.files} file${E.files===1?"":"s"}</b>${xsHTML("xfup:"+E.t0,1,0,E.total,"done")}</div>`;
 return ""}
// between the dock's own 3 s redraws the upload moves with its file pieces
window.xferUpDraw=()=>{const el=document.getElementById("xferup");if(!el)return;const h=xferUpRow();if(el._h!==h){el._h=h;el.innerHTML=h}};
document.addEventListener("click",e=>{if(e.target.closest&&e.target.closest("[data-upstop]")&&typeof XF!=="undefined"&&XF.up)XF.up.stop=true});
// jobs that have just left the running ones stay a moment, so the drawer is seen to shut
async function xferLinger(w,a){const ids=new Set(a.map(j=>j.id));let done=[];
 if((w._prev||[]).some(id=>!ids.has(id)))try{done=(await api("/api/jobs")).jobs.filter(j=>!ids.has(j.id)&&w._prev.includes(j.id)&&j.finished&&xsKeep(j))}catch(e){}
 const rows=a.concat(done);w._prev=rows.map(j=>j.id);return rows}
// the dock: one block per running transfer: name (scrolling when cut), speed, bar, what it does now
function xferDockRow(j){const p=xferPct(j);
 return `<div class="col xdr trow" style="gap:3px"><div class="row between nowrap small" style="gap:8px"><b class="mq grow"><span>${esc(j.name)}</span></b><span class="xspd">${j.status==="running"&&j.speed?rate(j.speed):esc(cap(j.status))}</span></div>${xsJob(j)}${barHTML(p,100,101)}
  <span class="xs mq"><span>${j.phase==="verifying"?'<span class="spin"></span> ':""}${esc(xferNow(j))}</span></span>
  <span class="xs muted ell">${j.total?xferNums(j)+" · "+j.filesDone+"/"+j.files+" files"+xferLeft(j):""}</span>
  ${j.path?`<span class="xs muted mq" title="${esc(j.path)}"><span>${esc(j.path)}</span></span>`:""}</div>`}
// text cut by its box scrolls back and forth (0.7.8)
function marquee(root){requestAnimationFrame(()=>(root||document).querySelectorAll(".mq").forEach(m=>{const i=m.firstElementChild;if(!i)return;const d=i.scrollWidth-m.clientWidth;
 if(d>4){const t=Math.max(4,d/25);m.classList.add("run");m.style.setProperty("--mqd",-d+"px");m.style.setProperty("--mqt",t+"s");
  // the phase follows the clock, so a list redrawn every few seconds keeps scrolling smoothly
  i.style.animationDelay=-((performance.now()/1000)%(2*t))+"s"}else m.classList.remove("run")}))}
const XFER={closed:null};
const xferIds=()=>(S.activity.active||[]).map(j=>j.id).sort().join(",");
function xferDock(){if(POP&&POP.kind!=="xfer")return;let w=$("#xferdock");
 if(w===NOWHERE){if(document.getElementById("xferwin"))return;let dk=document.getElementById("adocks");if(!dk){dk=document.createElement("div");dk.id="adocks";document.body.appendChild(dk)}
  if(POP)dk.classList.add("inpop");
  w=document.createElement("div");w.className="adock xdock";w.id="xferdock";
  w.innerHTML=`<header class="awh"><span class="awt"><span class="acc" style="display:flex">${svg("transfers",16)}</span><b class="ell">Transfers</b></span><span class="awctl">${awBtns(false)}</span></header><div class="awb" id="xferdockb"><p class="small muted">Loading…</p></div>`;
  dk.appendChild(w);
  if(POP)w.querySelector("[data-aw=expand]").remove();
  const end=()=>{clearInterval(w._t);w.remove()};
  w.querySelector("[data-aw=close]").onclick=()=>{end();XFER.closed=xferIds()};
  if(!POP)w.querySelector("[data-aw=expand]").onclick=()=>{end();xferWindow()};
  w.querySelector("[data-aw=pop]").onclick=()=>{end();ACT.popOut("transfers")};
  let idle=0;const draw=async()=>{if(!document.body.contains(w)){clearInterval(w._t);return}await pollActivity();const a=S.activity.active||[];
   const rows=await xferLinger(w,a),up=xferUpRow();
   const b=$("#xferdockb");b.innerHTML=`<div id="xferup">${up}</div>`+(rows.length?rows.map(xferDockRow).join(""):up?"":'<p class="small muted">All transfers have finished.</p>');marquee(b);
   if(a.length||typeof XF!=="undefined"&&XF.up)idle=0;else if(++idle>=10)end()}; // closes itself 30 seconds after the last one ends
  w._t=setInterval(draw,3000);draw()}}
// shown by itself as soon as a transfer is started from this window, or found running (0.7.8)
window.xferStarted=()=>{setTimeout(xferDock,600)};
function xferAuto(){if(POP&&POP.kind!=="xfer"||!S.me)return;const a=S.activity.active||[];if(!a.length){XFER.closed=null;return}
 if(document.getElementById("xferwin")||$("#xferdock")!==NOWHERE)return;
 // closed by hand: it comes back only for a transfer that was not running then
 if(XFER.closed!==null){const was=new Set(XFER.closed.split(","));if(a.every(j=>was.has(j.id)))return;XFER.closed=null}
 xferDock()}
ACT.actAll=()=>{const w=document.getElementById("xferwin");if(w){clearInterval(w._t);w.remove()}go("transfers")};

// ---------- About ----------
ACT.about=async()=>{const vs={};(S.site.nodes||[]).forEach(n=>{(vs[n.version||"?"]=vs[n.version||"?"]||[]).push(n.name)});
 let upd={};try{upd=await api("/api/update/check")}catch(e){}
 await dialog({title:"About Action Tunnel",cancel:"Close",extra:canAny("devices.config")?`<button class="btn" type="button" data-act="aboutUpd">Updates</button>`:"",body:`<div class="row nowrap" style="gap:12px">${MARK}<div><b>Action Tunnel ${esc(S.status&&S.status.version||(S.site.nodes.find(n=>n.self)||{}).version||"")}</b><p class="small muted">Power, monitoring, file transfer and VPN for your own PCs, NAS and phone.</p></div></div>
  <dl class="kv">${Object.entries(vs).map(([v,ns])=>`<dt>${esc(v)}</dt><dd>${esc(ns.join(", "))}</dd>`).join("")}${upd.latest?`<dt>Latest release</dt><dd>${esc(upd.latest)}${upd.available?' <span class="pill acc">update available</span>':""}</dd>`:""}${upd.github?`<dt>Releases from</dt><dd>${esc(upd.github)}</dd>`:""}<dt>Cluster</dt><dd>${esc(S.me.site)}</dd><dt>Signed in</dt><dd>${esc(S.me.user)}${S.me.master?" (master)":""}</dd></dl>
  <p class="xs muted">Apache License 2.0. Includes WireGuard-go (MIT), gVisor netstack (Apache 2.0), jsQR (Apache 2.0). Cloud storage uses rclone (MIT). VNC packages are offered from their publishers.</p>`})};
ACT.aboutUpd=()=>{$("#dlg").close();go("settings/updates")};

// ---------- Cloud ----------
const CLOUD_SIGNIN=[["drive","Google Drive"],["onedrive","Microsoft OneDrive"],["dropbox","Dropbox"],["box","Box"],["pcloud","pCloud"],["yandex","Yandex Disk"]];
function spaceBar(s){if(!s.total&&!s.free)return`<p class="xs muted">${s.error?esc(s.error):"Space: checking…"}</p>`;const used=s.total?s.total-s.free:s.used||0;
 return `${s.total?barHTML(100*used/s.total,100,101):""}<p class="xs muted">${bytes(s.free)} free${s.total?" of "+bytes(s.total):""}</p>`}
// Remote Storage (0.6.9): storage that is not on a device of the site, in two parts. Cloud:
// accounts such as Google Drive or OneDrive. Remote storage: servers reached over SMB, FTP,
// FTPS, SFTP or WebDAV, or a mounted path. Both are sources and destinations in Files.
VIEWS.cloud=async V=>{const tab=S.sub==="remote"?"remote":"cloud";if(tab==="remote")return remoteStorage(V);const cl=(S.site.storage||[]).filter(s=>s.type==="cloud");const edit=canAny("nas.edit");
 V.innerHTML=head("Remote Storage","Storage outside your devices. Each is a source and destination in Files.",edit?`<button class="btn pri" data-act="cloudAdd">${svg("plus",16)}Add a cloud account</button>`:"")+tabs([["cloud","Cloud"],["remote","Remote storage"]],tab)+
 `<div class="cols" id="cloudl">${cl.length?cl.map(s=>`<section class="card"><div class="row between wrow"><div class="row nowrap grow">${svg("cloud",22)}<div class="grow"><b>${esc(s.name)}</b><p class="small muted">${esc((CLOUD_SIGNIN.find(p=>p[0]===(s.opts||{}).provider)||[0,(s.opts||{}).provider||"cloud"])[1])}${s.share?" / "+esc(s.share):""}</p></div></div>
  <div class="row nowrap"><button class="btn sm" data-act="cloudBrowse" data-arg="${esc(s.id)}">${svg("files",14)}Browse</button>${edit?`<button class="btn sm ghost icon" data-act="storEdit" data-arg="${esc(s.id)}" aria-label="Edit">${svg("edit",14)}</button><button class="btn sm ghost icon" data-act="storDel" data-arg="${esc(s.id)}" aria-label="Remove">${svg("trash",14)}</button>`:""}</div></div>
  <div id="cs-${esc(s.id)}">${spaceBar({})}</div></section>`).join(""):`<section class="card"><p class="empty">No cloud accounts yet.${edit?" Choose <b>Add an account</b> and sign in.":" Ask the master to add one."}</p></section>`}</div>`;
 for(const s of cl){api("/api/storage/about?id="+encodeURIComponent(s.id)).then(r=>{const el=document.getElementById("cs-"+s.id);if(el)el.innerHTML=spaceBar(r)}).catch(e=>{const el=document.getElementById("cs-"+s.id);if(el)el.innerHTML=`<p class="xs crit">${esc(e.message)}</p>`})}};
ACT.cloudBrowse=a=>{F.panes[0].loc="s/"+a;go("files")};
const SICON={smb:"nas",ftp:"globe",ftps:"lock",sftp:"lock",webdav:"globe",webdavs:"lock",path:"folder",nfs:"folder"};
async function remoteStorage(V){const edit=canAny("nas.edit");await refreshSite();const l=(S.site.storage||[]).filter(s=>s.type!=="cloud");
 V.innerHTML=head("Remote Storage","Storage outside your devices. Each is a source and destination in Files.",edit?`<button class="btn" data-act="discover">${svg("search",16)}Find on the network</button><button class="btn pri" data-act="storEdit">${svg("plus",16)}Add remote storage</button>`:"")+tabs([["cloud","Cloud"],["remote","Remote storage"]],"remote")+
 `<section class="card hide" id="disc"></section><div class="cols">${l.length?l.map(s=>{const o=s.opts||{},fl=(o.folders||"").split("\n").filter(Boolean);return `<section class="card"><div class="row between wrow"><div class="row nowrap grow">${svg(SICON[s.type]||"nas",22)}<div class="grow" style="min-width:0"><b>${esc(s.name)}</b><p class="small muted ell">${esc((STYPES.find(t=>t[0]===s.type)||[0,s.type])[1].split(" (")[0])} · ${esc(s.host||"")}${s.share?" / "+esc(s.share):""}${s.via?" · via "+esc(nodeName(s.via)):""}</p></div></div>
  <div class="row nowrap"><button class="btn sm" data-act="cloudBrowse" data-arg="${esc(s.id)}">${svg("files",14)}Browse</button>${edit?`<button class="btn sm ghost icon" data-act="storTest" data-arg="${esc(s.id)}" title="Test the connection" aria-label="Test">${svg("check",14)}</button><button class="btn sm ghost icon" data-act="storEdit" data-arg="${esc(s.id)}" aria-label="Edit">${svg("edit",14)}</button><button class="btn sm ghost icon" data-act="storDel" data-arg="${esc(s.id)}" aria-label="Remove">${svg("trash",14)}</button>`:""}</div></div>
  <p class="xs muted">${fl.length?"Folders on the cluster: "+esc(fl.join(", ")):"Every folder is available"}${o.selfsigned==="1"||o.insecure==="1"?" · self-signed certificate accepted":""}${o.expired==="1"||o.insecure==="1"?" · expired certificate accepted":""}</p></section>`}).join(""):`<section class="card"><p class="empty">No remote storage yet.${edit?" Choose <b>Add remote storage</b> for an SMB share, FTP, SFTP or WebDAV server, or <b>Find on the network</b>.":" Ask the master to add some."}</p></section>`}</div>`}
ACT.cloudAdd=async()=>{const r=await dialog({title:"Add a cloud account",body:`<p class="small">Sign in with your account. The Cluster Master (${esc(nodeName((S.site.nodes.find(n=>n.relay)||{id:S.me.node}).id))}) then reaches the service for every Cluster Node; your password is never stored.</p>`,
 fields:[{key:"provider",label:"Service",type:"select",value:"drive",options:CLOUD_SIGNIN.concat([["other","Another service (S3, B2, MEGA, Nextcloud…)"]])},{key:"name",label:"Name shown in Files",placeholder:"e.g. My Google Drive"},{key:"folder",label:"Only this folder (optional)",placeholder:"e.g. Backups"}],ok:"Sign in"});
 if(!r)return;if(r.provider==="other"){ACT.storEdit("",null,{type:"cloud",name:r.name,opts:{provider:"s3"},share:r.folder});return}
 cloudSignIn(r)};
// rclone runs on the relay holder only (0.6.9): sign-in and installation happen there
async function cloudSignIn(v){let st;const h=(S.site.nodes.find(n=>n.relay)||{id:S.me.node}).id;
 try{st=await api("/api/cloud/login","POST",{provider:v.provider,name:v.name,folder:v.folder},h);st.node=h}
 catch(e){if(e.data&&e.data.needRclone){if(await confirmDo(`Cloud accounts need <b>rclone</b> (free, MIT licence) on the Cluster Master, ${esc(nodeName(h))}; the other Cluster Nodes reach the cloud through it. Download and install it from rclone.org now?`,"Install rclone")){toast("Installing rclone…",20000);try{const x=await api("/api/rclone/install","POST",{},h);toast("Installed "+x.version);return cloudSignIn(v)}catch(e2){toast(e2.message,8000)}}return}toast(e.message,8000);return}
 const local=S.status&&S.status.local&&st.node===S.me.node;const su=safeUrl(st.url);if(su!=="#")window.open(su,"_blank","noopener,noreferrer");
 let done=false;const poll=setInterval(async()=>{try{const s=await api("/api/cloud/login?id="+encodeURIComponent(st.id),undefined,undefined,st.node);if(s.state==="done"){done=true;clearInterval(poll);$("#dlg").close();toast(s.name+" added");await refreshSite();route()}else if(s.state==="error"){clearInterval(poll);const e=$("#derr");e.textContent=s.error;e.classList.remove("hide")}}catch(e){clearInterval(poll)}},1500);
 await dialog({title:"Sign in",ok:local?"":"Finish",body:`<p class="small">A sign-in page opened in a new tab. <a href="${esc(su)}" target="_blank" rel="noopener noreferrer">Open it again</a>.</p>
  ${local?'<p class="small">After you sign in and allow access, this window closes by itself.</p>':`<p class="small">After you allow access, the tab ends on a page that cannot be shown (its address starts with <span class="mono">http://127.0.0.1:53682/</span>). <b>Copy that whole address</b> from the address bar and paste it here.</p>`}`,
  fields:local?[]:[{key:"url",label:"Address from the address bar",wide:true,required:true}],onOk:async x=>{await api("/api/cloud/login/answer","POST",{id:st.id,url:x.url},st.node);for(let i=0;i<20&&!done;i++)await new Promise(z=>setTimeout(z,700));if(!done)throw new Error("Still waiting for the service. Check the address and try again.")}});
 clearInterval(poll)}

// ---------- Deployment ----------
const DEPLOY_IC={windows:"pc",android:"android",linux:"pc",pi:"pi",nas:"nas"};
VIEWS.deploy=async V=>{V.innerHTML=head("Deployment","Install Action Tunnel on another device: download a package, or share a link with it.",`<button class="btn" data-act="qrCodes">${svg("qr",16)}QR codes</button><button class="btn pri" data-act="deployOn">${svg("share",16)}Deploy On…</button>`)+`<div id="depl"><section class="card"><p class="empty"><span class="spin"></span> Loading the packages…</p></section></div>`;
 let r;try{r=await api("/api/deploy");S.deploy=r}catch(e){$("#depl").innerHTML=`<div class="banner crit">${esc(e.message)}</div>`;return}
 if(r.error){$("#depl").innerHTML=`<div class="banner warn"><div class="grow">${esc(r.error)}</div>${canAny("devices.config")?`<button class="btn sm" data-act="go" data-arg="settings/updates">Settings › Updates</button>`:""}</div>`+qrCard();return}
 // every box the same size (0.6.9); a folder with an installer offers the installer itself
 // (no zip); "From GitHub" downloads from the project on GitHub instead of through this site
 let via="site";try{via=localStorage.getItem("at_depvia")||"site"}catch(e){}if(!r.github)via="site";
 const main=it=>it.package||it.file||(it.type==="dir"?"":it.path),dl=p=>via==="github"?`href="${esc(safeUrl(r.github+p))}" target="_blank" rel="noopener noreferrer"`:`href="#" data-act="deployGet" data-arg="${esc(p)}"`;
 const behind=(S.site.nodes||[]).filter(n=>n.version&&r.latest&&verNewer(r.latest,n.version));
 const warn=r.latest&&verNewer(r.latest,r.running||"")?`<div class="banner warn">${svg("warn",18)}<span class="grow small">GitHub has <b>Action Tunnel ${esc(r.latest)}</b>, newer than the ${esc(r.running)} this cluster runs. The packages below are the newest from GitHub; devices still on ${esc(r.running)}: ${esc(behind.map(n=>n.name).join(", ")||"–")}.</span>${canAny("devices.config")?`<button class="btn sm" data-act="go" data-arg="settings/updates">Update</button>`:""}</div>`:"";
 $("#depl").innerHTML=warn+`${r.github?`<div class="row" style="gap:8px;margin-bottom:10px"><span class="small muted">Download from</span><div class="chips" role="radiogroup"><button class="chip" role="radio" data-act="depVia" data-arg="site" aria-pressed="${via==="site"}" aria-checked="${via==="site"}" title="Through ${esc(nodeName(S.me.node))} and the Cluster Master">This cluster</button><button class="chip" role="radio" data-act="depVia" data-arg="github" aria-pressed="${via==="github"}" aria-checked="${via==="github"}" title="${esc(r.github)}">GitHub</button></div>${via==="github"?'<span class="xs muted">A private repository needs you to be signed in to GitHub in this browser.</span>':""}</div>`:""}
 <div class="depgrid">${r.items.map(it=>{const m=main(it),nf=(it.files||[]).length;return `<section class="card depbox"><div class="row nowrap" style="gap:10px;align-items:flex-start">${svg(DEPLOY_IC[it.icon]||(it.type==="dir"?"folder":"file"),22)}<div class="grow" style="min-width:0"><b>${esc(it.label||it.name)}</b><p class="small muted">${m?esc(m.split("/").pop())+" · ":""}${bytes(m?((it.files||[]).find(f=>f.path===m)||it).size:it.size)}</p></div></div>
  <div class="row nowrap" style="margin-top:auto">${m?`<a class="btn sm pri" ${dl(m)} title="Download ${esc(m.split("/").pop())}">${svg("download",14)}${/\.exe$/i.test(m)?"Installer":"Download"}</a>`:`<a class="btn sm pri" href="#" data-act="deployGet" data-arg="${esc(it.path)}" title="Downloads the folder as a zip">${svg("download",14)}Zip</a>`}<button class="btn sm ghost icon" data-act="deployShare" data-arg="${esc(m||it.path)}" data-name="${esc(it.label||it.name)}" aria-label="Share a link" title="Share a link">${svg("share",14)}</button><span class="grow"></span>
  ${nf>1?`<button class="btn sm ghost" data-act="depFiles" data-arg="${esc(it.path)}" title="Every file in the folder">${nf} files</button>`:""}</div></section>`}).join("")}</div>
  <p class="xs muted">From ${esc(r.source)} (${esc(r.ref)}). Packages are signed by the release key; Windows SmartScreen may warn until the installer is code-signed.</p>${qrCard()}<div id="depdeps"></div>`;
 depsCatalogCard()};
// qrCard (0.8.9): shortcuts to the site and sign-in QR codes, under the packages
const qrCard=()=>`<section class="card"><h3>QR codes</h3><p class="small muted">After installing, the new device needs the cluster's address and someone to sign in.${canVouch()?" The master and admins can make a sign-in code for any account.":""}</p>
 <div class="row" style="flex-wrap:wrap;gap:8px">${qrTabs().map(([k,l])=>`<button class="btn" type="button" data-act="qrCodes" data-arg="${k}">${svg(k==="join"?"pc":k==="user"?"qr":"link",16)}${esc(l)}</button>`).join("")}</div></section>`;
// 0.8.8: the third-party programs each platform can use (not bundled because of their
// licences), with where to get them. A device's page installs the missing ones on it.
const DEP_PLATS=[["windows","Windows","pc"],["linux","Linux","pc"],["raspberrypi","Raspberry Pi","pi"],["synology","Synology NAS","nas"],["android","Android","android"]];
async function depsCatalogCard(){const el=$("#depdeps");if(!el)return;let c;try{c=await api("/api/deps/catalog")}catch(e){return}
 const list=c.deps||[];if(!list.length)return;
 el.innerHTML=`<section class="card"><h3>Other programs</h3><p class="small muted">Action Tunnel uses these free programs when a device has them. They are not bundled because of their licences. A device's ${svg("info",12)} page on Home shows which ones it is missing and installs them there.</p>
  <div class="depgrid">${DEP_PLATS.map(([k,label,ic])=>{const l=list.filter(d=>(d.os||[]).includes(k));if(!l.length)return"";
   return `<div class="col" style="gap:6px"><h4 class="lbl row nowrap" style="gap:6px">${svg(DEPLOY_IC[ic]||ic,16)}${esc(label)}</h4>${l.map(d=>`<div class="row nowrap" style="gap:8px;align-items:flex-start"><div class="grow" style="min-width:0"><b class="small">${esc(d.name)}</b>${d.optional?' <span class="xs muted">optional</span>':""}${d.where==="master"?' <span class="xs muted">Cluster Master only</span>':""}<p class="xs muted">${esc(d.adds)} · ${esc(d.lic)}</p></div><a class="btn sm ghost" href="${esc(safeUrl(d.url))}" target="_blank" rel="noopener noreferrer" title="Download ${esc(d.name)}">${svg("download",14)}Get</a></div>`).join("")}</div>`}).join("")}</div></section>`}
// depsLine is the line on a device's page: how many programs it lacks, with a button
async function depsLine(node,el){if(!el)return;let r;try{r=await api("/api/deps",undefined,undefined,node)}catch(e){return}
 if(!(r.deps||[]).length)return;S.deps=S.deps||{};S.deps[node]=r;
 el.innerHTML=r.missing?`<div class="banner warn small">${svg("warn",16)}<span class="grow">${r.missing===1?"1 program":r.missing+" programs"} Action Tunnel uses ${r.missing===1?"is":"are"} missing: ${esc(r.deps.filter(d=>d.needed&&!d.installed).map(d=>d.name).join(", "))}.</span><button class="btn sm" type="button" data-act="depsOpen" data-arg="${esc(node)}">${can("devices.config",node)?"Install…":"Details"}</button></div>`
  :`<p class="xs muted row nowrap" style="gap:6px">${svg("check",14)}<span class="grow">Every program Action Tunnel uses is installed.</span><a href="#" data-act="depsOpen" data-arg="${esc(node)}">Programs</a></p>`}
function depBadge(node){const r=S.deps&&S.deps[node];if(!r||!(r.deps||[]).length)return "";
 const busy=(r.deps||[]).find(d=>d.job&&d.job.state==="working");
 if(busy)return `<button class="pill xs" type="button" data-act="depsOpen" data-arg="${esc(node)}" title="Installing ${esc(busy.name)}"><span class="spin"></span> Installing ${esc(busy.name)}…</button>`;
 if(r.missing)return `<button class="pill warn xs" type="button" data-act="depsOpen" data-arg="${esc(node)}" title="Missing programs on ${esc(nodeName(node))}">${svg("warn",12)} ${r.missing} missing</button>`;
 return `<button class="pill xs muted" type="button" data-act="depsOpen" data-arg="${esc(node)}" title="All required programs installed">${svg("check",12)} Programs</button>`}
async function depsWarm(nodes,onDone){S.deps=S.deps||{};const todo=(nodes||[]).filter(n=>n.online&&!S.deps[n.id]);if(!todo.length)return;
 await Promise.all(todo.map(async n=>{try{S.deps[n.id]=await api("/api/deps",undefined,undefined,n.id)}catch(e){}}));if(onDone)onDone()}
const depRow=(node,d)=>{const j=d.job||{},busy=j.state==="working",ok=d.installed||(j.state==="done"&&d.id!=="pawnio"),mayI=can("devices.config",node);
 const st=ok?`<span class="good xs">${svg("check",12)} Installed${d.detail&&d.detail!==d.name?" ("+esc(d.detail)+")":""}</span>`:busy?`<span class="xs"><span class="spin"></span> ${esc(j.message||"Installing")}</span>`:j.state==="error"?`<span class="crit xs">${esc(j.error)}</span>`:`<span class="${d.needed?"warn":"muted"} xs">${d.needed?"Missing":"Not installed"}${d.optional?" · optional":""}</span>`;
 const loc=d.path?`<p class="xs muted mono" style="word-break:break-all">${esc(ok?"Location: ":"Install path: ")}${esc(d.path)}</p>`:"";
 return `<div class="li" data-dep="${esc(d.id)}" style="align-items:flex-start;gap:10px"><div class="grow" style="min-width:0"><b class="small">${esc(d.name)}</b><p class="xs muted">${esc(d.adds)} · ${esc(d.lic)}</p>${st}${loc}${j.state==="done"&&j.message?`<p class="xs">${esc(j.message)}</p>`:""}${j.password?copyField("VNC password",j.password,j.password):""}${!ok&&!d.canInstall&&d.why?`<p class="xs muted">${esc(d.why)}</p>`:""}</div>
  <div class="row nowrap" style="gap:6px">${!ok&&d.canInstall&&mayI&&!busy?`<button class="btn sm pri" type="button" data-act="depInstall" data-arg="${esc(d.id)}" data-node="${esc(node)}">${svg("download",14)}Install</button>`:""}<a class="btn sm ghost icon" href="${esc(safeUrl(d.url))}" target="_blank" rel="noopener noreferrer" title="${esc(d.name)} website" aria-label="${esc(d.name)} website">${svg("link",14)}</a></div></div>`};
function depsDraw(node){const box=$("#depslist"),r=S.deps&&S.deps[node];if(!box||!r)return;
 const bar=$("#depsbar"),mayI=can("devices.config",node);
 const anyAuto=(r.deps||[]).some(d=>!d.installed&&d.needed&&d.canInstall&&d.id!=="pawnio"&&(!d.job||d.job.state!=="working"));
 if(bar)bar.innerHTML=`<span class="xs muted mono grow" style="word-break:break-all;flex-basis:220px">${r.binDir?"Tools folder: "+esc(r.binDir):""}</span><button class="btn sm ghost" type="button" data-act="depRecheck" data-arg="${esc(node)}" title="Re-scan installed programs">Re-check</button>${anyAuto&&mayI?`<button class="btn sm pri" type="button" data-act="depInstallAll" data-arg="${esc(node)}">${svg("download",14)}Install all missing</button>`:""}`;
 box.innerHTML=r.deps.map(d=>depRow(node,d)).join("")}
ACT.depsOpen=async a=>{let r=S.deps&&S.deps[a];try{r=await api("/api/deps",undefined,undefined,a);S.deps=S.deps||{};S.deps[a]=r}catch(e){if(!r){toast(e.message);return}}
 if((r.deps||[]).some(d=>d.job&&d.job.state==="working"))depsPoll(a);
 await dialog({title:"Programs · "+nodeName(a),cancel:"Close",wide:true,body:`<p class="small muted">Free programs Action Tunnel uses on ${esc(nodeName(a))}. Install downloads each one from its publisher and installs it on that device.</p><div id="depsbar" class="row" style="gap:8px;align-items:center;margin-bottom:8px;flex-wrap:wrap"></div><div id="depslist" class="col"></div>`,init:()=>setTimeout(()=>depsDraw(a))});
 S.depsPoll=null};
ACT.depRecheck=async a=>{try{S.deps=S.deps||{};S.deps[a]=await api("/api/deps?recheck=1",undefined,undefined,a);depsDraw(a);const l=$("#devdeps");if(l)depsLine(a,l);if(S.view==="home"||S.view==="admin")route()}catch(e){toast(e.message)}};
ACT.depInstallAll=async a=>{try{const r=await api("/api/deps/install","POST",{id:"all"},a);if((r.started||[]).length)toast("Installing "+r.started.join(", ")+" on "+nodeName(a));else toast("Nothing missing to auto-install");S.deps[a]=await api("/api/deps",undefined,undefined,a);depsDraw(a);depsPoll(a)}catch(e){toast(e.message,6000)}};
function depsPoll(node){if(S.depsPoll===node)return;S.depsPoll=node;
 const tick=async()=>{if(S.depsPoll!==node)return;let r;try{r=await api("/api/deps",undefined,undefined,node)}catch(e){S.depsPoll=null;return}
  S.deps[node]=r;depsDraw(node);if(r.deps.some(d=>d.job&&d.job.state==="working"))setTimeout(tick,1500);else{S.depsPoll=null;const l=$("#devdeps");if(l)depsLine(node,l)}};
 setTimeout(tick,1500)}
ACT.depInstall=async(a,b)=>{const node=b.dataset.node,d=((S.deps[node]||{}).deps||[]).find(x=>x.id===a);if(!d)return;let body={id:a};
 if(a==="tightvnc"){const chars="abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789",rnd=crypto.getRandomValues(new Uint8Array(8));const gen=[...rnd].map(x=>chars[x%chars.length]).join("");
  const v=await dialog({title:"Install TightVNC Server on "+nodeName(node),ok:"Install",body:`<p class="small">TightVNC Server is installed as a service on ${esc(nodeName(node))}, with a firewall exception. VNC viewers ask for this password (VNC uses at most 8 characters).</p>`,fields:[{key:"password",label:"VNC password",value:gen,required:true}]});
  if(!v)return ACT.depsOpen(node);if(v.password.length<6||v.password.length>8){toast("The VNC password must be 6 to 8 characters");return ACT.depsOpen(node)}body.password=v.password}
 try{const r=await api("/api/deps/install","POST",body,node);if(r.message)toast(r.message,8000)}catch(e){toast(e.message,8000)}
 if(a==="tightvnc")return ACT.depsOpen(node);
 try{S.deps[node]=await api("/api/deps",undefined,undefined,node)}catch(e){}depsDraw(node);depsPoll(node)};
ACT.depVia=a=>{try{localStorage.setItem("at_depvia",a)}catch(e){}route()};
ACT.depFiles=a=>{const it=(S.deploy.items||[]).find(x=>x.path===a);if(!it)return;let via="site";try{via=localStorage.getItem("at_depvia")||"site"}catch(e){}
 dialog({title:it.label||it.name,cancel:"Close",body:`${it.files.map(f=>`<div class="li small trow"><span class="mono">${esc(f.name)}</span><span class="row nowrap"><span class="muted">${f.type==="dir"?"folder":bytes(f.size)}</span>${via==="github"&&S.deploy.github&&f.type!=="dir"?`<a class="btn sm ghost icon" href="${esc(safeUrl(S.deploy.github+f.path))}" target="_blank" rel="noopener noreferrer" aria-label="Download ${esc(f.name)}">${svg("download",14)}</a>`:`<button class="btn sm ghost icon" type="button" data-act="deployGet" data-arg="${esc(f.path)}" aria-label="Download ${esc(f.name)}">${svg("download",14)}</button>`}</span></div>`).join("")}`,extra:`<button class="btn" type="button" data-act="deployGet" data-arg="${esc(it.path)}">${svg("download",14)}Everything as a zip</button>`})};
ACT.deployGet=a=>{const l=document.createElement("a");l.href="/api/deploy/dl?path="+encodeURIComponent(a);l.download="";document.body.appendChild(l);l.click();l.remove();toast("Download started")};
ACT.deployShare=async(a,b)=>{const name=b&&b.dataset.name||a,admin=S.me.master||can("users.manage","*");
 let users=[];if(admin)try{users=(await api("/api/users")).users||[]}catch(e){}
 const body=r=>`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap">${r.qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(r.qr))}"><img src="${esc(safeUrl(r.qr))}" width="160" height="160" alt="Download link QR code"></button>`:""}
  <div class="col grow" style="gap:6px;min-width:0;flex-basis:320px"><p class="small">${r.signin?`Open this link on the new device: it signs that device's browser in as <b>${esc(r.signin)}</b> once, and downloads the package. It works once, for 24 hours (until ${when(r.expires)}).`:`Open this link on the new device. It downloads without signing in, for 24 hours (until ${when(r.expires)}).`} ${r.trusted?"The first address opens at home without a certificate warning.":"Use the first address at home, the last one from outside."}</p>
  ${r.links.map((l,i)=>`<div class="copyf wrapurl"><span class="xs muted">${i===0?"Link":"Or"}</span><span class="mono sel" tabindex="0" style="word-break:break-all;white-space:normal">${esc(l)}</span><button class="btn sm" type="button" data-act="copy" data-arg="${esc(l)}">Copy</button></div>`).join("")}
  ${navigator.share?`<button class="btn sm" type="button" data-act="deployNative" data-arg="${esc(r.links[0])}">${svg("share",14)}Share…</button>`:""}</div></div>`;
 const opts=admin?`<div class="row" style="gap:10px;margin-bottom:10px;flex-wrap:wrap"><label class="f">The link<select id="dmode"><option value="">Downloads only</option><option value="as">Downloads and signs in</option></select></label>
  <label class="f hide" id="duserl">As the account<select id="duser">${users.filter(u=>u.status==="active"||!u.status).map(u=>`<option value="${esc(u.name)}"${u.name===S.me.user?" selected":""}>${esc(u.name)}${u.name===S.me.user?" (you)":""}</option>`).join("")}</select></label></div>
  <p class="xs muted hide" id="dnote">A sign-in link signs in once and works on every device of the cluster. For another account, changing settings or saving schedules still asks for that account\'s password once.</p>`:"";
 const get=as=>api("/api/deploy/link?path="+encodeURIComponent(a)+(as?"&as="+encodeURIComponent(as):""));
 let r=await get("");
 await dialog({title:"Share "+name,cancel:"Done",wide:true,body:opts+`<div id="dshare">${body(r)}</div>`,init:d=>{const m=d.querySelector("#dmode");if(!m)return;
  const upd=async()=>{const as=m.value==="as"?d.querySelector("#duser").value:"";d.querySelector("#duserl").classList.toggle("hide",!as);d.querySelector("#dnote").classList.toggle("hide",!as);
   const box=d.querySelector("#dshare");box.innerHTML='<p class="small muted"><span class="spin"></span> Making the link…</p>';try{box.innerHTML=body(await get(as))}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`}};
  m.addEventListener("change",upd);d.querySelector("#duser").addEventListener("change",upd)}})};
ACT.deployNative=a=>navigator.share({title:"Action Tunnel",url:a}).catch(()=>{});
ACT.deployOn=async()=>{let r=S.deploy;if(!r)try{r=S.deploy=await api("/api/deploy")}catch(e){toast(e.message);return}
 const it=(r.items||[]).filter(x=>x.label);
 await dialog({title:"Deploy On…",cancel:"Close",body:`<p class="small">Choose the device to install on. You get a link (and QR code) to open on it, valid for 24 hours.${S.me.master||can("users.manage","*")?" You can also make the link sign the new device in, as an account you choose.":""}</p><div class="col" style="gap:8px">${it.map(x=>`<button class="btn" style="justify-content:flex-start;min-height:52px" type="button" data-act="deployShare" data-arg="${esc(x.package||x.file||x.path)}" data-name="${esc(x.label)}">${svg(DEPLOY_IC[x.icon]||"file",20)}<span class="grow" style="text-align:left">${esc(x.label)}</span>${svg("share",16)}</button>`).join("")||'<p class="small muted">No packages found.</p>'}</div>
  <h4 class="lbl" style="margin-top:14px">QR codes</h4><div class="row" style="flex-wrap:wrap;gap:8px">${qrTabs().map(([k,l])=>`<button class="btn sm" type="button" data-act="qrCodes" data-arg="${k}">${svg(k==="join"?"pc":k==="user"?"qr":"link",14)}${esc(l)}</button>`).join("")}</div>`})};

// ---------- QR codes (0.8.9) ----------
// Shortcuts on Deployment (page and Deploy On…): the site's address, a sign-in code for an
// account (the master and admins choose any account; the master account only by the master)
// and the code a new PC, NAS, Pi or phone joins with.
const qrTabs=()=>[["site","Site address"]].concat(canVouch()?[["user","Sign in as a user"]]:[]).concat(canAny("devices.pair")?[["join","Join a device"]]:[]);
ACT.qrCodes=async a=>{const t=qrTabs().some(x=>x[0]===a)?a:"site";
 await dialog({title:"QR codes",cancel:"Done",wide:true,body:`<div id="qrtabs"></div><div id="qrbody" style="margin-top:12px;min-height:240px"></div>`,init:d=>{d.querySelector("#dform").addEventListener("submit",e=>e.preventDefault(),true);qrShow(d,t)}})};
ACT.qrAdmin=()=>{const c=$("#dlg").querySelector("[data-close]");if(c)c.click();location.hash="#/admin/users"};
ACT.qrTab=(a,b)=>{const d=b.closest("dialog")||$("#dlg");qrShow(d,a)};
const qrOrigin=()=>{const o=location.origin||"";return /^https?:\/\//.test(o)&&!/\/\/(localhost|127\.|\[::1\])/.test(o)&&!/appassets|\.invalid/.test(o)?o:""};
async function qrShow(d,t){d.querySelector("#qrtabs").innerHTML=tabs(qrTabs(),t,"qrTab");const box=d.querySelector("#qrbody");box.innerHTML='<p class="small muted"><span class="spin"></span> Loading…</p>';
 try{if(t==="site")await qrSite(box);else if(t==="user")await qrUser(box);else if(t==="join")await qrJoin(box)}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`}}
async function qrSite(box,pick){let r=await api("/api/site/qr"+(pick?"?addr="+encodeURIComponent(pick):""));const here=qrOrigin(),all=[...new Set([r.trusted,here].concat(r.addrs||[]).filter(Boolean))];
 if(!pick&&here&&!r.trusted&&!(r.addrs||[]).includes(here))r=await api("/api/site/qr?addr="+encodeURIComponent(r.addr||here));
 if(!r.qr){box.innerHTML='<p class="small muted">No address for the site is known yet. Set up internet access in Settings › Cluster › Connection.</p>';return}
 box.innerHTML=`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap"><button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(r.qr))}" title="Enlarge"><img src="${esc(safeUrl(r.qr))}" width="220" height="220" alt="Site address QR code"></button>
  <div class="col grow" style="gap:8px;min-width:220px;flex-basis:300px"><p class="small">Scan with any phone's camera to open the web interface of <b>${esc(r.site||S.me.site||"the cluster")}</b>. It holds no password: the page still asks to sign in.</p>
  ${copyField("Address",r.addr,r.addr)}${all.length>1?`<label class="f">Show the address<select id="qraddr">${all.map(x=>`<option value="${esc(x)}"${x===r.addr?" selected":""}>${esc(x)}</option>`).join("")}</select></label><p class="xs muted">${r.trusted?esc(r.trusted)+" opens without a certificate warning. ":""}An internet name works anywhere; a home address only on your home network.</p>`:""}</div></div>`;
 const sel=box.querySelector("#qraddr");if(sel)sel.onchange=()=>qrSite(box,sel.value).catch(e=>toast(e.message))}
async function qrUser(box){let users=[];try{users=((await api("/api/users")).users||[]).filter(u=>u.status==="active"&&(!u.master||S.me.master)).map(u=>u.name)}catch(e){}
 if(!users.length)users=[S.me.user];
 const sel=(k,o,v)=>`<select name="${k}">${o.map(x=>`<option value="${esc(x[0])}"${x[0]===v?" selected":""}>${esc(x[1])}</option>`).join("")}</select>`;
 box.innerHTML=`<p class="small">A sign-in code signs in as the account below on any device's sign-in screen (<b>Sign in (QR code)</b>). Treat it like a password. Changing settings or saving schedules still asks for that account's password once. Codes are listed, and can be revoked, under <a href="#/admin/users" data-act="qrAdmin">Admin › Users</a>.</p>
  <div class="row end" style="flex-wrap:wrap;gap:10px"><label class="f">Account${sel("user",users.map(u=>[u,u+(u===S.me.user?" (you)":"")]),S.me.user&&users.includes(S.me.user)?S.me.user:users[0])}</label>
  <label class="f">Label (optional)<input type="text" name="label" placeholder="e.g. kitchen tablet"></label>
  <label class="f">Works for (QR code)${sel("days",SQ_SCAN,"m30")}</label><label class="f">Sign-ins last${sel("login",SQ_LOGIN,"-1")}</label>
  <label class="f">Number of uses<input type="number" name="uses" min="0" value="1" placeholder="No limit"></label></div>
  <p class="xs muted">“Works for” is how long the code can be scanned. “Sign-ins last” counts from the scan; then that device is signed out, even if it stays signed in. Forever (the default): until the code is revoked. Number of uses: 1 unless changed; empty or 0 for no limit.</p>
  <div class="row"><button class="btn pri" type="button" id="qrmk">${svg("qr",16)}Make the code</button></div><p class="small crit hide" id="qrerr"></p>`;
 const v=k=>box.querySelector(`[name="${k}"]`).value;
 box.querySelector("#qrmk").onclick=async e=>{const b=e.currentTarget,err=box.querySelector("#qrerr");b.disabled=true;err.classList.add("hide");
  try{const r=await api("/api/signinqr","POST",{user:v("user"),label:v("label"),minutes:+v("days").slice(1),loginMinutes:+v("login"),uses:Math.max(0,parseInt(v("uses"))||0)});
   box.innerHTML=sqResultHTML(r)+`<div class="row" style="margin-top:10px"><button class="btn sm ghost" type="button" id="qragain">${svg("plus",14)}Another code</button></div>`;
   sqResultInit(box,r);box.querySelector("#qragain").onclick=()=>qrUser(box)}
  catch(x){err.textContent=x.message;err.classList.remove("hide");b.disabled=false}}}
async function qrJoin(box){const q=await api("/api/site/joinqr");
 box.innerHTML=`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap"><button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(q.png))}" title="Enlarge"><img src="${esc(safeUrl(q.png))}" width="220" height="220" alt="Join QR code"></button>
  <div class="col grow" style="gap:8px;min-width:220px;flex-basis:300px"><p class="small">Install Action Tunnel on the new PC, NAS or Pi and open it. On its setup screen choose <b>Join (QR code)</b> and scan this, or open a photo or screenshot of it. It then signs in with your account.</p>
  <p class="xs muted">The code holds this cluster's addresses and certificate, no password.</p>
  <div class="row" style="flex-wrap:wrap"><button class="btn sm" type="button" data-act="pairPhone">${svg("phone",14)}Pair a phone instead</button><button class="btn sm ghost" type="button" data-act="addNode">Add by setup code…</button></div></div></div>`}

// ---------- VPN ----------
VIEWS.vpn=async V=>{V.innerHTML=head("VPN","Reach your home network from anywhere, through the Cluster Master.")+`<div id="vpnv"><section class="card"><p class="empty">Loading…</p></section></div>`;
 let r;try{r=await api("/api/vpn")}catch(e){$("#vpnv").innerHTML=`<div class="banner crit">${esc(e.message)}</div>`;return}
 const mgr=can("users.manage","*");
 $("#vpnv").innerHTML=`${r.siteOff?'<div class="banner warn">The VPN is turned off for this cluster (Settings › Cluster › Connection).</div>':!r.allowed?'<div class="banner warn">The VPN is turned off for your account. Ask the master.</div>':""}
 <div class="col" style="gap:12px;max-width:760px"><section class="card"><h3>How it works</h3><p class="small"><b>${esc(r.holderName||"The Cluster Master")}</b> runs a WireGuard VPN on port ${r.port}. It connects over UDP, which is faster, or over TCP for networks that block UDP. Either way it carries both TCP and UDP traffic. Sign in with your Action Tunnel account in the Android app (More › VPN) and switch it on: the app sets itself up. On a PC, add this device below and import the file into the free <a href="${WG_URL}" target="_blank" rel="noopener noreferrer">WireGuard</a> app.</p>
 ${r.reachable?"":`<p class="small warn">${esc(r.holderName||"The Cluster Master")} has no internet name or public address yet, so the VPN works at home only. Set up Settings › Connection on it.</p>`}<p class="xs muted">The router forwards port ${r.port} (UDP and TCP) to the Cluster Master by itself when UPnP is on; otherwise forward both by hand. ${r.error?`<span class="crit">${esc(r.error)}</span>`:""}</p>
 <div class="row"><button class="btn sm" data-act="vpnPort">${svg("search",14)}Check port ${r.port} on ${esc(r.holderName||"the Cluster Master")}</button></div><div id="vpnport"></div></section>
 <section class="card"><div class="row between"><h3>WireGuard for PCs</h3><a class="btn sm" href="${WG_URL}" target="_blank" rel="noopener noreferrer">${svg("download",14)}Download WireGuard</a></div><p class="small muted">Phones don't need it: the Android app has the VPN built in.</p><div id="vpnwg"></div></section>
 ${S.me.master?`<details class="card fold" id="vpncertbox"><summary><h3>HTTPS certificate for the VPN</h3>${svg("chev",16).replace("<svg",'<svg class="chev"')}</summary><section id="vpncert"><p class="empty">Loading…</p></section></details>`:""}
 <section class="card"><div class="row between"><h3>Devices</h3>${r.allowed?`<button class="btn sm pri" data-act="vpnAdd">${svg("plus",14)}Add a PC or other device</button>`:""}</div>
 ${r.peers.length?r.peers.map(p=>`<div class="li trow"><span>${svg(/android|phone|\(/i.test(p.name)?"android":"pc",16)} <b>${esc(p.name)}</b>${mgr&&p.user!==S.me.user?` <span class="xs muted">${esc(p.user)}</span>`:""}<br><span class="xs muted mono">${esc(p.ip)}</span> <span class="xs ${p.handshake&&Date.now()/1000-p.handshake<180?"good":"muted"}">${p.handshake?"last connected "+ago(p.handshake):"not connected yet"}</span>${p.allowed?"":' <span class="pill warn xs">access off</span>'}</span><button class="btn sm ghost icon" data-act="vpnDel" data-arg="${esc(p.id)}" aria-label="Remove">${svg("trash",14)}</button></div>`).join(""):'<p class="small muted">No devices yet.</p>'}</section></div>`;
 vpnWgLoad();
 if($("#vpncert"))ccertLoad()}; // 0.9.3: which router's certificate the VPN's address answers with
// each online PC, with a 1-click WireGuard install (the "wireguard" entry of its programs list)
const WG_URL="https://www.wireguard.com/install/";
async function vpnWgLoad(){const el=$("#vpnwg");if(!el)return;
 const pcs=(S.site.nodes||[]).filter(n=>n.online&&["windows","linux","raspberrypi"].includes(n.os));
 const rows=(await Promise.all(pcs.map(async n=>{try{const d=((await api("/api/deps",undefined,undefined,n.id)).deps||[]).find(x=>x.id==="wireguard");return d&&{n,d}}catch(e){return null}}))).filter(Boolean);
 if($("#vpnwg")!==el)return;
 el.innerHTML=rows.map(({n,d})=>{const j=d.job||{},busy=j.state==="working",may=can("devices.config",n.id);
  const st=d.installed?`<span class="good xs">${svg("check",12)} Installed</span>`:busy?`<span class="xs"><span class="spin"></span> ${esc(j.message||"Installing")}</span>`:j.state==="error"?`<span class="crit xs">${esc(j.error)}</span>`:`<span class="muted xs">Not installed${!d.canInstall&&d.why?". "+esc(d.why):""}</span>`;
  return `<div class="li trow"><span style="min-width:0">${svg(devIcon(n),16)} <b>${esc(n.name)}</b><br>${st}</span>${!d.installed&&!busy&&d.canInstall&&may?`<button class="btn sm pri" type="button" data-act="vpnWg" data-arg="${esc(n.id)}">${svg("download",14)}Install</button>`:""}</div>`}).join("");
 if(rows.some(x=>x.d.job&&x.d.job.state==="working"))setTimeout(()=>{if($("#vpnwg")===el)vpnWgLoad()},1500)}
ACT.vpnWg=async(node,b)=>{b.disabled=true;try{await api("/api/deps/install","POST",{id:"wireguard"},node)}catch(e){toast(e.message,8000)}vpnWgLoad()};
ACT.vpnAdd=async()=>{const canTcp=!!(await api("/api/vpn")).canTcp;
 const v=await dialog({title:"Add a device to the VPN",fields:[{key:"name",label:"Name",required:true,placeholder:"e.g. Work laptop"},{key:"all",label:"Send all internet traffic through home",type:"check",value:false},...(canTcp?[{key:"tcp",label:"Connect over TCP (this PC only, for networks that block UDP; slower)",type:"check",value:false}]:[])],ok:"Create"});if(!v)return;
 const r=await api("/api/vpn/peer","POST",{name:v.name,all:v.all,transport:v.tcp?"tcp":""});const url=URL.createObjectURL(new Blob([r.conf],{type:"text/plain"}));
 let revT=0;const revokeLater=()=>{if(!revT)revT=setTimeout(()=>URL.revokeObjectURL(url),60000)};
 try{await dialog({title:"VPN · "+v.name,cancel:"Done",wide:true,body:`<div class="row" style="align-items:flex-start;gap:16px">${r.qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(r.qr))}"><img src="${esc(safeUrl(r.qr))}" width="200" height="200" alt="WireGuard QR code"></button>`:""}
  <div class="col grow" style="gap:8px"><p class="small">Install the free <a href="${WG_URL}" target="_blank" rel="noopener noreferrer"><b>WireGuard</b> app</a>, then <b>Import tunnel from file</b>${r.qr?", or scan the code with the WireGuard app on a phone":""}.</p>${v.tcp?'<p class="small">This file connects over TCP through Action Tunnel on this PC, so import it here and leave Action Tunnel running. It is for use away from home. With all internet traffic sent through home, make a new file if your home\'s public address changes.</p>':""}<a class="btn pri" id="vpndl" download="${esc(v.name.replace(/[^\w-]+/g,"_"))}.conf" href="${esc(safeUrl(url))}" style="align-self:flex-start">${svg("download",16)}Download the file</a>
  <p class="xs warn">The file holds this device's private key: keep it to yourself. It is shown only now.</p><p class="xs muted">Address ${esc(r.address)} · server ${esc(r.holderName)} ${esc(r.endpoint)}. If the relay moves to another device, download a new file.</p></div></div>`,
  init:d=>{const a=d.querySelector("#vpndl");if(a)a.addEventListener("click",revokeLater)}})}
 finally{revokeLater()}route()};
// is the relay holder's VPN port open from the internet? (0.6.9)
ACT.vpnPort=async()=>{const h=S.site.nodes.find(n=>n.relay),el=$("#vpnport");if(!h){toast("No device is the Cluster Master right now");return}el.innerHTML='<p class="small"><span class="spin"></span> Checking…</p>';
 let r;try{r=await api("/api/vpn/portcheck",undefined,undefined,h.id)}catch(e){el.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const ic={ok:`<span class="good">${svg("check",16)}</span>`,warn:`<span class="warn">${svg("warn",16)}</span>`,bad:`<span class="crit">${svg("x",16)}</span>`};
 el.innerHTML=`<div class="banner ${r.verdict==="open"?"good":r.verdict==="closed"?"crit":"warn"}"><span class="grow small"><b>${esc(r.text)}</b></span></div>${(r.steps||[]).map(s=>`<div class="check">${ic[s.state]||""}<div class="grow"><b class="small">${esc(s.name)}</b><p class="xs muted">${esc(s.detail)}</p></div></div>`).join("")}`};
ACT.vpnDel=async a=>{if(await confirmDo("Remove this device from the VPN? It can no longer connect.","Remove",true)){await api("/api/vpn/peer?id="+encodeURIComponent(a),"DELETE");route()}};

// ---------- Remote Desktop (0.6.9; "Remote connections" before) ----------
// Everything that opens another device's screen or web page, grouped by kind or by device
// (a switch, remembered). A PC with several screens offers each screen on its own; each
// can pop out into a window of its own, one window per screen.
S.rdMon=S.rdMon||{};
// 0.7.4: one tile per device with everything it offers: its screens (WebRTC, each can pop out),
// Remote Desktop or VNC, its web page or DSM, the shell; a phone's tile its screen and control.
VIEWS.remote=async V=>{
 // 0.8.0: the devices are read again on every draw, and the page redraws whenever one wakes,
 // sleeps or changes (it kept showing "asleep" until you left the page and came back)
 const list=()=>({ns:S.site.nodes.filter(n=>(canRemote(n)&&can("remote.desktop",n.id))||n.webUi||can("scripts.run",n.id)),
  phones:(S.site.devices||[]).filter(d=>d.kind==="android"&&!d.staleOf&&(S.me.master||d.owner===S.me.user||can("remote.desktop")))});
 let {ns,phones}=list(),sig="";
 // the PC reports its monitor count with its record; an older version only says it in /api/rtc/config
 const screens=n=>n.monitors||S.rdMon[n.id]||1;
 const rdFilter=S.rdFilter||(S.rdFilter={q:"",state:"all"});
 const draw=()=>{({ns,phones}=list());
  const q=rdFilter.q.trim().toLowerCase(),st=rdFilter.state;
  const fns=ns.filter(n=>(!q||n.name.toLowerCase().includes(q))&&(st==="all"||(st==="online"?n.online:!n.online)));
  const fph=phones.filter(d=>(!q||d.name.toLowerCase().includes(q))&&(st==="all"||(st==="online"?d.online:!d.online)));
  const tile=n=>{const rd=canRemote(n)&&can("remote.desktop",n.id),rtc=rd&&hasRtc(n),m=screens(n),on=n.online;
   const rows=[];
   // 0.7.8: one row and one button per way in: WebRTC (the screen inside Action Tunnel, was
   // called "Screen"), Windows Remote Desktop, VNC. 0.8.8: the (i) or link sits on the left of
   // the buttons, and the buttons stretch over the rest of the row
   const rr=(k,ic,btns,hint,side)=>`<div class="rdrow"><span class="rdk" ${hint?`title="${esc(hint)}"`:""}>${svg(ic,15)} ${k}</span><span class="rdbs"><span class="rdside">${side||""}</span>${btns}</span></div>`;
   if(rtc&&on){const btns=m>1
     ?`<span class="rdmons">${Array.from({length:m},(_,i)=>`<button class="btn sm pri rdmon" data-act="rtcOpen" data-arg="${esc(n.id)}/${i}" title="Screen ${i+1}: opens in a window of its own (or brings it to the front), nothing to install" aria-label="Screen ${i+1}">${rtcMonIcon(i+1)}</button>`).join("")}<button class="btn sm rdmon" data-act="rtcOpen" data-arg="${esc(n.id)}/-1" title="Every screen at once" aria-label="All screens">${rtcAllIcon}</button></span>`
     :`<button class="btn sm pri rdb" data-act="rtcOpen" data-arg="${esc(n.id)}/0" title="Opens in a window of its own (or brings it to the front), nothing to install">Open</button>`;
    rows.push(rr("WebRTC","pc",btns,"The screen inside Action Tunnel (WebRTC): nothing to install",
     (n.os==="windows"&&can("guests.invite")?`<button type="button" class="btn sm ghost icon" data-act="deskInvite" data-arg="${esc(n.id)}" title="Invite: a link with a one-time password, for someone without an account" aria-label="Invite someone to ${esc(n.name)}">${svg("link",16)}</button>`:"")
     +(m>1?`<button type="button" class="btn sm ghost icon" data-act="rtcIdentify" data-arg="${esc(n.id)}" title="${RTC_IDENT}" aria-label="Identify screens of ${esc(n.name)}">${rtcIdentIcon}</button>`:"")));}
   if(rd&&on&&n.os==="windows")rows.push(rr("Remote Desktop","pc",`<button class="btn sm rdb" data-act="rdpKind" data-arg="${esc(n.id)}" data-port="3389">Connect</button>`,"Windows Remote Desktop (RDP), through Action Tunnel"));
   // after 1.0.3: Action Tunnel VNC (the device's own, built in); the capture rate is in the viewer's bar
   const vb=n.vnc&&n.vnc.builtin;
   if(rd&&on&&vb&&vb.on&&vb.ready){const vs=vncNote(n);
    rows.push(rr(`VNC <span class="pill xs">Built-in</span>`,"window",`<button class="btn sm rdb" data-act="rdpKind" data-arg="${esc(n.id)}" data-port="5900" title="Opens the screen here, signed in already">Connect</button>`,"Action Tunnel VNC: built into "+n.name+", no password, any VNC viewer",
     `<button type="button" class="btn sm ghost icon" data-act="vncInfo" data-arg="${esc(n.id)}" title="${esc(vs.short)}" aria-label="${esc(vs.short)}">${svg("info",14)}</button>`));}
   else if(rd&&on){const vs=vncNote(n);rows.push(rr("VNC","window",`<button class="btn sm rdb" data-act="rdpKind" data-arg="${esc(n.id)}" data-port="5900">Connect</button>`,"A VNC viewer, through Action Tunnel",
    `<button type="button" class="btn sm ghost icon${vs.level==="warn"?" warnc":""}" data-act="vncInfo" data-arg="${esc(n.id)}" title="${esc(vs.short)}" aria-label="${esc(vs.short)}">${svg(vs.level==="warn"?"warn":"info",14)}</button>`))}
   // 0.8.8: Raspberry Pi Connect, Raspberry Pi's own remote screen and shell (connect.raspberrypi.com)
   if(on&&n.vnc&&n.vnc.pi&&(rd||can("devices.config",n.id))){const pc=n.vnc.piConnect;
    rows.push(rr("Pi Connect","globe",pc==="on"?`<a class="btn sm rdb" href="https://connect.raspberrypi.com/devices" target="_blank" rel="noopener noreferrer">Open</a>`:`<button class="btn sm rdb" data-act="piConnect" data-arg="${esc(n.id)}">Set up</button>`,"Raspberry Pi Connect: the Pi's screen and shell in a browser, through Raspberry Pi's own service",
     `<button type="button" class="btn sm ghost icon" data-act="piConnect" data-arg="${esc(n.id)}" title="About Raspberry Pi Connect on ${esc(n.name)}" aria-label="About Raspberry Pi Connect">${svg("info",14)}</button>`))}
   if(n.webUi&&on)rows.push(rr(isNas(n)?"DSM":"Web page","window",`<button class="btn sm rdb" data-act="dsmWindow" data-arg="${esc(n.id)}">Window</button>`,"",
    `<a class="btn sm ghost icon" href="#" data-act="openWebUi" data-arg="${esc(n.id)}" title="Open in a browser tab" aria-label="Browser tab">${svg("link",14)}</a>`));
   if(can("scripts.run",n.id)&&on)rows.push(rr("Shell","code",`<button class="btn sm rdb" data-act="rdShell" data-arg="${esc(n.id)}">Open</button>`));
   if(!on&&can("power.wake",n.id))rows.push(`<div class="rdrow"><span class="xs muted grow">Send Wake-on-LAN to power on</span>${whyBtn(n)}<span class="rdbs" style="flex:0 0 auto"><span class="rdside"></span><button class="btn sm pri" data-act="wake" data-arg="${esc(n.id)}">${svg("bolt",14)} Wake</button></span></div>`);
   else if(!on)rows.push(`<div class="rdrow">${whyBtn(n)}</div>`);
   const offPill=!on?`<span class="pill xs warn">${esc(offLabel(n))}${n.lastSeen?" · "+ago(n.lastSeen):""}</span>`:"";
   return `<section class="card rdtile"><div class="row nowrap" style="gap:8px"><span class="dot ${on?"on":"off"}"></span>${svg(devIcon(n),18)}<b class="ell grow">${esc(n.name)}</b>${n.relay?`<span class="pill xs">Cluster Master</span>`:""}${offPill}</div><div class="col" style="gap:6px;margin-top:8px">${rows.join("")}</div>${scTile(n)}</section>`};
  const ptile=d=>{const nm=esc(d.name.split(" (")[0]),phHint="The Action Tunnel app must be open on the phone, which confirms once.";return `<section class="card rdtile"><div class="row nowrap" style="gap:8px"><span class="dot ${d.online?"on":""}"></span>${svg("phone",18)}<b class="ell grow">${nm}</b><span class="pill xs ${d.online?"good":""}">${d.online?"App open":d.lastSeen?"Last open "+ago(d.lastSeen):"Not seen"}</span></div><div class="col" style="gap:6px;margin-top:8px">
   <div class="rdrow"><span class="rdk">${svg("pc",15)} Screen</span><span class="rdbs"><span class="rdside"><span class="rdinfo" title="${phHint}" aria-label="${phHint}">${svg("info",14)}</span></span><button class="btn sm pri rdb" data-act="phoneScreen" data-arg="${esc(d.id)}" title="Screen and control">Open</button></span></div></div></section>`};
  const total=ns.length+phones.length;
  // after 1.0.21: phones are listed in a section of their own, under the computers
  const grid=h=>`<div class="rdgrid2">${h}</div>`,sec=(t,h)=>`<section class="rdsec" aria-label="${t}"><h3>${t}</h3>${grid(h)}</section>`;
  const body=fph.length?(fns.length?sec("Computers",fns.map(tile).join("")):"")+sec("Phones",fph.map(ptile).join("")):grid(fns.map(tile).join(""));
  $("#rdv").innerHTML=total?(fns.length||fph.length?body
    :'<section class="card"><p class="empty">No devices match the current filter.</p></section>')
   :'<section class="card"><p class="empty">No device offers remote desktop yet. Turn it on in Settings › General on a PC.</p></section>';sig=rdSig()};
 const rdSig=()=>JSON.stringify([S.site.nodes.map(n=>[n.id,n.online,n.webUi,n.os,screens(n),n.vnc||null]),(S.site.devices||[]).map(d=>[d.id,d.online])]);
 V.innerHTML=head("Remote Desktop","Each device with every way in: WebRTC (its screen inside Action Tunnel, nothing to install), Windows Remote Desktop, VNC, its web page and its shell.",(window.AT_BASE?"":`<a class="btn" href="/portable/ActionTunnelRemote.exe" download title="A Windows program that runs without installing: this cluster's remote screens from another computer. It needs an account with two-factor sign-in.">${svg("download",16)}Portable tool</a> `)+`<button class="btn" data-act="vncGet">${svg("download",16)}Get VNC</button>`)
  +`<div class="rdtools"><input type="search" id="rdq" placeholder="Filter devices…" value="${esc(rdFilter.q)}" aria-label="Filter devices"><select id="rdst" aria-label="Filter by state"><option value="all"${rdFilter.state==="all"?" selected":""}>All states</option><option value="online"${rdFilter.state==="online"?" selected":""}>Online</option><option value="offline"${rdFilter.state==="offline"?" selected":""}>Offline</option></select></div><div id="rdv"></div>`;
 $("#rdq").oninput=e=>{rdFilter.q=e.target.value;draw()};
 $("#rdst").onchange=e=>{rdFilter.state=e.target.value;draw()};
 draw();
 scLoad().then(()=>{if(S.view==="remote"){draw();scAsk("list")}}).catch(()=>{});
 // PCs still on an older version: how many screens they have (known once they have shared one)
 await Promise.all(ns.filter(n=>n.online&&n.os==="windows"&&canRemote(n)&&!n.monitors).map(async n=>{try{const c=await api("/api/rtc/config",undefined,undefined,n.id);if(c.monitors>0)S.rdMon[n.id]=c.monitors}catch(e){}}));if(S.view==="remote")draw();
 const mons=async()=>{for(const n of S.site.nodes.filter(n=>n.online&&n.os==="windows"&&canRemote(n)&&!n.monitors&&!S.rdMon[n.id])){try{const c=await api("/api/rtc/config",undefined,undefined,n.id);if(c.monitors>0)S.rdMon[n.id]=c.monitors}catch(e){}}};
 S.timers.push(setInterval(async()=>{if(S.view!=="remote"||!$("#rdv").isConnected)return;if(!S.live)await refreshSite();if(rdSig()!==sig){await mons();draw()}},5000))};
// 0.8.0: the shell opens in a window of its own as well (one per device)
ACT.rdShell=id=>ACT.popOut("shell/"+id);
VIEWS.shell=async V=>{const id=POP?POP.arg:S.sub,n=nodeById(id);if(!POP){ACT.rdShell(id);location.hash="#/remote";return}
 if(!n){V.innerHTML='<p class="empty">This device is not in the cluster.</p>';return}S.node=id;V.innerHTML='<div id="tv" class="col" style="gap:16px;height:100%"></div>';toolsShell($("#tv"),n)};
ACT.vncGet=async()=>{const r=await api("/api/vnc/packages");const p=r.packages;const mine=/Android/i.test(navigator.userAgent)?"android":/Linux/i.test(navigator.userAgent)?"linux":"windows";
 const row=x=>x.url?`<a class="btn" style="justify-content:flex-start" href="${esc(safeUrl(x.url))}" ${x.kind==="download"?"download":'target="_blank" rel="noopener noreferrer"'}>${svg(x.kind==="download"?"download":"link",16)}${esc(x.label)}</a>`:`<div class="col" style="gap:4px"><b class="small">${esc(x.label)}</b>${copyField("Command",x.cmd,x.cmd)}</div>`;
 await dialog({title:"VNC for your devices",cancel:"Close",wide:true,body:`<p class="small">A VNC server on the PC lets you see its desktop from any VNC viewer, inside Action Tunnel's connection (Remote connections › VNC). Windows Remote Desktop needs no extra software on Windows Pro.</p>
  ${[["windows","Windows (server)"],["linux","Linux and Raspberry Pi (server)"],["android","Android (viewer)"]].map(([k,t])=>`<h4 class="lbl">${t}${k===mine?' <span class="pill acc xs">this device</span>':""}</h4><div class="col" style="gap:6px">${p[k].map(row).join("")}</div>`).join("")}`});
 const first=p[mine].find(x=>x.kind==="download");const fu=first&&safeUrl(first.url);if(first&&fu!=="#"){const a=document.createElement("a");a.href=fu;a.download="";document.body.appendChild(a);a.click();a.remove();toast("Download started: "+first.label)}};

// 0.8.8: what the device itself reports about VNC (vnc.go): which server, whether port 5900
// answers and which sign-in it offers. Before this the (i) always said "TightVNC is not
// installed", even where TightVNC was running.
// after 1.0.3: Smooth or Eco for Action Tunnel VNC, remembered per device on this viewer
function vncMode(n){let m="";try{m=localStorage.getItem("at_vncmode_"+n.id)||""}catch(e){}return m==="eco"||m==="smooth"?m:((n.vnc&&n.vnc.builtin&&n.vnc.builtin.mode)||"smooth")}
function vncNote(n){const v=n.vnc,srv=v&&v.server;
 const vb=v&&v.builtin;
 if(vb&&vb.on&&vb.ready)return {level:"info",builtin:true,short:"Action Tunnel VNC on "+n.name,text:`<b>Action Tunnel VNC</b> is built into ${esc(n.name)}: nothing to install there and no password to type, because the connection only opens for people signed in to Action Tunnel with permission to control it. Any VNC viewer works (TigerVNC, RealVNC Viewer, Remmina, AVNC). The screen is read with <b>${esc(vb.capture||"screen capture")}</b>, and only the parts that change are sent.${vb.viewers?` ${vb.viewers} viewer${vb.viewers>1?"s are":" is"} connected now.`:""}`};
 if(!v)return {level:"info",short:"About VNC on "+n.name,text:`${esc(n.name)} runs an older version of Action Tunnel that does not say whether a VNC server is installed. Update it to see.`};
 if(!v.on&&!srv)return {level:"warn",short:"No VNC server on "+n.name,text:`No VNC server is installed on <b>${esc(n.name)}</b>, so VNC connections to it have nothing to reach.`,missing:true};
 if(!v.on)return {level:"warn",short:srv+" is installed but not running",text:`<b>${esc(srv)}</b> is installed on ${esc(n.name)} but nothing answers on port 5900. Start its service, or check that it listens on port 5900.`,off:true};
 if(v.auth==="refused")return {level:"warn",short:srv+" refuses connections",text:`<b>${esc(srv)}</b> on ${esc(n.name)} turns every connection away before sign-in. This usually means no VNC password is set yet: open ${esc(srv)}'s server settings on that PC and set one.`};
 if(v.auth==="other")return {level:"warn",short:srv+" uses a sign-in most viewers can't do",text:`<b>${esc(srv)}</b> on ${esc(n.name)} only offers a sign-in that most VNC viewers do not know, so they stop with "authentication error" before asking for a password. AVNC on Android is one of them. ${/tightvnc/i.test(srv)?`TightVNC 4 added its own sign-in (SRP). In TightVNC Server's settings on ${esc(n.name)}, turn classic VNC authentication back on and set a VNC password; TightVNC 4 keeps it for older viewers.`:`In the server's settings, allow classic VNC password authentication.`}`};
 const how=v.auth==="vnc"?"It asks for its VNC password when you connect.":v.auth==="user"?"It asks for a user name and password of that device when you connect. On Windows, TigerVNC Viewer or RealVNC Viewer can sign in to it; TightVNC Viewer can't.":v.auth==="none"?"It lets anyone in without a password; set one in its settings.":"";
 return {level:"info",short:srv+" is running on "+n.name,text:`<b>${esc(srv)}</b> is running on ${esc(n.name)} and accepts connections. ${how}`}}
ACT.vncInfo=async id=>{const n=nodeById(id);if(!n)return;const vs=vncNote(n),v=n.vnc||{},win=n.os==="windows",cfg=can("devices.config",id);
 if(v.builtin){await vncBuiltinDlg(n,vs,cfg);return}
 let act="";
 if((vs.missing||vs.off)&&v.pi&&cfg)act=`<button type="button" class="btn pri" data-act="vncPiOn" data-arg="${esc(id)}" style="align-self:flex-start">Turn on VNC on ${esc(n.name)}</button><p class="xs muted">The same switch as raspi-config › Interface Options › VNC. Raspberry Pi OS then asks for the Pi's user name and password.</p>`;
 else if(vs.missing&&win&&cfg)act=`<button type="button" class="btn pri" data-act="vncInstall" data-arg="${esc(id)}" style="align-self:flex-start">${svg("download",16)}Install TightVNC on ${esc(n.name)}</button><p class="xs muted">TightVNC is free (GPL). It installs as a service on ${esc(n.name)}; Action Tunnel shows the VNC password it sets.</p>`;
 else if(vs.missing&&!win)act=`<p class="small">On a Linux PC, install a VNC server, for example:</p>${copyField("x11vnc (X11 desktops)","sudo apt install -y x11vnc && x11vnc -storepasswd","sudo apt install -y x11vnc && x11vnc -storepasswd")}${copyField("wayvnc (Wayland desktops)","sudo apt install -y wayvnc","sudo apt install -y wayvnc")}`;
 if(vs.missing&&!act)act=`<a class="btn" href="https://www.tightvnc.com/download.php" target="_blank" rel="noopener noreferrer" style="align-self:flex-start">${svg("link",16)}TightVNC download page</a>`;
 await dialog({title:"VNC on "+n.name,cancel:"Close",body:`<p class="small">${vs.text}</p>${act}${v.types&&v.types.length?`<p class="xs muted">Sign-in types offered: ${esc(v.types.join(", "))}</p>`:""}`})};
// after 1.0.3: Action Tunnel VNC's settings; after 1.0.5 on Windows too, where the server
// installed there (TightVNC ...) can be chosen instead
async function vncBuiltinDlg(n,vs,cfg){const id=n.id,win=n.os==="windows",other=(n.vnc.builtin.other||(n.vnc.server!=="Action Tunnel VNC"&&n.vnc.server))||"";let r={};try{r=await api("/api/vnc/builtin",undefined,undefined,id)}catch(e){}
 const b=r.state||n.vnc.builtin,pw=r.password||"";
 const why=!b.on?`<p class="small">Action Tunnel VNC is off on ${esc(n.name)}${other?`: VNC connections go to <b>${esc(other)}</b> instead`:""}.</p>`:!b.ready?`<p class="small warn">Action Tunnel VNC can't see the screen of ${esc(n.name)} yet. ${esc(b.error||"")}</p>${win?"":'<p class="xs muted">It reads the screen of a Wayland desktop (Raspberry Pi OS Bookworm and later) or, without one, the display controller directly. A Pi with no screen connected and no desktop has nothing to show.</p>'}`:`<p class="small">${vs.text}</p>`;
 const res=await dialog({title:"VNC on "+n.name,cancel:"Close",wide:true,ok:cfg?"Save":undefined,body:`${why}
  <dl class="kv"><dt>Picture</dt><dd>${esc(b.capture||"none")}</dd>${b.other?`<dt>Also installed</dt><dd>${esc(b.other)}</dd>`:""}</dl>${win&&cfg&&!other?`<button type="button" class="btn" data-act="vncInstall" data-arg="${esc(id)}" style="align-self:flex-start">${svg("download",16)}Install TightVNC to use instead</button>`:""}`,
  fields:cfg?[win&&other?{key:"srv",label:"VNC server for connections to "+n.name,type:"select",value:b.on?"at":"other",options:[["at","Action Tunnel VNC (built in)"],["other",other]]}:{key:"on",label:"Use Action Tunnel VNC for VNC connections to "+n.name,type:"check",value:!!b.on},
   {key:"mode",label:"Capture rate for viewers that don't choose (phones, direct)",type:"select",value:b.mode||"smooth",options:[["smooth","Up to 30 pictures a second"],["eco","Up to 10 pictures a second, least CPU"]]},
   {key:"lan",label:"Also let VNC viewers on the home network connect directly (port 5900, with a VNC password)",type:"check",value:!!b.lan}]:undefined});
 if(!res||!cfg)return;
 try{const o=await api("/api/vnc/builtin","POST",{on:res.srv?res.srv==="at":!!res.on,mode:res.mode,lan:!!res.lan},id);await refreshSite();
  if(res.lan&&o.password)await dialog({title:"Direct VNC on "+n.name,cancel:"Done",body:`<p class="small">Viewers on the home network can connect to ${esc(n.name)} on port 5900 with this password. Connections through Action Tunnel still need none.</p>${copyField("VNC password",o.password,o.password)}`});
  else toast("Saved",3000);if(S.view==="remote")route()}
 catch(e){toast(e.message,8000)}}
ACT.vncInstall=async id=>{const n=nodeById(id);
 try{const r=await api("/api/deps/install","POST",{id:"tightvnc"},id);
  await dialog({title:"Installing TightVNC on "+n.name,cancel:"Close",body:`<p class="small">${esc(r.message||"TightVNC is being installed. The VNC row updates by itself once it runs.")}</p>${r.password?copyField("VNC password",r.password,r.password)+'<p class="xs muted">Keep it: VNC viewers ask for it. You can change it in TightVNC Server settings on the PC.</p>':""}`})}
 catch(e){await dialog({title:"TightVNC on "+n.name,cancel:"Close",body:`<p class="small">${esc(e.message)}</p><p class="small">Install it by hand instead: run the installer on ${esc(n.name)} and set a password.</p><a class="btn" href="https://www.tightvnc.com/download.php" target="_blank" rel="noopener noreferrer" style="align-self:flex-start">${svg("link",16)}TightVNC download page</a>`})}};
// a Pi's VNC switch and Pi Connect run as a job on the Pi; this waits for its answer
async function vncJob(id,action,title){await api("/api/vnc/setup","POST",{action},id);toast(title+"…",4000);
 for(let i=0;i<240;i++){await new Promise(ok=>setTimeout(ok,i<10?1000:2500));const r=await api("/api/vnc/setup",undefined,undefined,id);if(r.action===action&&r.state!=="running"){await refreshSite();return r}}
 throw new Error("No answer from the device yet. Look again in a minute.")}
ACT.vncPiOn=async id=>{const n=nodeById(id);try{const r=await vncJob(id,"vnc-on","Turning on VNC on "+n.name);toast(r.state==="done"?r.message:r.message,8000)}catch(e){toast(e.message,8000)}};
ACT.piConnect=async id=>{const n=nodeById(id);if(!n)return;const pc=(n.vnc||{}).piConnect||"",cfg=can("devices.config",id);
 const st=pc==="on"?'<span class="good">Installed and on</span>':pc==="off"?'<span class="warn">Installed, not running</span>':"Not installed";
 const r=await dialog({title:"Raspberry Pi Connect · "+n.name,cancel:"Close",wide:true,body:`<p class="small">Raspberry Pi Connect is Raspberry Pi's own free remote access: the Pi's screen and a shell in any browser at connect.raspberrypi.com, signed in with a Raspberry Pi ID. It works without Action Tunnel, for example when the Action Tunnel service on the Pi is down. Screen sharing needs Raspberry Pi OS Bookworm or later (Wayland).</p>
  <dl class="kv"><dt>On ${esc(n.name)}</dt><dd>${st}</dd></dl>
  ${cfg?`<div class="row">${pc===""?`<button type="button" class="btn pri" data-close data-act="piConnectDo" data-arg="${esc(id)}" data-do="piconnect-install">${svg("download",16)}Install</button>`:""}${pc==="off"?`<button type="button" class="btn pri" data-close data-act="piConnectDo" data-arg="${esc(id)}" data-do="piconnect-on">Turn on</button>`:""}${pc!==""?`<button type="button" class="btn" data-close data-act="piConnectDo" data-arg="${esc(id)}" data-do="piconnect-signin">Sign in to a Raspberry Pi ID</button>`:""}<a class="btn ghost" href="https://connect.raspberrypi.com/devices" target="_blank" rel="noopener noreferrer">${svg("link",16)}connect.raspberrypi.com</a></div>`
   :`<a class="btn" href="https://connect.raspberrypi.com/devices" target="_blank" rel="noopener noreferrer" style="align-self:flex-start">${svg("link",16)}connect.raspberrypi.com</a>`}
  <p class="xs muted">By hand on the Pi: <span class="mono">sudo apt install rpi-connect</span>, then <span class="mono">rpi-connect on</span> and <span class="mono">rpi-connect signin</span>.</p>`})};
ACT.piConnectDo=async(id,b)=>{const n=nodeById(id),what=b&&b.dataset.do;const label={"piconnect-install":"Installing Raspberry Pi Connect on ","piconnect-on":"Turning on Raspberry Pi Connect on ","piconnect-signin":"Starting the sign-in on "}[what]+n.name;
 try{const r=await vncJob(id,what,label);
  if(r.state==="error"){await dialog({title:"Raspberry Pi Connect",cancel:"Close",body:`<p class="small crit">${esc(r.message)}</p>`});return}
  if(r.url){await dialog({title:"Sign in Raspberry Pi Connect",cancel:"Close",body:`<p class="small">${esc(r.message)}</p><a class="btn pri" href="${esc(safeUrl(r.url))}" target="_blank" rel="noopener noreferrer" style="align-self:flex-start">${svg("link",16)}Open the sign-in page</a>${copyField("Sign-in page",r.url,r.url)}<p class="xs muted">The page stays valid for about 10 minutes.</p>`});return}
  toast(r.message,8000);if(what==="piconnect-install")ACT.piConnect(id)}catch(e){toast(e.message,8000)}};

// ---------- PC backups (a saved job and a schedule) ----------
// Backups (0.6.9): a section of its own for Windows PCs. The backup goes to any device of the
// site, a cloud account or remote storage (SMB, FTP, SFTP, WebDAV), never to a phone.
// 0.7.4: two tabs, Windows PCs and Websites (moved here from Activities)
VIEWS.backups=V=>{const mayPc=S.site.nodes.some(n=>n.os==="windows"&&can("devices.config",n.id)),pcs=mayPc||(S.site.nodes.some(n=>n.os==="windows")&&canAny("backups.own")),t=S.sub==="websites"||S.sub==="sync"||S.sub==="phones"?S.sub:!pcs?"websites":"pcs";
 const tl=tabs((pcs?[["pcs","Windows PCs"]]:[]).concat([["phones","Phones"],["websites","Websites"],["sync","Folder sync"]]),t);
 // 0.9.3: what the phones backed up, to look at
 if(t==="phones"){V.innerHTML=head("Backups","What your phones backed up: contacts, messages, call log, apps, photos, videos, music and documents.")+tl+'<div id="pbv"></div>';phoneBkView($("#pbv"));return}
 if(t==="sync"){V.innerHTML=head("Backups","Folders on different devices kept the same, both ways. The newest change wins.",canAny("files.transfer")?`<button class="btn pri" data-act="fsyncAdd">${svg("plus",16)}Sync folders</button>`:"")+tl+'<div id="fsl" class="col" style="gap:12px"><p class="empty">Loading…</p></div>';return fsyncView($("#fsl"))}
 if(t==="websites"){V.innerHTML=head("Backups","Websites saved so they open and work without the internet.",canAny("files.transfer")?`<button class="btn pri" data-act="webBrowse">${svg("globe",16)}Browse and download</button><button class="btn" data-act="webAdd">${svg("plus",16)}Add a website</button>`:"")+tl+'<div id="wcview"></div><div id="wvl" class="col" style="gap:16px"></div>';return websitesView($("#wvl"))}
 V.innerHTML=head("Backups","Back up Windows PCs to another device, a cloud account or remote storage, on a schedule.",mayPc?`<button class="btn pri" data-act="backupNew">${svg("plus",16)}Back up a Windows PC</button>`:"")+tl+`<section class="card"><div class="row between nowrap" style="gap:10px"><div class="col grow" style="gap:2px;min-width:0"><b>${svg("folder",16)} Default save folder</b><p class="small muted" style="overflow-wrap:anywhere">${S.site.pcBackupDir?esc(locLabel(S.site.pcBackupDir)):"Not set yet"} · each PC gets a folder of its name in it</p></div>${pcbSeesAll()?`<button class="btn sm" data-act="backupPlace">${svg("edit",14)}Change</button>`:""}</div></section><section class="card" id="jl"><p class="empty">Loading…</p></section><section class="card" id="pcbv"><p class="empty">Loading…</p></section>`;drawBackups();pcBackupBrowser($("#pcbv"))};

// ---------- Folder sync (0.7.5) ----------
// Two or more folders on different devices (or storages) kept the same, both ways. The newest
// change wins; replaced and deleted files are kept in each folder's .at-sync-trash. The rounds
// run on the device that holds the "storage" role (the Cluster Master unless split).
async function fsyncView(el){let r;const runner=roleId("storage");
 try{r=await api("/api/foldersync",undefined,undefined,runner)}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 if(!el.isConnected)return;S.fsyncs=r.syncs;
 el.innerHTML=(r.syncs.length?r.syncs.map(x=>{const st=x.status||{},err=st.error;
  return `<section class="card"><div class="row between"><div class="col" style="gap:2px;min-width:0"><h3 class="ell">${svg("refresh",16)} ${esc(x.name)}</h3>
   <p class="small muted">Every ${x.every<60?x.every+" min":Math.round(x.every/60)+" h"} · ${x.deletes?"deletions mirrored":"deletions not mirrored"}${x.subfolders===false?" · this folder only, no subfolders":""}${x.paused?' · <b class="warn">paused</b>':""} · runs on ${esc(nodeName(r.runner))}</p></div>
   <span class="row nowrap" style="gap:4px">${st.running?`<span class="pill">${esc(st.current||"Running…")}</span>`:`<button class="btn sm" data-act="fsyncRun" data-arg="${esc(x.id)}">${svg("play",14)}Sync now</button>`}
   <button class="btn sm icon ghost" data-act="fsyncPause" data-arg="${esc(x.id)}" title="${x.paused?"Resume":"Pause"}" aria-label="${x.paused?"Resume":"Pause"}">${svg(x.paused?"play":"pause",14)}</button><button class="btn sm icon ghost" data-act="fsyncAdd" data-arg="${esc(x.id)}" title="Edit" aria-label="Edit">${svg("edit",14)}</button><button class="btn sm icon ghost danger" data-act="fsyncDel" data-arg="${esc(x.id)}" title="Remove the sync (the files stay)" aria-label="Remove">${svg("trash",14)}</button></span></div>
   <div class="col" style="gap:4px">${x.locs.map((l,i)=>`<div class="row nowrap small" style="gap:6px">${i?`<span class="muted">⇄</span>`:`<span class="muted" style="visibility:hidden">⇄</span>`}${svg("folder",14)}<span class="ell">${esc(locLabel(l))}</span></div>`).join("")}</div>
   <p class="small ${err?"crit":"muted"}">${err?esc(err):st.last?`Last round ${ago(st.last)}: ${st.copied||0} copied${st.bytes?" ("+bytes(st.bytes)+")":""}, ${st.deleted||0} removed${st.conflicts?`, <b class="warn">${st.conflicts} changed in several places (newest kept)</b>`:""}${st.errors?`, <b class="crit">${st.errors} error${st.errors>1?"s":""}</b>`:""} · ${st.files||0} files in sync · took ${(st.took||0).toFixed(1)} s`:"Not run yet"}</p>
   ${(st.log||[]).length?`<details><summary class="small">What happened</summary><pre class="small" style="max-height:220px;overflow:auto">${esc(st.log.join("\n"))}</pre></details>`:""}</section>`}).join("")
  :`<section class="card"><p class="empty">No folders are synced yet. ${canAny("files.transfer")?"Press <b>Sync folders</b>, choose two or more folders on your devices, and Action Tunnel keeps them the same.":""}</p></section>`)+
  `<p class="xs muted">Last modified wins: when a file changes in several places between two rounds, the newest change is kept everywhere and the others are moved to <b>.at-sync-trash</b> in their folder, by date. Deleted files go there too, so nothing is lost by a sync.</p>`;
 clearTimeout(S.fsyncT);if(r.syncs.some(x=>x.status&&x.status.running))S.fsyncT=setTimeout(()=>{if(S.view==="backups"&&S.sub==="sync")fsyncView(el)},2000)}
ACT.fsyncRun=async a=>{await api("/api/foldersync/run?id="+encodeURIComponent(a),"POST",{},roleId("storage"));toast("Syncing…");setTimeout(()=>{const el=$("#fsl");if(el!==NOWHERE)fsyncView(el)},800)};
ACT.fsyncPause=async a=>{const x=(S.fsyncs||[]).find(y=>y.id===a);if(!x)return;await api("/api/foldersync/pause?id="+encodeURIComponent(a)+"&on="+(x.paused?0:1),"POST",{});toast(x.paused?"Resumed":"Paused");const el=$("#fsl");if(el!==NOWHERE)fsyncView(el)};
ACT.fsyncDel=async a=>{const x=(S.fsyncs||[]).find(y=>y.id===a);if(!x||!await confirmDo(`Stop syncing <b>${esc(x.name)}</b>? The folders and their files stay as they are.`,"Remove",true))return;await api("/api/foldersync?id="+encodeURIComponent(a),"DELETE");route()};
ACT.fsyncAdd=async a=>{const x=a?(S.fsyncs||[]).find(y=>y.id===a):null;if(!F.roots)try{F.roots=await api("/api/fs/roots")}catch(e){toast(e.message);return}
 const rootOf=l=>l?l.split("/").slice(0,l.startsWith("n/")?3:2).join("/"):"",subOf=l=>l?l.split("/").slice(l.startsWith("n/")?3:2).join("/"):"";
 const locs=(x?x.locs:[]).concat(["","","",""]).slice(0,4);
 const fields=[{key:"name",label:"Name",value:x?x.name:"",placeholder:"Documents",wide:1}];
 locs.forEach((l,i)=>{fields.push({key:"r"+i,label:"Folder "+(i+1)+(i<2?": device and shared folder":" (optional)"),type:"select",value:rootOf(l),options:[]},{key:"s"+i,label:"Folder "+(i+1)+": subfolder in it",browse:{base:"f_r"+i},value:subOf(l)})});
 fields.push({key:"every",label:"Check every (minutes)",type:"number",value:x?x.every:15,min:1,max:10080},{key:"deletes",label:"Mirror deletions (a file deleted in one folder is removed from the others, into .at-sync-trash)",type:"check",value:x?x.deletes:true},{key:"subfolders",label:"Include subfolders",type:"check",value:x?x.subfolders!==false:true});
 await dialog({title:x?"Edit folder sync":"Sync folders",ok:x?"Save":"Start syncing",
  body:'<p class="small muted">Choose two or more folders. Action Tunnel keeps them the same both ways; when a file changed in several places, the newest change wins. The first round copies what is missing everywhere; nothing is deleted in it.</p>',
  fields,init:d=>{locs.forEach((l,i)=>{const s=d.querySelector(`[name="r${i}"]`);s.innerHTML=(i>=2?'<option value="">(none)</option>':"")+rootOptions(rootOf(l)||(i>=2?"":""));if(i>=2&&!l)s.value=""})},
  onOk:async v=>{const L=[0,1,2,3].map(i=>v["r"+i]?[v["r"+i],(v["s"+i]||"").trim().replace(/^\/+|\/+$/g,"")].filter(Boolean).join("/"):"").filter(Boolean);
   if(L.length<2)throw new Error("Choose at least two folders");
   await api("/api/foldersync","POST",{id:x?x.id:"",name:v.name,locs:L,every:+v.every||15,deletes:!!v.deletes,flat:!v.subfolders});toast(x?"Saved":"Syncing started")}});
 if(S.view==="backups")route()};
// A PC backup goes into <save folder>/<PC name>, private to the account that set it up
// (userroles.go); an admin picks the default save folder.
const pcbFolder=n=>String(n||"").replace(/[\x00-\x1f\\/:*?"<>|]/g,"_").replace(/[. ]+$/,"")||"_";
const pcbSeesAll=()=>!!S.me.master||can("backups.all","*");
// the places a backup may go to, the Cluster Master's (storage role) shared folders first
function pcbPlaces(roots){const main=roleId("storage"),o=[];[...roots.nodes].sort((a,b)=>(b.id===main)-(a.id===main)).forEach(n=>n.folders.filter(f=>!/^Backup · /.test(f)).forEach(f=>o.push([`n/${n.id}/${f}`,`Device · ${n.name} / ${f}`])));
 roots.storage.filter(s=>s.rw).forEach(s=>o.push([`s/${s.id}`,(s.type==="cloud"?"Cloud · ":"Remote storage · ")+s.name+(s.type==="cloud"?"":" ("+s.type.toUpperCase()+")")]));return o}
ACT.backupPlace=async()=>{const roots=await api("/api/fs/roots");F.roots=roots;const places=pcbPlaces(roots);
 if(!places.length){toast("Publish a folder on the target (Settings › Shared folders) or add storage first",7000);return}
 const cur=S.site.pcBackupDir||"",at=places.find(p=>cur===p[0]||cur.startsWith(p[0]+"/"));
 await dialog({title:"Default save folder",ok:"Save",body:`<p class="small">New PC backups go into a folder here named after the PC. Only the account that set the backup up and admins can see it. Backups you already have stay where they are.</p>`,
  fields:[{key:"place",label:"Device and shared folder, or storage",type:"select",value:at?at[0]:places[0][0],options:places},{key:"sub",label:"Subfolder in it (optional)",browse:{base:"f_place"},value:at?cur.slice(at[0].length+1):""}],
  onOk:async v=>{const sub=(v.sub||"").trim().replace(/^\/+|\/+$/g,"");await api("/api/site/settings","POST",{pcBackupDir:v.place.replace(/\/+$/,"")+(sub?"/"+sub:"")});await refreshSite();toast("Saved")}});
 if(S.view==="backups")route()};
// 0.11: what a backup source is, for its group and icon (the labels come from hBackupPaths)
const PCB_GLYPH={download:'<path d="M12 9.5v6M9.5 13l2.5 2.5 2.5-2.5"/>',music:'<path d="M10.5 15.5V10l4.5-1v5.5"/><circle cx="9.2" cy="15.5" r="1.3"/><circle cx="13.7" cy="14.5" r="1.3"/>',
 video:'<path d="M10 10v6l5-3z"/>',picture:'<path d="M6 16.5l4-4 3 3 2-2 3 3"/><circle cx="15.5" cy="10.5" r="1"/>',document:'<path d="M8 11.5h8M8 14.5h8"/>',
 desktop:'<rect x="8" y="9.5" width="8" height="5" rx=".5"/><path d="M10 17h4"/>',user:'<circle cx="12" cy="11" r="1.8"/><path d="M8.5 17c.5-2 2-3 3.5-3s3 1 3.5 3"/>'};
IC.hdd='<rect x="3" y="13" width="18" height="7" rx="2"/><path d="M3.5 14l3-9a1 1 0 0 1 1-.8h9a1 1 0 0 1 1 .8l3 9M7 16.5h.01M10.5 16.5h.01"/>';
function pcbKind(label,path){if(/^[A-Za-z]:\\?$/.test(path))return"drive";if(/ › (whole profile|home folder)$/.test(label))return"user";
 const last=String(path).split(/[\\/]/).filter(Boolean).pop()||"";const m={downloads:"download",music:"music",videos:"video",pictures:"picture",documents:"document",desktop:"desktop"};return m[last.toLowerCase()]||"folder"}
function pcbIcon(kind){if(kind==="drive")return svg("hdd",18);if(!PCB_GLYPH[kind])return svg("folder",18);IC["pcb-"+kind]=IC.folder+PCB_GLYPH[kind];return svg("pcb-"+kind,18)}
const pcbChk=(attrs,kind,label,on)=>`<label class="chk"><input type="checkbox" ${attrs} ${on?"checked":""}><span style="color:var(--accent);display:inline-flex;flex:none">${pcbIcon(kind)}</span><span style="min-width:0;overflow-wrap:anywhere">${esc(label)}</span></label>`;
function pcbGroups(paths){const g={drive:[],user:[],folder:[]};
 paths.paths.forEach(p=>{const k=pcbKind(p.label,p.path);g[k==="drive"||k==="user"?k:"folder"].push(pcbChk(`data-bp="${esc(p.path)}" data-bl="${esc(p.label)}"`,k,p.label,/Documents|Desktop|Pictures|home folder/.test(p.label)))});
 const pub=paths.published.map(p=>pcbChk(`data-bf="${esc(p.name)}"`,pcbKind(p.name,p.path),p.name,false));
 return [["Drives",g.drive],["Folders",g.folder],["Whole user profiles",g.user],["Already published",pub]].filter(x=>x[1].length).map(x=>`<h4 class="lbl">${x[0]}</h4><div class="chkgrid">${x[1].join("")}</div>`).join("")}
ACT.backupNew=async()=>{const pcs=S.site.nodes.filter(n=>can("devices.config",n.id)&&n.os==="windows");
 if(!pcs.length){toast("No PC you may configure");return}
 await refreshSite();const roots=await api("/api/fs/roots"),places=pcbPlaces(roots),def=S.site.pcBackupDir||"";
 const dsts=(def?[[def,"Default · "+locLabel(def)]]:[]).concat(places.filter(p=>p[0]!==def));F.roots=roots;
 if(!dsts.length){toast("Publish a folder on the target (Settings › Shared folders) or add storage first",7000);return}
 const first=await dialog({title:"Back up a PC",body:`<p class="small">Choose the PC and where its backup goes. Next, choose its folders.</p><p class="small muted">The files go into a folder named after the PC. Only you and admins can see it.</p>`,fields:[{key:"pc",label:"PC to back up",type:"select",value:pcs[0].id,options:pcs.map(n=>[n.id,n.name+(n.online?"":" (asleep)")])},{key:"dst",label:"Back up to",type:"select",value:dsts[0][0],options:dsts}],ok:"Next"});
 if(!first)return;const pc=nodeById(first.pc);let paths;try{paths=await api("/api/pcbackup/paths","GET",undefined,first.pc)}catch(e){toast(pc.name+": "+e.message,7000);return}
 await dialog({title:"Back up "+pc.name,wide:true,body:`<p class="small">Folders to back up. Each becomes a published folder on ${esc(pc.name)} named <i>Backup · …</i>, readable only by accounts that may use it.</p>
  ${pcbGroups(paths)}`,
  fields:[{key:"when",label:"How often",type:"select",value:"daily",options:[["daily","Every day"],["weekly","Every Sunday"],["manual","Only when I start it"]]},{key:"time",label:"At",type:"time",value:"02:30"},
   {key:"mode",label:"Copy",type:"select",value:"sync",options:[["sync","New and changed files (deleted files are kept in the backup)"],["copy","Everything, each time"]]},{key:"sleep",label:"Put the PC back to sleep if it was woken",type:"check",value:true}],
  ok:"Create the backup",onOk:async(v,d)=>{const pick=[...d.querySelectorAll("[data-bp]")].filter(x=>x.checked),pub=[...d.querySelectorAll("[data-bf]")].filter(x=>x.checked).map(x=>x.dataset.bf);
   if(!pick.length&&!pub.length)throw new Error("Choose at least one folder");
   const names=[...pub];for(const x of pick){const nm=("Backup · "+x.dataset.bl.replace(/ › /g," ")).slice(0,40).replace(/[\/\\:]/g,"-");if(!names.includes(nm)){try{await api("/api/folders","POST",{name:nm,path:x.dataset.bp},first.pc)}catch(e){if(!/already published/.test(e.message))throw e}names.push(nm)}}
   await refreshSite();const dst=first.dst.replace(/\/+$/,"")+"/"+pcbFolder(pc.name);
   if(!def&&pcbSeesAll())try{await api("/api/site/settings","POST",{pcBackupDir:first.dst});await refreshSite()}catch(e){}
   const job=await api("/api/savedjobs","POST",{name:"Backup: "+pc.name,src:names.map(n=>`n/${pc.id}/${n}`),dst:dst,mode:v.mode,conflict:"newer",verify:true,wake:true,sleepAfter:v.sleep});
   if(v.when!=="manual"){const [hh,mm]=(v.time||"02:30").split(":");await api("/api/schedules","POST",{name:"Backup: "+pc.name,enabled:true,exec:pc.id,when:{type:v.when==="weekly"?"weekly":"daily",time:`${hh}:${mm}`,days:v.when==="weekly"?[0]:[]},steps:[{type:"wake",node:pc.id},{type:"wait",node:pc.id,timeout:300},{type:"job",savedJob:job.id},{type:"waitjobs"}].concat(v.sleep?[{type:"power",node:pc.id,action:"sleep"}]:[])})}
   toast("Backup of "+pc.name+" created");if(S.view==="backups")route();else if(S.view==="transfers")drawBackups()}});
 if(S.view!=="backups")go("transfers/backups")};
async function drawBackups(){const el=$("#jl");try{const [s,sc]=await Promise.all([api("/api/savedjobs"),canAny("sched.view")?api("/api/schedules"):Promise.resolve({schedules:[]})]);
 const b=s.jobs.filter(x=>/^Backup: /.test(x.spec.name));
 el.innerHTML=`<div class="row between"><h3>PC backups</h3>${S.view==="backups"?"":`<button class="btn sm pri" data-act="backupNew">${svg("plus",14)}Back up a PC</button>`}</div>${b.length?b.map(x=>{const sch=sc.schedules.find(y=>y.sched.name===x.spec.name);
  return `<div class="row between trow"><div class="grow"><b>${svg("backup",16)} ${esc(x.spec.name.slice(8))}</b><p class="small muted">${esc((x.spec.src||[]).map(l=>l.split("/").slice(2).join("/").replace(/^Backup · /,"")).join(", "))} → ${esc(locLabel(x.spec.dst))}</p><p class="xs muted">${sch?esc(schedText(sch.sched.when))+" · next "+(sch.next>0?when(sch.next):"–")+" · last "+(sch.last?when(sch.last):"never"):"Started by hand"}</p></div><button class="btn sm" data-act="runsaved" data-arg="${esc(x.id)}">${svg("play",14)}Back up now</button><button class="btn sm ghost danger" data-act="delsaved" data-arg="${esc(x.id)}">Delete</button></div>`}).join(""):'<p class="small muted">No backups yet. A backup copies a PC\'s folders to a NAS, another PC or a cloud account, on a schedule, waking the PC first.</p>'}`}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`}}

// ---------- send to a phone ----------
ACT.sendPhone=async()=>{const P=F.panes[0].sel.size?F.panes[0]:F.panes[1];if(!P.sel.size){toast("Select files first");return}
 const phones=(F.roots.phones||[]);if(!phones.length){toast("No phone is paired with your account");return}
 const v=await dialog({title:"Send to a phone",body:`<p class="small">${P.sel.size} item(s) from ${esc(locLabel(P.loc))}. The phone downloads them into Downloads/Action Tunnel the next time the app is open.</p>`,fields:[{key:"device",label:"Phone",type:"select",value:phones[0].id,options:phones.map(p=>[p.id,p.name])}],ok:"Send"});
 if(!v)return;const r=await api("/api/inbox","POST",{device:v.device,items:[...P.sel].map(n=>joinLoc(P.loc,n))});toast("Sent to "+r.phone)};

// ---------- device version and update ----------
// asleep (0.6.3): wake it, install, and on Windows optionally put it back to sleep.
// The Cluster Master runs the steps (waketask.go): they used to run in this window, and were
// lost when it closed or restarted.
async function wakeInstall(a,sleepAfter){const r=await api("/api/waketask","POST",{id:a,kind:"install",sleep:!!sleepAfter});toast(r.message,10000)}
ACT.devUpdate=async a=>{const n=nodeById(a);
 if(n&&!n.online&&S.site.latest){const win=/windows/i.test(n.os||""),ok=can("power.wake",a)&&can("devices.config",a);
  await dialog({title:"Update "+n.name,cancel:"Close",body:`<dl class="kv"><dt>Installed</dt><dd>${esc(n.version||"?")}</dd><dt>Latest</dt><dd>${esc(S.site.latest)}</dd></dl><div class="banner warn small"><span class="grow">${esc(n.name)} is asleep. Wake it to install the update${win?", and choose whether it goes back to sleep afterwards":""}.</span></div>`,
   extra:ok&&verNewer(S.site.latest,n.version)?`<button class="btn pri" type="button" id="wi1">Wake › Install</button>${win?`<button class="btn" type="button" id="wi2">Wake › Install › Sleep</button>`:""}`:"",
   init:d=>{const b1=d.querySelector("#wi1"),b2=d.querySelector("#wi2");if(b1)b1.onclick=e=>{e.preventDefault();d.close();wakeInstall(a,false).catch(x=>toast(x.message))};if(b2)b2.onclick=e=>{e.preventDefault();d.close();wakeInstall(a,true).catch(x=>toast(x.message))}}});return}
 let u;try{u=await api("/api/update/check","GET",undefined,a)}catch(e){toast(e.message);return}
 const inst=u.installing||n.updating||"";
 await dialog({title:"Update "+n.name,cancel:"Close",ok:!inst&&!(u.waiting||n.updWait)&&u.available&&u.canApply&&can("devices.config",a)?"Update now":"",onOk:()=>{setTimeout(()=>followUpdate(a),50);return true},
  body:`${inst?`<div class="banner"><span class="grow">Installing <b>${esc(inst)}</b> on ${esc(n.name)} right now. It restarts by itself; nothing to do until it is back.</span></div>`:u.waiting||n.updWait?`<div class="banner"><span class="grow small">${esc(u.waiting||n.updWait)}</span></div>`:""}<dl class="kv"><dt>Installed</dt><dd>${esc(u.current)}</dd><dt>Latest</dt><dd>${esc(u.latest||"–")}${u.available?' <span class="pill acc">update available</span>':u.latest?' <span class="pill good">up to date</span>':""}</dd></dl>${u.error?`<p class="small crit">${esc(u.error)}</p>`:""}
  ${u.available&&u.canApply?'<p class="xs muted">Update now: the device downloads the signed release and restarts.</p>':""}${u.pairNote?`<p class="small">${esc(u.pairNote)}</p>`:""}`,
  extra:`<button class="btn" type="button" id="updref" title="Ask GitHub again for the released packages">${svg("refresh",16)}Refresh</button>`,init:d=>{d.querySelector("#updref").onclick=e=>{e.preventDefault();d.close();ACT.devUpdate(a)}}})};

IC.wol='<path d="M12 3v9M6.3 6.3a8 8 0 1 0 11.4 0"/><path d="M15 2l-2 4h3l-2 4"/>';
// ---------- Wake on LAN (0.7.4): every device that can be woken, on a page of its own ----------
// each device's line: what last woke it, and the tasks that can
function wolWakeLine(n){if(n.os==="synology")return '<p class="xs muted">No wake tasks or wake history on a Synology.</p>';
 const w=n.lastWake,win=n.os==="windows",tasks=can("metrics.view",n.id);
 return `<div class="xs">${w?`<span class="muted">Last wake ${esc(ago(w.t))}:</span> ${esc(w.msg||"")}${wakeWinText(w.win)}`:`<span class="muted">${win?"No wake from sleep recorded yet.":"What woke it is only recorded on Windows."}</span>`}${tasks?`<div style="margin-top:2px">${n.online?wakeLink(n.id):'<span class="muted">Wake it to see the tasks that can wake it.</span>'}</div>`:""}</div>`}
VIEWS.wol=V=>{const draw=()=>{const ns=S.site.nodes,wd=S.site.wakeDevices||[],rd={ready:["good","Ready"],"sleep-only":["warn","From sleep only"],"not-ready":["crit","Not ready"]};
 V.innerHTML=head("Wake on LAN","Wake a sleeping or switched-off device. Another device on the same network sends the magic packet.",can("devices.config")?`<button class="btn" data-act="wakeAdd">${svg("plus",16)}Add device</button>`:"")+
  `<section class="card"><h3>Cluster Nodes</h3>${ns.length?`<div class="col" style="gap:0">${ns.map(n=>{const w=rd[n.wake]||["muted","Unknown"];return `<div class="col trow" style="gap:6px"><div class="row between"><div class="row nowrap" style="gap:10px;min-width:0"><span class="dot ${n.online?"on":"off"}"></span>${svg(devIcon(n),20)}<div style="min-width:0"><b class="ell" style="display:block">${esc(n.name)}</b><span class="xs muted">${esc(nodeState(n))} · Wake-on-LAN: <span class="${w[0]}">${w[1]}</span>${(n.nets||[])[0]?" · "+esc(n.nets[0].mac||""):""}</span></div></div>
   ${n.online?'<span class="pill good">Awake</span>':can("power.wake",n.id)?`<button class="btn sm pri" data-act="wake" data-arg="${esc(n.id)}">${svg("bolt",14)}Wake</button>`:""}</div>${wolWakeLine(n)}</div>`}).join("")}</div>`:""}${ns.some(n=>!n.self)?"":`<p class="small muted">No other devices yet.</p><button class="btn sm" data-act="go" data-arg="deploy" style="align-self:flex-start">Install on another device</button>`}</section>
  <section class="card"><h3>Devices without Action Tunnel</h3>${wd.length?wd.map(d=>`<div class="row between trow"><div><b>${esc(d.name)}</b><p class="xs muted mono">${esc(d.mac)} ${esc(d.ip||"")}${d.broadcast?" · broadcast "+esc(d.broadcast):""}</p><p class="xs muted">Without Action Tunnel, so it can't say what woke it.</p></div><span class="row nowrap" style="gap:4px">${can("power.wake",d.id)?`<button class="btn sm pri" data-act="wake" data-arg="${esc(d.id)}">${svg("bolt",14)}Wake</button>`:""}${can("devices.config")?`<button class="btn sm icon ghost danger" data-act="wakeDel" data-arg="${esc(d.id)}" aria-label="Remove ${esc(d.name)}" title="Remove">${svg("trash",14)}</button>`:""}</span></div>`).join(""):'<p class="small muted">A NAS, server or PC that does not run Action Tunnel can still be woken. Add it from the devices found on the network, or by its MAC address.</p>'+(can("devices.config")?`<button class="btn pri sm" data-act="wakeAdd" style="align-self:flex-start">${svg("plus",14)}Add device</button>`:"")}</section>`};
 draw();S.timers.push(setInterval(async()=>{if(!S.live)await refreshSite();if(S.view==="wol"&&!$("dialog[open]").open)draw()},10000))};
