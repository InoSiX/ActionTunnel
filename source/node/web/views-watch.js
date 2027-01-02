"use strict";
// Media player (watch together; 0.7.9, reworked in 0.8.0): Activities › Media player. A room
// plays one video or music file from a published folder for everyone in it, in step. Whoever
// made the room (the host) chooses what plays, plays, pauses, seeks and sets the speed; the
// others follow and set only their own volume. The room has its own chat channel
// (#watch-<name>, gone once everyone left) and voice in a Mumble channel of the same name,
// with the push-to-talk or open-microphone setting chosen for voice.
//
// 0.8.0: outside the phone app a room is always a window of its own, with chat and voice in
// it. A room may open before anything is chosen (the others see what they wait for); the host
// can change what plays at any time. Bookmarks (a time and a note) are kept in a hidden file
// next to the video. In full screen, chat and voice float over the picture, faint until the
// pointer is over them. Keys: Space or K play/pause, ←/→ 10 seconds, ↑/↓ volume, M mute,
// F full screen, B bookmark.

const WT={w:null};
const wtHub=()=>roleId("chat");
const wtMedia=n=>/\.(mp4|mkv|webm|mov|m4v|avi|wmv|ts|mpe?g|mp3|flac|wav|aac|ogg|opus|m4a)$/i.test(n);
const wtAudio=n=>/\.(mp3|flac|wav|aac|ogg|opus|m4a)$/i.test(n||"");
const wtPhone=()=>/ActionTunnelApp\//.test(navigator.userAgent);
// 1.0.1: a phone or tablet web browser: rooms open in the page itself (a pop-up window was blocked
// or opened as a bare tab there), with the compact layout
const wtTouchWeb=()=>!WV&&(/Android|iPhone|iPad|iPod|Mobile/i.test(navigator.userAgent)||(navigator.maxTouchPoints>1&&matchMedia("(pointer:coarse)").matches));
// iPhones have no MediaSource, only ManagedMediaSource (iOS 17.1+): converted files play through that
const WT_MSC=window.MediaSource||window.ManagedMediaSource||null;
const WT_NOMSE="it needs converting, and this browser cannot take a converted stream (on an iPhone, update to iOS 17.1 or later)";
// iPhones keep a video's volume at 100% (the phone's buttons set it): the slider is hidden there
const WT_VOLOK=(()=>{try{const a=document.createElement("audio");a.volume=0.5;return Math.abs(a.volume-0.5)<0.01}catch(e){return true}})();
// 0.8.2b: hides an overlay; a small tab at the edge brings it back
const WT_HIDE=`<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="M2 6h8" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>`;
// the bookmarks icon: a bookmark with a play sign between two pieces of film
const WT_BM=`<svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true" fill="currentColor" fill-rule="evenodd"><path d="M2.8 7h4.2v10H2.8a.8.8 0 0 1-.8-.8V7.8a.8.8 0 0 1 .8-.8ZM3.3 7.6v1.3h1.2V7.6Zm2 0v1.3h1.2V7.6ZM3.3 9.6v4.8h3.2V9.6Zm0 5.5v1.3h1.2v-1.3Zm2 0v1.3h1.2v-1.3Z"/><path d="M21.2 7H17v10h4.2a.8.8 0 0 0 .8-.8V7.8a.8.8 0 0 0-.8-.8ZM20.7 7.6v1.3h-1.2V7.6Zm-2 0v1.3h-1.2V7.6Zm2 2v4.8h-3.2V9.6Zm0 5.5v1.3h-1.2v-1.3Zm-2 0v1.3h-1.2v-1.3Z"/><path d="M8.5 3.5h7a1 1 0 0 1 1 1v15.4a.6.6 0 0 1-1 .45L12 17.2l-3.5 3.15a.6.6 0 0 1-1-.45V4.5a1 1 0 0 1 1-1ZM10.4 7.4v5.6l4.5-2.8Z"/></svg>`;
const wtFmt=s=>{s=Math.max(0,Math.floor(s||0));const h=Math.floor(s/3600),m=Math.floor(s%3600/60),x=s%60;return (h?h+":"+String(m).padStart(2,"0"):m)+":"+String(x).padStart(2,"0")};

// Activities › Watch Together: the open rooms and Create room
async function toolsWatch(el){el.innerHTML=`<section class="card"><div class="row between"><h3>Watch Together</h3><button class="btn pri" data-act="watchCreate">${svg("plus",16)}Create room</button></div>
 <p class="small muted">Watch a video or listen to music from a published folder together. Whoever creates the room chooses what plays and plays, pauses and seeks for everyone; the others set their own volume. Each room has its own chat and voice channel, open while someone is in it.${wtPhone()?"":" A room opens in a window of its own."}</p>
 <div id="wtrooms" class="col" style="gap:6px;margin-top:10px"><p class="small"><span class="spin"></span> Looking for open rooms…</p></div></section><div id="wtlive" style="margin-top:12px"></div>`;
 liveLinks(el.querySelector("#wtlive"),async()=>(await api("/api/watch/guests?all=1&device="+encodeURIComponent(S.me.node),undefined,undefined,wtHub())).links.map(x=>({...x,meta:["room "+x.room,"until "+when(x.exp),"by "+x.by]})),"/guest/watch");
 const draw=async()=>{const b=$("#wtrooms");if(b===NOWHERE)return false;let r;try{r=await api("/api/watch",undefined,undefined,wtHub())}catch(e){b.innerHTML=`<p class="warn small">${esc(e.message)}</p>`;return}
  b.innerHTML=r.rooms.length?r.rooms.map(x=>`<div class="li trow"><span class="row nowrap" style="gap:8px;min-width:0">${svg(wtAudio(x.name)?"audio":"play",18)}<span class="col" style="min-width:0"><b class="ell">${esc(x.title||x.name||"Nothing chosen yet")}</b><span class="xs muted">${x.title&&x.name?esc(x.name)+" · ":""}${esc(x.host)} hosts · ${x.members.length} in the room · ${!x.loc?"waiting for the host to choose":x.playing?"playing":"paused"} · ${esc(x.chan)}</span></span></span><button class="btn sm pri" data-act="watchJoin" data-arg="${esc(x.id)}">Join</button></div>`).join(""):'<p class="small muted">No room is open. Create one to start.</p>'};
 every(5000,draw)}

// choosing a file from the published folders using the Files tab explorer look (1 folder pane).
// allowNone: the room may open with nothing chosen yet.
// askName (0.8.2): Create room also asks for the room's name, and gives back {loc, title}
async function wtPick(title,ok,allowNone,askName){
 let fr={self:(S.me||{}).node,nodes:[],storage:[]};
 try{fr=await api("/api/fs/roots")}catch(e){}
 const onlineNodes=(fr.nodes||[]).filter(n=>n.online&&n.folders&&n.folders.length);
 if(!onlineNodes.length&&!askName){toast("No published folder is online");return allowNone?"":null}
 const self=fr.self||(S.me||{}).node;
 const startNode=onlineNodes.find(n=>n.id===self)||onlineNodes[0];
 let loc=startNode?`n/${startNode.id}/${pickFolder(startNode)}`:"";
 let ents=[],hist=[],fwd=[],filter="",vthumbs=false,cached=false,loading=false,err="",gen=0,tstream=null;
 let view=(typeof XF!=="undefined"&&XF.view==="list")?"list":"grid";
 let zoom=(typeof XF!=="undefined"&&XF.zoom)?XF.zoom:96;
 let pick="",title2="";
 const stopThumbs=()=>{if(tstream){tstream.stop();tstream=null}};
 const isRoot=l=>{const p=(l||"").split("/");return p[0]==="n"&&p.length>=3};
 const labelOf=l=>{if(!l)return"Home";const p=l.split("/");if(p[0]==="n"&&p.length===2){const n=(fr.nodes||[]).find(x=>x.id===p[1]);return n?n.name:nodeName(p[1])}return p[p.length-1]||l};
 const devOf=id=>nodeById(id)||(fr.nodes||[]).find(x=>x.id===id)||{id,name:id};
 const canThumb=(nm)=>!cached&&zoom>=48&&view!=="list"&&vthumbs&&/\.(mp4|mkv|avi|mov|wmv|m4v|webm|ts|mpg|mpeg|flv|3gp)$/i.test(nm);
 const vis=()=>ents.filter(e=>e.dir||fileMatch(filter,e.name));
 const r=await dialog({title,ok,wide:true,body:`${askName?`<label class="f" style="margin-bottom:8px">Room name<input id="wtname" maxlength="60" placeholder="Optional: the file's name is shown if you leave it empty" autocomplete="off"></label>`:""}${onlineNodes.length?"":`<p class="warn small" style="margin:0 0 8px">No published folder is online. You can open the room now and choose what plays later.</p>`}<p class="small muted" style="margin:0 0 8px">Choose the video or music to play from a published folder. Everyone in the room needs access to that folder.${allowNone?" You can also open the room now and choose once everyone is there.":""}</p>
  <div class="xw wtpick-xw" id="wtpxw" style="--z:${zoom}px">
   <div class="xtop">
    <button type="button" class="xb" data-wtp="back" title="Back" aria-label="Back">${svg("back",16)}</button>
    <button type="button" class="xb" data-wtp="fwd" title="Forward" aria-label="Forward">${svg("fwd",16)}</button>
    <button type="button" class="xb" data-wtp="up" title="Up" aria-label="Up">${svg("upw",16)}</button>
    <button type="button" class="xb" data-wtp="home" title="Home: all devices" aria-label="Home">${svg("home",16)}</button>
    <label class="xsearch">${svg("search",14)}<input type="search" id="wtpq" placeholder="Filter this folder…" aria-label="Filter folder"></label>
    <button type="button" class="xb" data-wtp="refresh" title="Refresh" aria-label="Refresh">${svg("refresh",16)}</button>
   </div>
   <div class="xmid">
    <nav class="xside" id="wtpside" aria-label="Places"></nav>
    <div class="xpanes"><section class="xpane act" id="wtppane">
     <div class="xph"><div class="xcrumbs" id="wtpcr"></div></div>
     <div class="xbody${view==="list"?" list":""}" id="wtpbody" tabindex="0"></div>
    </section></div>
   </div>
   <div class="xstat" id="wtpstat"></div>
  </div>`,
  init:d=>{
   d.classList.add("wtpick-dlg");
   const xw=d.querySelector("#wtpxw"),side=d.querySelector("#wtpside"),cr=d.querySelector("#wtpcr"),body=d.querySelector("#wtpbody"),stat=d.querySelector("#wtpstat"),q=d.querySelector("#wtpq");
   d.addEventListener("close",stopThumbs);
   const drawSide=()=>{
    const it=(l,ic,lbl,extra)=>`<button type="button" class="xsi${loc===l?" on":""}" data-wtgo="${esc(l)}" title="${esc(lbl)}">${ic}<span class="ell">${esc(lbl)}</span>${extra||""}</button>`;
    const sorted=(fr.nodes||[]).slice().filter(n=>n.online&&n.folders&&n.folders.length).sort((a,b)=>(b.id===self)-(a.id===self));
    side.innerHTML=it("",`<span class="xsic" style="color:#f0a93b">${svg("home",16)}</span>`,"Home")+
     `<div class="xsh">Devices</div>`+sorted.map(n=>{
      const nd=devOf(n.id),open=n.id===self||loc==="n/"+n.id||loc.startsWith("n/"+n.id+"/");
      return it("n/"+n.id,`<span class="xsic">${svg(devIcon(nd),16)}</span>`,n.name,n.id===self?'<small>this PC</small>':"")+
       (open?n.folders.map(f=>it(`n/${n.id}/${f}`,`<span class="xsic">${xfFolder(16,isSysRoot(n,f)?"#8a93a0":"#4a9eef")}</span>`,f,"")).join(""):"");
     }).join("");
   };
   const drawCrumbs=()=>{
    const p=loc?loc.split("/"):[],c=[["","Home"]];
    if(p[0]==="n"){c.push(["n/"+p[1],devOf(p[1]).name||nodeName(p[1])]);let a="n/"+p[1];p.slice(2).forEach(x=>{a+="/"+x;c.push([a,x])})}
    cr.innerHTML=c.map(([l,t],k)=>`${k?`<span class="xcs">${svg("fwd",12)}</span>`:""}<button type="button" class="xcrumb" data-wtgo="${esc(l)}">${k?"":svg("home",14)}${esc(t)}</button>`).join("");
   };
   const drawStat=()=>{
    const zi=xfZi(zoom),pk=pick?`Plays: <b>${esc(pick.split("/").pop())}</b>`:"Nothing chosen yet";
    stat.innerHTML=`<span>${vis().length} item${vis().length===1?"":"s"}</span><span class="xsep"></span><span class="ell" style="max-width:45%" id="wtpk">${pk}</span><span class="grow"></span>
     <button type="button" class="xb sm" data-wtp="list" aria-pressed="${view==="list"}" title="Details" aria-label="Details view">${svg("list",14)}</button>
     <button type="button" class="xb sm" data-wtp="grid" aria-pressed="${view==="grid"}" title="Icons" aria-label="Icons view">${svg("grid",14)}</button>
     <span class="xsep"></span><span class="xzl">${view==="list"?"Details":XZ[zi][1]}</span>
     <button type="button" class="xb sm" data-wtp="zout" aria-label="Smaller icons" ${view==="list"?"disabled":""}>−</button>
     <input type="range" id="wtpzoom" min="0" max="${XZ.length-1}" step="1" value="${zi}" aria-label="Icon size" ${view==="list"?"disabled":""}>
     <button type="button" class="xb sm" data-wtp="zin" aria-label="Larger icons" ${view==="list"?"disabled":""}>+</button>`;
   };
   const iconHTML=(e,sz)=>{
    if(e.dev)return `<span class="xdev">${svg(devIcon(e.dev),Math.round(sz*.62))}</span>`;
    if(e.dir)return xfFolder(sz,e.share?(e.sys?"#8a93a0":"#4a9eef"):undefined);
    if(canThumb(e.name)){
     const cur=tstream&&tstream.loc===loc?tstream.map.get(e.name):"";
     return `<span class="xthumb vid" style="height:${sz}px"><img decoding="async" loading="lazy" alt="" data-wtthumb="${esc(e.name)}"${cur?` src="${cur}"`:""}><i class="xplay">${svg("play",Math.max(12,Math.round(sz*.18)))}</i></span>`;
    }
    return xfPage(sz,e);
   };
   const applyThumb=(nm,u,eMsg)=>{
    body.querySelectorAll("img[data-wtthumb]").forEach(im=>{
     if(im.dataset.wtthumb!==nm)return;
     if(u){im.src=u;return}
     const c=im.closest(".xic");if(c&&c.dataset.f)c.innerHTML=c.dataset.f;
    });
   };
   const syncThumbs=()=>{
    if(cached||view==="list"||zoom<48||!isRoot(loc)||!vthumbs){stopThumbs();return}
    const imgs=[...body.querySelectorAll("img[data-wtthumb]")];
    if(!imgs.length){stopThumbs();return}
    if(tstream&&tstream.loc===loc){
     imgs.forEach(im=>{const nm=im.dataset.wtthumb;if(tstream.map.has(nm))im.src=tstream.map.get(nm);else if(tstream.errs.has(nm))applyThumb(nm,"",tstream.errs.get(nm))});
     return;
    }
    stopThumbs();
    const myLoc=loc,only=imgs.map(im=>im.dataset.wtthumb);
    tstream=streamFolderThumbs(myLoc,{video:true,only,onThumb:(nm,u)=>{if(loc===myLoc)applyThumb(nm,u,"")},onError:(nm,m)=>{if(loc===myLoc)applyThumb(nm,"",m)}});
   };
   const drawBody=()=>{
    const list=view==="list",z=list?20:zoom,items=vis();
    xw.style.setProperty("--z",zoom+"px");
    body.classList.toggle("list",list);
    drawSide();drawCrumbs();drawStat();
    if(loading){body.innerHTML='<p class="empty">Loading…</p>';return}
    if(err){body.innerHTML=`<p class="empty">${esc(err)}</p>`;return}
    if(!items.length){body.innerHTML=`<p class="empty">${ents.length?"Nothing matches the filter":"No video or music here."}</p>`;return}
    body.innerHTML=(list?`<div class="xrow xhead"><span></span><span>Name</span><span>Type</span><span class="r">Size</span><span class="r">Modified</span></div>`:"")+
     items.map(e=>{
      const full=e.vloc||joinLoc(loc,e.name),sel=!e.dir&&full===pick,sz=e.dir?(e.tree?bytes(e.tree):""):bytes(e.size||0),fb=e.dir||e.dev?"":esc(xfPage(z,e));
      return list
       ?`<div class="xrow xt${sel?" sel":""}" data-wtit="${esc(e.name)}" data-wtv="${esc(e.vloc||"")}" ${e.dir?'data-wtd="1"':""} title="${esc(e.name)}"><span class="xic" data-f="${fb}">${iconHTML(e,z)}</span><span class="ell">${esc(e.name)}</span><span class="muted ell">${e.dev?"Device":e.share?"Shared folder":e.dir?"Folder":esc(fext(e.name).toUpperCase()||"File")}</span><span class="r muted">${sz}</span><span class="r muted">${e.mod?day(e.mod):""}</span></div>`
       :`<div class="xtile xt${sel?" sel":""}" data-wtit="${esc(e.name)}" data-wtv="${esc(e.vloc||"")}" ${e.dir?'data-wtd="1"':""} title="${esc(e.name)}${sz?" · "+sz:""}"><span class="xic" style="height:${z}px" data-f="${fb}">${iconHTML(e,z)}</span><span class="xnm">${esc(e.name)}</span></div>`;
     }).join("");
    syncThumbs();
   };
   const load=async()=>{
    const my=++gen,myLoc=loc;err="";cached=false;vthumbs=false;
    const p=myLoc?myLoc.split("/"):[];
    if(!myLoc){loading=false;ents=(fr.nodes||[]).filter(n=>n.online&&n.folders&&n.folders.length).map(n=>({name:n.name,dir:true,vloc:"n/"+n.id,dev:devOf(n.id)}));drawBody();return}
    if(p[0]==="n"&&p.length===2){const n=(fr.nodes||[]).find(x=>x.id===p[1]);loading=false;ents=(n?n.folders:[]).map(f=>({name:f,dir:true,vloc:`n/${p[1]}/${f}`,share:1,sys:isSysRoot(n,f)}));drawBody();return}
    loading=true;ents=[];drawBody();
    try{
     const res=await api("/api/fs/list?loc="+encodeURIComponent(myLoc));
     if(my!==gen||loc!==myLoc)return;
     loading=false;cached=!!res.cached;vthumbs=!!res.vthumbs;
     const all=(res.entries||[]).filter(sysFilter(locNas(myLoc)));
     const ds=all.filter(x=>x.dir).sort((a,b)=>a.name.localeCompare(b.name,undefined,{numeric:true,sensitivity:"base"}));
     const fs=all.filter(x=>!x.dir&&wtMedia(x.name)).sort((a,b)=>a.name.localeCompare(b.name,undefined,{numeric:true,sensitivity:"base"}));
     ents=ds.concat(fs);
    }catch(x){if(my!==gen)return;loading=false;err=x.message||"Could not load folder";ents=[]}
    drawBody();
   };
   const goLoc=(next,noHist)=>{
    if(next===loc){stopThumbs();load();return}
    if(!noHist){hist.push(loc);if(hist.length>50)hist.shift();fwd=[]}
    stopThumbs();loc=next;filter="";q.value="";load();
   };
   const goUp=()=>{const p=loc.split("/");if(!loc)return;if(p[0]==="n"&&p.length===3){goLoc("n/"+p[1]);return}if(p[0]==="n"&&p.length===2){goLoc("");return}goLoc(p.slice(0,-1).join("/"))};
   xw.addEventListener("click",e=>{
    const b=e.target.closest("[data-wtp]");if(b&&!b.disabled){e.preventDefault();const k=b.dataset.wtp;
     if(k==="back"){if(hist.length){fwd.push(loc);goLoc(hist.pop(),true)}}
     else if(k==="fwd"){if(fwd.length){hist.push(loc);goLoc(fwd.pop(),true)}}
     else if(k==="up")goUp();else if(k==="home")goLoc("");else if(k==="refresh"){stopThumbs();load()}
     else if(k==="list"||k==="grid"){view=k;if(k==="list")stopThumbs();drawBody()}
     else if(k==="zin"){zoom=XZ[Math.min(XZ.length-1,xfZi(zoom)+1)][0];drawBody()}
     else if(k==="zout"){zoom=XZ[Math.max(0,xfZi(zoom)-1)][0];drawBody()}
     return}
    const g=e.target.closest("[data-wtgo]");if(g){e.preventDefault();goLoc(g.dataset.wtgo);return}
    const it=e.target.closest("[data-wtit]");if(!it)return;e.preventDefault();
    if(it.dataset.wtd)return;
    pick=joinLoc(loc,it.dataset.wtit);
    body.querySelectorAll(".xt.sel").forEach(x=>x.classList.remove("sel"));
    it.classList.add("sel");
    const pk=stat.querySelector("#wtpk");if(pk)pk.innerHTML="Plays: <b>"+esc(pick.split("/").pop())+"</b>";
   });
   xw.addEventListener("dblclick",e=>{
    const it=e.target.closest("[data-wtit]");if(!it)return;e.preventDefault();
    if(it.dataset.wtd){goLoc(it.dataset.wtv||joinLoc(loc,it.dataset.wtit));return}
    pick=joinLoc(loc,it.dataset.wtit);d.querySelector("#dok").click();
   });
   q.addEventListener("input",()=>{filter=q.value;drawBody()});
   xw.addEventListener("input",e=>{if(e.target&&e.target.id==="wtpzoom"){zoom=XZ[+e.target.value][0];drawBody()}});
   if(onlineNodes.length)load();else drawBody();
  },onOk:(v,d)=>{if(!pick&&!allowNone){toast("Choose a video or music file");return false}const n=d.querySelector("#wtname");if(n)title2=n.value.trim();stopThumbs();return true}});
 stopThumbs();
 if(!r)return null;return askName?{loc:pick,title:title2}:pick}

ACT.watchCreate=async()=>{const p=await wtPick("Create a room","Create room",true,true);if(p===null)return;wtCreate(p.loc,p.title)};
async function wtCreate(loc,title){let rm;try{rm=await api("/api/watch","POST",{loc:loc||"",title:title||"",device:S.me.node},wtHub())}catch(e){toast(e.message,6000);return}
 toast("Room open: "+rm.chan);wtOpen(rm.id)}
// from the media viewer: a room for the file on screen
ACT.watchFile=a=>wtCreate(a);
ACT.watchJoin=a=>wtOpen(a);

// 0.8.0: a room is always a window of its own (the phone app shows it full screen)
function wtOpen(id){if(POP&&POP.kind==="rooms"){location.replace(location.href.split("#")[0]+"#/pop/watch/"+id);location.reload();return}
 if(POP&&POP.kind==="watch"&&WT.w&&WT.w.id===id)return;
 ACT.popOut("watch/"+id)}

function wtLeave(){const W=WT.w;if(!W)return;WT.w=null;W.closed=true;clearInterval(W.t);clearInterval(W.tt);clearInterval(W.ts);clearTimeout(W.startT);document.removeEventListener("keydown",W.keys,true);
 try{localStorage.removeItem("at_wtplay")}catch(e){}
 api("/api/watch/ctl","POST",{id:W.id,op:"leave",device:S.me.node},wtHub()).catch(()=>{});
 if(W.room)api("/api/chat","POST",{chan:W.room.chan,text:"/part",device:S.me.node},wtHub()).catch(()=>{});
 if(MB.wantChan){MB.wantChan="";if(MB.me)ACT.mbBye()}}

function wtExit(){const W=WT.w;if(W){wtMseStop(W);try{W.vid.pause();W.vid.removeAttribute("src");W.vid.load()}catch(e){}}
 wtLeave();
 try{if(document.fullscreenElement)document.exitFullscreen().catch(()=>{})}catch(e){}
 if(POP){if(WV)WV.postMessage("win:close");else{try{window.close()}catch(e){}}return}
 go("activities/media")}

ATD.state("Watch Together room",()=>{const W=WT.w;if(!W)return null;const v=W.vid,r=W.room,i=W.mse&&W.mse.info,p=i&&i.probe;return {file:r&&r.name,roomPlaying:r&&r.playing,video:v?`ready=${v.readyState} net=${v.networkState} err=${v.error?v.error.code+" "+v.error.message:0} t=${v.currentTime.toFixed(1)}`:"none",playback:W.mse?"converted stream":"direct",streamType:i&&i.type,videoMode:i&&i.vm,sourceVideo:p&&p.video&&p.video.codec,sourceAudio:p&&p.audio&&p.audio.codec,encoder:p&&p.vxEnc,lastError:W.lastErr}});
function wtMount(box,id){const W=WT.w={id,box,ver:0,off:0,room:null,seq:0,msgs:[],closed:false,loc:null,roomOpen:false};
 box.innerHTML=`<div class="wtg" id="wtroom">
  <div class="wtv"><div class="wtstage"><video playsinline preload="auto"></video><div class="wtcover"><p class="small"><span class="spin"></span> Joining the room…</p></div></div>
   <div class="wtbar row nowrap">
    <div class="wtbar-left row nowrap">
     <span class="wtbar-grp wthostctl row nowrap hide"><button class="btn sm ghost icon" data-wt="back" aria-label="Back 10 seconds" title="Back 10 seconds (←)">${svg("back",16)}</button><button class="btn sm ghost icon" data-wt="pp" aria-label="Play" title="Play or pause for everyone (Space, or click the picture)">${svg("play",16)}</button><button class="btn sm ghost icon wtfwd" data-wt="fwd" aria-label="Forward 10 seconds" title="Forward 10 seconds (→)">${svg("back",16)}</button></span>
     <span class="small wtpos muted">0:00</span><input type="range" class="wtseek grow" min="0" max="1000" value="0" aria-label="Position" disabled><span class="small muted wtdur">0:00</span>
     <span class="wtbar-grp wtbar-meta row nowrap"><span class="xs muted wtcodec" hidden></span><select class="wtrate hide" aria-label="Speed" title="Speed, for everyone">${[0.5,0.75,1,1.25,1.5,2].map(x=>`<option value="${x}" ${x===1?"selected":""}>${x}×</option>`).join("")}</select></span>
    </div>
    <div class="wtbar-right row nowrap">
     <span class="wtbar-grp wtbar-vol row nowrap"><button class="btn sm ghost icon" data-wt="mute" aria-label="Mute" title="Mute, only for you (M)">${svg("speaker",16)}</button><input type="range" class="wtvol" min="0" max="100" value="100" aria-label="Your volume" title="Your volume, only for you (↑ ↓)"></span>
     <span class="wtbar-grp wtbar-acts row nowrap">
      <button class="btn sm ghost icon wtbm" data-wt="marks" aria-label="Bookmarks" title="Bookmarks">${WT_BM}</button>
      <button class="btn sm ghost icon wthostctl hide" data-wt="media" aria-label="Change what plays" title="Change what plays (from the published folders)">${svg("folder",16)}</button>
      <button class="btn sm ghost icon" data-wt="invite" aria-label="Invite guests" title="Invite guests: a link friends open in a web browser to watch with you, without an account">${svg("userplus",16)}</button>
      <button class="btn sm ghost icon" data-wt="pip" aria-label="Picture in picture" title="Picture in picture">${svg("window",16)}</button>
      <button class="btn sm ghost icon" data-wt="diag" aria-label="Diagnostics" title="Diagnostics: copy or save what went wrong">${svg("info",16)}</button>
      <button class="btn sm ghost icon" data-wt="set" aria-label="Settings" title="Settings: voice, microphone, speakers, push to talk">${svg("settings",16)}</button>
      <button class="btn sm ghost icon" data-wt="full" aria-label="Full screen" title="Full screen (F)">${svg("full")}</button>
     </span>
    </div></div></div>
  <button type="button" class="wtovtab wtovc" data-wt="ovshow" data-ov="chat" title="Show room, chat and voice" aria-label="Show room, chat and voice">${svg("chat",14)}<span class="xs wtovn"></span></button>
  <div class="wts">
   <div class="wtvoice"><div id="wtvoice"></div></div>
   <div class="wtchat"><button type="button" class="wtovx wtfsonly" data-wt="ovhide" data-ov="chat" title="Hide the panel (a small tab brings it back)" aria-label="Hide the panel">${WT_HIDE}</button><div class="wtsh row between"><b class="small ell wtchan"></b><span class="xs muted wtcount"></span></div>
    <div class="wtlog chlog" role="log" aria-live="polite"></div>
    <form class="row nowrap wtsay" autocomplete="off"><input class="wtin" placeholder="Message to the room" maxlength="2000"><button class="btn sm">Send</button></form></div>
   <div class="wtpeople wtroomcard" role="region" aria-label="People in the room"></div>
  </div>
  <button type="button" class="wttab" data-wt="side" aria-expanded="false" aria-label="Chat, voice and people" title="Chat, voice and people">‹</button></div>`;
 // phones (the Android app) and narrow windows: chat, voice and people wait behind a small "<" tab
 const g=box.querySelector(".wtg"),compact=()=>g.classList.toggle("wtc",!g.classList.contains("wtfs")&&(wtPhone()||wtTouchWeb()||box.clientWidth<760));compact();
 new ResizeObserver(compact).observe(box);
 const vid=box.querySelector("video"),cover=box.querySelector(".wtcover"),seek=box.querySelector(".wtseek"),vol=box.querySelector(".wtvol"),rate=box.querySelector(".wtrate"),codecEl=box.querySelector(".wtcodec");W.vid=vid;W.codecEl=codecEl;
 const v0=volLoad();if(!WT_VOLOK)vol.style.display="none";else vid.volume=v0.v/100;vid.muted=v0.m;vol.value=v0.v;
 const setVol=v=>{v=Math.max(0,Math.min(100,Math.round(v)));vol.value=v;vid.volume=v/100;vid.muted=v===0;volSave(v,vid.muted);box.querySelector("[data-wt=mute]").style.opacity=vid.muted?.45:1};box.querySelector("[data-wt=mute]").style.opacity=vid.muted?.45:1;
 vol.oninput=()=>setVol(+vol.value);
 vid.addEventListener("timeupdate",()=>{box.querySelector(".wtpos").textContent=wtFmt(vid.currentTime);if(vid.duration&&!W.dragging)seek.value=Math.round(1000*vid.currentTime/vid.duration)});
 vid.addEventListener("loadedmetadata",()=>{box.querySelector(".wtdur").textContent=wtFmt(vid.duration);wtFollow(W,true);if(!W.mse)wtCodecShow(codecEl,null,W.room&&W.room.name);if(WV)wtNoPicture(box.querySelector(".wtstage"),vid,W.room&&wtAudio(W.room.name))});
 // 0.8.7: what the player cannot open is converted as it plays (wtMse); the error shows when that fails too
 const wtErr=m=>{W.lastErr=m;if(!W.room||!W.room.loc)return;cover.style.display="";cover.innerHTML=`<p class="small crit">This file cannot be played here${m?": "+esc(m):""}.</p>${W.room.amHost?`<button class="btn sm" data-wt="media">${svg("folder",14)}Choose another file</button>`:""}`};
 W.err=wtErr;
 vid.addEventListener("error",()=>{if(!W.room||!W.room.loc||!vid.getAttribute("src"))return;if(wtUnplayable(W,vid,W.room.loc,wtErr,h=>{cover.style.display="";cover.innerHTML=h},{onInfo:i=>wtCodecShow(codecEl,i,W.room&&W.room.name)}))return;wtErr(WT_MSC?vid.error&&vid.error.message:WT_NOMSE)});
 wtSilent(vid,(t,k)=>{if(W.room&&W.room.loc)wtUnplayable(W,vid,W.room.loc,wtErr,h=>{cover.style.display="";cover.innerHTML=h},{[k]:true,start:t,onInfo:i=>wtCodecShow(codecEl,i,W.room&&W.room.name)})},()=>W.room&&wtAudio(W.room.name));
 // the host's own actions go to everyone. 0.8.2: the host's player does not act on its own either:
 // the room answers with the new timeline and every player, the host's too, follows it (wtFollow)
 const ctl=(op,extra)=>{if(!W.room||!W.room.amHost)return Promise.resolve();return api("/api/watch/ctl","POST",Object.assign({id,op,pos:vid.currentTime,device:S.me.node},extra||{}),wtHub()).then(r=>{if(r&&r.id)wtApply(W,r)}).catch(e=>toast(e.message))};
 W.ctl=ctl;
 // played or paused from outside the bar (picture-in-picture, media keys): for everyone, when it is the host
 vid.addEventListener("play",()=>{if(Date.now()-(W.progAt||0)>500&&W.room&&W.room.amHost&&!W.room.playing)ctl("play")});
 vid.addEventListener("pause",()=>{if(Date.now()-(W.progAt||0)>500&&!vid.ended&&W.room&&W.room.amHost&&W.room.playing)ctl("pause")});
 seek.addEventListener("input",()=>{W.dragging=true});seek.addEventListener("change",()=>{W.dragging=false;if(W.room&&W.room.amHost&&vid.duration)ctl("seek",{pos:vid.duration*seek.value/1000})});
 rate.onchange=()=>ctl("rate",{rate:+rate.value});
 let toldHost=0;const hostOnly=()=>{if(Date.now()-toldHost>6000){toldHost=Date.now();toast(W.room?esc(W.room.host)+" hosts the room and plays, pauses and seeks for everyone":"Only the host plays and pauses")}};
 const who=b=>(W.room&&W.room.members.find(m=>m.nick===b.dataset.nick))||null;
 const act={
  pp:()=>{if(!W.room||!W.room.loc)return;if(!W.room.amHost)return hostOnly();if(W.room.playing){W.progAt=Date.now();vid.pause();ctl("pause")}else ctl("play")},
  back:()=>{if(!W.room||!W.room.amHost)return hostOnly();ctl("seek",{pos:Math.max(0,vid.currentTime-10)})},
  fwd:()=>{if(!W.room||!W.room.amHost)return hostOnly();ctl("seek",{pos:Math.min(vid.duration||1e9,vid.currentTime+10)})},
  // 0.8.2: the people overlay: the host hands the room on, or removes someone
  mkhost:async b=>{const m=who(b);if(!m||!W.room.amHost)return;if(await confirmDo(`Make ${esc(m.nick.split("@")[0])} the host? They will play, pause and choose what plays for everyone; you will follow like the others.`,"Make host"))ctl("host",{nick:m.nick})},
  kick:async b=>{const m=who(b);if(!m||!W.room.amHost)return;if(await confirmDo(`Remove ${esc(m.nick.split("@")[0])} from the room? They leave its picture, chat and voice, and cannot come back to this room.`,"Remove",true,true))ctl("kick",{nick:m.nick})},
  mute:()=>{vid.muted=!vid.muted;volSave(+vol.value,vid.muted);box.querySelector("[data-wt=mute]").style.opacity=vid.muted?.45:1},
  full:()=>wtFull(g),
  pip:()=>{if(POP&&popPixel()){popMini(true,vid);return}if(document.pictureInPictureElement)document.exitPictureInPicture().catch(()=>{});else if(vid.requestPictureInPicture)vid.requestPictureInPicture().catch(e=>toast(e.message))},
  marks:()=>wtMarks(W),
  invite:()=>wtInvite(W),diag:()=>ATD.open("Watch Together"),
  set:()=>ACT.mbAudio(null,null,true,{noShare:true}),
  media:async()=>{if(!W.room||!W.room.amHost)return hostOnly();const p=await wtPick("Change what plays","Play this",false);if(!p)return;
   try{await api("/api/watch/ctl","POST",{id,op:"media",loc:p,device:S.me.node},wtHub())}catch(e){toast(e.message)}},
  go:()=>{cover.style.display="none";const p=vid.play();if(p&&p.catch)p.catch(()=>{});wtFollow(W,true)},
  end:async()=>{if(!await confirmDo("End the room for everyone?","End room",true))return;
   try{await api("/api/watch/ctl","POST",{id,op:"end",device:S.me.node},wtHub())}catch(e){toast(e.message);return}
   wtExit()},
  side:b=>{const o=g.classList.toggle("open");b.textContent=o?"›":"‹";b.setAttribute("aria-expanded",o)},
  roomtog:()=>{W.roomOpen=!W.roomOpen;wtPeople(W,true)},
  voice:()=>wtVoiceJoin(),voicebye:()=>wtVoiceLeave(),
  // 0.8.2b: in full screen the single card-stack sidebar tucks away to an edge tab and back
  ovhide:b=>wtOverlay(g,b.dataset.ov,true),ovshow:b=>wtOverlay(g,b.dataset.ov,false)};
 wtOverlay(g);
 box.addEventListener("click",e=>{const b=e.target.closest("[data-wt]");if(!b)return;e.preventDefault();const f=act[b.dataset.wt];if(f)f(b)});
 // a click on the picture plays or pauses (the host's); double-click toggles fullscreen
 {let clkT=0;vid.addEventListener("click",()=>{if(clkT)return;clkT=setTimeout(()=>{clkT=0;act.pp()},220)});vid.addEventListener("dblclick",e=>{if(clkT){clearTimeout(clkT);clkT=0}e.preventDefault();act.full()})}
 wtPpSync(vid,box.querySelector("[data-wt=pp]"));
 // keys, while this window is in front and no text box has the focus
 W.keys=e=>{if(W.closed)return;
  // 0.8.2b: Alt+Enter, as in other players, while this window has the focus
  if(e.altKey&&!e.ctrlKey&&!e.metaKey&&e.key==="Enter"&&!document.querySelector("dialog[open]")){e.preventDefault();e.stopPropagation();act.full();return}
  if(e.ctrlKey||e.altKey||e.metaKey)return;wtIdle();const t=e.target;if(t&&t.closest&&t.closest("input:not([type=range]),textarea,select,[contenteditable=true]"))return;if(document.querySelector("dialog[open]"))return;
  const k=e.code;if(k==="Space"&&MBDEV&&MBDEV.ptt==="Space")return; // push to talk wins
  const m={Space:"pp",KeyK:"pp",ArrowLeft:"back",ArrowRight:"fwd",KeyM:"mute",KeyF:"full"}[k];
  if(m){e.preventDefault();act[m]();return}
  if(k==="ArrowUp"||k==="ArrowDown"){e.preventDefault();setVol(+vol.value+(k==="ArrowUp"?5:-5));toast("Volume "+vol.value+"%",900);return}
  if(k==="KeyB"){e.preventDefault();wtMarks(W,true)}};
 document.addEventListener("keydown",W.keys,true);
 // full screen: chat and voice float over the picture, faint until the pointer is over them
 const wtIdle=wtFsWire(g,vid,()=>W.closed,compact);
 box.querySelector(".wtsay").onsubmit=e=>{e.preventDefault();const i=box.querySelector(".wtin"),t=i.value.trim();if(!t||!W.room)return;i.value="";
  api("/api/chat","POST",{chan:W.room.chan,text:t,device:S.me.node},wtHub()).catch(x=>toast(x.message))};
 addEventListener("beforeunload",()=>{if(!WT.w||WT.w.closed)return;const h={"X-AT":"1","Content-Type":"application/json"};if(wtHub()!==S.me.node)h["X-AT-Node"]=wtHub();
  try{fetch("/api/watch/ctl",{method:"POST",keepalive:true,credentials:"same-origin",headers:h,body:JSON.stringify({id,op:"leave",device:S.me.node})})}catch(e){}
  if(W.room)try{fetch("/api/chat",{method:"POST",keepalive:true,credentials:"same-origin",headers:h,body:JSON.stringify({chan:W.room.chan,text:"/part",device:S.me.node})})}catch(e){}});
 wtVoiceDraw();wtRoomLoop(W);wtClock(W);W.t=setInterval(()=>wtVoiceHeal(W),2500);W.ts=setInterval(()=>wtFollow(W,false),500);W.tt=setInterval(()=>{wtPeople(W);wtVoicePeople()},300)}
const wtVol=()=>volLoad().v;

// 0.8.2: full screen for a player (g: its .wtg). The picture fills the screen; the controls, overlays
// and the pointer hide after 3 quiet seconds of playback; moving the pointer, a click or a key brings
// them back. They stay while paused or while the pointer is over them. Gives back the "wake" function.
function wtFsWire(g,vid,closed,changed){let t=0;
 const idle=()=>{g.classList.remove("wtidle");clearTimeout(t);if(!g.classList.contains("wtfs"))return;
  t=setTimeout(()=>{if(closed()||!g.isConnected||!g.classList.contains("wtfs")||vid.paused)return;
   const a=document.activeElement;if(g.querySelector(".wtbar:hover,.wtpeople:hover,.wtbmp:hover,.wtchat:hover,.wtvoice:hover,.wtovtab:hover,.wtchat:focus-within,.wtpeople:focus-within")||(a&&a.matches&&a.matches("select")))return idle();
   g.classList.add("wtidle")},3000)};
 const fs=()=>{if(!g.isConnected){document.removeEventListener("fullscreenchange",fs);document.removeEventListener("webkitfullscreenchange",fs);return}const on=(document.fullscreenElement||document.webkitFullscreenElement)===g;g.classList.toggle("wtfs",on);g.querySelectorAll("[data-wt=full],[data-ws=full]").forEach(b=>{b.innerHTML=on?svg("exitfull"):svg("full");b.setAttribute("aria-label",on?"Leave full screen":"Full screen");b.title=on?"Leave full screen (F or Esc)":"Full screen (F)"});if(changed)changed();idle()};
 document.addEventListener("fullscreenchange",fs);document.addEventListener("webkitfullscreenchange",fs);fsExitBtn(g);
 ["pointermove","pointerdown","wheel"].forEach(x=>g.addEventListener(x,idle,{passive:true}));
 vid.addEventListener("play",idle);vid.addEventListener("pause",idle);
 return idle}
// 0.8.8: the play/pause button shows what the video is really doing. It used to change only on the
// play and pause events, so a player that opened with "autoplay" showed Pause while the browser held
// the video back (autoplay refused, still loading, or a stream swapped in), most often on the first open.
// Now it is drawn from vid.paused on every event that can change it, and checked twice a second.
function wtPpSync(vid,b){if(!b)return;let was=null;
 const draw=()=>{if(!b.isConnected){clearInterval(t);return}const p=vid.paused||vid.ended;if(p===was)return;was=p;b.innerHTML=svg(p?"play":"pause",16);b.setAttribute("aria-label",p?"Play":"Pause")};
 ["play","playing","pause","ended","emptied","loadstart","loadedmetadata","canplay","waiting","error","abort"].forEach(x=>vid.addEventListener(x,draw));
 const t=setInterval(draw,500);draw()}
const wtFull=g=>{const fe=document.fullscreenElement||document.webkitFullscreenElement;if(fe){(document.exitFullscreen||document.webkitExitFullscreen).call(document);return}
 const f=g.requestFullscreen||g.webkitRequestFullscreen,v=g.querySelector("video");if(f){try{const p=f.call(g);if(p&&p.catch)p.catch(()=>{if(v&&v.webkitEnterFullscreen)v.webkitEnterFullscreen()})}catch(e){}return}
 if(v&&v.webkitEnterFullscreen)try{v.webkitEnterFullscreen()}catch(e){}}; // iPhone: the video's own full screen

// 0.8.2b: which overlays are tucked away (people, chat, voice), remembered on this computer
function wtOverlay(g,k,hide){let s={};try{s=JSON.parse(localStorage.getItem("at_wtov")||"{}")}catch(e){}
 if(k){s[k]=!!hide;try{localStorage.setItem("at_wtov",JSON.stringify(s))}catch(e){}}
 ["people","chat","voice"].forEach(x=>g.classList.toggle("ovh-"+x,!!s[x]))}

// 0.8.2b: the Windows app's "graphics card decodes video" setting, in the players too (it was only in a
// remote screen's settings). On unless turned off (some drivers hung the remote screen with it, then turn it off); HEVC
// (H.265) video has no other decoder in the app's browser: off, such a file plays its sound and no picture.
const wtHw=()=>{try{const v=localStorage.getItem("at_hwdec");return window.AT_DESKTOP==="linux"?v==="1":v!=="0"}catch(e){return false}};
function wtHwSet(on){try{localStorage.setItem("at_hwdec",on?"1":"0")}catch(e){}if(WV)WV.postMessage("win:hwdecode:"+(on?1:0));if(POP&&WV){WV.postMessage("win:reopen");return}if(WV&&window.AT_DESKTOP!=="linux"){toast("Open in a pop-out window to apply without restarting.");return}wvRestartAsk()}
// 0.8.2: video decoding changes (and newly installed Windows video extensions) apply only to a new
// browser: the app closes completely and opens again (a page reload or the service restart is not enough)
async function wvRestartAsk(why){if(!WV)return;const r=await dialog({title:"Restart the app?",ok:"Restart now",cancel:"Later",body:`<p>${esc(why||"This applies once the app restarts.")} The app closes completely and opens again in a few seconds.</p><p class="xs muted">Later: tray icon › Restart the tray app.</p>`});if(r)WV.postMessage("win:relaunch")}
// The window asking may not be one that plays video: only a video pop-out decodes with the graphics
// card, so elsewhere (the main window, where Voice settings opens) the browser says no to HEVC even
// with the extensions installed. So a "no" here is not "not installed": the app is asked for that.
const wtVideoWin=()=>!!POP&&["screen","shortcut","phone","media","watch"].includes(POP.kind);
// ext: the extensions are installed (null: the app did not say); [badge, good, advice]
const wtHevcState=(ok,ext,hw,videoWin)=>ok?["Hardware ready",true,""]
 :ext===false?["Not installed",false,"store"]
 :ext===null?["Could not check",false,""]
 :!hw?["Turn on graphics card decoding",false,""]
 :!videoWin?["Ready in video pop-outs",true,""]
 :["Not supported here",false,"The HEVC Video Extensions are installed. If Action Tunnel was not restarted since, restart it. Otherwise this graphics card cannot decode H.265."];
const wtHevcStore=()=>`<p>Install the Windows <b>HEVC Video Extensions</b> codec so H.265 streams show video instead of audio only. Restart the pop-out window after installing.</p><div class="vkvshevcact"><a class="btn sm" href="https://apps.microsoft.com/detail/9nmzlz57r3t7" target="_blank" rel="noopener noreferrer" data-hevc-store>Get on Microsoft Store</a><button type="button" class="btn sm mono" data-hevc-winget title="Copy winget install command">winget install 9NMZLZ57R3T7</button><span class="vkvsprice">~$0.99 · Microsoft</span></div>`;
const wtHwHtml=()=>{if(!WV||window.AT_DESKTOP==="linux")return"";const ok=wtHevcOk();
 const tip="Needed for HEVC (H.265) videos, which otherwise play their sound with no picture. Off by default: with some graphics drivers it hangs remote screens. The same setting as in a remote screen's settings.";
 return `<div class="vkvscard"><div class="vkvshead"><b>${svg("monitor",14)}Video Playback</b><span class="xs muted">Watching</span></div>
  <div class="vkvsvidrow"><label class="vkvsvidchk"><input type="checkbox" id="wthw" ${wtHw()?"checked":""}><span>Graphics card decodes video <span class="xs muted">(${POP?"reopens window":"in pop-out windows"})</span></span></label>${VK.tip(tip)}</div>
  <div class="vkvsstatus"><span>HEVC (H.265) playback</span><span class="vkvsbadge ${ok?"ok":""}" data-hevc-badge>${ok?"Hardware ready":"Checking…"}</span></div>
  <div class="vkvshevc" data-hevc-help hidden></div></div>`};
const wtHevcOk=()=>{try{return !!(window.MediaSource&&MediaSource.isTypeSupported('video/mp4; codecs="hvc1.1.6.L93.B0"'))}catch(e){return false}};
function wtHwWire(d){const ask=wtHevcOk()?Promise.resolve(true):wvAsk("hevc").then(x=>x==="1",()=>null);
 const show=async()=>{const ext=await ask,badge=d.querySelector("[data-hevc-badge]"),help=d.querySelector("[data-hevc-help]");if(!badge||!help)return;
  const [text,good,advice]=wtHevcState(wtHevcOk(),ext,wtHw(),wtVideoWin());
  badge.textContent=text;badge.className="vkvsbadge "+(good?"ok":"warn");help.hidden=!advice;
  help.innerHTML=advice==="store"?wtHevcStore():advice?`<p>${advice}</p>`:"";
  const st=help.querySelector("[data-hevc-store]");if(st&&WV)st.onclick=e=>{e.preventDefault();WV.postMessage("win:hevcstore:paid")};
  const wg=help.querySelector("[data-hevc-winget]");if(wg)wg.onclick=async e=>{e.preventDefault();try{await navigator.clipboard.writeText("winget install 9NMZLZ57R3T7");wg.textContent="Copied";setTimeout(()=>{wg.textContent="winget install 9NMZLZ57R3T7"},1500)}catch(_){toast("winget install 9NMZLZ57R3T7")}}};
 const c=d.querySelector("#wthw");if(c)c.onchange=()=>{wtHwSet(c.checked);show()};
 show()}
// a video that loads with sound and no picture: its format cannot be decoded here; say why, and how.
// 0.8.2: in the Windows app that is HEVC (H.265) without Microsoft's HEVC Video Extensions, or with
// the graphics card not decoding video: say which, with the button for it.
async function wtNoPicture(stage,vid,audio){const old=stage.querySelector(".wtnovid");if(old)old.remove();if(audio||!vid.src||vid.videoWidth>0||vid.error)return;
 const n=document.createElement("div");n.className="wtnovid";n.addEventListener("click",e=>e.stopPropagation());
 const ext=WV?await wvAsk("hevc").then(x=>x==="1",()=>true):true,hw=wtHw();
 if(vid.videoWidth>0||stage.querySelector(".wtnovid"))return;
 let tips="";
 if(!WV)tips=`<p class="xs muted">Open it in the Windows app, or convert it to H.264.</p>`;
 else if(window.AT_DESKTOP==="linux")tips=ext?`<p class="xs muted">This computer cannot decode this video. Right-click it in Files and open it in a player on this PC.</p>`:`<p class="xs muted">Install the HEVC decoder (<code>sudo apt install gstreamer1.0-libav</code>), then restart the app and play this again.</p><button type="button" class="btn sm" data-nv="restart">Restart the app</button>`;
 else{
  if(!ext)tips+=`<p class="xs muted">Windows needs Microsoft's <b>HEVC Video Extensions</b> for this (about $1 in the Microsoft Store). The free "from Device Manufacturer" edition installs only on PCs whose maker includes it. Install it, then restart the app and play this again.</p><div class="row"><button type="button" class="btn sm pri" data-nv="paid">Open Microsoft Store</button><button type="button" class="btn sm ghost" data-nv="store" title="Installs only on PCs whose maker includes it">Free edition</button><button type="button" class="btn sm ghost" data-nv="restart">Restart the app</button></div>`;
  if(!hw)tips+=`<p class="xs muted">The graphics card must also decode video; it applies after Action Tunnel restarts.</p><button type="button" class="btn sm${ext?" pri":""}" data-nv="hw">Use the graphics card</button>`;
  if(ext&&hw)tips=`<p class="xs muted">The HEVC Video Extensions are installed and the graphics card decodes video. If the app was not restarted since either changed, restart it. Otherwise this graphics card cannot decode this video: right-click it in Files and open it in a player on this PC.</p><button type="button" class="btn sm" data-nv="restart">Restart the app</button>`}
 n.innerHTML=`<p class="small"><b>Sound, but no picture.</b> This video's format, most likely HEVC (H.265), cannot be decoded by ${WV?"the app":"this browser"} as it is set up.</p>`+tips+`<button type="button" class="btn sm ghost wtnox" aria-label="Close" title="Close">${svg("x",14)}</button>`;
 n.querySelectorAll("[data-nv]").forEach(b=>b.onclick=e=>{e.stopPropagation();const v=b.dataset.nv;
  if(v==="hw"){wtHwSet(true);return}if(v==="restart"){WV.postMessage("win:relaunch");return}
  else WV.postMessage("win:hevcstore"+(v==="paid"?":paid":""))});
 n.querySelector(".wtnox").onclick=e=>{e.stopPropagation();n.remove()};
 stage.appendChild(n);if(WV&&!ext&&window.AT_DESKTOP!=="linux")wtHevcCheck()}

// ---------- 0.8.2: questions to the Windows app (its answer comes back as "kind:id:value") ----------
const WVASK={n:0,w:{}};
if(WV)WV.addEventListener("message",e=>{const m=typeof e.data==="string"&&/^(hevc|players|pickexe|openwith):(\d+):([\s\S]*)$/.exec(e.data);if(!m)return;const f=WVASK.w[m[2]];if(f){delete WVASK.w[m[2]];f(m[3])}});
function wvAsk(cmd,arg){return new Promise((res,rej)=>{if(!WV)return rej(new Error("only in the Windows app"));const id=String(++WVASK.n);WVASK.w[id]=res;
 setTimeout(()=>{if(WVASK.w[id]){delete WVASK.w[id];rej(new Error("The Windows app did not answer; it may need updating"))}},cmd==="pickexe"?600000:15000);
 WV.postMessage(arg===undefined?`win:${cmd}:${id}`:`win:${cmd}:`+JSON.stringify(Object.assign({id},arg)))})}

// 0.8.2: the first time an HEVC video plays with no picture, offer Microsoft's HEVC Video
// Extensions if they are missing. "Not now" holds until the next version of the app.
async function wtHevcCheck(){if(!WV||typeof POP!=="undefined"&&POP)return;const ver=(S.status&&S.status.version)||"";
 try{if(localStorage.getItem("at_hevc_no")===ver)return}catch(e){}
 let ok;try{ok=await wvAsk("hevc")==="1"}catch(e){return}
 if(ok)return;
 const r=await dialog({title:"Play HEVC videos in the app",ok:"Open Microsoft Store",cancel:"Not now",
  body:`<p>Most phone videos are HEVC (H.265). The app plays them with Microsoft's <b>HEVC Video Extensions</b>, which this PC does not have yet.</p>
   <ol class="small"><li>Choose <b>Open Microsoft Store</b>, then <b>Buy</b> on "HEVC Video Extensions" (about $1).</li>
   <li>The free "HEVC Video Extensions from Device Manufacturer" is the same thing, but the Store installs it only on PCs whose maker includes it; elsewhere it says "This app will not work on your device". <b>Free edition</b> opens it in case yours is one.</li>
   <li>When it is installed, choose <b>Restart the app</b> in the player (or tray icon › Restart the tray app). The app closes completely and opens again.</li></ol>
   ${wtHw()?"":`<label class="row small"><input type="checkbox" name="hw" checked> Also let the graphics card decode video (needed for HEVC)</label>`}
   <p class="xs muted">"Not now" asks again after the next update of Action Tunnel.</p>`,
  extra:`<button class="btn ghost" type="button" id="hevcfree">Free edition</button>`,
  init:d=>{const b=d.querySelector("#hevcfree");if(b)b.onclick=e=>{e.preventDefault();WV.postMessage("win:hevcstore")}}});
 if(!r){try{localStorage.setItem("at_hevc_no",ver)}catch(e){}return}
 WV.postMessage("win:hevcstore:paid");if(r.hw&&!wtHw())wtHwSet(true)}

// 0.8.2: Files › right-click › Open in an app on this PC: VLC or another player plays the file
// from here (seeking works); the Windows app passes it on with this window's sign-in.
function wtOpenWithMap(){try{return JSON.parse(localStorage.getItem("at_openwith_map")||"{}")||{}}catch(e){return {}}}
function wtOpenWithSaved(name){const m=wtOpenWithMap(),ext=fext(name).toLowerCase();return (ext&&m[ext])||(fkind(name)==="video"&&m["*video"])||""}
function wtOpenWithSave(name,exe,remember,allVideo){const m=wtOpenWithMap(),ext=fext(name).toLowerCase();if(allVideo)m["*video"]=exe;if(remember&&ext)m[ext]=exe;try{localStorage.setItem("at_openwith_map",JSON.stringify(m))}catch(e){}}
async function wtOpenWith(loc,name,opts){
 const ext=fext(name).toLowerCase(),isVid=fkind(name)==="video";
 if(!(opts&&opts.choose)){const saved=wtOpenWithSaved(name);if(saved){const err=await wvAsk("openwith",{loc,name,exe:saved}).catch(e=>e.message);toast(err?"Could not open it: "+err:"Opening in "+saved.split(/[\\/]/).pop(),err?6000:3000);return}}
 let list=[];try{list=JSON.parse(await wvAsk("players"))||[]}catch(e){toast(e.message,5000);return}
 let last="";try{last=wtOpenWithSaved(name)||localStorage.getItem("at_openwith")||""}catch(e){}
 if(last&&!list.some(p=>p.exe===last))list.push({name:last.split(/[\\/]/).pop().replace(/\.exe$/i,""),exe:last});
 const pick=async(exe,rem,allVid)=>{try{localStorage.setItem("at_openwith",exe)}catch(e){}if(rem||allVid)wtOpenWithSave(name,exe,rem,allVid);const err=await wvAsk("openwith",{loc,name,exe}).catch(e=>e.message);toast(err?"Could not open it: "+err:"Opening in "+exe.split(/[\\/]/).pop(),err?6000:3000)};
 const r=await dialog({title:"Open in an app on this PC",ok:list.length?"Open":"",cancel:"Cancel",
  body:`<p class="small muted">${esc(name)}</p>`+(list.length?`<div class="col">${list.map((p,i)=>`<label class="row small"><input type="radio" name="exe" value="${esc(p.exe)}" ${p.exe===last||!last&&i===0?"checked":""}> ${esc(p.name)} <span class="xs muted">${esc(p.exe)}</span></label>`).join("")}</div>`
   :`<p class="small">No video player was found on this PC (VLC, MPC-HC, MPC-BE, PotPlayer, mpv). Install one, or choose its program.</p>`)+
   `<div class="col" style="margin-top:10px;gap:6px">${ext?`<label class="chk small"><input type="checkbox" name="remember"><span>Remember this app for <b>.${esc(ext)}</b> files</span></label>`:""}${isVid?`<label class="chk small"><input type="checkbox" name="allvideo"><span>Apply to all video files</span></label>`:""}</div>`,
  extra:`<button class="btn ghost" type="button" id="owpick">Choose another program…</button>`,
  init:d=>{d.querySelector("#owpick").onclick=async e=>{e.preventDefault();const rem=!!(d.querySelector('[name="remember"]')||{}).checked,allVid=!!(d.querySelector('[name="allvideo"]')||{}).checked;const p=await wvAsk("pickexe").catch(()=>"");if(p){d.querySelector("[data-close]").click();pick(p,rem,allVid)}}}});
 if(r&&r.exe)pick(r.exe,!!r.remember,!!r.allvideo)}

// ---------- 0.8.7: files the player cannot open (AVI, MKV…) ----------
// The Windows app's player (WebView2) and browsers open MP4 and WebM only. For anything else, the
// device turns the file into MP4 as it plays (/api/fs/play, with ffmpeg: copied where the player
// takes the picture or sound as it is, converted where not) and the player is fed through Media
// Source. The file's own timestamps are kept, so currentTime, duration and seeking work as with
// a file the player opens itself, and Watch Together needs nothing else. A seek outside what has
// arrived starts the stream again from there.
// opt.start plays from there (a switch while playing); opt.sound only switches when the file
// has a sound the player could not decode (see wtSilent), and leaves the player alone otherwise.
function wtMse(vid,loc,fail,opt){opt=opt||{};
 const base="/api/fs/play?loc="+encodeURIComponent(loc);let gen=0,ctrl=null,url="",stopped=false,want=-1,stallT=0,maxEnd=0;
 const sleep=ms=>new Promise(ok=>setTimeout(ok,ms));
 const cutNote=on=>{const box=vid.parentNode;if(!box)return;let n=box.querySelector(":scope>.cutnote");if(!on){if(n)n.remove();return}if(n)return;n=document.createElement("div");n.className="cutnote";n.setAttribute("role","status");n.textContent="The connection is dropping. Trying again…";n.style.cssText="position:absolute;left:50%;top:12px;transform:translateX(-50%);z-index:3;padding:6px 12px;border-radius:8px;background:rgba(0,0,0,.8);color:#fff;font-size:13px;white-space:nowrap;pointer-events:none";box.appendChild(n)};
 const ctl={stop(){stopped=true;cutNote(false);gen++;if(ctrl)ctrl.abort();vid.removeEventListener("seeking",onSeek);vid.removeEventListener("waiting",onStall);if(url)URL.revokeObjectURL(url)}};
 let sb=null,ms=null,vm="",am="",ac="";
 // WebKitGTK (the Linux/Pi app) clears "updating" before it fires the last job's updateend, so
 // an append can start in between and that late updateend then arrives while it runs: wait until
 // the buffer is really free, not just for the next updateend.
 const wait=async()=>{while(sb&&sb.updating)await new Promise(ok=>sb.addEventListener("updateend",ok,{once:true}))};
 const has=t=>{if(!sb)return false;const b=sb.buffered;for(let i=0;i<b.length;i++)if(t>=b.start(i)-0.3&&t<b.end(i)-0.3)return true;return false};
 const ahead=()=>{const b=sb.buffered,t=vid.currentTime;for(let i=0;i<b.length;i++)if(t>=b.start(i)-0.5&&t<=b.end(i))return b.end(i)-t;return 0};
 const onSeek=()=>{if(!stopped&&!has(vid.currentTime)&&Math.abs(vid.currentTime-want)>1)run(vid.currentTime)};
 // ManagedMediaSource (iPhone) may throw buffered parts away when memory is short: a player stuck
 // waiting on a time it had and no longer has starts the stream again from there
 const onStall=()=>{if(stopped||!sb||maxEnd<vid.currentTime+1||has(vid.currentTime)||Date.now()-stallT<4000)return;stallT=Date.now();run(vid.currentTime)};
 // a download cut on the way (not the file, not the decoder): ask again from where the picture is,
 // once what has arrived is nearly played, for as long as it takes; the picture stays as it was
 let cuts=0;
 async function again(my,e){if(my!==gen||stopped)return;cuts++;console.warn("connection cut",e);cutNote(true);
  await sleep(Math.min(8000,1000*cuts));while(my===gen&&!stopped&&vid.isConnected&&ahead()>5)await sleep(500);
  if(my===gen&&!stopped&&vid.isConnected)run(vid.currentTime)}
 async function run(t){const my=++gen;want=t;maxEnd=0;if(ctrl)ctrl.abort();ctrl=new AbortController();const sig=ctrl.signal;
  await wait();if(my!==gen)return;
  if(ms.readyState==="open"){try{sb.abort()}catch(e){}}
  if(sb.buffered.length){try{sb.remove(0,Infinity)}catch(e){}await wait();if(my!==gen)return}
  let resp;try{resp=await fetch(`${base}&v=${vm}&a=${am}${ac?"&ac="+encodeURIComponent(ac):""}&t=${Math.max(0,t).toFixed(3)}`,{credentials:"same-origin",signal:sig})}catch(e){if(e.name!=="AbortError")again(my,e);return}
  if(!resp.ok){let j={};try{j=await resp.json()}catch(e){}if(my===gen)fail(Object.assign(new Error(j.error||"Request failed ("+resp.status+")"),{data:j}));return}
  const rd=resp.body.getReader();
  try{
   for(;;){
    while(my===gen&&(ahead()>90||(ms.streaming===false&&ahead()>10))&&vid.isConnected)await sleep(400); // far enough ahead (or the iPhone asks for a pause): let ffmpeg wait
    if(!vid.isConnected)ctl.stop(); // the player was closed
    if(my!==gen){rd.cancel().catch(()=>{});return}
    let got;try{got=await rd.read()}catch(e){if(e.name!=="AbortError")again(my,e);return}
    const {done,value}=got;if(done)break;cuts=0;cutNote(false);
    for(;;){await wait();if(my!==gen){rd.cancel().catch(()=>{});return}
     try{sb.appendBuffer(value);break}catch(e){if(e.name!=="QuotaExceededError")throw e;
      const ct=vid.currentTime,b=sb.buffered;if(b.length&&ct-b.start(0)>15){sb.remove(0,ct-10);continue}await sleep(500)}}
    // what was watched more than two minutes ago makes room
    const b=sb.buffered;if(b.length)maxEnd=Math.max(maxEnd,b.end(b.length-1));if(b.length&&vid.currentTime-b.start(0)>180){await wait();if(my===gen)try{sb.remove(0,vid.currentTime-60)}catch(e){}}
   }
   await wait();if(my===gen&&ms.readyState==="open")try{ms.endOfStream()}catch(e){}
  }catch(e){if(my===gen&&!stopped&&e.name!=="AbortError")fail(e)}}
 (async()=>{
  let p;try{p=await api(base+"&probe=1")}catch(e){fail(e);return}
  if(stopped)return;
  if((opt.sound&&!p.audio)||(opt.picture&&!p.video)){ctl.stop();return} // nothing of that in the file: nothing was missing
  if(!WT_MSC){fail(new Error("this browser cannot take a converted stream (on an iPhone, update to iOS 17.1 or later)"));return}
  const ok=c=>{try{return !!c&&WT_MSC.isTypeSupported(`${p.video?"video":"audio"}/mp4; codecs="${c}"`)}catch(e){return false}};
  const cs=[];
  // opt.picture: the browser says it takes this picture, yet decoded none of it: convert it anyway
  if(p.video){vm=ok(p.video.copy)&&!opt.picture?"c":"x";cs.push(vm==="c"?p.video.copy:p.vx)}
  if(p.audio){
   if(ok(p.audio.copy)){am="c";cs.push(p.audio.copy)}
   else{am="x";const opts=Array.isArray(p.axOpts)&&p.axOpts.length?p.axOpts:[{id:"aac",codec:p.ax||"mp4a.40.2"}];
    const pick=opts.find(x=>ok(x.codec))||opts[0];ac=pick.id||"";cs.push(pick.codec)}}
  const type=`${p.video?"video":"audio"}/mp4; codecs="${cs.join(",")}"`;
  ctl.info={vm,am,ac,type,probe:p};
  if(opt.onInfo)try{opt.onInfo(ctl.info)}catch(_){}
  if(!WT_MSC.isTypeSupported(type)){fail(new Error("this player cannot play "+type));return}
  ms=new WT_MSC();if(WT_MSC===window.ManagedMediaSource)vid.disableRemotePlayback=true;url=URL.createObjectURL(ms);if(opt.onSwitch)opt.onSwitch();vid.src=url;
  await new Promise(ok=>ms.addEventListener("sourceopen",ok,{once:true}));if(stopped)return;
  try{sb=ms.addSourceBuffer(type);if(p.dur>0)ms.duration=p.dur}catch(e){fail(e);return}
  const t0=opt.start>0?opt.start:0;if(t0)try{vid.currentTime=t0}catch(e){}
  vid.addEventListener("seeking",onSeek);vid.addEventListener("waiting",onStall);
  run(t0||vid.currentTime||0)})();
 return ctl}
// the app's browser (Chromium/WebView2, WebKitGTK) opens MP4 and MKV whose sound is AC-3,
// E-AC-3, DTS or TrueHD (most films) and plays the picture alone, with no error. A video that plays
// on and has decoded no sound at all is played again through wtMse, which converts its sound to AAC
// (only if the file has a sound; once per file).
// 1.0.1: the same for a picture nothing decodes (HEVC with no decoder: sound and a black picture) in a
// web browser: Chrome counts no decoded picture, Firefox and Safari have no picture size. Safari counts
// neither; it lists no sound track when it cannot decode the sound, so the device is asked (probe).
// cb(time, "sound" | "picture"); audio() tells a music file (no picture expected).
function wtSilent(vid,cb,audio){let src="",t0=-1,done=false;
 vid.addEventListener("loadstart",()=>{if(vid.currentSrc!==src){src=vid.currentSrc;done=false;t0=-1}});
 vid.addEventListener("playing",()=>{t0=vid.currentTime});
 vid.addEventListener("timeupdate",()=>{if(done||t0<0||vid.paused||!vid.currentSrc||vid.currentSrc.startsWith("blob:"))return;
  if(vid.currentTime-t0<1.5)return;done=true;const wk="webkitAudioDecodedByteCount" in vid;
  const noPic=!WV&&!(audio&&audio())&&(wk?vid.webkitVideoDecodedByteCount===0&&vid.webkitAudioDecodedByteCount>0:vid.videoWidth===0);
  const silent=wk?vid.webkitAudioDecodedByteCount===0&&vid.webkitVideoDecodedByteCount>0:"mozHasAudio" in vid?!vid.mozHasAudio&&vid.videoWidth>0:vid.audioTracks?vid.audioTracks.length===0:false;
  if(noPic)cb(vid.currentTime,"picture");else if(silent)cb(vid.currentTime,"sound")})}
// wtUnplayable: the player gave up on a file; play it through wtMse, once. Answers false when
// that was already tried (the caller shows the error then).
function wtUnplayable(o,vid,loc,showErr,showInfo,opt){
 if(o.mse||!loc||!WT_MSC)return false;opt=opt||{};
 const fail=async e=>{if(o.mse!==ctl)return;
  if(e.data&&e.data.needFfmpeg){
   if(await confirmDo(`${opt.sound?"This video plays without sound: its sound (likely Dolby or DTS) needs converting":"This file needs converting"} before this ${WV?"app":"browser"} can play it${opt.sound?" with sound":""}, and that needs <b>ffmpeg</b> (free) on ${esc(e.data.nodeName)}. Download it from github.com/BtbN/FFmpeg-Builds (about 200 MB) and install it now?`,"Install ffmpeg")){
    try{await wtFfmpegInstall(e.data.node,e.data.nodeName,showInfo||(()=>{}));if(o.mse!==ctl)return;ctl.stop();o.mse=null;wtUnplayable(o,vid,loc,showErr,showInfo,Object.assign({},opt,{start:vid.currentTime}));return}catch(e2){showErr(e2.message);return}}
   showErr(e.message);return}
  showErr(e.message)};
 // a room's host: the pause the swap makes is not the host pausing for everyone
 const ctl=wtMse(vid,loc,fail,Object.assign({},opt,{onSwitch:()=>{o.progAt=Date.now();const nv=vid.parentNode&&vid.parentNode.querySelector(".wtnovid");if(nv)nv.remove()}}));o.mse=ctl;return true}
// 0.8.7b: the ffmpeg download, with its progress where the picture would be: how much of how
// much, the speed and the time left, then the unpacking
async function wtFfmpegInstall(node,name,show){
 const bar=(pct,line)=>show(`<div style="width:min(420px,80%);margin:0 auto;text-align:center"><p class="small"><b>Installing ffmpeg on ${esc(name)}</b></p>
  <div style="height:8px;border-radius:4px;background:var(--line);overflow:hidden;margin:10px 0"><div style="height:100%;width:${pct==null?100:pct}%;background:var(--accent);${pct==null?"animation:atpulse 1.2s ease-in-out infinite":""}"></div></div>
  <p class="xs muted">${line}</p></div>`);
 bar(0,"Starting the download…");
 await api("/api/ffmpeg/install","POST",{},node);
 for(;;){await new Promise(ok=>setTimeout(ok,700));
  const s=await api("/api/ffmpeg/install",undefined,undefined,node);
  if(s.state==="error")throw new Error(s.error||"ffmpeg could not be installed");
  if(s.state==="done"){toast("Installed "+(s.version||"ffmpeg"),4000);bar(100,"Installed. Starting the video…");return}
  if(s.state==="unpacking"){bar(null,`Downloaded ${bytes(s.got)}. Unpacking and installing…`);continue}
  const pct=s.total>0?Math.min(100,100*s.got/s.total):null,left=s.rate>0&&s.total>0?(s.total-s.got)/s.rate:0;
  bar(pct,`Downloading: ${bytes(s.got)}${s.total>0?" of "+bytes(s.total)+" ("+Math.floor(pct)+"%)":""}${s.rate>0?" · "+bytes(s.rate)+"/s":""}${left>0?" · about "+dur(left)+" left":""}`)}}
function wtCodecShow(el,info,name){
 if(!el)return;
 if(info===undefined){el.hidden=true;el.textContent="";el.title="";return}
 if(!info){
  el.hidden=false;el.textContent="Direct";
  el.title="Playing directly in this browser without transcoding"+(name?" ("+name+")":"")+".";
  return;
 }
 const p=info.probe||{},vc=p.video&&p.video.codec||"",acSrc=p.audio&&p.audio.codec||"",enc=p.vxEnc||"",hw=!!p.vxHw;
 const acOut=info.am==="c"?(acSrc||"copy"):(info.ac||"aac");
 let label="";
 const lines=[];
 if(p.video){
  if(info.vm==="c"){
   label="Copy"+(vc?" · "+vc.toUpperCase():"");
   lines.push(`Video: stream copy (${vc||"source"}) — no re-encoding`);
  }else{
   label="H.264"+(enc?` · ${hw?"GPU":"CPU"}`:"");
   lines.push(`Video: ${vc||"source"} → H.264 (${enc||"ffmpeg"}${enc?(hw?", hardware":", software"):""})`);
  }
 }
 if(p.audio){
  if(info.am==="c")lines.push(`Audio: stream copy (${acSrc||"source"})`);
  else lines.push(`Audio: ${acSrc||"source"} → ${acOut.toUpperCase()}`);
  if(!p.video)label=`Audio · ${info.am==="c"?"Copy":acOut.toUpperCase()}`;
 }
 if(info.type)lines.push("Stream: "+info.type);
 el.hidden=!label;el.textContent=label;el.title=lines.join("\n");
}
function wtMseStop(o){if(o&&o.mse){o.mse.stop();o.mse=null}}

// ---------- 0.8.2b: the same player for one person (Files' viewer) ----------
// The media player's picture, bar, keys and full screen, without a room: no people, chat or voice.
// Plays straight away; the bookmarks are the video's own, as in a room.
const WTSOLO={keys:null};
function wtSolo(host,o){
 host.innerHTML=`<div class="wtg wtsolo"><div class="wtv"><div class="wtstage${o.audio?" wtaud":""}">${o.audio?`<div class="wtart">${svg("audio",72)}<b>${esc(o.name)}</b></div>`:""}<video playsinline preload="auto" autoplay></video><div class="wtcover" style="display:none"></div></div>
  <div class="wtbar row nowrap">
   <button class="btn sm ghost icon" data-ws="back" aria-label="Back 10 seconds" title="Back 10 seconds (←)">${svg("back",16)}</button><button class="btn sm ghost icon" data-ws="pp" aria-label="Play or pause" title="Play or pause (Space, or click the picture)">${svg("pause",16)}</button><button class="btn sm ghost icon wtfwd" data-ws="fwd" aria-label="Forward 10 seconds" title="Forward 10 seconds (→)">${svg("back",16)}</button>
   <span class="small wtpos muted">0:00</span><input type="range" class="wtseek grow" min="0" max="1000" value="0" aria-label="Position"><span class="small muted wtdur">0:00</span>
   <span class="xs muted wtcodec" hidden></span>
   <select class="wtrate" aria-label="Speed" title="Speed">${[0.5,0.75,1,1.25,1.5,2].map(x=>`<option value="${x}" ${x===1?"selected":""}>${x}×</option>`).join("")}</select>
   <span class="row nowrap" style="gap:6px"><button class="btn sm ghost icon" data-ws="mute" aria-label="Mute" title="Mute (M)">${svg("speaker",16)}</button><input type="range" class="wtvol" min="0" max="100" value="${wtVol()}" aria-label="Volume" title="Volume (↑ ↓)"></span>
   ${o.loc&&o.loc.startsWith("n/")?`<button class="btn sm ghost icon wtbm" data-ws="marks" aria-label="Bookmarks" title="Bookmarks (B adds one here)">${WT_BM}</button>`:""}
   ${o.audio?"":`<button class="btn sm ghost icon" data-ws="pip" aria-label="Picture in picture" title="Picture in picture">${svg("window",16)}</button>`}
   ${WV?`<button class="btn sm ghost icon" data-ws="set" aria-label="Player settings" title="Player settings">${svg("settings",16)}</button>`:""}
   <button class="btn sm ghost icon" data-ws="full" aria-label="Full screen" title="Full screen (F or Alt+Enter)">${svg("full")}</button></div></div></div>`;
 const g=host.firstElementChild,vid=g.querySelector("video"),seek=g.querySelector(".wtseek"),vol=g.querySelector(".wtvol"),rate=g.querySelector(".wtrate"),pp=g.querySelector("[data-ws=pp]"),codecEl=g.querySelector(".wtcodec");
 const v0=volLoad();if(!WT_VOLOK)vol.style.display="none";else vid.volume=v0.v/100;vid.muted=v0.m;vol.value=v0.v;vid.src=o.src;
 const setVol=v=>{v=Math.max(0,Math.min(100,Math.round(v)));vol.value=v;vid.volume=v/100;vid.muted=v===0;volSave(v,vid.muted);g.querySelector("[data-ws=mute]").style.opacity=vid.muted?.45:1};g.querySelector("[data-ws=mute]").style.opacity=vid.muted?.45:1;
 vol.oninput=()=>setVol(+vol.value);
 let drag=false;
 vid.addEventListener("timeupdate",()=>{g.querySelector(".wtpos").textContent=wtFmt(vid.currentTime);if(vid.duration&&!drag)seek.value=Math.round(1000*vid.currentTime/vid.duration)});
 vid.addEventListener("loadedmetadata",()=>{g.querySelector(".wtdur").textContent=wtFmt(vid.duration);if(!so.mse)wtCodecShow(codecEl,null,o.name);wtNoPicture(g.querySelector(".wtstage"),vid,o.audio)});
 wtPpSync(vid,pp);
 const soloErr=m=>{const c=g.querySelector(".wtcover");c.style.display="";c.innerHTML=`<p class="small crit">This file cannot be played here${m?": "+esc(m):""}.</p>`};
 const so={},soInfo=h=>{const c=g.querySelector(".wtcover");c.style.display="";c.innerHTML=h};vid.addEventListener("error",()=>{if(o.loc&&wtUnplayable(so,vid,o.loc,soloErr,soInfo,{onInfo:i=>wtCodecShow(codecEl,i,o.name)}))return;soloErr(WT_MSC?vid.error&&vid.error.message:WT_NOMSE)});
 wtSilent(vid,(t,k)=>{if(o.loc)wtUnplayable(so,vid,o.loc,soloErr,soInfo,{[k]:true,start:t,onInfo:i=>wtCodecShow(codecEl,i,o.name)})},()=>o.audio);
 seek.addEventListener("input",()=>{drag=true});seek.addEventListener("change",()=>{drag=false;if(vid.duration)vid.currentTime=vid.duration*seek.value/1000});
 rate.onchange=()=>{vid.playbackRate=+rate.value};
 // bookmarks: the room's dialog, with this player standing in for the room
 const W={room:{loc:o.loc,name:o.name,amHost:true},solo:true,vid,ctl:(op,x)=>{if(op==="seek")vid.currentTime=x.pos;return Promise.resolve()}};
 const act={pp:()=>{vid.paused?vid.play().catch(()=>{}):vid.pause()},back:()=>{vid.currentTime=Math.max(0,vid.currentTime-10)},fwd:()=>{vid.currentTime=Math.min(vid.duration||1e9,vid.currentTime+10)},
  mute:()=>{vid.muted=!vid.muted;volSave(+vol.value,vid.muted);g.querySelector("[data-ws=mute]").style.opacity=vid.muted?.45:1},full:()=>wtFull(g),
  pip:()=>{if(POP&&popPixel()){popMini(true,vid);return}if(document.pictureInPictureElement)document.exitPictureInPicture().catch(()=>{});else if(vid.requestPictureInPicture)vid.requestPictureInPicture().catch(e=>toast(e.message))},
  marks:()=>{if(o.loc&&o.loc.startsWith("n/"))wtMarks(W)},
  set:()=>dialog({title:"Player settings",cancel:"Close",body:wtHwHtml(),init:wtHwWire})};
 g.addEventListener("click",e=>{const b=e.target.closest("[data-ws]");if(!b)return;e.preventDefault();const f=act[b.dataset.ws];if(f)f(b)});
 {let clkT=0;vid.addEventListener("click",()=>{if(clkT)return;clkT=setTimeout(()=>{clkT=0;act.pp()},220)});vid.addEventListener("dblclick",e=>{if(clkT){clearTimeout(clkT);clkT=0}e.preventDefault();act.full()})}
 const idle=wtFsWire(g,vid,()=>!g.isConnected);
 // keys while this window has the focus; one player at a time (stepping to the next file makes a new one)
 if(WTSOLO.keys)document.removeEventListener("keydown",WTSOLO.keys,true);
 WTSOLO.keys=e=>{if(!g.isConnected){document.removeEventListener("keydown",WTSOLO.keys,true);WTSOLO.keys=null;return}
  if(document.querySelector("dialog[open]"))return;
  if(e.altKey&&!e.ctrlKey&&!e.metaKey&&e.key==="Enter"){e.preventDefault();e.stopPropagation();act.full();return}
  if(e.ctrlKey||e.altKey||e.metaKey)return;idle();const t=e.target;if(t&&t.closest&&t.closest("input:not([type=range]),textarea,select,[contenteditable=true]"))return;
  const m={Space:"pp",KeyK:"pp",ArrowLeft:"back",ArrowRight:"fwd",KeyM:"mute",KeyF:"full"}[e.code];
  if(m){e.preventDefault();e.stopPropagation();act[m]();return}
  if(e.code==="ArrowUp"||e.code==="ArrowDown"){e.preventDefault();e.stopPropagation();setVol(+vol.value+(e.code==="ArrowUp"?5:-5));toast("Volume "+vol.value+"%",900);return}
  if(e.code==="KeyB"&&o.loc&&o.loc.startsWith("n/")){e.preventDefault();wtMarks(W,true)}};
 document.addEventListener("keydown",WTSOLO.keys,true);
 return vid}

// the room's state, as soon as it changes (long poll)
async function wtRoomLoop(W){let first=true;
 while(!W.closed){let r;
  try{r=await api(`/api/watch/room?id=${encodeURIComponent(W.id)}&device=${encodeURIComponent(S.me.node)}&ver=${first?0:W.ver}&wait=${first?0:1}`,undefined,undefined,wtHub())}
  catch(e){if(W.closed)return;
   // 0.8.2: the host removed this person: the room, its chat and its voice close for them
   if(/removed you/.test(e.message)){wtEnded(W,e.message);wtLeave();VK.kickBox("You were removed from the room",e.message);return}
   if(/closed|404/.test(e.message)){wtEnded(W,e.message);return}await new Promise(ok=>setTimeout(ok,3000));continue}
  if(W.closed)return;if(!W.synced)W.off=r.now-Date.now();
  if(first){first=false;W.room=r;W.ver=r.ver;wtChatLoop(W);wtVoiceDraw();if(W.voiceOn){MB.wantChan=r.voice;if(MB.me)mbSend({t:"mkchan",name:r.voice})}else if(!W.voiceLeft){wtVoiceJoin()}W.room=null}
  wtApply(W,r)}}
// a new state of the room, from the long poll or as the answer to one of the host's own actions
function wtApply(W,r){if(W.closed||!r||(W.room&&r.ver<W.ver))return;const was=W.room;W.room=r;W.ver=r.ver;
 if(r.loc!==W.loc)wtLoad(W);
 wtHead(W);if(!was||was.amHost!==r.amHost)wtRole(W);wtFollow(W,true)}
// 0.8.2: this computer's clock against the room's (the device that hosts chat), as NTP does it: the
// time the room gave, against the middle of the asking and the answer; the quickest of a few answers
// counts. Every computer then starts and keeps playing on the same clock, not on when news reached it.
async function wtClock(W){
 const once=async()=>{const t0=Date.now();const r=await api(`/api/watch/room?id=${encodeURIComponent(W.id)}&device=${encodeURIComponent(S.me.node)}&ver=0&wait=0`,undefined,undefined,wtHub());const t1=Date.now();return {rtt:t1-t0,off:r.now-(t0+t1)/2}};
 while(!W.closed){let best=null;
  for(let i=0;i<4&&!W.closed;i++){try{const s=await once();if(!best||s.rtt<best.rtt)best=s}catch(e){}await new Promise(ok=>setTimeout(ok,150))}
  if(best&&!W.closed){W.off=W.synced?W.off*0.5+best.off*0.5:best.off;W.synced=true;W.rtt=best.rtt}
  await new Promise(ok=>setTimeout(ok,W.synced?30000:5000))}}
function wtEnded(W,why){wtMseStop(W);const c=W.box.querySelector(".wtcover");if(c){c.style.display="";c.innerHTML=`<p class="small">The room has closed for you.</p><p class="xs muted">${esc(why)}</p>`}try{W.vid.pause()}catch(e){}W.closed=true;clearInterval(W.t);clearInterval(W.tt);clearInterval(W.ts);clearTimeout(W.startT)}
// what plays (again when the host changes it); with nothing chosen, what everyone waits for
function wtLoad(W){const r=W.room,st=W.box.querySelector(".wtstage"),cover=W.box.querySelector(".wtcover");W.loc=r.loc;W.marks=null;wtLoopStop(W);wtMseStop(W);wtCodecShow(W.codecEl,undefined);
 st.classList.remove("wtaud");const art=st.querySelector(".wtart");if(art)art.remove();const nv=st.querySelector(".wtnovid");if(nv)nv.remove();
 if(!r.loc){try{W.progAt=Date.now();W.vid.pause()}catch(e){}W.vid.removeAttribute("src");W.vid.load();cover.style.display="";
  cover.innerHTML=r.amHost?`<p>${svg("folder",40)}</p><p class="small">Nothing is playing yet. Choose a video or music file from a published folder; everyone in the room sees it at once.</p><button class="btn pri" data-wt="media">${svg("folder",16)}Choose what to play</button>`
   :`<p><span class="spin"></span></p><p class="small">Waiting for <b>${esc(r.host)}</b>, who hosts the room, to choose what to play.</p><p class="xs muted">Chat and voice work meanwhile.</p>`;return}
 // each computer streams the file itself, through its own Action Tunnel, from the device that has it
 W.vid.src="/api/fs/read?preview=1&loc="+encodeURIComponent(r.loc);W.loadAt=Date.now();W.nudged=false;
 if(wtAudio(r.name)){st.classList.add("wtaud");st.insertAdjacentHTML("afterbegin",`<div class="wtart">${svg("audio",72)}<b>${esc(r.name)}</b></div>`)}
 cover.style.display="none"}
const wtTitle=r=>(r.title||r.name||"Nothing chosen yet")+" · Watch Together";
function wtHead(W){const r=W.room,b=W.box,t=wtTitle(r);
 if(POP){document.title=t+" · Action Tunnel";const pb=$("#popbar");if(pb!==NOWHERE){const tb=pb.querySelector(":scope>b");pb.dataset.t=t;if(tb&&!POP.mini)tb.textContent=t;
  else if(tb){const n=r.title||r.name||t;if(tb.textContent!==n){tb.classList.remove("scroll");tb.textContent=n}}
  // 0.8.2: the host renames the room from the title bar
  let rb=pb.querySelector("[data-pw=rename]");
  if(r.amHost&&!rb&&tb){rb=document.createElement("button");rb.dataset.pw="rename";rb.title="Rename the room";rb.setAttribute("aria-label","Rename the room");rb.innerHTML=svg("edit",14);rb.onclick=e=>{e.stopPropagation();wtRename(W)};tb.after(rb)}
  else if(!r.amHost&&rb){rb.remove();const i=pb.querySelector(".wtren");if(i)i.remove();if(tb)tb.style.display=""}}}
 b.querySelector(".wtchan").textContent=r.chan;b.querySelector(".wtcount").textContent=r.members.length+(r.members.length===1?" person":" people");wtPeople(W,true)}
// the room's name in the title bar becomes a text box: Enter or leaving it saves, Esc keeps the old one
function wtRename(W){const pb=$("#popbar");if(pb===NOWHERE||!W.room||!W.room.amHost)return;const tb=pb.querySelector(":scope>b");if(!tb||pb.querySelector(".wtren"))return;
 const i=document.createElement("input");i.className="wtren";i.maxLength=60;i.value=W.room.title||W.room.name||"";i.placeholder=W.room.name||"Room name";i.setAttribute("aria-label","Room name");
 tb.style.display="none";tb.after(i);i.focus();i.select();let done=false;
 const fin=save=>{if(done)return;done=true;const v=i.value.trim();i.remove();tb.style.display="";if(save&&W.room&&v!==(W.room.title||"")&&!(v===W.room.name&&!W.room.title))W.ctl("rename",{title:v})};
 i.onkeydown=e=>{e.stopPropagation();if(e.key==="Enter"){e.preventDefault();fin(true)}else if(e.key==="Escape"){e.preventDefault();fin(false)}};i.onblur=()=>fin(true)}
// the host gets the controls; everyone else gets the picture and their own volume
function wtRole(W){const h=W.room.amHost,b=W.box;W.vid.controls=false;b.querySelectorAll(".wthostctl").forEach(x=>x.classList.toggle("hide",!h));b.querySelector(".wtrate").classList.toggle("hide",!h);b.querySelector(".wtseek").disabled=!h;
 W.box.querySelector(".wtstage").style.cursor=h?"pointer":"default";if(!W.room.loc)wtLoad(W)}
// 0.8.2: every player, the host's too, follows the room's timeline on the shared clock. Play and seek
// start a second ahead (watchLead on the room's device): each player waits at the spot, paused, and
// starts at that instant. While playing, a drift of more than 40 ms is evened out by playing up to 8 %
// faster or slower (unnoticeable); more than a second is closed with a jump.
const wtNow=W=>Date.now()+(W.off||0);
const wtTapGo=W=>{const c=W.box.querySelector(".wtcover");if(!c||W.closed||(W.vid.error&&!W.mse))return;c.style.display="";c.innerHTML=`<button class="btn pri" data-wt="go">${svg("play",16)}Join the playback</button><p class="xs muted" style="margin-top:8px">The ${WV?"app":"browser"} needs one ${wtTouchWeb()?"tap":"click"} before it plays${WT_VOLOK?" sound":""}.</p>`};
function wtFollow(W,force){const r=W.room,v=W.vid;if(!r||!v||W.closed||!r.loc)return;
 if(r.playing&&!W.closed){try{localStorage.setItem("at_wtplay",String(Date.now()))}catch(e){}}
 // 1.0.1: iPhones load nothing before play() (preload is ignored), so the picture stayed black with no
 // button: after a moment play() is tried, and the "Join the playback" tap offered if it is refused
 if(!v.readyState&&!W.mse&&r.playing&&W.loadAt&&!W.nudged&&Date.now()-W.loadAt>2500){W.nudged=true;W.progAt=Date.now();const p=v.play();if(p&&p.catch)p.catch(()=>{if(!v.readyState||v.paused)wtTapGo(W)})}
 if(!v.readyState&&!force)return;
 const rt=r.rate||1,rs=W.box.querySelector(".wtrate");if(rs&&document.activeElement!==rs)rs.value=String(rt);
 const now=wtNow(W),wait=r.playing?r.at-now:0,target=r.pos+(r.playing?Math.max(0,(now-r.at)/1000)*rt:0);
 const jump=t=>{if(!v.readyState||v.seeking||(v.duration&&t>=v.duration))return;v.currentTime=t};
 const hold=()=>{if(!v.paused){W.progAt=Date.now();v.pause()}};
 if(r.playing&&wait>25){hold();if(Math.abs(v.currentTime-r.pos)>0.05)jump(r.pos);if(v.playbackRate!==rt)v.playbackRate=rt;
  if(W.startFor!==r.ver+":"+r.at){W.startFor=r.ver+":"+r.at;clearTimeout(W.startT);W.startT=setTimeout(()=>{if(W.room===r)wtFollow(W,true)},wait)}
  return}
 if(!r.playing){hold();if(Math.abs(v.currentTime-target)>0.25)jump(target);if(v.playbackRate!==rt)v.playbackRate=rt;return}
 const diff=target-v.currentTime; // more than 0: behind the room
 if(v.duration&&target>=v.duration){hold();return}
 let want=rt;
 if(Math.abs(diff)>1)jump(target);
 else if(Math.abs(diff)>0.04)want=rt*(1+Math.max(-0.08,Math.min(0.08,diff*0.5)));
 if(Math.abs(v.playbackRate-want)>0.001)v.playbackRate=want;
 if(v.paused){W.progAt=Date.now();v.play().catch(()=>wtTapGo(W))}}

// the people in the room, each with a microphone that lights up while they talk
function wtMumbleFor(m){const us=Object.values(MB.users||{}),u=(m.user||"").toLowerCase(),nk=(m.nick||"").toLowerCase(),vn=(m.vname||"").toLowerCase();
 if(m.guest)return vn?us.find(x=>(x.name||"").toLowerCase()===vn):null; // 0.9.5: "<name> (guest)" in voice
 return us.find(x=>{const n=(x.name||"").toLowerCase();return n===nk||n===u||n.startsWith(u+"@")||n.startsWith(u+" ")})}
// the voice user behind a room member; our own is the one this page is signed in as, whatever it is named
function wtVoiceOf(m,r){if(!MB.me)return null;return m.nick===r.me&&MB.users[MB.me]||wtMumbleFor(m)}
// 0.8.2: a panel floating at the top left of the picture, faint until the pointer is over it: who is in
// the room and who hosts; the host can hand the room on, remove someone, or end the room
function wtPeople(W,force){const el=W.box.querySelector(".wtpeople");if(!el||!W.room)return;const now=Date.now(),r=W.room;const n=W.box.querySelector(".wtovn");if(n)n.textContent=r.members.length;
 const sig=(r.amHost?"H":"")+(W.roomOpen?"O":"")+r.members.map(m=>{const x=wtVoiceOf(m,r);return m.nick+(m.host?"h":"")+(x?(mbTalking(x)?"T":"v")+((x.selfMute||x.mute)?"m":""):"")}).join("|");
 if(!force&&sig===W.pplSig)return;
 if(el.contains(document.activeElement)&&el.querySelector(":focus-visible")&&!force)return;W.pplSig=sig;
 const hostNm=String(r.host||"").split("@")[0];
 const head=`<div class="wtroombar"><button type="button" class="wtroomtog" data-wt="roomtog" aria-expanded="${!!W.roomOpen}" title="${W.roomOpen?"Hide room roster":"Show room roster"}"><span class="wtroomchev">${W.roomOpen?"▾":"▸"}</span><b>Room · ${r.members.length}</b>${hostNm?`<span class="wthb">host: ${esc(hostNm)}</span>`:""}</button><span class="wtroomact"><button type="button" class="btn sm ghost" data-wt="invite" title="Invite guests">Invite</button>${r.amHost?`<button type="button" class="btn sm wtendbtn" data-wt="end">End</button>`:""}</span></div>`;
 const list=W.roomOpen?`<div class="wtroomlist">`+r.members.map(m=>{const x=wtVoiceOf(m,r),talk=x&&mbTalking(x),muted=x&&(x.selfMute||x.mute),me=m.nick===r.me;
  return `<div class="wtpr${talk?" talk":""}"${x?` data-vsess="${x.session}"`:""} title="${esc(m.nick)}${m.host?" · hosts the room":""}${x?(me?" · right-click for voice settings":" · in voice · right-click for volume & voice options"):" · not in voice"}">${svg("user",14)}<span class="ell grow">${esc(m.name||m.nick.split("@")[0])}${me?' <span class="xs muted">(you)</span>':""}</span>${m.host?`<span class="wthb">host</span>`:""}${m.guest?`<span class="wthb" style="opacity:.75" title="In by a guest link, without an account">guest</span>`:""}${x?`<span class="wtmic${muted?" off":""}">${svg("mic",12)}</span>`:""}${r.amHost&&!me?`<span class="wtpa">${m.guest?"":`<button type="button" class="btn sm ghost" data-wt="mkhost" data-nick="${esc(m.nick)}" title="Make ${esc(m.nick)} the host">Make host</button>`}<button type="button" class="btn sm ghost icon" data-wt="kick" data-nick="${esc(m.nick)}" title="Remove ${esc(m.nick)} from the room" aria-label="Remove ${esc(m.nick)} from the room">${svg("x",14)}</button></span>`:""}</div>`}).join("")+(r.amHost?"":`<p class="xs muted" style="padding:4px 6px 2px">${esc(hostNm)} plays and pauses; your volume is yours.</p>`)+`</div>`:"";
 el.innerHTML=head+list;
 if(!el.dataset.vw){el.dataset.vw="1";el.addEventListener("contextmenu",e=>{const row=e.target.closest(".wtpr[data-vsess]");if(!row||typeof mbMenu!=="function")return;e.preventDefault();mbMenu(+row.dataset.vsess,e.clientX,e.clientY)})}}

// the room's chat: only its own channel
async function wtChatLoop(W){const ch=W.room.chan,log=W.box.querySelector(".wtlog");
 while(!W.closed){let r;try{r=await api(`/api/chat?since=${W.seq}&wait=${W.seq?1:0}&chans=${encodeURIComponent(ch)}&device=${encodeURIComponent(S.me.node)}`,undefined,undefined,wtHub())}catch(e){if(W.closed)return;await new Promise(ok=>setTimeout(ok,3000));continue}
  if(W.closed)return;W.seq=r.seq;const add=(r.msgs||[]).filter(m=>m.chan===ch);if(!add.length)continue;
  W.msgs=wtChatMerge(W.msgs,add);wtChatDraw(W,log)}}
// a "delete" line takes the one it names out of the view
function wtChatMerge(had,add){const gone=new Set(add.filter(m=>m.kind==="delete").map(m=>+m.text));return had.concat(add).filter(m=>m.kind!=="delete"&&!gone.has(m.seq)).slice(-300)}
function wtChatDraw(W,log){const end=log.scrollHeight-log.scrollTop-log.clientHeight<60,del=chatCanDelete();
 log.innerHTML=W.msgs.map(m=>m.kind==="join"||m.kind==="part"?`<p class="xs muted">${esc(m.nick)} ${m.kind==="join"?"joined":"left"}</p>`:m.kind==="topic"?`<p class="xs muted">${VK.links(m.text)}</p>`:`<p class="small"><b>${esc(m.nick.split("@")[0])}</b>${m.kind==="action"?" ":": "}${VK.links(m.text)}${del?` <button type="button" class="chdel" data-wtdel="${m.seq}" title="Delete this message for everyone" aria-label="Delete message">${svg("trash",13)}</button>`:""}</p>`).join("");if(end)log.scrollTop=log.scrollHeight
 log.onclick=async e=>{const b=e.target.closest("[data-wtdel]");if(!b)return;e.preventDefault();const seq=+b.dataset.wtdel,m=W.msgs.find(x=>x.seq===seq);if(!m)return;
  if(!await confirmDo(`Delete ${esc(m.nick.split("@")[0])}'s message for everyone?<br><span class="small muted">${esc(m.text.slice(0,140))}</span>`,"Delete",true))return;
  try{await api("/api/chat?seq="+seq+"&device="+encodeURIComponent(S.me.node),"DELETE",undefined,wtHub());W.msgs=W.msgs.filter(x=>x.seq!==seq);wtChatDraw(W,log)}catch(x){toast(x.message)}}}

// voice: the cluster's Mumble server, in a channel named after the room, with the push-to-talk
// or open-microphone choice made for voice (Settings in the bar changes it)
// 0.8.7: a Voice box like the chat: Connect while out of voice; once connected, who is in the
// room's voice channel (each lights up while talking, with per-person volume / mute-for-me drawer
// and full right-click menu from Voice), talk button, Open mic, master voice volume, Mute, Deafen,
// Settings and Leave voice
const WTV={open:0,drag:false};
function wtVoiceDraw(){const el=$("#wtvoice");if(el===NOWHERE)return;const W=WT.w;
 const vcard=el.closest(".wtvoice");
 const on=!!(MB.me&&MB.ws&&W&&W.voiceOn),me=MB.users[MB.me]||{},ch=MB.chans[me.channel||0]||{};
 if(vcard)vcard.classList.toggle("on",on);
 const ovPct=Math.round((VK.outVol==null?1:VK.outVol)*100);
 const sig=on?`on|${MB.open}|${MB.muted}|${MB.deaf}|${ch.name||""}`:`off|${!!(W&&W.voiceOn&&MB.ws)}`;
 if(el.dataset.sig!==sig){el.dataset.sig=sig;
  if(!on){WTV.open=0;el.innerHTML=`<div class="wtvoff row nowrap">${W&&W.voiceOn&&MB.ws?'<span class="xs muted grow"><span class="spin"></span> Connecting to voice…</span>':`<button class="btn sm pri grow" data-wt="voice">${svg("mic",14)}Connect to voice</button>`}<button class="btn sm ghost icon" data-wt="set" title="Voice settings" aria-label="Voice settings">${svg("settings",16)}</button></div>`;return}
  const ms=VK.myLat();
  el.innerHTML=`<div class="wtph"><b>Voice</b><span class="xs muted grow ell">${esc(ch.name||"Root")}</span><span id="wtvlat">${VK.latHTML(ms)}</span><button class="btn sm ghost" data-wt="voicebye">Leave voice</button></div>
  <div class="wtvppl col" style="gap:2px;max-height:220px;overflow:auto"></div>
  <div class="row nowrap wtvrow1" style="gap:6px;padding:6px 6px 2px"><button class="btn sm pri mbptt" id="wtptt" title="${MB.open?"Open microphone: you are heard whenever you speak":"Hold to talk (or hold "+esc(keyName(MBDEV.ptt))+")"}">${svg("mic",14)}${MB.open?"Open mic":"Hold to talk"}</button>
  <button class="btn sm ${MB.muted?"pri":"ghost"}" data-act="mbMute" aria-pressed="${MB.muted}">${MB.muted?"Unmute":"Mute"}</button>
  <button class="btn sm ${MB.deaf?"pri":"ghost"}" data-act="mbDeaf" aria-pressed="${MB.deaf}">${MB.deaf?"Undeafen":"Deafen"}</button>
  <button class="btn sm ghost icon" data-wt="set" title="Voice settings" aria-label="Voice settings">${svg("settings",16)}</button></div>
  <div class="row nowrap wtvctl2"><label class="wtvchk xs" title="Sends whenever you speak louder than the voice activation level (Settings)"><input type="checkbox" data-change="mbOpen" ${MB.open?"checked":""}><span>Open mic</span></label>
  <label class="wtvolbar xs grow" title="Voice chat output volume (for everyone)"><span class="muted">Voice</span><input type="range" id="wtovol" min="0" max="200" step="5" value="${ovPct}" aria-label="Voice output volume"><b id="wtovolv">${ovPct}%</b></label></div>`;
  pttBind(el.querySelector("#wtptt"),()=>{if(!MB.open)mbTalk(true)},()=>{if(!MB.open)mbTalk(false)});
  const ov=el.querySelector("#wtovol"),ovb=el.querySelector("#wtovolv");
  if(ov)ov.oninput=()=>{const v=+ov.value;VK.setOutVol(v/100);if(ovb)ovb.textContent=v+"%"};
  const ppl=el.querySelector(".wtvppl");
  if(ppl){
   ppl.addEventListener("contextmenu",e=>{const r=e.target.closest(".wtpr[data-sess]");if(!r)return;e.preventDefault();mbMenu(+r.dataset.sess,e.clientX,e.clientY)});
   ppl.addEventListener("click",e=>{
    const tb=e.target.closest("[data-wtvol]");if(tb){e.preventDefault();e.stopPropagation();const s=+tb.dataset.wtvol;WTV.open=WTV.open===s?0:s;wtVoicePeople(true);return}
    const mb=e.target.closest("[data-wtlmute]");if(mb){e.preventDefault();e.stopPropagation();const u=MB.users[+mb.dataset.wtlmute];if(!u)return;VK.setPref(u.name,{m:!VK.lmute(u.name)});mbDraw();wtVoicePeople(true);return}
    const rb=e.target.closest("[data-wtvreset]");if(rb){e.preventDefault();e.stopPropagation();const u=MB.users[+rb.dataset.wtvreset];if(!u)return;VK.setPref(u.name,{v:1});mbDraw();wtVoicePeople(true);return}
    const kb=e.target.closest("[data-wtmore]");if(kb){e.preventDefault();e.stopPropagation();const rc=kb.getBoundingClientRect();mbMenu(+kb.dataset.wtmore,rc.left,rc.bottom+4)}
   });
   ppl.addEventListener("input",e=>{
    const rg=e.target.closest("input[data-wtvrange]");if(!rg)return;const s=+rg.dataset.wtvrange,u=MB.users[s];if(!u)return;
    const pct=+rg.value;VK.setPref(u.name,{v:pct/100});const b=rg.parentElement&&rg.parentElement.querySelector("b");if(b)b.textContent=pct+"%";
    const row=ppl.querySelector(`.wtpr[data-sess="${s}"] .wtvpct`);if(row)row.textContent=pct!==100?pct+"%":"";
   });
   ppl.addEventListener("pointerdown",e=>{if(e.target.closest("input[data-wtvrange]"))WTV.drag=true});
   ["pointerup","pointercancel"].forEach(ev=>ppl.addEventListener(ev,()=>{if(WTV.drag){WTV.drag=false;setTimeout(()=>wtVoicePeople(true),0)}}));
  }
  mbPtt()}
 else{const ov=el.querySelector("#wtovol"),ovb=el.querySelector("#wtovolv");if(ov&&document.activeElement!==ov){ov.value=ovPct;if(ovb)ovb.textContent=ovPct+"%"}}
 if(on){const lt=el.querySelector("#wtvlat");if(lt){const lh=VK.latHTML(VK.myLat());if(lt.innerHTML!==lh)lt.innerHTML=lh}wtVoicePeople()}
 if(typeof mbDock==="function")mbDock()}
// who is in the room's voice channel, each with a microphone that lights up while they talk and per-person volume controls
function wtVoicePeople(force){const el=document.querySelector("#wtvoice .wtvppl");if(!el||!MB.me)return;
 if(!force&&(WTV.drag||(document.activeElement&&el.contains(document.activeElement)&&document.activeElement.type==="range")))return;
 const now=Date.now(),me=MB.users[MB.me]||{};
 const us=Object.values(MB.users).filter(u=>(u.channel||0)===(me.channel||0)).sort((a,b)=>String(a.name).localeCompare(b.name));
 if(WTV.open&&!us.some(u=>u.session===WTV.open))WTV.open=0;
 const talk=mbTalking;
 const sig=us.map(u=>u.session+(talk(u)?"T":"")+(u.selfMute||u.mute?"m":"")+(u.selfDeaf||u.deaf?"d":"")+(u.ptt?"p":"")+Math.round(+u.latency||0)+":"+(u.session===MB.me?100:Math.round(VK.vol(u.name)*100))+(VK.lmute(u.name)?"L":"")+u.name).join("|")+"|o:"+WTV.open;
 if(!force&&el.dataset.sig===sig)return;el.dataset.sig=sig;
 el.innerHTML=us.map(u=>{const t=talk(u),m=u.selfMute||u.mute,d=u.selfDeaf||u.deaf,isMe=u.session===MB.me,[n,dv]=String(u.name).split("@");
  const lm=!isMe&&VK.lmute(u.name),pct=isMe?100:Math.round(VK.vol(u.name)*100),open=!isMe&&WTV.open===u.session;
  const marks=VK.marks(isMe?Object.assign({},u,{latency:VK.myLat()||u.latency}):u);
  const row=`<div class="wtpr${t?" talk":""}${open?" open":""}" data-sess="${u.session}" title="${esc(u.name)}${t?" · talking":d?" · deafened":m?" · muted":""}${isMe?" · right-click for settings":" · tap speaker for volume, right-click for more"}"><span class="wtmic${m||lm?" off":""}">${svg("mic",12)}</span><span class="ell grow">${esc(n)}${dv?` <span class="xs muted">${esc(dv)}</span>`:""}${isMe?' <span class="xs muted">(you)</span>':""}</span>${marks}<span class="xs muted wtvpct">${!isMe&&!lm&&pct!==100?pct+"%":""}</span>${lm?'<span class="xs muted">silenced</span>':""}${d?'<span class="xs muted">deafened</span>':m?'<span class="xs muted">muted</span>':""}${isMe?"":`<button type="button" class="wtvbtn${open||lm||pct!==100?" on":""}" data-wtvol="${u.session}" title="Volume & mute for me" aria-label="Volume for ${esc(n)}" aria-expanded="${open}">${lm?"🔇":"🔊"}</button>`}</div>`;
  if(!open)return row;
  return row+`<div class="wtvvol" data-sess="${u.session}"><div class="row nowrap" style="gap:6px"><input type="range" data-wtvrange="${u.session}" min="0" max="200" step="5" value="${pct}" aria-label="Volume of ${esc(n)}"><b>${pct}%</b></div><div class="row nowrap" style="gap:4px"><button type="button" class="btn sm ${lm?"pri":"ghost"}" data-wtlmute="${u.session}">${lm?"Unmute for me":"Mute for me"}</button><button type="button" class="btn sm ghost" data-wtvreset="${u.session}">100%</button><span class="grow"></span><button type="button" class="btn sm ghost" data-wtmore="${u.session}" title="More options (private message, moderator controls)">⋯</button></div></div>`}).join("")||'<p class="xs muted" style="padding:4px 6px">Nobody else is here yet.</p>'}
function wtVoiceLeave(){MB.rejoin=null;const W=WT.w;if(W){W.voiceOn=false;W.voiceLeft=true}if(typeof mbIdleStop==="function")mbIdleStop();MB.wantChan="";mbSend({t:"bye"});try{MB.ws&&MB.ws.close()}catch(e){}MB.ws=null;MB.me=0;mbMicOff();if(typeof mbGlobalPtt==="function")mbGlobalPtt(false);if(typeof mbDock==="function")mbDock();wtVoiceDraw();if(W)wtPeople(W,true)}
function wtVoiceJoin(){const W=WT.w;if(!W||!W.room)return;if(typeof VK!=="undefined"&&VK.share)VK.shareStop();MB.wantChan=W.room.voice;W.voiceOn=true;W.voiceLeft=false;
 if(MB.me&&MB.ws){mbSend({t:"mkchan",name:W.room.voice});return}
 mbConnect({server:""});wtVoiceDraw()}
// 0.8.0: voice keeps itself in the room's channel. When the host left, voice could end up
// outside it (or disconnected) and the others no longer heard each other.
function wtVoiceHeal(W){if(!W.voiceOn||W.closed||!W.room)return;
 if(!MB.ws||MB.ws.readyState>1){if(Date.now()-(W.healAt||0)>10000){W.healAt=Date.now();MB.wantChan=W.room.voice;mbConnect(MB.lastV||{server:""});wtVoiceDraw()}return}
 if(!MB.me)return;const me=MB.users[MB.me]||{},ch=MB.chans[me.channel||0];
 if(!ch||ch.name!==W.room.voice){if(Date.now()-(W.healAt||0)>4000){W.healAt=Date.now();MB.wantChan=W.room.voice;mbSend({t:"mkchan",name:W.room.voice})}}}

// ---------- bookmarks: a time and a note, kept next to the video ----------
// A bookmark may also have an end: it is then a loop, with a tick box. The ticked loops play one
// after the other, earliest first, and start over after the last. The list is a panel of its own,
// not a modal dialog: the video stays usable under it and it can be dragged by its title. It opens
// small (go there, loop, set an end), faint like the other floating panels until the pointer is
// over it; the button in its title expands it to add, edit and delete, while the window has the
// focus. In a room only the host moves the playback, so only the host's ticks loop.
async function wtMarks(W,addNow){const r=W.room;if(!r||!r.loc){toast("Nothing is playing yet");return}
 const loc=r.loc,t0=W.vid.currentTime||0;
 if(addNow){const v=await dialog({title:"Add a bookmark at "+wtFmt(t0),ok:"Add",fields:[{key:"note",label:"Note (for later)",type:"textarea",placeholder:"What happens here, why it matters…"}]});if(!v||!W.room||W.room.loc!==loc)return;
  try{W.marks=await api("/api/watch/marks","POST",{loc,op:"add",t:t0,note:v.note||""});toast("Bookmark added at "+wtFmt(t0));if(WTBM.W===W)WTBM.re()}catch(e){toast(e.message,6000)}return}
 if(WTBM.el){const same=WTBM.W===W;WTBM.close();if(same)return}
 // asked afresh each time: others add and change bookmarks too
 try{const got=await api("/api/watch/marks?loc="+encodeURIComponent(loc));if(!W.room||W.room.loc!==loc||!W.vid.isConnected)return;W.marks=got}catch(e){toast(e.message,6000);return}
 if(WTBM.el)WTBM.close();wtMarksPanel(W,loc)}

const WTBM={el:null,W:null,close(){},re(){}};
// "1:02:03", "2:05" or "95" in seconds; NaN when it is none of these
const wtSecs=s=>/^\s*(\d+:){0,2}\d+(\.\d+)?\s*$/.test(s)?s.trim().split(":").reduce((n,x)=>n*60+ +x,0):NaN;
function wtMarksPanel(W,loc){const el=document.createElement("div");el.className="wtbmp";el.setAttribute("role","dialog");el.setAttribute("aria-label","Bookmarks");
 el.innerHTML=`<div class="wtbmh"><b class="ell grow">Bookmarks<span class="wtbmfull"> · ${esc(W.room.name||"")}</span></b><button type="button" class="btn sm ghost icon" data-mkbig></button><button type="button" class="btn sm ghost icon" data-mkx aria-label="Close" title="Close">${svg("x",14)}</button></div>
  <div class="wtbmb"><div class="row nowrap wtbmfull" style="gap:8px;align-items:flex-start"><textarea class="wtbmnote" rows="2" placeholder="A note for the new bookmark (optional)" style="flex:1;min-width:0"></textarea><button type="button" class="btn pri" data-mkadd></button></div>
  <div class="wtbml"></div><p class="xs muted wtbmfull">Set an end to loop a part; ticked loops play in order, then start over. Kept next to the video for everyone who can open it.</p></div>`;
 const L=el.querySelector(".wtbml"),note=el.querySelector(".wtbmnote"),add=el.querySelector("[data-mkadd]");
 let host=!!W.room.amHost,noteAt=null; // the new bookmark's time: where the video was when the note was begun
 const row=x=>{const loop=x.end>x.t,on=!!(W.loop&&W.loop.on.has(x.id));return `<div class="wtmk" data-id="${esc(x.id)}"><button type="button" class="btn sm ${host?"pri":"ghost"}" data-mkgo title="${host?"Go there":"Only the host moves the playback"}">${wtFmt(x.t)}${loop?" – "+wtFmt(x.end):""}</button><span class="grow small wtmkt">${esc(x.note)||'<span class="muted">No note</span>'}</span><span class="wtmka">${loop?`<label class="chk small" title="${host?"Loop between the start and the end":"Only the host moves the playback"}"><input type="checkbox" data-mkloop ${on?"checked":""} ${host?"":"disabled"}> Loop</label>`:`<button type="button" class="btn sm ghost" data-mkend disabled title="End the loop where the video is now (after ${wtFmt(x.t)})">Set end</button>`}</span><button type="button" class="btn sm ghost icon wtbmfull" data-mked aria-label="Edit" title="Edit the note and the end">${svg("edit",14)}</button><button type="button" class="btn sm ghost icon wtbmfull" data-mkdel aria-label="Delete" title="Delete">${svg("trash",14)}</button></div>`};
 const tick=()=>{if(!W.vid.isConnected||W.closed||!W.room||W.room.loc!==loc){close();return}
  if(!!W.room.amHost!==host&&!L.querySelector("textarea")){host=!!W.room.amHost;re()}
  const pos=W.vid.currentTime||0;if(!note.value)noteAt=null;const label=svg("plus",14)+"Add at "+wtFmt(noteAt==null?pos:noteAt);if(add.dataset.l!==label)add.innerHTML=add.dataset.l=label;
  L.querySelectorAll(".wtmk").forEach(n=>{const x=W.marks&&W.marks.marks.find(y=>y.id===n.dataset.id),b=n.querySelector("[data-mkend]");if(x&&b)b.disabled=!(pos>x.t)})};
 const noteState=new Map();
 const noteStop=id=>{const s=noteState.get(id);if(!s)return;if(s.raf){cancelAnimationFrame(s.raf);s.raf=0}if(s.timer){clearTimeout(s.timer);s.timer=0}s.at=0};
 const noteScroll=(sp,id)=>{if(sp.querySelector("textarea"))return;const max=sp.scrollWidth-sp.clientWidth;if(max<=1)return;
  let s=noteState.get(id);if(!s){s={pos:sp.scrollLeft||0,raf:0,timer:0,at:0,wait:false};noteState.set(id,s)}
  if(s.wait||s.raf)return;s.at=performance.now();
  const step=now=>{if(!sp.isConnected||sp.querySelector("textarea")||!sp.matches(":hover")){s.raf=0;return}
   const dt=(now-s.at)/1000;s.at=now;const mx=sp.scrollWidth-sp.clientWidth;if(mx<=1){s.raf=0;return}
   s.pos=Math.min(mx,s.pos+dt*40);sp.scrollLeft=s.pos;
   if(s.pos>=mx){s.raf=0;s.wait=true;s.timer=setTimeout(()=>{s.timer=0;s.wait=false;s.pos=0;sp.scrollLeft=0;if(sp.isConnected&&sp.matches(":hover")&&!sp.querySelector("textarea"))noteScroll(sp,id)},2000);return}
   s.raf=requestAnimationFrame(step)};
  s.raf=requestAnimationFrame(step)};
 L.addEventListener("pointerover",e=>{const sp=e.target.closest(".wtmkt");if(!sp||sp.contains(e.relatedTarget))return;const n=sp.closest(".wtmk");if(n)noteScroll(sp,n.dataset.id)});
 L.addEventListener("pointerout",e=>{const sp=e.target.closest(".wtmkt");if(!sp||sp.contains(e.relatedTarget))return;const n=sp.closest(".wtmk");if(n){const s=noteState.get(n.dataset.id);if(s){if(s.raf){cancelAnimationFrame(s.raf);s.raf=0}if(s.timer){clearTimeout(s.timer);s.timer=0}s.wait=false}}});
 L.addEventListener("click",e=>{const sp=e.target.closest(".wtmkt");if(!sp||sp.querySelector("textarea"))return;const n=sp.closest(".wtmk");if(!n)return;const s=noteState.get(n.dataset.id);if(s){if(s.raf){cancelAnimationFrame(s.raf);s.raf=0}if(s.timer){clearTimeout(s.timer);s.timer=0}s.wait=false;s.pos=0}sp.scrollLeft=0;if(sp.matches(":hover"))noteScroll(sp,n.dataset.id)});
 const re=()=>{const m=W.marks;if(!m)return;const top=L.scrollTop;L.innerHTML=m.marks.length?m.marks.map(row).join(""):'<p class="small muted">No bookmarks yet.</p>';L.scrollTop=top;L.querySelectorAll(".wtmk").forEach(n=>{const s=noteState.get(n.dataset.id),sp=n.querySelector(".wtmkt");if(s&&sp&&s.pos>0)sp.scrollLeft=s.pos});tick()};
 const post=async o=>{try{const got=await api("/api/watch/marks","POST",Object.assign({loc},o));if(!W.room||W.room.loc!==loc)return false;W.marks=got;wtLoopSync(W);re();return got}catch(x){toast(x.message,6000);return false}};
 // a device on an older version saves the bookmark but drops the end
 const setEnd=async(id,end,more)=>{const got=await post(Object.assign({op:"edit",id,end},more||{}));if(got&&end&&!(got.marks.find(y=>y.id===id)||{}).end)toast("The device that has this video needs an update to keep loop ends",6000);return got};
 note.addEventListener("input",()=>{if(noteAt==null&&note.value)noteAt=W.vid.currentTime||0;tick()});
 // small, or expanded while the window has the focus; the right edge stays where it is
 let big=false;const bigBtn=el.querySelector("[data-mkbig]");
 const size=()=>{const full=big&&document.hasFocus(),r=el.getBoundingClientRect().right;el.classList.toggle("full",full);if(r)el.style.left=Math.max(4,r-el.offsetWidth)+"px";
  const t=big?"Back to the small list":"Expand: add, edit and delete bookmarks";bigBtn.title=t;bigBtn.setAttribute("aria-label",t);bigBtn.innerHTML=big?WT_HIDE:svg("plus",14);};
 el.addEventListener("click",async e=>{if(e.target.closest("[data-mkx]")){close();return}
  if(e.target.closest("[data-mkbig]")){big=!big;size();if(!big)re();return}
  if(e.target.closest("[data-mkadd]")){const t=noteAt==null?W.vid.currentTime||0:noteAt,n=note.value;if(await post({op:"add",t,note:n})){note.value="";noteAt=null;tick()}return}
  const n=e.target.closest(".wtmk");if(!n)return;const id=n.dataset.id,x=W.marks.marks.find(y=>y.id===id);if(!x)return;
  if(e.target.closest("[data-mkgo]")){if(!W.room.amHost){toast("Only the host moves the playback for everyone");return}
   if(W.loop&&W.loop.on.has(id))W.loop.cur={id,t:x.t,end:x.end};if(W.loop)W.loop.last=null;W.ctl("seek",{pos:x.t})}
  else if(e.target.closest("[data-mkend]")){const pos=W.vid.currentTime||0;if(pos>x.t)setEnd(id,pos)}
  else if(e.target.closest("[data-mked]")){const sp=n.querySelector(".wtmkt");
   sp.innerHTML=`<textarea rows="2" style="width:100%">${esc(x.note)}</textarea><span class="row nowrap" style="gap:6px"><input class="wtbmend" value="${x.end?wtFmt(x.end):""}" data-was="${x.end?wtFmt(x.end):""}" placeholder="End, e.g. 1:25 (optional)" aria-label="End time"><button type="button" class="btn sm pri" data-mksave>Save</button></span><span class="xs muted">${esc(x.by)}${x.at?" · "+esc(new Date(x.at*1000).toLocaleString()):""}</span>`;sp.querySelector("textarea").focus()}
  else if(e.target.closest("[data-mksave]")){const i=n.querySelector(".wtbmend"),text=n.querySelector("textarea").value;
   if(i.value===i.dataset.was){post({op:"edit",id,note:text});return}
   const end=i.value.trim()?wtSecs(i.value):0;if(Number.isNaN(end)){toast("Type the end as minutes:seconds, such as 1:25");return}
   setEnd(id,end,{note:text})}
  else if(e.target.closest("[data-mkdel]"))post({op:"del",id})});
 el.addEventListener("change",e=>{const c=e.target.closest("[data-mkloop]");if(c)wtLoopTickBox(W,c.closest(".wtmk").dataset.id,c.checked)});
 el.addEventListener("keydown",e=>{if(e.key==="Escape"){e.preventDefault();e.stopPropagation();close()}});
 // in full screen only the player and what is in it shows
 const place=()=>{const fs=document.fullscreenElement||document.webkitFullscreenElement,to=fs||document.body;if(el.parentNode!==to)to.appendChild(el);clamp()};
 const clamp=(x,y)=>{const b=el.getBoundingClientRect();el.style.left=Math.max(4,Math.min(innerWidth-b.width-4,x==null?b.left:x))+"px";el.style.top=Math.max(4,Math.min(innerHeight-b.height-4,y==null?b.top:y))+"px"};
 const head=el.querySelector(".wtbmh");let grab=null;
 head.addEventListener("pointerdown",e=>{if(e.button!==0||e.target.closest("button"))return;const b=el.getBoundingClientRect();grab={x:e.clientX-b.left,y:e.clientY-b.top};head.setPointerCapture(e.pointerId);el.classList.add("drag");e.preventDefault()});
 head.addEventListener("pointermove",e=>{if(grab){WTBM.at=[e.clientX-grab.x,e.clientY-grab.y];clamp(...WTBM.at)}});
 ["pointerup","pointercancel"].forEach(k=>head.addEventListener(k,()=>{grab=null;el.classList.remove("drag")}));
 const grew=new ResizeObserver(()=>clamp()),timer=setInterval(tick,250);
 function close(){clearInterval(timer);noteState.forEach((_,id)=>noteStop(id));grew.disconnect();removeEventListener("resize",place);removeEventListener("focus",size);removeEventListener("blur",size);document.removeEventListener("fullscreenchange",place);document.removeEventListener("webkitfullscreenchange",place);el.remove();if(WTBM.el===el){WTBM.el=WTBM.W=null}}
 Object.assign(WTBM,{el,W,close,re});
 document.body.appendChild(el);size();re();
 // first at the top right of the picture, later where it was left
 const v=W.vid.getBoundingClientRect(),at=WTBM.at||[v.right-el.offsetWidth-10,v.top+10];el.style.left=at[0]+"px";el.style.top=at[1]+"px";place();
 addEventListener("resize",place);addEventListener("focus",size);addEventListener("blur",size);document.addEventListener("fullscreenchange",place);document.addEventListener("webkitfullscreenchange",place);grew.observe(el)}

// ---------- loops over bookmarks ----------
// W.loop: {on: the ticked bookmarks' ids, cur: the loop being played, last: where the last look was,
// jump: a jump on its way}. A loop unticked while it plays still finishes that pass.
const wtLoops=W=>W.loop&&W.marks?W.marks.marks.filter(x=>x.end>x.t&&W.loop.on.has(x.id)):[];
const wtLoopOrder=(a,b)=>a.t-b.t||a.end-b.end||(a.id<b.id?-1:a.id>b.id?1:0);
function wtLoopGo(W,x){const L=W.loop,v=W.vid;L.cur={id:x.id,t:x.t,end:x.end};L.last=null;L.jump={t:x.t,until:Date.now()+4000};
 const ran=v.ended;W.ctl("seek",{pos:x.t});if(ran&&W.solo)v.play().catch(()=>{})}
// ticking the first box starts that loop; ticking another only puts it in the queue
function wtLoopTickBox(W,id,on){const L=W.loop||(W.loop={on:new Set(),cur:null,last:null,jump:null,timer:0});
 const idle=!wtLoops(W).length&&!L.cur;if(on)L.on.add(id);else L.on.delete(id);
 const x=W.marks.marks.find(y=>y.id===id);
 if(on&&idle&&x){const pos=W.vid.currentTime;L.cur={id,t:x.t,end:x.end};L.last=null;if(pos<x.t||pos>=x.end)wtLoopGo(W,x)}
 wtLoopSync(W)}
// after a tick or a change to the bookmarks: drop what is gone, and start or stop watching
function wtLoopSync(W){const L=W.loop;if(!L||!W.marks)return;
 for(const id of [...L.on])if(!W.marks.marks.some(x=>x.id===id&&x.end>x.t))L.on.delete(id);
 if(L.cur){const x=W.marks.marks.find(y=>y.id===L.cur.id);if(x&&x.end>x.t)Object.assign(L.cur,{t:x.t,end:x.end});else L.cur=null}
 if(!L.on.size)L.cur=null;
 if(L.on.size&&!L.timer)L.timer=setInterval(()=>wtLoopLook(W),100);else if(!L.on.size&&L.timer){clearInterval(L.timer);L.timer=0}
 const b=W.vid.closest(".wtg");if(b)b.querySelectorAll(".wtbm").forEach(x=>x.classList.toggle("looping",L.on.size>0))}
function wtLoopStop(W){const L=W.loop;if(!L)return;clearInterval(L.timer);W.loop=null;const b=W.vid.closest(".wtg");if(b)b.querySelectorAll(".wtbm").forEach(x=>x.classList.remove("looping"))}
function wtLoopLook(W){const L=W.loop,v=W.vid;if(!L)return;if(!v.isConnected||W.closed){wtLoopStop(W);return}
 if(!W.room||!W.room.amHost||v.seeking||(v.paused&&!v.ended))return;
 const pos=v.currentTime;
 if(L.jump){if(Math.abs(pos-L.jump.t)>1.5&&Date.now()<L.jump.until)return;L.jump=null;L.last=pos;return}
 const last=L.last;L.last=pos;if(last==null)return;
 const step=pos-last;if(step<=0||step>3)return; // only playing on counts, not a jump by hand
 const stop=x=>v.duration?Math.min(x.end,v.duration-0.3):x.end,passed=x=>last<stop(x)&&pos>=stop(x);
 const all=wtLoops(W).sort(wtLoopOrder),c=L.cur;
 // inside the loop being played only its own end counts; elsewhere the end of any ticked loop
 const done=c&&pos>=c.t-0.5&&last<stop(c)?(passed(c)?c:null):all.find(passed);
 if(!done)return;
 const next=all.find(x=>wtLoopOrder(x,done)>0)||all[0];if(next)wtLoopGo(W,next)}

// "#/pop/watch/<room>": the room's window
VIEWS.watch=V=>{const id=POP?POP.arg:S.sub;if(!POP&&!wtPhone()&&!wtTouchWeb()){ACT.popOut("watch/"+id);go("activities/media");return}
 if(WT.w&&WT.w.id===id&&V.contains(WT.w.box))return;
 document.body.classList.add("mediapop");V.innerHTML='<div class="wtpop"></div>';
 const h=mbHandTake();if(h){mbConnect(h.v||{server:""},Object.assign(h,{channel:0}))}
 wtMount(V.firstElementChild,id);if(h){WT.w.voiceOn=true}
 if(POP){const pb=$("#popbar");if(pb!==NOWHERE){const close=pb.querySelector("[data-pw=close]");if(close)close.addEventListener("click",()=>wtLeave(),true)}}};

// "#/pop/rooms": the rooms and Create room on their own (the Android app's Media player)
VIEWS.rooms=V=>{document.body.classList.add("mediapop");V.innerHTML='<div id="wtlist" style="padding:12px"></div>';toolsWatch($("#wtlist"))};

// ---- 0.9.5: guest links to a room: friends watch along in a web browser, without an account ----
// As voice's Invite (ACT.mbInvite): a link (and QR code) that lasts the hours chosen or until the
// room closes. Guests see the picture in step, the room's chat and who is in it, and can talk in
// the room's voice channel; they never play, pause or host. The host, the link's maker and the
// master or an administrator can remove a guest, or end a link (removing everyone it let in).
function wtInvite(W){if(!W.room)return;dialog({title:"Invite guests to this room",cancel:"Close",wide:true,body:'<div id="wtgv"><p class="small muted"><span class="spin"></span> Loading…</p></div>',
 init:d=>{d.querySelector("#dform").addEventListener("submit",e=>e.preventDefault(),true);wtgList(W,d.querySelector("#wtgv"))}})}
async function wtgList(W,box,err){const id=W.id;let r;try{r=await api(`/api/watch/guests?id=${encodeURIComponent(id)}&device=${encodeURIComponent(S.me.node)}`,undefined,undefined,wtHub())}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const links=r.links||[];
 box.innerHTML=`<p class="small muted">A link friends open in Chrome, Edge, Firefox or Safari to watch this room with you, without Action Tunnel or an account. They type a name and see the picture in step with everyone, the room's chat, and can talk in its voice channel. Only the host plays and pauses.</p>
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:8px"><label class="f">Who it's for (optional)<input type="text" name="label" maxlength="60" placeholder="e.g. Sam"></label>
  <label class="f">Lasts<select name="hours">${MBG_HOURS.map(x=>`<option value="${x[0]}"${x[0]===24?" selected":""}>${esc(x[1])}</option>`).join("")}</select></label>
  ${tunSelect(r.tunnel)}</div>
  <p class="xs muted">A link also ends when the room closes. Turn the zero-account tunnel on if friends can't reach your router port directly.</p>
  <div class="row" style="margin-top:10px"><button class="btn pri" type="button" id="wtgmk">${svg("link",16)}Make a guest link</button></div><p class="small crit${err?"":" hide"}" id="wtgerr">${esc(err||"")}</p>
  ${links.length?`<h4 class="lbl" style="margin-top:14px">Links in force</h4><div class="col" style="gap:8px">${links.map(g=>`<div class="col" style="gap:4px"><div class="row nowrap" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell">${esc(g.label||"Guest link")}</span><span class="xs muted">${["until "+when(g.exp),g.tunnel?"through the tunnel":"",g.guests.length?g.guests.length+" in now":"",g.uses?"used "+g.uses+"×":"","by "+g.by].filter(Boolean).map(esc).join(" · ")}</span></div><button class="btn sm ghost crit" type="button" data-wtgend="${esc(g.id)}" title="End the link: everyone in by it leaves">End</button>${liveCopy(g,"/guest/watch")}</div>
   ${g.guests.map(x=>`<div class="row nowrap" style="gap:8px;padding-left:14px">${svg("user",14)}<span class="small ell grow">${esc(x.name)} <span class="xs muted">(guest)</span></span><button class="btn sm ghost" type="button" data-wtgrm="${esc(x.sid)}" title="Remove ${esc(x.name)} from the room's picture, chat and voice">Remove</button></div>`).join("")}</div>`).join("")}</div>`:""}`;
 const v=k=>box.querySelector(`[name="${k}"]`).value,del=async q=>{try{await api(`/api/watch/guests?id=${encodeURIComponent(id)}&device=${encodeURIComponent(S.me.node)}&${q}`,"DELETE",undefined,wtHub());wtgList(W,box)}catch(e){wtgList(W,box,e.message)}};
 box.querySelectorAll("[data-wtgend]").forEach(b=>b.onclick=async()=>{if(!await confirmDo("End this guest link? Everyone who came in by it leaves the room.","End link",true))return;b.disabled=true;del("link="+encodeURIComponent(b.dataset.wtgend))});
 box.querySelectorAll("[data-wtgrm]").forEach(b=>b.onclick=()=>{b.disabled=true;del("guest="+encodeURIComponent(b.dataset.wtgrm))});
 box.querySelector("#wtgmk").onclick=async e=>{const b=e.currentTarget,er=box.querySelector("#wtgerr");b.disabled=true;b.lastChild.textContent="Making…";er.classList.add("hide");
  try{const tp=v("tunnel"),m=await api("/api/watch/guests","POST",{id,device:S.me.node,hours:+v("hours"),label:v("label").trim(),tunnel:tp!=="none",tunnelProvider:tp!=="none"?tp:""},wtHub());m.noTunnel=tp!=="none"&&!m.tunnel;await wtgMade(W,box,m)}
  catch(x){er.textContent=x.message;er.classList.remove("hide");b.disabled=false;b.lastChild.textContent="Make a guest link"}}}
async function wtgMade(W,box,m){if(!m.url&&m.token&&qrOrigin())m.url=qrOrigin()+"/guest/watch#"+m.token; // no internet address: this page's own (works at home)
 const back=`<div class="row" style="margin-top:12px;gap:8px"><button class="btn sm ghost" type="button" id="wtgback">${svg("plus",14)}Another link</button></div>`;
 if(!m.url){box.innerHTML=`<p class="small crit">${esc(m.warn||"No internet address is known for the cluster.")}</p>`+back}
 else{let qr="";try{qr=(await api("/api/site/qr?addr="+encodeURIComponent(m.url))).qr||""}catch(e){}
  box.innerHTML=`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap">${qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(qr))}" title="Enlarge"><img src="${esc(safeUrl(qr))}" width="220" height="220" alt="QR code of the guest link"></button>`:""}
   <div class="col grow" style="gap:8px;min-width:220px;flex-basis:300px"><h4>Guest link ready</h4>${noTunnelNote(m)}${copyField("Link",m.url,m.url)}
   <p class="small">Friends open it (or scan the code) in Chrome, Edge, Firefox or Safari, type a name and watch along. It works until ${esc(when(m.exp))}, or until the room closes. It can be copied again from the list of links.</p>
   ${m.warn&&!m.noTunnel?`<p class="small warn">${esc(m.warn)}</p>`:""}<p class="xs muted">Their browser may warn about the certificate the first time; they can continue.</p>
   ${navigator.share?`<div><button class="btn sm" type="button" id="wtgshare">Share…</button></div>`:""}</div></div>`+back;
  const sh=box.querySelector("#wtgshare");if(sh)sh.onclick=()=>navigator.share({title:"Watch Together",text:"Watch with me: "+m.url}).catch(()=>{})}
 box.querySelector("#wtgback").onclick=()=>wtgList(W,box)}
