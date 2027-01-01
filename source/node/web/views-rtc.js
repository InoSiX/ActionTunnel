"use strict";
// Remote screen over WebRTC (0.6.8): a Windows PC's screen in a window of Action Tunnel,
// with mouse and keyboard, in the Windows app or any modern browser, with nothing to
// install. This page makes the WebRTC offer; the PC's service answers and streams what
// its tray app captures. See rtc.go.

const RTC={};
// "id" or "id/monitor" (0.6.9): one window per screen of the PC
// 0.8.0: always in a window of its own (never inside the app's page); one window per screen:
// asking again for a screen that is open brings its window to the front
ACT.rtcOpen=async a=>{await rtcDcProbe;const [id,m]=String(a).split("/"),n=nodeById(id);if(!n)return;$("#dlg").open&&$("#dlg").close();
 ACT.popOut("screen/"+id+"/"+(m==null||m===""?0:+m))};
// a screen in a pop-out of its own (0.6.9): "#/pop/screen/<device>/<monitor>"
VIEWS.screen=async V=>{await rtcDcProbe;const [id,m,solo]=(POP?POP.arg:S.sub).split("/"),n=nodeById(id);V.innerHTML="";
 if(!POP){ACT.rtcOpen(id+"/"+(+m||0));location.hash="#/remote";return}
 if(rtcInBrowser("screen/"+POP.arg)){WV.postMessage("win:close");return}
 const no=t=>{scCard("end");V.innerHTML=`<p class="empty">${t}</p>`};
 if(!n){no("This device is not in the cluster.");return}
 scNames(n.name);scCard("go:2:Asking "+n.name+" for its screen…");
 let cfg;try{cfg=await api("/api/rtc/config",undefined,undefined,id)}catch(e){no(esc(e.message));return}
 if(!cfg.ok){no(esc(cfg.why||"This PC cannot share its screen."));return}
 if(RTC[id+"/"+(+m||0)]||RTC_TABS[id])return;
 scCard("go:3:Connecting to "+n.name+"…");
 // after 1.0.7: one window holds a tab per screen (and per window of the PC); "solo" is one screen apart
 if(cfg.tabs&&!solo)rtcTabs(n,cfg,+m||0);else rtcWindow(n,cfg,+m||0,true)};

// a phone's screen (0.6.9): the same window; the phone asks its owner first
ACT.phoneScreen=async dev=>{const d=(S.site.devices||[]).find(x=>x.id===dev);if(!d)return;$("#dlg").open&&$("#dlg").close();
 if(!POP){ // 0.8.0: in a window of its own
  const pn=esc(d.name.split(" (")[0]);
  if(!d.online&&!await confirmDo(`<b>The Action Tunnel app must be open on ${pn}.</b><br><span class="small">Android only lets the app share its screen while it is in front. ${pn} was ${d.lastSeen?"last active "+ago(d.lastSeen):"not seen lately"}. Ask whoever has the phone to open Action Tunnel, then try.</span>`,"Try anyway"))return;
  ACT.popOut("phone/"+dev);return}
 if(RTC["p:"+dev+"/x"]){RTC["p:"+dev+"/x"].w.style.zIndex=43;return}
 // 0.7.4: the phone answers only while the Action Tunnel app is open on it
 const pn=esc(d.name.split(" (")[0]);
};
VIEWS.phone=async V=>{await rtcDcProbe;const dev=POP?POP.arg:S.sub,d=(S.site.devices||[]).find(x=>x.id===dev);V.innerHTML="";
 if(POP&&rtcInBrowser("phone/"+dev)){WV.postMessage("win:close");return}
 if(!d){scCard("end");V.innerHTML='<p class="empty">This phone is not in the cluster.</p>';return}if(RTC["p:"+dev+"/x"])return;
 const pn=d.name.split(" (")[0];scNames(pn);scCard("go:2:Getting ready…");
 let cfg={iceServers:[]};try{cfg=await api("/api/rtc/config")}catch(e){}
 try{cfg.phoneH265=(await api("/api/phonertc/caps?dev="+encodeURIComponent(dev))).h265}catch(e){}
 scCard("go:3:Asking "+pn+" to share its screen…");
 rtcWindow({id:"p:"+dev,name:pn},cfg,null,true,dev)};
// after 1.0.7: codecs saved before are dropped once: a stale one (the hardware-decoding pop-out
// could not save a new choice) kept H.265 Smooth from being the default. Choices made now stay.
try{if(!localStorage.getItem("at_rtc265")){const v=JSON.parse(localStorage.getItem("at_rtc")||"{}");if(v.codec){delete v.codec;localStorage.setItem("at_rtc",JSON.stringify(v))}
 localStorage.removeItem("at_rtcphone");localStorage.setItem("at_rtc265","1")}}catch(e){}
// 0.9.3: the picture choices: the video codecs this PC sends (cfg.codecs) that this browser decodes
// after 1.0.4: H.265 in the Windows app. WebView2's WebRTC receiver crashes on an H.265 track, so
// the app takes the frames on a data channel, decodes them with WebCodecs and feeds the <video>
// element a track of its own. Needs the graphics card to decode video (a pop-out's setting).
let RTC_DC265=false;
const rtcDcProbe=(async()=>{try{if(!(window.chrome&&window.chrome.webview)||!window.VideoDecoder||!window.MediaStreamTrackGenerator)return;
 RTC_DC265=!!(await VideoDecoder.isConfigSupported({codec:"hev1.1.6.L153.B0",codedWidth:1920,codedHeight:1080,hardwareAcceleration:"prefer-hardware"})).supported}catch(e){}})();
const RTC_DC265_WHY="needs “Graphics card decodes video” and HEVC Video Extensions";
// a whole picture per call (in order); show(stream) once, kf() asks for a key frame, fail() gives up
function rtcDc265(show,kf,fail){let dec=null,size="",gen=null,wr=null,n=0,need=true,errs=0,asked=0,done=false;
 const ask=()=>{need=true;if(Date.now()-asked>1000){asked=Date.now();kf()}};
 const drop=()=>{try{dec&&dec.close()}catch(e){}dec=null;size=""};
 const bad=()=>{drop();if(++errs>3){done=true;fail()}else ask()};
 const out=f=>{if(done){f.close();return}errs=0;if(!gen){gen=new MediaStreamTrackGenerator({kind:"video"});wr=gen.writable.getWriter();show(new MediaStream([gen]))}
  if(wr.desiredSize>-2){R.frames++;wr.write(f).catch(()=>{})}else f.close()};
 const R={frames:0,feed(a){if(done)return;let key=false;for(let i=0;i+3<a.length;i++){if(a[i]||a[i+1]||a[i+2]!==1)continue;const t=(a[i+3]>>1)&63;key=t===32||(t>=16&&t<=23);if(key||t<16)break;i+=3}
   try{if(key){const s=rtcHevcSize(a);if(s&&(!dec||size!==s.w+"x"+s.h)){drop();dec=new VideoDecoder({output:out,error:bad});
      dec.configure({codec:"hev1.1.6.L153.B0",codedWidth:s.w,codedHeight:s.h,hardwareAcceleration:"prefer-hardware",optimizeForLatency:true});size=s.w+"x"+s.h}
     if(dec)need=false}
    if(!key&&dec&&dec.decodeQueueSize>24)need=true; // the decoder is behind: start again at a key frame
    if(need||!dec){ask();return}
    dec.decode(new EncodedVideoChunk({type:key?"key":"delta",timestamp:n++*16667,data:a}))}catch(e){bad()}},
  close(){done=true;drop();try{wr&&wr.close().catch(()=>{})}catch(e){}try{gen&&gen.stop()}catch(e){}}};
 return R}
// the (?) beside a greyed H.265 choice in the Windows app: what it gains and how to turn it on
async function rtcHevcHelp(turnOnDecode){let has=null;try{has=await wvAsk("hevc")==="1"}catch(e){}
 const hw=localStorage.getItem("at_hwdec")!=="0";
 const r=await dialog({title:"H.265 in the Windows app",cancel:"Close",ok:has===false?"Open Microsoft Store":!hw?"Turn on graphics card decoding":"",
  body:`<p class="small">H.265 (HEVC) gives the same picture with less data than H.264, often with less delay, and the PC or phone being viewed encodes it on its graphics chip.</p>
   <p class="small">To watch it here, this PC needs:</p>
   <ul class="small"><li>Microsoft's <b>HEVC Video Extensions</b>${has===true?" (installed)":has===false?" (not installed). It costs about $1 in the Microsoft Store; the free \"from Device Manufacturer\" edition installs only on some PCs":""}.</li>
   <li><b>Graphics card decodes video</b> turned on${hw?" (on)":" (off)"}.</li>
   <li>A graphics card that can decode H.265.</li></ul>
   ${has===false?'<p class="xs muted">After installing it, restart Action Tunnel.</p>':""}`,
  extra:has===false?'<button class="btn ghost" type="button" id="hevcfree">Free edition</button>':"",
  init:d=>{const b=d.querySelector("#hevcfree");if(b)b.onclick=e=>{e.preventDefault();WV.postMessage("win:hevcstore")}}});
 if(!r)return;if(has===false)WV.postMessage("win:hevcstore:paid");else if(!hw)turnOnDecode()}
const RTC_CN={h264:"H.264",h265:"H.265",av1:"AV1",vp9:"VP9",vp8:"VP8",jpeg:"JPEG pictures"};
// after 1.0.3: a phone's screen: Fast capture (the phone's ScreenDup engine, video from its
// hardware encoder) or the classic JPEG pictures; kept apart from the PC's codec choice
const RTC_PCAP={vs:["h264","smooth"],ve:["h264","eco"],hs:["h265","smooth"],he:["h265","eco"],p:["jpeg",""]};
// H.265 video here: the Windows app decodes it itself (RTC_DC265), a browser over WebRTC
function rtcCanH265(){if(window.chrome&&window.chrome.webview)return RTC_DC265;
 try{return(RTCRtpReceiver.getCapabilities("video")||{codecs:[]}).codecs.some(c=>/h265|hevc/i.test(c.mimeType))}catch(e){return false}}
// the phone picture in use: what was chosen, else H.265 where the phone encodes it and this viewer plays it
// the PC picture in use: what was chosen, else H.265 where the PC encodes it and this viewer plays it
function rtcPcCap(cfg,chosen){return chosen||(((cfg&&cfg.codecs)||[]).includes("h265")&&rtcCanH265()?"hs":"")}
function rtcPhoneCap(enc265){return localStorage.getItem("at_rtcphone")||(enc265===true&&rtcCanH265()?"hs":"vs")}
function rtcPhoneCapOptions(cur,enc265){
 const wv=!!(window.chrome&&window.chrome.webview),h265=rtcCanH265(),why=enc265===false?" (the phone has no H.265 encoder)":wv?` (${RTC_DC265_WHY})`:" (this browser has no H.265 video)",off=!h265||enc265===false;
 if(off&&(cur==="hs"||cur==="he"))cur="vs";
 const o=(v,t,ti,dis)=>`<option value="${v}" title="${esc(ti)}" ${cur===v?"selected":""} ${dis?"disabled":""}>${esc(t)}</option>`;
 return o("vs","Fast capture · H.264 60 fps","The phone's screen goes straight to its hardware video encoder: up to 60 frames a second, a still screen is sharpened, then sends little.")
  +o("ve","Fast capture · H.264 Eco 30","Sends when the screen changes, up to 30 frames a second: less data and battery on the phone.")
  +o("hs","Fast capture · H.265 60 fps"+(off?why:""),"H.265 needs fewer bits for the same picture. Needs a hardware H.265 encoder on the phone (else H.264 is sent) and H.265 video here.",off)
  +o("he","Fast capture · H.265 Eco 30"+(off?why:""),"H.265, sent when the screen changes, up to 30 frames a second.",off)
  +o("p","Classic · Pictures (JPEG)","JPEG pictures, up to 15 a second, only when the screen changes (the way before 1.0.4). Works with every phone app version.")}
const RTC_VC={hs:"h265",he:"h265",vs:"h264",v:"h264",h264:"h264",av1:"av1",vp9:"vp9",vp8:"vp8"},RTC_MIME={h265:/h265/i,h264:/h264/i,av1:/av1/i,vp9:/vp9/i,vp8:/vp8/i};
function rtcVideoCodecs(cfg){let dec=[];try{dec=(RTCRtpReceiver.getCapabilities("video")||{codecs:[]}).codecs.map(c=>c.mimeType.toLowerCase())}catch(e){}
 const has=c=>c==="h265"&&window.chrome&&window.chrome.webview?RTC_DC265:!dec.length?c==="h264":dec.some(m=>RTC_MIME[c].test(m)),pc=(cfg&&cfg.codecs)||["h264"];
 return [["hs","Video (H.265 · Smooth)"],["he","Video (H.265 · Eco)"],["av1","Video (AV1)"],["vp9","Video (VP9)"],["vp8","Video (VP8)"],["vs","Video (H.264 · Smooth)"],["v","Video (H.264 · Eco)"]].filter(x=>has(RTC_VC[x[0]])&&pc.includes(RTC_VC[x[0]]))}
// a codec that can be changed on the connection that is up (the PC says so with liveCodec): between
// H.264 and H.265, while one of them is being sent. The Windows app also needs its H.265 channel.
function rtcLive(cfg,R,c){return !!(cfg&&cfg.liveCodec&&R.up&&(c==="h264"||c==="h265")&&(R.inUse==="h264"||R.inUse==="h265")&&(c!=="h265"||!(window.chrome&&window.chrome.webview)||R.dc))}
// 0.9.4+: video codec dropdown; unavailable codecs stay listed (disabled with reason) plus an inline note
function rtcCodecOptions(cfg,cur){
 // a Raspberry Pi or Linux PC: H.264 only, at one of two rates
 if(cfg&&cfg.videoOnly)return [["v","H.264 · up to 30 fps"],["vs","H.264 · up to 60 fps (Pi 5 or a fast PC)"]].map(o=>`<option value="${o[0]}" ${cur===o[0]?"selected":""}>${o[1]}</option>`).join("");const pc=(cfg&&cfg.codecs)||["h264"],ok=rtcVideoCodecs(cfg).map(x=>x[0]),hasFF=cfg&&cfg.ffmpeg!==false,cwhy=(cfg&&cfg.codecWhy)||{};
 if(cur&&cur!=="p"&&!ok.includes(cur))cur="vs"; // a saved codec this PC or app lacks: H.264 Smooth is what is sent
 const opt=(k,l,t,off)=>`<option value="${k}" ${cur===k?"selected":""} ${off?"disabled":""}${t?` title="${esc(t)}"`:""}>${esc(l)}</option>`;
 const inApp=!!(window.chrome&&window.chrome.webview);
 return opt("",inApp?"Auto (JPEG here)":"Auto (H.264)","Auto: video (H.264) in a browser; pictures (JPEG) in the Windows app, where some graphics drivers stall on video. Pick a video codec to use video in the Windows app.")
  +[["hs","H.265 · Smooth","the graphics card's HEVC encoder, steady at the chosen frame rate even on a still screen, about half the bits of H.264"],["he","H.265 · Eco","sends only when the screen changes, up to 30 fps"],["av1","AV1","needs the fewest bits for the same picture"],["vp9","VP9","fewer bits than H.264 for the same picture"],["vp8","VP8","works almost everywhere"],["vs","H.264 · Smooth","steady at the chosen frame rate (60 unless you pick one), even on a still screen"],["v","H.264 · Eco","sends only when the screen changes, up to 30 fps"]].map(([k,l,why])=>{const c=RTC_VC[k],name="Video ("+l+")";
   if(ok.includes(k))return opt(k,name,name+": "+why+".");
   if(!pc.includes(c)){
    const reason=cwhy[c]||"";
    if(c==="h265")return opt(k,`${name} — not on this PC`,`${name}: ${reason||"this PC's graphics card has no H.265 encoder"}.`,true); // after 1.0.3: the GPU's own encoder, not ffmpeg
    const short=hasFF&&reason?"encoder unavailable":"needs ffmpeg on PC";
    const t=hasFF&&reason?`${name}: ffmpeg is installed on this PC, but ${l} failed its check (${reason}).`:`${name}: this PC can't send it yet. It needs ffmpeg there (Deployment › Programs, or the player's Install ffmpeg); right after ffmpeg is installed the PC takes a few seconds to check it, so open the screen again.`;
    return opt(k,`${name} — ${short}`,t,true)}
   return opt(k,`${name} — unsupported here`,c==="h265"&&RTC_FF?`${name}: ${RTC_FF_H265}`:c==="h265"&&inApp?(localStorage.getItem("at_hwdec")!=="0"?`${name}: this PC can't play H.265. It needs HEVC Video Extensions and a graphics card that decodes H.265.`:`${name}: ${RTC_DC265_WHY} (the gear menu turns decoding on).`):`${name}: this app or browser can't show it.`,true)}).join("")
  +opt("p","Pictures (JPEG)","Pictures (JPEG): work everywhere, need more bits.")}
// Firefox has no H.265 in WebRTC (or WebCodecs), whatever codec add-on the computer has
const RTC_FF=/Firefox\//.test(navigator.userAgent);
const RTC_FF_H265="Firefox cannot receive H.265 in a remote screen, even with HEVC Video Extensions installed (that add-on is for video files). Use the Windows app, Chrome or Edge for H.265, or stay on H.264 Smooth here.";
// how the picture fills the window; scaled here, nothing changes on the other end
const RTC_FITS=[["","Original size (shrinks only)"],["fit","Fit the window"],["stretch","Stretch to fill"],["fill","Zoom to fill (crops the edges)"]];
const rtcFitGet=()=>{const v=localStorage.getItem("at_rtcfit")||"";return RTC_FITS.some(x=>x[0]===v)?v:""};
const rtcFitOptions=()=>RTC_FITS.map(([k,l])=>`<option value="${k}" ${rtcFitGet()===k?"selected":""}>${esc(l)}</option>`).join("");
// the element takes the picture's exact shown size, so pointer positions stay 0…1 of the picture
function rtcFitApply(box,el,pw,ph,fit){const mode=fit!=null?fit:rtcFitGet(),st=el.style,bw=box.clientWidth,bh=box.clientHeight;
 if(!mode||!pw||!ph||!bw||!bh){st.width=st.height=st.flex=st.objectFit="";st.maxWidth=st.maxHeight="100%";return}
 const k=(mode==="fill"?Math.max:Math.min)(bw/pw,bh/ph),w=mode==="stretch"?bw:pw*k,h=mode==="stretch"?bh:ph*k;
 st.maxWidth=st.maxHeight="none";st.flex="none";st.objectFit="fill";st.width=Math.round(w)+"px";st.height=Math.round(h)+"px"}
// full screen: small tabs at the edges (draggable along any of the 4 edges, remembered between visits)
// open drawers to leave full screen, size the picture, unplug USB devices, or switch computers.
// also the VNC viewer's drawers (views-vnc.js): no picture size there, Ctrl+Alt+Del instead
const RTC_FS_EDGES=["top","bottom","left","right"];
function rtcFsPosLoad(key,def){try{const p=JSON.parse(localStorage.getItem(key)||"");if(p&&RTC_FS_EDGES.includes(p.edge)&&typeof p.pos==="number"&&isFinite(p.pos))return{edge:p.edge,pos:Math.max(0.04,Math.min(0.96,p.pos))}}catch(e){}return def}
function rtcFsPosSave(key,p){try{localStorage.setItem(key,JSON.stringify({edge:p.edge,pos:Math.round(p.pos*1000)/1000}))}catch(e){}}
function rtcFsApplyPos(el,p){
 el.dataset.edge=p.edge;
 const s=el.style;s.left=s.right=s.top=s.bottom=s.transform="";
 const pct=(Math.max(0.04,Math.min(0.96,p.pos))*100).toFixed(2)+"%";
 if(p.edge==="top"){s.top="0";s.left=pct;s.transform="translateX(-50%)"}
 else if(p.edge==="bottom"){s.bottom="0";s.left=pct;s.transform="translateX(-50%)"}
 else if(p.edge==="left"){s.left="0";s.top=pct;s.transform="translateY(-50%)"}
 else{s.right="0";s.top=pct;s.transform="translateY(-50%)"}}
// lets a fullscreen pull-out tab be dragged along the window edges; click still toggles the drawer
function rtcFsBindDrag(el,tab,w,key,def,onClose){
 let pos=rtcFsPosLoad(key,def);rtcFsApplyPos(el,pos);
 let down=null,dragged=false,suppress=false;
 tab.addEventListener("pointerdown",e=>{if(e.button!==0)return;down={id:e.pointerId,sx:e.clientX,sy:e.clientY};dragged=false;try{tab.setPointerCapture(e.pointerId)}catch(_){}});
 tab.addEventListener("pointermove",e=>{if(!down||e.pointerId!==down.id)return;
  if(!dragged){if(Math.hypot(e.clientX-down.sx,e.clientY-down.sy)<6)return;dragged=true;el.classList.add("dragging");onClose&&onClose()}
  const r=w.getBoundingClientRect(),x=e.clientX,y=e.clientY;
  const dists=[["top",Math.abs(y-r.top)],["bottom",Math.abs(r.bottom-y)],["left",Math.abs(x-r.left)],["right",Math.abs(r.right-x)]];
  dists.sort((a,b)=>a[1]-b[1]);
  const edge=dists[0][0];
  const raw=(edge==="top"||edge==="bottom")?(x-r.left)/Math.max(1,r.width):(y-r.top)/Math.max(1,r.height);
  pos={edge,pos:Math.max(0.04,Math.min(0.96,raw))};
  rtcFsApplyPos(el,pos)});
 const end=e=>{if(!down||e.pointerId!==down.id)return;down=null;try{tab.releasePointerCapture(e.pointerId)}catch(_){}
  if(dragged){dragged=false;el.classList.remove("dragging");rtcFsPosSave(key,pos);suppress=true;setTimeout(()=>{suppress=false},0)}};
 tab.addEventListener("pointerup",end);tab.addEventListener("pointercancel",end);
 return{wasDragged:()=>suppress,refresh:()=>{pos=rtcFsPosLoad(key,def);rtcFsApplyPos(el,pos)}}}
// full screen has no title bar: a movable button that closes the whole window (a pop-out), or the
// remote screen when it is a window inside the page
function rtcFsClose(w){
 const el=document.createElement("div");el.className="rtcfs rtcfs-x";
 el.innerHTML=`<button type="button" class="rtcfstab rtcfstab-x" aria-label="Close window (drag to reposition)" title="Close window (drag to move along edges)">${svg("x",16)}</button>`;
 const b=el.firstElementChild,drag=rtcFsBindDrag(el,b,w,"at_fspos_close",{edge:"top",pos:0.68});
 b.onclick=()=>{if(drag.wasDragged())return;
  if(POP){if(WV)WV.postMessage("win:close");else window.close();return}
  const own=w.querySelector("[data-rw=close],[data-v=close]");if(own)own.click()};
 el.addEventListener("pointerdown",e=>e.stopPropagation());
 document.addEventListener("fullscreenchange",drag.refresh);
 w.appendChild(el)}
function rtcFsDrawer(w,n,R,phone,onFit,focus){
 const el=document.createElement("div");el.className="rtcfs";
 el.innerHTML=`<div class="rtcfsd" hidden role="dialog" aria-label="Full screen controls"><button type="button" class="btn sm pri" data-fs="exit">Exit full screen</button>
  <div data-fs="screens" hidden><div class="rtcfsmons" role="group" aria-label="Screen"></div><p class="xs muted rtcfskey"></p></div>
  ${phone?"":`<label class="chk small" data-fs="sharel" title="${CLIPSH_TIP}"><input type="checkbox" data-fs="share"> Share clipboard</label>`}
  <button type="button" class="btn sm" data-fs="clip">${svg("clipboard",14)} Universal clipboard</button>
  ${onFit?`<label class="f">Picture size<select data-fs="fit">${rtcFitOptions()}</select></label>`:`<button type="button" class="btn sm" data-fs="cad">Ctrl+Alt+Del</button>`}
  ${phone?"":`<div><b class="small">USB devices in use here</b><div data-fs="usb"></div></div>
  <button type="button" class="btn sm" data-fs="add" aria-expanded="false">${svg("usb",14)} Connect a device</button><div data-fs="pick" class="rtcusb" hidden></div>`}</div>
  <button type="button" class="rtcfstab" aria-label="Full screen controls (drag to reposition)" title="Full screen controls (drag to move along edges)" aria-expanded="false"><svg class="rtcfschev" width="24" height="16" viewBox="0 0 16 10" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 2.5l5 5 5-5"/></svg></button>`;
 const d=el.querySelector(".rtcfsd"),tab=el.querySelector(".rtcfstab"),box=el.querySelector("[data-fs=usb]"),sel=el.querySelector("[data-fs=fit]");let t=0;
 // the same screen buttons as the title bar (out of sight in full screen), and the key that steps through them
 const screens=()=>{const sec=el.querySelector("[data-fs=screens]"),to=sec.firstElementChild,from=R.scr?[...R.scr.querySelectorAll(R.monSel||".mons button")]:[];sec.hidden=from.length<2;
  to.replaceChildren(...from.map(b=>{const c=b.cloneNode(true);c.onclick=()=>{open(false);b.click()};return c}));
  sec.lastElementChild.textContent=rtcKeyHint(!onFit||!!RTC_TABS[n.id])};
 const draw=async()=>{if(!box)return;let r;try{r=await api("/api/usb",undefined,undefined,n.id)}catch(e){box.innerHTML=`<p class="xs crit">${esc(e.message)}</p>`;return}
  const l=(r.sessions||[]).filter(s=>s.role!=="export");
  // controllers arriving as virtual ones have no session here (usbip_vpad.go)
  const pads=(r.pads||[]).map(p=>`<div class="row nowrap" style="gap:8px;padding:4px 0"><span>🎮</span><span class="col grow" style="min-width:0;gap:0"><span class="small ell">${esc(p.label)}</span><span class="xs muted ell">virtual controller</span></span></div>`).join("");
  box.innerHTML=l.length||pads?pads+l.map(s=>`<div class="row nowrap" style="gap:8px;padding:4px 0"><span>${USB_ICON[s.category]||"🔌"}</span><span class="col grow" style="min-width:0;gap:0"><span class="small ell">${esc(s.name||s.busid)}</span><span class="xs muted ell">from ${esc(s.peerName||"a browser")}</span></span><button type="button" class="btn sm ghost crit" data-id="${esc(s.id)}">Disconnect</button></div>`).join(""):'<p class="xs muted">None.</p>';
  box.querySelectorAll("[data-id]").forEach(b=>b.onclick=async()=>{b.disabled=true;const s=l.find(x=>x.id===b.dataset.id);
   try{await api("/api/usb/share?id="+encodeURIComponent(s.id),"DELETE",undefined,n.id)}catch(e){toast(e.message,6000);b.disabled=false;return}
   if(R.usb)R.usb.mine=R.usb.mine.filter(x=>!(x.node===s.peer&&x.busid===s.busid));
   draw();setTimeout(draw,2500)})};
 const add=el.querySelector("[data-fs=add]"),pick=el.querySelector("[data-fs=pick]");let pt=0;
 // the same picker as the title bar's USB button, inside the drawer
 const picking=on=>{if(!add)return;pick.hidden=!on;add.setAttribute("aria-expanded",on);el.classList.toggle("picking",on);clearInterval(pt);
  if(on){usbPanel(pick,n.id,R.usb);pt=setInterval(()=>{if(!pick.isConnected){clearInterval(pt);return}if(!pick.querySelector("select:focus"))usbPanel(pick,n.id,R.usb)},8000)}};
 if(add)add.onclick=()=>picking(pick.hidden);
 const open=on=>{if(!on)picking(false);d.hidden=!on;el.classList.toggle("open",on);tab.setAttribute("aria-expanded",on);clearInterval(t);
  if(on){const sh=el.querySelector("[data-fs=share]");if(sh&&R.shareGet)sh.checked=R.shareGet();screens();if(sel)sel.value=R.fitGet?R.fitGet():rtcFitGet();if(box){box.innerHTML='<p class="xs muted"><span class="spin"></span> Looking…</p>';draw();t=setInterval(()=>{el.isConnected?draw():clearInterval(t)},5000)}}else focus()};
 const dragCtl=rtcFsBindDrag(el,tab,w,"at_fspos_ctl",{edge:"top",pos:0.5},()=>{if(!d.hidden)open(false)});
 tab.onclick=()=>{if(dragCtl.wasDragged())return;open(d.hidden)};if(sel)sel.onchange=()=>onFit(sel.value);
 const sh=el.querySelector("[data-fs=share]");if(sh)sh.onchange=()=>{if(R.shareSet)R.shareSet(sh.checked)};
 const cad=el.querySelector("[data-fs=cad]");if(cad)cad.onclick=()=>{open(false);R.send({t:"cad"})};
 // this device's own clipboard window: only what is inside the full screen element shows, so it
 // moves in here, and back to the page on leaving full screen or closing the remote screen
 // copies made in it go to the clipboard of the PC being viewed (views-clip.js)
 if(!phone)w.atClip=t=>R.send({t:"clip",text:String(t).slice(0,60000)});
 const clipBack=()=>{const c=w.querySelector("#clipwin");if(!c)return;if(POP)c.querySelector("[data-aw=close]").click();else document.body.appendChild(c)}; // a pop-out shows no windows of its own
 el.querySelector("[data-fs=clip]").onclick=()=>{open(false);let c=document.getElementById("clipwin");if(!c){ACT.clipOpen();c=document.getElementById("clipwin")}
  if(!c)return;w.appendChild(c);c.style.zIndex=44;c.style.left=Math.max(8,(innerWidth-c.offsetWidth)/2)+"px";c.style.top="40px";c.style.height=Math.min(620,innerHeight-52)+"px";R.active=false};
 el.querySelector("[data-fs=exit]").onclick=()=>{open(false);if(document.fullscreenElement)document.exitFullscreen().catch(()=>{})};
 el.addEventListener("pointerdown",e=>e.stopPropagation());
 w.addEventListener("pointerdown",e=>{if(!d.hidden&&!el.contains(e.target))open(false)},true);
 document.addEventListener("fullscreenchange",()=>{dragCtl.refresh();if(document.fullscreenElement!==w){clipBack();if(!d.hidden)open(false)}});
 R.clipBack=clipBack;
 w.appendChild(el);
 rtcFsClose(w);
 // second draggable pull-out: device selector listing all available machines (like the titlebar picker)
 if(!phone){
  const devEl=document.createElement("div");devEl.className="rtcfs rtcfs-dev";
  devEl.innerHTML=`<div class="rtcfsd" hidden role="dialog" aria-label="Switch device"><b class="small">Devices</b><div class="rtcfsdevs" role="menu"></div></div>
   <button type="button" class="rtcfstab rtcfstab-dev" aria-label="Switch device (drag to reposition)" title="Switch device (drag to move along edges)" aria-expanded="false">${svg("pc",15)}<svg class="rtcfschev" width="14" height="10" viewBox="0 0 16 10" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 2.5l5 5 5-5"/></svg></button>`;
  const dd=devEl.querySelector(".rtcfsd"),dtab=devEl.querySelector(".rtcfstab"),dlist=devEl.querySelector(".rtcfsdevs");
  const devNodes=()=>((S.site||{}).nodes||[]).filter(x=>(R.onPickPc?canRemote(x):hasRtc(x)&&canRemote(x))&&can("remote.desktop",x.id)).sort((a,b)=>b.online-a.online||a.name.localeCompare(b.name));
  const drawDevs=()=>{const list=devNodes();
   dlist.innerHTML=list.length?list.map(x=>`<button type="button" class="btn sm rtcfsdev${x.id===n.id?" pri":""}" role="menuitemradio" aria-checked="${x.id===n.id}" data-dev="${esc(x.id)}" ${x.online||x.id===n.id?"":"disabled"}><span class="dot ${x.online?"on":""}"></span><span class="ell grow" style="text-align:left">${esc(x.name)}</span>${x.online?"":`<span class="xs muted">offline</span>`}</button>`).join(""):'<p class="xs muted">No available devices.</p>';
   dlist.querySelectorAll("[data-dev]").forEach(b=>b.onclick=()=>{const id=b.dataset.dev;devOpen(false);if(id===n.id)return;const target=nodeById(id);if(!target)return;
    if(R.onPickPc)R.onPickPc(target);else if(typeof popPcGo==="function"&&POP&&(POP.kind==="screen"||POP.kind==="shortcut"))popPcGo(id);else ACT.rtcOpen(id+"/0")})};
  const devOpen=on=>{dd.hidden=!on;devEl.classList.toggle("open",on);dtab.setAttribute("aria-expanded",on);if(on){if(!d.hidden)open(false);drawDevs()}else focus()};
  const dragDev=rtcFsBindDrag(devEl,dtab,w,"at_fspos_dev",{edge:"top",pos:0.32},()=>{if(!dd.hidden)devOpen(false)});
  dtab.onclick=()=>{if(dragDev.wasDragged())return;devOpen(dd.hidden)};
  devEl.addEventListener("pointerdown",e=>e.stopPropagation());
  w.addEventListener("pointerdown",e=>{if(!dd.hidden&&!devEl.contains(e.target))devOpen(false)},true);
  document.addEventListener("fullscreenchange",()=>{dragDev.refresh();if(document.fullscreenElement!==w&&!dd.hidden)devOpen(false)});
  w.appendChild(devEl)}}
function rtcCodecNote(cfg){const pc=(cfg&&cfg.codecs)||["h264"],ok=rtcVideoCodecs(cfg).map(x=>x[0]),hasFF=cfg&&cfg.ffmpeg!==false,cwhy=(cfg&&cfg.codecWhy)||{};
 const noFF=[],noEnc=[],noApp=[];
 [["hs","H.265"],["av1","AV1"],["vp9","VP9"],["vp8","VP8"],["vs","H.264"]].forEach(([k,l])=>{if(ok.includes(k))return;
  const c=RTC_VC[k];
  if(!pc.includes(c)){if(c==="h265")return;if(hasFF&&cwhy[c])noEnc.push(`${l} (${cwhy[c]})`);else noFF.push(l)}
  else noApp.push(l)});
 const parts=[];
 if(noFF.length)parts.push(`${noFF.join(", ")} unavailable: this PC needs ffmpeg (Deployment › Programs, or the player's Install ffmpeg); after installing, wait a few seconds and reopen the screen.`);
 if(noEnc.length)parts.push(`ffmpeg is installed, but ${noEnc.join("; ")}.`);
 if(RTC_FF&&noApp.includes("H.265")){noApp.splice(noApp.indexOf("H.265"),1);parts.push(RTC_FF_H265)}
 if(noApp.length)parts.push(`${noApp.join(", ")} unavailable: this app or browser can't show it.`);
 return parts.join(" ")}
// a screen's button: a monitor with its number inside (title bar and Remote Desktop page)
const rtcIdentIcon=`<svg class="monic" width="22" height="20" viewBox="0 0 22 20" aria-hidden="true"><path d="M2 1.5h18v13H2zM7.5 18.5h7M11 14.5v4" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" stroke-dasharray="3 2"/><text x="11" y="11.6" text-anchor="middle" font-size="10" font-weight="700" fill="currentColor">?</text></svg>`;
const RTC_IDENT="Identify screens: each shows its number on the PC for a few seconds";
const rtcIdentBtn=`<button class="btn sm ghost" type="button" data-ident title="${RTC_IDENT}" aria-label="Identify screens">${rtcIdentIcon}</button>`;
const rtcIdentify=async node=>{try{await api("/api/rtc/identify","POST",{},node)}catch(e){toast(e.message,6000)}};
ACT.rtcIdentify=rtcIdentify;
const rtcMonIcon=i=>`<svg class="monic" width="22" height="20" viewBox="0 0 22 20" aria-hidden="true"><path d="M2 1.5h18v13H2zM7.5 18.5h7M11 14.5v4" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/><text x="11" y="11.6" text-anchor="middle" font-size="10" font-weight="700" fill="currentColor">${+i}</text></svg>`;
const rtcAllIcon=`<svg class="monic" width="24" height="20" viewBox="0 0 24 20" aria-hidden="true"><path d="M1.5 3.5h14v10h-14z" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" opacity=".55"/><path d="M8.5 6.5h14v10h-14zM13 19h5M15.5 16.5V19" fill="var(--surface)" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/><path d="M11.5 10h8M11.5 13h8M15.5 10v3" stroke="currentColor" stroke-width="1.2" opacity=".75"/></svg>`;
// Sleep and Shut down in the title bar: held for a second, no other question
function rtcHold(b,fire){let t=0;const stop=()=>{clearTimeout(t);t=0;b.classList.remove("holding")};
 b.addEventListener("pointerdown",e=>{if(e.button||t)return;b.classList.add("holding");t=setTimeout(()=>{stop();fire().catch(x=>toast(x.message,8000))},1000)});
 ["pointerup","pointerleave","pointercancel"].forEach(x=>b.addEventListener(x,stop))}
// several windows on one PC (a screen each) play its sound once: whoever holds the lock plays it;
// closing that window hands it on, and "take" moves it here. Returns the way to let go.
function rtcSoundOwner(name,set){if(!navigator.locks){set(true);return{take(){},end(){}}}
 let done=false,free=null,wait=null;
 const get=steal=>{const o=steal?{steal:true}:{signal:(wait=new AbortController()).signal};
  navigator.locks.request(name,o,()=>new Promise(res=>{if(done){res();return}free=res;set(true)})).catch(()=>{if(done)return;if(free){free=null;set(false);get(false)}})};
 get(false);
 return{take(){if(done||free)return;wait&&wait.abort();get(true)},end(){done=true;wait&&wait.abort();free&&free()}}}
// enough of the network addresses to start with: waiting for every server to answer or time out
// cost up to 4 seconds on each connect
function rtcGathered(pc){return new Promise(res=>{let quiet=0;const go=()=>{clearTimeout(quiet);clearTimeout(cap);pc.removeEventListener("icecandidate",on);res()},cap=setTimeout(go,3000);
 const on=e=>{if(!e.candidate)return go();clearTimeout(quiet);quiet=setTimeout(go,/ typ host/.test(e.candidate.candidate)?1500:400)};
 pc.addEventListener("icecandidate",on);if(pc.iceGatheringState==="complete")go()})}
// 1.0.2: ask for stereo Opus on the audio line (adds stereo=1 to its fmtp)
function rtcStereo(sdp){const m=sdp.match(/a=rtpmap:(\d+) opus\/48000\/2/i);if(!m)return sdp;
 return sdp.replace(new RegExp("a=fmtp:"+m[1]+" ([^\\r\\n]*)"),(x,p)=>/stereo=1/.test(p)?x:`a=fmtp:${m[1]} ${p};stereo=1;sprop-stereo=1`)}
// after 1.0.7: the tabs of a screen window. Each keeps a connection of its own, so changing is
// near instant; the PC holds the hidden ones (captures and sends nothing for them).
const RTC_TABS={};
// the keyboard shortcut to the next screen (this window has the focus); "" turns it off
// Seen in the Windows app: after a screen change an arrow arrives marked "Ctrl and Alt not held"
// while they still are. So the modifiers that went down and have not come up are noted here too.
const RTC_MODS=new Set();
for(const t of ["keydown","keyup"])addEventListener(t,e=>{if(/^(Control|Alt|Shift|Meta)/.test(e.code||""))RTC_MODS[t==="keydown"?"add":"delete"](e.code)},true);
addEventListener("blur",()=>RTC_MODS.clear());
// Full screen takes Ctrl, Alt and the Windows key for the PC (Keyboard Lock). One lock for the whole
// page, kept while the screens change: taking it again under held keys makes Chromium forget them.
// It is only taken with those keys up, and given back when the window loses the focus: a key that went
// down before the lock and comes up during it stays down for Windows, in every other app too.
let RTC_LOCK=false;
const rtcLock=e=>{const k=navigator.keyboard;if(!k||!k.lock)return;
 const want=!!(document.fullscreenElement&&document.fullscreenElement.classList.contains("rtcw"))&&document.hasFocus()&&(!e||e.type!=="blur");
 if(want===RTC_LOCK)return;
 if(want&&(!e||typeof e.ctrlKey!=="boolean"||e.ctrlKey||e.altKey||e.metaKey||["Control","Alt","Meta"].some(rtcHeld)))return; // the next key or mouse event says when they are up
 RTC_LOCK=want;try{if(want)k.lock().catch(()=>{RTC_LOCK=false});else k.unlock()}catch(_){RTC_LOCK=false}};
for(const t of ["keyup","pointermove","pointerdown"])addEventListener(t,rtcLock,true);
addEventListener("blur",rtcLock);document.addEventListener("fullscreenchange",rtcLock);
// Each screen change in full screen puts one more screen on the browser's list, and leaving full screen
// only goes back one: to a screen that is hidden now, with the window still full screen. So go on.
document.addEventListener("fullscreenchange",()=>{const f=document.fullscreenElement;if(f&&f.classList.contains("rtchide"))document.exitFullscreen().catch(()=>{})});
const rtcHeld=k=>[...RTC_MODS].some(c=>c.startsWith(k));
const rtcCombo=e=>[(e.ctrlKey||rtcHeld("Control"))&&"Ctrl",(e.altKey||rtcHeld("Alt"))&&"Alt",(e.shiftKey||rtcHeld("Shift"))&&"Shift",(e.metaKey||rtcHeld("Meta"))&&"Win",e.code].filter(Boolean).join("+");
const rtcNextKey=()=>{let v=null;try{v=localStorage.getItem("at_rtcnext")}catch(e){}return v==null?"Ctrl+Alt+ArrowRight":v};
const rtcPrevKey=()=>{let v=null;try{v=localStorage.getItem("at_rtcprev")}catch(e){}return v==null?"Ctrl+Alt+ArrowLeft":v};
const rtcKeyName=v=>v?v.replace(/Arrow|Key(?=.$)|Digit/,""):"Off";
// "Ctrl+Alt+Right switches to the next screen, Ctrl+Alt+Left to the previous", for the full screen roll-up tabs
const rtcKeyHint=works=>{if(!works)return "";const n=rtcNextKey(),p=rtcPrevKey(),parts=[];
 if(n)parts.push(`${rtcKeyName(n)} next`);if(p)parts.push(`${rtcKeyName(p)} previous`);
 return parts.length?`Keyboard: ${parts.join(", ")} screen.`:"Screen shortcuts are off (turn them on in the gear menu)."};
function rtcTabs(n,cfg,first,sc){let kept={};try{kept=JSON.parse(sessionStorage.getItem("at_rtctabs")||"{}")}catch(e){}
 const T=RTC_TABS[n.id]={map:{},wins:kept.wins||[],mons:cfg.monitors||1,cur:kept.cur!=null?kept.cur:String(first),warmed:false};
 const keep=()=>{try{sessionStorage.setItem("at_rtctabs",JSON.stringify({cur:T.cur,wins:T.wins}))}catch(e){}};
 const winOf=k=>k[0]==="w"?T.wins.find(x=>"w"+x.win===k):null;
 const open=k=>{const t=winOf(k);T.map[k]=rtcWindow(n,cfg,t?0:+k,true,null,T,{win:t?t.win:0,title:t?t.title:"",held:k!==T.cur},sc);return T.map[k]};
 T.to=k=>{const was=T.map[T.cur];if(k===T.cur&&was&&!was.dead)return;const full=was&&document.fullscreenElement===was.w;
  if(was)was.hold(true);T.cur=k;
  // a tab whose sharing ended connects again (it used to show the dead connection for good)
  if(T.map[k]&&T.map[k].dead){T.map[k].shut();delete T.map[k]}
  const now=T.map[k]||open(k);now.hold(false);if(full&&now.w.requestFullscreen)now.w.requestFullscreen().catch(()=>{});keep();T.draw()};
 T.shut=k=>{T.wins=T.wins.filter(x=>"w"+x.win!==k);if(T.cur===k)T.to("0");const R=T.map[k];delete T.map[k];if(R)R.shut();keep();T.draw()};
 T.draw=()=>Object.entries(T.map).forEach(([mine,R])=>{const box=R.scr;if(!box)return;
  const b=(k,label,title,extra)=>`<button class="btn sm ghost" type="button" data-tab="${k}" aria-pressed="${k===T.cur}" title="${esc(title)}" aria-label="${esc(title)}" ${extra||""}>${label}</button>`;
  box.innerHTML=`<span></span><span class="mons">`+(T.mons>1||T.wins.length?Array.from({length:T.mons},(_,i)=>b(String(i),rtcMonIcon(i+1),"Screen "+(i+1))).join(""):"")
   +(T.mons>1?b("-1","All","Every screen at once")+rtcIdentBtn:"")
   +`</span><span class="extras">`+T.wins.map(x=>b("w"+x.win,`<span class="ell" style="max-width:110px">${esc(x.title)}</span><span data-shut="w${x.win}" title="Close this tab">×</span>`,x.title,'style="gap:4px"')).join("")
   +`<button class="btn sm ghost" type="button" data-tabadd title="Add a tab with one of the PC's windows" aria-label="Add a window">+</button>`
   +(T.mons>1&&/^\d/.test(T.cur)?`<button class="btn sm ghost icon" type="button" data-apart title="Open this screen in a window of its own as well" aria-label="Open in its own window">${svg("popout",16)}</button>`:"")+`</span>`;
  const ident=box.querySelector("[data-ident]");if(ident)ident.onclick=()=>rtcIdentify(n.id);
  box.querySelectorAll("[data-tab]").forEach(x=>x.onclick=e=>{const shut=e.target.closest("[data-shut]");if(shut){T.shut(shut.dataset.shut);return}T.to(x.dataset.tab)});
  const add=box.querySelector("[data-tabadd]");if(add)add.onclick=()=>{T.asking=true;if(!R.send({t:"sources"})){T.asking=false;toast("The screen is still connecting")}};
  const apart=box.querySelector("[data-apart]");if(apart)apart.onclick=()=>ACT.popOut("screen/"+n.id+"/"+T.cur+"/solo")});
 T.pick=async src=>{if(!T.asking)return;T.asking=false;const list=(src.windows||[]).filter(x=>!T.wins.some(t=>t.win===x.h));
  if(!list.length){toast("No other window is open on "+n.name);return}
  if(document.fullscreenElement)document.exitFullscreen().catch(()=>{});
  const k=await dialog({title:"Add a window of "+n.name,ok:"Open",fields:[{key:"w",label:"Window",type:"select",options:list.map(x=>[String(x.h),(x.app?x.app+" · ":"")+x.title.slice(0,80)+(x.min?" (minimized)":"")])}]});
  if(!k)return;const x=list.find(y=>String(y.h)===k.w);if(!x)return;T.wins.push({win:x.h,title:x.title.slice(0,60)});T.to("w"+x.h)};
 // the other screens connect in the background once the first picture's path is up (four at most)
 // the PC's first word of how many screens it has can leave before the path is up: ask again
 T.up=()=>setTimeout(async()=>{if(T.mons<2)try{const c=await api("/api/rtc/config",undefined,undefined,n.id);if(c.monitors>1){T.mons=c.monitors;T.draw()}}catch(e){}T.warm()},1200);
 T.warm=()=>{if(T.warmed||T.mons<2)return;T.warmed=true;let i=0;for(let m=0;m<Math.min(T.mons,4);m++){const k=String(m);setTimeout(()=>{if(!T.map[k]&&k!==T.cur){open(k);T.draw()}},300*i++)}};
 if(T.cur[0]==="w"&&!winOf(T.cur))T.cur=String(first);
 open(T.cur);T.draw();return T.map[T.cur]}
// a drop-down's right edge lines up with its button's, unless that would push it off the left edge
// of a narrow window; it must be showing, so its width can be read
function dropRight(el,r){return Math.max(8,Math.min(innerWidth-r.right,document.documentElement.clientWidth-el.offsetWidth-8))+"px"}
function rtcWindow(n,cfg,fixed,pop,phone,tabs,tab,sc){let st={};try{st=JSON.parse(localStorage.getItem("at_rtc")||"{}")}catch(e){}
 // opened from a shortcut (views-shortcuts.js): its settings, in this window
 if(sc)Object.assign(st,{q:sc.q,fps:sc.fps,codec:sc.codec,direct:sc.direct});
 // an H.265 shortcut on a computer that can't play it opens as H.264, and stays H.265 when saved
 let kept265="";if(sc&&RTC_VC[sc.codec]==="h265"&&!rtcCanH265()){kept265=sc.codec;st.codec="vs"}let winFit=sc?sc.fit:null;const fitGet=()=>winFit!=null?winFit:rtcFitGet();
 // a window's tab is H.264 or H.265 (the other encoders take whole screens)
 // All screens went over to H.265 for its width (this session only, the saved choice stays)
 const all265=()=>{try{return sessionStorage.getItem("at_all265:"+n.id)==="1"}catch(e){return false}};
 const chosen=()=>cfg.videoOnly?(localStorage.getItem("at_rtcpi")==="vs"?"vs":"v"):+q.mon===-1&&all265()?"hs":tab&&tab.win&&/^(av1|vp)/.test(st.codec||"")?"vs":st.codec;
 const q=Object.assign({q:"m",mon:0},st),Q={l:{fps:10,width:1280,quality:45},m:{fps:24,width:1600,quality:60},h:{fps:30,width:2560,quality:75}};
 if(fixed!=null)q.mon=fixed;const rkey=n.id+"/"+(tab&&tab.win?"w"+tab.win:fixed==null?"x":fixed);
 const w=document.createElement("div");w.className="awin rtcw"+(pop?" popfill":"");w.setAttribute("role","dialog");w.setAttribute("aria-label","Screen of "+n.name);
 Object.assign(w.style,{left:Math.max(8,innerWidth/2-620)+"px",top:"56px",width:Math.min(1240,innerWidth-16)+"px",height:Math.min(820,innerHeight-70)+"px",zIndex:43});
 w.innerHTML=`<header class="awh"><span class="awt">${svg(phone?"phone":"pc",16)}<b>${tab&&tab.win?esc(tab.title):fixed!=null?"Screen "+(fixed+1):"Screen"} · ${esc(n.name)}</b></span><span class="xs muted rtcst">Connecting…</span>
  <span class="row nowrap rtcbtns" style="gap:4px"><span class="rtcscr row nowrap" style="gap:2px"></span><span class="rtcsnd row nowrap" style="gap:2px"><button class="btn sm ghost icon" data-rw="snd" aria-label="${phone?"Phone":"PC"} sound">${svg("speaker",16)}</button><input type="range" class="rtcvol" min="0" max="100" step="1" style="width:76px" aria-label="${phone?"Phone":"PC"} sound volume"></span><span class="rtcsetsrc" style="display:none"><select class="rtcmon" title="Screen" style="min-height:28px;width:auto;font-size:12px;${fixed!=null?"display:none":""}"><option value="0">Screen 1</option></select>
  <select class="rtcq" title="Picture quality" style="min-height:28px;width:auto;font-size:12px"><option value="l">Low (slow connection)</option><option value="m">Medium</option><option value="h">High</option></select>
  <select class="rtcfps" title="Frames per second (most 60)" style="min-height:28px;width:auto;font-size:12px"><option value="">Auto fps</option>${[5,10,15,20,30,45,60].map(f=>`<option value="${f}">${f} fps</option>`).join("")}</select>
  ${phone?"":`<select class="rtccodec" title="Video codec: AV1 and VP9 need fewer bits than H.264. H.265 is used where the PC and this viewer both have it. Otherwise H.264 in a browser and Pictures (JPEG) in the Windows app. H.264 and H.265 change after a short pause; the others reconnect." style="min-height:28px;width:auto;font-size:12px">${rtcCodecOptions(cfg,rtcPcCap(cfg,chosen()))}</select>`}
  ${phone?`<select class="rtcpcap" title="How the phone captures and sends its screen. Changing reconnects (the phone asks again)." style="min-height:28px;width:auto;font-size:12px">${rtcPhoneCapOptions(rtcPhoneCap(cfg.phoneH265),cfg.phoneH265)}</select>`:""}
  ${phone?"":`<select class="rtcpath" title="Path: Auto uses the Cluster Master's relay only when no direct path is found; Direct only never does" style="min-height:28px;width:auto;font-size:12px"><option value="">Auto path</option><option value="d" ${st.direct?"selected":""}>Direct only</option></select>`}</span>
  ${phone?`<button class="btn sm ghost icon" data-rw="g" data-g="back" title="Back" aria-label="Back">${svg("back",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="home" title="Home" aria-label="Home">${svg("home",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="recents" title="Recent apps" aria-label="Recent apps">${svg("window",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="notifications" title="Notifications" aria-label="Notifications">${svg("bell",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="lock" title="Lock the phone" aria-label="Lock">${svg("lock",16)}</button>`
   :`<button class="btn sm ghost" data-rw="game" aria-label="Game mode" title="Game mode: locks the pointer so mouse movement goes to the game (for games that turn the camera with the mouse). Keys and game controllers always pass through while this window is in front.">${svg("play",14)}Game</button><button class="btn sm ghost" data-rw="keys" aria-label="Send keys" title="Send Windows key, Alt+Tab or Ctrl+Shift+Esc">Keys</button><button class="btn sm ghost icon" data-rw="clip" title="Clipboard: send text to this PC or get its clipboard" aria-label="Clipboard">${svg("clip",16)}</button><button class="btn sm ghost icon" data-rw="pad" style="display:none" title="The controller connected to this PC over USB" aria-label="Controller">${svg("pad",16)}</button><button class="btn sm ghost icon" data-rw="usb" title="USB devices: plug a controller, key, drive or other USB device from this computer (or any device of the cluster) in to this PC" aria-label="USB devices" aria-expanded="false">${svg("usb",16)}</button>`}
  ${pop||phone?"":`<button class="btn sm ghost icon" data-rw="pop" title="Pop out this screen into a window of its own" aria-label="Pop out">${svg("popout",16)}</button>`}
  ${phone?"":[["sleep","Sleep","power.sleep"],["shutdown","Shut down","power.restart"]].filter(a=>can(a[2],n.id)).map(a=>`<button type="button" class="btn sm ghost rtcpw" data-pwh="${a[0]}" title="Hold for 1 second: ${a[1].toLowerCase()} ${esc(n.name)}">${a[1]}</button>`).join("")}
  <button class="btn sm ghost icon" data-rw="re" title="Refresh: connect to the screen again" aria-label="Refresh">${svg("refresh",16)}</button>
  <button class="btn sm ghost icon" data-rw="full" title="Full screen" aria-label="Full screen">${svg("full",16)}</button>
  <button class="btn sm ghost icon" data-rw="set" title="Connection settings" aria-label="Connection settings" aria-expanded="false">${svg("settings",16)}</button>
  ${pop?"":`<button class="btn icon ghost sm" data-rw="close" aria-label="Close">${svg("x",16)}</button>`}</span></header>
  <div class="awb rtcb" style="padding:0;display:flex;align-items:center;justify-content:center;background:#000;position:relative;overflow:hidden">
   <canvas tabindex="0" style="max-width:100%;max-height:100%;outline:none;cursor:default;display:none"></canvas>
   <video tabindex="0" autoplay muted playsinline disablepictureinpicture style="max-width:100%;max-height:100%;outline:none;cursor:default;display:none;background:#000"></video>
   <div class="rtclock hide" style="position:absolute;top:8px;left:50%;transform:translateX(-50%);background:rgba(0,0,0,.65);color:#fff;padding:4px 10px;border-radius:8px;font-size:12px;pointer-events:none">Game mode: the mouse moves the game. Press Esc to get the pointer back.</div>
   <div class="rtcmsg" style="position:absolute;max-width:92%;color:#ccc;text-align:center;padding:4px 16px;background:rgba(18,21,26,.92);border-radius:12px"><span class="spin"></span><p class="small">Connecting to ${esc(n.name)}…</p></div></div>`;
 document.body.appendChild(w);
 // a Pi or Linux PC sends no sound, clipboard or controllers
 if(cfg.videoOnly)w.querySelectorAll(".rtcsnd,[data-rw=clip],[data-rw=pad]").forEach(x=>x.style.setProperty("display","none","important"));
 const cv=w.querySelector("canvas"),ctx=cv.getContext("2d"),stEl=w.querySelector(".rtcst"),msg=w.querySelector(".rtcmsg"),mon=w.querySelector(".rtcmon"),qs=w.querySelector(".rtcq"),fp=w.querySelector(".rtcfps");qs.value=q.q;fp.value=q.fps?String(q.fps):"";
 // the frame rate chosen on its own (0.7.0) wins over the quality preset's
 const QF=()=>{const o=Object.assign({},Q[qs.value],fp.value?{fps:Math.min(60,+fp.value)}:{});
  const cap=rtcPcCap(cfg,chosen());if(!fp.value&&(cap==="vs"||cap==="hs"))o.fps=60;else if(!fp.value&&(cap==="v"||cap==="he"))o.fps=Math.min(o.fps,30);
  if(phone)o.fpsAsk=fp.value?+fp.value:0; // after 1.0.3: Fast capture keeps its own 60/30 unless a rate is picked
  return o};
 const R=RTC[rkey]={w,pc:null,inp:null,fitGet};
 if(tabs){R.held=!!tab.held;w.classList.toggle("rtchide",R.held)}
 // drag and drop (views-rtcdrop.js): files dropped on a PC's picture, and files the PC sends
 const dd=phone||cfg.videoOnly?null:rtcDropSetup({w,R,n,monitor:()=>fixed!=null?fixed:+(w.querySelector(".rtcmon")||{}).value||0});
 // 1.0.2: the PC's sound: on unless turned off in the gear menu; mute and volume in the title bar (kept for next time)
 let SND={};try{SND=JSON.parse(localStorage.getItem("at_rtcsnd")||"{}")}catch(e){}
 // a shortcut's sound choice stays its own: the volume bar never writes it over the usual one
 let sndUsual=SND.off;if(sc)SND.off=!sc.sound;
 const DW=phone?"phone":"PC",sndOn=!SND.off&&!cfg.videoOnly,aud=new Audio();aud.autoplay=true;R.aud=aud;aud.muted=true;
 const sndB=w.querySelector("[data-rw=snd]"),volEl=w.querySelector(".rtcvol");
 const sndShow=()=>{if(!sndB)return;const vol=SND.vol==null?80:+SND.vol,mute=!!SND.mute||vol===0;aud.volume=Math.max(0,Math.min(1,vol/100));aud.muted=mute||!R.sndOwner;const away=sndOn&&!mute&&!R.sndOwner;
  volEl.value=String(vol);volEl.title=`Volume ${vol}%`;volEl.disabled=!sndOn;
  sndB.innerHTML=svg(mute||!sndOn||away?"speakeroff":"speaker",16);sndB.setAttribute("aria-pressed",String(!mute&&sndOn&&!away));
  sndB.title=!sndOn?`The ${DW}'s sound is off (turn it on in the gear menu)`:R.sndWhy?`No sound from the ${DW}: `+R.sndWhy:R.sndBlocked?`Click to hear the ${DW}'s sound (this browser waits for a click before playing sound)`:away?`The ${DW}'s sound is playing in another of its windows: click to play it here`:mute?`Unmute the ${DW}'s sound`:`Mute the ${DW}'s sound`;
  sndB.classList.toggle("on",!!R.sndBlocked)};
 const sndSave=()=>{try{localStorage.setItem("at_rtcsnd",JSON.stringify(sc?Object.assign({},SND,{off:sndUsual}):SND))}catch(e){}};
 if(sndB){const owner=rtcSoundOwner("at-rtcsnd:"+n.id,v=>{R.sndOwner=v;sndShow()});R.sndEnd=owner.end;R.sndTake=owner.take;
  sndB.onclick=()=>{if(!sndOn){setBtn.click();return}if(!R.sndOwner&&!SND.mute&&+SND.vol!==0&&!R.sndBlocked){owner.take();return}if(R.sndBlocked){R.sndBlocked=false;aud.play().catch(()=>{});if(SND.mute)SND.mute=false}else SND.mute=!SND.mute;if(!SND.mute&&+SND.vol===0)SND.vol=50;sndSave();sndShow()};
  volEl.oninput=()=>{SND.vol=+volEl.value;SND.mute=false;sndSave();if(R.sndBlocked){R.sndBlocked=false;aud.play().catch(()=>{})}sndShow()};
  volEl.addEventListener("pointerdown",e=>e.stopPropagation());sndShow()}
 // 0.8.0: the connection settings drop down from the gear in the title bar
 const setBtn=w.querySelector("[data-rw=set]"),setSrc=w.querySelector(".rtcsetsrc"),drop=document.createElement("div");drop.className="rtcdrop";drop.hidden=true;drop.setAttribute("role","dialog");drop.setAttribute("aria-label","Connection settings");
 const lab=(t,el)=>{if(!el)return"";const l=document.createElement("label");l.className="f";l.textContent=t;el.style.cssText="width:100%;min-height:32px;font-size:13px";l.appendChild(el);drop.appendChild(l)};
 const cdc=w.querySelector(".rtccodec"),pth=w.querySelector(".rtcpath"); // 0.9.9: kept here; they move into the drop-down, outside w
 const fitSel=document.createElement("select");fitSel.innerHTML=rtcFitOptions();fitSel.title="How the picture fills the window. Scaled on this device.";
 lab("Picture size",fitSel);lab("Quality",qs);lab("Frames per second",fp);{const cc=cdc;if(cc){const l=document.createElement("label");l.className="f";l.innerHTML=`<span>Video codec <span class="xs muted">${cfg.liveCodec?"(H.264 and H.265 change without reconnecting)":"(reconnects)"}</span></span>`;cc.style.cssText="width:100%;min-height:32px;font-size:13px";l.appendChild(cc);const cn=rtcCodecNote(cfg);if(cn){const s=document.createElement("span");s.className="xs muted";s.textContent=cn;l.appendChild(s)}drop.appendChild(l)}}lab("Path",pth);
 const pcap=w.querySelector(".rtcpcap");if(pcap){const l=document.createElement("label");l.className="f";l.innerHTML='<span>Phone capture <span class="xs muted">(reconnects)</span></span>';pcap.style.cssText="width:100%;min-height:32px;font-size:13px";l.appendChild(pcap);drop.appendChild(l);
  pcap.onchange=()=>{try{localStorage.setItem("at_rtcphone",pcap.value)}catch(e){}reopen()}}
 if(WV){const l=document.createElement("label");l.className="row small";l.style.gap="8px";l.title="Off: the processor decodes the PC's video (steady with every graphics driver). On: the graphics card does, which some drivers hang on. Applies in pop-out windows without restarting the app.";
  l.innerHTML=`<input type="checkbox" data-hwdec ${localStorage.getItem("at_hwdec")!=="0"?"checked":""}> Graphics card decodes video <span class="xs muted">(${POP?"reopens window":"opens pop-out"})</span>`;
  l.querySelector("input").onchange=e=>{const on=e.target.checked;try{localStorage.setItem("at_hwdec",on?"1":"0")}catch(_){}WV.postMessage("win:hwdecode:"+(on?1:0));
   if(POP){WV.postMessage("win:reopen");return}
   const m=fixed!=null?fixed:Math.max(0,+mon.value);close();ACT.popOut(phone?"phone/"+phone:"screen/"+n.id+"/"+m)};drop.appendChild(l)}
 {const b=document.createElement("button");b.type="button";b.className="btn sm ghost";b.innerHTML=svg("window",14)+" Window theme…";b.onclick=()=>{drop.hidden=true;popSettings()};if(POP)drop.appendChild(b)}
 {const l=document.createElement("label");l.className="row small";l.style.gap="8px";l.title=phone?"What the phone plays (videos, games, music) comes with the picture. Calls, and apps that forbid it, stay silent, as Android decides. Its own speaker keeps playing.":"The PC's sound (what its speakers play) comes with the picture. Its own speakers keep playing.";
  l.innerHTML=`<input type="checkbox" ${sndOn?"checked":""}> Play the ${DW}'s sound here <span class="xs muted">(reconnects)</span>`;
  l.querySelector("input").onchange=e=>{SND.off=sndUsual=!e.target.checked;sndSave();if(sc)sc.sound=!SND.off;reopen()};drop.appendChild(l)}
 // share the clipboard (views-clip.js): this screen's while it is the one shown
 const share=phone?null:clipShare({node:n.id,name:n.name,send:t=>send({t:"clip",text:t}),active:()=>!closed&&!!R.up&&!R.held});
 const shareWant=()=>cfg.videoOnly?false:sc?!sc.noClip:clipShareKept();let shareBox=null,shareSaved=null;
 const shareShow=()=>{const on=share.isOn();if(shareBox)shareBox.checked=on;const b=w.querySelector("[data-rw=clip]")||document.querySelector("#popbar [data-rw=clip]");if(b){b.classList.toggle("on",on);b.title=on?"Clipboard: shared with this PC while connected":"Clipboard: share it, send text to this PC or get its clipboard"}};
 const shareSync=()=>{if(!share)return;share.set(shareWant());send({t:"clipshare",on:share.isOn()?1:0});shareShow()};
 const shareSet=on=>{if(sc){sc.noClip=!on;if(shareSaved)shareSaved.hidden=false}else clipShareKeep(on);shareSync()};
 if(share){const l=document.createElement("label");l.className="row small";l.style.gap="8px";l.title=CLIPSH_TIP;l.innerHTML='<input type="checkbox"> Share clipboard with this PC';shareBox=l.querySelector("input");shareBox.onchange=()=>shareSet(shareBox.checked);if(cfg.videoOnly)l.style.display="none";drop.appendChild(l);
  R.shareGet=()=>share.isOn();R.shareSet=shareSet;R.shareSync=shareSync;R.shareEnd=share.end}
 if(WV&&!RTC_DC265&&(phone?cfg.phoneH265!==false:(cfg.codecs||[]).includes("h265"))){const sel=phone?pcap:cdc;if(sel&&sel.parentNode){const b=document.createElement("button");b.type="button";b.className="btn sm ghost";b.textContent="(?) Why is H.265 greyed out?";b.title="What H.265 gains and how to turn it on";
  b.onclick=()=>{drop.hidden=true;rtcHevcHelp(()=>{const c=drop.querySelector('input[type=checkbox][data-hwdec]');if(c){c.checked=true;c.onchange({target:c})}})};sel.parentNode.insertAdjacentElement("afterend",b)}}
 if(tabs&&!phone){
  const addKeyRow=(label,get,storeKey)=>{const l=document.createElement("div");l.className="row small";l.style.gap="8px";l.innerHTML=`<span class="grow">${label}</span><button type="button" class="btn sm" data-nk title="Change it: click, then press the keys"></button><button type="button" class="btn sm ghost" data-nkoff title="No shortcut">Off</button>`;
   const b=l.querySelector("[data-nk]"),show=()=>{b.textContent=rtcKeyName(get())};show();let grab=null;
   const stop=()=>{if(grab)removeEventListener("keydown",grab,true);grab=null;show()};
   const set=v=>{try{localStorage.setItem(storeKey,v)}catch(e){}stop()};
   b.onclick=()=>{stop();b.textContent="Press keys…";grab=e=>{if(!l.isConnected||drop.hidden){stop();return}e.preventDefault();e.stopImmediatePropagation();
     if(e.code==="Escape"){stop();return}if(/^(Control|Alt|Shift|Meta)/.test(e.code))return;
     if(!e.ctrlKey&&!e.altKey&&!e.metaKey&&!/^F\d+$/.test(e.code)){b.textContent="Use Ctrl, Alt or Win…";return}set(rtcCombo(e))};addEventListener("keydown",grab,true)};
   b.onblur=stop;l.querySelector("[data-nkoff]").onclick=()=>set("");drop.appendChild(l)};
  addKeyRow("Next screen shortcut",rtcNextKey,"at_rtcnext");
  addKeyRow("Previous screen shortcut",rtcPrevKey,"at_rtcprev")}
 // Save as shortcut; in a shortcut's own window, "Save changes" once something here changed
 if(!phone){fitSel.value=fitGet();
  const now=()=>({mon:tabs&&/^-?\d+$/.test(tabs.cur)?+tabs.cur:fixed!=null?fixed:+mon.value,q:qs.value,fps:fp.value?+fp.value:0,codec:kept265||(cdc?cdc.value:st.codec||""),fit:fitGet(),direct:pth?pth.value==="d":!!st.direct,sound:!SND.off,noClip:!share.isOn()});R.now=now;
  const btn=(label,cls)=>{const b=document.createElement("button");b.type="button";b.className="btn sm "+cls;b.innerHTML=label;drop.appendChild(b);return b};
  if(sc){const up=btn(svg("check",14)+" Save changes to shortcut","pri");up.hidden=!sc.changed;
   shareSaved=up;drop.addEventListener("change",()=>{up.hidden=false});
   up.onclick=async()=>{try{const next=Object.assign({},sc,now());delete next.changed;await scSave(next);Object.assign(sc,next);up.hidden=true;toast("Saved to the shortcut “"+sc.name+"”")}catch(e){toast(e.message,6000)}}}
  btn(sc?"Save as another shortcut…":"Save as shortcut…","ghost").onclick=()=>{drop.hidden=true;if(tabs&&tabs.cur[0]==="w"){toast("A shortcut opens a screen, not a single window. Choose a screen first.",6000);return}scSaveFrom(n,now())}}
 const perfEl=document.createElement("p");perfEl.className="xs muted";perfEl.style.margin="0";drop.appendChild(perfEl);
 document.body.appendChild(drop);
 fitSel.addEventListener("pointerdown",()=>{fitSel.value=fitGet()});
 const dropAt=()=>{const r=setBtn.getBoundingClientRect();drop.style.top=(r.bottom+4)+"px";drop.style.right=dropRight(drop,r)};
 setBtn.onclick=e=>{e.stopPropagation();drop.hidden=!drop.hidden;setBtn.setAttribute("aria-expanded",!drop.hidden);if(!drop.hidden)dropAt()};
 const dropOff=e=>{if(!drop.hidden&&!drop.contains(e.target)&&e.target!==setBtn&&!setBtn.contains(e.target)){drop.hidden=true;setBtn.setAttribute("aria-expanded","false")}};document.addEventListener("pointerdown",dropOff,true);
 // after 1.0.3: USB devices for this PC (views-usb.js): the picker drops down from the USB button;
 // the data goes over USB over IP, not through this window's stream
 const usbB=w.querySelector("[data-rw=usb]"),usbD=document.createElement("div");R.usb=phone?null:usbWin(n.id);
 if(usbB){usbD.className="rtcdrop rtcusb";usbD.hidden=true;usbD.setAttribute("role","dialog");usbD.setAttribute("aria-label","USB devices");document.body.appendChild(usbD);
  const usbAt=()=>{const r=usbB.getBoundingClientRect();usbD.style.top=(r.bottom+4)+"px";usbD.style.right=dropRight(usbD,r);usbD.style.maxHeight=Math.max(200,innerHeight-r.bottom-16)+"px"};
  let usbT=0;usbB.onclick=e=>{e.stopPropagation();usbD.hidden=!usbD.hidden;usbB.setAttribute("aria-expanded",!usbD.hidden);clearInterval(usbT);
   if(!usbD.hidden){usbAt();usbPanel(usbD,n.id,R.usb);usbT=setInterval(()=>{if(usbD.hidden||!usbD.isConnected){clearInterval(usbT);return}if(!usbD.querySelector("select:focus"))usbPanel(usbD,n.id,R.usb)},8000)}};
  usbPadButton(w.querySelector("[data-rw=pad]"),n.id,()=>usbB.click());
  R.usbOff=e=>{if(!usbD.hidden&&!usbD.contains(e.target)&&e.target!==usbB&&!usbB.contains(e.target)){usbD.hidden=true;usbB.setAttribute("aria-expanded","false")}};document.addEventListener("pointerdown",R.usbOff,true)}
 // 0.8.0: a PC with several screens: a button for each in the title bar; one window per screen
 const scr=w.querySelector(".rtcscr");
 R.scr=scr;
 const drawScreens=m=>{if(tabs){if(m>0)tabs.mons=m;tabs.draw();if(R.up&&!R.held)tabs.warm();return}if(phone||!(m>1)){scr.innerHTML="";return}const cur=fixed==null?0:fixed;
  scr.innerHTML=`<span></span><span class="mons">`+Array.from({length:m},(_,i)=>`<button class="btn sm ghost" data-scr="${i}" aria-pressed="${i===cur}" title="${i===cur?"This window shows screen "+(i+1):"Open screen "+(i+1)+" (or bring its window to the front)"}" aria-label="Screen ${i+1}">${rtcMonIcon(i+1)}</button>`).join("")+`<button class="btn sm ghost" data-scr="-1" aria-pressed="${cur===-1}" title="Every screen at once">All</button>`+rtcIdentBtn+`</span><span></span>`;
  scr.querySelector("[data-ident]").onclick=()=>rtcIdentify(n.id);
  scr.querySelectorAll("[data-scr]").forEach(b=>b.onclick=()=>{const i=+b.dataset.scr;if(i!==cur)ACT.popOut("screen/"+n.id+"/"+i)})};
 drawScreens(cfg.monitors||0);let parts=[],frames=0,bytesIn=0,lastT=Date.now(),drawing=false,pending=null,closed=false;
 const say=(t,crit)=>{msg.style.display="";msg.innerHTML=`<p class="small ${crit?"crit":""}"${crit?' style="color:#ff8a80"':""}>${t}</p>`};
 // 0.7.4: a phone without its accessibility service can only be watched: say so when someone tries to control it
 // the PC's log gets when the picture first showed here, or that none did
 const sawPic=()=>{if(SPL.on&&!R.held&&(!R.video||vid.videoWidth))scCard("done");R.lastPic=Date.now();if(!R.sawTold&&!phone){R.sawTold=true;send({t:"viewer",saw:"first",ms:R.upAt?R.lastPic-R.upAt:0})}};
 let voTold=0;const send=o=>{if(phone&&R.viewOnly&&o&&o.t!=="q"&&o.t!=="bye"){if(o.t!=="m"&&Date.now()-voTold>8000){voTold=Date.now();toast("View only: taps and typing do not reach this phone. On the phone, turn on Action Tunnel in Settings › Accessibility to allow control.",8000)}return}
  try{if(R.inp&&R.inp.readyState==="open"){R.inp.send(JSON.stringify(o));return true}}catch(e){}return false};R.send=send;
 const close=()=>{if(closed)return;closed=true;clearTimeout(R.giveUp);clearTimeout(R.discT);clearInterval(R.idleT);send({t:"bye"});
  if(R.id&&!phone)api("/api/rtc/close","POST",{id:R.id},n.id).catch(()=>{});
  const pc=R.pc;if(pc){const open=R.inp&&R.inp.readyState==="open";if(open)setTimeout(()=>{try{pc.close()}catch(e){}},200);else{try{pc.close()}catch(e){}}}
  clearInterval(R.t);R.dc&&R.dc.close();dd&&dd.close();try{aud.pause();aud.srcObject=null}catch(e){}R.cleanup&&R.cleanup();R.shareEnd&&R.shareEnd();R.clipBack&&R.clipBack();drop.remove();usbD.remove();if(R.usbOff)document.removeEventListener("pointerdown",R.usbOff,true);if(!R.reopening)usbWinClose(R.usb);R.sndEnd&&R.sndEnd();document.removeEventListener("pointerdown",dropOff,true);w.remove();delete RTC[rkey];document.removeEventListener("fullscreenchange",fs)};
 R.end=()=>{R.reopening=false;close()}; // the window is about to show another computer
 if(pop)addEventListener("beforeunload",()=>{if(!R.reopening)usbWinClose(R.usb);send({t:"bye"});try{R.pc&&R.pc.close()}catch(e){}});
 // 0.9.9: reconnect with the new choice; a pop-out reloads itself (asking to pop out the same
 // screen again only brought this closing window to the front, so nothing reconnected)
 const reopen=()=>{const nid=n.id,fx=fixed;R.reopening=true;
  // a shortcut's window reloads itself: what was changed here goes with it
  if(sc&&R.now)try{sessionStorage.setItem("at_scnow:"+sc.id,JSON.stringify(R.now()))}catch(e){}usbWinKeep(R.usb);close();if(POP){setTimeout(()=>location.reload(),300);return}if(phone){setTimeout(()=>ACT.phoneScreen(phone),400);return}setTimeout(()=>ACT.rtcOpen(nid+(fx!=null?"/"+fx:"")),400)};
 // the Refresh button: this screen's connection anew (a tab: only that tab)
 const refresh=()=>{if(closed)return;if(!tabs){reopen();return}const k=Object.keys(tabs.map).find(x=>tabs.map[x]===R);R.unplace&&R.unplace();delete tabs.map[k];R.shut();tabs.to(k)};
 w.querySelector("[data-rw=re]").onclick=refresh;
 // the sharing ended or never came up: the words, with a Refresh button of their own
 const sayEnd=(t,alt)=>{scCard("end");say(t+` <button class="btn sm" type="button" data-rtcre="1">Refresh</button>`+(alt||""),true);msg.querySelector("[data-rtcre]").onclick=refresh};
 // Automatically disconnect after 2 hours of inactivity
 const RTC_IDLE_MS=2*60*60*1000;let lastAct=Date.now();
 const touchAct=()=>{lastAct=Date.now()};
 ["pointermove","pointerdown","wheel","keydown","keyup","touchstart"].forEach(ev=>w.addEventListener(ev,touchAct,{passive:true,capture:true}));
 R.idleT=setInterval(()=>{if(closed){clearInterval(R.idleT);return}if(Date.now()-lastAct>=RTC_IDLE_MS){clearInterval(R.idleT);closed=true;clearTimeout(R.giveUp);clearTimeout(R.discT);send({t:"bye"});if(R.id&&!phone)api("/api/rtc/close","POST",{id:R.id},n.id).catch(()=>{});try{R.pc&&R.pc.close()}catch(e){}try{aud.pause();aud.srcObject=null}catch(e){}R.cleanup&&R.cleanup();stEl.textContent="Inactive";sayEnd("Disconnected after 2 hours of inactivity.")}},30000);
 const save=()=>{if(sc)return;try{localStorage.setItem("at_rtc",JSON.stringify({q:qs.value,mon:+mon.value,fps:fp.value?+fp.value:0,direct:!!st.direct,codec:st.codec||""}))}catch(e){}};
 // moving and front-most, like the other windows
 w.querySelector(".awh").addEventListener("pointerdown",e=>{if(e.target.closest("button,select"))return;e.preventDefault();const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up)};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>x.style.zIndex=40);w.style.zIndex=43});
 const cb=w.querySelector("[data-rw=close]");if(cb)cb.onclick=close;
 const pb=w.querySelector("[data-rw=pop]");if(pb)pb.onclick=()=>{const m=fixed!=null?fixed:Math.max(0,+mon.value);close();ACT.popOut("screen/"+n.id+"/"+m)};
 const fs=()=>{w.classList.toggle("rtcfull",document.fullscreenElement===w)};document.addEventListener("fullscreenchange",fs);
 const awb=w.querySelector(".awb");
 const fit=()=>{const v=w.querySelector("video");rtcFitApply(awb,cv,cv.width,cv.height,fitGet());rtcFitApply(awb,v,v.videoWidth,v.videoHeight,fitGet())};
 const setFit=v=>{if(winFit!=null)winFit=v;else try{localStorage.setItem("at_rtcfit",v)}catch(e){}fitSel.value=v;fit()};fitSel.onchange=()=>setFit(fitSel.value);
 const fitObs=new ResizeObserver(fit);fitObs.observe(awb);
 rtcFsDrawer(w,n,R,phone,setFit,()=>{const v=w.querySelector("video");(v.style.display!=="none"?v:cv).focus()});
 w.querySelector("[data-rw=full]").onclick=()=>{document.fullscreenElement?document.exitFullscreen():w.requestFullscreen&&w.requestFullscreen().then(()=>cv.focus()).catch(()=>{})};
 qs.onchange=()=>{send(Object.assign({t:"q"},QF()));save()};if(cdc)cdc.onchange=()=>{kept265="";if(cfg.videoOnly){localStorage.setItem("at_rtcpi",cdc.value);reopen();return}if(sc)st.codec=cdc.value;else try{const v=JSON.parse(localStorage.getItem("at_rtc")||"{}");v.codec=st.codec=cdc.value;localStorage.setItem("at_rtc",JSON.stringify(v))}catch(e){}
  // H.264 and H.265 change while connected; anything else (and an older PC) reconnects
  const c=RTC_VC[cdc.value];if(rtcLive(cfg,R,c)){send({t:"codec",c,m:cdc.value==="he"||cdc.value==="v"?"eco":"smooth"});return}
  reopen()};if(pth)pth.onchange=()=>{if(sc)st.direct=pth.value==="d";else try{const v=JSON.parse(localStorage.getItem("at_rtc")||"{}");v.direct=st.direct=pth.value==="d";localStorage.setItem("at_rtc",JSON.stringify(v))}catch(e){}toast("The path applies the next time you open this screen.")};fp.onchange=()=>{send(Object.assign({t:"q"},QF()));save()};mon.onchange=()=>{send({t:"mon",i:+mon.value});save()};
 w.querySelectorAll("[data-rw=g]").forEach(b=>b.onclick=()=>{send({t:"g",a:b.dataset.g});cv.focus()});
 // 0.7.4: clipboard both ways. Text goes to the PC's clipboard (then Ctrl+V there); "Get" asks for the PC's and copies it here.
 const clb=w.querySelector("[data-rw=clip]");if(clb)clb.onclick=async()=>{let mine="";try{mine=await clipRead()}catch(e){}
  let get=false;const pr=dialog({title:"Clipboard · "+n.name,fields:[{key:"text",label:"Text for "+n.name+"'s clipboard",type:"textarea",value:mine}],body:`${share?`<label class="chk small" title="${CLIPSH_TIP}"><input type="checkbox" id="rtcclipsh" ${share.isOn()?"checked":""}> Share clipboard while connected</label>`:""}<p class="xs muted">Send puts the text on the PC's clipboard: paste it there with Ctrl+V. Get copies the PC's clipboard to this device.</p>`,ok:"Send",extra:`<button class="btn" type="button" id="rtcclipget">${svg("download",14)} Get the PC's clipboard</button>`});
  const cs=$("#rtcclipsh");if(cs!==NOWHERE)cs.onchange=()=>shareSet(cs.checked);
  const gb=$("#rtcclipget");if(gb!==NOWHERE)gb.onclick=()=>{get=true;$("#dlg").querySelector("[data-close]").click()};
  const k=await pr;if(get){R.wantClip=true;send({t:"clipget"});toast("Asking "+n.name+" for its clipboard…");return}if(!k)return;
  send({t:"clip",text:(k.text||"").slice(0,60000)});toast("On "+n.name+"'s clipboard: press Ctrl+V there");cv.focus()};
 const kb=w.querySelector("[data-rw=keys]");if(kb)kb.onclick=async()=>{const k=await dialog({title:"Send keys to "+n.name,fields:[{key:"k",label:"Keys",type:"select",options:[["win","Windows key"],["alttab","Alt+Tab"],["tm","Ctrl+Shift+Esc (Task Manager)"],["lock","Windows+L (lock)"],["desk","Windows+D (desktop)"],["cad","Ctrl+Alt+Del (secure sign-in)"]]}],ok:"Send"});if(!k)return;if(k.k==="cad"){send({t:"cad"});cv.focus();return}
  const K={win:["MetaLeft"],alttab:["AltLeft","Tab"],tm:["ControlLeft","ShiftLeft","Escape"],lock:["MetaLeft","KeyL"],desk:["MetaLeft","KeyD"]}[k.k];K.forEach(c=>send({t:"k",code:c,key:"",down:true}));K.slice().reverse().forEach(c=>send({t:"k",code:c,key:"",down:false}));cv.focus()};
 w.querySelectorAll("[data-pwh]").forEach(b=>rtcHold(b,async()=>{const act=b.dataset.pwh,body={action:act};
  if(act==="sleep"){const g=await sleepGuard(n.id,"sleep");if(g===null)return;if(g&&g.close.length){body.close=g.close;body.force=true}}
  await sendPower(n.id,body);toast((act==="sleep"?"Sleep":"Shut down")+" sent to "+n.name)}));
 // The title bar's places are fixed, the same in every window, so nothing moves under the pointer:
 // this window's tools beside the title, the screens in the middle, then sound, pop out, settings,
 // full screen and the window's own buttons at the right (the order of the video bars). The controller button appears late, so it
 // is last of the tools.
 {const hd=w.querySelector(".awh"),ctl=hd.querySelector(":scope > .rtcbtns"),stx=hd.querySelector(".rtcst"),q1=s=>ctl.querySelector(s);
  const snd=q1(".rtcsnd"),popB=q1("[data-rw=pop]"),full=q1("[data-rw=full]"),set=q1("[data-rw=set]"),re=q1("[data-rw=re]"),shut=q1("[data-rw=close]"),pad=q1("[data-rw=pad]");
  if(pad)ctl.append(pad);scr.classList.add("pbmid");
  if(!pop){const l=document.createElement("span"),rt=document.createElement("span");l.className="rtchl";rt.className="row nowrap rtchr";
   l.append(hd.querySelector(".awt"),ctl);rt.append(...[stx,snd,popB,re,set,full,shut].filter(Boolean));hd.append(l,scr,rt)}
  else{ctl.classList.add("rtcctl");stx.classList.add("rtcctl");scr.classList.add("rtcctl");snd.classList.add("rtcctl");
   const mine=[ctl,stx,scr,snd,re,set,full];
   const place=()=>{const pb=$("#popbar");if(pb===NOWHERE||R.held)return;const g=pb.querySelector("[data-pw=gear]");if(g&&g.style.display!=="none")g.style.display="none";
    if(mine.every(x=>pb.contains(x)))return;popUnroll(pb);
    const here=s=>pb.querySelector(":scope>"+s),fill=here(".pbfill"),end=here("[data-pw=gear]")||here("[data-pw=close]"),right=here(".pslide")||here("[data-pw=top]")||end;
    pb.insertBefore(ctl,fill);pb.insertBefore(stx,fill);pb.insertBefore(scr,right);pb.insertBefore(snd,right);pb.insertBefore(re,end);pb.insertBefore(set,end);pb.insertBefore(full,end)};
   hd.remove();w.classList.add("nohead");place();R.place=place;R.unplace=()=>{const pb=$("#popbar");if(pb!==NOWHERE)popUnroll(pb); // rolled-up items go home first
    mine.forEach(x=>x.remove())}}}
 if(tabs){
  R.hold=on=>{if(!!R.held===on&&!on){R.place&&R.place();R.active=true;R.sndTake&&R.sndTake();return}R.held=on;w.classList.toggle("rtchide",on);send({t:"hold",on:on?1:0});if(!on&&R.shareSync)R.shareSync();
   if(on){R.active=false;try{if(locked())document.exitPointerLock()}catch(e){}drop.hidden=true;usbD.hidden=true;R.unplace&&R.unplace();return}
   R.active=true;R.lastPic=Date.now();R.stallTold=false;R.place&&R.place();R.sndTake&&R.sndTake();fit();send({t:"kf"});const v=w.querySelector("video");(v.style.display!=="none"?v:cv).focus()};
  R.shut=()=>{R.reopening=true;usbWinKeep(R.usb);close()}}
 // the picture: frames come in pieces of up to 60 KB (first byte 1 = more follows)
 const draw=async b=>{if(drawing){pending=b;return}drawing=true;
  try{const bmp=await createImageBitmap(new Blob([b],{type:"image/jpeg"}));if(cv.width!==bmp.width||cv.height!==bmp.height){cv.width=bmp.width;cv.height=bmp.height;fit()}ctx.drawImage(bmp,0,0);bmp.close&&bmp.close();sawPic();
   if(cv.style.display==="none"&&!R.video){cv.style.display="";msg.style.display="none";cv.focus()}}catch(e){}
  drawing=false;if(pending){const p=pending;pending=null;draw(p)}};
 const onData=e=>{if(typeof e.data==="string"){note(e.data);return}const a=new Uint8Array(e.data);bytesIn+=a.length;parts.push(a.subarray(1));if(a[0]===1)return;
  const len=parts.reduce((s,p)=>s+p.length,0),all=new Uint8Array(len);let o=0;parts.forEach(p=>{all.set(p,o);o+=p.length});parts=[];
  if(all[0]===123){note(new TextDecoder().decode(all));return}frames++;draw(all)};
 const note=t=>{let j;try{j=JSON.parse(t)}catch(e){return}
  if(j.clip!==undefined&&R.wantClip){R.wantClip=false;const c=j.clip;clipWrite(c).then(()=>toast(c?"Copied "+n.name+"'s clipboard here":n.name+"'s clipboard holds no text")).catch(()=>dialog({title:n.name+"'s clipboard",cancel:"Close",body:copyField("Text",c,c)}));return}
  if(j.clipShare!==undefined){if(share&&!R.held)share.got(j.clipShare);return}
  if(j.error){R.dead=true;sayEnd(esc(j.error));stEl.textContent="Stopped";return}
  if(j.sources){tabs&&tabs.pick(j.sources);return}
  if(j.dragout){dd&&dd.offered(j.dragout);return}
  if(j.sound){R.sndWhy=j.sound==="off"?(j.why||`the ${DW} could not capture its sound`):"";sndShow();if(R.sndWhy)toast("No sound from "+n.name+": "+R.sndWhy,8000);return}
  // the PC changed codec while connected: the Windows app takes H.265 from its own decoder and
  // H.264 from the video track; a browser gets both on the track
  if(j.switch){R.vcodec=R.asked=R.inUse=R.vcodecOn=j.switch;R.dcOn=!!R.dc&&j.switch==="h265";const ms=R.dcOn?R.dcMs:R.trackMs;if(ms&&vid.srcObject!==ms){vid.srcObject=ms;vid.play().catch(()=>{})}
   R.dcf=R.dc?R.dc.frames:0;R.lastPic=Date.now();if(j.stalled)toast(`${n.name} sent no H.265 picture (${j.why}); changed to ${RTC_CN[j.switch]}.`,10000);else if(j.why)toast(`${n.name} could not change to H.265 (${j.why}); staying on ${RTC_CN[j.switch]}.`,8000);return}
  if(j.noswitch){reopen();return}
  if(j.video&&j.video!=="jpeg"){R.video=true;R.vcodecOn=R.inUse=j.video;R.venc=j.encoder||"";if(vid.videoWidth){vid.style.display="";cv.style.display="none"}if(R.asked!==j.video)toast(`Asked for ${RTC_CN[R.asked]}; ${n.name} sends ${RTC_CN[j.video]||j.video} instead.`,6000);return}
  if(j.video==="jpeg"){R.video=false;R.inUse="jpeg";R.venc="";vid.style.display="none";if(j.why)toast(j.why,8000);return}
  if(j.padError){toast(j.padError,10000);return}
  if(j.allCap){const a=j.allCap,has=(cfg.codecs||[]).includes("h265"),here=rtcCanH265();
   if(a.codec!=="h265"&&!a.why&&has&&here&&!all265()&&a.max>a.got){try{sessionStorage.setItem("at_all265:"+n.id,"1")}catch(e){return}
    toast(`Switching to H.265 for All screens: each at this quality makes ${a.want} wide, more than ${RTC_CN[a.codec]||"JPEG"} carries here.`,10000);
    if(tabs){const k=Object.keys(tabs.map).find(x=>tabs.map[x]===R);delete tabs.map[k];R.shut();tabs.to(k)}else reopen();return}
   const why=a.why?a.why:a.got>=a.max-8?"that is the most this device shows":a.codec==="h265"?"H.265 goes no wider":!here?"this device has no H.265"+(window.chrome&&window.chrome.webview&&RTC_DC265_WHY?` (${RTC_DC265_WHY})`:""):!has?n.name+" has no H.265 encoder":(RTC_CN[a.codec]||"JPEG")+" goes no wider here";
   toast(`All screens is ${a.got} wide instead of ${a.want}: ${why}.`,10000);return}
  if(j.winGone){toast("That window is minimized or closed on "+n.name,8000);return}
  if(j.asking){R.asking=true;say(`<span class="spin"></span> Waiting for someone on ${esc(j.phone||n.name)} to allow it. The phone shows a request; Android then asks to start sharing the screen. The Action Tunnel app must be open on the phone.`);stEl.textContent="Asking the phone…";return}
  if(j.screen&&j.screen.phone){if(R.asking){R.asking=false;R.upAt=Date.now()}R.viewOnly=!j.screen.control;stEl.textContent=j.screen.control?"Sharing · control on":"Sharing · view only (turn on the Action Tunnel accessibility service on the phone to control it)";if(!j.screen.control)toast("View only: the phone's Action Tunnel accessibility service is off",7000)}
  if(j.perf){R.perf=j.perf;return}
  if(j.display){if(j.display==="off"){R.dark=true;say(`<b>The picture has stopped.</b> ${esc(n.name)}'s display turned off. It returns when the PC is used.`,true)}else if(R.dark){R.dark=false;R.lastPic=Date.now();msg.style.display="none"}return}
  if(j.screen&&!phone)drawScreens(j.screen.monitors||1);
  if(j.screen){const m=j.screen.monitors||1;if(fixed==null&&mon.options.length!==m+(m>1?1:0)){mon.innerHTML=Array.from({length:m},(_,i)=>`<option value="${i}">Screen ${i+1}</option>`).join("")+(m>1?'<option value="-1">All screens</option>':"");mon.value=String(j.screen.monitor||0)}if(fixed==null)mon.style.display=m>1?"":"none"}};
 // input: positions are 0…1 across the picture (the canvas for pictures, the video for H.264)
 const vid=w.querySelector("video"),lockMsg=w.querySelector(".rtclock");R.vid=vid;
 const surf=()=>vid.style.display!=="none"?vid:cv;
 const pos=e=>{const r=e.currentTarget.getBoundingClientRect();return{x:(e.clientX-r.left)/r.width,y:(e.clientY-r.top)/r.height}};let lastMove=0;
 const locked=()=>document.pointerLockElement===cv||document.pointerLockElement===vid;
 let rdx=0,rdy=0,rT=0;const flushRel=()=>{rT=0;if(rdx||rdy){send({t:"r",dx:rdx,dy:rdy});rdx=rdy=0}};
 const bind=el=>{
  el.addEventListener("pointermove",e=>{if(locked()){rdx+=e.movementX;rdy+=e.movementY;if(!rT)rT=setTimeout(flushRel,8);return}const t=Date.now();if(t-lastMove<16)return;lastMove=t;send(Object.assign({t:"m"},pos(e)))});
  el.addEventListener("pointerdown",e=>{el.focus();R.active=true;if(!locked())try{el.setPointerCapture(e.pointerId)}catch(_){}e.preventDefault();send(Object.assign({t:"d",b:e.button},locked()?{rel:1}:pos(e)))});
  el.addEventListener("pointerup",e=>{e.preventDefault();send(Object.assign({t:"u",b:e.button},locked()?{rel:1}:pos(e)))});
  el.addEventListener("contextmenu",e=>e.preventDefault());
  el.addEventListener("wheel",e=>{e.preventDefault();send({t:"w",dy:Math.sign(e.deltaY)*120,dx:Math.sign(e.deltaX)*120})},{passive:false})};
 bind(cv);bind(vid);
 // 0.7.6: keys go to the PC whenever this window is the one in front (the last one clicked), not
 // only while the picture has the focus; in full screen the browser also gives up its own
 // shortcuts (Keyboard Lock), so Esc, Alt+Tab and the Windows key reach the PC as well
 R.active=!R.held;if(!R.held)document.querySelectorAll(".rtcw").forEach(x=>{const o=Object.values(RTC).find(r=>r.w===x);if(o&&o!==R)o.active=false});
 // a pop-out's title bar belongs to its screen: using it must not take the keyboard away
 const actOff=e=>{if(pop&&e.target.closest("#popbar,.pbpcs"))return;if(!w.contains(e.target))R.active=false;else if(e.target.closest("#clipwin"))R.active=false;else if(!e.target.closest(".awh,select,button,input"))R.active=true};document.addEventListener("pointerdown",actOff,true);
 const held=new Set();
 const key=down=>e=>{if(closed||!R.active)return;
if(document.querySelector("dialog[open]")&&!w.contains(document.activeElement))return;
  const t=e.target,typing=t&&t.closest&&t.closest("input,textarea,select,[contenteditable=true]")&&!w.querySelector(".rtcb").contains(t);
  // the next/previous screen shortcuts stay here: they change tabs (not to "All"). They also work with the
  // focus left on the title bar's volume slider or a list
  const combo=down&&tabs&&tabs.mons>1?rtcCombo(e):"";
  const next=combo&&combo===rtcNextKey(),prev=combo&&!next&&combo===rtcPrevKey();
  if(typing&&!((next||prev)&&t.closest("#popbar")))return;
  if(next||prev){e.preventDefault();e.stopImmediatePropagation();
   if(!e.repeat){releaseAll();const c=/^\d+$/.test(tabs.cur)?+tabs.cur:-1;tabs.to(String(next?(c+1)%tabs.mons:(c<=0?tabs.mons-1:c-1)))}return}
  if(!R.up)return; // 0.7.8: only once the screen is connected (keys were swallowed app-wide while it tried)
  const k={t:"k",code:e.code,key:e.key,down};
  if(down&&share&&share.pasteKey(e,()=>send(k))){held.add(e.code);return}
  e.preventDefault();e.stopPropagation();if(down)held.add(e.code);else held.delete(e.code);send(k)};
 const kd=key(true),ku=key(false);document.addEventListener("keydown",kd,true);document.addEventListener("keyup",ku,true);
 const releaseAll=()=>{held.forEach(c=>send({t:"k",code:c,key:"",down:false}));held.clear();["ShiftLeft","ShiftRight","ControlLeft","ControlRight","AltLeft","AltRight","MetaLeft"].forEach(c=>send({t:"k",code:c,key:"",down:false}))};
 addEventListener("blur",releaseAll);
 const gm=w.querySelector("[data-rw=game]");if(gm)gm.onclick=()=>{const el=surf();R.active=true;try{const p=el.requestPointerLock({unadjustedMovement:true});if(p&&p.catch)p.catch(()=>el.requestPointerLock())}catch(_){el.requestPointerLock()}};
 const plc=()=>{lockMsg.classList.toggle("hide",!locked());if(gm)gm.classList.toggle("pri",locked())};document.addEventListener("pointerlockchange",plc);
 // 0.7.6: game controllers: their state goes to the PC, where each appears as an Xbox controller
 const padLast={},padFast={};let padRaf=0,padSeen=new Set();
 const hasPad=()=>{if(!navigator.getGamepads)return false;for(const g of navigator.getGamepads())if(g&&g.connected)return true;return false};
 const padStop=()=>{if(padRaf){cancelAnimationFrame(padRaf);padRaf=0}};
 const padLoop=()=>{padRaf=0;if(closed||!navigator.getGamepads)return;const now=new Set();
  // already sent there as a virtual controller ("Use there"): sending it here too would make two
  for(const g of padForwarded(n.id)?[]:navigator.getGamepads()){if(!g||!g.connected)continue;now.add(g.index);
   if(R.active){const st={t:"pad",i:g.index,b:g.buttons.map(x=>Math.round(x.value*100)/100),a:g.axes.slice(0,4).map(v=>Math.abs(v)<0.08?0:Math.round(v*1000)/1000)},js=JSON.stringify(st);
    // after 1.0.2: on the PC's fast controller channel when it has one (unordered, never resent:
    // a change goes out at once and on the next frame, the state at least every 50 ms)
    if(R.pad&&R.pad.readyState==="open"&&g.index<4){const f=padFast[g.index]||(padFast[g.index]={seq:0,t:0,twice:false}),t=performance.now(),ch=padLast[g.index]!==js;
     if(ch||f.twice||t-f.t>50){padLast[g.index]=js;f.twice=ch;f.t=t;f.seq++;try{R.pad.send(rtcPadPacket(g.index,f.seq,g))}catch(_){}}}
    else if(padLast[g.index]!==js){padLast[g.index]=js;send(st)}}
   if(!padSeen.has(g.index)){padSeen.add(g.index);toast(`Controller ${g.index+1} goes to ${n.name}`)}}
  padSeen.forEach(i=>{if(!now.has(i)){padSeen.delete(i);delete padLast[i];padGone(i)}});
  if((now.size||hasPad())&&!closed)padRaf=requestAnimationFrame(padLoop)};
 const padStart=()=>{if(!closed&&!padRaf&&hasPad())padRaf=requestAnimationFrame(padLoop)};
 const onPadConn=()=>padStart();
 const padGone=i=>{const f=padFast[i];if(f&&R.pad&&R.pad.readyState==="open"){try{R.pad.send(rtcPadPacket(i,++f.seq,null))}catch(_){}}else send({t:"pad",i,gone:true});delete padFast[i]};
 const onPadDisc=e=>{if(e&&e.gamepad&&padSeen.has(e.gamepad.index)){padSeen.delete(e.gamepad.index);delete padLast[e.gamepad.index];padGone(e.gamepad.index)}if(!hasPad())padStop()};
 if(!phone){addEventListener("gamepadconnected",onPadConn);addEventListener("gamepaddisconnected",onPadDisc);padStart()}
 R.cleanup=()=>{fitObs.disconnect();padStop();removeEventListener("gamepadconnected",onPadConn);removeEventListener("gamepaddisconnected",onPadDisc);document.removeEventListener("keydown",kd,true);document.removeEventListener("keyup",ku,true);document.removeEventListener("pointerdown",actOff,true);removeEventListener("blur",releaseAll);document.removeEventListener("pointerlockchange",plc);if(locked())document.exitPointerLock()};
 // the H.264 picture
 vid.addEventListener("timeupdate",()=>{sawPic()});
 vid.addEventListener("resize",()=>{fit();if(R.video&&vid.videoWidth){vid.style.display="";cv.style.display="none";msg.style.display="none"}});
 // connect
 (async()=>{try{
  if(closed)return;
  // 0.7.1: "Direct only" leaves out the Cluster Master's relay, so the picture never goes through it
  const direct=!!(st&&st.direct),ice=(cfg.iceServers||[]).map(x=>Object.assign({},x,{urls:(Array.isArray(x.urls)?x.urls:[x.urls]).filter(u=>!direct||!/^turns?:/.test(u))})).filter(x=>x.urls.length);
  const pc=R.pc=new RTCPeerConnection({iceServers:ice});
  const scr=pc.createDataChannel("screen",{ordered:true});scr.binaryType="arraybuffer";scr.onmessage=onData;
  R.inp=pc.createDataChannel("input",{ordered:true});
  R.inp.onopen=()=>{if(tabs)send({t:"hold",on:R.held?1:0});shareSync()};
  // All screens: each at the Quality width, as wide as this device's decoder is likely to take
  if(!phone)R.inp.addEventListener("open",()=>send({t:"allwide",max:window.matchMedia&&!matchMedia("(any-pointer:fine)").matches?4096:8192}));
  // after 1.0.4: H.265 in the Windows app comes on a data channel (see rtcDc265). The video
  // transceiver below stays, for a PC or phone that sends H.264 or an older version there
  // (also when H.264 is chosen on a PC that can change codec while connected: it may go to H.265)
  const first=phone?(RTC_PCAP[rtcPhoneCap(cfg.phoneH265)]||RTC_PCAP.vs)[0]:RTC_VC[rtcPcCap(cfg,chosen())];
  const useDc=RTC_DC265&&(first==="h265"||!phone&&first==="h264"&&!!cfg.liveCodec&&(cfg.codecs||[]).includes("h265"));
  if(useDc){const vdc=pc.createDataChannel("video",{ordered:true});vdc.binaryType="arraybuffer";let vparts=[];
   const d=R.dc=rtcDc265(ms=>{R.dcMs=ms;if(!R.dcOn)return;vid.srcObject=ms;vid.play().catch(()=>{})},()=>send({t:"kf"}),()=>{R.video=false;vid.style.display="none";say(`This app could not decode the H.265 picture. Pick another video codec in the gear menu.`,true)});
   vdc.onmessage=e=>{const a=new Uint8Array(e.data);bytesIn+=a.length;vparts.push(a.subarray(1));if(a[0]===1)return;
    const all=new Uint8Array(vparts.reduce((s,p)=>s+p.length,0));let o=0;vparts.forEach(p=>{all.set(p,o);o+=p.length});vparts=[];d.feed(all)}}
  if(!phone){R.pad=pc.createDataChannel("pad",{ordered:false,maxRetransmits:0});R.pad.binaryType="arraybuffer";R.pad.onmessage=e=>{const d=new Uint8Array(e.data);if(d[0]===82&&d.length>=4)rtcRumble(d[1],d[2],d[3])}}
  // 0.7.6: the picture as H.264 video when the PC can encode it (JPEG pictures stay as the fallback)
  // 0.7.9: video only when chosen, or by default outside the Windows app (WebView2 froze on
  // some graphics drivers while decoding the PC's H.264, taking the whole app with it)
  const inApp=!!(window.chrome&&window.chrome.webview),cap=rtcPcCap(cfg,chosen()),vc=RTC_VC[cap]||"",wantVideo=!!cfg.videoOnly||!!vc||(!cap&&!inApp);
  // 0.9.3: AV1, VP9 or VP8 when chosen (and this PC offers it), else H.264
  const vwant=vc&&(cfg.codecs||["h264"]).includes(vc)?vc:"h264";R.vcodec=vwant;
  R.asked=phone?"":wantVideo?vwant:"jpeg";R.inUse=R.asked; // 0.9.4: what this window asked for; the PC's note says what it really sends
  // after 1.0.3: a phone's Fast capture comes on a video track too (the phone says what it really sends)
  const pcap=phone?(RTC_PCAP[rtcPhoneCap(cfg.phoneH265)]||RTC_PCAP.vs):null;
  if(pcap&&pcap[0]!=="jpeg"){R.asked=R.inUse=pcap[0];if(pc.addTransceiver){try{const tr=pc.addTransceiver("video",{direction:"recvonly"});const caps=RTCRtpReceiver.getCapabilities&&RTCRtpReceiver.getCapabilities("video");
   if(caps&&tr.setCodecPreferences){const re=pcap[0]==="h265"?/h265|hevc/i:/h264/i,h=caps.codecs.filter(c=>re.test(c.mimeType)),o=caps.codecs.filter(c=>!re.test(c.mimeType));if(h.length)tr.setCodecPreferences(h.concat(o))}}catch(e){}}}
  if(!phone&&wantVideo&&pc.addTransceiver){try{const tr=pc.addTransceiver("video",{direction:"recvonly"});const caps=RTCRtpReceiver.getCapabilities&&RTCRtpReceiver.getCapabilities("video");
   if(caps&&tr.setCodecPreferences){const re=RTC_MIME[vwant],h=caps.codecs.filter(c=>re.test(c.mimeType)),o=caps.codecs.filter(c=>!re.test(c.mimeType));if(h.length)tr.setCodecPreferences(h.concat(o))}}catch(e){}
   }
  // 1.0.2: the PC's sound on its own track (any codec, JPEG pictures too)
  if(sndOn&&pc.addTransceiver){try{pc.addTransceiver("audio",{direction:"recvonly"})}catch(e){}}
  pc.ontrack=e=>{if(e.track.kind==="audio"){aud.srcObject=new MediaStream([e.track]);sndShow();aud.play().then(()=>{R.sndBlocked=false;sndShow()}).catch(()=>{R.sndBlocked=true;sndShow()});return}
   R.trackMs=new MediaStream([e.track]);if(R.dcOn)return;vid.srcObject=R.trackMs;vid.play().catch(()=>{})};
  // 0.7.8: a connection that does not come up in 25 s is given up, and the keyboard and mouse
  // are given back to the app (it looked frozen while WebRTC kept trying)
  const giveUp=why=>{if(R.up||closed)return;R.dead=true;R.active=false;try{if(locked())document.exitPointerLock()}catch(_){}try{navigator.keyboard&&navigator.keyboard.unlock&&navigator.keyboard.unlock()}catch(_){}
   if(R.id&&!phone)api("/api/rtc/close","POST",{id:R.id},n.id).catch(()=>{});
   try{pc.close()}catch(_){}stEl.textContent="Failed";sayEnd(why,phone?"":` <button class="btn sm" type="button" data-rtcalt="${esc(n.id)}">Use Remote Desktop or VNC instead</button>`);
   const b=w.querySelector("[data-rtcalt]");if(b)b.onclick=()=>{close();ACT.rdp(n.id)}};
  R.giveUp=setTimeout(()=>giveUp(`The screen of ${esc(n.name)} did not connect within 25 seconds.`),25000);
  pc.onconnectionstatechange=()=>{const s=pc.connectionState;if(s==="failed"||s==="closed"){R.dead=true;clearTimeout(R.discT);R.discT=0}if(s==="connected"){clearTimeout(R.discT);R.discT=0;if(!R.up&&!R.held)scCard("go:4:Waiting for the picture…");R.up=true;R.upAt=R.upAt||Date.now();clearTimeout(R.giveUp);R.shareSync&&R.shareSync();if(tabs&&!R.held)tabs.up()}
   if(s==="failed"){clearTimeout(R.giveUp);giveUp(`No path to ${esc(n.name)} was found. At home this works directly; away from home, connect the Action Tunnel VPN, or check that the Cluster Master's router forwards UDP port ${(nodeById(S.site.nodes.find(x=>x.relay)?.id)||{}).port+4||47114} (UPnP does it when it is on).`);return}
   if(s==="disconnected"){stEl.textContent="Reconnecting…";if(!R.discT&&!closed)R.discT=setTimeout(()=>{R.discT=0;if(!closed&&!R.held&&pc.connectionState==="disconnected")refresh()},12000)}else if(s==="closed")stEl.textContent="Closed"};
  // 1.0.2: the PC's sound in stereo (a browser decodes Opus to mono unless its own offer asks for two channels)
  const gathered=rtcGathered(pc);
  {const o=await pc.createOffer();if(sndOn&&o.sdp)o.sdp=rtcStereo(o.sdp);await pc.setLocalDescription(o)}
  if(closed){try{pc.close()}catch(_){}return}
  await gathered;
  if(closed){try{pc.close()}catch(_){}return}
  const h264Mode=vwant==="h265"?(cap==="he"?"eco":"smooth"):vwant==="h264"?(cap==="vs"?"smooth":cap==="v"?"eco":""):""; // Auto: steady at the asked fps
  const offer=phone?api("/api/phonertc/offer","POST",{dev:phone,sdp:pc.localDescription.sdp,codec:pcap?pcap[0]:"jpeg",mode:pcap?pcap[1]:"",audio:sndOn,dc265:useDc}):api("/api/rtc/offer","POST",Object.assign({sdp:pc.localDescription.sdp,held:!!R.held,window:tab&&tab.win||0,monitor:+q.mon,direct,codec:R.vcodec||"h264",h264Mode,audio:sndOn,dc265:useDc,cursor:!(window.matchMedia&&matchMedia("(any-pointer:fine)").matches)},QF()),n.id);
  const a=await Promise.race([offer,new Promise((_,rej)=>setTimeout(()=>rej(new Error(`${n.name} did not answer the screen request within 20 seconds.`)),20000))]);R.id=a.id;R.dcOn=!!a.dc265;
  if(R.dcOn&&R.dcMs&&vid.srcObject!==R.dcMs){vid.srcObject=R.dcMs;vid.play().catch(()=>{})}
  if(closed){try{pc.close()}catch(_){}if(!phone)api("/api/rtc/close","POST",{id:R.id},n.id).catch(()=>{});return}
  if(phone)setTimeout(()=>{if(!closed)send(Object.assign({t:"q"},QF()))},1500);
  await pc.setRemoteDescription({type:"answer",sdp:a.sdp});
  if(closed){try{pc.close()}catch(_){}return}
  let lastTick=Date.now();
  R.t=setInterval(async()=>{if(closed){clearInterval(R.t);return}if(R.place)R.place();
   const now=Date.now(),slept=now-lastTick>10000;lastTick=now;
   if(slept){R.lastPic=now;if(R.up&&!R.held&&!R.dead&&pc.connectionState!=="connected"){refresh();return}}
   if(R.held){R.lastPic=now;bytesIn=0;frames=0;return}
   // 0.7.9: connected but no picture: say so and offer pictures instead of video
   if(R.up&&!R.dead&&!R.dark&&!R.stallTold&&!R.asking&&pc.connectionState==="connected"&&now-(R.lastPic||R.upAt||now)>12000){R.stallTold=true;if(!phone)send({t:"viewer",saw:"none"});
    say(`No picture from ${esc(n.name)} for 12 seconds. ${R.video?`<button class="btn sm" type="button" data-rtcjpeg="1">Retry with pictures (JPEG)</button>`:""} <button class="btn sm" type="button" data-rtcalt3="1">Use Remote Desktop or VNC</button>`,true);
    const bj=w.querySelector("[data-rtcjpeg]");if(bj)bj.onclick=()=>{if(phone){try{localStorage.setItem("at_rtcphone","p")}catch(e){}reopen();return}try{const v=JSON.parse(localStorage.getItem("at_rtc")||"{}");v.codec="p";localStorage.setItem("at_rtc",JSON.stringify(v))}catch(e){}reopen()};
    const ba=w.querySelector("[data-rtcalt3]");if(ba)ba.onclick=()=>{close();ACT.rdp(n.id)}}
   if(R.stallTold&&R.lastPic&&Date.now()-R.lastPic<3000){R.stallTold=false;msg.style.display="none"}const dt=(Date.now()-lastT)/1000;lastT=Date.now();let via="";
   try{const s=await pc.getStats();s.forEach(r=>{if(r.type==="candidate-pair"&&r.state==="succeeded"&&r.nominated){const l=s.get(r.localCandidateId);via=l&&l.candidateType==="relay"?"through the Cluster Master":"direct"}})}catch(e){}
   let vfps=null,vb=0;if(R.video){try{const s2=await pc.getStats();s2.forEach(r=>{if(r.type==="inbound-rtp"&&r.kind==="video"){vfps=r.framesPerSecond||0;vb=r.bytesReceived||0}})}catch(e){}}
   if(R.dcOn&&R.video){vfps=(R.dc.frames-(R.dcf||0))/dt;R.dcf=R.dc.frames;vb=null}
   if(vfps!=null&&vb!=null){const d=vb-(R.vb||0);R.vb=vb;bytesIn+=Math.max(0,d)}
   const shown=Math.round(vfps!=null?vfps:frames/dt);
   if(pc.connectionState==="connected"){const P=R.perf;let tip="",lim="";
    // 0.8.0: where the frames are lost: the PC (capture, encoding), the path, or this device
    if(P){const want=+P.want||0,sent=+P.sent||0,per=Math.max(+P.cap||0,R.video?(+P.enc||0):(+P.enc||0)/Math.max(1,Math.min(3,4)));
     if(want&&sent<want*0.8)lim=(+P.cap||0)>900/want?"held back by the PC's screen capture":(+P.enc||0)>2700/want?"held back by the PC's encoding":(+P.drop||0)>0?"held back by the network path":"the screen changed less often";
     else if(+P.drop>0)lim="held back by the network path";else if(sent&&shown<sent*0.75)lim="held back by this device's drawing";
     const cn=({h265:"H.265",h264:"H.264",av1:"AV1",vp9:"VP9",vp8:"VP8"})[P.codec]||"JPEG",ve=R.venc&&P.codec!=="jpeg"?", "+R.venc:"";
     tip=(P.via==="ffmpeg"?`Capture and encoding: ffmpeg on the PC (${cn}${ve}), ${P.path||""}${P.size?", "+P.size:""}\n`:P.via==="d3d11-mft"?`Capture and encoding: Desktop Duplication → GPU (${cn}${ve})${P.size?", "+P.size:""}\nCapture ${P.cap} ms · Encoding ${P.enc} ms a picture\n`:`Capture: ${P.via==="dxgi"?"Desktop Duplication":"GDI"}${P.why?" ("+P.why+")":""}, ${P.cap} ms a picture\nEncoding (${cn}${ve}): ${P.enc} ms a picture\n`)+`Sent ${P.sent} of ${want} a second, shown here ${shown}${+P.drop?"\nSkipped "+P.drop+" (the path was full)":""}`}
    const inUse=RTC_CN[R.video?R.vcodecOn||"h264":R.inUse||"jpeg"]||"JPEG pictures",off=R.asked&&R.asked!==(R.video?R.vcodecOn||"h264":R.inUse);
    tip=`In use: ${inUse}${R.video&&R.venc?" ("+R.venc+")":""}${off?" (asked for "+RTC_CN[R.asked]+")":""}`+(tip?"\n"+tip:"");
    stEl.textContent=`${via?via+" · ":""}${inUse}${off?" (asked for "+RTC_CN[R.asked]+")":""} · ${shown} fps${P&&P.sent!=null?" (sent "+Math.round(P.sent)+"/"+P.want+")":""} · ${bytes(bytesIn/dt)}/s${lim?" · "+lim:""}`;stEl.title=tip;perfEl.textContent=tip.replace(/\n/g," · ")}
   frames=0;bytesIn=0},2000);
 }catch(e){clearTimeout(R.giveUp);R.active=false;try{R.pc&&R.pc.close()}catch(_){}if(closed)return;sayEnd(esc(e.message),phone?"":` <button class="btn sm" type="button" data-rtcalt2="1">Use Remote Desktop or VNC instead</button>`);stEl.textContent="Failed";
  const b=w.querySelector("[data-rtcalt2]");if(b)b.onclick=()=>{close();ACT.rdp(n.id)}}})();return R}

// after 1.0.2: a controller's state for the PC's fast controller channel, in XInput's layout:
// [P][index][seq u16][buttons u16][LT][RT][LX LY RX RY i16, up positive][flags: 1 = unplugged] (20 bytes)
const RTC_PADBIT=[1<<12,1<<13,1<<14,1<<15,1<<8,1<<9,0,0,1<<5,1<<4,1<<6,1<<7,1<<0,1<<1,1<<2,1<<3,1<<10];
function rtcPadPacket(i,seq,g){const b=new ArrayBuffer(20),d=new DataView(b);d.setUint8(0,80);d.setUint8(1,i&3);d.setUint16(2,seq&65535,true);
 if(!g){d.setUint8(16,1);return b}
 const B=g.buttons,A=g.axes,s16=v=>{v=Math.max(-1,Math.min(1,+v||0));return Math.abs(v)<0.08?0:Math.round(v*32767)},t=k=>Math.round(Math.max(0,Math.min(1,B[k]?B[k].value:0))*255);let m=0;
 for(let k=0;k<RTC_PADBIT.length&&k<B.length;k++)if(RTC_PADBIT[k]&&(B[k].pressed||B[k].value>0.5))m|=RTC_PADBIT[k];
 d.setUint16(4,m,true);d.setUint8(6,t(6));d.setUint8(7,t(7));d.setInt16(8,s16(A[0]),true);d.setInt16(10,-s16(A[1]),true);d.setInt16(12,s16(A[2]),true);d.setInt16(14,-s16(A[3]),true);return b}
// a game made the controller rumble on the PC: [R][index][large][small]
function rtcRumble(i,large,small){const g=navigator.getGamepads&&navigator.getGamepads()[i],v=g&&g.vibrationActuator;if(!v)return;
 try{if(!large&&!small){v.reset&&v.reset();return}v.playEffect("dual-rumble",{startDelay:0,duration:1000,strongMagnitude:large/255,weakMagnitude:small/255}).catch(()=>{})}catch(_){}}

// Remote desktop links (guestdesk.go): someone without an account controls this PC for a while,
// with a one-time password. The password is shown once, when the link is made.
ACT.deskInvite=id=>{const n=nodeById(id);if(!n)return;dialog({title:"Invite to "+n.name,cancel:"Close",wide:true,body:'<div id="deskv"><p class="small muted"><span class="spin"></span> Loading…</p></div>',
 init:d=>{d.querySelector("#dform").addEventListener("submit",e=>e.preventDefault(),true);deskList(d.querySelector("#deskv"),id)}})};
async function deskList(box,id,err){let r;try{r=await api("/api/desk",undefined,undefined,id)}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const links=r.links||[],hrs=[[1,"1 hour"],[2,"2 hours"],[4,"4 hours"],[8,"8 hours"],[12,"12 hours"],[24,"24 hours"]];
 box.innerHTML=`<p class="small muted">Whoever opens the link and types the password sees this PC's screen and uses its mouse and keyboard, but not Action Tunnel. Send it only to someone you trust: they can do on the PC what you can without administrator rights.</p>
  ${r.ok&&!r.desktop?'<p class="small warn">Nobody is signed in to the PC, or its Action Tunnel app is not running: the link works once it is.</p>':""}
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:8px"><label class="f">Who it's for (optional)<input type="text" name="label" maxlength="60" placeholder="e.g. Sam"></label>
  <label class="f">Lasts<select name="hours">${hrs.map(h=>`<option value="${h[0]}">${h[1]}</option>`).join("")}</select></label>
  <label class="chk small" title="A free Cloudflare address for this link: no router port needed for the page"><input type="checkbox" name="tunnel"> Zero-account tunnel</label></div>
  <div class="row" style="margin-top:10px"><button class="btn pri" type="button" id="deskmk">${svg("link",16)}Make a link</button></div><p class="small crit${err?"":" hide"}" id="deskerr">${esc(err||"")}</p>
  ${links.length?`<h4 class="lbl" style="margin-top:14px">Links in force</h4><div class="col" style="gap:6px">${links.map(g=>`<div class="row nowrap trow" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell">${esc(g.label)}</span><span class="xs muted">${g.connected?esc(g.guest)+" is connected":g.used?"Used by "+esc(g.guest):"Not used yet"} · ends ${esc(when(g.exp))}</span></div>${g.url&&!g.used?`<button class="btn sm ghost" type="button" data-act="copy" data-arg="${esc(g.url)}">Copy link</button>`:""}<button class="btn sm ghost danger" type="button" data-deskend="${esc(g.id)}">End</button></div>`).join("")}</div>`:""}`;
 box.querySelectorAll("[data-deskend]").forEach(b=>b.onclick=async()=>{b.disabled=true;try{await api("/api/desk?link="+encodeURIComponent(b.dataset.deskend),"DELETE",undefined,id);deskList(box,id)}catch(e){deskList(box,id,e.message)}});
 box.querySelector("#deskmk").onclick=async e=>{const b=e.currentTarget,er=box.querySelector("#deskerr");b.disabled=true;b.lastChild.textContent="Making…";er.classList.add("hide");
  try{const tunnel=box.querySelector('[name="tunnel"]').checked,m=await api("/api/desk","POST",{label:box.querySelector('[name="label"]').value.trim(),hours:+box.querySelector('[name="hours"]').value,tunnel},id);
   if(!m.url&&qrOrigin())m.url=qrOrigin()+"/guest/desk?n="+encodeURIComponent(id)+"#"+m.token; // no internet address: this page's own (works at home)
   let qr="";try{qr=(await api("/api/site/qr?addr="+encodeURIComponent(m.url))).qr||""}catch(e){}
   box.innerHTML=`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap">${qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(qr))}" title="Enlarge"><img src="${esc(safeUrl(qr))}" width="200" height="200" alt="QR code of the link"></button>`:""}
    <div class="col grow" style="gap:8px;min-width:220px;flex-basis:300px"><h4>Link ready</h4>${copyField("Link",m.url,m.url)}${copyField("One-time password",m.password,m.password)}
    <p class="small">The password is shown only now and works once. The link ends ${esc(when(m.exp))}.</p>${m.warn?`<p class="small warn">${esc(m.warn)}</p>`:""}<p class="xs muted">Their browser may warn about the certificate the first time; they can continue.</p></div></div>
    <div class="row" style="margin-top:12px"><button class="btn sm ghost" type="button" id="deskback">All links</button></div>`;
   box.querySelector("#deskback").onclick=()=>deskList(box,id)}
  catch(x){er.textContent=x.message;er.classList.remove("hide");b.disabled=false;b.lastChild.textContent="Make a link"}}}
