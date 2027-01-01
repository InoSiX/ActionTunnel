// after 1.0.5: a VNC screen inside the page (noVNC, novnc.js), so a browser needs no viewer and
// no page on localhost. The device that served the page carries it (/api/vnc/ws, vncweb.go).
// The Windows app uses it too ("My VNC viewer" opens the installed one); the DSM window's relay
// has no WebSocket.
"use strict";
let VNCW=null;
const vncCanEmbed=()=>!window.AT_BASE&&!S.vncOwn&&"WebSocket" in window;
const vncCard=n=>{scStart("vnc-"+n.id,n.name,vncWebClose);scCard("go:2:Getting ready…")};
function vncWebClose(){const v=VNCW;if(!v)return;VNCW=null;v.done=true;scCard("end");try{v.rfb&&v.rfb.disconnect()}catch(e){}
 clearInterval(v.statT);clearInterval(v.idleT);v.clipBack&&v.clipBack();v.share&&v.share.end();v.usbEnd&&v.usbEnd();vncSoundStop(v);if(document.fullscreenElement)document.exitFullscreen().catch(()=>{});v.el.remove();removeEventListener("hashchange",vncWebClose);
 document.removeEventListener("fullscreenchange",v.onFs);removeEventListener("keydown",v.onKey,true)}
// the same icon as the remote screen's full screen button (icons.js, where there is one)
function vncFsIcon(b,on){const t=on?"Exit full screen":"Full screen",own=typeof ATI!=="undefined";b.title=t;b.setAttribute("aria-label",t);b.innerHTML=svg(own?(on?"exitfull":"full"):(on?"x":"popout"),16)}
async function vncWeb(n){vncWebClose();
 const el=document.createElement("div");el.className="vncw";el.setAttribute("role","dialog");el.setAttribute("aria-label","VNC · "+n.name);
 const builtin=!!(n.vnc&&n.vnc.builtin);
 el.innerHTML=`<div class="vncbar"><span class="vncl"><b class="grow">VNC · ${esc(n.name)}</b><button class="btn sm ghost icon" type="button" data-v="usb" title="USB devices: plug a controller, key, drive or other USB device from this computer (or any device of the cluster) in to this PC" aria-label="USB devices" aria-expanded="false">${svg("usb",16)}</button><button class="btn icon sm ghost" type="button" data-v="kb" title="Keyboard" aria-label="Keyboard">${svg("keyboard",16)}</button><button class="btn sm" type="button" data-v="cad">Ctrl+Alt+Del</button>${S.status.local&&!PORTABLE?`<button class="btn sm" type="button" data-v="own">My VNC viewer</button>`:""}<button class="btn sm ghost icon" type="button" data-v="pad" style="display:none" title="The controller connected to this PC over USB" aria-label="Controller">${svg("pad",16)}</button><label class="chk small vncshare" title="${CLIPSH_TIP}"><input type="checkbox" data-v="share"> Share clipboard</label><span class="vncstat xs muted" aria-label="Connection"></span></span><span class="vncmons" role="group" aria-label="Screen"></span><span class="vncr"><span class="vncsnd"></span>${builtin?`<select data-v="mode" aria-label="Picture"><option value="smooth">Up to 30 fps</option><option value="eco">Up to 10 fps</option></select>`:""}<button class="btn sm ghost icon" type="button" data-v="full"></button><button class="btn icon sm ghost" type="button" data-v="close" title="Close" aria-label="Close">${svg("x",16)}</button></span></div><div class="vncscr"></div><div class="vncmsg" role="status"></div><textarea class="vnckb" autocapitalize="off" autocomplete="off" autocorrect="off" spellcheck="false" aria-label="Type on ${esc(n.name)}"></textarea>`;
 document.body.appendChild(el);
 const v=VNCW={el,n,rfb:null,done:false,gen:0,lastAct:Date.now()},q=s=>el.querySelector(s);
 const touchVnc=()=>{v.lastAct=Date.now()};
 ["pointermove","pointerdown","wheel","keydown","keyup","touchstart"].forEach(ev=>el.addEventListener(ev,touchVnc,{passive:true,capture:true}));
 v.idleT=setInterval(()=>{if(v.done){clearInterval(v.idleT);return}if(Date.now()-v.lastAct>=2*60*60*1000){v.idleTimedOut=true;clearInterval(v.idleT);if(v.rfb){try{v.rfb.disconnect()}catch(e){}}const m=el.querySelector(".vncmsg");if(m){scCard("end");m.hidden=false;m.innerHTML='Disconnected after 2 hours of inactivity. <button class="btn sm pri" type="button">Try again</button>';const b=m.querySelector("button");if(b)b.onclick=()=>{v.idleTimedOut=false;v.lastAct=Date.now();vncCard(n);vncWebConnect(v)}}}},30000);
 addEventListener("hashchange",vncWebClose);
 const mode=q('[data-v="mode"]');if(mode){mode.value=vncMode(n);mode.onchange=()=>{try{localStorage.setItem("at_vncmode_"+n.id,mode.value)}catch(e){}vncWebConnect(v)}}
 q('[data-v="close"]').onclick=vncWebClose;
 q('[data-v="cad"]').onclick=()=>{if(v.rfb){v.rfb.sendCtrlAltDel();v.rfb.focus()}};
 q('[data-v="full"]').onclick=()=>{if(document.fullscreenElement)document.exitFullscreen();else if(el.requestFullscreen)el.requestFullscreen().catch(()=>{});if(v.rfb)v.rfb.focus()};
 // full screen: no title bar, but the remote screen's drop-down under a tab with an arrow
 vncFsIcon(q('[data-v="full"]'),false);
 v.onFs=()=>{const on=document.fullscreenElement===el;vncFsIcon(q('[data-v="full"]'),on);el.classList.toggle("full",on)};
 // the next/previous screen shortcuts, as in the remote screen
 v.onKey=e=>{const m=v.mons;if(!m||!(m.count>1)||document.querySelector("dialog[open]"))return;
  const combo=rtcCombo(e),next=combo===rtcNextKey(),prev=!next&&combo===rtcPrevKey();
  if(!next&&!prev)return;
  e.preventDefault();e.stopImmediatePropagation();if(!e.repeat){const idx=next?(Math.max(-1,m.shown)+1)%m.count:(m.shown<=0?m.count-1:m.shown-1);const b=el.querySelector(`.vncmons [data-scr="${idx}"]`);if(b)b.click()}};
 document.addEventListener("fullscreenchange",v.onFs);addEventListener("keydown",v.onKey,true);
 const own=q('[data-v="own"]');if(own)own.onclick=async()=>{vncWebClose();S.vncOwn=true;try{await ACT.rdp(n.id,"5900")}finally{S.vncOwn=false}};
 vncUsb(v,q('[data-v="usb"]'));
 usbPadButton(q('[data-v="pad"]'),n.id,()=>q('[data-v="usb"]').click());
 vncWebKeys(v,q(".vnckb"),q('[data-v="kb"]'));
 vncSoundBar(v);
 const drawer={scr:q(".vncmons"),monSel:"button",usb:v.usb,onPickPc:target=>vncWeb(target),send:o=>{const r=v.rfb;if(!r)return;if(o.t==="clip")r.clipboardPasteFrom(n.vnc&&n.vnc.server==="Action Tunnel VNC"?String.fromCharCode(...new TextEncoder().encode(String(o.text).slice(0,60000))):o.text);else if(o.t==="cad")r.sendCtrlAltDel();return true}};
 // share the clipboard (views-clip.js). Action Tunnel VNC takes and gives UTF-8 where VNC says Latin-1
 const own8=!!(n.vnc&&n.vnc.server==="Action Tunnel VNC");
 const share=v.share=clipShare({node:n.id,name:n.name,active:()=>!v.done&&!!v.up,send:t=>{if(!v.rfb||!v.up)return false;drawer.send({t:"clip",text:t});return true}});
 const box=q('[data-v="share"]'),shareSet=on=>{clipShareKeep(on);share.set(on);box.checked=on;if(v.rfb)v.rfb.focus()};
 box.onchange=()=>shareSet(box.checked);drawer.shareGet=()=>share.isOn();drawer.shareSet=shareSet;
 v.cutText=t=>{if(own8)try{t=new TextDecoder("utf-8",{fatal:true}).decode(Uint8Array.from(t,c=>c.charCodeAt(0)))}catch(e){}share.got(t)};
 v.onPasteKey=e=>{share.pasteKey(e,()=>{if(v.rfb){v.rfb.sendKey(0x76,"KeyV",true);v.rfb.sendKey(0x76,"KeyV",false)}})};
 el.addEventListener("keydown",v.onPasteKey,true);
 box.checked=clipShareKept();share.set(box.checked);
 rtcFsDrawer(el,n,drawer,false,null,()=>v.rfb&&v.rfb.focus());v.clipBack=drawer.clipBack;
 vncCard(n);await vncWebConnect(v)}
// one monitor at a time (the built-in server on Windows, atvnc_screens.go): picked over the same
// connection, and only the one shown is captured. -1 is every monitor.
const vncPicks=n=>{const b=n.vnc&&n.vnc.builtin;return!!(b&&b.on&&b.screens)};
function vncScreen(n){let s=null;try{s=localStorage.getItem("at_vncscr_"+n.id)}catch(e){}return s===null||isNaN(+s)?0:+s}
function vncPick(v,i){const s=v.rfb&&v.rfb._sock;if(!s)return;s.sQpush8(0xad);s.sQpush8(i&255);s.flush()}
function vncScreens(v,m){const box=v.el.querySelector(".vncmons");v.mons=m;
 if(!m||!(m.count>1)){box.innerHTML="";return}
 const btn=(i,label,title)=>`<button class="btn sm ghost" type="button" data-scr="${i}" aria-pressed="${i===m.shown}" title="${title}" aria-label="${title}">${label}</button>`;
 box.innerHTML=Array.from({length:m.count},(_,i)=>btn(i,rtcMonIcon(i+1),"Screen "+(i+1))).join("")+btn(-1,"All","Every screen at once")+rtcIdentBtn;
 box.querySelector("[data-ident]").onclick=()=>{rtcIdentify(v.n.id);v.rfb&&v.rfb.focus()};
 box.querySelectorAll("[data-scr]").forEach(b=>b.onclick=()=>{const i=+b.dataset.scr;try{localStorage.setItem("at_vncscr_"+v.n.id,i)}catch(e){}vncPick(v,i);m.shown=i;box.querySelectorAll("[data-scr]").forEach(x=>x.setAttribute("aria-pressed",+x.dataset.scr===i));v.rfb&&v.rfb.focus()})}
// VNC carries no sound: a Windows PC's comes over the remote screen's connection, sound only
function vncSndPref(){try{return Object.assign({vol:100},JSON.parse(localStorage.getItem("at_rtcsnd")||"{}"))}catch(e){return{vol:100}}}
function vncSoundBar(v){const n=v.n,box=v.el.querySelector(".vncsnd");if(n.os!=="windows"||!window.RTCPeerConnection)return;
 const p=vncSndPref();
 box.innerHTML=`<button class="btn sm ghost icon" type="button" data-v="snd">${svg("speaker",16)}</button><input type="range" class="vncvol" min="0" max="100" value="${+p.vol}" aria-label="PC sound volume">`;
 const b=box.querySelector("button"),r=box.querySelector("input"),a=v.aud=new Audio();a.autoplay=true;
 let on=!p.off&&!p.mute;
 const save=o=>{try{localStorage.setItem("at_rtcsnd",JSON.stringify(Object.assign(vncSndPref(),o)))}catch(e){}};
 const draw=()=>{const t=on?"Mute the PC's sound":"Play the PC's sound";b.title=t;b.setAttribute("aria-label",t);b.setAttribute("aria-pressed",on);b.style.opacity=on?"":".45";r.style.visibility=on?"":"hidden"};
 a.volume=r.value/100;
 r.oninput=()=>{a.volume=r.value/100;save({vol:+r.value})};
 b.onclick=()=>{if(on&&v.sndBlocked){v.sndBlocked=false;a.play().catch(()=>{});return}on=!on;save({mute:!on,off:false});draw();if(on)vncSoundStart(v);else vncSoundStop(v)};
 draw();if(on)vncSoundStart(v)}
function vncSoundStop(v){const s=v.snd;v.snd=null;if(!s)return;try{s.pc.close()}catch(e){}
 if(s.id)api("/api/rtc/close","POST",{id:s.id},v.n.id).catch(()=>{});if(v.aud)v.aud.srcObject=null}
async function vncSoundStart(v){vncSoundStop(v);const n=v.n;
 try{const ice=await api("/api/rtc/config",undefined,undefined,n.id).catch(()=>({}));
  if(v.done)return;
  const pc=new RTCPeerConnection({iceServers:ice.iceServers||ice.ice||[]}),s=v.snd={pc,id:""},stale=()=>v.done||v.snd!==s;
  pc.addTransceiver("audio",{direction:"recvonly"});
  pc.ontrack=e=>{if(stale())return;v.aud.srcObject=new MediaStream([e.track]);v.aud.play().catch(()=>{v.sndBlocked=true;toast("Click the speaker button to hear "+n.name,5000)})};
  const gathered=rtcGathered(pc),o=await pc.createOffer();o.sdp=rtcStereo(o.sdp);await pc.setLocalDescription(o);
  await gathered;
  if(stale())return;
  const a=await api("/api/rtc/offer","POST",{sdp:pc.localDescription.sdp,audio:true,soundOnly:true},n.id);
  s.id=a.id;
  if(stale()||!a.soundOnly){api("/api/rtc/close","POST",{id:a.id},n.id).catch(()=>{});if(!stale())toast("Sound needs a newer Action Tunnel on "+n.name,6000);return}
  await pc.setRemoteDescription({type:"answer",sdp:a.sdp})
 }catch(e){if(!v.done)toast("No sound from "+n.name+": "+e.message,6000)}}
// the title bar's figures: the picture's size, pictures a second and how much arrives
function vncStats(v,rfb,el){let bytes=0,frames=0,at=performance.now(),got=0,drawn=!(rfb._display&&rfb._display.flip);
 // the splash card goes when a picture was drawn, not at the server's first few words
 const seen=()=>{if(drawn&&got>1000)scCard("done")};const s=rfb._sock,ws=s&&s._websocket,d=rfb._display;
 if(ws&&ws.addEventListener)ws.addEventListener("message",e=>{const k=e.data.byteLength||e.data.size||0;bytes+=k;got+=k;seen()});
 if(d&&d.flip){const flip=d.flip.bind(d);d.flip=(...a)=>{frames++;const x=flip(...a);drawn=true;seen();return x}}
 clearInterval(v.statT);v.statT=setInterval(()=>{if(v.done||v.rfb!==rfb){clearInterval(v.statT);return}
  const now=performance.now(),sec=(now-at)/1000,mb=bytes*8/sec/1e6,size=d&&d.width?d.width+"×"+d.height+" · ":"";
  el.textContent=size+(d&&d.flip?Math.round(frames/sec)+" fps · ":"")+mb.toFixed(mb<10?1:0)+" Mbit/s";bytes=0;frames=0;at=now},1000)}
// the remote screen's USB picker (views-usb.js), over the VNC viewer
function vncUsb(v,btn){const n=v.n,box=document.createElement("div");v.usb=usbWin(n.id);let t=0;
 box.className="rtcdrop rtcusb vncusb";box.hidden=true;box.setAttribute("role","dialog");box.setAttribute("aria-label","USB devices");document.body.appendChild(box);
 const open=on=>{box.hidden=!on;btn.setAttribute("aria-expanded",on);clearInterval(t);if(!on)return;
  const r=btn.getBoundingClientRect();box.style.top=(r.bottom+4)+"px";box.style.right=dropRight(box,r);box.style.maxHeight=Math.max(200,innerHeight-r.bottom-16)+"px";
  usbPanel(box,n.id,v.usb);t=setInterval(()=>{if(box.hidden||!box.isConnected){clearInterval(t);return}if(!box.querySelector("select:focus"))usbPanel(box,n.id,v.usb)},8000)};
 btn.onclick=e=>{e.stopPropagation();open(box.hidden)};
 const off=e=>{if(!box.hidden&&!box.contains(e.target)&&!btn.contains(e.target)&&!e.target.closest("dialog,#toast"))open(false)};
 const bye=()=>usbWinClose(v.usb);
 document.addEventListener("pointerdown",off,true);addEventListener("beforeunload",bye);
 v.usbEnd=()=>{clearInterval(t);box.remove();document.removeEventListener("pointerdown",off,true);removeEventListener("beforeunload",bye);usbWinClose(v.usb)}}
// typing on a phone or tablet: its keyboard writes into a hidden box, whose changes are sent on
function vncWebKeys(v,box,btn){const reset=()=>{box.value="____";box.setSelectionRange(4,4)},key=k=>{if(v.rfb)v.rfb.sendKey(k,null)};
 btn.onclick=()=>{reset();box.focus()};
 box.onkeydown=e=>{const k={Enter:0xff0d,Tab:0xff09,Escape:0xff1b,ArrowLeft:0xff51,ArrowUp:0xff52,ArrowRight:0xff53,ArrowDown:0xff54,Delete:0xffff}[e.key];if(k){e.preventDefault();key(k)}};
 box.oninput=e=>{if(e.isComposing)return;const t=box.value;let i=0;while(i<4&&t[i]==="_")i++;
  for(let j=i;j<4;j++)key(0xff08);for(const c of t.slice(i)){const p=c.codePointAt(0);key(p===10?0xff0d:p<256?p:0x01000000|p)}reset()};
 box.addEventListener("compositionend",()=>box.oninput({}))}
async function vncWebConnect(v){const gen=++v.gen,n=v.n,scr=v.el.querySelector(".vncscr"),msg=v.el.querySelector(".vncmsg");
 const stale=()=>v.done||gen!==v.gen;
 const say=(html,retry)=>{if(retry)scCard("end");msg.hidden=!html;msg.innerHTML=html+(retry?` <button class="btn sm pri" type="button">Try again</button>`:"");const b=msg.querySelector("button");if(b)b.onclick=()=>{vncCard(n);vncWebConnect(v)}};
 if(v.rfb){const old=v.rfb;v.rfb=null;try{old.disconnect()}catch(e){}}
 clearInterval(v.statT);const stat=v.el.querySelector(".vncstat");stat.textContent="";
 vncScreens(v,null);scr.textContent="";say('<span class="spin"></span> Connecting…');
 const path="/api/vnc/ws?to="+encodeURIComponent(n.id)+(n.vnc&&n.vnc.builtin?"&mode="+vncMode(n):"");
 let RFB;try{RFB=(await import("/assets/novnc.js")).default}catch(e){scCard("end");say("This browser is too old for the built-in viewer: "+esc(e.message));return}
 if(stale())return;
 let up=false,refused="";scCard("go:3:Connecting to "+n.name+"…");
 const rfb=v.rfb=new RFB(scr,(location.protocol==="https:"?"wss://":"ws://")+location.host+path,{shared:true});
 rfb.scaleViewport=true;rfb.background="#000";
 rfb.showDotCursor=true; // a server with no mouse pointer of its own (or an empty one) still shows where you are
 rfb.addEventListener("desktopname",e=>{const t=(e.detail&&e.detail.name)||"";if(!stale()&&t.startsWith("AT-SCREENS:"))try{vncScreens(v,JSON.parse(t.slice(11)))}catch(x){}});
 v.up=false;rfb.addEventListener("clipboard",e=>{if(!stale()&&v.cutText)v.cutText((e.detail&&e.detail.text)||"")});
 rfb.addEventListener("connect",()=>{if(stale())return;up=true;v.up=true;v.share&&v.share.push();say("");scCard("go:4:Waiting for the picture…");vncStats(v,rfb,stat);if(vncPicks(n))vncPick(v,vncScreen(n));rfb.focus()});
 rfb.addEventListener("securityfailure",e=>{refused=(e.detail&&e.detail.reason)||"the password was not accepted"});
 rfb.addEventListener("credentialsrequired",async e=>{const want=(e.detail&&e.detail.types)||["password"];scCard("end");
  const r=await dialog({title:"Sign in to VNC on "+n.name,ok:"Connect",fields:(want.includes("username")?[{key:"username",label:"User name"}]:[]).concat([{key:"password",label:"Password",type:"password"}])});
  if(stale())return;if(!r){vncWebClose();return}rfb.sendCredentials(r)});
 rfb.addEventListener("serververification",()=>rfb.approveServer()); // the tunnel has already proved which device this is
 rfb.addEventListener("disconnect",async()=>{if(stale()||v.idleTimedOut)return;v.up=false;
  let why=refused;if(!why&&!up){try{await api(path)}catch(e){why=e.message}}
  if(stale())return;say(esc(why?"Could not connect: "+why:up?"The connection to "+n.name+" ended.":"Could not connect to "+n.name+"."),true)})}
