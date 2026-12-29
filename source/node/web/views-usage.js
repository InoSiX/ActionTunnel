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
 usageDraw(U);
 // the saved sizes are on screen; while the device checks them, ask again and redraw changes
 const sig=d=>JSON.stringify([d.total,d.files,d.dirs,d.items]);
 for(let n=0;n<40&&U.src.kind==="fs"&&U.data.updating;n++){await new Promise(f=>setTimeout(f,1500));if(seq!==U.seq||!U.d.isConnected)return;
  let d;try{d=await api("/api/fs/usage?loc="+encodeURIComponent(usagePath(U)))}catch(e){return}
  if(seq!==U.seq||!U.d.isConnected)return;const changed=sig(d)!==sig(U.data)||!d.updating;if(changed)usageMenuClose(U);U.data=d;if(changed)usageDraw(U)}
 // a disk's saved measurement is on screen: read this folder now and swap it in
 if(U.src.kind!=="fs"&&U.data.updating){let r=null;try{r=await api("/api/disk/usage?fresh=1&path="+encodeURIComponent(usagePath(U)),undefined,undefined,U.src.node)}catch(e){}
  if(seq!==U.seq||!U.d.isConnected)return;usageMenuClose(U);
  // a reading that could not finish does not replace a complete one
  if(r&&r.usage&&(!r.usage.partial||U.data.partial))U.data=r.usage;else U.data.updating=false;usageDraw(U)}}
function usageTitle(U){return U.src.kind==="fs"?locLabel(U.src.loc.split("/").slice(0,3).join("/"))+(U.stack.length?" / "+U.stack.join(" / "):""):nodeName(U.src.node)+" "+usagePath(U)}
function usageInto(U,name){U.stack.push(name);usageLoad(U,false)}
function usageGo(U,n){U.stack=U.stack.slice(0,n);usageLoad(U,false)}
function usageDraw(U){const D=U.data,b=U.d.querySelector("#usb"),h=U.d.querySelector("#ush");
 const root=U.src.kind==="fs"?locLabel(U.src.loc.split("/").slice(0,3).join("/")):nodeName(U.src.node)+" "+U.src.path;
 h.innerHTML=`${U.src.kind==="fs"&&U.roots&&U.roots.length>1?`<label class="f" style="margin-bottom:8px">Published folder<select data-uroot="1">${U.roots.map(([k,l])=>`<option value="${esc(k)}" ${k===U.src.loc?"selected":""}>${esc(l)}</option>`).join("")}</select></label>`:""}<div class="row between"><div class="crumbs"><button type="button" data-ucd="0">${esc(root)}</button>${U.stack.map((x,i)=>`/<button type="button" data-ucd="${i+1}">${esc(x)}</button>`).join("")}</div><button type="button" class="btn sm" data-ufresh="1" title="Measure again">${svg("refresh",14)}Measure again</button></div>`;
 const items=D.items||[],top=items.filter(i=>i.size>0).slice(0,7),other=items.slice(top.length).reduce((a,i)=>a+i.size,0);
 const parts=top.map((it,i)=>({v:it.size,color:PIE[i%PIE.length],label:it.name})).concat(other>0?[{v:other,color:"var(--muted)",label:"Everything else"}]:[]);
 const vol=D.volTotal>0?pieSVG([{v:D.volTotal-D.volFree,color:"var(--accent)",label:"Used"},{v:D.volFree,color:"var(--line)",label:"Free"}],110,Math.round(100*(D.volTotal-D.volFree)/D.volTotal)+"%"):"";
 b.innerHTML=`${D.updating?'<p class="xs muted" role="status"><span class="spin"></span> Showing the saved sizes. Getting the latest…</p>':""}<div class="row" style="gap:22px;align-items:center;flex-wrap:wrap;margin:6px 0 12px">
  <div class="row nowrap" style="gap:12px;align-items:center">${pieSVG(parts.length?parts:[{v:1,color:"var(--line)",label:"Empty"}],130,mb(D.total))}<div class="col" style="gap:2px">${parts.map(p=>`<span class="xs row nowrap" style="gap:6px"><i style="width:10px;height:10px;border-radius:3px;background:${p.color};display:inline-block"></i><span class="ell" style="max-width:190px">${esc(p.label)}</span><span class="muted">${mb(p.v)}</span></span>`).join("")}</div></div>
  ${vol?`<div class="row nowrap" style="gap:12px;align-items:center">${vol}<dl class="kv"><dt>This folder</dt><dd><b>${mbLong(D.total)}</b></dd><dt>Disk used</dt><dd>${mbLong(D.volTotal-D.volFree)}</dd><dt>Available</dt><dd>${mbLong(D.volFree)}</dd><dt>Total</dt><dd>${mbLong(D.volTotal)}</dd></dl></div>`:`<dl class="kv"><dt>This folder</dt><dd><b>${mbLong(D.total)}</b></dd></dl>`}</div>
  ${D.virtual?'<div class="banner warn small">This folder belongs to the system kernel (like /proc or /sys). Its files are not stored on a disk and report made-up sizes, so they are not counted.</div>':""}${D.stored?`<div class="banner small">${svg("info",14)}<span class="grow">The device is asleep or offline: this is its saved measurement from ${esc(when(D.indexAt))}. Information only; nothing can be changed from it.</span></div>`:""}<p class="xs muted">${D.files.toLocaleString()} files in ${D.dirs.toLocaleString()} folders · ${D.indexed?(D.stored?"saved ":"from the index, updated ")+esc(when(D.indexAt)):"measured in "+((D.tookMs||0)/1000).toFixed(1)+" s"+(D.why?" by reading the disk, because "+esc(D.why):"")}${D.partial?' · <span class="warn">not everything could be measured: the sizes are at least this much</span>':""}. Click a folder to go into it; right-click (long press) for properties${D.stored?"":" or to delete"}.</p>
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
 return `<section class="card"><h3>Whole disks</h3><p class="small muted">Everything on a device's disks, for administrators. Each device measures its disks once while it is quiet, and again when you look; a sleeping device shows its last measurement (information only).</p>
  <div class="col" style="gap:6px">${ns.map(n=>`<button class="btn" type="button" data-act="usageDisks" data-arg="${esc(n.id)}" style="justify-content:space-between"><span class="row nowrap" style="gap:6px">${svg(devIcon(n),16)}<b>${esc(n.name)}</b></span><span class="small muted">${n.online!==false?"Disks":"asleep · saved"}</span></button>`).join("")}</div></section>`}
ACT.usageDisks=async id=>{let r;{const n=nodeById(id);if(n&&!n.online)toast(n.name+" is asleep. Getting its saved disk list from the Cluster Master…",3000)}try{r=await api("/api/disk/usage?path=",undefined,undefined,id)}catch(e){toast(e.message,6000);return}
 const vols=(r.volumes||[]).filter(v=>v.total),nm=nodeName(id);if(!vols.length){toast("No disks to show");return}
 const pick=vols.length===1?vols[0]:await new Promise(res=>{dialog({title:"Which disk? · "+nm,cancel:"Close",body:`${r.stored?`<p class="small muted">Saved ${esc(when(r.indexAt))}: the device is asleep.</p>`:""}<div class="col" style="gap:6px">${vols.map((d,i)=>`<button class="btn" type="button" data-dpick="${i}" style="justify-content:space-between"><span><b>${esc(d.name)}</b> ${esc(d.label||"")}</span><span class="small muted">${bytes(d.total-d.free)} used of ${bytes(d.total)}</span></button>`).join("")}</div>`,
  init:d=>d.addEventListener("click",ev=>{const b=ev.target.closest("[data-dpick]");if(b){ev.preventDefault();res(vols[+b.dataset.dpick])}})}).then(()=>res(null))});
 if(pick)usageOpen({kind:"disk",node:id,path:pick.path})};
ACT.usageDisk=(a,b)=>usageOpen({kind:"disk",node:b.dataset.node||S.node,path:a});
// 0.9.2: Tools › Duplicate files. Files kept more than once, on one device or on every device,
// matched by name (from the folder indexes, instant, sleeping devices too) or by content (the
// same size and first 1 MB, or the whole file's checksum, read where each file is kept).
// 0.9.3: laid out like a desktop duplicate finder: a toolbar (where, how, filter by kind, smart
// auto-select), the sets as rolled-up groups where one copy is kept (green) and the others are
// ticked for removal (red), a preview and comparison panel, and a footer that removes every
// ticked copy at once. "Open file" opens the file transfer window with the kept copy in the
// source pane and the compared copy in the destination pane, both already selected.
const DUP={id:"",t:0,data:null,scope:"",kept:{},glow:false,opt:{match:"name",min:10485760},kind:"all",smart:"oldest",cur:null,busy:false};
const DUPK=[["all","All"],["image","Images"],["video","Videos"],["audio","Audio"],["doc","Documents"],["archive","Archives"],["other","Other"]];
const dupKind=n=>{const k=fkind(n);return k==="sheet"?"doc":k==="disk"?"archive":DUPK.some(x=>x[0]===k)?k:"other"};
// n: the device checked (Tools), or null for the whole cluster (Tools › Cluster)
function toolsDupes(el,n){const o=DUP.opt,sc=n?n.id:"*";
 // each place keeps its own results, so one device's list never shows under another
 if(sc!==DUP.scope){clearTimeout(DUP.t);DUP.kept[DUP.scope]={id:DUP.id,data:DUP.data,cur:DUP.cur,smart:DUP.smart,kind:DUP.kind};Object.assign(DUP,{id:"",data:null,cur:null,smart:"oldest",kind:"all"},DUP.kept[sc],{scope:sc})}
 const glow=!n&&DUP.glow;DUP.glow=false;
 const opt=(v,lab,sel)=>`<option value="${esc(v)}" ${v===sel?"selected":""}>${esc(lab)}</option>`;
 const mt=[["name","File name and size","Same name (case ignored) and the same size. Instant, from the folder indexes, so sleeping devices are included. Files that only share a name, such as many 1.jpg or index.html of different sizes, are not matched unless you allow it below."],["quick","Content: first 1 MB","Same size and the same first 1 MB (initial binary). Fast; reads only files that share their size."],["exact","Content: whole file","Same size, same first 1 MB, then the same SHA-256 checksum of the whole file. Exact, but reads every candidate in full."]];
 el.innerHTML=`<section class="card dupw${glow?" dupglow":""}"><div class="row between"><h3>Duplicate files${n?" on "+esc(n.name):" across the cluster"}</h3><span class="xs muted">Only published folders your account may open are searched.</span></div>
 ${n?`<p class="small muted">Only files on ${esc(n.name)}${n.online?"":" (asleep)"} are compared with each other. To compare every device, use <a href="#/tools/cluster/dupes" data-act="dupCluster">Duplicate files for the whole cluster</a>.</p>`:""}
 <form class="row end duptb" id="fdup" onsubmit="return false">
  <label class="f">Match by<select name="match" data-change="dupMatchHint">${mt.map(m=>opt(m[0],m[1],o.match)).join("")}</select></label>
  <label class="f">Ignore files smaller than<select name="min">${[[0,"Nothing ignored"],[1024,"1 KB"],[1048576,"1 MB"],[10485760,"10 MB"],[104857600,"100 MB"],[1073741824,"1 GB"]].map(([v,l])=>opt(String(v),l,String(o.min))).join("")}</select></label>
  <label class="chk" id="dupany" title="Also group files that only share a name, even when their sizes differ (they are usually different files)" ${o.match==="name"?"":'style="display:none"'}><input type="checkbox" name="any" ${o.any?"checked":""}><span class="small">Also same name, different size</span></label>
  <button class="btn pri" data-act="dupGo">${svg("search",16)}Find duplicates</button><button class="btn" data-act="dupStop" id="dupstop" ${DUP.id&&DUP.data&&DUP.data.state==="running"?"":`style="display:none"`}>Stop</button></form>
 <p class="xs muted" id="dupmh">${esc((mt.find(m=>m[0]===o.match)||mt[0])[2])}</p></section><div id="dupout" class="col" style="gap:10px" aria-live="polite"></div>`;
 DUP.hints=Object.fromEntries(mt.map(m=>[m[0],m[2]]));
 if(DUP.data)dupDraw();if(DUP.id&&DUP.data&&DUP.data.state==="running")dupPoll()}
ACT.dupMatchHint=v=>{const h=$("#dupmh");if(h.isConnected)h.textContent=(DUP.hints||{})[v]||"";const a=$("#dupany");if(a.isConnected)a.style.display=v==="name"?"":"none"};
ACT.dupCluster=(a,b,e)=>{if(e)e.preventDefault();DUP.glow=true;go("tools/cluster/dupes")};
ACT.dupGo=async()=>{const f=formValues($("#fdup")),m=f.match||"name",sc=DUP.scope;
 DUP.opt={match:m,min:+f.min||0,any:!!f.any};clearTimeout(DUP.t);
 const body={scope:sc==="*"?"cluster":"local",node:sc==="*"?"":sc,match:m,minSize:+f.min||0,anySize:m==="name"&&!!f.any};
 let r;try{r=await api("/api/dupes/scan","POST",body)}catch(e){toast(e.message,6000);return}
 if(sc!==DUP.scope)return;DUP.id=r.id;DUP.cur=null;DUP.data={state:"running",phase:"Starting",groups:[]};dupDraw();dupPoll()};
ACT.dupStop=async()=>{if(!DUP.id)return;try{await api("/api/dupes/scan?id="+DUP.id,"DELETE")}catch(e){}clearTimeout(DUP.t);if(DUP.data)DUP.data.state="stopped";dupDraw()};
async function dupPoll(){clearTimeout(DUP.t);if(!$("#dupout").isConnected)return;const id=DUP.id;
 try{const r=await api("/api/dupes/scan?id="+id);if(id!==DUP.id)return;DUP.data=r}catch(e){if(id!==DUP.id)return;if(DUP.data){DUP.data.state="failed";DUP.data.error=e.message}}
 dupDraw();if(DUP.data&&DUP.data.state==="running")DUP.t=setTimeout(dupPoll,1000)}
const dupLoc=f=>`n/${f.node}/${f.folder}${f.path}`;
const dupFull=f=>f.device+" › "+f.folder+f.path;
const dupDir=f=>{const c=f.path.lastIndexOf("/");return `n/${f.node}/${f.folder}${c>0?f.path.slice(0,c):""}`};

// which copy to keep: the oldest, the newest, the shortest path, or one on a chosen device
function dupPickKeep(G,rule){const fs=G.files,mod=f=>f.mod||Infinity;let best=fs[0];
 const better=(a,b)=>{if(rule==="newest")return (a.mod||0)>(b.mod||0);if(rule==="short")return dupFull(a).length<dupFull(b).length;
  if(rule.startsWith("dev:")){const d=rule.slice(4),x=a.node===d,y=b.node===d;if(x!==y)return x}return mod(a)<mod(b)};
 fs.forEach(f=>{if(better(f,best))best=f});return best}
// mark: tick every other copy for removal (copies on a sleeping device cannot be removed)
// a name-only set whose sizes differ holds different files: never ticked in bulk (0.9.4)
const dupDiffers=G=>DUP.data&&DUP.data.match==="name"&&!G.sameSize;
function dupApply(G,rule,mark){G.keep=dupPickKeep(G,rule);G.rm=new Set(mark&&!dupDiffers(G)?G.files.filter(f=>f!==G.keep&&f.online):[])}
function dupPrep(D){if(D._ui||D.state==="running")return;D._ui=1;const mark=D.match==="exact";
 (D.groups||[]).forEach((G,gi)=>{dupApply(G,DUP.smart,mark);G.open=gi<5;G.kind=dupKind(G.files[0].name);G.oldest=dupPickKeep(G,"oldest");if(!G.files.some(f=>f!==G.oldest&&(f.mod||0)>(G.oldest.mod||0)))G.oldest=null});
 const G=(D.groups||[])[0];DUP.cur=G?{G,f:G.files.find(f=>f!==G.keep)||G.files[0]}:null}
const dupShown=()=>{const D=DUP.data;return D&&D.groups?D.groups.filter(G=>DUP.kind==="all"||G.kind===DUP.kind):[]};

function dupDraw(){const o=$("#dupout"),D=DUP.data;if(!o.isConnected||!D)return;const st=$("#dupstop");if(st.isConnected)st.style.display=D.state==="running"?"":"none";
 if(D.state==="running"){const pct=D.total?Math.min(100,100*D.done/D.total):0;
  o.innerHTML=`<section class="card"><p class="small"><span class="spin"></span> ${esc(D.phase||"Working")}…${D.files?` ${D.files.toLocaleString()} files to compare`:""}</p>${D.total?barHTML(pct,100,101)+`<span class="xs muted">${bytes(D.done)} of ${bytes(D.total)} read</span>`:""}</section>`;return}
 if(D.state==="failed"){o.innerHTML=`<p class="empty">${svg("warn",16)} The check failed: ${esc(D.error||"unknown error")}</p>`;return}
 dupPrep(D);const gs=D.groups||[],copies=gs.reduce((a,G)=>a+G.files.length-1,0);
 if(!gs.length){o.innerHTML=`<section class="card"><p><b>${D.state==="stopped"?"Scan stopped":"Scan complete"}:</b> no duplicates found.</p><p class="xs muted">${(D.files||0).toLocaleString()} files compared</p></section>`;return}
 const counts={};gs.forEach(G=>{counts[G.kind]=(counts[G.kind]||0)+1});
 const devs=[...new Map(gs.flatMap(G=>G.files).map(f=>[f.node,f.device])).entries()];
 o.innerHTML=`<section class="card dupres">
  <div class="duphd"><p><b>${D.state==="stopped"?"Scan stopped":"Scan complete"}:</b> ${copies.toLocaleString()} duplicate${copies===1?"":"s"} found in ${(gs.length+(D.more||0)).toLocaleString()} group${gs.length===1?"":"s"}${D.waste?` (${bytes(D.waste)} taken by extra copies)`:""}</p>
   <p class="xs muted">${D.match==="name"?(D.anySize?"Matched by file name only (sizes may differ)":"Matched by file name and size"):"Matched by content ("+(D.match==="exact"?"whole-file SHA-256 checksum":"size and first 1 MB")+")"} · ${(D.files||0).toLocaleString()} files compared${D.indexedAt?` · folder indexes as of ${esc(when(D.indexedAt))}`:""}${D.more?` · the ${gs.length.toLocaleString()} biggest shown`:""}</p>
   ${D.nameOnly?`<p class="xs muted">${D.nameOnly.toLocaleString()} more name${D.nameOnly===1?"":"s"} shared by files of different sizes (such as 1.jpg in website copies) left out: those are different files. Tick “Also same name, different size” to list them anyway.</p>`:""}
   ${D.skipped?`<p class="xs warn">${D.skipped.toLocaleString()} files not checked (${esc(D.skipNote||"device asleep")}).</p>`:""}</div>
  <div class="duptools"><div class="dupseg" role="group" aria-label="Filter by kind">${DUPK.filter(([k])=>k==="all"||counts[k]).map(([k,l])=>`<button class="${DUP.kind===k?"on":""}" data-act="dupKind" data-arg="${k}" aria-pressed="${DUP.kind===k}">${esc(l)}${k==="all"?"":` <span class="xs">${counts[k]}</span>`}</button>`).join("")}</div>
   <label class="row nowrap small" style="gap:6px;white-space:nowrap">Smart auto-select<select data-change="dupSmart" title="Which copy each group keeps. Choosing ticks every other copy for removal.">${[["oldest","Keep oldest"],["newest","Keep newest"],["short","Keep shortest path"]].concat(devs.length>1?devs.map(([id,nm])=>["dev:"+id,"Keep on "+nm]):[]).map(([v,l])=>`<option value="${esc(v)}" ${DUP.smart===v?"selected":""}>${esc(l)}</option>`).join("")}</select></label>
   <button class="btn sm ghost" data-act="dupAll" data-arg="1" title="Tick every copy but the kept one, in the groups shown">Mark all</button><button class="btn sm ghost" data-act="dupAll" data-arg="0" title="Untick everything in the groups shown">Clear</button></div>
  ${D.match!=="exact"?`<p class="xs muted dupnote">${svg("info",12)} ${D.match==="name"?"Name and size matches are likely, but not certainly, the same file (the content was not read), so nothing is ticked for removal until you tick it or use Smart auto-select. Use “Content: whole file” to be sure.":"First-1 MB matches are very likely, but not certainly, the same file, so nothing is ticked for removal until you tick it or use Smart auto-select. Use “Content: whole file” to be sure."}</p>`:""}
  <div class="dupmain"><div class="duplist" id="duplist" role="list">${dupGroups()}</div><aside class="duppv" id="duppv" aria-label="File preview and comparison"></aside></div>
  <div class="dupfoot" id="dupfoot"></div></section>`;
 dupPv();dupFoot()}
function dupGroups(){const D=DUP.data,sh=dupShown();if(!sh.length)return `<p class="empty">No ${esc((DUPK.find(k=>k[0]===DUP.kind)||[0,""])[1].toLowerCase())} among the duplicates.</p>`;
 return sh.map(G=>dupGroupHTML(G,D.groups.indexOf(G))).join("")}
function dupGroupHTML(G,gi){const name=DUP.data.match==="name",tot=G.files.reduce((a,f)=>a+f.size,0),cur=DUP.cur&&DUP.cur.G===G;
 return `<div class="dupg${cur?" cur":""}" id="dupg${gi}" role="listitem"><div class="dgh" data-act="dupTog" data-arg="${gi}" aria-expanded="${!!G.open}"><span class="dgc">${svg(G.open?"chev":"fwd",14)}</span><b class="ell">${esc(name?G.key:G.files[0].name)}</b><span class="small muted nowrap">(${G.files.length} copies · ${bytes(tot)} total${name&&!G.sameSize?" · sizes differ":""})</span><span class="xs muted nowrap dgk">Select one to keep</span></div>
  ${G.open?G.files.map((f,fi)=>{const k=G.keep===f,rm=G.rm.has(f),sel=cur&&DUP.cur.f===f;
   return `<div class="dr ${k?"keep":rm?"rm":"leave"}${sel?" sel":""}" data-act="dupSel" data-arg="${gi}/${fi}" title="${esc(dupFull(f))}">
    <button class="drk" data-act="dupKeep" data-arg="${gi}/${fi}" role="radio" aria-checked="${k}" title="Keep this copy" aria-label="Keep this copy"><i></i></button>
    ${k?`<span class="drl">Keep</span>`:`<label class="drl" title="${f.online?"Tick to remove this copy":"Asleep: it can be removed once the device is awake"}"><input type="checkbox" data-act="dupMark" data-arg="${gi}/${fi}" ${rm?"checked":""} ${f.online?"":"disabled"} aria-label="Remove this copy">${rm?"Remove":"Leave"}</label>`}
    <span class="drp ell">${svg(devIcon(nodeById(f.node)||{}),13)} <b>${esc(f.device)}</b> › ${esc(f.folder+f.path)}</span>
    <span class="drb">${G.oldest===f&&G.files.length>1&&f.mod?'<span class="dorig" title="The oldest copy">Original</span>':""}${f.online?"":'<span class="pill xs">asleep</span>'}</span>
    <span class="drs${dupDiffers(G)&&f.size!==G.keep.size?" warn":""}" ${dupDiffers(G)?`title="${f.size===G.keep.size?"Same size as the kept file":"A different size from the kept file: a different file"}"`:""}>${bytes(f.size)}</span><span class="drd">${f.mod?esc(day(f.mod)):""}</span>
    <button class="btn icon ghost sm" data-act="dupOpen" data-arg="${gi}/${fi}" title="Show every copy of this file side by side, in a window of its own" aria-label="Show the copies side by side">${svg("folder",14)}</button></div>`}).join(""):""}</div>`}
const dupPick=a=>{const[g,f]=String(a).split("/").map(Number),G=DUP.data&&DUP.data.groups[g];return G&&G.files[f]?[G,G.files[f],g]:[]};
function dupRedraw(gi){const G=DUP.data.groups[gi],el=$("#dupg"+gi);if(G&&el.isConnected)el.outerHTML=dupGroupHTML(G,gi);dupFoot()}
function dupSetCur(G,f){const was=DUP.cur&&DUP.cur.G,gs=DUP.data.groups;DUP.cur={G,f};if(was&&was!==G)dupRedraw(gs.indexOf(was));dupRedraw(gs.indexOf(G));dupPv()}
ACT.dupKind=k=>{DUP.kind=k;const sh=dupShown();if(sh.length&&(!DUP.cur||!sh.includes(DUP.cur.G))){const G=sh[0];G.open=true;DUP.cur={G,f:G.files.find(f=>f!==G.keep)||G.files[0]}}dupDraw()};
ACT.dupSmart=v=>{DUP.smart=v;dupShown().forEach(G=>dupApply(G,v,true));dupDraw()};
ACT.dupAll=a=>{dupShown().forEach(G=>{G.rm=new Set(a==="1"&&!dupDiffers(G)?G.files.filter(f=>f!==G.keep&&f.online):[])});dupDraw()};
ACT.dupTog=a=>{const G=DUP.data.groups[+a];if(!G)return;G.open=!G.open;if(G.open&&(!DUP.cur||DUP.cur.G!==G)){DUP.cur={G,f:G.files.find(f=>f!==G.keep)||G.files[0]};const o=DUP.data.groups.find(x=>x!==G&&$("#dupg"+DUP.data.groups.indexOf(x)).classList.contains("cur"));if(o)dupRedraw(DUP.data.groups.indexOf(o));dupPv()}dupRedraw(+a)};
ACT.dupSel=a=>{const[G,f]=dupPick(a);if(f)dupSetCur(G,f)};
ACT.dupKeep=a=>{const[G,f,gi]=dupPick(a);if(!f)return;G.keep=f;G.rm.delete(f);DUP.cur={G,f:DUP.cur&&DUP.cur.G===G&&DUP.cur.f!==f?DUP.cur.f:G.files.find(x=>x!==f)};dupRedraw(gi);dupPv()};
ACT.dupMark=(a,b)=>{const[G,f,gi]=dupPick(a);if(!f||G.keep===f)return;if(b.checked)G.rm.add(f);else G.rm.delete(f);DUP.cur={G,f};dupRedraw(gi);dupPv()};
ACT.dupOpen=a=>{const[G,f]=dupPick(a);if(f)dupCmpAsk(G,f)};

// the preview and comparison panel: the kept copy against the copy picked in the list
function dupPv(){const el=$("#duppv");if(!el.isConnected)return;const c=DUP.cur,D=DUP.data;
 if(!c||!D.groups.includes(c.G)){el.innerHTML=`<h4>File preview &amp; comparison</h4><p class="xs muted">Pick a copy in the list to compare it with the one kept.</p>`;return}
 const G=c.G,a=G.keep,b=c.f!==a?c.f:G.files.find(f=>f!==a),pic=f=>f&&f.online&&xfThumbable(f.name);
 const shot=pic(a)?a:pic(b)?b:null,k=fkind(a.name);
 const card=(f,lab)=>`<div class="dpc"><span class="xs ${lab==="Keep"?"good":"muted"}"><b>${lab}</b></span><dl><dt>Device</dt><dd>${svg(devIcon(nodeById(f.node)||{}),12)} ${esc(f.device)}${f.online?"":" (asleep)"}</dd><dt>Modified</dt><dd>${f.mod?esc(when(f.mod)):"unknown"}</dd><dt>Size</dt><dd>${bytes(f.size)}</dd><dt>File path</dt><dd class="dpp">${esc(f.folder+f.path)}</dd></dl></div>`;
 const same=D.match==="exact"?["good",`Exact match: same SHA-256 checksum${G.hash?` (${esc(G.hash.slice(0,12))}…)`:""}`]:D.match==="quick"?["acc","Same size and the same first 1 MB"]:G.sameSize?["acc","Same name and size (content not compared)"]:["warn","Same name only: the sizes differ"];
 el.innerHTML=`<h4>File preview &amp; comparison</h4>
  <div class="dpimg">${shot?`<img alt="" src="/api/fs/thumb?loc=${encodeURIComponent(dupLoc(shot))}" onerror="this.replaceWith(Object.assign(document.createElement('span'),{className:'dpk',innerHTML:this.dataset.f}))" data-f="${esc(svg(k==="file"?"file":k,56))}">`:`<span class="dpk" style="color:${FKCOL[k]||"var(--muted)"}">${svg(k==="file"?"file":k==="sheet"?"sheet":k,56)}</span>`}</div>
  <b class="dpn ell" title="${esc(a.name)}">${esc(a.name)}</b>
  ${b?`<div class="dpcmp">${card(a,"Keep")}<span class="dpsw">${svg("swap",16)}</span>${card(b,G.rm.has(b)?"Remove":"Other copy")}</div>`:card(a,"Keep")}
  <p class="dpm ${same[0]}">${svg(same[0]==="good"?"check":same[0]==="warn"?"warn":"info",14)} ${same[1]}</p>
  ${b?`<button class="btn pri" data-act="dupBoth" title="Every copy side by side in a window of its own, each in its folder and selected">${svg("popout",16)}Open file</button>`:""}
  <p class="xs muted">${G.files.length>2?`${G.files.length} copies in this group: pick another row to compare it.`:""}</p>`}
// "Open file": the file transfer window, the kept copy on the left and the other on the right,
// each pane in that copy's folder with the copy selected. The window reads the request from
// local storage when it opens, and an open window picks it up from the storage event.
ACT.dupBoth=()=>{const c=DUP.cur;if(c)dupCmpAsk(c.G,c.f)};

function dupFoot(){const el=$("#dupfoot");if(!el.isConnected)return;const sh=dupShown();let n=0,sz=0;sh.forEach(G=>G.rm.forEach(f=>{n++;sz+=f.size}));
 el.innerHTML=DUP.busy?`<span class="small"><span class="spin"></span> ${esc(DUP.busy)}</span>`:`<span class="small">Selected: <b>${n.toLocaleString()}</b> duplicate${n===1?"":"s"} marked for removal${n?` (${bytes(sz)} to be freed)`:""}${DUP.kind!=="all"?` <span class="xs muted">in the ${esc((DUPK.find(k=>k[0]===DUP.kind)||[0,""])[1].toLowerCase())} shown</span>`:""}</span>
  <span class="row nowrap" style="gap:8px"><button class="btn danger" data-act="dupRemove" ${n?"":"disabled"}>${svg("trash",16)}Remove ${n.toLocaleString()} selected duplicate${n===1?"":"s"}</button><button class="btn" data-act="dupAll" data-arg="0" ${n?"":"disabled"}>Cancel</button></span>`}
ACT.dupRemove=async()=>{if(DUP.busy)return;const list=[];dupShown().forEach(G=>G.rm.forEach(f=>{if(f!==G.keep)list.push([G,f])}));if(!list.length)return;
 const sz=list.reduce((a,[,f])=>a+f.size,0),groups=new Set(list.map(([G])=>G)).size;
 if(!await confirmDo(`Remove <b>${list.length.toLocaleString()}</b> duplicate${list.length===1?"":"s"} (${bytes(sz)}) from ${groups.toLocaleString()} group${groups===1?"":"s"}? The copy marked Keep in each group stays. This cannot be undone.`,"Remove "+list.length.toLocaleString(),true))return;
 const D=DUP.data;let ok=0,freed=0;const bad=[];
 for(let i=0;i<list.length;i++){const[G,f]=list[i];DUP.busy=`Removing ${i+1} of ${list.length}: ${f.name}`;dupFoot();
  try{await api("/api/fs/op","POST",{op:"delete",loc:dupLoc(f)});ok++;freed+=f.size;G.files.splice(G.files.indexOf(f),1);G.rm.delete(f);G.waste=Math.max(0,G.waste-f.size);D.waste=Math.max(0,(D.waste||0)-f.size)}
  catch(e){bad.push(f.device+" › "+f.folder+f.path+": "+e.message)}}
 DUP.busy=false;D.groups=D.groups.filter(G=>G.files.length>1);if(D!==DUP.data){dupFoot()}else{if(DUP.cur&&!D.groups.includes(DUP.cur.G))DUP.cur=null;
 if(DUP.cur&&!DUP.cur.G.files.includes(DUP.cur.f))DUP.cur.f=DUP.cur.G.files.find(f=>f!==DUP.cur.G.keep)||DUP.cur.G.keep;
 dupDraw()}toast(`${ok.toLocaleString()} duplicate${ok===1?"":"s"} removed, ${bytes(freed)} freed`+(bad.length?`; ${bad.length} not removed`:""),6000);
 if(bad.length)dialog({title:"Some copies were not removed",cancel:"Close",body:`<ul class="small">${bad.slice(0,30).map(x=>`<li>${esc(x)}</li>`).join("")}</ul>${bad.length>30?`<p class="xs muted">and ${bad.length-30} more</p>`:""}`})};

(()=>{const st=document.createElement("style");st.textContent=`
.duptb{flex-wrap:wrap;gap:10px}
.dupglow{animation:dupglow 5s ease}@keyframes dupglow{0%,80%{box-shadow:0 0 0 2px var(--accent),0 0 18px 4px var(--accent)}100%{box-shadow:0 0 0 2px transparent,0 0 18px 4px transparent}}
.dupres{gap:8px}.duphd p{margin:0}.dupnote{margin:0;display:flex;gap:6px;align-items:center}
.duptools{display:flex;flex-wrap:wrap;gap:10px;align-items:center}.duptools>label{margin-left:auto}
.dupseg{display:inline-flex;border:1px solid var(--line);border-radius:8px;overflow:hidden;flex-wrap:wrap}
.dupseg button{background:transparent;border:0;border-right:1px solid var(--line);padding:5px 11px;font-size:13px;color:inherit;cursor:pointer}.dupseg button:last-child{border-right:0}
.dupseg button.on{background:color-mix(in srgb,var(--accent) 22%,transparent);color:var(--text)}.dupseg button .xs{opacity:.7}
.dupmain{display:grid;grid-template-columns:minmax(0,1fr) 300px;gap:12px;align-items:start}
@media(max-width:900px){.dupmain{grid-template-columns:1fr}.duppv{position:static!important}}
.duplist{display:flex;flex-direction:column;gap:6px;max-height:calc(100vh - 300px);min-height:240px;overflow:auto;padding-right:4px}
.dupg{border:1px solid var(--line);border-radius:8px;overflow:hidden;flex:none;background:var(--raised,transparent)}
.dupg.cur{border-color:var(--accent);box-shadow:0 0 0 1px color-mix(in srgb,var(--accent) 40%,transparent)}
.dgh{display:flex;align-items:center;gap:6px;padding:6px 10px;cursor:pointer;user-select:none;min-width:0}.dgh:hover{background:color-mix(in srgb,var(--text) 5%,transparent)}
.dgc{display:flex;color:var(--muted)}.dgk{margin-left:auto;padding-left:8px}
.dr{display:grid;grid-template-columns:22px 64px minmax(0,1fr) auto 72px 92px 28px;align-items:center;gap:6px;padding:3px 10px;font-size:13px;border-top:1px solid color-mix(in srgb,var(--line) 70%,transparent);cursor:pointer}
.dr.keep{background:color-mix(in srgb,var(--good) 14%,transparent)}.dr.keep .drl{color:var(--good);font-weight:600}
.dr.rm{background:color-mix(in srgb,var(--crit) 13%,transparent)}.dr.rm .drl{color:var(--crit);font-weight:600}
.dr.leave .drl{color:var(--muted)}.dr.sel{outline:1px solid var(--accent);outline-offset:-1px}
.dr:hover{filter:brightness(1.08)}
.drk{width:18px;height:18px;border-radius:50%;border:2px solid var(--muted);background:transparent;padding:0;display:grid;place-items:center;cursor:pointer}
.drk i{width:8px;height:8px;border-radius:50%}.dr.keep .drk{border-color:var(--good)}.dr.keep .drk i{background:var(--good)}
.drl{display:flex;gap:5px;align-items:center;white-space:nowrap}.drl input{margin:0}
.drp{min-width:0}.drb{display:flex;gap:4px}.drs,.drd{text-align:right;color:var(--muted);white-space:nowrap;font-variant-numeric:tabular-nums}
.dorig{font-size:11px;border:1px solid var(--good);color:var(--good);border-radius:4px;padding:0 5px}
.duppv{position:sticky;top:0;border:1px solid var(--line);border-radius:8px;padding:12px;display:flex;flex-direction:column;gap:10px;min-width:0}
.duppv h4{margin:0;font-size:14px}
.dpimg{display:grid;place-items:center;height:170px;border-radius:8px;background:color-mix(in srgb,var(--text) 6%,transparent);overflow:hidden}
.dpimg img{max-width:92%;max-height:150px;border:5px solid #fff;box-shadow:0 2px 8px #0006;border-radius:2px}.dpk{display:flex}
.dpn{font-size:15px}.dpcmp{display:grid;grid-template-columns:minmax(0,1fr) 18px minmax(0,1fr);gap:4px;align-items:center}.dpsw{color:var(--muted);display:flex}
.dpc{border:1px solid var(--line);border-radius:6px;padding:6px 8px;font-size:12px;min-width:0;align-self:stretch}
.dpc dl{margin:4px 0 0}.dpc dt{color:var(--muted);font-size:11px}.dpc dd{margin:0 0 4px;overflow-wrap:anywhere}.dpp{font-size:11px}
.dpm{margin:0;display:flex;gap:6px;align-items:center;font-size:12px;border:1px solid currentColor;border-radius:6px;padding:6px 8px;background:color-mix(in srgb,currentColor 10%,transparent)}
.dupfoot{display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap;border-top:1px solid var(--line);padding-top:10px}
@media(max-width:700px){.dr{grid-template-columns:22px 60px minmax(0,1fr) 28px}.dr .drb,.dr .drs,.dr .drd{display:none}}`;document.head.appendChild(st)})();

// 0.9.4: every copy of one duplicate set side by side, in a window of its own ("#/pop/dupes").
// One column per copy, each open at the folder that holds it with the copy selected; with more
// copies than fit, the columns scroll sideways. Only Duplicate files opens it: the file transfer
// window keeps its two panes. The set travels through local storage; an open window redraws
// when a new set arrives (storage event).
const DC={d:null,cols:[],z:72};
function dupCmpAsk(G,focus){const D=DUP.data;if(!G||!D)return;
 const d={t:Date.now(),name:D.match==="name"?G.key:G.files[0].name,match:D.match,hash:G.hash||"",same:!!G.sameSize||D.match!=="name",focus:Math.max(0,G.files.indexOf(focus)),
  copies:G.files.map(f=>({node:f.node,device:f.device,folder:f.folder,path:f.path,name:f.name,size:f.size,mod:f.mod||0,online:!!f.online,role:G.keep===f?"keep":G.rm.has(f)?"remove":"leave"}))};
 if(IN_DSM){const a=G.keep,b=focus&&focus!==a?focus:G.files.find(f=>f!==a);xfFocusAsk([a,b].filter(Boolean).map(f=>({loc:dupDir(f),name:f.name})));return}
 try{localStorage.setItem("at_dupes_cmp",JSON.stringify(d))}catch(e){toast(e.message);return}
 ACT.popOut("dupes")}
VIEWS.dupes=V=>{if(!POP){go("tools/cluster/dupes");return}
 document.body.classList.add("mediapop","xferpop");
 if(!DC.ev){DC.ev=1;window.addEventListener("storage",e=>{if(e.key==="at_dupes_cmp"&&e.newValue){route();try{window.focus()}catch(err){}}})}
 let d=null;try{d=JSON.parse(localStorage.getItem("at_dupes_cmp")||"null")}catch(e){}
 if(!d||!Array.isArray(d.copies)||!d.copies.length){V.innerHTML=`<div class="xw"><p class="empty" style="padding:24px">Open a set from Duplicate files to see its copies here.</p></div>`;return}
 DC.d=d;popShell();
 DC.cols=d.copies.map(c=>{const cut=c.path.lastIndexOf("/");const home=`n/${c.node}/${c.folder}${cut>0?c.path.slice(0,cut):""}`;return {c,home,loc:home,ents:[],sel:c.name,err:"",loading:true,cached:false}});
 const how=d.match==="exact"?"same SHA-256 checksum":d.match==="quick"?"same size and first 1 MB":d.same?"same name and size":"same name only, sizes differ";
 V.innerHTML=`<div class="xw dcw" id="dcw" style="--z:${DC.z}px">
  <div class="xtop"><button class="xb" data-dc="prev" title="Scroll to the copies on the left" aria-label="Previous copies">${svg("back",16)}</button><button class="xb" data-dc="next" title="Scroll to the copies on the right" aria-label="Next copies">${svg("fwd",16)}</button>
   <span class="dct ell"><b>${d.copies.length} copies of ${esc(d.name)}</b> <span class="xs dcm">${esc(how)}</span></span></div>
  <div class="dcols" id="dcols">${DC.cols.map((C,i)=>`<section class="xpane dcol${i===d.focus?" act":""}" id="dc${i}" data-c="${i}"></section>`).join("")}</div>
  <div class="xstat"><span>${d.copies.length>2?"Scroll sideways (the arrows, Shift + mouse wheel or the scroll bar) to see every copy.":"Each column is the folder that holds one copy, with the copy selected."} Double-click a file to open it; right-click for more. Click a folder to copy its path.</span></div></div>`;
 DC.cols.forEach((C,i)=>dcLoad(i));
 const W=$("#dcols");
 // after 0.9.9: no browsing here (each column stays at its copy's folder). A folder only copies
 // its path; a file opens on double-click (in Action Tunnel when it has a viewer, else on its PC)
 // and right-click offers every way to open it.
 $("#dcw").addEventListener("click",e=>{const b=e.target.closest("[data-dc]");if(b){const k=b.dataset.dc;
   if(k==="prev"||k==="next"){const w=(W.querySelector(".dcol")||{}).offsetWidth||360;W.scrollBy({left:(k==="next"?1:-1)*w,behavior:"smooth"})}else if(k==="copy")dcCopyPath(+b.dataset.i,"");return}
  const t=e.target.closest(".xt");if(!t)return;const i=+t.closest(".dcol").dataset.c;if(t.dataset.dir){dcCopyPath(i,t.dataset.n);return}DC.cols[i].sel=t.dataset.n;dcSel(i)});
 W.addEventListener("dblclick",e=>{const t=e.target.closest(".xt");if(!t||t.dataset.dir)return;const i=+t.closest(".dcol").dataset.c;dcOpen(i,t.dataset.n)});
 W.addEventListener("contextmenu",e=>{const t=e.target.closest(".xt"),col=e.target.closest(".dcol");if(!col)return;e.preventDefault();const i=+col.dataset.c;
  if(!t){xfMenu(e,[{icon:"copy",label:"Copy folder path",fn:()=>dcCopyPath(i,"")}]);return}
  if(t.dataset.dir){xfMenu(e,[{icon:"copy",label:"Copy folder path",fn:()=>dcCopyPath(i,t.dataset.n)}]);return}
  DC.cols[i].sel=t.dataset.n;dcSel(i);xfMenu(e,dcFileMenu(i,t.dataset.n))});
 setTimeout(()=>{const f=$("#dc"+d.focus);if(f.isConnected&&d.focus>0)W.scrollTo({left:f.offsetLeft-W.offsetLeft-8})},50)};
function dcSel(i){const C=DC.cols[i];$$(`#dc${i} .xt`).forEach(x=>x.classList.toggle("sel",x.dataset.n===C.sel))}
// the path to copy: the real folder on the device when this account may see it, else Share/sub
function dcPath(i,name){const C=DC.cols[i],n=nodeById(C.c.node)||{},sep=n.os==="windows"?"\\":"/";
 if(C.abs)return name?C.abs.replace(/[\\/]+$/,"")+sep+name:C.abs;
 return C.loc.split("/").slice(2).concat(name?[name]:[]).join(sep)}
function dcCopyPath(i,name){const p=dcPath(i,name);copyText(p);toast(`Copied ${p}${DC.cols[i].abs?"":" (on "+DC.cols[i].c.device+")"}`,3500)}
function dcFileMenu(i,name){const C=DC.cols[i],loc=joinLoc(C.loc,name),k=fkind(name),A=(icon,label,fn)=>({icon,label,fn}),pc=openablePC(C.loc),me=S.me&&C.c.node===S.me.node,media=k==="video"||k==="audio";
 return [poppable(name)&&A(media?"play":"popout",(media?"Play":"Open")+" in Action Tunnel",()=>dcOpenApp(i,name)),
  pc&&A("pc",me?"Open on this PC":"Open on "+pc.name,()=>api("/api/fs/open","POST",{loc}).then(()=>toast("Opened on "+pc.name))),
  WV&&media&&A("play","Open in an app on this PC…",()=>wtOpenWith(loc,name)),
  canWatch(loc,name)&&A("userplus","Watch Together",()=>wtCreate(loc)),
  canAny("files.download")&&A("down","Download",()=>{const l=document.createElement("a");l.href=fsReadUrl(loc);l.download=name;document.body.appendChild(l);l.click();l.remove()}),null,
  A("copy","Copy file path",()=>dcCopyPath(i,name))]}
function dcOpenApp(i,name){const C=DC.cols[i];if(IN_DSM){dsmOpen({loc:C.loc,ents:C.ents},name);return}
 const names=C.ents.filter(x=>!x.dir&&poppable(x.name)).map(x=>x.name),id=Math.random().toString(36).slice(2,12);
 try{localStorage.setItem("at_media_"+id,JSON.stringify({loc:C.loc,names,k:Math.max(0,names.indexOf(name)),sizes:Object.fromEntries(C.ents.filter(x=>names.includes(x.name)).map(x=>[x.name,x.size]))}))}catch(err){return}
 ACT.popOut("media/"+id)}
// double-click: the app's own viewer when the file has one, else open it on its PC, else say how
function dcOpen(i,name){const C=DC.cols[i];if(C.cached){toast("The device is asleep; open its files once it is awake");return}
 if(poppable(name)){dcOpenApp(i,name);return}const pc=openablePC(C.loc);
 if(pc){api("/api/fs/open","POST",{loc:joinLoc(C.loc,name)}).then(()=>toast("Opened on "+pc.name)).catch(e=>toast(e.message,6000));return}
 toast("This kind of file has no viewer in Action Tunnel. Right-click it to download it.",5000)}
async function dcLoad(i){const C=DC.cols[i],loc=C.loc;C.loading=true;C.err="";dcDraw(i);
 try{const r=await api("/api/fs/list?loc="+encodeURIComponent(loc));if(C.loc!==loc)return;
  C.ents=r.entries.filter(sysFilter(locNas(loc))).sort((a,b)=>(b.dir-a.dir)||a.name.localeCompare(b.name,undefined,{numeric:true,sensitivity:"base"}));C.cached=!!r.cached;C.abs=r.abs||"";C.vthumbs=!!r.vthumbs}
 catch(e){if(C.loc!==loc)return;C.ents=[];C.err=e.message}
 C.loading=false;dcDraw(i);
 if(loc===C.home){const t=[...document.querySelectorAll(`#dc${i} .xt`)].find(x=>x.dataset.n===C.c.name);if(t){t.scrollIntoView({block:"center",inline:"nearest"});t.classList.add("xflash");setTimeout(()=>t.classList.remove("xflash"),2400)}}}
function dcDraw(i){const C=DC.cols[i],el=$("#dc"+i);if(!el.isConnected)return;const c=C.c,z=DC.z,P={loc:C.loc,cached:C.cached,vthumbs:C.vthumbs},atHome=C.loc===C.home;
 const role={keep:["Keep","dck"],remove:["Remove","dcr"],leave:["Copy",""]}[c.role]||["Copy",""];
 const p=C.loc.split("/"),crumbs=p.slice(2).map((x,k)=>`${k?`<span class="xcs">${svg("fwd",12)}</span>`:""}<span class="xcrumb dccr">${esc(x)}</span>`);
 el.innerHTML=`<div class="xph"><span class="xrole ${role[1]}">${role[0]}</span><span class="dcdev" title="${esc(c.device)}">${svg(devIcon(nodeById(c.node)||{}),14)} ${esc(c.device)}</span><div class="xcrumbs" title="Right-click the folder to copy its path">${crumbs.join("")}</div>
  <button class="xb sm" data-dc="copy" data-i="${i}" title="Copy this folder's path" aria-label="Copy folder path">${svg("copy",14)}</button></div>
  <div class="dcinfo"><span>${bytes(c.size)}</span>${c.mod?`<span>${esc(when(c.mod))}</span>`:""}${c.online?"":'<span class="dcw8">asleep</span>'}<span class="ell" title="${esc(c.device+" › "+c.folder+c.path)}">${esc(c.folder+c.path)}</span></div>
  ${C.cached?`<div class="xnote">The device is asleep: its saved file index is shown.</div>`:""}
  <div class="xbody">${C.loading?loadingLine(C.loc):C.err?`<p class="empty">${esc(C.err)}</p>`:!C.ents.length?'<p class="empty">This folder is empty.</p>':C.ents.map(e=>{const sel=C.sel===e.name,me=atHome&&e.name===c.name,sz=e.dir?"":bytes(e.size);
   return `<div class="xtile xt${sel?" sel":""}${me?" dcme":""}" data-n="${esc(e.name)}" ${e.dir?'data-dir="1"':""} title="${esc(e.name)}${sz?" · "+sz:""}"><span class="xic" style="height:${z}px" data-f="${e.dir?"":esc(xfPage(z,e))}">${xfIcon(P,e,z)}</span><span class="xnm">${esc(e.name)}</span>${me?`<span class="xsub">${esc(role[0]==="Copy"?"This copy":role[0])}</span>`:""}</div>`}).join("")}</div>`;
 xfThumbQueue(el)}
(()=>{const st=document.createElement("style");st.textContent=`
.dcw .xtop{gap:6px}.dct{flex:1;min-width:0;font-size:14px}.dcm{color:var(--xmuted);margin-left:8px}
.dcols{display:flex;gap:1px;background:var(--xline);overflow-x:auto;overflow-y:hidden;min-height:0;scroll-snap-type:x proximity;border-top:1px solid var(--xline);border-bottom:1px solid var(--xline)}
.dcol{flex:1 0 380px;max-width:100%;scroll-snap-align:start}.dcol.act::after{border-top-color:var(--accent)}
.dcol .xph{flex-wrap:nowrap}.dcdev{display:inline-flex;gap:4px;align-items:center;font-weight:600;white-space:nowrap;flex:none;max-width:40%;overflow:hidden;text-overflow:ellipsis}
.dcw .dcol .xrole.dck{color:var(--good);border-color:var(--good)}.dcw .dcol .xrole.dcr{color:var(--crit);border-color:var(--crit)}
.dcinfo{display:flex;gap:10px;padding:5px 12px;font-size:12px;color:var(--xmuted);border-bottom:1px solid var(--xline);min-width:0;white-space:nowrap}.dcw8{color:#f3c66b}
.dcol .xbody{grid-template-columns:repeat(auto-fill,minmax(calc(var(--z) + 36px),1fr))}
.xt.dcme .xsub{color:var(--accent);font-weight:600}
.dcw .xstat{display:flex;align-items:center;padding:6px 12px;font-size:12px;color:var(--xmuted)}`;document.head.appendChild(st)})();
