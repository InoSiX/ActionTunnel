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
.plsrc label{display:flex;gap:8px;align-items:center;padding:5px 2px;min-width:0;cursor:pointer}.plsrc{max-height:220px;overflow:auto}`;
VIEWS.playhost=V=>{const [node,link]=String(POP.arg).split("/"),pc=nodeName(node);
 const R={st:null,v:"",tab:"",edit:false,pick:"",key:"",srcKey:"",me:0,over:false};
 try{R.me=+localStorage.getItem("at_playme")||0}catch(e){}
 V.innerHTML=`<style>${PLAY_CSS}</style><div class="col" style="gap:12px" id="plr">
  <section class="card"><div class="row between"><h3 class="ell">Play Together on ${esc(pc)}</h3><span id="plvoice"></span></div><div id="pllink"><p class="small muted"><span class="spin"></span> Opening the room…</p></div>
   <p class="xs muted">This window is the room: closing it ends the link and stops the sharing.</p><p class="small warn hide" id="plwarn"></p></section>
  <section class="card"><div class="row between"><h3>Shared with the room</h3><div class="row" style="gap:6px"><button class="btn sm" type="button" data-pltab="screen">Screens</button><button class="btn sm" type="button" data-pltab="window">Windows</button><button class="btn sm ghost" type="button" id="plsrcref" title="Look again" aria-label="Look again">${svg("refresh",14)}</button></div></div><div class="plsrc" id="plsrc"></div></section>
  <section class="card"><div class="row between"><h3>Players</h3><button class="btn sm" type="button" id="pledit">Edit</button></div><p class="xs muted" id="plhint"></p><div id="plpeople"></div></section></div>`;
 const q=s=>V.querySelector(s),root=q("#plr");
 const post=async body=>{try{await api("/api/play/host","POST",{link,...body},node)}catch(e){toast(e.message,6000)}};
 const locals=()=>navigator.getGamepads?[...navigator.getGamepads()].filter(g=>g&&g.connected):[];
 const guest=sid=>(R.st.guests||[]).find(g=>g.sid===sid);
 const url=()=>liveUrl(R.st,"/guest/play?n="+encodeURIComponent(node));
 function drawLink(){const u=url();q("#pllink").innerHTML=u?copyField("Link",u,u):'<p class="small crit">No internet address is known for the cluster.</p>';
  // the room's voice channel, when the service names one
  q("#plvoice").innerHTML=R.st.voice&&canAny("voice.use")?`<button class="btn sm" type="button" id="pljoin">${svg("mic",14)}Voice</button>`:"";
  const j=q("#pljoin");if(j)j.onclick=()=>{if(MB.me){mbSend({t:"bye"});try{MB.ws.close()}catch(e){}MB.ws=null;MB.me=0;mbMicOff();VK.reset();j.classList.remove("pri");return}MB.wantChan=R.st.voice;mbConnect({server:""});j.classList.add("pri")}}
 function drawSources(){const s=R.st.sources,win=R.st.window||0;if(!R.tab)R.tab=win?"window":"screen";
  V.querySelectorAll("[data-pltab]").forEach(b=>b.classList.toggle("pri",b.dataset.pltab===R.tab));
  const el=q("#plsrc");if(!s){el.innerHTML=`<p class="small muted"><span class="spin"></span> Asking ${esc(pc)} what can be shared…</p>`;return}
  const row=(on,attr,name,extra)=>`<label><input type="radio" name="plsrc" ${attr}${on?" checked":""}><span class="ell grow">${esc(name)}</span><span class="xs muted">${esc(extra)}</span></label>`;
  el.innerHTML=R.tab==="screen"?s.screens.map(x=>row(!win&&x.i===R.st.monitor,`data-mon="${x.i}"`,"Screen "+(x.i+1)+(x.primary?" (main)":""),x.w+" × "+x.h)).join("")
   :(s.windows.map(x=>row(win===x.h,`data-win="${x.h}"`,x.title,x.app+(x.min?" · minimised":""))).join("")||'<p class="small muted">No window is open.</p>')+'<p class="xs muted">The part of the screen the window covers is shared: anything on top of it shows too. Minimised or closed, the picture stands still.</p>';
  el.querySelectorAll("input").forEach(i=>i.onchange=()=>post(i.dataset.win?{op:"source",window:+i.dataset.win}:{op:"source",monitor:+i.dataset.mon}))}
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
  const w=q("#plwarn");w.classList.toggle("hide",!st.padError);w.textContent=st.padError||"";
  const lk=[url(),st.voice].join();if(lk!==R.lk){R.lk=lk;drawLink()}
  const sk=JSON.stringify([st.sources,st.monitor,st.window,R.tab]);if(sk!==R.srcKey){R.srcKey=sk;drawSources()}
  people();lights()}
 function people(){if(!R.st||R.over)return;
  const k=JSON.stringify([R.edit,R.pick,(R.st.guests||[]).map(g=>[g.sid,g.name,g.slot,g.connected]),locals().map(g=>g.index)]);
  if(k!==R.key){R.key=k;drawPeople()}}
 V.querySelectorAll("[data-pltab]").forEach(b=>b.onclick=()=>{R.tab=b.dataset.pltab;R.srcKey="";if(R.st)apply(R.st)});
 q("#plsrcref").onclick=()=>post({op:"sources"});
 q("#pledit").onclick=()=>{R.edit=!R.edit;R.pick="";R.over=false;q("#pledit").textContent=R.edit?"Done":"Edit";q("#pledit").classList.toggle("pri",R.edit);people();lights()};
 const tick=setInterval(()=>{if(!root.isConnected){clearInterval(tick);return}people();lights()},50);
 // closing the window ends the room at once (a reload asks again within seconds and keeps it)
 addEventListener("pagehide",()=>{if(!root.isConnected)return;const h={"X-AT":"1","Content-Type":"application/json"};if(S.me&&node!==S.me.node)h["X-AT-Node"]=node;
  fetch("/api/play/host",{method:"POST",headers:h,credentials:"same-origin",keepalive:true,body:JSON.stringify({link,op:"bye"})}).catch(()=>{})});
 // one question after another, answered when something changes: not slowed down as timers are in
 // a window that a game covers
 (async()=>{while(root.isConnected){try{apply(await api(`/api/play/host?link=${encodeURIComponent(link)}&v=${R.v}`,undefined,undefined,node))}
    catch(e){if(/room has ended/.test(e.message)){clearInterval(tick);V.innerHTML='<section class="card"><h3>Play Together</h3><p class="small muted">This room has ended. You can close this window.</p></section>';return}
     await new Promise(ok=>setTimeout(ok,1500))}}})()};
