"use strict";
// Disk usage (0.6.6): what fills a published folder or a disk, in MB. A pie for the summary
// (the biggest items, and the volume's used and free space), and squares sized by what each
// item holds. Click a folder to go into it; right-click (long press on a phone) for its
// properties or to delete it, after a confirmation.

// 0.7.8: the unit follows the size: MB below 1 GB, GB below 1000 GB, TB above
const mb=n=>{n=n||0;const G=1073741824;if(n>0&&n<104858)return "< 0.1 MB";
 const f=(v,d)=>v.toLocaleString(undefined,{maximumFractionDigits:d});
 if(n<G)return f(n/1048576,n<104857600?1:0)+" MB";if(n<1000*G)return f(n/G,n<100*G?2:1)+" GB";return f(n/(1024*G),2)+" TB"};
const mbLong=n=>mb(n);

// squarified treemap: items [{v}] (v > 0, largest first) into a w × h box
function squarify(items,x,y,w,h){const out=[];let rest=items.slice();
 const worst=(row,s)=>{const sum=row.reduce((a,r)=>a+r.v,0),mx=Math.max(...row.map(r=>r.v)),mn=Math.min(...row.map(r=>r.v));return Math.max(s*s*mx/(sum*sum),sum*sum/(s*s*mn))};
 while(rest.length&&w>0.5&&h>0.5){const s=Math.min(w,h);let row=[rest[0]],i=1;while(i<rest.length&&worst(row.concat(rest[i]),s)<=worst(row,s)){row.push(rest[i]);i++}
  const sum=row.reduce((a,r)=>a+r.v,0);
  if(w>=h){const cw=sum/h;let cy=y;row.forEach(r=>{const rh=r.v/cw;out.push(Object.assign({},r,{x,y:cy,w:cw,h:rh}));cy+=rh});x+=cw;w-=cw}
  else{const rh=sum/w;let cx=x;row.forEach(r=>{const rw=r.v/rh;out.push(Object.assign({},r,{x:cx,y,w:rw,h:rh}));cx+=rw});y+=rh;h-=rh}
  rest=rest.slice(i)}
 return out}
const UCOL={dir:"var(--accent)",video:"#c0607d",image:"#59b36b",audio:"#b07cd8",archive:"#e0a33a",doc:"#6f86d6",code:"#3fb3b0",other:"#7c8a99"};
const ukind=it=>it.dir?"dir":/\.(mkv|mp4|avi|mov|wmv|m4v|ts|webm)$/i.test(it.name)?"video":/\.(jpe?g|png|gif|heic|raw|cr2|nef|tiff?|webp|bmp)$/i.test(it.name)?"image":/\.(mp3|flac|wav|aac|ogg|m4a)$/i.test(it.name)?"audio":/\.(zip|7z|rar|tar|gz|tgz|bz2|xz|iso|img)$/i.test(it.name)?"archive":/\.(pdf|docx?|xlsx?|pptx?|txt|md|odt)$/i.test(it.name)?"doc":/\.(js|go|py|cs|java|kt|c|h|cpp|json|xml|html|css)$/i.test(it.name)?"code":"other";

// open the usage window. src: {kind:"fs", loc} for a published folder, {kind:"disk", node, path} for a disk
// 0.7.9: a window with the usual title bar (pop out, maximise, close) instead of a dialog;
// one at a time: opening another folder shows it in the open window
const UW={};
async function usageOpen(src,roots){if(POP&&POP.kind!=="usage"){ACT.popOut("usage/"+encodeURIComponent(JSON.stringify({src})));return}
 let w=document.getElementById("usagewin");
 if(w&&UW.U){UW.U.src=src;UW.U.stack=[];if(roots)UW.U.roots=roots;w.style.zIndex=43;usageLoad(UW.U,false);return}
 let st={};try{st=JSON.parse(localStorage.getItem("at_usagewin")||"{}")}catch(e){}
 w=document.createElement("div");w.className="awin";w.id="usagewin";w.setAttribute("role","dialog");w.setAttribute("aria-label","Disk usage");
 const pos=clampWin(st.x!=null?st.x:Math.max(8,innerWidth/2-490),st.y!=null?st.y:60,st.w||980,st.h||Math.min(760,innerHeight-80));
 Object.assign(w.style,{left:pos.x+"px",top:pos.y+"px",width:pos.w+"px",height:pos.h+"px",zIndex:43});
 if(st.max)w.classList.add("awmax");
 w.innerHTML=`<header class="awh"><span class="awt"><span class="acc" style="display:flex">${svg("pie",18)}</span><b class="ell">Disk usage</b></span><span class="awctl"><button class="awbtn" data-aw="pop" title="Pop out into a window of its own" aria-label="Pop out">${svg("popout",14)}</button><button class="awbtn" data-aw="max" title="Maximise" aria-label="Maximise">${AWI.max}</button><button class="awbtn x" data-aw="close" title="Close" aria-label="Close">${AWI.close}</button></span></header><div class="awb" style="position:relative"></div>`;
 document.body.appendChild(w);
 const U=UW.U={src,stack:[],data:null,roots};
 const save=()=>{try{const m=w.classList.contains("awmax"),o=m?JSON.parse(localStorage.getItem("at_usagewin")||"{}"):{x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight};o.max=m;localStorage.setItem("at_usagewin",JSON.stringify(o))}catch(e){}};
 const hd=w.querySelector(".awh");
 hd.addEventListener("pointerdown",e=>{if(e.target.closest("button")||e.button>0)return;e.preventDefault();if(w.classList.contains("awmax"))return;
  const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;w.classList.add("moving");
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);w.classList.remove("moving");save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>{if(x!==w)x.style.zIndex=40});w.style.zIndex=43});
 const max=()=>{w.classList.toggle("awmax");save();setTimeout(()=>U.data&&usageDraw(U),60)};hd.addEventListener("dblclick",e=>{if(!e.target.closest("button"))max()});
 let rt=0;new ResizeObserver(()=>{clearTimeout(rt);rt=setTimeout(()=>{save();if(U.data&&U.d.isConnected)usageDraw(U)},300)}).observe(w);
 const end=()=>{w.remove();UW.U=null};
 w.querySelector("[data-aw=close]").onclick=end;w.querySelector("[data-aw=max]").onclick=max;
 // pop out: the same folder, where you were, in a window of its own; this one closes
 w.querySelector("[data-aw=pop]").onclick=()=>{const a=encodeURIComponent(JSON.stringify({src:U.src,stack:U.stack}));end();ACT.popOut("usage/"+a)};
 usageMount(w.querySelector(".awb"),U)}
// the window's content in any box: the floating window, or a pop-out of its own
function usageMount(box,U){const d=U.d=box;d.innerHTML=`<div id="ush"></div><div id="usb"><p class="small"><span class="spin"></span> Measuring…</p></div>`;
 usageLoad(U,false);d.addEventListener("click",e=>{const b=e.target.closest("[data-ucd]");if(b){e.preventDefault();usageGo(U,+b.dataset.ucd)}
   const t=e.target.closest("[data-uit]");if(t){e.preventDefault();const it=U.data.items[+t.dataset.uit];if(!it)return;it.dir?usageInto(U,it.name):usageProps(U,it)}
   const r=e.target.closest("[data-ufresh]");if(r){e.preventDefault();usageLoad(U,true)}
   const m=e.target.closest("[data-umenu]");if(m){e.preventDefault();usageMenuAct(U,m.dataset.umenu,+m.dataset.i)}
   if(!e.target.closest(".umenu"))usageMenuClose(U)});
   d.addEventListener("change",e=>{const s=e.target.closest("[data-uroot]");if(s){U.src={kind:"fs",loc:s.value};U.stack=[];usageLoad(U,false)}});
   d.addEventListener("contextmenu",e=>{const t=e.target.closest("[data-uit]");if(!t)return;e.preventDefault();usageMenu(U,+t.dataset.uit,e.clientX,e.clientY)});
   // a phone: long press stands in for right-click
   let lp=0;d.addEventListener("touchstart",e=>{const t=e.target.closest("[data-uit]");if(!t)return;const x=e.touches[0];lp=setTimeout(()=>{lp=-1;usageMenu(U,+t.dataset.uit,x.clientX,x.clientY)},550)},{passive:true});
   d.addEventListener("touchend",e=>{if(lp===-1){e.preventDefault()}clearTimeout(lp);lp=0});d.addEventListener("touchmove",()=>{clearTimeout(lp)},{passive:true})}
// "#/pop/usage/<{src,stack}>": the usage window popped out
VIEWS.usage=async V=>{let a={};try{a=JSON.parse(decodeURIComponent(POP?POP.arg:S.sub))}catch(e){}
 if(!a.src){V.innerHTML='<p class="empty">Nothing to measure.</p>';return}
 if(UW.U&&UW.U.d&&V.contains(UW.U.d))return;
 let roots=[];if(a.src.kind==="fs")try{roots=(await usageRoots()).filter(x=>x[2]).map(x=>[x[0],x[1]])}catch(e){}
 V.innerHTML='<div class="awb" style="position:relative;padding:12px"></div>';const U=UW.U={src:a.src,stack:a.stack||[],data:null,roots};usageMount(V.firstElementChild,U);
 let rt=0;addEventListener("resize",()=>{clearTimeout(rt);rt=setTimeout(()=>U.data&&usageDraw(U),250)})};
const usagePath=U=>U.src.kind==="fs"?U.src.loc+(U.stack.length?"/"+U.stack.join("/"):""):U.stack.length?U.src.path.replace(/[\\/]+$/,"")+U.sep+U.stack.join(U.sep):U.src.path;
async function usageLoad(U,fresh){const b=U.d.querySelector("#usb"),seq=U.seq=(U.seq||0)+1;b.innerHTML=`<p class="small"><span class="spin"></span> Measuring ${esc(usageTitle(U))}… Large folders take a while.</p>`;
 try{if(U.src.kind==="fs"){const d=await api("/api/fs/usage?loc="+encodeURIComponent(usagePath(U))+(fresh?"&fresh=1":""));if(seq!==U.seq)return;U.data=d}
  else{const r=await api("/api/disk/usage?path="+encodeURIComponent(usagePath(U))+(fresh?"&fresh=1":""),undefined,undefined,U.src.node);if(seq!==U.seq)return;U.data=r.usage;U.sep=r.sep||"/"}}
 catch(e){if(seq===U.seq)b.innerHTML=`<div class="banner crit"><span class="grow small">${esc(e.message)}</span></div>`;return}
 // 0.7.8: only the last folder asked for is drawn: a slower earlier answer (the folder you
 // came from) used to arrive later and replace the one you had clicked into
 if(seq!==U.seq||!U.d.isConnected)return;
 usageDraw(U)}
function usageTitle(U){return U.src.kind==="fs"?locLabel(U.src.loc.split("/").slice(0,3).join("/"))+(U.stack.length?" / "+U.stack.join(" / "):""):nodeName(U.src.node)+" "+usagePath(U)}
function usageInto(U,name){U.stack.push(name);usageLoad(U,false)}
function usageGo(U,n){U.stack=U.stack.slice(0,n);usageLoad(U,false)}
function usageDraw(U){const D=U.data,b=U.d.querySelector("#usb"),h=U.d.querySelector("#ush");
 const root=U.src.kind==="fs"?locLabel(U.src.loc.split("/").slice(0,3).join("/")):nodeName(U.src.node)+" "+U.src.path;
 h.innerHTML=`${U.src.kind==="fs"&&U.roots&&U.roots.length>1?`<label class="f" style="margin-bottom:8px">Published folder<select data-uroot="1">${U.roots.map(([k,l])=>`<option value="${esc(k)}" ${k===U.src.loc?"selected":""}>${esc(l)}</option>`).join("")}</select></label>`:""}<div class="row between"><div class="crumbs"><button type="button" data-ucd="0">${esc(root)}</button>${U.stack.map((x,i)=>`/<button type="button" data-ucd="${i+1}">${esc(x)}</button>`).join("")}</div><button type="button" class="btn sm" data-ufresh="1" title="Measure again">${svg("refresh",14)}Measure again</button></div>`;
 const items=D.items||[],top=items.filter(i=>i.size>0).slice(0,7),other=items.slice(top.length).reduce((a,i)=>a+i.size,0);
 const parts=top.map((it,i)=>({v:it.size,color:PIE[i%PIE.length],label:it.name})).concat(other>0?[{v:other,color:"var(--muted)",label:"Everything else"}]:[]);
 const vol=D.volTotal>0?pieSVG([{v:D.volTotal-D.volFree,color:"var(--accent)",label:"Used"},{v:D.volFree,color:"var(--line)",label:"Free"}],110,Math.round(100*(D.volTotal-D.volFree)/D.volTotal)+"%"):"";
 b.innerHTML=`<div class="row" style="gap:22px;align-items:center;flex-wrap:wrap;margin:6px 0 12px">
  <div class="row nowrap" style="gap:12px;align-items:center">${pieSVG(parts.length?parts:[{v:1,color:"var(--line)",label:"Empty"}],130,mb(D.total))}<div class="col" style="gap:2px">${parts.map(p=>`<span class="xs row nowrap" style="gap:6px"><i style="width:10px;height:10px;border-radius:3px;background:${p.color};display:inline-block"></i><span class="ell" style="max-width:190px">${esc(p.label)}</span><span class="muted">${mb(p.v)}</span></span>`).join("")}</div></div>
  ${vol?`<div class="row nowrap" style="gap:12px;align-items:center">${vol}<dl class="kv"><dt>This folder</dt><dd><b>${mbLong(D.total)}</b></dd><dt>Disk used</dt><dd>${mbLong(D.volTotal-D.volFree)}</dd><dt>Available</dt><dd>${mbLong(D.volFree)}</dd><dt>Total</dt><dd>${mbLong(D.volTotal)}</dd></dl></div>`:`<dl class="kv"><dt>This folder</dt><dd><b>${mbLong(D.total)}</b></dd></dl>`}</div>
  ${D.virtual?'<div class="banner warn small">This folder belongs to the system kernel (like /proc or /sys). Its files are not stored on a disk and report made-up sizes, so they are not counted.</div>':""}${D.stored?`<div class="banner small">${svg("info",14)}<span class="grow">The device is asleep or offline: this is its saved measurement from ${esc(when(D.indexAt))}. Information only; nothing can be changed from it.</span></div>`:""}<p class="xs muted">${D.files.toLocaleString()} files in ${D.dirs.toLocaleString()} folders · ${D.indexed?(D.stored?"saved ":"from the index, updated ")+esc(when(D.indexAt)):"measured in "+((D.tookMs||0)/1000).toFixed(1)+" s"}${D.partial?' · <span class="warn">not everything could be measured: the sizes are at least this much</span>':""}. Click a folder to go into it; right-click (long press) for properties${D.stored?"":" or to delete"}.</p>
  <div id="utm" class="utm" role="list" aria-label="Items by size"></div>`;
 const box=b.querySelector("#utm"),W=box.clientWidth||860,H=Math.max(260,Math.min(520,Math.round(W*0.5)));box.style.height=H+"px";
 const pos=items.map((it,i)=>({it,i,v:it.size})).filter(x=>x.v>0).slice(0,200),sum=pos.reduce((a,x)=>a+x.v,0);
 if(!sum){box.innerHTML='<p class="empty">Nothing here takes any space.</p>';return}
 const rects=squarify(pos.map(x=>Object.assign(x,{v:x.v*W*H/sum})),0,0,W,H);
 box.innerHTML=rects.map(r=>{const k=ukind(r.it),big=r.w>64&&r.h>30;return `<button type="button" class="ut ${r.it.dir?"d":""}" role="listitem" data-uit="${r.i}" title="${esc(r.it.name)} · ${mb(r.it.size)}${r.it.dir?" · "+r.it.files.toLocaleString()+" files":""}" style="left:${r.x}px;top:${r.y}px;width:${r.w}px;height:${r.h}px;--uc:${r.i<7&&r.it.size>0?PIE[r.i%PIE.length]:UCOL[k]}">${big?`<span class="utn">${r.it.dir?svg("folder",12):""}${esc(r.it.name)}</span><span class="uts">${mb(r.it.size)}</span>`:""}</button>`}).join("")}
function usageMenu(U,i,x,y){usageMenuClose(U);const it=U.data.items[i];if(!it)return;const m=document.createElement("div");m.className="umenu";
 const ro=U.data.stored||it.other,del=!ro&&(U.src.kind==="fs"?can("files.write",U.src.loc.split("/")[1]):S.me.master);
 m.innerHTML=`${it.dir?`<button type="button" data-umenu="open" data-i="${i}">${svg("folder",14)}Open</button>`:""}<button type="button" data-umenu="props" data-i="${i}">${svg("info",14)}Properties</button>${!ro&&U.src.kind==="fs"&&can("files.transfer")?`<button type="button" data-umenu="move" data-i="${i}">${svg("transfers",14)}Move to…</button>`:""}${del?`<button type="button" data-umenu="del" data-i="${i}" class="crit">${svg("trash",14)}Delete…</button>`:""}`;
 U.d.appendChild(m);const r=U.d.getBoundingClientRect();m.style.left=Math.min(x-r.left,r.width-190)+"px";m.style.top=Math.min(y-r.top,r.height-170)+"px";U.menu=m}
function usageMenuClose(U){if(U.menu){U.menu.remove();U.menu=null}}
function usageMenuAct(U,a,i){usageMenuClose(U);const it=U.data.items[i];if(!it)return;if(a==="open")usageInto(U,it.name);else if(a==="props")usageProps(U,it);else if(a==="move")usageMove(U,it);else usageDelete(U,it)}
function usageFull(U,it){return U.src.kind==="fs"?usagePath(U)+"/"+it.name:usagePath(U).replace(/[\\/]+$/,"")+U.sep+it.name}
// properties and delete open on top of the usage window, which stays as it is
function usageProps(U,it){const pct=U.data.total?100*it.size/U.data.total:0;
 popover(U,`<h3 style="margin-bottom:8px">${svg(it.dir?"folder":"file",18)} ${esc(it.name)}</h3><dl class="kv"><dt>Type</dt><dd>${it.dir?"Folder":"File ("+ukind(it)+")"}</dd><dt>Where</dt><dd class="mono" style="word-break:break-all">${esc(U.src.kind==="fs"?usageTitle(U):usagePath(U))}</dd>
  <dt>Size</dt><dd>${mbLong(it.size)} · ${it.size.toLocaleString()} bytes</dd>${it.dir?`<dt>Contains</dt><dd>${it.files.toLocaleString()} files</dd>`:""}<dt>Share of this folder</dt><dd>${pct.toFixed(1)}%</dd><dt>Modified</dt><dd>${it.mod?when(it.mod):"–"}</dd>${it.err?`<dt>Note</dt><dd class="warn">${esc(it.err)}</dd>`:""}</dl>`,[["Close",null]])}
async function usageDelete(U,it){const ok=await popover(U,`<h3 style="margin-bottom:8px">Delete ${esc(it.name)}?</h3><p class="small">${it.dir?`The folder and everything in it (${it.files.toLocaleString()} files, ${mb(it.size)})`:`This file (${mb(it.size)})`} will be deleted on ${esc(U.src.kind==="fs"?locLabel(U.src.loc.split("/").slice(0,3).join("/")):nodeName(U.src.node))}. This cannot be undone.</p>
  <label class="chk"><input type="checkbox" id="udelok"><span>Yes, delete it</span></label>`,[["Cancel",null],["Delete",true,"danger"]],d=>d.querySelector("#udelok").checked||(toast("Tick “Yes, delete it” first"),false));
 if(!ok)return;try{if(U.src.kind==="fs")await api("/api/fs/op","POST",{op:"delete",loc:usageFull(U,it)});else await api("/api/disk/delete","POST",{path:usageFull(U,it)},U.src.node);toast(it.name+" deleted");usageLoad(U,true)}
 catch(e){await popover(U,`<h3 style="margin-bottom:8px">${svg("warn",18)} ${esc(it.name)} was not deleted</h3><p class="small">${esc(e.message)}</p><p class="xs muted">${esc(delHint(e.message))}</p>`,[["OK",null]])}}
// 0.7.8+: a move with a destination picked from the published folders (a transfer job, with progress in Transfers)
async function usageMove(U,it){let roots=[];try{roots=(await usageRoots()).filter(x=>x[2])}catch(e){}
 const here=U.src.loc.split("/").slice(0,3).join("/"),opts=roots.filter(r=>r[0]!==here||true).map(([k,l])=>`<option value="${esc(k)}">${esc(l)}</option>`).join("");
 const ok=await popover(U,`<h3 style="margin-bottom:8px">Move ${esc(it.name)}</h3><p class="small">${it.dir?`The folder (${it.files.toLocaleString()} files, ${mb(it.size)})`:`The file (${mb(it.size)})`} is copied, checked, then deleted here. Progress shows in Transfers.</p>
  <label class="f">To the published folder<select id="umvroot">${opts}</select></label><label class="f">Inside the subfolder (optional)<input id="umvsub" placeholder="for example Archive/2024"></label>`,[["Cancel",null],["Move",true]],d=>{const v=d.querySelector("#umvroot").value;if(!v){toast("Choose a folder");return false}U._mv={root:v,sub:d.querySelector("#umvsub").value.trim().replace(/^[\/]+|[\/]+$/g,"")};return true});
 if(!ok)return;const dst=U._mv.root+(U._mv.sub?"/"+U._mv.sub.replace(/\\/g,"/"):"");
 if((usageFull(U,it)+"/").startsWith(dst+"/")||dst.startsWith(usageFull(U,it)+"/")){toast("Choose a folder outside "+it.name,6000);return}
 try{const j=await api("/api/jobs","POST",{mode:"move",src:[usageFull(U,it)],dst,wake:true,name:"Move "+it.name});toast("Moving "+it.name+(j&&j.nodeName?" on "+j.nodeName:"")+"…");window.xferStarted&&window.xferStarted()}
 catch(e){await popover(U,`<h3 style="margin-bottom:8px">${esc(it.name)} was not moved</h3><p class="small">${esc(e.message)}</p>`,[["OK",null]])}}
// why a delete fails, in a sentence the person can act on (0.7.9)
function delHint(m){m=String(m||"").toLowerCase();
 if(/permission|access is denied|denied|eacces|eperm/.test(m))return "The device's Action Tunnel service is not allowed to change it: the file may belong to another user or be read-only, or your account may not have write access to this folder.";
 if(/in use|being used|busy|sharing violation|locked/.test(m))return "A program on that device has it open. Close the program (a media player, a download, a backup) and try again.";
 if(/not found|no such|does not exist|cannot find/.test(m))return "It is gone already: something else moved or deleted it. Measure again to refresh.";
 if(/read-only|readonly|erofs/.test(m))return "The disk is mounted read-only.";
 if(/offline|did not answer|asleep|timeout|unreachable/.test(m))return "The device did not answer. Wake it or check that it is online, then try again.";
 return "Nothing was changed."}
// a small panel inside the usage window (the shared dialog is in use by it)
function popover(U,html,btns,check){return new Promise(res=>{const p=document.createElement("div");p.className="upop";
 p.innerHTML=`<div class="upop-c card">${html}<div class="row" style="justify-content:flex-end;gap:8px;margin-top:12px">${btns.map((b,i)=>`<button type="button" class="btn ${b[2]||(i===btns.length-1?"pri":"")}" data-pb="${i}">${esc(b[0])}</button>`).join("")}</div></div>`;
 U.d.appendChild(p);p.addEventListener("click",e=>{e.stopPropagation();const b=e.target.closest("[data-pb]");if(!b&&e.target!==p)return;const v=b?btns[+b.dataset.pb][1]:null;if(v&&check&&!check(p))return;p.remove();res(v)})})}
ACT.usageFs=a=>usageOpen({kind:"fs",loc:a});
// 0.7.8: Tools › Disk usage: the published folders (and storage) to measure, one click each
async function usageRoots(){if(!F.roots)F.roots=await api("/api/fs/roots");const r=F.roots;
 return (r.nodes||[]).flatMap(n=>(n.folders||[]).map(f=>["n/"+n.id+"/"+f,n.name+" › "+f,n.online!==false])).concat((r.storage||[]).map(s=>["s/"+s.id,s.name,true]))}
async function toolsUsage(el){el.innerHTML='<p class="small"><span class="spin"></span> Loading the published folders…</p>';let l;
 try{F.roots=null;l=await usageRoots()}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 el.innerHTML=`<section class="card"><h3>Disk usage</h3><p class="small muted">Choose a published folder to see what fills it as a treemap: each box is as big as the space it takes. Click a folder in it to go inside; right-click for its properties or to delete it. On Monitor, double-click a storage tile for a whole disk.</p>
  ${l.length?usageGroups(l):'<p class="empty">No folders are published.</p>'}</section>${usageDisksCard(F.roots&&F.roots.nodes)}`}
// 0.7.9: one bordered box per device, its name and icon in the border, its folders inside
function usageGroups(l){const g=new Map();
 l.forEach(x=>{const p=x[0].split("/"),key=p[0]==="n"?p[1]:"storage";if(!g.has(key))g.set(key,[]);g.get(key).push(x)});
 return `<div class="ugroups">${[...g].map(([k,xs])=>{const n=k==="storage"?null:nodeById(k),on=xs.some(x=>x[2]);
  return `<fieldset class="ugrp"><legend>${svg(n?devIcon(n):"nas",16)}<b>${esc(n?n.name:"Network storage")}</b>${n&&!on?'<span class="xs muted">asleep</span>':""}</legend>
   ${xs.map(([k2,lab,on2])=>`<button class="btn ugb" type="button" data-act="usageTool" data-arg="${esc(k2)}" ${on2?"":'title="Asleep or offline: its saved index is shown"'}><span class="row nowrap" style="gap:6px;min-width:0">${svg(k2[0]==="s"?"nas":"folder",16)}<span class="ell">${esc(n?lab.replace(n.name+" › ",""):lab)}</span></span><span class="small muted">${on2?"Measure":"saved"}</span></button>`).join("")}</fieldset>`}).join("")}</div>`}
ACT.usageTool=async a=>{let l=[];try{l=(await usageRoots()).filter(x=>x[0][0]==="n"||x[2]).map(x=>[x[0],x[1]])}catch(e){}usageOpen({kind:"fs",loc:a},l)};
// 0.9.1: Tools › Disk usage › Whole disks (administrators): any device's disks, also while it
// sleeps (from the measurement the Primary and Secondary Cluster Master keep)
function usageDisksCard(nodes){const ns=(nodes||[]).filter(n=>can("users.manage",n.id)&&n.kind!=="agent");if(!ns.length)return "";
 return `<section class="card"><h3>Whole disks</h3><p class="small muted">Everything on a device's disks, for administrators. Each device measures its disks once a day while it is quiet; a sleeping device shows its last measurement (information only).</p>
  <div class="col" style="gap:6px">${ns.map(n=>`<button class="btn" type="button" data-act="usageDisks" data-arg="${esc(n.id)}" style="justify-content:space-between"><span class="row nowrap" style="gap:6px">${svg(devIcon(n),16)}<b>${esc(n.name)}</b></span><span class="small muted">${n.online!==false?"Disks":"asleep · saved"}</span></button>`).join("")}</div></section>`}
ACT.usageDisks=async id=>{let r;try{r=await api("/api/disk/usage?path=",undefined,undefined,id)}catch(e){toast(e.message,6000);return}
 const vols=(r.volumes||[]).filter(v=>v.total),nm=nodeName(id);if(!vols.length){toast("No disks to show");return}
 const pick=vols.length===1?vols[0]:await new Promise(res=>{dialog({title:"Which disk? · "+nm,cancel:"Close",body:`${r.stored?`<p class="small muted">Saved ${esc(when(r.indexAt))}: the device is asleep.</p>`:""}<div class="col" style="gap:6px">${vols.map((d,i)=>`<button class="btn" type="button" data-dpick="${i}" style="justify-content:space-between"><span><b>${esc(d.name)}</b> ${esc(d.label||"")}</span><span class="small muted">${bytes(d.total-d.free)} used of ${bytes(d.total)}</span></button>`).join("")}</div>`,
  init:d=>d.addEventListener("click",ev=>{const b=ev.target.closest("[data-dpick]");if(b){ev.preventDefault();res(vols[+b.dataset.dpick])}})}).then(()=>res(null))});
 if(pick)usageOpen({kind:"disk",node:id,path:pick.path})};
ACT.usageDisk=(a,b)=>usageOpen({kind:"disk",node:b.dataset.node||S.node,path:a});
// 0.9.2: Tools › Duplicate files. Files kept more than once, on one device or on every device,
// matched by name (from the folder indexes, instant, sleeping devices too) or by content (the
// same size and first 1 MB, or the whole file's checksum, read where each file is kept).
const DUP={id:"",t:0,data:null,opt:{scope:"",match:"name",min:0}};
function toolsDupes(el,n){const nodes=S.site.nodes.filter(x=>can("files.read",x.id)),o=DUP.opt,sc=o.scope||n.id;
 const opt=(v,lab,sel)=>`<option value="${esc(v)}" ${v===sel?"selected":""}>${esc(lab)}</option>`;
 const mt=[["name","File name","Same name, case ignored. Instant, from the folder indexes, so sleeping devices are included."],["quick","Content: first 1 MB","Same size and the same first 1 MB (initial binary). Fast; reads only files that share their size."],["exact","Content: whole file","Same size, same first 1 MB, then the same SHA-256 checksum of the whole file. Exact, but reads every candidate in full."]];
 el.innerHTML=`<section class="card"><h3>Duplicate files</h3><p class="small muted">Finds files kept more than once in the published folders your account may open. Nothing is changed: open a copy's folder or delete the copies you do not need.</p>
 <form class="row end" id="fdup" onsubmit="return false"><label class="f">Look on<select name="scope">${opt("*","Whole cluster (every device)",sc)}${nodes.map(x=>opt(x.id,x.name+" only"+(x.online?"":" (asleep)"),sc)).join("")}</select></label>
  <label class="f">Ignore files smaller than<select name="min">${[[0,"Nothing ignored"],[1024,"1 KB"],[1048576,"1 MB"],[10485760,"10 MB"],[104857600,"100 MB"],[1073741824,"1 GB"]].map(([v,l])=>opt(String(v),l,String(o.min))).join("")}</select></label></form>
 <div class="col" style="gap:6px;margin:10px 0">${mt.map(m=>`<label class="chk"><input type="radio" name="dupm" value="${m[0]}" ${o.match===m[0]?"checked":""}><span><b>${m[1]}</b><br><span class="xs muted">${m[2]}</span></span></label>`).join("")}</div>
 <div class="row"><button class="btn pri" data-act="dupGo">${svg("search",16)}Find duplicates</button><button class="btn" data-act="dupStop" id="dupstop" ${DUP.id&&DUP.data&&DUP.data.state==="running"?"":`style="display:none"`}>Stop</button></div></section><div id="dupout" class="col" style="gap:10px" aria-live="polite"></div>`;
 if(DUP.data)dupDraw();if(DUP.id&&DUP.data&&DUP.data.state==="running")dupPoll()}
ACT.dupGo=async()=>{const f=formValues($("#fdup")),m=(document.querySelector("input[name=dupm]:checked")||{}).value||"name";
 DUP.opt={scope:f.scope,match:m,min:+f.min||0};clearTimeout(DUP.t);
 const body={scope:f.scope==="*"?"cluster":"local",node:f.scope==="*"?"":f.scope,match:m,minSize:+f.min||0};
 let r;try{r=await api("/api/dupes/scan","POST",body)}catch(e){toast(e.message,6000);return}
 DUP.id=r.id;DUP.data={state:"running",phase:"Starting",groups:[]};dupDraw();dupPoll()};
ACT.dupStop=async()=>{if(!DUP.id)return;try{await api("/api/dupes/scan?id="+DUP.id,"DELETE")}catch(e){}clearTimeout(DUP.t);if(DUP.data)DUP.data.state="stopped";dupDraw()};
async function dupPoll(){clearTimeout(DUP.t);if(!$("#dupout"))return;const id=DUP.id;
 try{const r=await api("/api/dupes/scan?id="+id);if(id!==DUP.id)return;DUP.data=r}catch(e){if(DUP.data){DUP.data.state="failed";DUP.data.error=e.message}}
 dupDraw();if(DUP.data&&DUP.data.state==="running")DUP.t=setTimeout(dupPoll,1000)}
const dupLoc=f=>`n/${f.node}/${f.folder}${f.path}`;
function dupDraw(){const o=$("#dupout"),D=DUP.data;if(!o||!D)return;const st=$("#dupstop");if(st)st.style.display=D.state==="running"?"":"none";
 if(D.state==="running"){const pct=D.total?Math.min(100,100*D.done/D.total):0;
  o.innerHTML=`<section class="card"><p class="small"><span class="spin"></span> ${esc(D.phase||"Working")}…${D.files?` ${D.files.toLocaleString()} files to compare`:""}</p>${D.total?barHTML(pct,100,101)+`<span class="xs muted">${bytes(D.done)} of ${bytes(D.total)} read</span>`:""}</section>`;return}
 if(D.state==="failed"){o.innerHTML=`<p class="empty">${svg("warn",16)} The check failed: ${esc(D.error||"unknown error")}</p>`;return}
 const gs=D.groups||[],name=D.match==="name";
 const head=`<section class="card"><p><b>${gs.length?`${(gs.length+(D.more||0)).toLocaleString()} sets of duplicates`:"No duplicates found"}</b>${D.state==="stopped"?' <span class="pill xs">stopped</span>':""}${D.waste?` · ${bytes(D.waste)} taken by extra copies`:""}</p>
  <p class="xs muted">${name?"Matched by file name":"Matched by content ("+(D.match==="exact"?"whole-file checksum":"size and first 1 MB")+")"} · ${(D.files||0).toLocaleString()} files compared${D.indexedAt?` · folder indexes as of ${esc(when(D.indexedAt))}`:""}${D.more?` · the ${gs.length.toLocaleString()} biggest shown`:""}</p>
  ${D.skipped?`<p class="xs warn">${D.skipped.toLocaleString()} files not checked (${esc(D.skipNote||"device asleep")}).</p>`:""}</section>`;
 o.innerHTML=head+gs.map((g,gi)=>`<details class="card" ${gi<10?"open":""}><summary class="row nowrap" style="gap:8px;cursor:pointer"><span class="ell"><b>${esc(name?g.key:g.files[0].name)}</b></span><span class="small muted nowrap">${g.files.length} copies${g.sameSize||!name?` · ${bytes(g.size)} each`:" · sizes differ"}${g.waste?` · ${bytes(g.waste)} extra`:""}</span></summary>
  <div class="col" style="gap:4px;margin-top:6px">${g.files.map((f,fi)=>`<div class="li small" data-dg="${gi}" data-df="${fi}"><span class="ell" title="${esc(f.device+" › "+f.folder+f.path)}">${svg(devIcon(nodeById(f.node)||{}),14)} <b>${esc(f.device)}</b> › ${esc(f.folder+f.path)}</span><span class="row nowrap" style="gap:4px"><span class="xs muted">${bytes(f.size)}${f.mod?" · "+esc(when(f.mod)):""}</span>${f.online?"":'<span class="pill xs">asleep</span>'}<button class="btn icon ghost sm" data-act="dupOpen" data-arg="${gi}/${fi}" title="Open its folder in Files" aria-label="Open its folder">${svg("folder",14)}</button><button class="btn icon ghost sm" data-act="dupDel" data-arg="${gi}/${fi}" title="Delete this copy" aria-label="Delete this copy" ${f.online?"":"disabled"}>${svg("trash",14)}</button></span></div>`).join("")}</div></details>`).join("")}
const dupPick=a=>{const[g,f]=String(a).split("/").map(Number),G=DUP.data&&DUP.data.groups[g];return G&&G.files[f]?[G,G.files[f]]:[]};
ACT.dupOpen=a=>{const[,f]=dupPick(a);if(f)gsOpenFile({node:f.node,folder:f.folder,path:f.path,name:f.name})};
ACT.dupDel=async a=>{const[G,f]=dupPick(a);if(!f)return;
 const others=G.files.length-1;if(!await confirmDo(`Delete <b>${esc(f.name)}</b> (${bytes(f.size)}) from ${esc(f.device)} › ${esc(f.folder+f.path)}? ${others} other ${others===1?"copy stays":"copies stay"}. This cannot be undone.`,"Delete",true))return;
 try{await api("/api/fs/op","POST",{op:"delete",loc:dupLoc(f)});toast(f.name+" deleted");G.files.splice(G.files.indexOf(f),1);
  if(G.files.length<2)DUP.data.groups.splice(DUP.data.groups.indexOf(G),1);else G.waste=Math.max(0,G.waste-f.size);DUP.data.waste=Math.max(0,(DUP.data.waste||0)-f.size);dupDraw()}
 catch(e){toast(f.name+" was not deleted: "+e.message,8000)}};
