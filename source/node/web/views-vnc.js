// after 1.0.5: a VNC screen inside the page (noVNC, novnc.js), so a browser needs no viewer and
// no page on localhost. The device that served the page carries it (/api/vnc/ws, vncweb.go).
// The Windows app uses it too ("My VNC viewer" opens the installed one); the DSM window's relay
// has no WebSocket.
"use strict";
let VNCW=null;
const vncCanEmbed=()=>!window.AT_BASE&&!S.vncOwn&&"WebSocket" in window;
function vncWebClose(){const v=VNCW;if(!v)return;VNCW=null;v.done=true;try{v.rfb&&v.rfb.disconnect()}catch(e){}
 if(document.fullscreenElement===v.el)document.exitFullscreen().catch(()=>{});v.el.remove();removeEventListener("hashchange",vncWebClose)}
async function vncWeb(n){vncWebClose();
 const el=document.createElement("div");el.className="vncw";el.setAttribute("role","dialog");el.setAttribute("aria-label","VNC · "+n.name);
 const builtin=!!(n.vnc&&n.vnc.builtin);
 el.innerHTML=`<div class="vncbar"><b class="grow">VNC · ${esc(n.name)}</b>${builtin?`<select data-v="mode" aria-label="Picture"><option value="smooth">Smooth</option><option value="eco">Eco</option></select>`:""}<button class="btn icon sm" type="button" data-v="kb" title="Keyboard" aria-label="Keyboard">${svg("keyboard",16)}</button><button class="btn sm" type="button" data-v="cad">Ctrl+Alt+Del</button><button class="btn sm" type="button" data-v="full">Full screen</button>${S.status.local?`<button class="btn sm" type="button" data-v="own">My VNC viewer</button>`:""}<button class="btn icon sm" type="button" data-v="close" title="Close" aria-label="Close">${svg("x",16)}</button></div><div class="vncscr"></div><div class="vncmsg" role="status"></div><textarea class="vnckb" autocapitalize="off" autocomplete="off" autocorrect="off" spellcheck="false" aria-label="Type on ${esc(n.name)}"></textarea>`;
 document.body.appendChild(el);
 const v=VNCW={el,n,rfb:null,done:false,gen:0},q=s=>el.querySelector(s);
 addEventListener("hashchange",vncWebClose);
 const mode=q('[data-v="mode"]');if(mode){mode.value=vncMode(n);mode.onchange=()=>{try{localStorage.setItem("at_vncmode_"+n.id,mode.value)}catch(e){}vncWebConnect(v)}}
 q('[data-v="close"]').onclick=vncWebClose;
 q('[data-v="cad"]').onclick=()=>{if(v.rfb){v.rfb.sendCtrlAltDel();v.rfb.focus()}};
 q('[data-v="full"]').onclick=()=>{if(document.fullscreenElement)document.exitFullscreen();else if(el.requestFullscreen)el.requestFullscreen().catch(()=>{});if(v.rfb)v.rfb.focus()};
 document.addEventListener("fullscreenchange",()=>{const b=q('[data-v="full"]');if(b)b.textContent=document.fullscreenElement===el?"Exit full screen":"Full screen"});
 const own=q('[data-v="own"]');if(own)own.onclick=async()=>{vncWebClose();S.vncOwn=true;try{await ACT.rdp(n.id,"5900")}finally{S.vncOwn=false}};
 vncWebKeys(v,q(".vnckb"),q('[data-v="kb"]'));
 await vncWebConnect(v)}
// typing on a phone or tablet: its keyboard writes into a hidden box, whose changes are sent on
function vncWebKeys(v,box,btn){const reset=()=>{box.value="____";box.setSelectionRange(4,4)},key=k=>{if(v.rfb)v.rfb.sendKey(k,null)};
 btn.onclick=()=>{reset();box.focus()};
 box.onkeydown=e=>{const k={Enter:0xff0d,Tab:0xff09,Escape:0xff1b,ArrowLeft:0xff51,ArrowUp:0xff52,ArrowRight:0xff53,ArrowDown:0xff54,Delete:0xffff}[e.key];if(k){e.preventDefault();key(k)}};
 box.oninput=e=>{if(e.isComposing)return;const t=box.value;let i=0;while(i<4&&t[i]==="_")i++;
  for(let j=i;j<4;j++)key(0xff08);for(const c of t.slice(i)){const p=c.codePointAt(0);key(p===10?0xff0d:p<256?p:0x01000000|p)}reset()};
 box.addEventListener("compositionend",()=>box.oninput({}))}
async function vncWebConnect(v){const gen=++v.gen,n=v.n,scr=v.el.querySelector(".vncscr"),msg=v.el.querySelector(".vncmsg");
 const stale=()=>v.done||gen!==v.gen;
 const say=(html,retry)=>{msg.hidden=!html;msg.innerHTML=html+(retry?` <button class="btn sm pri" type="button">Try again</button>`:"");const b=msg.querySelector("button");if(b)b.onclick=()=>vncWebConnect(v)};
 if(v.rfb){const old=v.rfb;v.rfb=null;try{old.disconnect()}catch(e){}}
 scr.textContent="";say('<span class="spin"></span> Connecting…');
 const path="/api/vnc/ws?to="+encodeURIComponent(n.id)+(n.vnc&&n.vnc.builtin?"&mode="+vncMode(n):"");
 let RFB;try{RFB=(await import("/assets/novnc.js")).default}catch(e){say("This browser is too old for the built-in viewer: "+esc(e.message));return}
 if(stale())return;
 let up=false,refused="";
 const rfb=v.rfb=new RFB(scr,(location.protocol==="https:"?"wss://":"ws://")+location.host+path,{shared:true});
 rfb.scaleViewport=true;rfb.background="#000";
 rfb.addEventListener("connect",()=>{if(stale())return;up=true;say("");rfb.focus()});
 rfb.addEventListener("securityfailure",e=>{refused=(e.detail&&e.detail.reason)||"the password was not accepted"});
 rfb.addEventListener("credentialsrequired",async e=>{const want=(e.detail&&e.detail.types)||["password"];
  const r=await dialog({title:"Sign in to VNC on "+n.name,ok:"Connect",fields:(want.includes("username")?[{key:"username",label:"User name"}]:[]).concat([{key:"password",label:"Password",type:"password"}])});
  if(stale())return;if(!r){vncWebClose();return}rfb.sendCredentials(r)});
 rfb.addEventListener("serververification",()=>rfb.approveServer()); // the tunnel has already proved which device this is
 rfb.addEventListener("disconnect",async()=>{if(stale())return;
  let why=refused;if(!why&&!up){try{await api(path)}catch(e){why=e.message}}
  if(stale())return;say(esc(why?"Could not connect: "+why:up?"The connection to "+n.name+" ended.":"Could not connect to "+n.name+"."),true)})}
