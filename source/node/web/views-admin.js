"use strict";
// Admin: users, devices, storage, schedules, alerts, audit

const canVouch=()=>S.me.master||canAny("users.manage")||canAny("devices.pair");
VIEWS.admin=V=>{const all=[["users","Users",null,canAny("users.manage")||canAny("users.approve")||canVouch()],["devices","Devices",null,canAny("devices.pair")||canAny("devices.config")],["storage","Storage",null,canAny("nas.edit")],
 ["schedules","Schedules",null,canAny("sched.view")],["alerts","Alert rules",null,canAny("sched.view")],["audit","Audit log",null,canAny("logs.audit")]].filter(t=>t[3]);
 const t=S.sub&&all.some(x=>x[0]===S.sub)?S.sub:(all[0]||[""])[0];
 V.innerHTML=head("Admin","Users, devices, storage, schedules, alerts and the audit log")+tabs(all,t)+`<div id="av" class="col" style="gap:16px"><p class="empty">Loading…</p></div>`;
 const f={users:adminUsers,devices:adminDevices,storage:adminStorage,schedules:adminSchedules,alerts:adminAlerts,audit:adminAudit}[t];if(f)f($("#av"))};

// ---------- users ----------
async function adminUsers(el){let r;try{r=await api("/api/users")}catch(e){if(!canVouch())throw e;r={users:[]}}S.users=r;const pend=r.users.filter(u=>u.status==="pending");
 const scope=u=>{if(u.master)return"All devices";const ns=new Set();Object.values(u.perms||{}).forEach(l=>l.forEach(x=>ns.add(x)));return ns.has("*")?"All devices":[...ns].map(nodeName).join(", ")||"Nothing"};
 el.innerHTML=(r.resets||[]).map(x=>`<div class="banner"><div class="grow"><b>Password reset request.</b> ${esc(x.user)} asked for a new password ${x.from?"from "+esc(x.from):""} ${ago(x.created)}.${x.note?` “${esc(x.note)}”`:""} Approve only once you know it was them.</div>${can("users.manage")?`<button class="btn pri sm" data-act="resetApprove" data-arg="${esc(x.user)}">Approve</button><button class="btn sm" data-act="resetDecline" data-arg="${esc(x.user)}">Decline</button>`:""}</div>`).join("")+pend.map(u=>`<div class="banner"><div class="grow"><b>Account request.</b> ${esc(u.name)} asked for an account ${u.requested?"from "+esc(u.requested):""} ${ago(u.created)}.${u.note?` “${esc(u.note)}”`:""}</div>${can("users.approve")?`<button class="btn pri sm" data-act="userApprove" data-arg="${esc(u.name)}">Review and approve</button><button class="btn sm" data-act="userDecline" data-arg="${esc(u.name)}">Decline</button>`:""}</div>`).join("")+
 `<section class="card"><div class="row between"><h3>Users</h3>${can("users.manage")?`<button class="btn" data-act="userEdit">${svg("plus",16)}Add user</button>`:""}</div><div class="scroll"><table><thead><tr><th>User</th><th>Role</th><th>Scope</th><th>Two-factor</th><th>Status</th><th></th></tr></thead><tbody>
 ${r.users.filter(u=>u.status!=="pending").map(u=>`<tr><td><div class="row nowrap" style="gap:8px">${avatarHTML(u.name,u.avatar,28)}<b>${esc(u.name)}</b></div></td><td>${u.master?"Master":esc(roleName(u.role))}</td><td class="small">${esc(scope(u))}</td><td>${u.totp?'<span class="good">On</span>':"Off"}</td><td>${u.status==="active"?"Active":'<span class="warn">Disabled</span>'}</td>
 <td class="r nowrap"><div class="row nowrap" style="gap:4px;justify-content:flex-end">${canVouch()&&u.status==="active"&&(!u.master||S.me.master)?`<button class="btn sm ghost icon" data-act="sqMake" data-arg="${esc(u.name)}" title="Make a sign-in code (QR code) for ${esc(u.name)}" aria-label="Sign-in code (QR code) for ${esc(u.name)}">${svg("qr",16)}</button>`:""}${u.master?'<span class="muted small">Owner</span>':can("users.manage")?`<button class="btn sm" data-act="userEdit" data-arg="${esc(u.name)}">Edit</button>`:""}</div></td></tr>`).join("")}</tbody></table></div>
 <p class="small muted">Roles: Viewer (look only), Member (files, chat, voice, Watch Together, wake, own backups), Power User (adds remote desktop, power and running things), Admin (everything except what only the master may do). More permissions can be added to any account.</p></section>`;
 if(canVouch())sqCard(el)}

// ---------- sign-in QR codes (0.7.4) ----------
// A code for one account that signs in on any device's sign-in screen (camera, picture or
// link), until it expires or is revoked here. Made by the master, user managers and anyone
// allowed to pair devices.
// 0.8.5: two settings. "QR code works for" is how long it can be scanned; "Sign-ins last" is
// how long each sign-in made with it lasts, counted from the scan, before it is signed out.
// Both run from 10 minutes to 30 days, 30 minutes by default; sign-ins can also last forever.
const SQ_SCAN=[["m10","10 minutes"],["m30","30 minutes"],["m60","1 hour"],["m240","4 hours"],["m480","8 hours"],["m1440","1 day"],["m10080","1 week"],["m43200","30 days"]];
const SQ_LOGIN=[["10","10 minutes"],["30","30 minutes"],["60","1 hour"],["480","8 hours"],["1440","1 day"],["10080","1 week"],["43200","30 days"],["-1","Forever"]];
const sqLen=sec=>{if(!sec)return"Until the code expires";if(sec<0)return"Forever";const m=sec/60,o=SQ_LOGIN.find(x=>+x[0]===m);return o?o[1]:m%1440===0?m/1440+" days":m%60===0?m/60+" hours":m+" minutes"};
const sqWhen=t=>t-Date.now()/1000<172800?new Date(t*1000).toLocaleString():day(t);
async function sqCard(el){const box=document.createElement("section");box.className="card";box.id="sqcard";el.appendChild(box);
 let l=[];try{l=(await api("/api/signinqr")).codes}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 l.sort((a,b)=>b.created-a.created);
 box.innerHTML=`<div class="row between"><div><h3>Sign-in QR codes</h3><p class="small muted">Shown to the camera on any device's sign-in screen, a code signs in as its account. It can be scanned until it expires. Each sign-in made with it lasts its set length, then that device is signed out. Revoking a code signs out every device that used it. Treat it like a password.</p></div><button class="btn" data-act="sqMake">${svg("qr",16)}New code</button></div>
  ${l.length?`<div class="scroll"><table><thead><tr><th>Account</th><th>Label</th><th>Made by</th><th>Can be scanned until</th><th>Sign-ins last</th><th>Uses</th><th></th></tr></thead><tbody>${l.map(c=>`<tr><td><b>${esc(c.user)}</b></td><td class="small">${esc(c.label||"–")}</td><td class="small">${esc(c.by)} · ${ago(c.created)}</td><td class="small ${c.expired?"crit":""}">${c.uses&&c.used>=c.uses?"Used up":c.expired?"Expired":sqWhen(c.exp)}</td><td class="small">${esc(sqLen(c.login))}</td><td class="small">${c.uses?`${c.used||0} of ${c.uses}`:`${c.used?c.used+" · ":""}No limit`}</td><td class="r"><button class="btn sm ghost danger" data-act="sqDel" data-arg="${esc(c.id)}">${c.expired&&(!c.login||c.login>0&&c.exp+c.login<Date.now()/1000)?"Remove":"Revoke"}</button></td></tr>`).join("")}</tbody></table></div>`:'<p class="small muted">No codes yet.</p>'}`}
ACT.sqMake=async a=>{const users=((S.users||{}).users||[]).filter(u=>u.status==="active"&&(!u.master||S.me.master)).map(u=>u.name);
 const r=await dialog({title:"New sign-in code (QR code)",ok:"Make the code",body:'<p class="small">The code signs in as the account below on any device of the cluster. Changing settings or saving schedules still asks for that account\'s password once.</p>',
  fields:[users.length?{key:"user",label:"Account",type:"select",value:a||users[0],options:users.map(u=>[u,u])}:{key:"user",label:"Account",value:a||"",required:true},
   {key:"label",label:"Label (optional, e.g. kitchen tablet)",value:""},{type:"html",html:'<span style="flex-basis:100%;height:0"></span>'},
   // 0.9.2: "QR code works for" and "Sign-ins last" side by side; sign-ins stay until the code is
   // revoked and the code can be scanned once, unless changed here
   {key:"days",label:"Works for (QR code)",type:"select",value:"m30",options:SQ_SCAN},
   {key:"login",label:"Sign-ins last",type:"select",value:"-1",options:SQ_LOGIN},
   {type:"html",html:'<p class="xs muted" style="flex-basis:100%;margin:0">“Works for” is how long the code can be scanned; after that it signs nobody in. “Sign-ins last” counts from the scan: at the end the device is signed out and needs a new code or the password. Forever (the default): signed in until the code is revoked.</p>'},
   {key:"uses",label:"Number of uses",type:"number",value:"1",min:0,placeholder:"No limit",wide:true,help:"How many times the code can be scanned (1 unless changed). Once used up, further scans are refused. Empty or 0: no limit."}],
  onOk:async v=>await api("/api/signinqr","POST",{minutes:+v.days.slice(1),user:v.user,label:v.label,loginMinutes:+v.login,uses:Math.max(0,parseInt(v.uses)||0)})});
 if(!r)return;
 await dialog({title:"Sign-in code for "+(r.user||""),cancel:"Done",wide:true,body:sqResultHTML(r),init:d=>sqResultInit(d,r)});
 if(S.view==="admin")route()};
// sqResultHTML (0.8.9: shared with Deployment › QR codes): a code just made, with its links
// and a Print button (sqResultInit wires it)
function sqResultHTML(r){const q=esc(safeUrl(r.qr));return `<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap"><button class="qrbtn" type="button" data-act="qrZoom" data-arg="${q}" title="Enlarge"><img src="${q}" width="220" height="220" alt="Sign-in QR code"></button>
  <div class="col grow" style="gap:8px;min-width:220px"><p class="small">On the sign-in screen of any Action Tunnel device, press <b>Sign in (QR code)</b> and show this code to the camera, or open a picture of it. It signs in as <b>${esc(r.user||"")}</b> and can be scanned until <b>${sqWhen(r.exp)}</b>. ${r.uses?`It can be scanned <b>${esc(r.uses)}</b> time${r.uses>1?"s":""}. `:""}${r.login>0?`Each sign-in lasts <b>${esc(sqLen(r.login))}</b> from the scan; then that device is signed out.`:r.login<0?"Sign-ins made with it last until it is revoked.":""} Revoking it under Admin › Users signs out every device that used it.</p>
  ${(r.links||[]).slice(0,2).map((x,i)=>copyField(i?"Or":"Link",x,x)).join("")}<div class="row"><button class="btn sm pri" type="button" data-act="qrZoom" data-arg="${q}">Enlarge</button><button class="btn sm" type="button" data-sqprint>${svg("download",14)}Print</button></div></div></div>`}
function sqResultInit(d,r){const b=d.querySelector("[data-sqprint]");if(b)b.onclick=()=>{const w=window.open("","_blank","width=480,height=640");if(!w)return;w.opener=null;w.document.write(`<title>Sign-in code</title><body style="font-family:sans-serif;text-align:center;padding:24px"><h2>Action Tunnel sign-in</h2><p>${esc(r.user||"")}</p><img src="${esc(safeUrl(r.qr))}" style="width:320px;height:320px;image-rendering:pixelated"><p>Scan before ${esc(day(r.exp))}${r.login>0?` · signs in for ${esc(sqLen(r.login))}`:""}${r.uses?` · ${esc(r.uses)} use${r.uses>1?"s":""}`:""}</p></body>`);w.document.close();w.focus();w.print()}}
ACT.sqDel=async a=>{if(!await confirmDo("Revoke this sign-in code? Every browser and phone signed in with it is signed out at once.","Revoke",true))return;await api("/api/signinqr?id="+encodeURIComponent(a),"DELETE");route()};
// Roles: a role is the baseline an account gets; its permissions stay ticked, and single
// ones can be added on top. "Custom" has no baseline.
const ROLE_NAMES={viewer:"Viewer",member:"Member",power:"Power User",admin:"Admin",custom:"Custom",operator:"Custom"};
const roleName=r=>ROLE_NAMES[r]||cap(r||"custom");
// accounts from before roles keep what they have until a role is picked (admins stay admins)
const startRole=u=>u.role==="admin"?"admin":u.roles2&&ROLE_NAMES[u.role]?u.role:"custom";
function permEditor(u){const groups={};permDefs().forEach(p=>(groups[p.Group]=groups[p.Group]||[]).push(p));const nodes=S.site.nodes;
 // a permission that is per device can be "Chosen devices"; waking also covers devices without the app
 const list=k=>(u.perms||{})[k]||[];
 const val=k=>{const l=list(k);if(!l.length)return"";return l.includes("*")?"*":"some"};
 const targets=k=>nodes.map(n=>[n.id,n.name]).concat(k==="power.wake"?(S.site.wakeDevices||[]).map(d=>[d.id,d.name+" (wake only)"]):[]);
 const roles=[["viewer","Viewer (look only)"],["member","Member"],["power","Power User"]].concat(S.me.master||u.role==="admin"?[["admin","Admin"]]:[]).concat([["custom","Custom"]]);
 return `<div class="col" style="gap:4px">${fieldHTML({key:"role",label:"Role",type:"select",value:startRole(u),options:roles})}<p class="xs muted">What the role includes is locked on, but can be limited to chosen devices. Turn on anything else this account needs.</p></div>
 <div class="perm-grid" id="perms">${Object.entries(groups).map(([g,ps])=>`<h4>${esc(g)}</h4>`+ps.map(p=>{const v=val(p.Key),some=perDevice(p.Key);return `<span>${esc(p.Label)}</span><select data-perm="${esc(p.Key)}" style="width:auto;min-height:34px"><option value="">Off</option><option value="*" ${v==="*"||v&&!some?"selected":""}>All devices</option>${some?`<option value="some" ${v==="some"?"selected":""}>Chosen devices…</option>`:""}</select>${some?`<div class="permdevs hide" data-devs="${esc(p.Key)}">${targets(p.Key).map(([id,name])=>`<label class="chk"><input type="checkbox" value="${esc(id)}" ${v==="some"&&list(p.Key).includes(id)?"checked":""}><span>${esc(name)}</span></label>`).join("")}</div>`:""}`}).join("")).join("")}</div>
 <h4 class="small muted" style="margin-top:10px">Folders this user may open</h4><div class="col" id="ufolders">${folderChecks(u)}</div>
 <h4 class="small muted" style="margin-top:10px">Storage connections</h4><div class="perm-grid" id="ustore">${(S.site.storage||[]).map(s=>`<span>${esc(s.name)} <span class="muted xs">${esc(s.type)}</span></span><select data-store="${esc(s.id)}" style="width:auto;min-height:34px"><option value="">No access</option><option value="r" ${(u.storage||{})[s.id]==="r"||(u.storage||{})["*"]==="r"?"selected":""}>Read</option><option value="rw" ${(u.storage||{})[s.id]==="rw"||(u.storage||{})["*"]==="rw"?"selected":""}>Read and write</option></select>`).join("")||'<span class="small muted">No storage connections yet.</span>'}</div>`}
function permDefs(){return (S.users&&S.users.permDefs)||S.site.permDefs||[]}
function folderChecks(u){const list=u.folders||[],all=list.includes("*"),ro=(u.perms||{})["folders.ro"]||[];let h=`<label class="chk"><input type="checkbox" data-folder="*" ${all?"checked":""}><span>All published folders</span></label>`;
 S.site.nodes.forEach(n=>(n.folders||[]).forEach(f=>{const k=n.id+":"+f;h+=`<div class="row nowrap" style="margin-left:24px;gap:12px"><label class="chk grow"><input type="checkbox" data-folder="${esc(k)}" ${all||list.includes(k)?"checked":""}><span>${esc(n.name)} / ${esc(f)}</span></label><label class="chk"><input type="checkbox" data-ro="${esc(k)}" ${ro.includes(k)?"checked":""}><span class="xs muted">View only</span></label></div>`}));return h}
function readPermEditor(d){const perms={};d.querySelectorAll("[data-perm]").forEach(s=>{const k=s.dataset.perm,v=s.value;if(!v)return;
  if(v!=="some"){perms[k]=[v];return}
  const ids=[...d.querySelectorAll(`[data-devs="${k}"] input:checked`)].map(x=>x.value);
  if(!ids.length)throw new Error("Choose at least one device for “"+((permDefs().find(p=>p.Key===k)||{}).Label||k)+"”.");perms[k]=ids});
 const fAll=d.querySelector('[data-folder="*"]').checked;const folders=fAll?["*"]:[...d.querySelectorAll("[data-folder]")].filter(x=>x.checked&&x.dataset.folder!=="*").map(x=>x.dataset.folder);
 const ro=[...d.querySelectorAll("[data-ro]")].filter(x=>x.checked).map(x=>x.dataset.ro);if(ro.length)perms["folders.ro"]=ro;
 const storage={};d.querySelectorAll("[data-store]").forEach(s=>{if(s.value)storage[s.dataset.store]=s.value});return {perms,folders,storage,role:d.querySelector("[name=role]").value,roles2:true}}
const perDevice=k=>/^(files|metrics|procs|services|power|remote)\./.test(k); // as userroles.go
// picking a role starts over from its baseline; opening an account only locks what the role includes
function bindRole(d){const showDevs=s=>{const box=d.querySelector(`[data-devs="${s.dataset.perm}"]`);if(box)box.classList.toggle("hide",s.value!=="some")};const sel=d.querySelector("[name=role]"),vpn=d.querySelector("[name=vpn]");
 const apply=reset=>{const base=(S.users.roles||{})[sel.value]||[];d.querySelectorAll("[data-perm]").forEach(s=>{const k=s.dataset.perm,has=base.includes(k),some=perDevice(k);
   // what the role includes is locked on; a per-device one can still be limited to chosen devices
   if(has&&(reset||s.value!=="some"))s.value="*";else if(!has&&reset&&sel.value!=="custom")s.value="";
   s.querySelector('[value=""]').disabled=has;s.disabled=has&&!some;showDevs(s)});
  if(reset&&sel.value!=="custom"){const all=d.querySelector('[data-folder="*"]');if(sel.value==="admin")d.querySelectorAll("[data-folder]").forEach(x=>x.checked=true);else if(all.checked)d.querySelectorAll("[data-folder]").forEach(x=>x.checked=false);if(vpn)vpn.checked=sel.value!=="viewer"}};
 d.querySelectorAll("[data-perm]").forEach(s=>s.addEventListener("change",()=>showDevs(s)));
 sel.onchange=()=>apply(true);apply(false)}
// a new account starts as a Member with no folders picked
const newAccount=()=>{const u={role:"member",roles2:true,perms:{},folders:[],storage:{},status:"active"};((S.users.roles||{}).member||[]).forEach(p=>u.perms[p]=["*"]);return u};
ACT.userApprove=async a=>{const u=S.users.users.find(x=>x.name===a);const tmp=newAccount();
 await dialog({title:"Approve "+a,wide:true,fields:[{key:"vpn",label:"May use the VPN",type:"check",value:true}],body:`<p class="small">${esc(a)} asked ${ago(u.created)}${u.requested?" from "+esc(u.requested):""}. Choose what this account may do; it can sign in as soon as this syncs.</p>`+permEditor(tmp),ok:"Approve",init:bindRole,
 onOk:async(v,d)=>{await api("/api/users/approve","POST",Object.assign({name:a,vpn:v.vpn},readPermEditor(d)));toast(a+" approved");route()}})};
ACT.userDecline=async a=>{if(await confirmDo(`Decline the account request from <b>${esc(a)}</b>?`,"Decline",true)){await api("/api/users/decline","POST",{name:a});route()}};
ACT.userEdit=async a=>{const u=a?S.users.users.find(x=>x.name===a):newAccount();
 await dialog({title:a?"Edit "+a:"Add user",wide:true,fields:(a?[]:[{key:"name",label:"User name",required:true}]).concat([{key:"password",label:a?"New password (leave empty to keep)":"Password (10 characters or more)",type:"password"},{key:"status",label:"Status",type:"select",value:u.status,options:[["active","Active"],["disabled","Disabled"]]},{key:"vpn",label:"May use the VPN",type:"check",value:u.vpn!==false}]),
 body:"",extra:a?`<button class="btn danger" type="button" id="udel">Delete user</button>`:"",init:d=>{d.querySelector("#derr").insertAdjacentHTML("beforebegin",permEditor(u));bindRole(d);const x=d.querySelector("#udel");if(x)x.onclick=async()=>{if(await confirmDo(`Delete <b>${esc(a)}</b>? Their sessions end immediately on every device.`,"Delete",true)){await api("/api/users?name="+encodeURIComponent(a),"DELETE");route()}}},
 ok:"Save",onOk:async(v,d)=>{const p=readPermEditor(d);await api("/api/users","POST",Object.assign({name:a||v.name,password:v.password,status:v.status,vpn:v.vpn,new:!a},p));toast("Saved");route()}})};

// ---------- devices ----------
async function adminDevices(el){await refreshSite();const s=S.site;
 el.innerHTML=`<section class="card"><div class="row between"><h3>Cluster Nodes <span class="xs muted">(PCs, NAS and agents)</span></h3><div class="row">${can("devices.pair")?`<button class="btn" data-act="addNode">${svg("pc",16)}Add a PC or agent</button><button class="btn pri" data-act="pairPhone">${svg("phone",16)}Pair a phone</button>`:""}</div></div>
 ${(s.unpaired||[]).map(u=>`<div class="banner"><span class="grow">Found <b>${esc(u.name)}</b> (${esc(u.ip)}) running Action Tunnel, not in this cluster.</span><button class="btn sm pri" data-act="adopt" data-arg="${esc(u.id)}" data-name="${esc(u.name)}">Add to cluster</button></div>`).join("")}
 <div class="scroll ndev"><table><thead><tr><th>Device</th><th>Kind</th><th>System</th><th>Version</th><th>State</th><th>Programs</th><th>Wake-on-LAN</th><th></th></tr></thead><tbody>
 ${s.nodes.map(n=>`<tr><td><b>${esc(n.name)}</b>${n.self?' <span class="pill">This device</span>':""}${n.relay?' <span class="pill acc">Cluster Master</span>':""}<div class="xs muted">${(n.nets||[]).map(x=>esc(x.ip+" · "+x.mac)).join("<br>")}</div></td><td>${n.kind==="agent"?"Agent":"Node"}</td><td>${esc(n.os)}</td><td>${esc(n.version)}</td>
 <td>${n.online?'<span class="good">Online</span>':`<span class="warn">${esc(offLabel(n))}</span> <span class="xs muted">${ago(n.lastSeen)}</span>`}</td><td class="small" data-adep="${esc(n.id)}">${n.online?(depBadge(n.id)||`<button class="btn sm ghost" type="button" data-act="depsOpen" data-arg="${esc(n.id)}">Check…</button>`):"—"}</td><td class="small">${esc({ready:"Ready","sleep-only":"From sleep only","not-ready":"Not ready"}[n.wake]||"Unknown")}</td>
 <td class="r nowrap">${!n.self?`<button class="btn sm ghost" data-act="nodeDiag" data-arg="${esc(n.id)}" title="Try every address of ${esc(n.name)} and explain what fails">Check connection</button>`:""}${!n.self&&can("net.diag")?`<button class="btn sm ghost" data-act="nodeDiagSite" data-arg="${esc(n.id)}" title="Ask every online device to try ${esc(n.name)} and find where the way in breaks">Full diagnosis</button>`:""}${!n.self&&can("devices.pair")?`<button class="btn sm ghost danger" data-act="nodeRemove" data-arg="${esc(n.id)}">Remove</button>`:""}</td></tr>`).join("")}</tbody></table></div>${can("users.manage")?`<div class="row" style="margin-top:10px"><button class="btn sm ghost" data-act="diagBundle" title="Download a redacted diagnostics file (no keys or passwords) to share for support. Recorded in the audit log.">${svg("download",16)}Download diagnostics</button></div>`:""}</section>
 ${(s.knocks||[]).length?`<section class="card"><h3>Removed or revoked, still trying to connect</h3>${s.knocks.map(k=>`<div class="row between trow"><div><b>${esc(k.name||"A removed device")}</b> <span class="pill">${k.revoked?"Revoked":"Removed"}</span><p class="small muted">${k.version?"Version "+esc(k.version):"An older version"} · ${esc(k.ip)} · last tried ${ago(k.last)} · ${k.count} attempts</p></div></div>`).join("")}<p class="xs muted">They get nothing from the cluster. A device on an older version may show no warning: update it, then ask to rejoin from its screen.</p></section>`:""}
 <section class="card"><div class="row between"><h3>Phones</h3>${s.devices.some(d=>d.staleOf)&&can("devices.pair")?`<button class="btn sm" data-act="devPrune">Remove old copies (${s.devices.filter(d=>d.staleOf).length})</button>`:""}</div>${s.devices.filter(d=>d.kind==="android").map(d=>`<div class="row between trow"><div class="row nowrap"><span class="acc">${svg("android",22)}</span><div><b>${esc(d.name)}</b>${d.staleOf?` <span class="pill warn xs" title="Left behind when the app was installed again">Old copy</span>`:""}<p class="small muted">Paired by ${esc(d.owner)} ${ago(d.created)}</p></div></div><button class="btn sm ghost danger" data-act="devRevoke" data-arg="${esc(d.id)}">Revoke</button></div>`).join("")||'<p class="small muted">No phones paired yet.</p>'}</section>
 <section class="card"><h3>Browsers signed in on this device</h3>${(s.webSessions||[]).map(w=>`<div class="row between trow"><div><b>${esc(w.user)}</b>${w.current?' <span class="pill">This browser</span>':""}<p class="small muted">${esc(w.ip)} · ${esc((w.agent||"").slice(0,70))} · expires ${day(w.expires)}</p></div>${w.current?"":`<button class="btn sm ghost danger" data-act="sessRevoke" data-arg="${esc(w.id)}">Sign out</button>`}</div>`).join("")||'<p class="small muted">None</p>'}</section>
 <section class="card"><div class="row between"><h3>Devices without the app (wake only)</h3>${can("devices.config")?`<button class="btn sm" data-act="wakeAdd">${svg("plus",16)}Add device</button>`:""}</div>${(s.wakeDevices||[]).map(d=>`<div class="row between trow"><div><b>${esc(d.name)}</b><p class="small muted">${esc(d.mac)} ${esc(d.ip||"")} ${d.broadcast?"· broadcast "+esc(d.broadcast):""}</p></div><button class="btn sm ghost danger" data-act="wakeDel" data-arg="${esc(d.id)}">Remove</button></div>`).join("")||'<p class="small muted">A NAS, server or PC that does not run Action Tunnel can still be woken. Add its MAC address here.</p>'}</section>`;
 depsWarm(s.nodes,()=>{s.nodes.forEach(n=>{const c=el.querySelector(`[data-adep="${CSS.escape(n.id)}"]`);if(c&&n.online)c.innerHTML=depBadge(n.id)||c.innerHTML})})}
ACT.addNode=async()=>{let q={};try{q=await api("/api/site/joinqr")}catch(e){}
 await dialog({title:"Add a PC or agent",wide:true,body:`${q.png?`<div class="row" style="align-items:flex-start;gap:16px"><button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(q.png))}" title="Enlarge"><img src="${esc(safeUrl(q.png))}" width="180" height="180" alt="Join QR code"></button>
  <div class="col grow" style="gap:6px;flex-basis:220px"><b>Join (QR code)</b><p class="small">Install Action Tunnel on the new PC, NAS or Pi and open it. On its setup screen choose <b>Join (QR code)</b>, then scan this code with its camera, or open a photo or screenshot of it. It then signs in with your account.</p><p class="xs muted">The code holds this cluster's addresses and certificate, no password.</p></div></div><hr>`:""}
  <p class="small"><b>Or add it from here.</b> Install Action Tunnel on the new device and start it. It shows an 8-digit setup code. Enter its address and that code. Devices on this network are listed on this page automatically.</p>`,
 fields:[{key:"address",label:"Address (IP or name, optional :port)",required:true},{key:"code",label:"Setup code",required:true}],ok:"Add",onOk:async v=>{const r=await api("/api/nodes/adopt","POST",v);toast(r.name+" joined the cluster");setTimeout(route,2500)}})};
ACT.nodeRemove=async a=>{const n=nodeById(a)||{},next=n.relay?(S.site.nodes.find(x=>x.id!==a&&x.online&&x.kind==="agent")||S.site.nodes.find(x=>x.id!==a&&x.online)):null;
 if(await confirmDo(`Remove <b>${esc(nodeName(a))}</b> from the cluster? It leaves the cluster when it next syncs and shows a new setup code.`+(n.relay?`<p class="small" style="margin-top:8px"><b>It is the Cluster Master.</b> ${next?`${esc(next.name)} takes over the relay`:"The next device to come online takes over the relay"}, and everyone signed in is warned. Phones away from home reconnect by themselves; a port forwarded by hand on the router must be pointed at the new holder.</p>`:""),"Remove",true)){await api("/api/nodes/remove","POST",{id:a});route()}};
// "Why can't I reach it?": tried from the device this page is connected to, which is where the
// person's commands start. Port numbers are left out of what is shown.
const whyBtn=n=>`<button class="btn sm" type="button" data-act="whyNot" data-arg="${esc(n.id)}">Why can't I reach it?</button>`;
const noPort=s=>String(s||"").replace(/\[([0-9a-f:]+)\]:\d+/gi,"$1").replace(/([\w-]+\.[\w.-]+):\d+/g,"$1").replace(/ on (?:TCP |UDP )?port \d+/gi,"").replace(/\bport \d+/gi,"its port").replace(/\b(TCP|UDP) \d+(?![\d.])/g,"$1").replace(/ \(e\.g\. \d{4,5}\)/g,"");
ACT.whyNot=async id=>{const n=nodeById(id)||{name:"the device"};const via=(S.site.nodes.find(x=>x.self)||{}).name||"this device";
 dialog({title:"Why can't I reach "+n.name+"?",cancel:"Close",wide:true,body:`<div id="why"><p class="small muted"><span class="spin"></span> Trying each way to ${esc(n.name)} from ${esc(via)}…</p></div>`,
  extra:can("net.diag")?`<button class="btn" type="button" data-act="nodeDiagSite" data-arg="${esc(id)}">Try from every device</button>`:"",init:async d=>{
  const el=d.querySelector("#why");let r;try{r=await api("/api/diag/node?id="+encodeURIComponent(id))}catch(e){el.innerHTML=`<div class="banner crit small"><span class="grow">This page could not ask ${esc(via)}: ${esc(e.message)}</span></div>`;return}
  const kind={lan:"Home network",ddns:"Internet name",public:"Public address"};
  const row=(way,ok,text)=>`<tr><td><b>${esc(way)}</b></td><td class="small"><span class="${ok?"good":"crit"}">${ok?"Works":"Fails"}</span></td><td class="small muted">${esc(text)}</td></tr>`;
  el.innerHTML=`<div class="col" style="gap:6px">${(r.advice||[]).map(x=>`<div class="banner small"><span class="grow">${esc(noPort(x))}</span></div>`).join("")}</div>
   <table><tbody>${row("This page to "+r.checkedBy,true,"You are connected through it")}${(r.probes||[]).map(p=>row(r.checkedBy+" to "+n.name+": "+(kind[p.kind]||p.kind),p.ok,noPort(p.addr)+(p.ok?"":" · "+noPort(p.result)))).join("")}</tbody></table>
   ${(r.probes||[]).length||r.self?"":`<p class="small muted">${esc(n.name)} has not reported an address to try.</p>`}`}})};
// Check connection (0.6.2): every address of the device, tried by the relay holder
ACT.nodeDiag=async id=>{const n=nodeById(id)||{name:"the device"};const holder=(S.site.nodes.find(x=>x.relay)||{}).id;
 const body=`<div id="ndiag"><p class="small muted">Trying every address of ${esc(n.name)}…</p></div>`;
 dialog({title:"Connection to "+n.name,cancel:"Close",wide:true,body,extra:`<button class="btn" type="button" id="ndcopy">Copy details</button>`,init:async d=>{
  let r;try{r=await api("/api/diag/node?id="+encodeURIComponent(id),"GET",undefined,holder&&holder!==id?holder:undefined)}catch(e){try{r=await api("/api/diag/node?id="+encodeURIComponent(id))}catch(e2){d.querySelector("#ndiag").innerHTML=`<p class="crit small">${esc(e2.message)}</p>`;return}}
  const mode={direct:"Direct",relay:"Through the Cluster Master",vpn:"VPN only",lan:"Home network only"}[r.mode]||r.mode;
  d.querySelector("#ndiag").innerHTML=`<div class="col" style="gap:6px">${(r.advice||[]).map(x=>`<div class="banner ${/Everything answers|reachable/.test(x)?"":"warn"}"><span class="grow small">${esc(x)}</span></div>`).join("")}</div>
  <h4>Addresses tried by ${esc(r.checkedBy)}</h4><table><tbody>${(r.probes||[]).map(p=>`<tr><td class="mono small">${esc(p.addr)}</td><td class="xs muted">${esc({lan:"home network",ddns:"dynamic DNS",public:"public IP"}[p.kind]||p.kind)}</td><td class="small ${p.ok?"good":"warn"}">${esc(p.result)}</td></tr>`).join("")||'<tr><td class="small muted">No address known.</td></tr>'}</tbody></table>
  <h4>What ${esc(r.name)} reported</h4><dl class="kv"><dt>Connection</dt><dd>${esc(mode)}, port ${r.port}${r.outsidePort!==r.port?` (outside ${r.outsidePort})`:""}</dd><dt>Router port mapping</dt><dd>${r.upnp==="ok"?'<span class="good">Mapped</span>':r.upnp?`<span class="warn">${esc(r.upnp)}</span>`:"Not used"}</dd>
  <dt>Internet name</dt><dd>${esc(r.ddns||"none")}${r.ddns&&!r.ownDdns?' <span class="xs muted">(shared with a device behind the same router)</span>':""}</dd><dt>Public IP</dt><dd>${esc(r.publicIp||"unknown")}</dd><dt>Home addresses</dt><dd>${esc((r.lanAddrs||[]).join(", ")||"none")}</dd>
  <dt>Signs of life</dt><dd>${r.seen?'<span class="good">Seen just now</span>':"Not seen"}${r.lastSeen?` · last ${ago(r.lastSeen)}`:""}</dd><dt>Version</dt><dd>${esc(r.version||"?")}</dd></dl>`;
  d.querySelector("#ndcopy").onclick=()=>copyText(JSON.stringify(r,null,2))}})};
// Full diagnosis (0.6.4): every online device tries the target from where it sits, so a
// relay holder next to the target can't hide a broken way in from the internet.
ACT.nodeDiagSite=async id=>{const n=nodeById(id)||{name:"the device"};
 const body=`<div id="sdiag"><p class="small muted">Asking every online device to try ${esc(n.name)}… this can take up to 15 seconds.</p></div>`;
 dialog({title:"Full diagnosis · "+n.name,cancel:"Close",wide:true,body,extra:`<button class="btn" type="button" id="sdcopy">Copy details</button>`,init:async d=>{
  let r;try{r=await api("/api/diag/site?id="+encodeURIComponent(id))}catch(e){d.querySelector("#sdiag").innerHTML=`<p class="crit small">${esc(e.message)}</p>`;return}
  const pos=/reachable from the internet|answers as it should|working|by design/;
  const kind={lan:"home",ddns:"DNS",public:"public"};
  const vant=(r.vantages||[]).map(v=>v.self?`<tr><td><b>${esc(v.node)}</b> <span class="pill">This device</span></td><td class="small muted">the device itself</td><td class="small muted">cannot test itself</td></tr>`
   :`<tr><td><b>${esc(v.node)}</b>${v.isHolder?' <span class="pill acc">Cluster Master</span>':""}</td><td class="small">${v.sameLan?'<span class="warn">same home network</span>':'<span class="good">off the home network</span>'}</td><td>${(v.probes||[]).map(p=>`<div class="small ${p.ok?"good":"warn"}">${esc(kind[p.kind]||p.kind)}: ${esc(p.result)}</div>`).join("")||'<span class="small muted">no address known</span>'}</td></tr>`).join("");
  d.querySelector("#sdiag").innerHTML=`<div class="col" style="gap:6px">${(r.advice||[]).map(x=>`<div class="banner ${pos.test(x)?"":"warn"}"><span class="grow small">${esc(x)}</span></div>`).join("")}</div>
  <h4>Seen from each online device</h4><table><thead><tr><th>Device</th><th>Where it sits</th><th>Result</th></tr></thead><tbody>${vant||'<tr><td class="small muted" colspan="3">No other device is online to test from. Bring a phone or another PC online — ideally off the home network — and run this again.</td></tr>'}</tbody></table>
  <h4>What ${esc(r.name)} reported</h4><dl class="kv"><dt>Public IP</dt><dd>${esc(r.publicIp||"unknown")}${r.outsidePort?` · outside port ${r.outsidePort}`:""}</dd><dt>Internet name</dt><dd>${esc(r.ddns||"none")}${r.ddnsResolved?` → ${esc(r.ddnsResolved)}${r.ddnsStale?' <span class="warn">(stale)</span>':' <span class="good">(matches)</span>'}`:""}</dd><dt>Router port mapping</dt><dd>${r.upnp==="ok"?'<span class="good">Mapped</span>':r.upnp?`<span class="warn">${esc(r.upnp)}</span>`:"Not used"}${r.doubleNat?' · <span class="warn">double NAT</span>':""}</dd></dl>`;
  d.querySelector("#sdcopy").onclick=()=>copyText(JSON.stringify(r,null,2))}})};
// Download diagnostics (0.6.4): redacted support bundle, logged in the audit log. GET with
// the session cookie, so a plain link carries auth.
ACT.diagBundle=()=>{const u="/api/diag/bundle";const l=document.createElement("a");l.href=window.AT_FIX?AT_FIX(u):u;l.download="ActionTunnel-diagnostics.json";document.body.appendChild(l);l.click();l.remove();toast("Downloading a redacted diagnostics file. This was recorded in the audit log.",5000)};
ACT.devRevoke=async a=>{if(await confirmDo("Revoke this phone? It is cut off as soon as each device hears about it.","Revoke",true)){await api("/api/devices/revoke","POST",{id:a});route()}};
ACT.devPrune=async()=>{const n=(S.site.devices||[]).filter(d=>d.staleOf).length;if(await confirmDo(`Remove ${n} old cop${n===1?"y":"ies"} of phones? These entries were left behind when the app was installed again. A phone that still uses one has to pair again.`,"Remove",true)){const r=await api("/api/devices/prune","POST",{});toast(`Removed ${r.removed} old entr${r.removed===1?"y":"ies"}`);route()}};
ACT.sessRevoke=async a=>{await api("/api/devices/revoke","POST",{session:a});route()};
// 0.9.4: pick a device found on the network (the master browser's names, then a fresh LAN scan)
// instead of typing its MAC address; picking fills in the fields, which stay editable
ACT.wakeAdd=async()=>{const picks=can("net.diag"),lc=s=>String(s||"").toLowerCase().replace(/-/g,":");
 const added=new Set((S.site.wakeDevices||[]).map(d=>lc(d.mac))),nodeMac=new Set(S.site.nodes.flatMap(n=>(n.nets||[]).map(x=>lc(x.mac))));
 const body=picks?`<div class="row between" style="gap:8px"><b class="small">Devices on this network</b><input type="search" id="wkq" placeholder="Filter" style="flex:1;min-width:120px;max-width:240px"><button class="btn sm" type="button" id="wkscan">${svg("refresh",14)}Scan again</button></div>
  <div id="wkl" class="col" style="gap:0;max-height:280px;overflow:auto;border:1px solid var(--line);border-radius:8px;margin:6px 0"><p class="empty">Loading…</p></div><p class="xs muted" id="wkst">Pick a device to fill in the details below, or type them in.</p>`:"";
 await dialog({title:"Add a device to wake",wide:picks,body,ok:"Add",
  fields:[{key:"name",label:"Name",required:true},{key:"mac",label:"MAC address",required:true,placeholder:"00:11:22:33:44:55"},{key:"ip",label:"IP address (optional)"},{key:"broadcast",label:"Broadcast address (optional)",adv:true}],
  onOk:async v=>{await api("/api/wakedev","POST",v);await refreshSite();route()},
  init:d=>{if(!picks)return;const seen=new Map(),el=d.querySelector("#wkl"),q=d.querySelector("#wkq"),st=d.querySelector("#wkst"),sb=d.querySelector("#wkscan");let sel="",auto="";
   const ipn=s=>String(s||"").split(".").reduce((a,x)=>a*256+(+x||0),0);
   const merge=arr=>(arr||[]).forEach(x=>{const m=lc(x.mac);if(!/^([0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(m)||m==="00:00:00:00:00:00"||m==="ff:ff:ff:ff:ff:ff")return;
    const o=seen.get(m)||{mac:m};o.ip=x.ip||o.ip;o.name=x.label||x.name||o.name;o.vendor=x.vendor||o.vendor;if(x.kind)o.node=1;seen.set(m,o)});
   const draw=()=>{const t=q.value.trim().toLowerCase();const l=[...seen.values()].filter(o=>!t||[o.name,o.ip,o.mac,o.vendor].join(" ").toLowerCase().includes(t))
     .sort((a,b)=>(!!(added.has(a.mac)||nodeMac.has(a.mac)||a.node)-!!(added.has(b.mac)||nodeMac.has(b.mac)||b.node))||(!a.name-!b.name)||ipn(a.ip)-ipn(b.ip));
    el.innerHTML=l.length?l.map(o=>{const why=added.has(o.mac)?"Already added":(nodeMac.has(o.mac)||o.node)?"Cluster Node":"";
     return `<button type="button" class="row between nowrap trow${sel===o.mac?" sel":""}" data-mac="${esc(o.mac)}" ${why?"disabled":""} style="display:flex;justify-content:space-between;align-items:center;width:100%;gap:10px;cursor:${why?"default":"pointer"};opacity:${why?.5:1}">
      <span style="min-width:0"><b class="ell" style="display:block">${esc(o.name||o.vendor||"Unknown device")}</b><span class="xs muted"><span class="num">${esc(o.ip||"")}</span> · <span class="mono">${esc(o.mac)}</span>${o.vendor&&o.name?" · "+esc(o.vendor):""}</span></span>${why?`<span class="pill">${why}</span>`:sel===o.mac?'<span class="pill good">Picked</span>':""}</button>`}).join("")
     :`<p class="empty">${seen.size?"Nothing matches.":"No devices found yet."}</p>`;
    el.querySelectorAll("[data-mac]:not([disabled])").forEach(b=>b.onclick=()=>{const o=seen.get(b.dataset.mac);sel=o.mac;const f=k=>d.querySelector(`[name="${k}"]`);
     const nm=f("name");if(!nm.value||nm.value===auto){auto=o.name||o.vendor||o.ip||"";nm.value=auto}f("mac").value=o.mac;f("ip").value=o.ip||"";draw()})};
   q.addEventListener("input",draw);
   const scan=async()=>{sb.disabled=true;st.innerHTML='<span class="spin"></span> Scanning the network… (about 10 seconds)';
    try{const r=await api("/api/tools/lanscan","POST",{});merge(r.devices);st.textContent="Pick a device to fill in the details below, or type them in."}
    catch(e){st.textContent="Scan failed: "+e.message}finally{sb.disabled=false;if(d.open)draw()}};
   sb.onclick=scan;
   api("/api/names").then(r=>{merge(r.names);draw()}).catch(()=>{}).finally(scan)}})};
ACT.wakeDel=async a=>{await api("/api/wakedev?id="+encodeURIComponent(a),"DELETE");route()};
ACT.pairPhone=async()=>{const r=await api("/api/pair/code","POST",{});let left=600;
 const addr=(r.payload.pub||[])[0]||(r.payload.addrs||[])[0]||"",qr=esc(safeUrl(r.qr));
 await dialog({title:"Pair a phone",cancel:"Done",body:`<div class="row" style="align-items:flex-start;gap:16px"><button class="qrbtn" type="button" data-act="qrZoom" data-arg="${qr}" title="Enlarge"><img class="qr" src="${qr}" alt="Pairing QR code"></button>
 <div class="col grow" style="gap:8px"><p>In the Action Tunnel app tap <b>Pair with a cluster</b> and scan this code.</p>
 <div class="row"><button class="btn sm pri" type="button" data-act="qrZoom" data-arg="${qr}">Enlarge the code</button></div>
 <p class="small muted">Or type it in the app:</p>${copyField("Code",r.code.slice(0,4)+" "+r.code.slice(4),r.code)}${copyField("Address",addr,addr)}
 <p class="xs muted">${(r.payload.pub||[]).length?"Includes your internet address, so pairing works away from home too.":"Only home-network addresses are known. To pair or connect from the internet, set up internet access in Settings › Cluster › Connection first."}</p><p class="small" id="pleft"></p></div></div>`,
 init:d=>{const t=setInterval(()=>{left--;const p=d.querySelector("#pleft");if(!p||!d.open){clearInterval(t);return}p.textContent=`Expires in ${Math.floor(left/60)}:${String(left%60).padStart(2,"0")}`},1000)}})};

// ---------- storage ----------
const STYPES=[["smb","SMB / Samba (Windows shares, most NAS)"],["ftp","FTP"],["ftps","FTPS (FTP over TLS)"],["sftp","SFTP (SSH)"],["webdav","WebDAV"],["webdavs","WebDAV over HTTPS"],["cloud","Cloud storage (Google Drive, OneDrive, Dropbox, S3, B2…)"],["path","Mounted path (NFS mount, UNC path)"]];
async function adminStorage(el){await refreshSite();const l=S.site.storage||[];
 el.innerHTML=`<section class="card"><div class="row between"><h3>Storage connections</h3><div class="row"><button class="btn" data-act="discover">${svg("search",16)}Find on the network</button><button class="btn pri" data-act="storEdit">${svg("plus",16)}Add storage</button></div></div>
 <p class="small muted">Saved once, synced to every device, used from any device that can reach it. Passwords are kept in each device's encrypted vault.</p>
 ${l.map(s=>`<div class="row between trow"><div class="row nowrap grow">${svg(s.type==="cloud"?"cloud":"nas",22)}<div class="grow"><b>${esc(s.name)}</b><p class="small muted">${esc((STYPES.find(t=>t[0]===s.type)||[0,s.type])[1].split(" (")[0])} · ${esc(s.host||s.opts&&s.opts.provider||"")}${s.share?" / "+esc(s.share):""}${s.via?" · via "+esc(nodeName(s.via)):""}</p></div></div>
 <button class="btn sm" data-act="storTest" data-arg="${esc(s.id)}">Test</button><button class="btn sm" data-act="storEdit" data-arg="${esc(s.id)}">Edit</button><button class="btn sm ghost danger" data-act="storDel" data-arg="${esc(s.id)}">Delete</button></div>`).join("")||'<p class="empty">No storage yet.</p>'}</section><section class="card hide" id="disc"></section>`}
ACT.discover=async()=>{const el=$("#disc");el.classList.remove("hide");el.innerHTML=`<h3>Found on the network</h3><p class="empty">Looking for NAS devices and file servers (mDNS, SSDP and a quick port probe)… about 15 seconds</p>`;
 const r=await api("/api/discover");S.found=r.found;el.innerHTML=`<h3>Found on the network</h3>${r.found.length?`<table><tbody>${r.found.map((f,i)=>`<tr><td><b>${esc(f.name||f.ip)}</b><div class="xs muted">${esc(f.ip)} ${esc(f.server||"")}</div></td><td>${f.services.map(s=>`<span class="pill">${esc(s)}</span>`).join(" ")}</td>
 <td class="r">${f.services.filter(s=>["smb","ftp","sftp","webdav","webdavs","nfs"].includes(s)).map(s=>`<button class="btn sm" data-act="storFromFound" data-arg="${i}" data-type="${esc(s)}">Add ${esc(s.toUpperCase())}</button>`).join(" ")}</td></tr>`).join("")}</tbody></table>`:'<p class="empty">Nothing found. Add the server by hand.</p>'}`};
ACT.storFromFound=(a,b)=>{const f=S.found[+a];const t=b.dataset.type==="nfs"?"path":b.dataset.type;ACT.storEdit("",null,{name:f.name||f.ip,type:t,host:f.ip,port:0,opts:{}})};
ACT.storEdit=async(a,b,pre)=>{const s=a?S.site.storage.find(x=>x.id===a):(pre||{type:"smb",opts:{},port:0});const prov=[["drive","Google Drive"],["onedrive","Microsoft OneDrive"],["dropbox","Dropbox"],["box","Box"],["pcloud","pCloud"],["s3","Amazon S3 or compatible (MinIO, Wasabi, R2)"],["b2","Backblaze B2"],["azureblob","Microsoft Azure Blob Storage"],["gcs","Google Cloud Storage"],["mega","MEGA"],["protondrive","Proton Drive"],["koofr","Koofr"],["nextcloud","Nextcloud or ownCloud"],["seafile","Seafile"],["yandex","Yandex Disk"],["jottacloud","Jottacloud"],["opendrive","OpenDrive"],["other","Other rclone backend"]];
 const TOKEN=["drive","onedrive","dropbox","box","pcloud","gcs","yandex","jottacloud"],HOSTED=["s3","nextcloud","seafile"];
 const sh=t=>{const d=$("#dlg");const show=(k,on)=>{const e=d.querySelector(`[name=${k}]`);if(e)e.closest("label").classList.toggle("hide",!on)};const cloud=t==="cloud",path=t==="path";
  const pv=(d.querySelector("[name=provider]")||{}).value||"",tok=cloud&&TOKEN.includes(pv);
  show("host",!path&&(!cloud||HOSTED.includes(pv)));show("port",!cloud&&!path);show("user",!path&&!tok);show("pass",!path&&!tok);show("provider",cloud);show("token",tok||(cloud&&pv==="other"));show("domain",t==="smb");show("key",t==="sftp");show("selfsigned",t==="ftps"||t==="webdavs"||t==="webdav");show("expired",t==="ftps"||t==="webdavs"||t==="webdav");show("params",cloud);
  const sl=d.querySelector("[name=share]").closest("label");sl.firstChild.textContent={smb:"Share name and optional folder (media/films)",ftp:"Start folder",ftps:"Start folder",sftp:"Start folder (/volume1/media)",webdav:"Start folder",webdavs:"Start folder",cloud:"Folder or bucket (optional)",path:"Path (\\\\nas\\share or /mnt/nfs)"}[t]};
 await dialog({title:a?"Edit storage":"Add storage",wide:true,body:`<p class="small muted" id="cloudhelp">${""}</p>`,fields:[{key:"name",label:"Name",value:s.name,required:true},{key:"type",label:"Type",type:"select",value:s.type,options:STYPES},
 {key:"provider",label:"Cloud service",type:"select",value:(s.opts||{}).provider||"drive",options:prov},{key:"host",label:"Server (name or IP, or endpoint URL for S3)",value:s.host},{key:"port",label:"Port (0 = default)",type:"number",value:s.port||0},{key:"share",label:"Share",value:s.share},
 {key:"user",label:"User name / access key",value:s.user},{key:"pass",label:"Password / secret",type:"password",placeholder:a?"(unchanged)":""},{key:"domain",label:"Windows domain (optional)",value:(s.opts||{}).domain},
 {key:"token",label:'Token from "rclone authorize"',type:"textarea",value:"",placeholder:a?"(unchanged)":'{"access_token":"…","refresh_token":"…"}',wide:true},
 {key:"params",label:"Other rclone settings (key = value per line)",type:"textarea",value:Object.entries(s.opts||{}).filter(([k])=>!["provider","domain","token","key","insecure","hostkey","seenHostkey"].includes(k)).map(([k,v])=>k+" = "+v).join("\n"),wide:true,adv:true},
 {key:"key",label:"SSH private key (optional)",type:"textarea",mono:true,value:"",placeholder:a?"(unchanged)":"",wide:true,adv:true},{key:"selfsigned",label:"Accept a self-signed certificate",type:"check",value:(s.opts||{}).insecure==="1"||(s.opts||{}).selfsigned==="1"},{key:"expired",label:"Accept an expired certificate",type:"check",value:(s.opts||{}).insecure==="1"||(s.opts||{}).expired==="1"},
 {key:"folders",type:"html",html:`<div class="col" style="gap:6px;flex-basis:100%" id="sfoldw"><input type="hidden" name="folders" value="${esc((s.opts||{}).folders||"")}"><div class="row between"><b class="small">Folders available on the cluster</b><span class="xs muted" id="sfoldn">${(s.opts||{}).folders?esc(((s.opts||{}).folders).split("\n").filter(Boolean).join(", ")):"All folders · press Test to choose"}</span></div><div id="sfold" class="chkgrid"></div></div>`},
 {key:"via",label:"Reach it through",type:"select",value:s.via||"",options:[["","Any device (the one doing the work)"]].concat(S.site.nodes.map(n=>[n.id,n.name])),adv:true}],
 extra:`<button class="btn" type="button" id="stest">Test</button>`,ok:"Save",
 init:d=>{const ty=d.querySelector("[name=type]");sh(ty.value);ty.onchange=()=>sh(ty.value);d.querySelector("[name=provider]").onchange=()=>sh(ty.value);
  const holder=(S.site.nodes.find(n=>n.relay)||{});
  d.querySelector("#cloudhelp").innerHTML=`Cloud services use <b>rclone</b> on the Cluster Master only (${esc(holder.name||"the always-on device")}); every other Cluster Node reaches the cloud through it. For Google Drive, OneDrive, Dropbox, Box or pCloud, run <span class="mono">rclone authorize "drive"</span> (or "onedrive", "dropbox"…) on any computer with a browser and paste the token it prints.`;
  // after the first good connection: choose the folders the site may use (0.6.9)
  const fin=d.querySelector("[name=folders]"),fbox=d.querySelector("#sfold");
  fbox.addEventListener("change",()=>{const on=[...fbox.querySelectorAll("input:checked")].map(x=>x.value);fin.value=on.join("\n");d.querySelector("#sfoldn").textContent=on.length?on.length+" chosen":"All folders"});
  d.querySelector("#stest").onclick=async()=>{const v=formValues(d.querySelector("#dform"));try{const r=await api("/api/storage/test","POST",Object.assign({id:a||""},storBody(v)),v.type==="cloud"&&!v.via?holder.id:undefined);toast(r.ok?`Connected in ${r.ms} ms · ${r.count} items`:"Failed: "+r.error,7000);
   if(r.ok&&r.hostkey)d.dataset.hostkey=r.hostkey;
   if(r.ok){const cur=fin.value.split("\n").filter(Boolean);fbox.innerHTML=(r.dirs||[]).length?(r.dirs||[]).map(x=>`<label class="chk small"><input type="checkbox" value="${esc(x)}" ${cur.includes(x)?"checked":""}><span class="ell">${svg("folder",14)} ${esc(x)}</span></label>`).join(""):'<p class="xs muted">No folders at the top level.</p>';
    d.querySelector("#sfoldn").textContent=cur.length?cur.length+" chosen · none ticked = all":"Tick the folders to make available · none ticked = all"}}catch(e){toast(e.message,6000)}}},
 onOk:async(v,d)=>{const body=storBody(v);if(d.dataset.hostkey)body.opts.hostkey=d.dataset.hostkey;await api("/api/storage","POST",Object.assign({id:a||""},body));toast("Saved");route()}})};
function storBody(v){const opts={};if(v.type==="cloud"){opts.provider=v.provider;if(v.token.trim())opts.token=v.token.trim();(v.params||"").split("\n").forEach(l=>{const i=l.indexOf("=");if(i>0)opts[l.slice(0,i).trim()]=l.slice(i+1).trim()})}
 if(v.domain)opts.domain=v.domain;if(v.key&&v.key.trim())opts.key=v.key;if(v.selfsigned)opts.selfsigned="1";if(v.expired)opts.expired="1";if(v.folders)opts.folders=v.folders;
 return {name:v.name,type:v.type,host:v.host,port:+v.port||0,share:v.share,user:v.user,pass:v.pass,opts,via:v.via||""}}
ACT.storTest=async a=>{toast("Testing…");const r=await api("/api/storage/test","POST",{id:a});toast(r.ok?`Connected in ${r.ms} ms · ${r.count} items`:"Failed: "+r.error,7000)};
ACT.storDel=async a=>{if(await confirmDo("Delete this storage connection? Files on it are not touched.","Delete",true)){await api("/api/storage?id="+encodeURIComponent(a),"DELETE");route()}};

// ---------- schedules ----------
async function adminSchedules(el){const [r,sj,sc]=await Promise.all([api("/api/schedules"),api("/api/savedjobs"),api("/api/scripts")]);S.sched=r.schedules;S.savedJobs=sj.jobs;S.scripts=sc.scripts;
 el.innerHTML=`<section class="card"><div class="row between"><h3>Schedules</h3>${can("sched.edit")?`<button class="btn pri" data-act="schedEdit">${svg("plus",16)}New schedule</button>`:""}</div>
 <p class="small muted">A schedule is a chain of steps run by one device, with no phone present: for example wake the media PC, wait for it, run the nightly sync, check it, and put it back to sleep.</p>
 ${r.schedules.map(x=>`<div class="row between trow"><div class="grow"><b>${esc(x.sched.name)}</b> ${x.sched.enabled?"":'<span class="pill">Off</span>'}<p class="small muted">${esc(schedText(x.sched.when))} · runs on ${esc(nodeName(x.sched.exec))} · ${x.sched.steps.length} step(s) · next ${x.next>0?when(x.next):"–"}${x.last?" · last "+ago(x.last):""}</p></div>
 ${can("sched.edit")?`<button class="btn sm" data-act="schedRun" data-arg="${esc(x.id)}">Run now</button><button class="btn sm" data-act="schedEdit" data-arg="${esc(x.id)}">Edit</button><button class="btn sm ghost danger" data-act="schedDel" data-arg="${esc(x.id)}">Delete</button>`:""}</div>`).join("")||'<p class="empty">No schedules yet.</p>'}</section>`}
const STEP_TYPES=[["wake","Wake a device"],["wait","Wait until a device is online"],["job","Run a saved transfer job"],["waitjobs","Wait for the transfers to finish"],["script","Run a saved script"],["power","Power action"],["connector","Addon action"],["notify","Send me a notification"]];
function stepHTML(s,i){const nodeOpts=S.site.nodes.map(n=>[n.id,n.name]).concat((S.site.wakeDevices||[]).map(d=>[d.id,d.name+" (wake only)"]));
 return `<div class="card" style="padding:10px" data-step="${i}"><div class="row end">${fieldHTML({key:"type",label:"Step "+(i+1),type:"select",value:s.type,options:STEP_TYPES})}
 ${fieldHTML({key:"node",label:"Device",type:"select",value:s.node,options:[["","This schedule's device"]].concat(nodeOpts)})}${fieldHTML({key:"action",label:"Power action / addon action",type:"select",value:s.action,options:[["sleep","Sleep"],["hibernate","Hibernate"],["shutdown","Shut down"],["restart","Restart"],["pauseAll","Addon: pause all"],["resumeAll","Addon: resume all"],["altSpeed","Addon: toggle alternative speed"]]})}
 ${fieldHTML({key:"savedJob",label:"Saved job",type:"select",value:s.savedJob,options:[["","(choose)"]].concat((S.savedJobs||[]).map(j=>[j.id,j.spec.name]))})}${fieldHTML({key:"script",label:"Script",type:"select",value:s.script,options:[["","(choose)"]].concat((S.scripts||[]).map(x=>[x.id,x.script.name]))})}
 ${fieldHTML({key:"connector",label:"Addon",type:"select",value:s.connector,options:[["","(choose)"]].concat(((S.conns2||{}).connectors||[]).map(c=>[c.id,c.name]))})}${fieldHTML({key:"text",label:"Message",value:s.text})}${fieldHTML({key:"timeout",label:"Time limit (s)",type:"number",value:s.timeout||180})}
 <button class="btn sm ghost danger" type="button" data-del-step>Remove</button></div></div>`}
function stepVisibility(el){const t=el.querySelector("[name=type]").value;const show=(k,on)=>{const e=el.querySelector(`[name=${k}]`);if(e)e.closest("label").classList.toggle("hide",!on)};
 show("node",["wake","wait","power","script"].includes(t));show("action",["power","connector"].includes(t));show("savedJob",t==="job");show("script",t==="script");show("connector",t==="connector");show("text",t==="notify");show("timeout",t==="wait")}
ACT.schedEdit=async a=>{if(!S.conns2)try{S.conns2=await api("/api/connectors")}catch(e){S.conns2={connectors:[]}}
 const x=a?S.sched.find(y=>y.id===a).sched:{name:"",enabled:true,exec:"",when:{type:"daily",time:"02:00",days:[1,2,3,4,5]},steps:[{type:"wake"},{type:"wait"},{type:"job"},{type:"waitjobs"},{type:"power",action:"sleep"}],wakeTimer:false};
 const D=["Sun","Mon","Tue","Wed","Thu","Fri","Sat"];
 await dialog({title:a?"Edit schedule":"New schedule",wide:true,fields:[{key:"name",label:"Name",value:x.name,required:true},{key:"enabled",label:"Enabled",type:"check",value:x.enabled},
 {key:"exec",label:"Runs on",type:"select",value:x.exec,options:[["","The always-on agent / Cluster Master"]].concat(S.site.nodes.map(n=>[n.id,n.name]))},
 {key:"wtype",label:"When",type:"select",value:x.when.type,options:[["daily","Every day"],["weekly","On these days"],["interval","Every few minutes"],["once","Once"],["idle","When the device is idle"]]},
 {key:"time",label:"Time",type:"time",value:x.when.time||"02:00"},{key:"every",label:"Every (minutes)",type:"number",value:x.when.every||60},{key:"at",label:"Date and time",type:"datetime-local",value:x.when.at?new Date(x.when.at*1000-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16):""},{key:"idle",label:"Idle for (minutes)",type:"number",value:x.when.idle||30},
 {key:"days",label:"",type:"html",html:`<div class="chips" id="sdays" style="flex-basis:100%">${D.map((d,i)=>`<label class="chip"><input type="checkbox" value="${i}" ${(x.when.days||[]).includes(i)?"checked":""}> ${d}</label>`).join("")}</div>`},
 {key:"wakeTimer",label:"Let the device wake itself for this schedule (Windows wake timer; works without Wake-on-LAN)",type:"check",value:x.wakeTimer}],
 body:"",extra:"",ok:"Save",
 init:d=>{const box=document.createElement("div");box.innerHTML=`<h4 class="small muted">Steps</h4><div id="steps" class="col">${x.steps.map(stepHTML).join("")}</div><button class="btn" type="button" id="addstep">${svg("plus",16)}Add step</button>`;d.querySelector("#dform").insertBefore(box,d.querySelector("#derr"));
  const wt=()=>{const t=d.querySelector("[name=wtype]").value;const show=(k,on)=>{const e=d.querySelector(`[name=${k}]`);if(e)e.closest("label").classList.toggle("hide",!on)};show("time",t==="daily"||t==="weekly");show("every",t==="interval");show("at",t==="once");show("idle",t==="idle");d.querySelector("#sdays").classList.toggle("hide",t!=="weekly")};
  d.querySelector("[name=wtype]").onchange=wt;wt();d.querySelectorAll("[data-step]").forEach(stepVisibility);
  d.addEventListener("change",e=>{const s=e.target.closest("[data-step]");if(s&&e.target.name==="type")stepVisibility(s)});
  d.addEventListener("click",e=>{if(e.target.closest("[data-del-step]"))e.target.closest("[data-step]").remove()});
  d.querySelector("#addstep").onclick=()=>{const c=d.querySelector("#steps");c.insertAdjacentHTML("beforeend",stepHTML({type:"notify"},c.children.length));stepVisibility(c.lastElementChild)}},
 onOk:async(v,d)=>{const steps=[...d.querySelectorAll("[data-step]")].map(el=>{const s=formValues(el);s.timeout=+s.timeout||0;return s});const days=[...d.querySelectorAll("#sdays input")].filter(i=>i.checked).map(i=>+i.value);
  const when={type:v.wtype,time:v.time,days,every:+v.every,at:v.at?Math.floor(new Date(v.at).getTime()/1000):0,idle:+v.idle};
  await api("/api/schedules","POST",{id:a||"",name:v.name,enabled:v.enabled,exec:v.exec,when,steps,wakeTimer:v.wakeTimer});toast("Saved");route()}})};
ACT.schedRun=async a=>{await api("/api/schedules/run","POST",{id:a});toast("Started")};
ACT.schedDel=async a=>{if(await confirmDo("Delete this schedule?","Delete",true)){await api("/api/schedules?id="+encodeURIComponent(a),"DELETE");route()}};

// ---------- alerts ----------
async function adminAlerts(el){const r=await api("/api/alerts");S.alerts=r;let users=[];try{users=(await api("/api/users")).users.filter(u=>u.status==="active").map(u=>u.name)}catch(e){users=[S.me.user]}S.alertUsers=users;
 el.innerHTML=`<section class="card"><div class="row between"><h3>Alert rules</h3>${can("sched.edit")?`<button class="btn pri" data-act="alertEdit">${svg("plus",16)}New rule</button>`:""}</div>
 <p class="small muted">Rules are checked on the devices themselves, so alerts arrive with no phone or browser open. Delivery: this page and the app, push (Settings › Notifications), email, webhook or ntfy.</p>
 ${r.alerts.map(x=>{const a=x.rule,t=r.types.find(y=>y.id===a.type)||{name:a.type};return `<div class="row between trow"><div class="grow"><b>${esc(a.name)}</b> ${a.enabled?"":'<span class="pill">Off</span>'}<p class="small muted">${esc(t.name)}${a.threshold?" "+esc(a.threshold)+esc(t.unit||""):""}${a.match?" · "+esc(a.match):""}${a.duration?" for "+dur(a.duration):""} · ${a.node==="*"?"all devices":esc(nodeName(a.node))} · notify ${esc((a.users||[]).join(", "))}</p></div>
 ${can("sched.edit")?`<button class="btn sm" data-act="alertEdit" data-arg="${esc(x.id)}">Edit</button><button class="btn sm ghost danger" data-act="alertDel" data-arg="${esc(x.id)}">Delete</button>`:""}</div>`}).join("")||'<p class="empty">No rules yet. Good first rules: CPU above 85 °C for 2 minutes, free disk space below 10%, a PC goes offline.</p>'}</section>`}
ACT.alertEdit=async a=>{const x=a?S.alerts.alerts.find(y=>y.id===a).rule:{enabled:true,type:"temp",node:"*",op:">",threshold:85,duration:120,quiet:60,users:[S.me.user],email:[],level:"warning"};
 await dialog({title:a?"Edit alert rule":"New alert rule",fields:[{key:"name",label:"Name",value:x.name||"",required:true},{key:"enabled",label:"Enabled",type:"check",value:x.enabled},
 {key:"type",label:"Watch for",type:"select",value:x.type,options:S.alerts.types.map(t=>[t.id,t.name])},{key:"node",label:"Device",type:"select",value:x.node,options:[["*","Any device"]].concat(S.site.nodes.map(n=>[n.id,n.name]))},
 {key:"threshold",label:"Threshold",type:"number",value:x.threshold},{key:"match",label:"Only sensors, disks or services matching (optional)",value:x.match||""},
 {key:"duration",label:"For at least (seconds)",type:"number",value:x.duration},{key:"quiet",label:"Then stay quiet for (minutes)",type:"number",value:x.quiet},
 {key:"level",label:"Level",type:"select",value:x.level,options:[["info","Information"],["warning","Warning"],["critical","Critical"]]},
 {key:"users",label:"Notify",type:"html",html:`<div class="chips" style="flex-basis:100%">${S.alertUsers.map(u=>`<label class="chip"><input type="checkbox" data-user="${esc(u)}" ${(x.users||[]).includes(u)?"checked":""}> ${esc(u)}</label>`).join("")}</div>`},
 {key:"email",label:"Also email (comma separated, needs SMTP in Settings)",value:(x.email||[]).join(", ")}],ok:"Save",
 onOk:async(v,d)=>{v.users=[...d.querySelectorAll("[data-user]")].filter(i=>i.checked).map(i=>i.dataset.user);v.email=v.email.split(",").map(s=>s.trim()).filter(Boolean);v.op=v.type==="fan"||v.type==="disk_free"?"<":">";v.id=a||"";await api("/api/alerts","POST",v);route()}})};
ACT.alertDel=async a=>{if(await confirmDo("Delete this alert rule?","Delete",true)){await api("/api/alerts?id="+encodeURIComponent(a),"DELETE");route()}};

// ---------- audit ----------
async function adminAudit(el,q){q=q||"";const r=await api("/api/audit?q="+encodeURIComponent(q));
 el.innerHTML=`<section class="card"><div class="row between"><h3>Audit log</h3><div class="row"><input type="search" id="auq" placeholder="Search user, action, device" value="${esc(q)}" style="width:240px"><button class="btn sm" data-act="auditSearch">Search</button><a class="btn sm" href="/api/audit?format=csv&q=${encodeURIComponent(q)}">Export CSV</a></div></div>
 <p class="small muted">Every action taken through the app: who, from which device, what, on which device, and the result. Collected from every online device.</p>
 <div class="scroll vscroll audt"><table><thead><tr><th>When</th><th>User</th><th>Action</th><th>Detail</th><th>Device</th><th>From</th><th></th></tr></thead><tbody>${r.entries.map(e=>`<tr><td class="small muted" style="white-space:nowrap">${when(e.t)}</td><td>${esc(e.user)}</td><td class="mono">${esc(e.action)}</td><td class="small">${esc(e.detail||"")}</td><td class="small">${esc(e.node)}</td><td class="xs muted">${esc(e.ip||"")} ${esc(e.device||"")}</td><td>${e.ok?"":'<span class="crit">failed</span>'}</td></tr>`).join("")}</tbody></table></div></section>`}
ACT.auditSearch=()=>adminAudit($("#av"),$("#auq").value);
// 0.8.3: password reset requests from the sign-in screens
ACT.resetApprove=async a=>{const u=(S.users.users||[]).find(x=>x.name.toLowerCase()===a.toLowerCase())||{};
 await dialog({title:"Approve the new password for "+a,body:`<p class="small">${esc(a)} chose a new password on a sign-in screen. Approve only if you know the request came from them (ask them in person or by phone). Their old password stops working, and everywhere they are signed in, they are signed out.</p>`,
  fields:u.totp?[{key:"clearTotp",label:"Also turn off two-factor sign-in (they lost their authenticator too)",type:"checkbox"}]:[],ok:"Approve",
  onOk:async v=>{await api("/api/users/reset","POST",{name:a,clearTotp:!!v.clearTotp});toast("New password for "+a+" approved");route()}})};
ACT.resetDecline=async a=>{if(await confirmDo(`Decline the password reset request for <b>${esc(a)}</b>? Their password stays as it is.`,"Decline",true)){await api("/api/users/reset/decline","POST",{name:a});route()}};
