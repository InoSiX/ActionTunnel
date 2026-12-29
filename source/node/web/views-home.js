"use strict";
// Home and Monitor

S.metrics={};
S.metricsErr={};
async function fetchMetrics(ids){await Promise.all(ids.map(async id=>{try{const m=await api("/api/metrics",undefined,undefined,id);
 // an empty answer (0.6.5 and older on a sensor reading JSON cannot carry) counts as a failure
 if(!m||m.cpu===undefined)throw new Error("the device sent no readings");if(m.node&&m.node!==id)throw new Error(nodeName(m.node)+" answered instead");S.metrics[id]=m;delete S.metricsErr[id]}catch(e){S.metricsErr[id]=e.message}}))}
function sensorsOf(m,kind){return (m&&m.sensors||[]).filter(s=>s.kind===kind)}
function cpuTemp(m){const t=sensorsOf(m,"temp");const p=t.find(s=>/package|tctl|tdie|cpu/i.test(s.name)&&/cpu|intel|amd|ryzen|core|soc/i.test(s.hw+" "+s.name))||t.find(s=>/cpu|core|soc|k10temp|coretemp/i.test(s.hw+" "+s.name));return p?p.value:null}
function fanMain(m){const f=sensorsOf(m,"fan").filter(s=>s.value>0);return f.length?f[0].value:(sensorsOf(m,"fan")[0]||{}).value}
function memPct(m){return m&&m.memTotal?100*m.memUsed/m.memTotal:0}
const hidden=k=>!!(S.prefs.hidden||{})[k];

const HOME_TILES=[["cpu","CPU"],["mem","Memory"],["temp","CPU temp"],["fan","Fan rpm"],["disk","Fullest disk"],["net","Network"],["gpu","GPU"]];
function tileVal(k,m){if(!m)return"–";switch(k){case"cpu":return pct(m.cpu);case"mem":return pct(memPct(m));case"temp":{const t=cpuTemp(m);return t==null?"–":temp(t)}
 case"fan":{const f=fanMain(m);return f==null?"–":Math.round(f)}case"disk":{const d=(m.disks||[]).map(d=>d.total?100*(d.total-d.free)/d.total:0);return d.length?pct(Math.max(...d)):"–"}
 case"net":return fmtRate(m.rx+m.tx);case"gpu":{const t=gpuTemp(m),l=gpuLoad(m);return t==null&&l==null?"–":[t!=null?temp(t):"",l!=null?pct(l):""].filter(Boolean).join(" · ")}}return"–"}

// Home is tiles the user picks per device (same choice as the Android app: it is saved with the account).
const TILE_KINDS=[["cpu","CPU"],["temp","CPU temp"],["cpuGraph","CPU graph"],["mem","Memory"],["memGraph","Memory graph"],["fan","Fan"],["disk","Fullest disk"],["net","Network"],["netGraph","Network graph"],["tempGraph","Temp graph"],["gpu","GPU"],["power","Power buttons",2],["wake","Wake / Sleep"],["remote","Remote desktop"],["web","Web interface"],["cpuRing","CPU ring"],["memRing","Memory ring"],["fanSpin","Fan (spinning)"],["rings","Performance rings",2],["topCpu","Top CPU apps",2],["topGpu","Top GPU apps",2],["topNet","Top network apps",2],["topDisk","Top disk apps",2]];
const DEFAULT_TILES=["cpu","temp","cpuGraph","mem","power","wake","web"];
const isNas=n=>n&&n.os==="synology";
// 0.8.9: a device that reports a VNC server counts too (a Pi on 0.8.8 never said "remote")
// its screen opens over WebRTC: a Windows PC, or a Pi / Linux PC that says it can
const hasRtc=n=>!!n&&(n.os==="windows"||!!n.rtc);
const canRemote=n=>n&&!isNas(n)&&(hasCap(n,"remote")||n.os==="windows"||!!n.rtc||!!(n.vnc&&(n.vnc.on||n.vnc.server)));
function devIcon(n){return n.os==="synology"?"nas":n.os==="raspberrypi"?"pi":n.os==="android"?"phone":"pc"}
function tileKinds(n){return TILE_KINDS.filter(t=>/^top/.test(t[0])?can("procs.view",n.id):t[0]==="power"?hasCap(n,"power"):t[0]==="remote"?canRemote(n):t[0]==="web"?!!n.webUi:t[0]==="gpu"?n.os==="windows":true)}
function homeTiles(){if(Array.isArray(S.prefs.homeTiles))return S.prefs.homeTiles;
 return S.site.nodes.flatMap(n=>tileKinds(n).filter(t=>DEFAULT_TILES.includes(t[0])).map(t=>n.id+":"+t[0])).concat((S.site.wakeDevices||[]).map(d=>"wake:"+d.id))}
const wakeLabel=w=>({ready:"Wakes from sleep and off","sleep-only":"Wakes from sleep only","not-ready":"Wake-on-LAN off"}[w]||"Wake untested");
S.hist=S.hist||{};
function pushHist(id,m){const h=S.hist[id]||(S.hist[id]=[]);h.push({cpu:m.cpu,mem:memPct(m),net:(m.rx||0)+(m.tx||0),temp:cpuTemp(m)||0});if(h.length>60)h.shift()}
// awake, able to sleep and this account may send it: the Wake tile and widget offer Sleep
function canSleepNow(n){return !!n&&n.online&&hasCap(n,"power")&&powerActs(n,true).some(a=>a[0]==="sleep")}
const POWER_ACTS=[["sleep","Sleep","power.sleep","moon"],["hibernate","Hibernate","power.sleep","snow"],["restart","Restart","power.restart","restart",1],["shutdown","Shut down","power.restart","power",1],["lock","Lock","power.lock","lock"],["displayoff","Display off","power.lock","screenoff"]];
function powerActs(n,all){const h=(S.prefs.powerHidden||{}),hid=(h[n.id]||[]).concat(h["*"]||[]);return POWER_ACTS.filter(a=>can(a[2],n.id)&&(n.os==="windows"||!["hibernate","lock","displayoff"].includes(a[0]))&&(!hasCap(n,"dsmpower")||["restart","shutdown"].includes(a[0]))&&(all||!hid.includes(a[0])))}

// ---------- the busiest apps (0.7.7) ----------
// Asked for only while a tile shows them: /api/top measures just the kinds requested.
const TOPK={topCpu:["cpu","CPU"],topGpu:["gpu","GPU"],topNet:["net","Network"],topDisk:["disk","Disk"]};
S.top=S.top||{};
function topRows(kind,r,max){const l=(r&&r[kind])||[],err=r&&r[kind+"Error"];
 if(!r)return '<p class="xs muted"><span class="spin"></span> Measuring…</p>';
 if(!l.length)return `<p class="xs muted">${esc(err||(kind==="gpu"?"No app is using the GPU.":kind==="net"?"No app is sending or receiving.":kind==="disk"?"No app is reading or writing.":"Idle."))}</p>`;
 return `<div class="toplist">${l.slice(0,max||5).map(a=>{const p=Math.max(0,Math.min(100,a.pct||0));
  const amt=kind==="net"?`<span class="xs muted" title="in ${esc(fmtRate(a.rx||0))} · out ${esc(fmtRate(a.tx||0))}">↓${fmtRate(a.rx||0)} ↑${fmtRate(a.tx||0)}</span>`:kind==="disk"?`<span class="xs muted">${rate(a.rate||0)}</span>`:"";
  return `<div class="toprow" title="${esc(a.name)}${a.count>1?" · "+a.count+" processes":""}"><span class="ell">${esc(a.name)}${a.count>1?` <span class="xs muted">×${a.count}</span>`:""}</span>${amt}<b class="num">${p.toFixed(p<10?1:0)}%</b><div class="topbar"><i style="width:${p.toFixed(1)}%"></i></div></div>`}).join("")}</div>`}
// the tiles a device shows on Home, and from them what needs asking for
function homeKinds(n,en){en=en||homeTiles();const mine=en.filter(x=>x.startsWith(n.id+":"));
 return (mine.length?mine.map(x=>x.slice(n.id.length+1)):tileKinds(n).filter(t=>DEFAULT_TILES.includes(t[0])).map(t=>t[0])).filter(k=>tileKinds(n).some(t=>t[0]===k)).filter(k=>n.online||k==="wake")}
const NO_METRICS=new Set(["power","wake","remote","web","topCpu","topGpu","topNet","topDisk"]);

function homeTile(n,k){const m=S.metrics[n.id],def=TILE_KINDS.find(t=>t[0]===k);if(!def)return"";const span=def[2]===2?" span2":"";
 const lbl=`<span class="lbl">${esc(def[1])}</span>`;
 switch(k){
  // online is said by the line in the device's header, so the tile only shows while it is away
  case"wake":return n.online?(canSleepNow(n)?`<button class="htile act" data-act="sleep" data-arg="${esc(n.id)}"><span class="lbl">Awake</span><b class="acc" style="font-size:16px">${svg("moon",16)} Sleep</b></button>`:""):n.refused?`<div class="htile"><span class="lbl">Old copy</span><b class="crit" style="font-size:14px">Refuses this device</b></div>`:n.noWake?`<div class="htile"><span class="lbl">${esc(offLabel(n))} · ${ago(n.lastSeen)}</span><b class="muted" style="font-size:14px">Wake-on-LAN off</b></div>`
   :`<button class="htile act" data-act="wake" data-arg="${esc(n.id)}" ${can("power.wake",n.id)?"":"disabled"}><span class="lbl">Asleep · ${ago(n.lastSeen)}</span><b class="acc" style="font-size:16px">${svg("bolt",16)} Wake</b></button>`;
  case"power":return `<div class="htile span2"><div class="row between nowrap"><span class="lbl">Power</span><button class="btn sm ghost icon" data-act="power" data-arg="${esc(n.id)}" title="More power options (delay, when transfers finish)">${svg("more",16)}</button></div>
   <div class="prow">${powerActs(n).map(a=>`<button class="btn icon${a[4]?" warnb":""}" data-act="pwr" data-arg="${esc(n.id)}" data-a="${a[0]}" title="${a[1]}" aria-label="${a[1]}">${svg(a[3],18)}</button>`).join("")}</div></div>`;
  case"remote":return `<button class="htile act" data-act="rdp" data-arg="${esc(n.id)}">${lbl}<b style="font-size:16px">${svg("pc",16)} Connect</b></button>`;
  case"web":return `<button class="htile act" data-act="dsmWindow" data-arg="${esc(n.id)}" title="${isNas(n)?"DSM":"Its web interface"} in an Action Tunnel window"><span class="lbl">${isNas(n)?"DSM":"Web interface"}</span><b style="font-size:16px">${svg("window",16)} Open</b></button>`;
  case"cpuGraph":case"memGraph":case"netGraph":case"tempGraph":{const h=S.hist[n.id]||[];const f={cpuGraph:"cpu",memGraph:"mem",netGraph:"net",tempGraph:"temp"}[k];
   const vals=k==="cpuGraph"&&m&&m.cpuHist&&m.cpuHist.length>1?m.cpuHist:h.map(x=>x[f]);
   return `<button class="htile act" data-act="tileInfo" data-arg="${esc(n.id)}" data-k="${k}"><div class="ghead"><span class="lbl">${esc(def[1].replace(/ graph$/,""))}</span><span class="num small">${tileVal(f==="temp"?"temp":f==="net"?"net":f,m)}</span></div>${sparkSVG(vals,k==="netGraph"?0:100,"hspark")}</button>`}
  case"topCpu":case"topGpu":case"topNet":case"topDisk":{const kind=TOPK[k][0];
   return `<div class="htile span2 htop"><span class="lbl">${esc(def[1])}</span>${topRows(kind,S.top[n.id])}</div>`}
  // 0.7.1: modern tiles
  case"cpuRing":return `<button class="htile act hring" data-act="tileInfo" data-arg="${esc(n.id)}" data-k="cpu">${ringSVG(m?m.cpu:0,tileVal("cpu",m),"","cpu","CPU")}</button>`;
  case"memRing":return `<button class="htile act hring" data-act="tileInfo" data-arg="${esc(n.id)}" data-k="mem">${ringSVG(memPct(m),tileVal("mem",m),m?bytes(m.memUsed):"","mem","RAM")}</button>`;
  case"fanSpin":{const f=m?fanMain(m):0;return `<button class="htile act" data-act="tileInfo" data-arg="${esc(n.id)}" data-k="fan">${lbl}<span class="row nowrap fanrow" style="gap:8px;color:#22d3ee;max-width:100%">${fanSVG(f,30)}<b style="color:var(--text)"><span class="nb">${f>0?Math.round(f):"–"}</span><span class="xs muted u">rpm</span></b></span></button>`}
  case"rings":return `<div class="htile span2 hrings">${ringSVG(m?m.cpu:0,tileVal("cpu",m),"","cpu","CPU")}${ringSVG(memPct(m),tileVal("mem",m),"","mem","RAM")}${(t=>t!=null?ringSVG(t,temp(t),"","temp","Temp"):ringSVG(0,"–","","temp","Temp"))(m?cpuTemp(m):null)}</div>`;
  default:{const v=tileVal(k,m);const hot=k==="temp"&&cpuTemp(m)>85||k==="cpu"&&m&&m.cpu>90;
   return `<button class="htile act" data-act="tileInfo" data-arg="${esc(n.id)}" data-k="${k}">${lbl}<b class="fitn${hot?" crit":""}">${v.toString().split(" · ").map((x,i,l)=>`<span class="nb">${x}${i<l.length-1?" ·":""}</span>`).join("")}${k==="fan"&&v!=="–"?'<span class="xs muted u">rpm</span>':""}</b></button>`}}}

const homeHidden=()=>{try{const h=JSON.parse(localStorage.getItem("at_home_hide")||"[]");return Array.isArray(h)?h:[]}catch(e){return[]}};
// CPU and its graph are one wide tile when both are chosen, with the temperature in it too
function hgridHTML(n,ks){const one=ks.includes("cpu")&&ks.includes("cpuGraph");
 return ks.map(k=>one&&k==="cpu"?cpuTile(n,ks.includes("temp")):one&&(k==="cpuGraph"||k==="temp")?"":homeTile(n,k)).join("")}
function cpuTile(n,withTemp){const m=S.metrics[n.id],h=S.hist[n.id]||[],t=m?cpuTemp(m):null;
 return `<button class="htile act span2" data-act="tileInfo" data-arg="${esc(n.id)}" data-k="cpu"><span class="lbl">CPU</span><span class="cpuv"><b class="${m&&m.cpu>90?"crit":""}">${tileVal("cpu",m)}</b>${withTemp?`<span class="num ${t>85?"crit":"muted"}" title="CPU temperature">${tileVal("temp",m)}</span>`:""}</span>${sparkSVG(m&&m.cpuHist&&m.cpuHist.length>1?m.cpuHist:h.map(x=>x.cpu),100,"hspark")}</button>`}
// the line between a device's name and its buttons: solid while it is online, dashed while it is not
function stateLine(n){const m=S.metrics[n.id],w=n.waking&&n.waking.state;
 const d=m&&m.uptime?Math.floor(m.uptime/86400):0;
 const t=n.online?(m&&m.uptime?"Up "+(d>1?d+" days":dur(m.uptime)):"Online"):w==="waking"?"Waking":notAnswering(n)?"Not answering":offLabel(n);
 return `<span class="grow hline${n.online?"":" off"}" title="${esc(nodeState(n))}"><span class="ell">${esc(t)}</span></span>`}

VIEWS.home=V=>{
 const draw=()=>{
  const ns=S.site.nodes,on=ns.filter(n=>n.online).length,en=homeTiles(),hid=homeHidden();
  const unp=(S.site.unpaired||[]);
  const groups=ns.filter(n=>!hid.includes("node:"+n.id)).map(n=>{const mine=en.filter(x=>x.startsWith(n.id+":"));
   // a device the saved tile list does not know yet (added, or set up again with a new ID) gets the default tiles (0.6.6)
   const ks=homeKinds(n,en);
   return `<section class="hdev"><div class="dhead"><span class="ico">${svg(devIcon(n),18)}</span><b class="ell">${esc(n.name)}</b>${n.version?`<span class="xs muted" title="Action Tunnel version">v${esc(n.version)}</span>`:""}${n.staleOf?`<span class="pill warn xs" title="An old entry of a device that was set up again">old entry</span>`:""}${n.relay?`<span class="muted" title="Cluster Master: reaches the other Cluster Nodes for you">${svg("hub",14)}</span>`:""}${promptPill(n.id)}${n.waking&&n.waking.state==="waking"?wakePill(n):n.waking&&n.waking.state==="failed"?`<span class="pill crit xs" title="Did not come online within 2 minutes">Didn't wake</span>`:""}${notAnswering(n)?`<button class="ib warn" data-act="notAnsweringInfo" data-arg="${esc(n.id)}" title="Seen, but not answering" aria-label="Why is it not answering">i</button>`:""}${n.pawnio==="missing"&&n.online?`<button class="ib" style="opacity:.7" data-act="pawnInfo" data-arg="${esc(n.id)}" title="No PawnIO: temperatures and fans are missing" aria-label="No PawnIO">i</button>`:""}
    ${stateLine(n)}${n.online&&n.webUi?`<button class="btn sm ghost icon" data-act="dsmWindow" data-arg="${esc(n.id)}" title="${isNas(n)?"DSM":"Its web interface"} in an Action Tunnel window">${svg("window",16)}</button><a class="btn sm ghost icon" href="#" data-act="openWebUi" data-arg="${esc(n.id)}" title="Open ${isNas(n)?"DSM":"its web interface"} in a browser tab">${svg("link",16)}</a>`:""}${devInfoBtn(n)}<button class="btn sm ghost icon" data-act="homeLayout" data-arg="${esc(n.id)}" title="Choose ${esc(n.name)}'s tiles" aria-label="Edit ${esc(n.name)}'s tiles">${svg("edit",16)}</button></div>
    ${n.online&&S.metricsErr[n.id]&&!S.metrics[n.id]?`<div class="banner warn small"><span class="grow">No metrics from ${esc(n.name)}: ${esc(S.metricsErr[n.id])}</span><button class="btn sm" data-act="metricsCheck" data-arg="${esc(n.id)}">Check metrics</button></div>`:""}
    ${n.online?((S.metrics[n.id]||{}).warnings||[]).map(x=>`<div class="banner warn small"><span class="grow"><b>${esc(x.title)}</b></span><button class="btn sm" data-act="limitInfo" data-arg="${esc(n.id)}" data-id="${esc(x.id)}">How to fix</button></div>`).join(""):""}
    ${ks.length?`<div class="hgrid">${hgridHTML(n,ks)}</div>`:""}</section>`}).join("");
  const wake=(S.site.wakeDevices||[]).filter(d=>en.includes("wake:"+d.id));
  // phones of the site (0.6.3)
  const ph=hid.includes("phones")?[]:(S.site.devices||[]).filter(d=>d.kind==="android"&&!d.staleOf);
  const phones=ph.length?`<section class="hdev"><div class="dhead"><span class="lbl">PHONES</span></div><div class="hgrid">${ph.map(d=>{const m=d.metrics||{},b=m.battery||{},n=m.network||{};return `<button class="htile act" style="text-align:left" data-act="phoneInfo" data-arg="${esc(d.id)}"><span class="lbl">${svg("phone",14)} ${esc(d.name.split(" (")[0])}</span><b>${d.online?"Active now":d.lastSeen?"Seen "+ago(d.lastSeen):"Not seen lately"}</b>
   ${d.metrics?`<span class="xs">${b.percent>=0?`${svg("bolt",12)}${esc(b.percent)}%${b.charging?" charging":""} · `:""}${esc(n.type||"")}${n.rssi?" "+esc(n.rssi)+" dBm":""}</span>`:""}${(m.storage||{}).total?(()=>{const st=m.storage,u=Math.round(100*(st.total-st.free)/st.total);return `<span class="xs" title="${bytes(st.total-st.free)} of ${bytes(st.total)} used">Storage ${u}% used</span><div class="bar${u>90?" crit":u>80?" hot":""}" style="width:100%;height:4px"><i style="width:${u}%"></i></div>`})():""}<span class="xs muted">${esc(d.owner)}${d.appVersion?" · app "+esc(d.appVersion):""}</span></button>`}).join("")}</div></section>`:"";
  V.innerHTML=head("Home",`${ns.length} device${ns.length===1?"":"s"} · ${on} online`,`<button class="btn sm ghost" data-act="homeCustomize" title="Show or hide sections on Home">${svg("edit",16)}Customize</button>${can("devices.pair")?`<button class="btn sm icon" data-act="go" data-arg="admin/devices" title="Pair a device" aria-label="Pair a device">${svg("plus",16)}</button>`:""}`)+
   unp.map(u=>`<div class="banner"><div class="grow"><b>${esc(u.name)}</b> at ${esc(u.ip)} runs Action Tunnel but is not in this cluster.</div>${can("devices.pair")?`<button class="btn pri sm" data-act="adopt" data-arg="${esc(u.id)}" data-name="${esc(u.name)}">Add to cluster</button>`:""}</div>`).join("")+
   wokeBanners()+
   `<div class="hcols">${groups}${phones}${!hid.includes("wake")&&(S.site.wakeDevices||[]).length?`<section class="hdev"><div class="dhead"><span class="lbl">OTHER DEVICES</span><span class="grow"></span><button class="btn sm ghost icon" data-act="homeLayout" data-arg="wake" title="Choose which other Cluster Nodes show here" aria-label="Edit other Cluster Nodes">${svg("edit",16)}</button></div>${wake.length?"":`<p class="xs muted">None shown. Press the pencil to choose.</p>`}<div class="hgrid">${wake.map(d=>`<button class="htile act" data-act="wake" data-arg="${esc(d.id)}"><span class="lbl">${esc(d.name)}</span><b class="acc" style="font-size:16px">${svg("bolt",16)} Wake</b></button>`).join("")}</div></section>`:""}</div>`+
   `<div class="cols" id="homeExtra">${S.homeExtra||""}</div>`;
  if(!S.homeExtraAt||Date.now()-S.homeExtraAt>60000)drawHomeExtra()};
 draw();
 depsWarm(S.site.nodes,()=>{if(S.view==="home")draw()});
 // 0.7.7: only what the tiles on screen show is asked for: a device with no metric tile is not
 // polled for metrics, and the busiest apps are measured only for the kinds shown
 every(5000,async()=>{const en=homeTiles(),on=S.site.nodes.filter(n=>n.online);
  const ids=on.filter(n=>can("metrics.view",n.id)&&homeKinds(n,en).some(k=>!NO_METRICS.has(k))).map(n=>n.id);
  const tops=on.map(n=>[n.id,[...new Set(homeKinds(n,en).filter(k=>TOPK[k]).map(k=>TOPK[k][0]))]]).filter(x=>x[1].length);
  await Promise.all([fetchMetrics(ids),...tops.map(async([id,ks])=>{try{S.top[id]=await api("/api/top?n=5&k="+ks.join(","),undefined,undefined,id)}catch(e){S.top[id]={cpuError:e.message,gpuError:e.message,netError:e.message,diskError:e.message}}})]);
  ids.forEach(id=>{if(S.metrics[id])pushHist(id,S.metrics[id])});if(S.view==="home"&&!$("dialog[open]").open)draw()});
 S.timers.push(setInterval(async()=>{if(!S.live)await refreshSite()},10000))};

// a system limit holding Action Tunnel back on a device (limits.go)
ACT.limitInfo=async(a,b)=>{const x=((S.metrics[a]||{}).warnings||[]).find(w=>w.id===b.dataset.id);if(!x)return;
 await dialog({title:x.title,cancel:"Close",body:`<p class="small muted">${esc(nodeName(a))}</p><p>${esc(x.text)}</p><p>${esc(x.fix)}</p>${x.command?copyField("Command",x.command,x.command):""}`})};
ACT.homeCustomize=async()=>{const hid=homeHidden(),items=[...S.site.nodes.map(n=>["node:"+n.id,n.name]),["phones","Phones"],["wake","Other devices (Wake on LAN)"]];
 await dialog({title:"Customize Home",ok:"Save",body:`<p class="small muted">Choose which sections are shown on Home in this browser.</p><div class="chips">${items.map(([k,l])=>`<label class="chip"><input type="checkbox" data-hvis="${esc(k)}" ${hid.includes(k)?"":"checked"}> ${esc(l)}</label>`).join("")}</div>`,
  onOk:(_,d)=>{const hide=[...d.querySelectorAll("[data-hvis]")].filter(i=>!i.checked).map(i=>i.dataset.hvis);try{localStorage.setItem("at_home_hide",JSON.stringify(hide))}catch(e){}route()}})};
ACT.pwr=async(a,b)=>{const n=nodeById(a),act=POWER_ACTS.find(x=>x[0]===b.dataset.a);
 const why=act[0]==="shutdown"?` It turns off completely${n.wake==="ready"?"; you can wake it again from here":"; someone may need to press its power button to turn it back on"}.${n.relay?" It is the Cluster Master right now: phones away from home lose their connection until another device takes over.":""}`:"";
 if(!await dialog({title:`${act[1]} · ${n.name}`,body:`<p>${esc(act[1])} <b>${esc(n.name)}</b>?${why}</p><p class="small muted">Hold the button for 1 second to send.</p>`,ok:"Hold to "+act[1].toLowerCase(),okDanger:!!act[4],hold:true}))return;
 await sendPower(a,{action:act[0]});toast(act[1]+": sent to "+n.name)};
// 1.0: the Programs pill left the device header; missing programs now mark the (i) button
// (a warning dot and its tooltip) and open at the top of its dialog
function devInfoBtn(n){const r=n.online&&S.deps&&S.deps[n.id],miss=r&&r.missing,busy=r&&(r.deps||[]).find(d=>d.job&&d.job.state==="working");
 const t=busy?`About this device · installing ${busy.name}`:miss?`About this device · ${miss===1?"1 program":miss+" programs"} Action Tunnel uses ${miss===1?"is":"are"} missing`:"About this device";
 return `<button class="btn sm ghost icon devib${miss?" warn":""}" data-act="devInfo" data-arg="${esc(n.id)}" title="${esc(t)}" aria-label="${esc(t)}">${svg(miss?"warn":"info",16)}${busy?'<span class="ibdot spin"></span>':miss?`<span class="ibdot">${miss}</span>`:""}</button>`}
ACT.devInfo=async a=>{const n=nodeById(a),m=S.metrics[a];
 await dialog({title:n.name,cancel:"Close",body:`${n.online?'<div id="devdeps"></div>':""}${n.desc?`<p>${esc(n.desc)}</p>`:""}<dl class="kv"><dt>Status</dt><dd>${n.online?'<span class="good">Online</span>':notAnswering(n)?'<span class="warn">Seen, but not answering</span>':esc(offLabel(n))+" · seen "+ago(n.lastSeen)}</dd>
  <dt>Address</dt><dd>${esc((n.nets[0]||{}).ip||"–")}</dd>${m?`<dt>Up for</dt><dd>${dur(m.uptime)}</dd>`:""}<dt>System</dt><dd>${esc(n.os)}</dd><dt>Action Tunnel</dt><dd>${esc(n.version)} <button class="btn sm" type="button" data-act="devUpdate" data-arg="${esc(n.id)}">Update…</button></dd><dt>Wake-on-LAN</dt><dd>${n.noWake?"Turned off":wakeLabel(n.wake)}</dd>${n.online&&hasCap(n,"wolcheck")?`<dt>Last wake</dt><dd id="devlw"><span class="muted">Checking…</span></dd>`:""}
  ${n.relay?"<dt>Role</dt><dd>Cluster Master</dd>":n.kind==="agent"?"<dt>Role</dt><dd>Always-on agent</dd>":""}${n.webUi?`<dt>Web interface</dt><dd><a href="#" data-act="openWebUi" data-arg="${esc(n.id)}">${esc(n.webUi)}</a></dd>`:""}</dl>
  ${n.staleOf?`<div class="banner warn small"><div class="grow">This looks like an old entry of <b>${esc(nodeName(n.staleOf))}</b>, left when it was set up again.</div>${can("devices.pair")?`<button class="btn sm danger" type="button" data-act="nodeRemove" data-arg="${esc(n.id)}">Remove the old entry</button>`:""}</div>`:""}
  ${can("devices.config",a)?`<p class="xs muted">Description and web address: Settings › General on that device.</p>`:""}`,init:()=>{if(n.online){depsLine(a,$("#devdeps"));if(hasCap(n,"wolcheck"))api("/api/wol/readiness",undefined,undefined,a).then(w=>{const el=$("#devlw");if(el===NOWHERE)return;const lw=w&&w.lastWake;if(!lw||!lw.source){el.innerHTML='<span class="muted">Unknown</span>';return}
   el.innerHTML=`<span>${esc(lw.source)}${lw.detail?` <span class="muted">(${esc(lw.detail)})</span>`:""}</span>${lw.kind!=="wol"?`<div><a href="#" data-act="devWolPage" data-arg="${esc(a)}">Wake on LAN settings</a></div>`:""}`}).catch(()=>{const el=$("#devlw");if(el!==NOWHERE)el.innerHTML='<span class="muted">Unavailable</span>'})}},
  extra:`${can("power.sleep",a)||can("power.restart",a)||can("power.wake",a)?`<button class="btn" type="button" data-act="powerHistory" data-arg="${esc(a)}">${svg("power",16)}Power history</button>`:""}${n.online&&can("metrics.view",a)?`<button class="btn" type="button" data-act="sysInfo" data-arg="${esc(a)}">${svg("info",16)}System information</button>`:""}${n.online&&can("metrics.view",a)?`<button class="btn" type="button" data-act="popOut" data-arg="monitor/${esc(a)}">${svg("popout",16)}Pop out Monitor</button>`:""}${n.webUi?`<button class="btn" type="button" data-act="dsmCert" data-arg="${esc(a)}" title="Certificate options for its window">${svg("lock",16)}Certificate</button>`:""}${n.webUi&&n.online?`<button class="btn" type="button" data-act="dsmWindow" data-arg="${esc(a)}">${svg("window",16)}${isNas(n)?"DSM window":"Web interface window"}</button>`:""}`})};
ACT.tileInfo=async(a,b)=>{const n=nodeById(a),m=S.metrics[a],k=b.dataset.k,h=S.hist[a]||[];if(!m)return;let body="";
 if(/^cpu/.test(k))body=`<div class="big">${pct(m.cpu)}</div>${sparkSVG(m.cpuHist&&m.cpuHist.length?m.cpuHist:h.map(x=>x.cpu),100,"chart")}<p class="small muted">${esc(m.cpuName||"")} · ${m.threads||""} threads</p><div class="cores">${(m.cores||[]).map(c=>`<div class="bar" title="${pct(c)}"><i style="width:${c}%"></i></div>`).join("")}</div>`;
 else if(/^mem/.test(k))body=`<div class="big">${bytes(m.memUsed)} <span class="muted small">of ${bytes(m.memTotal)}</span></div>${sparkSVG(h.map(x=>x.mem),100,"chart")}`;
 else if(/^temp/.test(k)){const g={};sensorsOf(m,"temp").filter(s=>s.value>0&&s.value<150).forEach(s=>{(g[tempGroup(s)]=g[tempGroup(s)]||[]).push(s)});
  body=sparkSVG(h.map(x=>x.temp),100,"chart")+Object.entries(g).map(([gn,l])=>`<h4 class="lbl">${gn}</h4><dl class="kv">${l.map(s=>`<dt>${esc(tempName(a,s.name))}</dt><dd class="${s.value>85?"crit":s.value>70?"warn":""}">${temp(s.value)}</dd>`).join("")}</dl>`).join("")}
 else if(k==="fan")body=`<dl class="kv">${sensorsOf(m,"fan").map(s=>`<dt>${esc(fanName(a,s.name))}</dt><dd>${Math.round(s.value)} rpm</dd>`).join("")}</dl>`;
 else if(k==="disk")body=(m.disks||[]).map(d=>`<div class="li"><span>${esc(d.name)} ${esc(d.label||"")}</span><span class="small">${bytes(d.total-d.free)} of ${bytes(d.total)}</span></div><div class="bar"><i style="width:${d.total?100*(d.total-d.free)/d.total:0}%"></i></div>`).join("");
 else if(/^net/.test(k))body=`<div class="big">↓ ${fmtRate(m.rx)} ↑ ${fmtRate(m.tx)}</div>${sparkSVG(h.map(x=>x.net),0,"chart")}<dl class="kv">${(m.adapters||[]).filter(x=>x.up).map(x=>`<dt>${esc(x.name)}</dt><dd>↓ ${fmtRate(x.rx)} ↑ ${fmtRate(x.tx)}</dd>`).join("")}</dl>`;
 else if(k==="gpu")body=`<div class="big">${tileVal("gpu",m)}</div><p class="xs muted">${esc((gpuSensors(m)[0]||{}).hw||"")}</p><dl class="kv">${gpuSensors(m).map(s=>`<dt>${esc(s.name)}</dt><dd>${s.kind==="temp"?temp(s.value):s.kind==="load"?pct(s.value):Math.round(s.value)}</dd>`).join("")}</dl>`;
 await dialog({title:(TILE_KINDS.find(t=>t[0]===k)||[k,k])[1].replace(/ graph$/,"")+" · "+n.name,cancel:"Close",body:`<div class="col">${body}</div>`,
  extra:can("metrics.view",a)?`<button class="btn" type="button" data-act="popOut" data-arg="monitor/${esc(a)}" title="This device's Monitor in a window of its own: move it, resize it, give it its own theme">${svg("popout",16)}Pop out</button>`:""})};
function tempGroup(s){const t=(s.hw+" "+s.name).toLowerCase();return /gpu|nvidia|radeon|geforce/.test(t)?"GPU":/nvme|ssd|hdd|disk|drive|sata|wdc|samsung|crucial|seagate|toshiba/.test(t)?"Disks":/cpu|core|package|tctl|tdie|k10temp|coretemp|ryzen|intel|soc/.test(t)?"CPU":/board|chipset|pch|vrm|system|motherboard|acpi|nct|it8/.test(t)?"Motherboard":"Other"}
function fanName(node,orig){return ((S.prefs.fanNames||{})[node]||{})[orig]||orig}
function tempName(node,orig){return ((S.prefs.tempNames||{})[node]||{})[orig]||orig}

// The cards below the devices are cached and refreshed once a minute, so the 5-second
// redraw of the device cards never blanks them (they used to blink).
async function drawHomeExtra(){if(S.homeExtraBusy)return;S.homeExtraBusy=1;S.homeExtraAt=Date.now();
 const self=S.site.nodes.find(n=>n.self);let html="";
 try{const j=await api("/api/jobs");const act=j.jobs.filter(x=>!x.finished).slice(0,4);
  if(act.length)html+=`<section class="card"><div class="row between"><h3>Active transfers</h3><a href="#/transfers" class="small">All transfers</a></div>${act.map(jobRow).join("")}</section>`}catch(e){}
 if(self&&hasCap(self,"wolcheck")&&can("metrics.view",self.id)){try{const w=await api("/api/wol/readiness");html+=wolCard(w,self.id)}catch(e){}}
 S.homeExtra=html;S.homeExtraBusy=0;const el=$("#homeExtra");if(S.view==="home")el.innerHTML=html}
function wolCard(w,node){const st={done:["good","check"],on:["good","check"],blocks:["warn","warn"],manual:["muted","eye"],warn:["warn","warn"]};
 const lw=w.lastWake&&w.lastWake.source?`<p class="small" style="margin-top:6px"><b>Last wake:</b> ${esc(w.lastWake.source)}${w.lastWake.detail?` <span class="muted">(${esc(w.lastWake.detail)})</span>`:""}</p>`:"";
 const wt=w.wakeTimers&&w.wakeTimers!=="n/a"&&w.wakeTimers!=="unknown"?`<p class="small muted"><b>Wake timers:</b> ${esc({off:"Disabled",on:"Allowed",important:"Important wake timers only"}[w.wakeTimers]||w.wakeTimers)}</p>`:"";
 return `<section class="card"><div class="row between"><h3>Wake-on-LAN readiness · ${esc(nodeName(node))}</h3><span class="pill ${w.summary==="ready"?"good":w.summary==="not-ready"?"crit":"warn"}">${esc({ready:"Ready","sleep-only":"Ready from sleep",["not-ready"]:"Not ready"}[w.summary]||"Unknown")}</span></div>
 <div>${(w.checks||[]).map(c=>`<div class="check"><span class="ico ${st[c.state]?st[c.state][0]:""}">${svg(st[c.state]?st[c.state][1]:"eye",16)}</span><div class="grow"><b>${esc(c.name)}</b><p class="small muted">${esc(c.text)}</p></div>${c.fix&&can("devices.config",node)?`<button class="btn sm" data-act="wolfix" data-arg="${esc(c.fix)}" data-node="${esc(node)}">Fix</button>`:""}</div>`).join("")}</div>
 ${lw}${wt}<p class="small">${esc(w.why||"")}</p></section>`}
ACT.devWolPage=a=>{const d=$("#dlg");if(d!==NOWHERE&&d.open)d.close();S.node=a;go("settings/power")};
ACT.wolfix=async(a,b)=>{const nd=b.dataset.node;if(!await confirmDo(a==="faststartup"?"Turn off Windows Fast Startup so the PC can be woken from shutdown? Startup after a full shutdown takes a few seconds longer.":"Turn on wake-on-magic-packet for the wired adapters?","Fix"))return;
 await api("/api/wol/fix","POST",{fix:a},nd);toast("Done");S.homeExtraAt=0;route()};
ACT.adopt=async(a,b)=>{await dialog({title:"Add "+b.dataset.name+" to the cluster",body:`<p class="small">Enter the 8-digit setup code shown in the Action Tunnel window on ${esc(b.dataset.name)}. The cluster's accounts and settings are copied to it, sealed with that code.</p>`,
 fields:[{key:"code",label:"Setup code",required:true}],ok:"Add",onOk:async v=>{const r=await api("/api/nodes/adopt","POST",{address:a,code:v.code});toast(r.name+" joined the cluster");setTimeout(async()=>{await refreshSite();route()},2500)}})};
// Each device's tiles are chosen on their own (0.6.8): the pencil in the device's header.
ACT.homeLayout=async a=>{const en=homeTiles();
 if(a==="wake"){const l=S.site.wakeDevices||[];
  await dialog({title:"Other Cluster Nodes on Home",body:`<p class="xs muted">Saved with your account, on every device.</p><div class="chkgrid">${l.map(d=>`<label class="chk"><input type="checkbox" data-tile="wake:${esc(d.id)}" ${en.includes("wake:"+d.id)?"checked":""}><span>Wake ${esc(d.name)}</span></label>`).join("")}</div>`,ok:"Save",
   onOk:async(v,d)=>{S.prefs.homeTiles=en.filter(x=>!x.startsWith("wake:")).concat([...d.querySelectorAll("[data-tile]")].filter(x=>x.checked).map(x=>x.dataset.tile));await savePrefs();route()}});return}
 const n=nodeById(a);if(!n)return;
 // what shows now: the saved choice, or the default tiles of a device not chosen for yet
 const mine=en.filter(x=>x.startsWith(n.id+":")).map(x=>x.slice(n.id.length+1)),cur=mine.length?mine:tileKinds(n).filter(t=>DEFAULT_TILES.includes(t[0])).map(t=>t[0]);
 const body=`<p class="xs muted">Tiles shown for ${esc(n.name)} on Home. Saved with your account, on every device.</p><p class="xs muted">Point at a tile for a preview with ${esc(n.name)}'s readings.</p><div class="chkgrid" id="hpick">${tileKinds(n).map(t=>`<label class="chk" data-hprev="${t[0]}"><input type="checkbox" data-tile="${t[0]}" ${cur.includes(t[0])?"checked":""}><span>${t[1]}</span></label>`).join("")}</div>
  ${powerActs(n,true).length?`<p class="xs muted">Power buttons on the tile</p><div class="chkgrid">${powerActs(n,true).map(x=>`<label class="chk"><input type="checkbox" data-pwrshow="${x[0]}" ${powerActs(n).includes(x)?"checked":""}><span>${x[1]}</span></label>`).join("")}</div>`:""}`;
 await dialog({title:"Home tiles · "+n.name,body,ok:"Save",extra:`<button class="btn ghost" type="button" id="hlreset">Default tiles</button>`,
  init:d=>{d.querySelector("#hlreset").onclick=e=>{e.preventDefault();d.querySelectorAll("[data-tile]").forEach(x=>x.checked=DEFAULT_TILES.includes(x.dataset.tile))};
   // 0.7.7: the preview of the tile under the pointer floats next to it, with this device's readings
   hoverPreview(d.querySelector("#hpick"),"[data-hprev]",l=>l.dataset.hprev,k=>{const had=S.top[n.id];if(TOPK[k]&&!had&&typeof SAMPLE_TOP!=="undefined")S.top[n.id]=SAMPLE_TOP;let h;try{h=homeTile(n,k)}finally{S.top[n.id]=had}return h?`<div class="hgrid">${h}</div><p class="xs muted" style="margin-top:6px">${esc((TILE_KINDS.find(t=>t[0]===k)||[k,k])[1])}</p>`:""})},
  onOk:async(v,d)=>{const on=[...d.querySelectorAll("[data-tile]")].filter(x=>x.checked).map(x=>n.id+":"+x.dataset.tile);
   // the other devices keep what they show; this one gets its new choice ("_none" keeps an empty choice empty)
   S.prefs.homeTiles=en.filter(x=>!x.startsWith(n.id+":")).concat(on.length?on:[n.id+":_none"]);
   const ph=Object.assign({},S.prefs.powerHidden||{}),hid=[];d.querySelectorAll("[data-pwrshow]").forEach(x=>{if(!x.checked)hid.push(x.dataset.pwrshow)});ph[n.id]=hid;S.prefs.powerHidden=ph;
   await savePrefs();route()}})};
ACT.phoneMon=a=>{$("#dlg").open&&$("#dlg").close();S.phone=a;go("monitor")};
ACT.phoneInfo=a=>{const d=(S.site.devices||[]).find(x=>x.id===a);if(!d)return;const m=d.metrics;const ex=`<button class="btn" type="button" data-act="phoneMon" data-arg="${esc(a)}">${svg("monitor",16)}Monitor</button>`;
 if(!m){dialog({title:d.name,cancel:"Close",body:`<p class="small">No report from this phone yet. Open it on Monitor: the phone reports while someone looks at it there.</p><dl class="kv"><dt>Owner</dt><dd>${esc(d.owner)}</dd><dt>App</dt><dd>${esc(d.appVersion||"?")}</dd><dt>Last seen</dt><dd>${d.lastSeen?ago(d.lastSeen):"not lately"}</dd></dl>`,extra:ex});return}
 const b=m.battery||{},st=m.storage||{},me=m.memory||{},n=m.network||{},si=m.site||{};
 const pathTxt={LAN:"home network",relay:"through the Cluster Master"}[si.path]||si.path||"—";
 dialog({title:d.name,cancel:"Close",body:`<p class="xs muted">${esc(m.model||"")} · Android ${esc(m.android||"")} · app ${esc(m.app||d.appVersion||"")} · reported ${ago(d.metricsAt)}</p>
  ${b.percent>=0?`<div><div class="li small row between"><span>Battery ${esc(b.percent)}%${b.charging?", charging"+(b.plug?" ("+esc(b.plug)+")":""):""}</span><span>${temp(b.temp||0)}</span></div>${barHTML(b.percent)}</div>`:""}
  ${st.total?`<div><div class="li small row between"><span>Storage · ${Math.round(100*(st.total-st.free)/st.total)}% used</span><span>${bytes(st.total-st.free)} of ${bytes(st.total)}</span></div>${barHTML(100*(st.total-st.free)/st.total)}</div>`:""}
  ${me.total?`<div><div class="li small row between"><span>Memory${me.low?' <span class="warn">(low)</span>':""}</span><span>${bytes(me.total-me.available)} of ${bytes(me.total)}</span></div>${barHTML(100*(me.total-me.available)/me.total)}</div>`:""}
  <dl class="kv"><dt>Battery health</dt><dd>${esc(cap(b.health||"unknown"))}${b.voltage?" · "+b.voltage.toFixed(2)+" V":""}</dd>
  <dt>Network</dt><dd>${esc(n.type||"—")}${n.rssi?` · ${esc(n.rssi)} dBm · ${esc(n.linkMbps)} Mb/s${n.ghz?" · "+esc(n.ghz)+" GHz":""}`:""}${n.metered?" · metered":""}${n.validated===false?' · <span class="warn">no internet</span>':""}</dd>
  ${n.rx!=null?`<dt>Traffic</dt><dd>↓ ${fmtRate(n.rx)} ↑ ${fmtRate(n.tx)}</dd>`:""}<dt>Action Tunnel used</dt><dd>↓ ${bytes(n.appRx)} ↑ ${bytes(n.appTx)}</dd>
  <dt>Reaches the cluster</dt><dd>${esc(pathTxt)}${si.via?" · via "+esc(si.via):""}</dd><dt>VPN</dt><dd>${esc(cap(si.vpn||"off"))}</dd>
  <dt>Power</dt><dd>${m.powerSave?"Battery saver on · ":""}heat ${esc(m.thermal||"?")}${m.screenOn===false?" · screen off":""}</dd><dt>Up for</dt><dd>${dur(m.uptime||0)}</dd><dt>Address</dt><dd>${esc(d.ip||"")}</dd></dl>`,extra:ex})};

// Why are there no metrics? Each source checked on the device itself (0.6.6).
ACT.metricsCheck=async a=>{const id=a||S.node,n=nodeById(id)||{name:"this device"};
 dialog({title:"Metrics check · "+n.name,cancel:"Close",wide:true,body:`<div id="mck"><p class="small"><span class="spin"></span> Checking every source of metrics on ${esc(n.name)}…</p></div>`,init:async d=>{const el=d.querySelector("#mck");let r;
  try{r=await api("/api/diag/metrics",undefined,undefined,id)}catch(e){el.innerHTML=`<div class="banner crit"><span class="grow small"><b>${esc(n.name)} did not answer the check:</b> ${esc(e.message)}</span></div>
   <p class="small">${n.online?"It is online but the request failed: check its connection (Admin › Devices › Check connection)":"It is asleep or offline: wake it first"}. Devices before 0.6.6 cannot run this check; update them (Settings › Updates).</p>`;return}
  const ic={ok:`<span class="good">${svg("check",16)}</span>`,warn:`<span class="warn">${svg("warn",16)}</span>`,bad:`<span class="crit">${svg("x",16)}</span>`};
  el.innerHTML=`<div class="banner ${r.state==="ok"?"good":r.state==="warn"?"warn":"crit"}"><span class="grow small">${r.state==="bad"?"Something is wrong on "+esc(r.device)+": see the red lines below.":"Metrics work on "+esc(r.device)+(r.state==="warn"?" (some values are not available, see below)":"")+". If tiles still show nothing, reload the page; Monitor › Edit › Reset brings back the default layout."}</span></div>
   <table class="small mchk"><tbody>${r.checks.map(x=>`<tr><td style="width:24px">${ic[x.state]}</td><td><b>${esc(x.name)}</b></td><td>${esc(x.detail)}${x.fix?`<br><span class="muted">Fix: ${esc(x.fix)}</span>`:""}</td><td class="xs muted" style="white-space:nowrap">${x.ms} ms</td></tr>`).join("")}</tbody></table>
   <p class="xs muted">${esc(r.device)} · Action Tunnel ${esc(r.version)} · ${esc(r.os)}</p>`}})};

// System information (0.7.6): one page per device, like Windows' System Information
ACT.sysInfo=async a=>{const n=nodeById(a);if(!n)return;
 const p=dialog({title:"System information · "+n.name,wide:true,cancel:"Close",extra:`<button class="btn" type="button" id="sicopy">${svg("copy",16)}Copy</button>`,body:`<div id="sib"><p class="small"><span class="spin"></span> Asking ${esc(n.name)}…</p></div>`});
 let r;try{r=await api("/api/sysinfo",undefined,undefined,a)}catch(e){const b=$("#sib");b.innerHTML=`<p class="crit small">${esc(e.message)}</p>`;return p}
 const b=$("#sib");if(b===NOWHERE)return p;
 b.innerHTML=`<div class="sigrid">${r.sections.map(s=>`<section class="card"><h4 class="lbl">${esc(s.title)}</h4><dl class="kv">${s.rows.map(x=>`<dt>${esc(x.k)}</dt><dd style="word-break:break-word">${esc(x.v)}</dd>`).join("")}</dl></section>`).join("")}</div>`;
 const c=$("#sicopy");if(c!==NOWHERE)c.onclick=e=>{e.preventDefault();
  // the text keeps the look Notepad shows; the HTML copy is a table (section, name, value), which
  // Excel and Word paste into cells instead of one cell holding everything
  const txt=r.sections.map(s=>s.title+"\n"+s.rows.map(x=>"  "+x.k+": "+x.v).join("\n")).join("\n\n");
  const td=(v,st)=>`<td${st?` style="${st}"`:""}>${esc(v)}</td>`;
  const html=`<table><tr><th colspan="2" style="text-align:left;font-size:13pt">${esc("System information · "+n.name)}</th></tr>`+r.sections.map(s=>`<tr><th colspan="2" style="text-align:left;background:#dde4ee">${esc(s.title)}</th></tr>`+s.rows.map(x=>`<tr>${td(x.k,"font-weight:bold;vertical-align:top")}${td(x.v,"mso-number-format:'\\@';vertical-align:top")}</tr>`).join("")).join("<tr><td></td></tr>")+`</table>`;
  clipRich(txt,html).then(()=>toast("Copied: paste into Notepad for text, or into Excel for a table"),()=>toast("Could not copy"))};return p};
