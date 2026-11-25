"use strict";
// 0.5.0: Transfers button, About, Cloud, Deployment, VPN, Remote connections, PC backups,
// sending files to a phone, device version and update.

IC.vpn='<path d="M12 3l8 3v6c0 4.5-3.4 8.2-8 9-4.6-.8-8-4.5-8-9V6z"/><path d="M9 12h6M12 9v6"/>';
IC.deploy='<path d="M12 3v12M7 10l5 5 5-5"/><path d="M4 17v3h16v-3"/>';
IC.remote='<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4M9 10l2 2 4-4"/>';
IC.backup='<path d="M4 12a8 8 0 1 0 2.3-5.7M4 4v5h5"/><path d="M12 8v4l3 2"/>';
IC.share='<circle cx="6" cy="12" r="2.5"/><circle cx="18" cy="6" r="2.5"/><circle cx="18" cy="18" r="2.5"/><path d="M8.2 10.8l7.6-3.6M8.2 13.2l7.6 3.6"/>';
IC.android='<path d="M6 10a6 6 0 0 1 12 0v7a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1z"/><path d="M8 5L6.5 3M16 5l1.5-2M9.5 8.5h.01M14.5 8.5h.01M3.5 11v5M20.5 11v5"/>';

// ---------- Transfers button (shown only while something runs or is scheduled) ----------
S.activity={count:0,active:[],scheduled:[]};
async function pollActivity(){try{const r=await api("/api/activity");S.activity=r;const b=$("#actbtn"),nb=$("#navact");
 nb.classList.toggle("hide",!r.count);$("#navactn").textContent=r.count;nb.title=r.active.length?`${r.active.length} running, ${r.scheduled.length} scheduled`:`${r.scheduled.length} scheduled`;
 b.classList.toggle("hide",!r.count);b.innerHTML=`${svg("transfers",18)}<span class="small">${r.active.length?r.active.length+" running":r.scheduled.length+" scheduled"}</span>`;
 b.title=r.active.length?`${r.active.length} transfer${r.active.length===1?"":"s"} running`:`${r.scheduled.length} transfer${r.scheduled.length===1?"":"s"} scheduled`}catch(e){}}
ACT.activity=async()=>{const r=S.activity;
 await dialog({title:"Transfers",wide:true,cancel:"Close",extra:`<button class="btn" type="button" data-act="actAll">All transfers</button>`,body:
  `<h4 class="lbl">Running and queued</h4>${r.active.length?r.active.map(jobRow).join(""):'<p class="small muted">Nothing is running.</p>'}
   <h4 class="lbl" style="margin-top:12px">Scheduled (next 7 days)</h4>${r.scheduled.length?r.scheduled.map(s=>`<div class="li" style="padding:6px 0;border-top:1px solid var(--line)"><span>${s.backup?svg("backup",16):svg("transfers",16)} <b>${esc(s.name)}</b><br><span class="xs muted">${esc(s.jobs.join(", "))}</span></span><span class="small">${when(s.next)}</span></div>`).join(""):'<p class="small muted">Nothing scheduled.</p>'}`})};
ACT.actAll=()=>{$("#dlg").close();go("transfers")};

// ---------- About ----------
ACT.about=async()=>{const vs={};(S.site.nodes||[]).forEach(n=>{(vs[n.version||"?"]=vs[n.version||"?"]||[]).push(n.name)});
 let upd={};try{upd=await api("/api/update/check")}catch(e){}
 await dialog({title:"About Action Tunnel",cancel:"Close",extra:canAny("devices.config")?`<button class="btn" type="button" data-act="aboutUpd">Updates</button>`:"",body:`<div class="row nowrap" style="gap:12px">${MARK}<div><b>Action Tunnel ${esc(S.status&&S.status.version||(S.site.nodes.find(n=>n.self)||{}).version||"")}</b><p class="small muted">Power, monitoring, file transfer and VPN for your own PCs, NAS and phone.</p></div></div>
  <dl class="kv">${Object.entries(vs).map(([v,ns])=>`<dt>${esc(v)}</dt><dd>${esc(ns.join(", "))}</dd>`).join("")}${upd.latest?`<dt>Latest release</dt><dd>${esc(upd.latest)}${upd.available?' <span class="pill acc">update available</span>':""}</dd>`:""}${upd.github?`<dt>Releases from</dt><dd>${esc(upd.github)}</dd>`:""}<dt>Site</dt><dd>${esc(S.me.site)}</dd><dt>Signed in</dt><dd>${esc(S.me.user)}${S.me.master?" (master)":""}</dd></dl>
  <p class="xs muted">Apache License 2.0. Includes WireGuard-go (MIT), gVisor netstack (Apache 2.0), jsQR (Apache 2.0). Cloud storage uses rclone (MIT). VNC packages are offered from their publishers.</p>`})};
ACT.aboutUpd=()=>{$("#dlg").close();go("settings/updates")};

// ---------- Cloud ----------
const CLOUD_SIGNIN=[["drive","Google Drive"],["onedrive","Microsoft OneDrive"],["dropbox","Dropbox"],["box","Box"],["pcloud","pCloud"],["yandex","Yandex Disk"]];
function spaceBar(s){if(!s.total&&!s.free)return`<p class="xs muted">${s.error?esc(s.error):"Space: checking…"}</p>`;const used=s.total?s.total-s.free:s.used||0;
 return `${s.total?barHTML(100*used/s.total,100,101):""}<p class="xs muted">${bytes(s.free)} free${s.total?" of "+bytes(s.total):""}</p>`}
VIEWS.cloud=async V=>{const cl=(S.site.storage||[]).filter(s=>s.type==="cloud");const edit=canAny("nas.edit");
 V.innerHTML=head("Cloud","Your cloud accounts. They are sources and destinations in Files, with the space left.",edit?`<button class="btn pri" data-act="cloudAdd">${svg("plus",16)}Add an account</button>`:"")+
 `<div class="cols" id="cloudl">${cl.length?cl.map(s=>`<section class="card"><div class="row between nowrap"><div class="row nowrap grow">${svg("cloud",22)}<div class="grow"><b>${esc(s.name)}</b><p class="small muted">${esc((CLOUD_SIGNIN.find(p=>p[0]===(s.opts||{}).provider)||[0,(s.opts||{}).provider||"cloud"])[1])}${s.share?" / "+esc(s.share):""}</p></div></div>
  <div class="row nowrap"><button class="btn sm" data-act="cloudBrowse" data-arg="${s.id}">${svg("files",14)}Browse</button>${edit?`<button class="btn sm ghost icon" data-act="storEdit" data-arg="${s.id}" aria-label="Edit">${svg("edit",14)}</button><button class="btn sm ghost icon" data-act="storDel" data-arg="${s.id}" aria-label="Remove">${svg("trash",14)}</button>`:""}</div></div>
  <div id="cs-${s.id}">${spaceBar({})}</div></section>`).join(""):`<section class="card"><p class="empty">No cloud accounts yet.${edit?" Choose <b>Add an account</b> and sign in.":" Ask the master to add one."}</p></section>`}</div>`;
 for(const s of cl){api("/api/storage/about?id="+s.id).then(r=>{const el=$("#cs-"+s.id);el.innerHTML=spaceBar(r)}).catch(e=>{$("#cs-"+s.id).innerHTML=`<p class="xs crit">${esc(e.message)}</p>`})}};
ACT.cloudBrowse=a=>{F.panes[0].loc="s/"+a;go("files")};
ACT.cloudAdd=async()=>{const r=await dialog({title:"Add a cloud account",body:`<p class="small">Sign in with your account. The device you are connected to (${esc(nodeName(S.me.node))}) then reaches the service directly; your password is never stored.</p>`,
 fields:[{key:"provider",label:"Service",type:"select",value:"drive",options:CLOUD_SIGNIN.concat([["other","Another service (S3, B2, MEGA, Nextcloud…)"]])},{key:"name",label:"Name shown in Files",placeholder:"e.g. My Google Drive"},{key:"folder",label:"Only this folder (optional)",placeholder:"e.g. Backups"}],ok:"Sign in"});
 if(!r)return;if(r.provider==="other"){ACT.storEdit("",null,{type:"cloud",name:r.name,opts:{provider:"s3"},share:r.folder});return}
 cloudSignIn(r)};
async function cloudSignIn(v){let st;
 try{st=await api("/api/cloud/login","POST",{provider:v.provider,name:v.name,folder:v.folder})}
 catch(e){if(e.data&&e.data.needRclone){if(await confirmDo(`Cloud accounts need <b>rclone</b> (free, MIT licence) on ${esc(nodeName(S.me.node))}. Download and install it from rclone.org now?`,"Install rclone")){toast("Installing rclone…",20000);try{const x=await api("/api/rclone/install","POST",{});toast("Installed "+x.version);return cloudSignIn(v)}catch(e2){toast(e2.message,8000)}}return}toast(e.message,8000);return}
 const local=S.status&&S.status.local;window.open(st.url,"_blank","noopener");
 let done=false;const poll=setInterval(async()=>{try{const s=await api("/api/cloud/login?id="+st.id);if(s.state==="done"){done=true;clearInterval(poll);$("#dlg").close();toast(s.name+" added");await refreshSite();route()}else if(s.state==="error"){clearInterval(poll);const e=$("#derr");e.textContent=s.error;e.classList.remove("hide")}}catch(e){clearInterval(poll)}},1500);
 await dialog({title:"Sign in",ok:local?"":"Finish",body:`<p class="small">A sign-in page opened in a new tab. <a href="${esc(st.url)}" target="_blank" rel="noopener">Open it again</a>.</p>
  ${local?'<p class="small">After you sign in and allow access, this window closes by itself.</p>':`<p class="small">After you allow access, the tab ends on a page that cannot be shown (its address starts with <span class="mono">http://127.0.0.1:53682/</span>). <b>Copy that whole address</b> from the address bar and paste it here.</p>`}`,
  fields:local?[]:[{key:"url",label:"Address from the address bar",wide:true,required:true}],onOk:async x=>{await api("/api/cloud/login/answer","POST",{id:st.id,url:x.url});for(let i=0;i<20&&!done;i++)await new Promise(z=>setTimeout(z,700));if(!done)throw new Error("Still waiting for the service. Check the address and try again.")}});
 clearInterval(poll)}

// ---------- Deployment ----------
const DEPLOY_IC={windows:"pc",android:"android",linux:"pc",pi:"pi",nas:"nas"};
VIEWS.deploy=async V=>{V.innerHTML=head("Deployment","Install Action Tunnel on another device: download a package, or share a link with it.",`<button class="btn pri" data-act="deployOn">${svg("share",16)}Deploy On…</button>`)+`<div id="depl"><section class="card"><p class="empty"><span class="spin"></span> Loading the packages…</p></section></div>`;
 let r;try{r=await api("/api/deploy");S.deploy=r}catch(e){$("#depl").innerHTML=`<div class="banner crit">${esc(e.message)}</div>`;return}
 if(r.error){$("#depl").innerHTML=`<div class="banner warn"><div class="grow">${esc(r.error)}</div>${canAny("devices.config")?`<button class="btn sm" data-act="go" data-arg="settings/updates">Settings › Updates</button>`:""}</div>`;return}
 $("#depl").innerHTML=`<div class="cols">${r.items.map(it=>`<section class="card"><div class="row between nowrap"><div class="row nowrap grow">${svg(DEPLOY_IC[it.icon]||(it.type==="dir"?"folder":"file"),22)}<div class="grow"><b>${esc(it.label||it.name)}</b><p class="small muted">${it.type==="dir"?`${(it.files||[]).length} file${(it.files||[]).length===1?"":"s"} · `:""}${bytes(it.size)}</p></div></div>
  <div class="row nowrap"><button class="btn sm pri" data-act="deployGet" data-arg="${esc(it.file||it.path)}" title="${it.type==="dir"&&!it.single?"Downloads the folder as a zip":"Downloads the file"}">${svg("download",14)}${it.type==="dir"&&!it.single?"Zip":"Download"}</button><button class="btn sm ghost icon" data-act="deployShare" data-arg="${esc(it.package||it.file||it.path)}" data-name="${esc(it.label||it.name)}" aria-label="Share a link" title="Share a link">${svg("share",14)}</button></div></div>
  ${(it.files||[]).length>1?`<details class="fold"><summary class="small">Files ${svg("chev",14).replace("<svg",'<svg class="chev"')}</summary>${it.files.map(f=>`<div class="li small" style="padding:4px 0"><span class="mono">${esc(f.name)}</span><span class="row nowrap"><span class="muted">${f.type==="dir"?"folder":bytes(f.size)}</span><button class="btn sm ghost icon" data-act="deployGet" data-arg="${esc(f.path)}" aria-label="Download ${esc(f.name)}">${svg("download",14)}</button></span></div>`).join("")}</details>`:""}</section>`).join("")}</div>
  <p class="xs muted">From ${esc(r.source)} (${esc(r.ref)}). Packages are signed by the release key; Windows SmartScreen may warn until the installer is code-signed.</p>`};
ACT.deployGet=a=>{const l=document.createElement("a");l.href="/api/deploy/dl?path="+encodeURIComponent(a);l.download="";document.body.appendChild(l);l.click();l.remove();toast("Download started")};
ACT.deployShare=async(a,b)=>{const r=await api("/api/deploy/link?path="+encodeURIComponent(a));
 await dialog({title:"Share "+(b&&b.dataset.name||a),cancel:"Done",body:`<div class="row" style="align-items:flex-start;gap:16px">${r.qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${r.qr}"><img src="${r.qr}" width="160" height="160" alt="Download link QR code"></button>`:""}
  <div class="col grow" style="gap:6px"><p class="small">Open this link on the new device. It downloads without signing in, for 24 hours (until ${when(r.expires)}). Use the first address at home, the last one from outside.</p>${r.links.map((l,i)=>copyField(i===0?"Link":"Or",l.replace(/\?.*/,"?…"),l)).join("")}
  ${navigator.share?`<button class="btn sm" type="button" data-act="deployNative" data-arg="${esc(r.links[0])}">${svg("share",14)}Share…</button>`:""}</div></div>`})};
ACT.deployNative=a=>navigator.share({title:"Action Tunnel",url:a}).catch(()=>{});
ACT.deployOn=async()=>{let r=S.deploy;if(!r)try{r=S.deploy=await api("/api/deploy")}catch(e){toast(e.message);return}
 const it=(r.items||[]).filter(x=>x.label);
 await dialog({title:"Deploy On…",cancel:"Close",body:`<p class="small">Choose the device to install on. You get a link (and QR code) to open on it, valid for 24 hours.</p><div class="col" style="gap:8px">${it.map(x=>`<button class="btn" style="justify-content:flex-start;min-height:52px" type="button" data-act="deployShare" data-arg="${esc(x.package||x.file||x.path)}" data-name="${esc(x.label)}">${svg(DEPLOY_IC[x.icon]||"file",20)}<span class="grow" style="text-align:left">${esc(x.label)}</span>${svg("share",16)}</button>`).join("")||'<p class="small muted">No packages found.</p>'}</div>`})};

// ---------- VPN ----------
VIEWS.vpn=async V=>{V.innerHTML=head("VPN","Reach your home network from anywhere, through the device that holds the relay.")+`<div id="vpnv"><section class="card"><p class="empty">Loading…</p></section></div>`;
 let r;try{r=await api("/api/vpn")}catch(e){$("#vpnv").innerHTML=`<div class="banner crit">${esc(e.message)}</div>`;return}
 const mgr=can("users.manage","*");
 $("#vpnv").innerHTML=`${r.siteOff?'<div class="banner warn">The VPN is turned off for this site (Settings › Connection).</div>':!r.allowed?'<div class="banner warn">The VPN is turned off for your account. Ask the master.</div>':""}
 <div class="cols"><section class="card"><h3>How it works</h3><p class="small"><b>${esc(r.holderName||"The relay holder")}</b> runs a WireGuard VPN on UDP port ${r.port}. Sign in with your Action Tunnel account in the Android app (More › VPN) and switch it on: the app sets itself up. On a PC, add this device below and import the file into the free WireGuard app.</p>
 ${r.reachable?"":`<p class="small warn">${esc(r.holderName||"The relay holder")} has no internet name or public address yet, so the VPN works at home only. Set up Settings › Connection on it.</p>`}<p class="xs muted">The router forwards UDP ${r.port} to the relay holder by itself when UPnP is on; otherwise forward it by hand. ${r.error?`<span class="crit">${esc(r.error)}</span>`:""}</p></section>
 <section class="card"><div class="row between"><h3>Devices</h3>${r.allowed?`<button class="btn sm pri" data-act="vpnAdd">${svg("plus",14)}Add a PC or other device</button>`:""}</div>
 ${r.peers.length?r.peers.map(p=>`<div class="li" style="padding:8px 0;border-top:1px solid var(--line)"><span>${svg(/android|phone|\(/i.test(p.name)?"android":"pc",16)} <b>${esc(p.name)}</b>${mgr&&p.user!==S.me.user?` <span class="xs muted">${esc(p.user)}</span>`:""}<br><span class="xs muted mono">${esc(p.ip)}</span> <span class="xs ${p.handshake&&Date.now()/1000-p.handshake<180?"good":"muted"}">${p.handshake?"last connected "+ago(p.handshake):"not connected yet"}</span>${p.allowed?"":' <span class="pill warn xs">access off</span>'}</span><button class="btn sm ghost icon" data-act="vpnDel" data-arg="${p.id}" aria-label="Remove">${svg("trash",14)}</button></div>`).join(""):'<p class="small muted">No devices yet.</p>'}</section></div>`};
ACT.vpnAdd=async()=>{const v=await dialog({title:"Add a device to the VPN",fields:[{key:"name",label:"Name",required:true,placeholder:"e.g. Work laptop"},{key:"all",label:"Send all internet traffic through home",type:"check",value:false}],ok:"Create"});if(!v)return;
 const r=await api("/api/vpn/peer","POST",{name:v.name,all:v.all});const url=URL.createObjectURL(new Blob([r.conf],{type:"text/plain"}));
 await dialog({title:"VPN · "+v.name,cancel:"Done",wide:true,body:`<div class="row" style="align-items:flex-start;gap:16px"><button class="qrbtn" type="button" data-act="qrZoom" data-arg="${r.qr}"><img src="${r.qr}" width="200" height="200" alt="WireGuard QR code"></button>
  <div class="col grow" style="gap:8px"><p class="small">Install the free <b>WireGuard</b> app (wireguard.com/install), then <b>Import tunnel from file</b>, or scan the code with the WireGuard app on a phone.</p><a class="btn pri" download="${esc(v.name.replace(/[^\w-]+/g,"_"))}.conf" href="${url}" style="align-self:flex-start">${svg("download",16)}Download the file</a>
  <p class="xs warn">The file holds this device's private key: keep it to yourself. It is shown only now.</p><p class="xs muted">Address ${esc(r.address)} · server ${esc(r.holderName)} ${esc(r.endpoint)}. If the relay moves to another device, download a new file.</p></div></div>`});route()};
ACT.vpnDel=async a=>{if(await confirmDo("Remove this device from the VPN? It can no longer connect.","Remove",true)){await api("/api/vpn/peer?id="+a,"DELETE");route()}};

// ---------- Remote connections ----------
VIEWS.remote=async V=>{const ns=S.site.nodes.filter(n=>canRemote(n)&&can("remote.desktop",n.id));const webs=S.site.nodes.filter(n=>n.webUi);
 V.innerHTML=head("Remote connections","Open the desktop of a PC, or a device's own web page, through Action Tunnel.",`<button class="btn" data-act="vncGet">${svg("download",16)}Get VNC</button>`)+
 `<div class="hgrid" style="grid-template-columns:repeat(auto-fill,minmax(170px,1fr))">${ns.filter(n=>n.online&&n.os==="windows").map(n=>`<button class="htile act" data-act="rtcOpen" data-arg="${n.id}"><span class="lbl">${svg(devIcon(n),14)} ${esc(n.name)}</span><b style="font-size:16px">${svg("pc",16)} Screen</b><span class="xs muted">In this window · WebRTC, nothing to install</span></button>`).join("")}${ns.map(n=>`<button class="htile act" data-act="${n.online?"rdp":"wake"}" data-arg="${n.id}"><span class="lbl">${svg(devIcon(n),14)} ${esc(n.name)}</span><b style="font-size:16px">${n.online?svg("remote",16)+" Remote desktop":svg("bolt",16)+" Wake first"}</b><span class="xs muted">${n.online?"Windows Remote Desktop or VNC":"asleep · "+ago(n.lastSeen)}</span></button>`).join("")}
 ${webs.map(n=>`<a class="htile act" href="#" data-act="openWebUi" data-arg="${n.id}"><span class="lbl">${svg(devIcon(n),14)} ${esc(n.name)}</span><b style="font-size:16px">${svg("link",16)} ${isNas(n)?"DSM":"Web page"}</b><span class="xs muted">${esc(n.webUi)}</span></a>`).join("")}</div>
 ${!ns.length&&!webs.length?'<section class="card"><p class="empty">No device offers remote desktop yet. Turn it on in Settings › General on a PC.</p></section>':""}`};
ACT.vncGet=async()=>{const r=await api("/api/vnc/packages");const p=r.packages;const mine=/Android/i.test(navigator.userAgent)?"android":/Linux/i.test(navigator.userAgent)?"linux":"windows";
 const row=x=>x.url?`<a class="btn" style="justify-content:flex-start" href="${esc(x.url)}" ${x.kind==="download"?"download":'target="_blank" rel="noopener"'}>${svg(x.kind==="download"?"download":"link",16)}${esc(x.label)}</a>`:`<div class="col" style="gap:4px"><b class="small">${esc(x.label)}</b>${copyField("Command",x.cmd,x.cmd)}</div>`;
 await dialog({title:"VNC for your devices",cancel:"Close",wide:true,body:`<p class="small">A VNC server on the PC lets you see its desktop from any VNC viewer, inside Action Tunnel's connection (Remote connections › VNC). Windows Remote Desktop needs no extra software on Windows Pro.</p>
  ${[["windows","Windows (server)"],["linux","Linux and Raspberry Pi (server)"],["android","Android (viewer)"]].map(([k,t])=>`<h4 class="lbl">${t}${k===mine?' <span class="pill acc xs">this device</span>':""}</h4><div class="col" style="gap:6px">${p[k].map(row).join("")}</div>`).join("")}`});
 const first=p[mine].find(x=>x.kind==="download");if(first){const a=document.createElement("a");a.href=first.url;a.download="";document.body.appendChild(a);a.click();a.remove();toast("Download started: "+first.label)}};

// ---------- PC backups (a saved job and a schedule) ----------
ACT.backupNew=async()=>{const pcs=S.site.nodes.filter(n=>can("devices.config",n.id)&&!isNas(n));
 if(!pcs.length){toast("No PC you may configure");return}
 const roots=await api("/api/fs/roots");const dsts=[];roots.nodes.forEach(n=>n.folders.forEach(f=>dsts.push([`n/${n.id}/${f}`,`${n.name} / ${f}`])));roots.storage.filter(s=>s.rw).forEach(s=>dsts.push([`s/${s.id}`,s.name+(s.type==="cloud"?" (cloud)":"")]));
 if(!dsts.length){toast("Publish a folder on the target (Settings › Shared folders) or add storage first",7000);return}
 const first=await dialog({title:"Back up a PC",body:'<p class="small">Choose the PC and where its backup goes. Next, choose its folders.</p>',fields:[{key:"pc",label:"PC to back up",type:"select",value:pcs[0].id,options:pcs.map(n=>[n.id,n.name+(n.online?"":" (asleep)")])},{key:"dst",label:"Back up to",type:"select",value:dsts[0][0],options:dsts}],ok:"Next"});
 if(!first)return;const pc=nodeById(first.pc);let paths;try{paths=await api("/api/pcbackup/paths","GET",undefined,first.pc)}catch(e){toast(pc.name+": "+e.message,7000);return}
 await dialog({title:"Back up "+pc.name,wide:true,body:`<p class="small">Folders to back up. Each becomes a published folder on ${esc(pc.name)} named <i>Backup · …</i>, readable only by accounts that may use it.</p>
  <div class="chkgrid">${paths.paths.map((p,i)=>`<label class="chk"><input type="checkbox" data-bp="${esc(p.path)}" data-bl="${esc(p.label)}" ${/Documents|Desktop|Pictures|home folder/.test(p.label)?"checked":""}><span>${esc(p.label)}</span></label>`).join("")}</div>
  ${paths.published.length?`<h4 class="lbl">Already published</h4><div class="chkgrid">${paths.published.map(p=>`<label class="chk"><input type="checkbox" data-bf="${esc(p.name)}"><span>${esc(p.name)}</span></label>`).join("")}</div>`:""}`,
  fields:[{key:"when",label:"How often",type:"select",value:"daily",options:[["daily","Every day"],["weekly","Every Sunday"],["manual","Only when I start it"]]},{key:"time",label:"At",type:"time",value:"02:30"},
   {key:"mode",label:"Copy",type:"select",value:"sync",options:[["sync","New and changed files (deleted files are kept in the backup)"],["copy","Everything, each time"]]},{key:"sleep",label:"Put the PC back to sleep if it was woken",type:"check",value:true}],
  ok:"Create the backup",onOk:async(v,d)=>{const pick=[...d.querySelectorAll("[data-bp]")].filter(x=>x.checked),pub=[...d.querySelectorAll("[data-bf]")].filter(x=>x.checked).map(x=>x.dataset.bf);
   if(!pick.length&&!pub.length)throw new Error("Choose at least one folder");
   const names=[...pub];for(const x of pick){const nm=("Backup · "+x.dataset.bl.replace(/ › /g," ")).slice(0,40).replace(/[\/\\:]/g,"-");if(!names.includes(nm)){try{await api("/api/folders","POST",{name:nm,path:x.dataset.bp},first.pc)}catch(e){if(!/already published/.test(e.message))throw e}names.push(nm)}}
   await refreshSite();const dst=first.dst.replace(/\/$/,"");
   const job=await api("/api/savedjobs","POST",{name:"Backup: "+pc.name,src:names.map(n=>`n/${pc.id}/${n}`),dst:dst,mode:v.mode,conflict:"newer",verify:true,wake:true,sleepAfter:v.sleep});
   if(v.when!=="manual"){const [hh,mm]=(v.time||"02:30").split(":");await api("/api/schedules","POST",{name:"Backup: "+pc.name,enabled:true,exec:pc.id,when:{type:v.when==="weekly"?"weekly":"daily",time:`${hh}:${mm}`,days:v.when==="weekly"?[0]:[]},steps:[{type:"wake",node:pc.id},{type:"wait",node:pc.id,timeout:300},{type:"job",savedJob:job.id},{type:"waitjobs"}].concat(v.sleep?[{type:"power",node:pc.id,action:"sleep"}]:[])})}
   toast("Backup of "+pc.name+" created")}});
 go("transfers/backups")};
async function drawBackups(){const el=$("#jl");try{const [s,sc]=await Promise.all([api("/api/savedjobs"),canAny("sched.view")?api("/api/schedules"):Promise.resolve({schedules:[]})]);
 const b=s.jobs.filter(x=>/^Backup: /.test(x.spec.name));
 el.innerHTML=`<div class="row between"><h3>PC backups</h3><button class="btn sm pri" data-act="backupNew">${svg("plus",14)}Back up a PC</button></div>${b.length?b.map(x=>{const sch=sc.schedules.find(y=>y.sched.name===x.spec.name);
  return `<div class="row between" style="padding:8px 0;border-top:1px solid var(--line)"><div class="grow"><b>${svg("backup",16)} ${esc(x.spec.name.slice(8))}</b><p class="small muted">${esc((x.spec.src||[]).map(l=>l.split("/").slice(2).join("/").replace(/^Backup · /,"")).join(", "))} → ${esc(locLabel(x.spec.dst))}</p><p class="xs muted">${sch?esc(schedText(sch.sched.when))+" · next "+(sch.next>0?when(sch.next):"–")+" · last "+(sch.last?when(sch.last):"never"):"Started by hand"}</p></div><button class="btn sm" data-act="runsaved" data-arg="${x.id}">${svg("play",14)}Back up now</button><button class="btn sm ghost danger" data-act="delsaved" data-arg="${x.id}">Delete</button></div>`}).join(""):'<p class="small muted">No backups yet. A backup copies a PC\'s folders to a NAS, another PC or a cloud account, on a schedule, waking the PC first.</p>'}`}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`}}

// ---------- send to a phone ----------
ACT.sendPhone=async()=>{const P=F.panes[0].sel.size?F.panes[0]:F.panes[1];if(!P.sel.size){toast("Select files first");return}
 const phones=(F.roots.phones||[]);if(!phones.length){toast("No phone is paired with your account");return}
 const v=await dialog({title:"Send to a phone",body:`<p class="small">${P.sel.size} item(s) from ${esc(locLabel(P.loc))}. The phone downloads them into Downloads/Action Tunnel the next time the app is open.</p>`,fields:[{key:"device",label:"Phone",type:"select",value:phones[0].id,options:phones.map(p=>[p.id,p.name])}],ok:"Send"});
 if(!v)return;const r=await api("/api/inbox","POST",{device:v.device,items:[...P.sel].map(n=>joinLoc(P.loc,n))});toast("Sent to "+r.phone)};

// ---------- device version and update ----------
// asleep (0.6.3): wake it, install, and on Windows optionally put it back to sleep
async function wakeInstall(a,sleepAfter){const n=nodeById(a);toast("Waking "+n.name+" to update it…",6000);await api("/api/wake","POST",{id:a});
 const until=async(ms,f)=>{const t0=Date.now();while(Date.now()-t0<ms){await new Promise(r=>setTimeout(r,5000));await refreshSite();if(f(nodeById(a)))return true}return false};
 if(!await until(180000,m=>m&&m.online)){toast(n.name+" didn't wake up within 3 minutes.",8000);return}
 const u=await api("/api/update/check","GET",undefined,a);if(!u.available){toast(n.name+" is already up to date");return}
 const r=await api("/api/update/apply","POST",{},a);toast(r.message||"Installing",8000);
 if(sleepAfter){if(await until(300000,m=>m&&m.online&&m.version===(r.version||u.latest))){await new Promise(x=>setTimeout(x,5000));await api("/api/power","POST",{action:"sleep"},a);toast(n.name+" runs "+(r.version||u.latest)+" and is going back to sleep",8000)}else toast(n.name+" didn't come back on the new version within 5 minutes, so it was left awake.",8000)}}
ACT.devUpdate=async a=>{const n=nodeById(a);
 if(n&&!n.online&&S.site.latest){const win=/windows/i.test(n.os||""),ok=can("power.wake",a)&&can("devices.config",a);
  await dialog({title:"Update "+n.name,cancel:"Close",body:`<dl class="kv"><dt>Installed</dt><dd>${esc(n.version||"?")}</dd><dt>Latest</dt><dd>${esc(S.site.latest)}</dd></dl><div class="banner warn small"><span class="grow">${esc(n.name)} is asleep. Wake it to install the update${win?", and choose whether it goes back to sleep afterwards":""}.</span></div>`,
   extra:ok&&verNewer(S.site.latest,n.version)?`<button class="btn pri" type="button" id="wi1">Wake › Install</button>${win?`<button class="btn" type="button" id="wi2">Wake › Install › Sleep</button>`:""}`:"",
   init:d=>{const b1=d.querySelector("#wi1"),b2=d.querySelector("#wi2");if(b1)b1.onclick=e=>{e.preventDefault();d.close();wakeInstall(a,false).catch(x=>toast(x.message))};if(b2)b2.onclick=e=>{e.preventDefault();d.close();wakeInstall(a,true).catch(x=>toast(x.message))}}});return}
 let u;try{u=await api("/api/update/check","GET",undefined,a)}catch(e){toast(e.message);return}
 const cmd=n.os==="windows"?`Run ActionTunnel-Setup.exe on the PC (download it from Deployment)`:/synology/.test(n.os)?"Package Center › Manual Install › choose the .spk":n.arch==="arm64"||n.os==="raspberrypi"?`sudo apt install ./actiontunnel_${u.latest||"x.y.z"}_arm64.deb`:`sudo apt install ./actiontunnel_${u.latest||"x.y.z"}_amd64.deb`;
 const inst=u.installing||n.updating||"";
 await dialog({title:"Update "+n.name,cancel:"Close",ok:!inst&&u.available&&u.canApply&&can("devices.config",a)?"Update now":"",onOk:()=>{setTimeout(()=>followUpdate(a),50);return true},
  body:`${inst?`<div class="banner"><span class="grow">Installing <b>${esc(inst)}</b> on ${esc(n.name)} right now. It restarts by itself; nothing to do until it is back.</span></div>`:""}<dl class="kv"><dt>Installed</dt><dd>${esc(u.current)}</dd><dt>Latest</dt><dd>${esc(u.latest||"–")}${u.available?' <span class="pill acc">update available</span>':u.latest?' <span class="pill good">up to date</span>':""}</dd></dl>${u.error?`<p class="small crit">${esc(u.error)}</p>`:""}
  <p class="small"><b>Update command</b> (by hand on the device):</p>${copyField("Command",cmd,cmd)}<p class="xs muted">Or press Update now: the device downloads the signed release and restarts.</p>`})};
