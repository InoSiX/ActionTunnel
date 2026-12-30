"use strict";
// Shortcuts: saved ways into remote screens (shortcuts.go). They follow the account; a
// desktop icon (Windows and Linux apps) holds only the shortcut's ID, so editing one never
// breaks its icons. The window's size and place are remembered on each computer.

const SC={list:[],loaded:false,desk:null}; // desk: IDs with an icon on this computer's desktop; null: the app can't say
async function scLoad(){const r=await api("/api/me/shortcuts");SC.list=r.shortcuts||[];SC.loaded=true;return SC.list}
const scGet=id=>SC.list.find(s=>s.id===id);
async function scPost(body){const r=await api("/api/me/shortcuts","POST",body);SC.list=r.shortcuts||[];try{localStorage.setItem("at_sc_changed",String(Date.now()))}catch(e){}return r}
// another window of the app changed them
addEventListener("storage",e=>{if(e.key==="at_sc_changed"&&!POP&&(S.view==="shortcuts"||S.view==="remote"))route()});

// ---------- desktop icons (the Windows and Linux apps) ----------
const scAsk=(a,s)=>{if(WV)WV.postMessage("win:shortcut:"+JSON.stringify({a,id:s?s.id:"",name:s?s.name:""}))};
if(WV)WV.addEventListener("message",e=>{const d=e.data;if(typeof d!=="string")return;
 if(d.startsWith("shortcuts:")){try{SC.desk=JSON.parse(d.slice(10))}catch(_){return}if(!POP&&S.view==="shortcuts")scPageDraw()}
 else if(d.startsWith("shortcuterr:"))toast("The desktop icon could not be changed: "+d.slice(12),7000)});
const scOnDesk=id=>!!SC.desk&&SC.desk.includes(id);
function scDesktop(id,on){const s=scGet(id);if(!s)return;
 if(!WV){toast("Desktop icons are made by the Action Tunnel app for Windows or Linux. Open this page there.",7000);return}
 scAsk(on?"add":"remove",s);toast(on?`“${s.name}” is on the desktop. Drag it to the taskbar or Start to pin it.`:"The desktop icon is removed",5000)}

// ---------- what a shortcut says ----------
const SC_Q={l:"Low",m:"Medium",h:"High"};
const SC_CODEC={"":"Auto codec",hs:"H.265 Smooth",he:"H.265 Eco",av1:"AV1",vp9:"VP9",vs:"H.264 Smooth",v:"H.264 Eco",vp8:"VP8",p:"Pictures"};
// The codecs a shortcut can keep: whatever the PC can send. What this window plays says nothing
// about the window that opens it (in the Windows app the main window never decodes on the
// graphics card, so it can't play H.265 while the screen windows can), and shortcuts are
// opened on other computers too.
function scCodecOptions(cfg,cur){const pc=cfg&&cfg.codecs;
 return Object.keys(SC_CODEC).map(v=>{const c=RTC_VC[v],no=!!(c&&pc&&!pc.includes(c)),why=!no?"":c==="h265"||cfg.ffmpeg!==false?" — not on this PC":" — needs ffmpeg on PC",
  name=v===""?"Auto (best the computer plays)":v==="p"?"Pictures (JPEG)":"Video ("+SC_CODEC[v].replace(/ (Smooth|Eco)$/," · $1")+")";
  return `<option value="${v}" ${v===cur?"selected":""} ${no&&v!==cur?"disabled":""}>${name}${why}</option>`}).join("")}
function scCodecNote(codec){if(RTC_VC[codec]!=="h265")return"";
 if(!WV)return rtcCanH265()?"":"This browser can't play H.265, so here the shortcut opens with H.264.";
 if(window.AT_DESKTOP==="linux")return"The Linux app can't play H.265, so here the shortcut opens with H.264.";
 return localStorage.getItem("at_hwdec")!=="0"?"":"On this PC, H.265 needs “Graphics card decodes video” (under the gear in a screen window). Until it is on, the shortcut opens with H.264."}
const scScreen=m=>m===-1?"All screens":"Screen "+(m+1);
const scSummary=s=>[scScreen(s.mon),SC_CODEC[s.codec]||s.codec,SC_Q[s.q],s.fps?s.fps+" fps":"",s.full?"full screen":"",s.game?"game mode":"",s.noClip?"no shared clipboard":"",s.sound?"":"no sound"].filter(Boolean).join(" · ");
const scName=n=>n?n.name:"a removed device";
const scPCs=()=>S.site.nodes.filter(n=>hasRtc(n)&&canRemote(n)&&can("remote.desktop",n.id));
function scOpen(id){ACT.popOut("shortcut/"+id)}
ACT.rsOpen=a=>scOpen(a);// not "scOpen": that is the addon bar's (views-tools.js)

// ---------- create and change ----------
const scChecks=(s,desk)=>`<div class="row" style="gap:14px" data-nochkall>${[["sound","Play sound",s.sound],["clip","Share clipboard",!s.noClip],["full","Full screen",s.full],["game","Game mode",s.game],["wake","Wake the PC first if it is asleep",s.wake]].concat(desk?[["desk","Put it on the desktop",desk.on]]:[]).map(([k,l,on])=>`<label class="chk small"><input type="checkbox" name="${k}" ${on?"checked":""}> ${l}</label>`).join("")}</div>`;
const scNameField=v=>`<label class="f">Name<input type="text" name="name" maxlength="60" value="${esc(v)}" required></label>`;
async function scSave(s,desk){const r=await scPost({save:s}),saved=scGet(r.id);
 if(saved&&WV){if(desk===true)scDesktop(saved.id,true);else if(desk===false&&scOnDesk(saved.id))scDesktop(saved.id,false);else scAsk("rename",saved)}
 return saved}

// the full form (the Shortcuts page, and Edit on a tile)
async function scForm(old,title){const pcs=scPCs();if(!pcs.length){toast("No PC offers a remote screen yet");return}
 const s=Object.assign({name:"",node:pcs[0].id,mon:0,q:"m",fps:0,codec:"",fit:"",direct:false,sound:true,noClip:false,full:false,game:false,wake:true},old||{});
 if(!pcs.some(n=>n.id===s.node))pcs.push(nodeById(s.node)||{id:s.node,name:"A removed device"});
 const sel=(k,label,opts,cur)=>`<label class="f">${label}<select name="${k}">${opts.map(([v,t])=>`<option value="${esc(v)}" ${String(cur)===String(v)?"selected":""}>${esc(t)}</option>`).join("")}</select></label>`;
 const cfgs={};
 const r=await dialog({title,ok:"Save",wide:true,body:`<div class="scform">${scNameField(s.name)}${sel("node","Device",pcs.map(n=>[n.id,n.name]),s.node)}<div class="row nowrap" style="gap:6px;align-items:flex-end"><div class="grow" style="min-width:0">${sel("mon","Screen",[[s.mon,scScreen(+s.mon)]],s.mon)}</div><button type="button" class="btn sm" data-ident title="${RTC_IDENT}" hidden>Identify</button></div>
  ${sel("codec","Video codec",[[s.codec,SC_CODEC[s.codec]||s.codec]],s.codec)}${sel("fps","Frame rate",[[0,"Auto"]].concat([5,10,15,20,30,45,60].map(f=>[f,f+" fps"])),s.fps)}${sel("q","Picture quality",[["l","Low (slow connection)"],["m","Medium"],["h","High"]],s.q)}
  ${sel("fit","Picture size",RTC_FITS,s.fit)}${sel("direct","Path",[["","Auto"],["d","Direct only"]],s.direct?"d":"")}</div><p class="xs muted sccodecnote"></p>${scChecks(s,!WV||old&&old.id?null:{on:true})}`,
  init:d=>{const q=k=>d.querySelector(`[name=${k}]`);
   // the screens and codecs of the chosen PC (all of them while it is asleep and can't say)
   const fill=async()=>{const id=q("node").value,mon=q("mon"),codec=q("codec"),keepM=+mon.value,keepC=codec.value;
    let cfg=cfgs[id];if(!cfg){try{cfg=cfgs[id]=await api("/api/rtc/config",undefined,undefined,id)}catch(e){}}
    if(q("node").value!==id||!mon.isConnected)return;
    const m=Math.max((cfg&&cfg.monitors)||S.rdMon[id]||(cfg?1:4),keepM+1);
    mon.innerHTML=Array.from({length:m},(_,i)=>`<option value="${i}">Screen ${i+1}</option>`).join("")+(m>1?'<option value="-1">All screens</option>':"");mon.value=String(keepM);
    codec.innerHTML=scCodecOptions(cfg,keepC);d.querySelector("[data-ident]").hidden=!(cfg&&m>1);note()};
   d.querySelector("[data-ident]").onclick=()=>rtcIdentify(q("node").value);
   const note=()=>{const p=d.querySelector(".sccodecnote"),t=scCodecNote(q("codec").value);p.textContent=t;p.hidden=!t};q("codec").onchange=note;
   q("node").onchange=fill;fill()},
  onOk:async v=>{await scSave({id:s.id||"",name:v.name,node:v.node,mon:+v.mon,codec:v.codec,fps:+v.fps,q:v.q,fit:v.fit,direct:v.direct==="d",sound:v.sound,noClip:!v.clip,full:v.full,game:v.game,wake:v.wake},v.desk===undefined?undefined:v.desk?true:undefined);return true}});
 if(r)scRedraw()}
// saving from a remote screen: the screen's settings, plus what only the person can say
async function scSaveFrom(n,now){const def=n.name+" · "+scScreen(now.mon).toLowerCase();
 await dialog({title:"Save as shortcut",ok:"Save",body:`${scNameField(def)}<p class="xs muted">Saves ${esc(n.name)}, ${esc(scSummary(Object.assign({},now,{full:false,game:false,sound:true,noClip:false})))}${now.sound?"":", no sound"}, the picture size and path.</p>${scChecks(Object.assign({full:false,game:false,wake:true},now),WV?{on:true}:null)}`,
  onOk:async v=>{await scSave(Object.assign({},now,{id:"",name:v.name,node:n.id,sound:v.sound,noClip:!v.clip,full:v.full,game:v.game,wake:v.wake}),!!v.desk||undefined);toast("Saved. It is on the Shortcuts page.",5000);return true}})}
function scRedraw(){if(POP)return;if(S.view==="shortcuts")scPageDraw();else if(S.view==="remote")route()}
ACT.scNew=()=>scForm(null,"New shortcut");
ACT.scEdit=a=>{const s=scGet(a);if(s)scForm(s,"Edit shortcut")};
ACT.scDup=async a=>{const s=scGet(a);if(!s)return;try{await scSave(Object.assign({},s,{id:"",name:(s.name+" copy").slice(0,60)}));scRedraw()}catch(e){toast(e.message)}};
ACT.scRename=async a=>{const s=scGet(a);if(!s)return;const r=await dialog({title:"Rename shortcut",ok:"Save",body:scNameField(s.name),onOk:async v=>{await scSave(Object.assign({},s,{name:v.name}));return true}});if(r)scRedraw()};
ACT.scDel=async a=>{const s=scGet(a);if(!s||!await confirmDo(`Delete the shortcut <b>${esc(s.name)}</b>?${scOnDesk(a)?" Its desktop icon goes too.":""}`,"Delete",true))return;
 try{if(WV)scAsk("remove",s);await scPost({delete:a});scRedraw()}catch(e){toast(e.message)}};
ACT.scDesk=a=>{const on=!scOnDesk(a);scDesktop(a,on)};

// ---------- the Shortcuts page ----------
function scPageDraw(){const el=$("#scv");if(el===NOWHERE)return;
 el.innerHTML=SC.list.length?`<section class="card"><div class="scrollx"><table><thead><tr><th>Name</th><th>Device</th><th>Settings</th><th></th></tr></thead><tbody>${SC.list.map(s=>{const n=nodeById(s.node),on=scOnDesk(s.id),id=esc(s.id);
   return `<tr><td><b>${esc(s.name)}</b></td><td><span class="dot ${n&&n.online?"on":""}"></span> ${esc(scName(n))}</td><td class="muted small">${esc(scSummary(s))}</td><td><span class="row scacts">
    <button class="btn sm pri" data-act="rsOpen" data-arg="${id}">Open</button><button class="btn sm" data-act="scEdit" data-arg="${id}">Edit</button><button class="btn sm ghost" data-act="scDup" data-arg="${id}">Duplicate</button>${WV?`<button class="btn sm ghost" data-act="scDesk" data-arg="${id}" title="${on?"Remove the icon from this computer's desktop":"Make an icon on this computer's desktop"}">${on?"On desktop "+svg("check",13):"Put on desktop"}</button>`:""}<button class="btn sm ghost icon" data-act="scDel" data-arg="${id}" title="Delete" aria-label="Delete ${esc(s.name)}">${svg("trash",14)}</button></span></td></tr>`}).join("")}</tbody></table></div>${WV?"":'<p class="xs muted">Open this page in the Action Tunnel app for Windows or Linux to put a shortcut on the desktop.</p>'}</section>`
  :`<section class="card"><p class="empty">No shortcuts yet. Press New shortcut, or open a PC's screen and choose “Save as shortcut” under its gear.</p></section>`}
VIEWS.shortcuts=async V=>{V.innerHTML=head("Shortcuts","Saved ways into your PCs' screens. They follow your account; each can sit on the desktop, taskbar or Start.",`<button class="btn pri" data-act="scNew">${svg("plus",16)}New shortcut</button>`)+'<div id="scv"><p class="small muted"><span class="spin"></span> Loading…</p></div>';
 try{await scLoad()}catch(e){const el=$("#scv");if(el!==NOWHERE)el.innerHTML=`<div class="banner crit">${esc(e.message)}</div>`;return}
 if(S.view!=="shortcuts")return;scPageDraw();scAsk("list")};

// ---------- the shortcuts on a Remote Desktop tile ----------
function scTile(n){const l=SC.list.filter(s=>s.node===n.id);if(!l.length||!can("remote.desktop",n.id))return"";
 const meta=s=>[s.fps?s.fps+" fps":"",s.codec&&SC_CODEC[s.codec]?SC_CODEC[s.codec].replace(/ (Smooth|Eco)$/,""):""].filter(Boolean).join(" · ");
 return `<div class="col sctile"><span class="xs muted">Shortcuts</span>${l.map(s=>{const m=meta(s);return `<div class="row nowrap" style="gap:4px"><button class="btn sm grow sclaunch" data-act="rsOpen" data-arg="${esc(s.id)}" title="${esc(scSummary(s))}">${s.mon===-1?rtcAllIcon:rtcMonIcon((+s.mon||0)+1)} <span class="ell">${esc(s.name)}</span>${m?`<span class="xs muted scmeta">${esc(m)}</span>`:""}</button><button class="btn sm ghost icon" data-act="scMenu" data-arg="${esc(s.id)}" title="Change" aria-label="Change ${esc(s.name)}" aria-haspopup="menu">${svg("more",14)}</button></div>`}).join("")}</div>`}
ACT.scMenu=(a,b)=>{document.querySelectorAll(".scmenu").forEach(m=>m.remove());if(!b)return;if(WV&&SC.desk===null)scAsk("list");
 const m=document.createElement("div");m.className="scmenu";m.setAttribute("role","menu");
 m.innerHTML=[["rsOpen","Open"],["scEdit","Edit settings…"],["scRename","Rename…"],WV?["scDesk",scOnDesk(a)?"Remove from desktop":"Put on desktop"]:null,["scDel","Delete"]].filter(Boolean).map(([k,l])=>`<button type="button" role="menuitem" data-act="${k}" data-arg="${esc(a)}" ${k==="scDel"?'class="crit"':""}>${l}</button>`).join("");
 document.body.appendChild(m);const r=b.getBoundingClientRect();
 m.style.left=Math.max(8,Math.min(innerWidth-m.offsetWidth-8,r.right-m.offsetWidth))+"px";m.style.top=(r.bottom+4+m.offsetHeight>innerHeight?r.top-m.offsetHeight-4:r.bottom+4)+"px";
 const off=e=>{if(e.type==="keydown"&&e.key!=="Escape")return;if(e.type==="pointerdown"&&m.contains(e.target))return;m.remove();removeEventListener("pointerdown",off,true);removeEventListener("keydown",off,true);removeEventListener("hashchange",off)};
 addEventListener("pointerdown",off,true);addEventListener("keydown",off,true);addEventListener("hashchange",off);
 m.addEventListener("click",()=>setTimeout(()=>m.remove(),0))};

// The Windows app shows a card while a remote screen connects, WebRTC or VNC (SplashCard.cs). It
// hears how far connecting is, that the picture is there, or that this page has something to say
// and must be seen. A window made for one screen opens with its card; scStart asks for one over a
// window that is there already, and cancel is what its X does.
const SPL={on:!!(WV&&POP&&/^(shortcut|screen|phone)$/.test(POP.kind)),cancel:null};
function scCard(what){if(!SPL.on)return;if(what==="done"||what==="end")SPL.on=false;WV.postMessage("splash:"+what)}
function scNames(to){const me=S.site.nodes.find(x=>x.self)||{},one=t=>String(t||"").replace(/\s+/g," ");scCard("names:"+one(me.name||location.hostname)+"\n"+one(to)+"\n"+one(me.version))}
function scStart(key,to,cancel){if(!WV)return;SPL.on=true;SPL.cancel=cancel||null;WV.postMessage("splash:open:"+key+"\n"+String(to).replace(/\s+/g," "));scNames(to)}
if(WV)WV.addEventListener("message",e=>{if(e.data!=="splash:cancel")return;SPL.on=false;if(SPL.cancel)SPL.cancel();else if(POP)WV.postMessage("win:close")});

// ---------- opening one: "#/pop/shortcut/<id>" ----------
VIEWS.shortcut=async V=>{const id=POP?POP.arg:S.sub;if(!POP){scOpen(id);location.hash="#/shortcuts";return}
 if(V._sc===id)return;V._sc=id;
 if(rtcInBrowser("shortcut/"+id)){WV.postMessage("win:close");return}
 const say=(t,more)=>{V.innerHTML=`<div class="col" style="align-items:center;text-align:center;padding:32px;gap:12px"><p class="empty">${t}</p>${more||""}</div>`};
 const stop=(t,more)=>{say(t,more);scCard("end")};
 const again=t=>{V._sc=null;stop(t,'<button class="btn pri" type="button" id="scagain">Try again</button>');const b=V.querySelector("#scagain");if(b)b.onclick=()=>location.reload()};
 const wait=ms=>new Promise(r=>setTimeout(r,ms));
 say('<span class="spin"></span> Opening…');
 try{await scLoad()}catch(e){again(esc(e.message));return}
 const s=scGet(id);if(!s){stop("This shortcut was deleted. You can remove its icon.");return}
 POP.title=s.name;popShell();
 let n=nodeById(s.node);if(!n){stop("The PC this shortcut opens is no longer in the cluster.");return}
 if(!can("remote.desktop",n.id)){stop("You may not see this PC's screen.");return}
 scNames(n.name);
 scCard("go:2:Getting ready…");
 if(!n.online){
  if(!s.wake||!can("power.wake",n.id)){again(`${esc(n.name)} is not online.`);return}
  say(`<span class="spin"></span> Waking ${esc(n.name)}…`);
  try{await api("/api/wake","POST",{id:n.id})}catch(e){again(esc(e.message));return}
  for(let i=0;i<36&&!(n=nodeById(s.node)||n).online;i++){scCard("go:2:Waking "+n.name+"…");await wait(5000);await refreshSite()}
  if(!n.online){again(`${esc(n.name)} did not wake within three minutes.`);return}}
 await rtcDcProbe;let cfg,why="";
 // a PC that has only just woken takes a moment before it can share its screen
 for(let i=0;i<20;i++){try{cfg=await api("/api/rtc/config",undefined,undefined,n.id);why=cfg.ok?"":cfg.why||"This PC cannot share its screen."}catch(e){cfg=null;why=e.message}if(cfg&&cfg.ok)break;if(i)scCard("go:2:Waiting for "+n.name+" to share its screen…");await wait(3000)}
 if(!cfg||!cfg.ok){again(esc(why));return}
 scCard("go:3:Connecting to "+n.name+"…");
 // changes made in this window before it reloaded to reconnect (not saved to the shortcut yet)
 let now=null;try{const k="at_scnow:"+id;now=JSON.parse(sessionStorage.getItem(k)||"null");sessionStorage.removeItem(k)}catch(e){}
 const use=Object.assign({},s,now,now?{changed:true}:null);
 // the same screen tabs (and next screen key) as any screen window
 V.innerHTML="";const R=cfg.tabs?rtcTabs(n,cfg,use.mon,use):rtcWindow(n,cfg,use.mon,true,null,null,null,use);
 if(R&&(use.full||use.game))scAfterPicture(R,use)};
// full screen and game mode want a click: the desktop app clicks for the person; a browser
// takes their first click on the picture
function scAfterPicture(R,s){const want=(s.full?"f":"")+(s.game?"g":"");
 if(!WV){R.w.addEventListener("pointerup",()=>{const b=document.querySelector(s.full?"[data-rw=full]":"[data-rw=game]");if(b)b.click()},{once:true});toast("Click the picture for "+(s.full?"full screen":"game mode"),5000);return}
 let i=0;const t=setInterval(()=>{if(!R.w.isConnected||++i>100){clearInterval(t);return}
  if(R.lastPic){clearInterval(t);WV.postMessage("win:gesture:"+want)}},300)}
