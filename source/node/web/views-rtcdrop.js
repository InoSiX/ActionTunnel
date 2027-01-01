// Drag and drop on the remote screen (node/rtcdrop.go).
// In: drop files on the picture, choose Cancel, Move or Copy at the pointer, then a save dialog
// opens on the PC. Out: files dropped on the target on the PC are offered here to save.
const RTCDROP_CHUNK=4<<20;
function rtcDropSize(n){return n<1024?n+" B":n<1048576?Math.ceil(n/1024)+" KB":n<1073741824?(n/1048576).toFixed(1)+" MB":(n/1073741824).toFixed(1)+" GB"}
// the app's colours, for the dialog on the PC to look like this window
function rtcDropThemeNow(){const cs=getComputedStyle(document.documentElement),t={scheme:document.documentElement.classList.contains("light")?"light":"dark"};
 for(const k of ["bg","surface","raised","line","text","muted","accent","on"])t[k]=cs.getPropertyValue("--"+k).trim();return t}
function rtcDropStyle(){if(document.getElementById("rtcdropcss"))return;const s=document.createElement("style");s.id="rtcdropcss";
 s.textContent=`.rtcdd{position:absolute;inset:0;z-index:5}.rtcdd.hint{pointer-events:none;border:2px dashed var(--accent);background:color-mix(in srgb,var(--accent) 12%,transparent);display:flex;align-items:flex-start;justify-content:center;padding:14px}
.rtcdd.hint span,.rtcddcard{background:var(--surface);color:var(--text);border:1px solid var(--line);border-radius:12px;box-shadow:0 10px 30px rgba(0,0,0,.45)}.rtcdd.hint span{padding:6px 12px;font-size:12px}
.rtcddpop{position:absolute;padding:8px;display:flex;flex-direction:column;gap:8px;max-width:320px}.rtcddpop b{font-size:12px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.rtcddcard .row{gap:6px;justify-content:flex-end;flex-wrap:nowrap}
.rtcddstack{position:absolute;right:12px;bottom:64px;z-index:6;display:flex;flex-direction:column;gap:8px;width:min(340px,calc(100% - 24px))}.rtcddstack .rtcddcard{padding:10px 12px;display:flex;flex-direction:column;gap:8px}
.rtcddbar{height:5px;border-radius:3px;background:var(--line);overflow:hidden}.rtcddbar i{display:block;height:100%;width:0;background:var(--accent)}
.rtcddcard .xs{overflow-wrap:anywhere}`;
 document.head.appendChild(s)}

// the filing scientist above a card's bar: call the result with the bytes moved so far
function rtcDropScene(before,key,total){const t0=Date.now(),box=document.createElement("div");before.before(box);
 const draw=(got,done)=>{const bps=got/Math.max(1,(Date.now()-t0)/1000);
  if(!box.firstChild)box.innerHTML=xsHTML(key,got/(total||1),bps,total,done?"done":"run");else xsSet(key,got/(total||1),bps,total,done?"done":"run")};
 draw(0);draw.remove=()=>box.remove();return draw}
// ctx: {w: the screen window, R, n: the PC, monitor(): the screen shown}
// "12 MB of 40 MB · 5.1 MB/s · 6 s left", over the last few seconds
function rtcDropMeter(total){let pts=[[Date.now(),0]];
 return done=>{const now=Date.now();pts.push([now,done]);while(pts.length>2&&now-pts[0][0]>3000)pts.shift();
  const dt=(now-pts[0][0])/1000,v=dt>0.3?(done-pts[0][1])/dt:0;let left=v>0?Math.ceil((total-done)/v):0;
  left=left>=3600?Math.floor(left/3600)+" h "+Math.floor(left%3600/60)+" min":left>=60?Math.floor(left/60)+" min "+left%60+" s":left+" s";
  return `${rtcDropSize(done)} of ${rtcDropSize(total)}`+(v>0?` · ${rtcDropSize(v)}/s${done<total?` · ${left} left`:""}`:"")}}
// one piece of a file the Windows app writes itself; answers with the name it was given
function rtcDropNative(rel,first,bytes){return new Promise((ok,no)=>{const id=String(++WVCLIP.n);let s="";for(let i=0;i<bytes.length;i+=32768)s+=String.fromCharCode.apply(null,bytes.subarray(i,i+32768));
 const on=e=>{const d=e.data;if(!d||d.dropwrote!==id)return;clearTimeout(t);WV.removeEventListener("message",on);d.error?no(new Error(d.error)):ok(d.rel)},t=setTimeout(()=>{WV.removeEventListener("message",on);no(new Error("the app did not answer"))},30000);
 WV.addEventListener("message",on);WV.postMessage("win:dropwrite:"+JSON.stringify({id,rel,first,data:btoa(s)}))})}
function rtcDropSetup(ctx){const {w,R,n}=ctx,stage=w.querySelector(".rtcb");if(!stage)return null;rtcDropStyle();
 const stack=document.createElement("div");stack.className="rtcddstack";stage.appendChild(stack);
 let hint=null,pop=null,depth=0,gone=false;const live=new Set();
 const node=()=>S.me&&n.id!==S.me.node?{"X-AT-Node":n.id}:{};
 const isFiles=e=>e.dataTransfer&&[...e.dataTransfer.types].includes("Files");
 const unhint=()=>{depth=0;if(hint){hint.remove();hint=null}};
 const card=(html)=>{const c=document.createElement("div");c.className="rtcddcard";c.innerHTML=html;c.addEventListener("pointerdown",e=>e.stopPropagation());stack.appendChild(c);return c};
 const closePop=()=>{if(!pop)return;const p=pop;pop=null;p.el.remove();removeEventListener("keydown",p.key,true);removeEventListener("pointerdown",p.out,true)};

 w.addEventListener("dragenter",e=>{if(!isFiles(e))return;e.preventDefault();depth++;if(!hint&&R.up){hint=document.createElement("div");hint.className="rtcdd hint";hint.innerHTML=`<span>Drop to put on ${esc(n.name)}</span>`;stage.appendChild(hint)}});
 w.addEventListener("dragover",e=>{if(!isFiles(e))return;e.preventDefault();e.dataTransfer.dropEffect=R.up&&stage.contains(e.target)?"copy":"none"});
 w.addEventListener("dragleave",e=>{if(isFiles(e)&&--depth<=0)unhint()});
 w.addEventListener("drop",e=>{if(!isFiles(e))return;e.preventDefault();e.stopPropagation();unhint();if(!R.up||!R.id||!stage.contains(e.target))return;
  // the entries must be read now, while the drop is being handled
  const items=[...(e.dataTransfer.items||[])].filter(x=>x.kind==="file"),list=items.map(x=>{const en=x.webkitGetAsEntry&&x.webkitGetAsEntry();return en?{e:en}:{f:x.getAsFile()}}).filter(x=>x.e||x.f),files=[...e.dataTransfer.files];
  if(!list.length)files.forEach(f=>list.push({f}));if(list.length)ask(e.clientX,e.clientY,list,files)});

 async function ask(x,y,list,files){closePop();
  const paths=WV&&files.length?await wvFilePaths(files):null,canMove=!!paths&&paths.length===list.length;if(gone)return;
  const what=list.length>1?list.length+" items":(list[0].f||list[0].e).name;
  const el=document.createElement("div");el.className="rtcdd";el.innerHTML=`<div class="rtcddcard rtcddpop" role="dialog" aria-label="Move or copy"><b title="${esc(what)}">${esc(what)}</b><div class="row"><button class="btn sm ghost" data-dd="x">Cancel</button><button class="btn sm" data-dd="move" ${canMove?'title="The originals go to the Recycle Bin once everything has arrived"':'disabled title="Only the Windows app can remove the originals; use Copy"'}>Move</button><button class="btn sm pri" data-dd="copy">Copy</button></div></div>`;
  stage.appendChild(el);const c=el.firstChild,r=stage.getBoundingClientRect();
  c.style.left=Math.max(4,Math.min(x-r.left,r.width-c.offsetWidth-4))+"px";c.style.top=Math.max(4,Math.min(y-r.top,r.height-c.offsetHeight-4))+"px";
  // anywhere else cancels; the click does not reach the PC
  el.addEventListener("pointerdown",e=>{e.stopPropagation();if(!c.contains(e.target)){e.preventDefault();closePop()}});
  for(const ev of ["pointerup","pointermove","contextmenu","wheel"])el.addEventListener(ev,e=>{e.stopPropagation();if(ev==="contextmenu"){e.preventDefault();closePop()}});
  const key=e=>{e.stopPropagation();if(e.key==="Escape"){e.preventDefault();closePop()}},out=e=>{if(!el.contains(e.target))closePop()};
  addEventListener("keydown",key,true);addEventListener("pointerdown",out,true);pop={el,key,out};
  c.querySelectorAll("[data-dd]").forEach(b=>b.onclick=()=>{const m=b.dataset.dd;closePop();if(m!=="x")send(list,m,m==="move"?paths:null)})}

 async function send(list,mode,paths){const out={files:[],dirs:[]};for(const x of list){if(x.f)out.files.push({f:x.f,rel:x.f.name});else await xfWalk(x.e,"",out)}
  const all=out.dirs.map(rel=>({rel,size:0,dir:true})).concat(out.files.map(x=>({rel:x.rel,size:x.f.size})));
  if(!all.length){toast("Those files could not be read",6000);return}
  const sid=R.id,c=card(`<div class="small"><b>Choose a folder on ${esc(n.name)}</b></div><div class="xs muted">A save window is open on its screen.</div><div class="rtcddbar"><i></i></div><div class="row"><button class="btn sm ghost">Cancel</button></div>`);
  const job={stop:false,abort:new AbortController()};live.add(job);c.querySelector("button").onclick=()=>{job.stop=true;job.abort.abort()};
  let drop="",ok=false;
  try{drop=(await api("/api/rtc/drop","POST",{id:sid,mode,monitor:ctx.monitor(),theme:rtcDropThemeNow(),files:all},n.id)).drop;
   const q="id="+encodeURIComponent(sid)+"&drop="+drop;let st;
   for(;;){if(job.stop||gone)return;st=await api("/api/rtc/drop?"+q,"GET",undefined,n.id);if(st.state!=="asking")break;await new Promise(r=>setTimeout(r,700))}
   if(st.state!=="ready"){if(st.error)toast(st.error,8000);return}
   const total=out.files.reduce((a,x)=>a+x.f.size,0)||1,bar=c.querySelector("i");let done=0;
   const meter=rtcDropMeter(total),rate=document.createElement("div");rate.className="xs muted";bar.parentNode.after(rate);
   // the filing scientist; its speed is measured from what has been sent so far
   const scene=rtcDropScene(bar.parentNode,"rtc:"+drop,total);
   c.querySelector("b").textContent=(mode==="move"?"Moving to ":"Copying to ")+st.folder;
   for(let k=0;k<out.files.length;k++){const f=out.files[k].f,i=out.dirs.length+k;let off=0;c.querySelector(".muted").textContent=`${out.files[k].rel} · ${k+1} of ${out.files.length}`;
    do{if(job.stop||gone)return;const blob=f.slice(off,off+RTCDROP_CHUNK);
     const r=await fetch(`/api/rtc/drop/file?${q}&i=${i}&off=${off}`,{method:"PUT",headers:Object.assign({"X-AT":"1"},node()),body:blob,credentials:"same-origin",signal:job.abort.signal});
     if(!r.ok){const j=await r.json().catch(()=>({}));throw new Error(j.error||"Sending failed ("+r.status+")")}
     off+=blob.size;done+=blob.size;bar.style.width=(100*done/total)+"%";rate.textContent=meter(done);scene(done)}while(off<f.size)}
   ok=true;scene(total,true);
   if(mode==="move"&&paths&&!out.missed){WV.postMessage("win:recycle:"+JSON.stringify(paths));toast("Moved to "+st.folder+"; the originals are in the Recycle Bin",6000)}
   else toast(out.missed?"Copied, but some files could not be read"+(mode==="move"?", so the originals were left where they are":""):"Copied to "+st.folder,6000)}
  catch(e){if(!job.stop)toast(e.message,8000)}
  finally{live.delete(job);if(ok)setTimeout(()=>c.remove(),3000);else c.remove();if(drop)api("/api/rtc/drop/end","POST",{id:sid,drop,ok},n.id).catch(()=>{})}}

 // ---------- files offered by the PC ----------
 async function offered(o){const sid=R.id,q="id="+encodeURIComponent(sid)+"&drop="+o.drop;let files=o.files;
  if(!files)try{files=(await api("/api/rtc/drop/list?"+q,"GET",undefined,n.id)).files}catch(e){toast(e.message,6000);return}
  const real=files.map((f,i)=>Object.assign({i},f)),plain=real.filter(f=>!f.dir),total=plain.reduce((a,f)=>a+f.size,0),tops=[...new Set(files.map(f=>f.rel.split("/")[0]))];
  const what=tops.length===1?tops[0]:tops.length+" items";
  const c=card(`<div class="small"><b>${esc(n.name)} is sending ${esc(what)}</b></div><div class="xs muted">${plain.length} file${plain.length===1?"":"s"} · ${rtcDropSize(total)}</div><div class="rtcddbar hide"><i></i></div><div class="row"><button class="btn sm ghost" data-dd="x">Cancel</button><button class="btn sm pri" data-dd="save">Save…</button></div>`);
  const job={stop:false,abort:new AbortController()};live.add(job);
  const done=()=>{live.delete(job);c.remove()};
  c.querySelector("[data-dd=x]").onclick=()=>{job.stop=true;job.abort.abort();done()};
  c.querySelector("[data-dd=save]").onclick=async ev=>{const btn=ev.currentTarget;btn.disabled=true;
   const bar=c.querySelector(".rtcddbar"),note=c.querySelector(".xs");let got=0;
   const meter=rtcDropMeter(total),rate=document.createElement("div");rate.className="xs muted";bar.after(rate);
   const scene=rtcDropScene(bar,"rtc:"+o.drop,total);
   // errors from the PC or the network are marked: they end the transfer, a file this computer refuses does not
   const read=async(f,sink)=>{let off=0;while(off<f.size){let b;try{if(job.stop||gone)throw new Error("stopped");
      const r=await fetch(`/api/rtc/drop/out?${q}&i=${f.i}&off=${off}`,{headers:node(),credentials:"same-origin",signal:job.abort.signal});
      if(!r.ok){const j=await r.json().catch(()=>({}));throw new Error(j.error||"Receiving failed ("+r.status+")")}
      b=await r.arrayBuffer();if(!b.byteLength)throw new Error("Nothing arrived")}catch(e){e.remote=true;throw e}
     await sink(new Uint8Array(b));off+=b.byteLength;got+=b.byteLength;bar.firstChild.style.width=(100*got/(total||1))+"%";rate.textContent=meter(got);scene(got)}};
   const write=async(h,f)=>{const wr=await h.createWritable();try{await read(f,b=>wr.write(b));await wr.close()}catch(e){wr.abort().catch(()=>{});throw e}};
   const one=files.length===1&&!files[0].dir,skipped=[],extra=[];let target=null,why="";
   // the place to save is asked first; only closing that window counts as changing one's mind
   try{
    if(one&&window.showSaveFilePicker)target=await showSaveFilePicker({suggestedName:files[0].rel});
    else if(!one)target=await rtcDropFolder()}
   catch(e){if(e.name!=="AbortError")toast(e.message,8000);btn.disabled=false;return}
   if(job.stop||gone)return;
   if(target===false){btn.disabled=false;return}
   try{
    if(one&&target){bar.classList.remove("hide");await write(target,real[0])}
    else if(target){const root=target;bar.classList.remove("hide");note.textContent="Saving to "+root.name+"…";const names={};
     // a name already taken there gets a number, so nothing is replaced without asking
     for(const top of tops){const isDir=real.some(f=>f.rel.startsWith(top+"/")||(f.dir&&f.rel===top)),dot=isDir?-1:top.lastIndexOf("."),stem=dot>0?top.slice(0,dot):top,ext=dot>0?top.slice(dot):"";
      let name=top;for(let k=2;await rtcDropExists(root,name);k++)name=`${stem} (${k})${ext}`;names[top]=name}
     // the folders are made as they are on the PC, empty ones too
     for(const f of real){const seg=f.rel.split("/");seg[0]=names[seg[0]];const leaf=seg.pop();
      try{let dir=root;for(const s of seg)dir=await dir.getDirectoryHandle(s,{create:true});
       if(f.dir){await dir.getDirectoryHandle(leaf,{create:true});continue}
       const h=await dir.getFileHandle(leaf,{create:true});
       try{await write(h,f)}catch(e){dir.removeEntry(leaf).catch(()=>{});throw e}}
      catch(e){if(e.remote||job.stop||gone)throw e;
       // the browser engine refuses some names (.lnk, desktop.ini): the Windows app writes those
       // itself; a browser gets them as a zip in Downloads
       try{if(f.dir)throw e;let rel=seg.concat(leaf).join("/");
        if(WV){let first=true;await read(f,async b=>{rel=await rtcDropNative(rel,first,b);first=false});if(first)await rtcDropNative(rel,true,new Uint8Array(0))}
        else{const p=[];await read(f,b=>p.push(b));extra.push({name:rel,data:p})}}
       catch(x){if(x.remote||job.stop||gone)throw x;skipped.push(f.rel);why=x.message}}}
     if(extra.length){const a=document.createElement("a");a.href=URL.createObjectURL(rtcDropZip(extra));a.download="From "+n.name+" (rest).zip";a.click();setTimeout(()=>URL.revokeObjectURL(a.href),60000)}
     if(skipped.length&&skipped.length===real.length)throw new Error("Nothing could be saved there: "+why)}
    else{ // no save dialog in this browser: to Downloads, several as one zip
     if(total>2e9)throw new Error("Too large for this browser to save; use the Windows app, Chrome or Edge");bar.classList.remove("hide");const parts=[];
     for(const f of real){const p=[];if(!f.dir)await read(f,b=>p.push(b));parts.push({name:f.rel+(f.dir?"/":""),data:p})}
     const blob=one?new Blob(parts[0].data):rtcDropZip(parts),a=document.createElement("a");a.href=URL.createObjectURL(blob);a.download=one?files[0].rel:(tops.length===1?tops[0]:"From "+n.name)+".zip";a.click();setTimeout(()=>URL.revokeObjectURL(a.href),60000)}
    scene(total,true);
    // said on the card too: in full screen a toast is not seen
    note.textContent=skipped.length?`Could not save ${skipped.slice(0,3).join(", ")}${skipped.length>3?" …":""}: ${why}`:"Saved "+what+(target&&!one?" to "+target.name:"")+(extra.length?` (${extra.length} in a zip in Downloads)`:"");rate.textContent="";
    bar.classList.add("hide");btn.remove();c.querySelector("[data-dd=x]").textContent="Close";live.delete(job);
    if(!skipped.length)setTimeout(done,6000)}
   catch(e){if(job.stop)return;scene.remove();note.textContent=e.message;rate.remove();bar.classList.add("hide");got=0;bar.firstChild.style.width="0";btn.disabled=false;toast(e.message,8000)}}}

 return{offered,close(){gone=true;closePop();unhint();live.forEach(j=>{j.stop=true;j.abort.abort()});stack.remove()}}}

// Where to put a folder or several files: a directory handle, false when the choice was given up,
// null when this browser cannot write folders. The Windows app shows Windows' own folder window and
// hands the page that folder: the browser's picker asks twice and refuses folders such as Downloads.
function rtcDropFolder(){const browser=()=>window.showDirectoryPicker?showDirectoryPicker({mode:"readwrite"}):Promise.resolve(null);
 if(!WV)return browser();
 return new Promise((ok,no)=>{const id=String(++WVCLIP.n);let ack=false;
  const end=()=>{clearTimeout(t);WV.removeEventListener("message",on)};
  const on=e=>{const d=e.data;if(d==="savedir:"+id){ack=true;clearTimeout(t)}
   else if(d&&d.savedir===id){end();const h=e.additionalObjects&&e.additionalObjects[0];if(d.error)no(new Error(d.error));else ok(h||false)}};
  // an app from before this does not answer
  const t=setTimeout(()=>{if(!ack){end();browser().then(ok,no)}},1500);
  WV.addEventListener("message",on);WV.postMessage("win:savedir:"+id)})}

async function rtcDropExists(dir,name){try{await dir.getFileHandle(name);return true}catch(e){if(e.name==="TypeMismatchError")return true}
 try{await dir.getDirectoryHandle(name);return true}catch(e){return e.name==="TypeMismatchError"}}
// a zip with nothing compressed, UTF-8 names (under 2 GB)
function rtcDropZip(entries){const T=new Uint32Array(256);for(let i=0;i<256;i++){let c=i;for(let k=0;k<8;k++)c=c&1?0xEDB88320^(c>>>1):c>>>1;T[i]=c}
 const out=[],cd=[];let off=0,cdLen=0;const enc=new TextEncoder();
 const rec=(len,fill)=>{const b=new Uint8Array(len),d=new DataView(b.buffer);fill(d,b);return b};
 for(const e of entries){const name=enc.encode(e.name);let crc=~0,size=0;for(const p of e.data){size+=p.length;for(let i=0;i<p.length;i++)crc=T[(crc^p[i])&255]^(crc>>>8)}crc=~crc>>>0;
  const head=rec(30+name.length,(d,b)=>{d.setUint32(0,0x04034b50,true);d.setUint16(4,20,true);d.setUint16(6,0x800,true);d.setUint16(12,33,true);d.setUint32(14,crc,true);d.setUint32(18,size,true);d.setUint32(22,size,true);d.setUint16(26,name.length,true);b.set(name,30)});
  cd.push(rec(46+name.length,(d,b)=>{d.setUint32(0,0x02014b50,true);d.setUint16(4,20,true);d.setUint16(6,20,true);d.setUint16(8,0x800,true);d.setUint16(14,33,true);d.setUint32(16,crc,true);d.setUint32(20,size,true);d.setUint32(24,size,true);d.setUint16(28,name.length,true);d.setUint32(42,off,true);b.set(name,46)}));
  out.push(head,...e.data);off+=head.length+size;cdLen+=46+name.length}
 const end=rec(22,d=>{d.setUint32(0,0x06054b50,true);d.setUint16(8,entries.length,true);d.setUint16(10,entries.length,true);d.setUint32(12,cdLen,true);d.setUint32(16,off,true)});
 return new Blob([...out,...cd,end],{type:"application/zip"})}
