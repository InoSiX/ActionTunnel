"use strict";
// Tools, Connectors

// The device row starts with a Cluster chip (as in Settings): what concerns every device
// together, the home network's devices and duplicate files across it (sub "cluster/...").
const toolsClusterTabs=()=>[["lan","Local Network Discovery",canAny("net.diag")||can("devices.config","*")],["dupes","Duplicate files",canAny("files.read")]].filter(x=>x[2]).map(x=>["cluster/"+x[0],x[1]]);
function toolsChips(cl,dupes){const h=nodeChips(dupes?x=>can("files.read",x.id):x=>x.online).replace(/data-act="pick"/g,'data-act="toolsDev"');
 const chip=`<button class="chip" data-act="toolsCluster" aria-pressed="${cl}" title="Tools for the whole cluster">${svg("hub",14)}<b>Cluster</b></button><span style="border-left:1px solid var(--line);margin:0 2px"></span>`;
 return (cl?h.replace(/aria-pressed="true"/g,'aria-pressed="false"'):h).replace(/class="chips[^"]*"/,'class="chips dtabs"').replace('aria-label="Device">','aria-label="Device">'+(toolsClusterTabs().length?chip:""))}
ACT.toolsCluster=()=>go("tools/cluster/"+(S.sub.endsWith("dupes")?"dupes":"lan"));
ACT.toolsDev=a=>{setNode(a);const t=S.sub.startsWith("cluster")?(S.sub.endsWith("dupes")?"dupes":"network"):S.sub||"network";go("tools/"+t+"?node="+encodeURIComponent(a))};
VIEWS.tools=V=>{let t=S.sub||"network",n=nodeById(S.node);if(t==="watch"){go("activities/media");return}if(t==="play"){go("activities/play");return}if(t==="lan"){location.replace("#/tools/cluster/lan");return}
 if(t==="cluster"||t.startsWith("cluster/")){toolsCluster(V);return}
 const tl=[["network","Diagnostics"],["adapters","Adapters and connections"],["wol","Wake diagnostics"],["usage","Disk usage"],["dupes","Duplicate files"],["usb","USB over IP"],["dnsfix","DNS troubleshooter"],["shell","Shell"],["scripts","Scripts"],["logs","Logs and updates"]];
 V.innerHTML=head("Tools",`Network diagnostics, a shell, scripts and logs · run from ${esc(n?n.name:"")}`)+toolsChips(false,t==="dupes")+tabs(tl,t)+`<div id="tv" class="col" style="gap:16px"></div>`;
 const el=$("#tv");if(!n||!n.online&&t!=="dupes"){el.innerHTML='<p class="empty">This device is asleep.</p>';return}
 ({network:toolsNet,adapters:toolsAdapters,wol:toolsWol,usage:toolsUsage,dupes:toolsDupes,play:toolsPlay,usb:toolsUsb,dnsfix:toolsDnsFix,watch:toolsWatch,shell:toolsShell,scripts:toolsScripts,logs:toolsLogs}[t]||toolsNet)(el,n)};
// discovery is scanned from the device last picked, or another that is awake
function toolsCluster(V){const tl=toolsClusterTabs(),t=(tl.find(x=>x[0]===S.sub)||tl[0]||[""])[0],dupes=t==="cluster/dupes";
 let n=nodeById(S.node);if(!dupes&&(!n||!n.online)){const me=nodeById(S.me.node),on=me&&me.online?me:S.site.nodes.find(x=>x.online);if(on){setNode(on.id);n=on}}
 V.innerHTML=head("Tools",dupes?"Files kept more than once across every device":`The devices on your network · scanned from ${esc(n?n.name:"")}`)+toolsChips(true,dupes)+tabs(tl,t)+`<div id="tv" class="col" style="gap:16px"></div>`;
 const el=$("#tv");if(dupes)toolsDupes(el,null);else if(!t)el.innerHTML='<p class="empty">Nothing here for your account.</p>';else if(!n||!n.online)el.innerHTML='<p class="empty">This device is asleep.</p>';else toolsLan(el)}
// Cluster was a page of its own in 1.0.7: its links still open
VIEWS.cluster=()=>location.replace("#/tools/cluster/"+(S.sub==="dupes"?"dupes":"lan"));
function toolsNet(el,n){const others=S.site.nodes.filter(x=>x.id!==n.id&&x.online);
 // four boxes of one size (0.6.9): same height, the form on top, the buttons in one row, the result filling the rest
 el.innerHTML=`<div class="dgrid">
 <section class="card dbox"><h3>Ping and traceroute</h3><form class="row end nowrap" id="fping"><label class="f">Host<input name="host" required placeholder="192.168.1.1 or example.com"></label><label class="f dnum">Count<input name="count" type="number" value="4" min="1" max="100"></label></form>
 <div class="row"><button class="btn pri" data-act="tping">Ping</button><button class="btn" data-act="ttrace">Trace</button></div><pre id="oping" class="dout">No result yet</pre></section>
 <section class="card dbox"><h3>Port check</h3><form class="row end nowrap" id="fport"><label class="f">Host<input name="host" required placeholder="192.168.1.20"></label><label class="f dnum">Port<input name="port" type="number" min="1" max="65535" placeholder="443"></label></form>
 <div class="row"><button class="btn pri" data-act="tport">Check</button><button class="btn" data-act="tscan">Scan common ports</button></div><div id="oport" class="dout small muted">No result yet</div></section>
 <section class="card dbox"><h3>DNS lookup</h3><form class="row end nowrap" id="fdns"><label class="f">Name or address<input name="name" required placeholder="example.com"></label><label class="f dnum">Record<select name="type">${["A","AAAA","MX","TXT","NS","CNAME","SRV","PTR"].map(x=>`<option>${x}</option>`).join("")}</select></label>${S.adv?`<label class="f">DNS server<input name="server" placeholder="1.1.1.1"></label>`:""}</form>
 <div class="row"><button class="btn pri" data-act="tdns">Look up</button></div><pre id="odns" class="dout">No result yet</pre></section>
 <section class="card dbox"><h3>Speed test between devices</h3>${others.length?`<form class="row end" onsubmit="return false"><label class="f">Source<select id="spsrc" data-change="spSrc">${S.site.nodes.filter(x=>x.online&&can("net.diag",x.id)).map(x=>`<option value="${esc(x.id)}" ${x.id===n.id?"selected":""}>${esc(x.name)}</option>`).join("")}</select></label><span class="acc" style="align-self:center;padding-top:16px">${svg("transfers",18)}</span><label class="f">Destination<select id="spfrom">${others.map(x=>`<option value="${esc(x.id)}">${esc(x.name)}</option>`).join("")}</select></label><label class="f dnum">Size (MB)<input id="spmb" type="number" value="200" min="10" max="2000"></label></form>
  <div class="row"><button class="btn pri" data-act="tspeed">Run</button><label class="chk small"><input type="checkbox" id="spup" checked><span>Upload too</span></label></div>`:'<p class="small muted">No other device is online.</p>'}<div id="ospeed" class="dout" aria-live="polite"><p class="small muted">Measures throughput from another device to ${esc(n.name)}, to explain a slow transfer.</p></div></section></div>
  ${can("users.manage",n.id)?`<section class="card" id="memdiag"><div class="row between"><h3>Memory &amp; Go heap</h3><div class="row"><button class="btn sm" data-act="memDiagRefresh">${svg("refresh",14)}Refresh</button><button class="btn sm" data-act="memPprofDown">${svg("download",14)}Heap profile (pprof)</button></div></div><div id="omemdiag"><p class="small muted">Loading…</p></div></section>`:""}`;
 if(can("users.manage",n.id))ACT.memDiagRefresh()}
ACT.memDiagRefresh=async()=>{const o=$("#omemdiag");if(o===NOWHERE)return;
 try{const r=await nodeApi("/api/diag/memory");const sys=r.system||{},ext=sys.extra||{},g=r.go||{},procs=(r.topProcs||[]).slice(0,5);
  const ramPct=sys.total?Math.round(100*sys.used/sys.total):0,swPct=ext.swapTotal?Math.round(100*ext.swapUsed/ext.swapTotal):0;
  o.innerHTML=`<dl class="kv"><dt>System RAM</dt><dd>${bytes(sys.used||0)} of ${bytes(sys.total||0)} (${ramPct}%)</dd>${ext.swapTotal?`<dt>Swap</dt><dd>${bytes(ext.swapUsed||0)} of ${bytes(ext.swapTotal)} (${swPct}%)</dd>`:""}<dt>Action Tunnel Go heap</dt><dd>In-use ${bytes(g.heapInuse||0)} · Alloc ${bytes(g.heapAlloc||0)}${g.limit?` · Limit ${bytes(g.limit)}`:""} · ${g.goroutines||0} goroutines</dd>${r.diagFile?`<dt>Saved snapshot</dt><dd class="mono small">${esc(r.diagFile)}</dd>`:""}</dl>
  ${(g.topSites||[]).length?`<p class="xs muted" style="margin-top:8px"><b>Top Go heap sites:</b> ${g.topSites.slice(0,4).map(esc).join(" · ")}</p>`:""}
  ${procs.length?`<div class="scroll" style="margin-top:8px"><table><thead><tr><th>Process</th><th>PID</th><th>RSS</th><th>Swap</th><th>Virt</th></tr></thead><tbody>${procs.map(p=>`<tr><td><b>${esc(p.name)}</b>${p.user?` <span class="xs muted">${esc(p.user)}</span>`:""}</td><td class="num">${p.pid}</td><td class="num">${bytes(p.rss||0)}</td><td class="num">${p.swap?bytes(p.swap):"—"}</td><td class="num">${p.virt?bytes(p.virt):"—"}</td></tr>`).join("")}</tbody></table></div>`:""}`;
 }catch(e){o.innerHTML=`<p class="small muted">${esc(e.message)}</p>`}};
ACT.memPprofDown=async()=>{const node=S.node,hdr={"X-AT":"1"};if(node&&S.me&&node!==S.me.node)hdr["X-AT-Node"]=node;
 const r=await fetch("/api/diag/pprof/heap",{headers:hdr,credentials:"same-origin"});if(!r.ok)throw new Error("Could not download heap profile ("+r.status+")");
 const b=await r.blob(),u=URL.createObjectURL(b),a=document.createElement("a");a.href=u;a.download=`actiontunnel-${nodeName(node)||"node"}-heap.pb.gz`;a.click();setTimeout(()=>URL.revokeObjectURL(u),5000)};
ACT.tping=async()=>{const d=formValues($("#fping"));$("#oping").textContent="Running…";const r=await nodeApi("/api/tools/ping","POST",{host:d.host,count:+d.count});$("#oping").textContent=r.output||"No reply"};
ACT.ttrace=async()=>{const d=formValues($("#fping"));$("#oping").textContent="Tracing… (up to a minute)";const r=await nodeApi("/api/tools/trace","POST",{host:d.host});$("#oping").textContent=r.output};
ACT.tport=async()=>{const d=formValues($("#fport"));const r=await nodeApi("/api/tools/port","POST",{host:d.host,port:+d.port});$("#oport").innerHTML=r.open?`<span class="good">Open</span> · answered in ${r.ms} ms ${r.service?"· "+esc(r.service):""}`:`<span class="warn">Closed or unreachable</span> · ${esc(r.detail)}`};
ACT.tscan=async()=>{const d=formValues($("#fport"));$("#oport").textContent="Scanning…";const r=await nodeApi("/api/tools/scan","POST",{host:d.host});$("#oport").innerHTML=r.open.length?`<table><tbody>${r.open.map(p=>`<tr><td class="num">${p.port}</td><td>${esc(p.service)}</td><td class="good">Open</td></tr>`).join("")}</tbody></table>`:`None of ${r.checked} common ports answered.`};
ACT.tdns=async()=>{const d=formValues($("#fdns"));const r=await nodeApi("/api/tools/dns","POST",d);$("#odns").textContent=r.ok?r.results.join("\n")+`\n\nAnswered in ${r.ms} ms${r.server?" by "+r.server:""}`:"No answer: "+r.detail};
// The speed test runs on the device and is followed live: latency, then the download
// from the other device and the upload to it, with a progress bar and the rate so far.
ACT.spSrc=v=>{const d=$("#spfrom"),keep=d.value;d.innerHTML=S.site.nodes.filter(x=>x.online&&x.id!==v).map(x=>`<option value="${esc(x.id)}" ${x.id===keep?"selected":""}>${esc(x.name)}</option>`).join("")};
ACT.tspeed=async()=>{const o=$("#ospeed"),btn=$("[data-act=tspeed]"),src=($("#spsrc").value||S.node),dst=$("#spfrom").value;if(!dst||dst===src){toast("Choose two different devices");return}
 // 0.7.4: the test runs on the destination and pulls from the source, so "Source › Destination" is measured as asked
 const from=src,node=dst;btn.disabled=true;
 const mbps=v=>S.prefs.units==="bytes"?(v/8).toFixed(v<80?1:0)+" MB/s":(v<10?v.toFixed(1):Math.round(v))+" Mb/s";
 const show=(t)=>{const p=t.total?Math.min(100,100*t.bytes/t.total):0;const ph={latency:"Checking latency and the route…",download:`${esc(nodeName(src))} › ${esc(nodeName(dst))}`,upload:`${esc(nodeName(dst))} › ${esc(nodeName(src))} (the other way)`,done:"Done",error:"Stopped"}[t.phase]||esc(t.phase);
  const route=(t.route||[]).length?`<div class="small"><b>Route</b> <span class="xs muted">(as seen from ${esc(nodeName(dst))})</span><ol class="route">${t.route.map(h=>`<li><b>${esc(h.from)}</b> › <b>${esc(h.to)}</b><br><span class="xs muted">${esc(h.kind)}${h.addr?` · <span class="mono">${esc(h.addr)}</span>`:""}</span></li>`).join("")}</ol></div>`:"";
  o.innerHTML=`<div class="col" style="gap:6px;font-size:14px"><div class="row between"><b>${ph}</b><span class="small muted">${t.seconds?dur(t.seconds):""}</span></div>
  ${["download","upload"].includes(t.phase)?`<div class="bar"><i style="width:${p}%"></i></div><div class="row between small"><span>${bytes(t.bytes)} of ${bytes(t.total)}</span><span class="num">${mbps(t.mbps)}</span></div>`:""}
  <dl class="kv">${t.latencyMs?`<dt>Latency</dt><dd class="num">${t.latencyMs.toFixed(1)} ms</dd>`:""}${t.down?`<dt>${esc(nodeName(src))} › ${esc(nodeName(dst))}</dt><dd class="num" style="font-size:20px">${mbps(t.down)}</dd>`:""}${t.up?`<dt>${esc(nodeName(dst))} › ${esc(nodeName(src))}</dt><dd class="num" style="font-size:20px">${mbps(t.up)}</dd>`:""}</dl>${route}
  ${t.error?`<p class="small ${t.phase==="error"?"crit":"warn"}">${esc(t.error)}</p>`:""}</div>`};
 show({phase:"latency"});
 try{const r=await api("/api/tools/speed","POST",{target:from,mb:+$("#spmb").value,up:$("#spup").checked},node);
  for(;;){await new Promise(z=>setTimeout(z,400));const t=await api("/api/tools/speed?id="+r.id,"GET",undefined,node);show(t);if(t.phase==="done"||t.phase==="error")break}}
 catch(e){o.innerHTML=`<p class="small crit">${esc(e.message)}</p>`}finally{btn.disabled=false}};
function toolsLan(el){const cfg=can("devices.config","*");el.innerHTML=`<details class="card fold"><summary><h3>Devices on this network</h3>${svg("chev",16)}</summary><div class="row" style="justify-content:flex-end"><button class="btn" data-act="tlan">${svg("refresh",16)}Scan again</button></div><div id="olan" class="scroll"><p class="empty">Scanning the network… (about 10 seconds)</p></div></details>
 ${cfg?`<details class="card fold"><summary><h3>Announced to the home network</h3>${svg("chev",16)}</summary><div class="row" style="justify-content:flex-end"><button class="btn primary" data-act="tannsave">Save</button></div><p class="small muted">These devices show in Windows' Network view (File Explorer › Network) on every PC of the home network. Action Tunnel devices announce themselves; the Cluster Master announces the others for them. Untick a device to keep it out, or type another Announced name. Devices without a web page whose name is only a UUID (cast targets, smart plugs) start unticked. Computers keep their network name so \\\\NAME still opens; the announced name becomes their description. Kind is guessed from the name, maker and model, and tells Windows which Category to group the device under. The Cluster Master asks each device who made it and which model it is; <b>Edit details</b> corrects what it gets wrong. In Windows, the device's <b>Device webpage</b> shows its own IP and MAC address (for a device the Cluster Master announces, Windows' properties show the Cluster Master's there).</p>
 <label class="chk small"><input type="checkbox" data-act="tannounce" data-arg="netSelfAnnounceOff" ${(S.site.settings||{}).netSelfAnnounceOff?"":"checked"}><span>Action Tunnel devices announce themselves</span></label><label class="chk small"><input type="checkbox" data-act="tannounce" data-arg="netAnnounceOff" ${(S.site.settings||{}).netAnnounceOff?"":"checked"}><span>Cluster Master announces devices that don't announce themselves</span></label><div id="oann"><p class="empty">Loading…</p></div></details>`:""}
 <details class="card fold"><summary><h3>Network names</h3>${svg("chev",16)}</summary><div class="row" style="justify-content:flex-end"><button class="btn" data-act="tnames" data-arg="1">${svg("refresh",16)}Browse now</button></div><p class="small muted" id="onamesI">The Cluster Master is the master browser: every 30 minutes it asks each address for its name over NetBIOS, mDNS and the router's DNS (dnsmasq), and reads the DHCP names an ASUS router gives out ${asusBadge()}. In between, every five minutes, it asks only addresses that just joined the network, so new devices still show up quickly.</p><div id="onames" class="scroll"><p class="empty">Loading…</p></div></details>`;ACT.tlan();ACT.tnames();asusLinked().then(()=>{const b=$("#onamesI .asusb");if(b)b.outerHTML=asusBadge()})}
// Local Network Discovery: which devices are announced, and under which name (netannounce.go annRow)
// both lists (with and without a web page) share one set of columns and widths so they line up;
// Select all / Deselect all sit on the left, over the checkboxes they change
// maker (with its website) and model; a bare chip maker is named as such, not as the maker
const devMade=(d,maker)=>{const link=(t,u)=>/^https?:/i.test(u||"")?`<a href="${esc(u)}" target="_blank" rel="noopener noreferrer">${esc(t)}</a>`:esc(t);
 return [maker?link(maker,d.makerUrl):d.chip?`${esc(d.chip)} chip`:"",d.model?link(d.model,d.modelUrl):""].filter(Boolean).join(" · ")};
const annTable=(rows,grp,title)=>`<h4 style="margin-top:12px">${title} <span class="muted small">(${rows.length})</span></h4>
 ${rows.length?`<div class="row" style="justify-content:flex-start;gap:6px;margin:4px 0"><button class="btn sm ghost" data-act="tannsel" data-arg="${grp}:1">Select all</button><button class="btn sm ghost" data-act="tannsel" data-arg="${grp}:0">Deselect all</button></div>
 <div class="scroll"><table style="table-layout:fixed;min-width:1060px;width:100%"><colgroup><col style="width:36px"><col style="width:19%"><col style="width:19%"><col style="width:120px"><col style="width:150px"><col style="width:17%"><col></colgroup>
 <thead><tr><th></th><th>Name</th><th>Announced name</th><th>Address</th><th>MAC</th><th>Kind</th><th>Web page</th></tr></thead><tbody>${rows.map(r=>`<tr data-annkey="${esc(r.key)}" data-anngrp="${grp}" data-anndef="${r.default?1:0}" data-annname="${esc(r.defName)}">
 <td><input type="checkbox" class="annon" ${r.on?"checked":""} ${r.self?"disabled":""}></td><td style="overflow-wrap:anywhere">${esc(r.name)}</td>
 <td>${r.self?'<span class="small muted">Shows in Windows by itself</span>':`<input class="annname" value="${esc(r.announced)}" placeholder="${esc(r.defName)}" maxlength="60" style="width:100%">${r.app?'<div class="xs muted">Announces itself</div>':""}`}</td>
 <td class="num">${esc(r.ip)}</td><td class="mono small">${esc(r.mac||"")}</td><td class="small" style="overflow-wrap:anywhere">${esc(r.kind||(r.computer?"Computer":"Device"))}<div class="xs muted">${devMade(r,r.vendor)}</div>${r.modelNumber?`<div class="xs muted">${esc(r.modelNumber)}</div>`:""}<button class="btn sm ghost" data-act="tanndev" data-arg="${esc(r.key)}" data-name="${esc(r.name)}">Edit details</button></td>
 <td class="small" style="overflow-wrap:anywhere">${r.web?`<a href="${esc(r.web)}" target="_blank" rel="noopener">${esc(r.web)}</a>`:'<span class="muted">None</span>'}</td></tr>`).join("")}</tbody></table></div>`:'<p class="empty small">None.</p>'}`;
const annRender=(st,force)=>{const el=$("#oann");if(el===NOWHERE||(el.dataset.dirty&&!force))return;delete el.dataset.dirty;el.oninput=el.onchange=()=>el.dataset.dirty=1;
 if(!st||st.off){el.innerHTML='<p class="empty">Announcing is off. Tick a box above to choose devices.</p>';return}
 if(!st.on){el.innerHTML='<p class="empty">The Cluster Master has not started announcing yet. Look again in a minute.</p>';return}
 const rows=st.rows||[];if(!rows.length){el.innerHTML='<p class="empty">No devices found yet.</p>';return}
 el.innerHTML=annTable(rows.filter(r=>r.web),"web","With a web page")+annTable(rows.filter(r=>!r.web),"noweb","Without a web page")};
ACT.tannsel=(a)=>{const[g,v]=a.split(":");document.querySelectorAll(`#oann tr[data-anngrp="${g}"] .annon:not(:disabled)`).forEach(c=>c.checked=v==="1");$("#oann").dataset.dirty=1};
ACT.tannsave=async()=>{const prefs=Object.assign({},(S.site.settings||{}).netAnnounceDevs||{});
 document.querySelectorAll("#oann tr[data-annkey]").forEach(tr=>{const k=tr.dataset.annkey,c=tr.querySelector(".annon"),n=tr.querySelector(".annname");const o=prefs[k]||{},p={};
  for(const f of ["maker","model","web"])if(o[f])p[f]=o[f];
  if(c&&!c.disabled&&c.checked!==(tr.dataset.anndef==="1"))p.off=!c.checked;
  const nm=n?n.value.trim():"";if(nm&&nm!==tr.dataset.annname)p.name=nm;
  if(Object.keys(p).length)prefs[k]=p;else delete prefs[k]});
 await api("/api/site/settings","POST",{netAnnounceDevs:prefs});delete $("#oann").dataset.dirty;await refreshSite();toast("Saved. Windows' Network view updates within a minute.");setTimeout(()=>ACT.tnames(),40000)};
// a person's corrections to what a device says about itself; empty: as found
ACT.tanndev=async(k,b)=>{const all=Object.assign({},(S.site.settings||{}).netAnnounceDevs||{}),p=Object.assign({},all[k]||{});
 const r=await dialog({title:"Details of "+b.dataset.name,body:'<p class="small muted">Leave a field empty to use what the device and its MAC address say.</p>',fields:[{key:"maker",label:"Manufacturer",value:p.maker||""},{key:"model",label:"Model",value:p.model||""},{key:"web",label:"Web page (http:// or https://)",value:p.web||""}],ok:"Save"});if(!r)return;
 const web=(r.web||"").trim();if(web&&!/^https?:\/\/[^\s]+$/i.test(web)){toast("The web page must start with http:// or https://");return}
 for(const[f,v]of[["maker",r.maker],["model",r.model],["web",web]]){const t=(v||"").trim();if(t)p[f]=t;else delete p[f]}
 if(Object.keys(p).length)all[k]=p;else delete all[k];
 await api("/api/site/settings","POST",{netAnnounceDevs:all});await refreshSite();toast("Saved. It shows within a minute.");setTimeout(()=>ACT.tnames(),40000)};
// 0.9.3: the master browser's table of names on the home network
const nmSrc=d=>[d.dhcp&&"DHCP "+d.dhcp,d.mdns&&"mDNS "+d.mdns,d.netbios&&"NetBIOS "+d.netbios+(d.workgroup?" ("+d.workgroup+")":""),d.dns&&"DNS "+d.dns].filter(Boolean).join(" · ");
// 0.9.9: what the Cluster Master shows in Windows' Network view (netannounce.go)
const annLine=n=>!n?"":n.off?" · Not shown in Windows' Network view":!n.on?` · Windows' Network view: not started${n.err?" ("+esc(n.err)+")":""}`:` · In Windows' Network view: ${n.computers} computer${n.computers===1?"":"s"}, ${n.devices} other device${n.devices===1?"":"s"}${n.skipped?`, ${n.skipped} already there by themselves`:""}${n.err?` <span class="warn">(${esc(n.err)})</span>`:""}`;
ACT.tannounce=async(a,b)=>{await api("/api/site/settings","POST",{[a]:!b.checked});await refreshSite();toast("Saved. Windows' Network view updates within a minute.");const s=S.site.settings||{};annRender(s.netAnnounceOff&&s.netSelfAnnounceOff?{off:true}:{on:false},1);setTimeout(()=>ACT.tnames(),40000)};
ACT.tnames=async a=>{const el=$("#onames");if(el===NOWHERE)return;if(a)el.innerHTML='<p class="empty">Browsing… (a few seconds)</p>';
 try{const r=await api("/api/names"+(a?"?refresh=1":""));
  annRender(r.announce);
  el.innerHTML=`<p class="xs muted">${r.local?`${esc(r.browser||"The Cluster Master")} did not answer, so this device browsed itself`:`Master browser: ${esc(r.browser||"")}`}${r.at>0?" · "+esc(new Date(r.at*1000).toLocaleString()):""}${annLine(r.announce)}</p>
  ${(r.names||[]).length?`<table><thead><tr><th>Name</th><th>Address</th><th>MAC</th><th>NetBIOS</th><th>mDNS</th><th>DHCP (dnsmasq)</th><th>DNS</th></tr></thead><tbody>${r.names.map(d=>`<tr><td><b>${esc(d.name)}</b></td><td class="num">${esc(d.ip)}</td><td class="mono small">${esc(d.mac||"")}</td><td class="small">${esc(d.netbios||"")}${d.workgroup?` <span class="muted">${esc(d.workgroup)}</span>`:""}</td><td class="small">${esc(d.mdns||"")}</td><td class="small">${esc(d.dhcp||"")}</td><td class="small">${esc(d.dns||"")}</td></tr>`).join("")}</tbody></table>`:'<p class="empty">No names found yet.</p>'}`}
 catch(e){el.innerHTML=`<p class="small crit">${esc(e.message)}</p>`}};
ACT.tlan=async()=>{$("#olan").innerHTML='<p class="empty">Scanning…</p>';const r=await nodeApi("/api/tools/lanscan","POST",{});
 $("#olan").innerHTML=`<table><thead><tr><th>Address</th><th>MAC</th><th>Name</th><th>Maker</th><th>Kind</th><th></th></tr></thead><tbody>${r.devices.map(d=>`<tr><td class="num">${esc(d.ip)}</td><td class="mono">${esc(d.mac)}</td><td>${esc(d.label||d.name||"Unknown device")}${nmSrc(d)?`<div class="xs muted">${esc(nmSrc(d))}</div>`:""}</td><td class="small muted">${devMade(d,d.vendor)}${/^https?:/i.test(d.web||"")?`<div class="xs"><a href="${esc(d.web)}" target="_blank" rel="noopener noreferrer">Web page</a></div>`:""}</td><td class="small">${esc(d.kind||d.type||"")}${d.kind&&d.type&&d.type!=="Device"?`<div class="xs muted">${esc(d.type)}</div>`:""}</td>
 <td class="r">${can("net.diag")?`<button class="btn sm ghost" data-act="tlabel" data-arg="${esc(d.mac)}" data-name="${esc(d.label||d.name)}">Label</button>`:""}${can("devices.config")&&!d.kind?`<button class="btn sm ghost" data-act="twakedev" data-arg="${esc(d.mac)}" data-ip="${esc(d.ip)}" data-name="${esc(d.label||d.name)}">Add for wake</button>`:""}</td></tr>`).join("")}</tbody></table>`};
ACT.tlabel=async(a,b)=>{const r=await dialog({title:"Label "+a,fields:[{key:"label",label:"Name for this device",value:b.dataset.name}],ok:"Save"});if(!r)return;await api("/api/labels","POST",{mac:a,label:r.label});ACT.tlan()};
ACT.twakedev=async(a,b)=>{const r=await dialog({title:"Add a device to wake",fields:[{key:"name",label:"Name",value:b.dataset.name||"",required:true},{key:"mac",label:"MAC address",value:a},{key:"ip",label:"IP address",value:b.dataset.ip}],ok:"Add"});if(!r)return;await api("/api/wakedev","POST",r);await refreshSite();toast("Added. It appears on Home with a Wake button.")};
async function toolsAdapters(el){el.innerHTML=`<div class="cols"><section class="card" id="oad"><h3>Adapters</h3><p class="empty">Loading…</p></section><section class="card" id="oreach"><h3>Reachability</h3><p class="empty">Checking…</p></section></div><section class="card"><div class="row between"><h3>Connections</h3><input type="search" placeholder="Filter" data-input="connq" style="width:200px"></div><div id="ocon" class="scroll vscroll"><p class="empty">Loading…</p></div></section>`;
 nodeApi("/api/tools/adapters").then(r=>{const ads=(r.adapters&&r.adapters.adapters)||r.adapters||[];const list=Array.isArray(ads)?ads:[];
  $("#oad").innerHTML=`<h3>Adapters</h3>${r.adapters&&r.adapters.wifi?`<p class="small">Wi-Fi ${esc(r.adapters.wifi.ssid)} · signal ${esc(r.adapters.wifi.signal)} · channel ${esc(r.adapters.wifi.channel)} ${esc(r.adapters.wifi.band||"")}</p>`:""}
  ${list.map(a=>{const nm=a.name||a.ifname;const ip=a.ipv4?a.ipv4.join(", "):(a.addr_info||[]).filter(x=>x.family==="inet").map(x=>x.local+"/"+x.prefixlen).join(", ");
   return `<div class="col trow" style="gap:4px"><div class="row between"><b>${esc(nm)}</b><span class="pill ${(a.status||a.operstate||"").match(/up/i)?"good":""}">${esc(a.status||a.operstate||"")}</span></div>
   <p class="small muted">${esc(a.desc||"")} ${a.speed?"· "+esc(a.speed):""} ${a.mac||a.address?"· "+esc(a.mac||a.address):""}</p><p class="small">${esc(ip)} ${a.gateway&&a.gateway.length?"· gateway "+esc(a.gateway.join(", ")):""} ${a.dns&&a.dns.length?"· DNS "+esc(a.dns.join(", ")):""} ${a.dhcp?"· DHCP "+esc(a.dhcp):""}</p>
   ${can("net.change")?`<div class="row" style="gap:6px"><button class="btn sm" data-act="tad" data-arg="renew" data-name="${esc(nm)}">Renew DHCP</button><button class="btn sm" data-act="tad" data-arg="flushdns" data-name="${esc(nm)}">Flush DNS</button>${S.adv?`<button class="btn sm danger" data-act="tad" data-arg="disable" data-name="${esc(nm)}">Disable</button><button class="btn sm" data-act="tad" data-arg="enable" data-name="${esc(nm)}">Enable</button>`:""}</div>`:""}</div>`}).join("")||'<p class="muted small">No adapters</p>'}<p class="xs muted">Default gateway ${esc(r.gateway||"")}</p>`}).catch(e=>$("#oad").innerHTML=`<p class="empty">${esc(e.message)}</p>`);
 nodeApi("/api/tools/reach").then(r=>{$("#oreach").innerHTML=`<h3>Reachability</h3><dl class="kv"><dt>Mode</dt><dd>${esc(modeName(r.mode))}</dd><dt>Public address</dt><dd>${esc(r.publicIp||r.routerIp||"unknown")}</dd><dt>Router port mapping</dt><dd>${r.mapped?`<span class="good">Port ${r.port} open (UPnP)</span>`:r.upnp?`<span class="warn">Not mapped</span> ${esc(r.mapError||"")}`:"Off"}</dd>
  ${r.ddns?`<dt>Dynamic DNS</dt><dd>${esc(r.ddns)} ${r.ddnsError?`<span class="crit">${esc(r.ddnsError)}</span>`:'<span class="good">updated</span>'}</dd>`:""}<dt>Cluster Master</dt><dd>${esc(nodeName(r.relayHolder))}</dd>${r.routerError?`<dt>Router</dt><dd class="muted">${esc(r.routerError)}</dd>`:""}</dl>
  ${(r.mappings||[]).length?`<h4 class="small muted">Port mappings on the router</h4><table><tbody>${r.mappings.map(m=>`<tr><td>${esc(m.protocol)} ${esc(m.external)}</td><td>${esc(m.internal)}</td><td class="small muted">${esc(m.desc)}</td></tr>`).join("")}</tbody></table>`:""}
  <p class="small muted">To test from outside, open the app on mobile data and check the connection badge.</p>`}).catch(e=>$("#oreach").innerHTML=`<p class="empty">${esc(e.message)}</p>`);
 S.conns=(await nodeApi("/api/tools/connections").catch(()=>({connections:[]}))).connections||[];drawConns()}
function drawConns(){const q=(S.connq||"").toLowerCase();const l=S.conns.filter(c=>!q||JSON.stringify(c).toLowerCase().includes(q)).slice(0,500);
 $("#ocon").innerHTML=`<table><thead><tr><th>Proto</th><th>Local</th><th>Remote</th><th>State</th><th>Process</th></tr></thead><tbody>${l.map(c=>`<tr><td>${esc(c.proto)}</td><td class="mono">${esc(c.local)}</td><td class="mono">${esc(c.remote)}</td><td class="small">${esc(c.state)}</td><td>${esc(c.process||"")} ${c.pid?`<span class="muted xs">${c.pid}</span>`:""}</td></tr>`).join("")}</tbody></table>`}
ACT.connq=v=>{S.connq=v;drawConns()};
ACT.tad=async(a,b)=>{let body={name:b.dataset.name,action:a};if(a==="disable"){if(!await confirmDo(`Disable <b>${esc(b.dataset.name)}</b>? If it is the adapter this device is reached through, the connection drops. A safety timer turns it back on after 60 seconds unless you confirm from another path.`,"Disable",true))return;body.revert=60}
 const r=await nodeApi("/api/tools/adapter","POST",body);toast(a==="disable"?"Disabled; re-enables in "+r.revertIn+" s":"Done")};
const modeName=m=>({lan:"Home network only",direct:"Direct, with port mapping",vpn:"VPN only",relay:"Through the relay"}[m]||m);
async function toolsScripts(el,n){el.innerHTML=`<section class="card"><div class="row between"><h3>Saved scripts</h3>${canAny("scripts.edit")?`<button class="btn" data-act="scriptEdit">${svg("plus",16)}New script</button>`:""}</div><div id="osc"><p class="empty">Loading…</p></div></section><section class="card hide" id="oscr"><h3 id="oscrt"></h3><pre id="oscro"></pre></section>`;
 const r=await api("/api/scripts");S.scripts=r.scripts;$("#osc").innerHTML=r.scripts.length?r.scripts.map(x=>`<div class="row between trow"><div class="grow"><b>${esc(x.script.name)}</b><p class="small muted">Runs as ${x.script.runAs==="user"?"the signed-in user":"the system"} · ${esc(x.script.shell)}${x.script.params&&x.script.params.length?" · "+x.script.params.length+" parameter(s)":""}${x.script.desc?" · "+esc(x.script.desc):""}</p></div>
 ${can("scripts.run")?`<button class="btn sm pri" data-act="scriptRun" data-arg="${esc(x.id)}">${svg("play",14)}Run</button>`:""}${canAny("scripts.edit")?`<button class="btn sm" data-act="scriptEdit" data-arg="${esc(x.id)}">Edit</button><button class="btn sm ghost danger" data-act="scriptDel" data-arg="${esc(x.id)}">Delete</button>`:""}</div>`).join(""):'<p class="small muted">No scripts yet. A script saved here runs on any device with one press; for a command line, use the Shell tab.</p>'}
ACT.scriptRun=async a=>{const s=S.scripts.find(x=>x.id===a).script;let params={};
 if(s.params&&s.params.length){const r=await dialog({title:"Run "+s.name,fields:s.params.map(p=>({key:p.name,label:p.label||p.name,value:p.default})),ok:"Run"});if(!r)return;params=r}
 else if(!await confirmDo(`Run <b>${esc(s.name)}</b> on ${esc(nodeName(S.node))}?`,"Run"))return;
 $("#oscr").classList.remove("hide");$("#oscrt").textContent=s.name+" · running…";$("#oscro").textContent="";
 const r=await nodeApi("/api/scripts/run","POST",{id:a,params});$("#oscrt").textContent=`${s.name} · ${r.ok?"finished":"failed"} in ${(r.ms/1000).toFixed(1)} s`;$("#oscro").textContent=(r.output||"")+(r.error?"\n"+r.error:"")};
ACT.scriptEdit=async a=>{const x=a?S.scripts.find(y=>y.id===a).script:{shell:"powershell",runAs:"system",params:[],nodes:["*"]};
 await dialog({title:a?"Edit script":"New script",wide:true,fields:[{key:"name",label:"Name",value:x.name,required:true},{key:"desc",label:"Description",value:x.desc},{key:"shell",label:"Language",type:"select",value:x.shell,options:[["powershell","PowerShell (Windows)"],["cmd","Command prompt (Windows)"],["sh","Shell (Linux, Synology)"],["bash","Bash (Linux)"]]},
 {key:"runAs",label:"Runs as",type:"select",value:x.runAs,options:[["system","The system (service account)"],["user","The signed-in desktop user"]]},{key:"timeout",label:"Time limit (seconds)",type:"number",value:x.timeout||120},
 {key:"params",label:"Parameters (one per line: name=default). Read them as $env:AT_NAME or $AT_NAME.",type:"textarea",value:(x.params||[]).map(p=>p.name+"="+(p.default||"")).join("\n"),wide:true},
 {key:"body",label:"Script",type:"textarea",mono:true,value:x.body,wide:true}],ok:"Save",
 onOk:async v=>{v.params=v.params.split("\n").map(l=>l.trim()).filter(Boolean).map(l=>{const [nm,...d]=l.split("=");return {name:nm.trim(),default:d.join("=")}});v.id=a||"";v.nodes=x.nodes;await api("/api/scripts","POST",v);route()}})};
ACT.scriptDel=async a=>{if(await confirmDo("Delete this script?","Delete",true)){await api("/api/scripts?id="+a,"DELETE");route()}};
async function toolsLogs(el,n){el.innerHTML=`<div class="cols"><section class="card" id="oupd"><h3>Updates</h3><p class="empty">Checking…</p></section>${hasCap(n,"shares")?'<section class="card" id="oshare"><h3>Shares and open files</h3><p class="empty">Loading…</p></section>':""}</div>
 <section class="card"><div class="row between"><h3>${n.os==="windows"?"Event Log":"System journal"}</h3><div class="row"><select id="evlvl" data-change="evload" style="width:auto"><option value="warning">Warnings and errors</option><option value="error">Errors</option><option value="critical">Critical</option></select><select id="evh" data-change="evload" style="width:auto"><option value="24">Last 24 hours</option><option value="168">Last 7 days</option></select><input type="search" id="evq" placeholder="Search" style="width:180px"><button class="btn sm" data-act="evload">Go</button></div></div><div id="oev" class="vscroll"><p class="empty">Loading…</p></div></section>
 <section class="card"><div class="row between"><h3>Action Tunnel log</h3><div class="row"><input type="search" id="appq" placeholder="Filter lines" style="width:180px;height:30px;min-height:30px;padding:0 10px" oninput="drawAppLog()"><div class="chips" style="gap:4px"><button class="chip" type="button" data-act="appLogKind" data-arg="all" aria-pressed="true">All</button><button class="chip" type="button" data-act="appLogKind" data-arg="alert" aria-pressed="false">Alerts</button><button class="chip" type="button" data-act="appLogKind" data-arg="err" aria-pressed="false">Errors</button></div><label class="chk small"><input type="checkbox" id="apptail" onchange="toggleAppTail(this.checked)"><span>Live tail</span></label><button class="btn sm" data-act="appLogCopy">${svg("copy",14)}Copy</button><button class="btn sm" data-act="applog">Refresh</button></div></div><pre id="oapp" class="hide vscroll" style="max-height:420px"></pre></section>`;
 ACT.evload();const loadU=async refresh=>{try{const u=await nodeApi("/api/updates"+(refresh?"?refresh=1":""));if(u.checking){$("#oupd").innerHTML='<h3>Updates</h3><p class="small muted">Checking for updates (this can take a few minutes)…</p>';setTimeout(()=>S.view==="tools"&&loadU(),15000);return}
  $("#oupd").innerHTML=`<h3>${n.os==="windows"?"Windows Update":"System updates"}</h3><dl class="kv"><dt>Pending</dt><dd>${u.pending||0}</dd>${u.lastInstall?`<dt>Last installed</dt><dd>${esc(u.lastInstall)}</dd>`:""}<dt>Restart required</dt><dd>${u.rebootRequired?'<span class="warn">Yes</span>':"No"}</dd><dt>Checked</dt><dd>${ago(u.checkedAt)}</dd></dl>${(u.titles||[]).length?`<ul class="small">${u.titles.slice(0,12).map(t=>`<li>${esc(t)}</li>`).join("")}</ul>`:""}${u.note?`<p class="small muted">${esc(u.note)}</p>`:""}${u.error?`<p class="small warn">${esc(u.error)}</p>`:""}<button class="btn sm" data-act="updRefresh" style="align-self:flex-start">Check again</button>`}catch(e){$("#oupd").innerHTML=`<p class="empty">${esc(e.message)}</p>`}};
 ACT.updRefresh=()=>loadU(true);loadU();
 if(hasCap(n,"shares"))nodeApi("/api/fs/shares").then(r=>{$("#oshare").innerHTML=`<h3>Shares and open files</h3><table><tbody>${(r.shares||[]).map(s=>`<tr><td><b>${esc(s.Name)}</b></td><td class="small muted">${esc(s.Path)}</td><td class="small">${s.CurrentUsers||0} users</td></tr>`).join("")}</tbody></table>
  <h4 class="small muted">Sessions</h4>${(r.sessions||[]).map(s=>`<p class="small">${esc(s.ClientUserName)} from ${esc(s.ClientComputerName)} · ${s.NumOpens} open · SMB ${esc(s.Dialect)}</p>`).join("")||'<p class="small muted">None</p>'}
  <h4 class="small muted">Open files</h4>${(r.files||[]).slice(0,30).map(f=>`<p class="small mono">${esc(f.Path)} <span class="muted">${esc(f.ClientUserName)}</span></p>`).join("")||'<p class="small muted">None</p>'}`}).catch(()=>{})}
ACT.evload=async()=>{const el=$("#oev");if(el===NOWHERE)return;el.innerHTML='<p class="empty">Loading…</p>';try{const r=await nodeApi(`/api/eventlog?level=${$("#evlvl").value}&hours=${$("#evh").value}&q=${encodeURIComponent($("#evq").value)}`);
 S.evs=r.events;el.classList.add("vscroll");
 el.innerHTML=r.events.length?`<table><tbody>${r.events.map((e,i)=>`<tr><td class="small muted" style="white-space:nowrap">${when(e.time)}</td><td><span class="pill ${/crit|error/i.test(e.level)?"crit":"warn"}">${esc(e.level)}</span></td><td class="small"><b>${esc(e.source)}</b> ${e.id?`<span class="muted">${e.id}</span>`:""}<div>${esc((e.message||"").slice(0,400))}${(e.message||"").length>400?"…":""}</div></td><td class="r" style="vertical-align:top"><button class="btn sm ghost icon" data-act="evCopy" data-arg="${i}" title="Copy this event" aria-label="Copy this event">${svg("copy",15)}</button></td></tr>`).join("")}</tbody></table>`:'<p class="empty">Nothing in this period.</p>'}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`}};
// copy one event, whole, as text (0.6.8)
ACT.evCopy=a=>{const e=(S.evs||[])[+a];if(!e)return;copyText(`${when(e.time)} · ${e.level} · ${e.source}${e.id?" · event "+e.id:""} · ${nodeName(S.node)}\n${e.message||""}`)};
let APP_LOG_LINES=[],APP_LOG_KIND="all",APP_TAIL=0;
function drawAppLog(){const p=$("#oapp");if(p===NOWHERE)return;const q=($("#appq")&&$("#appq").value||"").toLowerCase();
 let lines=APP_LOG_LINES;
 if(APP_LOG_KIND==="alert")lines=lines.filter(l=>l.includes("alert:"));
 else if(APP_LOG_KIND==="err")lines=lines.filter(l=>/error|fail|oom|panic|crit/i.test(l));
 if(q)lines=lines.filter(l=>l.toLowerCase().includes(q));
 p.textContent=lines.slice(-400).join("\n")||"No matching log lines.";p.classList.remove("hide");
 if($("#apptail")&&$("#apptail").checked)p.scrollTop=p.scrollHeight}
function toggleAppTail(on){clearInterval(APP_TAIL);APP_TAIL=0;if(!on)return;ACT.applog();
 const g=S.gen;APP_TAIL=setInterval(()=>{if(!liveFor(g)||$("#oapp")===NOWHERE){clearInterval(APP_TAIL);APP_TAIL=0;return}ACT.applog()},3000);S.timers.push(APP_TAIL)}
ACT.appLogKind=(k,b)=>{APP_LOG_KIND=k;b.parentElement.querySelectorAll(".chip").forEach(c=>c.setAttribute("aria-pressed",c===b?"true":"false"));drawAppLog()};
ACT.appLogCopy=()=>{const p=$("#oapp");if(p!==NOWHERE&&p.textContent)copyText(p.textContent)};
ACT.applog=async()=>{const r=await nodeApi("/api/applog");APP_LOG_LINES=r.lines||[];drawAppLog()};

// ---------- Connectors ----------
// the addon's own mark (0.6.8): qBittorrent's blue "qb" disc; other addons the generic plug
const QBMARK=s=>`<svg width="${s}" height="${s}" viewBox="0 0 32 32" aria-hidden="true"><circle cx="16" cy="16" r="15" fill="#3B7DD8"/><circle cx="16" cy="16" r="15" fill="none" stroke="#fff" stroke-opacity=".35" stroke-width="1.2"/><text x="16" y="16.5" text-anchor="middle" dominant-baseline="central" font-family="Segoe UI,Arial,sans-serif" font-size="15" font-weight="700" fill="#fff">qb</text></svg>`;
const OPMARK=s=>`<svg width="${s}" height="${s}" viewBox="0 0 32 32" aria-hidden="true"><circle cx="16" cy="16" r="15" fill="#13C100"/><path d="M9 21h14M11 21V11h10v10M14 11V8h4v3M16 15v3" stroke="#fff" stroke-width="2" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
const ASMARK=s=>`<svg width="${s}" height="${s}" viewBox="0 0 32 32" aria-hidden="true"><circle cx="16" cy="16" r="15" fill="#1B6FD1"/><path d="M8 19h16v4H8zM11 19l-2-7M21 19l2-7M13 15a4 4 0 0 1 6 0M11 12.5a7 7 0 0 1 10 0" stroke="#fff" stroke-width="1.8" fill="none" stroke-linecap="round" stroke-linejoin="round"/><circle cx="11" cy="21" r=".9" fill="#1B6FD1"/></svg>`;
const PHMARK=s=>`<svg width="${s}" height="${s}" viewBox="0 0 32 32" aria-hidden="true"><circle cx="16" cy="16" r="15" fill="#96060C"/><path d="M16 9c-4 0-7 3-7 7.5S12 25 16 25s7-4 7-8.5S20 9 16 9z" fill="#fff"/><path d="M16 9c0-2 1-3.5 3-4.5M16 9c-1-1.6-2.6-2.4-4.5-2.4" stroke="#7BC043" stroke-width="2" fill="none" stroke-linecap="round"/></svg>`;
// OctoPrint (0.7.2): the server's own icon, from the device that runs the addon; the drawn mark until it loads or if it cannot
const opIcon=(c,s)=>c.id&&c.host?`<span class="opico" style="display:inline-flex;width:${s}px;height:${s}px;position:relative;flex:none">${OPMARK(s)}<img src="/api/connector/icon?id=${encodeURIComponent(c.id)}&node=${encodeURIComponent(c.host)}" width="${s}" height="${s}" alt="" style="position:absolute;inset:0;width:${s}px;height:${s}px;object-fit:contain;border-radius:50%;background:#fff;opacity:0" onload="this.style.opacity=1" onerror="this.remove()"></span>`:OPMARK(s);
function addonIcon(c,s){s=s||20;const t=c&&c.type;return t==="qbittorrent"?QBMARK(s):t==="octoprint"?opIcon(c,s):t==="asus"?ASMARK(s):t==="pihole"?PHMARK(s):svg("connectors",s)}
const MARKED=["qbittorrent","octoprint","asus","pihole"];

VIEWS.addons=V=>VIEWS.connectors(V);
VIEWS.connectors=async V=>{V.innerHTML=head("Addons","Outside services linked to your cluster. Pin one to the shortcut bar on the right for one-click access.",can("connectors.config")?`<button class="btn" data-act="connEdit">${svg("plus",16)}Add addon</button>`:"")+`<div id="cl" class="col" style="gap:16px"><p class="empty">Loading…</p></div>`;
 const r=await api("/api/connectors");S.conns2=r;r.t=Date.now();renderShortcuts();
 if(!r.connectors.length){$("#cl").innerHTML=`<section class="card"><p class="muted">No addons yet. An addon links the cluster to a service such as qBittorrent: status tiles, a list of items, actions, and rules that start transfers or send alerts.</p>${can("connectors.config")?`<button class="btn pri" data-act="connEdit" style="align-self:flex-start">${svg("plus",16)}Add addon</button>`:""}</section>`;return}
 const cur=r.connectors.find(c=>c.id===S.sub)||r.connectors[0];
 $("#cl").innerHTML=(r.connectors.length>1?`<div class="chips">${r.connectors.map(c=>`<button class="chip" data-act="go" data-arg="connectors/${esc(c.id)}" aria-pressed="${c.id===cur.id}">${addonIcon(c,16)}${esc(c.name)}</button>`).join("")}</div>`:"")+`<div id="cv"></div>`;
 const draw=async()=>{const h=nodeById(cur.host);if(h&&!h.online){$("#cv").innerHTML=`<section class="card"><h3>${esc(cur.name)}</h3><div class="banner warn"><span class="grow">${esc(h.name)} runs ${esc(cur.name)} and is asleep.</span>${can("power.wake",h.id)?`<button class="btn pri sm" data-act="wake" data-arg="${esc(h.id)}">${svg("bolt",16)}Wake ${esc(h.name)}</button>`:""}</div>${connButtons(cur)}</section>`;return}try{const v=await api("/api/connector?id="+cur.id+(CONN_FRESH===cur.id?"&fresh=1":""),undefined,undefined,cur.host);if(S.view!=="connectors")return;
  // 0.7.6: once the addon has answered, a refresh that is still connecting keeps the last picture
  if(v.status==="connecting"&&!v.raw&&Date.now()-(CONN_OK[cur.id]||0)<120000&&$("#cv").children.length)return;
  if(v.status!=="connecting"&&v.status!=="error")CONN_OK[cur.id]=Date.now();
  {const pl=$("#cv .connpill");if(pl!==NOWHERE){pl.className="pill connpill "+(v.stale?"warn":"good");pl.textContent=v.stale?"Reconnecting…":"Connected";pl.title=v.stale||""}}
  if(v.status==="connecting"&&!v.raw){$("#cv").innerHTML=connWaitHTML(cur,(v.error||"").replace(/^Establishing connection, please wait…\s*/,""));return}
  if(cur.type==="qbittorrent"&&v.status==="connected"&&v.raw){let el=$("#cv .qbhost");if(el===NOWHERE){$("#cv").innerHTML=`<section class="card"><div class="row between"><div class="row nowrap" style="gap:10px">${addonIcon(cur,32)}<div><h3 style="font-size:17px">${esc(cur.name)}</h3><p class="small muted">${esc(cur.settings.url||"")} · hosted by ${esc(cur.hostName)}${v.version?" · "+esc(v.version):""}</p></div></div><span class="row" style="gap:6px"><button class="btn sm" data-act="scFloat" data-arg="${esc(cur.id)}" title="Open in a window you can move around">Pop out</button><span class="pill good connpill">Connected</span></span></div><div class="qbhost"></div>${connButtons(cur)}</section>`;el=$("#cv .qbhost")}
   qbitView(el,cur,v);if(QB.sel[cur.id])qbDetail(el,cur)}
  else if(cur.type==="octoprint"&&v.status==="connected"&&v.raw){let el=$("#cv .ophost");if(el===NOWHERE){$("#cv").innerHTML=`<section class="card"><div class="row between"><div class="row nowrap" style="gap:10px">${addonIcon(cur,32)}<div><h3 style="font-size:17px">${esc(cur.name)}</h3><p class="small muted">${esc(cur.settings.url||"")} · hosted by ${esc(cur.hostName)}${v.version?" · "+esc(v.version):""}</p></div></div><span class="row" style="gap:6px"><button class="btn sm pri" data-act="connAct" data-arg="webui" title="OctoPrint's own web interface, served by OctoPrint">${svg("globe",14)}Open OctoPrint</button><button class="btn sm" data-act="scFloat" data-arg="${esc(cur.id)}" title="Open in a window you can move around">Window</button><button class="btn sm" data-act="popOut" data-arg="addon/${esc(cur.id)}" title="A window of its own">${svg("popout",14)}Pop out</button></span></div><div class="ophost"></div>${connButtons(cur)}</section>`;el=$("#cv .ophost")}octoView(el,cur,v)}
  else drawConn(cur,v)}catch(e){if(Date.now()-(CONN_OK[cur.id]||0)<120000&&$("#cv").children.length&&!/denied|forbidden/i.test(e.message)){const pl=$("#cv .connpill");if(pl!==NOWHERE){pl.className="pill connpill warn";pl.textContent="Reconnecting…";pl.title=e.message}return}if(connStarting(cur.id)&&/not running|starting|timed out|Failed to fetch/i.test(e.message)){$("#cv").innerHTML=connWaitHTML(cur,"");return}$("#cv").innerHTML=`<section class="card"><h3>${esc(cur.name)}</h3><p class="warn">${esc(e.message)}</p><p class="small muted">Hosted by ${esc(cur.hostName)}${cur.hostOnline?"":" (asleep)"}</p>${!cur.hostOnline&&can("power.wake",cur.host)?`<button class="btn pri sm" data-act="wake" data-arg="${esc(cur.host)}">${svg("bolt",16)}Wake ${esc(cur.hostName)}</button>`:""}${connButtons(cur)}</section>`}};
 CONN_DRAW=draw;every(5000,draw)};
let CONN_FRESH=null,CONN_DRAW=null;
// 0.7.7: HTTP or HTTPS, redirects and the certificate of an addon's web page, checked by its host
function httpsDiagHTML(d){const dt=t=>t?new Date(t*1000).toLocaleDateString():"";const side=(l,x)=>`<tr><td class="muted">${l}</td><td>${esc(x.url)}</td><td>${x.answers?`${x.status}${x.location?" → "+esc(x.location):""}${x.server?` <span class="muted">(${esc(x.server)})</span>`:""}`:`<span class="muted">${esc(x.error||"no answer")}</span>`}</td></tr>`;
 const leaf=(d.chain||[])[0];
 return `<ul class="small" style="margin:0 0 10px;padding-left:18px">${(d.advice||[]).map(a=>`<li>${esc(a)}</li>`).join("")}</ul>
 <table class="small"><tbody>${side("HTTP",d.http)}${side("HTTPS",d.https)}
 ${d.opens?`<tr><td class="muted">Open uses</td><td colspan="2">${esc(d.opens)}</td></tr>`:""}
 ${d.tls?`<tr><td class="muted">TLS</td><td colspan="2">${esc(d.tls)}</td></tr>`:""}
 ${leaf?`<tr><td class="muted">Certificate</td><td colspan="2">${esc(leaf.subject)}<br><span class="muted">issued by</span> ${esc(leaf.issuer)}${leaf.selfSigned?' <span class="pill warn">self-signed</span>':""}</td></tr>
 <tr><td class="muted">For</td><td colspan="2">${esc((leaf.names||[]).join(", ")||"(no names)")} ${d.nameMatch?'<span class="pill good">name matches</span>':'<span class="pill warn">name differs</span>'}</td></tr>
 <tr><td class="muted">Valid</td><td colspan="2">${dt(leaf.notBefore)} – ${dt(leaf.notAfter)} (${leaf.daysLeft} days left) ${d.trusted?'<span class="pill good">trusted</span>':`<span class="pill warn" title="${esc(d.trustError||"")}">not trusted</span>`}</td></tr>
 <tr><td class="muted">Key</td><td colspan="2">${esc(leaf.key)} · SHA-256 <code style="word-break:break-all">${esc(leaf.sha256)}</code></td></tr>
 ${(d.chain||[]).length>1?`<tr><td class="muted">Chain</td><td colspan="2">${d.chain.slice(1).map(c=>esc(c.subject)).join("<br>")}</td></tr>`:""}`:""}
 </tbody></table>`}
ACT.connHttps=async id=>{const c=(S.cview&&S.cview.c&&S.cview.c.id===id)?S.cview.c:((S.conns2||{}).connectors||[]).find(x=>x.id===id)||null;toast("Checking HTTP and HTTPS…");
 try{const d=await api("/api/webui/diag","POST",{connector:id},c?c.host:undefined);
  await dialog({title:"HTTPS check"+(c?" · "+c.name:""),wide:true,cancel:"Close",body:httpsDiagHTML(d)})}
 catch(e){toast(e.message)}};
ACT.connRefresh=async a=>{CONN_FRESH=a;toast("Checking…");try{if(CONN_DRAW)await CONN_DRAW()}finally{CONN_FRESH=null}};
// experimental router addons, and the report their owners can send back
const EXPROUTER=["netgear","tplink"];
ACT.routerDiag=async id=>{const c=(S.cview&&S.cview.c&&S.cview.c.id===id)?S.cview.c:((S.conns2||{}).connectors||[]).find(x=>x.id===id);if(!c)return;
 let scan=false;
 const go1=await dialog({title:"Diagnostics · "+c.name,body:`<p class="small">Makes a report of what the addon asked the router and how it answered, to send to whoever looks after this addon. Names, addresses, MAC addresses, passwords and keys are removed on ${esc(c.hostName)} before you see it. Nothing is sent anywhere by itself.</p>`,
  fields:[{key:"scan",label:"Also scan the router (reads more of its settings lists, changes nothing, up to a minute)",type:"check",value:true}],ok:"Make report",onOk:v=>{scan=!!v.scan}});
 if(!go1)return;toast(scan?"Scanning the router…":"Making the report…",8000);let d;
 try{d=(await api("/api/connector/detail?id="+encodeURIComponent(c.id)+"&item=diag&tab="+(scan?"scan":""),undefined,undefined,c.host)).data}catch(e){toast(e.message,6000);return}
 const txt=JSON.stringify(d,null,2);
 if(await dialog({title:"Report · "+c.name,wide:true,ok:"Save file",cancel:"Close",body:`<p class="small">Read it through, then save it and send the file.</p><pre class="xs" style="max-height:55vh;overflow:auto;white-space:pre-wrap;word-break:break-all">${esc(txt)}</pre>`}))downloadJSON("actiontunnel-"+c.type+"-diagnostics.json",d)};
function connButtons(c){return can("connectors.config")?`<div class="row" style="gap:6px;border-top:1px solid var(--line);padding-top:10px">${c.type==="pihole"&&c.settings.hosted==="1"?`<button class="btn sm" data-act="piWizard" data-arg="${esc(c.id)}">${svg("bolt",16)}Configuration wizard</button>`:""}<button class="btn sm icon" data-act="connEdit" data-arg="${esc(c.id)}" title="Settings" aria-label="Settings">${svg("settings",16)}</button><button class="btn sm" data-act="connRefresh" data-arg="${esc(c.id)}" title="Check the service's status now (signs in again)">${svg("refresh",16)}Refresh</button><button class="btn sm" data-act="connRules" data-arg="${esc(c.id)}" title="Automation rules">${svg("bolt",16)}Rules</button>${EXPROUTER.includes(c.type)?`<button class="btn sm" data-act="routerDiag" data-arg="${esc(c.id)}" title="A report to send when something is wrong">${svg("file",16)}Diagnostics</button>`:""}${c.type!=="exec"&&c.settings.url?`<button class="btn sm" data-act="connHttps" data-arg="${esc(c.id)}" title="What answers on HTTP and HTTPS, and whether its certificate is right">${svg("lock",16)}Check HTTPS</button>`:""}<span class="grow"></span><button class="btn sm ghost danger icon" data-act="connDel" data-arg="${esc(c.id)}" title="Remove" aria-label="Remove">${svg("trash",16)}</button></div>`:""}
// 1.0: the certificate pill: pinned (trusted by fingerprint), or not verified with a way to pin it
function connCertPill(c,v){const https=/^https:/i.test(c.settings.url||"");if(!https)return"";
 if(v.cert==="pinned")return `<button class="pill good" data-act="connCert" data-arg="${esc(c.id)}" title="This server's own certificate is trusted by its fingerprint: a different server or certificate is refused. Click for details">${svg("lock",12)}Certificate pinned</button>`;
 if(c.settings.insecure==="1")return `<button class="pill warn" data-act="connCert" data-arg="${esc(c.id)}" title="The certificate is not verified. Click to check it and trust it by fingerprint">Certificate not verified</button>`;return""}
// DSM sizes: GB under 1 TB, TB from 1 TB (1024-based, as DSM shows them)
function volSize(b){const tb=b/1099511627776;return tb>=1?(tb<10?tb.toFixed(2):tb.toFixed(1))+" TB":Math.round(b/1073741824)+" GB"}
function synoVolumes(v){const vols=(v.raw&&v.raw.volumes)||[];if(!vols.length)return"";
 return `<div class="row" style="gap:10px;flex-wrap:wrap;margin:4px 0">${vols.map(x=>{const pct=x.total?100*x.used/x.total:0,bad=x.status&&x.status!=="normal";
  return `<button class="tile vbox" data-act="synoTree" data-arg="${esc(x.path)}" title="Open the folders of ${esc(x.name)}" style="min-width:210px;flex:1 1 210px;max-width:340px;text-align:left;cursor:pointer;border:1px solid var(--line);gap:6px">
  <span class="row between nowrap" style="gap:8px"><b style="font-size:15px">${svg("nas",16)} ${esc(x.name)}</b><span class="pill ${bad?"crit":"good"}">${esc(cap(x.status||"normal"))}</span></span>
  <span class="row between nowrap" style="gap:8px"><b style="font-size:20px">${esc(volSize(x.total))}</b>${x.temp?`<span class="small" title="Hottest drive in this volume">${x.temp} °C</span>`:""}</span>
  ${barHTML(pct,100,90)}<span class="xs muted">${esc(volSize(x.total-x.used))} free · ${Math.round(pct)}% used${x.fs?" · "+esc(x.fs):""}</span>
  ${(x.disks||[]).length?`<span class="xs muted">${x.disks.map(d=>`${esc(d.name)}${d.temp?" "+d.temp+" °C":""}${d.smart&&d.smart!=="normal"?" · SMART "+esc(d.smart):""}`).join(" · ")}</span>`:""}</button>`}).join("")}</div>`}
function drawConn(c,v,into){const host=into||$("#cv");
 // 1.0: keep the code box while someone is typing in it (the page redraws every 5 s)
 if(v.status==="otp"){const inp=host.querySelector&&host.querySelector("[data-otp]");if(inp&&(inp.value||document.activeElement===inp))return}
 S.cview={c,v};const ctl=can("connectors.control",c.host),syno=c.type==="synology",raw=v.raw||{};
 const certErr=/certificate/i.test(v.error||v.stale||"")&&/^https:/i.test(c.settings.url||"")&&can("connectors.config");
 const otp=v.status==="otp"?`<div class="banner warn" style="flex-wrap:wrap;gap:8px"><span class="grow">${esc(v.error||"DSM asks for a 2-step verification code.")}${can("connectors.config")?"":" Ask someone who can set addons up to enter it."}</span>
  ${can("connectors.config")?`<input data-otp inputmode="numeric" autocomplete="one-time-code" maxlength="8" placeholder="Code" aria-label="2-step verification code" style="width:110px">
  <label class="chk small" title="DSM then trusts Action Tunnel on ${esc(c.hostName)} (it shows as a trusted device named Action Tunnel in DSM's Personal › Security) and the code is not asked again"><input type="checkbox" data-otp-rem checked>Remember</label>
  <button class="btn pri sm" data-act="dsmCode" data-arg="${esc(c.id)}">Connect</button>`:""}</div>`:"";
 const acts=(v.actions||[]).filter(a=>a.id!=="sleep"||syno);
 host.innerHTML=`<section class="card"><div class="row between"><div><h3 style="font-size:17px">${esc(c.name)}</h3><p class="small muted">${esc(c.settings.url||c.settings.command||"")} · hosted by ${esc(c.hostName)}${v.version?" · "+esc(v.version):""}</p></div></div><span class="row" style="gap:6px">${connCertPill(c,v)}<span class="pill ${v.status==="connected"?"good":v.status==="connecting"||v.status==="otp"?"warn":"crit"}">${esc(v.status==="otp"?"Code needed":cap(v.status))}</span></span></div>
 ${EXPROUTER.includes(c.type)?`<div class="banner warn small"><span class="grow"><b>Experimental:</b> not yet tried on a real router. Check the router after a change, and use Diagnostics below to report anything wrong.</span></div>`:""}${otp}${v.error&&v.status!=="otp"?`<div class="banner crit"><span class="grow">${esc(v.error)}</span>${certErr?`<button class="btn sm" data-act="connCert" data-arg="${esc(c.id)}">${svg("lock",14)}Check and trust this certificate</button>`:""}</div>`:""}<div class="grid">${(v.tiles||[]).map(t=>`<div class="tile"><span class="lbl">${esc(t.label)}</span><b>${esc(t.value)}</b></div>`).join("")}</div>
 ${syno&&v.status==="connected"?synoVolumes(v):""}
 ${ctl&&v.status==="connected"?`<div class="row">${acts.map(a=>`<button class="btn sm ${a.id==="add"?"pri":""}" data-act="connAct" data-arg="${esc(a.id)}">${a.id==="sleep"?svg("moon",14):""}${esc(a.label)}</button>`).join("")}</div>`:""}
 ${v.status!=="connected"?"":`<div class="scroll"><table><thead><tr>${(v.columns||[]).map(c=>`<th${c.title?` title="${esc(c.title)}"`:""}>${esc(c.label)}</th>`).join("")}${ctl&&(v.items||[]).some(it=>(it.actions||[]).length)?"<th></th>":""}</tr></thead><tbody>${(v.items||[]).map(it=>`<tr>${(v.columns||[]).map(col=>`<td>${col.bar?`<div class="col" style="gap:2px;min-width:90px"><span class="small">${esc(it.cells[col.key])}</span>${barHTML(100*(it.cells[col.bar]||0),100,101)}</div>`:esc(it.cells[col.key])}</td>`).join("")}
 ${ctl&&(it.actions||[]).length?`<td class="r" style="white-space:nowrap">${(it.actions||[]).slice(0,1).map(a=>`<button class="btn sm" data-act="connItem" data-arg="${esc(a)}" data-item="${esc(it.id)}">${esc(((v.itemActions||[]).find(x=>x.id===a)||{label:a}).label)}</button>`).join("")+((it.actions||[]).length>1?` <button class="btn sm ghost" data-act="connItemMore" data-item="${esc(it.id)}">⋯</button>`:"")}</td>`:ctl&&(v.items||[]).some(x=>(x.actions||[]).length)?"<td></td>":""}</tr>`).join("")||`<tr><td class="empty" colspan="9">Nothing here</td></tr>`}</tbody></table></div>`}
 ${syno&&raw.remembered&&can("connectors.config")?`<p class="xs muted" style="margin:0">2-step verification: DSM remembers Action Tunnel on ${esc(c.hostName)}, so no code is asked. <a href="#" data-act="dsmForget" data-arg="${esc(c.id)}">Forget</a></p>`:""}${connButtons(c)}</section>`}
// 1.0: the 2-step code, given when DSM asks for it
ACT.dsmCode=async(id,b)=>{const box=b.closest(".banner"),code=box.querySelector("[data-otp]").value.trim(),rem=box.querySelector("[data-otp-rem]").checked;const {c}=S.cview;if(!code){toast("Enter the code from the authenticator app");return}
 b.disabled=true;try{await api("/api/connector/action","POST",{id:c.id,action:"dsmCode",args:{code,remember:rem?"1":""}},c.host);toast(rem?"Connected · DSM remembers this device":"Connected");box.querySelector("[data-otp]").value="";if(CONN_DRAW)await CONN_DRAW()}catch(e){toast(e.message,6000)}finally{b.disabled=false}};
ACT.dsmForget=async()=>{const {c}=S.cview;if(!await confirmDo("Forget DSM's trust in this device? The next sign-in asks for a 2-step code again. (DSM may still list Action Tunnel under Personal › Security › Trusted devices; you can remove it there.)","Forget"))return;await api("/api/connector/action","POST",{id:c.id,action:"dsmForget"},c.host);toast("Forgotten");if(CONN_DRAW)CONN_DRAW()};
// 1.0: check the certificate the service shows and trust it by fingerprint (or stop trusting it)
ACT.connCert=async id=>{const c=(S.cview&&S.cview.c&&S.cview.c.id===id)?S.cview.c:((S.conns2||{}).connectors||[]).find(x=>x.id===id);if(!c)return;let d;
 try{d=(await api("/api/connector/detail?id="+encodeURIComponent(c.id)+"&item=cert",undefined,undefined,c.host)).data}catch(e){toast(e.message,6000);return}
 const fp=(d.sha256||"").match(/.{2}/g).join(":").toUpperCase(),dt=t=>new Date(t*1000).toLocaleDateString();
 const body=`<p class="small">${d.pinned&&d.pinMatches?'<span class="good">Trusted by fingerprint.</span> Action Tunnel accepts this certificate from this address and refuses any other.':d.pinned?'<span class="crit">The server shows a different certificate from the one trusted.</span> Trust it only if you know the server got a new certificate.':d.valid?'<span class="good">This certificate is valid</span> for this address: nothing needs trusting.':`This server's certificate cannot be checked the usual way${d.selfSigned?" (it is self-signed, as DSM's own certificate is)":""}. Compare the fingerprint below with the one the server shows (DSM: Control Panel › Security › Certificate), then trust it: Action Tunnel then accepts only this certificate from this address.`}</p>
  <table class="small"><tbody><tr><td class="muted">For</td><td>${esc((d.names||[]).join(", ")||d.subject)}</td></tr><tr><td class="muted">Issued by</td><td>${esc(d.issuer)}</td></tr><tr><td class="muted">Valid until</td><td>${esc(dt(d.notAfter))}</td></tr>
  <tr><td class="muted">SHA-256</td><td><code style="word-break:break-all">${esc(fp)}</code></td></tr>${d.why&&!d.valid?`<tr><td class="muted">Why not valid</td><td>${esc(d.why)}</td></tr>`:""}</tbody></table>
  <p class="xs muted">Kept on ${esc(c.hostName)} only. When the certificate is renewed, trust the new one here.</p>`;
 const can2=can("connectors.config");let pick=null;
 await dialog({title:"Certificate · "+c.name,body,wide:true,cancel:"Close",extra:can2?(d.pinned?`<button class="btn" data-ct="forget">Stop trusting</button>`:"")+(!d.pinMatches&&!(d.valid&&!d.pinned)?`<button class="btn pri" data-ct="trust">Trust this certificate</button>`:"")+`<span class="grow"></span>`:"",
  init:(dl,sig)=>dl.addEventListener("click",e=>{const x=e.target.closest("[data-ct]");if(!x)return;e.preventDefault();pick=x.dataset.ct;dl.querySelector("[data-close]").click()},{signal:sig})});
 if(!pick)return;try{await api("/api/connector/action","POST",{id:c.id,action:pick==="trust"?"certTrust":"certForget",args:{sha256:d.sha256}},c.host);toast(pick==="trust"?"Certificate pinned":"No longer trusted");if(CONN_DRAW)CONN_DRAW()}catch(e){toast(e.message,6000)}};
// 1.0: drive sleep. A Synology NAS cannot be put to sleep on command: DSM lets its drives
// sleep (hibernate) after they have been idle, and the whole NAS only shuts down.
async function synoSleep(c){let h;try{h=(await api("/api/connector/detail?id="+encodeURIComponent(c.id)+"&item=hibernation",undefined,undefined,c.host)).data}catch(e){toast(e.message,6000);return}
 const cur=+h.minutes||0,opts=[[0,"Never"],[10,"After 10 minutes idle"],[20,"After 20 minutes idle"],[30,"After 30 minutes idle"],[60,"After 1 hour idle"],[120,"After 2 hours idle"],[180,"After 3 hours idle"],[300,"After 5 hours idle"]];if(!opts.some(o=>o[0]===cur))opts.push([cur,"After "+cur+" minutes idle"]);
 let off=false;
 await dialog({title:"Sleep · "+c.name,body:`<p class="small">Synology NAS models cannot be put to sleep on command. DSM can let the drives sleep (hibernate) once nothing has used them for a while, which saves most of the power and noise; the NAS wakes them on the next access. To turn the NAS fully off, use <b>Shut down the NAS</b> (it can be woken with Wake-on-LAN if that is on in DSM).</p><p class="xs muted">Anything that keeps reading the drives (indexing, Docker, Action Tunnel's own file index on the drives) stops them from sleeping.</p>`,
  fields:[{key:"minutes",label:"Let the drives sleep",type:"select",value:String(cur),options:opts.map(([m,l])=>[String(m),l])}],ok:"Save",extra:`<button class="btn danger" data-sl="off">Shut down instead</button><span class="grow"></span>`,
  init:(dl,sig)=>dl.addEventListener("click",e=>{if(!e.target.closest("[data-sl]"))return;e.preventDefault();off=true;dl.querySelector("[data-close]").click()},{signal:sig}),
  onOk:async v=>{await api("/api/connector/action","POST",{id:c.id,action:"hibernate",args:{minutes:String(v.minutes)}},c.host);toast(+v.minutes?"Drives sleep when idle":"Drive sleep is off")}});
 if(off)ACT.connAct("shutdown")}
// 1.0: the folders of a volume, as a tree that opens folder by folder (DSM File Station)
ACT.synoTree=async vol=>{const {c,v}=S.cview;const x=((v.raw||{}).volumes||[]).find(y=>y.path===vol)||{name:vol};
 const load=tab=>api("/api/connector/detail?id="+encodeURIComponent(c.id)+"&item=tree&tab="+encodeURIComponent(tab),undefined,undefined,c.host).then(r=>r.data);
 const dt=t=>t?new Date(t*1000).toLocaleDateString():"";
 const rows=items=>items.map(f=>`<li data-path="${esc(f.path)}"${f.dir?' data-dir="1"':""}><div class="row nowrap tnode" style="gap:6px;padding:2px 4px;border-radius:6px;${f.dir?"cursor:pointer":""}">${f.dir?`<span class="tw" style="width:12px;display:inline-block">▸</span>${svg("folder",16)}`:`<span style="width:12px;display:inline-block"></span>${svg("file",16)}`}<span class="grow" style="overflow:hidden;text-overflow:ellipsis">${esc(f.name)}</span>${f.dir?"":`<span class="xs muted">${esc(bytes(f.size||0))}</span><span class="xs muted" style="min-width:80px;text-align:right">${esc(dt(f.mtime))}</span>`}</div></li>`).join("")||`<li class="xs muted" style="padding:2px 22px">Empty</li>`;
 let top;try{top=await load("vol:"+vol)}catch(e){toast(e.message,6000);return}
 await dialog({title:x.name+" · "+volSize(x.total||0),wide:true,cancel:"Close",
  body:`<p class="xs muted">Shared folders on ${esc(x.name)}, as DSM's File Station shows them to ${esc((v.raw||{}).user||"the addon's account")}. Click a folder to open it.</p><ul class="vtree" style="list-style:none;margin:0;padding:0;max-height:60vh;overflow:auto">${rows(top.items)}</ul>`,
  init:(dl,sig)=>dl.addEventListener("click",async e=>{const n=e.target.closest(".tnode"),li=n&&n.parentElement;if(!li||!li.dataset.dir)return;
   const sub=li.querySelector(":scope>ul");if(sub){sub.remove();li.querySelector(".tw").textContent="▸";return}
   li.querySelector(".tw").textContent="▾";const ul=document.createElement("ul");ul.style.cssText="list-style:none;margin:0;padding:0 0 0 18px";ul.innerHTML='<li class="xs muted" style="padding:2px 22px">Loading…</li>';li.appendChild(ul);
   try{const r=await load("dir:"+li.dataset.path);ul.innerHTML=rows(r.items)+(r.total>r.items.length?`<li class="xs muted" style="padding:2px 22px">and ${r.total-r.items.length} more</li>`:"")}catch(x){ul.innerHTML=`<li class="xs crit" style="padding:2px 22px">${esc(x.message)}</li>`}},{signal:sig})})};
async function actionForm(a){if(!a.fields||!a.fields.length)return {};const r=await dialog({title:a.label,fields:a.fields.map(f=>f.type==="file"?{key:f.key,label:f.label,type:"html",html:`<label class="f">${esc(f.label)}<input type="file" id="cf_${esc(f.key)}" accept=".torrent"></label>`}:{key:f.key,label:f.label,type:f.type==="select"?"select":f.type==="number"?"number":"text",options:f.type==="select"?[["","(none)"]].concat((f.options||[]).map(o=>[o,o])):undefined}),ok:a.label,
 onOk:async(v,d)=>{for(const f of a.fields.filter(f=>f.type==="file")){const file=d.querySelector("#cf_"+CSS.escape(f.key)).files[0];if(!file)throw new Error("Choose a file");v[f.key]=await new Promise(res=>{const fr=new FileReader();fr.onload=()=>res(fr.result.split(",")[1]);fr.readAsDataURL(file)})}Object.keys(v).forEach(k=>v[k]=String(v[k]));return v}});return r}
ACT.connAct=async a=>{const {c,v}=S.cview;if(a==="backups"&&c.type==="asus"){asusBackups(c);return}if(a==="sleep"&&c.type==="synology"){synoSleep(c);return}if(a==="webui"){openAddonFrame(c,!WV&&!ADDON_IN_WINDOW.includes(c.type)&&window.open("about:blank","_blank"));return}const act=v.actions.find(x=>x.id===a);if(act.confirm&&!await confirmDo(esc(act.confirm),act.label,act.danger))return;const args=await actionForm(act);if(args===null)return;await api("/api/connector/action","POST",{id:c.id,action:a,args},c.host);toast("Done")};
ACT.connItem=async(a,b)=>{const {c,v}=S.cview;const act=(v.itemActions||[]).find(x=>x.id===a)||{id:a,label:a};if(act.confirm&&!await confirmDo(esc(act.confirm),act.label,act.danger))return;const args=await actionForm(act);if(args===null)return;
 await api("/api/connector/action","POST",{id:c.id,action:a,items:[b.dataset.item],args},c.host);toast("Done")};
// 0.9.2: ASUS router backups: up to 10 dated settings files and a copy of the port forwarding
// list each time it changes, kept by the device that hosts the addon, with Download and Restore.
// 0.9.3: copy schedule (off / every 1-30 days), Delete, and a star for fallback copies that the
// keep-10 rule never deletes (at least one always has it; the first copy gets it).
async function asusBackups(c){let r;try{r=(await api("/api/connector/detail?id="+encodeURIComponent(c.id)+"&item=backups&tab=list",undefined,undefined,c.host)).data}catch(e){toast(e.message,6000);return}
 const dt=t=>t?new Date(t*1000).toLocaleString():"";let pick=null;
 const stars=r.settings.filter(f=>f.star).length;
 const cfg=r.settings.map(f=>`<tr><td><button class="btn sm ghost" data-bk="${f.star?"us":"st"}" data-n="${esc(f.name)}" title="${f.star?(stars>1?"Fallback copy: never deleted automatically. Click to take the star off":"Fallback copy: never deleted automatically. At least one copy keeps the star; star another to move it"):"Star as a fallback copy: never deleted automatically"}" style="font-size:16px;line-height:1;color:${f.star?"#f5b301":"inherit"}">${f.star?"★":"☆"}</button></td><td>${esc(dt(f.time))}</td><td>${esc(f.reason||"")}</td><td>${esc(f.model||"")}</td><td class="r">${f.size?esc(bytes(f.size)):""}</td><td class="r" style="white-space:nowrap"><button class="btn sm" data-bk="dl" data-n="${esc(f.name)}">Download</button> <button class="btn sm" data-bk="ds" data-n="${esc(f.name)}"${f.star&&stars<2&&r.settings.length>1?' disabled title="The last fallback copy: star another copy first"':""}>Delete</button> <button class="btn sm danger" data-bk="rs" data-n="${esc(f.name)}">Restore</button></td></tr>`).join("")||`<tr><td class="empty" colspan="6">${r.days?"No copy yet: the first is made within a minute or two of the addon connecting":"No copy yet: scheduled copies are off (use Back up now, or choose a schedule)"}</td></tr>`;
 const every=[[0,"Off"],[1,"Every day"],[3,"Every 3 days"],[7,"Every week"],[14,"Every 2 weeks"],[30,"Every 30 days"]];if(!every.some(x=>x[0]===r.days))every.push([r.days,"Every "+r.days+" days"]);
 const rules=p=>p.rules.length?`<table class="small"><thead><tr><th>Name</th><th>Outside port</th><th>Address</th><th>Inside port</th><th>Protocol</th></tr></thead><tbody>${p.rules.map(x=>`<tr>${[0,1,2,3,4].map(i=>`<td>${esc(x[i]||"")}</td>`).join("")}</tr>`).join("")}</tbody></table>`:`<p class="small muted">No rules</p>`;
 const ports=r.ports.map((p,i)=>`<details${i===0?" open":""}><summary>${esc(dt(p.time))} · ${esc(p.reason||"")} · ${p.rules.length} rule${p.rules.length===1?"":"s"}${p.enable==="0"?" · Virtual Server off":""}${p.ok?"":' <span class="pill crit">damaged</span>'}${i===0?' <span class="pill good">now</span>':""}</summary>${rules(p)}${i>0?`<div style="margin-top:6px">${p.ok?`<button class="btn sm danger" data-bk="rp" data-n="${esc(p.name)}">Restore this list</button> `:""}<button class="btn sm" data-bk="dp" data-n="${esc(p.name)}">Delete</button></div>`:""}</details>`).join("")||`<p class="small muted">No copy yet</p>`;
 await dialog({title:"Router backups · "+c.name,wide:true,cancel:"Close",
  extra:`<button class="btn" data-bk="now">Back up now</button><span class="grow"></span>`,
  body:`<p class="small muted">Kept on ${esc(c.hostName)}. While the schedule is on, the router's settings file is copied on that schedule and when its port forwarding changes; it is always copied before a restore. The newest ${r.keep} copies without a star stay; copies with a star (★) are fallbacks that are only deleted when you delete them. At least one copy keeps the star: the first copy taken has it unless you move it. The port forwarding list is copied every time it changes (the newest ${r.keepPorts} stay).</p>
  <label class="f" style="max-width:260px">Copy the settings file automatically<select data-bkdays>${every.map(([d,l])=>`<option value="${d}"${d===r.days?" selected":""}>${esc(l)}</option>`).join("")}</select></label>
  <h4>Router settings files</h4><div class="scroll"><table class="small"><thead><tr><th title="Fallback">★</th><th>Date</th><th>Why</th><th>Model</th><th class="r">Size</th><th></th></tr></thead><tbody>${cfg}</tbody></table></div>
  <h4 style="margin-top:14px">Port forwarding (WAN › Virtual Server)</h4>${ports}`,
  init:(d,sig)=>{d.addEventListener("click",e=>{const b=e.target.closest("[data-bk]");if(!b||b.disabled)return;e.preventDefault();pick={a:b.dataset.bk,n:b.dataset.n};d.querySelector("[data-close]").click()},{signal:sig});
   d.querySelector("[data-bkdays]").addEventListener("change",async e=>{const days=e.target.value;try{await api("/api/connector/action","POST",{id:c.id,action:"backupSchedule",items:[],args:{days}},c.host);toast(+days?"Schedule saved":"Scheduled copies are off")}catch(x){toast(x.message,6000);e.target.value=String(r.days)}},{signal:sig})}});
 if(!pick)return;const act=(action,n)=>api("/api/connector/action","POST",{id:c.id,action,items:n?[n]:[]},c.host);
 try{if(pick.a==="dl"){const f=(await api("/api/connector/detail?id="+encodeURIComponent(c.id)+"&item=backups&tab="+encodeURIComponent("file:"+pick.n),undefined,undefined,c.host)).data;
   const bin=atob(f.data),u8=new Uint8Array(bin.length);for(let i=0;i<bin.length;i++)u8[i]=bin.charCodeAt(i);const url=URL.createObjectURL(new Blob([u8],{type:"application/octet-stream"}));const l=document.createElement("a");l.href=url;l.download=f.name;document.body.appendChild(l);l.click();l.remove();setTimeout(()=>URL.revokeObjectURL(url),5000);return}
  if(pick.a==="now"){toast("Copying the router's settings…");await act("backupNow");toast("Backup kept")}
  if(pick.a==="st"||pick.a==="us")await act(pick.a==="st"?"starSettings":"unstarSettings",pick.n);
  if(pick.a==="ds"){if(!await confirmDo("Delete this copy of the router's settings? It cannot be brought back.","Delete",true))return asusBackups(c);await act("deleteSettings",pick.n);toast("Copy deleted")}
  if(pick.a==="dp"){if(!await confirmDo("Delete this copy of the port forwarding list? It cannot be brought back.","Delete",true))return asusBackups(c);await act("deletePorts",pick.n);toast("Copy deleted")}
  if(pick.a==="rp"){if(!await confirmDo("Put this port forwarding list back on the router? The current list is kept as a copy first, and the router's firewall restarts (a few seconds).","Restore list",true))return asusBackups(c);await act("restorePorts",pick.n);toast("Port forwarding restored")}
  if(pick.a==="rs"){if(!await confirmDo("Restore the router's settings from this file? The current settings are copied first. <b>The router then restarts with these settings: the network and the internet are down for a few minutes</b>, and everything changed on the router since this date (Wi-Fi, passwords, port forwarding) goes back to how it was.","Restore and restart router",true))return asusBackups(c);await act("restoreSettings",pick.n);toast("The router is restarting with the restored settings",8000);return}
 }catch(e){toast(e.message,8000)}
 asusBackups(c)}
// 0.7.8: a small menu at the ⋯ button, as wide as its longest item (was a dialog with a list)
ACT.connItemMore=async(a,b)=>{const {v}=S.cview;const it=v.items.find(x=>x.id===b.dataset.item);if(!it)return;
 document.querySelectorAll(".imenu").forEach(m=>m.remove());const m=document.createElement("div");m.className="umenu imenu";m.setAttribute("role","menu");
 m.innerHTML=(it.actions||[]).map(x=>{const d=(v.itemActions||[]).find(y=>y.id===x)||{label:x};return `<button type="button" role="menuitem" data-ia="${esc(x)}" class="${d.danger?"crit":""}">${esc(d.label)}</button>`}).join("");
 document.body.appendChild(m);const r=b.getBoundingClientRect();m.style.position="fixed";m.style.zIndex=60;m.style.minWidth="0";m.style.width="max-content";
 m.style.left=Math.max(8,Math.min(innerWidth-m.offsetWidth-8,r.right-m.offsetWidth))+"px";m.style.top=(r.bottom+m.offsetHeight+8>innerHeight?Math.max(8,r.top-m.offsetHeight-4):r.bottom+4)+"px";
 const off=e=>{if(!m.contains(e.target)){m.remove();removeEventListener("pointerdown",off,true)}};setTimeout(()=>addEventListener("pointerdown",off,true));
 m.addEventListener("click",e=>{const x=e.target.closest("[data-ia]");if(!x)return;m.remove();removeEventListener("pointerdown",off,true);ACT.connItem(x.dataset.ia,b)})};
// which settings each service uses (0.7.0): the others are hidden, so a qBittorrent addon
// is not asked for a DSM 2-step code or an OctoPrint API key
const CONN_FIELDS={qbittorrent:{f:["url","user","pass","insecure"],name:"qBittorrent",url:"http://localhost:8080",urlLabel:"qBittorrent Web UI address",passLabel:"Password (leave user and password empty if qBittorrent bypasses sign-in for this address)"},
 // 1.0: no 2-step code here: the addon page asks for one when DSM wants it
 synology:{f:["url","user","pass","insecure"],name:"Synology NAS",url:"https://192.168.1.10:5001",urlLabel:"DSM address",passLabel:"Password (an account with 2-step verification works: the addon page asks for the code when DSM wants one)"},
 octoprint:{f:["url","apikey","camurl","insecure"],name:"OctoPrint",url:"http://octopi.local",urlLabel:"OctoPrint address"},
 asus:{f:["url","user","pass","autologin","insecure"],name:"ASUS router",url:"http://192.168.1.1",urlLabel:"Router address (the web interface, such as http://router.asus.com or http://192.168.50.1)",passLabel:"Router password"},
 // experimental: tested against simulated routers only
 netgear:{f:["url","user","pass","insecure"],name:"Netgear router",url:"http://routerlogin.net",urlLabel:"Router address (such as http://routerlogin.net or http://192.168.1.1)",passLabel:"Router admin password"},
 tplink:{f:["url","pass","insecure"],name:"TP-Link router",url:"http://192.168.0.1",urlLabel:"Router address (such as http://192.168.0.1 or http://192.168.1.1)",passLabel:"Router password (the one for the router's own web page)"},
 // 0.7.6: Action Tunnel runs its own Pi-hole on the Primary or Secondary Cluster Master; nothing to enter
 pihole:{f:[],name:"Pi-hole",hosted:true},
 piholeOld:{f:["url","pass","apikey","insecure"],name:"Pi-hole",url:"http://localhost",urlLabel:"Pi-hole address",passLabel:"Pi-hole web password or app password (Pi-hole 6)",apiLabel:"API token (Pi-hole 5 only: Settings › API › Show API token)"},
 exec:{f:["command"],name:"External program"}};
ACT.connEdit=async a=>{const c=a?S.conns2.connectors.find(x=>x.id===a):{type:"qbittorrent",settings:{},rules:[]};
 // a Pi-hole addon made before 0.7.6 points at a Pi-hole of its own: it keeps its address fields
 const oldPh=!!a&&c.type==="pihole"&&c.settings.hosted!=="1",FT=t=>t==="pihole"&&oldPh?CONN_FIELDS.piholeOld:CONN_FIELDS[t]||CONN_FIELDS.qbittorrent;const cf=FT(c.type);
 const pri=S.site.primary||S.site.relay,sec=S.site.secondary,hostAll=[["","The Cluster Master (usually the always-on agent)"]].concat(S.site.nodes.map(n=>[n.id,n.name])),
  hostPh=[[pri,"Primary Cluster Master · "+nodeName(pri)]].concat(sec?[[sec,"Secondary Cluster Master · "+nodeName(sec)]]:[]);
 await dialog({title:a?"Addon settings":"Add addon",fields:[{key:"type",label:"Service",type:"select",value:c.type,options:S.conns2.types.filter(t=>t.id!=="exec"||S.me.master).map(t=>[t.id,t.name])},{key:"name",label:"Name",value:c.name||cf.name,required:true},
 {key:"host",label:"Runs on",type:"select",value:c.host||"",options:hostAll},
 {key:"url",label:cf.urlLabel||"Address",value:c.settings.url||cf.url||"",placeholder:"http://192.168.1.40:8080"},{key:"user",label:"User name",value:c.settings.user||"admin"},{key:"pass",label:cf.passLabel||"Password",type:"password",placeholder:a?"(unchanged)":""},{key:"otp",label:"DSM 2-step code (only if the account uses one)",value:""},{key:"apikey",label:cf.apiLabel||"API key (OctoPrint: Settings › Application Keys, or Settings › API)",type:"password",placeholder:a&&c.settings.apikey?"(unchanged)":""},
 {key:"camurl",label:"Webcam stream address (optional: found from OctoPrint when empty; a 127.0.0.1 address is changed to the printer's)",value:c.settings.camurl||"",placeholder:"http://octopi.local/webcam/?action=stream"},
 {key:"autologin",label:"Sign in to the router page by itself (with the user name and password above)",type:"check",value:c.settings.autologin!=="0",help:"Open router page skips the router's sign-in. The password stays on the Action Tunnel device; the browser only gets the router's session."},
 {key:"insecure",label:"Accept an invalid certificate (expired or self-signed)",type:"check",value:c.settings.insecure==="1",help:"Warning: the connection stays encrypted, but Action Tunnel can no longer tell whether it is really talking to your server. Use only for a server you control."},
 {key:"command",label:"Program path",value:c.settings.command||""}],ok:"Save",
 init:d=>{const ts=d.querySelector('[name="type"]'),nm=d.querySelector('[name="name"]'),url=d.querySelector('[name="url"]');let prev=c.type;
  const lab=k=>{const e=d.querySelector(`[name="${k}"]`);return e&&e.closest("label")};
  const setText=(k,t)=>{const l=lab(k);if(l&&t&&l.firstChild&&l.firstChild.nodeType===3)l.firstChild.textContent=t};
  const asN=document.createElement("div");asN.innerHTML=asusNote(`<b>Only with an ASUS router.</b> Linking it turns on:<ul><li>The router's status page, Reboot and Restart Wi-Fi, and Open router page signed in</li><li>Backups of the router's settings and port forwarding list</li><li>The router's HTTPS certificate for the cluster</li><li>The front door's port forward when UPnP is refused</li><li>Device names and static routes from the router</li></ul>Everything that needs it carries this badge.`,true);ts.closest("label").after(asN.firstChild);const asNote=ts.closest("label").nextElementSibling;
  const exN=document.createElement("div");exN.className="banner warn small";exN.innerHTML="<span class='grow'><b>Experimental: not yet tried on a real router.</b> Firmware can differ between models. Actions that can cut the network off ask you to type a word first, and you should only use them when you can get to the router. If something is wrong, save a report with <b>Diagnostics</b> on the addon page.</span>";asNote.after(exN);
  const hs0=d.querySelector('[name="host"]'),phNote=document.createElement("p");phNote.className="small muted";phNote.textContent="Action Tunnel installs and runs Pi-hole on this device (in Docker where there is Docker, otherwise with Pi-hole's own installer on Raspberry Pi OS, Debian or Ubuntu). Every device of the site can then use it as its DNS server; VPN clients use it by themselves. Its web interface uses port 8053.";hs0.closest("label").after(phNote);
  const sync=()=>{const t=ts.value,f=FT(t);
   // Pi-hole: only the Primary or the Secondary Cluster Master
   const want=f.hosted?hostPh:hostAll,cur=hs0.value;if(hs0.options.length!==want.length||[...hs0.options].some((o,i)=>o.value!==want[i][0])){hs0.innerHTML=want.map(([v,l])=>`<option value="${esc(v)}">${esc(l)}</option>`).join("");hs0.value=want.some(w=>w[0]===cur)?cur:want[0][0]}
   phNote.classList.toggle("hide",!f.hosted);asNote.classList.toggle("hide",t!=="asus");exN.classList.toggle("hide",!EXPROUTER.includes(t));
   ["url","user","pass","otp","apikey","camurl","autologin","insecure","command"].forEach(k=>{const l=lab(k);if(l){l.classList.toggle("hide",!f.f.includes(k));const h=l.nextElementSibling;if(h&&h.tagName==="P")h.classList.toggle("hide",!f.f.includes(k))}});
   setText("url",f.urlLabel||"Address");setText("pass",f.passLabel||"Password");setText("apikey",f.apiLabel||"API key (OctoPrint: Settings › Application Keys, or Settings › API)");
   const pf=CONN_FIELDS[prev]||{};if(!a&&(!nm.value||nm.value===pf.name))nm.value=f.name;if(!a&&(!url.value||url.value===pf.url))url.value=f.url||"";
   prev=t};
  ts.addEventListener("change",sync);sync()},
 onOk:async v=>{if(!a&&v.type==="pihole"){setTimeout(()=>piWizard({name:v.name,host:v.host,settings:{},rules:[]}));return}
  const f=FT(v.type),s=Object.assign({},v.type===c.type?c.settings:{},{insecure:v.insecure&&f.f.includes("insecure")?"1":""});f.f.forEach(k=>{if(k!=="insecure"&&k!=="autologin")s[k]=v[k]||""});if(f.f.includes("autologin"))s.autologin=v.autologin?"1":"0";if(f.hosted)s.hosted="1";delete s.otp;
  const r=await api("/api/connectors","POST",{id:a||"",name:v.name,type:v.type,host:v.host,settings:s,rules:c.rules||[]});CONN_NEW[r.id||a]=Date.now();
  toast("Saved · establishing the connection…");if(!a&&r.id)go("connectors/"+r.id);else route()}})};
// ---------- Pi-hole configuration wizard ----------
// Looks at the chosen device before anything is installed (Docker, the Synology helper, port 53),
// offers the fix that fits, and saves the addon once the device is ready.
const PI_UPSTREAMS=[["","Leave as it is"],["cloudflare","Cloudflare (1.1.1.1)"],["google","Google (8.8.8.8)"],["quad9","Quad9 (9.9.9.9, blocks known malware)"]];
// what Finish does on the chosen device
function piPlanHTML(r){if(r.running||!r.how)return"";
 const t=r.os==="synology"?["In Container Manager (Docker) on the NAS","The Action Tunnel helper task downloads Pi-hole's official image and runs it. You do not have to open Container Manager or type Linux commands after adding the task."]:
  r.how==="native"?["Directly on the device, no containers","Pi-hole's own installer runs by itself (a few minutes) and Pi-hole starts with the device. No Docker, nothing to type."]:
  ["In Docker on this device","Action Tunnel downloads Pi-hole's official image and runs it, restarted with the device. A Raspberry Pi or Debian device runs it without Docker."];
 return `<div class="banner" style="display:block"><b>What happens: ${esc(t[0])}</b><div class="xs muted">${esc(t[1])}</div></div>`}
function piReportHTML(r,bind){const row=(ok,t,sub)=>`<div class="row nowrap" style="gap:8px;align-items:flex-start"><span class="pill ${ok?"good":"warn"}">${ok?"OK":"Fix"}</span><div><div>${esc(t)}</div>${sub?`<div class="xs muted">${esc(sub)}</div>`:""}</div></div>`;
 if(r.running)return row(true,"Pi-hole already answers on this device","Finish links it to the addon.");
 const who=[...new Set(r.listeners.map(l=>(l.name||"a program")+" on "+l.addr))].join(", "),ok53=!r.listeners.length||(bind&&r.binds.includes(bind));
 let h=row(!r.problem&&!!r.how,!r.how?"Pi-hole cannot run here":r.problem?"Not ready yet":"This device can run Pi-hole",r.problem);
 h+=row(ok53,ok53?(r.listeners.length?"Port 53: Pi-hole answers on "+bind+" only":"Port 53 (DNS) is free"):"Port 53 (DNS) is in use",r.listeners.length?"Held by "+who:"");
 if(!ok53)h+=r.advice.map(a=>`<p class="small" style="margin:0">${esc(a)}</p>`).join("");
 if(r.fix==="resolved")h+=`<button type="button" class="btn sm pri" data-pi="fix" style="align-self:flex-start">Free port 53</button>`;
 if(r.binds.length)h+=`<label class="f">Answer on<select data-pi="bind"><option value="">Every address (needs port 53 free)</option>${r.binds.map(ip=>`<option value="${esc(ip)}"${ip===bind?" selected":""}>${esc(ip)} only</option>`).join("")}</select></label>`;
 if(r.helper==="ok")h=row(true,"Helper task is set up","Nothing to add in DSM.")+h;
 else if(r.command&&r.helper==="missing"){const steps=`<p class="small" style="margin:6px 0">DSM › Control Panel › Task Scheduler › Create › Triggered Task › User-defined script. User <b>root</b>, event <b>Boot-up</b>, and this script. Then select the task and press Run.</p><code style="word-break:break-all">${esc(r.command)}</code><div><button type="button" class="btn sm" data-pi="copy">${svg("copy",14)}Copy</button></div>`;
  h+=r.added?`<p class="small" style="margin:0">Do not make a new one: in DSM › Control Panel › Task Scheduler, select it, press <b>Run</b>, then Check again.</p><details><summary class="small">The task is gone? Show how to make it</summary>${steps}</details>`:
  `<p class="small" style="margin:0"><b>Already added it</b>, here or for shared folders? It is the same task: select it in Task Scheduler, press <b>Run</b>, then Check again. Do not make a second one.</p><details open><summary class="small">Not added yet</summary>${steps}</details>`}
 return piPlanHTML(r)+h}
async function piWizard(c){const pri=S.site.primary||S.site.relay,sec=S.site.secondary,hosts=[[pri,"Primary Cluster Master · "+nodeName(pri)]].concat(sec?[[sec,"Secondary Cluster Master · "+nodeName(sec)]]:[]);
 let host=hosts.some(h=>h[0]===c.host)?c.host:pri,bind=c.settings.bind||"",rep=null,old=false,seq=0;
 await dialog({title:"Pi-hole configuration wizard",wide:true,ok:c.id?"Save":"Finish",
  body:`<label class="f">1. Device that runs Pi-hole<select data-pi="host">${hosts.map(([v,l])=>`<option value="${esc(v)}"${v===host?" selected":""}>${esc(l)}</option>`).join("")}</select></label>
  ${sec?"":`<p class="xs muted" style="margin:0">To run it on a Raspberry Pi or other Linux device instead, choose it as Fallback Cluster Master in Settings › Cluster › Cluster Masters.</p>`}
  <label class="f">2. Where Pi-hole asks for names it does not block<select data-pi="up">${PI_UPSTREAMS.map(([v,l])=>`<option value="${v}"${v===(c.settings.upstream||"")?" selected":""}>${esc(l)}</option>`).join("")}</select></label>
  <div class="row between"><b>3. Check</b><button type="button" class="btn sm ghost" data-pi="again">${svg("refresh",14)}Check again</button></div>
  <div class="col" data-pi="report" style="gap:10px"></div>
  <p class="small muted">After Finish, set this device as the DNS server in your router; the addon page shows the address. VPN clients use it by themselves.</p>
  ${c.id?"":`<p class="small muted" style="margin:0">Already have a Pi-hole? <a href="#" data-pi="old">Link it by its address instead</a>.</p>`}`,
  init:(d,sig)=>{const box=d.querySelector('[data-pi="report"]'),ok=d.querySelector("#dok");
   const show=()=>{box.innerHTML=piReportHTML(rep,bind);ok.disabled=!(rep.running||(!rep.problem&&rep.how&&(!rep.listeners.length||rep.binds.includes(bind))))};
   const check=async fix=>{const n=++seq;ok.disabled=true;box.innerHTML=`<div class="banner"><span class="spin"></span><span class="grow">Checking ${esc(nodeName(host))}…</span></div>`;
    try{const r=await api("/api/pihole/setup",fix?"POST":undefined,fix?{fix}:undefined,host);if(n!==seq)return;rep=r;if(!r.binds.includes(bind))bind=r.listeners.length&&r.binds.length?r.binds[0]:"";show()}
    catch(e){if(n===seq)box.innerHTML=`<div class="banner crit"><span class="grow">${esc(nodeName(host))} could not be checked: ${esc(e.message)}. It must be awake and on this version of Action Tunnel.</span></div>`}};
   d.addEventListener("click",e=>{const x=e.target.closest("[data-pi]");if(!x||x.tagName==="SELECT")return;const k=x.dataset.pi;
    if(k==="again")check();else if(k==="fix")check("resolved");else if(k==="copy")copyText(rep.command);else if(k==="old"){e.preventDefault();old=true;d.querySelector("[data-close]").click()}},{signal:sig});
   d.addEventListener("change",e=>{const k=e.target.dataset.pi;if(k==="host"){host=e.target.value;bind="";check()}else if(k==="bind"){bind=e.target.value;show()}},{signal:sig});
   check()},
  onOk:async()=>{const s=Object.assign({},c.settings,{hosted:"1",upstream:d0("up"),bind:rep.running?c.settings.bind||"":bind,setup:String(Date.now())});
   const r=await api("/api/connectors","POST",{id:c.id||"",name:c.name,type:"pihole",host,settings:s,rules:c.rules||[]});CONN_NEW[r.id||c.id]=Date.now();
   toast("Saved · setting up Pi-hole…");if(!c.id&&r.id)go("connectors/"+r.id);else route()}});
 function d0(k){return $("#dlg").querySelector(`[data-pi="${k}"]`).value}
 if(old)piLink(c,host)}
// a Pi-hole that runs already: only its address and password
async function piLink(c,host){await dialog({title:"Link a Pi-hole",ok:"Save",fields:[{key:"url",label:CONN_FIELDS.piholeOld.urlLabel,value:CONN_FIELDS.piholeOld.url,required:true},{key:"pass",label:CONN_FIELDS.piholeOld.passLabel,type:"password"},{key:"apikey",label:CONN_FIELDS.piholeOld.apiLabel,type:"password"}],
 onOk:async v=>{const r=await api("/api/connectors","POST",{id:"",name:c.name,type:"pihole",host,settings:{url:v.url,pass:v.pass,apikey:v.apikey},rules:[]});CONN_NEW[r.id]=Date.now();toast("Saved · establishing the connection…");go("connectors/"+r.id)}})}
ACT.piWizard=id=>{const c=((S.conns2||{}).connectors||[]).find(x=>x.id===id);if(c)piWizard(c)};
// addons saved a moment ago: "not running on this device" only means the host has not started it yet
const CONN_NEW={},CONN_OK={};
function connStarting(id){return Date.now()-(CONN_NEW[id]||0)<40000}
function connWaitHTML(c,msg){return `<section class="card"><div class="row between"><div class="row nowrap" style="gap:10px">${addonIcon(c,32)}<div><h3 style="font-size:17px">${esc(c.name)}</h3><p class="small muted">${esc(c.settings.url||"")} · hosted by ${esc(c.hostName)}</p></div></div><span class="pill warn">Connecting</span></div>
 <div class="banner"><span class="spin"></span><span class="grow">Establishing connection, please wait…${msg?`<br><span class="xs muted">${esc(msg)}</span>`:""}</span></div>${connButtons(c)}</section>`}
ACT.connDel=async a=>{if(await confirmDo("Remove this addon? Nothing changes on the service itself.","Remove",true)){await api("/api/connectors?id="+a,"DELETE");go("connectors")}};
ACT.connRules=async a=>{const c=S.conns2.connectors.find(x=>x.id===a);const rules=JSON.parse(JSON.stringify(c.rules||[]));const roots=await api("/api/fs/roots");
 const locs=[["","(choose)"]];roots.nodes.forEach(n=>n.folders.forEach(f=>locs.push([`n/${n.id}/${f}`,`${n.name} / ${f}`])));roots.storage.forEach(s=>locs.push([`s/${s.id}`,s.name]));
 const ruleHTML=(r,i)=>`<div class="card" style="padding:12px" data-rule="${i}"><div class="row end">${fieldHTML({key:"event",label:"When",type:"select",value:r.event,options:c.type==="octoprint"?[["finished","A print finishes"],["errored","A print fails"]]:c.type==="asus"?[["joined","A device joins the network"]]:c.type==="pihole"?[["errored","Ad blocking is turned off"]]:[["finished","A download finishes"],["errored","A download fails"],["lowspace","Free space is low"]]})}
  ${fieldHTML({key:"category",label:"Category (empty = any)",value:r.category})}${fieldHTML({key:"action",label:"Then",type:"select",value:r.action,options:[["notify","Notify"],["transfer","Copy the files to a folder (waking it first)"],["pause_all","Pause all downloads and notify"]]})}
  ${fieldHTML({key:"srcLoc",label:"Folder that holds the save path",type:"select",value:r.srcLoc,options:locs})}${fieldHTML({key:"savePrefix",label:"Save path on the qBittorrent server",value:r.savePrefix,placeholder:"/downloads"})}
  ${fieldHTML({key:"dst",label:"Copy to",type:"select",value:r.dst,options:locs})}${fieldHTML({key:"threshold",label:"Low space threshold (GB)",type:"number",value:r.threshold||20})}${fieldHTML({key:"wake",label:"Wake the destination first and put it back to sleep after",type:"check",value:r.wake!==false})}
  <button class="btn sm ghost danger" data-del-rule="${i}" type="button">Remove rule</button></div></div>`;
 await dialog({title:"Automation rules · "+c.name,wide:true,body:`<div id="rules" class="col">${rules.map(ruleHTML).join("")}</div><button class="btn" type="button" id="addrule">${svg("plus",16)}Add rule</button>`,ok:"Save",
  init:d=>{d.querySelector("#addrule").onclick=()=>{d.querySelector("#rules").insertAdjacentHTML("beforeend",ruleHTML({event:"finished",action:"notify",wake:true},d.querySelectorAll("[data-rule]").length))};
   d.addEventListener("click",e=>{const x=e.target.closest("[data-del-rule]");if(x)x.closest("[data-rule]").remove()})},
  onOk:async(v,d)=>{const out=[...d.querySelectorAll("[data-rule]")].map(el=>{const r=formValues(el);r.threshold=+r.threshold;return r});
   await api("/api/connectors","POST",{id:a,name:c.name,type:c.type,host:c.host===S.site.relay?"":c.host,settings:c.settings,rules:out});route()}})};

// ---------- shortcut bar (0.6.5) ----------
// A column of rounded squares on the right: each opens an addon (qBittorrent, DSM…) in a
// window over the current page. An empty square with a + pins another one. Pinned
// shortcuts are saved with the account, so the Android app shows the same ones.
async function renderShortcuts(){const el=$("#shortcuts");if(el===NOWHERE||!S.me)return;
 if(!canAny("connectors.view")){el.classList.add("hide");document.body.classList.remove("has-sc");return}
 el.classList.remove("hide");document.body.classList.add("has-sc");
 if(!S.conns2||Date.now()-(S.conns2.t||0)>60000){try{S.conns2=await api("/api/connectors");S.conns2.t=Date.now()}catch(e){S.conns2=S.conns2||{connectors:[],types:[]}}}
 const all=S.conns2.connectors||[],pins=(S.prefs.shortcuts||[]).filter(id=>all.some(c=>c.id===id));
 const ini=n=>(n||"?").split(/\s+/).map(w=>w[0]).join("").slice(0,2).toUpperCase();
 el.innerHTML=`<button class="sctoggle" data-act="scToggle" aria-label="Shortcuts" title="Shortcuts">${svg("connectors",18)}</button><div class="scl">`+pins.map(id=>{const c=all.find(x=>x.id===id),h=nodeById(c.host);
  return `<div class="scw" draggable="true" data-scid="${esc(id)}"><button class="sc" data-act="scOpen" data-arg="${esc(id)}" title="${esc(c.name)}${h&&!h.online?" ("+esc(h.name)+" is asleep)":""}">${MARKED.includes(c.type)?addonIcon(c,34):`<span>${esc(ini(c.name))}</span>`}${h&&!h.online?'<i class="dot off"></i>':""}</button><button class="scx" data-act="scUnpin" data-arg="${esc(id)}" aria-label="Remove ${esc(c.name)} from shortcuts" title="Remove shortcut">${svg("x",12)}</button><span class="scn">${esc(c.name)}</span></div>`}).join("")+
  `<div class="scw"><button class="sc add" data-act="scAdd" title="Add a shortcut" aria-label="Add a shortcut">${svg("plus",22)}</button></div>${pins.length>1?`<button class="btn icon ghost sm" data-act="scArrange" title="Arrange the shortcuts (or drag them)" aria-label="Arrange the shortcuts">${svg("transfers",14)}</button>`:""}</div>`;
 scDrag(el)}
// rearranging (0.7.0): drag a shortcut above another, or use Arrange. The order is saved with
// the account, so the Android app shows the same order.
function scDrag(el){let from=null;
 el.querySelectorAll(".scw[data-scid]").forEach(w=>{
  w.ondragstart=e=>{from=w.dataset.scid;w.classList.add("dragging");e.dataTransfer.effectAllowed="move";try{e.dataTransfer.setData("text/plain",from)}catch(_){}};
  w.ondragend=()=>{w.classList.remove("dragging");el.querySelectorAll(".dropb").forEach(x=>x.classList.remove("dropb"))};
  w.ondragover=e=>{if(!from||from===w.dataset.scid)return;e.preventDefault();el.querySelectorAll(".dropb").forEach(x=>x.classList.remove("dropb"));w.classList.add("dropb")};
  w.ondrop=async e=>{e.preventDefault();const to=w.dataset.scid;if(!from||from===to)return;const l=(S.prefs.shortcuts||[]).filter(x=>x!==from);l.splice(l.indexOf(to),0,from);from=null;S.prefs.shortcuts=l;renderShortcuts();await savePrefs()}});
 const add=el.querySelector(".sc.add");if(add){const w=add.parentElement;w.ondragover=e=>{if(from){e.preventDefault();w.classList.add("dropb")}};w.ondragleave=()=>w.classList.remove("dropb");
  w.ondrop=async e=>{e.preventDefault();if(!from)return;S.prefs.shortcuts=(S.prefs.shortcuts||[]).filter(x=>x!==from).concat(from);from=null;renderShortcuts();await savePrefs()}}}
ACT.scArrange=async()=>{document.body.classList.remove("sc-open");const all=(S.conns2&&S.conns2.connectors)||[];let l=(S.prefs.shortcuts||[]).filter(id=>all.some(c=>c.id===id));
 const row=(id,i)=>{const c=all.find(x=>x.id===id);return `<div class="row nowrap card" style="padding:8px 10px;gap:8px">${addonIcon(c,22)}<b class="grow ell">${esc(c.name)}</b><button type="button" class="btn icon ghost sm" data-mv="${i}:-1" ${i?"":"disabled"} aria-label="Move up">${svg("chevup",16)}</button><button type="button" class="btn icon ghost sm" data-mv="${i}:1" ${i<l.length-1?"":"disabled"} aria-label="Move down">${svg("chev",16)}</button></div>`};
 const r=await dialog({title:"Arrange shortcuts",body:`<p class="small muted">Top to bottom, as in the shortcut bar. You can also drag the shortcuts in the bar.</p><div id="scar" class="col" style="gap:6px">${l.map(row).join("")}</div>`,ok:"Save",
  init:d=>d.addEventListener("click",e=>{const b=e.target.closest("[data-mv]");if(!b)return;e.preventDefault();const [i,dl]=b.dataset.mv.split(":").map(Number),j=i+dl;[l[i],l[j]]=[l[j],l[i]];d.querySelector("#scar").innerHTML=l.map(row).join("")})});
 if(!r)return;S.prefs.shortcuts=l;await savePrefs();renderShortcuts()};
ACT.scToggle=()=>document.body.classList.toggle("sc-open");
ACT.scAdd=async()=>{document.body.classList.remove("sc-open");const all=(S.conns2&&S.conns2.connectors)||[],pins=S.prefs.shortcuts||[];const free=all.filter(c=>!pins.includes(c.id));
 if(!free.length){if(await dialog({title:"Add a shortcut",body:`<p class="small">${all.length?"Every addon already has a shortcut.":"No addons yet. Add one (for example qBittorrent) on the Addons page, then pin it here."}</p>`,ok:can("connectors.config")?"Open Addons":null,cancel:"Close"}))go("connectors");return}
 const r=await dialog({title:"Add a shortcut",body:`<p class="small muted">Opens the addon in a window over whatever page you are on.</p><div class="col" style="gap:6px">${free.map((c,i)=>`<label class="chk card" style="padding:10px"><input type="radio" name="id" value="${esc(c.id)}" ${i?"":"checked"}>${addonIcon(c,28)}<span><b>${esc(c.name)}</b><br><span class="xs muted">${esc(c.type)} · on ${esc(c.hostName||"")}</span></span></label>`).join("")}</div>`,ok:"Add"});
 if(!r||!r.id)return;S.prefs.shortcuts=pins.concat(r.id);await savePrefs();renderShortcuts()};
ACT.scUnpin=async a=>{S.prefs.shortcuts=(S.prefs.shortcuts||[]).filter(x=>x!==a);await savePrefs();renderShortcuts()};
// the addon in its own window, over the page (actions inside it can still open dialogs on top)
ACT.scOpen=async a=>{document.body.classList.remove("sc-open");const c=((S.conns2||{}).connectors||[]).find(x=>x.id===a);if(!c)return;
 if(AW[a]){if(AW[a].mode==="dock")openAddonWindow(c);else AW[a].w.style.zIndex=41;return}
 openAddonWindow(c)};
ACT.scFloat=a=>{const c=((S.conns2||{}).connectors||[]).find(x=>x.id===a);if(c)openAddonWindow(c)};

// ---------- Shell (0.6.9) ----------
// A command line on the device, as the service (SYSTEM or root). Lines go to the shell as
// typed; the output is read back with a long poll. Up and Down recall earlier lines.
const SH={sess:{},hist:[]};
const shSecret=s=>/(?:password|passwd|token|secret|(?:^|\s)-p\s)/i.test(s);
try{const h=JSON.parse(localStorage.getItem("at_shhist")||"[]");if(Array.isArray(h)){SH.hist=h.filter(x=>typeof x==="string"&&!shSecret(x)).slice(-50);if(SH.hist.length!==h.length)localStorage.setItem("at_shhist",JSON.stringify(SH.hist))}}catch(e){}
async function toolsShell(el,n){el.innerHTML='<p class="empty">Loading…</p>';let k;try{k=await nodeApi("/api/shell/kinds")}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 if(!k.allowed){el.innerHTML='<section class="card"><p class="small muted">Only the master and people who may write scripts can open a shell.</p></section>';return}
 const cur=SH.sess[n.id];let tm=true;try{tm=localStorage.getItem("at_shterm")!=="0"}catch(e){}
 // 0.7.4: a terminal (the device runs the shell on a pseudo-terminal); the line mode stays for older devices
 if(cur&&cur.vt){el.innerHTML=`<section class="card shellc"><div class="row between"><div class="row" style="gap:8px"><h3>Terminal on ${esc(n.name)}</h3><span class="pill" id="shst">${esc(cur.kind)}</span></div>
  <div class="row" style="gap:6px"><select id="shkind" style="width:auto">${k.kinds.map(x=>`<option value="${esc(x.id)}" ${cur.kind===x.id?"selected":""}>${esc(x.name)}</option>`).join("")}</select><button class="btn sm pri" data-act="shOpen">New</button><button class="btn sm" data-act="shCtrlC" title="Send Ctrl+C">Ctrl+C</button><button class="btn sm ghost danger" data-act="shClose">Close</button></div></div>
  <div id="shbox" class="termbox"></div><p class="xs muted">Runs as ${k.os==="windows"?"SYSTEM":"root"}. Every line typed is written to the audit log. Ctrl+V or right-click pastes; select text, then right-click or Ctrl+C copies it. Closed after 20 minutes without use.</p></section>`;
  const box=$("#shbox");box.appendChild(cur.vt.el);cur.vt.fit();cur.vt.draw();cur.vt.el.focus();
  if(!SH.ro){SH.ro=new ResizeObserver(()=>{const s=SH.sess[S.node];if(s&&s.vt&&s.vt.el.isConnected)s.vt.fit()})}SH.ro.disconnect();SH.ro.observe(box);return}
 el.innerHTML=`<section class="card shellc"><div class="row between"><div class="row" style="gap:8px"><h3>Shell on ${esc(n.name)}</h3><span class="pill" id="shst">${cur?esc(cur.kind):"closed"}</span></div>
  <div class="row" style="gap:6px"><select id="shkind" style="width:auto">${k.kinds.map(x=>`<option value="${esc(x.id)}" ${cur&&cur.kind===x.id?"selected":""}>${esc(x.name)}</option>`).join("")}</select><label class="chk small" title="A full terminal: full-screen programs and prompts that wait for a key work"><input type="checkbox" id="shtermon" ${tm?"checked":""}><span>Terminal</span></label><button class="btn sm pri" data-act="shOpen">${cur?"New shell":"Open"}</button><button class="btn sm" data-act="shCtrlC" title="Stop the running command (restarts the shell)">Ctrl+C</button><button class="btn sm" data-act="shClear">Clear</button><button class="btn sm ghost danger" data-act="shClose">Close</button></div></div>
  <pre id="shout" class="shout" tabindex="0">${cur?esc(cur.text):`Runs as ${k.os==="windows"?"SYSTEM":"root"} on ${esc(n.name)}. Every line is written to the audit log.\nChoose a shell and press Open.`}</pre>
  <form id="shform" class="row nowrap" autocomplete="off"><span class="mono muted">${k.os==="windows"?"&gt;":"$"}</span><input id="shin" class="mono" placeholder="${cur?"Type a command and press Enter":"Open a shell first"}" ${cur?"":"disabled"} spellcheck="false" autocapitalize="off"><button class="btn sm">Run</button></form>
  <p class="xs muted">Commands that wait for a keypress or open a window do not work here. Ctrl+C restarts the shell. Closed after 20 minutes without use.</p></section>`;
 const out=$("#shout"),inp=$("#shin");out.scrollTop=out.scrollHeight;let hi=SH.hist.length;
 $("#shform").onsubmit=async e=>{e.preventDefault();const s=SH.sess[n.id];if(!s)return;const line=inp.value;inp.value="";
  if(line.trim()&&!shSecret(line)){SH.hist=SH.hist.filter(x=>x!==line).concat(line).slice(-50);try{localStorage.setItem("at_shhist",JSON.stringify(SH.hist))}catch(_){}}hi=SH.hist.length;
  shAppend(n.id,(k.os==="windows"?"> ":"$ ")+line+"\n");try{await api("/api/shell/write","POST",{id:s.id,data:line+(k.os==="windows"&&s.kind==="cmd"?"\r\n":"\n")},n.id)}catch(err){shAppend(n.id,"["+err.message+"]\n")}};
 inp.onkeydown=e=>{if(e.key==="ArrowUp"&&hi>0){e.preventDefault();inp.value=SH.hist[--hi]}else if(e.key==="ArrowDown"){e.preventDefault();hi=Math.min(SH.hist.length,hi+1);inp.value=SH.hist[hi]||""}else if(e.key==="c"&&e.ctrlKey&&!inp.selectionEnd){e.preventDefault();ACT.shCtrlC()}};
 if(cur)inp.focus()}
function shAppend(nid,t){const s=SH.sess[nid];if(s){s.text=(s.text+t).slice(-200000)}const o=$("#shout");if(o!==NOWHERE&&S.node===nid&&S.sub==="shell"){const end=o.scrollHeight-o.scrollTop-o.clientHeight<40;o.textContent=s?s.text:o.textContent+t;if(end)o.scrollTop=o.scrollHeight}}
async function shPump(nid,s){let from=0;while(SH.sess[nid]===s){let r;try{r=await api(`/api/shell/read?id=${s.id}&from=${from}`,undefined,undefined,nid)}catch(e){shAppend(nid,"\n["+e.message+"]\n");break}
  from=r.next;if(s.vt){if(r.data)s.vt.write(r.data);if(r.done){s.vt.write("\r\n\x1b[33m["+(r.exit||"the shell ended")+"]\x1b[0m\r\n");break}continue}
  if(r.data)shAppend(nid,r.data.replace(/\r\n/g,"\n"));if(r.done){shAppend(nid,"\n["+(r.exit||"the shell ended")+"]\n");break}}
 if(SH.sess[nid]===s){delete SH.sess[nid];if(S.view==="tools"&&S.sub==="shell"&&S.node===nid){const st=$("#shst");st.textContent="closed";const i=$("#shin");if(i!==NOWHERE)i.disabled=true}}}
ACT.shOpen=async()=>{const nid=S.node,old=SH.sess[nid];if(old){delete SH.sess[nid];api("/api/shell/close","POST",{id:old.id},nid).catch(()=>{})}
 const tb=$("#shtermon"),want=tb===NOWHERE?(old&&!!old.vt):tb.checked;try{localStorage.setItem("at_shterm",want?"1":"0")}catch(e){}
 const r=await api("/api/shell/start","POST",{kind:$("#shkind").value,term:want,cols:100,rows:30},nid);const s=SH.sess[nid]={id:r.id,kind:r.kind,text:""};
 if(r.term){const vt=s.vt=new VT(100,30);let q="",tmr=0;
  vt.onData=d=>{q+=d;if(!tmr)tmr=setTimeout(async()=>{const x=q;q="";tmr=0;try{await api("/api/shell/write","POST",{id:s.id,data:x},nid)}catch(e){vt.write("\r\n["+e.message+"]\r\n")}},12)};
  let rt=0;vt.onResize=(c,rw)=>{clearTimeout(rt);rt=setTimeout(()=>api("/api/shell/resize","POST",{id:s.id,cols:c,rows:rw},nid).catch(()=>{}),150)}}
 else if(want)toast("This device has no terminal: line mode",5000);
 shPump(nid,s);route()};
ACT.shClose=async()=>{const nid=S.node,s=SH.sess[nid];if(!s)return;delete SH.sess[nid];await api("/api/shell/close","POST",{id:s.id},nid).catch(()=>{});route()};
ACT.shClear=()=>{const s=SH.sess[S.node];if(s)s.text="";$("#shout").textContent=""};
ACT.shCtrlC=async()=>{const nid=S.node,s=SH.sess[nid];if(!s)return;if(s.vt){s.vt.onData("\x03");s.vt.el.focus();return}await api("/api/shell/write","POST",{id:s.id,data:"\x03"},nid).catch(()=>{});shAppend(nid,"^C\n");setTimeout(()=>{if(!SH.sess[nid])ACT.shOpen()},800)};

// an addon's own web page in a window (0.7.0): the router's, Pi-hole's, OctoPrint's. It
// passes through the device this page talks to, which reaches the service on the home network.
// 0.7.2: in a browser the page opens in a tab of its own. In a frame it stayed blank: the
// frame is on another port with the device's own certificate (browsers block that silently),
// and routers such as ASUS refuse to be shown in a frame at all.
// 0.7.4: DSM and OctoPrint open in a window inside the interface again (pop-out button for a
// window of their own); routers that refuse frames (ASUS) still open in a tab.
const ADDON_IN_WINDOW=["synology","octoprint"];
async function openAddonFrame(c,tab){const key="aw_web_"+c.id;let st={};try{st=JSON.parse(localStorage.getItem("at_aw_"+key)||"{}")}catch(e){}
 if(!WV&&tab===undefined)tab=window.open("about:blank","_blank");if(tab)tab.opener=null;
 const old=document.querySelector(`.awin[data-web="${CSS.escape(c.id)}"]`);if(old&&!tab){old.style.zIndex=42;return}
 let r;try{r=await api("/api/webui/ticket","POST",{connector:c.id})}catch(e){if(tab)tab.close();toast(e.message,6000);return}
 if(WV){WV.postMessage("win:dsm:"+JSON.stringify({url:safeUrl(r.url),title:c.name,node:c.host,key:"addon:"+c.id,icon:c.type,insecure:true}));return}
 if(tab){try{tab.opener=null;tab.location.href=safeUrl(r.url);toast(`${c.name} opened in a new tab. The first time, the browser asks to accept ${nodeName(S.me.node)}'s certificate.`,7000);return}catch(e){}}
 const w=document.createElement("div");w.className="awin dsm";w.dataset.web=c.id;w.setAttribute("role","dialog");w.setAttribute("aria-label",c.name);
 const pos=clampWin(st.x!=null?st.x:Math.max(16,innerWidth/2-560),st.y!=null?st.y:64,st.w||1120,st.h||Math.min(760,innerHeight-90));
 Object.assign(w.style,{left:pos.x+"px",top:pos.y+"px",width:pos.w+"px",height:pos.h+"px",zIndex:42});
 const sb=c.type==="synology"?"":' sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads"';
 w.innerHTML=`<header class="awh"><button class="awbtn awback" data-dw="back" title="Back" aria-label="Back">${svg("back",20)}</button><span class="awt">${addonIcon(c,16)}<b>${esc(c.name)}</b></span><span class="row nowrap" style="gap:4px"><button class="btn sm ghost" data-dw="reload" title="Reload">${svg("refresh",16)}</button><button class="btn sm ghost" data-dw="pop" title="Pop out into a window of its own">${svg("popout",16)}</button><a class="btn sm ghost" href="${esc(safeUrl(r.url))}" target="_blank" rel="noopener noreferrer" data-dw="tab" title="Open in a browser tab instead">${svg("link",16)}</a><button class="btn icon ghost sm" data-dw="close" data-aw="close" aria-label="Close">${svg("x",16)}</button></span></header>
  <div class="awb"><iframe class="dsmf" src="${esc(safeUrl(r.url))}" title="${esc(c.name)}" allow="clipboard-write; fullscreen"${sb} referrerpolicy="no-referrer"></iframe></div>
  <p class="xs muted" style="margin:0;padding:4px 10px;border-top:1px solid var(--line)">Shown through ${esc(nodeName(S.me.node))}. If the page stays blank, the browser has not accepted this device's certificate yet: <a href="${esc(safeUrl(r.url.replace(/__at\/open.*$/,"")))}" target="_blank" rel="noopener noreferrer">open it once</a>${c.type==="synology"?", or turn off DSM's Control Panel › Security › <i>Do not allow DSM to be embedded with iFrame</i>":c.type==="octoprint"?", or allow embedding in OctoPrint (Settings › Server › <i>Allow embedding</i>, OctoPrint 1.8 and later)":""}.</p>`;
 document.body.appendChild(w);
 const save=()=>{try{localStorage.setItem("at_aw_"+key,JSON.stringify({x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight}))}catch(e){}};
 w.querySelector(".awh").addEventListener("pointerdown",e=>{if(e.target.closest("button,a"))return;e.preventDefault();const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;w.classList.add("moving");const fr=w.querySelector("iframe");fr.style.pointerEvents="none";
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);w.classList.remove("moving");fr.style.pointerEvents="";save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 new ResizeObserver(()=>{clearTimeout(w._rs);w._rs=setTimeout(save,400)}).observe(w);
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>x.style.zIndex=40);w.style.zIndex=42});
 w.querySelector("[data-dw=close]").onclick=w.querySelector("[data-dw=back]").onclick=()=>w.remove();
 w.querySelector("[data-dw=tab]").onclick=()=>setTimeout(()=>w.remove(),100);
 // a window of its own; a fresh one-time link, as the frame's was spent
 w.querySelector("[data-dw=pop]").onclick=async()=>{const pw=window.open("about:blank","aw_"+c.id,`popup,width=${w.offsetWidth},height=${w.offsetHeight}`);if(pw)pw.opener=null;
  try{const t=await api("/api/webui/ticket","POST",{connector:c.id});if(pw){pw.opener=null;pw.location.href=safeUrl(t.url);w.remove()}else toast("The browser blocked the window: allow pop-ups for this page")}catch(e){if(pw)pw.close();toast(e.message)}};
 w.querySelector("[data-dw=reload]").onclick=async()=>{try{const t=await api("/api/webui/ticket","POST",{connector:c.id});w.querySelector("iframe").src=safeUrl(t.url)}catch(e){toast(e.message)}}}
// 0.7.8: DNS troubleshooter: the name (the site's internet name by default) asked of this
// device's DNS, the local DNS and public resolvers, the addresses tried on the port, and the
// certificate served under the name; each problem found comes with advice.
function toolsDnsFix(el,n){const site=(S.site.settings||{}).ddns||"";
 el.innerHTML=`<section class="card"><h3>DNS troubleshooter</h3><p class="small muted">Finds why a name does not lead where it should: an out-of-date DDNS record, a local DNS that blocks or overrides it, an IPv6 address that does not answer, a port that is not forwarded, or a certificate that does not fit the name. Runs on ${esc(n.name)}.</p>
 <form class="row end" id="fdnsfix" onsubmit="return false"><label class="f grow">Name<input name="name" placeholder="${esc(site||"home.example.com")}" value=""></label><label class="f dnum">Port<input name="port" type="number" min="1" max="65535" placeholder="Default"></label><button class="btn pri" data-act="dnsFix">Check</button></form>
 <div id="odnsfix" class="small muted" style="margin-top:10px">${site?"Leave the name empty to check the site's internet name, "+esc(site)+".":"Enter a name to check."}</div></section>`}
ACT.dnsFix=async()=>{const d=formValues($("#fdnsfix")),o=$("#odnsfix");o.innerHTML='<span class="spin"></span> Asking the resolvers, trying the addresses and the certificate… (up to 20 s)';
 let r;try{r=await nodeApi("/api/tools/dnsfix","POST",{name:d.name||"",port:+d.port||0})}catch(e){o.innerHTML=`<div class="banner crit">${esc(e.message)}</div>`;return}
 o.innerHTML=dnsFixHTML(r)};
function dnsFixHTML(r){return `<p><b>${esc(r.name)}</b> port ${r.port}${r.isSite?' <span class="pill">the site\'s internet name</span>':""}${r.publicIp?` · the site's internet address is ${esc(r.publicIp)}`:""}</p>
 <h4 style="margin:10px 0 4px">Findings</h4><ul style="margin:0;padding-left:18px">${(r.advice||[]).map(a=>`<li>${esc(a)}</li>`).join("")}</ul>
 <h4 style="margin:12px 0 4px">What each DNS server says</h4><div class="scroll"><table class="small"><thead><tr><th>Server</th><th>Answer</th><th class="r">Time</th></tr></thead><tbody>${(r.resolvers||[]).map(x=>`<tr><td>${esc(x.label)}</td><td>${x.error?`<span class="${x.nx?"warn":"crit"}">${esc(x.error)}</span>`:esc(x.answers.join(", "))+(x.cname?` <span class="muted">(via ${esc(x.cname)})</span>`:"")}</td><td class="r num">${x.ms} ms</td></tr>`).join("")}</tbody></table></div>
 ${(r.connect||[]).length?`<h4 style="margin:12px 0 4px">Connecting to each address</h4><div class="scroll"><table class="small"><tbody>${r.connect.map(c=>`<tr><td>${esc(c.addr)}</td><td>${c.ok?`<span class="good">answers</span> in ${c.ms} ms`:`<span class="crit">${esc(c.error||"no answer")}</span>`}</td></tr>`).join("")}</tbody></table></div>`:""}
 ${r.https?`<h4 style="margin:12px 0 4px">Certificate under this name</h4>${httpsDiagHTML(r.https)}`:""}`}

function toolsWol(el,n){
 el.innerHTML=`<section class="card"><div class="row between"><h3>Wake-on-LAN diagnostics · ${esc(n.name)}</h3><button class="btn sm" data-act="wolDiagLoad">${svg("refresh",14)}Refresh</button></div><div id="owol"><p class="empty"><span class="spin"></span> Reading NIC, BIOS and wake-timer settings…</p></div></section>`;
 ACT.wolDiagLoad()}
ACT.wolDiagLoad=async()=>{const o=$("#owol");if(o===NOWHERE)return;const nd=S.node;
 try{const r=await nodeApi("/api/tools/wol");S.wolDiag=r;const rd=r.readiness||{},bios=r.bios||{},hw=r.hardware||[],ws=r.wakeSources||[],cfg=can("devices.config",nd);
  const wtTxt={off:"Disabled",on:"Allowed",important:"Important wake timers only"}[rd.wakeTimers]||rd.wakeTimers||"Unknown";
  const flagPill=v=>{const s=String(v||"");if(/^(enabled|on|true|yes|up)$/i.test(s))return `<span class="pill good">${esc(s)}</span>`;if(/^(disabled|off|false|no|disconnected)$/i.test(s))return `<span class="pill warn">${esc(s)}</span>`;return `<span class="pill">${esc(s||"—")}</span>`};
  o.innerHTML=`<div class="col" style="gap:16px;margin-top:8px">
   ${typeof wolCard==="function"?wolCard(rd,nd):""}
   <section class="card"><h3>NIC hardware flags</h3>${hw.length?hw.map(a=>`<div class="col trow" style="gap:6px">
    <div class="row between"><div><b>${esc(a.name)}</b> <span class="small muted">${esc(a.desc||"")}</span></div><div class="row" style="gap:6px"><span class="pill ${a.allowWake==="on"?"good":"warn"}">Wake-armed: ${esc(a.allowWake)}</span>${a.status?flagPill(a.status):""}</div></div>
    <p class="xs muted">${a.wired?"Wired":"Wireless"}${a.mac?` · <span class="mono">${esc(a.mac)}</span>`:""}${a.linkSpeed?` · ${esc(a.linkSpeed)}`:""}${a.magicPacket?` · Magic packet: <b>${esc(a.magicPacket)}</b>`:""}${a.patternMatch?` · Pattern match: <b>${esc(a.patternMatch)}</b>`:""}${a.sleepOnDisconnect?` · Sleep on disconnect: <b>${esc(a.sleepOnDisconnect)}</b>`:""}</p>
    ${(a.flags||[]).length?`<div class="scroll"><table class="small"><thead><tr><th>Hardware flag</th><th>Keyword</th><th class="r">Value</th></tr></thead><tbody>${a.flags.map(f=>`<tr><td>${esc(f.name)}</td><td class="mono xs muted">${esc(f.keyword||"—")}</td><td class="r">${flagPill(f.value)}</td></tr>`).join("")}</tbody></table></div>`:'<p class="xs muted">No WoL driver flags reported for this adapter.</p>'}
   </div>`).join(""):'<p class="small muted">No physical network adapters found.</p>'}</section>
   <section class="card"><h3>BIOS &amp; power states</h3><dl class="kv">
    ${bios.manufacturer||bios.version?`<dt>BIOS / Firmware</dt><dd>${esc([bios.manufacturer,bios.version,bios.releaseDate].filter(Boolean).join(" · "))}</dd>`:""}
    ${bios.board?`<dt>Motherboard</dt><dd>${esc(bios.board)}</dd>`:""}
    ${bios.fastStartup&&bios.fastStartup!=="n/a"?`<dt>Fast Startup</dt><dd>${esc(bios.fastStartup)}</dd>`:""}
    <dt>Available sleep states</dt><dd>${(bios.sleepStates||[]).length?bios.sleepStates.map(esc).join(", "):"Unknown"}</dd>
    ${(bios.unavailable||[]).length?`<dt>Unavailable sleep states</dt><dd class="muted">${bios.unavailable.map(esc).join(", ")}</dd>`:""}
   </dl>${bios.note?`<p class="xs muted" style="margin-top:8px">${esc(bios.note)}</p>`:""}</section>
   <section class="card" id="wakesrc"><div class="row between"><div><h3>Services &amp; tasks that can wake this PC</h3><p class="xs muted">Global wake timers: <b>${esc(wtTxt)}</b></p></div>
    ${cfg&&rd.wakeTimers&&rd.wakeTimers!=="off"&&rd.wakeTimers!=="n/a"?`<button class="btn sm danger" data-act="wolWakeDisable" data-arg="global:waketimers" data-kind="global" data-mode="timers_off" data-name="All wake timers">Disable wake timers</button>`:""}</div>
    ${ws.length?ws.map((w,i)=>`<div class="col trow" style="gap:6px">
     <div class="row between"><div class="grow"><b>${esc(w.name)}</b> <span class="pill">${esc(w.kind)}</span> <span class="pill ${/ready|active|running/i.test(w.state||"")?"warn":""}">${esc(w.state||"")}</span></div>
      ${cfg&&w.canDisable?`<div class="row" style="gap:6px"><button class="btn sm danger" data-act="wolWakeDisable" data-arg="${esc(w.id)}" data-kind="${esc(w.kind)}" data-mode="wake" data-name="${esc(w.name)}">Disable wake</button>${w.kind==="task"?`<button class="btn sm ghost danger" data-act="wolWakeDisable" data-arg="${esc(w.id)}" data-kind="${esc(w.kind)}" data-mode="disable" data-name="${esc(w.name)}">Disable task</button>`:""}</div>`:""}</div>
     ${w.description?`<p class="small muted">${esc(w.description)}</p>`:""}
     <details class="small"><summary class="xs muted">Details</summary><dl class="kv" style="margin-top:6px">
      ${w.path?`<dt>Path</dt><dd class="mono xs">${esc(w.path)}</dd>`:""}
      ${w.author?`<dt>Author</dt><dd>${esc(w.author)}</dd>`:""}
      ${w.action?`<dt>Command</dt><dd class="mono xs">${esc(w.action)}</dd>`:""}
      ${w.nextRun?`<dt>Next run</dt><dd>${esc(w.nextRun)}</dd>`:""}
      ${w.lastRun?`<dt>Last run</dt><dd>${esc(w.lastRun)}</dd>`:""}
      ${w.detail?`<dt>Detail</dt><dd>${esc(w.detail)}</dd>`:""}
     </dl></details>
    </div>`).join(""):'<p class="small muted" style="margin-top:8px">No scheduled tasks, timers or services with wake permission were found.</p>'}
   </section>
  </div>`;
  // opened from a "woke by itself" link: go straight to what can be changed
  if(/[?&]at=wake(&|$)/.test(location.hash))$("#wakesrc").scrollIntoView({block:"start"})}
 catch(e){o.innerHTML=`<div class="banner crit">${esc(e.message)}</div>`}};
ACT.wolWakeDisable=async(id,b)=>{const kind=b.dataset.kind||"",mode=b.dataset.mode||"wake",nm=b.dataset.name||id;
 const msg=kind==="global"?"Disable all OS wake timers on this device? Scheduled tasks will no longer wake it from sleep (Wake-on-LAN still works).":mode==="disable"?`Disable the scheduled task <b>${esc(nm)}</b> completely?`:`Stop <b>${esc(nm)}</b> from waking the PC from sleep? (It will still run normally while the PC is awake.)`;
 if(!await confirmDo(msg,"Disable",true))return;
 await nodeApi("/api/tools/wol/wake-disable","POST",{id,kind,mode});toast("Disabled");ACT.wolDiagLoad()};

// after 1.0.2: Play Together: this PC shares its screen (H.264 Smooth) with friends on the internet
// and takes their game controllers, each one an Xbox controller here (play.go)
const PLAY_HOURS=[[1,"1 hour"],[4,"4 hours"],[24,"1 day"],[72,"3 days"],[168,"7 days"]];
const PLAY_UI_CSS=`.plui{max-width:1040px;margin:0 auto;display:flex;flex-direction:column;gap:16px}
.plui-hd{display:flex;flex-wrap:wrap;align-items:flex-start;justify-content:space-between;gap:12px}
.plui-hd-left{display:flex;flex-direction:column;gap:6px;min-width:0;flex:1 1 320px}
.plui-title-row{display:flex;flex-wrap:wrap;align-items:center;gap:8px}
.plui-title-row h2{font-size:20px;font-weight:600;letter-spacing:-.01em;margin:0}
.plui-dot{width:7px;height:7px;border-radius:50%;flex:none;background:var(--good)}
.plui-dot.warn{background:var(--warn)}
.plui-sub{font-size:13px;color:var(--muted);max-width:600px;line-height:1.45}
.plui-linkbtn{background:none;border:0;padding:0;color:var(--accent);font-weight:600;font-size:inherit;cursor:pointer;margin-left:4px}
.plui-linkbtn:hover{text-decoration:underline}
.plui-hd-right{display:flex;flex-wrap:wrap;align-items:center;gap:8px;flex:none}
.plui-pc{display:inline-flex;align-items:center;gap:6px;padding:0 8px 0 10px;min-height:36px;border-radius:10px;border:1px solid var(--line);background:var(--surface);color:var(--muted)}
.plui-pc select{border:0;background:transparent;color:var(--text);font-weight:500;min-height:34px;padding:0 4px 0 0;width:auto;max-width:220px}
.plui-pc select:focus{outline:none}
.plui-how{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:14px;margin-top:10px}
@media (max-width:720px){.plui-how{grid-template-columns:1fr}}
.plui-how h4{font-size:13px;font-weight:600;margin-bottom:4px}
.plui-sec-hd{display:flex;align-items:center;justify-content:space-between;gap:10px}
.plui-sec-hd-l{display:flex;align-items:center;gap:8px}
.plui-sec-hd h3{font-size:14px;font-weight:600;margin:0}
.plui-count{padding:1px 8px;border-radius:999px;font-size:12px;font-weight:500;background:var(--raised);border:1px solid var(--line);color:var(--muted)}
.plui-list{display:flex;flex-direction:column;gap:10px}
.plui-card{padding:14px 16px;display:flex;flex-direction:column;gap:10px}
.plui-row{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px}
.plui-info{display:flex;flex-direction:column;gap:4px;min-width:0;flex:1 1 260px}
.plui-name-row{display:flex;flex-wrap:wrap;align-items:center;gap:8px;min-width:0}
.plui-name{font-size:14px;font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.plui-meta{font-size:12px;color:var(--muted)}
.plui-acts{display:flex;flex-wrap:wrap;align-items:center;gap:6px;flex:none}
.plui-end{color:var(--crit)!important}
.plui-guests{display:flex;flex-direction:column;gap:6px;padding-top:10px;border-top:1px solid var(--line)}
.plui-guest{display:flex;align-items:center;gap:8px;padding-left:6px}
.plui-empty{border:1px dashed var(--line);border-radius:var(--r);background:var(--surface);padding:38px 20px;text-align:center;display:flex;flex-direction:column;align-items:center;gap:10px}
.plui-empty-ico{width:40px;height:40px;border-radius:50%;border:1px solid var(--line);background:var(--bg);color:var(--muted);display:grid;place-items:center}
.plui-empty p{max-width:380px}
.plui-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px;margin-top:12px}
@media (max-width:560px){.plui-grid{grid-template-columns:1fr}}
.plui-adv{margin-top:12px;border:1px solid var(--line);border-radius:10px;background:var(--bg);overflow:hidden}
.plui-adv summary{display:flex;align-items:center;justify-content:space-between;padding:9px 12px;font-size:13px;font-weight:500;cursor:pointer;list-style:none}
.plui-adv summary::-webkit-details-marker{display:none}
.plui-adv summary::after{content:"▸";color:var(--muted);font-size:11px;transition:transform .15s}
.plui-adv[open] summary::after{transform:rotate(90deg)}
.plui-adv-body{padding:10px 12px 12px;border-top:1px solid var(--line);display:flex;flex-direction:column;gap:8px}
.plui-note{display:flex;align-items:center;gap:8px;margin-top:12px;font-size:12px;color:var(--muted)}
.plui-note svg{flex:none;color:var(--good)}
.plui-share-wrap{display:flex;flex-direction:column;gap:14px}
.plui-qr-box{display:flex;flex-direction:column;align-items:center;gap:6px}
.plui-qr-frame{padding:10px;background:#fff;border-radius:12px;border:1px solid var(--line);display:inline-flex}
.plui-steps{padding:10px 12px;border-radius:10px;border:1px solid var(--line);background:var(--bg);display:flex;flex-direction:column;gap:4px;font-size:12px;color:var(--muted)}
.plui-steps b{color:var(--text)}`;
function playEnsureCss(){if(!document.getElementById("plui-css")){const st=document.createElement("style");st.id="plui-css";st.textContent=PLAY_UI_CSS;document.head.appendChild(st)}}
function playHostPicker(ctx){if(!ctx)return"";const {all,n,ok}=ctx;
 return `<label class="plui-pc" title="PC that shares">${svg("pc",14)}<select id="plpc" aria-label="PC that shares">${all.map(x=>`<option value="${esc(x.id)}"${x.id===n.id?" selected":""}${ok(x)?"":" disabled"}>${esc(x.name)}${x.os!=="windows"?" (Windows PCs only)":!ok(x)?" (not allowed)":x.online?"":" (asleep)"}</option>`).join("")}</select></label>`}
function playBindHostPicker(el,ctx){if(!ctx)return;const sel=el.querySelector("#plpc");if(sel)sel.onchange=()=>{try{localStorage.setItem("at_playpc",sel.value)}catch(e){}ctx.onPick()}}
// Activities › Play Together: pick which Windows PC shares (remembered), then that PC's sessions
function actPlay(el){playEnsureCss();const ok=x=>x.os==="windows"&&can("remote.desktop",x.id),all=S.site.nodes,pcs=all.filter(ok);
 if(!pcs.length){el.innerHTML=`<div class="plui"><section class="card"><h3>Play Together</h3><p class="small muted" style="margin-top:6px">Play Together shares a Windows PC's screen with friends and takes their game controllers. No Windows PC of this cluster is one you may share.</p></section></div>`;return}
 let pick="";try{pick=localStorage.getItem("at_playpc")||""}catch(e){}
 const n=pcs.find(x=>x.id===pick)||pcs.find(x=>x.id===S.node)||pcs.find(x=>x.online)||pcs[0];
 const ctx={all,pcs,n,ok,onPick:()=>actPlay(el)};
 if(!n.online){el.innerHTML=`<div class="plui"><div class="plui-hd"><div class="plui-hd-left"><div class="plui-title-row"><h2>Play Together</h2></div><p class="plui-sub">Share your screen in a browser link so up to 3 friends can play with their own controller—nothing to install.</p></div><div class="plui-hd-right">${playHostPicker(ctx)}</div></div><section class="card"><p class="empty">${esc(n.name)} is asleep.</p></section></div>`;playBindHostPicker(el,ctx);return}
 toolsPlay(el,n,ctx)}
function toolsPlay(el,n,ctx){playEnsureCss();el.innerHTML=`<div class="plui"><section class="card"><p class="small muted"><span class="spin"></span> Loading…</p></section></div>`;playDraw(el,n,undefined,ctx)}
async function playDraw(el,n,err,ctx){if(!el.isConnected)return;playEnsureCss();
 if(n.os!=="windows"){el.innerHTML=`<div class="plui"><section class="card"><h3>Play Together</h3><p class="small muted" style="margin-top:6px">Play Together shares a Windows PC's screen and takes your friends' game controllers. Choose a Windows PC above.</p></section></div>`;return}
 let r;try{r=await api("/api/play",undefined,undefined,n.id)}catch(e){el.innerHTML=`<div class="plui"><div class="plui-hd"><div class="plui-hd-left"><div class="plui-title-row"><h2>Play Together</h2></div></div><div class="plui-hd-right">${playHostPicker(ctx)}</div></div><section class="card"><p class="small crit">${esc(e.message)}</p></section></div>`;playBindHostPicker(el,ctx);return}
 const links=r.links||[],cfg=can("devices.config",n.id);
 const vigemPill=r.vigem
  ?`<span class="pill good" title="ViGEmBus is installed and ready"><span class="plui-dot"></span>Controllers ready</span>`
  :`<span class="pill warn" title="Install ViGEmBus on ${esc(n.name)} to enable guest controllers"><span class="plui-dot warn"></span>ViGEmBus missing</span>`;
 const sessionCards=links.map(l=>{
  const meta=["Until "+when(l.exp),l.guests.length+" of "+l.players+" in",l.tunnel?"Through tunnel":"",l.width+" wide, "+l.fps+" fps",l.uses?"used "+l.uses+"×":"","by "+l.by].filter(Boolean).map(esc).join(" · ");
  const guests=l.guests.length?`<div class="plui-guests">${l.guests.map(g=>`<div class="plui-guest">${svg("user",14)}<span class="small ell grow">${esc(g.name)} <span class="xs muted">· ${g.player?"player "+g.player:"not seated"} · ${g.connected?`playing${g.pads?" ("+g.pads+" controller updates)":" (no controller yet)"}`:"not connected"}</span></span><button class="btn sm ghost" type="button" data-plrm="${esc(g.sid)}">Remove</button></div>`).join("")}</div>`:"";
  return `<article class="card plui-card"><div class="plui-row"><div class="plui-info"><div class="plui-name-row"><span class="plui-dot"></span><span class="plui-name">${esc(l.label||"Play Together link")}</span><span class="pill">${esc(n.name)}</span>${l.tunnel?'<span class="pill acc">Tunnel</span>':""}</div><span class="plui-meta">${meta}</span></div><div class="plui-acts"><button class="btn sm ghost plui-end" type="button" data-plend="${esc(l.id)}" title="End the link: everyone in by it leaves">End</button>${liveCopy({url:l.url,token:l.token},"/guest/play?n="+encodeURIComponent(n.id))}<button class="btn sm" type="button" data-plshare="${esc(l.id)}">${svg("qr",14)}Share &amp; QR</button><button class="btn sm" type="button" data-plwin="${esc(l.id)}">${svg("popout",14)}Room</button></div></div>${guests}</article>`}).join("");
 el.innerHTML=`<div class="plui">
  <div class="plui-hd">
   <div class="plui-hd-left">
    <div class="plui-title-row"><h2>Play Together</h2>${vigemPill}</div>
    <p class="plui-sub">Share ${esc(n.name)}'s screen in a browser link so up to 3 friends can play with their own controller—nothing to install.<button class="plui-linkbtn" type="button" id="plhowbtn">How it works</button></p>
   </div>
   <div class="plui-hd-right">${playHostPicker(ctx)}<button class="btn pri" type="button" id="plnew">${svg("plus",16)}New session</button></div>
  </div>
  <section class="card hide" id="plhow">
   <div class="row between"><h3 class="small">How Play Together works</h3><button class="btn sm ghost icon" type="button" id="plhowx" aria-label="Close">${svg("x",14)}</button></div>
   <div class="plui-how">
    <div><h4>Zero-install browser play</h4><p class="xs muted">Friends open the link in Chrome, Edge, or Firefox with no account. Video starts as H.265 with automatic H.264 fallback (Smooth, 60 fps).</p></div>
    <div><h4>Controller-only isolation</h4><p class="xs muted">USB or Bluetooth controllers appear as Xbox controllers next to yours via ViGEmBus. Friends' mouse and keyboard never reach this PC.</p></div>
    <div><h4>Direct, low-latency stream</h4><p class="xs muted">Video and inputs go straight between PCs (or through the Cluster Master's relay). Inputs use an encrypted channel that never waits for lost packets.</p></div>
   </div>
  </section>
  ${r.vigem?"":`<section class="card"><div class="row" style="gap:10px;flex-wrap:wrap"><p class="small warn grow" style="margin:0">Guests' controllers need the free ViGEmBus driver on ${esc(n.name)} (Windows has no other way to add a controller). Without it they can only watch.</p>${r.vigemCan&&cfg?`<button class="btn sm pri" type="button" id="plvig">${svg("download",14)}Install ViGEmBus</button>`:`<span class="xs muted">${esc(r.vigemWhy||"Install it from github.com/nefarius/ViGEmBus/releases")}</span>`}</div><p class="xs muted hide" id="plvigst" style="margin-top:6px"></p></section>`}
  ${r.desktop?"":`<div class="banner warn">Nobody is signed in to ${esc(n.name)}'s desktop, or the Action Tunnel tray app is not running there, so there is no screen to share yet.</div>`}
  <p class="small crit${err?"":" hide"}" id="plerr">${esc(err||"")}</p>
  <section class="col" style="gap:10px">
   <div class="plui-sec-hd"><div class="plui-sec-hd-l"><h3>Active sessions</h3><span class="plui-count">${links.length}</span></div><button class="btn sm" type="button" id="plref">${svg("refresh",14)}Refresh</button></div>
   ${links.length?`<div class="plui-list">${sessionCards}</div>`:`<div class="plui-empty"><div class="plui-empty-ico">${svg("play",18)}</div><h3>No active Play Together sessions</h3><p class="small muted">Start a session to open a room window and get a shareable link and QR code for your friends.</p><button class="btn sm pri" type="button" id="plnew2">${svg("plus",14)}Create Play Together session</button></div>`}
  </section>
 </div>`;
 playBindHostPicker(el,ctx);
 const how=el.querySelector("#plhow"),howBtn=el.querySelector("#plhowbtn"),howX=el.querySelector("#plhowx");
 if(howBtn&&how)howBtn.onclick=()=>how.classList.toggle("hide");
 if(howX&&how)howX.onclick=()=>how.classList.add("hide");
 const del=async q=>{try{await api("/api/play?"+q,"DELETE",undefined,n.id);playDraw(el,n,undefined,ctx)}catch(e){playDraw(el,n,e.message,ctx)}};
 el.querySelectorAll("[data-plend]").forEach(b=>b.onclick=async()=>{if(!await confirmDo("End this Play Together session? Everyone who came in by it leaves.","End session",true))return;b.disabled=true;del("link="+encodeURIComponent(b.dataset.plend))});
 el.querySelectorAll("[data-plrm]").forEach(b=>b.onclick=()=>{b.disabled=true;del("guest="+encodeURIComponent(b.dataset.plrm))});
 el.querySelectorAll("[data-plwin]").forEach(b=>b.onclick=()=>ACT.popOut("playhost/"+n.id+"/"+b.dataset.plwin));
 el.querySelectorAll("[data-plshare]").forEach(b=>b.onclick=()=>{const l=links.find(x=>x.id===b.dataset.plshare);if(l)playShareDialog(l,n)});
 const rf=el.querySelector("#plref");if(rf)rf.onclick=()=>playDraw(el,n,undefined,ctx);
 const vg=el.querySelector("#plvig");if(vg)vg.onclick=async()=>{vg.disabled=true;const st=el.querySelector("#plvigst");st.classList.remove("hide");st.textContent="Starting…";
  try{await api("/api/deps/install","POST",{id:"vigembus"},n.id);for(let i=0;i<180;i++){await new Promise(z=>setTimeout(z,1500));const j=await api("/api/deps/install?id=vigembus",undefined,undefined,n.id);st.textContent=j.message||j.error||"Working…";
   if(j.state==="done"){toast(j.message||"ViGEmBus is installed",6000);playDraw(el,n,undefined,ctx);return}if(j.state==="error"){st.textContent=j.error||"The install failed";st.classList.add("crit");vg.disabled=false;return}}}
  catch(e){st.textContent=e.message;st.classList.add("crit");vg.disabled=false}};
 const startNew=async()=>{const created=await playCreateDialog(n);if(!created)return;await playDraw(el,n,undefined,ctx);await playShareDialog(created,n)};
 const nb=el.querySelector("#plnew");if(nb)nb.onclick=startNew;
 const nb2=el.querySelector("#plnew2");if(nb2)nb2.onclick=startNew}
async function playCreateDialog(n){let made=null;
 await dialog({title:"New Play Together session",ok:"Create & get link",
  body:`<p class="small muted">Opens the room window on ${esc(n.name)} so you can pick a screen or game to share.</p>
   <label class="f" style="margin-top:12px">Room name <span class="muted">(optional)</span><input type="text" name="label" maxlength="60" placeholder="e.g. Friday racing" autocomplete="off"></label>
   <div class="plui-grid">
    <label class="f">Lasts<select name="hours">${PLAY_HOURS.map(x=>`<option value="${x[0]}"${x[0]===4?" selected":""}>${esc(x[1])}</option>`).join("")}</select></label>
    <label class="f">Picture quality<select name="width"><option value="1280">1280 wide (weak connections)</option><option value="1920">1920 wide</option><option value="2560">2560 wide</option><option value="3840" selected>Full resolution (up to 4K)</option></select></label>
    <label class="f">Frame rate<select name="fps"><option value="60" selected>60 fps (smooth)</option><option value="30">30 fps (weak connections)</option></select></label>
   </div>
   <details class="plui-adv"><summary>Advanced &amp; network</summary><div class="plui-adv-body">
    <label class="f">Zero-account tunnel<select name="tunnel"><option value="none" selected>Off (direct link)</option><option value="cloudflare">Cloudflare Quick Tunnel (free, no port forward)</option><option value="localhostrun">localhost.run (slow fallback)</option></select></label>
    <p class="xs muted">The tunnel only carries the page and the start of the connection; the picture and the controllers go straight between the two computers (or through the Cluster Master's relay when the routers do not allow that), so it adds no delay to play.</p>
   </div></details>
   <div class="plui-note">${svg("lock",14)}<span>Friends' mouse and keyboard stay blocked. Closing the room window ends the link.</span></div>`,
  init:d=>{const i=d.querySelector('[name="label"]');if(i)setTimeout(()=>i.focus(),20)},
  onOk:async v=>{
   // the browser only lets a window open straight from the click: opened empty, filled when the link is made
   const win=WV?null:window.open("","atplay_"+Date.now(),PLAY_POP());
   try{const tp=v.tunnel||"none",m=await api("/api/play","POST",{label:(v.label||"").trim(),hours:+v.hours,width:+v.width,fps:+v.fps,tunnel:tp!=="none",tunnelProvider:tp!=="none"?tp:""},n.id);
    const route="playhost/"+n.id+"/"+m.id;if(win)win.location=location.href.split("#")[0]+"#/pop/"+route;else ACT.popOut(route);
    made={...m,label:m.label||(v.label||"").trim(),width:m.width||+v.width,fps:m.fps||+v.fps,tunnel:m.tunnel!=null?m.tunnel:tp!=="none"};
    return made}
   catch(x){if(win)win.close();throw x}}});
 return made}
async function playShareDialog(m,n){
 const url=m.url||(m.token&&qrOrigin()?qrOrigin()+"/guest/play?n="+encodeURIComponent(n.id)+"#"+m.token:"");
 if(!url){await dialog({title:m.label||"Play Together link",cancel:"Close",body:`<p class="small crit">${esc(m.warn||"No internet address is known for the cluster.")}</p>`});return}
 let qr="";try{qr=(await api("/api/site/qr?addr="+encodeURIComponent(url))).qr||""}catch(e){}
 const meta=[n.name,m.exp?"Until "+when(m.exp):"",m.width&&m.fps?m.width+" wide, "+m.fps+" fps":""].filter(Boolean).map(esc).join(" · ");
 const extra=(navigator.share?`<button class="btn" type="button" id="pldlgshare">Share…</button>`:"")+(m.id?`<button class="btn" type="button" id="pldlgroom">${svg("popout",14)}Open room</button>`:"");
 await dialog({title:m.label||"Play Together link ready",cancel:"Done",extra,
  body:`<div class="plui-share-wrap">
   ${meta?`<p class="xs muted">${meta}</p>`:""}
   ${qr?`<div class="plui-qr-box"><button class="qrbtn plui-qr-frame" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(qr))}" title="Enlarge"><img src="${esc(safeUrl(qr))}" width="180" height="180" alt="QR code of the Play Together link"></button><span class="xs muted">Scan on another device or copy the link below</span></div>`:""}
   ${copyField("Link",url,url)}
   <div class="plui-steps">
    <b>For your friends</b>
    <span>1. Open the link in Chrome, Edge, or Firefox with a controller plugged in.</span>
    <span>2. Type a name and press any button on the controller to join.</span>
    ${m.tunnel?"":`<span class="warn" style="margin-top:4px">Their browser may warn about the certificate the first time; they can continue safely.</span>`}
   </div>
   ${m.warn?`<p class="small warn">${esc(m.warn)}</p>`:""}
  </div>`,
  init:d=>{
   const sh=d.querySelector("#pldlgshare");if(sh)sh.onclick=()=>navigator.share({title:m.label||"Play Together",text:"Play with me: "+url}).catch(()=>{});
   const rm=d.querySelector("#pldlgroom");if(rm)rm.onclick=()=>ACT.popOut("playhost/"+n.id+"/"+m.id)}})}
