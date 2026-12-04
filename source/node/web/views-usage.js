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
async function usageOpen(src,roots){const U={src,stack:[],data:null,roots};
 dialog({title:"Disk usage",wide:true,cancel:"Close",body:`<div id="ush"></div><div id="usb"><p class="small"><span class="spin"></span> Measuring…</p></div>`,
  init:d=>{U.d=d;usageLoad(U,false);d.addEventListener("click",e=>{const b=e.target.closest("[data-ucd]");if(b){e.preventDefault();usageGo(U,+b.dataset.ucd)}
   const t=e.target.closest("[data-uit]");if(t){e.preventDefault();const it=U.data.items[+t.dataset.uit];if(!it)return;it.dir?usageInto(U,it.name):usageProps(U,it)}
   const r=e.target.closest("[data-ufresh]");if(r){e.preventDefault();usageLoad(U,true)}
   const m=e.target.closest("[data-umenu]");if(m){e.preventDefault();usageMenuAct(U,m.dataset.umenu,+m.dataset.i)}
   if(!e.target.closest(".umenu"))usageMenuClose(U)});
   d.addEventListener("change",e=>{const s=e.target.closest("[data-uroot]");if(s){U.src={kind:"fs",loc:s.value};U.stack=[];usageLoad(U,false)}});
   d.addEventListener("contextmenu",e=>{const t=e.target.closest("[data-uit]");if(!t)return;e.preventDefault();usageMenu(U,+t.dataset.uit,e.clientX,e.clientY)});
   // a phone: long press stands in for right-click
   let lp=0;d.addEventListener("touchstart",e=>{const t=e.target.closest("[data-uit]");if(!t)return;const x=e.touches[0];lp=setTimeout(()=>{lp=-1;usageMenu(U,+t.dataset.uit,x.clientX,x.clientY)},550)},{passive:true});
   d.addEventListener("touchend",e=>{if(lp===-1){e.preventDefault()}clearTimeout(lp);lp=0});d.addEventListener("touchmove",()=>{clearTimeout(lp)},{passive:true})}})}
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
  ${D.virtual?'<div class="banner warn small">This folder belongs to the system kernel (like /proc or /sys). Its files are not stored on a disk and report made-up sizes, so they are not counted.</div>':""}<p class="xs muted">${D.files.toLocaleString()} files in ${D.dirs.toLocaleString()} folders · measured in ${(D.tookMs/1000).toFixed(1)} s${D.partial?' · <span class="warn">stopped early: the sizes are at least this much</span>':""}. Click a folder to go into it; right-click (long press) for properties or to delete.</p>
  <div id="utm" class="utm" role="list" aria-label="Items by size"></div>`;
 const box=b.querySelector("#utm"),W=box.clientWidth||860,H=Math.max(260,Math.min(520,Math.round(W*0.5)));box.style.height=H+"px";
 const pos=items.map((it,i)=>({it,i,v:it.size})).filter(x=>x.v>0).slice(0,200),sum=pos.reduce((a,x)=>a+x.v,0);
 if(!sum){box.innerHTML='<p class="empty">Nothing here takes any space.</p>';return}
 const rects=squarify(pos.map(x=>Object.assign(x,{v:x.v*W*H/sum})),0,0,W,H);
 box.innerHTML=rects.map(r=>{const k=ukind(r.it),big=r.w>64&&r.h>30;return `<button type="button" class="ut ${r.it.dir?"d":""}" role="listitem" data-uit="${r.i}" title="${esc(r.it.name)} · ${mb(r.it.size)}${r.it.dir?" · "+r.it.files.toLocaleString()+" files":""}" style="left:${r.x}px;top:${r.y}px;width:${r.w}px;height:${r.h}px;--uc:${r.i<7&&r.it.size>0?PIE[r.i%PIE.length]:UCOL[k]}">${big?`<span class="utn">${r.it.dir?svg("folder",12):""}${esc(r.it.name)}</span><span class="uts">${mb(r.it.size)}</span>`:""}</button>`}).join("")}
function usageMenu(U,i,x,y){usageMenuClose(U);const it=U.data.items[i];if(!it)return;const m=document.createElement("div");m.className="umenu";
 const del=U.src.kind==="fs"?can("files.write",U.src.loc.split("/")[1]):S.me.master;
 m.innerHTML=`${it.dir?`<button type="button" data-umenu="open" data-i="${i}">${svg("folder",14)}Open</button>`:""}<button type="button" data-umenu="props" data-i="${i}">${svg("info",14)}Properties</button>${del?`<button type="button" data-umenu="del" data-i="${i}" class="crit">${svg("trash",14)}Delete…</button>`:""}`;
 U.d.appendChild(m);const r=U.d.getBoundingClientRect();m.style.left=Math.min(x-r.left,r.width-190)+"px";m.style.top=Math.min(y-r.top,r.height-130)+"px";U.menu=m}
function usageMenuClose(U){if(U.menu){U.menu.remove();U.menu=null}}
function usageMenuAct(U,a,i){usageMenuClose(U);const it=U.data.items[i];if(!it)return;if(a==="open")usageInto(U,it.name);else if(a==="props")usageProps(U,it);else usageDelete(U,it)}
function usageFull(U,it){return U.src.kind==="fs"?usagePath(U)+"/"+it.name:usagePath(U).replace(/[\\/]+$/,"")+U.sep+it.name}
// properties and delete open on top of the usage window, which stays as it is
function usageProps(U,it){const pct=U.data.total?100*it.size/U.data.total:0;
 popover(U,`<h3 style="margin-bottom:8px">${svg(it.dir?"folder":"file",18)} ${esc(it.name)}</h3><dl class="kv"><dt>Type</dt><dd>${it.dir?"Folder":"File ("+ukind(it)+")"}</dd><dt>Where</dt><dd class="mono" style="word-break:break-all">${esc(U.src.kind==="fs"?usageTitle(U):usagePath(U))}</dd>
  <dt>Size</dt><dd>${mbLong(it.size)} · ${it.size.toLocaleString()} bytes</dd>${it.dir?`<dt>Contains</dt><dd>${it.files.toLocaleString()} files</dd>`:""}<dt>Share of this folder</dt><dd>${pct.toFixed(1)}%</dd><dt>Modified</dt><dd>${it.mod?when(it.mod):"–"}</dd>${it.err?`<dt>Note</dt><dd class="warn">${esc(it.err)}</dd>`:""}</dl>`,[["Close",null]])}
async function usageDelete(U,it){const ok=await popover(U,`<h3 style="margin-bottom:8px">Delete ${esc(it.name)}?</h3><p class="small">${it.dir?`The folder and everything in it (${it.files.toLocaleString()} files, ${mb(it.size)})`:`This file (${mb(it.size)})`} will be deleted on ${esc(U.src.kind==="fs"?locLabel(U.src.loc.split("/").slice(0,3).join("/")):nodeName(U.src.node))}. This cannot be undone.</p>
  <label class="chk"><input type="checkbox" id="udelok"><span>Yes, delete it</span></label>`,[["Cancel",null],["Delete",true,"danger"]],d=>d.querySelector("#udelok").checked||(toast("Tick “Yes, delete it” first"),false));
 if(!ok)return;try{if(U.src.kind==="fs")await api("/api/fs/op","POST",{op:"delete",loc:usageFull(U,it)});else await api("/api/disk/delete","POST",{path:usageFull(U,it)},U.src.node);toast(it.name+" deleted");usageLoad(U,true)}catch(e){toast(e.message,6000)}}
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
  ${l.length?`<div class="col" style="gap:6px;margin-top:10px">${l.map(([k,lab,on])=>`<button class="btn" type="button" data-act="usageTool" data-arg="${esc(k)}" ${on?"":'disabled title="Asleep or offline"'} style="justify-content:space-between"><span class="row nowrap" style="gap:6px">${svg("folder",16)}${esc(lab)}</span><span class="small muted">${on?"Measure":"asleep"}</span></button>`).join("")}</div>`:'<p class="empty">No folders are published.</p>'}</section>`}
ACT.usageTool=async a=>{let l=[];try{l=(await usageRoots()).filter(x=>x[2]).map(x=>[x[0],x[1]])}catch(e){}usageOpen({kind:"fs",loc:a},l)};
ACT.usageDisk=(a,b)=>usageOpen({kind:"disk",node:b.dataset.node||S.node,path:a});
