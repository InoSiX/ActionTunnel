"use strict";
// ---------- Phone backups to look at (0.9.3) ----------
// Backups › Phones: each phone that backs up (Settings on the phone › Backups › Phone backup)
// as a tab; inside, laid out like a phone manager: the phone (name, maker, model, Android,
// battery, memory), a capacity bar of what fills it, and on the left each kind with how many
// the backup holds. Picking a kind lists them: contacts, conversations, calls, apps, pictures,
// files. The device that keeps the backup reads it (GET /api/phonebackup/summary, /items).

Object.assign(IC,{pbuser:'<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',pbcall:'<path d="M5 4h4l2 5-2.5 1.5a11 11 0 0 0 5 5L15 13l5 2v4a2 2 0 0 1-2 2A16 16 0 0 1 3 6a2 2 0 0 1 2-2"/>',
 pbmsg:'<path d="M4 5h16v11H8l-4 4z"/>',pbmusic:'<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>',pbvideo:'<rect x="3" y="6" width="13" height="12" rx="2"/><path d="M16 10l5-3v10l-5-3"/>',
 pbbook:'<path d="M4 4h6a3 3 0 0 1 3 3v13a2 2 0 0 0-2-2H4zM20 4h-6a3 3 0 0 0-3 3v13a2 2 0 0 1 2-2h7z"/>',pbapps:'<rect x="4" y="4" width="6" height="6" rx="1"/><rect x="14" y="4" width="6" height="6" rx="1"/><rect x="4" y="14" width="6" height="6" rx="1"/><rect x="14" y="14" width="6" height="6" rx="1"/>'});

const PBK=[["contacts","Contacts","pbuser","#5b8def","Info"],["calls","Call logs","pbcall","#26a69a","Info"],["sms","Messages","pbmsg","#7e57c2","Info"],
 ["music","Music","pbmusic","#5cb85c","Media"],["videos","Videos","pbvideo","#e8b05f","Media"],["photos","Photos","image","#e8705f","Media"],["docs","Documents","pbbook","#d9534f","Media"],
 ["apps","User apps","pbapps","#2f4b7c","Apps"]];
const PB={list:null,dst:"",sum:null,kind:"home",thread:null,file:"",q:"",items:null,err:""};

function pbStyle(){if(document.getElementById("pbcss"))return;const st=document.createElement("style");st.id="pbcss";st.textContent=`
.pbtabs{display:flex;gap:4px;flex-wrap:wrap;margin-bottom:-1px;position:relative;z-index:1}
.pbtab{display:flex;flex-direction:column;align-items:center;gap:2px;padding:8px 16px;border:1px solid var(--line);border-bottom:none;border-radius:10px 10px 0 0;background:var(--bg);cursor:pointer;color:inherit;font:inherit;min-width:110px}
.pbtab.on{background:var(--card,var(--panel));font-weight:600;border-color:var(--acc)}
.pbbox{display:grid;grid-template-columns:210px 1fr;border:1px solid var(--line);border-radius:0 12px 12px 12px;background:var(--card,var(--panel));min-height:480px;overflow:hidden}
.pbside{border-right:1px solid var(--line);padding:8px 0;background:var(--bg)}
.pbside h4{margin:10px 14px 4px;font-size:12px;font-weight:600;opacity:.7}
.pbside button{display:flex;align-items:center;gap:10px;width:100%;padding:8px 14px 8px 24px;border:0;background:none;color:inherit;font:inherit;text-align:left;cursor:pointer}
.pbside button.home{padding-left:14px}
.pbside button:hover{background:color-mix(in srgb,var(--acc) 12%,transparent)}.pbside button.on{background:color-mix(in srgb,var(--acc) 22%,transparent);font-weight:600}
.pbmain{padding:18px 22px;min-width:0;overflow:auto;max-height:78vh}
.pbhead{display:flex;gap:26px;align-items:flex-start;flex-wrap:wrap}
.pbphone{width:120px;height:210px;border:3px solid var(--line);border-radius:18px;display:flex;align-items:center;justify-content:center;flex:none;background:var(--bg);color:var(--acc)}
.pbgrid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:12px 28px;flex:1;min-width:260px;align-content:start}
.pbgrid div b{display:inline-block;min-width:110px}.pbgrid .muted{word-break:break-word}
.pbbar{display:flex;height:16px;border-radius:4px;overflow:hidden;background:var(--line);margin:6px 0}
.pbleg{display:flex;flex-wrap:wrap;gap:6px 22px}.pbleg span i{display:inline-block;width:11px;height:11px;margin-right:6px;vertical-align:-1px}
.pblist{display:flex;flex-direction:column}.pblist>div{display:flex;gap:12px;align-items:center;padding:9px 4px;border-bottom:1px solid var(--line)}
.pblist>div.click{cursor:pointer}.pblist>div.click:hover{background:color-mix(in srgb,var(--acc) 8%,transparent)}
.pbthumbs{display:grid;grid-template-columns:repeat(auto-fill,minmax(120px,1fr));gap:8px}
.pbthumbs button{border:0;padding:0;color:inherit;cursor:pointer;aspect-ratio:1;border-radius:8px;overflow:hidden;background:var(--bg);display:flex;align-items:center;justify-content:center}.pbthumbs img{width:100%;height:100%;object-fit:cover}
.pbbub{max-width:70%;padding:8px 12px;border-radius:14px;background:color-mix(in srgb,var(--line) 70%,var(--bg));margin:3px 0;white-space:pre-wrap;word-break:break-word}.pbbub.out{align-self:flex-end;background:color-mix(in srgb,var(--acc) 25%,var(--bg))}
@media (max-width:760px){.pbbox{grid-template-columns:1fr}.pbside{border-right:0;border-bottom:1px solid var(--line);display:flex;flex-wrap:wrap}.pbside h4{display:none}.pbside button{width:auto;padding:8px 12px}}
`;document.head.appendChild(st)}

async function phoneBkView(el){pbStyle();
 try{PB.list=(await api("/api/phonebackups")).backups||[]}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 if(!PB.list.length){el.innerHTML=`<section class="card"><p class="empty">No phone backs up yet. On the phone, open Action Tunnel › Backups › Phone backup, choose a folder and tap Back up now. Its backup then shows here.</p></section>`;return}
 if(!PB.list.some(b=>b.dst===PB.dst)){PB.dst=PB.list[0].dst;PB.kind="home";PB.sum=null}
 el.innerHTML=`<div class="pbtabs" role="tablist">${PB.list.map(b=>`<button class="pbtab ${b.dst===PB.dst?"on":""}" role="tab" data-act="pbPick" data-arg="${esc(b.dst)}" title="${esc(locName(b.dst))}">${svg("phone",22)}<span>${esc(b.name)}</span>${b.mine?"":`<span class="xs muted">${esc(b.owner)}</span>`}</button>`).join("")}</div><div class="pbbox" id="pbbox"><p class="empty">Loading…</p></div>`;
 pbLoad()}
function locName(l){try{return typeof locLabel==="function"?locLabel(l):l}catch(e){return l}}
ACT.pbPick=a=>{PB.dst=a;PB.kind="home";PB.sum=null;PB.thread=null;PB.file="";PB.q="";document.querySelectorAll(".pbtab").forEach(b=>b.classList.toggle("on",b.dataset.arg===a));pbLoad()};
async function pbLoad(fresh){const box=$("#pbbox");if(box===NOWHERE)return;
 if(!PB.sum||fresh){try{PB.sum=await api("/api/phonebackup/summary?loc="+encodeURIComponent(PB.dst)+(fresh?"&fresh=1":""));PB.err=""}catch(e){PB.sum=null;PB.err=e.message}}
 pbDraw()}
function pbCount(k){const s=PB.sum||{},n=((s.kinds||{})[k]||{}).count;if(n!=null&&n>=0)return n;const c=((s.info||{}).counts||{})[k];return c!=null&&c>=0?c:null}
function pbDraw(){const box=$("#pbbox");if(box===NOWHERE)return;let g="";
 const side=`<nav class="pbside"><button class="home ${PB.kind==="home"?"on":""}" data-act="pbKind" data-arg="home">${svg("home",18)}Home</button>`+
  PBK.map(k=>{const h=g!==k[4]?`<h4>${k[4]}</h4>`:"";g=k[4];const n=pbCount(k[0]);return h+`<button class="${PB.kind===k[0]?"on":""}" data-act="pbKind" data-arg="${k[0]}"><span style="color:${k[3]};display:flex">${svg(k[2],18)}</span>${k[1]}${n!=null?` (${n})`:""}</button>`}).join("")+`</nav>`;
 box.innerHTML=side+`<div class="pbmain" id="pbmain"></div>`;const m=$("#pbmain");
 if(PB.err){m.innerHTML=`<p class="crit small">${esc(PB.err)}</p><p class="small muted">The device that keeps this backup (${esc(locName(PB.dst))}) has to be on, and your account allowed to open files there.</p>`;return}
 if(PB.kind==="home")pbHome(m);else pbItems(m)}
ACT.pbKind=a=>{PB.kind=a;PB.thread=null;PB.file="";PB.q="";PB.items=null;pbDraw()};
ACT.pbRefresh=()=>pbLoad(true);

function pbHome(m){const s=PB.sum||{},i=s.info||{},b=PB.list.find(x=>x.dst===PB.dst)||{};
 const rows=[["Manufacturer",i.manufacturer],["Brand",i.brand],["Model",i.model],["Android",i.android?"Android "+i.android+(i.patch?` (security ${i.patch})`:""):""],
  ["Battery",i.battery>=0&&i.battery!=null?i.battery+"%"+(i.charging?" (charging)":""):""],["CPU",[i.cpu,i.cores?i.cores+" cores":"",i.ghz?i.ghz.toFixed(2)+" GHz":""].filter(x=>x).join(" · ")],
  ["Memory",i.memTotal?bytes(i.memTotal):""],["App",i.app||""],["Backed up",ago(i.at||b.at)],["Kept on",locName(PB.dst)]].filter(r=>r[1]);
 m.innerHTML=`<div class="pbhead"><div class="pbphone">${svg("phone",64)}</div><div class="col" style="flex:1;gap:14px;min-width:260px">
  <div class="row between"><h2 style="margin:0">${esc(i.name||b.name||"Phone")}</h2><button class="btn sm ghost" data-act="pbRefresh" title="Read the backup again">${svg("refresh",16)}Refresh</button></div>
  ${s.info?"":`<p class="small muted">This backup was made before 0.9.3, so the phone's details are not in it yet. They appear after its next backup.</p>`}
  <div class="pbgrid">${rows.map(r=>`<div><b>${esc(r[0])}:</b> <span class="muted">${esc(r[1])}</span></div>`).join("")}</div></div></div>`+pbCapacity(i)+
  // 0.9.4: restoring happens on the phone, which is the only one allowed to write its contacts, texts and apps
  `<section class="card" style="margin-top:16px"><b>Restore to a phone</b><p class="small muted" style="margin:6px 0 0">On the phone (this one or a new one), open Action Tunnel › Backups › Phone backup, open this backup and tap <b>Restore to this phone</b>. It puts back contacts, messages, call log, apps, photos, videos, music and documents, and skips what is already there.</p></section>`;
}
function pbCapacity(i){const st=i.storage||{};if(!st.total)return"";const used=st.used||st.total-(st.free||0),free=st.total-used;
 const parts=[["apps","Apps"],["photos","Photos"],["music","Music"],["videos","Videos"],["docs","Documents"]].map(([k,l])=>[l,st[k]||0,(PBK.find(x=>x[0]===k)||[])[3]]).filter(p=>p[1]>0);
 const other=st.other!=null?st.other:used;if(other>0)parts.push(["Other",other,"#8899aa"]);
 const pc=v=>Math.max(.2,v*100/st.total).toFixed(2)+"%";
 return `<section style="margin-top:22px"><div class="row between"><b>Capacity</b><span class="small">Used ${bytes(used)} / ${bytes(st.total)}</span></div>
  <div class="pbbar">${parts.map(p=>`<span title="${esc(p[0])}: ${bytes(p[1])}" style="width:${pc(p[1])};background:${p[2]}"></span>`).join("")}</div>
  <div class="pbleg small">${parts.concat([["Free",free,"var(--line)"]]).map(p=>`<span><i style="background:${p[2]}"></i><b>${esc(p[0])}:</b> ${bytes(p[1])}</span>`).join("")}</div></section>`}

async function pbItems(m){const k=PB.kind,meta=PBK.find(x=>x[0]===k)||[k,k];
 const head=`<div class="row between" style="gap:10px;margin-bottom:10px">${PB.thread?`<button class="btn sm ghost" data-act="pbBack">${svg("back",16)}All conversations</button><b class="grow">${esc(PB.thread.name||PB.thread.address)}</b>`:`<h3 style="margin:0" class="grow">${esc(meta[1])}</h3><input type="search" id="pbq" placeholder="Search" value="${esc(PB.q)}" style="max-width:240px">`}<span id="pbsnap"></span></div><div id="pbl"><p class="small muted">Reading the backup…</p></div>`;
 m.innerHTML=head;const q=$("#pbq");if(q!==NOWHERE){let t;q.oninput=()=>{clearTimeout(t);t=setTimeout(()=>{PB.q=q.value;pbFetch()},350)}}
 pbFetch()}
ACT.pbBack=()=>{PB.thread=null;pbDraw()};
async function pbFetch(){const k=PB.kind;let r;const l=$("#pbl");
 try{r=await api(`/api/phonebackup/items?loc=${encodeURIComponent(PB.dst)}&kind=${k}&n=1000`+(PB.file?"&file="+encodeURIComponent(PB.file):"")+(PB.thread?"&thread="+encodeURIComponent(PB.thread.address):"")+(PB.q?"&q="+encodeURIComponent(PB.q):""))}
 catch(e){if(l!==NOWHERE)l.innerHTML=`<p class="crit small">${esc(e.message)}</p>`;return}
 if(k!==PB.kind||$("#pbl")===NOWHERE)return;
 const sn=r.snapshots||[];const se=$("#pbsnap");if(se!==NOWHERE&&sn.length>1)se.innerHTML=`<label class="small row" style="gap:6px">Copy <select id="pbfile">${sn.map(s=>`<option ${s.name===r.file?"selected":""} value="${esc(s.name)}">${esc(s.name.replace(/\.\w+$/,""))}</option>`).join("")}</select></label>`;
 const sel=$("#pbfile");if(sel!==NOWHERE)sel.onchange=()=>{PB.file=sel.value;pbFetch()};
 const it=r.items||[],more=r.total>it.length?`<p class="small muted">Showing ${it.length} of ${r.total}. Search to find the rest.</p>`:"";
 const loc=p=>PB.dst+"/"+p,url=(p,pv)=>"/api/fs/read?loc="+encodeURIComponent(loc(p))+(pv?"&preview=1":"");
 let h="";
 if(!it.length)h=`<p class="empty">${["contacts","sms","calls","apps"].includes(k)&&!sn.length?"Not in this backup. On the phone, turn it on under Phone backup › What to back up.":"Nothing here."}</p>`;
 else if(k==="contacts")h=`<div class="pblist">${it.map(c=>`<div><span style="color:#5b8def">${svg("pbuser",22)}</span><div class="grow"><b>${esc(c.name)}</b>${c.org?` <span class="small muted">${esc(c.org)}</span>`:""}
  <div class="small muted">${(c.tel||[]).concat(c.email||[]).map(t=>esc(t.value)+(t.type?` <span class="xs">(${esc(t.type)})</span>`:"")).join(" · ")}</div></div></div>`).join("")}</div>`;
 else if(k==="calls")h=`<div class="pblist">${it.map(c=>`<div><span class="${c.type==="missed"?"crit":""}">${svg("pbcall",18)}</span><div class="grow"><b class="${c.type==="missed"?"crit":""}">${esc(c.name||c.number||"Private number")}</b>
  <div class="small muted">${esc(c.type)}${c.number&&c.name!==c.number?" · "+esc(c.number):""}${c.duration?" · "+pbDur(c.duration):""}</div></div><span class="small muted">${esc(new Date(c.date*1000).toLocaleString())}</span></div>`).join("")}</div>`;
 else if(k==="sms"&&!PB.thread){PB.threads=it;h=`<div class="pblist">${it.map((c,i)=>`<div class="click" data-act="pbThread" data-arg="${i}"><span style="color:#7e57c2">${svg("pbmsg",20)}</span><div class="grow" style="min-width:0"><b>${esc(c.name||c.address)}</b>
  <div class="small muted" style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${c.out?"You: ":""}${esc(c.last)}</div></div><span class="small muted" style="text-align:right">${esc(ago(c.date))}<br>${c.count}</span></div>`).join("")}</div>`}
 else if(k==="sms")h=`<div class="col" style="gap:0">${it.map(x=>`<div class="pbbub ${x.out?"out":""}">${esc(x.body||"")}${(x.media||[]).map(t=>`<div class="xs muted">[${esc(t)}]</div>`).join("")}<div class="xs muted">${esc(new Date(x.date*1000).toLocaleString())}</div></div>`).join("")}</div>`;
 else if(k==="apps")h=`<div class="pblist">${it.map(a=>`<div><span style="color:#2f4b7c">${svg("pbapps",20)}</span><div class="grow"><b>${esc(a.name||a.package)}</b> <span class="small muted">${esc(a.version||"")}</span>
  <div class="small muted">${esc(a.package||"")}${a.saved&&a.saved.length?" · installer saved: "+esc(a.saved.join(", "))+" ("+bytes(a.apkBytes)+")":" · only in the list"}</div></div>${a.store?`<a class="btn sm ghost" href="${esc(safeUrl(a.store))}" target="_blank" rel="noopener noreferrer">Store</a>`:""}</div>`).join("")}</div>`;
 else if(k==="photos"||k==="videos"){PB.media=it;h=`<div class="pbthumbs">${it.map((f,i)=>`<button type="button" data-act="pbOpen" data-arg="${i}" title="${esc(f.path)} · ${bytes(f.size)}"><img loading="lazy" alt="${esc(f.name)}" src="/api/fs/thumb?loc=${encodeURIComponent(loc(f.path))}" onerror="this.replaceWith(Object.assign(document.createElement('span'),{className:'xs muted',textContent:this.alt}))"></button>`).join("")}</div>`}
 else h=`<div class="pblist">${it.map(f=>`<div><span style="color:${(PBK.find(x=>x[0]===k)||[])[3]||"inherit"}">${svg(k==="music"?"pbmusic":"file",18)}</span><div class="grow" style="min-width:0"><b>${esc(f.name)}</b><div class="xs muted">${esc(f.path.replace(/\/?[^/]*$/,""))}</div></div><span class="small muted">${bytes(f.size)}</span><a class="btn sm ghost" href="${esc(url(f.path))}" download="${esc(f.name)}" title="Download">${svg("download",16)}</a></div>`).join("")}</div>`;
 $("#pbl").innerHTML=h+more}
// pictures and videos open in the viewer on this page: a new window would open in a browser that is not signed in
ACT.pbOpen=a=>{const f=(PB.media||[])[+a];if(!f)return;
 if(viewable(f.path)){ACT.fview(f.path,{dataset:{inline:1},P:{loc:PB.dst,ents:PB.media.map(x=>({name:x.path,size:x.size}))}});return}
 const l=document.createElement("a");l.href=fsReadUrl(PB.dst+"/"+f.path);l.download=f.name;document.body.appendChild(l);l.click();l.remove()};
ACT.pbThread=a=>{PB.thread=(PB.threads||[])[+a];if(PB.thread)pbItems($("#pbmain"))};
function pbDur(s){s=+s||0;return s>=3600?Math.floor(s/3600)+" h "+Math.floor(s%3600/60)+" min":s>=60?Math.floor(s/60)+" min "+(s%60)+" s":s+" s"}
