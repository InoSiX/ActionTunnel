"use strict";
// Watch together (0.7.9): Tools › Media player. A room plays one video or music file from a
// published folder for everyone in it, in step. Whoever made the room plays, pauses and
// seeks; the others follow and set only their own volume. The room's window has the room's
// chat channel (#watch-<file name>, gone once everyone left) and voice in a Mumble channel
// of the same name, with push to talk or an open microphone. The window pops out into a
// window of its own: the same seat in the room moves there, it is not a second one.

const WT={w:null};
const wtHub=()=>roleId("chat");
const wtMedia=n=>/\.(mp4|mkv|webm|mov|m4v|avi|wmv|ts|mpe?g|mp3|flac|wav|aac|ogg|opus|m4a)$/i.test(n);
const wtAudio=n=>/\.(mp3|flac|wav|aac|ogg|opus|m4a)$/i.test(n);

// Tools › Media player
async function toolsWatch(el){el.innerHTML=`<section class="card"><div class="row between"><h3>Watch together</h3><button class="btn pri" data-act="watchCreate">${svg("plus",16)}Create room</button></div>
 <p class="small muted">Play a video or music file from a published folder for several people at once. Whoever creates the room plays and pauses it for everyone; the others set their own volume. Each room has its own chat and voice channel, open while someone is in it.</p>
 <div id="wtrooms" class="col" style="gap:6px;margin-top:10px"><p class="small"><span class="spin"></span> Looking for open rooms…</p></div></section>`;
 const draw=async()=>{const b=$("#wtrooms");if(b===NOWHERE)return false;let r;try{r=await api("/api/watch",undefined,undefined,wtHub())}catch(e){b.innerHTML=`<p class="warn small">${esc(e.message)}</p>`;return}
  b.innerHTML=r.rooms.length?r.rooms.map(x=>`<div class="li" style="padding:8px 0;border-top:1px solid var(--line)"><span class="row nowrap" style="gap:8px;min-width:0">${svg(wtAudio(x.name)?"audio":"play",18)}<span class="col" style="min-width:0"><b class="ell">${esc(x.name)}</b><span class="xs muted">${esc(x.host)} hosts · ${x.members.length} in the room · ${x.playing?"playing":"paused"} · ${esc(x.chan)}</span></span></span><button class="btn sm pri" data-act="watchJoin" data-arg="${esc(x.id)}">Join</button></div>`).join(""):'<p class="small muted">No room is open. Create one to start.</p>'};
 every(5000,draw)}

// the prompt: a published folder, then a file in it (subfolders can be opened)
ACT.watchCreate=async(a)=>{let roots=[];try{roots=(await usageRoots()).filter(x=>x[2]&&x[0][0]==="n")}catch(e){}
 if(!roots.length){toast("No published folder is online");return}
 let pick="";
 const r=await dialog({title:"Create a room",ok:"Create room",body:`<p class="small">Choose the video or music to play. Everyone in the room needs access to that folder.</p>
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
   list()},onOk:()=>{if(!pick){toast("Choose a video or music file");return false}return true}});
 if(!r)return;wtCreate(pick)};
async function wtCreate(loc){let rm;try{rm=await api("/api/watch","POST",{loc,device:S.me.node},wtHub())}catch(e){toast(e.message,6000);return}
 toast("Room open: "+rm.chan);wtOpen(rm.id)}
// from the media viewer: a room for the file on screen
ACT.watchFile=a=>wtCreate(a);
ACT.watchJoin=a=>wtOpen(a);

// the room's window (a floating window here, or the whole of a pop-out)
function wtOpen(id){if(POP&&POP.kind==="rooms"){location.replace(location.href.split("#")[0]+"#/pop/watch/"+id);location.reload();return}
 if(POP&&POP.kind!=="watch"){ACT.popOut("watch/"+id);return}
 if(WT.w){if(WT.w.id===id){WT.w.el.style.zIndex=43;return}wtClose(true)}
 let st={};try{st=JSON.parse(localStorage.getItem("at_wtwin")||"{}")}catch(e){}
 const w=document.createElement("div");w.className="awin wtwin";w.setAttribute("role","dialog");w.setAttribute("aria-label","Watch together");
 Object.assign(w.style,{left:(st.x!=null?Math.min(st.x,innerWidth-200):Math.max(8,innerWidth/2-560))+"px",top:(st.y!=null?Math.min(st.y,innerHeight-120):56)+"px",width:Math.min(st.w||1120,innerWidth-16)+"px",height:Math.min(st.h||680,innerHeight-70)+"px",zIndex:43});
 w.innerHTML=`<header class="awh"><span class="awt"><span class="acc" style="display:flex">${svg("play",18)}</span><b class="ell wtttl">Watch together</b></span><span class="awctl"><button class="awbtn" data-aw="pop" title="Pop out: the room moves into a window of its own" aria-label="Pop out">${svg("popout",14)}</button><button class="awbtn" data-aw="max" title="Maximise" aria-label="Maximise">${AWI.max}</button><button class="awbtn x" data-aw="close" title="Leave the room" aria-label="Leave the room">${AWI.close}</button></span></header><div class="awb" style="padding:0"></div>`;
 document.body.appendChild(w);
 const save=()=>{try{if(!w.classList.contains("awmax"))localStorage.setItem("at_wtwin",JSON.stringify({x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight}))}catch(e){}};
 const hd=w.querySelector(".awh");
 hd.addEventListener("pointerdown",e=>{if(e.target.closest("button")||e.button>0)return;e.preventDefault();if(w.classList.contains("awmax"))return;
  const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;w.classList.add("moving");
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);w.classList.remove("moving");save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>{if(x!==w)x.style.zIndex=40});w.style.zIndex=43});
 hd.addEventListener("dblclick",e=>{if(!e.target.closest("button"))w.classList.toggle("awmax")});
 new ResizeObserver(()=>{clearTimeout(w._rs);w._rs=setTimeout(save,400)}).observe(w);
 w.querySelector("[data-aw=close]").onclick=()=>wtClose(false);
 w.querySelector("[data-aw=max]").onclick=()=>w.classList.toggle("awmax");
 w.querySelector("[data-aw=pop]").onclick=()=>wtPop();
 wtMount(w.querySelector(".awb"),id,w)}
// pop out: the seat moves (voice included), the room goes on where it was
function wtPop(){const W=WT.w;if(!W)return;const id=W.id;
 if(MB.me){mbHandGive(false);mbSend({t:"bye"});MB.handed=true;try{MB.ws.close()}catch(e){}MB.ws=null;MB.me=0;mbMicOff();mbGlobalPtt(false)}
 wtClose(true);ACT.popOut("watch/"+id)}
// keep: the seat moves elsewhere (pop out), so the room is not left
function wtClose(keep){const W=WT.w;if(!W)return;WT.w=null;W.closed=true;clearInterval(W.t);try{W.ac&&W.ac.abort()}catch(e){}
 if(!keep){api("/api/watch/ctl","POST",{id:W.id,op:"leave",device:S.me.node},wtHub()).catch(()=>{});
  if(W.room)api("/api/chat","POST",{chan:W.room.chan,text:"/part",device:S.me.node},wtHub()).catch(()=>{});
  if(MB.wantChan){MB.wantChan="";if(MB.me&&!MB.handed&&$("#mbc")===NOWHERE)ACT.mbBye()}}
 if(W.win)W.win.remove();else if(W.box)W.box.innerHTML='<p class="empty">You left the room.</p>'}

function wtMount(box,id,win){const W=WT.w={id,box,win,ver:0,off:0,room:null,seq:0,msgs:[],closed:false};
 box.innerHTML=`<div class="wtg" id="wtroom">
  <div class="wtv"><div class="wtstage"><video playsinline preload="auto"></video><div class="wtcover"><p class="small"><span class="spin"></span> Joining the room…</p></div></div>
   <div class="wtbar row nowrap"><span class="wthostctl hide"><button class="btn sm ghost icon" data-wt="pp" aria-label="Play" title="Play or pause for everyone">${svg("play",16)}</button></span><span class="small wtpos muted">0:00</span><input type="range" class="wtseek grow" min="0" max="1000" value="0" aria-label="Position" disabled>
    <span class="small muted wtdur">0:00</span><button class="btn sm ghost icon" data-wt="mute" aria-label="Mute" title="Mute (only for you)">${svg("audio",16)}</button><input type="range" class="wtvol" min="0" max="100" value="${wtVol()}" aria-label="Your volume" title="Your volume (only for you)">
    <button class="btn sm ghost icon" data-wt="full" aria-label="Full screen" title="Full screen">${svg("popout",16)}</button></div>
   <div class="xs muted wtwho"></div></div>
  <div class="wts"><div class="wtsh row between"><b class="small ell wtchan"></b><span class="xs muted wtcount"></span></div>
   <div class="wtlog chlog" role="log" aria-live="polite"></div>
   <form class="row nowrap wtsay" style="gap:6px;padding:8px;border-top:1px solid var(--line)" autocomplete="off"><input class="wtin" placeholder="Message to the room" maxlength="2000"><button class="btn sm">Send</button></form>
   <div id="wtvoice" class="wtvoice"></div></div>
  <button type="button" class="wttab" data-wt="side" aria-expanded="false" aria-label="Chat, voice and people" title="Chat, voice and people">‹</button></div>`;
 // phones (the Android app) and narrow windows: chat, voice and people wait behind a small "<" tab
 const g=box.querySelector(".wtg"),compact=()=>g.classList.toggle("wtc",/ActionTunnelApp\//.test(navigator.userAgent)||box.clientWidth<760);compact();
 new ResizeObserver(compact).observe(box);
 const vid=box.querySelector("video"),cover=box.querySelector(".wtcover"),seek=box.querySelector(".wtseek"),vol=box.querySelector(".wtvol");W.vid=vid;
 vid.volume=wtVol()/100;
 vol.oninput=()=>{vid.volume=vol.value/100;vid.muted=false;try{localStorage.setItem("at_wtvol",vol.value)}catch(e){}};
 const fmt=s=>{s=Math.max(0,Math.floor(s||0));const h=Math.floor(s/3600),m=Math.floor(s%3600/60),x=s%60;return (h?h+":"+String(m).padStart(2,"0"):m)+":"+String(x).padStart(2,"0")};
 vid.addEventListener("timeupdate",()=>{box.querySelector(".wtpos").textContent=fmt(vid.currentTime);if(vid.duration&&!W.dragging)seek.value=Math.round(1000*vid.currentTime/vid.duration)});
 vid.addEventListener("loadedmetadata",()=>{box.querySelector(".wtdur").textContent=fmt(vid.duration);wtFollow(W,true)});
 vid.addEventListener("error",()=>{cover.style.display="";cover.innerHTML=`<p class="small crit">This file cannot be played here${vid.error&&vid.error.message?": "+esc(vid.error.message):""}. Its format may not be supported by this ${WV?"app":"browser"} (MKV and AVI often are not; MP4 and WebM are).</p>`});
 // the host's own actions go to everyone
 const ctl=op=>{if(!W.room||!W.room.amHost||W.quiet)return;api("/api/watch/ctl","POST",{id,op,pos:vid.currentTime,device:S.me.node},wtHub()).then(r=>{if(r&&r.ver)W.ver=Math.max(W.ver,r.ver-1)}).catch(e=>toast(e.message))};
 vid.addEventListener("play",()=>ctl("play"));vid.addEventListener("pause",()=>{if(!vid.ended)ctl("pause")});vid.addEventListener("seeked",()=>ctl("seek"));
 seek.addEventListener("input",()=>{W.dragging=true});seek.addEventListener("change",()=>{W.dragging=false;if(W.room&&W.room.amHost&&vid.duration)vid.currentTime=vid.duration*seek.value/1000});
 box.addEventListener("click",e=>{const b=e.target.closest("[data-wt]");if(!b)return;e.preventDefault();const k=b.dataset.wt;
  if(k==="pp"&&W.room&&W.room.amHost){vid.paused?vid.play().catch(()=>{}):vid.pause()}
  else if(k==="mute"){vid.muted=!vid.muted;b.style.opacity=vid.muted?.45:1}
  else if(k==="full"){const s=box.querySelector(".wtstage");document.fullscreenElement?document.exitFullscreen():s.requestFullscreen&&s.requestFullscreen().catch(()=>{})}
  else if(k==="go"){cover.style.display="none";wtFollow(W,true)}
  else if(k==="end"){confirmDo("End the room for everyone?","End room",true).then(ok=>{if(ok)api("/api/watch/ctl","POST",{id,op:"end",device:S.me.node},wtHub()).catch(e=>toast(e.message))})}
  else if(k==="side"){const o=g.classList.toggle("open");b.textContent=o?"›":"‹";b.setAttribute("aria-expanded",o)}
  else if(k==="voice")wtVoiceJoin();
  else if(k==="vset")wtVoiceSettings(b)});
 vid.addEventListener("play",()=>box.querySelector("[data-wt=pp]").innerHTML=svg("pause",16));vid.addEventListener("pause",()=>box.querySelector("[data-wt=pp]").innerHTML=svg("play",16));
 box.querySelector(".wtsay").onsubmit=e=>{e.preventDefault();const i=box.querySelector(".wtin"),t=i.value.trim();if(!t||!W.room)return;i.value="";
  api("/api/chat","POST",{chan:W.room.chan,text:t,device:S.me.node},wtHub()).catch(x=>toast(x.message))};
 if(POP)addEventListener("beforeunload",()=>{if(!WT.w||WT.w.closed)return;const h={"X-AT":"1","Content-Type":"application/json"};if(wtHub()!==S.me.node)h["X-AT-Node"]=wtHub();
  try{fetch("/api/watch/ctl",{method:"POST",keepalive:true,credentials:"same-origin",headers:h,body:JSON.stringify({id,op:"leave",device:S.me.node})})}catch(e){}
  if(W.room)try{fetch("/api/chat",{method:"POST",keepalive:true,credentials:"same-origin",headers:h,body:JSON.stringify({chan:W.room.chan,text:"/part",device:S.me.node})})}catch(e){}});
 wtVoiceDraw();wtRoomLoop(W);W.t=setInterval(()=>wtFollow(W,false),2500)}
const wtVol=()=>{try{const v=localStorage.getItem("at_wtvol");return v==null?80:+v}catch(e){return 80}};

// the room's state, as soon as it changes (long poll)
async function wtRoomLoop(W){let first=true;
 while(!W.closed){let r;
  try{r=await api(`/api/watch/room?id=${encodeURIComponent(W.id)}&device=${encodeURIComponent(S.me.node)}&ver=${first?0:W.ver}&wait=${first?0:1}`,undefined,undefined,wtHub())}
  catch(e){if(W.closed)return;if(/closed|404/.test(e.message)){wtEnded(W,e.message);return}await new Promise(ok=>setTimeout(ok,3000));continue}
  if(W.closed)return;W.off=r.now-Date.now();const was=W.room;W.room=r;W.ver=r.ver;
  if(first){first=false;wtStart(W)}
  wtHead(W);if(!was||was.amHost!==r.amHost)wtRole(W);wtFollow(W,false)}}
function wtEnded(W,why){const c=W.box.querySelector(".wtcover");if(c){c.style.display="";c.innerHTML=`<p class="small">The room has closed.</p><p class="xs muted">${esc(why)}</p>`}try{W.vid.pause()}catch(e){}W.closed=true;clearInterval(W.t)}
function wtStart(W){const r=W.room;W.vid.src="/api/fs/read?preview=1&loc="+encodeURIComponent(r.loc);
 if(wtAudio(r.name)){W.box.querySelector(".wtstage").classList.add("wtaud");W.box.querySelector(".wtstage").insertAdjacentHTML("afterbegin",`<div class="wtart">${svg("audio",72)}<b>${esc(r.name)}</b></div>`)}
 W.box.querySelector(".wtcover").style.display="none";wtChatLoop(W);
 if(W.handVoice){MB.wantChan=r.voice;if(MB.me)mbSend({t:"mkchan",name:r.voice})}}
function wtHead(W){const r=W.room,b=W.box;if(W.win)W.win.querySelector(".wtttl").textContent=r.name+" · watch together";if(POP)document.title=r.name+" · Action Tunnel";
 b.querySelector(".wtchan").textContent=r.chan;b.querySelector(".wtcount").textContent=r.members.length+(r.members.length===1?" person":" people");
 b.querySelector(".wtwho").innerHTML=`${r.amHost?"You host this room: play, pause and seek for everyone.":"Hosted by <b>"+esc(r.host)+"</b>, who plays and pauses. Your volume is yours."} · ${r.members.map(m=>esc(m.nick)+(m.host?" (host)":"")).join(", ")}${r.amHost?` · <a href="#" data-wt="end">End the room</a>`:""}`}
// the host gets the controls; everyone else gets the picture and their own volume
function wtRole(W){const h=W.room.amHost,b=W.box;W.vid.controls=false;b.querySelector(".wthostctl").classList.toggle("hide",!h);b.querySelector(".wtseek").disabled=!h}
// follow the host: a difference of more than a second and a half is caught up at once
function wtFollow(W,force){const r=W.room,v=W.vid;if(!r||!v||W.closed||!v.readyState&&!force)return;
 const target=r.pos+(r.playing?Math.max(0,(Date.now()+W.off-r.at)/1000):0);
 if(r.amHost){if(!W.hostInit&&v.readyState){W.hostInit=true;W.quiet=true;if(Math.abs(v.currentTime-target)>1.5)v.currentTime=target;(r.playing?v.play():Promise.resolve(v.pause())).catch(()=>{}).finally(()=>setTimeout(()=>W.quiet=false,400))}return}
 if(v.readyState&&Math.abs(v.currentTime-target)>1.5&&(!v.duration||target<v.duration))v.currentTime=target;
 if(r.playing&&v.paused){v.play().catch(()=>{const c=W.box.querySelector(".wtcover");c.style.display="";c.innerHTML=`<button class="btn pri" data-wt="go">${svg("play",16)}Join the playback</button><p class="xs muted" style="margin-top:8px">The ${WV?"app":"browser"} needs one click before it plays sound.</p>`})}
 else if(!r.playing&&!v.paused)v.pause()}

// the room's chat: only its own channel
async function wtChatLoop(W){const ch=W.room.chan,log=W.box.querySelector(".wtlog");
 while(!W.closed){let r;try{r=await api(`/api/chat?since=${W.seq}&wait=${W.seq?1:0}&chans=${encodeURIComponent(ch)}&device=${encodeURIComponent(S.me.node)}`,undefined,undefined,wtHub())}catch(e){if(W.closed)return;await new Promise(ok=>setTimeout(ok,3000));continue}
  if(W.closed)return;W.seq=r.seq;const add=(r.msgs||[]).filter(m=>m.chan===ch);if(!add.length)continue;
  W.msgs=W.msgs.concat(add).slice(-300);const end=log.scrollHeight-log.scrollTop-log.clientHeight<60;
  log.innerHTML=W.msgs.map(m=>m.kind==="join"||m.kind==="part"?`<p class="xs muted">${esc(m.nick)} ${m.kind==="join"?"joined":"left"}</p>`:m.kind==="topic"?`<p class="xs muted">${esc(m.text)}</p>`:`<p class="small"><b>${esc(m.nick.split("@")[0])}</b>${m.kind==="action"?" "+esc(m.text):": "+esc(m.text)}</p>`).join("");if(end)log.scrollTop=log.scrollHeight}}

// voice: the cluster's Mumble server, in a channel named after the file
function wtVoiceDraw(){const el=$("#wtvoice");if(el===NOWHERE)return;const W=WT.w;
 if(!MB.me||!MB.ws){el.innerHTML=`<div class="row nowrap" style="gap:6px"><button class="btn sm" data-wt="voice">${svg("audio",14)}Join voice</button><span class="xs muted grow">${MB.ws&&!MB.me?'<span class="spin"></span> Connecting…':"Talk with the room (Mumble)"}</span></div>`;return}
 const me=MB.users[MB.me]||{},ch=MB.chans[me.channel||0]||{},here=Object.values(MB.users).filter(u=>(u.channel||0)===(me.channel||0));
 el.innerHTML=`<div class="row nowrap" style="gap:6px"><button class="btn sm pri mbptt" id="wtptt" title="Hold to talk (or hold ${esc(keyName(MBDEV.ptt))})">${svg("audio",14)}${MB.open?"Open mic":"Hold to talk"}</button>
  <button class="btn sm ${MB.muted?"pri":"ghost"}" data-act="mbMute" aria-pressed="${MB.muted}">${MB.muted?"Unmute":"Mute"}</button><span class="grow"></span>
  <button class="btn sm ghost icon" data-wt="vset" title="Voice settings: push to talk or open mic, the key, mic sensitivity" aria-label="Voice settings">${svg("settings",16)}</button></div>
  <p class="xs muted ell" style="margin-top:4px">${esc(ch.name||"Root")}: ${here.map(u=>`<span class="${MB.talk[u.session]>Date.now()?"wttalk":""}">${esc(u.name)}</span>`).join(", ")}</p>`;
 const b=el.querySelector("#wtptt");b.addEventListener("pointerdown",e=>{e.preventDefault();if(!MB.open)mbTalk(true)});b.addEventListener("pointerup",()=>{if(!MB.open)mbTalk(false)});b.addEventListener("pointerleave",()=>{if(MB.held&&!MB.open)mbTalk(false)});mbPtt()}
function wtVoiceJoin(){const W=WT.w;if(!W||!W.room)return;MB.wantChan=W.room.voice;
 if(MB.me&&MB.ws){mbSend({t:"mkchan",name:W.room.voice});return}
 mbConnect({server:""});wtVoiceDraw()}
// the settings menu: push to talk / open mic, the push-to-talk key, mic sensitivity
function wtVoiceSettings(btn){const old=document.querySelector(".wtvmenu");if(old){old.remove();return}
 const m=document.createElement("div");m.className="umenu wtvmenu";
 m.innerHTML=`<div class="col" style="gap:8px;padding:10px;min-width:250px">
  <div class="seg" role="radiogroup" aria-label="Microphone"><button type="button" class="btn sm ${MB.open?"ghost":"pri"}" data-wv="ptt" role="radio" aria-checked="${!MB.open}">Push to talk</button><button type="button" class="btn sm ${MB.open?"pri":"ghost"}" data-wv="open" role="radio" aria-checked="${MB.open}">Open mic</button></div>
  <label class="fld"><span class="small">Push-to-talk key</span><button type="button" class="btn sm" data-wv="key">${esc(keyName(MBDEV.ptt))}</button></label>
  <label class="fld"><span class="small">Mic sensitivity (open mic): <b class="wvv">${+MBDEV.vad||-50} dB</b></span><input type="range" min="-70" max="-10" step="1" value="${+MBDEV.vad||-50}" data-wv="vad"><span class="xs muted">Lower picks up quieter speech; raise it if the room hears your background noise.</span></label>
  <button type="button" class="btn sm ghost" data-act="mbAudio">${svg("settings",14)}Microphone and speakers…</button></div>`;
 document.body.appendChild(m);const r=btn.getBoundingClientRect();m.style.position="fixed";m.style.zIndex=60;m.style.left=Math.max(8,Math.min(r.right-270,innerWidth-280))+"px";m.style.top=Math.max(8,r.top-260)+"px";
 m.addEventListener("click",async e=>{const b=e.target.closest("[data-wv]");if(!b)return;e.preventDefault();const k=b.dataset.wv;
  if(k==="ptt"||k==="open"){const on=k==="open";if(MB.open!==on){MB.open=on;MB.held=false;MB.vadOn=false;MB.hang=0;await mbTalk(on,"open");if(!on){MB.stopAfter=2;MB.tx=false}}m.remove();wtVoiceDraw()}
  if(k==="key"){b.textContent="Press a key or mouse button…";const fin=c=>{removeEventListener("keydown",kd,true);removeEventListener("mousedown",md,true);if(c){MBDEV.ptt=c;mbDevSave();if(MB.me)mbGlobalPtt(true)}b.textContent=keyName(MBDEV.ptt)};
   const kd=ev=>{ev.preventDefault();ev.stopPropagation();fin(ev.code==="Escape"?"":ev.code)},md=ev=>{const c=mbMouseCode(ev.button);if(!c)return;ev.preventDefault();ev.stopPropagation();fin(c)};
   setTimeout(()=>{addEventListener("keydown",kd,true);addEventListener("mousedown",md,true)},50)}});
 const sl=m.querySelector("[data-wv=vad]");sl.oninput=()=>{MBDEV.vad=+sl.value;m.querySelector(".wvv").textContent=sl.value+" dB";mbDevSave()};
 setTimeout(()=>{const off=e=>{if(!m.contains(e.target)&&e.target!==btn){m.remove();removeEventListener("pointerdown",off,true)}};addEventListener("pointerdown",off,true)},0)}

// "#/pop/watch/<room>": the room in a window of its own, voice handed over from the main window
VIEWS.watch=V=>{const id=POP?POP.arg:S.sub;if(WT.w&&WT.w.id===id&&V.contains(WT.w.box))return;
 document.body.classList.add("mediapop");V.innerHTML='<div class="wtpop"></div>';
 const h=mbHandTake();if(h)mbConnect(h.v||{server:""},Object.assign(h,{channel:0}));
 wtMount(V.firstElementChild,id,null);if(h)WT.w.handVoice=true};

// "#/pop/rooms": the rooms and Create room on their own (the Android app's Media player)
VIEWS.rooms=V=>{document.body.classList.add("mediapop");V.innerHTML='<div id="wtlist" style="padding:12px"></div>';toolsWatch($("#wtlist"))};
