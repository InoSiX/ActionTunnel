"use strict";
// after 1.0.2: Tools › USB over IP. A USB device plugged into one device of the cluster is used on
// another, as if plugged in there (usbip.go); or someone shares a controller or USB device from a
// web browser through a link (usbip_guest.go).

const USB_ICON={securitykey:"🔑",gamepad:"🎮",storage:"💾",smartcard:"🪪",serial:"🔌",dongle:"🔐",printer:"🖨️",keyboard:"⌨️",audio:"🎧",camera:"📷",input:"🕹️",network:"📶",phone:"📱",other:"🔧"};
const USB={data:null,err:"",mode:{},target:{}};
const usbModeName=(m,d)=>((d&&d.modes||[]).find(x=>x.id===m)||{name:m==="lossless"?"Lossless":"Low Lag"}).name;
const usbHex=n=>(n||0).toString(16).padStart(4,"0");
function toolsUsb(el,n){el.innerHTML=`<div id="usbv" class="col" style="gap:16px"><p class="small muted"><span class="spin"></span> Looking for USB devices on ${esc(n.name)}…</p></div>`;usbLoad(n)}
async function usbLoad(n){const box=$("#usbv");if(box===NOWHERE)return;
 try{USB.data=await nodeApi("/api/usb");USB.err=""}catch(e){USB.data=null;USB.err=e.message}
 usbDraw(n);clearTimeout(USB.t);USB.t=setTimeout(()=>{if(S.view==="tools"&&S.sub==="usb"&&$("#usbv")!==NOWHERE&&!document.querySelector("#usbv select:focus"))usbLoad(nodeById(S.node)||n)},8000)}
function usbDraw(n){const box=$("#usbv");if(box===NOWHERE)return;const d=USB.data;
 if(!d){box.innerHTML=`<section class="card"><p class="small crit">${esc(USB.err||"Could not read the USB devices.")}</p></section>`;return}
 const sup=d.support||{},others=S.site.nodes.filter(x=>x.id!==n.id&&x.online&&can("remote.desktop",x.id));
 const modeSel=(key,cur)=>`<select data-usbmode="${esc(key)}" title="How the device's data travels">${(d.modes||[]).map(m=>`<option value="${esc(m.id)}" ${m.id===cur?"selected":""} title="${esc(m.long)}">${esc(m.name)} · ${esc(m.short)}</option>`).join("")}</select>`;
 const tgtSel=key=>`<select data-usbtgt="${esc(key)}" title="Use it on">${others.map(x=>`<option value="${esc(x.id)}" ${USB.target[key]===x.id?"selected":""}>${esc(x.name)}</option>`).join("")}</select>`;
 const devs=d.devices||[],likely=devs.filter(x=>x.likely),rest=devs.filter(x=>!x.likely);
 const row=x=>{const m=USB.mode[x.busid]||x.mode;return`<div class="li" style="gap:12px;align-items:center;padding:10px 0"><span style="font-size:22px;width:30px;text-align:center">${USB_ICON[x.category]||"🔧"}</span>
  <div class="col grow" style="min-width:0;gap:2px"><span class="ell"><b>${esc(x.name)}</b> <span class="tag${x.likely?" pri":""}">${esc(x.catName)}</span></span>
  <span class="xs muted ell">${[x.maker,usbHex(x.vid)+":"+usbHex(x.pid),x.noBusId?"":"bus "+x.busid,x.inUse?"in use on "+x.inUse:"",x.shared&&!x.inUse?"bound for sharing":""].filter(Boolean).map(esc).join(" · ")}</span></div>
  ${x.inUse?"":sup.canShare&&!x.noBusId&&others.length?`<div class="row nowrap" style="gap:6px">${modeSel(x.busid,m)}${tgtSel(x.busid)}<button class="btn sm pri" data-act="usbShare" data-arg="${esc(x.busid)}">Use there</button></div>`:""}</div>`};
 const sess=d.sessions||[],pads=d.pads||[];
 box.innerHTML=`<section class="card"><div class="row between"><h3>USB devices on ${esc(n.name)}</h3><button class="btn sm" data-act="usbRefresh">${svg("refresh",14)}Refresh</button></div>
  ${sup.canShare?"":`<p class="small warn">${esc(sup.shareWhy||"This device cannot share its USB devices.")} ${sup.shareDep?`<button class="btn sm" data-act="depsOpen" data-arg="${esc(n.id)}">Install…</button>`:""}</p>`}
  ${sup.note?`<p class="xs muted">${esc(sup.note)}</p>`:""}
  ${!others.length?`<p class="small muted">No other device you may control is online to use these on.</p>`:""}
  ${devs.length?`${likely.length?`<h4 class="lbl" style="margin-top:8px">Likely ones</h4><div class="col">${likely.map(row).join("")}</div>`:""}
   ${rest.length?`<h4 class="lbl" style="margin-top:12px">Everything else</h4><div class="col">${rest.map(row).join("")}</div>`:""}`:`<p class="small muted">${esc(d.why||"No USB devices are plugged in.")}</p>`}
  <p class="xs muted" style="margin-top:10px"><b>Lossless</b> (every byte, in order) is the default for drives, security keys, smart cards, serial adapters, printers, licence dongles and network adapters. <b>Low Lag</b> (newest input first) for controllers, keyboards, mice, audio, webcams and everything else. Both stay encrypted inside the cluster's own connection: it costs microseconds, not milliseconds.</p>
  ${sup.canUse?"":`<p class="small warn" style="margin-top:6px">Devices from elsewhere cannot be used on ${esc(n.name)}: ${esc(sup.useWhy||"")} ${sup.useDep?`<button class="btn sm" data-act="depsOpen" data-arg="${esc(n.id)}">Install…</button>`:""}</p>`}</section>
 <section class="card"><h3>In use now</h3>${sess.length||pads.length?`<div class="col">${sess.map(s=>`<div class="li" style="gap:10px;align-items:center;padding:8px 0"><span style="font-size:20px">${USB_ICON[s.category]||"🔌"}</span>
   <div class="col grow" style="min-width:0;gap:2px"><span class="ell"><b>${esc(s.name||s.busid)}</b> <span class="xs muted">${esc(s.role==="export"?"plugged in here, used on "+s.peerName:s.role==="import"?"from "+s.peerName+", used here":"from "+s.peerName+", used here")}</span></span>
   <span class="xs muted">${esc(usbModeName(s.mode,d))} · since ${esc(when(s.since))} · ${esc(bytes(s.rx))} in, ${esc(bytes(s.tx))} out · by ${esc(s.by)}</span></div>
   <button class="btn sm ghost crit" data-act="usbStop" data-arg="${esc(s.id)}">Stop</button></div>`).join("")}
   ${pads.map(p=>`<div class="li" style="gap:10px;align-items:center;padding:8px 0"><span style="font-size:20px">🎮</span><div class="col grow"><span><b>${esc(p.label)}</b> <span class="xs muted">virtual Xbox 360 controller ${p.num}</span></span><span class="xs muted">since ${esc(when(p.since))} · ${p.inputs} inputs</span></div></div>`).join("")}</div>`:`<p class="small muted">Nothing is shared with or from ${esc(n.name)} right now.</p>`}</section>
 <section class="card"><h3>From a web browser</h3><p class="small muted">A link someone opens on their computer or phone to plug a game controller (any browser) or a USB device (Chrome or Edge) into a device here, without Action Tunnel or an account. Controllers arrive as an Xbox 360 controller; games see them as plugged in.</p>
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:8px"><label class="f">Plug in to<select id="ulnode">${S.site.nodes.filter(x=>can("remote.desktop",x.id)).map(x=>`<option value="${esc(x.id)}" ${x.id===n.id?"selected":""}>${esc(x.name)}</option>`).join("")}</select></label>
  <label class="f">Who it's for (optional)<input type="text" id="ullabel" maxlength="60" placeholder="e.g. Sam"></label>
  <label class="f">Lasts<select id="ulhours">${MBG_HOURS.map(x=>`<option value="${x[0]}"${x[0]===4?" selected":""}>${esc(x[1])}</option>`).join("")}</select></label>
  <label class="f">Zero-account tunnel<select id="ultun"><option value="none" selected>Off (direct link)</option><option value="cloudflare">Cloudflare Quick Tunnel (free, no port forward)</option><option value="localhostrun">localhost.run (slow fallback)</option></select></label>
  <button class="btn pri" data-act="usbLink">${svg("link",16)}Make a link</button></div>
  <label class="chk small" style="margin-top:8px"><input type="checkbox" id="ulusb"><span>Also other USB devices (Chrome or Edge, WebUSB). Off: controllers only. A web page describes its device itself, so only kinds browsers can really share get through (never keyboards, drives, network adapters, audio or video).</span></label>
  <p class="xs muted">Controllers go straight to the device over WebRTC when the networks allow it (lowest lag), else through the link's own connection. The tunnel helps friends who cannot reach your router port, at some extra lag.</p>
  <div id="ulmade"></div><div id="ullist"></div></section>`;
 box.querySelectorAll("[data-usbmode]").forEach(s=>s.onchange=()=>{USB.mode[s.dataset.usbmode]=s.value});
 box.querySelectorAll("[data-usbtgt]").forEach(s=>{if(!USB.target[s.dataset.usbtgt])USB.target[s.dataset.usbtgt]=s.value;s.onchange=()=>{USB.target[s.dataset.usbtgt]=s.value}});
 usbLinks()}
ACT.usbRefresh=()=>usbLoad(nodeById(S.node));
ACT.usbShare=async(busid,b)=>{const target=USB.target[busid],dv=(USB.data.devices||[]).find(x=>x.busid===busid);if(!target||!dv)return;b.disabled=true;b.textContent="Connecting…";
 try{await nodeApi("/api/usb/share","POST",{busid,target,mode:USB.mode[busid]||dv.mode});toast(`${dv.name} is plugged in to ${nodeName(target)}`)}catch(e){toast(e.message,8000)}usbLoad(nodeById(S.node))};
ACT.usbStop=async id=>{try{await nodeApi("/api/usb/share?id="+encodeURIComponent(id),"DELETE")}catch(e){toast(e.message,6000)}usbLoad(nodeById(S.node))};
async function usbLinks(){const box=$("#ullist");if(box===NOWHERE)return;let r;try{r=await api("/api/usb/links")}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const l=r.links||[];box.innerHTML=l.length?`<h4 class="lbl" style="margin-top:14px">Links in force</h4><div class="col" style="gap:8px">${l.map(g=>`<div class="row nowrap" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell">${esc(g.label||"USB link")} → ${esc(g.targetName)}</span>
  <span class="xs muted">${["until "+when(g.exp),g.allowUsb?"controllers and USB devices":"controllers only",g.tunnel?"through the tunnel":"",g.guests.length?g.guests.map(x=>x.name).join(", ")+" in now":"",g.uses?"used "+g.uses+"×":"","by "+g.by].filter(Boolean).map(esc).join(" · ")}</span></div>
  <button class="btn sm ghost crit" data-act="usbLinkEnd" data-arg="${esc(g.id)}" title="End the link and unplug everything it brought in">End</button></div>`).join("")}</div>`:""}
ACT.usbLinkEnd=async id=>{if(!await confirmDo("End this link? Everything plugged in through it is unplugged.","End link",true))return;try{await api("/api/usb/links?id="+encodeURIComponent(id),"DELETE")}catch(e){toast(e.message,6000)}usbLinks()};
ACT.usbLink=async(_,b)=>{const out=$("#ulmade");b.disabled=true;
 try{const tp=$("#ultun").value,m=await api("/api/usb/links","POST",{target:$("#ulnode").value,hours:+$("#ulhours").value,label:$("#ullabel").value.trim(),allowUsb:$("#ulusb").checked,tunnel:tp!=="none",tunnelProvider:tp!=="none"?tp:""});
  if(!m.url&&m.token&&qrOrigin())m.url=qrOrigin()+"/guest/usb#"+m.token;
  if(!m.url){out.innerHTML=`<p class="small crit">${esc(m.warn||"No internet address is known for the cluster.")}</p>`}
  else{let qr="";try{qr=(await api("/api/site/qr?addr="+encodeURIComponent(m.url))).qr||""}catch(e){}
   out.innerHTML=`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap;margin-top:12px">${qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(qr))}" title="Enlarge"><img src="${esc(safeUrl(qr))}" width="200" height="200" alt="QR code of the USB link"></button>`:""}
    <div class="col grow" style="gap:8px;min-width:220px;flex-basis:300px"><h4>Link ready</h4>${copyField("Link",m.url,m.url)}
    <p class="small">They open it, type a name, press a button on their controller (or choose a USB device) and it is plugged in to ${esc(nodeName($("#ulnode").value))}. It works until ${esc(when(m.exp))}. Copy it now: it is shown only this once.</p>
    ${m.warn?`<p class="small warn">${esc(m.warn)}</p>`:""}${navigator.share?`<div><button class="btn sm" type="button" id="ulshare">Share…</button></div>`:""}</div></div>`;
   const sh=$("#ulshare");if(sh!==NOWHERE&&sh)sh.onclick=()=>navigator.share({title:"USB over IP",text:"Plug your controller in: "+m.url}).catch(()=>{})}}
 catch(e){out.innerHTML=`<p class="small crit">${esc(e.message)}</p>`}
 b.disabled=false;usbLinks()};
