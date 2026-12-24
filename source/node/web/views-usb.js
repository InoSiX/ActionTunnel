"use strict";
// after 1.0.2: Tools › USB over IP. A USB device plugged into one device of the cluster is used on
// another, as if plugged in there (usbip.go); or someone shares a controller or USB device from a
// web browser through a link (usbip_guest.go).

const USB_CAM_NOTE="Webcams may only work at low resolution over USB. For a better picture, use Camera in Voice.";
const USB_ICON={securitykey:"🔑",gamepad:"🎮",storage:"💾",smartcard:"🪪",serial:"🔌",dongle:"🔐",printer:"🖨️",keyboard:"⌨️",audio:"🎧",camera:"📷",input:"🕹️",network:"📶",phone:"📱",other:"🔧"};
// Shown at once: drives, controllers and other input, security keys, readers and dongles. The rest
// stays rolled up until asked for.
const USB_COMMON=["securitykey","gamepad","storage","smartcard","dongle","keyboard","input"];
const usbCommon=x=>USB_COMMON.includes(x.category),USB_OPEN=new Set();
const usbMore=(key,rows)=>rows.length?`<details data-usbmore="${esc(key)}" ${USB_OPEN.has(key)?"open":""} style="margin-top:6px"><summary class="small muted" style="cursor:pointer">More devices (${rows.length})</summary><div class="col">${rows.join("")}</div></details>`:"";
const usbMoreWire=box=>box.querySelectorAll("[data-usbmore]").forEach(d=>d.ontoggle=()=>{d.open?USB_OPEN.add(d.dataset.usbmore):USB_OPEN.delete(d.dataset.usbmore)});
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
 const devs=d.devices||[],common=x=>usbCommon(x)||x.inUse||x.shared,likely=devs.filter(common),rest=devs.filter(x=>!common(x));
 const row=x=>{const m=USB.mode[x.busid]||x.mode;return`<div class="li usbrow" style="gap:6px 12px;align-items:center;padding:10px 0"><span style="font-size:22px;width:30px;text-align:center">${USB_ICON[x.category]||"🔧"}</span>
  <div class="col grow" style="min-width:0;gap:2px"><span class="usbn"><b>${esc(x.name)}</b> <span class="tag${usbCommon(x)?" pri":""}">${esc(x.catName)}</span></span>
  <span class="xs muted">${[x.maker,usbHex(x.vid)+":"+usbHex(x.pid),x.noBusId?"":"bus "+x.busid,x.inUse?"in use on "+x.inUse:"",x.shared&&!x.inUse?"bound for sharing":""].filter(Boolean).map(esc).join(" · ")}</span>${x.category==="camera"?`<span class="xs warn">${USB_CAM_NOTE}</span>`:""}</div>
  ${x.inUse?"":sup.canShare&&!x.noBusId&&others.length?`<div class="usbctl">${modeSel(x.busid,m)}${tgtSel(x.busid)}<button class="btn sm pri" data-act="usbShare" data-arg="${esc(x.busid)}">Use there</button></div>`:""}</div>`};
 const sess=d.sessions||[],pads=d.pads||[];
 box.innerHTML=`<section class="card"><div class="row between"><h3>USB devices on ${esc(n.name)}</h3><button class="btn sm" data-act="usbRefresh">${svg("refresh",14)}Refresh</button></div>
  ${sup.canShare?"":`<p class="small warn">${esc(sup.shareWhy||"This device cannot share its USB devices.")} ${sup.shareDep?`<button class="btn sm" data-act="depsOpen" data-arg="${esc(n.id)}">Install…</button>`:""}</p>`}
  ${sup.note?`<p class="xs muted">${esc(sup.note)}</p>`:""}
  ${!others.length?`<p class="small muted">No other device you may control is online to use these on.</p>`:""}
  ${devs.length?`${likely.length?`<div class="col" style="margin-top:8px">${likely.map(row).join("")}</div>`:""}
   ${usbMore("tools:"+n.id,rest.map(row))}`:`<p class="small muted">${esc(d.why||"No USB devices are plugged in.")}</p>`}
  <p class="xs muted" style="margin-top:10px"><b>Lossless</b> (every byte, in order) is the default for drives, security keys, smart cards, serial adapters, printers, licence dongles and network adapters. <b>Low Lag</b> (newest input first) for controllers, keyboards, mice, audio, webcams and everything else. Both stay encrypted inside the cluster's own connection: it costs microseconds, not milliseconds.</p>
  ${sup.canUse?"":`<p class="small warn" style="margin-top:6px">Devices from elsewhere cannot be used on ${esc(n.name)}: ${esc(sup.useWhy||"")} ${sup.useDep?`<button class="btn sm" data-act="depsOpen" data-arg="${esc(n.id)}">Install…</button>`:""}</p>`}</section>
 <section class="card"><h3>In use now</h3>${sess.length||pads.length?`<div class="col">${sess.map(s=>`<div class="li trow" style="gap:10px;align-items:center"><span style="font-size:20px">${USB_ICON[s.category]||"🔌"}</span>
   <div class="col grow" style="min-width:0;gap:2px"><span class="ell"><b>${esc(s.name||s.busid)}</b> <span class="xs muted">${esc(s.role==="export"?"plugged in here, used on "+s.peerName:s.role==="import"?"from "+s.peerName+", used here":"from "+s.peerName+", used here")}</span></span>
   <span class="xs muted">${esc(usbModeName(s.mode,d))} · since ${esc(when(s.since))}${s.pad?" · sent as a virtual controller":` · ${esc(bytes(s.rx))} in, ${esc(bytes(s.tx))} out`} · by ${esc(s.by)}</span></div>
   <button class="btn sm ghost crit" data-act="usbStop" data-arg="${esc(s.id)}">Stop</button></div>`).join("")}
   ${pads.map(p=>`<div class="li trow" style="gap:10px;align-items:center"><span style="font-size:20px">🎮</span><div class="col grow"><span><b>${esc(p.label)}</b> <span class="xs muted">virtual Xbox 360 controller ${p.num}</span></span><span class="xs muted">since ${esc(when(p.since))} · ${p.inputs} inputs</span></div></div>`).join("")}</div>`:`<p class="small muted">Nothing is shared with or from ${esc(n.name)} right now.</p>`}</section>
 <section class="card"><h3>From a web browser</h3><p class="small muted">A link someone opens on their computer or phone to plug a game controller (any browser) or a USB device (Chrome or Edge) into a device here, without Action Tunnel or an account. Controllers arrive as an Xbox 360 controller; games see them as plugged in.</p>
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:8px"><label class="f">Plug in to<select id="ulnode">${S.site.nodes.filter(x=>can("remote.desktop",x.id)).map(x=>`<option value="${esc(x.id)}" ${x.id===n.id?"selected":""}>${esc(x.name)}</option>`).join("")}</select></label>
  <label class="f">Who it's for (optional)<input type="text" id="ullabel" maxlength="60" placeholder="e.g. Sam"></label>
  <label class="f">Lasts<select id="ulhours">${MBG_HOURS.map(x=>`<option value="${x[0]}"${x[0]===4?" selected":""}>${esc(x[1])}</option>`).join("")}</select></label>
  <label class="f">Zero-account tunnel<select id="ultun"><option value="none" selected>Off (direct link)</option><option value="cloudflare">Cloudflare Quick Tunnel (free, no port forward)</option><option value="localhostrun">localhost.run (slow fallback)</option></select></label>
  <button class="btn pri" data-act="usbLink">${svg("link",16)}Make a link</button></div>
  <label class="chk small" style="margin-top:8px"><input type="checkbox" id="ulusb"><span>Also other USB devices (Chrome or Edge, WebUSB). Off: controllers only. A web page describes its device itself, so only kinds browsers can really share get through (never keyboards, drives, network adapters, audio or video).</span></label>
  <p class="xs muted">Controllers go straight to the device over WebRTC when the networks allow it (lowest lag), else through the link's own connection. The tunnel helps friends who cannot reach your router port, at some extra lag.</p>
  <div id="ulmade"></div><div id="ullist"></div></section>`;
 usbMoreWire(box);
 box.querySelectorAll("[data-usbmode]").forEach(s=>s.onchange=()=>{USB.mode[s.dataset.usbmode]=s.value});
 box.querySelectorAll("[data-usbtgt]").forEach(s=>{if(!USB.target[s.dataset.usbtgt])USB.target[s.dataset.usbtgt]=s.value;s.onchange=()=>{USB.target[s.dataset.usbtgt]=s.value}});
 usbLinks()}
ACT.usbRefresh=()=>usbLoad(nodeById(S.node));
ACT.usbShare=async(busid,b)=>{const target=USB.target[busid],dv=(USB.data.devices||[]).find(x=>x.busid===busid);if(!target||!dv)return;b.disabled=true;b.textContent="Connecting…";
 if(padWanted(S.node,dv)){try{await padForward(target,dv)}catch(e){toast(e.message,8000)}usbLoad(nodeById(S.node));return}
 try{const r=await nodeApi("/api/usb/share","POST",{busid,target,mode:USB.mode[busid]||dv.mode});usbHint(S.node,r.id,dv,target);toast(`${dv.name} is plugged in to ${nodeName(target)}`)}catch(e){toast(e.message,8000)}usbLoad(nodeById(S.node))};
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

// ---------- after 1.0.3: USB devices from a remote connection ----------
// The remote screen window (WebRTC) and the Remote Desktop page (Remote Desktop, VNC, Pi Connect)
// get a USB button: the devices plugged in anywhere in the cluster (this computer first) are
// listed and one click plugs one in to the computer being controlled. Only the picker is here:
// the device's data goes the usual USB over IP way (usbip.go), from the device's node straight
// to that computer inside the cluster's own connection, never through the screen's WebRTC stream.
// Same Lossless / Low Lag modes and defaults as Tools › USB over IP.
const usbHereNode=()=>/^(localhost|127\.0\.0\.1|\[::1\])$/.test(location.hostname)&&S.me?S.me.node:"";
const usbLS=(k,d)=>{try{return JSON.parse(localStorage.getItem(k)||"null")||d}catch(e){return d}},usbLSet=(k,v)=>{try{localStorage.setItem(k,JSON.stringify(v))}catch(e){}};
const usbAuto=t=>usbLS("at_usbauto",{})[t]||[];
const usbAutoPut=(t,f)=>{const o=usbLS("at_usbauto",{});const l=f(o[t]||[]);if(l.length)o[t]=l;else delete o[t];usbLSet("at_usbauto",o)};
// remembered for every window: unplug on close (on), plug the same ones in next time (on)
const usbWinPref=()=>Object.assign({unplug:true,again:true},usbLS("at_usbwin",{}));
const USB_MODES=[{id:"lossless",name:"Lossless",short:"Every byte, in order"},{id:"lowlag",name:"Low Lag",short:"Newest input first"}];
async function usbGather(target){const here=usbHereNode(),get=id=>api("/api/usb",undefined,undefined,id).catch(e=>({err:e.message}));
 const srcs=S.site.nodes.filter(x=>x.id!==target&&x.online&&can("remote.desktop",x.id)).sort((a,b)=>(b.id===here)-(a.id===here)||a.name.localeCompare(b.name));
 const [tg,...rs]=await Promise.all([get(target),...srcs.map(x=>get(x.id))]);
 return{target,tg,srcs:srcs.map((n,i)=>({n,d:rs[i],here:n.id===here}))}}
// plugs one in; W is the window's own list (unplugged when it closes)
async function usbPlug(src,dev,target,mode,W){if(padWanted(src,dev))return padForward(target,dev);
 const r=await api("/api/usb/share","POST",{busid:dev.busid,target,mode},src);
 if(W)W.mine.push({node:src,id:r.id,busid:dev.busid});
 usbHint(src,r.id,dev,target);
 if(usbWinPref().again)usbAutoPut(target,l=>l.filter(x=>!(x.src===src&&x.vid===dev.vid&&x.pid===dev.pid)).concat([{src,vid:dev.vid,pid:dev.pid,mode,name:dev.name}]));
 return r}
function usbPanelDraw(box,G,W,again){const t=nodeById(G.target)||{name:"that computer"},tg=G.tg||{},sup=tg.support||{};
 const tsess=(tg.sessions||[]).filter(s=>s.role==="import"),modes=(tg.modes&&tg.modes.length?tg.modes:USB_MODES),pref=usbWinPref();
 const known=new Set();
 const modeSel=(k,cur)=>`<select data-upm="${esc(k)}" title="How the device's data travels" style="min-height:28px;width:auto;font-size:12px">${modes.map(m=>`<option value="${esc(m.id)}" ${m.id===cur?"selected":""} title="${esc(m.long||"")}">${esc(m.name)}</option>`).join("")}</select>`;
 const row=(s,x)=>{const k=s.n.id+"|"+x.busid,c=tsess.find(z=>z.peer===s.n.id&&z.busid===x.busid);if(c)known.add(c.id);
  const ss=s.d.support||{},m=(W&&W.mode[k])||x.mode;let right;
  // the device's node knows first (the computer's side follows a moment later)
  const ex=!c&&(s.d.sessions||[]).find(z=>z.role==="export"&&z.peer===G.target&&z.busid===x.busid);
  if(c)right=`<span class="pill xs" title="${esc(usbModeName(c.mode,tg))} · ${esc(bytes(c.rx))} in, ${esc(bytes(c.tx))} out">Plugged in</span><button class="btn sm ghost crit" data-upu="${esc(c.id)}" data-upk="${esc(k)}">Unplug</button>`;
  else if(ex)right=`<span class="pill xs" title="${esc(ex.pad?"Sent as a virtual controller":usbModeName(ex.mode,tg))}">Plugged in</span><button class="btn sm ghost crit" data-upu="${esc(ex.id)}" data-upn="${esc(s.n.id)}" data-upk="${esc(k)}">Unplug</button>`;
  else if(x.inUse)right=`<span class="xs muted">in use on ${esc(x.inUse)}</span>`;
  else if(x.noBusId||!ss.canShare)right=`<span class="xs muted" title="${esc(x.noBusId?"usbipd-win is needed on "+s.n.name:ss.shareWhy||"")}">${x.noBusId?"needs usbipd-win":"can't share"}</span>`;
  else right=`${modeSel(k,m)}<button class="btn sm pri" data-upp="${esc(k)}" ${sup.canUse?"":"disabled"}>Plug in</button>`;
  return`<div class="li upkrow" style="gap:10px;align-items:center;padding:7px 0"><span style="font-size:19px;width:26px;text-align:center">${USB_ICON[x.category]||"🔧"}</span>
   <div class="col grow upkn" style="min-width:0;gap:1px"><span class="small"><b>${esc(x.name)}</b></span><span class="xs muted">${esc([x.catName,x.maker,x.vid!=null?usbHex(x.vid)+":"+usbHex(x.pid):""].filter(Boolean).join(" · "))}</span>${x.category==="camera"?`<span class="xs warn">${USB_CAM_NOTE}</span>`:""}</div>
   <span class="row nowrap" style="gap:6px">${right}</span></div>`};
 const group=s=>{const d=s.d||{},devs=(d.devices||[]).slice();
  // a device being shared can drop out of its node's list for a few seconds (usbipd-win): keep its row
  (d.sessions||[]).forEach(z=>{if(z.role==="export"&&z.peer===G.target&&!devs.some(x=>x.busid===z.busid))devs.push({busid:z.busid,name:z.name||z.busid,category:z.category,catName:"",mode:z.mode,inUse:z.peerName})});
  const head=`<h4 class="lbl" style="margin:10px 0 2px">${svg(devIcon(s.n),13)} ${esc(s.n.name)}${s.here?` <span class="xs muted">(this computer)</span>`:""}</h4>`;
  if(d.err)return head+`<p class="xs muted">${esc(/older version/.test(d.err)?s.n.name+" needs an update for USB over IP.":d.err)}</p>`;
  const sh=d.support||{};
  // plugged in there or busy always shows, whatever its kind
  const common=x=>usbCommon(x)||x.inUse||tsess.some(z=>z.peer===s.n.id&&z.busid===x.busid)||(d.sessions||[]).some(z=>z.role==="export"&&z.busid===x.busid);
  return head+(devs.length?`<div class="col">${devs.filter(common).map(x=>row(s,x)).join("")}</div>${usbMore("pick:"+s.n.id,devs.filter(x=>!common(x)).map(x=>row(s,x)))}`:`<p class="xs muted">${esc(d.why||"Nothing plugged in.")}</p>`)
   +(sh.canShare?"":`<p class="xs warn">${esc(sh.shareWhy||"")} ${sh.shareDep&&can("devices.config",s.n.id)?`<button class="btn sm" data-act="depsOpen" data-arg="${esc(s.n.id)}">Install…</button>`:""}</p>`)};
 const body=G.srcs.map(group).join("");
 const other=tsess.filter(z=>!known.has(z.id));
 box.innerHTML=`<div class="row between nowrap" style="gap:8px">${W?`<b class="ell">${svg("usb",15)} USB devices for ${esc(t.name)}</b>`:`<span class="small muted">Plug a device from this computer or another one in to ${esc(t.name)}.</span>`}<button class="btn sm ghost icon" data-upr title="Look again" aria-label="Refresh">${svg("refresh",14)}</button></div>
  ${tg.err?`<p class="small crit">${esc(tg.err)}</p>`:sup.canUse?"":`<p class="small warn">${esc(t.name)} cannot use USB devices from elsewhere yet: ${esc(sup.useWhy||"")} ${sup.useDep&&can("devices.config",G.target)?`<button class="btn sm" data-act="depsOpen" data-arg="${esc(G.target)}">Install…</button>`:""}</p>`}
  ${G.srcs.length?body:`<p class="small muted">No other device you may control is online.</p>`}
  ${other.length?`<h4 class="lbl" style="margin:10px 0 2px">Also plugged in to ${esc(t.name)}</h4><div class="col">${other.map(z=>`<div class="li trow" style="gap:10px;align-items:center"><span style="font-size:18px">${USB_ICON[z.category]||"🔌"}</span><span class="grow small ell"><b>${esc(z.name||z.busid)}</b> <span class="xs muted">from ${esc(z.peerName)}</span></span><button class="btn sm ghost crit" data-upu="${esc(z.id)}">Unplug</button></div>`).join("")}</div>`:""}
  ${W?`<label class="row small" style="gap:8px;margin-top:8px"><input type="checkbox" data-upo="unplug" ${pref.unplug?"checked":""}> Unplug them when this window closes</label>
  <label class="row small" style="gap:8px"><input type="checkbox" data-upo="again" ${pref.again?"checked":""}> Plug the same ones in next time I open ${esc(t.name)}</label>`:""}
  <p class="xs muted" style="margin-top:6px">The device's data goes from the computer it is plugged in to straight to ${esc(t.name)} over USB over IP, encrypted inside the cluster's own connection, not through ${W?"this screen":"Remote Desktop or VNC"}. <b>Lossless</b> for drives, keys and printers, <b>Low Lag</b> for controllers, keyboards, mice and audio (as in Tools › USB over IP).</p>`;
 const find=k=>{const [nid,bus]=k.split("|"),s=G.srcs.find(z=>z.n.id===nid);return s&&{s,x:((s.d||{}).devices||[]).find(x=>x.busid===bus)}};
 usbMoreWire(box);
 box.querySelectorAll("[data-upm]").forEach(e=>e.onchange=()=>{if(W)W.mode[e.dataset.upm]=e.value});
 box.querySelectorAll("[data-upp]").forEach(b=>b.onclick=async()=>{const f=find(b.dataset.upp);if(!f||!f.x)return;b.disabled=true;b.textContent="Plugging in…";
  const sel=box.querySelector(`[data-upm="${CSS.escape(b.dataset.upp)}"]`);
  try{await usbPlug(f.s.n.id,f.x,G.target,sel?sel.value:f.x.mode,W);toast(`${f.x.name} is plugged in to ${t.name}`)}catch(e){toast(e.message,8000)}again()});
 box.querySelectorAll("[data-upu]").forEach(b=>b.onclick=async()=>{b.disabled=true;const f=b.dataset.upk&&find(b.dataset.upk);
  try{await api("/api/usb/share?id="+encodeURIComponent(b.dataset.upu),"DELETE",undefined,b.dataset.upn||G.target)}catch(e){toast(e.message,6000)}
  if(f&&f.x)usbAutoPut(G.target,l=>l.filter(z=>!(z.src===f.s.n.id&&z.vid===f.x.vid&&z.pid===f.x.pid)));
  if(W&&f)W.mine=W.mine.filter(z=>!(z.node===f.s.n.id&&z.busid===f.x.busid));again();setTimeout(again,2500)}); // each end lets go on its own
 box.querySelectorAll("[data-upo]").forEach(c=>c.onchange=()=>{const p=usbWinPref();p[c.dataset.upo]=c.checked;usbLSet("at_usbwin",p);if(c.dataset.upo==="again"&&!c.checked)usbAutoPut(G.target,()=>[])});
 const rb=box.querySelector("[data-upr]");if(rb)rb.onclick=again}
// fills box with the picker for target and keeps it fresh while it is shown
async function usbPanel(box,target,W){if(!box.innerHTML)box.innerHTML=`<p class="small muted"><span class="spin"></span> Looking for USB devices…</p>`;
 const again=async()=>{if(!box.isConnected)return;const G=await usbGather(target);if(box.isConnected)usbPanelDraw(box,G,W,again)};
 await again();return again}
// a remote screen window: what was plugged in through it, its own picker, plug-in-again on open
// a window that reconnects (new codec, sound on/off) hands its list to the next one
function usbWin(target){let mine=[];try{const k="at_usbkeep:"+target;mine=JSON.parse(sessionStorage.getItem(k)||"[]");sessionStorage.removeItem(k)}catch(e){}return{target,mine,mode:{},auto:false}}
function usbWinKeep(W){if(W&&W.mine.length)try{sessionStorage.setItem("at_usbkeep:"+W.target,JSON.stringify(W.mine))}catch(e){}}
async function usbAutoPlug(W){const want=usbAuto(W.target);if(W.auto||!want.length||!usbWinPref().again)return;W.auto=true;
 let G;try{G=await usbGather(W.target)}catch(e){return}if(!(G.tg.support||{}).canUse)return;
 const done=[],used=new Set();
 for(const w of want){const s=G.srcs.find(z=>z.n.id===w.src);if(!s||!(s.d.support||{}).canShare)continue;
  const x=(s.d.devices||[]).find(d=>d.vid===w.vid&&d.pid===w.pid&&!d.inUse&&!d.noBusId&&!used.has(s.n.id+"|"+d.busid));if(!x)continue;
  used.add(s.n.id+"|"+x.busid);try{await usbPlug(s.n.id,x,W.target,w.mode||x.mode,W);done.push(x.name)}catch(e){}}
 if(done.length)toast(`Plugged in to ${nodeName(W.target)} again: ${done.join(", ")}`,6000)}
// on close: unplug what this window plugged in (keepalive: a closing pop-out still sends it)
function usbWinClose(W){if(!W||!W.mine.length||!usbWinPref().unplug)return;
 for(const m of W.mine){const h={"X-AT":"1"};if(S.me&&m.node!==S.me.node)h["X-AT-Node"]=m.node;
  try{fetch("/api/usb/share?id="+encodeURIComponent(m.id),{method:"DELETE",headers:h,credentials:"same-origin",keepalive:true}).catch(()=>{})}catch(e){}}
 W.mine=[]}

// A shared mouse or keyboard stops working on the computer it is plugged in to, so while one is
// shared a see-through bar stays on screen with the way back: Ctrl+Alt+Shift+U (also caught from a
// shared keyboard itself, usbip_chord.go) or the button.
const USB_HINT={list:new Map(),el:null,t:0};
function usbHint(src,id,dev,target){if(!id||dev.category!=="keyboard")return;
 USB_HINT.list.set(id,{src,name:dev.name,target});usbHintDraw();
 if(!USB_HINT.t)USB_HINT.t=setInterval(usbHintCheck,3000)}
function usbHintDraw(){const H=USB_HINT;
 if(!H.list.size){clearInterval(H.t);H.t=0;H.el&&H.el.remove();H.el=null;return}
 if(!H.el){H.el=document.createElement("div");H.el.setAttribute("role","status");
  H.el.style.cssText="position:fixed;left:50%;bottom:18px;transform:translateX(-50%);z-index:2147483647;display:flex;gap:10px;align-items:center;max-width:94vw;padding:7px 8px 7px 14px;border-radius:999px;background:rgba(15,18,24,.62);color:#fff;font-size:13px;pointer-events:auto"}
 (document.fullscreenElement||document.body).appendChild(H.el);
 const v=[...H.list.values()];
 H.el.innerHTML=`<span>${esc(v.map(x=>x.name).join(", "))} is on ${esc(nodeName(v[0].target))} · <b>Ctrl+Alt+Shift+U</b></span><button class="btn sm" type="button">Disconnect</button>`;
 H.el.querySelector("button").onclick=usbHintStop}
async function usbHintStop(){const l=[...USB_HINT.list];USB_HINT.list.clear();usbHintDraw();
 for(const [id,x] of l){try{await api("/api/usb/share?id="+encodeURIComponent(id),"DELETE",undefined,x.src)}catch(e){}}
 toast("Disconnected")}
async function usbHintCheck(){for(const [id,x] of [...USB_HINT.list]){
  try{const d=await api("/api/usb",undefined,undefined,x.src);if(!(d.sessions||[]).some(s=>s.id===id))USB_HINT.list.delete(id)}catch(e){}}
 usbHintDraw()}
addEventListener("keydown",e=>{if(USB_HINT.list.size&&e.ctrlKey&&e.altKey&&e.shiftKey&&e.code==="KeyU"){e.preventDefault();e.stopImmediatePropagation();usbHintStop()}},true);
document.addEventListener("fullscreenchange",()=>{if(USB_HINT.el)usbHintDraw()});

// An Xbox controller plugged in to this PC, used from the Windows app: passed raw over USB/IP it
// often never becomes a gamepad on the other side, so it is sent as a virtual Xbox 360
// controller through a controller link this app opens for itself. The app reads the controller
// with XInput (PadReader.cs), which works with the window in the background.
const PF={on:null,pads:[],bg:(()=>{try{return localStorage.getItem("at_padbg")!=="0"}catch(e){return true}})()};
const PAD_XBOX=[0x045e,0x0e6f,0x0f0d,0x24c6,0x20d6,0x046d,0x2dc8];
const padWanted=(src,dev)=>!!(window.chrome&&window.chrome.webview)&&src===usbHereNode()&&dev.category==="gamepad"&&PAD_XBOX.includes(dev.vid)&&!PF.raw;
// which device the controller is being sent to, for every window of the app (views-rtc.js)
function padMark(target){try{if(target)localStorage.setItem("at_padfwd",JSON.stringify({target,at:Date.now()}));else localStorage.removeItem("at_padfwd")}catch(e){}}
function padForwarded(target){try{const m=JSON.parse(localStorage.getItem("at_padfwd")||"null");return!!m&&m.target===target&&Date.now()-m.at<3000}catch(e){return false}}
// XInput's state in the Gamepad API's standard layout
const PAD_XBIT=[12,13,14,15,9,8,10,11,4,5,16,-1,0,1,2,3];
function padFromXInput(a){const [index,bits,lt,rt,lx,ly,rx,ry]=a,b=Array.from({length:17},()=>({pressed:false,value:0}));
 PAD_XBIT.forEach((k,i)=>{if(k>=0&&bits&(1<<i))b[k]={pressed:true,value:1}});
 b[6]={pressed:lt>127,value:lt/255};b[7]={pressed:rt>127,value:rt/255};
 const s=v=>Math.max(-1,v/32767);
 return{index,connected:true,id:"Xbox controller "+(index+1),buttons:b,axes:[s(lx),-s(ly),s(rx),-s(ry)]}}
function padMessage(e){const m=e.data;if(typeof m!=="string"||!m.startsWith("xpad:")||!PF.on)return;
 if(m.startsWith("xpad:error:")){toast("This PC's controllers cannot be read: "+m.slice(11),8000);return}
 if(!(PF.on.mark>Date.now()-500)){PF.on.mark=Date.now();padMark(PF.on.target)}
 if(Date.now()-PF.on.kept>2000)padKeep(PF.on);
 const had=PF.pads.length;try{PF.pads=JSON.parse(m.slice(5)).map(padFromXInput)}catch(_){return}
 PF.on.got=true;PF.on.link&&PF.on.link.pump();if(had!==PF.pads.length)padStatus()}
async function padForward(target,dev){
 if(PF.on)await padStop();
 // listed on this PC as plugged in there (usbip_padfwd.go), so every device list shows it
 const listed=await api("/api/usb/padfwd","POST",{busid:dev.busid,target}),unlist=()=>api("/api/usb/share?id="+listed.id,"DELETE").catch(()=>{});
 let made;try{made=await api("/api/usb/links","POST",{target,hours:24,label:dev.name,allowUsb:false,tunnel:false})}catch(e){unlist();throw e}
 const call=async(op,body)=>{const r=await fetch("/api/guest/usb/"+op,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body),cache:"no-store"});
  const j=await r.json().catch(()=>({}));if(!r.ok)throw new Error(j.error||("HTTP "+r.status));return j};
 let j;try{j=await call("join",{token:made.token,name:(S.me&&S.me.name)||"This PC"})}catch(e){unlist();api("/api/usb/links?id="+made.id,"DELETE").catch(()=>{});throw e}
 const F=PF.on={id:made.id,sess:listed.id,kept:Date.now(),target,dev,st:{},num:{}};
 window.chrome.webview.addEventListener("message",padMessage);window.chrome.webview.postMessage("win:pads:1");
 F.link=ATPad.connect({iceServers:j.iceServers,mode:"lowlag",
  wsUrl:(location.protocol==="https:"?"wss://":"ws://")+location.host+"/api/guest/usb/ws?sid="+encodeURIComponent(j.sid)+"&kind=pad&mode=lowlag",
  offer:sdp=>call("rtc",{sid:j.sid,sdp}).then(x=>x.sdp),
  source:()=>PF.pads,map:ATMap.apply,allow:()=>(PF.bg||document.hasFocus())&&!ATMap.configuring(),
  rumble:(i,l,s)=>{window.chrome.webview.postMessage(`win:padrumble:${i}:${l}:${s}`);return true},
  onStatus:s=>{F.st=s;padStatus()},onPad:(i,x)=>{F.num[i]=x.num;padStatus()}});
 padPanel();toast(`${dev.name} is sent to ${nodeName(target)} as a virtual controller`)}
// still sending; unplugged from another window or device: stop here too. Driven by the app's
// controller messages (every 100 ms), which a hidden window does not slow down
async function padKeep(F){F.kept=Date.now();
 try{const r=await api("/api/usb/padfwd","POST",{id:F.sess});if(PF.on===F&&!r.ok){await padStop();toast(`${F.dev.name} was unplugged`)}}catch(e){}}
async function padStop(){const F=PF.on;if(!F)return;PF.on=null;PF.pads=[];padMark("");
 try{window.chrome.webview.postMessage("win:pads:0");window.chrome.webview.removeEventListener("message",padMessage)}catch(e){}
 F.link&&F.link.close();F.el&&F.el.remove();
 try{await api("/api/usb/share?id="+encodeURIComponent(F.sess),"DELETE")}catch(e){}try{await api("/api/usb/links?id="+encodeURIComponent(F.id),"DELETE")}catch(e){}}
function padPanel(){const F=PF.on,el=F.el=document.createElement("div");
 el.style.cssText="position:fixed;left:14px;bottom:14px;z-index:2147483646;width:min(420px,94vw);max-height:82vh;overflow:auto;background:var(--card,#171a21);border:1px solid var(--line,#2a2f3a);border-radius:12px;padding:12px;box-shadow:0 8px 30px rgba(0,0,0,.45)";
 el.innerHTML=`<div class="row nowrap" style="gap:8px"><b class="grow ell">🎮 ${esc(F.dev.name)} → ${esc(nodeName(F.target))}</b><button class="btn sm ghost" data-p="hide">Hide</button><button class="btn sm ghost crit" data-p="stop">Stop</button></div>
  <div data-p="more"><p class="small muted" data-p="st" style="margin:6px 0"></p>
  <label class="chk small"><input type="checkbox" data-p="bg" ${PF.bg?"checked":""}><span>Keep sending when not focused</span></label>
  <div data-p="warn" role="alert" style="margin:8px 0;padding:10px 12px;border:2px solid #f59e0b;border-radius:10px;background:rgba(245,158,11,.22);font-weight:600"></div>
  <div data-p="map"></div>
  <p class="xs muted" style="margin:6px 0 0">Arrives as an Xbox 360 controller (no paddles). Closing this app window stops it. <button class="btn sm ghost" data-p="raw">Use raw USB instead</button></p></div>`;
 const q=k=>el.querySelector(`[data-p=${k}]`);
 q("stop").onclick=padStop;
 q("hide").onclick=()=>{const m=q("more");m.hidden=!m.hidden;q("hide").textContent=m.hidden?"Show":"Hide"};
 q("bg").onchange=e=>{PF.bg=e.target.checked;try{localStorage.setItem("at_padbg",PF.bg?"1":"0")}catch(_){}padStatus()};
 q("raw").onclick=async()=>{const{dev,target}=F;await padStop();PF.raw=true;
  try{const src=usbHereNode();await usbPlug(src,dev,target,dev.mode,null)}catch(e){toast(e.message,8000)}PF.raw=false};
 ATMap.view(q("map"),()=>PF.pads);
 document.body.appendChild(el);padStatus()}
function padStatus(){const F=PF.on;if(!F||!F.el)return;const q=k=>F.el.querySelector(`[data-p=${k}]`),s=F.st||{},w=q("warn");
 q("st").textContent=s.error||(!PF.pads.length?(F.got?"No Xbox controller found on this PC.":"Update the Windows app on this PC if the controller does not appear here."):`${s.via?"Sending over "+s.via:"Connecting…"}${s.lag?" · "+Math.round(s.lag)+" ms":""}`);
 w.hidden=PF.bg;w.textContent=document.hasFocus()?"⚠️ The controller stops as soon as this window is not focused.":"⚠️ Not sending: this window is not focused."}
addEventListener("focus",padStatus);addEventListener("blur",padStatus);
addEventListener("beforeunload",()=>{if(PF.on){for(const u of ["/api/usb/share?id="+PF.on.sess,"/api/usb/links?id="+PF.on.id])try{fetch(u,{method:"DELETE",headers:{"X-AT":"1"},credentials:"same-origin",keepalive:true})}catch(e){}padMark("")}});
