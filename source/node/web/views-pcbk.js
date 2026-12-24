// PC backup files (Backups › Windows PCs): a single pane, to look and download. The Files tab
// does not show these folders. The server lists only the backups this account may see.
const PCB={top:[],at:null,path:[],gen:0};
async function pcBackupBrowser(el){PCB.at=null;PCB.path=[];
 try{PCB.top=(await api("/api/pcbackup/folders")).folders}catch(e){el.innerHTML=`<h3>Backup files</h3><p class="empty">${esc(e.message)}</p>`;return}
 pcbDraw()}
const pcbLoc=()=>PCB.path.reduce(joinLoc,PCB.at.loc);
async function pcbDraw(){const el=$("#pcbv"),gen=++PCB.gen;if(el===NOWHERE)return;
 if(!PCB.at){el.innerHTML=`<h3>Backup files</h3>${PCB.top.length?`<div class="col" style="gap:2px">${PCB.top.map((f,i)=>`<button type="button" class="btn ghost" style="justify-content:flex-start;gap:10px;height:auto;text-align:left" data-act="pcbOpen" data-arg="${i}">${svg("folder",20)}<span class="col" style="gap:0;min-width:0"><b class="ell">${esc(f.name)}${f.mine?"":" · "+esc(f.owner)}</b><span class="xs muted ell">${esc(locLabel(f.loc))}</span></span></button>`).join("")}</div>`:'<p class="small muted">No backup files yet.</p>'}`;return}
 const loc=pcbLoc(),names=[PCB.at.name,...PCB.path];
 const head=`<h3>Backup files</h3><div class="row nowrap" style="gap:6px"><button class="btn sm ghost icon" data-act="pcbUp" title="Up" aria-label="Up">${svg("up",14)}</button><div class="crumbs grow" style="min-width:0"><button data-act="pcbTo" data-arg="-1">All backups</button>${names.map((n,i)=>`/<button data-act="pcbTo" data-arg="${i}">${esc(n)}</button>`).join("")}</div></div>`;
 el.innerHTML=head+'<p class="empty">Loading…</p>';
 let ents;try{ents=(await api("/api/fs/list?loc="+encodeURIComponent(loc))).entries||[]}
 catch(e){if(gen===PCB.gen)el.innerHTML=head+`<p class="empty">${esc(e.message)}<br><span class="xs muted">A backup that has not run yet has no folder.</span></p>`;return}
 if(gen!==PCB.gen||!el.isConnected)return;
 const dl=can("files.download",loc.split("/")[1])||can("files.download");
 el.innerHTML=head+(ents.length?`<div class="col" style="gap:0">${ents.map(e=>{const l=esc(joinLoc(loc,e.name));return `<div class="row nowrap trow" style="gap:8px">${e.dir?`<button type="button" class="btn ghost sm grow" style="justify-content:flex-start;gap:8px;min-width:0" data-act="pcbInto" data-arg="${esc(e.name)}">${ficon(e,18)}<span class="ell">${esc(e.name)}</span></button>`:`<span class="row nowrap grow small" style="gap:8px;min-width:0;padding:0 10px">${ficon(e,18)}<span class="ell">${esc(e.name)}</span></span>`}<span class="xs muted" style="flex:none">${e.dir?"":bytes(e.size)+" · "}${day(e.mod)}</span>${!e.dir&&dl?`<a class="btn sm ghost icon" style="flex:none" href="/api/fs/read?loc=${encodeURIComponent(joinLoc(loc,e.name))}" download="${esc(e.name)}" title="Download" aria-label="Download ${esc(e.name)}">${svg("download",14)}</a>`:'<span style="width:30px;flex:none"></span>'}</div>`}).join("")}</div>`:'<p class="empty">Empty folder</p>')}
ACT.pcbOpen=a=>{PCB.at=PCB.top[+a];PCB.path=[];pcbDraw()};
ACT.pcbInto=a=>{PCB.path.push(a);pcbDraw()};
ACT.pcbUp=()=>{if(PCB.path.length)PCB.path.pop();else PCB.at=null;pcbDraw()};
ACT.pcbTo=a=>{if(+a<0)PCB.at=null;else PCB.path=PCB.path.slice(0,+a);pcbDraw()};
