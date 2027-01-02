"use strict";
// Settings

// 0.9.3: settings come in two scopes: the whole cluster (a "Cluster" chip beside the
// devices, with its own tabs) and one device (the device chips). Personal tabs (alerts,
// account, theme, backup) follow either.
const SET_DEV=["general","connection","folders","power","updates"],SET_CL=["cluster","masters"],SET_ME=["notifications","account","theme","backup"];
VIEWS.settings=async V=>{let t=S.sub||"general";const cfg=canAny("devices.config"),clOK=can("devices.config","*");
 if(SET_CL.includes(t)&&!clOK)t="general";
 if(SET_CL.includes(t))S.setScope="cluster";else if(SET_DEV.includes(t))S.setScope="device";
 // 1.0: your own pages (account, notifications, theme, backup) have a tab of their own in the top
 // row, so the row of tabs (You · Cluster · devices) stays on every settings page
 const scope=SET_ME.includes(t)?"me":S.setScope==="cluster"&&clOK?"cluster":"device";
 const own=[["notifications","Notifications",true],["account","My account",true],["theme","Theme and units",true],["backup","Backup and reset",S.me.master||canAny("users.manage")]];
 const tl=(scope==="me"||!cfg?own:scope==="cluster"?[["cluster","Connection",true],["masters","Cluster Masters",true]]:[["general","General",cfg],["connection","Connection",cfg],["folders","Shared folders",cfg],["power","Power and wake",cfg],["updates","Updates",cfg]]).filter(x=>x[2]).map(x=>[x[0],x[1]]);
 const sub=SET_CL.includes(t)?"The whole cluster: the same on every device":SET_DEV.includes(t)?"This device: "+esc(nodeName(S.node)):cfg?"Yours: "+esc(S.me.user):"";
 V.innerHTML=head("Settings",sub,`${(()=>{const h=(S.site.nodes||[]).find(n=>n.relay);return h&&scope==="device"&&can("devices.config",h.id)&&(h.id!==S.node||!SET_DEV.includes(t))?`<button class="btn sm" data-act="relayCfg" data-arg="${esc(h.id)}" title="Settings of the Cluster Master">${svg("hub",16)}Cluster Master: ${esc(h.name)}</button>`:""})()}<label class="row small" style="gap:8px">Show advanced settings <label class="sw"><input type="checkbox" data-act="toggleAdv" ${S.adv?"checked":""}><i></i></label></label>`)+
 (cfg?setChips(scope,clOK):"")+tabs(tl,t)+`<div id="sv" class="col" style="gap:16px"><p class="empty">Loading…</p></div>`;
 const el=$("#sv");try{await ({general:setGeneral,connection:setConnection,folders:setFolders,power:setPower,notifications:setNotify,account:setAccount,theme:setTheme,updates:setUpdates,backup:setBackup,cluster:setClusterConn,masters:setClusterMasters}[t]||setGeneral)(el)}catch(e){el.innerHTML=`<div class="banner crit">${esc(e.message)}</div>`}};
// the "Cluster" chip first, then the devices (picking one leaves the cluster's tabs)
function setChips(scope,clOK){let h=nodeChips(x=>x.online&&can("devices.config",x.id)).replace(/data-act="pick"/g,'data-act="setDev"');
 if(scope!=="device")h=h.replace(/aria-pressed="true"/g,'aria-pressed="false"');
 const me=`<button class="chip" data-act="setMe" aria-pressed="${scope==="me"}" title="Your account, notifications, theme and units${S.me.master||canAny("users.manage")?", backup and reset":""}">${svg("user",14)}<b>You</b></button><span style="border-left:1px solid var(--line);margin:0 2px"></span>`;
 const cl=clOK?`<button class="chip" data-act="setCluster" aria-pressed="${scope==="cluster"}" title="Settings of the whole cluster">${svg("hub",14)}<b>Cluster</b></button><span style="border-left:1px solid var(--line);margin:0 2px"></span>`:"";
 h=h.replace('class="chips"','class="chips dtabs"'); // with the You chip there are always two tabs
 return h.replace('aria-label="Device">','aria-label="Device">'+me+cl)}
ACT.setMe=()=>{location.hash="#/settings/"+(SET_ME.includes(S.sub)?S.sub:"account")};
ACT.setCluster=()=>{S.setScope="cluster";if(SET_CL.includes(S.sub))route();else location.hash="#/settings/cluster"};
ACT.setDev=a=>{setNode(a);S.setScope="device";if(SET_DEV.includes(S.sub))route();else location.hash="#/settings/connection"};
// a category of a settings page: a heading with what it is about
const catHead=(title,desc,icon)=>`<div class="col" style="gap:2px;margin-top:6px"><h2 class="row" style="gap:8px;margin:0;font-size:17px">${svg(icon||"globe",18)}${esc(title)}</h2><p class="small muted" style="margin:0">${desc}</p></div>`;
// 0.8.7: the device type next to a name in the Cluster Master lists
function devTypeLabel(x){const t=x.type||(x.laptop||x.portable?"laptop":"");return t?" ("+({nas:"NAS",server:"server",desktop:"desktop",laptop:"laptop"}[t]||t)+")":""}
async function nodeCfg(){return await nodeApi("/api/node/settings")}
async function saveNode(v){const id=S.node,r=await nodeApi("/api/node/settings","POST",v);await refreshSite();
 if(!r.restartNeeded){toast("Saved");return}
 const now=await dialog({title:"Restart needed",body:`<p>Saved. These changes take effect when Action Tunnel restarts on <b>${esc(nodeName(id))}</b>:</p><table class="small" style="margin:8px 0">${r.pending.map(p=>`<tr><td style="padding-right:12px">${esc(p.label)}</td><td class="muted" style="padding-right:12px;text-decoration:line-through">${esc(p.before)}</td><td><b>${esc(p.now)}</b></td></tr>`).join("")}</table><p class="small muted">Choose Later to change more settings first. The Settings changed banner keeps the list until you restart or discard.</p>`,ok:"Restart now",cancel:"Later"});
 if(now)await applyPending(id)}
const card=(title,body,sub)=>`<section class="card"><h3>${esc(title)}</h3>${sub?`<p class="small muted">${sub}</p>`:""}${body}</section>`;
const form=(id,fields,btn)=>`<form class="col" id="${esc(id)}"><div class="row end">${fields.map(fieldHTML).join("")}</div><button class="btn pri" style="align-self:flex-start" data-act="formSave" data-arg="${esc(id)}">${btn||"Save"}</button></form>`;
const FORMS={};ACT.formSave=async(a,b,e)=>{e.preventDefault();const f=$("#"+a);await FORMS[a](formValues(f),f)};

async function setGeneral(el){const c=await nodeCfg(),n=c.node;
 FORMS.fclip=v=>saveNode({clipUser:v.clipUser||"",clipApply:!!v.clipApply,clipAuto:!!v.clipAuto});
 FORMS.fgen=v=>saveNode({name:v.name,desc:(v.desc||"").trim(),webUi:(v.webUi||"").trim(),notifyConnect:v.notifyConnect,sampleSec:+v.sampleSec||n.sampleSec,historyDays:+v.historyDays||n.historyDays,logDays:+v.logDays||n.logDays,logLevel:v.logLevel||n.logLevel,kind:v.kind||n.kind});
 el.innerHTML=card("This device",form("fgen",[{key:"name",label:"Device name",value:n.name,required:true},{key:"desc",label:"Description (shown behind ⓘ)",value:n.desc||"",placeholder:"e.g. Office PC under the desk"},{key:"webUi",label:"Web interface address",value:n.webUi||"",placeholder:c.os==="synology"?"Found automatically (DSM)":"e.g. http://192.168.1.10:8080"},
  {key:"logDays",label:"Keep logs (days)",type:"number",value:n.logDays||30},
  {key:"notifyConnect",label:"Show a notification on this PC when someone signs in",type:"check",value:n.notifyConnect},
  {key:"kind",label:"Role",type:"select",value:n.kind,options:[["node","Node (PC with power and process control)"],["agent","Always-on agent"]],adv:true},{key:"sampleSec",label:"Sampling every (seconds) while watched",type:"number",value:n.sampleSec,adv:true},{key:"historyDays",label:"Keep metric history (days)",type:"number",value:n.historyDays,adv:true},
  {key:"logLevel",label:"Logging",type:"select",value:n.logLevel||"normal",options:[["normal","Normal"],["debug","Detailed"]],adv:true}]),`Version ${esc(c.version)} · ${esc(c.os)} · data in ${esc(c.dataDir)}`)+(c.os!=="windows"?"":
 card("Start with Windows",`<p class="small">The service starts with the computer, before anyone signs in. The tray app starts at sign-in; change that from the tray icon menu.</p>`)+
 card("Universal clipboard",form("fclip",[{key:"clipUser",label:"Share this PC's clipboard with the account",type:"select",value:n.clipUser||"",options:[["","Off"]].concat(((S.users||{}).users||[{name:S.me.user}]).filter(u=>u.status!=="pending").map(u=>[u.name,u.name]))},
  {key:"clipApply",label:"Put what arrives on this PC's clipboard",type:"check",value:n.clipApply!==false&&!!n.clipUser||!!n.clipApply},
  {key:"clipAuto",label:"Send what is copied on this PC by itself (otherwise: Ctrl+Alt+C, or the tray menu)",type:"check",value:!!n.clipAuto}]),"Text copied here appears in that account's clipboard history on every device, and what the account sends arrives here. One-time codes vanish after 60 seconds."))+
 card("Certificate",`<p class="small">This device's certificate fingerprint (SHA-256): <span class="mono" style="word-break:break-all">${esc(c.fp)}</span></p><p class="small muted">Phones and other Cluster Nodes pin this fingerprint, so a device pretending to be this one is refused.</p>${S.adv?`<button class="btn sm" data-act="certImport" style="align-self:flex-start">Use my own certificate…</button>`:""}`);diagCard(el,c);if(c.os!=="synology")rdpCard(el)}
// logs to send for support (0.6.5): one zip per device, from wherever you are
function diagCard(el,c){if(!can("users.manage","*")&&!S.me.master)return;
 el.insertAdjacentHTML("beforeend",card("Diagnostics",`<p class="small">Something wrong on <b>${esc(c.node.name)}</b>? Download its logs and send the file to whoever helps you. It holds the service log, the last crash, the last update's result and a summary of the settings. No passwords, keys or tokens.</p>
 <div class="row"><button class="btn" data-act="diagLogs" data-arg="${esc(S.node)}">${svg("download",16)}Download logs of ${esc(c.node.name)}</button><button class="btn ghost" data-act="diagBundle">${svg("download",16)}Cluster summary</button><button class="btn ghost" data-act="applogShow">Show recent log</button></div><pre id="oapp2" class="mono small hide" style="max-height:40vh;overflow:auto;white-space:pre-wrap"></pre>
 ${c.os==="synology"?'<p class="xs muted">If Action Tunnel does not start on the NAS at all, use DSM: Package Center › Action Tunnel › View log. The Action Tunnel window in DSM also offers the logs while the agent is down.</p>':""}`))}
ACT.diagLogs=a=>{const u="/api/diag/logs"+(a&&S.me&&a!==S.me.node?"?node="+encodeURIComponent(a):"");const l=document.createElement("a");l.href=window.AT_FIX?AT_FIX(u):u;l.download="ActionTunnel-logs.zip";document.body.appendChild(l);l.click();l.remove();toast("Downloading the logs of "+nodeName(a)+". This is recorded in the audit log.",5000)};
ACT.applogShow=async()=>{const r=await nodeApi("/api/applog");const p=$("#oapp2");p.textContent=(r.lines||[]).slice(-200).join("\n")||"(empty)";p.classList.remove("hide")};
async function rdpCard(el){if(!can("remote.desktop",S.node))return;try{const r=await nodeApi("/api/rdp/status");const p=r.ports;
 el.insertAdjacentHTML("beforeend",card("Remote desktop",`<dl class="kv"><dt>Windows Remote Desktop</dt><dd>${p["3389"].open?'<span class="good">Accepting connections</span>':"Off"}</dd><dt>VNC</dt><dd>${p["5900"].open?'<span class="good">Accepting connections</span>':"Not installed or off"}</dd></dl>
 ${r.os==="windows"&&!p["3389"].open&&can("devices.config",S.node)?`<button class="btn" data-act="rdpEnable" data-arg="${esc(S.node)}" style="align-self:flex-start">Turn on Remote Desktop</button>`:""}`,"Other PCs and the phone app connect through Action Tunnel; the port is never opened to the internet."))}catch(e){}}
ACT.certImport=async()=>{await dialog({title:"Use my own certificate",body:'<p class="small">Paste a certificate and its private key in PEM format, for example one from Let\'s Encrypt for your dynamic DNS name. It takes effect at the next restart; phones learn the new fingerprint through the cluster.</p>',
 fields:[{key:"cert",label:"Certificate (BEGIN CERTIFICATE…, with the chain)",type:"textarea",wide:true},{key:"key",label:"Private key (BEGIN PRIVATE KEY…)",type:"textarea",wide:true}],ok:"Stage",
 onOk:async v=>{const r=await nodeApi("/api/node/cert","POST",{cert:v.cert,key:v.key});await refreshSite();toast("Staged. Restart from the Settings changed banner to use it.",6000)}})};

// Connection (0.6.5): two separate cards, each with its own Save.
//  1. This device: how it is reached, its port and adapters. Saved on the chosen device only.
//  2. The whole site: its internet name (dynamic DNS), the relay holder order and the VPN.
//     These are the same on every device, so they are not repeated per device.
// A port or mode change waits for a restart; the form shows the saved (waiting) value,
// not the running one, so a saved change never looks undone.
async function setConnection(el){const c=await nodeCfg(),n=c.node,me=nodeById(S.node)||{},pend=n.pending||{};
 const pv=(k,d)=>pend[k]&&pend[k].value!==undefined?pend[k].value:d;
 const mode0=pv("mode",n.mode),port0=pv("port",n.port),listen0=pv("listenIps",n.listenIps)||[];
 const holder=(S.site.nodes||[]).find(x=>x.relay)||{};
 const modes=[["lan","Home network only","Phones and PCs connect only while on the same network. Away from home they go through the Cluster Master, if one is set up."],["relay","Through the Cluster Master","Away from home, connections arrive at the Cluster Master ("+esc(holder.name||"the always-on agent")+"), which passes them on to this device over the home network. When this device is elsewhere it keeps one quiet connection to the Cluster Master for that. It opens no port to the internet."],
  ["direct","Direct, with automatic port mapping","The router opens this device's own port (UPnP). Away from home, connections come straight here; the fastest path. On a network that lets nothing in, such as a hotspot, they come through the Cluster Master."],["vpn","Only on the adapters I pick","Listen only on the adapters ticked under Local Network, for example a Tailscale or OpenVPN adapter. The cluster's own VPN does not need this."]];
 const chosenMode=()=>{const r=$("#fconn [name=mode]:checked");return r?r.value:mode0};
 const ticked=()=>[...document.querySelectorAll("#fconnl [data-listen]")].filter(i=>i.checked).map(i=>i.dataset.listen);
 const listenWarn=()=>{const m=chosenMode(),ips=ticked(),w=$("#lwarn");if(!w)return;
  const lan=(c.nets||[]).map(x=>x.ip),missLan=m==="vpn"&&ips.length&&!ips.some(ip=>lan.includes(ip));
  w.innerHTML=m!=="vpn"?"":!ips.length?`<div class="banner warn">${svg("warn",18)}<span class="grow small">Tick at least one adapter. With none ticked this device would listen everywhere, the same as the other modes.</span></div>`
   :missLan?`<div class="banner warn">${svg("warn",18)}<span class="grow small">No home-network adapter is ticked, so the Cluster Master and the cluster's VPN cannot reach this device over the home network: commands from phones away from home will fail. Tick ${esc((c.nets[0]||{}).name||"the home network adapter")} too.</span></div>`:"";
  $("#lbox").classList.toggle("hide",m!=="vpn"&&!S.adv)};
 const listenBody=()=>{const mode=chosenMode(),ips=ticked();return {mode,listenIps:mode==="vpn"||S.adv?ips:[]}};
 // Local Network: how the device listens at home
 FORMS.fconnl=async v=>{const lb=listenBody();if(lb.mode==="vpn"&&!lb.listenIps.length){toast("Pick at least one adapter to listen on");return}
  const body={listenIps:lb.listenIps,deviceType:v.deviceType||""};
  if(me.os==="windows")body.fwPrivateOnly=!v.fwPublic;
  if(v.webUiScheme!==undefined)body.webUiScheme=v.webUiScheme;
  await saveNode(body);route()};
 // Over Internet: how the device is reached away from home
 FORMS.fconn=async v=>{const lb=listenBody();if(lb.mode==="vpn"&&!lb.listenIps.length){toast("Pick at least one adapter to listen on (under Local Network)");return}
  const port=+v.port||port0;if(port<1024||port>65535){toast("Choose a port from 1024 to 65535");return}
  const clash=(S.site.nodes||[]).find(x=>x.id!==S.node&&x.port===port&&x.publicIp&&x.publicIp===me.publicIp&&!(+v.publicPort));
  if(clash&&!await confirmDo(`<b>${esc(clash.name)}</b> already uses port ${port} behind the same router. That works on the home network, but only one of them can have that port opened on the router. Use it anyway?`,"Use it"))return;
  const body=Object.assign(lb,{upnp:v.upnp,port,publicPort:+v.publicPort||0,laptop:!!v.laptop});
  if(v.laptop||S.adv){Object.assign(body,{ddnsProvider:v.ddnsProvider||"",ddnsDomain:(v.ddnsDomain||"").trim(),ddnsToken:v.ddnsToken||""});if(v.ddnsUrl!==undefined)body.ddnsUrl=v.ddnsUrl;if(v.ddnsUser!==undefined)body.ddnsUser=v.ddnsUser.trim()}
  if(S.adv&&v.publicIpUrl!==undefined)body.publicIpUrl=v.publicIpUrl;
  await saveNode(body);route()};
 const pendNote=k=>pend[k]?`<span class="xs warn">Saved: ${esc(pend[k].now)}. Running ${esc(pend[k].before)} until ${esc(n.name)} restarts.</span>`:"";
 el.innerHTML=`${catHead("Local Network",`How <b>${esc(n.name)}</b> is reached at home: by the cluster's other devices, by apps on the home network and over the cluster's VPN. Nothing here opens anything to the internet. These settings belong to ${esc(n.name)} only; pick another device above, or <b>Cluster</b> for what the whole cluster shares.`,"hub")}
 <section class="card"><h3>At home</h3><form class="col" id="fconnl">
 <div id="lbox" class="col ${mode0==="vpn"||S.adv?"":"hide"}" style="gap:4px"><span class="small muted">Listen on (only for “Only on the adapters I pick”, under Over Internet)</span>${c.interfaces.map(i=>`<label class="chk"><input type="checkbox" data-listen="${esc(i.ip)}" ${listen0.includes(i.ip)?"checked":""}><span>${esc(i.name)} · ${esc(i.ip)}${i.vpn?' <span class="pill acc">VPN</span>':""}</span></label>`).join("")}${pendNote("listenIps")}<div id="lwarn"></div></div>
 ${me.os==="windows"?fieldHTML({key:"fwPublic",label:"Accept connections on networks Windows calls Public too (every connection is encrypted and pinned)",type:"check",value:!n.fwPrivateOnly}):""}
 ${fieldHTML({key:"deviceType",label:"Device type (a laptop holds the Cluster Master role only when no other device is on)",type:"select",value:n.deviceType||"",options:[["","Automatic: "+({nas:"NAS",server:"Server",desktop:"Desktop",laptop:"Laptop"}[c.autoType]||"Desktop")],["nas","NAS"],["server","Server"],["desktop","Desktop"],["laptop","Laptop"]]})}
 ${me.os==="synology"?fieldHTML({key:"webUiScheme",label:"DSM opens with",type:"select",value:n.webUiScheme||"",options:[["","As DSM is set up (HTTPS when it is on)"],["https","HTTPS (port 5001)"],["http","HTTP (port 5000)"]]}):""}
 <button class="btn pri" style="align-self:flex-start" data-act="formSave" data-arg="fconnl">Save for ${esc(n.name)}</button></form></section>
 ${nicCard(c,n)}
 <section class="card"><h3>Home network of ${esc(n.name)}</h3>${c.nets.map(x=>`<p class="small">${esc(x.name)} · ${esc(x.ip)}/${x.mask} · MAC ${esc(x.mac)}</p>`).join("")}<p class="small muted">Found automatically. A device discovery missed can be added in Admin › Devices or Admin › Storage.</p></section>
 ${catHead("Over Internet",`How <b>${esc(n.name)}</b> is reached away from home: through the Cluster Master, straight through the router, or not at all. The cluster's internet name, its HTTPS certificate and the front door are under <a href="#/settings/cluster">Cluster › Connection</a>.`,"globe")}
 <section class="card"><h3>Away from home</h3><form class="col" id="fconn">
 ${modes.map(m=>`<label class="row nowrap card" style="flex-direction:row;align-items:flex-start;padding:12px;cursor:pointer;gap:12px;${mode0===m[0]?"border-color:var(--accent)":""}"><input type="radio" name="mode" value="${m[0]}" ${mode0===m[0]?"checked":""} style="accent-color:var(--accent)"><div><b>${m[1]}</b><p class="small muted">${m[2]}</p></div></label>`).join("")}
 ${pendNote("mode")}
 ${fieldHTML({key:"upnp",label:"Open the port on the router automatically (UPnP, NAT-PMP)",type:"check",value:n.upnp})}
 ${fieldHTML({key:"laptop",label:"This device is a laptop: often away from home, so it is reached at its own address, not through the home network",type:"check",value:!!n.laptop})}
 <div class="row end">${[{key:"port",label:"Port on "+n.name+" (restart needed)",type:"number",value:port0,min:1024,max:65535},{key:"publicPort",label:"Outside port on the router, if different",type:"number",value:n.publicPort||""}].map(fieldHTML).join("")}</div>${pendNote("port")}
 <div id="ownname" class="adv col ${n.laptop||S.adv?"":"hide"}"><p class="small muted">${esc(n.name)}'s own internet name: only for a device away from home (a laptop, or a second home). Leave it empty to use the cluster's name (Cluster › Connection).</p><div class="row end">${[{key:"ddnsDomain",label:"Own internet name",value:n.ddnsDomain,placeholder:"laptop.duckdns.org"},].map(fieldHTML).join("")}<div class="row end" id="nodeddns" style="display:contents">${ddnsBoxes(NODE_DDNS_K,{prov:n.ddnsProvider,user:n.ddnsUser,tok:n.ddnsToken,url:n.ddnsUrl},false)}</div>
  ${S.adv?fieldHTML({key:"publicIpUrl",label:"Public IP lookup address (when the router gives none)",value:n.publicIpUrl,placeholder:"https://api.ipify.org",wide:true}):""}</div></div>
 <button class="btn pri" style="align-self:flex-start" data-act="formSave" data-arg="fconn">Save for ${esc(n.name)}</button></form></section>
 <section class="card" id="reachc"><h3>Reachability test</h3><p class="empty">Checking…</p></section>`;
 const f=$("#fconn");f.addEventListener("change",e=>{if(e.target.name==="mode"){f.querySelectorAll("[name=mode]").forEach(r=>r.closest("label").style.borderColor=r.checked?"var(--accent)":"")}
  if(e.target.name==="laptop")$("#ownname").classList.toggle("hide",!e.target.checked&&!S.adv);listenWarn()});$("#fconnl").addEventListener("change",listenWarn);listenWarn();ddnsWire(f,$("#nodeddns"),NODE_DDNS_K,{prov:n.ddnsProvider,user:n.ddnsUser,tok:n.ddnsToken,url:n.ddnsUrl},false);
 nicWire(c);
 const showReach=r=>{$("#reachc").innerHTML=`<div class="row between"><h3>Reachability test · ${esc(n.name)}</h3>${can("devices.config",S.node)?`<button class="btn sm" data-act="reachReset" title="Forget the last attempt and start again from the settings saved above">${svg("refresh",16)}Check again with these settings</button>`:""}</div>
  ${r.netWarning?`<div class="banner warn">${svg("warn",18)}<span class="grow">${esc(r.netWarning)}</span></div>`:""}<dl class="kv"><dt>Public address</dt><dd>${esc(r.publicIp||r.routerIp||"unknown")}</dd><dt>Router port mapping</dt><dd>${r.mapped?`<span class="good">Open on port ${r.port}</span>`:r.upnp?`<span class="warn">Not mapped</span> <span class="small muted">${esc(r.mapError||r.routerError||"")}</span>`:"Off"}</dd><dt>Port on ${esc(n.name)}</dt><dd>${n.port}${pend.port?` <span class="warn small">(${esc(pend.port.now)} after a restart)</span>`:""}</dd><dt>Cluster Master</dt><dd>${esc(nodeName(r.relayHolder))}${r.relayHolder===S.node?" (this device)":""}</dd></dl>
  ${!r.mapped&&n.mode!=="lan"?`<details><summary class="small">Show manual router steps</summary><ol class="small"><li>Open your router's settings page (often http://${esc(((c.nets[0]||{}).ip||"").replace(/\.\d+$/,".1"))}).</li><li>Find Port forwarding (sometimes under NAT, Virtual servers or Firewall).</li><li>Forward TCP port ${n.port} to ${esc(nicPicked(c,"internet")||(c.nets[0]||{}).ip||"this device")} port ${n.port}.</li><li>Save, then check here again. Behind carrier-grade NAT (common on mobile broadband) nothing at home can accept connections; use VPN mode or a relay outside the home.</li></ol></details>`:""}
  <p class="xs muted">${r.checked?"Last checked "+ago(r.checked):""}${r.reset?" · started over "+ago(r.reset):""}</p>`};
 S.showReach=showReach;nodeApi("/api/tools/reach").then(showReach).catch(()=>{})}

// ---------- 0.9.3: functions split between the adapters of a Cluster Master ----------
const NIC_ROLES=[["home","Cluster traffic and file transfers at home","The address the cluster's other devices try first."],
 ["internet","From the internet (router forwards)","Where the router sends this device's port, the front door (443), relayed web pages and the remote screen relay."],
 ["vpn","VPN (47112, UDP and TCP)","Where the router sends the cluster's VPN."],["voice","Voice (TCP 64738)","Where the router sends outside Mumble apps."]];
const nicPicked=(c,role)=>{const ip=((c.node||{}).nicRoles||{})[role];return ip&&(c.nets||[]).some(x=>x.ip===ip)?ip:""};
function nicCard(c,n){const nets=c.nets||[],st=S.site.settings||{},isMaster=S.site.relay===S.node||S.site.secondary===S.node||(st.relayOrder||[]).slice(0,2).includes(S.node);
 if(nets.length<2||(!isMaster&&!S.adv))return"";
 const name=ip=>{const x=nets.find(y=>y.ip===ip);return x?`${x.name} · ${x.ip}`:ip},def=c.defaultIp&&nets.some(x=>x.ip===c.defaultIp)?c.defaultIp:"";
 const opts=[["","Automatic"+(def?` (now ${name(def)})`:"")]].concat(nets.map(x=>[x.ip,`${x.name} · ${x.ip}`]));
 return `<section class="card"><h3>Dual NIC (Split Functions)</h3><p class="small muted">${esc(n.name)} has ${nets.length} network adapters. ${isMaster?"As a Cluster Master it":"It"} can keep functions apart, for example the internet and the VPN on LAN 1 and the cluster's own traffic and file transfers on LAN 2. Automatic: the adapter the router is reached through.</p>
 <form class="col" id="fnic"><div class="row end">${NIC_ROLES.map(r=>fieldHTML({key:"nic_"+r[0],label:r[1],type:"select",value:nicPicked(c,r[0]),options:opts,help:r[2]})).join("")}</div><div id="nicwarn"></div>
 <p class="xs muted">Saving moves the router's port mappings to the adapters picked straight away: the UPnP mappings, and the front door's port forward made through the ASUS router addon ${asusBadge()}. A forward you set by hand on the router must be changed there.</p>
 <button class="btn pri" style="align-self:flex-start" data-act="formSave" data-arg="fnic">Save for ${esc(n.name)}</button></form></section>`}
function nicWire(c){const f=$("#fnic");if(!f)return;const nets=c.nets||[],def=c.defaultIp||"";
 const warn=()=>{const v=formValues(f),out=[...new Set(["internet","vpn","voice"].map(r=>v["nic_"+r]).filter(Boolean))].filter(ip=>def&&ip!==def),nm=ip=>(nets.find(x=>x.ip===ip)||{}).name||ip;
  $("#nicwarn").innerHTML=out.length?`<div class="banner warn">${svg("warn",18)}<span class="grow small">Replies to the internet leave by <b>${esc(nm(def))}</b> (the default gateway), not by ${out.map(x=>"<b>"+esc(nm(x))+"</b>").join(" or ")}. Connections from outside would come in on one adapter and their answers leave by the other, which routers drop (the VPN failed this way). Set the default gateway to ${esc(nm(out[0]))}'s network on the device (DSM: Control Panel › Network › General › Advanced), or pick ${esc(nm(def))} here.</span></div>`:""};
 f.addEventListener("change",warn);warn();
 FORMS.fnic=async v=>{const m={};NIC_ROLES.forEach(r=>{if(v["nic_"+r[0]])m[r[0]]=v["nic_"+r[0]]});await saveNode({nicRoles:m});toast("Saved. The router's port mappings move to the adapters picked now.");route()}}

// ---------- after 1.0.0: free dynamic DNS services (ddns_providers.go) ----------
// Each: name, example name, sign-up page, sign-in page, where the secret is, the boxes it
// needs (user, token, a separate API key for certificates) and whether it can prove the
// name for the HTTPS certificate (TXT records through its API).
const DDNS_PROVS=[
 {id:"duckdns",name:"Duck DNS",eg:"myhome.duckdns.org",free:"5 names under duckdns.org",signup:"https://www.duckdns.org/",login:"https://www.duckdns.org/",tok:"Token",where:"Sign in with Google, GitHub or another account; the token is at the top of your duckdns.org page.",txt:1},
 {id:"desec",name:"deSEC",eg:"myhome.dedyn.io",free:"names under dedyn.io, or your own domain",signup:"https://desec.io/signup",login:"https://desec.io/login",keys:"https://desec.io/tokens",tok:"Token",where:"Sign up with an email address and create the dedyn.io name there; the token is shown once when the account is made (more under Token Management).",txt:1},
 {id:"dynu",name:"Dynu",eg:"myhome.freeddns.org",free:"4 names under Dynu's domains (freeddns.org, ddnsfree.com and more)",signup:"https://www.dynu.com/en-US/ControlPanel/CreateAccount",login:"https://www.dynu.com/en-US/ControlPanel",keys:"https://www.dynu.com/en-US/ControlPanel/APICredentials",user:"Dynu user name",tok:"Dynu password (or IP update password)",key:"API key (for the certificate)",where:"Add the name under DDNS Services. The certificate needs the API key from Control Panel › API Credentials.",txt:1},
 {id:"dynv6",name:"dynv6",eg:"myhome.dynv6.net",free:"names under dynv6.net, v6.rocks and more",signup:"https://dynv6.com/users/sign_up",login:"https://dynv6.com/users/sign_in",keys:"https://dynv6.com/keys",tok:"HTTP token",where:"Create a zone (your name), then copy an HTTP token from Keys.",txt:1},
 {id:"ipv64",name:"IPv64",eg:"myhome.home64.de",free:"names under home64.de, any64.de and more",signup:"https://ipv64.net/account",login:"https://ipv64.net/account",keys:"https://ipv64.net/dyndns",tok:"Domain update token",key:"Account API key (for the certificate)",where:"Create the name under DynDNS; its update token is on that page, the account API key is under Account.",txt:1},
 {id:"freemyip",name:"FreeMyIP",eg:"myhome.freemyip.com",free:"names under freemyip.com, no account",signup:"https://freemyip.com/",login:"https://freemyip.com/",tok:"Token",where:"Type the name you want on freemyip.com and claim it; it shows the token (no account or email).",txt:1},
 {id:"cloudflare",name:"Cloudflare (your own domain)",eg:"home.example.com",free:"your own domain on Cloudflare's free plan",signup:"https://dash.cloudflare.com/sign-up",login:"https://dash.cloudflare.com/login",keys:"https://dash.cloudflare.com/profile/api-tokens",tok:"API token (Zone › DNS › Edit)",where:"Add your domain to Cloudflare, then make an API token with the Edit zone DNS template for it.",txt:1},
 {id:"noip",name:"No-IP",eg:"myhome.ddns.net",free:"3 names (the free plan asks you to confirm them every 30 days)",signup:"https://www.noip.com/sign-up",login:"https://www.noip.com/login",keys:"https://my.noip.com/dynamic-dns",user:"No-IP user name or email (or a DDNS key's user name)",tok:"Password (or the DDNS key's password)",where:"Create the hostname under Dynamic DNS. No-IP's free plan cannot prove the name for a certificate through DNS: the certificate uses port 443 or 80 instead."},
 {id:"freedns",name:"FreeDNS (afraid.org)",eg:"myhome.mooo.com",free:"names under thousands of shared domains",signup:"https://freedns.afraid.org/signup/",login:"https://freedns.afraid.org/zc.php?step=1",keys:"https://freedns.afraid.org/dynamic/v2/",tok:"Update token (or the whole v2 update link)",where:"Add a subdomain, then on Dynamic DNS › v2 copy its update link; the token is the part after /u/. The certificate uses port 443 or 80."},
 {id:"ydns",name:"YDNS",eg:"myhome.ydns.eu",free:"names under ydns.eu",signup:"https://ydns.io/signup",login:"https://ydns.io/login",keys:"https://ydns.io/user/api",user:"API user name",tok:"API secret",where:"Add the host, then copy the API user name and secret from the API page. The certificate uses port 443 or 80."},
 {id:"url",name:"Custom update address",tok:"",where:"Any service that updates by opening an address: type it with {ip} where the address goes."}];
function ddnsProv(id){return DDNS_PROVS.find(p=>p.id===id)}
const SITE_DDNS_K={prov:"siteDdnsProv",user:"siteDdnsUser",tok:"siteDdnsToken",key:"siteDdnsKey",url:"siteDdnsUrl"},NODE_DDNS_K={prov:"ddnsProvider",user:"ddnsUser",tok:"ddnsToken",url:"ddnsUrl"};
// the DDNS boxes of a form: k = the boxes' names {prov, name?, user, tok, key?, url}, cur = saved values
function ddnsBoxes(k,cur,site){const p=ddnsProv(cur.prov),set=x=>x==="set"?" (saved; type to replace)":"";
 const opts=[["","My router or another service"]].concat(DDNS_PROVS.map(x=>[x.id,x.name]));
 let h=fieldHTML({key:k.prov,label:"Kept up to date by",type:"select",value:cur.prov||"",options:opts});
 if(p&&p.user)h+=fieldHTML({key:k.user,label:p.user,value:cur.user||""});
 if(p&&p.tok)h+=fieldHTML({key:k.tok,label:p.tok+set(cur.tok),type:"password",value:"",autocomplete:"new-password"});
 if(p&&p.key&&site&&k.key)h+=fieldHTML({key:k.key,label:p.key+set(cur.key),type:"password",value:"",autocomplete:"new-password"});
 if(p&&p.id==="url")h+=fieldHTML({key:k.url,label:"Custom update address ({ip} is replaced)",value:cur.url||"",wide:true});
 if(p&&p.id!=="url")h+=`<div class="col" style="flex-basis:100%;gap:4px"><p class="xs muted">${esc(p.name)}: free, ${esc(p.free)}. ${esc(p.where)}${p.eg?` Example name: <span class="mono">${esc(p.eg)}</span>.`:""}${site&&p.txt?" The HTTPS certificate below can use this same sign-in, with no router port open.":""}</p>
  <div class="row" style="gap:6px">${p.signup===p.login?`<a class="btn sm" href="${esc(p.signup)}" target="_blank" rel="noopener">${svg("globe",14)} Open ${esc(p.name)}</a>`:`<a class="btn sm" href="${esc(p.signup)}" target="_blank" rel="noopener">${svg("globe",14)} Sign up</a><a class="btn sm" href="${esc(p.login)}" target="_blank" rel="noopener">Sign in</a>`}${p.keys?`<a class="btn sm" href="${esc(p.keys)}" target="_blank" rel="noopener">${p.key?"Keys":"Where to find the "+esc(p.tok.split(" (")[0].toLowerCase())}</a>`:""}${site&&p.txt&&(S.site.settings||{}).ddnsProvider===p.id&&cur.tok==="set"?`<button type="button" class="btn sm pri" data-act="ddnsCert">${svg("lock",14)} Get the HTTPS certificate through ${esc(p.name)}</button>`:""}</div></div>`;
 return h}
// redraws the boxes when the service changes, keeping what was typed
function ddnsWire(form,box,k,cur,site){if(!form||!box)return;form.addEventListener("change",e=>{if(e.target.name!==k.prov)return;const v=formValues(box);
 const c=Object.assign({},cur,{prov:v[k.prov]||""});if(v[k.user]!==undefined)c.user=v[k.user];if(v[k.url]!==undefined)c.url=v[k.url];
 box.innerHTML=ddnsBoxes(k,c,site);[k.tok,k.key].forEach(n=>{if(n&&v[n]){const i=box.querySelector(`[name="${n}"]`);if(i)i.value=v[n]}})})}

// one click: the cluster certificate from Let's Encrypt, proven through the internet name's service
ACT.ddnsCert=async(a,b,e)=>{e&&e.preventDefault();const cfg=(typeof CCR!=="undefined"&&CCR.r&&CCR.r.cfg)||{};
 const body=Object.assign({},cfg,{src:"acme",acmeChal:"ddns",acmeCa:cfg.src==="acme"&&cfg.acmeCa?cfg.acmeCa:"letsencrypt"});
 if(!await confirmDo("Get the cluster's HTTPS certificate from "+(body.acmeCa==="letsencrypt"?"Let's Encrypt":"the certificate authority")+" now, proving the name through the internet name's DNS service? It replaces the certificate source picked under HTTPS certificate.","Get it"))return;
 b.disabled=true;try{await api("/api/clustercert","POST",body);toast("Saved. Asking for the certificate; this can take a few minutes",8000);setTimeout(()=>{ccertLoad();if($("#fdoor"))fdoorLoad()},4000)}catch(err){toast(err.message,8000)}finally{b.disabled=false}};

// ---------- 0.9.3: Settings › Cluster › Connection ----------
async function setClusterConn(el){const st=S.site.settings||{},holder=(S.site.nodes||[]).find(x=>x.relay)||{},um=can("users.manage","*");
 const save=async ss=>{await api("/api/site/settings","POST",ss);await refreshSite();toast("Saved for the whole cluster");route()};
 FORMS.fcllan=v=>save({vpnOff:!v.vpnOn,mumbleOff:!v.mumbleOn,voiceTunnel:v.voiceTunnel||""});
 FORMS.fclnet=v=>{const ss={ddns:(v.siteDdns||"").trim().toLowerCase(),ddnsProvider:v.siteDdnsProv||"",outPorts:{voice:+v.outVoice||0,vpn:+v.outVpn||0,turn:+v.outTurn||0}};
  if(v.siteDdnsUrl!==undefined)ss.ddnsUrl=v.siteDdnsUrl;if(v.siteDdnsUser!==undefined)ss.ddnsUser=v.siteDdnsUser.trim();
  if(v.siteDdnsToken)ss.ddnsToken=v.siteDdnsToken;if(v.siteDdnsKey)ss.ddnsKey=v.siteDdnsKey;if(v.webInternet!==undefined)ss.webInternet=!!v.webInternet;return save(ss)};
 el.innerHTML=`${catHead("Local Network","What the cluster offers at home and to its own devices: the cluster's VPN, which puts phones and PCs away from home on the home network as if they were there, and voice chat. Devices find each other on the home network by themselves; a device's own adapters (and, on a Cluster Master with two, which one does what) are under that device's Connection tab.","hub")}
 ${um?`<section class="card"><h3>Services for the home network</h3><form class="col" id="fcllan">
 ${fieldHTML({key:"vpnOn",label:"VPN for the cluster's accounts, served by the Cluster Master (port 47112, UDP and TCP). Phones and PCs get an address in 100.88.x.x from it.",type:"check",value:!st.vpnOff})}
 ${fieldHTML({key:"mumbleOn",label:"Voice chat (Mumble) served by the Cluster Master (TCP 64738, home network and VPN). Turn off if you run your own Mumble server there.",type:"check",value:!st.mumbleOff})}
 ${fieldHTML({key:"voiceTunnel",label:"Guest links for voice, chat and Watch Together: zero-account tunnel",type:"select",value:st.voiceTunnel||"",options:[["","Off: links use the internet name (router ports or the front door)"],["cloudflare","Cloudflare Quick Tunnel (free, no account, no router port)"],["localhostrun","localhost.run (free, no account, no router port)"]]})}
 <p class="xs muted" style="margin-top:-4px">With a tunnel on, the Invite button's links (voice and its text chat) work from anywhere without opening ports on the router. The tunnel runs only while a link is in force, and its address changes when the voice server's device restarts, so links made before that stop working.</p>
 <button class="btn pri" style="align-self:flex-start" data-act="formSave" data-arg="fcllan">Save for the whole cluster</button></form></section>`:""}
 <section class="card"><h3>Home network adapters of the Cluster Masters</h3>${[S.site.relay,S.site.secondary].filter((x,i,l)=>x&&l.indexOf(x)===i).map(id=>{const x=nodeById(id)||{},ns=x.nets||[];
  return `<p class="small"><b>${esc(x.name||id)}</b>${id===S.site.relay?' <span class="pill acc xs">Cluster Master</span>':' <span class="pill xs">Secondary</span>'} · ${ns.map(y=>esc(y.name+" "+y.ip)).join(", ")||"no addresses known"}${ns.length>1?` · <a href="#/settings/connection" data-act="setDev" data-arg="${esc(id)}">Dual NIC (Split Functions)</a>`:""}</p>`}).join("")||'<p class="small muted">No Cluster Master yet.</p>'}</section>
 <section class="card" id="sroutes"><h3>Other home networks (static routes)</h3><p class="empty">Loading…</p></section>
 ${catHead("Play Together","What guests hear when a PC of the cluster is shared with them.","play")}
 ${playExcludeCard(st.playExclude||[])}
 ${catHead("Over Internet","How people and apps reach the cluster away from home: its internet name and the HTTPS certificate that proves it, the ports the router passes on, the front door, and signing in to the web interface from the internet.","globe")}
 <section class="card"><h3>Internet name (DDNS)</h3><p class="small muted">Your home's internet address changes now and then. An internet name (dynamic DNS, or DDNS, like <span class="mono">myhome.asuscomm.com</span>) always points to the current one, so phones and PCs away from home can still find the cluster. You get the name from your router (ASUS calls it DDNS) or from a free service. If the router keeps it up to date, leave "My router or another service"; otherwise pick the service, and the Cluster Master keeps the name pointed home.</p><form class="col" id="fclnet">
 <div class="row end">${fieldHTML({key:"siteDdns",label:"Internet name of the cluster",value:st.ddns||holder.ownDdns||"",placeholder:(ddnsProv(st.ddnsProvider)||{}).eg||"myhome.asuscomm.com"})}<div class="row end" id="siteddns" style="display:contents">${ddnsBoxes(SITE_DDNS_K,{prov:st.ddnsProvider,user:st.ddnsUser,tok:st.ddnsToken,key:st.ddnsKey,url:st.ddnsUrl},true)}</div></div>
 <details class="col" ${Object.values(st.outPorts||{}).some(x=>x)?"open":""}><summary class="small"><b>Outside ports</b> (only when you forwarded a port on the router to a different number)</summary>
 <p class="xs muted">The router does the forwarding; these boxes only tell Action Tunnel what number you picked there, so it can give that number to devices away from home. Example: if the router sends outside port 50000 to the Cluster Master's 64738, type 50000 under Voice. When the router passes the same number through, or Action Tunnel opened the port itself (UPnP or the ASUS router addon), leave the box empty. Each device's own command port is under its Connection tab.</p>
 <div class="row end">${[{key:"outVoice",label:"Voice (TCP, inside 64738)",type:"number",value:(st.outPorts||{}).voice||"",min:1,max:65535},{key:"outVpn",label:"VPN (UDP and TCP, inside 47112)",type:"number",value:(st.outPorts||{}).vpn||"",min:1,max:65535},{key:"outTurn",label:"Remote screen relay (UDP, inside "+((holder.port||47110)+4)+")",type:"number",value:(st.outPorts||{}).turn||"",min:1,max:65535}].map(fieldHTML).join("")}</div></details>
 ${fieldHTML({key:"webInternet",label:"Allow the web interface from the internet (HTTPS, sign-in still required)",type:"check",value:st.webInternet,adv:true})}
 <button class="btn pri" style="align-self:flex-start" data-act="formSave" data-arg="fclnet">Save for the whole cluster</button></form></section>
 <section class="card" id="ccert"><h3>HTTPS certificate</h3><p class="empty">Loading…</p></section>
 <section class="card" id="fdoor"><h3>Front Door (Reverse Proxy)</h3><p class="empty">Loading…</p></section>
 ${um?`<section class="card" id="ipbans"><h3>Blocked internet addresses</h3><p class="empty">Loading…</p></section><section class="card" id="floodg"><h3>Flood protection</h3><p class="empty">Loading…</p></section>`:""}`;
 ddnsWire($("#fclnet"),$("#siteddns"),SITE_DDNS_K,{prov:st.ddnsProvider,user:st.ddnsUser,tok:st.ddnsToken,key:st.ddnsKey,url:st.ddnsUrl},true);
 playExcludeWire(st.playExclude||[],save);
 ccertLoad();fdoorLoad();sroutesLoad();if($("#ipbans"))ipbansLoad();if($("#floodg"))floodgLoad()}

// ---------- Play Together's Exclude Audio List ----------
const playExcludeCard=list=>`<section class="card" id="plexcl"><h3>Exclude Audio List</h3><p class="small muted">Guests never hear these programs, so calls on the sharing PC stay private. It does not cover a call held in a web browser, and choosing one program under Sound in the room overrides the list. A change applies the next time a room is opened.</p>
 <div class="col" style="gap:4px">${list.map((n,i)=>`<div class="row nowrap trow" style="gap:8px"><span class="grow small">${esc(n)}</span><button type="button" class="btn sm ghost" data-rm="${i}" aria-label="Remove ${esc(n)}" title="Remove">${svg("x",14)}</button></div>`).join("")||'<p class="small muted">Nothing is left out.</p>'}</div>
 <form class="row nowrap" style="gap:8px;margin-top:10px"><input class="grow" name="n" maxlength="64" placeholder="Program name, e.g. Discord.exe" aria-label="Program to leave out" autocomplete="off"><button class="btn" type="submit">Add</button></form>
 <button type="button" class="btn sm ghost" data-defaults style="align-self:flex-start;margin-top:8px">Restore the built-in list</button></section>`;
function playExcludeWire(list,save){const el=$("#plexcl");if(!el)return;const set=v=>save({playExclude:v}).catch(e=>toast(e.message,6000));
 el.querySelectorAll("[data-rm]").forEach(b=>b.onclick=()=>set(list.filter((x,i)=>i!==+b.dataset.rm)));
 el.querySelector("[data-defaults]").onclick=()=>set(null);
 el.querySelector("form").onsubmit=e=>{e.preventDefault();const n=e.target.n.value.trim();if(n)set([...list,n])}}

// ---------- 0.9.3: Settings › Cluster › Cluster Masters ----------
async function setClusterMasters(el){const st=S.site.settings||{};
 FORMS.fmast=async v=>{const ss={relayOrder:[v.relayOrder,v.relayFallback].filter((x,i,l)=>x&&l.indexOf(x)===i),allowOtherMaster:!!v.allowOtherMaster};if(v.laptopMaster!==undefined)ss.laptopMaster=!!v.laptopMaster;
  if((S.site.svcRoles||[]).length){const r={};S.site.svcRoles.forEach(x=>{if(v["role_"+x.role]==="secondary")r[x.role]="secondary"});ss.svcRoles=r}
  await api("/api/site/settings","POST",ss);await refreshSite();toast("Saved for the whole cluster");route()};
 el.innerHTML=`<section class="card"><h3>Cluster Masters</h3><p class="small muted">The Cluster Master relays connections from away from home, runs the VPN and voice chat and keeps the internet name and certificate. The preferred one holds the role while it is on; the fallback (the Secondary) takes over while it is off.</p><form class="col" id="fmast">
 <div class="row end">${[{key:"relayOrder",label:"Preferred Cluster Master",type:"select",value:(st.relayOrder||[])[0]||"",options:[["","Automatic (always-on agent first)"]].concat(S.site.nodes.map(x=>[x.id,x.name+devTypeLabel(x)]))},
  {key:"relayFallback",label:"Fallback Cluster Master (when the preferred one is off)",type:"select",value:(st.relayOrder||[])[1]||"",options:[["","Automatic"]].concat(S.site.nodes.map(x=>[x.id,x.name+devTypeLabel(x)]))}].map(fieldHTML).join("")}</div>
 ${fieldHTML({key:"allowOtherMaster",label:"Allow other devices to become Cluster Master if all listed Cluster Masters are offline for 5 minutes (off: only the listed Cluster Masters hold the role and open router ports; devices on your local network can still connect directly)",type:"check",value:!!st.allowOtherMaster})}
 ${S.me.master&&S.site.nodes.some(x=>(x.type||(x.laptop||x.portable?"laptop":""))==="laptop")?fieldHTML({key:"laptopMaster",label:"Let laptops be the Cluster Master (off: a laptop takes over only when no other device is on, because laptops are the devices most often stolen)",type:"check",value:!!st.laptopMaster}):""}
 ${secReadyBox()}
 ${S.site.holdBack?`<p class="small warn">${svg("warn",14)} <b>${esc(S.site.holdBack.holderName)} holds the role, not ${esc(S.site.holdBack.primaryName)}</b>: ${esc(S.site.holdBack.why)}.${S.site.holdBack.fix?" "+esc(S.site.holdBack.fix):""}</p>`:""}
 ${roleBox()}
 <button class="btn pri" style="align-self:flex-start" data-act="formSave" data-arg="fmast">Save for the whole cluster</button></form></section>`}
// 0.7.4: which Cluster Master runs each shared service. Primary = the Cluster Master (the relay, always);
// secondary = the second device in the relay order, used while it is online, else the Cluster Master.
// 0.9.2: whether the Secondary Cluster Master could take over now, with each check
function secReadyBox(){const r=S.site.secReady;if(!r)return"";
 const ic={ok:["check","good"],warn:["warn","warn"],bad:["x","crit"]},head=r.holding?`${esc(r.name)} holds the role now`:r.id?{ok:`${esc(r.name)} is ready to take over`,warn:`${esc(r.name)} can take over, with limits`,bad:`${esc(r.name)} is not ready to take over`}[r.level]:"No Secondary Cluster Master";
 return `<details class="card" style="padding:10px 12px" ${r.level!=="ok"?"open":""}><summary><span class="${ic[r.level][1]}">${svg(ic[r.level][0],14)}</span> <b class="small">Secondary Cluster Master: ${head}</b> <span class="xs muted">· takes over when ${esc(r.holderName)} is off</span></summary>
 <ul class="small" style="margin:6px 0 0;padding-left:4px;list-style:none;display:flex;flex-direction:column;gap:4px">${(r.checks||[]).map(c=>`<li class="row nowrap" style="gap:6px;align-items:flex-start"><span class="${ic[c.level][1]}" style="flex:none;margin-top:2px">${svg(ic[c.level][0],13)}</span><span>${esc(c.text)}</span></li>`).join("")}</ul>
 <p class="xs muted" style="margin:6px 0 0">Checked by ${esc(nodeName(S.site.self))} ${esc(ago(r.t))}. Choose the device with “Fallback Cluster Master” above.</p></details>`}
function roleBox(){const rs=S.site.svcRoles||[];if(!rs.length)return"";const pn=nodeName(S.site.relay),sn=S.site.secondary?nodeName(S.site.secondary):"";
 return `<details class="card" style="padding:10px 12px" ${rs.some(r=>r.on==="secondary")?"open":""}><summary><b class="small">Split services between the Cluster Masters</b> <span class="xs muted">· all on the primary unless you change it</span></summary>
 <p class="small muted" style="margin:6px 0">The primary Cluster Master (now ${esc(pn)}) keeps the relay. Services moved to the secondary${sn?` (now ${esc(sn)})`:""} run there while it is online and come back to the primary when it is not. The secondary is the fallback chosen above${sn?"":"; none is set or known yet"}.</p>
 <div class="row end">${rs.map(r=>fieldHTML({key:"role_"+r.role,label:r.name+(r.holder?` · now ${nodeName(r.holder)}`:""),type:"select",value:r.on,options:[["primary","Primary Cluster Master"],["secondary","Secondary Cluster Master"]]})).join("")}</div>
 <p class="xs muted">VPN on the secondary: the router must forward port 47112 (UDP and TCP) to the secondary too, and phones and PCs may need their VPN profile fetched again after it moves.</p></details>`}
// ---------- 0.9.3: the cluster's HTTPS certificate (Cluster › Connection, and the VPN page) ----------
const CCR={};
async function ccertLoad(){const els=["#ccert","#vpncert"].map(s=>$(s)).filter(Boolean);if(!els.length)return;const h=(S.site.nodes||[]).find(n=>n.relay);
 try{CCR.r=await api("/api/clustercert","GET",undefined,h&&h.id)}catch(e){els.forEach(el=>el.innerHTML=`<h3>HTTPS certificate</h3><div class="banner warn">${esc(e.message)}</div>`);return}
 if($("#ccert"))ccertDraw();if($("#vpncert"))vpnCertDraw()}
const ccSlotLine=(s,r)=>{if(!s||!s.notAfter)return `<span class="warn">None yet</span>${s&&s.err?`<br><span class="warn small">${esc(s.err)}</span>`:""}`;
 const rn=id=>{const x=(r.routers||[]).find(y=>y.id===id);return x?x.name:"the router"},caN=id=>{const x=(r.acmeCas||[]).find(y=>y.id===id);return x?x.name:id&&id.startsWith("custom:")?id.slice(7):"the certificate authority"},how=s.source==="paste"?"pasted":s.source==="acme"?"from "+esc(caN(s.conn))+" "+ago(s.fetched)+", renewed automatically":s.source==="copy"?"copy from the other Cluster Master, "+ago(s.copied):"copied from "+esc(rn(s.conn))+" "+ago(s.fetched)+", checked daily";
 return `<span class="good">${esc((s.names||[]).join(", "))}</span> <span class="small muted">· ${esc(s.issuer||"")} · until ${esc(new Date(s.notAfter*1000).toLocaleDateString())} · ${how}</span>${s.err?`<br><span class="warn small">${esc(s.err)}</span>`:""}`};
function ccertDraw(){const el=$("#ccert"),r=CCR.r;if(!el||!r)return;const c=r.cfg||{},src=c.src||"router",m=S.me.master,st=r.status||{},main=st.main,rs=r.routers||[],has=rs.length>0;S.asusOn=has;
 const covers=(names,host)=>(names||[]).some(n=>n===host||(n.startsWith("*.")&&host.endsWith(n.slice(1))&&host.split(".").length===n.split(".").length));
 const miss=r.ddns&&main&&main.notAfter&&!covers(main.names,r.ddns);
 const ropts=rs.length?[["","The first one"]].concat(rs.map(x=>[x.id,x.name+" ("+x.url+")"])):[["","None yet: add the ASUS router addon under Addons"]];
 el.innerHTML=`<h3>HTTPS certificate</h3><p class="small muted">One certificate browsers and phones trust, for the cluster's internet name. Whatever reaches the cluster by that name gets it on every port of the Cluster Masters (the web interface, the apps, voice, chat), and the front door uses it. It is the default wherever HTTPS is needed, including the address phones fetch their VPN profile from away from home. The cluster's devices keep trusting each other's own certificates.</p>
 <dl class="kv"><dt>In use</dt><dd>${src==="off"?`<span class="muted">Off: each device's own certificate (browsers warn once)</span>`:ccSlotLine(main,r)}</dd>
 ${st.vpn?`<dt>For the VPN</dt><dd>${ccSlotLine(st.vpn,r)}</dd>`:""}
 <dt>Kept by</dt><dd>${esc(r.holderName||"the Cluster Master")}${S.site.secondary&&S.site.secondary!==r.holder?` <span class="small muted">· ${esc(nodeName(S.site.secondary))} keeps a copy to take over with</span>`:""}</dd></dl>
 ${miss?`<p class="small warn">${svg("warn",14)} The certificate is not for <b>${esc(r.ddns)}</b>, the cluster's internet name: browsers will warn there. Use the name the certificate is for, or set the router's DDNS name to it.</p>`:""}
 ${m?`<form class="col" id="fccert">${has?"":src==="router"?asusNote(`<b>No ASUS router linked.</b> Copying the router's certificate only works with an ASUS router. <a href="#/connectors">Link it under Addons</a>, or pick a free certificate from a certificate authority instead.`,false):asusNote(`<b>No ASUS router linked.</b> Copying the router's certificate only works with an ASUS router${src==="acme"?", so this cluster gets a free one from a certificate authority instead":""}. Have an ASUS router? <a href="#/connectors">Link it under Addons</a>.`,false)}<div class="row end">${fieldHTML({key:"src",label:"Certificate",type:"select",value:src,options:[["router",has?"Copy from my ASUS router (refreshed daily)":"Copy from an ASUS router (needs the ASUS router addon)"],["acme","Free from a certificate authority (Let's Encrypt, ZeroSSL…)"],["paste","Paste a certificate and key"],["off","None: each device's own"]]})}
  ${src==="router"?fieldHTML({key:"conn",label:"Router",type:"select",value:c.conn||"",options:ropts}).replace(">Router<select","><span>Router "+asusBadge(has)+"</span><select"):""}
  ${has||c.vpnConn?fieldHTML({key:"vpnConn",label:"Certificate for the VPN",type:"select",value:c.vpnConn||"",options:[["","The cluster's certificate"]].concat(rs.map(x=>[x.id,"Copy from "+x.name]))}).replace(">Certificate for the VPN<select","><span>Certificate for the VPN "+asusBadge(has)+"</span><select"):""}</div>
  ${src==="router"?`<details ${has?"":"open"}><summary class="xs muted">${asusBadge(has)} How to set it up on the router</summary><p class="xs muted">Action Tunnel copies whichever certificate the router uses: its free Let's Encrypt one or one you imported (WAN › DDNS › HTTPS/SSL Certificate). A certificate the router made itself is copied too, but browsers still warn. It copies it (as the router's Export button does) with the router addon's sign-in, once a day and when it ends within 20 days. ASUS routers allow one sign-in at a time, so the copy may sign you out of the router's page once a day.</p></details>`:""}
  ${src==="acme"?ccAcmeHTML(c,r):""}
  ${src==="paste"?`<div class="row end">${fieldHTML({key:"certPem",label:"Certificate (PEM, with its chain)",type:"textarea",mono:true,value:c.certPem||"",placeholder:"-----BEGIN CERTIFICATE-----"})}${fieldHTML({key:"keyPem",label:"Private key (PEM)"+(c.keyPem==="set"?" (saved; paste to replace)":""),type:"textarea",mono:true,value:"",placeholder:"-----BEGIN PRIVATE KEY-----"})}</div>`:""}
  ${src!=="off"?fieldHTML({key:"serve",label:"Answer with it on every port of the Cluster Masters for the internet name (off: the front door only)",type:"check",value:!c.noServe}):""}
  <div class="row"><button class="btn pri" data-act="formSave" data-arg="fccert">Save</button>${src==="router"&&has||c.vpnConn?`<button class="btn" data-act="ccFetch">Copy from the ASUS router now</button>`:""}${src==="acme"?`<button class="btn" data-act="ccFetch" data-arg="acme">Get it now</button>`:""}</div></form>`:`<p class="small muted">Only the master changes the certificate.</p>`}`;
 const ro=!has&&src!=="router"&&el.querySelector('#f_src option[value="router"]');if(ro)ro.disabled=true;
 const f=$("#fccert");if(f)f.addEventListener("change",e=>{if(e.target.name==="src"||e.target.name==="acmeCa"||e.target.name==="acmeChal"){Object.assign(CCR.r.cfg,ccertValues(formValues(f)));ccertDraw()}})}
const ccertValues=v=>{const c=CCR.r.cfg||{},o={src:v.src||c.src||"router",conn:v.conn!==undefined?v.conn:(c.conn||""),vpnConn:v.vpnConn!==undefined?v.vpnConn:(c.vpnConn||""),noServe:v.serve===undefined?!!c.noServe:!v.serve};
 if(o.src==="paste"){o.certPem=v.certPem!==undefined?v.certPem:(c.certPem||"");o.keyPem=v.keyPem||""}
 if(o.src==="acme"){const g=(k,d)=>v[k]!==undefined?v[k]:(c[k]||d);Object.assign(o,{acmeCa:g("acmeCa","letsencrypt"),acmeUrl:g("acmeUrl",""),acmeEmail:g("acmeEmail",""),acmeChal:g("acmeChal","auto"),eabKid:g("eabKid",""),
  acmeNames:(v.acmeNames!==undefined?v.acmeNames:(c.acmeNames||[]).join(", ")).split(/[\s,]+/).filter(Boolean),acmeDnsToken:v.acmeDnsToken!==undefined&&v.acmeDnsToken!==""?v.acmeDnsToken:(c.acmeDnsToken||""),eabHmac:v.eabHmac!==undefined&&v.eabHmac!==""?v.eabHmac:(c.eabHmac||"")})}return o};
// 0.9.5: a free certificate authority (ACME)
function ccAcmeHTML(c,r){const ca=c.acmeCa||"letsencrypt",ch=c.acmeChal||"auto",dp=ddnsProv(ch),dns=!!(dp&&dp.txt),eab=ca==="zerossl"||ca==="google"||ca==="custom";
 const st=S.site.settings||{},sp=ddnsProv(st.ddnsProvider),sdns=!!(sp&&sp.txt);
 const cas=(r.acmeCas||[{id:"letsencrypt",name:"Let's Encrypt"}]).map(x=>[x.id,x.name]).concat([["custom","Another (ACME directory address)"]]);
 return `<div class="row end">${fieldHTML({key:"acmeCa",label:"Certificate authority",type:"select",value:ca,options:cas})}
  ${ca==="custom"?fieldHTML({key:"acmeUrl",label:"ACME directory",value:c.acmeUrl||"",placeholder:"https://…/directory"}):""}
  ${fieldHTML({key:"acmeNames",label:"Names",value:(c.acmeNames||[]).join(", "),placeholder:r.ddns||"home.example.com",help:r.ddns?"Empty: "+r.ddns+", the cluster's internet name":"Separate several with commas"})}
  ${fieldHTML({key:"acmeEmail",label:"Email"+(ca==="zerossl"?"":" (optional)"),type:"email",value:c.acmeEmail||"",help:ca==="zerossl"?"ZeroSSL ties the certificate to it":"For the authority's notices"})}</div>
 <div class="row end">${fieldHTML({key:"acmeChal",label:"How the authority checks the name",type:"select",value:ch,options:[["auto","Automatic: "+(sdns?sp.name+" DNS (the internet name's sign-in), then ":"")+"port 443 (front door), then port 80"],["ddns","Through the internet name's DNS service"+(sdns?" ("+sp.name+", saved sign-in)":" (pick one under Internet name first)")],["tls","Port 443 (front door or a forward to this port)"],["http","Port 80 (opened by UPnP for the check)"]].concat(DDNS_PROVS.filter(x=>x.txt).map(x=>[x.id,x.name+" DNS (its own token)"]))})}
  ${dns?fieldHTML({key:"acmeDnsToken",label:dp.name+" "+(dp.key?dp.key.replace(" (for the certificate)",""):dp.tok)+(c.acmeDnsToken==="set"?" (saved; type to replace)":""),type:"password",value:"",autocomplete:"new-password"}):""}</div>
 ${eab?`<div class="row end">${fieldHTML({key:"eabKid",label:"EAB key ID"+(ca==="zerossl"?" (optional)":ca==="custom"?" (if asked)":""),value:c.eabKid||""})}${fieldHTML({key:"eabHmac",label:"EAB HMAC key"+(c.eabHmac==="set"?" (saved; type to replace)":""),type:"password",value:"",autocomplete:"new-password"})}</div>`:""}
 <p class="xs muted">${esc(r.holderName||"The Cluster Master")} asks for the certificate and renews it by itself when a third of its life is left. ${
  ch==="ddns"?(sdns?`The TXT record that proves the name is set through ${esc(sp.name)} with the sign-in saved under Internet name (DDNS); no router port needs to be open, and wildcard names work.`:"Pick a DNS service that can prove the name (Duck DNS, deSEC, Dynu, dynv6, IPv64, FreeMyIP or Cloudflare) under Internet name (DDNS) first."):
  dns?`${esc(dp.where)} Wildcard names work this way, and no router port needs to be open.`:
  ch==="http"?`The router must let port 80 in: UPnP opens it for the minute of the check, or forward TCP 80 to ${esc(r.holderName||"the Cluster Master")} port ${r.acmeHttpPort||47118}.`:
  ch==="tls"?"Outside port 443 must reach Action Tunnel: turn the front door on, or forward TCP 443 to the Cluster Master's port.":
  (sdns?`${esc(sp.name)} is tried first with the internet name's saved sign-in (no port needed). `:"")+"With the front door on, port 443 is used; otherwise UPnP opens port 80 for the minute of the check."}${ca==="google"?" Google needs an EAB key from Google Cloud: gcloud publicca external-account-keys create.":ca==="zerossl"?" ZeroSSL's EAB key is fetched with the email address when left empty.":""}</p>`}
FORMS.fccert=async v=>{try{await api("/api/clustercert","POST",ccertValues(v));toast("Saved. The certificate follows within a few seconds.");setTimeout(()=>{ccertLoad();if($("#fdoor"))fdoorLoad()},2500)}catch(e){toast(e.message,8000)}};
ACT.ccFetch=async(a,b,e)=>{e&&e.preventDefault();const h=(S.site.nodes||[]).find(n=>n.relay);b.disabled=true;if(a==="acme")toast("Asking the certificate authority; this can take a minute or two",8000);
 try{await api("/api/clustercert/fetch","POST",{},h&&h.id);toast(a==="acme"?"The certificate is current":"Copied from the router");ccertLoad();if($("#fdoor"))fdoorLoad()}catch(err){toast(err.message,10000)}finally{b.disabled=false}};
// the VPN page's card: which router's certificate the VPN's address answers with
function vpnCertDraw(){const el=$("#vpncert"),r=CCR.r;if(!el||!r)return;const c=r.cfg||{},rs=r.routers||[],st=r.status||{},s=c.vpnConn?st.vpn:st.main;
 el.innerHTML=`<p class="small muted">Phones fetch their VPN profile from the cluster's internet name over HTTPS. With a trusted certificate they connect without warnings. Pick a router to copy its HTTPS certificate from, or keep the cluster's (Settings › Cluster › Connection).</p>
 <dl class="kv"><dt>In use</dt><dd>${(c.src||"router")==="off"&&!c.vpnConn?`<span class="muted">Each device's own certificate</span>`:ccSlotLine(s,r)}</dd></dl>
 ${S.me.master?`<form class="row end" id="fvpncert">${fieldHTML({key:"vpnConn",label:"Copy the certificate from",type:"select",value:c.vpnConn||"",options:[["","The cluster's certificate"]].concat(rs.map(x=>[x.id,x.name+" ("+x.url+")"]))}).replace(">Copy the certificate from<select","><span>Copy the certificate from "+asusBadge(rs.length>0)+"</span><select")}<button class="btn pri" data-act="formSave" data-arg="fvpncert">Save</button>${c.vpnConn?`<button class="btn" data-act="ccFetch">Copy now</button>`:""}</form>${rs.length?"":asusNote(`Copying a router's certificate only works with an ASUS router. <a href="#/connectors">Link it under Addons</a> to pick one; until then the VPN uses the cluster's certificate.`,false)}`:""}`}
FORMS.fvpncert=async v=>{const c=CCR.r.cfg||{};try{await api("/api/clustercert","POST",Object.assign({},c,{keyPem:c.keyPem==="set"?"":c.keyPem,vpnConn:v.vpnConn||""}));toast("Saved");setTimeout(ccertLoad,2500)}catch(e){toast(e.message,8000)}};
// ---------- 0.9.2: internet addresses blocked after 3 failed web sign-ins ----------
async function ipbansLoad(){const el=$("#ipbans");if(!el)return;let r;try{r=await api("/api/ipbans")}catch(e){el.innerHTML=`<h3>Blocked internet addresses</h3><div class="banner warn">${esc(e.message)}</div>`;return}
 const b=r.bans||[];el.innerHTML=`<div class="row between"><h3>Blocked internet addresses</h3>${b.length>1?`<button class="btn sm" data-act="ipbanLift" data-arg="*">Lift all</button>`:""}</div>
 <p class="small muted">An address on the internet that gets the web sign-in wrong ${r.tries} times is blocked on every device for ${r.hours} hours, and administrators get an alert. Home network and VPN addresses are never blocked (they get a five-minute pause), and paired phones and PCs are not affected.</p>
 ${b.length?b.map(x=>`<div class="row between trow"><span class="small"><b>${esc(x.ip)}</b> · ${x.why==="flood"?"flooding":x.tries+" tries"}${x.user?` as “${esc(x.user)}”`:""} on ${esc(x.node||"?")} · ${esc(ago(x.at))} · until ${esc(new Date(x.until*1000).toLocaleString())}</span><button class="btn sm" data-act="ipbanLift" data-arg="${esc(x.ip)}">Lift</button></div>`).join(""):`<p class="empty">No address is blocked.</p>`}`}
ACT.ipbanLift=async(ip,b)=>{b.disabled=true;try{const r=await api("/api/ipbans/lift","POST",{ip});toast(r.lifted===1?"Block lifted":r.lifted+" blocks lifted");ipbansLoad()}finally{b.disabled=false}};
// ---------- 0.9.10: static routes to other home networks (routes.go) ----------
async function sroutesLoad(data){const el=$("#sroutes");if(!el)return;const h=`<div class="row between"><h3>Other home networks (static routes)</h3><button class="btn sm" data-act="sroutesRefresh">Refresh</button></div>`;let r=data;if(!r){try{[r]=await Promise.all([api("/api/net/routes"),asusLinked()])}catch(e){el.innerHTML=h+`<div class="banner warn">${esc(e.message)}</div>`;return}}
 const d=r.devices||[],v=r.vpnNets||[],rs=r.routerStatus;
 const rsAt=rs&&rs.checkedAt?` · checked ${esc(ago(rs.checkedAt))}${r.routerFrom?" by "+esc(nodeName(r.routerFrom)):""}`:"",rsSkip=rs&&(rs.skipped||[]).length?rs.skipped.map(x=>`<div class="xs muted" style="margin-left:1em"><span class="mono">${esc(x.entry)}</span> not used: ${esc(x.why)}</div>`).join(""):"";
 const rsLine=rs?`<p class="xs muted">ASUS router (LAN › Route)${rsAt}: ${rs.error?`<span class="crit">could not read it: ${esc(rs.error)}</span>`:rs.enable!=="1"?`<span class="warn">"Enable static routes" is off on the router</span>${rs.entries?` (${rs.entries} rule${rs.entries===1?"":"s"} in its list, unused while it is off)`:""}`:!rs.entries?`static routes are on, but the router's list is empty. A router does not find routes by itself: each one is typed in on the router's LAN › Route page (network, mask, the gateway on this network that leads there). With one network at home there is nothing to add.`:`${rs.count} of ${rs.entries} rule${rs.entries===1?"":"s"} used`}</p>${rsSkip}`:S.asusOn?`<p class="xs muted">The ASUS router's list has not been read yet. Refresh reads it now.</p>`:"";
 el.innerHTML=h+`<p class="small muted">A static route tells a router or a device that another network (a second router, a lab or camera network) is reached through a gateway on this one. Devices read their own routes on any router, and an ASUS router's own list (LAN › Route) is read too ${asusBadge()}. Devices then reach each other by the best address: one on their own network first, then one a static route leads to. The VPN passes the networks marked VPN, so phones away from home reach them too.</p>${rsLine}
 ${d.length?d.map(x=>`<p class="small"><b>${esc(x.name)}</b></p>`+(x.routes||[]).map(y=>`<div class="small" style="margin-left:1em">${esc(y.dest)} through ${esc(y.via)}${y.iface?` (${esc(y.iface)})`:""}${y.src==="router"?" "+asusBadge(true):""}${v.includes(y.dest)?' <span class="pill acc xs">VPN</span>':""}</div>`).join("")).join(""):`<p class="empty">None found. One network at home, or the routes are only on the main router${S.asusOn?"":", which Action Tunnel reads only from an ASUS router"}.</p>`}`}
ACT.sroutesRefresh=async(_,b)=>{if(b)b.disabled=true;try{let r=await api("/api/net/routes/refresh","POST",{});
 // the router is read by the device hosting the ASUS addon: refresh there too (one router sign-in)
 if(r.routerHost&&S.me&&r.routerHost!==S.me.node){try{const x=await api("/api/net/routes/refresh","POST",{},r.routerHost);r.routerStatus=x.routerStatus;r.routerFrom=x.routerFrom}catch(e){toast(nodeName(r.routerHost)+": "+e.message,5000)}}toast("Static routes refreshed");sroutesLoad(r)}catch(e){toast(e.message,5000)}finally{if(b)b.disabled=false}};
// ---------- 0.9.9: flood protection (attack mode when the cluster is swarmed from the internet) ----------
async function floodgLoad(){const el=$("#floodg");if(!el)return;let r;try{r=await api("/api/floodguard")}catch(e){el.innerHTML=`<h3>Flood protection</h3><div class="banner warn">${esc(e.message)}</div>`;return}
 const L=r.limits||{},dv=r.devices||[];
 el.innerHTML=`<div class="row between"><h3>Flood protection</h3>${r.hot?`<button class="btn sm" data-act="floodEnd">End attack mode</button>`:""}</div>
 ${r.hot?`<div class="banner crit"><b>Under attack.</b> ${dv.length?dv.map(d=>`${esc(d.node)} since ${esc(new Date(d.since*1000).toLocaleTimeString())} (${esc(d.reason)}, ${d.refused} refused)`).join("; "):esc(r.reason||"")}. Until it ends, internet addresses that have not signed in recently get low limits, and sign-in, setup, guest links and File Drop are paused for them. Signed-in people, paired phones and the VPN keep working.</div>`:`<p class="small">Normal. No device of the cluster is under attack.</p>`}
 <p class="small muted">Each internet address may keep ${L.openPerIP} connections open, open ${L.connsPerMin} a minute and make about ${L.reqRate} requests a second; one that keeps going over is dropped for ${L.blockMin} minutes. When a device is swarmed, the whole cluster goes into attack mode for at least ${L.attackMin} minutes and administrators get a critical alert. Home network and VPN addresses are never limited. A flood big enough to fill the internet line can only be stopped by the internet provider.</p>
 <dl class="kv"><dt>This device</dt><dd>${r.open} internet connections open · ${r.blockedNow} addresses dropped now${r.attack?` · ${r.refused} refused, ${r.blocked} blocked this attack`:""}</dd></dl>
 ${(r.top||[]).length&&r.hot?`<p class="small"><b>Busiest addresses</b>: ${r.top.map(x=>`${esc(x.ip)} (${x.n})`).join(", ")}</p>`:""}`}
ACT.floodEnd=async(_,b)=>{b.disabled=true;try{const r=await api("/api/floodguard/end","POST",{});toast("Attack mode ended on "+r.ended+" device(s). It starts again if the flood goes on.");floodgLoad()}finally{b.disabled=false}};
// ---------- 0.8.9: the front door: one HTTPS address with a trusted certificate, names instead of ports ----------
const FDR={};
async function fdoorLoad(){const el=$("#fdoor");if(!el)return;const h=(S.site.nodes||[]).find(n=>n.relay);
 let r;try{r=await api("/api/frontdoor","GET",undefined,h&&h.id)}catch(e){el.innerHTML=`<h3>Front Door (Reverse Proxy)</h3><div class="banner warn">${esc(e.message)}</div>`;return}
 FDR.r=r;FDR.paths=JSON.parse(JSON.stringify(r.cfg.fdPaths||[]));fdoorDraw()}
// 0.9.9: the front door starts within seconds of being turned on (also on the Cluster Master when the
// change was saved on another device): while it is starting or the router port is not open yet, the
// status refreshes by itself for a minute without touching what is being typed below it.
function fdoorPoll(){clearTimeout(FDR.pt);const r=FDR.r,st=r.status||{};if(!r.cfg.fdOn||(st.listening&&st.mapped)){FDR.pn=0;return}
 if((FDR.pn=(FDR.pn||0)+1)>20)return;
 FDR.pt=setTimeout(async()=>{const el=$("#fdstat");if(!el)return;const h=(S.site.nodes||[]).find(n=>n.relay);
  try{const x=await api("/api/frontdoor","GET",undefined,h&&h.id);Object.assign(FDR.r,{status:x.status,handoff:x.handoff,url:x.url,webInternet:x.webInternet,holderName:x.holderName,insidePort:x.insidePort});const e2=$("#fdstat");if(e2)e2.innerHTML=fdStatusHTML()}catch(e){}
  fdoorPoll()},3000)}
function fdStatusHTML(){const r=FDR.r,c=r.cfg,st=r.status||{},h=(S.site.nodes||[]).find(n=>n.relay)||{},ip=((h.nets||[])[0]||{}).ip||"the Cluster Master",out=c.fdPort||443,has=(r.asus||[]).length>0;
 const ho=r.handoff||{},hoLine=!c.fdOn?"":ho.off?`<span class="small muted">Off</span>`:!ho.secondary?`<span class="small muted">No Secondary Cluster Master to take over (the second device in the relay order)</span>`:ho.self==="secondary"?(ho.active?`<span class="warn">This device holds outside port ${out} since ${esc(ago(ho.since))}</span> <span class="small muted">${esc(ho.primaryName)} does not answer on the home network; it gets the port back after answering for a minute</span>`:`<span class="good">Standing by</span> <span class="small muted">${esc(ho.primaryName)} answered on the home network ${esc(ago(ho.lastOK))}${ho.copyErr?"; certificate copy: "+esc(ho.copyErr):ho.copied?"; certificate copied "+esc(ago(ho.copied)):""}</span>`):`<span class="small">${esc(ho.secondaryName)} takes outside port ${out} if ${esc(ho.primaryName)} stops answering on the home network for 30 seconds, and gives it back after it answers again for a minute. <span class="muted">The port moves by UPnP${has?`, or else by the router's own port forward through the ASUS router addon ${asusBadge(true)}`:""}.</span></span>`;
 const until=st.notAfter?new Date(st.notAfter*1000).toLocaleDateString():"";
 const certLine=st.source==="self"||!st.notAfter?`<span class="warn">The device's own certificate</span> <span class="small muted">(browsers warn once; the app does not mind)</span>`:`<span class="good">${esc((st.names||[]).join(", "))}</span> <span class="small muted">· ${esc(st.issuer||"")} · until ${esc(until)} · ${st.source==="paste"?"pasted for the front door":"the cluster's certificate (HTTPS certificate, above)"}</span>`;
 return c.fdOn?`<dl class="kv"><dt>Address</dt><dd>${r.url?`<a href="${esc(safeUrl(r.url+"/"))}" target="_blank" rel="noopener noreferrer">${esc(r.url)}</a>`:`<span class="warn">No name yet</span> <span class="small muted">(enter one below, or the certificate's name is used)</span>`}</dd>
  <dt>Certificate</dt><dd>${certLine}${st.certErr?`<br><span class="warn small">${esc(st.certErr)}</span>`:""}</dd>
  <dt>On ${esc(r.holderName||"the Cluster Master")}</dt><dd>${st.listening?`Listening on port ${st.listening}`:st.listenErr?`<span class="warn">Not listening</span> <span class="small muted">${esc(st.listenErr)}</span>`:`<span class="muted">Starting…</span>`}</dd>
  <dt>Router</dt><dd>${st.mapped?`<span class="good">Outside port ${out} is open</span>${st.mapVia==="router"?` <span class="small muted">(the router's own port forward through the ASUS router addon, as UPnP could not open it)</span> ${asusBadge(true)}`:""}`:`<span class="small">Forward TCP port <b>${out}</b> to <b>${esc(ip)}</b> port <b>${r.insidePort}</b> on the router${st.mapErr?` <span class="muted">(could not open it automatically: ${esc(st.mapErr)})</span>`:""}.</span>${has?"":`<br>${asusBadge(false)} <span class="xs muted">With an ASUS router linked under Addons, Action Tunnel sets this forward itself when UPnP cannot.</span>`}`}</dd>${hoLine?`<dt>Hand-off</dt><dd>${hoLine}</dd>`:""}</dl>
  ${r.webInternet?"":`<p class="small warn">${svg("warn",14)} Browsers away from home also need <b>Allow the web interface from the internet</b> (advanced settings of the whole cluster, above)${c.fdPagesHomeOnly?"":" to use Action Tunnel's own screens; the pages under a name open without it"}. The app works through the front door either way.</p>`}`:"";}
function fdoorDraw(){const el=$("#fdoor");if(!el||!FDR.r)return;const r=FDR.r,c=r.cfg,st=r.status||{},m=S.me.master,src=c.fdCert&&c.fdCert!=="asus"?c.fdCert:"cluster",h=(S.site.nodes||[]).find(n=>n.relay)||{},ip=((h.nets||[])[0]||{}).ip||"the Cluster Master",out=c.fdPort||443,has=(r.asus||[]).length>0,exName=has?"myhome.asuscomm.com":"myhome.duckdns.org";S.asusOn=has;
 const status=`<div id="fdstat">${fdStatusHTML()}</div>`;fdoorPoll();
 // what is already set up and cannot be changed (yet): Action Tunnel's own names, and what keeps its own port
 const fx=r.fixed||{},nm=ns=>ns.map(n=>`<span class="mono">/${esc(n)}</span>`).join(" · "),vt=v=>{const x=NAV.find(n=>n[0]===v);return x?x[1]:v},
  frow=(a,b,c)=>`<span>${a}</span><span class="small">${b}</span><span class="mono small">${esc(c)}</span>`,
  fgrid=(h,rs)=>`<div style="display:grid;grid-template-columns:minmax(140px,1fr) minmax(140px,1fr) auto;gap:4px 12px;align-items:baseline"><span class="xs muted">${h[0]}</span><span class="xs muted">${h[1]}</span><span class="xs muted">${h[2]}</span>${rs.join("")}</div>`;
 // 0.9.2: rolled up by default; opening it is remembered per user (data-fold, collapsed===false means open)
 const fxN=[...(fx.own||[]),...(fx.screens||[])].reduce((a,o)=>a+(o.names||[]).length,0),fxOpen=(S.prefs.collapsed||{})["fd.names"]===false;
 const names=`<details data-fold="fd.names" style="margin-top:10px" ${fxOpen?"open":""}><summary class="small"><b>Names already set up</b> <span class="xs muted">· ${fxN} Action Tunnel name${fxN===1?"":"s"}${(fx.apart||[]).length?` and ${fx.apart.length} port${fx.apart.length===1?"":"s"} outside the front door`:""}</span></summary><p class="xs muted">Action Tunnel's own; not changeable for now, and a web page cannot take them.</p>
  ${fgrid(["Name","Goes to","Port"],(fx.own||[]).map(o=>frow(nm(o.names),esc(o.what),o.port)).concat((fx.screens||[]).map(s=>frow(nm(s.names),"Screen: "+esc(vt(s.view)),s.port))))}
  ${(fx.apart||[]).length?`<h4 style="margin:10px 0 0">Ports outside the front door</h4><p class="xs muted">Not web pages, or reached directly; these keep their own ports.</p>${fgrid(["What","","Port"],fx.apart.map(o=>frow(esc(o.what),"",o.port)))}`:""}</details>`;
 const rows=FDR.paths.length?`<div data-nochkall="1" style="display:grid;grid-template-columns:minmax(90px,160px) minmax(180px,1fr) auto auto auto;gap:6px 10px;align-items:center"><span class="xs muted">Name</span><span class="xs muted">Address on the home network</span><span class="xs muted" title="Only the master account gets through; other signed-in people are turned away">Master only</span><span class="xs muted" title="The page gets /name/... as it was asked for. Turn on for pages set up with a base path (Jellyfin, OctoPrint)">Keeps /name</span><span></span>${FDR.paths.map((p,i)=>`<input name="pn${i}" value="${esc(p.name)}" placeholder="dsm" autocomplete="off"><input name="pt${i}" value="${esc(p.target)}" placeholder="https://192.168.24.101:5001" autocomplete="off"><input type="checkbox" name="pm${i}" ${p.who==="master"?"checked":""}><input type="checkbox" name="pk${i}" ${p.strip?"checked":""}><button class="btn sm" data-act="fdDel" data-arg="${i}" title="Remove">✕</button>`).join("")}</div>`:"";
 el.innerHTML=`<h3>Front Door (Reverse Proxy)</h3><p class="small muted">One HTTPS address for the whole cluster, with a certificate browsers trust and names instead of port numbers: <span class="mono">https://${esc(c.fdName||(st.names||[])[0]||exName)}/voice</span>. It runs on the Cluster Master. Device ports stay as they are; the VPN (UDP 47112), the remote screen relay (UDP 47114) and outside Mumble apps (TCP 64738) are not web traffic and keep their own ports.</p>${status}
 ${m?`<form class="col" id="ffdoor">${fieldHTML({key:"fdOn",label:"Turn on the front door",type:"check",value:c.fdOn})}<div id="fdmore" class="col ${c.fdOn?"":"hide"}" style="gap:10px">${fieldHTML({key:"fdHandoff",label:"The Secondary Cluster Master takes over while the Primary is down",type:"check",value:!c.fdNoHandoff})}
 <div class="row end">${[{key:"fdName",label:"Address name",value:c.fdName||"",placeholder:(st.names||[])[0]||exName},{key:"fdPort",label:"Outside port",type:"number",value:c.fdPort||"",placeholder:"443",min:1,max:65535},
  {key:"fdCert",label:"Certificate",type:"select",value:src,options:[["cluster","The cluster's HTTPS certificate (default)"],["paste","Paste a certificate and key for the front door only"],["self","The device's own (browsers warn)"]]}].map(fieldHTML).join("")}
  ${r.asus.length>1?fieldHTML({key:"fdConn",label:"Router for the port forward (when UPnP cannot open it)",type:"select",value:c.fdConn||"",options:[["","The first one"]].concat(r.asus.map(x=>[x.id,x.name+" ("+x.url+")"]))}).replace(">Router for the port forward (when UPnP cannot open it)<select","><span>Router for the port forward (when UPnP cannot open it) "+asusBadge(true)+"</span><select"):""}</div>
 ${src==="cluster"?`<p class="xs muted">The front door uses the cluster's HTTPS certificate; choose where it comes from under HTTPS certificate above.</p>`:""}
 ${src==="paste"?`<div class="row end">${fieldHTML({key:"fdCertPem",label:"Certificate (PEM, with its chain)",type:"textarea",mono:true,value:c.fdCertPem||"",placeholder:"-----BEGIN CERTIFICATE-----"})}${fieldHTML({key:"fdKeyPem",label:"Private key (PEM)"+(c.fdKeyPem==="set"?" (saved; paste to replace)":""),type:"textarea",mono:true,value:"",placeholder:"-----BEGIN PRIVATE KEY-----"})}</div>`:""}
 <h4 style="margin:8px 0 0">Web pages under a name</h4><p class="xs muted">Home web pages (DSM, Plex, Pi-hole, a printer) at <span class="mono">/name/</span>. Only people signed in to Action Tunnel get through. Pages that link to their own top level are followed by the page they came from.</p>
 <label class="chk"><input type="checkbox" name="fdPagesNet" ${c.fdPagesHomeOnly?"":"checked"}><span>Open these pages from the internet, even when the web interface is not allowed from it</span></label>
 <p class="xs muted">A visitor away from home then gets a sign-in that opens these pages only. Action Tunnel's own screens stay closed to them.</p>
 <p class="xs muted"><b>Master only</b>: only the master account can open the page (good for DSM or the router); everyone else signed in gets "only the master can open this page". Off, anyone signed in to Action Tunnel can open it. <b>Keeps /name</b>: normally the front door takes <span class="mono">/name</span> off before passing the request on, so the page sees <span class="mono">/</span> as if you had opened its own address. Turn it on only for pages you set up to live under that path themselves (Jellyfin's "base URL", OctoPrint behind a proxy); they then get <span class="mono">/name/...</span> unchanged. If a page loads blank or without styling, try the other setting.</p>
 ${rows||`<p class="small muted">None yet.</p>`}<div class="row"><button class="btn sm" data-act="fdAdd">${svg("plus",14)}Add a page</button></div>${names}
 </div><div class="row"><button class="btn pri" data-act="formSave" data-arg="ffdoor">Save</button>${c.fdOn&&src==="cluster"?`<button class="btn" data-act="fdFetch">Copy the certificate now</button>`:""}</div></form>`:`<p class="small muted">Only the master changes the front door.</p>${names}`}`;
 const f=$("#ffdoor");if(f)f.addEventListener("change",e=>{if(e.target.name==="fdCert"){fdoorKeep();FDR.r.cfg.fdCert=e.target.value;fdoorDraw()}
  if(e.target.name==="fdOn")$("#fdmore").classList.toggle("hide",!e.target.checked)})} // 0.9.3: rolled up while the front door is off
// what is typed in the page rows survives a redraw
function fdoorKeep(){const f=$("#ffdoor");if(!f)return;const v=formValues(f);FDR.paths=FDR.paths.map((p,i)=>({name:v["pn"+i]||"",target:v["pt"+i]||"",who:v["pm"+i]?"master":"",strip:!!v["pk"+i]}));
 Object.assign(FDR.r.cfg,{fdOn:!!v.fdOn,fdNoHandoff:!v.fdHandoff,fdPagesHomeOnly:!v.fdPagesNet,fdName:v.fdName||"",fdPort:+v.fdPort||0,fdConn:v.fdConn!==undefined?v.fdConn:(FDR.r.cfg.fdConn||"")});if(v.fdCertPem!==undefined)FDR.r.cfg.fdCertPem=v.fdCertPem}
ACT.fdAdd=(a,b,e)=>{e&&e.preventDefault();fdoorKeep();FDR.paths.push({name:"",target:"",who:"",strip:false});fdoorDraw()};
ACT.fdDel=(a,b,e)=>{e&&e.preventDefault();fdoorKeep();FDR.paths.splice(+a,1);fdoorDraw()};
FORMS.ffdoor=async v=>{fdoorKeep();const paths=FDR.paths.filter(p=>p.name||p.target);
 const body={fdOn:!!v.fdOn,fdNoHandoff:!v.fdHandoff,fdPagesHomeOnly:!v.fdPagesNet,fdName:(v.fdName||"").trim(),fdPort:+v.fdPort||0,fdCert:v.fdCert||"cluster",fdConn:v.fdConn!==undefined?v.fdConn:(FDR.r.cfg.fdConn||""),fdPaths:paths};
 if(body.fdCert==="paste"){body.fdCertPem=v.fdCertPem||"";body.fdKeyPem=v.fdKeyPem||""}
 try{await api("/api/frontdoor","POST",body);toast("Saved. The front door follows within a few seconds.");FDR.pn=0;setTimeout(fdoorLoad,1500)}catch(e){toast(e.message,8000)}};
ACT.fdFetch=async(a,b,e)=>{e&&e.preventDefault();const h=(S.site.nodes||[]).find(n=>n.relay);b.disabled=true;
 try{const r=await api("/api/frontdoor/fetch","POST",{},h&&h.id);toast("Copied: "+(r.names||[]).join(", ")+" until "+new Date(r.notAfter*1000).toLocaleDateString(),8000);fdoorLoad()}catch(err){toast(err.message,10000)}finally{b.disabled=false}};
// Start over: remove the old router mapping, forget errors and the cached public
// address, and run port mapping, public address and dynamic DNS from the saved settings.
ACT.reachReset=async(a,b)=>{b.disabled=true;b.innerHTML='<span class="spin"></span> Checking…';try{const r=await nodeApi("/api/tools/reach/reset","POST",{});S.showReach&&S.showReach(r);toast("Checked again with the current settings")}finally{b.disabled=false}};

async function setFolders(el){const c=await nodeCfg(),fs=c.node.folders||[],dh=c.dsmHelper||null;
 const dsmCard=c.os==="synology"&&dh?`<section class="card"><h3>Synology DSM permissions &amp; root helper</h3>
  <p class="small muted">DSM 7 runs third-party packages as the unprivileged <code>ActionTunnel</code> user. To grant folder permissions or create new DSM shared folders without clicking through Control Panel, use either a linked Synology NAS addon or the optional one-time root Task Scheduler helper.</p>
  <div class="row" style="gap:16px;margin:8px 0">
   <span class="small">Root Task Scheduler helper: <b class="${dh.helperRunning?"ok":"muted"}">${dh.helperRunning?"Running":"Not running"}</b></span>
   <span class="small">Synology NAS addon (Web API): <b class="${dh.hasDSMAddon?"ok":"muted"}">${dh.hasDSMAddon?"Linked":"Not linked"}</b></span>
  </div>
  ${dh.canGrant?`<form class="row end" id="fdsmcreate" style="margin:10px 0;padding-top:10px;border-top:1px solid var(--line)"><label class="f">New DSM share name<input name="name" maxlength="32" required placeholder="SLOT_5"></label><label class="f">Volume<input name="volPath" required placeholder="/volume5" value="/volume1"></label><label class="chk" title="Publish the new share in Action Tunnel automatically"><input type="checkbox" name="publish" checked><span>Publish</span></label><button class="btn pri" data-act="dsmShareCreate">Create DSM share</button></form>`:""}
  <details ${dh.helperRunning?"":"open"} style="margin-top:8px"><summary class="small" style="cursor:pointer"><b>Root Task Scheduler helper setup (one-time)</b></summary>
   <ol class="small muted" style="margin:6px 0 8px 18px;padding:0">
    <li>Open DSM <b>Control Panel › Task Scheduler › Create › Triggered Task › User-defined script</b>.</li>
    <li>Set <b>User</b> to <code>root</code> and <b>Event</b> to <b>Boot-up</b>.</li>
    <li>Paste the command below into <b>Task Settings › Run command</b>, save, then right-click the task and choose <b>Run</b> once.</li>
   </ol>
   <div class="row nowrap" style="gap:6px;align-items:center"><code class="mono" style="user-select:all;word-break:break-all;flex:1;padding:6px 8px;background:var(--bg2,rgba(128,128,128,.12));border-radius:6px">${esc(dh.taskCommand)}</code><button class="btn sm" type="button" data-act="copyDsmHelper" data-arg="${esc(dh.taskCommand)}">Copy</button></div>
  </details></section>`:"";
 el.innerHTML=`<section class="card"><h3>Published folders on ${esc(c.node.name)}</h3><p class="small muted">Only these folders can be browsed or written through Action Tunnel, even though the service runs with system rights. Choose who sees each folder in Admin › Users.</p>
 ${fs.map(f=>`<div class="row between trow"><div><b>${esc(f.name)}</b><p class="small muted">${esc(f.path)}${f.noSub?" · top level only":(f.exclude||[]).length?` · ${f.exclude.length} subfolder${f.exclude.length>1?"s":""} excluded`:""}</p></div><div class="row nowrap">${dh&&dh.canGrant?`<button class="btn sm ghost" data-act="dsmGrantFolder" data-arg="${esc(f.name)}" title="Grant ActionTunnel Read/Write permission on this DSM folder">${svg("check",14)}Grant permission</button>`:""}<button class="btn sm ghost" data-act="usageFs" data-arg="${esc("n/"+S.node+"/"+f.name)}" title="What fills this folder">${svg("pie",14)}Usage</button><button class="btn sm" data-act="folderEdit" data-arg="${esc(f.name)}">Edit</button><button class="btn sm ghost danger" data-act="unpublish" data-arg="${esc(f.name)}">Stop publishing</button></div></div>`).join("")||'<p class="small muted">Nothing published yet.</p>'}
 <form class="row end" id="ffold"><label class="f">Name<input name="name" maxlength="40" required></label><label class="f">Folder on this device<span class="row nowrap" style="gap:6px"><input name="path" required placeholder="${c.os==="windows"?"D:\\Media":"/volume1/media"}">${browseBtn({abs:1,node:S.node})}</span></label><label class="chk" title="Subfolders can be opened and copied"><input type="checkbox" name="subfolders" checked><span>Include subfolders</span></label><button class="btn pri" data-act="publish">Publish</button></form></section>${dsmCard}`}
ACT.copyDsmHelper=a=>{if(a&&navigator.clipboard){navigator.clipboard.writeText(a).then(()=>toast("Task Scheduler command copied")).catch(()=>toast("Select and copy the command",4000))}};
ACT.dsmGrantFolder=async(a,b)=>{if(b)b.disabled=true;try{const r=await nodeApi("/api/dsm/folder/grant","POST",{folder:a,inherit:true});toast("Permission granted on "+a+" via "+(r.via==="helper"?"Synology root helper":"Synology DSM"))}catch(err){toast(err.message,7000)}finally{if(b)b.disabled=false}};
ACT.dsmShareCreate=async(a,b,e)=>{e.preventDefault();const v=formValues($("#fdsmcreate"));if(b)b.disabled=true;try{const r=await nodeApi("/api/dsm/share/create","POST",{name:v.name,volPath:v.volPath,publish:!!v.publish});toast("Created "+r.name+" at "+r.path+" via "+(r.via==="helper"?"Synology root helper":"Synology DSM"));refreshSite();route()}catch(err){toast(err.message,7000)}finally{if(b)b.disabled=false}};
ACT.publish=async(a,b,e)=>{e.preventDefault();await nodeApi("/api/folders","POST",formValues($("#ffold")));toast("Published");refreshSite();route()};
// Edit a published folder: its path, whether subfolders are included, and which subfolders
// inherit the publishing (ticked) or are left out with everything inside them (unticked).
ACT.folderEdit=async a=>{const c=await nodeCfg(),f=(c.node.folders||[]).find(x=>x.name===a);if(!f)return;
 let base=f.path,cur=f.path,ex=[...(f.exclude||[])];
 const rel=p=>p.length>base.length?p.slice(base.length).replace(/^[\\/]+/,"").replace(/\\/g,"/"):"";
 const isEx=r=>{const l=r.toLowerCase();return ex.some(e=>{e=e.toLowerCase();return l===e||l.startsWith(e+"/")})};
 const draw=d=>{const sub=d.querySelector("[name=subfolders]").checked;d.querySelector("#fsub").classList.toggle("hide",!sub);
  d.querySelector("#fexl").innerHTML=ex.length?ex.map((e,i)=>`<span class="chip">${svg("folder",14)}${esc(e)}<button class="btn icon ghost sm" type="button" data-fxdel="${i}" aria-label="Publish ${esc(e)} again" title="Publish again">${svg("x",14)}</button></span>`).join(" "):'<span class="small muted">None: every subfolder inherits the folder\'s publishing.</span>'};
 const load=async(p,d)=>{const L=d.querySelector("#fsl");L.innerHTML='<p class="small muted"><span class="spin"></span> Loading…</p>';let r;
  try{r=await nodeApi("/api/browse?path="+encodeURIComponent(p))}catch(e){L.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
  cur=r.path;R=r;paint(d)};
 // 0.7.2: ticking a box repaints this list from what was loaded (no new request, the scroll position stays)
 let R=null;const paint=d=>{const r=R,L=d.querySelector("#fsl");if(!r)return;const top=L.scrollTop;const rp=rel(cur);d.querySelector("#fsp").textContent=f.name+(rp?" / "+rp.split("/").join(" / "):"");
  d.querySelector("#fsall").classList.toggle("hide",!r.dirs.length);
  L.innerHTML=(rp?`<button class="btn sm ghost" style="align-self:flex-start" type="button" data-fsp="${esc(r.parent)}">↑ Up</button>`:"")+(r.dirs.map(x=>{const xr=rel(x.path),on=!isEx(xr);
   return `<div class="row between nowrap" style="padding:2px 0"><label class="chk grow" title="${on?"Published with the folder":"Not published"}"><input type="checkbox" data-fsx="${esc(xr)}" ${on?"checked":""}><span>${esc(x.name)}</span></label>${on?`<button class="btn sm ghost" type="button" data-fsp="${esc(x.path)}" aria-label="Open ${esc(x.name)}">Open ›</button>`:'<span class="xs muted">Not published</span>'}</div>`}).join("")||'<p class="small muted">No subfolders here.</p>');L.scrollTop=top};
 const setEx=(r,on)=>{const l=r.toLowerCase();if(on)ex=ex.filter(v=>v.toLowerCase()!==l);else if(!isEx(r)){ex=ex.filter(v=>!v.toLowerCase().startsWith(l+"/"));ex.push(r);ex.sort((a,b)=>a.localeCompare(b))}};
 const r=await dialog({title:"Edit "+f.name,wide:true,ok:"Save",body:`<p class="small muted">The name stays: access in Admin › Users refers to it.</p>
  <div class="row end"><label class="f grow">Folder on ${esc(c.node.name)}<span class="row nowrap" style="gap:6px"><input name="path" required value="${esc(f.path)}">${browseBtn({abs:1,node:S.node})}</span></label></div>
  <label class="chk" title="Subfolders can be opened and copied"><input type="checkbox" name="subfolders" ${f.noSub?"":"checked"}><span>Include subfolders</span></label>
  <div id="fsub"><h4 style="margin:14px 0 4px">Inherited subfolders</h4><p class="small muted">Ticked subfolders inherit this folder's publishing. Untick one to leave it, and everything inside it, out.</p>
  <p class="small"><b>Excluded:</b> <span id="fexl"></span></p>
  <div class="row between"><p class="small mono" id="fsp"></p><span class="row nowrap" id="fsall" style="gap:4px"><button class="btn sm ghost" type="button" data-fsall="1">Tick all</button><button class="btn sm ghost" type="button" data-fsall="0">Untick all</button></span></div><div id="fsl" class="col" style="gap:0;max-height:40vh;overflow:auto"></div></div>`,
  init:d=>{draw(d);load(base,d);
   d.querySelector("[name=subfolders]").addEventListener("change",()=>draw(d));
   d.querySelector("[name=path]").addEventListener("change",e=>{const v=e.target.value.trim();if(v&&v!==base){base=v;ex=[];draw(d);load(base,d)}});
   d.addEventListener("click",e=>{const o=e.target.closest("[data-fsp]");if(o){e.preventDefault();load(o.dataset.fsp,d);return}
    const x=e.target.closest("[data-fxdel]");if(x){e.preventDefault();ex.splice(+x.dataset.fxdel,1);draw(d);paint(d);return}
    const all=e.target.closest("[data-fsall]");if(all&&R){e.preventDefault();R.dirs.forEach(x=>setEx(rel(x.path),all.dataset.fsall==="1"));draw(d);paint(d)}});
   d.addEventListener("change",e=>{const x=e.target.closest("[data-fsx]");if(!x)return;setEx(x.dataset.fsx,x.checked);draw(d);paint(d)})},
  onOk:async v=>nodeApi("/api/folders","PUT",{name:f.name,path:v.path.trim(),subfolders:v.subfolders,exclude:ex})});
 if(r){toast("Saved");refreshSite();route()}};
ACT.unpublish=async a=>{if(await confirmDo(`Stop publishing <b>${esc(a)}</b>? The files are not deleted.`,"Stop")){await nodeApi("/api/folders?name="+encodeURIComponent(a),"DELETE");route()}};
ACT.browse=async()=>{let cur=($("#ffold [name=path]").value||"").trim();const load=async(p,d)=>{let r;try{r=await nodeApi("/api/browse?path="+encodeURIComponent(p||""))}catch(e){r=await nodeApi("/api/browse?path=")}cur=r.path;
  d.querySelector("#bpath").textContent=r.path||"This device";d.querySelector("#blist").innerHTML=(r.parent||r.path?`<button class="btn sm ghost" type="button" data-bp="${esc(r.parent)}">↑ Up</button>`:"")+r.dirs.map(x=>`<button class="btn sm ghost" style="justify-content:flex-start" type="button" data-bp="${esc(x.path)}">${svg("folder",16)}${esc(x.name)}</button>`).join("")};
 const r=await dialog({title:"Choose a folder",body:`<p class="small mono" id="bpath"></p><div id="blist" class="col" style="gap:2px;max-height:50vh;overflow:auto"></div>`,ok:"Use this folder",init:d=>{load(cur,d);d.addEventListener("click",e=>{const x=e.target.closest("[data-bp]");if(x){e.preventDefault();load(x.dataset.bp,d)}})},onOk:()=>cur});
 if(r){const f=$("#ffold");f.elements.path.value=r;if(!f.elements.name.value)f.elements.name.value=r.replace(/[\\/]+$/,"").split(/[\\/]/).pop().replace(":","")||"Drive"}};

async function setPower(el){const c=await nodeCfg(),n=c.node,st=S.site.settings||{};const nd=nodeById(S.node);
 FORMS.fpow=async v=>{await saveNode({noWake:!v.wakeOn,wakeTimersOff:!v.wakeTimers,keepAwake:!!v.keepAwake,keepAwakeOff:!v.keepAwake,warnSec:+v.warnSec,wakePort:+v.wakePort||n.wakePort,wakeRepeat:+v.wakeRepeat||n.wakeRepeat,bwLimitKb:+v.bwLimitKb||0,rclonePath:v.rclonePath||""});
  if(S.adv&&v.routerWake!==undefined)await api("/api/site/settings","POST",{routerWake:v.routerWake});
  setTimeout(()=>setPower(el),350)};
 el.innerHTML=`<div id="wolc"></div>`+card("Sleep and shut-down behaviour",form("fpow",[{key:"wakeOn",label:"Wake-on-LAN: let the cluster wake this device",type:"check",value:!n.noWake,help:"On by default for PCs and Linux devices. Off hides the Wake button and refuses wake requests for this device."},{key:"wakeTimers",label:"Allow wake timers to wake this device",type:"check",value:!n.wakeTimersOff,help:"When off, scheduled tasks and OS wake timers cannot wake this PC from sleep (Wake-on-LAN still works)."},{key:"keepAwake",label:"Keep this device awake while transfers and scheduled jobs run",type:"check",value:!n.keepAwakeOff},
  {key:"warnSec",label:"Countdown shown to a signed-in user before sleep or shut-down (seconds)",type:"number",value:n.warnSec},
  {key:"wakePort",label:"Wake packet port",type:"number",value:n.wakePort,adv:true},{key:"wakeRepeat",label:"Send each wake packet this many times",type:"number",value:n.wakeRepeat,adv:true},
  {key:"routerWake",label:"Router forward for waking from the internet (host:port, best effort)",value:st.routerWake||"",adv:true,help:"Forward a UDP port on the router to the subnet broadcast address; many routers refuse, so this is labelled best-effort."},
  {key:"bwLimitKb",label:"Global transfer bandwidth limit on this device (KB/s, 0 = none)",type:"number",value:n.bwLimitKb||0,adv:true},{key:"rclonePath",label:"rclone program (for cloud storage)",value:n.rclonePath||"",placeholder:c.rclone,adv:true}]),"Who sends the wake packet: the phone (on the LAN), then any awake device on the same network, then the always-on agent, then the router forward.")+
 (nd&&nd.os==="windows"?card("Temperature and fan sensors",`<p class="small">Temperatures, fan speeds, GPU data and disk activity come from <b>LibreHardwareMonitor</b>, which needs the <b>PawnIO</b> driver, a separate install. Without it every other metric still works.</p>
  <p class="small">PawnIO on ${esc(nd.name)}: ${nd.pawnio==="ok"?'<span class="good">installed</span>':nd.pawnio==="missing"?'<span class="warn">not installed</span>':"unknown"}</p>
  <div class="row">${nd.pawnio!=="ok"?`<button class="btn pri" data-act="pawnInfo" data-arg="${esc(nd.id)}">Install PawnIO…</button>`:""}<a class="btn" href="https://pawnio.eu" target="_blank" rel="noopener noreferrer">${svg("link",16)}pawnio.eu</a></div>`):"");
 if(hasCap(nd,"wolcheck")){try{const w=await nodeApi("/api/wol/readiness");$("#wolc").innerHTML=wolCard(w,S.node)+`<section class="card"><h3>Adapters</h3><div class="scroll"><table><tbody>${(w.adapters||[]).map(a=>`<tr><td><b>${esc(a.name)}</b><div class="xs muted">${esc(a.mac)}</div></td><td>${a.wired?"Wired":"Wireless"}</td><td>Magic packet: ${esc(a.magic)}</td><td>Allowed to wake: ${esc(a.allowWake)}</td></tr>`).join("")}</tbody></table></div></section>`}catch(e){}}}

async function setNotify(el){const st=S.site.settings,cfg=can("devices.config");let tok=null;try{tok=await api("/api/push/token")}catch(e){}
 FORMS.fpush=async v=>{await api("/api/site/settings","POST",{pushMode:v.pushMode,pushNode:v.pushNode,pushUrl:v.pushUrl});toast("Saved");refreshSite()};
 FORMS.fdeliver=async v=>{await api("/api/site/settings","POST",{webhook:v.webhook,ntfy:v.ntfy,ntfyContent:v.ntfyContent,alertsTlsAny:!!v.alertsTlsAny,smtp:{host:v.host,port:v.port,user:v.user,pass:v.pass,from:v.from,to:v.to,insecure:v.smtpAny?"1":""}});toast("Saved");refreshSite()};
 el.innerHTML=(cfg&&st?card("Push to phones",form("fpush",[{key:"pushMode",label:"Push gateway",type:"select",value:st.pushMode||"node",options:[["node","Run it on my own devices (default: the Cluster Master)"],["external","My own push server outside the home"],["off","Off"]]},
  {key:"pushNode",label:"Device that runs the gateway",type:"select",value:st.pushNode||"",options:[["","The Cluster Master (moves with it)"]].concat(S.site.nodes.map(n=>[n.id,n.name]))},{key:"pushUrl",label:"Address of my push server",value:st.pushUrl||"",placeholder:"https://push.example.com:47120"}]),
  `On by default: the Cluster Master runs the push gateway and phones with Action Tunnel connect to it, so alerts arrive while the app is closed. If the Cluster Master moves to another device, phones follow it within half a minute. The push carries no content: only a wake-up signal. The phone then fetches the alert text over its encrypted connection. No third party is involved: you run the gateway.`)+
  (S.me.master?card("Run your own push server",`<p class="small">To get alerts while the home network cannot be reached, run the gateway on any small server outside the home (a VPS), with the same program used for Linux agents:</p>
  <pre>./actiontunnel -push-gateway -port 47120 -push-key &lt;key below&gt;</pre><p class="small">Then choose “My own push server” above and enter its address. Open TCP port 47120 on that server.</p>
  <details><summary class="small">Show the push key</summary><p class="mono" style="word-break:break-all">${esc(st.pushKeyShown||"(stored on the devices; open this page on the cluster's first device as master to see it)")}</p></details>`):"")+
  card("Other ways to deliver alerts",form("fdeliver",[{key:"ntfy",label:"ntfy topic address (works with the ntfy app, self-hosted or ntfy.sh)",value:st.ntfy||"",placeholder:"https://ntfy.example.com/my-home-alerts",wide:true},{key:"ntfyContent",label:"Include the alert text in ntfy messages",type:"check",value:st.ntfyContent},
  {key:"webhook",label:"Webhook (JSON POST)",value:st.webhook||"",wide:true},{key:"alertsTlsAny",label:"Accept an invalid certificate (expired or self-signed) from the ntfy server and the webhook",type:"check",value:st.alertsTlsAny,help:"The connection stays encrypted, but the server is no longer verified: only for your own server on your own network."},{key:"host",label:"SMTP server",value:(st.smtp||{}).host||""},{key:"port",label:"Port",value:(st.smtp||{}).port||"587"},{key:"user",label:"SMTP user",value:(st.smtp||{}).user||""},{key:"pass",label:"SMTP password",type:"password",placeholder:"(unchanged)"},
  {key:"from",label:"From address",value:(st.smtp||{}).from||""},{key:"to",label:"Send warnings to (comma separated)",value:(st.smtp||{}).to||""},{key:"smtpAny",label:"Accept an invalid certificate from the SMTP server",type:"check",value:(st.smtp||{}).insecure==="1"}])):"")+
 card("This browser",`<p class="small">Alerts for you appear under the bell at the top. ${tok?"Push is "+(tok.mode==="off"?"off":"available to the app")+".":""}</p>`)}

// a still picture larger than needed is cut to a square and made 512 px here; a GIF is kept
// as it is, so it still moves
async function avatarData(f){if(f.type==="image/gif"){if(f.size>5<<20)throw new Error("The GIF is larger than 5 MB");return await new Promise((res,rej)=>{const r=new FileReader();r.onload=()=>res(r.result);r.onerror=()=>rej(new Error("Could not read the file"));r.readAsDataURL(f)})}
 const bmp=await createImageBitmap(f).catch(()=>{throw new Error("This picture cannot be read")});const s=Math.min(bmp.width,bmp.height),o=Math.min(512,s),c=document.createElement("canvas");c.width=c.height=o;
 c.getContext("2d").drawImage(bmp,(bmp.width-s)/2,(bmp.height-s)/2,s,s,0,0,o,o);const png=f.type==="image/png"||f.type==="image/webp";return c.toDataURL(png?"image/png":"image/jpeg",.88)}
ACT.avatarOff=async()=>{if(!await confirmDo("Remove your profile picture?","Remove"))return;await api("/api/me/avatar","POST",{data:""});S.me.avatar="";toast("Picture removed");shell();route()};
document.addEventListener("change",async e=>{if(e.target.id!=="avfile")return;const f=e.target.files[0];if(!f)return;
 try{const data=await avatarData(f);const r=await api("/api/me/avatar","POST",{data});S.me.avatar=r.avatar;toast("Profile picture saved");shell();route()}catch(err){toast(err.message,6000)}});
async function setAccount(el){
 FORMS.fpw=async(v,f)=>{if(v.new!==v.again){toast("The new passwords do not match");return}await api("/api/me/password","POST",{old:v.old,new:v.new});f.reset();toast("Password changed")};
 el.innerHTML=card("Signed in as "+S.me.user,`<p class="small">${S.me.master?"Master of "+esc(S.me.site):"Role: "+esc(cap(S.me.role||"custom"))}</p>`)+
  card("Profile picture",`<div class="row" style="gap:16px;align-items:center"><span id="avprev">${avatarHTML(S.me.user,S.me.avatar,88)}</span><div class="col" style="gap:8px"><p class="small muted">Shown next to your name across the cluster, in chat, and in the apps. PNG, JPEG, WebP or GIF (animated GIFs move), up to 5 MB. Large still pictures are made smaller here first.</p>
   <div class="row" style="gap:6px"><label class="btn pri">${svg("image",16)}Choose a picture…<input type="file" id="avfile" accept="image/png,image/jpeg,image/gif,image/webp" class="hide"></label>${S.me.avatar?'<button class="btn ghost danger" data-act="avatarOff">Remove</button>':""}</div></div></div>`)+
 card("Change password",form("fpw",[{key:"old",label:"Current password",type:"password",autocomplete:"current-password"},{key:"new",label:"New password (10 or more characters)",type:"password",autocomplete:"new-password"},{key:"again",label:"New password again",type:"password",autocomplete:"new-password"}],"Change password"))+
 card("Two-factor sign-in",S.me.totp?`<p class="small"><span class="good">On.</span> Signing in asks for a code from your authenticator app.</p><button class="btn danger" data-act="totpOff" style="align-self:flex-start">Turn off</button>`:`<p class="small">Off. Turn it on so a stolen password alone is not enough.</p><button class="btn pri" data-act="totpOn" style="align-self:flex-start">Turn on</button>`)+
 card("Where you are signed in",`<div id="mysess" class="col" style="gap:8px"><p class="small muted">Loading…</p></div>`)+
 (S.me.master?card("Recovery key",`<div id="myrec" class="col" style="gap:8px"><p class="small muted">Loading…</p></div>`):"")+
 (S.me.master||can("users.manage")?card("Lockdown",`<p class="small">A phone or computer was stolen and the recovery card is not at hand? Lockdown signs everyone out on every device, stops the VPN, voice and chat, and lets nobody sign in until a Master Recovery with the card. Nobody else can lift it, so starting it from a stolen device hurts only the thief.</p><button class="btn danger" data-act="lockNow" style="align-self:flex-start">${svg("lock",16)}Lock the cluster down…</button>`):"");
 mySessions();if(S.me.master)myRecovery(document.getElementById("myrec"))}
// 0.8.4: the recovery key (a 12-word card). It replaces the 0.8.3 recovery email.
async function myRecovery(el){if(!el)return;let r;
 try{r=await api("/api/recovery")}catch(e){el.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const why=`<p class="small muted">A printed card with 12 words. If a phone or computer is lost or stolen, or you forget the master password, it lets you sign everyone out, revoke the lost devices for good and give the master account a new key, from any device you keep. Nobody can do that without the card, not even with the master password or a stolen device.</p>`;
 if(!r.set){el.innerHTML=why+`<div class="banner warn small">${svg("warn",16)}<span class="grow">Not set up. Without it, a stolen device that holds the master key cannot be shut out, and a forgotten master password cannot be reset.</span></div><button class="btn pri" data-act="recMake" style="align-self:flex-start">Make a recovery card…</button>`;return}
 el.innerHTML=why+`<p class="small"><span class="good">On</span> since ${esc(new Date(r.created*1000).toLocaleDateString())}.${r.lastAt?` Last recovery ${esc(ago(r.lastAt))} on ${esc(r.lastOn||"")}.`:""}</p>
  <p class="small">To use it, open <span class="mono">/#/recover</span> on any device you keep, or <a href="#/recover">open the recovery page</a> now. To replace the card, run a recovery with the current one and revoke nothing: you get a new card, and everyone signs in once more. Lost it? On the recovery page of your Cluster Master choose <i>Lost the recovery card too?</i>: a new card replaces it after 72 hours.</p>`+
  (r.pending||[]).map(p=>`<div class="banner warn small">${svg("warn",16)}<span class="grow">A new recovery card was requested on ${esc(p.node)} ${esc(ago(p.time))}. It replaces the current card on ${esc(new Date(p.effective*1000).toLocaleString())}. If this was not you, <a href="#/recover">cancel it with the current card</a> and lock the cluster down.</span></div>`).join("")+
  (r.replaced?`<p class="small muted">The card was replaced ${esc(ago(r.replaced.effective))} (requested on ${esc(r.replaced.node)}).</p>`:"")}
ACT.recMake=async()=>{let p;try{p=await api("/api/recovery/phrase")}catch(e){toast(e.message,6000);return}
 try{await dialog({title:"Your recovery card",wide:true,ok:"Turn the recovery key on",body:`<p class="small">Print this card, or write the 12 words down in order, and keep it somewhere safe away from your devices. It is not shown again. Anyone who has it can take over the cluster.</p>
  ${recCardHTML(p)}<div class="row" style="gap:8px;margin-top:8px"><button class="btn" type="button" id="rcprint">${svg("print",16)}Print the card</button></div>
  <label class="chk small" style="margin-top:8px"><input type="checkbox" name="saved">I printed the card or wrote the words down</label>`,
  init:d=>{d.querySelector("#rcprint").onclick=()=>printRecCard(p);
   const rc=d.querySelector(".reccard");if(rc)rc.addEventListener("copy",()=>setTimeout(()=>{clearRecPrint();rc.innerHTML='<p class="small muted">Recovery phrase copied and cleared from screen.</p>'},0))},
  onOk:async v=>{if(!v.saved)throw new Error("Print the card or write the words down first, then tick the box.");await api("/api/recovery/key","POST",{phrase:p.phrase});toast("Recovery key on. Keep the card safe.",7000);myRecovery(document.getElementById("myrec"))}})}
 finally{clearRecPrint();p.phrase="";p.words=[];p.qr=""}};
// 0.8.3: the account's sessions on every device that answers, each with Sign out
function sessWhat(s){const ua=s.agent||"";
 if(s.kind==="app")return (s.device||"Phone").replace(/\s+\(\d+\)$/,"")+" · Android app"+((s.apps||[]).length?" "+(s.apps.join(", ")):s.app?" "+s.app:"")+(s.how==="qr"?" (QR code)":"");
 const b=/Edg\//.test(ua)?"Edge":/Chrome\//.test(ua)?"Chrome":/Firefox\//.test(ua)?"Firefox":/Safari\//.test(ua)?"Safari":"Browser";
 const os=/Windows/.test(ua)?"Windows":/Android/.test(ua)?"Android":/iPhone|iPad/.test(ua)?"iOS":/Mac OS/.test(ua)?"macOS":/Linux/.test(ua)?"Linux":"";
 if(s.kind==="portable")return "Portable Remote Desktop tool";
 return (/WebView2|ActionTunnel/i.test(ua)?"Windows app":b+(os?" on "+os:""))+(s.how==="qr"?" (QR code)":"")}
async function mySessions(){const el=$("#mysess");if(el===NOWHERE)return;let r;
 try{r=await api("/api/me/sessions")}catch(e){el.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const l=r.sessions||[];
 el.innerHTML=`<p class="small muted">Each device keeps its own sign-ins. Devices that are asleep or off are not listed.</p>`+l.map(s=>`<div class="row between trow" style="gap:10px"><div class="grow"><b>${esc(sessWhat(s))}</b>${s.current?' <span class="pill">This one</span>':""}
  <p class="small muted">Signed in on ${esc([s.nodeName].concat((s.also||[]).map(x=>x.nodeName)).filter((x,i,l)=>x&&l.indexOf(x)===i).join(", "))} · ${esc(s.ip||"")} · last used ${ago(s.lastUsed)} · ${s.stay?"stays signed in":"until "+day(s.expires)}</p></div>
  ${s.current?"":`<button class="btn sm ghost danger" data-act="mySessEnd" data-arg="${esc(s.node)}|${esc(s.id)}|${esc(s.kind==="app"?s.deviceId||"":"")}|${esc(JSON.stringify(s.also||[]))}">Sign out</button>`}</div>`).join("")+
  (l.length>1?`<button class="btn danger" data-act="mySessOthers" style="align-self:flex-start">Sign out everywhere else</button>`:"")}
ACT.mySessEnd=async a=>{const [node,id,device]=a.split("|",3),rest=a.split("|").slice(3).join("|");let also=[];try{also=JSON.parse(rest||"[]").map(x=>({node:x.node,id:x.id,deviceId:x.deviceId}))}catch(e){}
 await api("/api/me/sessions/end","POST",{node,id,device,also});toast("Signed out");mySessions()};
ACT.mySessOthers=async()=>{if(!await confirmDo("Sign out every other browser, app and phone signed in as "+esc(S.me.user)+"? Phones have to be signed in again with your password.","Sign out",true))return;
 const r=await api("/api/me/sessions/end","POST",{others:true});toast(r.ended+" signed out");mySessions()};
ACT.totpOn=async()=>{const r=await api("/api/me/totp","POST",{action:"begin"});await dialog({title:"Turn on two-factor sign-in",body:`<div class="row" style="gap:16px;align-items:flex-start"><img class="qr" src="${esc(safeUrl(r.qr))}" alt="QR code for the authenticator app"><div class="col grow"><p class="small">Scan with your authenticator app, or enter this key:</p><p class="mono" style="word-break:break-all">${esc(r.secret.match(/.{1,4}/g).join(" "))}</p></div></div>`,
 fields:[{key:"code",label:"Code from the app",required:true}],ok:"Turn on",onOk:async v=>{await api("/api/me/totp","POST",{action:"confirm",secret:r.secret,code:v.code});S.me.totp=true;toast("Two-factor sign-in is on");route()}})};
ACT.totpOff=async()=>{await dialog({title:"Turn off two-factor sign-in",fields:[{key:"code",label:"Current code from the app",required:true}],ok:"Turn off",okDanger:true,onOk:async v=>{await api("/api/me/totp","POST",{action:"disable",code:v.code});S.me.totp=false;route()}})};

function unitsCard(){const p=S.prefs;
 const row=(key,label,opts,cur)=>`<div class="row between trow" style="gap:10px"><span>${label}</span><div class="chips">${opts.map(o=>`<button class="chip" data-act="unitSet" data-arg="${key}:${o[0]}" aria-pressed="${cur===o[0]}">${o[1]}</button>`).join("")}</div></div>`;
 return `<section class="card"><h3>Units</h3><p class="small muted">Saved with your account, so the Android app, web and Windows app show the same.</p>
 ${row("units_temp","Temperature",[["C","°C"],["F","°F"]],p.units_temp||"C")}
 ${row("units","Network speed",[["bits","Mb/s"],["bytes","MB/s"]],p.units==="bytes"?"bytes":"bits")}
 ${row("units_size","Sizes",[["bin","1 KB = 1024 B"],["si","1 kB = 1000 B"]],p.units_size==="si"?"si":"bin")}
 ${row("units_clock","Clock",[["","Like this device"],["24","24-hour"],["12","12-hour"]],p.units_clock||"")}</section>`}
ACT.unitSet=async a=>{const [k,v]=a.split(":");S.prefs[k]=v;await savePrefs();toast("Saved to your profile");route()};
function setTheme(el){setThemeInner(el);el.insertAdjacentHTML("beforeend",unitsCard());if(window.skinCardHTML){el.insertAdjacentHTML("beforeend",skinCardHTML());skinCardFill()}}
function setThemeInner(el){const dark=isDark();
 if(!S.themeOpen){const p=PAL.find(x=>x[0]===theme.pal)||PAL[0],v=vars(p,dark);
  el.innerHTML=`<section class="card"><div class="row between"><h3>Theme</h3><span class="swatch" style="min-height:0;flex-direction:row;align-items:center;background:${v.bg};color:${v.text};border:2px solid ${v.accent}">${p[0]} · ${cap(theme.mode)}</span></div>
  <button class="btn ghost" data-act="topen" style="align-self:center" aria-label="Show all themes" title="Show all themes">${svg("chev",20)}</button></section>`;return}
 el.innerHTML=`<section class="card"><div class="row between"><h3>Mode</h3><div class="chips">${["system","light","dark"].map(m=>`<button class="chip" data-act="tmode" data-arg="${m}" aria-pressed="${theme.mode===m}">${cap(m)}</button>`).join("")}</div></div>
 <h3>Palette</h3><div class="swatches">${PAL.map(p=>{const v=vars(p,dark);return `<button class="swatch" data-act="tpal" data-arg="${p[0]}" aria-pressed="${theme.pal===p[0]}" style="background:${v.bg};color:${v.text};${theme.pal===p[0]?"border:2px solid "+v.accent:"border-color:"+v.line}">${p[0]}<span><i style="background:${v.surface};border:1px solid ${v.line}"></i><i style="background:${v.raised}"></i><i style="background:${v.text}"></i><i style="background:${v.accent}"></i></span></button>`}).join("")}</div>
 <label class="row" style="gap:10px"><label class="sw"><input type="checkbox" data-act="tsync" ${theme.sync!==false?"checked":""}><i></i></label><span>Use this theme on all my devices</span></label>
 <button class="btn ghost" data-act="topen" style="align-self:center" aria-label="Collapse" title="Collapse">${svg("chevup",20)}</button></section>`}
ACT.topen=()=>{S.themeOpen=!S.themeOpen;route()};
// the theme list folds away whenever Settings is opened again
addEventListener("hashchange",()=>{if(!/^#\/settings\/theme/.test(location.hash))S.themeOpen=false});
ACT.tmode=a=>{theme.mode=a;applyTheme(true);route()};ACT.tpal=a=>{theme.pal=a;applyTheme(true);route()};ACT.tsync=()=>{theme.sync=!(theme.sync!==false);applyTheme(true)};

async function setUpdates(el){const c=await nodeCfg(),st=S.site.settings||{};const nd=nodeById(S.node)||{};
 FORMS.fupd=async v=>{await saveNode({autoUpdate:v.autoUpdate,updateChannel:v.updateChannel});if(S.me.master){const b={updateUrl:(v.updateUrl||"").trim()};if(v.updateToken)b.updateToken=v.updateToken.trim();await api("/api/site/settings","POST",b);await refreshSite()}};
 el.innerHTML=card("Version",`<p>Action Tunnel <b>${esc(c.version)}</b> on ${esc(c.node.name)} <span class="xs muted">(${esc(c.os)})</span></p>
  ${c.os==="synology"?`<p class="xs muted">Package Center lists the version of the package installed by hand; updates from here replace the program inside it, so the two can differ. This page always shows what actually runs.</p>`:""}
  <div id="updlast"></div><div class="row"><button class="btn pri" data-act="updCheck">${svg("refresh",16)}Check for updates</button></div><div id="updr" class="col" style="gap:8px"></div>`,
  "Looks for a newer release of this device's own package on GitHub. Each release is signed with the Action Tunnel release key, so nothing else is installed.")+
 card("Update source",form("fupd",[{key:"updateUrl",label:"GitHub project or update address",value:st.updateUrl||"",placeholder:"https://github.com/InoSiX/ActionTunnel",wide:true,help:"Leave empty for the Action Tunnel project on GitHub."},
  {key:"updateToken",label:"GitHub token (only for a private repository)",type:"password",value:"",placeholder:st.updateToken==="set"?"Saved. Type a new one to replace it.":"github_pat_…",wide:true,help:tokenHelp(st.updateTokenInfo)},
  {key:"updateChannel",label:"Channel",type:"select",value:c.node.updateChannel,options:[["stable","Stable"],["beta","Beta"]]},
  {key:"autoUpdate",label:"Install updates on this device automatically (checked once a day)",type:"check",value:c.node.autoUpdate}]));ACT.updCheck().catch(()=>{})}
ACT.updCheck=async(a,b)=>{const out=$("#updr");out.innerHTML='<p class="small"><span class="spin"></span> Checking…</p>';b&&(b.disabled=true);let r;
 try{r=await nodeApi("/api/update/check")}finally{b&&(b.disabled=false)}
 const L=r.last;if(L&&L.result==="failed"&&L.to&&r.current&&(r.current===L.to||verNewer(r.current,L.to))){L.result="ok";L.message="Now running "+r.current+". An earlier attempt had failed."}$("#updlast").innerHTML=(L&&L.result?`<div class="banner ${L.result==="ok"?"good":"crit"}"><span class="grow small"><b>Last update ${L.result==="ok"?"worked":"failed"}</b> (${ago(L.done||L.started)}): ${esc(L.message)}</span></div>`:L?`<div class="banner"><span class="grow small">Installing ${esc(L.to)} since ${ago(L.started)}…</span></div>`:"")+
  (r.dsmPackage&&r.dsmPackage!==r.current?`<p class="small">Package Center lists <b>${esc(r.dsmPackage)}</b>; Action Tunnel runs <b>${esc(r.current)}</b>.</p>`:"");
 const src=r.github?`GitHub ${esc(r.github)}`:esc(r.source||"");
 if(r.error){out.innerHTML=`<div class="banner warn"><span>${esc(r.error)}</span></div><p class="xs muted">Source: ${src}</p>`;return}
 const mine=(r.packages||[]).filter(p=>p.mine),other=(r.packages||[]).filter(p=>!p.mine);
 const pk=p=>`<div class="row between trow"><div><b>${esc(p.label||p.key)}</b><div class="xs muted mono">${esc(p.file||"")}${p.size?" · "+bytes(+p.size):""}</div></div>${p.link?`<a class="btn sm" href="${esc(safeUrl(p.link))}" target="_blank" rel="noopener noreferrer">${svg("link",16)}Open</a>`:`<button class="btn sm" data-act="updDownload" data-arg="${esc(p.key)}">${svg("download",16)}Download</button>`}</div>`;
 out.innerHTML=(r.available?`<div class="banner"><span class="grow">Version <b>${esc(r.latest)}</b> is available (this device runs ${esc(r.current)}). ${esc(r.notes||"")}</span>${r.canApply?`<button class="btn sm pri" data-act="updApply">Install on ${esc(nodeName(S.node))}</button>`:""}</div>`
  :`<p class="small"><span class="good">Up to date.</span> The newest release is ${esc(r.latest)}.</p>`)+
  (mine.length?`<div><p class="small"><b>Package for this device</b></p>${mine.map(pk).join("")}</div>`:"")+
  (other.length?`<details><summary class="small">Packages for other Cluster Nodes</summary>${other.map(pk).join("")}</details>`:"")+`<p class="xs muted">Source: ${src}</p>`};
ACT.updDownload=a=>{const u="/api/update/download?key="+encodeURIComponent(a)+(S.node&&S.me&&S.node!==S.me.node?"&node="+encodeURIComponent(S.node):"");const l=document.createElement("a");l.href=window.AT_FIX?AT_FIX(u):u;l.target="_blank";l.rel="noopener noreferrer";document.body.appendChild(l);l.click();l.remove();toast("Downloading. Check the SHA-256 shown on GitHub if you copy the file elsewhere.",5000)};
ACT.updApply=async()=>{let pn="";try{pn=(await nodeApi("/api/update/check")).pairNote||""}catch(e){}if(!await confirmDo(`Install the update on <b>${esc(nodeName(S.node))}</b> now? The service restarts; running transfers resume afterwards.${pn?" "+esc(pn):""}`,"Install"))return;await followUpdate(S.node)};
// Install, then follow the device through its restart until it reports the new version, or
// say plainly that it did not take (0.6.5). After 1.0.9 this runs in a dock, not a dialog, so
// the app stays usable meanwhile. Closing the dock only hides it: the result is then a toast,
// and pressing Update again brings the dock back.
const UPDF={};
function updDockShow(w){let dk=document.getElementById("adocks");if(!dk){dk=document.createElement("div");dk.id="adocks";document.body.appendChild(dk)}dk.appendChild(w)}
async function followUpdate(id){const dlg=$("#dlg");if(dlg.open)dlg.close();
 if(UPDF[id]){updDockShow(UPDF[id]);return}
 const name=nodeName(id),self=S.me&&id===S.me.node;let target="",from=(nodeById(id)||{}).version||"";
 const steps=[["send","Downloading and checking the signed release"],["restart","Restarting "+name],["back","Waiting for "+name+" to answer"],["check","Checking the version it runs"]];
 const w=UPDF[id]=document.createElement("div");w.className="adock updock";w.setAttribute("role","status");w.setAttribute("aria-label","Updating "+name);
 w.innerHTML=`<header class="awh"><span class="awt"><span class="acc" style="display:flex">${svg("refresh",16)}</span><b class="ell">Updating ${esc(name)}</b></span><span class="awctl"><button class="awbtn x" type="button" data-aw="close" title="Hide" aria-label="Hide">${svg("x",14)}</button></span></header><div class="awb"><div class="col" data-u="steps" style="gap:0"></div><div data-u="msg"></div></div>`;
 w.querySelector("[data-aw=close]").onclick=()=>w.remove();updDockShow(w);
 const st={};const draw=()=>{w.querySelector("[data-u=steps]").innerHTML=steps.map(([k,l])=>`<div class="row nowrap trow" style="gap:10px">${st[k]==="run"?'<span class="spin"></span>':st[k]==="ok"?`<span class="good">${svg("check",16)}</span>`:st[k]==="fail"?`<span class="crit">${svg("x",16)}</span>`:'<span style="width:16px;display:inline-block;flex:none"></span>'}<span class="small ${st[k]?"":"muted"}">${esc(l)}</span></div>`).join("")};
 const msg=h=>{w.querySelector("[data-u=msg]").innerHTML=h};
 // the end: the dock keeps the result (a good one goes away by itself), a hidden dock toasts it
 const end=(ok,text)=>{delete UPDF[id];if(!document.body.contains(w))toast(text,8000);else if(ok)setTimeout(()=>w.remove(),20000)};
 draw();st.send="run";draw();let r;
 try{r=await api("/api/update/apply","POST",{},id);target=r.version||""}catch(e){st.send="fail";draw();msg(`<div class="banner crit"><span class="grow small">${esc(e.message)}</span></div>`);end(false,"Update of "+name+" failed: "+e.message);return}
 // after 1.0.2: the other Cluster Master is installing; this one waits for it, then installs by itself
 if(r.waiting){msg(`<div class="banner"><span class="grow small">${esc(r.waiting)} It carries on by itself.</span></div>`);
  const w0=Date.now();let x=null;while(Date.now()-w0<2400000){await new Promise(y=>setTimeout(y,10000));try{x=await api("/api/update/check","GET",undefined,id)}catch(e){x=null;break}
   if(!x||!x.waiting)break;msg(`<div class="banner"><span class="grow small">${esc(x.waiting)} It carries on by itself.</span></div>`)}
  msg("")}
 st.send="ok";st.restart="run";draw();await new Promise(x=>setTimeout(x,6000));st.restart="ok";st.back="run";draw();
 const t0=Date.now();let u=null;while(Date.now()-t0<300000){await new Promise(x=>setTimeout(x,5000));try{u=await api("/api/update/check","GET",undefined,id);if(u&&u.current&&u.current!==from)break;if(u&&u.last&&u.last.result)break}catch(e){u=null}}
 if(!u){st.back="fail";draw();msg(`<div class="banner crit"><span class="grow small">${esc(name)} has not answered for 5 minutes. It may still be installing; if it stays away, open Admin › Devices › Diagnostics, or check the device itself.</span></div>`);end(false,name+" has not answered for 5 minutes after the update");return}
 st.back="ok";st.check="run";draw();const ok=u.current===target||(target&&verNewer(u.current,target))||(u.last&&u.last.result==="ok"&&u.last.to===u.current);
 st.check=ok?"ok":"fail";draw();await refreshSite();
 msg(ok?`<div class="banner good"><span class="grow small"><b>${esc(name)} now runs ${esc(u.current)}.</b>${u.dsmPackage&&u.dsmPackage!==u.current?` DSM's Package Center still lists ${esc(u.dsmPackage)}: that is the package installed by hand. Action Tunnel itself runs ${esc(u.current)}; install the new .spk from Package Center to change what it lists.`:""}</span></div>`
  :`<div class="banner crit"><span class="grow small"><b>The update did not take.</b> ${esc((u.last&&u.last.message)||name+" still runs "+u.current+".")}</span></div>`);
 end(ok,ok?name+" now runs "+u.current:"The update of "+name+" did not take");
 if(self&&ok)setTimeout(boot,4000)}

async function setBackup(el){let bk=null;try{if(can("users.manage"))bk=await nodeApi("/api/backup")}catch(e){}
 const hrs=[[0,"Off"],[6,"Every 6 hours"],[24,"Every day"],[168,"Every week"]];
 FORMS.fbk=async v=>{const r=await nodeApi("/api/backup","POST",{dir:v.dir,hours:+v.hours,keep:+v.keep,pass:v.pass,now:false});toast("Saved");route()};
 el.innerHTML=(bk?card("Automatic backups",form("fbk",[{key:"dir",label:"Folder on "+nodeName(S.node),value:bk.dir||"",placeholder:bk.suggest,wide:true,browse:{abs:1,node:S.node},help:"A folder on this device, ideally another disk, a NAS share or a synced folder."},
   {key:"hours",label:"How often",type:"select",value:bk.hours||0,options:hrs},{key:"keep",label:"Copies to keep",type:"number",value:bk.keep||10,min:1,max:365},
   {key:"pass",label:"Passphrase (10+ characters)",type:"password",value:"",placeholder:bk.passSet?"Saved. Type a new one to replace it.":"",help:"Needed to restore. Keep it somewhere safe: without it the backups cannot be opened."}])+
   `<div class="row"><button class="btn" data-act="bkNow">Back up now</button></div>
   <p class="small">${bk.last?`Last backup: ${when(bk.last)} ${bk.lastError?`<span class="warn">failed: ${esc(bk.lastError)}</span>`:'<span class="good">OK</span>'}`:"No backup made yet."}</p>
   ${bk.files.length?`<details><summary class="small">${bk.files.length} backup${bk.files.length>1?"s":""} in the folder</summary>${bk.files.map(f=>`<div class="row between trow"><span class="small mono">${esc(f.name)}</span><span class="row"><span class="xs muted">${bytes(f.size)}</span><button class="btn sm ghost" data-act="bkGet" data-arg="${esc(f.name)}">${svg("download",16)}</button></span></div>`).join("")}</details>`:""}`,
   "The cluster (users, permissions, devices, storage, schedules) and this device's settings, encrypted with your passphrase. To restore on a reinstalled device, choose Restore from a backup on its setup screen."):"")+
 card("Profile and settings",`<div class="col" style="gap:10px">
   <div class="row between"><div><b>My profile</b><p class="xs muted">Theme, units, Home and Monitor layout, folded sections and fan names. Not your password.</p></div><div class="row"><button class="btn sm" data-act="profExport">${svg("download",16)}Export</button><button class="btn sm" data-act="profImport">${svg("upload",16)}Import</button></div></div>
   ${can("devices.config",S.node)?`<div class="row between"><div><b>Settings of ${esc(nodeName(S.node))}</b><p class="xs muted">Connection, internet name, power, transfer and update settings, to copy to another device or keep. No keys, tokens or folders.</p></div><div class="row"><button class="btn sm" data-act="cfgExport">${svg("download",16)}Export</button><button class="btn sm" data-act="cfgImport">${svg("upload",16)}Import</button></div></div>`:""}</div>`,"Plain JSON files with nothing secret in them.")+
 card("Export configuration",`<p class="small">An encrypted file with this device's settings and the cluster database (users, permissions, devices, storage, schedules). A rebuilt PC can rejoin from it without pairing everything again.</p><div class="row end"><label class="f">Passphrase (10 or more characters)<input type="password" id="expw"></label><button class="btn" data-act="export">Download backup</button></div>`)+
 card("Import configuration",`<div class="row end"><label class="f">Backup file<input type="file" id="imfile" accept=".atbackup"></label><label class="f">Passphrase<input type="password" id="impw"></label><button class="btn" data-act="import">Import</button></div>`)+
 (S.me.master?card("Destroy the cluster",`<p class="small">Deletes ${esc(S.me.site)} everywhere: first on every other Cluster Node, then on the Cluster Master (${esc((S.site.nodes.find(n=>n.relay)||{}).name||"")}). Each device shows a new setup code afterwards. Accounts, permissions, storage, schedules and addons are gone. Files on the devices are not touched.</p><p class="xs muted">Runs from the Cluster Master. Sleeping devices can be woken from the dialog.</p><div class="row"><button class="btn danger" data-act="siteDestroy">Destroy cluster…</button></div>`):"")+
 card("Leave the cluster",`<p class="small">Removes this device from ${esc(S.me.site)}. It shows a new setup code and can be added to a cluster again. Other Cluster Nodes keep working.</p><div class="row"><button class="btn danger" data-act="leave" data-arg="0">Leave cluster</button><button class="btn danger" data-act="leave" data-arg="1">Factory reset this device</button></div>`)}
ACT.bkNow=async(a,b)=>{b.disabled=true;b.textContent="Backing up…";try{const f=$("#fbk"),v=formValues(f);const r=await nodeApi("/api/backup","POST",{dir:v.dir,hours:+v.hours,keep:+v.keep,pass:v.pass,now:true});toast("Backup written: "+r.file,6000);route()}finally{b.disabled=false;b.textContent="Back up now"}};
ACT.bkGet=a=>{const u="/api/backup/file?name="+encodeURIComponent(a)+(S.node&&S.node!==S.me.node?"&node="+encodeURIComponent(S.node):"");const l=document.createElement("a");l.href=window.AT_FIX?AT_FIX(u):u;l.download=a;document.body.appendChild(l);l.click();l.remove()};
ACT.profExport=()=>{downloadJSON(`ActionTunnel-profile-${S.me.user}.json`,{type:"actiontunnel-profile",version:1,exported:new Date().toISOString(),theme,layout:S.prefs})};
ACT.profImport=async()=>{const f=await pickFile(".json,application/json");if(!f)return;let j;try{j=JSON.parse(await f.text())}catch(e){toast("That file is not a profile");return}
 if(!j||j.type!=="actiontunnel-profile"){toast("That file is not an Action Tunnel profile");return}
 if(!await confirmDo("Replace your theme, units and layouts with the ones in this file?","Import"))return;
 if(j.layout&&typeof j.layout==="object")S.prefs=j.layout;if(j.theme&&j.theme.pal){theme=Object.assign(theme,j.theme)}
 await api("/api/me/prefs","POST",{layout:S.prefs,theme});applyTheme();toast("Profile imported");route()};
const CFG_KEYS=["mode","upnp","port","publicPort","ddnsProvider","ddnsDomain","ddnsUrl","publicIpUrl","homeNet","sampleSec","historyDays","logDays","keepAwake","keepAwakeOff","wakeTimersOff","warnSec","wakePort","wakeRepeat","chunkKb","bwLimitKb","rclonePath","autoUpdate","updateChannel","logLevel","notifyConnect","pushGateway","desc","webUi"];
ACT.cfgExport=async()=>{const c=await nodeCfg(),n=c.node,o={};CFG_KEYS.forEach(k=>{if(n[k]!==undefined)o[k]=n[k]});o.keepAwake=!n.keepAwakeOff;o.keepAwakeOff=!!n.keepAwakeOff;downloadJSON(`ActionTunnel-settings-${n.name}.json`,{type:"actiontunnel-settings",version:1,from:n.name,os:c.os,exported:new Date().toISOString(),settings:o})};
ACT.cfgImport=async()=>{const f=await pickFile(".json,application/json");if(!f)return;let j;try{j=JSON.parse(await f.text())}catch(e){toast("That file is not a settings export");return}
 if(!j||j.type!=="actiontunnel-settings"||typeof j.settings!=="object"){toast("That file is not an Action Tunnel settings export");return}
 const o={};CFG_KEYS.forEach(k=>{if(j.settings[k]!==undefined)o[k]=j.settings[k]});
 if(!await confirmDo(`Apply ${Object.keys(o).length} settings from <b>${esc(j.from||"the file")}</b> to <b>${esc(nodeName(S.node))}</b>? Settings that need a restart are staged.`,"Apply"))return;
 await saveNode(o);route()};
ACT.export=async()=>{const pw=$("#expw").value;const r=await fetch("/api/config/export",{method:"POST",headers:{"X-AT":"1","Content-Type":"application/json"},body:JSON.stringify({passphrase:pw})});
 if(!r.ok){const j=await r.json();toast(j.error);return}const b=await r.blob();const u=URL.createObjectURL(b),a=document.createElement("a");a.href=u;a.download=(r.headers.get("content-disposition")||"").split('"')[1]||"ActionTunnel.atbackup";a.click();setTimeout(()=>URL.revokeObjectURL(u),60000)};
ACT.import=async()=>{const f=$("#imfile").files[0];if(!f)return;const data=await new Promise(res=>{const fr=new FileReader();fr.onload=()=>res(fr.result.split(",")[1]);fr.readAsDataURL(f)});await api("/api/config/import","POST",{passphrase:$("#impw").value,data});toast("Imported")};
ACT.leave=async a=>{if(!await confirmDo(a==="1"?"Factory reset: leave the cluster and forget published folders, transfers and history on this device?":"Leave the cluster on this device?",a==="1"?"Reset":"Leave",true))return;await api("/api/node/leave","POST",{reset:a==="1"});toast("Done");setTimeout(boot,3000)};

// ---------- welcome wizard, shown after creating or joining a site ----------
const WSTEPS=[["recovery","Recovery card","Twelve words that take the cluster back if a device is stolen or the master password is forgotten."],
 ["connection","Internet access","How phones reach this device away from home, and its internet name (dynamic DNS)."],
 ["power","Power and wake","Wake-on-LAN readiness and what this device does when asked to sleep or shut down."],
 ["folders","Shared folders","Folders on this device that accounts can browse and transfer."],
 ["devices","Your other Cluster Nodes","Other PCs, NAS boxes and agents in this cluster."],
 ["phone","Your phone","Pair the Android app to control the cluster from anywhere."]];
VIEWS.welcome=async V=>{const i=Math.max(0,WSTEPS.findIndex(s=>s[0]===S.sub));const st=WSTEPS[i];S.node=S.me.node;
 V.innerHTML=head("Welcome to "+(S.me.site||"Action Tunnel"),"A few settings to finish. Each step is optional and can be changed later in Settings.")+
  `<div class="steps">${WSTEPS.map((s,k)=>`<span class="${k===i?"on":""}">${k+1}. ${esc(s[1])}</span>`).join("")}</div>
  <section class="card"><h3>${esc(st[1])}</h3><p class="small muted">${esc(st[2])}</p></section><div id="sv" class="col" style="gap:16px"><p class="empty">Loading…</p></div>
  <div class="row between" style="margin-top:12px">${i?`<a class="btn" href="#/welcome/${WSTEPS[i-1][0]}">Back</a>`:"<span></span>"}<div class="row"><a class="btn ghost" href="#/home">Skip the rest</a>
  ${i<WSTEPS.length-1?`<a class="btn pri" href="#/welcome/${WSTEPS[i+1][0]}">Next</a>`:`<a class="btn pri" href="#/home">Finish</a>`}</div></div>`;
 const el=$("#sv");
 try{if(st[0]==="recovery"){el.innerHTML=S.me.master?`<section class="card"><div id="myrec" class="col" style="gap:8px"><p class="small muted">Loading…</p></div></section>`:`<section class="card"><p class="small">Only the master makes the recovery card.</p></section>`;if(S.me.master)await myRecovery(document.getElementById("myrec"))}
  else if(st[0]==="connection")await setConnection(el);else if(st[0]==="power")await setPower(el);else if(st[0]==="folders")await setFolders(el);
  else if(st[0]==="devices"){await refreshSite();el.innerHTML=`<section class="card">${S.site.nodes.map(n=>`<div class="siteitem"><span class="dot ${n.online?"on":"off"}"></span><div class="grow"><b>${esc(n.name)}</b><div class="xs muted">${esc(n.os||n.kind||"")}${n.self?" · this device":""}</div></div></div>`).join("")}
   <p class="small">To add another device, install Action Tunnel on it and open it: it finds this cluster on your network and offers to join. Devices elsewhere can join by entering the internet name from step 1.</p>${can("devices.pair")?`<button class="btn" data-act="addNode" style="align-self:flex-start">Add a device by address</button>`:""}</section>`}
  else el.innerHTML=`<section class="card"><p class="small">Install Action Tunnel on the phone, tap <b>Pair with a cluster</b>, and scan the code. Set the internet name in step 1 first, so the phone also works away from home.</p>${can("devices.pair")?`<button class="btn pri" data-act="pairPhone" style="align-self:flex-start">Show the pairing code</button>`:'<p class="small muted">Your account cannot pair phones; ask an admin.</p>'}</section>`}
 catch(e){el.innerHTML=`<div class="banner crit">${esc(e.message)}</div>`}};

// Shows what was saved as the update token without showing it, and how to make the right kind.
function tokenHelp(t){t=t||{};const how="Paste only the token itself: it starts with github_pat_ (fine-grained, recommended) or ghp_. On GitHub: Settings › Developer settings › Personal access tokens › Fine-grained tokens › Generate new token; Repository access: only this repository; Permissions › Contents: Read-only. Not a password, session cookie or SSH key.";
 if(!t.set)return how;if(t.shape!=="ok")return "The saved value is not a GitHub token. "+how;
 return `Saved: ${t.kind} token ${t.hint}${t.trimmed?" (extra text around it was removed)":""}. ${t.kind==="classic"?"A classic token can read every repository of the account; a fine-grained one limited to this repository is safer. ":""}It stays on your devices; downloads pass through them.`}

// the relay holder's settings, from any device: the request is passed on to it
ACT.relayCfg=a=>{setNode(a);location.hash="#/settings/connection"};

// ---------- destroy the site (0.6.5) ----------
// The relay holder wipes every other device, then itself. The dialog shows each step;
// a sleeping device can be woken, retried or skipped.
ACT.siteDestroy=async()=>{const h=(S.site.nodes||[]).find(n=>n.relay);if(!h){toast("No Cluster Master is online");return}
 const call=b=>api("/api/site/destroy","POST",b,h.id);let plan;try{plan=await call({step:"plan"})}catch(e){toast(e.message,8000);return}
 const ok=await dialog({title:"Destroy "+plan.site+"?",okDanger:true,ok:"Continue",body:`<div class="banner crit">${svg("warn",18)}<span class="grow small">This cannot be undone. Make a backup first (Export configuration) if you may want the cluster back.</span></div>
  <p class="small">In this order:</p><ol class="small">${plan.devices.map(d=>`<li>${esc(d.name)}${d.online?"":' <span class="warn">(asleep or offline)</span>'}</li>`).join("")}<li><b>${esc(plan.holderName)}</b>, the Cluster Master, last</li></ol>
  <p class="small">Phones forget the cluster the next time they connect. Type <b>${esc(plan.site)}</b> to confirm.</p>`,fields:[{key:"confirm",label:"Cluster name",required:true}],
  onOk:v=>{if(v.confirm.trim().toLowerCase()!==plan.site.trim().toLowerCase())throw new Error("The name does not match");return v}});
 if(!ok)return;
 const st={};plan.devices.forEach(d=>st[d.id]={s:"wait",msg:""});let selfSt={s:"wait",msg:""},running=true,dlgEl;
 const pill=s=>({wait:'<span class="pill">Waiting</span>',run:'<span class="pill warn"><span class="spin"></span> Deleting…</span>',done:'<span class="pill good">Deleted</span>',fail:'<span class="pill crit">Failed</span>',skip:'<span class="pill">Skipped</span>',wake:'<span class="pill warn"><span class="spin"></span> Waking…</span>'}[s]);
 const draw=()=>{if(!dlgEl)return;const L=dlgEl.querySelector("#dstl");if(!L)return;
  L.innerHTML=plan.devices.map(d=>{const x=st[d.id];return `<div class="row between nowrap trow"><div class="grow" style="min-width:0"><b>${esc(d.name)}</b>${x.msg?`<p class="xs ${x.s==="fail"?"crit":"muted"}">${esc(x.msg)}</p>`:""}</div>
   <div class="row nowrap" style="gap:6px">${pill(x.s)}${x.s==="fail"?`${d.canWake?`<button class="btn sm" type="button" data-dw="${esc(d.id)}">${svg("bolt",14)}Wake</button>`:""}<button class="btn sm" type="button" data-dr="${esc(d.id)}">Retry</button><button class="btn sm ghost" type="button" data-ds="${esc(d.id)}">Skip</button>`:""}</div></div>`}).join("")+
   `<div class="row between nowrap trow"><div class="grow"><b>${esc(plan.holderName)}</b> <span class="xs muted">Cluster Master, last</span>${selfSt.msg?`<p class="xs muted">${esc(selfSt.msg)}</p>`:""}</div>${pill(selfSt.s)}</div>`;
  const asleep=plan.devices.filter(d=>!d.online&&d.canWake&&st[d.id].s!=="done");
  const wb=dlgEl.querySelector("#dstwake");if(wb)wb.classList.toggle("hide",!asleep.length||!running)};
 const one=async d=>{st[d.id]={s:"run",msg:""};draw();try{await call({step:"device",id:d.id});st[d.id]={s:"done",msg:""}}catch(e){st[d.id]={s:"fail",msg:e.message}}draw()};
 const waitOnline=async(id,ms)=>{const t0=Date.now();while(Date.now()-t0<ms){await new Promise(r=>setTimeout(r,5000));await refreshSite();const n=nodeById(id);if(n&&n.online)return true}return false};
 const wake=async id=>{const d=plan.devices.find(x=>x.id===id);st[id]={s:"wake",msg:"Wake sent; waiting up to 3 minutes for it to come online"};draw();
  try{await api("/api/wake","POST",{id})}catch(e){st[id]={s:"fail",msg:"Wake failed: "+e.message};draw();return}
  if(await waitOnline(id,180000)){d.online=true;await one(d)}else{st[id]={s:"fail",msg:"It did not come online. Wake it by hand, then Retry, or Skip it."};draw()}};
 const finish=async()=>{const left=plan.devices.filter(d=>st[d.id].s!=="done"&&st[d.id].s!=="skip");const fb=dlgEl&&dlgEl.querySelector("#dstfin");
  if(left.length||selfSt.s!=="wait"){if(fb)fb.classList.add("hide");return}
  // skipped devices: the user confirms with Finish; otherwise the holder goes straight away
  if(plan.devices.some(d=>st[d.id].s==="skip")&&fb){fb.classList.remove("hide");return}
  await last()};
 const last=async()=>{const fb=dlgEl&&dlgEl.querySelector("#dstfin");if(fb)fb.classList.add("hide");selfSt={s:"run",msg:""};draw();try{const r=await call({step:"self",confirm:ok.confirm});selfSt={s:"done",msg:r.message};running=false;draw();
  const x=dlgEl.querySelector("#dstmsg");x.innerHTML=`<div class="banner good"><span class="grow small"><b>${esc(plan.site)} is destroyed.</b> This window returns to the setup screen in a few seconds.</span></div>`;setTimeout(()=>{$("#dlg").close();boot()},6000)}
  catch(e){selfSt={s:"fail",msg:e.message};draw()}};
 dialog({title:"Destroying "+plan.site,wide:true,cancel:"Close",body:`<p class="small muted">Other Cluster Nodes first, then the Cluster Master. Keep this window open.</p><div id="dstmsg"></div><div id="dstl" class="col" style="gap:0"></div>`,
  extra:`<button class="btn hide" type="button" id="dstwake">${svg("bolt",16)}Wake sleeping devices</button><button class="btn danger hide" type="button" id="dstfin">Finish: delete on ${esc(plan.holderName)}</button>`,
  init:async d=>{dlgEl=d.closest("dialog")||$("#dlg");draw();
   dlgEl.addEventListener("click",async e=>{const w=e.target.closest("[data-dw]"),r=e.target.closest("[data-dr]"),s=e.target.closest("[data-ds]");
    if(w){e.preventDefault();await wake(w.dataset.dw);finish()}
    if(r){e.preventDefault();await one(plan.devices.find(x=>x.id===r.dataset.dr));finish()}
    if(s){e.preventDefault();st[s.dataset.ds]={s:"skip",msg:"Keeps the old configuration. Use Leave cluster on it later."};draw();finish()}
    if(e.target.closest("#dstwake")){e.preventDefault();await Promise.all(plan.devices.filter(x=>!x.online&&x.canWake&&st[x.id].s!=="done").map(x=>wake(x.id)));finish()}
    if(e.target.closest("#dstfin")){e.preventDefault();e.target.closest("#dstfin").classList.add("hide");await last()}});
   for(const x of plan.devices){if(!x.online&&x.canWake){st[x.id]={s:"fail",msg:"Asleep or offline. Wake it, or Skip it."};draw();continue}await one(x)}
   await finish()}})};
