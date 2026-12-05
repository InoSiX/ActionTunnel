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
// the bookmarks icon: a bookmark with a play sign between two pieces of film
const WT_BM=`<svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true" fill="currentColor" fill-rule="evenodd"><path d="M2.8 7h4.2v10H2.8a.8.8 0 0 1-.8-.8V7.8a.8.8 0 0 1 .8-.8ZM3.3 7.6v1.3h1.2V7.6Zm2 0v1.3h1.2V7.6ZM3.3 9.6v4.8h3.2V9.6Zm0 5.5v1.3h1.2v-1.3Zm2 0v1.3h1.2v-1.3Z"/><path d="M21.2 7H17v10h4.2a.8.8 0 0 0 .8-.8V7.8a.8.8 0 0 0-.8-.8ZM20.7 7.6v1.3h-1.2V7.6Zm-2 0v1.3h-1.2V7.6Zm2 2v4.8h-3.2V9.6Zm0 5.5v1.3h-1.2v-1.3Zm-2 0v1.3h-1.2v-1.3Z"/><path d="M8.5 3.5h7a1 1 0 0 1 1 1v15.4a.6.6 0 0 1-1 .45L12 17.2l-3.5 3.15a.6.6 0 0 1-1-.45V4.5a1 1 0 0 1 1-1ZM10.4 7.4v5.6l4.5-2.8Z"/></svg>`;
const wtFmt=s=>{s=Math.max(0,Math.floor(s||0));const h=Math.floor(s/3600),m=Math.floor(s%3600/60),x=s%60;return (h?h+":"+String(m).padStart(2,"0"):m)+":"+String(x).padStart(2,"0")};

// Activities › Media player: the open rooms and Create room
async function toolsWatch(el){el.innerHTML=`<section class="card"><div class="row between"><h3>Media player</h3><button class="btn pri" data-act="watchCreate">${svg("plus",16)}Create room</button></div>
 <p class="small muted">Watch a video or listen to music from a published folder together. Whoever creates the room chooses what plays and plays, pauses and seeks for everyone; the others set their own volume. Each room has its own chat and voice channel, open while someone is in it.${wtPhone()?"":" A room opens in a window of its own."}</p>
 <div id="wtrooms" class="col" style="gap:6px;margin-top:10px"><p class="small"><span class="spin"></span> Looking for open rooms…</p></div></section>`;
 const draw=async()=>{const b=$("#wtrooms");if(b===NOWHERE)return false;let r;try{r=await api("/api/watch",undefined,undefined,wtHub())}catch(e){b.innerHTML=`<p class="warn small">${esc(e.message)}</p>`;return}
  b.innerHTML=r.rooms.length?r.rooms.map(x=>`<div class="li" style="padding:8px 0;border-top:1px solid var(--line)"><span class="row nowrap" style="gap:8px;min-width:0">${svg(wtAudio(x.name)?"audio":"play",18)}<span class="col" style="min-width:0"><b class="ell">${esc(x.name||"Nothing chosen yet")}</b><span class="xs muted">${esc(x.host)} hosts · ${x.members.length} in the room · ${!x.loc?"waiting for the host to choose":x.playing?"playing":"paused"} · ${esc(x.chan)}</span></span></span><button class="btn sm pri" data-act="watchJoin" data-arg="${esc(x.id)}">Join</button></div>`).join(""):'<p class="small muted">No room is open. Create one to start.</p>'};
 every(5000,draw)}

// choosing a file from the published folders (subfolders can be opened). allowNone: the room may
// open with nothing chosen yet.
async function wtPick(title,ok,allowNone){let roots=[];try{roots=(await usageRoots()).filter(x=>x[2]&&x[0][0]==="n")}catch(e){}
 if(!roots.length){toast("No published folder is online");return allowNone?"":null}
 let pick="";
 const r=await dialog({title,ok,body:`<p class="small">Choose the video or music to play from a published folder. Everyone in the room needs access to that folder.${allowNone?" You can also open the room now and choose once everyone is there.":""}</p>
  <label class="f">Published folder<select id="wtroot">${roots.map(([k,l])=>`<option value="${esc(k)}">${esc(l)}</option>`).join("")}</select></label>
  <div class="crumbs small" id="wtcr" style="margin:8px 0 4px"></div><div id="wtls" class="wtls" role="listbox" aria-label="Files"></div><p class="xs muted" id="wtpk">Nothing chosen yet.</p>`,
  init:d=>{let base=d.querySelector("#wtroot").value,sub=[];
   const list=async()=>{const ls=d.querySelector("#wtls"),cr=d.querySelector("#wtcr");ls.innerHTML='<p class="small"><span class="spin"></span></p>';
    cr.innerHTML=`<button type="button" data-wtc="0">${esc(roots.find(x=>x[0]===base)[1])}</button>`+sub.map((x,i)=>`/<button type="button" data-wtc="${i+1}">${esc(x)}</button>`).join("");
    let e;try{e=(await api("/api/fs/list?loc="+encodeURIComponent(base+(sub.length?"/"+sub.join("/"):"")))).entries||[]}catch(x){ls.innerHTML=`<p class="warn small">${esc(x.message)}</p>`;return}
    const ds=e.filter(x=>x.dir).sort((x,y)=>x.name.localeCompare(y.name)),fs=e.filter(x=>!x.dir&&wtMedia(x.name)).sort((x,y)=>x.name.localeCompare(y.name));
    ls.innerHTML=ds.map(x=>`<button type="button" class="wtit" data-wtd="${esc(x.name)}">${svg("folder",16)}<span class="ell grow">${esc(x.name)}</span></button>`).join("")+fs.map(x=>{const loc=base+"/"+sub.concat(x.name).join("/");return `<button type="button" class="wtit${loc===pick?" on":""}" data-wtf="${esc(loc)}" role="option" aria-selected="${loc===pick}">${svg(wtAudio(x.name)?"audio":"play",16)}<span class="ell grow">${esc(x.name)}</span><span class="xs muted">${bytes(x.size||0)}</span></button>`}).join("")||'<p class="small muted" style="padding:8px">No video or music here.</p>'};
   d.querySelector("#wtroot").onchange=e=>{base=e.target.value;sub=[];list()};
   d.querySelector("#wtcr").onclick=e=>{const b=e.target.closest("[data-wtc]");if(!b)return;e.preventDefault();sub=sub.slice(0,+b.dataset.wtc);list()};
   d.querySelector("#wtls").onclick=e=>{const b=e.target.closest("[data-wtd],[data-wtf]");if(!b)return;e.preventDefault();
    if(b.dataset.wtd){sub.push(b.dataset.wtd);list();return}
    pick=b.dataset.wtf;d.querySelectorAll(".wtit.on").forEach(x=>{x.classList.remove("on");x.setAttribute("aria-selected","false")});b.classList.add("on");b.setAttribute("aria-selected","true");d.querySelector("#wtpk").textContent="Plays: "+pick.split("/").pop()};
   d.querySelector("#wtls").ondblclick=e=>{const b=e.target.closest("[data-wtf]");if(b)d.querySelector("#dok").click()};
   list()},onOk:()=>{if(!pick&&!allowNone){toast("Choose a video or music file");return false}return true}});
 if(!r)return null;return pick}

ACT.watchCreate=async()=>{const pick=await wtPick("Create a room","Create room",true);if(pick===null)return;wtCreate(pick)};
async function wtCreate(loc){let rm;try{rm=await api("/api/watch","POST",{loc:loc||"",device:S.me.node},wtHub())}catch(e){toast(e.message,6000);return}
 toast("Room open: "+rm.chan);wtOpen(rm.id)}
// from the media viewer: a room for the file on screen
ACT.watchFile=a=>wtCreate(a);
ACT.watchJoin=a=>wtOpen(a);

// 0.8.0: a room is always a window of its own (the phone app shows it full screen)
function wtOpen(id){if(POP&&POP.kind==="rooms"){location.replace(location.href.split("#")[0]+"#/pop/watch/"+id);location.reload();return}
 if(POP&&POP.kind==="watch"&&WT.w&&WT.w.id===id)return;
 ACT.popOut("watch/"+id)}

function wtLeave(){const W=WT.w;if(!W)return;WT.w=null;W.closed=true;clearInterval(W.t);clearInterval(W.tt);document.removeEventListener("keydown",W.keys,true);
 api("/api/watch/ctl","POST",{id:W.id,op:"leave",device:S.me.node},wtHub()).catch(()=>{});
 if(W.room)api("/api/chat","POST",{chan:W.room.chan,text:"/part",device:S.me.node},wtHub()).catch(()=>{});
 if(MB.wantChan){MB.wantChan="";if(MB.me)ACT.mbBye()}}

function wtMount(box,id){const W=WT.w={id,box,ver:0,off:0,room:null,seq:0,msgs:[],closed:false,loc:null};
 box.innerHTML=`<div class="wtg" id="wtroom">
  <div class="wtv"><div class="wtstage"><video playsinline preload="auto"></video><div class="wtcover"><p class="small"><span class="spin"></span> Joining the room…</p></div></div>
   <div class="wtbar row nowrap">
    <span class="wthostctl row nowrap hide" style="gap:2px"><button class="btn sm ghost icon" data-wt="back" aria-label="Back 10 seconds" title="Back 10 seconds (←)">${svg("back",16)}</button><button class="btn sm ghost icon" data-wt="pp" aria-label="Play" title="Play or pause for everyone (Space, or click the picture)">${svg("play",16)}</button><button class="btn sm ghost icon wtfwd" data-wt="fwd" aria-label="Forward 10 seconds" title="Forward 10 seconds (→)">${svg("back",16)}</button></span>
    <span class="small wtpos muted">0:00</span><input type="range" class="wtseek grow" min="0" max="1000" value="0" aria-label="Position" disabled><span class="small muted wtdur">0:00</span>
    <select class="wtrate hide" aria-label="Speed" title="Speed, for everyone">${[0.5,0.75,1,1.25,1.5,2].map(x=>`<option value="${x}" ${x===1?"selected":""}>${x}×</option>`).join("")}</select>
    <button class="btn sm ghost icon" data-wt="mute" aria-label="Mute" title="Mute, only for you (M)">${svg("audio",16)}</button><input type="range" class="wtvol" min="0" max="100" value="${wtVol()}" aria-label="Your volume" title="Your volume, only for you (↑ ↓)">
    <button class="btn sm ghost icon wtbm" data-wt="marks" aria-label="Bookmarks" title="Bookmarks">${WT_BM}</button>
    <button class="btn sm ghost icon wthostctl hide" data-wt="media" aria-label="Change what plays" title="Change what plays (from the published folders)">${svg("folder",16)}</button>
    <button class="btn sm ghost icon" data-wt="pip" aria-label="Picture in picture" title="Picture in picture">${svg("window",16)}</button>
    <button class="btn sm ghost icon" data-wt="set" aria-label="Settings" title="Settings: voice, microphone, speakers, push to talk">${svg("settings",16)}</button>
    <button class="btn sm ghost icon" data-wt="full" aria-label="Full screen" title="Full screen (F)">${svg("popout",16)}</button></div>
   <div class="wtppl" aria-label="People in the room"></div><div class="xs muted wtwho"></div></div>
  <div class="wts"><div class="wtchat"><div class="wtsh row between"><b class="small ell wtchan"></b><span class="xs muted wtcount"></span></div>
   <div class="wtlog chlog" role="log" aria-live="polite"></div>
   <form class="row nowrap wtsay" style="gap:6px;padding:8px;border-top:1px solid var(--line)" autocomplete="off"><input class="wtin" placeholder="Message to the room" maxlength="2000"><button class="btn sm">Send</button></form></div>
   <div id="wtvoice" class="wtvoice"></div></div>
  <button type="button" class="wttab" data-wt="side" aria-expanded="false" aria-label="Chat, voice and people" title="Chat, voice and people">‹</button></div>`;
 // phones (the Android app) and narrow windows: chat, voice and people wait behind a small "<" tab
 const g=box.querySelector(".wtg"),compact=()=>g.classList.toggle("wtc",!g.classList.contains("wtfs")&&(wtPhone()||box.clientWidth<760));compact();
 new ResizeObserver(compact).observe(box);
 const vid=box.querySelector("video"),cover=box.querySelector(".wtcover"),seek=box.querySelector(".wtseek"),vol=box.querySelector(".wtvol"),rate=box.querySelector(".wtrate");W.vid=vid;
 vid.volume=wtVol()/100;
 const setVol=v=>{v=Math.max(0,Math.min(100,Math.round(v)));vol.value=v;vid.volume=v/100;vid.muted=false;box.querySelector("[data-wt=mute]").style.opacity=1;try{localStorage.setItem("at_wtvol",v)}catch(e){}};
 vol.oninput=()=>setVol(+vol.value);
 vid.addEventListener("timeupdate",()=>{box.querySelector(".wtpos").textContent=wtFmt(vid.currentTime);if(vid.duration&&!W.dragging)seek.value=Math.round(1000*vid.currentTime/vid.duration)});
 vid.addEventListener("loadedmetadata",()=>{box.querySelector(".wtdur").textContent=wtFmt(vid.duration);wtFollow(W,true)});
 vid.addEventListener("error",()=>{if(!W.room||!W.room.loc)return;cover.style.display="";cover.innerHTML=`<p class="small crit">This file cannot be played here${vid.error&&vid.error.message?": "+esc(vid.error.message):""}. Its format may not be supported by this ${WV?"app":"browser"} (MKV and AVI often are not; MP4 and WebM are).</p>${W.room.amHost?`<button class="btn sm" data-wt="media">${svg("folder",14)}Choose another file</button>`:""}`});
 // the host's own actions go to everyone
 const ctl=(op,extra)=>{if(!W.room||!W.room.amHost||W.quiet)return Promise.resolve();return api("/api/watch/ctl","POST",Object.assign({id,op,pos:vid.currentTime,device:S.me.node},extra||{}),wtHub()).then(r=>{if(r&&r.ver)W.ver=Math.max(W.ver,r.ver-1)}).catch(e=>toast(e.message))};
 W.ctl=ctl;
 vid.addEventListener("play",()=>ctl("play"));vid.addEventListener("pause",()=>{if(!vid.ended)ctl("pause")});vid.addEventListener("seeked",()=>ctl("seek"));
 seek.addEventListener("input",()=>{W.dragging=true});seek.addEventListener("change",()=>{W.dragging=false;if(W.room&&W.room.amHost&&vid.duration)vid.currentTime=vid.duration*seek.value/1000});
 rate.onchange=()=>{vid.playbackRate=+rate.value;ctl("rate",{rate:+rate.value})};
 let toldHost=0;const hostOnly=()=>{if(Date.now()-toldHost>6000){toldHost=Date.now();toast(W.room?esc(W.room.host)+" hosts the room and plays, pauses and seeks for everyone":"Only the host plays and pauses")}};
 const act={
  pp:()=>{if(!W.room||!W.room.loc)return;if(!W.room.amHost)return hostOnly();vid.paused?vid.play().catch(()=>{}):vid.pause()},
  back:()=>{if(!W.room||!W.room.amHost)return hostOnly();vid.currentTime=Math.max(0,vid.currentTime-10)},
  fwd:()=>{if(!W.room||!W.room.amHost)return hostOnly();vid.currentTime=Math.min(vid.duration||1e9,vid.currentTime+10)},
  mute:()=>{vid.muted=!vid.muted;box.querySelector("[data-wt=mute]").style.opacity=vid.muted?.45:1},
  full:()=>{document.fullscreenElement?document.exitFullscreen():g.requestFullscreen&&g.requestFullscreen().catch(()=>{})},
  pip:()=>{if(document.pictureInPictureElement)document.exitPictureInPicture().catch(()=>{});else if(vid.requestPictureInPicture)vid.requestPictureInPicture().catch(e=>toast(e.message))},
  marks:()=>wtMarks(W),
  set:()=>ACT.mbAudio(),
  media:async()=>{if(!W.room||!W.room.amHost)return hostOnly();const p=await wtPick("Change what plays","Play this",false);if(!p)return;
   try{await api("/api/watch/ctl","POST",{id,op:"media",loc:p,device:S.me.node},wtHub())}catch(e){toast(e.message)}},
  go:()=>{cover.style.display="none";wtFollow(W,true)},
  end:()=>confirmDo("End the room for everyone?","End room",true).then(ok=>{if(ok)api("/api/watch/ctl","POST",{id,op:"end",device:S.me.node},wtHub()).catch(e=>toast(e.message))}),
  side:b=>{const o=g.classList.toggle("open");b.textContent=o?"›":"‹";b.setAttribute("aria-expanded",o)},
  voice:()=>wtVoiceJoin()};
 box.addEventListener("click",e=>{const b=e.target.closest("[data-wt]");if(!b)return;e.preventDefault();const f=act[b.dataset.wt];if(f)f(b)});
 // a click on the picture plays or pauses (the host's)
 vid.addEventListener("click",()=>act.pp());
 vid.addEventListener("play",()=>box.querySelector("[data-wt=pp]").innerHTML=svg("pause",16));vid.addEventListener("pause",()=>box.querySelector("[data-wt=pp]").innerHTML=svg("play",16));
 // keys, while this window is in front and no text box has the focus
 W.keys=e=>{if(W.closed||e.ctrlKey||e.altKey||e.metaKey)return;wtIdle();const t=e.target;if(t&&t.closest&&t.closest("input:not([type=range]),textarea,select,[contenteditable=true]"))return;if(document.querySelector("dialog[open]"))return;
  const k=e.code;if(k==="Space"&&MBDEV&&MBDEV.ptt==="Space")return; // push to talk wins
  const m={Space:"pp",KeyK:"pp",ArrowLeft:"back",ArrowRight:"fwd",KeyM:"mute",KeyF:"full"}[k];
  if(m){e.preventDefault();act[m]();return}
  if(k==="ArrowUp"||k==="ArrowDown"){e.preventDefault();setVol(+vol.value+(k==="ArrowUp"?5:-5));toast("Volume "+vol.value+"%",900);return}
  if(k==="KeyB"){e.preventDefault();wtMarks(W,true)}};
 document.addEventListener("keydown",W.keys,true);
 // full screen: chat and voice float over the picture, faint until the pointer is over them
 document.addEventListener("fullscreenchange",()=>{const on=document.fullscreenElement===g;g.classList.toggle("wtfs",on);compact();wtIdle()});
 // 0.8.2: in full screen the controls, chat, voice and the pointer hide after 3 quiet seconds of playback;
 // moving the pointer, a click or a key brings them back. They stay while paused or while the pointer is over them.
 const wtIdle=()=>{g.classList.remove("wtidle");clearTimeout(W.idle);if(!g.classList.contains("wtfs"))return;
  W.idle=setTimeout(()=>{if(W.closed||!g.classList.contains("wtfs")||vid.paused)return;
   const a=document.activeElement;if(g.querySelector(".wtbar:hover,.wtppl:hover,.wtchat:hover,.wtvoice:hover,.wtchat:focus-within")||(a&&a.matches&&a.matches("select")))return wtIdle();
   g.classList.add("wtidle")},3000)};
 ["pointermove","pointerdown","wheel"].forEach(t=>g.addEventListener(t,wtIdle,{passive:true}));
 vid.addEventListener("play",wtIdle);vid.addEventListener("pause",wtIdle);
 box.querySelector(".wtsay").onsubmit=e=>{e.preventDefault();const i=box.querySelector(".wtin"),t=i.value.trim();if(!t||!W.room)return;i.value="";
  api("/api/chat","POST",{chan:W.room.chan,text:t,device:S.me.node},wtHub()).catch(x=>toast(x.message))};
 addEventListener("beforeunload",()=>{if(!WT.w||WT.w.closed)return;const h={"X-AT":"1","Content-Type":"application/json"};if(wtHub()!==S.me.node)h["X-AT-Node"]=wtHub();
  try{fetch("/api/watch/ctl",{method:"POST",keepalive:true,credentials:"same-origin",headers:h,body:JSON.stringify({id,op:"leave",device:S.me.node})})}catch(e){}
  if(W.room)try{fetch("/api/chat",{method:"POST",keepalive:true,credentials:"same-origin",headers:h,body:JSON.stringify({chan:W.room.chan,text:"/part",device:S.me.node})})}catch(e){}});
 wtVoiceDraw();wtRoomLoop(W);W.t=setInterval(()=>{wtFollow(W,false);wtVoiceHeal(W)},2500);W.tt=setInterval(()=>wtPeople(W),300)}
const wtVol=()=>{try{const v=localStorage.getItem("at_wtvol");return v==null?80:+v}catch(e){return 80}};

// the room's state, as soon as it changes (long poll)
async function wtRoomLoop(W){let first=true;
 while(!W.closed){let r;
  try{r=await api(`/api/watch/room?id=${encodeURIComponent(W.id)}&device=${encodeURIComponent(S.me.node)}&ver=${first?0:W.ver}&wait=${first?0:1}`,undefined,undefined,wtHub())}
  catch(e){if(W.closed)return;if(/closed|404/.test(e.message)){wtEnded(W,e.message);return}await new Promise(ok=>setTimeout(ok,3000));continue}
  if(W.closed)return;W.off=r.now-Date.now();const was=W.room;W.room=r;W.ver=r.ver;
  if(first){first=false;wtChatLoop(W);wtVoiceDraw();if(W.voiceOn){MB.wantChan=r.voice;if(MB.me)mbSend({t:"mkchan",name:r.voice})}}
  if(r.loc!==W.loc)wtLoad(W);
  wtHead(W);if(!was||was.amHost!==r.amHost)wtRole(W);wtFollow(W,false)}}
function wtEnded(W,why){const c=W.box.querySelector(".wtcover");if(c){c.style.display="";c.innerHTML=`<p class="small">The room has closed.</p><p class="xs muted">${esc(why)}</p>`}try{W.vid.pause()}catch(e){}W.closed=true;clearInterval(W.t);clearInterval(W.tt)}
// what plays (again when the host changes it); with nothing chosen, what everyone waits for
function wtLoad(W){const r=W.room,st=W.box.querySelector(".wtstage"),cover=W.box.querySelector(".wtcover");W.loc=r.loc;W.hostInit=false;W.marks=null;
 st.classList.remove("wtaud");const art=st.querySelector(".wtart");if(art)art.remove();
 if(!r.loc){try{W.vid.pause()}catch(e){}W.vid.removeAttribute("src");W.vid.load();cover.style.display="";
  cover.innerHTML=r.amHost?`<p>${svg("folder",40)}</p><p class="small">Nothing is playing yet. Choose a video or music file from a published folder; everyone in the room sees it at once.</p><button class="btn pri" data-wt="media">${svg("folder",16)}Choose what to play</button>`
   :`<p><span class="spin"></span></p><p class="small">Waiting for <b>${esc(r.host)}</b>, who hosts the room, to choose what to play.</p><p class="xs muted">Chat and voice work meanwhile.</p>`;return}
 W.vid.src="/api/fs/read?preview=1&loc="+encodeURIComponent(r.loc);
 if(wtAudio(r.name)){st.classList.add("wtaud");st.insertAdjacentHTML("afterbegin",`<div class="wtart">${svg("audio",72)}<b>${esc(r.name)}</b></div>`)}
 cover.style.display="none"}
function wtHead(W){const r=W.room,b=W.box,t=(r.name||"Nothing chosen yet")+" · media player";if(POP){document.title=t+" · Action Tunnel";const pb=$("#popbar");if(pb!==NOWHERE){const tb=pb.querySelector("b");if(tb)tb.textContent=t}}
 b.querySelector(".wtchan").textContent=r.chan;b.querySelector(".wtcount").textContent=r.members.length+(r.members.length===1?" person":" people");
 b.querySelector(".wtwho").innerHTML=`${r.amHost?"You host this room: choose what plays, play, pause and seek for everyone.":"Hosted by <b>"+esc(r.host)+"</b>, who plays and pauses. Your volume is yours."}${r.amHost?` · <a href="#" data-wt="end">End the room</a>`:""}`;wtPeople(W,true)}
// the host gets the controls; everyone else gets the picture and their own volume
function wtRole(W){const h=W.room.amHost,b=W.box;W.vid.controls=false;b.querySelectorAll(".wthostctl").forEach(x=>x.classList.toggle("hide",!h));b.querySelector(".wtrate").classList.toggle("hide",!h);b.querySelector(".wtseek").disabled=!h;
 W.box.querySelector(".wtstage").style.cursor=h?"pointer":"default";if(!W.room.loc)wtLoad(W)}
// follow the host: a difference of more than a second and a half is caught up at once
function wtFollow(W,force){const r=W.room,v=W.vid;if(!r||!v||W.closed||!r.loc||!v.readyState&&!force)return;
 const rt=r.rate||1,target=r.pos+(r.playing?Math.max(0,(Date.now()+W.off-r.at)/1000)*rt:0);
 if(v.playbackRate!==rt)v.playbackRate=rt;const rs=W.box.querySelector(".wtrate");if(rs&&document.activeElement!==rs)rs.value=String(rt);
 if(r.amHost){if(!W.hostInit&&v.readyState){W.hostInit=true;W.quiet=true;if(Math.abs(v.currentTime-target)>1.5)v.currentTime=target;(r.playing?v.play():Promise.resolve(v.pause())).catch(()=>{}).finally(()=>setTimeout(()=>W.quiet=false,400))}return}
 if(v.readyState&&Math.abs(v.currentTime-target)>1.5&&(!v.duration||target<v.duration))v.currentTime=target;
 if(r.playing&&v.paused){v.play().catch(()=>{const c=W.box.querySelector(".wtcover");c.style.display="";c.innerHTML=`<button class="btn pri" data-wt="go">${svg("play",16)}Join the playback</button><p class="xs muted" style="margin-top:8px">The ${WV?"app":"browser"} needs one click before it plays sound.</p>`})}
 else if(!r.playing&&!v.paused)v.pause()}

// the people in the room, each with a microphone that lights up while they talk
function wtMumbleFor(m){const us=Object.values(MB.users||{}),u=(m.user||"").toLowerCase(),nk=(m.nick||"").toLowerCase();
 return us.find(x=>{const n=(x.name||"").toLowerCase();return n===nk||n===u||n.startsWith(u+"@")||n.startsWith(u+" ")})}
function wtPeople(W,force){const el=W.box.querySelector(".wtppl");if(!el||!W.room)return;const now=Date.now();
 const sig=W.room.members.map(m=>{const x=MB.me?wtMumbleFor(m):null;return m.nick+(m.host?"h":"")+(x?(MB.talk[x.session]>now?"T":"v")+(x.selfMute||x.mute?"m":""):"")}).join("|");
 if(!force&&sig===W.pplSig)return;W.pplSig=sig;
 el.innerHTML=W.room.members.map(m=>{const x=MB.me?wtMumbleFor(m):null,talk=x&&MB.talk[x.session]>now,muted=x&&(x.selfMute||x.mute);
  return `<span class="wtp${talk?" talk":""}" title="${esc(m.nick)}${m.host?" · hosts the room":""}${x?talk?" · talking":muted?" · muted":" · in voice":" · not in voice"}">${svg("user",14)}<span class="ell">${esc(m.nick.split("@")[0])}</span>${m.host?`<span class="xs muted">host</span>`:""}${x?`<span class="wtmic${muted?" off":""}">${svg("audio",12)}</span>`:""}</span>`}).join("")}

// the room's chat: only its own channel
async function wtChatLoop(W){const ch=W.room.chan,log=W.box.querySelector(".wtlog");
 while(!W.closed){let r;try{r=await api(`/api/chat?since=${W.seq}&wait=${W.seq?1:0}&chans=${encodeURIComponent(ch)}&device=${encodeURIComponent(S.me.node)}`,undefined,undefined,wtHub())}catch(e){if(W.closed)return;await new Promise(ok=>setTimeout(ok,3000));continue}
  if(W.closed)return;W.seq=r.seq;const add=(r.msgs||[]).filter(m=>m.chan===ch);if(!add.length)continue;
  W.msgs=W.msgs.concat(add).slice(-300);const end=log.scrollHeight-log.scrollTop-log.clientHeight<60;
  log.innerHTML=W.msgs.map(m=>m.kind==="join"||m.kind==="part"?`<p class="xs muted">${esc(m.nick)} ${m.kind==="join"?"joined":"left"}</p>`:m.kind==="topic"?`<p class="xs muted">${esc(m.text)}</p>`:`<p class="small"><b>${esc(m.nick.split("@")[0])}</b>${m.kind==="action"?" "+esc(m.text):": "+esc(m.text)}</p>`).join("");if(end)log.scrollTop=log.scrollHeight}}

// voice: the cluster's Mumble server, in a channel named after the room, with the push-to-talk
// or open-microphone choice made for voice (Settings in the bar changes it)
function wtVoiceDraw(){const el=$("#wtvoice");if(el===NOWHERE)return;
 if(!MB.me||!MB.ws){el.innerHTML=`<div class="row nowrap" style="gap:6px"><button class="btn sm" data-wt="voice">${svg("audio",14)}Join voice</button><span class="xs muted grow">${MB.ws&&!MB.me?'<span class="spin"></span> Connecting…':"Talk with the room (Mumble)"}</span></div>`;return}
 const me=MB.users[MB.me]||{},ch=MB.chans[me.channel||0]||{};
 el.innerHTML=`<div class="row nowrap" style="gap:6px"><button class="btn sm pri mbptt" id="wtptt" title="${MB.open?"Open microphone: you are heard whenever you speak":"Hold to talk (or hold "+esc(keyName(MBDEV.ptt))+")"}">${svg("audio",14)}${MB.open?"Open mic":"Hold to talk"}</button>
  <button class="btn sm ${MB.muted?"pri":"ghost"}" data-act="mbMute" aria-pressed="${MB.muted}">${MB.muted?"Unmute":"Mute"}</button><span class="grow xs muted ell">${esc(ch.name||"Root")}</span>
  <button class="btn sm ghost icon" data-wt="set" title="Voice settings" aria-label="Voice settings">${svg("settings",16)}</button></div>`;
 const b=el.querySelector("#wtptt");b.addEventListener("pointerdown",e=>{e.preventDefault();if(!MB.open)mbTalk(true)});b.addEventListener("pointerup",()=>{if(!MB.open)mbTalk(false)});b.addEventListener("pointerleave",()=>{if(MB.held&&!MB.open)mbTalk(false)});mbPtt()}
function wtVoiceJoin(){const W=WT.w;if(!W||!W.room)return;MB.wantChan=W.room.voice;W.voiceOn=true;
 if(MB.me&&MB.ws){mbSend({t:"mkchan",name:W.room.voice});return}
 mbConnect({server:""});wtVoiceDraw()}
// 0.8.0: voice keeps itself in the room's channel. When the host left, voice could end up
// outside it (or disconnected) and the others no longer heard each other.
function wtVoiceHeal(W){if(!W.voiceOn||W.closed||!W.room)return;
 if(!MB.ws||MB.ws.readyState>1){if(Date.now()-(W.healAt||0)>10000){W.healAt=Date.now();MB.wantChan=W.room.voice;mbConnect(MB.lastV||{server:""});wtVoiceDraw()}return}
 if(!MB.me)return;const me=MB.users[MB.me]||{},ch=MB.chans[me.channel||0];
 if(!ch||ch.name!==W.room.voice){if(Date.now()-(W.healAt||0)>4000){W.healAt=Date.now();MB.wantChan=W.room.voice;mbSend({t:"mkchan",name:W.room.voice})}}}

// ---------- bookmarks: a time and a note, kept next to the video ----------
async function wtMarks(W,addNow){const r=W.room;if(!r||!r.loc){toast("Nothing is playing yet");return}
 const t0=W.vid.currentTime||0;
 if(addNow){const v=await dialog({title:"Add a bookmark at "+wtFmt(t0),ok:"Add",fields:[{key:"note",label:"Note (for later)",type:"textarea",placeholder:"What happens here, why it matters…"}]});if(!v)return;
  try{W.marks=await api("/api/watch/marks","POST",{loc:r.loc,op:"add",t:t0,note:v.note||""});toast("Bookmark added at "+wtFmt(t0))}catch(e){toast(e.message,6000)}return}
 let m;try{m=W.marks||(W.marks=await api("/api/watch/marks?loc="+encodeURIComponent(r.loc)))}catch(e){toast(e.message,6000);return}
 const list=()=>m.marks.length?m.marks.map(x=>`<div class="wtmk"><button type="button" class="btn sm ${r.amHost?"pri":"ghost"}" data-mkgo="${x.t}" title="${r.amHost?"Go there, for everyone":"Only the host moves the playback"}">${wtFmt(x.t)}</button><span class="grow small" style="min-width:0;white-space:pre-wrap;overflow-wrap:anywhere">${esc(x.note)||'<span class="muted">No note</span>'}<br><span class="xs muted">${esc(x.by)}${x.at?" · "+ago(x.at):""}</span></span><button type="button" class="btn sm ghost icon" data-mked="${esc(x.id)}" aria-label="Edit the note" title="Edit the note">${svg("edit",14)}</button><button type="button" class="btn sm ghost icon" data-mkdel="${esc(x.id)}" aria-label="Delete" title="Delete">${svg("trash",14)}</button></div>`).join(""):'<p class="small muted">No bookmarks yet.</p>';
 await dialog({title:"Bookmarks · "+(r.name||""),cancel:"Close",body:`<div class="col" style="gap:8px"><div class="row nowrap" style="gap:8px;align-items:flex-start"><textarea id="mknote" rows="2" placeholder="A note for the new bookmark (optional)" style="flex:1"></textarea><button type="button" class="btn pri" id="mkadd">${svg("plus",14)}Add at ${wtFmt(t0)}</button></div>
  <div id="mklist" class="col" style="gap:4px;max-height:50vh;overflow:auto">${list()}</div><p class="xs muted">Kept in a hidden file next to the video, so everyone who can open it sees the same bookmarks.</p></div>`,
  init:d=>{const L=d.querySelector("#mklist"),re=()=>{L.innerHTML=list()};
   d.querySelector("#mkadd").onclick=async e=>{e.preventDefault();try{m=W.marks=await api("/api/watch/marks","POST",{loc:r.loc,op:"add",t:t0,note:d.querySelector("#mknote").value});d.querySelector("#mknote").value="";re()}catch(x){toast(x.message,6000)}};
   L.onclick=async e=>{const go=e.target.closest("[data-mkgo]"),ed=e.target.closest("[data-mked]"),del=e.target.closest("[data-mkdel]");
    if(go){e.preventDefault();if(!W.room.amHost){toast("Only the host moves the playback for everyone");return}W.vid.currentTime=+go.dataset.mkgo;d.close();return}
    if(ed){e.preventDefault();const x=m.marks.find(y=>y.id===ed.dataset.mked);const row=ed.closest(".wtmk"),sp=row.querySelector(".grow");
     sp.innerHTML=`<textarea rows="2" style="width:100%">${esc(x.note)}</textarea><button type="button" class="btn sm pri" data-mksave="${esc(x.id)}">Save</button>`;sp.querySelector("textarea").focus();return}
    const sv=e.target.closest("[data-mksave]");if(sv){e.preventDefault();try{m=W.marks=await api("/api/watch/marks","POST",{loc:r.loc,op:"edit",id:sv.dataset.mksave,note:sv.previousElementSibling.value});re()}catch(x){toast(x.message)}return}
    if(del){e.preventDefault();try{m=W.marks=await api("/api/watch/marks","POST",{loc:r.loc,op:"del",id:del.dataset.mkdel});re()}catch(x){toast(x.message)}}}}})}

// "#/pop/watch/<room>": the room's window
VIEWS.watch=V=>{const id=POP?POP.arg:S.sub;if(!POP&&!wtPhone()){ACT.popOut("watch/"+id);go("activities/media");return}
 if(WT.w&&WT.w.id===id&&V.contains(WT.w.box))return;
 document.body.classList.add("mediapop");V.innerHTML='<div class="wtpop"></div>';
 const h=mbHandTake();if(h){mbConnect(h.v||{server:""},Object.assign(h,{channel:0}))}
 wtMount(V.firstElementChild,id);if(h){WT.w.voiceOn=true}
 if(POP){const pb=$("#popbar");if(pb!==NOWHERE){const close=pb.querySelector("[data-pw=close]");if(close)close.addEventListener("click",()=>wtLeave(),true)}}};

// "#/pop/rooms": the rooms and Create room on their own (the Android app's Media player)
VIEWS.rooms=V=>{document.body.classList.add("mediapop");V.innerHTML='<div id="wtlist" style="padding:12px"></div>';toolsWatch($("#wtlist"))};
