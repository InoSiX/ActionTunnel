"use strict";
// Play Together: the room's window (opened when a link is made), and the live guest links shown
// with a Copy button on the Voice, Watch Together and Play Together screens.

// ---------- live links ----------
// The address of a link: the one the service gave, or (no internet address known) this page's own.
const liveUrl=(l,path)=>l.url||(l.token&&qrOrigin()?qrOrigin()+path+"#"+l.token:"");
function liveCopy(l,path){const u=liveUrl(l,path);return u?`<button class="btn sm" type="button" data-act="copy" data-arg="${esc(u)}" title="Copy the link, to send to others">${svg("copy",14)}Copy link</button>`:""}
// liveLinks fills el with a card of the links in force (nothing when there are none), kept current.
function liveLinks(el,list,path){let last="";const draw=async()=>{if(!el.isConnected)return false;let ls;try{ls=(await list()).map(l=>({l,u:liveUrl(l,typeof path==="function"?path(l):path)})).filter(x=>x.u)}catch(e){return}
  const h=ls.length?`<section class="card"><h3>Live guest links</h3><div class="col" style="gap:8px;margin-top:8px">${ls.map(({l,u})=>`<div class="row nowrap trow" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell">${esc(l.label||"Guest link")}</span><span class="xs muted">${l.meta.filter(Boolean).map(esc).join(" · ")}</span><span class="xs mono sel ell" tabindex="0">${esc(u)}</span></div><button class="btn sm" type="button" data-act="copy" data-arg="${esc(u)}">${svg("copy",14)}Copy</button></div>`).join("")}</div></section>`:"";
  if(h!==last){last=h;el.innerHTML=h}};
 draw();every(10000,draw)}

// ---------- the room's window ----------
// XInput button bits → the Gamepad API's standard buttons, for the drawing
const PLAY_BIT=[1<<12,1<<13,1<<14,1<<15,1<<8,1<<9,0,0,1<<5,1<<4,1<<6,1<<7,1<<0,1<<1,1<<2,1<<3,1<<10];
const playDown=g=>{const s=new Set();PLAY_BIT.forEach((b,i)=>{if(b&&g.buttons&b)s.add(i)});if(g.lt>40)s.add(6);if(g.rt>40)s.add(7);return s};
const playPadSvg=()=>`<svg viewBox="0 0 360 244" aria-hidden="true">${ATMap.DRAWING}</svg>`;
function playLight(svgEl,down,axes){if(!svgEl)return;
 svgEl.querySelectorAll("[data-b]").forEach(n=>{const c=n.querySelector(".h");if(c)c.setAttribute("fill",down.has(+n.dataset.b)?"#4ade80":"transparent")});
 svgEl.querySelectorAll("[data-s]").forEach(n=>{const k=+n.dataset.s;n.setAttribute("cx",+n.dataset.x+(axes[k]||0)*9);n.setAttribute("cy",+n.dataset.y+(axes[k+1]||0)*9)})}
const PLAY_CSS=`.plslots{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:10px;margin-top:10px}
@media (max-width:640px){.plslots{grid-template-columns:repeat(2,minmax(0,1fr))}}
.plslot{display:flex;flex-direction:column;align-items:center;gap:6px;text-align:center;min-width:0;border-radius:12px;padding:6px}
.plc{width:118px;height:118px;border-radius:50%;border:2px solid var(--line);display:grid;place-items:center;padding:12px;background:none;color:inherit}
.plc svg{width:100%;height:auto;display:block}.plc.empty{border-style:dashed;font-size:34px;cursor:pointer}.plc.off{opacity:.45}
.plslot.sel,.plchip.sel{outline:2px solid var(--acc,#5b8cff)}.plslot.over,.plun.over{outline:2px dashed var(--acc,#5b8cff)}
.plun{border:1px dashed var(--line);border-radius:12px;padding:10px;margin-top:10px;min-height:52px}
.plchip{display:inline-flex;align-items:center;gap:8px;border:1px solid var(--line);border-radius:999px;padding:4px 12px;margin:0 6px 6px 0}.plchip svg{width:44px}
@media (min-width:1000px){body.popwin #plr{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));grid-template-rows:auto 1fr;align-items:start}body.popwin #plr>.plshare{grid-column:2;grid-row:1/span 2}}`;
// the room's window in the two-column size: wide enough for two columns, as tall as they need
// (Windows and Linux apps; a browser popup is opened at PLAY_POP)
const PLAY_W=1180,PLAY_POP="popup,width="+PLAY_W+",height=860";
function playFit(root){requestAnimationFrame(()=>{const bar=$("#popbar"),m=root.closest("main");if(!WV||!POP||!m)return;
 const pad=parseFloat(getComputedStyle(m).paddingTop)+parseFloat(getComputedStyle(m).paddingBottom);
 // the window may still be narrower than two columns: measured at the width asked for
 const was=root.style.cssText;root.style.width=(PLAY_W-26)+"px";root.style.display="grid";root.style.gridTemplateColumns="repeat(2,minmax(0,1fr))";root.style.alignItems="start";root.style.gridTemplateRows="auto 1fr";
 const sh=root.querySelector(".plshare");sh.style.gridColumn="2";sh.style.gridRow="1/span 2";
 const h=Math.ceil(root.offsetHeight+pad+(bar!==NOWHERE?bar.offsetHeight:40)+48);root.style.cssText=was;sh.style.cssText="";
 WV.postMessage("win:fit:"+PLAY_W+":"+h)})}
VIEWS.playhost=V=>{const [node,link]=String(POP.arg).split("/"),pc=nodeName(node);
 const R={st:null,v:"",sv:"",src:null,edit:false,pick:"",key:"",srcKey:"",me:0,over:false};
 try{R.me=+localStorage.getItem("at_playme")||0}catch(e){}
 V.innerHTML=`<style>${PLAY_CSS}</style><div class="col" style="gap:12px" id="plr">
  <section class="card"><div class="row between"><h3 class="ell" id="pltitle">Play Together on ${esc(pc)}</h3></div><div id="pllink"><p class="small muted"><span class="spin"></span> Opening the room…</p></div>
   <p class="xs muted">This window is the room: closing it ends the link and stops the sharing.</p><p class="small warn hide" id="plwarn"></p><div id="plvoicebox"></div></section>
  <section class="card plshare"><div class="row between"><h3>Shared with the room</h3><div class="row" style="gap:6px"><button class="btn sm ghost" type="button" id="plsrcref" title="Look again" aria-label="Look again">${svg("refresh",14)}</button></div></div><div id="plsrc"></div><div id="plvid"></div><label class="f" style="margin-top:10px">Sound<select id="plsnd"></select></label><p class="xs muted" style="margin:4px 0 0">What the guests hear. Action Tunnel's voice chat is left out (Windows 10 2004 or newer).</p></section>
  <section class="card"><div class="row between"><h3>Players</h3><button class="btn sm" type="button" id="pledit">Edit</button></div><p class="xs muted" id="plhint"></p><div id="plpeople"></div></section></div>`;
 const q=s=>V.querySelector(s),root=q("#plr");
 const post=async body=>{try{await api("/api/play/host","POST",{link,...body},node)}catch(e){toast(e.message,6000)}};
 const locals=()=>navigator.getGamepads?[...navigator.getGamepads()].filter(g=>g&&g.connected):[];
 const guest=sid=>(R.st.guests||[]).find(g=>g.sid===sid);
 const url=()=>{if(!R.st)return "";const u=liveUrl(R.st,"/guest/play?n="+encodeURIComponent(node));return u||(R.st.token?location.origin+"/guest/play?n="+encodeURIComponent(node)+"#"+R.st.token:"")};
 function drawLink(){const u=url();q("#pllink").innerHTML=u?`<div class="row nowrap" style="gap:8px;margin:8px 0"><div class="grow" style="min-width:0">${copyField("Guest link",u,u)}</div></div>`:'<p class="small crit">No internet address is known for the cluster.</p>';
  drawVoice()}
 // the room's voice channel: the same one the guests' page joins
function drawVoice(){const el=q("#plvoicebox"),ch=R.st&&R.st.voice;if(!el||!ch||!canAny("voice.use"))return;
  const on=MB.wantChan===ch&&MB.ws&&MB.ws.readyState<2,me=on&&MB.me?MB.users[MB.me]||{}:null,talking=MB.open?!!MB.vadOn||MB.held:MB.tx;
  const there=me?Object.values(MB.users).filter(u=>(u.channel||0)===(me.channel||0)&&u.session!==MB.me):[];
  const k=JSON.stringify([R.anyway,R.st.window,on,!!me,MB.open,MB.muted,talking,there.map(u=>[u.name,mbTalking(u)])]);if(k===R.vk&&el.firstChild)return;
  if(R.talk)return; R.vk=k; // never rebuilt under a held talk button
  const echo=!WV&&S.me&&node===S.me.node&&!R.st.window&&!R.anyway;
  el.innerHTML=!on&&echo?`<p class="small warn" style="margin:0">To talk, open this room in the Action Tunnel app: from a browser on ${esc(pc)} the guests would hear themselves. <button class="btn sm ghost" type="button" data-pv="anyway">I am not at ${esc(pc)}</button></p>`
   :!on?`<div class="row" style="gap:8px"><button class="btn sm pri" type="button" data-pv="join">${svg("mic",14)}Join voice</button><span class="xs muted">Talk with the people in this room.</span></div>`
   :`<div class="row" style="gap:8px;flex-wrap:wrap"><button class="btn sm${talking?" pri":""}" type="button" data-pv="talk"${MB.open?" disabled":""}>${svg("mic",14)}${MB.open?(talking?"Speaking…":"Open mic"):talking?"Talking…":"Hold to talk"}</button><button class="btn sm${MB.open?" pri":""}" type="button" data-pv="open">Open mic</button><button class="btn sm${MB.muted?" pri":""}" type="button" data-pv="mute">${MB.muted?"Unmute":"Mute"}</button><button class="btn sm" type="button" data-pv="set">Settings</button><button class="btn sm ghost" type="button" data-pv="leave">Leave voice</button></div>
     <p class="xs muted" style="margin:6px 0 0">${me?(there.length?there.map(u=>mbTalking(u)?`<b class="good">${esc(u.name)}</b>`:esc(u.name)).join(", "):"Nobody else is in voice yet."):"Connecting…"}</p>`;
  if(on&&!WV&&!R.st.window)el.insertAdjacentHTML("beforeend",'<p class="xs warn" style="margin:4px 0 0">In a browser on the sharing PC, voices are part of the PC\'s sound and the guests hear themselves. Use the Windows app to keep them out.</p>');
  el.querySelectorAll("[data-pv]").forEach(b=>{const a=b.dataset.pv;
   if(a==="talk"){b.onpointerdown=e=>{e.preventDefault();R.talk=true;b.setPointerCapture(e.pointerId);mbTalk(true)};b.onpointerup=b.onpointercancel=()=>{R.talk=false;mbTalk(false)};return}
   b.onclick=()=>{if(a==="anyway")R.anyway=true;else if(a==="join"){MB.wantChan=ch;mbConnect({server:""})}else if(a==="open")ACT.mbOpen(null,{checked:!MB.open});else if(a==="mute")ACT.mbMute();else if(a==="set")ACT.mbAudio();else{MB.wantChan="";ACT.mbBye()}R.vk="";drawVoice()}})}
 // the same picker as a voice share: Windows and Screens with pictures, two screens with Ctrl
 let picker=null;
 const srcSel=()=>({mon:R.st.monitor,mon2:R.st.window?-1:R.st.monitor2,win:R.st.window||0});
 function drawSources(){const el=q("#plsrc");if(!picker)picker=VK.picker(el,{sel:srcSel(),identify:()=>rtcIdentify(node),pick:s=>post(s.win?{op:"source",window:s.win}:{op:"source",monitor:s.mon,monitor2:s.mon2})});
  picker.set(R.src,srcSel())}
 function drawVideo(){const el=q("#plvid"),st=R.st,v={codec:st.h264?"h264":"h265",mode:st.eco?"eco":"smooth",fps:st.fps||60,q:st.width||3840};
  if(el.contains(document.activeElement))return;
  el.innerHTML=VK.vidHTML(v,[[1280,"1280 wide"],[1920,"1920 wide"],[2560,"2560 wide"],[3840,"Full (up to 4K)"]]).replace(/<option value="(45|20|15|10|0)"[^>]*>[^<]*<\/option>/g,"")
   +`<label class="row small" style="gap:8px;margin:8px 0 0"><input type="checkbox" data-one${st.mixed?"":" checked"}> Use one video codec for everyone</label>`
   +`<p class="xs muted" style="margin:4px 0 0">${st.mixed?"Each guest gets the best codec their browser plays, so your PC may make H.265 and H.264 at the same time.":"H.265 while every guest can play it. When a guest who cannot joins or leaves, everyone's picture pauses for a moment while it changes."} Changes here reach guests without reconnecting; two screens together are sent as H.264.</p>`;
  const one=el.querySelector("[data-one]");one.onchange=()=>{one.blur();post({op:"video",width:v.q,fps:v.fps,eco:v.mode==="eco",h264:v.codec==="h264",mixed:!one.checked})};
  el.querySelectorAll("[data-v]").forEach(i=>i.onchange=()=>{const g=k=>el.querySelector(`[data-v="${k}"]`).value;i.blur();post({op:"video",width:+g("q"),fps:+g("fps"),eco:g("mode")==="eco",h264:g("codec")==="h264"})})}
// what the guests hear. Action Tunnel's own sound (the voice chat) is never part of it
 function drawSound(){const el=q("#plsnd"),s=R.st.sources;if(!el||!s)return;const cur=R.st.sound||0;
  const apps=new Map();for(const x of s.windows){if(!x.app||/^(ApplicationFrameHost|ActionTunnel\.Desktop)$/i.test(x.app))continue;if(!apps.has(x.app)||x.h===cur)apps.set(x.app,x)}
  const opts=[[0,"Automatic: "+(R.st.window?"only the shared window's program":"everything on this PC")],[-1,"Everything on this PC"],
   ...[...apps.values()].sort((a,b)=>a.app.localeCompare(b.app)).map(x=>[x.h,"Only "+x.app+" · "+x.title]),[-2,"No sound"]];
  if(!opts.some(o=>o[0]===cur))opts.splice(-1,0,[cur,"A program that has closed"]);
  el.innerHTML=opts.map(([v,t])=>`<option value="${v}"${v===cur?" selected":""}>${esc(t)}</option>`).join("");
  el.onchange=()=>post({op:"sound",sound:+el.value})}
 // the players are only rebuilt when who sits where changes; buttons and pings update in place
 function drawPeople(){const gs=R.st.guests||[],mine=locals();
  if(!mine.some(g=>g.index===R.me)&&mine.length)R.me=mine[0].index;
  const seat=s=>gs.find(g=>g.slot===s),move=R.edit?' draggable="true"':"";
  const slot=s=>{const g=seat(s);return g?`<div class="plslot${R.pick===g.sid?" sel":""}" data-slot="${s}" data-sid="${esc(g.sid)}"${move}><div class="plc${g.connected?"":" off"}">${playPadSvg()}</div><b class="small ell" style="max-width:100%">${esc(g.name)}</b><span class="xs muted" data-ping></span></div>`
    :`<div class="plslot" data-slot="${s}"><button type="button" class="plc empty" title="${R.edit?"Move here":"Copy the link to invite someone"}">+</button><span class="small muted">Player ${s}</span></div>`};
  const un=gs.filter(g=>!g.slot);
  q("#plpeople").innerHTML=`<div class="plslots"><div class="plslot" data-slot="1"><div class="plc${mine.length?"":" off"}" id="plme">${playPadSvg()}</div><b class="small">You (player 1)</b>
    ${mine.length?`<select id="plmine" aria-label="Your controller" style="max-width:100%">${mine.map(g=>`<option value="${g.index}"${g.index===R.me?" selected":""}>${esc((g.id||"Controller").replace(/\s*\(.*\)\s*$/,"").slice(0,30))} ${g.index+1}</option>`).join("")}</select>`:'<span class="xs muted">Press a button on your controller</span>'}</div>${[2,3,4].map(slot).join("")}</div>
   ${un.length||R.edit?`<div class="plun" data-slot="0"><div class="xs muted">Unassigned</div>${un.map(g=>`<span class="plchip${R.pick===g.sid?" sel":""}" data-sid="${esc(g.sid)}"${move}>${playPadSvg()}<span class="small">${esc(g.name)}</span> <span class="xs muted" data-ping></span></span>`).join("")}</div>`:""}`;
  const m=q("#plmine");if(m)m.onchange=()=>{R.me=+m.value;try{localStorage.setItem("at_playme",R.me)}catch(e){}};
  q("#plhint").textContent=R.edit?"Drag a person (or tap them, then a place) to move them. Someone already there swaps with them.":"Friends take the next open place with their first button press. Right-click a person to remove them.";
  bind()}
 const place=(sid,s)=>{R.pick="";R.key="";if(s!==1&&guest(sid))post({op:"move",guest:sid,slot:s});else drawPeople()};
 function bind(){const box=q("#plpeople");
  box.querySelectorAll("[data-sid]").forEach(el=>{el.oncontextmenu=e=>{e.preventDefault();const g=guest(el.dataset.sid);if(!g)return;
     VK.menu(e.clientX,e.clientY,g.name,[{label:"Remove "+g.name+" from the room",cls:"crit",fn:()=>post({op:"remove",guest:g.sid})}])};
   el.ondragstart=e=>{e.dataTransfer.setData("text/plain",el.dataset.sid);e.dataTransfer.effectAllowed="move";R.over=true};el.ondragend=()=>{R.over=false}});
  box.querySelectorAll("[data-slot]").forEach(z=>{const s=+z.dataset.slot;
   z.ondragover=e=>{if(R.edit&&s!==1){e.preventDefault();z.classList.add("over")}};z.ondragleave=()=>z.classList.remove("over");
   z.ondrop=e=>{e.preventDefault();R.over=false;place(e.dataTransfer.getData("text/plain"),s)}});
  box.onclick=e=>{if(!R.edit){if(e.target.closest(".plc.empty")&&url())copyText(url());return}
   const p=e.target.closest("[data-sid]"),z=e.target.closest("[data-slot]");
   if(R.pick&&z&&(!p||p.dataset.sid!==R.pick))place(R.pick,+z.dataset.slot);
   else if(p){R.pick=R.pick===p.dataset.sid?"":p.dataset.sid;drawPeople()}}}
 function lights(){if(!R.st)return;
  for(const g of R.st.guests||[]){const el=V.querySelector(`#plpeople [data-sid="${g.sid}"]`);if(!el)continue;
   playLight(el.querySelector("svg"),playDown(g),(g.axes||[]).map((v,i)=>(i%2?-v:v)/32767));
   el.querySelector("[data-ping]").textContent=!g.connected?"connecting…":g.ping?g.ping+" ms":""}
  const me=locals().find(g=>g.index===R.me),el=q("#plme");
  if(me&&el){const s=new Set();me.buttons.forEach((b,i)=>{if(b.pressed||b.value>0.5)s.add(i)});playLight(el.querySelector("svg"),s,me.axes)}}
 function apply(st){R.st=st;R.v=String(st.v);
  if(st.label){const n="Play Together - "+st.label;if(document.title!==n)document.title=n;if(q("#pltitle").textContent!==n)q("#pltitle").textContent=n}
  const w=q("#plwarn");w.classList.toggle("hide",!st.padError);w.textContent=st.padError||"";
  const lk=[url(),st.voice].join();if(lk!==R.lk){R.lk=lk;drawLink()}
  if(st.sources!==undefined){R.src=st.sources;R.sv=String(st.sv)}
  st.sources=R.src; // sent only when the list is new
  const sk=JSON.stringify([R.sv,st.monitor,st.monitor2,st.window,st.sound]);if(sk!==R.srcKey){R.srcKey=sk;drawSources();drawSound()}
  const vk=[st.width,st.fps,st.eco,st.h264,st.mixed].join();if(vk!==R.vidKey){R.vidKey=vk;drawVideo()}
  people();lights()
  // once, when the pictures of the screens and windows are in, so the height is the real one
  if(!R.fitted&&R.src){R.fitted=true;playFit(root)}}
 function people(){if(!R.st||R.over)return;
  const k=JSON.stringify([R.edit,R.pick,(R.st.guests||[]).map(g=>[g.sid,g.name,g.slot,g.connected]),locals().map(g=>g.index)]);
  if(k!==R.key){R.key=k;drawPeople()}}
 q("#plsrcref").onclick=()=>post({op:"sources"});
 // fresh pictures while this window is the one looked at
 const looks=setInterval(()=>{if(!root.isConnected){clearInterval(looks);return}if(!document.hidden&&document.hasFocus())post({op:"sources"})},8000);
 q("#pledit").onclick=()=>{R.edit=!R.edit;R.pick="";R.over=false;q("#pledit").textContent=R.edit?"Done":"Edit";q("#pledit").classList.toggle("pri",R.edit);people();lights()};
 const tick=setInterval(()=>{if(!root.isConnected){clearInterval(tick);return}people();lights();drawVoice()},50);
 // closing the window ends the room at once (a reload asks again within seconds and keeps it)
 addEventListener("pagehide",()=>{if(!root.isConnected)return;const h={"X-AT":"1","Content-Type":"application/json"};if(S.me&&node!==S.me.node)h["X-AT-Node"]=node;
  fetch("/api/play/host",{method:"POST",headers:h,credentials:"same-origin",keepalive:true,body:JSON.stringify({link,op:"bye"})}).catch(()=>{})});
 // one question after another, answered when something changes: not slowed down as timers are in
 // a window that a game covers
 (async()=>{while(root.isConnected){try{apply(await api(`/api/play/host?link=${encodeURIComponent(link)}&v=${R.v}&sv=${R.sv}`,undefined,undefined,node))}
    catch(e){if(/room has ended/.test(e.message)){clearInterval(tick);V.innerHTML='<section class="card"><h3>Play Together</h3><p class="small muted">This room has ended. You can close this window.</p></section>';return}
     await new Promise(ok=>setTimeout(ok,1500))}}})()};
