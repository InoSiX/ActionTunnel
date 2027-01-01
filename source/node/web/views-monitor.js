"use strict";
// Monitor: a grid of 100 px squares. Every tile has fixed sizes in whole squares; tiles
// are picked up by their title bar and dropped anywhere, and the others move out of the
// way. Each tile's line items can be shown or hidden. The layout is saved per device.

const CELL=100,GAP=8;
// Tile catalog: sizes are [w,h] in squares (first is the default); items lists the line
// items the user can show or hide (a function when they depend on the device).
// 0.8.8: a tile one square high (two with its title bar) shows its value and bar on one line
const low=t=>!!t&&t.h===1;
const lowRow=(big,v,sub,cls)=>`<div class="lowrow"><span class="big ${cls||""}">${big}</span><div class="grow">${barHTML(v)}${sub?`<span class="xs muted ell">${sub}</span>`:""}</div></div>`;
// sizes smallest first, for the size menu and the "Next size" button
const sizesBy=T=>T.sizes.slice().sort((a,b)=>a[0]*a[1]-b[0]*b[1]||a[1]-b[1]);
const TILES={
 cpu:{name:"CPU",sizes:[[3,2],[2,2],[2,3],[3,3],[4,2],[4,3]],items:[["spark","Usage graph"],["cores","Per-core bars"],["model","Processor name"],["temp","Temperature"]],
  draw:(m,on,t)=>`<div class="row between"><span class="big">${pct(m.cpu)}</span>${on("temp")&&cpuTemp(m)!=null?`<span class="num">${temp(cpuTemp(m))}</span>`:""}</div>
   ${on("spark")?sparkSVG(m.cpuHist,100,t&&t.h>=3?"spark sgrow":"spark"):""}${on("model")?`<p class="xs muted ell">${esc(m.cpuName||"")} · ${m.threads} threads</p>`:""}
   ${on("cores")&&(m.cores||[]).length?`<div class="cores">${m.cores.map((c,i)=>`<div title="Core ${i}: ${pct(c)}">${barHTML(c)}</div>`).join("")}</div>`:""}`},
 mem:{name:"Memory",sizes:[[2,2],[2,1],[3,1],[3,2],[2,3],[3,3]],items:[["bar","Usage bar"],["avail","Available"],["commit","Committed"],["page","Page file"],["swap","Swap"],["cache","Cache"]],
  draw:(m,on,t)=>{const x=m.mem||{};if(low(t))return lowRow(pct(memPct(m)),memPct(m),`${bytes(m.memUsed)} / ${bytes(m.memTotal)}`);return `<div class="row between"><span class="big">${pct(memPct(m))}</span><span class="xs muted">${bytes(m.memUsed)} / ${bytes(m.memTotal)}</span></div>${on("bar")?barHTML(memPct(m)):""}
   <dl class="kv">${on("avail")?`<dt>Available</dt><dd>${bytes(x.available)}</dd>`:""}${on("commit")&&x.commitLimit?`<dt>Committed</dt><dd>${bytes(x.commitUsed)} / ${bytes(x.commitLimit)}</dd>`:""}${on("page")&&x.pageFile?`<dt>Page file</dt><dd>${bytes(x.pageFile)}</dd>`:""}${on("swap")&&x.swapTotal?`<dt>Swap</dt><dd>${bytes(x.swapUsed)} / ${bytes(x.swapTotal)}</dd>`:""}${on("cache")&&x.cached?`<dt>Cache</dt><dd>${bytes(x.cached)}</dd>`:""}</dl>`}},
 temps:{name:"Temperatures",sizes:[[2,3],[2,2],[3,3],[3,4]],items:m=>sensorsOf(m,"temp").map(s=>[s.hw+"|"+s.name,s.name+" · "+s.hw]),
  draw:(m,on)=>{if(needDriver(m))return noDriver();const l=sensorsOf(m,"temp").filter(s=>on(s.hw+"|"+s.name)&&s.value>0&&s.value<150);
   if(!l.length)return '<p class="xs muted">No sensors shown.</p>';const g={};l.forEach(s=>{(g[tempGroup(s)]=g[tempGroup(s)]||[]).push(s)});
   return ["CPU","GPU","Disks","Motherboard","Other"].filter(k=>g[k]).map(k=>{const mx=Math.max(...g[k].map(s=>s.value));
    return `<details class="fold" data-fold="temps.${k}" ${(S.prefs.collapsed||{})["temps."+k]?"":"open"}><summary><span class="lbl">${k}</span><span class="num small ${mx>85?"crit":mx>70?"warn":""}">${temp(mx)}</span><span class="chev">${svg("chev",14)}</span></summary>
    ${g[k].map(s=>`<div class="li"><span class="ell" title="${esc(s.name+" · "+s.hw)}">${esc(tempName(S.node,s.name))}</span><span class="num ${s.value>85?"crit":s.value>70?"warn":""}">${temp(s.value)}</span></div>`).join("")}</details>`}).join("")}},
 fans:{name:"Fans",sizes:[[2,2],[2,1],[3,1],[2,3],[3,2],[3,3]],items:m=>sensorsOf(m,"fan").map(s=>[s.hw+"|"+s.name,s.name+" · "+s.hw]),
  draw:(m,on)=>{if(needDriver(m))return noDriver();return sensorsOf(m,"fan").filter(s=>on(s.hw+"|"+s.name)).map(s=>`<div class="li"><span class="ell" title="${esc(s.name)}">${esc(fanName(S.node,s.name))}</span><span class="num ${s.value===0?"muted":""}">${Math.round(s.value)} rpm</span></div>`).join("")||'<p class="xs muted">No fans reported.</p>'}},
 gpu:{name:"GPU",sizes:[[2,2],[3,2],[2,3],[3,3],[4,2]],items:m=>gpuOf(m).map(s=>[s.kind+"|"+s.name,s.name+" ("+s.kind+")"]),
  draw:(m,on)=>{const g=gpuOf(m).filter(s=>on(s.kind+"|"+s.name));if(!gpuOf(m).length)return '<p class="xs muted">No GPU sensors.</p>';
   const ct=gpuTemp(m),cl=gpuLoad(m);
   return `<p class="xs muted ell">${esc(gpuOf(m)[0].hw)}</p><div class="row nowrap" style="gap:14px;align-items:baseline">${ct!=null?`<span><span class="big ${ct>85?"crit":ct>75?"warn":""}">${temp(ct)}</span> <span class="xs muted">core</span></span>`:""}${cl!=null?`<span><span class="big">${pct(cl)}</span> <span class="xs muted">use</span></span>`:""}</div>${cl!=null?barHTML(cl):""}`+g.filter(s=>!(/^gpu core$/i.test(s.name)&&(s.kind==="load"||s.kind==="temp"))).map(s=>s.kind==="load"?`<div><div class="li small"><span class="ell">${esc(s.name)}</span><span>${pct(s.value)}</span></div>${barHTML(s.value)}</div>`:`<div class="li small"><span class="ell">${esc(s.name)}</span><span class="num">${sensorVal(s)}</span></div>`).join("")}},
 disks:{name:"Disks",sizes:[[3,2],[3,3],[4,3],[4,4]],items:m=>(m.disks||[]).map(d=>["d:"+d.name,"Volume "+d.name]).concat((m.physDisks||[]).map(p=>["p:"+p.name,"Drive "+p.name]),[["io","Read and write speed"]]),
  draw:(m,on)=>(m.disks||[]).filter(d=>on("d:"+d.name)).map(d=>{const u=d.total?100*(d.total-d.free)/d.total:0;return `<div class="col" style="gap:2px"><div class="li small"><span class="ell"><b>${esc(d.name)}</b> <span class="muted">${esc(d.label||"")}</span></span><span class="row nowrap" style="gap:4px"><span class="muted xs" title="${mb(d.total-d.free)} used of ${mb(d.total)}">${mb(d.free)} free</span>${can("users.manage","*")?`<button class="btn icon ghost sm" data-act="usageDisk" data-arg="${esc(m.os==="windows"?d.name+"\\":d.name)}" data-node="${esc(S.node)}" title="What fills ${esc(d.name)}" aria-label="Disk usage of ${esc(d.name)}">${svg("pie",14)}</button>`:""}</span></div>${barHTML(u)}${on("io")&&(d.read||d.write)?`<span class="xs muted">read ${rate(d.read)} · write ${rate(d.write)}</span>`:""}</div>`}).join("")+
   (m.physDisks||[]).filter(p=>on("p:"+p.name)).map(p=>`<div class="li small"><span class="row nowrap" style="gap:6px;min-width:0"><span class="ell">${esc(p.name)}</span><span class="pill ${p.health==="healthy"?"good":p.health==="unknown"?"":"crit"}" title="SMART status">${esc(p.health==="healthy"?"SMART OK":p.health)}</span></span>${p.temp?`<span class="num ${p.temp>60?"warn":""}">${temp(p.temp)}</span>`:""}</div>`).join("")+((m.physDisks||[]).some(p=>on("p:"+p.name))?`<button class="btn sm ghost" type="button" data-act="recheckHw" title="Drive health is read when the device is set up, and daily while a drive health alert is on">Check drives again</button>`:"")},
 net:{name:"Network",sizes:[[3,2],[4,2],[3,3]],items:m=>[["total","Total"]].concat((m.adapters||[]).filter(a=>a.up).map(a=>["a:"+a.name,a.name]),[["mac","MAC addresses"]]),
  draw:(m,on)=>`${on("total")?`<div class="li"><span class="big" style="font-size:20px">↓ ${fmtRate(m.rx)}</span><span class="num">↑ ${fmtRate(m.tx)}</span></div>`:""}
   ${(m.adapters||[]).filter(a=>a.up&&on("a:"+a.name)).map(a=>{const ip=(m.nets||[]).find(x=>x.name===a.name);return `<div class="li small"><span class="ell"><b>${esc(a.name)}</b> <span class="muted">${ip?esc(ip.ip):""}</span></span><span>↓ ${fmtRate(a.rx)} ↑ ${fmtRate(a.tx)}</span></div>`}).join("")}
   ${on("mac")?(m.nets||[]).map(x=>`<p class="xs muted">${esc(x.name)} · ${esc(x.mac)}</p>`).join(""):""}`},
 sys:{name:"System",sizes:[[3,2],[3,3],[2,3]],items:[["device","Device"],["os","System"],["up","Up for"],["users","Signed in"],["reboot","Restart pending"],["battery","Battery"],["wol","Wake-on-LAN"]],
  draw:(m,on)=>{const s=m.sys||{};return `<dl class="kv">${on("device")?`<dt>Device</dt><dd>${esc(m.name)}</dd>`:""}${on("os")?`<dt>System</dt><dd>${esc(m.os)} · ${esc(m.arch)}</dd>`:""}${on("up")?`<dt>Up for</dt><dd>${dur(m.uptime)}</dd>`:""}
   ${on("users")&&s.users?`<dt>Signed in</dt><dd>${(s.users||[]).map(u=>esc(u.user||u)).join(", ")||"nobody"}</dd>`:""}${on("reboot")?`<dt>Restart pending</dt><dd>${s.rebootPending?'<span class="warn">Yes</span>':"No"}</dd>`:""}
   ${on("battery")&&s.battery?`<dt>Battery</dt><dd>${esc(s.battery.percent)}%</dd>`:""}${on("wol")?`<dt>Wake-on-LAN</dt><dd title="${esc(m.wakeWhy||"")}">${wakeLabel((nodeById(S.node)||{}).wake||m.wake)} <button class="btn sm ghost" type="button" data-act="recheckHw" title="Read the wake settings and drive health again. Do this if waking this device did not work.">Check again</button></dd>`:""}</dl>`}},
 power:{name:"Power and voltages",sizes:[[2,3],[2,2],[3,2],[3,3]],items:m=>(m.sensors||[]).filter(s=>s.kind==="volt"||s.kind==="power").map(s=>[s.hw+"|"+s.name,s.name+" · "+s.hw]),
  draw:(m,on)=>(m.sensors||[]).filter(s=>(s.kind==="volt"||s.kind==="power")&&on(s.hw+"|"+s.name)).map(s=>`<div class="li small"><span class="ell">${esc(s.name)}</span><span class="num">${s.value.toFixed(s.kind==="volt"?3:1)} ${s.kind==="volt"?"V":"W"}</span></div>`).join("")||'<p class="xs muted">No readings.</p>'},
 // ---- widgets ----
 dash:{name:"Performance dashboard",modern:1,widget:1,fit:1,sizes:[[5,3],[3,2],[4,2],[5,2],[6,2],[3,3],[4,3],[6,3],[4,4],[6,4]],items:[["cpu","CPU"],["mem","Memory"],["fan","Fan or temperature"],["graph","Usage graph"]],
  draw:(m,on,tile)=>{const f=fanMain(m),t=cpuTemp(m),fm=memPct(m);return `<div class="dash${tile&&tile.h<=2&&tile.w>=tile.h*2.5&&on("graph")?" side":""}"><div class="dashr">${on("cpu")?`<div>${ringSVG(m.cpu,pct(m.cpu),m.threads?m.threads+" threads":"","cpu","CPU")}</div>`:""}${on("mem")?`<div>${ringSVG(fm,pct(fm),bytes(m.memUsed)+" / "+bytes(m.memTotal),"mem","RAM")}</div>`:""}
   ${on("fan")?(f>0?`<div>${ringSVG(Math.min(100,f/30),String(Math.round(f)),"RPM","fan","Fan")}</div>`:t!=null?`<div>${ringSVG(t,temp(t),"CPU","temp","Temp")}</div>`:""):""}</div>${on("graph")?dashStack(m,tile):""}</div>`}},
 bars:{name:"Minimal bars",modern:1,widget:1,fit:1,sizes:[[3,2],[2,2],[2,3],[4,2],[3,3],[4,3]],items:[["cpu","CPU"],["mem","Memory"],["gpu","GPU"],["disk","Fullest disk"]],
  draw:(m,on)=>{const gl=gpuLoad(m),g=gl==null?null:{value:gl},d=(m.disks||[]).filter(x=>x.total).map(x=>100*(x.total-x.free)/x.total);
   const row=(l,v,txt,c)=>`<div class="mbar"><div class="row between"><span>${l}</span><span class="num">${txt}</span></div><div class="mtrack"><i style="width:${Math.max(0,Math.min(100,v)).toFixed(1)}%;background:linear-gradient(90deg,${c[0]},${c[1]})"></i></div></div>`;
   return `<div class="mbars">${(on("cpu")?row("CPU",m.cpu,pct(m.cpu),RINGC.cpu):"")+(on("mem")?row("RAM",memPct(m),`${bytes(m.memUsed)} / ${bytes(m.memTotal)}`,RINGC.mem):"")+(on("gpu")&&g?row("GPU",g.value,pct(g.value),RINGC.gpu):"")+(on("disk")&&d.length?row("Disk",Math.max(...d),pct(Math.max(...d)),RINGC.disk):"")}</div>`}},
 coreGrid:{name:"CPU core grid",modern:1,widget:1,fit:1,sizes:[[3,2],[2,2],[3,3],[4,2],[4,3],[6,2],[6,3]],draw:(m,on,t)=>{const c=m.cores||[];if(!c.length)return '<p class="xs muted">No per-core readings.</p>';
   // as many columns as keep the cells closest to square in this tile's shape, with few empty cells
   const W=((t&&t.w)||3)*(CELL+GAP)-GAP-24,H=((t&&t.h)||2)*(CELL+GAP)-GAP-20;let cols=1,best=1e9;for(let k=1;k<=c.length;k++){const r=Math.ceil(c.length/k),sc=Math.abs(Math.log((W/k)/(H/r)))+(r*k-c.length)/c.length;if(sc<best){best=sc;cols=k}}
   return `<div class="cgrid" style="grid-template-columns:repeat(${cols},1fr)">${c.map((v,i)=>`<div title="Core ${i}: ${pct(v)}" style="--v:${Math.max(4,v).toFixed(0)}%"><span>${Math.round(v)}</span></div>`).join("")}</div>`}},
 cpuRing:{name:"CPU ring",modern:1,widget:1,fit:1,sizes:[[2,2],[1,1],[3,3],[4,4]],draw:m=>`<div class="center">${ringSVG(m.cpu,pct(m.cpu),cpuTemp(m)!=null?temp(cpuTemp(m)):"","cpu","CPU")}</div>`},
 memRing:{name:"Memory ring",modern:1,widget:1,fit:1,sizes:[[2,2],[1,1],[3,3],[4,4]],draw:m=>`<div class="center">${ringSVG(memPct(m),pct(memPct(m)),bytes(m.memUsed)+" / "+bytes(m.memTotal),"mem","RAM")}</div>`},
 fanRing:{name:"Fan",modern:1,widget:1,fit:1,sizes:[[2,2],[1,1],[2,1],[3,1],[3,2],[3,3]],draw:function(m){const f=fanMain(m);if(needDriver(m))return noDriver();const t=arguments[2]||{w:2,h:2};return `<div class="fanw${t.w>t.h?" row":""}"><span class="fanico">${fanSVG(f,"100%",true)}</span><span class="fanv"><b class="num">${f>0?Math.round(f):"–"}</b><span class="muted">RPM</span></span></div>`}},
 cpuGauge:{name:"CPU gauge",widget:1,fit:1,sizes:[[1,1],[2,1],[2,2],[3,3]],draw:m=>gauge(m.cpu,"CPU")},
 memGauge:{name:"Memory gauge",widget:1,fit:1,sizes:[[1,1],[2,1],[2,2],[3,3]],draw:m=>gauge(memPct(m),"Memory")},
 // 0.9.2: the sensors that count can be chosen in the tile menu (a loose probe can read 100 °C)
 hottest:{name:"Hottest sensor",widget:1,fit:1,sizes:[[1,1],[2,1],[3,1],[2,2]],items:m=>sensorsOf(m,"temp").map(s=>[s.hw+"|"+s.name,tempName(S.node,s.name)+" · "+s.hw+(s.value>0?" ("+temp(s.value)+")":"")]),
  draw:(m,on)=>{const t=sensorsOf(m,"temp").filter(s=>on(s.hw+"|"+s.name)&&s.value>0&&s.value<150).sort((a,b)=>b.value-a.value)[0];return t?`<div class="center fitbox xl"><span class="fitv ${t.value>85?"crit":t.value>70?"warn":""}">${temp(t.value)}</span><span class="fitl muted" title="${esc(t.name+" · "+t.hw)}">${esc(tempName(S.node,t.name))}</span></div>`:'<p class="xs muted">No sensors shown. Choose them in the tile menu.</p>'}},
 // 0.9.2: Wake-on-LAN for one chosen device (a Cluster Node or another device), asked to confirm first
 // a PC button (moon while off, glowing yellow while waking, sun once awake); unconfigured until a device is picked; the title is that device
 wakeBtn:{name:"Wake on LAN",widget:1,fit:1,noScale:1,sizes:[[2,1],[1,1],[3,1],[2,2]],single:true,items:()=>wakeTargets().map(d=>[d.id,d.name]),
  title:t=>{const d=t.pick&&wakeTargets().find(x=>x.id===t.pick);return d?d.name:"Action Tunnel - WoL"},draw:(m,on,t)=>wakeTileHTML(t)},
 sensor:{name:"Single sensor",widget:1,fit:1,sizes:[[1,1],[2,1],[3,1],[2,2]],items:m=>(m.sensors||[]).map(s=>[s.hw+"|"+s.name+"|"+s.kind,s.name+" · "+s.hw]),single:true,
  draw:(m,on,t)=>{const s=(m.sensors||[]).find(s=>t.pick===s.hw+"|"+s.name+"|"+s.kind);if(!s)return '<p class="xs muted">Choose a sensor from the tile menu.</p>';
   const v=s.kind==="temp"?temp(s.value):s.kind==="fan"?Math.round(s.value)+" rpm":s.kind==="load"?pct(s.value):s.value.toFixed(2);return `<div class="center fitbox xl"><span class="fitv">${v}</span><span class="fitl muted" title="${esc(s.name+" · "+s.hw)}">${esc(s.name)}</span></div>`}},
 speed:{name:"Network speed",widget:1,fit:1,sizes:[[2,1],[1,1],[3,1],[4,1],[2,2],[3,2]],draw:(m,on,t)=>`<div class="center fitbox spd${t&&t.w>=t.h*3?" row":""}"><span class="fitv" title="In">↓ ${fmtRate(m.rx)}</span><span class="fitv" title="Out">↑ ${fmtRate(m.tx)}</span></div>`},
 uptime:{name:"Up for",widget:1,fit:1,sizes:[[2,1],[1,1],[3,1],[2,2]],draw:(m,on,t)=>`<div class="center fitbox xl"><span class="fitv">${dur(m.uptime)}</span><span class="fitl muted">${t&&t.w<2?"up":"since the last start"}</span></div>`},
 clock:{name:"Clock",widget:1,fit:1,sizes:[[2,1],[1,1],[3,1],[4,1],[2,2],[3,2],[4,2]],draw:(m,on,t)=>{const d=new Date(),w=(t&&t.w)||2,h=(t&&t.h)||1;
  // the date shortens to fit: "Tue 9" on one square, "Tue, 9 Dec" on two, the full date from three
  const df=w<2?{weekday:"short",day:"numeric"}:w<3&&h<2?{weekday:"short",day:"numeric",month:"short"}:{weekday:"long",day:"numeric",month:"long"};
  return `<div class="center fitbox xl clk"><span class="fitv">${d.toLocaleTimeString([],Object.assign({hour:"2-digit",minute:"2-digit"},hc()))}</span><span class="fitl muted">${d.toLocaleDateString([],df)}</span></div>`}},
 procs:{name:"Top processes",widget:1,sizes:[[3,3],[2,3],[3,2],[4,3],[3,4],[4,4]],items:[["cpu","CPU"],["mem","Memory"]],perm:"procs.view",
  draw:(m,on)=>{const l=(MG.procs||[]).slice().sort((a,b)=>(b.cpu||0)-(a.cpu||0)).slice(0,8);return l.map(p=>`<div class="li small nuli"><span class="ell" title="${esc(p.name)}">${esc(p.name)}</span><span class="row nowrap" style="gap:8px">${on("cpu")?`<span class="num">${(p.cpu||0).toFixed(1)}%</span>`:""}${on("mem")?`<span class="muted">${bytes(p.mem)}</span>`:""}</span></div>`).join("")||'<p class="xs muted">Loading…</p>'}},
 history:{name:"History chart",widget:1,fit:1,sizes:[[4,2],[3,2],[5,2],[6,2],[4,3],[6,3],[8,3]],items:[["cpu","CPU"],["mem","Memory"],["temp","Hottest sensor"],["rx","Network in"]],single:true,perm:"metrics.history",
  draw:(m,on,t)=>{const k=t.pick||"cpu",f={cpu:pct,mem:pct,temp,rx:fmtRate}[k];return MG.hist?`<p class="xs muted">${{cpu:"CPU",mem:"Memory",temp:"Hottest sensor",rx:"Network in"}[k]} · last 24 h</p>`+lineChart(MG.hist.points,k,f,k==="cpu"||k==="mem"?100:0):'<p class="xs muted">Loading…</p>'}},
 actions:{name:"Quick actions",widget:1,fit:1,sizes:[[2,1],[1,2],[3,1],[2,2]],draw:()=>{const id=S.node;return `<div class="qact">${can("power.sleep",id)?`<button class="btn sm" data-act="sleep" data-arg="${esc(id)}">Sleep</button>`:""}${can("power.lock",id)?`<button class="btn sm" data-act="power" data-arg="${esc(id)}">Power…</button>`:""}</div>`}},
 note:{name:"Note",widget:1,sizes:[[2,2],[1,1],[2,1],[3,1],[3,2],[3,3],[4,2]],draw:(m,on,t)=>`<p class="small" style="white-space:pre-wrap">${esc(t.text||"Use the tile menu to write a note.")}</p>`},
 // 0.7.7: the busiest apps, measured on the device only while one of these tiles is shown
 topCpu:{name:"Top CPU apps",modern:1,widget:1,sizes:[[3,2],[2,2],[2,3],[3,3],[4,2],[4,3]],perm:"procs.view",draw:(m,sh,t)=>topHead(t,"Top CPU")+topRows("cpu",MG.top)},
 topGpu:{name:"Top GPU apps",modern:1,widget:1,sizes:[[3,2],[2,2],[2,3],[3,3],[4,2],[4,3]],perm:"procs.view",draw:(m,sh,t)=>topHead(t,"Top GPU")+topRows("gpu",MG.top)},
 topNet:{name:"Top network apps",modern:1,widget:1,sizes:[[3,2],[4,2],[3,3],[4,3]],perm:"procs.view",draw:(m,sh,t)=>topHead(t,"Top Network")+topRows("net",MG.top)},
 topDisk:{name:"Top disk apps",modern:1,widget:1,sizes:[[3,2],[2,2],[2,3],[3,3],[4,2],[4,3]],perm:"procs.view",draw:(m,sh,t)=>topHead(t,"Top Disk")+topRows("disk",MG.top)},
 todo:{name:"To-do list",modern:1,widget:1,sizes:[[2,2],[2,3],[2,4],[3,2],[3,3],[4,3],[4,4]],draw:(m,on,t)=>todoHTML(t)},
 pcName:{name:"PC name",modern:1,widget:1,fit:1,noScale:1,sizes:[[3,2],[2,1],[3,1],[4,1],[2,2],[4,2],[5,2],[3,3],[4,3]],
  draw:(m,on,t)=>{const nm=(m&&m.name)||(nodeById(S.node)||{}).name||"My PC";const fs=t&&+t.fontSize>0?Math.max(10,Math.min(200,Math.round(+t.fontSize))):0;
   return `<div class="center fitbox pcname"><span class="pcnv"${fs?` style="font-size:${fs}px"`:""} title="${esc(nm)}">${esc(nm)}</span></div>`}},
 // ---- phone tiles (0.6.9): what the Android app reports, shown when a phone is picked ----
 pbattery:{name:"Battery",phone:1,noScale:1,sizes:[[2,2],[2,1],[3,1],[3,2]],items:[["bar","Charge bar"],["temp","Temperature"],["health","Health"],["volt","Voltage"]],
  draw:(m,on,t)=>{const b=m.battery||{};if(!(b.percent>=0))return '<p class="xs muted">No battery reading.</p>';if(low(t))return lowRow(esc(b.percent)+"%",b.percent,b.charging?"charging":"on battery",b.percent<15&&!b.charging?"crit":"");return `<div class="row between"><span class="big ${b.percent<15&&!b.charging?"crit":""}">${esc(b.percent)}%</span><span class="small ${b.charging?"good":"muted"}">${b.charging?svg("bolt",14)+" charging"+(b.plug?" · "+esc(b.plug):""):"on battery"}</span></div>
   ${on("bar")?barHTML(b.percent,100,101):""}<dl class="kv">${on("temp")&&b.temp?`<dt>Temperature</dt><dd>${temp(b.temp)}</dd>`:""}${on("health")?`<dt>Health</dt><dd>${esc(cap(b.health||"unknown"))}</dd>`:""}${on("volt")&&b.voltage?`<dt>Voltage</dt><dd>${b.voltage.toFixed(2)} V</dd>`:""}</dl>`}},
 pstorage:{name:"Storage",phone:1,noScale:1,sizes:[[2,2],[2,1],[3,1],[3,2]],draw:(m,on,t)=>{const st=m.storage||{};if(!st.total)return '<p class="xs muted">No storage reading.</p>';const u=100*(st.total-st.free)/st.total;if(low(t))return lowRow(pct(u),u,bytes(st.free)+" free");
  return `<div class="row between"><span class="big">${pct(u)}</span><span class="xs muted">used</span></div>${barHTML(u)}<p class="xs muted">${bytes(st.total-st.free)} of ${bytes(st.total)} · ${bytes(st.free)} free</p>`}},
 pmemory:{name:"Phone memory",phone:1,noScale:1,sizes:[[2,2],[2,1],[3,1],[3,2]],draw:(m,on,t)=>{const me=m.memory||{};if(!me.total)return '<p class="xs muted">No memory reading.</p>';const u=100*(me.total-me.available)/me.total;if(low(t))return lowRow(pct(u),u,me.low?"low":bytes(me.available)+" free",me.low?"warn":"");
  return `<div class="row between"><span class="big">${pct(u)}</span>${me.low?'<span class="pill warn">Low</span>':""}</div>${barHTML(u)}<p class="xs muted">${bytes(me.total-me.available)} of ${bytes(me.total)}</p>`}},
 pnetwork:{name:"Phone network",phone:1,noScale:1,sizes:[[3,2],[2,3],[3,3]],items:[["type","Connection"],["wifi","Wi-Fi signal and speed"],["rate","Traffic"],["app","Used by Action Tunnel"]],
  draw:(m,on)=>{const n=m.network||{};return `${on("type")?`<div class="li"><b>${esc(n.type||"—")}</b><span class="small">${n.metered?'<span class="warn">metered</span>':""}${n.validated===false?' <span class="crit">no internet</span>':""}${n.vpn?" · VPN":""}</span></div>`:""}
   <dl class="kv">${on("wifi")?wifiKV(n):""}${on("rate")&&n.rx!=null?`<dt>Traffic</dt><dd>↓ ${fmtRate(n.rx)} ↑ ${fmtRate(n.tx)}</dd>`:""}${on("app")?`<dt>Action Tunnel</dt><dd>↓ ${bytes(n.appRx)} ↑ ${bytes(n.appTx)}</dd>`:""}</dl>`}},
 psite:{name:"Connection to the cluster",phone:1,noScale:1,sizes:[[3,2],[2,2]],draw:(m,on,t)=>{const si=m.site||{};const p={LAN:"Home network",relay:"Through the Cluster Master"}[si.path]||si.path||"—";
  return `<dl class="kv${low(t)?" kvrow":""}"><dt>Path</dt><dd>${esc(p)}</dd>${si.via?`<dt>Via</dt><dd>${esc(si.via)}</dd>`:""}<dt>VPN</dt><dd>${esc(cap(si.vpn||"off"))}</dd>${PH.dev&&PH.dev.ip?`<dt>Address</dt><dd>${esc(PH.dev.ip)}</dd>`:""}</dl>`}},
 ppower:{name:"Power and heat",phone:1,noScale:1,sizes:[[2,2],[3,1],[3,2]],draw:(m,on,t)=>`<dl class="kv${low(t)?" kvrow":""}"><dt>Battery saver</dt><dd>${m.powerSave?'<span class="warn">On</span>':"Off"}</dd><dt>Heat</dt><dd class="${/severe|critical|shutdown/.test(m.thermal)?"crit":/moderate/.test(m.thermal)?"warn":""}">${esc(cap(m.thermal||"?"))}</dd><dt>Screen</dt><dd>${m.screenOn===false?"Off":"On"}</dd></dl>`},
 pdevice:{name:"Phone",phone:1,noScale:1,sizes:[[3,2],[2,2]],draw:(m,on,t)=>`<dl class="kv${low(t)?" kvrow":""}"><dt>Model</dt><dd>${esc(m.model||"")}</dd><dt>Android</dt><dd>${esc(m.android||"")}${m.sdk?" (API "+esc(m.sdk)+")":""}</dd><dt>App</dt><dd>${esc(m.app||"")}</dd><dt>Up for</dt><dd>${dur(m.uptime||0)}</dd>${m.cores?`<dt>Cores</dt><dd>${esc(m.cores)}</dd>`:""}</dl>`},
 pbatGauge:{name:"Battery gauge",phone:1,widget:1,fit:1,sizes:[[1,1],[2,1],[2,2],[3,3]],draw:m=>gauge((m.battery||{}).percent,"Battery")},
 pstoreGauge:{name:"Storage gauge",phone:1,widget:1,fit:1,sizes:[[1,1],[2,1],[2,2],[3,3]],draw:m=>{const st=m.storage||{};return gauge(st.total?100*(st.total-st.free)/st.total:0,"Storage")}},
 pclock:{name:"Clock",phone:1,widget:1,fit:1,sizes:[[2,1],[1,1],[3,1],[4,1],[2,2],[3,2],[4,2]],draw:(m,on,t)=>TILES.clock.draw(m,on,t)},
 pnote:{name:"Note",phone:1,widget:1,sizes:[[2,2],[1,1],[2,1],[3,1],[3,2],[3,3],[4,2]],draw:(m,on,t)=>TILES.note.draw(m,on,t)},
};

// ---- Fancy (unique gamer-instrument aesthetics per tile) ----
const FANCY_CSS=`
.tile.fancy{--ft-acc:#22d3ee;--ft-acc2:#a855f7;--ft-good:#34d399;--ft-warn:#f59e0b;--ft-crit:#ff4757;--ft-lime:#a3e635;--ft-hot:#ff6b35;position:relative;overflow:hidden}
html.light .tile.fancy{--ft-acc:#0284c7;--ft-acc2:#7c3aed;--ft-good:#059669;--ft-warn:#d97706;--ft-crit:#dc2626;--ft-lime:#65a30d;--ft-hot:#ea580c}
.tile.fancy>.th,.tile.fancy>.tb2{position:relative;z-index:1}
.tile.fancy>.th h3{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:11px;font-weight:700;letter-spacing:.12em;text-transform:uppercase;color:var(--ft-title,var(--ft-acc))}
.tile.fancy>.tb2{gap:7px}

/* A: Tactical HUD (CPU, Cockpit Dash) — chamfered cyan corner brackets */
.tile.fancy.ft-hud{--ft-title:var(--ft-acc);border-color:color-mix(in srgb,var(--ft-acc) 40%,var(--line));background:linear-gradient(180deg,color-mix(in srgb,var(--ft-acc) 8%,var(--surface)),color-mix(in srgb,var(--bg) 90%,var(--surface)));box-shadow:inset 0 1px 0 color-mix(in srgb,var(--ft-acc) 22%,transparent);clip-path:polygon(0 0,calc(100% - 14px) 0,100% 14px,100% 100%,14px 100%,0 calc(100% - 14px))}
.tile.fancy.ft-hud::before{content:"";position:absolute;inset:0;pointer-events:none;z-index:0;background:linear-gradient(var(--ft-acc),var(--ft-acc)) top left/12px 2px no-repeat,linear-gradient(var(--ft-acc),var(--ft-acc)) top left/2px 12px no-repeat,linear-gradient(var(--ft-acc),var(--ft-acc)) bottom right/12px 2px no-repeat,linear-gradient(var(--ft-acc),var(--ft-acc)) bottom right/2px 12px no-repeat;opacity:.82}

/* B: Neon RGB Glass (GPU, Memory, RGB Bars, Speed) — violet/cyan ambient glow */
.tile.fancy.ft-neon{--ft-title:#d8b4fe;border-radius:16px;border-color:color-mix(in srgb,var(--ft-acc2) 38%,var(--line));background:radial-gradient(ellipse 90% 65% at 15% 0%,color-mix(in srgb,var(--ft-acc2) 20%,transparent),transparent 65%),radial-gradient(ellipse 80% 65% at 95% 100%,color-mix(in srgb,var(--ft-acc) 16%,transparent),transparent 65%),var(--surface);box-shadow:inset 0 1px 0 rgba(255,255,255,.09),0 6px 24px color-mix(in srgb,var(--ft-acc2) 14%,transparent)}
html.light .tile.fancy.ft-neon{--ft-title:#6d28d9}

/* C: Carbon Sim-Rig (Fans, System Spec Plate) — matte diagonal weave + racing red top rule */
.tile.fancy.ft-carbon{--ft-title:var(--text);border-radius:6px;border-top:2px solid var(--ft-crit);background-image:repeating-linear-gradient(-45deg,rgba(255,255,255,.028) 0 2px,transparent 2px 8px),linear-gradient(180deg,color-mix(in srgb,var(--raised) 85%,var(--surface)),color-mix(in srgb,var(--bg) 92%,var(--surface)))}

/* D: Thermal Infrared (Temperatures) — warm ember radar */
.tile.fancy.ft-thermal{--ft-title:var(--ft-hot);border-radius:10px;border-color:color-mix(in srgb,var(--ft-hot) 38%,var(--line));background:radial-gradient(ellipse 90% 55% at 50% 0%,color-mix(in srgb,var(--ft-hot) 16%,transparent),transparent 70%),var(--surface);box-shadow:inset 0 2px 0 color-mix(in srgb,var(--ft-hot) 45%,transparent)}

/* E: Signal Uplink (Network) — cyber-emerald radar */
.tile.fancy.ft-uplink{--ft-title:var(--ft-good);border-radius:10px;border-color:color-mix(in srgb,var(--ft-good) 35%,var(--line));background:linear-gradient(180deg,color-mix(in srgb,var(--ft-good) 7%,var(--surface)),var(--surface) 45%);box-shadow:inset 0 1px 0 color-mix(in srgb,var(--ft-good) 24%,transparent)}

/* F: Industrial Rack / Rail (Disks, Power) — cyber-amber chassis */
.tile.fancy.ft-amber{--ft-title:var(--ft-warn);border-radius:8px;border-left:3px solid var(--ft-warn);border-color:color-mix(in srgb,var(--ft-warn) 34%,var(--line));border-left-color:var(--ft-warn);background:linear-gradient(90deg,color-mix(in srgb,var(--ft-warn) 7%,var(--surface)),var(--surface) 40%)}

/* G: Mechanical Shift-Light Matrix (Core Grid, Top Processes) — crisp lime/red dark board */
.tile.fancy.ft-matrix{--ft-title:var(--ft-lime);border-radius:8px;border-color:color-mix(in srgb,var(--ft-lime) 28%,var(--line));background:radial-gradient(rgba(255,255,255,.045) 1px,transparent 1px) 0 0/12px 12px,var(--surface)}

/* Shared inner primitives */
.fhero{font-size:28px;font-weight:700;line-height:1;letter-spacing:-.02em;font-variant-numeric:tabular-nums}
.fbadge{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:10.5px;font-weight:700;padding:2px 6px;border-radius:4px;font-variant-numeric:tabular-nums;border:1px solid transparent;white-space:nowrap}
.fseg{display:grid;grid-template-columns:repeat(20,1fr);gap:2px;height:8px}
.fseg i{display:block;border-radius:1px;background:color-mix(in srgb,var(--line) 75%,transparent)}
.fgradbar{height:8px;border-radius:999px;background:color-mix(in srgb,var(--line) 65%,transparent);overflow:hidden}
.fgradbar i{display:block;height:100%;border-radius:999px;transition:width .25s ease}
.fspark{width:100%;height:42px;display:block}
.fspark.sgrow{flex:1;min-height:42px;height:auto}
.fsub{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:10.5px;color:var(--muted);letter-spacing:.04em;font-variant-numeric:tabular-nums}
.fgrid2{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px}
.fdiv{border-top:1px solid color-mix(in srgb,var(--line) 70%,transparent);padding-top:6px}
.fcore{display:grid;gap:4px;height:100%;min-height:60px;align-content:stretch}
.fcell{position:relative;overflow:hidden;border-radius:5px;border:1px solid color-mix(in srgb,var(--line) 80%,transparent);background:color-mix(in srgb,var(--bg) 68%,transparent);display:grid;place-items:center;min-height:24px;box-shadow:inset 0 -2px 0 rgba(0,0,0,.35)}
.fcell i{position:absolute;left:0;right:0;bottom:0;opacity:.38;transition:height .25s ease}
.fcell span{position:relative;font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:10.5px;font-weight:700;font-variant-numeric:tabular-nums}
.fring{display:flex;align-items:center;justify-content:center;flex:1;min-height:0}
.fring svg{width:100%;height:100%;max-width:130px;max-height:130px}
.ffan{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:4px;flex:1;min-height:0;position:relative}
.ftach{position:relative;width:82px;height:82px;display:grid;place-items:center}
.ftach-ring{position:absolute;inset:0;width:100%;height:100%}
.ftach .fanspin{width:62%;height:62%;transform-origin:50% 50%}
.fbar-row{display:flex;flex-direction:column;gap:3px}
.fbar-hd{display:flex;justify-content:space-between;align-items:baseline;font-size:11.5px;gap:6px}
.fbar-hd b{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;letter-spacing:.05em;text-transform:uppercase;font-size:10.5px}
.ftherm-row{display:grid;grid-template-columns:minmax(0,1fr) 56px 44px;align-items:center;gap:6px;font-size:11.5px}
.ftherm-bar{height:5px;border-radius:999px;background:color-mix(in srgb,var(--line) 65%,transparent);overflow:hidden}
.ftherm-bar i{display:block;height:100%;border-radius:999px;background:linear-gradient(90deg,#f59e0b,#ff4757)}
.fproc-row{position:relative;overflow:hidden;display:flex;align-items:center;justify-content:space-between;gap:8px;padding:3px 6px;border-radius:5px;background:color-mix(in srgb,var(--bg) 45%,transparent);font-size:11.5px}
.fproc-row>i{position:absolute;left:0;top:0;bottom:0;opacity:.18;pointer-events:none}
.fproc-row>*:not(i){position:relative}
.fproc-idx{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:10px;color:var(--muted);width:16px;flex:none}
.mcat{grid-column:1/-1;font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:11px;font-weight:700;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);padding:10px 0 4px;border-bottom:1px solid var(--line);margin-bottom:2px;display:flex;align-items:center;gap:8px}
.mcat:first-child{padding-top:2px}
.mcat.fancy-cat{color:#d8b4fe;border-bottom-color:color-mix(in srgb,#a855f7 45%,var(--line))}
html.light .mcat.fancy-cat{color:#6d28d9}
`;
function fancyEnsureCss(){if(!document.getElementById("fmon-css")){const st=document.createElement("style");st.id="fmon-css";st.textContent=FANCY_CSS;document.head.appendChild(st)}}
const fTone=(v,w=70,c=85)=>v>=c?"var(--ft-crit)":v>=w?"var(--ft-warn)":"var(--ft-acc)";
const fLimeTone=(v,w=70,c=90)=>v>=c?"var(--ft-crit)":v>=w?"var(--ft-warn)":"var(--ft-lime)";
const fHeatTone=(t)=>t>=85?"var(--ft-crit)":t>=70?"var(--ft-hot)":t>=55?"var(--ft-warn)":"var(--ft-good)";
const fSegBar=(v,w=70,c=85)=>{const lit=Math.round(Math.max(0,Math.min(100,v||0))/100*20);let h='<div class="fseg">';for(let i=0;i<20;i++){let col="";if(i<lit)col=i>=Math.round(c/5)?"var(--ft-crit)":i>=Math.round(w/5)?"var(--ft-warn)":"var(--ft-acc)";h+=`<i${col?` style="background:${col};box-shadow:0 0 6px color-mix(in srgb,${col} 45%,transparent)"`:""}></i>`}return h+"</div>"};
const fGradBar=(v,c1,c2)=>`<div class="fgradbar"><i style="width:${Math.max(0,Math.min(100,v||0)).toFixed(1)}%;background:linear-gradient(90deg,${c1},${c2});box-shadow:0 0 10px color-mix(in srgb,${c2} 45%,transparent)"></i></div>`;
const fSpark=(vals,max,col,cls="fspark")=>{const arr=(vals&&vals.length>1?vals:[0,0]),W=240,H=44;const pts=arr.map((v,i)=>`${(i/(arr.length-1)*W).toFixed(1)},${(H-Math.max(0,Math.min(1,(v||0)/(max||100)))*(H-6)-3).toFixed(1)}`).join(" ");const gid="fs"+(++_gid);
 return `<svg viewBox="0 0 ${W} ${H}" class="${cls}" preserveAspectRatio="none"><defs><linearGradient id="${gid}" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="${col}" stop-opacity=".42"/><stop offset="100%" stop-color="${col}" stop-opacity=".02"/></linearGradient></defs><polygon points="0,${H} ${pts} ${W},${H}" fill="url(#${gid})"/><polyline points="${pts}" fill="none" stroke="${col}" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/></svg>`};
const fRing=(v,valTxt,sub,c1,c2)=>{const p=Math.max(0,Math.min(100,v||0)),r=41,circ=2*Math.PI*r,dash=p/100*circ,gid="fr"+(++_gid);
 return `<div class="fring"><svg viewBox="0 0 100 100"><defs><linearGradient id="${gid}" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="${c1}"/><stop offset="100%" stop-color="${c2||c1}"/></linearGradient></defs><circle cx="50" cy="50" r="${r}" fill="none" stroke="color-mix(in srgb,var(--line) 70%,transparent)" stroke-width="8"/><circle cx="50" cy="50" r="${r}" fill="none" stroke="url(#${gid})" stroke-width="8" stroke-linecap="round" stroke-dasharray="${dash.toFixed(1)} ${circ.toFixed(1)}" transform="rotate(-90 50 50)"/><text x="50" y="${sub?50:55}" text-anchor="middle" fill="currentColor" font-size="20" font-weight="700">${esc(valTxt)}</text>${sub?`<text x="50" y="66" text-anchor="middle" fill="var(--muted)" font-size="9.5" font-weight="600">${esc(sub)}</text>`:""}</svg></div>`};
const fBadge=(txt,col)=>`<span class="fbadge" style="color:${col};border-color:color-mix(in srgb,${col} 35%,transparent);background:color-mix(in srgb,${col} 12%,transparent)">${esc(txt)}</span>`;
const baseType=k=>String(k||"").replace(/^fancy_/,"");
Object.assign(TILES,{
 // Tactical HUD — chamfered cyan brackets + segmented LED bar
 fancy_cpu:{name:"CPU",fancy:"ft-hud",styleLabel:"Tactical HUD",base:"cpu",sizes:[[3,2],[2,2],[2,3],[3,3],[4,2],[4,3]],items:TILES.cpu.items,
  draw:(m,on,t)=>{const ct=cpuTemp(m),col=fTone(m.cpu,70,88);return `<div class="row between" style="align-items:baseline"><span class="fhero" style="color:${col}">${pct(m.cpu)}</span>${on("temp")&&ct!=null?fBadge(temp(ct),fHeatTone(ct)):""}</div>${on("spark")?fSpark(m.cpuHist,100,col,t&&t.h>=3?"fspark sgrow":"fspark"):""}${fSegBar(m.cpu,70,88)}${on("model")?`<span class="fsub ell">${esc(m.cpuName||"")} · ${m.threads}T</span>`:""}${on("cores")&&(m.cores||[]).length?`<div class="cores">${m.cores.map((c,i)=>`<div title="Core ${i}: ${pct(c)}">${barHTML(c)}</div>`).join("")}</div>`:""}`}},
 // Neon RGB Glass — violet/cyan boost module
 fancy_gpu:{name:"GPU",fancy:"ft-neon",styleLabel:"Neon RGB",base:"gpu",sizes:[[3,2],[2,2],[2,3],[3,3],[4,2]],items:TILES.gpu.items,
  draw:(m,on)=>{const all=gpuOf(m);if(!all.length)return '<p class="xs muted">No GPU sensors.</p>';const ct=gpuTemp(m),cl=gpuLoad(m),extra=all.filter(s=>on(s.kind+"|"+s.name)&&!(/^gpu core$/i.test(s.name)&&(s.kind==="load"||s.kind==="temp"))).slice(0,3);
   return `<span class="fsub ell">${esc(all[0].hw)}</span><div class="fgrid2"><div><div class="fsub">CORE LOAD</div><div class="fhero" style="color:${cl>=90?"var(--ft-crit)":"var(--ft-acc2)"}">${cl!=null?pct(cl):"–"}</div></div><div style="text-align:right"><div class="fsub">TEMP</div><div class="fhero" style="color:${ct!=null?fHeatTone(ct):"var(--muted)"}">${ct!=null?temp(ct):"–"}</div></div></div>${cl!=null?fGradBar(cl,"var(--ft-acc2)","var(--ft-acc)"):""}${extra.length?`<div class="fdiv col" style="gap:3px">${extra.map(s=>`<div class="li small"><span class="ell fsub">${esc(s.name)}</span><span class="num">${sensorVal(s)}</span></div>`).join("")}</div>`:""}`}},
 // Neon RGB Glass — glowing dual-stop radial ring
 fancy_mem:{name:"Memory",fancy:"ft-neon",styleLabel:"Neon Ring",base:"mem",sizes:[[2,2],[2,1],[3,1],[3,2],[2,3],[3,3]],items:TILES.mem.items,
  draw:(m,on,t)=>{const p=memPct(m),x=m.mem||{},c1=p>=88?"var(--ft-crit)":"var(--ft-acc2)",c2=p>=88?"var(--ft-warn)":"var(--ft-acc)";if(low(t))return `<div class="col" style="gap:4px"><div class="row between"><span class="fhero" style="font-size:22px;color:${c2}">${pct(p)}</span><span class="fsub">${bytes(m.memUsed)} / ${bytes(m.memTotal)}</span></div>${fGradBar(p,c1,c2)}</div>`;
   return `${fRing(p,pct(p),bytes(m.memUsed),c1,c2)}<div class="row between fsub"><span>${bytes(m.memTotal)} TOT</span>${on("avail")?`<span>${bytes(x.available)} FREE</span>`:""}</div>${on("bar")?fGradBar(p,c1,c2):""}${on("swap")&&x.swapTotal?`<div class="li fsub"><span>SWAP</span><span class="num">${bytes(x.swapUsed)} / ${bytes(x.swapTotal)}</span></div>`:""}`}},
 // Thermal Infrared — heat-vision gradient bars
 fancy_temps:{name:"Temperatures",fancy:"ft-thermal",styleLabel:"Infrared",base:"temps",sizes:TILES.temps.sizes,items:TILES.temps.items,
  draw:(m,on)=>{if(needDriver(m))return noDriver();const l=sensorsOf(m,"temp").filter(s=>on(s.hw+"|"+s.name)&&s.value>0&&s.value<150);if(!l.length)return '<p class="xs muted">No sensors shown.</p>';
   const g={};l.forEach(s=>{(g[tempGroup(s)]=g[tempGroup(s)]||[]).push(s)});
   return ["CPU","GPU","Disks","Motherboard","Other"].filter(k=>g[k]).map(k=>{const mx=Math.max(...g[k].map(s=>s.value));
    return `<details class="fold" data-fold="temps.${k}" ${(S.prefs.collapsed||{})["temps."+k]?"":"open"}><summary><span class="lbl fsub" style="color:var(--text);font-weight:700">${k.toUpperCase()}</span>${fBadge(temp(mx),fHeatTone(mx))}<span class="chev">${svg("chev",14)}</span></summary><div class="col" style="gap:4px;margin-top:4px">${g[k].map(s=>`<div class="ftherm-row"><span class="ell small" title="${esc(s.name+" · "+s.hw)}">${esc(tempName(S.node,s.name))}</span><span class="ftherm-bar"><i style="width:${Math.max(5,Math.min(100,s.value)).toFixed(0)}%"></i></span><span class="num small" style="text-align:right;color:${fHeatTone(s.value)}">${temp(s.value)}</span></div>`).join("")}</div></details>`}).join("")}},
 // Carbon Sim-Rig — tachometer PWM rotor
 fancy_fans:{name:"Fans",fancy:"ft-carbon",styleLabel:"Carbon Tach",base:"fans",sizes:[[2,2],[2,1],[3,1],[2,3],[3,2],[3,3]],items:TILES.fans.items,
  draw:(m,on)=>{if(needDriver(m))return noDriver();const list=sensorsOf(m,"fan").filter(s=>on(s.hw+"|"+s.name));if(!list.length)return '<p class="xs muted">No fans reported.</p>';const f=list[0].value||0,mode=f>=2200?"MAX RPM":f>=1500?"PERF":f>=900?"BALANCED":"SILENT",mcol=f>=2200?"var(--ft-crit)":f>=1500?"var(--ft-warn)":"var(--ft-lime)";
   return `<div class="ffan"><div class="ftach"><svg viewBox="0 0 100 100" class="ftach-ring"><circle cx="50" cy="50" r="46" fill="none" stroke="color-mix(in srgb,var(--line) 80%,transparent)" stroke-width="4" stroke-dasharray="6 4"/><circle cx="50" cy="50" r="46" fill="none" stroke="${mcol}" stroke-width="4" pathLength="100" stroke-dasharray="${Math.min(100,Math.round(f/30))} 200" transform="rotate(-90 50 50)"/></svg>${fanSVG(f,"62%",true)}</div><div class="row" style="gap:6px;align-items:baseline"><span class="fhero" style="font-size:21px">${f>0?Math.round(f):"–"}</span><span class="fsub">RPM</span>${fBadge(mode,mcol)}</div></div>${list.slice(1,4).map(s=>`<div class="li fsub"><span class="ell">${esc(fanName(S.node,s.name))}</span><span class="num">${Math.round(s.value)} RPM</span></div>`).join("")}`}},
 // Industrial Amber — NVMe cartridge bays
 fancy_disks:{name:"Disks",fancy:"ft-amber",styleLabel:"NVMe Bays",base:"disks",sizes:TILES.disks.sizes,items:TILES.disks.items,
  draw:(m,on)=>{const vols=(m.disks||[]).filter(d=>on("d:"+d.name)),phys=(m.physDisks||[]).filter(p=>on("p:"+p.name)),ok=!phys.length||phys.every(p=>p.health==="healthy");
   return `<div class="row between"><span class="fsub">${vols.length} BAY${vols.length===1?"":"S"}</span>${fBadge(ok?"SMART OK":"CHECK",ok?"var(--ft-good)":"var(--ft-crit)")}</div>`+vols.map(d=>{const u=d.total?100*(d.total-d.free)/d.total:0,c2=u>=88?"var(--ft-crit)":u>=75?"var(--ft-warn)":"var(--ft-lime)";return `<div class="fbar-row"><div class="fbar-hd"><b class="ell">${esc(d.name)} ${esc(d.label||"")}</b><span class="fsub">${mb(d.free)} free</span></div>${fGradBar(u,"var(--ft-warn)",c2)}${on("io")&&(d.read||d.write)?`<span class="fsub">R ${rate(d.read)} · W ${rate(d.write)}</span>`:""}</div>`}).join("")+phys.map(p=>`<div class="li fsub"><span class="ell">${esc(p.name)}</span>${p.temp?`<span class="num" style="color:${fHeatTone(p.temp)}">${temp(p.temp)}</span>`:""}</div>`).join("")}},
 // Signal Uplink — emerald radar & dual-channel counters
 fancy_net:{name:"Network",fancy:"ft-uplink",styleLabel:"Uplink",base:"net",sizes:TILES.net.sizes,items:TILES.net.items,
  draw:(m,on)=>`${on("total")?`<div class="fgrid2"><div><div class="fsub">▼ DOWN</div><div class="fhero" style="font-size:20px;color:var(--ft-good)">${fmtRate(m.rx)}</div></div><div style="text-align:right"><div class="fsub">▲ UP</div><div class="fhero" style="font-size:20px;color:var(--ft-acc)">${fmtRate(m.tx)}</div></div></div>`:""}${(m.adapters||[]).filter(a=>a.up&&on("a:"+a.name)).map(a=>{const ip=(m.nets||[]).find(x=>x.name===a.name);return `<div class="li small fdiv"><span class="ell"><b>${esc(a.name)}</b> <span class="fsub">${ip?esc(ip.ip):""}</span></span><span class="fsub">↓${fmtRate(a.rx)} ↑${fmtRate(a.tx)}</span></div>`}).join("")}${on("mac")?(m.nets||[]).map(x=>`<span class="fsub">${esc(x.name)} · ${esc(x.mac)}</span>`).join(""):""}`},
 // Carbon Spec Plate — motherboard nameplate
 fancy_sys:{name:"System",fancy:"ft-carbon",styleLabel:"Spec Plate",base:"sys",sizes:TILES.sys.sizes,items:TILES.sys.items,
  draw:(m,on)=>{const s=m.sys||{};return `<div class="fgrid2">${on("device")?`<div><div class="fsub">RIG</div><b class="small ell">${esc(m.name)}</b></div>`:""}${on("up")?`<div style="text-align:right"><div class="fsub">UPTIME</div><b class="small num" style="color:var(--ft-lime)">${dur(m.uptime)}</b></div>`:""}</div><dl class="kv fdiv">${on("os")?`<dt class="fsub">OS</dt><dd>${esc(m.os)} · ${esc(m.arch)}</dd>`:""}${on("users")&&s.users?`<dt class="fsub">PILOT</dt><dd>${(s.users||[]).map(u=>esc(u.user||u)).join(", ")||"nobody"}</dd>`:""}${on("reboot")?`<dt class="fsub">REBOOT</dt><dd>${s.rebootPending?fBadge("PENDING","var(--ft-warn)"):fBadge("CLEAR","var(--ft-good)")}</dd>`:""}${on("battery")&&s.battery?`<dt class="fsub">BAT</dt><dd>${esc(s.battery.percent)}%</dd>`:""}${on("wol")?`<dt class="fsub">WOL</dt><dd>${wakeLabel((nodeById(S.node)||{}).wake||m.wake)}</dd>`:""}</dl>`}},
 // Industrial Amber — voltage rail bus
 fancy_power:{name:"Power and voltages",fancy:"ft-amber",styleLabel:"Power Rail",base:"power",sizes:TILES.power.sizes,items:TILES.power.items,
  draw:(m,on)=>(m.sensors||[]).filter(s=>(s.kind==="volt"||s.kind==="power")&&on(s.hw+"|"+s.name)).map(s=>`<div class="li small"><span class="ell fsub">${esc(s.name)}</span>${fBadge(s.value.toFixed(s.kind==="volt"?3:1)+(s.kind==="volt"?" V":" W"),s.kind==="power"?"var(--ft-warn)":"var(--ft-acc)")}</div>`).join("")||'<p class="xs muted">No readings.</p>'},
 // Shift-Light Matrix — glowing mechanical keycap heatmap
 fancy_coreGrid:{name:"CPU core grid",fancy:"ft-matrix",styleLabel:"Shift Matrix",base:"coreGrid",widget:1,fit:1,sizes:TILES.coreGrid.sizes,
  draw:(m,on,t)=>{const c=m.cores||[];if(!c.length)return '<p class="xs muted">No per-core readings.</p>';const W=((t&&t.w)||3)*(CELL+GAP)-GAP-24,H=((t&&t.h)||2)*(CELL+GAP)-GAP-20;let cols=1,best=1e9;for(let k=1;k<=c.length;k++){const r=Math.ceil(c.length/k),sc=Math.abs(Math.log((W/k)/(H/r)))+(r*k-c.length)/c.length;if(sc<best){best=sc;cols=k}}
   return `<div class="fcore" style="grid-template-columns:repeat(${cols},1fr)">${c.map((v,i)=>{const col=fLimeTone(v,70,90);return `<div class="fcell" title="Core ${i}: ${pct(v)}"><i style="height:${Math.max(4,v).toFixed(0)}%;background:${col}"></i><span>${Math.round(v)}</span></div>`}).join("")}</div>`}},
 // Neon RGB Lightbars
 fancy_bars:{name:"Minimal bars",fancy:"ft-neon",styleLabel:"RGB Bars",base:"bars",widget:1,fit:1,sizes:TILES.bars.sizes,items:TILES.bars.items,
  draw:(m,on)=>{const gl=gpuLoad(m),d=(m.disks||[]).filter(x=>x.total).map(x=>100*(x.total-x.free)/x.total);
   const row=(l,v,txt,c1,c2)=>`<div class="fbar-row"><div class="fbar-hd"><b>${l}</b><span class="num" style="color:${c2}">${txt}</span></div>${fGradBar(v,c1,c2)}</div>`;
   return `<div class="col" style="gap:9px;justify-content:center;height:100%">${(on("cpu")?row("CPU",m.cpu,pct(m.cpu),"var(--ft-acc)","var(--ft-lime)"):"")+(on("mem")?row("RAM",memPct(m),`${bytes(m.memUsed)} / ${bytes(m.memTotal)}`,"var(--ft-acc2)","var(--ft-acc)"):"")+(on("gpu")&&gl!=null?row("GPU",gl,pct(gl),"var(--ft-warn)","var(--ft-crit)"):"")+(on("disk")&&d.length?row("DISK",Math.max(...d),pct(Math.max(...d)),"var(--ft-good)","var(--ft-acc)"):"")}</div>`}},
 // Tactical Threat / Load Leaderboard
 fancy_procs:{name:"Top processes",fancy:"ft-matrix",styleLabel:"Leaderboard",base:"procs",widget:1,sizes:TILES.procs.sizes,items:TILES.procs.items,perm:"procs.view",
  draw:(m,on)=>{const l=(MG.procs||[]).slice().sort((a,b)=>(b.cpu||0)-(a.cpu||0)).slice(0,8);return l.map((p,i)=>{const col=fLimeTone(p.cpu||0,20,50);return `<div class="fproc-row"><i style="width:${Math.min(100,(p.cpu||0)*2)}%;background:${col}"></i><span class="fproc-idx">${String(i+1).padStart(2,"0")}</span><span class="ell grow">${esc(p.name)}</span><span class="row nowrap" style="gap:8px">${on("cpu")?`<span class="num" style="color:${col}">${(p.cpu||0).toFixed(1)}%</span>`:""}${on("mem")?`<span class="fsub">${bytes(p.mem)}</span>`:""}</span></div>`}).join("")||'<p class="xs muted">Loading…</p>'}},
 // Neon Nitro Speedometer
 fancy_speed:{name:"Network speed",fancy:"ft-neon",styleLabel:"Nitro Speed",base:"speed",widget:1,fit:1,sizes:TILES.speed.sizes,
  draw:(m)=>`<div class="center fitbox spd"><span class="fitv" style="color:var(--ft-acc)" title="In">▼ ${fmtRate(m.rx)}</span><span class="fitv" style="color:var(--ft-acc2)" title="Out">▲ ${fmtRate(m.tx)}</span></div>`},
 // Tactical Cockpit HUD
 fancy_dash:{name:"Performance dashboard",fancy:"ft-hud",styleLabel:"Cockpit HUD",base:"dash",widget:1,fit:1,sizes:TILES.dash.sizes,items:TILES.dash.items,
  draw:(m,on,tile)=>{const f=fanMain(m),t=cpuTemp(m),fm=memPct(m);return `<div class="dash${tile&&tile.h<=2&&tile.w>=tile.h*2.5&&on("graph")?" side":""}"><div class="dashr">${on("cpu")?fRing(m.cpu,pct(m.cpu),"CPU","var(--ft-acc)","var(--ft-lime)"):""}${on("mem")?fRing(fm,pct(fm),"RAM","var(--ft-acc2)","var(--ft-acc)"):""}${on("fan")?(f>0?fRing(Math.min(100,f/30),String(Math.round(f)),"RPM","var(--ft-good)","var(--ft-acc)"):t!=null?fRing(t,temp(t),"TEMP","var(--ft-warn)","var(--ft-crit)"):""):""}</div>${on("graph")?dashStack(m,tile):""}</div>`}},
});
// Wi-Fi signal and link speed. Apps before this release left them out while the VPN was on.
function wifiKV(n){if(n.type!=="Wi-Fi"&&n.rssi==null)return "";
 if(n.rssi==null)return `<dt>Signal</dt><dd class="muted">Not reported${n.vpn?" (update the phone's app: older ones lose it with the VPN on)":""}</dd>`;
 const q=n.rssi>=-55?"Excellent":n.rssi>=-67?"Good":n.rssi>=-75?"Fair":"Weak";
 return `<dt>Signal</dt><dd><span class="${n.rssi<-75?"warn":""}">${q}</span> · ${esc(n.rssi)} dBm${n.ghz?" · "+esc(n.ghz)+" GHz":""}</dd>${n.linkMbps||n.downKbps?`<dt>Speed</dt><dd>${n.linkMbps?esc(n.linkMbps)+" Mb/s":Math.round(n.downKbps/1000)+" Mb/s (estimated)"}</dd>`:""}`}
// a phone is picked on Monitor (0.6.9): its own tiles, keyed "p:<device>"
const PH={dev:null,st:null};
const monKey=()=>S.phone?"p:"+S.phone:S.node;
const tileOK=([k,T])=>!!T.phone===!!S.phone&&(!T.perm||S.phone||can(T.perm,S.node));
// 0.7.2: only a PC without PawnIO "needs" it; a helper that is restarting shows its last readings
const needDriver=m=>(m.pawnio?m.pawnio==="missing":!m.sensorDriver)&&(nodeById(S.node)||{}).os==="windows"&&!(m.sensors||[]).length;
const noDriver=()=>`<p class="xs muted">Needs the PawnIO sensor driver on this PC. <button class="ib" data-act="pawnInfo" data-arg="${esc(S.node)}" title="About PawnIO" aria-label="About PawnIO">i</button></p>`;
// every Windows device without PawnIO gets a warning on Monitor, with details behind (i)
function pawnBanner(){const miss=(S.site.nodes||[]).filter(n=>n.pawnio==="missing"&&can("metrics.view",n.id));if(!miss.length)return"";
 return `<div class="banner warn" id="pawnb">${svg("warn",18)}<span class="grow">${miss.length===1?`<b>${esc(miss[0].name)}</b> has`:`${miss.map(n=>`<b>${esc(n.name)}</b>`).join(", ")} have`} no PawnIO driver: temperatures, fan speeds and some GPU and disk values are missing there.</span>
  ${miss.map(n=>`<button class="btn sm${can("devices.config",n.id)&&n.online?" pri":""}" data-act="pawnInfo" data-arg="${esc(n.id)}" title="Install PawnIO on ${esc(n.name)}">${can("devices.config",n.id)&&n.online?"Install on ":"About PawnIO on "}${esc(n.name)}</button>`).join(" ")}</div>`}
ACT.pawnInfo=async a=>{const n=nodeById(a)||{name:"this PC"};const canInst=can("devices.config",a)&&n.online;
 await dialog({title:"PawnIO on "+n.name,cancel:"Close",body:`<p class="small">Action Tunnel reads temperatures, fan speeds, GPU data and disk activity on Windows through <b>LibreHardwareMonitor</b>. Since 2025 it needs the <b>PawnIO</b> driver, a small signed kernel driver installed separately. Without it, CPU, memory, disks and network still work.</p>
  <p class="small"><b>Install it</b></p><ol class="small"><li>${canInst?`Press <b>Install on ${esc(n.name)}</b> below. The official installer downloads on that PC and Windows asks someone there to confirm.`:`On ${esc(n.name)}, download the installer from <a href="https://pawnio.eu" target="_blank" rel="noopener noreferrer">pawnio.eu</a> and run it.`}</li><li>Temperatures appear within a minute. If not, restart the Action Tunnel service on it.</li></ol>
  <p class="xs muted">PawnIO is a separate project (pawnio.eu) and is not bundled with Action Tunnel.</p>`,
  extra:`<a class="btn" href="https://pawnio.eu" target="_blank" rel="noopener noreferrer">${svg("link",16)}pawnio.eu</a>${canInst?`<button class="btn pri" type="button" id="pawninst">Install on ${esc(n.name)}</button>`:""}`,
  init:d=>{const b=d.querySelector("#pawninst");if(b)b.onclick=async()=>{b.disabled=true;try{const r=await api("/api/sensors/pawnio","POST",{},a);toast(r.message,9000);
   // stay open and follow the device until it reports the driver (0.6.2)
   b.textContent="Waiting for "+n.name+"…";const x=d.querySelector("#derr");x.classList.remove("hide");x.classList.remove("crit");x.textContent=r.message;
   const t0=Date.now(),tm=setInterval(async()=>{if(!d.open||Date.now()-t0>600000){clearInterval(tm);return}await refreshSite();const m=nodeById(a);
    if(m&&m.pawnio==="ok"){clearInterval(tm);x.innerHTML=`<span class="good">PawnIO is installed on ${esc(n.name)}. Temperatures and fans appear within a minute.</span>`;b.remove()}},5000)}
  catch(e){const x=d.querySelector("#derr");x.textContent=e.message;x.classList.remove("hide");b.disabled=false}}}})};
const gpuOf=m=>gpuSensors(m);
// a reading with its unit, whatever the sensor measures
const sensorVal=s=>({temp:()=>temp(s.value),load:()=>pct(s.value),fan:()=>Math.round(s.value)+" rpm",power:()=>s.value.toFixed(1)+" W",volt:()=>s.value.toFixed(2)+" V",clock:()=>Math.round(s.value)+" MHz"}[s.kind]||(()=>s.value.toFixed(1)))();
const gauge=(v,l)=>{const p=Math.max(0,Math.min(100,v||0)),a=p/100*270-135;return `<div class="center"><svg viewBox="0 0 100 80" style="width:100%;max-height:80%"><path d="M15 70 A40 40 0 1 1 85 70" fill="none" stroke="var(--line)" stroke-width="8" stroke-linecap="round"/><path d="M15 70 A40 40 0 1 1 85 70" fill="none" stroke="${p>90?"var(--crit)":p>75?"var(--warn)":"var(--accent)"}" stroke-width="8" stroke-linecap="round" pathLength="100" stroke-dasharray="${p*0.75*1.333} 200"/><text x="50" y="58" text-anchor="middle" fill="currentColor" font-size="20" font-weight="700">${Math.round(p)}%</text></svg><span class="xs muted">${l}</span></div>`};

const MG={tiles:[],cols:6,m:null,drag:null,edit:false};
// the default: whole rows at designed sizes, for the columns there are (10 or more, 9, or fewer: pairs)
function defaultLayout(cols){const at=cols>=10?[["cpu",0,0,3,2],["mem",3,0,2,2],["gpu",5,0,2,2],["net",7,0,3,2],["temps",0,2,3,3],["disks",3,2,3,3],["fans",6,2,2,3],["sys",8,2,2,3]]
  :cols===9?[["cpu",0,0,3,2],["mem",3,0,3,2],["gpu",6,0,3,2],["net",0,2,3,3],["temps",3,2,3,3],["disks",6,2,3,3],["fans",0,5,3,2],["sys",3,5,3,2]]
  :[["cpu",0,0,3,2],["mem",3,0,3,2],["gpu",0,2,3,2],["net",3,2,3,2],["temps",0,4,3,3],["disks",3,4,3,3],["fans",0,7,3,3],["sys",3,7,3,3]];
 return at.map(([type,x,y,w,h],i)=>({id:"t"+i,type,x,y,w,h,hide:{}}))}
const PHONE_LAYOUT=[["pbattery",0,0],["pstorage",2,0],["pmemory",4,0],["pnetwork",0,2],["psite",3,2],["ppower",0,4],["pdevice",2,4],["pbatGauge",5,4]];
function monLayout(){const pm=S.prefs.mon||{},L=S.phone?(pm["p:"+S.phone]||pm._phone):(pm[S.node]||pm._default);
 if(S.phone&&!(L&&L.length))return PHONE_LAYOUT.map(([type,x,y],i)=>({id:"t"+i,type,x,y,w:TILES[type].sizes[0][0],h:TILES[type].sizes[0][1],hide:{}}));
 // a saved tile with a missing or impossible size or place (older versions) gets its default (0.6.6)
 const ok=t=>t&&TILES[t.type]&&Number.isFinite(+t.x)&&Number.isFinite(+t.y)&&+t.w>0&&+t.h>0;
 if(L&&L.length&&L.some(ok))return L.filter(t=>t&&TILES[t.type]).map((t,i)=>{const T=TILES[t.type],c=Object.assign({hide:{}},t);c.id=c.id||"t"+i;
  if(!(+c.w>0&&+c.h>0)){c.w=T.sizes[0][0];c.h=T.sizes[0][1]}c.x=Math.max(0,+c.x||0);c.y=Math.max(0,+c.y||0);c.w=+c.w;c.h=+c.h;return c});
 return defaultLayout($("#mgrid")===NOWHERE?10:gridCols())}
let saveT;function saveLayout(){S.prefs.mon=S.prefs.mon||{};const pick=({id,type,x,y,w,h,hide,pick:pk,text,title,todo,todoTitle,fontSize})=>({id,type,x,y,w,h,hide,pick:pk,text,title,todo,todoTitle,fontSize});
 let l;if(MG.single&&MG.tiles[0]){const full=monLayout();const i=full.findIndex(x=>x.id===MG.single);if(i>=0)full[i]=MG.tiles[0];l=full.map(pick)}else l=MG.tiles.map(pick);
 S.prefs.mon[monKey()]=l;S.prefs.mon[S.phone?"_phone":"_default"]=l;clearTimeout(saveT);saveT=setTimeout(savePrefs,800)}

// Place tiles: the anchored tile keeps its square; every other tile keeps its column and
// rises as high as it can without overlapping (tiles below are pushed down).
function packTiles(tiles,cols,anchor){
 const placed=[],hit=(a,b)=>a.x<b.x+b.w&&b.x<a.x+a.w&&a.y<b.y+b.h&&b.y<a.y+a.h;
 tiles.forEach(t=>{t.w=Math.min(t.w,cols);t.x=Math.max(0,Math.min(t.x,cols-t.w));t.y=Math.max(0,t.y)});
 const order=tiles.filter(t=>t!==anchor).sort((a,b)=>a.y-b.y||a.x-b.x);
 if(anchor)placed.push(anchor);
 for(const t of order){let y=0;while(placed.some(p=>hit({x:t.x,y,w:t.w,h:t.h},p)))y++;
  // a tile pushed down by the anchor stays below it; one above keeps rising
  t.y=y;placed.push(t)}
 return tiles}

VIEWS.monitor=V=>{MG.single=null;if(S.phone&&(S.site.devices||[]).some(d=>d.id===S.phone))return phoneMonitor(V);S.phone=null;const n=nodeById(S.node);
 const tools=MG.edit?`<button class="btn" data-act="monAdd">${svg("plus",16)}Add tile</button><button class="btn" data-act="monLayout">Choose tiles…</button><button class="btn ghost" data-act="monReset">Reset</button><button class="btn pri" data-act="monEdit">${svg("check",16)}Done</button>`
  :`<button class="btn ghost monx" data-act="sysInfo" data-arg="${esc(S.node)}" title="System information: OS, model, firmware, processor, graphics, disks">${svg("info",16)}System info</button><button class="btn ghost monx" data-act="metricsCheck" data-arg="${esc(S.node)}" title="Check every source of metrics on this device">Check metrics</button><button class="btn" data-act="monEdit" title="Move, resize, add and remove tiles" aria-label="Edit">${svg("edit",16)}<span class="monl">Edit</span></button><button class="btn icon" data-act="monOpts" title="Options" aria-label="Options">${svg("settings",18)}</button>${POP?"":`<button class="btn" data-act="popOut" data-arg="monitor/${esc(S.node)}" title="Pop out: this device's Monitor in a window of its own" aria-label="Pop out">${svg("popout",18)}<span class="monl">Pop out</span></button>`}`;
 V.innerHTML=head("Monitor",MG.edit?"Editing: drag tiles to move them, drag the corner to resize. Tiles slide out of the way.":`Live · every ${Math.max(1,+S.prefs.refresh||2)} s`,tools)+pawnBanner()+monChips()+`<div id="mgrid" class="mgrid${MG.edit?" editing":""}"></div>`;
 if(!n||!n.online){$("#mgrid").outerHTML=n&&notAnswering(n)?`<div class="card"><p class="muted">${esc(n.name)} ${n.atHome===false?"is away from home and can't be reached from here":"is seen on the network but does not answer"}. <button class="ib" data-act="notAnsweringInfo" data-arg="${esc(n.id)}" aria-label="Why">i</button></p></div>`:`<div class="card"><p class="muted">${esc(n?n.name:"This device")} is asleep or offline.</p>${n&&can("power.wake",n.id)?`<button class="btn pri" data-act="wake" data-arg="${esc(n.id)}">Wake</button>`:""}</div>`;return}
 MG.tiles=monLayout().filter(t=>TILES[t.type]&&(!TILES[t.type].perm||can(TILES[t.type].perm,S.node)));MG.m=null;MG.err="";MG.hist=null;MG.procs=null;
 buildGrid();
 const g0=S.gen,want=S.node;every(Math.max(1,+S.prefs.refresh||2)*1000,async()=>{let m,err="";try{m=await nodeApi("/api/metrics");if(!m||m.cpu===undefined)throw new Error("The device sent no readings.");if(m.node&&m.node!==want)throw new Error(nodeName(m.node)+" answered instead")}catch(e){err="No metrics from "+nodeName(want)+": "+e.message;m=null}
  if(!liveFor(g0)||S.node!==want||S.phone)return;MG.m=m;MG.err=err;if(S.view==="monitor")fillTiles()});
 {const tk=[...new Set(MG.tiles.map(t=>({topCpu:"cpu",topGpu:"gpu",topNet:"net",topDisk:"disk"})[t.type]).filter(Boolean))];MG.top=null;
  if(tk.length)every(Math.max(3,+S.prefs.refresh||2)*1000,async()=>{let r;try{r=await nodeApi("/api/top?n=5&k="+tk.join(","))}catch(e){r={cpuError:e.message,gpuError:e.message,netError:e.message,diskError:e.message}}if(!liveFor(g0)||S.node!==want)return;MG.top=r;if(S.view==="monitor"&&MG.m)fillTiles()})}
 if(MG.tiles.some(t=>baseType(t.type)==="procs"))every(4000,async()=>{try{const p=(await nodeApi("/api/processes")).procs;if(liveFor(g0))MG.procs=p}catch(e){}});
 if(MG.tiles.some(t=>baseType(t.type)==="history"))every(300000,async()=>{try{const h=await nodeApi("/api/history?hours=24");if(!liveFor(g0))return;MG.hist=h;fillTiles()}catch(e){}})};

function gridCols(){const g=$("#mgrid");return Math.max(2,Math.floor(((g.clientWidth||900)+GAP)/(CELL+GAP)))}
function buildGrid(){fancyEnsureCss();const g=$("#mgrid");if(g===NOWHERE)return;MG.cols=gridCols();packTiles(MG.tiles,MG.cols);
 g.classList.toggle("editing",!!MG.edit);
 g.innerHTML=MG.tiles.map(t=>{const T=TILES[t.type];return `<section class="tile card${T.widget?" wdg":""}${T.fit?" fit":""}${T.fancy?" fancy "+T.fancy:""}" data-tile="${esc(t.id)}"><header class="th" data-grip="${esc(t.id)}">${MG.edit?'<span class="grip" aria-hidden="true">⠿</span>':""}<h3>${esc(tileTitle(t,T))}</h3>
  ${MG.edit?`${T.sizes.length>1?`<button class="btn icon ghost sm" data-act="monSize" data-arg="${esc(t.id)}" title="Next size" aria-label="Next size">${svg("restart",14)}</button>`:""}<button class="btn icon ghost sm" data-act="monRemove" data-arg="${esc(t.id)}" title="Remove" aria-label="Remove tile">${svg("x",14)}</button>`:""}
  <button class="btn icon ghost sm" data-act="monTile" data-arg="${esc(t.id)}" aria-label="Tile options">${svg("more",16)}</button></header><div class="tb2"></div>${MG.edit?`<span class="rz" data-rz="${esc(t.id)}" title="Drag to resize" aria-hidden="true"></span>`:""}</section>`}).join("");
 placeAll();fillTiles();requestAnimationFrame(()=>{if(narrowMon()&&$("#mgrid")!==NOWHERE)placeAll()})}
const tileTitle=(t,T)=>t.title||(T.title?T.title(t):T.name);
// 0.9.2: tiles take any size. A size the tile was not drawn for shows the drawing of its
// nearest designed shape, scaled up or down to fill it with its proportions kept.
const MAXH=24;
// On a phone the tiles stack full width, in reading order; small widgets still sit side by side.
// Only what is drawn changes: the saved layout is left alone, and Edit shows the real grid.
const narrowMon=()=>!MG.edit&&!MG.single&&!POP&&matchMedia("(max-width:700px)").matches;
function stackRects(){const W=$("#mgrid").clientWidth||320,out={};let x=0,y=0,row=0;
 MG.tiles.slice().sort((a,b)=>a.y-b.y||a.x-b.x).forEach(t=>{const p=px(t),w=TILES[t.type].widget?Math.min(p.width,W):W;
  if(x&&x+w>W+1){y+=row+GAP;x=0;row=0}out[t.id]={left:x,top:y,width:w,height:p.height};x+=w+GAP;row=Math.max(row,p.height)});
 return out}
function baseSize(T,t){if(!t||MG.single||narrowMon()&&!T.widget||T.noScale||T.sizes.some(s=>s[0]===t.w&&s[1]===t.h))return null;const r=Math.log(t.w/t.h),a=t.w*t.h;
 return T.sizes.slice().sort((x,y)=>Math.abs(Math.log(x[0]/x[1])-r)-Math.abs(Math.log(y[0]/y[1])-r)||((x[0]*x[1]<=a)===(y[0]*y[1]<=a)?(x[0]*x[1]<=a?y[0]*y[1]-x[0]*x[1]:x[0]*x[1]-y[0]*y[1]):(x[0]*x[1]<=a?-1:1)))[0]}
// sizes come from the layout, not the screen, so a tile still sliding to its new size scales right
function tileScale(el,t){const w=el.querySelector(".tscale");if(!w)return;const tile=el.closest(".tile");if(!tile)return;
 const ow=tile.clientWidth-el.clientWidth,oh=tile.clientHeight-el.clientHeight,b=px({w:+w.dataset.bw,h:+w.dataset.bh}),a=px(t),bw=Math.max(20,b.width-ow),bh=Math.max(20,b.height-oh),aw=Math.max(20,a.width-ow),ah=Math.max(20,a.height-oh);
 const k=Math.min(aw/bw,ah/bh);Object.assign(w.style,{width:bw+"px",height:bh+"px",transform:`scale(${k})`,left:((aw-bw*k)/2)+"px",top:((ah-bh*k)/2)+"px"})}
// 0.9.3: the Top apps widgets show what they measure ("Top CPU"), or the tile's own title
function topHead(t,def){return `<div class="toph ell">${esc(t&&t.title||def)}</div>`}
function px(t){return {left:t.x*(CELL+GAP),top:t.y*(CELL+GAP),width:t.w*CELL+(t.w-1)*GAP,height:t.h*CELL+(t.h-1)*GAP}}
function placeAll(skip){const g=$("#mgrid");if(MG.single){g.style.height="";return}let bottom=0;const st=narrowMon()?stackRects():null;
 MG.tiles.forEach(t=>{const p=st?st[t.id]:px(t);bottom=Math.max(bottom,p.top+p.height+GAP);if(t===skip)return;const el=g.querySelector(`[data-tile="${CSS.escape(t.id)}"]`);if(!el)return;Object.assign(el.style,{transform:`translate(${p.left}px,${p.top}px)`,width:p.width+"px",height:p.height+"px"})});
 g.style.height=bottom+"px"}
function fillTiles(){const m=MG.m,g=$("#mgrid");phoneWait();
 // a phone with no report yet: every tile shows it is loading, the reason (or error) is said once above them
 if(!m&&S.phone){MG.tiles.forEach(t=>{const el=g.querySelector(`[data-tile="${CSS.escape(t.id)}"] .tb2`);if(el&&!el.querySelector(".tload"))el.innerHTML='<div class="tload" aria-label="Loading"><i></i><i></i><i></i></div>'});return}
 if(!m){const n=nodeById(S.node)||{};MG.tiles.forEach(t=>{const el=g.querySelector(`[data-tile="${CSS.escape(t.id)}"] .tb2`);if(el)el.innerHTML=MG.err?`<p class="xs crit">${esc(MG.err)}</p>${S.phone?`<button class="btn sm" data-act="phoneNow" style="align-self:flex-start">${svg("refresh",14)}Update now</button>`:`<button class="btn sm" data-act="metricsCheck" data-arg="${esc(S.node)}" style="align-self:flex-start">Check metrics</button>`}`:'<p class="xs muted"><span class="spin"></span> Waiting for the first reading…</p>'});return}
 MG.tiles.forEach(t=>{const el=g.querySelector(`[data-tile="${CSS.escape(t.id)}"] .tb2`);if(!el)return;const on=k=>!(t.hide||{})[k];const bs=baseSize(TILES[t.type],t);
  // Keep fanRing/fancy_fans SVG in-place across refreshes so its CSS spin animation never resets/jumps
  if((t.type==="fanRing"||t.type==="fancy_fans")&&!needDriver(m)){const fw=el.querySelector(".fanw,.ffan"),f=fanMain(m),szKey=bs?`${bs[0]}x${bs[1]}`:`${t.w}x${t.h}`;
   if(fw&&el._fwKey===szKey){const bv=fw.querySelector(".fanv b,.fhero");if(bv)bv.textContent=f>0?String(Math.round(f)):"–";fanSync(fw.querySelector(".fanspin"),f);tileScale(el,t);return}}
  let html;try{html=TILES[t.type].draw(m,on,bs?Object.assign({},t,{w:bs[0],h:bs[1]}):t)}catch(e){html=`<p class="xs crit">${esc(e.message)}</p>`}
  if(bs)html=`<div class="tscale" data-bw="${bs[0]}" data-bh="${bs[1]}">${html}</div>`;
  // 0.7.6: unchanged tiles are left alone (a to-do being typed, a list scrolled), and a tile
  // that scrolls gets room between its scroll bar and its values
  if(el._h!==html){if(t.type==="todo"&&el.contains(document.activeElement)&&document.activeElement.tagName==="INPUT")return;el.innerHTML=html;el._h=html;unitWrap(el)}
  if((t.type==="fanRing"||t.type==="fancy_fans")&&!needDriver(m)){el._fwKey=bs?`${bs[0]}x${bs[1]}`:`${t.w}x${t.h}`;fanSync(el.querySelector(".fanspin"),fanMain(m))}else delete el._fwKey;
  tileScale(el,t);tileFit(el.querySelector(".tscale")||el)})}
function phoneWait(){const b=$("#pwait");if(b===NOWHERE)return;const show=S.phone&&!MG.m;b.classList.toggle("hide",!show);if(!show)return;
 b.innerHTML=`<span class="spin"></span><span class="grow small">${MG.err?`<span class="muted">${esc(MG.err)}</span>`:`Asking ${esc(((PH.dev||{}).name||"the phone").split(" (")[0])} for its readings… It answers within a minute while its app is open, or at once when it listens for alerts (Settings › Notifications in the app).`}</span>`}
// A number and its unit stay together; when they don't fit on one line the unit goes under
// the number and both lines are centred ("1250" over "rpm"), in every tile
const UNIT_RE=/^([↓↑]\s*)?([-+]?\d[\d.,:]*)\s(%|°[CF]|rpm|RPM|[kKMGTP]?i?B(?:\/s)?|[kMGT]?b(?:it)?\/s|[kMG]?bps|Mb\/s|V|W|mV|mA|A|Hz|[kMG]Hz|dBm|ms|s|min|h|cores|threads|GB|TB)$/;
function unitWrap(root){root.querySelectorAll(".num,.big,.fitv,dd,.fanv b,.mbar .num,.li span,.small,.xs").forEach(e=>{if(e.children.length||e.closest(".nu,svg"))return;const tx=e.textContent.trim(),r=UNIT_RE.exec(tx);if(!r)return;
 e.innerHTML=`<span class="nu"><span>${esc((r[1]||"")+r[2])}</span><span class="u">${esc(r[3])}</span></span>`;
 // in a "name … value" row the name gives way first (…), then the value goes onto two lines
 const li=e.parentElement;if(li&&li.classList.contains("li")&&li.lastElementChild===e&&li.children.length===2)li.classList.add("nuli")});
 // a big single value that needed two lines gets smaller until both lines fit the tile
 root.querySelectorAll(".fitv").forEach(v=>{const nu=v.querySelector(".nu");v.style.fontSize="";if(!nu||nu.children.length<2)return;
  if(nu.lastElementChild.offsetTop<=nu.firstElementChild.offsetTop+2)return;const box=v.closest(".fitbox")||v.parentElement;
  let fs=parseFloat(getComputedStyle(v).fontSize);for(let i=0;i<12&&fs>10&&(v.scrollHeight>v.clientHeight+1||box.scrollHeight>box.clientHeight+1);i++){fs*=0.88;v.style.fontSize=fs+"px"}})}
let monStacked=false;
addEventListener("resize",()=>{if(S.view!=="monitor"||$("#mgrid")===NOWHERE)return;const n=narrowMon(),c=gridCols();if(c!==MG.cols){MG.cols=c;packTiles(MG.tiles,MG.cols);placeAll()}else if(n||monStacked)placeAll();if(n!==monStacked){monStacked=n;fillTiles()}});

// ---- drag and drop (mouse, pen and touch) ----
document.addEventListener("pointerdown",e=>{if(!MG.edit||S.view!=="monitor"||e.button>0||e.target.closest("button,a,input,select,textarea"))return;
 const rz=e.target.closest("[data-rz]");if(rz){startResize(e,rz);return}
 const el0=e.target.closest(".mgrid .tile");if(!el0)return;const h=el0;
 const t=MG.tiles.find(x=>x.id===el0.dataset.tile),el=el0,g=$("#mgrid"),r=g.getBoundingClientRect(),p=px(t);if(!t)return;
 e.preventDefault();MG.drag={t,el,dx:e.clientX-r.left-p.left,dy:e.clientY-r.top-p.top,orig:MG.tiles.map(x=>({x:x.x,y:x.y})),ph:document.createElement("div")};
 MG.drag.ph.className="tile-ph";Object.assign(MG.drag.ph.style,{transform:`translate(${p.left}px,${p.top}px)`,width:p.width+"px",height:p.height+"px"});g.appendChild(MG.drag.ph);
 el.classList.add("dragging");h.setPointerCapture(e.pointerId)});
document.addEventListener("pointermove",e=>{if(MG.rs){moveResize(e);return}const d=MG.drag;if(!d)return;const g=$("#mgrid"),r=g.getBoundingClientRect();
 const left=e.clientX-r.left-d.dx,top=e.clientY-r.top-d.dy;d.el.style.transform=`translate(${left}px,${top}px)`;
 const x=Math.max(0,Math.min(MG.cols-d.t.w,Math.round(left/(CELL+GAP)))),y=Math.max(0,Math.round(top/(CELL+GAP)));
 if(x===d.t.x&&y===d.t.y&&d.moved)return;d.moved=true;
 MG.tiles.forEach((x0,i)=>{x0.x=d.orig[i].x;x0.y=d.orig[i].y}); // others respond from where they started
 d.t.x=x;d.t.y=y;packTiles(MG.tiles,MG.cols,d.t);placeAll(d.t);const p=px(d.t);d.ph.style.transform=`translate(${p.left}px,${p.top}px)`;
 if(e.clientY>innerHeight-40)scrollBy(0,12);else if(e.clientY<60)scrollBy(0,-12)});
const endDrag=()=>{if(MG.rs){const r=MG.rs;MG.rs=null;r.el.classList.remove("dragging");packTiles(MG.tiles,MG.cols);placeAll();fillTiles();saveLayout();return}const d=MG.drag;if(!d)return;MG.drag=null;d.ph.remove();d.el.classList.remove("dragging");packTiles(MG.tiles,MG.cols);placeAll();if(d.moved)saveLayout()};
document.addEventListener("pointerup",endDrag);document.addEventListener("pointercancel",endDrag);

// ---- resizing: drag the corner to any size in whole squares (0.9.2: no fixed list) ----
function startResize(e,h){const t=MG.tiles.find(x=>x.id===h.dataset.rz);if(!t)return;e.preventDefault();const el=h.closest(".tile");
 MG.rs={t,el,x0:e.clientX,y0:e.clientY,w0:t.w,h0:t.h,orig:MG.tiles.map(x=>({x:x.x,y:x.y,w:x.w,h:x.h}))};el.classList.add("dragging");h.setPointerCapture(e.pointerId)}
function moveResize(e){const r=MG.rs,T=TILES[r.t.type],step=CELL+GAP;
 const ww=r.w0+(e.clientX-r.x0)/step,hh=r.h0+(e.clientY-r.y0)/step;
 const best={s:[Math.max(1,Math.min(MG.cols,Math.round(ww))),Math.max(1,Math.min(MAXH,Math.round(hh)))]};
 if(best.s[0]===r.t.w&&best.s[1]===r.t.h)return;
 MG.tiles.forEach((x,i)=>{x.x=r.orig[i].x;x.y=r.orig[i].y});r.t.w=best.s[0];r.t.h=best.s[1];packTiles(MG.tiles,MG.cols,r.t);placeAll();fillTiles()}
ACT.monSize=a=>{const t=MG.tiles.find(x=>x.id===a);if(!t)return;const L=sizesBy(TILES[t.type]).filter(s=>s[0]<=MG.cols);const i=L.findIndex(s=>s[0]===t.w&&s[1]===t.h);const n=L[(i+1)%L.length];t.w=n[0];t.h=n[1];packTiles(MG.tiles,MG.cols,t);placeAll();fillTiles();saveLayout()};
ACT.monEdit=()=>{MG.edit=!MG.edit;if(!MG.edit)saveLayout();route()};
ACT.monReset=async()=>{if(!await confirmDo("Put this device's Monitor back to the default tiles?","Reset"))return;if(S.prefs.mon){delete S.prefs.mon[monKey()];delete S.prefs.mon[S.phone?"_phone":"_default"]}MG.tiles=monLayout();saveLayout();route()};
addEventListener("hashchange",()=>{if(S.view!=="monitor"&&MG.edit){MG.edit=false;saveLayout()}});

// ---- tile menu, adding tiles, options ----
ACT.monTile=async a=>{const t=MG.tiles.find(x=>x.id===a),T=TILES[t.type];const items=typeof T.items==="function"?T.items(MG.m||{}):(T.items||[]);
 const f=[{key:"title",label:"Tile name",value:t.title||T.name,wide:true},{key:"sw",label:"Width (squares)",type:"number",min:1,max:MG.cols,value:t.w,help:"Default "+T.sizes[0][0]+" × "+T.sizes[0][1]},{key:"sh",label:"Height (squares)",type:"number",min:1,max:MAXH,value:t.h}];
 if(T.single)f.push({key:"pick",label:"Show",type:"select",value:t.pick||(items[0]||[""])[0],options:items,wide:true});
 if(t.type==="note")f.push({key:"text",label:"Note",type:"textarea",value:t.text||"",wide:true});
 if(t.type==="pcName")f.push({key:"fontSize",label:"Font size (px)",type:"number",min:10,max:200,value:t.fontSize||"",placeholder:"Auto",help:"Leave blank for automatic sizing",wide:true});
 const fans=baseType(t.type)==="fans"?sensorsOf(MG.m||{},"fan"):[];fans.forEach((s,i)=>f.push({key:"fn"+i,label:"Name for "+s.name,value:fanName(S.node,s.name)}));
 const temps=baseType(t.type)==="temps"?sensorsOf(MG.m||{},"temp").filter(s=>s.value>0&&s.value<150):[];temps.forEach((s,i)=>f.push({key:"tn"+i,label:"Name for "+s.name+" ("+s.hw+")",value:tempName(S.node,s.name)}));
 const pcPrev=t.type==="pcName",hasChks=!T.single&&items.length>0;
 const r=await dialog({title:t.title||T.name,body:pcPrev?'<div class="tprev" style="margin-bottom:10px"><p class="xs muted">Preview</p><div id="pcprev"></div></div>':"",fields:f,ok:"Apply",extra:`<button class="btn danger" type="button" data-act="monRemove" data-arg="${esc(a)}">Remove tile</button>`,
  init:d=>{
   if(hasChks){const form=d.querySelector("#dform"),err=d.querySelector("#derr"),sec=document.createElement("div");
    sec.className="col";sec.style.cssText="gap:6px;margin-top:6px";
    sec.innerHTML=`<p class="small muted">Line items shown in this tile:</p><div class="chkgrid">${items.map((it,i)=>`<label class="chk"><input type="checkbox" name="i${i}" ${!(t.hide||{})[it[0]]?"checked":""}><span>${esc(it[1])}</span></label>`).join("")}</div>`;
    form.insertBefore(sec,err)}
   if(pcPrev){const box=d.querySelector("#pcprev");const upd=()=>{const v=formValues(d.querySelector("#dform"));
    const w=Math.max(1,Math.min(MG.cols,Math.round(+v.sw)||t.w)),h=Math.max(1,Math.min(MAXH,Math.round(+v.sh)||t.h));
    const fs=Math.round(+v.fontSize||0),eff=fs>0?Math.max(10,Math.min(200,fs)):0;
    const p=px({x:0,y:0,w,h}),k2=Math.min(1,440/p.width,240/p.height);
    const body=T.draw(MG.m||SAMPLE_M,()=>true,{id:"preview",hide:{},w,h,fontSize:eff});
    box.innerHTML=`<div class="tprevbox mgrid" style="width:${p.width*k2}px;height:${p.height*k2}px"><section class="tile card wdg fit" style="position:absolute;left:0;top:0;width:${p.width}px;height:${p.height}px;transform:scale(${k2});transform-origin:0 0"><div class="tb2">${body}</div></section></div><p class="xs muted" id="pcprevmeta" style="margin-top:6px">${w}×${h} squares · ${eff?eff+" px":"Auto"}</p>`;
    const sp=box.querySelector(".pcnv"),meta=box.querySelector("#pcprevmeta");
    if(sp&&meta&&(sp.scrollWidth>sp.clientWidth+1||sp.scrollHeight>sp.clientHeight+1))meta.innerHTML+=` · <span class="warn">Text is clipped</span>`};
    d.addEventListener("input",upd);d.addEventListener("change",upd);upd()}}});
 if(!r)return;t.w=Math.max(1,Math.min(MG.cols,Math.round(+r.sw)||t.w));t.h=Math.max(1,Math.min(MAXH,Math.round(+r.sh)||t.h));
 if(T.single)t.pick=r.pick;else{t.hide={};items.forEach((it,i)=>{if(!r["i"+i])t.hide[it[0]]=true})}
 if(t.type==="note")t.text=r.text;
 if(t.type==="pcName"){const fs=Math.round(+r.fontSize||0);if(fs>0)t.fontSize=Math.max(10,Math.min(200,fs));else delete t.fontSize}
 {const nt=(r.title||"").trim();if(nt&&nt!==T.name)t.title=nt.slice(0,40);else delete t.title}
 if(temps.length){S.prefs.tempNames=S.prefs.tempNames||{};const mine=S.prefs.tempNames[S.node]=S.prefs.tempNames[S.node]||{};temps.forEach((s,i)=>{const v=(r["tn"+i]||"").trim();if(v&&v!==s.name)mine[s.name]=v;else delete mine[s.name]})}
 if(fans.length){S.prefs.fanNames=S.prefs.fanNames||{};const mine=S.prefs.fanNames[S.node]=S.prefs.fanNames[S.node]||{};fans.forEach((s,i)=>{const v=(r["fn"+i]||"").trim();if(v&&v!==s.name)mine[s.name]=v;else delete mine[s.name]})}
 buildGrid();saveLayout()};
// every tile with a checkbox, grouped into Standard and Fancy: unchecked ones leave the grid, checked ones are added at the bottom
ACT.monLayout=async()=>{fancyEnsureCss();const list=Object.entries(TILES).filter(tileOK),have=new Set(MG.tiles.map(t=>t.type));
 const std=list.filter(([,T])=>!T.fancy),fan=list.filter(([,T])=>T.fancy);
 const chk=([k,T])=>`<label class="chk" data-mprev="${k}"><input type="checkbox" data-mt="${k}" ${have.has(k)?"checked":""}><span>${esc(T.name)}</span></label>`;
 await dialog({title:"Monitor layout",wide:true,body:`<p class="xs muted">Saved with your account, on every device. Press Edit on Monitor to drag tiles around and resize them.</p><p class="xs muted">Point at a tile for a preview.</p><div class="chkgrid" id="mpick"><div class="mcat">Standard</div>${std.map(chk).join("")}${fan.length?`<div class="mcat fancy-cat">Fancy</div>${fan.map(chk).join("")}`:""}</div>`,ok:"Save",
  // 0.7.7: Monitor's layout gets the same floating preview as Home's
  init:d=>hoverPreview(d.querySelector("#mpick"),"[data-mprev]",l=>l.dataset.mprev,k=>{const box=document.createElement("div");monPreview(box,k);return box.innerHTML}),
  onOk:async(v,d)=>{const want=new Set([...d.querySelectorAll("[data-mt]")].filter(x=>x.checked).map(x=>x.dataset.mt));
   MG.tiles=MG.tiles.filter(t=>want.has(t.type));let bottom=MG.tiles.reduce((a,t)=>Math.max(a,t.y+t.h),0);
   want.forEach(k=>{if(!MG.tiles.some(t=>t.type===k)){const T=TILES[k];MG.tiles.push({id:"t"+Date.now().toString(36)+k,type:k,x:0,y:bottom,w:T.sizes[0][0],h:T.sizes[0][1],hide:{}});bottom+=T.sizes[0][1]}});
   saveLayout();route()}})};
// folded groups (temperatures) are remembered with the account, shared with the Android app
document.addEventListener("toggle",e=>{const d=e.target;if(!d.dataset||!d.dataset.fold)return;S.prefs.collapsed=S.prefs.collapsed||{};const c=!d.open;if(!!S.prefs.collapsed[d.dataset.fold]===c)return;S.prefs.collapsed[d.dataset.fold]=c;clearTimeout(saveT);saveT=setTimeout(savePrefs,800)},true);
ACT.monRemove=a=>{const d=$("#dlg");if(d.open)d.close();MG.tiles=MG.tiles.filter(x=>x.id!==a);saveLayout();buildGrid()};
ACT.monAdd=async()=>{fancyEnsureCss();const list=Object.entries(TILES).filter(tileOK).sort((a,b)=>(b[1].modern||0)-(a[1].modern||0));
 const std=list.filter(([,T])=>!T.fancy),fan=list.filter(([,T])=>T.fancy);
 const card=([k,T],chk)=>`<label class="chk card" style="padding:10px"><input type="radio" name="type" value="${k}" ${chk?"checked":""}><span><b>${esc(T.name)}</b>${T.styleLabel?` <span class="pill acc xs">${esc(T.styleLabel)}</span>`:T.fancy?' <span class="pill acc xs">Fancy</span>':T.modern?' <span class="pill acc xs">New</span>':""}<br><span class="xs muted">${T.widget?"Widget":"Section"} · ${T.sizes[0][0]}×${T.sizes[0][1]}, any size</span></span></label>`;
 // 0.7.1: the chosen kind is shown as it will look, at its first size, with this device's readings
 const r=await dialog({title:"Add a tile",wide:true,body:`<div class="tpick"><div class="addgrid"><div class="mcat">Standard</div>${std.map((x,i)=>card(x,i===0)).join("")}${fan.length?`<div class="mcat fancy-cat">Fancy</div>${fan.map(x=>card(x,false)).join("")}`:""}</div>
  <div class="tprev"><p class="xs muted">Preview</p><div id="tprev"></div></div></div>`,ok:"Add",
  init:d=>{const show=()=>{const x=d.querySelector('[name="type"]:checked');if(x)monPreview(d.querySelector("#tprev"),x.value)};d.addEventListener("change",show);show()}});
 const k=r&&r.type;if(!k)return;const T=TILES[k];
 const bottom=MG.tiles.reduce((a,t)=>Math.max(a,t.y+t.h),0);const nt={id:"t"+Date.now().toString(36),type:k,x:0,y:bottom,w:Math.min(T.sizes[0][0],MG.cols),h:T.sizes[0][1],hide:{}};
 // a widget goes into the first gap wide enough, beside the others, rather than on a new row
 for(let y=0;y<=bottom;y++){let done=false;for(let x=0;x+nt.w<=MG.cols;x++){if(!MG.tiles.some(o=>x<o.x+o.w&&o.x<x+nt.w&&y<o.y+o.h&&o.y<y+nt.h)){nt.x=x;nt.y=y;done=true;break}}if(done)break}
 MG.tiles.push(nt);saveLayout();route();toast(T.name+" added")};
ACT.monOpts=async()=>{const r=await dialog({title:"Monitor options",fields:[{key:"refresh",label:"Refresh every (seconds)",type:"number",value:S.prefs.refresh||2,min:1,max:60},{key:"units_temp",label:"Temperature unit",type:"select",value:S.prefs.units_temp||"C",options:[["C","°C"],["F","°F"]]},
  {key:"units",label:"Network speed",type:"select",value:S.prefs.units||"bits",options:[["bits","bits per second"],["bytes","bytes per second"]]},{key:"reset",label:"Reset this device's layout to the default",type:"check"}],ok:"Save",extra:matchMedia("(max-width:700px)").matches&&!S.phone?`<button class="btn" type="button" data-act="sysInfo" data-arg="${esc(S.node)}">${svg("info",16)}System info</button><button class="btn" type="button" data-act="metricsCheck" data-arg="${esc(S.node)}">Check metrics</button>`:""});
 if(!r)return;S.prefs.refresh=Math.max(1,+r.refresh||2);S.prefs.units_temp=r.units_temp;S.prefs.units=r.units;if(r.reset&&S.prefs.mon){delete S.prefs.mon[S.node];delete S.prefs.mon._default}await savePrefs();route()};

// ---------- phones on Monitor (0.6.9) ----------
// The chips list the site's phones after the PCs. A phone reports only while someone looks
// at it here: the page tells the site once a minute, and the phone sends a report every
// 10 minutes while that lasts (Update now asks at once). The timer next to the name shows
// how old the numbers are and when the next ones come.
function monChips(){const ph=(S.site.devices||[]).filter(d=>d.kind==="android"&&!d.staleOf&&(S.me.master||d.owner===S.me.user||can("devices.pair")));
 const c=nodeChips(x=>can("metrics.view",x.id));if(!ph.length)return c.replace(/aria-pressed="true"/g,S.phone?'aria-pressed="false"':'aria-pressed="true"');
 const pc=ph.map(d=>`<button class="chip" data-act="pickPhone" data-arg="${esc(d.id)}" aria-pressed="${d.id===S.phone}" title="Phone · ${esc(d.owner)}">${svg("phone",14)}${esc(d.name.split(" (")[0])}</button>`).join("");
 return (S.phone?c.replace(/aria-pressed="true"/g,'aria-pressed="false"'):c).replace('class="chips"','class="chips dtabs"').replace(/<\/div>$/,pc+"</div>")}
ACT.pickPhone=a=>{S.phone=a;route()};
function phoneTimer(){const st=PH.st,el=$("#ptimer");if(!st||el===NOWHERE)return;const now=Date.now()/1000,mmss=s=>{s=Math.max(0,Math.round(s));return Math.floor(s/60)+":"+String(s%60).padStart(2,"0")};
 el.innerHTML=st.waiting?`<span class="spin"></span> Asking the phone…${st.at?` · last ${mmss(now-st.at)} ago`:""}`:st.at?`Updated <b class="num">${mmss(now-st.at)}</b> ago · next in <b class="num">${mmss(Math.max(0,st.at+st.every-now))}</b>`:"No report yet"}
async function phoneMonitor(V){const d=(S.site.devices||[]).find(x=>x.id===S.phone);PH.dev=d;PH.st=null;
 const tools=MG.edit?`<button class="btn" data-act="monAdd">${svg("plus",16)}Add tile</button><button class="btn" data-act="monLayout">Choose tiles…</button><button class="btn ghost" data-act="monReset">Reset</button><button class="btn pri" data-act="monEdit">${svg("check",16)}Done</button>`
  :`<button class="btn" data-act="monEdit" title="Move, resize, add and remove tiles" aria-label="Edit">${svg("edit",16)}<span class="monl">Edit</span></button>`;
 V.innerHTML=head("Monitor",MG.edit?"Editing: drag tiles to move them, drag the corner to resize.":"Phones report every 10 minutes while someone looks at them here, to spare their battery.",tools)+monChips()+
  `<div class="row" style="gap:10px"><span class="ico">${svg("phone",18)}</span><b style="font-size:16px">${esc(d.name.split(" (")[0])}</b><span class="small muted" id="ptimer" aria-live="polite">…</span><button class="btn sm" data-act="phoneNow">${svg("refresh",14)}Update now</button><span class="xs muted">${esc(d.owner)}${d.appVersion?" · app "+esc(d.appVersion):""}</span></div>`+
  `<div class="banner hide" id="pwait" aria-live="polite"></div><div id="mgrid" class="mgrid${MG.edit?" editing":""}"></div>`;
 MG.tiles=monLayout().filter(t=>TILES[t.type]&&TILES[t.type].phone);MG.m=d.metrics||null;MG.err="";
 buildGrid();
 const g0=S.gen;const watch=async now=>{if(!liveFor(g0))return;try{const st=await api("/api/phone/watch","POST",{dev:d.id,now:!!now});if(!liveFor(g0)||S.phone!==d.id)return;PH.st=st;if(PH.st.metrics){MG.m=PH.st.metrics;MG.err=""}if(S.view==="monitor"&&S.phone===d.id){fillTiles();phoneTimer()}}catch(e){if(liveFor(g0)&&S.phone===d.id){MG.err=e.message;fillTiles()}}};
 ACT.phoneNow=()=>watch(true);
 // no readings yet: ask the phone at once instead of waiting for its next report
 let first=!MG.m;every(60000,()=>{watch(first);first=false});
 S.timers.push(setInterval(phoneTimer,1000));
 S.timers.push(setInterval(async()=>{try{const st=await api("/api/phone/report?dev="+encodeURIComponent(d.id));if(!liveFor(g0)||S.phone!==d.id)return;const fresh=!PH.st||st.at!==PH.st.at;PH.st=st;if(st.metrics&&fresh){MG.m=st.metrics;MG.err="";fillTiles()}phoneTimer()}catch(e){}},PH.st&&!PH.st.waiting?20000:5000))}

// a tile drawn on its own, for the pickers (0.7.1): this device's readings, or made-up ones
const SAMPLE_M={cpu:34,cores:[12,48,22,71,9,35,64,18,27,52,40,15],cpuHist:[20,24,22,30,45,38,33,36,52,40,34,31,28,35,44,39,34],threads:12,cpuName:"Sample processor",memTotal:16e9,memUsed:8.2e9,mem:{available:7.8e9},
 sensors:[{kind:"fan",hw:"Board",name:"CPU fan",value:1550},{kind:"temp",hw:"Intel CPU",name:"CPU Package",value:52},{kind:"load",hw:"GPU",name:"GPU Core",value:41}],sensorDriver:true,disks:[{mount:"C:",total:1e12,free:4.2e11}],rx:1.2e6,tx:2e5,adapters:[],uptime:86400*3,os:"windows",sys:{}};
const SAMPLE_TOP={cpu:[{name:"chrome",count:9,pct:12.4},{name:"Code",count:4,pct:6.1},{name:"dwm",count:1,pct:2.3},{name:"explorer",count:1,pct:1.2},{name:"Discord",count:5,pct:0.8}],
 gpu:[{name:"Game",count:1,pct:64},{name:"dwm",count:1,pct:7.5},{name:"chrome",count:2,pct:3.1}],
 net:[{name:"qbittorrent",count:1,pct:71,rate:9.1e6,rx:8.6e6,tx:5e5},{name:"chrome",count:9,pct:22,rate:2.8e6,rx:2.7e6,tx:1e5},{name:"OneDrive",count:1,pct:7,rate:9e5,rx:1e5,tx:8e5}],
 disk:[{name:"MsMpEng",count:1,pct:48,rate:4.2e7},{name:"chrome",count:9,pct:30,rate:2.6e7},{name:"System",count:1,pct:22,rate:1.9e7}]};
function monPreview(el,k){fancyEnsureCss();const T=TILES[k];if(!T||!el)return;const sz=T.sizes[0],p=px({x:0,y:0,w:sz[0],h:sz[1]}),m=MG.m||(S.phone?null:SAMPLE_M)||SAMPLE_M;let body="";const mt=MG.top;if(/^top/.test(baseType(k))&&!MG.top)MG.top=SAMPLE_TOP;try{body=T.draw(m,()=>true,{id:"preview",hide:{},w:sz[0],h:sz[1]})}catch(e){body=`<p class="xs muted">Shows live readings once added.</p>`}MG.top=mt;
 const k2=Math.min(1,340/p.width,300/p.height);
 el.innerHTML=`<div class="tprevbox" style="width:${p.width*k2}px;height:${p.height*k2}px"><section class="tile card${T.widget?" wdg":""}${T.fit?" fit":""}${T.fancy?" fancy "+T.fancy:""}" style="position:absolute;left:0;top:0;width:${p.width}px;height:${p.height}px;transform:scale(${k2});transform-origin:0 0"><header class="th"><h3>${esc(T.name)}</h3></header><div class="tb2">${body}</div></section></div><p class="xs muted" style="margin-top:6px">${sz[0]}×${sz[1]} squares${MG.m?"":" · sample readings"}</p>`}

// ---------- 0.7.6 ----------
// scroll bars: a tile whose content scrolls keeps a gap between the bar and its values;
// a to-do item too long for its row scrolls its text
function tileFit(el){const over=el.scrollHeight-el.clientHeight;el.classList.toggle("sc",over>4);el.classList.toggle("nosc",over>0&&over<=4);
 el.querySelectorAll(".tdx").forEach(x=>{const i=x.firstElementChild;if(!i)return;const over=i.scrollWidth-x.clientWidth;x.classList.toggle("ov",over>2);if(over>2){x.style.setProperty("--ov",-over+"px");x.style.setProperty("--ovs",Math.max(4,over/22)+"s")}})}
// Performance dashboard: the readings as stacked graphs, one under the other (CPU, memory,
// GPU or temperature), over the last minutes this page has seen
const DASHH={};
function dashStack(m,t){const id=(t&&t.id)||"x",h=DASHH[id]=DASHH[id]||{mem:[],third:[],at:0};
 const gl=gpuLoad(m),ct=cpuTemp(m),third=gl!=null?["GPU",gl,100,"#f59e0b",pct(gl)]:ct!=null?["Temp",ct,100,"#f97316",temp(ct)]:null;
 if(Date.now()-h.at>900){h.at=Date.now();h.mem.push(memPct(m));if(third)h.third.push(third[1]);if(h.mem.length>90)h.mem.shift();if(h.third.length>90)h.third.shift()}
 const row=(lbl,vals,max,col,val)=>`<div class="dstk"><span class="xs muted">${lbl}</span><div class="dstkg">${sparkSVG(vals,max,"dspark",col)}</div><span class="xs num">${val}</span></div>`;
 return `<div class="dashg dstack">${row("CPU",m.cpuHist||[],100,"#34d399",pct(m.cpu))}${row("RAM",h.mem,100,"#60a5fa",pct(memPct(m)))}${third?row(third[0],h.third,third[2],third[3],third[4]):""}</div>`}
// To-do list: tick items off, add with Enter, remove with ×. Saved with the layout.
// 0.7.7: the list has a title of its own (click it to edit), and each item can carry a note,
// opened by double-clicking or right-clicking the item's text (a mark shows which have one)
function todoHTML(t){const l=t.todo||[];
 return `<div class="todo" data-todo-tile="${esc(t.id)}"><input class="tdtitle" data-todo-title value="${esc(t.todoTitle||"")}" placeholder="Title" maxlength="80" aria-label="List title">${l.length?l.map((x,i)=>`<div class="tdr${x.d?" done":""}"><label class="chk"><input type="checkbox" data-todo-i="${i}" ${x.d?"checked":""}></label><div class="tdx" data-todo-note="${i}" title="${esc(x.t)}${x.n?"\n\n"+esc(x.n):""}\n(double-click or right-click: note)"><span>${esc(x.t)}</span></div>${x.n?`<span class="tdn" data-todo-note="${i}" title="Has a note">${svg("note",12)}</span>`:"<span></span>"}<button class="tdrm" data-todo-rm="${i}" aria-label="Remove" title="Remove">×</button></div>`).join(""):'<p class="xs muted">Nothing to do.</p>'}
  <input class="tdadd" data-todo-add placeholder="Add an item and press Enter" maxlength="300"></div>`}
function todoTile(el){const w=el.closest("[data-todo-tile]");return w&&MG.tiles.find(x=>x.id===w.dataset.todoTile)}
function todoRedraw(t){const el=document.querySelector(`[data-tile="${CSS.escape(t.id)}"] .tb2`);if(el){el.innerHTML=el._h=todoHTML(t);tileFit(el)}saveLayout()}
async function todoNote(t,i){const it=(t.todo||[])[i];if(!it)return;
 const r=await dialog({title:"Note · "+it.t.slice(0,60),body:`<p class="small" style="${it.d?"text-decoration:line-through;opacity:.6":""}">${esc(it.t)}</p>`,fields:[{key:"t",label:"Item",value:it.t,wide:true},{key:"n",label:"Note",type:"textarea",value:it.n||"",wide:true}],ok:"Save"});
 if(!r)return;const tt=(r.t||"").trim();if(tt)it.t=tt.slice(0,300);const n=(r.n||"").trim();if(n)it.n=n.slice(0,4000);else delete it.n;todoRedraw(t)}
document.addEventListener("change",e=>{const c=e.target.closest&&e.target.closest("[data-todo-i]");if(!c)return;const t=todoTile(c);if(!t)return;const it=(t.todo||[])[+c.dataset.todoI];if(it){it.d=c.checked;todoRedraw(t)}});
document.addEventListener("change",e=>{const c=e.target.closest&&e.target.closest("[data-todo-title]");if(!c)return;const t=todoTile(c);if(!t)return;const v=c.value.trim().slice(0,80);if(v)t.todoTitle=v;else delete t.todoTitle;saveLayout()});
document.addEventListener("click",e=>{const b=e.target.closest&&e.target.closest("[data-todo-rm]");if(!b)return;const t=todoTile(b);if(!t)return;t.todo.splice(+b.dataset.todoRm,1);todoRedraw(t)});
document.addEventListener("click",e=>{const b=e.target.closest&&e.target.closest(".tdn[data-todo-note]");if(!b)return;const t=todoTile(b);if(t)todoNote(t,+b.dataset.todoNote)});
for(const ev of["dblclick","contextmenu"])document.addEventListener(ev,e=>{const x=e.target.closest&&e.target.closest(".tdx[data-todo-note]");if(!x||MG.edit)return;const t=todoTile(x);if(!t)return;e.preventDefault();e.stopPropagation();todoNote(t,+x.dataset.todoNote)},true);
document.addEventListener("keydown",e=>{const i=e.target.closest&&e.target.closest("[data-todo-title]");if(i&&e.key==="Enter"){e.preventDefault();i.blur()}});
document.addEventListener("keydown",e=>{const i=e.target.closest&&e.target.closest("[data-todo-add]");if(!i||e.key!=="Enter")return;e.preventDefault();const v=i.value.trim();if(!v)return;const t=todoTile(i);if(!t)return;
 (t.todo=t.todo||[]).push({t:v,d:false});i.value="";todoRedraw(t);const n=document.querySelector(`[data-tile="${CSS.escape(t.id)}"] [data-todo-add]`);if(n)n.focus()});
// double-click a tile for more about it. Storage tiles open the treemap of what fills the disk.
document.addEventListener("dblclick",e=>{const tile=e.target.closest&&e.target.closest(".mgrid .tile[data-tile]");if(!tile||MG.edit||e.target.closest("input,button,a,label,textarea"))return;
 const t=MG.tiles.find(x=>x.id===tile.dataset.tile);if(!t)return;e.preventDefault();tileDetail(t)});
async function tileDetail(t){const m=MG.m,T=TILES[t.type],n=nodeById(S.node);if(!T)return;
 // a phone's tile opens that phone's readings, larger (it used to open System info of the PC picked before)
 if(S.phone){const pn=((PH.dev||{}).name||"Phone").split(" (")[0]+" · "+tileTitle(t,T);if(!m){toast("No report from this phone yet");return}
  if(t.type==="pnote"||t.type==="pclock")return;
  let body;try{body=T.draw(m,()=>true,Object.assign({},t,{w:Math.max(3,T.sizes[0][0]),h:Math.max(2,T.sizes[0][1])}))}catch(e){body=""}
  if(t.type!=="pdevice")body+=`<hr>`+TILES.pdevice.draw(m);
  await dialog({title:pn,wide:true,cancel:"Close",body:`<div class="col tdetail">${body||'<p class="small muted">Nothing more to show.</p>'}</div>`,init:d=>unitWrap(d)});return}
 if(!m)return;const nm=(n?n.name:"")+" · "+tileTitle(t,T);
 const disks=(m.disks||[]).filter(d=>d.total),bt=baseType(t.type);
 if(/^(disks|pstorage|pstoreGauge)$/.test(bt)||(bt==="bars"&&disks.length)){
  if(S.phone||!disks.length){toast("No disks to show");return}
  if(!can("users.manage","*")){await dialog({title:nm,cancel:"Close",body:disks.map(d=>`<div class="li"><span><b>${esc(d.name)}</b> ${esc(d.label||"")}</span><span class="small">${bytes(d.total-d.free)} of ${bytes(d.total)}</span></div>${barHTML(100*(d.total-d.free)/d.total)}`).join("")});return}
  const pick=disks.length===1?disks[0]:await new Promise(res=>{dialog({title:"Which disk? · "+nm,cancel:"Close",body:`<p class="small muted">The treemap shows what fills it: each box is as big as the space it takes.</p><div class="col" style="gap:6px">${disks.map((d,i)=>`<button class="btn" type="button" data-dpick="${i}" style="justify-content:space-between"><span><b>${esc(d.name)}</b> ${esc(d.label||"")}</span><span class="small muted">${bytes(d.total-d.free)} used of ${bytes(d.total)}</span></button>`).join("")}</div>`,
   init:d=>d.addEventListener("click",ev=>{const b=ev.target.closest("[data-dpick]");if(b){ev.preventDefault();res(disks[+b.dataset.dpick])}})}).then(()=>res(null))});
  if(pick)usageOpen({kind:"disk",node:S.node,path:m.os==="windows"?pick.name+"\\":pick.name});return}
 let body="";
 const kv=l=>`<dl class="kv">${l.map(([k,v])=>`<dt>${esc(k)}</dt><dd>${v}</dd>`).join("")}</dl>`;
 if(/^(cpu|cpuRing|cpuGauge|coreGrid)$/.test(bt))body=`<div class="big">${pct(m.cpu)}</div>${sparkSVG(m.cpuHist,100,"chart")}<p class="small muted">${esc(m.cpuName||"")}${m.threads?" · "+m.threads+" threads":""}</p><div class="cores">${(m.cores||[]).map((c,i)=>`<div class="bar" title="Thread ${i+1}: ${pct(c)}"><i style="width:${c}%"></i></div>`).join("")}</div>`;
 else if(/^(mem|memRing|memGauge)$/.test(bt))body=`<div class="big">${bytes(m.memUsed)} <span class="small muted">of ${bytes(m.memTotal)}</span></div>${barHTML(memPct(m))}${kv([["In use",pct(memPct(m))],["Free",bytes(m.memTotal-m.memUsed)]].concat(m.swapTotal?[["Page file / swap",bytes(m.swapUsed||0)+" of "+bytes(m.swapTotal)]]:[]))}`;
 else if(/^(temps|hottest|sensor)$/.test(bt))body=kv(sensorsOf(m,"temp").filter(s=>s.value>0&&s.value<150).sort((a,b)=>b.value-a.value).map(s=>[s.name+" · "+s.hw,`<span class="${s.value>85?"crit":s.value>70?"warn":""}">${temp(s.value)}</span>`]));
 else if(/^(fans|fanRing)$/.test(bt))body=kv(sensorsOf(m,"fan").map(s=>[s.name+" · "+s.hw,Math.round(s.value)+" rpm"]));
 else if(bt==="gpu")body=`<div class="big">${[gpuTemp(m)!=null?temp(gpuTemp(m)):"",gpuLoad(m)!=null?pct(gpuLoad(m)):""].filter(Boolean).join(" · ")||"–"}</div>`+kv(gpuSensors(m).map(s=>[s.name+" ("+s.kind+")",sensorVal(s)]));
 else if(/^(net|speed)$/.test(bt))body=`<div class="big">↓ ${fmtRate(m.rx)} ↑ ${fmtRate(m.tx)}</div>`+kv((m.adapters||[]).map(x=>[x.name,(x.up?`↓ ${fmtRate(x.rx)} ↑ ${fmtRate(x.tx)}`:'<span class="muted">down</span>')+(x.ip?` · ${esc(x.ip)}`:"")]));
 else if(bt==="procs")body=kv((m.procs||m.top||[]).slice(0,25).map(p=>[p.name,`${pct(p.cpu||0)} · ${bytes(p.mem||0)}`]));
 else if(t.type==="todo"){const l=t.todo||[];body=`${t.todoTitle?`<h3>${esc(t.todoTitle)}</h3>`:""}<p class="small">${l.filter(x=>x.d).length} of ${l.length} done</p>`+l.map(x=>`<div><p class="small" style="${x.d?"text-decoration:line-through;opacity:.6":""}">${x.d?"☑":"☐"} ${esc(x.t)}</p>${x.n?`<p class="xs muted" style="white-space:pre-wrap;margin-left:22px">${esc(x.n)}</p>`:""}</div>`).join("")}
 else{ACT.sysInfo&&ACT.sysInfo(S.node);return}
 await dialog({title:nm,wide:true,cancel:"Close",body:`<div class="col">${body||'<p class="small muted">Nothing more to show.</p>'}</div>`})}

// ---------- 0.9.2: Wake on LAN widget ----------
// One device per widget (tile menu › Show): another Cluster Node, or one of the other devices
// saved for Wake-on-LAN. Pressing it asks first, then sends the wake like Home does.
function wakeTargets(){return (S.site.nodes||[]).filter(n=>n.id!==S.node&&can("power.wake",n.id)).map(n=>({id:n.id,name:n.name,node:n})).concat((S.site.wakeDevices||[]).map(d=>({id:d.id,name:d.name})))}
function wakeTileHTML(t){const l=wakeTargets(),d=t.pick&&l.find(x=>x.id===t.pick);
 // widgets hide their title bar, so the title (the device's name, or "Action Tunnel - WoL") leads the text
 if(!d)return `<div class="wolw"><div class="wolin"><button class="wolnew" data-act="monTile" data-arg="${esc(t.id)}" title="Choose the device this button wakes" aria-label="Choose a device to wake">${svg("plus",22)}</button><span class="wolt"><b>Action Tunnel - WoL</b><span class="woll muted">${l.length?"Press + to choose a device":"No device set up for Wake-on-LAN"}</span></span></div></div>`;
 const n=d.node,st=wolState(d),slp=st==="on"&&canSleepNow(n),lbl=slp?"Awake · press to sleep":st==="on"?"Awake":st==="waking"?(n&&n.waking&&n.waking.state==="waking"?wakeCd(n.waking.at,n.waking.avg||n.wakeAvg||0):"Waking…"):n&&n.noWake?"Wake-on-LAN off":n?offLabel(n):"Off";
 return `<div class="wolw"><div class="wolin"><button class="pwrb ${st}" data-act="${slp?"sleep":"wakeAsk"}" data-arg="${esc(d.id)}" ${slp?'style="cursor:pointer"':""} ${st==="on"&&!slp?'aria-disabled="true"':""} title="${slp?"Sleep "+esc(d.name):st==="on"?esc(d.name)+" is awake":"Wake "+esc(d.name)}" aria-label="${slp?"Sleep":"Wake"} ${esc(d.name)}"><img src="${window.AT_BASE?window.AT_BASE+"?p=":""}/assets/wol-${st==="on"?"awake":"asleep"}.png" alt=""></button><span class="wolt"><b title="${esc(d.name)}">${esc(d.name)}</b><span class="woll ${st==="on"?"good":st==="waking"?"warn":"crit"}"${n&&n.waking&&n.waking.state==="waking"&&st==="waking"?` data-wakecd="${n.waking.at}" data-wakeavg="${n.waking.avg||n.wakeAvg||0}"`:""}>${esc(lbl)}</span></span></div></div>`}
// awake (online), waking (the cluster says so, or pressed here in the last 3 minutes) or off
MG.woke=MG.woke||{};
function wolState(d){const n=d.node;if(n&&n.online){delete MG.woke[d.id];return "on"}
 if((n&&n.waking&&n.waking.state==="waking")||Date.now()-(MG.woke[d.id]||0)<180000)return "waking";return "off"}
ACT.wakeAsk=async a=>{const d=wakeTargets().find(x=>x.id===a);if(!d)return;if(navigator.vibrate)navigator.vibrate(15);if(d.node&&d.node.online){toast(d.name+" is already awake");return}
 if(!await confirmDo(`Wake <b>${esc(d.name)}</b>? A Wake-on-LAN packet is sent to it from the devices on its network.${d.node&&d.node.wakeAvg?` It usually takes about ${d.node.wakeAvg} seconds to respond.`:""}`,"Wake"))return;
 MG.woke[a]=Date.now();if(S.view==="monitor"&&MG.m)fillTiles();try{await ACT.wake(a)}catch(e){delete MG.woke[a];toast(e.message);if(S.view==="monitor"&&MG.m)fillTiles()}};

// ---------- Single-tile pop-out ("#/pop/tile/<node>/<tileId>") & tile right-click menu ----------
document.addEventListener("contextmenu",e=>{if(S.view!=="monitor"&&S.view!=="tile")return;
 if(e.target.closest("input,textarea,.tdx[data-todo-note]"))return;
 const tileEl=e.target.closest(".mgrid .tile[data-tile]");if(!tileEl)return;
 const t=MG.tiles.find(x=>x.id===tileEl.dataset.tile);if(!t)return;
 e.preventDefault();e.stopPropagation();
 const prev=document.getElementById("fctx");if(prev)prev.remove();
 const it=[];
 if(!(POP&&POP.kind==="tile"))it.push({icon:"popout",label:"Pop out tile",fn:()=>ACT.popOut("tile/"+monKey()+"/"+t.id)});
 it.push({icon:"settings",label:"Tile options…",fn:()=>ACT.monTile(t.id)});
 if(MG.edit&&!MG.single)it.push(null,{icon:"x",label:"Remove tile",cls:"crit",fn:()=>ACT.monRemove(t.id)});
 const m=document.createElement("div");m.id="fctx";m.className="ctxmenu";m.setAttribute("role","menu");
 m.innerHTML=it.map((x,n)=>x?`<button role="menuitem" data-n="${n}" class="${x.cls||""}">${svg(x.icon,16)}<span>${esc(x.label)}</span></button>`:'<hr>').join("");
 document.body.appendChild(m);const r=m.getBoundingClientRect();
 m.style.left=Math.max(8,Math.min(e.clientX,innerWidth-r.width-8))+"px";
 m.style.top=Math.max(8,Math.min(e.clientY,innerHeight-r.height-8))+"px";
 const close=()=>{const x=document.getElementById("fctx");if(x)x.remove()};
 m.onclick=ev=>{const b=ev.target.closest("[data-n]");if(!b)return;close();Promise.resolve(it[+b.dataset.n].fn()).catch(err=>toast(err.message))};
 const f=m.querySelector("button");m.dataset.t=Date.now();if(f)f.focus({preventScroll:true});
 m.onkeydown=ev=>{const bs=[...m.querySelectorAll("button")],k2=bs.indexOf(document.activeElement);if(ev.key==="ArrowDown"){ev.preventDefault();(bs[k2+1]||bs[0]).focus()}else if(ev.key==="ArrowUp"){ev.preventDefault();(bs[k2-1]||bs[bs.length-1]).focus()}else if(ev.key==="Escape")close()}});

VIEWS.tile=V=>{const raw=POP?POP.arg:(S.sub||""),slash=raw.indexOf("/");
 const key=slash>0?raw.slice(0,slash):raw,tid=slash>0?raw.slice(slash+1):"";
 const isPhone=key.startsWith("p:");
 if(isPhone){S.phone=key.slice(2)}else{S.phone=null;if(key&&nodeById(key))S.node=key}
 MG.single=tid;MG.edit=false;
 const all=monLayout(),t=all.find(x=>x.id===tid&&TILES[x.type]);
 if(!t){V.innerHTML='<p class="empty">This tile was removed from Monitor.</p>';return}
 const T=TILES[t.type];
 V.innerHTML='<div id="mgrid" class="mgrid singletile"></div>';
 MG.tiles=[t];MG.m=null;MG.err="";MG.hist=null;MG.procs=null;
 buildGrid();
 if(POP){POP.tileTitle=t.title||T.name;const pb=$("#popbar");if(pb!==NOWHERE){pb.dataset.t="";popShell()}popApply()}
 if(WV){const p=px(t);WV.postMessage("win:fit:"+Math.max(220,p.width+24)+":"+Math.max(180,p.height+64))}
 const g0=S.gen;
 if(isPhone){const d=(S.site.devices||[]).find(x=>x.id===S.phone);PH.dev=d;PH.st=null;
  MG.m=(d&&d.metrics)||null;MG.err=MG.m?"":"No report from this phone yet.";fillTiles();
  const watch=async now=>{if(!liveFor(g0))return;try{const st=await api("/api/phone/watch","POST",{dev:S.phone,now:!!now});if(!liveFor(g0))return;PH.st=st;if(PH.st.metrics){MG.m=PH.st.metrics;MG.err="";fillTiles()}}catch(e){if(liveFor(g0)){MG.err=e.message;fillTiles()}}};
  every(60000,()=>watch(false));return}
 const n=nodeById(S.node);
 if(!n||!n.online){$("#mgrid").outerHTML=`<div class="card"><p class="muted">${esc(n?n.name:"This device")} is asleep or offline.</p></div>`;return}
 const want=S.node;
 every(Math.max(1,+S.prefs.refresh||2)*1000,async()=>{let m,err="";try{m=await nodeApi("/api/metrics");if(!m||m.cpu===undefined)throw new Error("The device sent no readings.");if(m.node&&m.node!==want)throw new Error(nodeName(m.node)+" answered instead")}catch(e){err="No metrics from "+nodeName(want)+": "+e.message;m=null}
  if(!liveFor(g0)||S.node!==want)return;MG.m=m;MG.err=err;if(S.view==="tile")fillTiles()});
 const tk=({topCpu:"cpu",topGpu:"gpu",topNet:"net",topDisk:"disk"})[t.type];
 if(tk)every(Math.max(3,+S.prefs.refresh||2)*1000,async()=>{let r;try{r=await nodeApi("/api/top?n=5&k="+tk)}catch(e){r={cpuError:e.message,gpuError:e.message,netError:e.message,diskError:e.message}}if(!liveFor(g0)||S.node!==want)return;MG.top=r;if(S.view==="tile"&&MG.m)fillTiles()});
 if(baseType(t.type)==="procs")every(4000,async()=>{try{const p=(await nodeApi("/api/processes")).procs;if(liveFor(g0)){MG.procs=p;if(MG.m)fillTiles()}}catch(e){}});
 if(baseType(t.type)==="history")every(300000,async()=>{try{const h=await nodeApi("/api/history?hours=24");if(!liveFor(g0))return;MG.hist=h;fillTiles()}catch(e){}})};
ACT.recheckHw=async(a,b)=>{if(b){b.disabled=true;b.textContent="Checking…"}try{await api("/api/recheck","POST",{},S.node);toast("Checked. The readings update in a moment.")}catch(e){toast(e.message,6000)}if(b){b.disabled=false;b.textContent="Check again"}};
