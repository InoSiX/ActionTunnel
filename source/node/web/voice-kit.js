"use strict";
// ---------- Voice kit (0.9.5) ----------
// Shared by the app's voice (views-act.js) and the guest page (guest.html): playback with a
// volume (and a local mute) for each person, an echo guard, strong noise removal (RNNoise),
// latency, the right-click menu on people, and screen sharing (WebCodecs, over the voice
// connection, through the cluster's voice server).
const VK={prefs:{},gains:{},heardAt:0,rtt:0,srv:0,share:null,views:{},hidden:{},want:false,outVol:1,sinkId:"",errs:[]};
VK.noteErr=(src,msg)=>{try{VK.errs.push(`${new Date().toISOString()} [${src}] ${String(msg||"")}`);if(VK.errs.length>25)VK.errs.shift()}catch(_){}};
try{VK.prefs=JSON.parse(localStorage.getItem("at_vkp")||"{}")||{}}catch(e){}
// the settings of this browser: noise removal ("off" | "normal" | "strong") and the echo guard
VK.cfg=Object.assign({ns:"normal",echo:true,echoDb:14,shareSound:true,preview:true,shareQ:"m",shareFps:0,shareCodec:"h265",shareMode:"smooth",oneCodec:true,stay:true},(()=>{try{return JSON.parse(localStorage.getItem("at_vkc")||"{}")}catch(e){return {}}})());
// after 1.0.9: shares start at H.265, Smooth, 60 fps; what was saved before is moved to that once
if(!VK.cfg.v2){VK.cfg.v2=true;VK.cfg.shareFps=60}
VK.cfgSave=()=>{try{localStorage.setItem("at_vkc",JSON.stringify(VK.cfg))}catch(e){}};
VK.asset=p=>window.AT_BASE?window.AT_BASE+"?p=/assets/"+p:"/assets/"+p;
VK.esc=s=>String(s??"").replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"})[c]);
// chat text as safe HTML, with web addresses (http, https, www.) as links that open in a browser.
// Punctuation that only ends the sentence, or closes a bracket around the address, stays outside.
VK.links=t=>String(t??"").split(/((?:https?:\/\/|\bwww\.)[^\s<>"]+)/gi).map((p,i)=>{if(!(i%2))return VK.esc(p);
 let u=p,tail="";const n=c=>u.split(c).length-1;
 while(u&&(/[.,;:!?'*]$/.test(u)||u.endsWith(")")&&n(")")>n("(")||u.endsWith("]")&&n("]")>n("["))){tail=u.slice(-1)+tail;u=u.slice(0,-1)}
 if(/^(https?:\/\/|www\.)$/i.test(u))return VK.esc(p);
 return `<a class="chlink" href="${VK.esc(/^www\./i.test(u)?"https://"+u:u)}" target="_blank" rel="noopener noreferrer">${VK.esc(u)}</a>`+VK.esc(tail)}).join("");
(()=>{const st=document.createElement("style");st.textContent=".chlink{color:var(--accent,#5b8cff);text-decoration:underline;overflow-wrap:anywhere;pointer-events:auto}";document.head.appendChild(st)})();

// ---- each person's volume, kept by name (so it stays when they come back) ----
VK.k=n=>String(n||"").toLowerCase();
VK.vol=n=>{const p=VK.prefs[VK.k(n)];return p&&p.v!=null?+p.v:1};
VK.lmute=n=>!!(VK.prefs[VK.k(n)]||{}).m;
// the volume of the sound of their shared screen, apart from their voice
VK.svol=n=>{const p=VK.prefs[VK.k(n)];return p&&p.sv!=null?+p.sv:1};
VK.setPref=(n,o)=>{const k=VK.k(n),p=Object.assign(VK.prefs[k]||{},o);if((p.v==null||p.v===1)&&(p.sv==null||p.sv===1)&&!p.m)delete VK.prefs[k];else VK.prefs[k]=p;try{localStorage.setItem("at_vkp",JSON.stringify(VK.prefs))}catch(e){}VK.apply()};
// Everything heard goes through one point of its context. While the Play Together applet has the
// speakers for itself (VK.direct: where to hand the sound), no page can play: the sound then goes
// there in 10 ms pieces, and the context runs without a device.
VK.direct=null;VK.outs=[];
VK.out=ctx=>{let o=VK.outs.find(o=>o.ctx===ctx);if(!o){VK.outs=VK.outs.filter(o=>o.ctx.state!=="closed");o={ctx,bus:ctx.createGain(),tap:null};o.bus.connect(ctx.destination);VK.outs.push(o);if(VK.direct)VK.outRoute(o)}return o.bus};
VK.outRoute=async o=>{const {ctx,bus}=o;try{
 if(VK.direct){await ctx.audioWorklet.addModule(VK.asset("mumble-worklet.js"));if(!VK.direct||o.tap)return;
  const tap=o.tap=new AudioWorkletNode(ctx,"mix-tap",{numberOfInputs:1,numberOfOutputs:1,channelCount:2,channelCountMode:"explicit"});tap.port.onmessage=e=>{if(VK.direct)VK.direct(e.data)};
  bus.disconnect();bus.connect(tap);tap.connect(ctx.destination);await ctx.setSinkId({type:"none"})}
 else if(o.tap){const tap=o.tap;o.tap=null;bus.disconnect();tap.disconnect();tap.port.onmessage=null;bus.connect(ctx.destination);setTimeout(()=>{if(!VK.direct&&ctx.state==="suspended")ctx.resume().catch(()=>{})},1000);await ctx.setSinkId(VK.sinkId||"")}
 if(ctx.state==="suspended")ctx.resume().catch(()=>{})}catch(e){VK.noteErr("voice-direct",(e&&e.message)||e)}};
VK.setDirect=f=>{if(!!f===!!VK.direct)return;VK.direct=f||null;for(const o of VK.outs)VK.outRoute(o);
 // a voice that comes as a WebRTC track is only decoded while the browser has a device to play on:
 // meanwhile the voices come the other way, as Opus frames that are decoded here
 const u=VK.sfu;if(u.send){if(f)VK.sfuStop();else VK.sfuStart(u.send,u.o)}};
VK.gain=(ctx,s,name)=>{let x=VK.gains[s];if(!x||x.ctx!==ctx){const g=ctx.createGain();g.connect(VK.out(ctx));x=VK.gains[s]={g,ctx,name}}x.name=name;x.g.gain.value=(VK.lmute(name)?0:VK.vol(name))*(VK.outVol==null?1:VK.outVol);return x.g};
VK.apply=()=>{const ov=VK.outVol==null?1:VK.outVol;for(const s in VK.gains){const x=VK.gains[s];x.g.gain.value=(VK.lmute(x.name)?0:VK.vol(x.name))*ov}for(const s in VK.snd){const x=VK.snd[s];if(x.g){x.g.gain.value=(VK.sndOff[s]||VK.lmute(x.name)?0:VK.svol(x.name))*ov}}};
VK.setOutVol=v=>{VK.outVol=Math.max(0,Math.min(2,isNaN(+v)?1:+v));VK.apply()};
VK.setSink=id=>{VK.sinkId=id||"";if(!VK.direct&&VK.sctx&&VK.sctx.setSinkId)VK.sctx.setSinkId(VK.sinkId).catch(()=>{})};
// set their screen's sound, turn it back on if it was off, and keep its tile in step
VK.screenVol=(name,v)=>{const u=VK.sharer(name);if(u){VK.sndOff[u.session]=v<=0;if(v<=0)VK.sndDrop(String(u.session));const el=VK.views[u.session]&&VK.views[u.session].el,sl=el&&el.querySelector('[data-vk="svol"]'),bt=el&&el.querySelector('[data-vk="snd"]');if(sl)sl.value=Math.round(v*100);if(bt)bt.textContent=v<=0?"🔇":"🔊"}VK.unlock();VK.setPref(name,{sv:v})};
VK.unlock=()=>{if(VK.sctx&&VK.sctx.state==="suspended")VK.sctx.resume().catch(()=>{})};
// how much of each person's voice is held in reserve. It starts at 50 ms, grows each time their
// audio arrives too late to play on time, and shrinks again while it arrives steadily.
VK.jit={};VK.late=0;VK.dropped=0;
VK.jitMin=0.05;VK.jitMax=0.3;
VK.jitOf=s=>VK.jit[s]||(VK.jit[s]={res:VK.jitMin,at:0,calm:0,ended:false,fresh:true});
// a packet arrived; last marks the end of what they were saying, so the gap after it is not lateness
VK.arrive=(s,last)=>{const j=VK.jitOf(s);if(j.ended)j.fresh=true;j.ended=!!last};
// when to play a piece of dur seconds, given the end of what is queued; -1: too far behind, drop it
VK.slot=(s,queued,now,dur)=>{const j=VK.jitOf(s),gap=now-j.at;j.at=now;let t=queued||0;
 if(t<now+0.005){ // nothing left to play: a new sentence, or this piece is late
  if(!j.fresh&&gap<1){j.res=Math.min(VK.jitMax,j.res+0.06);VK.late++;j.calm=0}
  t=now+j.res}
 else if(t>now+j.res+0.4){VK.dropped++;return -1} // a burst after a stall: stay close to live
 else{j.calm+=dur;if(j.calm>=10){j.calm=0;j.res=Math.max(VK.jitMin,j.res-0.02)}}
 j.fresh=false;return t};
// the reserve now held, in ms (the largest among the people heard)
VK.reserve=()=>Math.round(1000*Math.max(VK.jitMin,...Object.values(VK.jit).map(j=>j.res)));
// a decoded 20 ms of someone's voice, played in order after what is already queued for them
VK.play=(ctx,s,name,a,next)=>{const n=a.numberOfFrames,buf=ctx.createBuffer(1,n,a.sampleRate),ch=new Float32Array(n);
 try{a.copyTo(ch,{planeIndex:0,format:"f32-planar"})}catch(e){try{a.copyTo(ch,{planeIndex:0})}catch(_){a.close();return}}a.close();buf.copyToChannel(ch,0);
 const src=ctx.createBufferSource();src.buffer=buf;src.connect(VK.gain(ctx,s,name));const now=ctx.currentTime;const t=VK.slot(s,next[s],now,buf.duration);if(t<0)return;src.start(t);next[s]=t+buf.duration;
 // the echo guard: until what is playing ends (and a moment), the open microphone needs a louder voice
 if(!VK.lmute(name)&&VK.vol(name)>0)VK.heardAt=Math.max(VK.heardAt,Date.now()+(t+buf.duration-now)*1000+250)};
// how much louder (dB) a voice must be to open the open microphone right now
VK.guard=()=>VK.cfg.echo&&Date.now()<VK.heardAt?(+VK.cfg.echoDb||14):0;

// ---- the microphone: browser echo cancellation, noise suppression and level, a low cut,
// and (strong noise removal) RNNoise, before the 20 ms pieces are taken ----
VK.audioIn=dev=>{const own=VK.ownEcho,a={echoCancellation:!own,noiseSuppression:!own&&VK.cfg.ns==="normal",autoGainControl:!own,channelCount:1};if(dev)a.deviceId={exact:dev};return a};
// While another program plays the sound (the Play Together applet), the browser cannot take it out of the
// microphone. That program then says what it plays (VK.echoRef), and sound-echo.js takes it out.
VK.ownEcho=false;VK.echoW=null;VK.canOwnEcho=()=>typeof MediaStreamTrackProcessor!=="undefined"&&typeof MediaStreamTrackGenerator!=="undefined";
VK.echoRef=b=>{if(VK.echoW)VK.echoW.postMessage({ref:b},[b])};
VK.echoOff=()=>{if(VK.echoW)VK.echoW.terminate();VK.echoW=null};
VK.echoMic=stream=>{VK.echoOff();if(!VK.ownEcho)return stream;try{const from=new MediaStreamTrackProcessor({track:stream.getAudioTracks()[0]}).readable,gen=new MediaStreamTrackGenerator({kind:"audio"}),to=gen.writable,w=VK.echoW=new Worker(VK.asset("sound-echo.js"));
 w.postMessage({from,to},[from,to]);return new MediaStream([gen])}catch(e){VK.noteErr("voice-echo",(e&&e.message)||e);VK.echoOff();return stream}};
// Per-user Bluetooth HFP detection (local hint only; never affects anyone else's audio quality)
VK.btMicWarn=stream=>{try{const t=stream&&stream.getAudioTracks&&stream.getAudioTracks()[0];if(!t)return "";const st=(t.getSettings&&t.getSettings())||{},lbl=String(t.label||"");if((st.sampleRate&&st.sampleRate<=16000)||/hands[- ]?free|\bhfp\b|\bsco\b/i.test(lbl))return "Your microphone looks like a Bluetooth headset in call mode ("+(st.sampleRate?Math.round(st.sampleRate/1000)+" kHz":"narrowband")+"). Using a separate mic keeps full-quality audio on your headphones."}catch(_){}return ""};
VK.nsLoad=async ctx=>{try{if(!VK.wasm){const simd=WebAssembly.validate(new Uint8Array([0,97,115,109,1,0,0,0,1,5,1,96,0,1,123,3,2,1,0,10,10,1,8,0,65,0,253,15,253,98,11]));
  const r=await fetch(VK.asset(simd?"rnnoise_simd.wasm":"rnnoise.wasm"));if(!r.ok)throw new Error("noise removal could not load");VK.wasm=await r.arrayBuffer()}
 if(VK.nsCtx!==ctx){await ctx.audioWorklet.addModule(VK.asset("rnnoise-worklet.js"));VK.nsCtx=ctx}return true}catch(e){console.warn("RNNoise",e);return false}};
// src → low cut (80 Hz: rumble, desk knocks) → RNNoise (strong) → the capture node; returns what to disconnect
VK.micChain=async(ctx,stream,capture)=>{const src=ctx.createMediaStreamSource(stream),hp=ctx.createBiquadFilter();hp.type="highpass";hp.frequency.value=80;src.connect(hp);let last=hp,rn=null;
 if((VK.cfg.ns==="strong"||VK.ownEcho&&VK.cfg.ns!=="off")&&await VK.nsLoad(ctx)){try{rn=new AudioWorkletNode(ctx,"@sapphi-red/web-noise-suppressor/rnnoise",{processorOptions:{maxChannels:1,wasmBinary:VK.wasm.slice(0)}});last.connect(rn);last=rn}catch(e){console.warn(e)}}
 last.connect(capture);return {src,hp,rn,disconnect(){try{src.disconnect()}catch(e){}try{hp.disconnect()}catch(e){}if(rn){try{rn.port.postMessage("destroy");rn.disconnect()}catch(e){}}}}};
// the settings above, as fields for a settings dialog (ids vkns, vkecho).
// opt.noShare omits screen-share settings (for activities like Watch Together where sharing isn't available).
VK.cfgHTML=opt=>{const noShare=!!(opt&&opt.noShare);return (VK.isMobile()&&!noShare?`<label class="vkchk"><input type="checkbox" id="vkstay"${VK.cfg.stay!==false?" checked":""}> Stay connected when you leave this page (keeps the microphone ready; nothing is sent unless you talk)</label>`:"")+`<label class="fld vkf"><span>Noise removal</span><select id="vkns"><option value="off"${VK.cfg.ns==="off"?" selected":""}>Off</option><option value="normal"${VK.cfg.ns==="normal"?" selected":""}>Normal (the browser's own)</option><option value="strong"${VK.cfg.ns==="strong"?" selected":""}>Strong (RNNoise: keyboards, fans, background talk)</option></select></label>
 <label class="vkchk"><input type="checkbox" id="vkecho"${VK.cfg.echo?" checked":""}> Echo guard: while others are heard, the open microphone needs a louder voice, so their voice coming back from your speakers is not sent back to them</label>`+(noShare?"":`
 <label class="vkchk"><input type="checkbox" id="vkssnd"${VK.cfg.shareSound?" checked":""}> Send the sound of what I share (the voice chat itself is always left out, so nobody hears an echo)</label>
 ${VK.isMobile()?"":`<label class="fld"><span>Quality of what I share</span><select id="vkshq">${[["l","Low (slow connection)"],["m","Medium"],["h","High (sharpest, uses the most upload)"],["f","Full resolution (up to 4K)"]].map(o=>`<option value="${o[0]}"${VK.cfg.shareQ===o[0]?" selected":""}>${o[1]}</option>`).join("")}</select></label>
 <label class="fld"><span>Frames per second I share</span><select id="vkshf"><option value="0">Auto</option>${[10,15,20,30,45,60].map(f=>`<option value="${f}"${+VK.cfg.shareFps===f?" selected":""}>${f} fps${f===30?" (games, video)":""}</option>`).join("")}</select></label>`}
 <label class="vkchk"><input type="checkbox" id="vksprev"${VK.cfg.preview?" checked":""}> Show a small preview of what I share</label>`)};
// ---- staying connected on phones ----
// A phone's browser puts a page to sleep once it is left, unless the page is using the
// microphone. So in voice the microphone is held open (nothing is sent unless you talk),
// and coming back checks that the connection is still alive.
VK.keeps=()=>VK.cfg.stay!==false&&VK.isMobile();
VK.held=null;
VK.session=t=>{try{if(navigator.audioSession)navigator.audioSession.type=t}catch(e){}};
VK.micLive=s=>!!s&&s.getAudioTracks().some(t=>t.readyState==="live"&&!t.muted);
// the chosen microphone, or the default one when that is not connected (micFell says so once)
VK.micOpen=async(c,dev)=>{VK.micFell="";
 try{return await navigator.mediaDevices.getUserMedia({audio:c})}
 catch(e){if(!dev||(e.name!=="OverconstrainedError"&&e.name!=="NotFoundError"))throw e;
  const s=await navigator.mediaDevices.getUserMedia({audio:VK.audioIn("")});
  VK.micFell="Your saved microphone isn't connected. Using the default microphone.";return s}};
// why a microphone failed, in words (some of the browser's errors carry no message)
VK.micWhy=e=>e.name==="NotAllowedError"?"the browser was not allowed to use it":e.name==="NotFoundError"||e.name==="OverconstrainedError"?"no microphone is connected":e.name==="NotReadableError"?"another program may be using it":e.message||e.name||"unknown error";
// the microphone for dev; keep: hold it open after use (one stream: iPhones mute an earlier one)
VK.micGet=async(dev,keep)=>{const c=VK.audioIn(dev),key=JSON.stringify(c);
 if(VK.heldP)await VK.heldP.catch(()=>{});
 if(VK.held&&VK.heldKey===key&&VK.micLive(VK.held))return VK.held;
 VK.micRelease();
 const p=VK.micOpen(c,dev);
 if(!keep)return p;
 VK.heldP=p;try{const s=await p;VK.held=s;VK.heldKey=key;return s}finally{VK.heldP=null}};
VK.micStop=s=>{if(!s||(s===VK.held&&VK.keeps()))return;s.getTracks().forEach(t=>t.stop());if(s===VK.held)VK.held=null};
VK.micRelease=()=>{const s=VK.held;VK.held=null;if(s)s.getTracks().forEach(t=>t.stop());VK.session("auto")};
// on joining; without the microphone, iPhones are at least asked to keep playing
VK.micHold=async dev=>{if(!VK.keeps())return;try{await VK.micGet(dev,true)}catch(e){VK.session("playback")}};
// back on the page: a connection the phone cut may still look open, so ping it and wait
VK.probe=(ws,send,dead)=>{if(!ws||ws.readyState!==1)return;const t=Date.now();send({t:"ping",ts:performance.now(),rtt:Math.round(VK.rtt)});
 setTimeout(()=>{if((ws.seen||0)<t&&ws.readyState<2)dead()},4000)};
VK.cfgRead=d=>{const st=d.querySelector("#vkstay");if(st)VK.cfg.stay=st.checked;const n=d.querySelector("#vkns"),e=d.querySelector("#vkecho"),ss=d.querySelector("#vkssnd"),sp=d.querySelector("#vksprev"),sq=d.querySelector("#vkshq"),sf=d.querySelector("#vkshf"),was=VK.cfg.shareQ+"/"+VK.cfg.shareFps;if(sq)VK.cfg.shareQ=sq.value;if(sf)VK.cfg.shareFps=+sf.value;if(n)VK.cfg.ns=n.value;if(e)VK.cfg.echo=e.checked;if(ss)VK.cfg.shareSound=ss.checked;if(sp)VK.cfg.preview=sp.checked;VK.cfgSave();if(was!==VK.cfg.shareQ+"/"+VK.cfg.shareFps)VK.shareApply()};

// ---- latency: page to the device it is connected to (timed here), plus that device to the
// voice server (it tells us) ----
// a few quick pings on joining, then one every 5 s. The number shown is the middle one of the last
// five, so one slow answer (while the page is still loading, say) does not linger in it.
VK.pings=[];VK.pingLog=[];VK.pingQuick=[];
VK.pingStart=send=>{VK.pingEnd();VK.jit={};VK.late=VK.dropped=0;VK.pings=[];let told=0,toldD=0;
 const go=()=>{const late=VK.late-told,drop=VK.dropped-toldD;told=VK.late;toldD=VK.dropped;
  send({t:"ping",ts:performance.now(),rtt:Math.round(VK.rtt),late,drop,hold:VK.reserve(),via:VK.udpState()});VK.udpRetry()};
 VK.pingT=setInterval(go,5000);VK.pingQuick=[300,1300,2300,3300].map(ms=>setTimeout(go,ms))};
VK.pingEnd=()=>{clearInterval(VK.pingT);VK.pingQuick.forEach(clearTimeout)};
VK.pingStop=()=>{VK.pingEnd();VK.pings=[];VK.rtt=VK.srv=0};
VK.pong=d=>{VK.pings=VK.pings.concat(d).slice(-5);const a=[...VK.pings].sort((x,y)=>x-y);VK.rtt=a[(a.length-1)>>1];
 VK.pingLog=VK.pingLog.concat(new Date().toISOString().slice(11,19)+" "+Math.round(d)+" ms, "+VK.udpState()+", late "+VK.late+", dropped "+VK.dropped).slice(-60)};
// kickBox: the person who was removed gets a large box that stays until they press OK (a toast or a
// small line was easy to miss). Its own <dialog>, so it works on every page and over full screen.
// open(true/false) lets the room-voice frame grow while it shows.
VK.kickBox=(title,detail,open)=>{let d=document.getElementById("kickbox");if(d)d.remove();d=document.createElement("dialog");d.id="kickbox";d.setAttribute("role","alertdialog");d.setAttribute("aria-label",title);
 d.style.cssText="box-sizing:border-box;width:min(640px,94vw);max-width:94vw;max-height:94vh;overflow:auto;padding:28px 24px;border:3px solid #e5484d;border-radius:16px;background:var(--surface,#1c1f26);color:var(--text,#f2f2f2);text-align:center;box-shadow:0 20px 70px rgba(0,0,0,.6)";
 const el=(tag,text,css)=>{const x=document.createElement(tag);x.textContent=text;x.style.cssText=css;d.appendChild(x);return x};
 el("div","\u26A0","font-size:52px;line-height:1;color:#e5484d");el("div",title,"font-size:clamp(22px,5vw,32px);font-weight:700;line-height:1.25;margin:12px 0 0");
 if(detail)el("div",detail,"font-size:18px;line-height:1.4;margin:12px 0 0;overflow-wrap:anywhere");
 const b=el("button","OK","font:inherit;font-size:18px;font-weight:700;margin-top:22px;min-width:180px;min-height:52px;border:0;border-radius:12px;background:#e5484d;color:#fff;cursor:pointer");b.type="button";b.onclick=()=>d.close();
 d.addEventListener("close",()=>{d.remove();if(open&&!document.getElementById("kickbox"))open(false)});
 document.body.appendChild(d);if(open)open(true);d.showModal();b.focus()};
VK.kickVoice=(m,open)=>VK.kickBox("You were removed from voice",[m.by?"By "+m.by:"",m.reason?"Reason: "+m.reason:""].filter(Boolean).join(" \u00B7 "),open);
// userGone when someone was removed (not just left): the line everyone reads; "" for a plain leave
VK.gone=(m,name,me)=>m.by||m.reason?(me?"You were":name+" was")+" removed from voice"+(m.by?" by "+m.by:"")+(m.reason?": "+m.reason:""):"";
// Optional standalone Windows desktop applet (ActionTunnelApplet.exe).
// Strictly hidden on non-Windows browsers (macOS, Linux, ChromeOS, mobile) and when already running inside WebView2/the applet.
VK.canOfferApplet=()=>{if(VK.isMobile()||window.ATApplet||(window.chrome&&window.chrome.webview))return false;const p=(navigator.userAgentData&&navigator.userAgentData.platform)||"";if(p)return /^Windows$/i.test(p);const ua=navigator.userAgent||"",plat=navigator.platform||"";return /Windows NT/i.test(ua)&&/^Win/i.test(plat)&&!/Android|iPhone|iPad|iPod|CrOS|Linux|Macintosh|X11/i.test(ua)};
VK.appletLinks=(pageUrl)=>{const u=pageUrl||location.href;return {open:"actiontunnel-applet://open?url="+encodeURIComponent(u),dl:"/guest/applet/ActionTunnelApplet.exe"+new URL(u).search}};
VK.appletIcon={
  desk:`<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/></svg>`,
  open:`<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" y1="14" x2="21" y2="3"/></svg>`,
  dl:`<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>`
};
VK.appletBenefitsHTML=(noPad)=>`<ul class="at-ap-list"><li><span>✓</span><div><b>Its own window</b><br>Stays apart from your browser tabs</div></li><li><span>✓</span><div><b>No tab throttling</b><br>Steady audio in background</div></li><li><span>✓</span><div>${noPad?"<b>Full screen</b><br>F11 covers the whole monitor":"<b>Native controllers</b><br>Direct gamepad input for Play"}</div></li><li><span>✓</span><div><b>No install required</b><br>Single portable .exe file</div></li></ul>`;
VK.appletHintHTML=(pageUrl,noPad)=>{if(!VK.canOfferApplet())return "";const l=VK.appletLinks(pageUrl);return `<div class="at-ap-card"><div class="at-ap-hd"><div class="at-ap-title">${VK.appletIcon.desk}<span>Better on Windows with the desktop applet</span></div><span class="at-ap-badge">Optional</span></div>${VK.appletBenefitsHTML(noPad)}<div class="at-ap-acts"><a class="btn sm soft" href="${VK.esc(l.open)}">${VK.appletIcon.open} Open in Applet</a><a class="btn sm" href="${VK.esc(l.dl)}" download="ActionTunnelApplet.exe">${VK.appletIcon.dl} Download .exe</a></div><p class="at-ap-note">Already downloaded? Click <b>Open in Applet</b> to launch straight in.</p></div>`};
VK.appletSwitchDialog=(pageUrl,onLeave,watch)=>{if(!VK.canOfferApplet())return;const l=VK.appletLinks(pageUrl);const bg=document.createElement("div");bg.className="dlg";
 bg.innerHTML=`<div><div class="row"><div class="row grow" style="gap:7px">${VK.appletIcon.desk}<h2 style="font-size:16px;margin:0">Switch to Desktop Applet?</h2></div><button type="button" class="btn sm" data-ap-close aria-label="Close">×</button></div><p class="small muted" style="margin:0">This will <b>${watch?"leave the room in this browser":"leave your browser voice session"}</b> and open this exact room in <b>ActionTunnelApplet</b> so you don't appear twice.</p><div class="at-ap-box">${VK.appletBenefitsHTML(watch)}</div><div style="display:flex;flex-direction:column;gap:8px"><button type="button" class="btn pri" data-ap-go style="width:100%">Leave Browser &amp; Open in Applet</button><div class="row" style="gap:8px"><a class="btn grow" href="${VK.esc(l.dl)}" download="ActionTunnelApplet.exe" style="text-decoration:none">${VK.appletIcon.dl} Download .exe</a><button type="button" class="btn grow" data-ap-close>Stay in Browser</button></div></div><p class="xs muted" style="margin:0;text-align:center">Don't have the applet yet? Download the portable <code>.exe</code> first, run it once, then click <b>Open in Applet</b>.</p></div>`;
 const close=()=>{removeEventListener("keydown",onKey);bg.remove()};
 const onKey=e=>{if(e.key==="Escape")close()};
 addEventListener("keydown",onKey);
 bg.onclick=e=>{if(e.target===bg||e.target.closest("[data-ap-close]"))close()};
 bg.querySelector("[data-ap-go]").onclick=()=>{close();if(onLeave)onLeave();location.href=l.open};
 document.body.appendChild(bg)};

// How the microphone is encoded. Opus puts a rough copy of each 20 ms piece inside the next one
// (in-band FEC), so a piece lost on the way can be rebuilt by the listener's WebRTC track.
VK.micCodec={codec:"opus",sampleRate:48000,numberOfChannels:1,bitrate:40000,opus:{frameDuration:20000,application:"voip",useinbandfec:true,packetlossperc:15}};

// ---- WebRTC UDP voice transport (optional fast path with silent TCP/WS fallback) ----
// Signaling rides on the existing WebSocket (works through zero-account tunnels too).
// When the unordered, never-retransmitted "voice" DataChannel opens, 20 ms Opus frames
// flow over UDP; if UDP/TURN is blocked, voice stays silently on WebSocket/TCP.
VK.udp={pc:null,dc:null,open:false,gen:0};
VK.udpStop=()=>{VK.sfuStop();VK.sfu.send=null;const u=VK.udp;u.gen++;u.open=false;const d=u.dc,p=u.pc;u.dc=u.pc=null;try{d&&d.close()}catch(_){}try{p&&p.close()}catch(_){}};
VK.udpStart=async(send,onFrame,sfu)=>{VK.udpStop();if(typeof RTCPeerConnection==="undefined")return;
 if(sfu)VK.sfuStart(send,sfu);
 const g=VK.udp.gen;
 try{const pc=new RTCPeerConnection({iceServers:[{urls:["stun:stun.cloudflare.com:3478","stun:stun.l.google.com:19302"]}]});
  const dc=pc.createDataChannel("voice",{ordered:false,maxRetransmits:0});dc.binaryType="arraybuffer";
  VK.udp.pc=pc;VK.udp.dc=dc;
  dc.onopen=()=>{if(VK.udp.gen!==g)return;VK.udp.open=true};
  dc.onclose=()=>{if(VK.udp.gen!==g)return;VK.udp.open=false};
  dc.onerror=()=>{if(VK.udp.gen!==g)return;VK.udp.open=false};
  dc.onmessage=ev=>{if(VK.udp.gen!==g||typeof ev.data==="string")return;const b=new Uint8Array(ev.data);if(onFrame)onFrame(b)};
  pc.onconnectionstatechange=()=>{if(VK.udp.gen!==g)return;if(pc.connectionState==="failed"||pc.connectionState==="closed"||pc.connectionState==="disconnected")VK.udp.open=false};
  const off=await pc.createOffer();await pc.setLocalDescription(off);
  await new Promise(res=>{if(pc.iceGatheringState==="complete")return res();const t=setTimeout(res,1200);const done=()=>{if(pc.iceGatheringState==="complete"){clearTimeout(t);pc.removeEventListener("icegatheringstatechange",done);res()}};pc.addEventListener("icegatheringstatechange",done)});
  if(VK.udp.gen!==g||!pc.localDescription)return;
  send({t:"vrtc",sdp:pc.localDescription.sdp});
 }catch(e){if(VK.udp.gen===g)VK.udpStop()}};
VK.udpAnswer=async m=>{const u=VK.udp;if(!u.pc||!m||!m.sdp)return;try{await u.pc.setRemoteDescription({type:"answer",sdp:m.sdp})}catch(_){VK.udpStop()}};
VK.udpSend=d=>{if(VK.sfuSend(d))return true;const u=VK.udp;if(u.open&&u.dc&&u.dc.readyState==="open"){try{u.dc.send(d);return true}catch(_){u.open=false}}return false};
VK.udpState=()=>VK.sfu.open?"webrtc":VK.udp.open?"udp":"tcp";
// A call that ended up on TCP stays choppy for as long as the line is bad, and nothing moved it
// back but leaving and joining again. So UDP is tried again: after 15 s, then less and less
// often, up to every 5 minutes. Voice keeps going over TCP meanwhile.
VK.redo={at:0,wait:15000};
VK.udpRetry=(now=Date.now())=>{const r=VK.redo,u=VK.sfu;
 if(!u.send||VK.direct||VK.sfu.open){r.at=0;r.wait=15000;return false}
 if(!r.at){r.at=now+r.wait;return false}
 if(now<r.at)return false;
 r.wait=Math.min(300000,r.wait*2);r.at=now+r.wait;
 const send=u.send,o=u.o;VK.sfuStop();VK.sfuStart(send,o,true);return true};

// ---- voice over WebRTC straight from the voice server (voice_sfu.go) ----
// Each person heard arrives as an audio track of their own, so the browser's jitter buffer and
// loss concealment do the timing; our microphone frames go up a data channel on the same
// connection. Only Action Tunnel's own server answers. Until it does, and whenever the
// connection is away, voice goes the other ways below.
// o: {ctx():AudioContext, name(session), talk(header): someone is speaking}
VK.sfu={pc:null,dc:null,open:false,gen:0,seq:0,slots:[],who:[],o:null,tries:0};
VK.sfuStop=()=>{const u=VK.sfu;u.gen++;u.open=false;clearTimeout(u.retry);
 for(const sl of u.slots){if(!sl)continue;try{sl.src&&sl.src.disconnect()}catch(_){}sl.el.srcObject=null}u.slots=[];u.who=[];
 const p=u.pc;u.pc=u.dc=null;try{p&&p.close()}catch(_){}};
VK.sfuStart=async(send,o,again)=>{const u=VK.sfu;if(!again)u.tries=0;const g=u.gen;u.o=o;u.send=send;if(VK.direct)return;
 try{const pc=new RTCPeerConnection({iceServers:[{urls:["stun:stun.cloudflare.com:3478","stun:stun.l.google.com:19302"]}]});u.pc=pc;
  const dc=u.dc=pc.createDataChannel("voice",{ordered:false,maxRetransmits:0});
  for(let i=0;i<12;i++)pc.addTransceiver("audio",{direction:"recvonly"});
  pc.ontrack=ev=>{if(u.gen!==g)return;const id=ev.streams&&ev.streams[0]&&ev.streams[0].id||"",n=/^slot(\d+)$/.exec(id);if(!n)return;
   const i=+n[1],stream=new MediaStream([ev.track]),el=new Audio();
   // the browser only feeds a remote track to the audio graph while an element plays it
   el.muted=true;el.srcObject=stream;el.play().catch(()=>{});
   u.slots[i]={el,stream,src:null};VK.sfuWire(i)};
  pc.onconnectionstatechange=()=>{if(u.gen!==g)return;u.open=pc.connectionState==="connected";
   if(pc.connectionState==="failed"){VK.sfuStop();if(++u.tries<=3){const g2=u.gen;u.retry=setTimeout(()=>{if(u.gen===g2)VK.sfuStart(send,o,true)},3000*u.tries)}}};
  const off=await pc.createOffer();await pc.setLocalDescription(off);
  await new Promise(res=>{if(pc.iceGatheringState==="complete")return res();const t=setTimeout(res,1200);pc.addEventListener("icegatheringstatechange",()=>{if(pc.iceGatheringState==="complete"){clearTimeout(t);res()}})});
  if(u.gen!==g||!pc.localDescription)return;
  send({t:"vsfu",sdp:pc.localDescription.sdp});
 }catch(e){if(u.gen===g){VK.noteErr("voice-webrtc",(e&&e.message)||e);VK.sfuStop()}}};
// connects a slot's track to the volume of the person it carries now
VK.sfuWire=i=>{const u=VK.sfu,sl=u.slots[i];if(!sl||!u.o)return;const ctx=u.o.ctx();if(!ctx)return;
 try{if(!sl.src)sl.src=ctx.createMediaStreamSource(sl.stream);
  const s=u.who[i],to=s?VK.gain(ctx,s,u.o.name(s)):null;
  if(to!==sl.to){sl.src.disconnect();if(to)sl.src.connect(to);sl.to=to}}catch(e){VK.noteErr("voice-webrtc",(e&&e.message)||e)}};
VK.sfuMsg=m=>{const u=VK.sfu;if(!u.pc)return;
 if(m.k==="answer"){u.pc.setRemoteDescription({type:"answer",sdp:m.sdp}).catch(e=>{VK.noteErr("voice-webrtc",(e&&e.message)||e);VK.sfuStop()});return}
 if(m.k==="slot"){u.who[m.i]=m.s;VK.sfuWire(m.i);return} // may come before the track itself
 if(m.k==="talk"){u.who.forEach((s,i)=>{if(s===m.s)VK.sfuWire(i)});
  const name=u.o.name(m.s);if(!VK.lmute(name)&&VK.vol(name)>0)VK.heardAt=Math.max(VK.heardAt,Date.now()+450);
  const h=new Uint8Array(5);new DataView(h.buffer).setUint32(0,m.s);u.o.talk(h)}};
// a microphone frame ([last][Opus]), numbered so that a lost one leaves its gap
VK.sfuSend=d=>{const u=VK.sfu;if(!u.open||!u.dc||u.dc.readyState!=="open")return false;
 const p=new Uint8Array(d.length+2),n=u.seq=(u.seq+1)&0xffff;p[0]=d[0];p[1]=n>>8;p[2]=n&255;p.set(d.subarray(1),3);
 try{u.dc.send(p);return true}catch(_){u.open=false;return false}};

VK.onMsg=m=>{if(m.t==="pong"&&m.ts){const d=performance.now()-m.ts;if(d>=0&&d<60000)VK.pong(d);return true}if(m.t==="vpub"){VK.pubMsg(m);return true}if(m.t==="lat"){VK.srv=+m.server||0;return true}if(m.t==="vrtc"){VK.udpAnswer(m);return true}if(m.t==="vsfu"){VK.sfuMsg(m);return true}if(m.t==="vvrtc"||m.t==="vsig"){VK.vrtcAnswer(m);return true}if(m.t==="vsig_end"){VK.vrtcRedo(m.session);return true}if(m.t==="vstats"){VK.statsIn(m.session,m.s);return true}if(m.t==="vcodec"){VK.shareHevc(!!m.hevc,!!m.mixed);VK.shareIdle(!!m.idle);return true}if(m.t==="vkey"){if(VK.share){VK.share.asked=(VK.share.asked||0)+1;VK.share.key=true;if(VK.share.native&&VK.canNativeShare())try{window.chrome.webview.postMessage("vshare:key")}catch(_){}}return true}return false};
VK.myLat=()=>VK.rtt||VK.srv?Math.round(VK.rtt+VK.srv):0;
VK.latCls=ms=>ms<100?"good":ms<250?"warn":"crit";
VK.latHTML=ms=>ms?`<span class="vklat ${VK.latCls(ms)}" title="Latency: ${ms} ms">${ms} ms</span>`:"";

// ---- marks next to a name: push to talk, sharing the screen, latency ----
VK.viaHTML=v=>v==="udp"?`<span class="vkpill" title="Voice goes over UDP (direct, the good way)">UDP</span>`:v==="tcp"?`<span class="vkpill vktcp" title="Voice goes over TCP: it can get choppy on a poor connection">TCP</span>`:"";
VK.marks=u=>VK.viaHTML(u.via)+(u.ptt?`<span class="vkpill" title="Talks by push to talk">PTT</span>`:"")+(u.share?`<span class="vkpill vkscr" title="Sharing their ${u.cam?"webcam":"screen"}">${u.cam?"Webcam":"Screen"}</span>`:"")+VK.latHTML(+u.latency||0);

// what a person shares, as words for their picture
VK.what=u=>u&&u.cam?"webcam":"screen";

// ---- the right-click menu on a person ----
// items: {label, fn, cls} · null (a line) · {vol:name} (a volume slider; screen: their screen's sound)
VK.menuClose=()=>{const m=document.getElementById("vkmenu");if(m)m.remove()};
VK.menu=(x,y,title,items)=>{VK.menuClose();const m=document.createElement("div");m.id="vkmenu";m.className="vkmenu";m.setAttribute("role","menu");
 m.innerHTML=`<div class="vkmt">${VK.esc(title)}</div>`+items.map((it,i)=>it===null?"<hr>":it.vol!==undefined?`<div class="vkvol" data-v="${i}"><span>${it.screen?"Screen":"Volume"}</span><input type="range" min="0" max="200" step="5" value="${Math.round((it.screen?VK.svol:VK.vol)(it.vol)*100)}" aria-label="${it.screen?"Screen sound volume":"Volume"} of ${VK.esc(it.vol)}"><b>${Math.round((it.screen?VK.svol:VK.vol)(it.vol)*100)}%</b></div>`:it.sub?`<div class="vksub">${VK.esc(it.sub)}</div>`:`<button role="menuitem" data-i="${i}" class="${it.cls||""}">${VK.esc(it.label)}</button>`).join("");
 document.body.appendChild(m);const r=m.getBoundingClientRect();m.style.left=Math.max(4,Math.min(x,innerWidth-r.width-8))+"px";m.style.top=Math.max(4,Math.min(y,innerHeight-r.height-8))+"px";
 for(const d of m.querySelectorAll(".vkvol")){const v=items[+d.dataset.v],rg=d.querySelector("input"),b=d.querySelector("b");rg.oninput=()=>{b.textContent=rg.value+"%";if(v.screen){VK.screenVol(v.vol,+rg.value/100)}else VK.setPref(v.vol,{v:+rg.value/100})}}
 m.onclick=e=>{const b=e.target.closest("[data-i]");if(!b)return;VK.menuClose();Promise.resolve(items[+b.dataset.i].fn()).catch(err=>console.warn(err))};
 m.onkeydown=e=>{if(e.key==="Escape")VK.menuClose()};const f=m.querySelector("button,input");if(f)f.focus({preventScroll:true});m.dataset.t=Date.now()};
document.addEventListener("pointerdown",e=>{if(!e.target.closest("#vkmenu"))VK.menuClose()});addEventListener("blur",VK.menuClose);
// the parts of the menu every page has: volume, mute for me, the shared screen
VK.personItems=(u,redraw)=>{const it=[{vol:u.name},{label:VK.lmute(u.name)?"Unmute for me":"Mute for me",fn:()=>{VK.setPref(u.name,{m:!VK.lmute(u.name)});redraw()}},{label:"Volume back to 100%",fn:()=>{VK.setPref(u.name,{v:1});redraw()}}];
 if(u.share&&!u.cam)it.splice(1,0,{vol:u.name,screen:true});
 if(u.share)it.push({label:(VK.hidden[u.session]?"Show":"Hide")+" their "+VK.what(u),fn:()=>{VK.hidden[u.session]=!VK.hidden[u.session];redraw()}});
 const lat=+u.latency||0;it.push({sub:[lat?`Latency ${lat} ms`:"",u.ptt?"Push to talk":"Voice activated or open microphone"].filter(Boolean).join(" · ")});return it};

// ---- screen sharing ----
// up: [0x10][flags][data] (flags 1: keyframe); down: [FF FF FF FF][session 4][flags][data]
VK.isMobile=()=>/Mobi|Android|iPhone|iPad|iPod/i.test(navigator.userAgent||"")||(navigator.platform==="MacIntel"&&navigator.maxTouchPoints>1);
VK.canShare=()=>!!(navigator.mediaDevices&&navigator.mediaDevices.getDisplayMedia&&typeof VideoEncoder!=="undefined");
VK.canNativeShare=()=>!!(window.chrome&&window.chrome.webview&&typeof window.chrome.webview.postMessage==="function");
VK.nativeShareStart=async(ws,send,onEnd)=>{if(VK.share)return;if(!VK.canNativeShare())throw new Error("Native GPU sharing is only available in the Windows Action Tunnel app.");
 return new Promise((resolve,reject)=>{let settled=false;
  const S2={native:true,ws,send,onEnd,codec:"",mode:"native-dxgi-h264",scale:1,stopped:false,sound:"No sound: native GPU share sends video only.",lastSent:0,lastKeyReq:0,key:true};
  const askKey=()=>{const now=performance.now();if(now-S2.lastKeyReq>1200){S2.lastKeyReq=now;S2.key=S2.key2=true;try{window.chrome.webview.postMessage("vshare:key")}catch(_){}}};
  const onMsg=ev=>{const m=typeof ev.data==="string"?ev.data:"";if(!m.startsWith("vshare:"))return;
   if(m.startsWith("vshare:ok:")){const c=m.slice(10)||"avc1.42E032";S2.codec=c;send({t:"share",name:c});if(!settled){settled=true;if(VK.apps&&VK.cfg.shareSound)VK.appSound(S2,VK.sndChoice);resolve(S2);VK.setOpen()}return}
   if(m.startsWith("vshare:err:")){const msg=m.slice(11)||"native share failed";VK.noteErr("share-native",msg);if(!settled){settled=true;VK.shareStop();reject(new Error(msg))}else{VK.shareStop()}return}
   if(m==="vshare:ended"){if(!S2.stopped)VK.shareStop();return}
   if(m.startsWith("vshare:f:")){if(S2.stopped||!S2.ws||S2.ws.readyState!==1)return;
    const flags=+m[9]||0,key=flags&1,b64=m.slice(11),second=(flags&6)===6,gate=second?"key2":"key";if(!second)S2.isHevc=!!(flags&2);if(!b64)return;
    if(S2.ws.bufferedAmount>4e6){S2.skNet=1;askKey();return}
    if(S2[gate]&&!key)return;
    let raw;try{raw=atob(b64)}catch(_){return}
    if(raw.length+2>1000000){VK.noteErr("share-native-big",`key=${key} bytes=${raw.length}`);askKey();return}
    if(key)S2[gate]=false;
    const d=new Uint8Array(raw.length+2);d[0]=0x10;d[1]=flags;for(let i=0;i<raw.length;i++)d[i+2]=raw.charCodeAt(i);
    S2.ws.send(d);if(key&&!second)S2.kf=(S2.kf||0)+1;if(!second)S2.nf=(S2.nf||0)+1;S2.nb=(S2.nb||0)+d.length;S2.lastSent=performance.now()}};
  S2.onNativeMsg=onMsg;VK.share=S2;VK.shareMark();
  window.chrome.webview.addEventListener("message",onMsg);
  try{window.chrome.webview.postMessage("vshare:start:"+VK.nativeArgs(S2))}catch(e){VK.shareStop();reject(e)}})};
// what the Windows app captures and how: fps:width:bitrate:screen:second screen:window:eco
VK.nativeArgs=S2=>{const q=VK.shareQ(),f=q.pick||(VK.cfg.shareQ==="l"?15:30),s=VK.sel,fps=VK.cfg.shareMode==="eco"?Math.min(30,f):f;S2.want=f;
 if(S2.send)try{S2.send({t:"vshare_cfg",mon:s.win?0:Math.max(0,s.mon),mon2:s.win?-1:s.mon2,win:s.win||0,width:q.w||2560,fps:fps||60,snd:+VK.sndChoice||0})}catch(_){}
 return [fps,q.w,Math.round((f>30?Math.min(20e6,q.cap*1.5):q.cap)*(s.mon2>=0?1.5:1)),s.win?-1:s.mon,s.win?-1:s.mon2,s.win,VK.cfg.shareMode==="eco"?1:0].join(":")};
// ---- the screen's sound, captured by the Windows app ----
// The browser's own-audio filter does not reliably keep the voice chat out, so in the Windows app
// the app captures the sound: everything the PC plays but Action Tunnel, or one program alone.
// VK.apps: the programs to choose from, null where the app cannot do this (the browser captures then).
VK.apps=null;VK.sndChoice=0;
VK.appList=()=>new Promise(res=>{const w=window.chrome&&window.chrome.webview;if(!w||!w.addEventListener){VK.apps=null;return res(null)}
 const done=v=>{clearTimeout(t);w.removeEventListener("message",on);VK.apps=v;res(v)};
 const on=ev=>{const m=typeof ev.data==="string"?ev.data:"";if(m.startsWith("vsound:list:"))try{done(JSON.parse(m.slice(12)))}catch(e){done(null)}};
 const t=setTimeout(()=>done(null),1500);w.addEventListener("message",on);w.postMessage("vsound:list")});
VK.sndOptions=cur=>{const o=[[0,"Everything except Action Tunnel (recommended)"],...(VK.apps||[]).map(x=>[x.h,(x.name||x.app)+" - "+x.title+" Only"]),[-2,"No sound"]];
 if(!o.some(x=>x[0]===cur))o.splice(-1,0,[cur,"The program chosen before"]);return o};
VK.appSoundEnd=S2=>{if(!S2||!S2.onSound)return;const w=window.chrome.webview;w.removeEventListener("message",S2.onSound);S2.onSound=null;w.postMessage("vsound:stop")};
VK.appSound=(S2,pick)=>{VK.appSoundEnd(S2);S2.app=true;S2.snd=pick;
 if(pick===-2){S2.sound="No sound: you chose none.";VK.previewNote(S2);VK.winState();return}
 const w=window.chrome.webview;S2.sound="on";
 S2.onSound=ev=>{const m=typeof ev.data==="string"?ev.data:"";if(VK.share!==S2)return;
  if(m.startsWith("vsound:err:")){S2.sound="No sound: Windows could not capture it ("+m.slice(11)+"). Pick a program under Sound.";VK.noteErr("share-appsound",m.slice(11));VK.previewNote(S2);return}
  if(!m.startsWith("vsound:f:")||S2.muteSnd||!S2.ws||S2.ws.readyState!==1||S2.ws.bufferedAmount>1.5e6)return;
  let raw;try{raw=atob(m.slice(9))}catch(e){return}
  if(raw.length>4000)return;const d=new Uint8Array(raw.length+1);d[0]=0x11;for(let i=0;i<raw.length;i++)d[i+1]=raw.charCodeAt(i);
  S2.ws.send(d);S2.sndSent=(S2.sndSent||0)+1};
 w.addEventListener("message",S2.onSound);w.postMessage("vsound:start:"+pick);VK.previewNote(S2);VK.winState()};
// the choice while sharing: a list at the button
VK.sndMenu=async(el)=>{const S2=VK.share;if(!S2||!S2.app)return;await VK.appList();if(VK.share!==S2||!VK.apps)return;const r=el.getBoundingClientRect();
 VK.menu(r.left,r.bottom+4,"Sound of your share",VK.sndOptions(S2.snd).map(([v,t])=>({label:(v===S2.snd?"✓ ":"")+t,fn:()=>{VK.sndChoice=v;VK.appSound(S2,v)}})))};
addEventListener("pagehide",()=>VK.appSoundEnd(VK.share));
VK.canView=()=>typeof VideoDecoder!=="undefined";
// Worker-backed ticker avoids main-thread setInterval throttling when switching tabs on mobile browsers
VK.mkTicker=(ms,fn)=>{try{const code=`let t=0;onmessage=e=>{if(e.data==="stop"){clearInterval(t);close()}else{clearInterval(t);t=setInterval(()=>postMessage(0),e.data)}};`;
 const url=URL.createObjectURL(new Blob([code],{type:"text/javascript"})),w=new Worker(url);w.onmessage=fn;w.postMessage(ms);
 return()=>{try{w.postMessage("stop");w.terminate()}catch(_){}try{URL.revokeObjectURL(url)}catch(_){}}}catch(_){const id=setInterval(fn,ms);return()=>clearInterval(id)}};
VK.fullIs=el=>!!(el&&(el.classList.contains("vkmax")||document.fullscreenElement===el||document.webkitFullscreenElement===el));
VK.fullSync=el=>{if(!el)return;const on=VK.fullIs(el),b=el.querySelector('[data-vk="full"]');if(b){b.innerHTML=atIcon(on?"exitfull":"full",14);b.title=on?"Exit full screen":"Full screen";b.setAttribute("aria-label",on?"Exit full screen":"Full screen")}};
VK.maxEnter=el=>{if(!el||el.classList.contains("vkmax"))return;
 if(!el._vkPh&&el.parentNode){const ph=document.createComment("vkmax");el.parentNode.insertBefore(ph,el);el._vkPh=ph;document.body.appendChild(el)}
 el.classList.add("vkmax");VK.fullSync(el)};
VK.maxExit=el=>{if(!el||!el.classList.contains("vkmax"))return;
 el.classList.remove("vkmax");if(el._vkPh){if(el._vkPh.parentNode)el._vkPh.parentNode.insertBefore(el,el._vkPh);el._vkPh.remove();el._vkPh=null}
 VK.fullSync(el)};
VK.maxDrop=el=>{if(!el)return;el.classList.remove("vkmax");if(el._vkPh){el._vkPh.remove();el._vkPh=null}el.remove()};
VK.fullToggle=el=>{if(!el)return;
 if(el.classList.contains("vkmax")){VK.maxExit(el);return}
 const fe=document.fullscreenElement||document.webkitFullscreenElement;
 if(fe){const ex=document.exitFullscreen||document.webkitExitFullscreen;if(ex)try{const p=ex.call(document);if(p&&p.catch)p.catch(()=>{})}catch(_){}return}
 const canFs=document.fullscreenEnabled!==false&&document.webkitFullscreenEnabled!==false;
 const f=canFs&&(el.requestFullscreen||el.webkitRequestFullscreen);
 if(f){try{const p=f.call(el);if(p&&p.catch)p.catch(()=>VK.maxEnter(el));else if(p===undefined){setTimeout(()=>{if(!(document.fullscreenElement||document.webkitFullscreenElement)&&el.isConnected&&!el.classList.contains("vkmax"))VK.maxEnter(el)},150)}}catch(_){VK.maxEnter(el)}}
 else VK.maxEnter(el)};
["fullscreenchange","webkitfullscreenchange"].forEach(ev=>document.addEventListener(ev,()=>{document.querySelectorAll(".vkv").forEach(VK.fullSync)}));
document.addEventListener("keydown",e=>{if(e.key==="Escape")document.querySelectorAll(".vkv.vkmax").forEach(VK.maxExit)});
// ---- the shared screen as a real WebRTC video stream to the voice server (voice_share_rtc.go) ----
// The browser's own encoder then follows the connection: it lowers the data rate when pictures
// are lost or queue up, and sends lost pieces again. Pictures go on as frames (above) until the
// server says they arrive this way, and again whenever this fails. H.264 only: while everyone
// watching plays H.265, that still goes as frames.
VK.pubWanted=S2=>!!S2&&S2===VK.share&&!S2.stopped&&!S2.cam&&!S2.native&&!S2.wantHevc&&!S2.wantTwin&&!!S2.codec&&!VK.isMobile()&&!window.AT_H264ENC_SHIM&&typeof RTCPeerConnection!=="undefined";
// the size and most data for the track as it is now, by the same rules as the frames
VK.pubEnc=S2=>{const q=VK.shareQ(),t=S2.track.getSettings?S2.track.getSettings():{},sw=t.width||q.w,sh=t.height||q.h,down=Math.max(1,Math.max(sw,sh)/q.w),w=sw/down,h=sh/down;
 return {maxBitrate:Math.round(Math.min(q.cap,Math.max(6e5,w*h*1.4*Math.pow(q.fps/15,.75)))),maxFramerate:q.fps,scaleResolutionDownBy:down,active:!S2.idle}};
VK.pubTune=P=>{const S2=P.share;if(!P.sender||P.tuning)return;const want=VK.pubEnc(S2),key=JSON.stringify(want);if(key===P.tuned)return;
 const par=P.sender.getParameters();if(!par.encodings||!par.encodings.length)return;Object.assign(par.encodings[0],want);par.degradationPreference="balanced";P.tuning=true;
 P.sender.setParameters(par).then(()=>{P.tuned=key},e=>VK.noteErr("share-rtc",(e&&e.message)||e)).finally(()=>{P.tuning=false})};
VK.pubClose=(S2,tell)=>{const P=S2&&S2.pub;if(!P)return;S2.pub=null;clearTimeout(P.t);clearTimeout(P.lost);try{P.pc.close()}catch(e){}
 if(tell)S2.send({t:"vpub",sdp:""});if(P.live){S2.key=true;S2.waitKey=false}};
// back to frames; tried again later, less and less often
VK.pubFail=(S2,why)=>{if(!S2.pub)return;S2.pubWhy=why;VK.noteErr("share-rtc",why);VK.pubClose(S2,true);S2.pubFails=(S2.pubFails||0)+1;S2.pubAt=Date.now()+Math.min(300000,30000*2**(S2.pubFails-1))};
VK.pubSync=async S2=>{if(!S2)return;
 if(!VK.pubWanted(S2)){VK.pubClose(S2,true);return}
 if(S2.pub){VK.pubTune(S2.pub);return}
 if(S2.idle||Date.now()<(S2.pubAt||0))return;
 const P=S2.pub={share:S2,live:false};
 try{const pc=P.pc=new RTCPeerConnection({iceServers:[{urls:["stun:stun.cloudflare.com:3478","stun:stun.l.google.com:19302"]}]});
  const tr=pc.addTransceiver(S2.track,{direction:"sendonly"});P.sender=tr.sender;
  const caps=RTCRtpSender.getCapabilities&&RTCRtpSender.getCapabilities("video"),h264=caps?caps.codecs.filter(c=>/h264/i.test(c.mimeType)&&/packetization-mode=1/.test(c.sdpFmtpLine||"")):[];
  if(!h264.length)throw new Error("no H.264 over WebRTC in this browser");
  if(tr.setCodecPreferences)tr.setCodecPreferences(h264);
  pc.onconnectionstatechange=()=>{if(S2.pub!==P)return;const st=pc.connectionState;clearTimeout(P.lost);
   if(st==="failed"||st==="closed")VK.pubFail(S2,"the connection "+st);
   else if(st==="disconnected")P.lost=setTimeout(()=>{if(S2.pub===P)VK.pubFail(S2,"the connection was lost")},4000);
   else if(st==="connected")VK.pubTune(P)};
  await pc.setLocalDescription(await pc.createOffer());
  await new Promise(res=>{if(pc.iceGatheringState==="complete")return res();const t=setTimeout(res,1200);pc.addEventListener("icegatheringstatechange",()=>{if(pc.iceGatheringState==="complete"){clearTimeout(t);res()}})});
  if(S2.pub!==P||!pc.localDescription)return;
  P.t=setTimeout(()=>{if(S2.pub===P&&!P.live)VK.pubFail(S2,"the Cluster Master did not answer")},45000);
  S2.send({t:"vpub",sdp:pc.localDescription.sdp});
 }catch(e){if(S2.pub===P)VK.pubFail(S2,(e&&e.message)||String(e))}};
VK.pubMsg=async m=>{const S2=VK.share,P=S2&&S2.pub;if(!P)return;
 if(m.k==="answer"&&m.sdp){clearTimeout(P.t);P.t=setTimeout(()=>{if(S2.pub===P&&!P.live)VK.pubFail(S2,"no picture arrived that way")},12000);
  // not from the browser's usual 300 kbit/s, which made the first half minute small and jerky
  const start=Math.round(Math.min(5000,VK.pubEnc(S2).maxBitrate*.6/1000)),sdp=m.sdp.replace(/^(a=fmtp:\d+ [^\r\n]*packetization-mode=1[^\r\n]*)/gm,"$1;x-google-start-bitrate="+start);
  try{await P.pc.setRemoteDescription({type:"answer",sdp});VK.pubTune(P)}catch(e){if(S2.pub===P)VK.pubFail(S2,(e&&e.message)||String(e))}}
 else if(m.k==="live"){P.live=true;if(!/^avc/.test(S2.codec||"")){S2.codec="avc1.42E034";S2.send({t:"share",name:S2.codec,cam:false})}S2.pubFails=0;clearTimeout(P.t);const old=S2.enc;S2.enc=null;try{old&&old.close()}catch(e){}VK.twinClose(S2)}
 else if(m.k==="end")VK.pubFail(S2,"the Cluster Master could not take it")};
// what the browser's encoder did, for the figures of the next turn
VK.pubStats=async S2=>{const P=S2.pub;if(!P||!P.live)return;let r;try{r=await P.sender.getStats()}catch(e){return}
 r.forEach(x=>{if(x.type!=="outbound-rtp"||S2.pub!==P)return;const last=P.last||{f:x.framesEncoded||0,b:x.bytesSent||0};
  S2.nf=(S2.nf||0)+Math.max(0,(x.framesEncoded||0)-last.f);S2.nb=(S2.nb||0)+Math.max(0,(x.bytesSent||0)-last.b);P.last={f:x.framesEncoded||0,b:x.bytesSent||0};
  S2.kf=x.keyFramesEncoded||0;S2.asked=x.pliCount||0;S2.br=Math.round(x.targetBitrate||0);if(x.frameWidth){S2.w=x.frameWidth;S2.h=x.frameHeight}
  if(x.qualityLimitationReason==="bandwidth")S2.skNet=1;else if(x.qualityLimitationReason==="cpu")S2.skEnc=3})};

// src {cam:deviceId} (1.0.3): sends a camera instead of the screen, the same way (one picture per person)
VK.shareStart=async(ws,send,onEnd,src)=>{if(VK.share)return;const cam=!!(src&&"cam" in src);
 if(cam&&!VK.canCam())throw new Error("This browser cannot send a camera (no camera access or video encoder).");
 if(!cam&&!VK.canShare())throw new Error(VK.noShareWhy());
 let stream,noSnd="";
 if(cam){stream=await VK.camOpen(src.cam);noSnd="Camera: no sound (your voice goes through the microphone as usual)."}
 else{const opts=VK.shareOpts();
 try{stream=await navigator.mediaDevices.getDisplayMedia(opts)}catch(e){
  if(e&&(e.name==="NotAllowedError"||e.name==="AbortError"))throw e;
  console.warn("screen share opts",e);
  if(opts.audio){opts.audio=false;delete opts.systemAudio;stream=await navigator.mediaDevices.getDisplayMedia(opts);noSnd="No sound: the browser could not capture it ("+(e.message||e.name)+")."}
  else if(e&&(e.name==="TypeError"||e.name==="OverconstrainedError")){stream=await navigator.mediaDevices.getDisplayMedia({video:true,audio:false})}
  else throw e}}
 const track=stream.getVideoTracks()[0];const S2={cam,camId:cam?((track.getSettings&&track.getSettings().deviceId)||src.cam||""):"",stream,track,key:true,ws,send,onEnd,enc:null,codec:"",w:0,h:0,lastKey:0,lastSent:0,lastTs:0,encErrAt:0,busy:false,scale:1,stopped:false,sound:"",mode:typeof MediaStreamTrackProcessor!=="undefined"&&!(cam&&VK.isMobile())?"processor":"video-worker"};
 // a phone's camera frames can be sideways with the turn only noted beside them (iPhone), which the
 // encoder drops; a <video> shows them upright, so they are taken from one through a canvas
 const upright=cam&&VK.isMobile();VK.share=S2;VK.shareMark();
 if(!cam&&VK.apps&&VK.cfg.shareSound){VK.appSound(S2,VK.sndChoice)}else if(noSnd)S2.sound=noSnd;else VK.shareSound(S2);VK.previewOpen(S2);
 // the WebAssembly encoder (Firefox for Android) runs on the phone's main thread: a smaller picture
 const maxEdge=window.AT_H264ENC_SHIM?640:cam||VK.isMobile()?1280:0;
 const fit=(rw,rh)=>{const mx=Math.max(rw,rh),edge=maxEdge||VK.shareQ().w;const sc=Math.min(1,mx>edge?edge/mx:1)*(S2.scale||1);return [Math.max(2,Math.round(rw*sc)&~1),Math.max(2,Math.round(rh*sc)&~1)]};
 const pick=async(w,h,only265)=>{const q=VK.shareQ(),fps=cam?15:q.fps,br=Math.min(VK.isMobile()?25e5:cam?4e6:q.cap,Math.max(6e5,w*h*1.4*Math.pow(fps/15,.75)));
  const hevc=(S2.wantHevc||only265)&&!S2.noHevc?["hev1.1.6.L150.B0","hev1.1.6.L120.B0"].map(codec=>({codec,hevc:{format:"annexb"},bitrate:Math.round(br*.65)})):[];
  const codecs=only265?hevc:[...hevc,...(w*h*fps>15e7?[{codec:"avc1.42E034",avc:{format:"annexb"}}]:[]),{codec:"avc1.42E032",avc:{format:"annexb"}},{codec:"avc1.42E028",avc:{format:"annexb"}},{codec:"avc1.42E01F",avc:{format:"annexb"}},{codec:"avc1.42001f",avc:{format:"annexb"}},{codec:"vp8"},{codec:"vp09.00.10.08"}];
  for(const lat of ["realtime",null]){for(const c of codecs){const cfg=Object.assign({width:w,height:h,bitrate:br,framerate:fps},lat?{latencyMode:lat}:{},c);
   try{const r=await VideoEncoder.isConfigSupported(cfg);if(r.supported)return cfg}catch(e){}}}return null};
 const setup=async(w,h)=>{w=Math.max(2,w&~1);h=Math.max(2,h&~1);const cfg=await pick(w,h);if(!cfg)throw new Error("This browser has no video encoder for screen sharing.");
  if(S2.stopped)return;
  if(S2.enc){try{S2.enc.close()}catch(e){}}
  const isHevc=/^hev/.test(cfg.codec);
  const enc=S2.enc=new VideoEncoder({output:ch=>{if(S2.stopped||S2.enc!==enc)return;const key=ch.type==="key",d=new Uint8Array(ch.byteLength+2);ch.copyTo(d.subarray(2));
    if(isHevc&&key&&!VK.hevcSendable(d)){S2.noHevc=true;S2.enc=null;try{enc.close()}catch(_){}S2.key=true;return} // back to H.264
    d[0]=0x10;d[1]=(key?1:0)|(isHevc?2:0)|(!isHevc&&S2.twinOk?4:0);
    if(d.length>1000000){S2.big=(S2.big||0)+1;VK.noteErr("share-big",`key=${key} bytes=${d.length} ${S2.w}x${S2.h}`);S2.key=true;S2.waitKey=true;if(key&&S2.scale>0.5){S2.scale=Math.max(0.5,S2.scale*0.75);const old=S2.enc;S2.enc=null;try{old&&old.close()}catch(_){}}return} // too large for one message: downscale & gate P-frames until a clean keyframe
    if(S2.waitKey&&!key)return;
    if(key)S2.waitKey=false;
    if(S2.ws&&S2.ws.readyState===1){S2.ws.send(d);if(key)S2.kf=(S2.kf||0)+1;S2.nf=(S2.nf||0)+1;S2.nb=(S2.nb||0)+d.length;S2.lastSent=performance.now()}},
   error:e=>{console.warn("encoder",e);VK.noteErr("share-enc",(e&&e.message)||e);if(S2.stopped)return;if(isHevc){S2.noHevc=true;S2.enc=null;S2.key=true;return}const now=performance.now();
    if(now-S2.encErrAt>5000){S2.encErrAt=now;try{S2.enc&&S2.enc.close()}catch(_){}S2.enc=null;S2.key=true;return} // recover once from transient iOS tab-switch encoder reset
    VK.shareStop()}});
  S2.enc.configure(cfg);S2.sets=(S2.sets||0)+1;S2.br=cfg.bitrate;S2.w=w;S2.h=h;S2.key=true;S2.isHevc=isHevc;if(isHevc&&S2.codec)return;if(cfg.codec!==S2.codec){S2.codec=cfg.codec;send({t:"share",name:cfg.codec,cam})}VK.pubSync(S2)};
 // the second stream (H.265 beside H.264), when the one-codec choice is off and only some can
 // play H.265: its pictures and the first stream's are marked as two of a pair (flag 4)
 const setup2=async(w,h)=>{VK.twinClose(S2);const cfg=await pick(w,h,true);if(!cfg){S2.noHevc=true;return}if(S2.stopped||!S2.wantTwin)return;
  const off=e=>{console.warn("second encoder",e);VK.noteErr("share-enc2",(e&&e.message)||e);S2.noHevc=true;VK.twinClose(S2);S2.key=true};
  const enc=S2.enc2=new VideoEncoder({output:ch=>{if(S2.stopped||S2.enc2!==enc)return;const key=ch.type==="key",d=new Uint8Array(ch.byteLength+2);ch.copyTo(d.subarray(2));
    if(key&&!VK.hevcSendable(d)){S2.noHevc=true;VK.twinClose(S2);S2.key=true;return}
    d[0]=0x10;d[1]=(key?1:0)|6;
    if(d.length>1000000){S2.key=true;S2.waitKey2=true;return}
    if(S2.waitKey2&&!key)return;
    if(key)S2.waitKey2=false;
    if(S2.ws&&S2.ws.readyState===1){S2.twinOk=true;S2.ws.send(d);S2.nb=(S2.nb||0)+d.length}},error:off});
  try{enc.configure(cfg);S2.w2=w;S2.h2=h;S2.key2=true}catch(e){off(e)}};
 const frame=async f=>{if(S2.stopped||S2.busy||S2.idle||S2.pub&&S2.pub.live){if(S2.busy)S2.skEnc=(S2.skEnc||0)+1;try{f.close()}catch(_){}return}S2.busy=true;let src=f,extra=null;
  try{if(S2.track.readyState==="ended"){VK.shareStop();return}
   if(!f.displayWidth||!f.displayHeight)return;
   const [w,h]=fit(f.displayWidth,f.displayHeight);
   if(!S2.enc||S2.enc.state!=="configured"||Math.abs(w-S2.w)>2||Math.abs(h-S2.h)>2)await setup(w,h);
   if(S2.stopped||!S2.enc||S2.enc.state!=="configured"||!S2.ws||S2.ws.readyState!==1)return;
   // a slow line: frames are skipped here, before encoding, so nothing after them breaks
   if(S2.ws.bufferedAmount>4e6){S2.skNet=1;return}
   if(S2.enc.encodeQueueSize>2){S2.skEnc=(S2.skEnc||0)+1;return}
   if(f.displayWidth!==w||f.displayHeight!==h){const cv=S2.scaleCv||(S2.scaleCv=document.createElement("canvas"));if(cv.width!==w||cv.height!==h){cv.width=w;cv.height=h}
    cv.getContext("2d").drawImage(f,0,0,w,h);extra=new VideoFrame(cv,{timestamp:f.timestamp});src=extra}
   const now=performance.now();
   // full frames when a viewer asks (join, loss); this is only a backstop
   const k=S2.key||now-S2.lastKey>20000;if(k){S2.key=false;S2.lastKey=now}S2.enc.encode(src,{keyFrame:k});
   if(S2.wantTwin&&!S2.noHevc){if(!S2.enc2||S2.enc2.state!=="configured"||Math.abs(w-S2.w2)>2||Math.abs(h-S2.h2)>2)await setup2(w,h);
    if(S2.enc2&&S2.enc2.state==="configured"&&S2.enc2.encodeQueueSize<=2){const k2=k||S2.key2;S2.key2=false;S2.enc2.encode(src,{keyFrame:k2})}}}
  catch(e){console.warn(e);VK.noteErr("share-frame",(e&&e.message)||e);if(S2.enc&&S2.enc.state!=="configured"){S2.enc=null;S2.key=true}}
  finally{S2.busy=false;if(extra)try{extra.close()}catch(_){}try{f.close()}catch(_){}}};
 const wake=()=>{if(S2.stopped)return;if(S2.track.readyState==="ended"){VK.shareStop();return}
  if(S2.vid&&S2.vid.paused)S2.vid.play().catch(()=>{});
  if(S2.enc&&S2.enc.state!=="configured")S2.enc=null;
  S2.key=true};
 S2.onVis=()=>{if(document.visibilityState==="visible")wake()};
 document.addEventListener("visibilitychange",S2.onVis);
 VK.previewNote(S2);
 // where the pictures come from; a camera switch (VK.camSwitch) ends one feed and starts the next
 S2.unfeed=()=>{const t=S2.track;try{t.onended=t.onunmute=null}catch(e){}try{S2.reader&&S2.reader.cancel()}catch(e){}S2.reader=null;
  if(S2.stopTicker){try{S2.stopTicker()}catch(e){}S2.stopTicker=null}if(S2.vid){try{S2.vid.pause();S2.vid.srcObject=null;S2.vid.remove()}catch(e){}S2.vid=null}};
 S2.feed=async()=>{const track=S2.track,stream=S2.stream;track.onended=()=>{if(S2.track===track)VK.shareStop()};track.onunmute=wake;
 if(typeof MediaStreamTrackProcessor!=="undefined"&&!upright){const rd=new MediaStreamTrackProcessor({track}).readable.getReader();S2.reader=rd;
  (async()=>{for(;;){const r=await rd.read().catch(()=>({done:true}));if(r.done||S2.stopped||S2.reader!==rd){if(r.value)r.value.close();break}await frame(r.value)}})()}
 else{const v=document.createElement("video");v.muted=true;v.playsInline=true;v.autoplay=true;v.srcObject=stream;
  // Keep capture <video> attached in DOM (not display:none/detached) so iOS Safari keeps decoding frames across tab switches
  v.style.cssText="position:fixed;left:0;top:0;width:2px;height:2px;opacity:0.001;pointer-events:none;z-index:-1";
  document.body.appendChild(v);S2.vid=v;await v.play().catch(()=>{});
  S2.stopTicker=VK.mkTicker(1000/(upright?15:cam?12:VK.shareQ().fps),()=>{if(S2.stopped)return;if(S2.track.readyState==="ended"){VK.shareStop();return}
   if(v.paused&&document.visibilityState==="visible")v.play().catch(()=>{});
   if(v.readyState<2||!v.videoWidth||!v.videoHeight||S2.busy)return;
   const ts=Math.max(S2.lastTs+1,Math.round(performance.now()*1000));S2.lastTs=ts;
   let vf;try{let pic=v;
    if(upright){pic=S2.camCv||(S2.camCv=document.createElement("canvas"));if(pic.width!==v.videoWidth||pic.height!==v.videoHeight){pic.width=v.videoWidth;pic.height=v.videoHeight}pic.getContext("2d").drawImage(v,0,0,pic.width,pic.height)}
    vf=new VideoFrame(pic,{timestamp:ts})}catch(e){VK.noteErr("share-vf",(e&&e.message)||e);return}
   frame(vf)})}};
 await S2.feed();
 if(!cam&&VK.share===S2)VK.setOpen();
 return S2};
// a browser holds the display on while its screen is shared and this page is in view (the Windows
// app does it itself, whether or not its window shows)
VK.keepOn=async on=>{VK.keepWant=on;
 if(!on){if(VK.lock){VK.lock.release().catch(()=>{});VK.lock=null}return}
 try{if(navigator.wakeLock&&!document.hidden&&(!VK.lock||VK.lock.released)){const l=await navigator.wakeLock.request("screen");if(VK.keepWant)VK.lock=l;else l.release().catch(()=>{})}}catch(e){}};
document.addEventListener("visibilitychange",()=>{if(VK.keepWant)VK.keepOn(true)});
// whatever page is open, a bar says that something of yours is going out, with Stop; the Windows
// app is told too, for its tray icon and the tab at the screen's edge
VK.shareMark=()=>{const S2=VK.share,kind=S2?(S2.cam?"camera":"screen"):"";
 const w=window.chrome&&window.chrome.webview;if(w&&w.postMessage)try{w.postMessage("win:share:"+kind)}catch(e){}
 VK.keepOn(kind==="screen");
 let el=document.getElementById("vklive");if(!S2){if(el)el.remove();return}
 if(!el){el=document.createElement("div");el.id="vklive";el.className="vklive";el.setAttribute("role","status");el.innerHTML='<i></i><span></span><button type="button" data-l="set">Settings</button><button type="button" data-l="stop">Stop sharing</button>';el.querySelector('[data-l="stop"]').onclick=()=>VK.shareStop();el.querySelector('[data-l="set"]').onclick=()=>VK.setToggle();document.body.appendChild(el)}
 el.querySelector('[data-l="set"]').hidden=!!S2.cam;
 el.querySelector("span").textContent=(S2.cam?"Your camera is on":"You are sharing your screen")+(S2.idle?" · nobody is watching":"")};
// nobody there to see it: nothing is captured or coded until someone is
VK.shareIdle=idle=>{const S2=VK.share;if(!S2||!!S2.idle===idle)return;S2.idle=idle;if(!idle)S2.key=true;VK.pubSync(S2);
 if(S2.native)try{window.chrome.webview.postMessage("vshare:pause:"+(idle?1:0))}catch(e){}VK.shareMark()};
// Stop chosen in the Windows app's tray or screen-edge tab
if(window.chrome&&window.chrome.webview&&window.chrome.webview.addEventListener)window.chrome.webview.addEventListener("message",ev=>{if(ev.data==="vshare:stopui")VK.shareStop()});
VK.shareStop=(silent)=>{const S2=VK.share;if(!S2)return;if(!S2.cam)VK.winEnd();S2.stopped=true;VK.share=null;VK.twinClose(S2);VK.setClose();VK.shareMark();VK.appSoundEnd(S2);if(S2.native){try{S2.onNativeMsg&&window.chrome.webview&&window.chrome.webview.removeEventListener("message",S2.onNativeMsg)}catch(e){}try{window.chrome.webview&&window.chrome.webview.postMessage("vshare:stop")}catch(e){}if(silent!==true)S2.send({t:"share",name:""});if(S2.onEnd)S2.onEnd();return}VK.shareEnd(S2);VK.pubClose(S2);try{S2.reader&&S2.reader.cancel()}catch(e){}try{S2.track.onended=S2.track.onunmute=null;S2.track.stop()}catch(e){}try{S2.enc&&S2.enc.close()}catch(e){}if(silent!==true)S2.send({t:"share",name:""});if(S2.onEnd)S2.onEnd()};

// ---- choosing what to share (after 1.0.9) ----
// Tabs of Windows and Screens with a small picture of each, as a browser's own picker has.
// The Windows app gives the list; Play Together's room window uses the same picker.
VK.sel={mon:-1,mon2:-1,win:0};
VK.srcList=()=>new Promise(res=>{const w=window.chrome&&window.chrome.webview;if(!w||!w.addEventListener)return res(null);
 const done=v=>{clearTimeout(t);w.removeEventListener("message",on);res(v)};
 const on=ev=>{const m=typeof ev.data==="string"?ev.data:"";if(m.startsWith("vsrc:list:"))try{done(JSON.parse(m.slice(10)))}catch(e){done(null)}};
 const t=setTimeout(()=>done(null),6000);w.addEventListener("message",on);w.postMessage("vsrc:list")});
// two screens go together only side by side: with a third between them it would be shown too
VK.pairOK=(screens,a,b)=>{const A=screens[a],B=screens[b];if(!A||!B||a===b)return false;if(A.x===undefined)return true;
 const x=Math.min(A.x,B.x),y=Math.min(A.y,B.y),r=Math.max(A.x+A.w,B.x+B.w),d=Math.max(A.y+A.h,B.y+B.h);
 return !screens.some((s,i)=>i!==a&&i!==b&&s.x<r&&s.x+s.w>x&&s.y<d&&s.y+s.h>y)};
// el is filled with the picker; o.sel is {mon,mon2,win}, o.pick(sel) is told of a choice
VK.picker=(el,o)=>{let src=null,sel=Object.assign({mon:-1,mon2:-1,win:0},o.sel),tab=sel.win?"window":"screen";
 el.classList.add("vksrc");el.innerHTML='<div class="vktabs" role="tablist"><button type="button" role="tab" data-t="window">Windows</button><button type="button" role="tab" data-t="screen">Screens</button></div><p class="vkhint"></p><div class="vkgrid"></div><button type="button" class="btn sm" data-ident hidden title="Each screen shows its number for a few seconds">Identify screens</button>';
 const grid=el.querySelector(".vkgrid"),hint=el.querySelector(".vkhint"),ident=el.querySelector("[data-ident]");
 // o.identify: the screens are another PC's (Play Together's room); else this PC's, asked of the app
 ident.onclick=o.identify||(()=>{const w=window.chrome&&window.chrome.webview;if(w)w.postMessage("vsrc:identify")});
 const main=()=>Math.max(0,src.screens.findIndex(s=>s.primary));
 const card=(key,on,img,name,extra)=>`<button type="button" class="vkcard${on?" on":""}" data-k="${key}" aria-pressed="${on}" title="${esc(name+(extra?" · "+extra:""))}"><span class="vkthumb">${/^data:image\/jpeg;base64,/.test(img||"")?`<img src="${esc(img)}" alt="">`:`<span>No picture</span>`}</span><span class="vkname">${esc(name)}</span><span class="vkextra">${esc(extra||"")}</span></button>`;
 const draw=()=>{el.querySelectorAll("[data-t]").forEach(b=>{const on=b.dataset.t===tab;b.classList.toggle("on",on);b.setAttribute("aria-selected",on)});
  hint.textContent=tab==="screen"?(src&&src.screens.length>1?"Hold Ctrl and click a second screen to share both together.":""):"Only this window is shared, also while others cover it. Minimised or closed, the picture stands still.";
  ident.hidden=!(tab==="screen"&&src&&src.screens.length>1);
  if(!src){grid.innerHTML='<p class="vkhint"><span class="spin"></span> Looking for windows and screens…</p>';return}
  const mon=sel.mon<0?main():sel.mon,at=document.activeElement&&grid.contains(document.activeElement)?document.activeElement.dataset.k:"",top=grid.scrollTop,left=grid.scrollLeft;
  grid.innerHTML=tab==="screen"?src.screens.map((s,i)=>card("s"+i,!sel.win&&(i===mon||i===sel.mon2),s.img,"Screen "+(i+1)+(s.primary?" (main)":""),s.w+" × "+s.h)).join("")
   :src.windows.map(w=>card("w"+w.h,sel.win===w.h,w.img,w.title,w.app+(w.min?" · minimised":""))).join("")||'<p class="vkhint">No window is open.</p>';
  grid.scrollTop=top;grid.scrollLeft=left;if(at){const b=grid.querySelector(`[data-k="${at}"]`);if(b)b.focus({preventScroll:true})}};
 el.querySelector(".vktabs").onclick=e=>{const b=e.target.closest("[data-t]");if(b){tab=b.dataset.t;draw()}};
 // a list that only goes sideways is moved by the wheel too
 grid.addEventListener("wheel",e=>{if(e.ctrlKey||e.shiftKey||!e.deltaY||Math.abs(e.deltaX)>Math.abs(e.deltaY)||grid.scrollWidth<=grid.clientWidth||grid.scrollHeight>grid.clientHeight+1)return;e.preventDefault();grid.scrollLeft+=e.deltaY*(e.deltaMode===1?33:1)},{passive:false});
 grid.onclick=e=>{const b=e.target.closest("[data-k]");if(!b||!src)return;const n=+b.dataset.k.slice(1);
  if(b.dataset.k[0]==="w")sel={mon:-1,mon2:-1,win:n};
  else{const first=sel.win?-1:sel.mon<0?main():sel.mon;
   if((e.ctrlKey||e.metaKey)&&first>=0){
    if(n===sel.mon2)sel={mon:first,mon2:-1,win:0};
    else if(n===first){if(sel.mon2>=0)sel={mon:sel.mon2,mon2:-1,win:0}}
    else if(VK.pairOK(src.screens,first,n))sel={mon:first,mon2:n,win:0};
    else{hint.textContent="Those two have another screen between them: pick two that are side by side.";return}}
   else sel={mon:n,mon2:-1,win:0}}
  draw();o.pick(Object.assign({},sel))};
 draw();
 return {set(s,cur){if(cur)sel=Object.assign({mon:-1,mon2:-1,win:0},cur);const k=JSON.stringify([s,sel]);if(k===el._k)return;el._k=k;const first=!src;src=s;if(first&&src)tab=sel.win?"window":"screen";draw();if(first&&src){const on=grid.querySelector(".vkcard.on");if(on&&grid.scrollWidth>grid.clientWidth&&grid.scrollHeight<=grid.clientHeight+1)grid.scrollLeft=on.offsetLeft-grid.offsetLeft-2}},
  none(t){grid.innerHTML=`<p class="vkhint">${esc(t)}</p>`}}};
// the sound follows a chosen window, unless the person chose otherwise: the new choice, or null
VK.sndFollow=(snd,s,was)=>{const cur=+snd.value,want=s.win||0;if(!(cur===0||(was&&cur===was))||cur===want)return null;
 if(![...snd.options].some(o=>+o.value===want))snd.add(new Option("Only the shared window's program",want));snd.value=String(want);return want};
// the picture settings, as selects named codec, mode, fps and q
VK.vidHTML=(v,sizes)=>{const sel=(k,label,opts)=>`<label class="vkfld"><span>${label}</span><select name="${k}" data-v="${k}">${opts.map(([val,t])=>`<option value="${val}"${String(v[k])===String(val)?" selected":""}>${t}</option>`).join("")}</select></label>`;
 return '<div class="vkvid">'+sel("codec","Video",[["h265","H.265"],["h264","H.264"]])+sel("mode","Mode",[["smooth","Smooth"],["eco","Eco (on change)"]])+sel("fps","Frame rate",[[60,"60 fps"],[45,"45 fps"],[30,"30 fps"],[20,"20 fps"],[15,"15 fps"],[10,"10 fps"],[0,"Auto"]])+sel("q","Size",sizes||[["l","1280 wide"],["m","1920 wide"],["h","2560 wide"],["f","Full (up to 4K)"]])+'</div>'};
VK.vidNow=()=>({codec:VK.cfg.shareCodec,mode:VK.cfg.shareMode,fps:+VK.cfg.shareFps||0,q:VK.cfg.shareQ});
VK.vidSet=(k,val)=>{VK.cfg[{codec:"shareCodec",mode:"shareMode",fps:"shareFps",q:"shareQ"}[k]]=k==="fps"?+val:val;VK.cfgSave();
 if(!VK.share)return;if(k==="codec"){VK.share.noHevc=false;VK.shareHevc(!!VK.share.hevcOk)}else VK.shareApply()};
VK.h265Note="H.265 is used while everyone watching can play it, H.264 otherwise.";
// one video codec for everyone (the usual), or each viewer's best with two at once
VK.oneNote=one=>one?"H.265 while everyone watching can play it. When someone who cannot joins or leaves, the picture pauses for a moment while it changes.":"Those who can play H.265 get it and the rest get H.264. While both are watching, this device makes two videos at once: more graphics load and upload.";
VK.oneHTML=()=>`<label class="vkchk2"><input type="checkbox" name="one" data-one${VK.cfg.oneCodec?" checked":""}> Use one video codec for everyone</label><p class="vkhint" data-onenote>${VK.oneNote(VK.cfg.oneCodec)}</p>`;
VK.oneBind=(el,apply)=>{const c=el.querySelector("[data-one]");if(c)c.onchange=()=>{el.querySelector("[data-onenote]").textContent=VK.oneNote(c.checked);if(apply){VK.cfg.oneCodec=c.checked;VK.cfgSave();if(VK.share)VK.shareHevc(!!VK.share.hevcOk)}}};

// ---- share settings: one layout, before a share starts and while it runs ----
VK.sndSelHTML=cur=>`<label class="vkfld"><span>Sound</span><select data-p="snd">${VK.sndOptions(cur).map(([v,t])=>`<option value="${v}"${v===cur?" selected":""}>${esc(t)}</option>`).join("")}</select></label>`;
// o: picker (else the browser's "another screen" button), sound (that row), vid (the values), on (sharing)
VK.setHTML=o=>`${o.picker?'<div class="vkcardbox" data-p="pick"></div>':'<button type="button" class="btn sm vkfull" data-p="other">Share another screen or window…</button>'}
  <div class="vkcardbox">${VK.vidHTML(o.vid)}${o.sound}
  ${VK.oneHTML()}<p class="vkhint" style="margin-bottom:0">Changes reach viewers at once.</p></div><div class="vkpend"><button type="button" class="btn sm pri vkfull" data-p="${o.on?"stop":"start"}">${o.on?"Stop sharing":"Start sharing"}</button></div>`;

// The Windows app shows the settings in a window of its own (VIEWS.sharepick), which can be moved
// outside the app. The page that is in voice does the sharing: the two talk over this channel, and
// only a page with a share to start or running answers.
VK.winOK=()=>VK.canNativeShare()&&typeof BroadcastChannel!=="undefined";
VK.winBc=null;VK.winPending=null;
VK.winPost=m=>{try{VK.winBc&&VK.winBc.postMessage(m)}catch(e){}};
VK.winOwns=()=>!!VK.winPending||!!(VK.share&&!VK.share.cam);
VK.winState=()=>{if(!VK.winBc||!VK.winOwns())return;const S2=VK.share&&!VK.share.cam?VK.share:null;
 VK.winPost({t:"state",sharing:!!S2,sel:VK.sel,vid:VK.vidNow(),one:!!VK.cfg.oneCodec,snd:S2?(S2.snd===undefined?-2:S2.snd):VK.cfg.shareSound?VK.sndChoice:-2})};
VK.winSettle=v=>{const f=VK.winPending;VK.winPending=null;if(f)f(v)};
VK.winHost=m=>{if(!VK.winOwns())return;const S2=VK.share&&!VK.share.cam?VK.share:null;
 if(m.t==="hello")VK.winState();
 else if(m.t==="start")VK.winSettle(m);
 else if(m.t==="cancel")VK.winSettle(null);
 else if(!S2)return;
 else if(m.t==="vid")VK.vidSet(m.k,m.val);
 else if(m.t==="one"){VK.cfg.oneCodec=!!m.on;VK.cfgSave();VK.shareHevc(!!S2.hevcOk)}
 else if(m.t==="sel"){VK.sel=m.sel;VK.shareApply()}
 else if(m.t==="snd"){VK.sndChoice=+m.snd;VK.appSound(S2,+m.snd)}
 else if(m.t==="stop")VK.shareStop()};
// opens (or brings forward) the window; while a share runs it shows that share
VK.winShow=()=>{if(!VK.winBc){VK.winBc=new BroadcastChannel("at_vkpick");VK.winBc.onmessage=e=>VK.winHost(e.data||{})}ACT.popOut("sharepick");VK.winState()};
// before a share: what was chosen when Start sharing is pressed there, or null when it was closed
VK.winPick=()=>new Promise(res=>{VK.winSettle(null);VK.winPending=res;VK.winShow()});
VK.winEnd=()=>{VK.winSettle(null);VK.winPost({t:"end"})};
addEventListener("pagehide",()=>{if(VK.winOwns())VK.winEnd()});

// ---- the settings of a share that is running, in a browser: a small window on the page ----
VK.setClose=()=>{clearInterval(VK.setT);const el=document.getElementById("vkset");if(el)el.remove()};
VK.setToggle=()=>{if(document.getElementById("vkset"))VK.setClose();else VK.setOpen()};
VK.setOpen=()=>{const S2=VK.share;VK.setClose();if(!S2||S2.cam||VK.isMobile())return;
 if(S2.native&&VK.winOK()){VK.winShow();return}
 const el=document.createElement("div");el.id="vkset";el.className="vkset";el.setAttribute("role","dialog");el.setAttribute("aria-label","Share settings");
 const app=!!(VK.apps&&(S2.native||S2.app)),cur=S2.snd===undefined?-2:S2.snd;
 el.innerHTML=`<div class="vkphead" title="Drag to move"><b>Share settings</b><span class="vkpbtns"><button type="button" data-p="min" aria-label="Minimize" title="Minimize (sharing goes on)">–</button><button type="button" data-p="close" aria-label="Close" title="Close (sharing goes on)">✕</button></span></div><div class="vkpbody">${VK.setHTML({picker:S2.native,vid:VK.vidNow(),on:true,
  sound:app?VK.sndSelHTML(cur):`<label class="vkchk2"><input type="checkbox" data-p="mute"${S2.muteSnd?"":" checked"}${S2.sound==="on"?"":" disabled"}> Send the sound</label>`})}</div>`;
 document.body.appendChild(el);
 const minBtn=el.querySelector('[data-p="min"]');
 minBtn.onclick=()=>{const m=el.classList.toggle("min");minBtn.textContent=m?"□":"–";minBtn.title=m?"Restore":"Minimize (sharing goes on)";minBtn.setAttribute("aria-label",m?"Restore":"Minimize")};
 el.querySelector('[data-p="close"]').onclick=()=>VK.setClose();el.querySelector('[data-p="stop"]').onclick=()=>VK.shareStop();
 el.querySelectorAll("[data-v]").forEach(s=>s.onchange=()=>VK.vidSet(s.dataset.v,s.value));VK.oneBind(el,true);
 const snd=el.querySelector('[data-p="snd"]');if(snd)snd.onchange=()=>{VK.sndChoice=+snd.value;VK.appSound(S2,+snd.value)};
 const mute=el.querySelector('[data-p="mute"]');if(mute)mute.onchange=()=>{S2.muteSnd=!mute.checked;VK.previewNote(S2)};
 const other=el.querySelector('[data-p="other"]');if(other)other.onclick=()=>VK.shareOther();
 const box=el.querySelector('[data-p="pick"]');
 if(box){const pk=VK.picker(box,{sel:VK.sel,pick:s=>{const was=VK.sel.win;VK.sel=s;VK.shareApply();
    const want=snd?VK.sndFollow(snd,s,was):null;if(want!==null){VK.sndChoice=want;VK.appSound(S2,want)}}});
  let busy=false;const look=async()=>{if(busy||!el.isConnected||document.hidden)return;busy=true;const s=await VK.srcList();busy=false;if(s)pk.set(s,VK.sel)};
  look();VK.setT=setInterval(look,4000)}
 const bar=el.querySelector(".vkphead");bar.onpointerdown=e=>{if(e.target.closest("button"))return;e.preventDefault();bar.setPointerCapture(e.pointerId);const r=el.getBoundingClientRect(),dx=e.clientX-r.left,dy=e.clientY-r.top;
  bar.onpointermove=m=>{el.style.left=Math.max(0,Math.min(innerWidth-r.width,m.clientX-dx))+"px";el.style.top=Math.max(0,Math.min(innerHeight-32,m.clientY-dy))+"px";el.style.right="auto"};
  bar.onpointerup=()=>{bar.onpointermove=bar.onpointerup=null}}};
// a browser only changes what is shared through its own picker: the new picture takes the old
// one's place in the same share
VK.shareOther=async()=>{const S2=VK.share;if(!S2||S2.native||S2.cam)return;let st;
 try{st=await navigator.mediaDevices.getDisplayMedia(VK.shareOpts())}catch(e){return}
 if(VK.share!==S2){st.getTracks().forEach(t=>t.stop());return}
 S2.unfeed();S2.stream.getTracks().forEach(t=>t.stop());S2.stream=st;S2.track=st.getVideoTracks()[0];S2.key=true;
 if(!(VK.apps&&VK.cfg.shareSound)){VK.appSoundEnd(S2);try{S2.areader&&S2.areader.cancel()}catch(e){}try{S2.aenc&&S2.aenc.state!=="closed"&&S2.aenc.close()}catch(e){}S2.areader=S2.atrack=S2.aenc=null;S2.afail=false;VK.shareSound(S2)}
 await S2.feed();if(VK.prev){const v=VK.prev.querySelector("video");if(v){v.srcObject=new MediaStream([S2.track]);v.play().catch(()=>{})}}VK.setOpen()};

// ---- camera (1.0.3) ----
// A camera goes out as a shared screen does (same picture channel, same codecs), so every viewer
// that shows shared screens (web, Windows and Android apps) shows it with nothing new. One picture
// per person: starting the camera ends a screen share and the other way round.
// 1.0.3: on phones and tablets the Share button is only for iPhone/iPad (iOS 27+ can share; older iOS says why)
VK.isIOS=()=>/iPhone|iPad|iPod/i.test(navigator.userAgent||"")||(navigator.platform==="MacIntel"&&navigator.maxTouchPoints>1);
VK.showShare=()=>VK.isIOS()||(!VK.isMobile()&&VK.canShare());
VK.canCam=()=>!!(navigator.mediaDevices&&navigator.mediaDevices.getUserMedia&&typeof VideoEncoder!=="undefined");
VK.noShareWhy=()=>{const ua=navigator.userAgent||"",gdm=!!(navigator.mediaDevices&&navigator.mediaDevices.getDisplayMedia);
 if(!VK.isMobile())return "This browser cannot share the screen: use Chrome, Edge, Firefox or Safari.";
 if(VK.isIOS())
  return gdm?"This browser cannot code video for screen sharing. Update iOS.":"Screen sharing from a browser needs iOS/iPadOS 27 or later (Safari, or Chrome/Firefox on that iOS). You can share your camera instead.";
 if(/Android/i.test(ua))return "Browsers on Android phones cannot share the screen (Chrome, Firefox and Samsung Internet have no screen capture there). Use the Android app to share your screen, or share your camera here.";
 return "This mobile browser cannot share the screen."+(VK.canCam()?" You can share your camera instead.":"")};
VK.camSaved=()=>{try{return localStorage.getItem("at_vkcam")||""}catch(e){return ""}};
VK.camSave=id=>{try{if(id)localStorage.setItem("at_vkcam",id)}catch(e){}};
VK.camList=async()=>{try{return (await navigator.mediaDevices.enumerateDevices()).filter(d=>d.kind==="videoinput")}catch(e){return []}};
VK.camLabel=(d,i)=>d.label||("Camera "+(i+1));
// phones and tablets: front or back by facingMode, never a list of deviceIds (iPhone lists several
// lenses only after the first start, and picking from that list did not connect)
VK.camFace=()=>{try{return localStorage.getItem("at_vkface")==="environment"?"environment":"user"}catch(e){return "user"}};
VK.camFaceSave=f=>{try{localStorage.setItem("at_vkface",f)}catch(e){}};
VK.camOpen=async id=>{const base={width:{ideal:1280},height:{ideal:720},frameRate:{ideal:24,max:30}};
 const v=Object.assign({},base,id?{deviceId:{exact:id}}:{facingMode:VK.camFace()});
 try{return await navigator.mediaDevices.getUserMedia({video:v,audio:false})}
 catch(e){if(e&&(e.name==="NotAllowedError"||e.name==="AbortError"||e.name==="SecurityError"))throw e;
  if(e&&(e.name==="OverconstrainedError"||e.name==="NotFoundError"||e.name==="NotReadableError"||e.name==="TypeError")){
   try{return await navigator.mediaDevices.getUserMedia({video:true,audio:false})}catch(e2){throw VK.camErr(e2)}}
  throw VK.camErr(e)}};
VK.camErr=e=>{const n=e&&e.name;const m=n==="NotFoundError"?"No camera was found.":n==="NotReadableError"?"The camera is in use by another app or cannot be opened.":n==="NotAllowedError"?"Camera access was refused.":"The camera cannot be used: "+((e&&e.message)||n);const x=new Error(m);x.name=n==="NotAllowedError"?n:"CamError";return x};
// which camera: the one picked last; with more than one, a short list near the button (x,y)
// answers the deviceId ("" = the browser's default, the front camera on a phone), or null when the list was closed
VK.camPick=async(x,y)=>{if(VK.isMobile())return "";// straight to the camera; "Switch camera" changes it
 let ds=await VK.camList();
 if(ds.length>1&&ds.some(d=>!d.label)){// names come only after camera permission: ask once, then list again
  try{const s=await navigator.mediaDevices.getUserMedia({video:true,audio:false});s.getTracks().forEach(t=>t.stop())}catch(e){if(e&&e.name==="NotAllowedError")throw e}
  ds=await VK.camList()}
 if(ds.length<=1)return ds[0]&&ds[0].deviceId||"";
 const last=VK.camSaved();
 return new Promise(res=>{let done=false;const fin=v=>{if(done)return;done=true;res(v)};
  VK.menu(x,y,"Share a camera",ds.map((d,i)=>({label:(d.deviceId===last?"✓ ":"")+VK.camLabel(d,i),fn:()=>fin(d.deviceId)})));
  const m=document.getElementById("vkmenu");if(!m){fin(null);return}
  const obs=new MutationObserver(()=>{if(!m.isConnected){obs.disconnect();setTimeout(()=>fin(null),0)}});obs.observe(document.body,{childList:true,subtree:false})})};
// the next camera while one is going out (front <-> back on a phone); no gap for viewers but one keyframe
VK.camSwitch=async id=>{const S2=VK.share;if(!S2||!S2.cam||S2.stopped)return;
 const flip=id==null&&VK.isMobile(),face=VK.camFace();
 if(flip){VK.camFaceSave(face==="user"?"environment":"user");id=""}
 else if(id==null){const ds=await VK.camList();if(ds.length<2)return;const i=ds.findIndex(d=>d.deviceId===S2.camId);id=ds[(i+1)%ds.length].deviceId}
 const old=S2.track;try{old.stop()}catch(e){}// phones open one camera at a time
 let st;try{st=await VK.camOpen(id)}catch(e){if(flip)VK.camFaceSave(face);try{st=await VK.camOpen(flip?"":S2.camId)}catch(_){VK.shareStop();throw e}throw e}
 if(S2.stopped){st.getTracks().forEach(t=>t.stop());return}
 S2.unfeed();S2.stream=st;S2.track=st.getVideoTracks()[0];S2.camId=(S2.track.getSettings&&S2.track.getSettings().deviceId)||id||"";VK.camSave(S2.camId);S2.key=true;
 await S2.feed();if(VK.prev){const v=VK.prev.querySelector("video");if(v){v.srcObject=new MediaStream([S2.track]);v.play().catch(()=>{})}}VK.previewNote(S2)};
VK.camStart=async(ws,send,onEnd,id)=>{if(VK.share)VK.shareStop();const S2=await VK.shareStart(ws,send,onEnd,{cam:id||""});if(S2&&S2.camId)VK.camSave(S2.camId);
 if(S2&&VK.prev)VK.previewCams(S2);return S2};
VK.previewCams=async S2=>{const el=VK.prev;if(!el)return;const b=el.querySelector('[data-p="flip"]');if(!b)return;const ds=await VK.camList();b.hidden=!VK.isMobile()&&ds.length<2};

// ---- the sound of a shared screen (1.0) ----
// Up: [0x11][Opus 20 ms, stereo]; down: [FF FF FF FE][session 4][Opus]. The voice chat's own sound
// must never be in it (everyone would hear themselves again): the browser's restrictOwnAudio
// leaves this page's sound out of a whole-screen capture; a tab never has it (this tab cannot be
// picked). When the browser cannot do that, the screen's sound is not sent at all.
// Quality and frame rate of a computer's screen share, like the remote screen's. w: longest side
// sent; fps: the rate on Auto; cap: most bits a second at 15 fps (more frames get half as much again).
VK.shareQ=()=>{const P={l:{w:1280,h:800,fps:15,cap:4e6},m:{w:1920,h:1080,fps:30,cap:8e6},h:{w:2560,h:1600,fps:30,cap:12e6},f:{w:3840,h:2160,fps:60,cap:16e6}};
 const mob=VK.isMobile(),p=(!mob&&P[VK.cfg.shareQ])||P.m,pick=mob?0:+VK.cfg.shareFps||0,fps=VK.cfg.shareMode==="eco"&&!mob?Math.min(30,pick||p.fps):pick||p.fps;
 return Object.assign({},p,{pick,fps,cap:fps>30?Math.min(20e6,p.cap*1.5):fps>15?Math.min(16e6,p.cap*1.25):p.cap})};
// a change while sharing takes effect at once, and nobody watching has to do anything
VK.shareApply=()=>{const S2=VK.share;if(!S2||S2.cam||VK.isMobile())return;
 if(S2.native){try{window.chrome.webview.postMessage("vshare:set:"+VK.nativeArgs(S2))}catch(e){}return}
 const again=()=>{if(S2.stopped)return;if(S2.enc){try{S2.enc.close()}catch(e){}S2.enc=null}S2.key=true;if(S2.vid){S2.unfeed();S2.feed()}};
 S2.track.applyConstraints(VK.shareOpts().video).then(again,again)};
VK.shareOpts=()=>{const sup=(navigator.mediaDevices.getSupportedConstraints&&navigator.mediaDevices.getSupportedConstraints())||{};
 const mob=VK.isMobile(),q=VK.shareQ();
 const o={video:mob?{frameRate:{ideal:15,max:30}}:{frameRate:q.pick?{ideal:q.pick,max:q.pick}:{ideal:q.fps,max:30},width:{max:q.w},height:{max:q.h}},audio:false};
 if(!mob)o.selfBrowserSurface="exclude";
 if(VK.cfg.shareSound&&!VK.apps&&typeof AudioEncoder!=="undefined"&&typeof MediaStreamTrackProcessor!=="undefined"){
  o.audio={echoCancellation:false,noiseSuppression:false,autoGainControl:false,suppressLocalAudioPlayback:false};if(sup.restrictOwnAudio)o.audio.restrictOwnAudio=true;
  o.systemAudio=sup.restrictOwnAudio?"include":"exclude"}
 return o};
// may the picked surface's sound go out? (no voice chat in it)
// 1.0.2: WebView2/Edge may honour restrictOwnAudio but leave it out of getSettings(); then the
// constraint we asked for (and the browser said it knows) counts. Only an explicit false refuses.
VK.soundSafe=(vt,at)=>{const vs=(vt.getSettings&&vt.getSettings())||{},as=(at.getSettings&&at.getSettings())||{};
 if(as.restrictOwnAudio===true)return true;if(vs.displaySurface==="browser")return true;if(as.restrictOwnAudio===false)return false;
 const sup=(navigator.mediaDevices.getSupportedConstraints&&navigator.mediaDevices.getSupportedConstraints())||{},ac=(at.getConstraints&&at.getConstraints())||{};
 return !!sup.restrictOwnAudio&&(ac.restrictOwnAudio===true||ac.restrictOwnAudio==null)};
VK.shareSound=async S2=>{const at=S2.stream.getAudioTracks()[0];
 if(!at){S2.sound=VK.cfg.shareSound?(typeof AudioEncoder==="undefined"||typeof MediaStreamTrackProcessor==="undefined"?"This browser cannot send screen sound.":"No sound: tick \"Share audio\" in the browser's picker to send it."):"Screen sound is off (voice settings).";return}
 if(!VK.soundSafe(S2.track,at)){try{at.stop()}catch(e){}S2.stream.removeTrack(at);S2.sound="No sound: this browser cannot keep the voice chat out of a whole-screen share. Share a browser tab to send its sound, or update the browser.";return}
 S2.atrack=at;S2.sound="on";let rd;try{rd=new MediaStreamTrackProcessor({track:at}).readable.getReader()}catch(e){S2.sound="This browser cannot send screen sound.";return}S2.areader=rd;
 const mk=async(rate,ch)=>{const cfg={codec:"opus",sampleRate:rate,numberOfChannels:ch,bitrate:ch>1?96000:64000,opus:{frameDuration:20000,application:"audio"}};
  try{const r=await AudioEncoder.isConfigSupported(cfg);if(!r.supported)return null}catch(e){return null}
  const enc=new AudioEncoder({output:c=>{if(S2.stopped||!S2.ws||S2.ws.readyState!==1||S2.ws.bufferedAmount>1.5e6||S2.muteSnd)return;const d=new Uint8Array(c.byteLength+1);d[0]=0x11;c.copyTo(d.subarray(1));if(d.length<=4001){S2.ws.send(d);S2.sndSent=(S2.sndSent||0)+1}},error:e=>{console.warn("screen sound",e);S2.aenc=null}});
  enc.configure(cfg);return enc};
 (async()=>{for(;;){const r=await rd.read().catch(()=>({done:true}));if(r.done||S2.stopped){if(r.value)r.value.close();break}const a=r.value;
   try{if(!S2.aenc&&!S2.afail){const ch=Math.min(2,a.numberOfChannels);S2.aenc=await mk(a.sampleRate,ch);if(!S2.aenc){S2.afail=true;S2.sound="This browser cannot code the screen's sound.";VK.previewNote(S2)}}
    if(S2.aenc&&S2.aenc.state==="configured"&&a.numberOfChannels<=2&&S2.aenc.encodeQueueSize<10)S2.aenc.encode(a)}catch(e){console.warn(e)}finally{a.close()}}})()};
VK.shareEnd=S2=>{if(S2.unfeed)S2.unfeed();if(S2.stopTicker){try{S2.stopTicker()}catch(e){}S2.stopTicker=null}clearInterval(S2.timer);if(S2.onVis){document.removeEventListener("visibilitychange",S2.onVis);S2.onVis=null}if(S2.vid){try{S2.vid.pause();S2.vid.srcObject=null;S2.vid.remove()}catch(e){}S2.vid=null}S2.scaleCv=S2.camCv=null;try{S2.areader&&S2.areader.cancel()}catch(e){}try{S2.atrack&&S2.atrack.stop()}catch(e){}try{S2.aenc&&S2.aenc.state!=="closed"&&S2.aenc.close()}catch(e){}S2.aenc=null;VK.previewClose()};
// hearing it: one decoder and play-out queue for each person sharing
VK.snd={};VK.sndOff={};
VK.sndCtx=()=>{if(!VK.sctx||VK.sctx.state==="closed"){try{VK.sctx=new AudioContext({latencyHint:"interactive",sampleRate:48000})}catch(e){VK.sctx=new AudioContext()}if(VK.sinkId&&!VK.direct&&VK.sctx.setSinkId)VK.sctx.setSinkId(VK.sinkId).catch(()=>{})}if(VK.sctx.state==="suspended")VK.sctx.resume().catch(()=>{});return VK.sctx};
VK.soundIn=b=>{const s=new DataView(b.buffer,b.byteOffset).getUint32(4),data=b.subarray(8),L=VK.last;if(!L||typeof AudioDecoder==="undefined")return;const u=L.users[s];
 if(!u||!u.share||VK.hidden[s]||(u.channel||0)!==L.chan||VK.sndOff[s])return;let x=VK.snd[s];
 if(!x||x.dec.state==="closed"){const ctx=VK.sndCtx();x=VK.snd[s]={ctx,next:0,ts:0,name:u.name};
  x.dec=new AudioDecoder({output:a=>VK.sndPlay(s,a),error:()=>{delete VK.snd[s]}});try{x.dec.configure({codec:"opus",sampleRate:48000,numberOfChannels:2})}catch(e){delete VK.snd[s];return}}
 x.got=(x.got||0)+1;x.name=u.name;try{x.dec.decode(new EncodedAudioChunk({type:"key",timestamp:(x.ts+=20000),data}))}catch(e){}};
VK.sndPlay=(s,a)=>{const x=VK.snd[s];if(!x){a.close();return}const ctx=x.ctx,n=a.numberOfFrames,ch=Math.min(2,a.numberOfChannels),buf=ctx.createBuffer(ch,n,a.sampleRate);
 try{for(let c=0;c<ch;c++){const p=new Float32Array(n);a.copyTo(p,{planeIndex:c,format:"f32-planar"});buf.copyToChannel(p,c)}}catch(e){a.close();return}a.close();
 if(!x.g){x.g=ctx.createGain();x.g.connect(VK.out(ctx))}const ov=VK.outVol==null?1:VK.outVol;x.g.gain.value=(VK.sndOff[s]||VK.lmute(x.name)?0:VK.svol(x.name))*ov;
 const src=ctx.createBufferSource();src.buffer=buf;src.connect(x.g);const now=ctx.currentTime;let t=x.next;if(t<now+0.03||t>now+0.5)t=now+0.12;src.start(t);x.next=t+buf.duration;
 if(!VK.lmute(x.name)&&VK.vol(x.name)>0)VK.heardAt=Math.max(VK.heardAt,Date.now()+(t+buf.duration-now)*1000+250)};
VK.sndDrop=s=>{const x=VK.snd[s];if(!x)return;delete VK.snd[s];try{x.dec.close()}catch(e){}try{x.g&&x.g.disconnect()}catch(e){}};
VK.sndKeep=want=>{for(const s of Object.keys(VK.snd))if(!want.some(u=>String(u.session)===s))VK.sndDrop(s)};
VK.sndReset=()=>{for(const s of Object.keys(VK.snd))VK.sndDrop(s);VK.sndOff={}};
// binary messages from the voice connection: true when it was a screen's picture or sound
VK.binIn=b=>{if(b.length>8&&b[0]===255&&b[1]===255&&b[2]===255){if(b[3]===255&&b.length>9){VK.videoIn(b);return true}if(b[3]===254){VK.soundIn(b);return true}}return false};

// ---- what I share, small, in a corner (1.0): it can be moved, made small or closed ----
VK.prevPos=()=>{try{return JSON.parse(localStorage.getItem("at_vkprev")||"null")}catch(e){return null}};
VK.previewOpen=S2=>{VK.previewClose();if(!VK.cfg.preview)return;const el=document.createElement("div");el.className="vkprev";el.id="vkprev";
 el.innerHTML=`<div class="vkpbar" title="Drag to move"><span class="vkpt">${S2.cam?"Your camera":"Your screen"}: what others see</span><span class="vkpsnd"></span><button type="button" data-p="min" title="Make small" aria-label="Make small">–</button><button type="button" data-p="close" title="Close the preview (sharing goes on)" aria-label="Close preview">✕</button></div><video muted playsinline autoplay></video><div class="vkpfoot">${S2.cam?`<button type="button" class="btn sm" data-p="flip" hidden title="Use your next camera (front or back)">Switch camera</button>`:""}<button type="button" class="btn sm" data-p="stop">${S2.cam?"Stop camera":"Stop sharing"}</button></div>`;
 const v=el.querySelector("video");v.srcObject=new MediaStream([S2.track]);v.play().catch(()=>{});
 const p=VK.prevPos();if(p){el.style.left=p.x+"px";el.style.top=p.y+"px";el.style.right="auto";el.style.bottom="auto";if(p.min)el.classList.add("min")}
 el.querySelector('[data-p="min"]').onclick=()=>{el.classList.toggle("min");VK.prevSave(el)};
 el.querySelector('[data-p="close"]').onclick=()=>VK.previewClose();
 el.querySelector('[data-p="stop"]').onclick=()=>VK.shareStop();
 const fl=el.querySelector('[data-p="flip"]');if(fl){fl.onclick=()=>{fl.disabled=true;VK.camSwitch().catch(e=>console.warn("camera switch",e)).finally(()=>{fl.disabled=false})};VK.previewCams(S2)}
 v.ondblclick=()=>{el.classList.remove("min");el.classList.toggle("big")};
 const bar=el.querySelector(".vkpbar");bar.onpointerdown=e=>{if(e.target.closest("button"))return;e.preventDefault();bar.setPointerCapture(e.pointerId);const r=el.getBoundingClientRect(),dx=e.clientX-r.left,dy=e.clientY-r.top;
  bar.onpointermove=m=>{const x=Math.max(0,Math.min(innerWidth-r.width,m.clientX-dx)),y=Math.max(0,Math.min(innerHeight-28,m.clientY-dy));el.style.left=x+"px";el.style.top=y+"px";el.style.right="auto";el.style.bottom="auto"};
  bar.onpointerup=()=>{bar.onpointermove=bar.onpointerup=null;VK.prevSave(el)}};
 document.body.appendChild(el);VK.prev=el;VK.previewNote(S2);
 VK.prevFit=()=>{if(!el.isConnected)return;const r=el.getBoundingClientRect();if(r.right>innerWidth||r.bottom>innerHeight){el.style.left=Math.max(0,Math.min(r.left,innerWidth-r.width))+"px";el.style.top=Math.max(0,Math.min(r.top,innerHeight-28))+"px";el.style.right="auto";el.style.bottom="auto"}};addEventListener("resize",VK.prevFit)};
VK.prevSave=el=>{const r=el.getBoundingClientRect();try{localStorage.setItem("at_vkprev",JSON.stringify({x:Math.round(r.left),y:Math.round(r.top),min:el.classList.contains("min")}))}catch(e){}};
VK.previewNote=S2=>{const el=VK.prev;if(!el||!S2)return;const n=el.querySelector(".vkpsnd");if(!n)return;const on=S2.sound==="on";
 n.textContent=on?(S2.muteSnd?"🔇":"🔊"):"🔇";n.title=on?(S2.muteSnd?"Screen sound paused: click to send it again":"Screen sound is going out (without the voice chat): click to pause it"):S2.sound;n.style.cursor=on?"pointer":"help";
 n.onclick=on?()=>{S2.muteSnd=!S2.muteSnd;VK.previewNote(S2)}:null;
 if(S2.app){n.style.cursor="pointer";n.title=(on?"Screen sound is going out without Action Tunnel's voice chat":S2.sound)+": click to choose what is heard";n.onclick=()=>VK.sndMenu(n)}};
VK.previewClose=()=>{const el=VK.prev||document.getElementById("vkprev");VK.prev=null;if(VK.prevFit)removeEventListener("resize",VK.prevFit);if(!el)return;const v=el.querySelector("video");if(v)v.srcObject=null;el.remove()};
VK.previewShow=()=>{if(VK.share&&!VK.prev){const c=VK.cfg.preview;VK.cfg.preview=true;VK.previewOpen(VK.share);VK.cfg.preview=c}};

// the picture size from an H.265 key frame's SPS (WebCodecs shows a 1280x720 crop without it)
function rtcHevcSize(a){for(let i=0;i+5<a.length;i++){if(a[i]||a[i+1]||a[i+2]!==1||((a[i+3]>>1)&63)!==33)continue;
  const d=[];let z=0;for(let j=i+5;j<a.length&&d.length<96;j++){const c=a[j];if(z>=2&&c===3){z=0;continue}z=c?0:z+1;d.push(c)}
  let p=0;const u=n=>{let v=0;while(n--){v=v*2+((d[p>>3]>>(7-(p&7)))&1);p++}return v},ue=()=>{let n=0;while(n<31&&!u(1))n++;return (2**n)-1+u(n)};
  u(4);const sub=u(3);u(1);u(96);const has=[];for(let k=0;k<sub;k++)has.push([u(1),u(1)]);if(sub)for(let k=sub;k<8;k++)u(2);has.forEach(([pr,lv])=>{if(pr)u(88);if(lv)u(8)});
  ue();const chroma=ue();if(chroma===3)u(1);let wd=ue(),ht=ue();
  if(u(1)){const l=ue(),r=ue(),t=ue(),b=ue(),sx=chroma===1||chroma===2?2:1,sy=chroma===1?2:1;wd-=(l+r)*sx;ht-=(t+b)*sy}
  return wd>0&&ht>0?{w:wd,h:ht}:null}
 return null}
// ---- H.265 where everyone watching plays it ----
// Viewers need the Annex B form, with the picture's description inside each key frame. Safari
// can ignore the request for it and put the description beside the stream, which no viewer gets.
VK.hevcSendable=d=>{if(rtcHevcSize(d))return true;VK.noteErr("share-hevc","this device's H.265 cannot be sent to viewers: using H.264");return false};
// One stream goes to every viewer, so the sharer sends H.265 only when the server says all of
// them can play it (flag 2 on a frame), and changes back in the same stream when that stops.
VK.hevcOk=false;
const VK_HEVC="hev1.1.6.L153.B0";
(async()=>{try{VK.hevcOk=!!(await VideoDecoder.isConfigSupported({codec:VK_HEVC,codedWidth:1920,codedHeight:1080})).supported;if(VK.hevcOk&&VK.want&&VK.send)VK.send({t:"video",on:true,audio:true,hevc:true})}catch(e){}})();
// before a frame goes to a viewer's decoder: a key frame may change the format (and an H.265
// one its size), a delta of the other format is left out. false: skip this frame.
VK.fmt=(v,codec,hevc,key,data)=>{const size=hevc&&key?rtcHevcSize(data):null,dim=size?size.w+"x"+size.h:"";
 if(!key)return !!v.hevc===hevc;
 if(!!v.hevc===hevc&&(!hevc||v.dim===dim))return true;
 v.hevc=hevc;v.dim=dim;
 try{v.dec.configure(Object.assign({codec:hevc?VK_HEVC:codec,optimizeForLatency:true,hardwareAcceleration:"no-preference"},size?{codedWidth:size.w,codedHeight:size.h}:{}))}catch(e){return false}
 return true};
// the sharer's side: the server's word on H.265 (the Windows app's native capture is told too)
VK.twinClose=S2=>{const e=S2.enc2;S2.enc2=null;S2.twinOk=false;if(e)try{e.close()}catch(_){}};
// mixed: only some of those watching play H.265. With the one-codec choice off, both are sent.
VK.shareHevc=(on,mixed)=>{const S2=VK.share;if(!S2||S2.cam)return;S2.hevcOk=on;if(mixed!==undefined)S2.mixed=mixed;
 const twin=!!S2.mixed&&!on&&!VK.cfg.oneCodec&&VK.cfg.shareCodec!=="h264";
 if(!!S2.wantTwin!==twin){S2.wantTwin=twin;S2.key=true;if(S2.native){try{window.chrome.webview.postMessage("vshare:twin:"+(twin?1:0))}catch(e){}}else if(!twin)VK.twinClose(S2)}
 on=on&&VK.cfg.shareCodec!=="h264";if(!!S2.wantHevc===on)return;S2.wantHevc=on;
 if(S2.native){try{window.chrome.webview.postMessage("vshare:hevc:"+(on?1:0))}catch(e){}return}
 if(!S2.noHevc){if(S2.enc){try{S2.enc.close()}catch(e){}S2.enc=null}S2.key=true}VK.pubSync(S2)};

// ---- figures of a shared screen, as the remote screen shows them ----
// The sharer measures what it sends and tells the viewers; each viewer measures what it shows.
VK.sent={};
VK.codecName=c=>{c=String(c||"");return /^avc/.test(c)?"H.264":/^(hev|hvc)/.test(c)?"H.265":/^vp8/.test(c)?"VP8":/^(vp09|vp9)/.test(c)?"VP9":c||"video"};
VK.rate=b=>b>=1048576?(b/1048576).toFixed(1)+" MB/s":Math.round(b/1024)+" KB/s";
VK.limText={net:"held back by the sharer's upload",enc:"held back by the sharer's encoding",still:"the screen changed less often"};
// o: {codec,w,h,fps,bytes (a second),sent,want,lim}; fps is null on the sharer's own side
VK.statLine=o=>[o.rtc?"WebRTC":"through the Cluster Master",VK.codecName(o.codec),o.w&&o.h?o.w+"×"+o.h:"",(o.fps!=null?Math.round(o.fps)+" fps":"")+(o.sent!=null?(o.fps!=null?" (sent ":"sending ")+Math.round(o.sent)+(o.want?"/"+o.want:"")+(o.fps!=null?")":" fps"):""),o.bytes?VK.rate(o.bytes):"",o.lim||""].filter(Boolean).join(" · ");
VK.statShow=(box,text)=>{if(!box)return;let e=box.querySelector(":scope>.vkstat");if(!e){e=document.createElement("div");e.className="vkstat";box.appendChild(e)}if(e.textContent!==text)e.textContent=e.title=text};
VK.statsIn=(s,o)=>{if(!o||typeof o!=="object")return;VK.sent[s]={o,at:Date.now()};const L=VK.last,u=L&&L.users[s];if(u&&VK.pops[u.name])VK.bcPost({t:"vs",name:u.name,o})};
// what a viewer (v counts its own pictures and bytes) shows, with the sharer's figures when fresh
VK.viewStat=(v,codec,sent,secs,behind)=>{const fps=(v.nf||0)/secs,bytes=(v.nb||0)/secs;v.nf=v.nb=0;const o=sent&&Date.now()-sent.at<7000?sent.o:null;
 const w=v.rtcLive&&v.vid&&v.vid.videoWidth?v.vid.videoWidth:v.cv.width,h=v.rtcLive&&v.vid&&v.vid.videoHeight?v.vid.videoHeight:v.cv.height;
 const lim=behind?"held back by this device's drawing":o&&o.lim&&VK.limText[o.lim]?VK.limText[o.lim]:o&&o.fps&&fps<o.fps*.75?"held back on the way to this device":"";
 return VK.statLine({rtc:!!v.rtcLive,codec:v.hevc?"hvc1":codec,w,h,fps,bytes,sent:o&&o.fps,want:o&&o.want,lim})};
// why a share is or is not H.265, for Diagnostics
VK.hevcState=S2=>S2.isHevc?"in use":S2.noHevc?"this device cannot encode it":VK.cfg.shareCodec==="h264"?"H.264 chosen":!S2.hevcOk?"not everyone watching plays it":"asked, encoder gave H.264";
// the sharer's own figures as one line (full pictures sent and asked for, encoder starts)
VK.sharerLine=o=>!o?"no figures from the sharer":[VK.codecName(o.codec),o.w+"x"+o.h,(o.fps||0)+"/"+(o.want||0)+" fps",VK.rate(o.bytes||0),o.br?"target "+Math.round(o.br/1000)+" kbit/s":"",o.app?"app capture":o.rtc?"WebRTC video":"browser encoder","full pictures "+(o.kf||0)+" sent, "+(o.ka||0)+" asked for","encoder starts "+(o.es||0),o.big?"too big "+o.big:"",o.lim?"limit "+o.lim:"",o.hv?"H.265: "+o.hv:""].filter(Boolean).join(", ");
// what was last seen of each shared screen, kept after it ends for Diagnostics
VK.seen={};
VK.seenNote=(s,v,line)=>{const x=VK.sent[s];VK.seen[s]={at:new Date().toISOString(),line:`here: ${line}; sharer: ${VK.sharerLine(x&&x.o)}`}};
// the sharer's side: count, show it under the preview, tell the viewers
VK.shareStat=secs=>{const S2=VK.share;if(!S2||S2.cam||!S2.codec)return;
 const fps=(S2.nf||0)/secs,bytes=(S2.nb||0)/secs,want=Math.max(S2.native?S2.want:VK.shareQ().fps,Math.round(fps));
 const lim=S2.skNet?"net":S2.skEnc>2?"enc":fps<want*.8?"still":"";S2.nf=S2.nb=S2.skNet=S2.skEnc=0;
 const o={codec:S2.isHevc?"hvc1":S2.codec,w:S2.w||0,h:S2.h||0,fps:Math.round(fps*10)/10,want,bytes:Math.round(bytes),lim,br:S2.br||0,kf:S2.kf||0,ka:S2.asked||0,es:S2.sets||0,big:S2.big||0,hv:VK.hevcState(S2),app:S2.native?1:0,rtc:S2.pub&&S2.pub.live?1:0};
 if(S2.ws&&S2.ws.readyState===1)S2.send({t:"vstats",s:o});
 VK.statShow(VK.prev,VK.statLine({rtc:!!o.rtc,codec:o.codec,w:o.w,h:o.h,fps:null,sent:o.fps,want,bytes,lim:VK.limText[lim]}));VK.pubSync(S2);VK.pubStats(S2)};
VK.statAt=Date.now();
setInterval(()=>{const secs=(Date.now()-VK.statAt)/1000;VK.statAt=Date.now();if(!(secs>0))return;VK.shareStat(secs);
 for(const s of Object.keys(VK.views||{})){const v=VK.views[s];if(v.cam||!v.got)continue;const line=VK.viewStat(v,v.codec,VK.sent[s],secs,v.dec&&v.dec.decodeQueueSize>5);VK.statShow(v.el,line);VK.seenNote(s,v,line)}},2000);

// the bars over a shared screen hide after 3 quiet seconds, as the video player's do; moving or
// tapping brings them back. They stay while the pointer rests on them or one of them has the keys.
VK.idleWire=el=>{let t=0;const bars=()=>el.querySelectorAll(":scope>.vkvbar,:scope>.vkstat"),wake=()=>{el.classList.remove("vkidle");clearTimeout(t);t=setTimeout(rest,3000)};
 const rest=()=>{if(!el.isConnected)return;if([...bars()].some(b=>b.matches(":hover")&&matchMedia("(hover:hover)").matches||b.querySelector(":focus-visible")))return wake();el.classList.add("vkidle")};
 ["pointermove","pointerdown","wheel","keyup","focusin"].forEach(x=>el.addEventListener(x,wake,{passive:true}));
 el.addEventListener("pointerleave",e=>{if(e.pointerType==="mouse"){clearTimeout(t);t=setTimeout(rest,600)}});wake()};
// A full-screen share whose sharer dropped keeps its tile (and so full screen) for a while: they
// come back as a new session, and only a click could put the page in full screen again.
VK.kept=[];
VK.isFull=el=>el.classList.contains("vkmax")||el===(document.fullscreenElement||document.webkitFullscreenElement);
VK.keep=(v,chan)=>{const el=v.el,k={el,name:v.name,cam:v.cam,chan};VK.kept.push(k);
 el.classList.remove("live","vkidle");el.innerHTML=`<div class="vkvwait">${VK.esc(String(v.name).split("@")[0])}'s ${v.cam?"webcam":"screen"} dropped. Waiting for it to come back (Esc to leave full screen).</div>`;
 const until=Date.now()+45000;k.t=setInterval(()=>{if(Date.now()>until||!VK.isFull(el)){VK.unkeep(k);VK.maxDrop(el);VK.resync()}},500)};
VK.unkeep=k=>{clearInterval(k.t);VK.kept=VK.kept.filter(x=>x!==k)};
// watching a shared screen, here or in its own window, is use of the channel however quiet
VK.watching=()=>Object.values(VK.views).some(v=>v.got&&v.el.isConnected)||Object.values(VK.popLive).some(Boolean);
// viewing: a tile for each person sharing in my channel, inside box
// viewing: WebRTC <video> for low-latency H.264, with guarded WS VideoDecoder fallback
// the server stops sending a picture that comes directly, and starts again when that ends
VK.vrtcDirect=(s,v,on)=>{if(!!v.direct===on)return;v.direct=on;if(!on)v.wait=true;if(VK.send)try{VK.send({t:"vdirect",session:+s,on})}catch(e){}};
VK.vrtcClose=s=>{const v=VK.views[s];if(!v)return;VK.vrtcDirect(s,v,false);if(v.rtc){try{v.rtc.close()}catch(e){}v.rtc=null}v.rtcLive=false;if(v.vid){try{v.vid.srcObject=null}catch(e){}v.vid.style.display="none"}if(v.cv)v.cv.style.display="";if(VK.send)try{VK.send({t:"vsig_bye",session:+s});VK.send({t:"vvrtc_close",session:+s})}catch(e){}};
VK.vrtcOpen=async(s,send)=>{const v=VK.views[s];if(!v||typeof RTCPeerConnection==="undefined"||!v.vid||!/^avc/i.test(v.codec||""))return;
 VK.vrtcClose(s);const g=(v.rtcGen=(v.rtcGen||0)+1);
 try{const pc=new RTCPeerConnection({iceServers:[{urls:["stun:stun.cloudflare.com:3478","stun:stun.l.google.com:19302"]}]});
  v.rtc=pc;pc.addTransceiver("video",{direction:"recvonly"});pc.addTransceiver("audio",{direction:"recvonly"});
  const count=()=>{if(!v.rtcLive||v.rtcGen!==g||!v.vid)return;v.nf=(v.nf||0)+1;if(v.vid.requestVideoFrameCallback)v.vid.requestVideoFrameCallback(count)};
  pc.ontrack=ev=>{try{ev.receiver.jitterBufferTarget=0}catch(_){}try{ev.receiver.playoutDelayHint=0}catch(_){} // no more waiting than needed, as Play Together
   if(v.rtcGen!==g||!v.vid||ev.track.kind!=="video")return;const st=ev.streams&&ev.streams[0]||new MediaStream([ev.track]);v.vid.srcObject=st;
   const live=()=>{if(v.rtcGen!==g||!v.vid||!v.vid.videoWidth)return;if(!v.rtcLive){v.rtcLive=true;VK.vrtcDirect(s,v,true);v.got=true;v.vid.style.display="";if(v.cv)v.cv.style.display="none";v.el.classList.add("live");if(v.vid.requestVideoFrameCallback)v.vid.requestVideoFrameCallback(count)}};
   v.vid.onloadeddata=live;v.vid.onresize=live;v.vid.play().catch(()=>{})};
  pc.onconnectionstatechange=()=>{if(v.rtcGen!==g)return;if(pc.connectionState==="failed"||pc.connectionState==="closed")VK.vrtcClose(s)};
  const off=await pc.createOffer();await pc.setLocalDescription(off);
  await new Promise(res=>{if(pc.iceGatheringState==="complete")return res();const t=setTimeout(res,1200);const done=()=>{if(pc.iceGatheringState==="complete"){clearTimeout(t);pc.removeEventListener("icegatheringstatechange",done);res()}};pc.addEventListener("icegatheringstatechange",done)});
  if(v.rtcGen!==g||!pc.localDescription)return;
  send({t:"vsig",session:+s,sdp:pc.localDescription.sdp});
 }catch(e){if(v.rtcGen===g)VK.vrtcClose(s)}};
VK.vrtcAnswer=async m=>{if(!m||!m.session||!m.sdp)return;const v=VK.views[m.session];if(!v||!v.rtc)return;try{await v.rtc.setRemoteDescription({type:"answer",sdp:m.sdp})}catch(e){VK.vrtcClose(m.session)}};
// the sharer changed what they share: the direct picture is made anew
VK.vrtcRedo=s=>{if(!VK.views[s]||!VK.send)return;VK.vrtcOpen(s,VK.send);VK.viewReset(s);VK.send({t:"vkey",session:+s})};
VK.videoIn=b=>{const dv=new DataView(b.buffer,b.byteOffset),s=dv.getUint32(4),key=b[8]&1,data=b.subarray(9),hevc=!!(b[8]&2),v=VK.views[s];VK.popFwd(s,key,data,hevc);if(v)v.nb=(v.nb||0)+data.length;if(!v||v.rtcLive||!v.dec||v.dec.state==="closed")return;
 if(v.dec.decodeQueueSize>60){if(!v.wait)VK.viewReset(s);return}
 if(v.wait&&!key){const t=performance.now();if(VK.send&&t-(v.askAt||0)>2000){v.askAt=t;VK.send({t:"vkey",session:s})}return}if(!VK.fmt(v,v.codec,hevc,!!key,data))return;v.wait=false;const ts=Math.max((v.ts||0)+1,Math.round(performance.now()*1000));v.ts=ts;try{v.dec.decode(new EncodedVideoChunk({type:key?"key":"delta",timestamp:ts,data}))}catch(e){VK.viewReset(s)}};
document.addEventListener("visibilitychange",()=>{if(document.visibilityState!=="visible"||!VK.send)return;for(const s of Object.keys(VK.views)){const v=VK.views[s];if(v&&(v.wait||!v.got))VK.send({t:"vkey",session:+s})}});
VK.viewReset=s=>{const v=VK.views[s];if(!v)return;const old=v.dec;v.dec=null;v.decGen=(v.decGen||0)+1;if(old)try{old.close()}catch(e){}v.wait=true;VK.viewDec(s);if(VK.send)VK.send({t:"vkey",session:+s})};
VK.viewDec=s=>{const v=VK.views[s];if(!v||!VK.canView())return;
 const gen=(v.decGen=(v.decGen||0)+1);
 const dec=new VideoDecoder({output:f=>{if(v.dec!==dec||v.decGen!==gen||v.rtcLive){f.close();return}const c=v.cv;if(c.width!==f.displayWidth||c.height!==f.displayHeight){c.width=f.displayWidth;c.height=f.displayHeight}c.getContext("2d").drawImage(f,0,0);f.close();v.nf=(v.nf||0)+1;if(!v.got){v.got=true;v.el.classList.add("live")}},error:e=>{if(v.dec!==dec||v.decGen!==gen)return;VK.noteErr("view-dec",String(e&&e.message||e));setTimeout(()=>{if(v.dec===dec&&v.decGen===gen)VK.viewReset(s)},200)}});
 v.dec=dec;
 try{dec.configure({codec:v.codec,optimizeForLatency:true,hardwareAcceleration:"no-preference"})}catch(e){v.err=true}v.wait=true;v.ts=0;v.hevc=false;v.dim=""};
// users: session → user; send: the page's sender; me/chan: my session and channel
VK.sync=(box,users,me,chan,send)=>{VK.send=send;VK.last=box?{box,users,me,chan,send}:null;if(!box)return;VK.bcOpen();const want=Object.values(users).filter(u=>u.session!==me&&(u.channel||0)===chan&&u.share&&!VK.hidden[u.session]);
 const on=want.length>0;if(on!==VK.want){VK.want=on;send({t:"video",on,audio:true,hevc:VK.hevcOk})}
 VK.sndKeep(want);
 for(const k of [...VK.kept])if(k.chan!==chan){VK.unkeep(k);VK.maxDrop(k.el)}
 VK.popNote(want);const tiles=want.filter(u=>!VK.pops[u.name]);
 for(const s of Object.keys(VK.views)){const u=users[s];if(!tiles.includes(u)||VK.views[s].codec!==u.share||VK.views[s].cam!==!!u.cam){const v=VK.views[s];VK.vrtcClose(s);try{v.dec&&v.dec.close()}catch(e){}
   // full screen stays unless they stopped sharing or left the channel
   if(VK.isFull(v.el)&&(!u||tiles.includes(u)))VK.keep(v,chan);else VK.maxDrop(v.el);delete VK.views[s]}}
 box.querySelectorAll(".vkvout").forEach(el=>{if(!want.some(u=>VK.pops[u.name]&&u.name===el.dataset.name))el.remove()});
 for(const u of want){if(!VK.pops[u.name]||box.querySelector(`.vkvout[data-name="${CSS.escape(u.name)}"]`))continue;const el=document.createElement("div");el.className="vkvout";el.dataset.name=u.name;
  el.innerHTML=`<span class="vkvn">${VK.esc(String(u.name).split("@")[0])}'s ${VK.what(u)} is in its own window</span><button type="button" class="btn sm ghost">Show it here</button>`;
  el.querySelector("button").onclick=()=>{VK.bcPost({t:"close",name:u.name});delete VK.pops[u.name];VK.resync()};box.appendChild(el)}
 for(const u of tiles){if(VK.views[u.session])continue;
  const k=VK.kept.find(x=>x.name===u.name&&x.cam===!!u.cam);if(k)VK.unkeep(k);
  const el=k?k.el:document.createElement("div");if(!k)el.className="vkv";
  el.innerHTML=`<canvas></canvas><video autoplay muted playsinline disablepictureinpicture style="display:none"></video><div class="vkvbar"><span class="vkvn">${VK.esc(String(u.name).split("@")[0])}'s ${VK.what(u)}</span>${VK.popFn?`<button type="button" data-vk="pop" title="Pop out: their ${VK.what(u)} in a window of its own" aria-label="Pop out">${atIcon("popout",14)}</button>`:""}${u.cam?"":`<button type="button" data-vk="snd" title="Their screen's sound: click to turn it off or on here" aria-label="Screen sound">${VK.sndOff[u.session]?"🔇":"🔊"}</button><input type="range" class="vksvol" data-vk="svol" min="0" max="200" step="5" value="${Math.round(VK.svol(u.name)*100)}" aria-label="Screen sound volume" title="Screen sound volume">`}<button type="button" data-vk="full" title="Full screen" aria-label="Full screen">${atIcon("full",14)}</button><button type="button" data-vk="hide" title="Hide (right-click their name to show it again)" aria-label="Hide">✕</button></div><div class="vkvwait">${VK.canView()?"Waiting for the picture…":"This browser cannot show shared screens."}</div>`;
  const bar=el.querySelector(".vkvbar");bar.ondblclick=e=>e.stopPropagation();
  {const p=bar.querySelector('[data-vk="pop"]');if(p)bar.querySelector('[data-vk="full"]').before(p)} // sound, pop out, full screen: as on the other players
  if(VK.popFn)el.querySelector('[data-vk="pop"]').onclick=()=>{VK.maxExit(el);VK.pops[u.name]=Date.now();VK.popFn(u.name);VK.resync()};
  const v=VK.views[u.session]={el,name:u.name,cv:el.querySelector("canvas"),vid:el.querySelector("video"),codec:u.share,cam:!!u.cam,wait:true,ts:0,rtc:null,rtcLive:false};
  el.querySelector('[data-vk="full"]').onclick=e=>{e.stopPropagation();VK.fullToggle(el)};
  el.querySelector('[data-vk="hide"]').onclick=()=>{VK.maxExit(el);VK.hidden[u.session]=true;VK.sync(box,users,me,chan,send)};
  if(!u.cam)el.querySelector('[data-vk="snd"]').onclick=e=>{const s=u.session;VK.sndOff[s]=!VK.sndOff[s];if(VK.sndOff[s])VK.sndDrop(String(s));else VK.unlock();e.currentTarget.textContent=VK.sndOff[s]?"🔇":"🔊";VK.apply()};
  const sv=el.querySelector('[data-vk="svol"]');if(sv){sv.oninput=e=>{e.stopPropagation();VK.screenVol(u.name,+sv.value/100)};sv.onclick=e=>e.stopPropagation();sv.ondblclick=e=>e.stopPropagation()}
  el.ondblclick=()=>VK.fullToggle(el);
  if(!el._vkWired){el._vkWired=true;VK.idleWire(el)}
  if(!k||!VK.isFull(el))box.appendChild(el); // moving a full-screen tile would end full screen
  VK.viewDec(u.session);VK.vrtcOpen(u.session,send);send({t:"vkey",session:u.session})}
 box.classList.toggle("on",want.length>0||VK.kept.length>0)};
VK.reset=()=>{VK.last=null;VK.udpStop();VK.popNote([]);for(const s of Object.keys(VK.views)){VK.vrtcClose(s);try{VK.views[s].dec&&VK.views[s].dec.close()}catch(e){}VK.maxDrop(VK.views[s].el)}VK.views={};for(const k of [...VK.kept]){VK.unkeep(k);VK.maxDrop(k.el)}VK.want=false;VK.pingStop();VK.sndReset();if(VK.share)VK.shareStop(true);else VK.shareMark()};

// ---- a shared screen in a window of its own (0.9.9) ----
// The window ("#/pop/share/<name in hex>") has no voice connection of its own: the page that is
// in voice passes it the coded pictures over a BroadcastChannel (same browser profile: the
// Windows app's pop-outs and browser popups both qualify) and it decodes them itself. The
// window says hello every 2 s; with no hello for 7 s the picture comes back to the voice page.
VK.pops={};VK.popLive={};
VK.hex=n=>[...new TextEncoder().encode(String(n))].map(b=>b.toString(16).padStart(2,"0")).join("");
VK.unhex=h=>{try{return new TextDecoder().decode(new Uint8Array((String(h).match(/[0-9a-f]{2}/gi)||[]).map(x=>parseInt(x,16))))}catch(e){return""}};
VK.bcOpen=()=>{if(VK.bc||typeof BroadcastChannel==="undefined")return VK.bc;VK.bc=new BroadcastChannel("at_vkshare");VK.bc.onmessage=e=>VK.bcIn(e.data||{});
 setInterval(()=>{let ch=false;for(const n of Object.keys(VK.pops))if(Date.now()-VK.pops[n]>7000){delete VK.pops[n];ch=true}if(ch)VK.resync()},2000);return VK.bc};
VK.bcPost=m=>{const c=VK.bcOpen();if(c)try{c.postMessage(m)}catch(e){}};
VK.resync=()=>{const L=VK.last;if(L)VK.sync(L.box,L.users,L.me,L.chan,L.send)};
VK.sharer=name=>{const L=VK.last;if(!L)return null;return Object.values(L.users).find(u=>u.name===name&&u.session!==L.me&&(u.channel||0)===L.chan&&u.share)||null};
// the voice page's side
VK.bcIn=m=>{if(!m.name||m.viewer!==true||!VK.last)return;const u=VK.sharer(m.name);
 if(m.t==="hello"){const isNew=!VK.pops[m.name];VK.pops[m.name]=Date.now();if(isNew){VK.popLive[m.name]=false;VK.resync()}if(u&&(isNew||m.key))VK.send({t:"vkey",session:u.session});if(!u)VK.bcPost({t:"gone",name:m.name});else VK.sndTell(u)}
 else if(m.t==="mute"){if(u){VK.sndOff[u.session]=!!m.v;if(m.v)VK.sndDrop(String(u.session));else{VK.unlock();if(!VK.svol(m.name))VK.screenVol(m.name,1)}const el=VK.views[u.session]&&VK.views[u.session].el,bt=el&&el.querySelector('[data-vk="snd"]');if(bt)bt.textContent=m.v?"🔇":"🔊";VK.apply();VK.sndTell(u)}}
 else if(m.t==="vol"){VK.screenVol(m.name,Math.max(0,Math.min(2,+m.v||0)))}
 else if(m.t==="bye"){if(VK.pops[m.name]){delete VK.pops[m.name];VK.resync()}}};
VK.sndTell=u=>VK.bcPost({t:"snd",name:u.name,off:!!VK.sndOff[u.session],vol:VK.svol(u.name)});
VK.popFwd=(s,key,data,hevc)=>{const L=VK.last;if(!L||!VK.bc)return;const u=L.users[s];if(!u||!VK.pops[u.name])return;VK.bcPost({t:"f",name:u.name,codec:u.share,cam:!!u.cam,key:!!key,hevc,data:data.slice()})};
// tell windows whose person stopped sharing (or left the channel)
VK.popNote=want=>{for(const n of new Set([...Object.keys(VK.popLive),...want.filter(u=>VK.pops[u.name]).map(u=>u.name)])){const u=want.find(x=>x.name===n),live=!!u;if(live!==!!VK.popLive[n]){VK.popLive[n]=live;if(!live)VK.bcPost({t:"gone",name:n});else if(VK.send)VK.send({t:"vkey",session:u.session})}}};
// the window's side: el holds a canvas and a .vkvwait line
VK.popView=(el,name)=>{const P={cv:el.querySelector("canvas"),w:el.querySelector(".vkvwait"),dec:null,codec:"",wait:true,ts:0,got:false},who=VK.esc(String(name).split("@")[0]);
 if(!VK.canView()){P.w.textContent="This browser cannot show shared screens.";return}
 if(typeof BroadcastChannel==="undefined"){P.w.textContent="This browser cannot show a shared screen in its own window.";return}
 // the title says whether this is their screen or their webcam (known once pictures arrive)
 // mute, volume and the connection figures sit in the window's title bar; in full screen, where
 // there is no title bar, the bar over the picture has them
 const vs=el.querySelector('[data-vk="svol"]'),tb=document.createElement("span");tb.className="vktb";tb.innerHTML=`<span class="vkfig"></span><button type="button" data-vk="snd"></button><input type="range" class="vksvol" data-vk="svol" min="0" max="200" step="5" aria-label="Screen sound volume" title="Screen sound volume">`;
 const both=q=>[el.querySelector(q),tb.querySelector(q)].filter(Boolean);
 let off=false,vol=VK.svol(name);
 const drawSnd=()=>{const q=off||!vol;both('[data-vk="snd"]').forEach(b=>{b.textContent=q?"🔇":"🔊";b.title=q?"Screen sound is off: click to hear it":"Turn their screen's sound off";b.setAttribute("aria-label",q?"Unmute screen sound":"Mute screen sound")});both('[data-vk="svol"]').forEach(s=>{if(document.activeElement!==s)s.value=Math.round(vol*100)})};
 both('[data-vk="svol"]').forEach(s=>{s.oninput=()=>{vol=+s.value/100;off=!vol;drawSnd();try{bc.postMessage({t:"vol",name,viewer:true,v:vol})}catch(e){}};s.onclick=s.ondblclick=e=>e.stopPropagation()});
 both('[data-vk="snd"]').forEach(b=>{b.onclick=e=>{e.stopPropagation();off=!(off||!vol);if(!off&&!vol)vol=1;drawSnd();say("mute",false,off)};b.ondblclick=e=>e.stopPropagation()});
 const place=()=>{const pb=document.getElementById("popbar");if(!pb||!pb.querySelector(":scope>b"))return;el.classList.add("intitle");if(!pb.contains(tb))pb.insertBefore(tb,pb.querySelector(":scope>.pslide")||pb.querySelector(":scope>[data-pw=top]")||pb.querySelector(":scope>[data-pw=gear]"))};
 const figures=t=>{const s=tb.querySelector(".vkfig"),short=t.replace(/^through the Cluster Master · /,"");if(s.textContent!==short){s.textContent=short;s.title=t}};
 drawSnd();setTimeout(place);VK.idleWire(el);
 const label=cam=>{tb.querySelectorAll("button,input").forEach(x=>x.hidden=!!cam);both('[data-vk="snd"]').forEach(x=>x.hidden=!!cam);if(vs)vs.hidden=!!cam;if(!!cam===!!VK.popCam)return;VK.popCam=!!cam;const t=el.querySelector(".vkvn");if(t)t.textContent=String(name).split("@")[0]+"'s "+(cam?"webcam":"screen");if(typeof popShell==="function"&&typeof POP!=="undefined"&&POP)popShell()};
 const bc=new BroadcastChannel("at_vkshare"),say=(t,key,v)=>{try{bc.postMessage({t,name,viewer:true,key:!!key,v})}catch(e){}};
 const idle=t=>{figures("");el.classList.remove("live");P.got=false;P.cv.width=P.cv.width;P.w.innerHTML=t};
 const mk=codec=>{try{P.dec&&P.dec.close()}catch(e){}P.codec=codec;P.wait=true;P.ts=0;P.hevc=false;P.dim="";
  P.dec=new VideoDecoder({output:f=>{const c=P.cv;if(c.width!==f.displayWidth||c.height!==f.displayHeight){c.width=f.displayWidth;c.height=f.displayHeight}c.getContext("2d").drawImage(f,0,0);f.close();P.nf=(P.nf||0)+1;P.last=Date.now();if(!P.got){P.got=true;el.classList.add("live")}},
   error:()=>{P.dec=null;P.codec="";say("hello",true)}});
  try{P.dec.configure({codec,optimizeForLatency:true,hardwareAcceleration:"no-preference"})}catch(e){P.dec=null}};
 bc.onmessage=e=>{const m=e.data||{};if(m.name!==name||m.viewer)return;P.owner=Date.now();
  if(m.t==="vs"){P.sent={o:m.o,at:Date.now()}}
  else if(m.t==="snd"){off=m.off;vol=m.vol;drawSnd()}
  else if(m.t==="f"){P.nb=(P.nb||0)+m.data.byteLength;label(m.cam);if(!P.dec||P.dec.state==="closed"||m.codec!==P.codec)mk(m.codec);if(!P.dec)return;if(P.wait&&!m.key)return;if(!VK.fmt(P,P.codec,!!m.hevc,m.key,m.data))return;P.wait=false;
   try{P.dec.decode(new EncodedVideoChunk({type:m.key?"key":"delta",timestamp:(P.ts+=66666),data:m.data}))}catch(_){P.wait=true;say("hello",true)}}
  else if(m.t==="gone"){try{P.dec&&P.dec.close()}catch(_){}P.dec=null;P.codec="";idle(`${who} is not sharing their ${VK.popCam?"webcam":"screen"} right now. It shows here again when they do.`)}
  else if(m.t==="close"){const w=typeof WV!=="undefined"&&WV;if(w)w.postMessage("win:close");else window.close()}};
 say("hello",true);let at=Date.now();const t=setInterval(()=>{const secs=(Date.now()-at)/1000;at=Date.now();place();if(P.got&&!VK.popCam&&secs>0){const line=VK.viewStat(P,P.codec,P.sent,secs,P.dec&&P.dec.decodeQueueSize>5);VK.statShow(el,line);figures(line)}else{figures("");const x=el.querySelector(":scope>.vkstat");if(x)x.remove()}say("hello");if(!P.got&&!P.owner)P.w.textContent=`Waiting for ${who}'s screen… Join voice in Action Tunnel to see it.`},2000);
 addEventListener("pagehide",()=>{clearInterval(t);say("bye")})};

// ---- diagnostics export (copy + .txt download for Voice and Watch Together) ----
VK.browserInfo=()=>{
 const ua=navigator.userAgent||"";
 let b="Unknown",ver="";
 const match=re=>{const m=re.exec(ua);if(m){ver=m[1]||"";return true}return false};
 if(/ActionTunnelApp\//.test(ua)){b="Action Tunnel Android App";match(/ActionTunnelApp\/([^\s]+)/)}
 else if(match(/Edg(?:e|A|iOS)?\/([\d.]+)/))b="Microsoft Edge";
 else if(match(/OPR\/([\d.]+)/))b="Opera";
 else if(match(/CriOS\/([\d.]+)/))b="Chrome (iOS)";
 else if(match(/Chrome\/([\d.]+)/))b="Google Chrome";
 else if(match(/FxiOS\/([\d.]+)/))b="Firefox (iOS)";
 else if(match(/Firefox\/([\d.]+)/))b="Mozilla Firefox";
 else if(/Safari\//.test(ua)&&match(/Version\/([\d.]+)/))b="Safari";
 const wv=!!(window.chrome&&window.chrome.webview);
 const iface=wv?(window.AT_DESKTOP==="linux"?"Action Tunnel Linux Desktop App":"Action Tunnel Windows Desktop App"):
  /ActionTunnelApp\//.test(ua)?"Action Tunnel Android App":
  window.AT_BASE?"Synology DSM Frame":b+(ver?" "+ver:"");
 return {browser:b+(ver?" "+ver:""),interface:iface,ua,platform:navigator.platform||"",mobile:/Mobi|Android|iPhone|iPad/i.test(ua)};
};
VK.diagText=async extra=>{
 extra=extra||{};
 const bi=VK.browserInfo(),lines=[];
 const sec=t=>{lines.push("",`=== ${t} ===`)};
 const kv=(k,v)=>{if(v!==undefined&&v!==null&&v!=="")lines.push(`${k}: ${v}`)};
 lines.push("Diagnostics Report");
 kv("Generated (ISO)",new Date().toISOString());
 kv("Generated (local)",new Date().toString());
 kv("Activity",extra.activity||"Voice / Watch Together");
 kv("App Version",extra.appVersion||(window.S&&S.status&&S.status.version)||"unknown");
 kv("Interface",bi.interface);
 kv("Browser",bi.browser);
 kv("Mobile",bi.mobile);
 kv("Platform",bi.platform);
 kv("User-Agent",bi.ua);
 kv("Page Path",location.pathname+(location.search?" (query omitted)":""));
 kv("Secure Context",window.isSecureContext);
 kv("Online",navigator.onLine);
 kv("Visibility",document.visibilityState);
 kv("Viewport",`${window.innerWidth}x${window.innerHeight} @ ${window.devicePixelRatio||1}x`);
 kv("Screen",`${screen.width}x${screen.height}`);
 try{const d=localStorage.getItem("at_device_id");if(d)kv("Device ID (prefix)",d.slice(0,8)+"...")}catch(_){}

 sec("Audio & WebCodecs Support");
 const actx=extra.audioCtx||VK.sctx;
 kv("AudioContext API",typeof AudioContext!=="undefined");
 if(actx){kv("AudioContext state",actx.state);kv("AudioContext sampleRate",actx.sampleRate);if(actx.baseLatency!=null)kv("baseLatency",actx.baseLatency);if(actx.outputLatency!=null)kv("outputLatency",actx.outputLatency)}
 kv("setSinkId supported",typeof AudioContext!=="undefined"&&"setSinkId" in AudioContext.prototype);
 kv("AudioEncoder API",typeof AudioEncoder!=="undefined");
 kv("AudioDecoder API",typeof AudioDecoder!=="undefined");
 kv("Opus from WebAssembly (no WebCodecs Opus here)",!!(window.AT_OPUS_SHIM&&window.AT_OPUS_SHIM()));
 kv("VideoEncoder API",typeof VideoEncoder!=="undefined"?(window.AT_H264ENC_SHIM?"WebAssembly H.264 (h264enc.wasm)":true):false);
 kv("Camera sharing",VK.canCam());
 kv("VideoDecoder API",typeof VideoDecoder!=="undefined");
 kv("H.264 from WebAssembly (no WebCodecs video here)",!!window.AT_H264_SHIM);if(window.AT_H264_SHIM)kv("Shared screen pictures lost (waited for a keyframe)",String(window.AT_H264_BAD||0));
 kv("getUserMedia",!!(navigator.mediaDevices&&navigator.mediaDevices.getUserMedia));
 kv("getDisplayMedia",!!(navigator.mediaDevices&&navigator.mediaDevices.getDisplayMedia));
 kv("MediaStreamTrackProcessor",typeof MediaStreamTrackProcessor!=="undefined");
 const sup=(navigator.mediaDevices&&navigator.mediaDevices.getSupportedConstraints&&navigator.mediaDevices.getSupportedConstraints())||{};
 kv("restrictOwnAudio constraint",!!sup.restrictOwnAudio);
 try{kv("WASM SIMD",WebAssembly.validate(new Uint8Array([0,97,115,109,1,0,0,0,1,5,1,96,0,1,123,3,2,1,0,10,10,1,8,0,65,0,253,15,253,98,11])))}catch(_){kv("WASM SIMD","unknown")}
 if(typeof AudioDecoder!=="undefined"&&AudioDecoder.isConfigSupported){
  for(const c of [{codec:"opus",sampleRate:48000,numberOfChannels:1},{codec:"opus",sampleRate:48000,numberOfChannels:2},{codec:"mp4a.40.2",sampleRate:48000,numberOfChannels:2}]){
   try{const r=await AudioDecoder.isConfigSupported(c);kv(`AudioDecoder ${c.codec} ${c.sampleRate}Hz ${c.numberOfChannels}ch`,r.supported)}catch(e){kv(`AudioDecoder ${c.codec}`,"error: "+e.message)}
  }
 }
 if(typeof AudioEncoder!=="undefined"&&AudioEncoder.isConfigSupported){
  for(const c of [{codec:"opus",sampleRate:48000,numberOfChannels:1,bitrate:40000},{codec:"opus",sampleRate:48000,numberOfChannels:2,bitrate:96000}]){
   try{const r=await AudioEncoder.isConfigSupported(c);kv(`AudioEncoder ${c.codec} ${c.sampleRate}Hz ${c.numberOfChannels}ch`,r.supported)}catch(e){kv(`AudioEncoder ${c.codec}`,"error: "+e.message)}
  }
 }

 sec("MediaSource (MSE) Codecs");
 kv("MediaSource API",typeof MediaSource!=="undefined");
 if(typeof MediaSource!=="undefined"){
  const tests=[
   'video/mp4; codecs="avc1.42E01E"',
   'video/mp4; codecs="avc1.4D401F"',
   'video/mp4; codecs="avc1.640028"',
   'video/mp4; codecs="hvc1.1.6.L120.90"',
   'video/mp4; codecs="hvc1.2.4.L120.90"',
   'video/mp4; codecs="vp09.00.40.08"',
   'video/mp4; codecs="av01.0.08M.08"',
   'audio/mp4; codecs="mp4a.40.2"',
   'audio/mp4; codecs="mp4a.40.5"',
   'audio/mp4; codecs="opus"',
   'audio/mp4; codecs="mp4a.6B"',
   'audio/mp4; codecs="flac"',
   'audio/mp4; codecs="ac-3"',
   'audio/mp4; codecs="ec-3"',
  ];
  for(const t of tests){let ok=false;try{ok=MediaSource.isTypeSupported(t)}catch(_){}kv(t,ok)}
 }

 if(typeof VideoEncoder!=="undefined"&&VideoEncoder.isConfigSupported){
  sec("Screen Share Video Encoders");
  for(const c of [{codec:"avc1.42E032",avc:{format:"annexb"}},{codec:"vp8"},{codec:"vp09.00.10.08"},{codec:"hev1.1.6.L120.B0",hevc:{format:"annexb"}}]){
   try{const r=await VideoEncoder.isConfigSupported(Object.assign({width:1280,height:720,bitrate:1500000,framerate:15,latencyMode:"realtime"},c));kv(`VideoEncoder ${c.codec}`,r.supported)}catch(e){kv(`VideoEncoder ${c.codec}`,"error: "+e.message)}
  }
 }

 sec("Voice Settings & State");
 kv("Noise removal",VK.cfg.ns);
 kv("Echo guard",`${VK.cfg.echo} (${VK.cfg.echoDb} dB)`);
 kv("Share sound enabled",VK.cfg.shareSound);
 kv("Share preview enabled",VK.cfg.preview);
 kv("Master output volume",`${Math.round((VK.outVol==null?1:VK.outVol)*100)}%`);
 kv("Output sinkId",VK.sinkId||"(default)");
 kv("Latency (page RTT / server / total)",`${Math.round(VK.rtt)} ms / ${Math.round(VK.srv)} ms / ${VK.myLat()} ms`);
 kv("Voice transport",VK.udpState());
 kv("Voice audio late / dropped / held in reserve",VK.late+" / "+VK.dropped+" / "+VK.reserve()+" ms");
 if(VK.pingLog.length){sec("Recent pings (UTC)");VK.pingLog.forEach(l=>lines.push(l))}
 if(extra.voice){for(const [k,v] of Object.entries(extra.voice))kv(k,typeof v==="object"?JSON.stringify(v):v)}
 if(VK.share){kv("Sharing screen",`${VK.share.isHevc?"H.265":VK.share.codec||"active"} (${VK.share.mode||"unknown"}, scale=${VK.share.scale||1}), H.265: ${VK.hevcState(VK.share)}, full pictures ${VK.share.kf||0} sent / ${VK.share.asked||0} asked for, sent as ${VK.share.pub&&VK.share.pub.live?"WebRTC video":"frames"}${VK.share.pubWhy?` (WebRTC failed: ${VK.share.pubWhy})`:""}`);kv("Sharing sound status",VK.share.sound||"none");try{const at=VK.share.atrack||VK.share.stream.getAudioTracks()[0],vs=VK.share.track.getSettings();kv("Sharing sound packets sent",String(VK.share.sndSent||0));kv("Sharing surface",vs.displaySurface||"?");if(at){const as=at.getSettings();kv("Sharing sound track",`restrictOwnAudio=${as.restrictOwnAudio}, asked=${(at.getConstraints()||{}).restrictOwnAudio}, rate=${as.sampleRate||"?"}, ch=${as.channelCount||"?"}, state=${at.readyState}`)}else kv("Sharing sound track","none")}catch(e){}}
 const viewKeys=Object.keys(VK.views||{});
 if(viewKeys.length){
  kv("Viewing shared screens",viewKeys.map(s=>{const v=VK.views[s];return `${s}: ${v.hevc?"H.265":v.codec} (vol=${Math.round((VK.snd[s]?VK.svol(VK.snd[s].name):1)*100)}%, off=${!!VK.sndOff[s]}, sound packets=${(VK.snd[s]&&VK.snd[s].got)||0}, sound ctx=${VK.sctx?VK.sctx.state:"none"})`}).join("; "));
 }

 for(const [s,x] of Object.entries(VK.seen))kv(`Shared screen ${s}, last figures ${x.at}`,x.line);

 if(extra.watch){
  sec("Watch Together State");
  for(const [k,v] of Object.entries(extra.watch))kv(k,typeof v==="object"?JSON.stringify(v):v);
 }

 if(extra.iframeVoice){
  sec("Embedded Room Voice (iframe)");
  if(typeof extra.iframeVoice==="string")lines.push(extra.iframeVoice);
  else for(const [k,v] of Object.entries(extra.iframeVoice))kv(k,typeof v==="object"?JSON.stringify(v):v);
 }

 if(navigator.mediaDevices&&navigator.mediaDevices.enumerateDevices){
  sec("Audio Devices");
  try{
   const ds=await navigator.mediaDevices.enumerateDevices();
   const ins=ds.filter(d=>d.kind==="audioinput"),outs=ds.filter(d=>d.kind==="audiooutput");
   kv("Inputs",`${ins.length}${ins.length?" ("+ins.map((d,i)=>d.label||"mic-"+(i+1)).join(", ")+")":""}`);
   kv("Outputs",`${outs.length}${outs.length?" ("+outs.map((d,i)=>d.label||"out-"+(i+1)).join(", ")+")":""}`);
  }catch(e){kv("enumerateDevices error",e.message)}
 }

 if(VK.errs&&VK.errs.length){sec("Recent Errors");VK.errs.forEach(e=>lines.push(e))}
 return lines.join("\n")+"\n"+(window.ATD?ATD.section():"");
};
VK.diagCopy=async extra=>{
 const txt=await VK.diagText(extra);
 try{await navigator.clipboard.writeText(txt);return true}catch(_){
  try{const ta=document.createElement("textarea");ta.value=txt;ta.style.position="fixed";ta.style.opacity="0";document.body.appendChild(ta);ta.select();const ok=document.execCommand("copy");ta.remove();return ok}catch(__){return false}
 }
};
VK.diagExport=async(extra,name)=>{
 const txt=await VK.diagText(extra);
 const blob=new Blob([txt],{type:"text/plain;charset=utf-8"});
 const url=URL.createObjectURL(blob);
 const a=document.createElement("a");
 a.href=url;a.download=name||`actiontunnel-diagnostics-${new Date().toISOString().replace(/[:.]/g,"-").slice(0,19)}.txt`;
 document.body.appendChild(a);a.click();a.remove();
 setTimeout(()=>URL.revokeObjectURL(url),2000);
};
VK.diagHTML=()=>`<div class="fld vkf" style="border-top:1px solid var(--line);padding-top:10px;gap:6px"><span>Diagnostics</span><div class="row" style="gap:8px;flex-wrap:wrap"><button type="button" class="btn sm" id="vkdiagcp">Copy diagnostics</button><button type="button" class="btn sm" id="vkdiagdl">Export .txt</button><span class="xs muted" id="vkdiagmsg"></span></div><span class="xs muted">Includes browser/app version, codecs, audio/video state, and settings (no passwords or invite tokens).</span></div>`;
VK.tip=text=>`<span class="vktip" tabindex="0" aria-label="${VK.esc(text)}"><svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg><span class="vktippop">${VK.esc(text)}</span></span>`;
VK.diagRowHTML=()=>`<div class="vkvscard vkvsdiag"><div class="vkvsdiagl"><b class="small">Diagnostics</b>${VK.tip("Includes browser/app version, codecs, audio/video state, and settings (no passwords or invite tokens).")}</div><div class="vkvsdiagr"><span class="xs muted" id="vkdiagmsg"></span><button type="button" class="btn sm" id="vkdiagcp">Copy</button><button type="button" class="btn sm" id="vkdiagdl">Export .txt</button></div></div>`;
VK.diagWire=(root,getExtra)=>{
 const cp=root.querySelector("#vkdiagcp"),dl=root.querySelector("#vkdiagdl"),msg=root.querySelector("#vkdiagmsg");
 const say=t=>{if(msg)msg.textContent=t};
 if(cp)cp.onclick=async e=>{e.preventDefault();say("Collecting…");const ok=await VK.diagCopy(await Promise.resolve(getExtra()));say(ok?"Copied to clipboard":"Copy failed — use Export .txt")};
 if(dl)dl.onclick=async e=>{e.preventDefault();say("Collecting…");await VK.diagExport(await Promise.resolve(getExtra()));say("Exported .txt")};
};

// ---- the look (both pages) ----
(()=>{const st=document.createElement("style");st.textContent=`
.vkpill{font-size:10px;font-weight:700;letter-spacing:.03em;padding:1px 5px;border-radius:6px;border:1px solid var(--line);color:var(--muted);flex:none}
.vkpill.vkscr{color:var(--accent,#5b8cff);border-color:currentColor}
.vkpill.vktcp{color:#e0a100;border-color:currentColor}
.vklat{font-size:11px;flex:none;font-variant-numeric:tabular-nums}.vklat.good{color:#22c55e}.vklat.warn{color:#f59e0b}.vklat.crit{color:#ef4444}
.vkmenu{position:fixed;z-index:200;min-width:230px;max-width:320px;padding:6px;background:var(--surface,var(--card,#171a21));color:var(--text);border:1px solid var(--line);border-radius:12px;box-shadow:0 14px 40px rgba(0,0,0,.35);display:flex;flex-direction:column}
.vkmenu .vkmt{font-weight:700;font-size:13px;padding:6px 10px 4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.vkmenu button{display:block;padding:7px 10px;border:0;background:none;color:var(--text);border-radius:8px;text-align:left;font:inherit;font-size:13px;cursor:pointer}
.vkmenu button:hover,.vkmenu button:focus{background:var(--raised);outline:none}.vkmenu button.crit{color:var(--crit,#ef4444)}
.vkmenu hr{border:0;border-top:1px solid var(--line);margin:4px 2px;width:auto}.vkmenu .vksub{font-size:11px;color:var(--muted);padding:4px 10px}
.vkvol{display:flex;align-items:center;gap:8px;padding:6px 10px;font-size:13px}.vkvol input{flex:1;min-width:0}.vkvol b{width:40px;text-align:right;font-variant-numeric:tabular-nums}
.vkshares{display:none;gap:8px;padding:8px;border-bottom:1px solid var(--line);flex:0 1 auto;flex-wrap:wrap;align-content:stretch;height:clamp(160px,44%,42vh);min-height:min(150px,25vh);max-height:70vh;overflow:hidden;resize:vertical}.vkshares.on{display:flex}
.vkv{position:relative;flex:1 1 220px;min-width:160px;min-height:0;background:#000;border-radius:10px;overflow:hidden}
.vkv.vkmax{position:fixed;inset:0;width:100vw;height:100vh;height:100dvh;max-width:none;max-height:none;z-index:9999;border-radius:0;min-width:0;margin:0;padding:0}.vkv.vkmax canvas,.vkv.vkmax>video{width:100%;height:100%;object-fit:contain}
.vkv canvas,.vkv>video{position:absolute;inset:0;width:100%;height:100%;object-fit:contain;display:block}.vkv:fullscreen,.vkv:-webkit-full-screen{border-radius:0;width:100%;height:100%}
.vkvbar,.vkv>.vkstat{transition:opacity .25s}.vkv.live.vkidle>.vkvbar,.vkv.live.vkidle>.vkstat{opacity:0;pointer-events:none}.vkv.live.vkidle,.vkv.live.vkidle canvas,.vkv.live.vkidle>video{cursor:none}
.vkv.intitle:not(:fullscreen):not(.vkmax)>.vkstat,.vkv.intitle:not(:fullscreen):not(.vkmax)>.vkvbar :is([data-vk="snd"],[data-vk="svol"]){display:none}
.vktb{display:flex;align-items:center;gap:6px;flex:0 1 auto;min-width:0}.vktb .vksvol{width:80px;flex:none}.vktb .vkfig{font-size:11px;color:var(--muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0;font-variant-numeric:tabular-nums}
.vkvout{flex:none;align-self:flex-start;width:100%;display:flex;align-items:center;gap:8px;padding:6px 10px;border:1px dashed var(--line);border-radius:10px;font-size:13px;color:var(--muted)}.vkvout .vkvn{flex:1;min-width:0}
.vkshares:has(.vkvout):not(:has(.vkv)){height:auto;min-height:0;resize:none}
.vkpop{height:calc(100vh - 48px);display:flex}.vkpop .vkv{flex:1;border-radius:0}
.vkvbar{position:absolute;left:0;right:0;top:0;z-index:2;display:flex;align-items:center;gap:4px;padding:4px 6px;background:linear-gradient(rgba(0,0,0,.6),transparent);color:#fff;font-size:12px;opacity:.9}
.vkv.vkmax .vkvbar{padding-top:max(4px,env(safe-area-inset-top));padding-left:max(6px,env(safe-area-inset-left));padding-right:max(6px,env(safe-area-inset-right))}
.vkvbar .vkvn{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.vkvbar button{border:0;background:rgba(255,255,255,.16);color:#fff;border-radius:6px;cursor:pointer;min-width:26px;height:24px;padding:0 5px;font-size:13px;line-height:1;display:inline-flex;align-items:center;justify-content:center;flex:none}.vkvbar button:hover{background:rgba(255,255,255,.28)}.vkvbar .vksvol{width:68px;flex:none;accent-color:var(--accent,#5b8cff);cursor:pointer}
.vkstat{position:absolute;left:0;right:0;bottom:0;z-index:2;padding:2px 8px;background:rgba(0,0,0,.55);color:#ddd;font-size:11px;line-height:1.35;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}.vkprev>.vkstat{position:static;white-space:normal}.vkprev.min>.vkstat{display:none}
.vkvwait{position:absolute;inset:0;z-index:1;display:flex;align-items:center;justify-content:center;color:#bbb;font-size:13px;text-align:center;padding:16px}.vkv.live .vkvwait{display:none}
.vkdrop{outline:2px dashed var(--accent,#5b8cff);outline-offset:-2px;background:color-mix(in srgb,var(--accent,#5b8cff) 12%,transparent)}
[draggable="true"].mbu{cursor:grab}
.vkchk{display:flex;gap:8px;align-items:flex-start;font-size:13px}.vkchk input{margin-top:3px}
.vkprev{position:fixed;right:16px;bottom:16px;z-index:190;width:300px;max-width:calc(100vw - 16px);background:#000;border:1px solid var(--line);border-radius:10px;overflow:hidden;box-shadow:0 12px 34px rgba(0,0,0,.4);display:flex;flex-direction:column}
.vkprev.big{width:min(640px,calc(100vw - 16px))}
.vklive{position:fixed;width:max-content;left:50%;transform:translateX(-50%);bottom:max(10px,env(safe-area-inset-bottom));z-index:400;display:flex;align-items:center;gap:8px;max-width:calc(100vw - 16px);padding:6px 6px 6px 12px;border-radius:999px;background:#b3261e;color:#fff;font-size:13px;font-weight:600;box-shadow:0 8px 24px rgba(0,0,0,.4)}
.vksrc{min-width:0}.vktabs{display:flex;gap:4px;border-bottom:1px solid var(--line)}.vktabs button{flex:1;background:none;border:0;border-bottom:2px solid transparent;color:var(--muted);padding:8px;font:inherit;cursor:pointer}.vktabs button.on{color:var(--text);border-bottom-color:var(--accent);font-weight:600}
.vkhint{margin:6px 0;font-size:12px;color:var(--muted)}.vkgrid{display:grid;grid-template-columns:repeat(auto-fill,minmax(140px,1fr));gap:8px;max-height:min(330px,40vh);overflow:auto;padding:2px}
.vkcard{display:flex;flex-direction:column;gap:2px;min-width:0;text-align:center;background:none;color:inherit;font:inherit;border:2px solid var(--line);border-radius:10px;padding:6px;cursor:pointer}.vkcard.on{border-color:var(--accent);background:var(--raised)}
.vkthumb{display:grid;place-items:center;aspect-ratio:16/10;background:#000;border-radius:6px;overflow:hidden;color:#999;font-size:11px}.vkthumb img{width:100%;height:100%;object-fit:contain;display:block}
.vkname,.vkextra{font-size:12px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.vkextra{font-size:11px;color:var(--muted)}
.vkvid{display:grid;grid-template-columns:repeat(auto-fit,minmax(105px,1fr));gap:8px;margin-top:8px}.vkfld{display:flex;flex-direction:column;gap:3px;min-width:0;font-size:12px;color:var(--muted)}.vkfld select{min-width:0;width:100%}
.vkset{position:fixed;right:12px;top:64px;z-index:401;width:min(480px,calc(100vw - 24px));max-height:calc(100vh - 140px);display:flex;flex-direction:column;background:var(--surface,var(--card));color:var(--text);border:1px solid var(--line);border-radius:12px;box-shadow:0 10px 30px #0006}
.vkset.min .vkpbody{display:none}
.vkphead{display:flex;justify-content:space-between;align-items:center;gap:8px;padding:8px 12px;border-bottom:1px solid var(--line);cursor:move;touch-action:none}.vkset.min .vkphead{border-bottom:0}.vkpbtns{display:flex;align-items:center;gap:4px}.vkphead button{background:none;border:0;color:inherit;cursor:pointer;min-width:24px;height:24px;border-radius:6px;display:inline-flex;align-items:center;justify-content:center}.vkphead button:hover{background:var(--raised,rgba(255,255,255,.12))}
.vkpbody{padding:10px 12px 12px;overflow:auto;display:flex;flex-direction:column;gap:10px}.vkpbody .vkfld{margin-top:8px}.vkpbody .vkvid .vkfld{margin-top:0}.vkchk2{display:flex;gap:6px;align-items:center;margin-top:8px;font-size:13px}.vkpend{display:flex;justify-content:center}
.vkcardbox{background:var(--raised,rgba(255,255,255,.03));border:1px solid var(--line);border-radius:10px;padding:10px}
.vkfull{width:100%;justify-content:center;text-align:center}
.vkset .vksrc .vkgrid,.vksp .vksrc .vkgrid{grid-template-columns:repeat(2,minmax(0,1fr))}
.vkset .vksrc [data-ident],.vksp .vksrc [data-ident]{width:100%;justify-content:center;text-align:center;margin-top:8px}
.vksp{max-width:520px;width:100%;margin:0 auto}
.vkset .vkvid,.vksp .vkvid{grid-template-columns:0.85fr 0.9fr 0.9fr 1.35fr;gap:6px;margin-top:0}
@media(max-width:460px){.vkset .vkvid,.vksp .vkvid{grid-template-columns:repeat(2,minmax(0,1fr))}}
.vklive i{flex:none;width:9px;height:9px;border-radius:50%;background:#fff;animation:vklive 1.6s infinite}@keyframes vklive{50%{opacity:.25}}
.vklive span{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.vklive button{flex:none;border:0;border-radius:999px;padding:4px 12px;background:#fff;color:#8c1d18;font-weight:700;cursor:pointer}
@media(max-width:760px){.vklive{bottom:calc(70px + env(safe-area-inset-bottom))}}
.vkprev video{display:block;width:100%;aspect-ratio:16/9;object-fit:contain;background:#000}
.vkpbar{display:flex;align-items:center;gap:4px;padding:4px 6px;background:var(--surface,var(--card,#171a21));color:var(--text,#fff);font-size:12px;cursor:move;user-select:none;touch-action:none}
.vkpbar .vkpt{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:600}
.vkpbar button{border:0;background:none;color:inherit;border-radius:6px;cursor:pointer;padding:1px 7px;font-size:13px}.vkpbar button:hover{background:var(--raised,rgba(255,255,255,.15))}
.vkpsnd{font-size:13px;padding:0 4px}
.vkpfoot{display:flex;justify-content:flex-end;padding:4px 6px;background:var(--surface,var(--card,#171a21))}
.vkprev.min{width:220px}.vkprev.min video,.vkprev.min .vkpfoot{display:none}
dialog.vkvsdlg{width:min(480px,calc(100vw - 24px));max-width:480px}
dialog.vkvsdlg .db{padding:12px}
.vkvs{display:flex;flex-direction:column;gap:10px;max-width:480px;width:100%}
.vkvscard{background:var(--raised,rgba(255,255,255,.03));border:1px solid var(--line);border-radius:10px;padding:11px 12px;display:flex;flex-direction:column;gap:9px;min-width:0}
.vkvshead{display:flex;align-items:center;justify-content:space-between;gap:8px}
.vkvshead b{display:inline-flex;align-items:center;gap:6px;font-size:12.5px}
.vkvshead svg{color:var(--accent,#6c82f7);flex:none}
.vkvsrow{display:flex;align-items:flex-end;gap:8px;min-width:0}
.vkvsrow>.fld{flex:1;min-width:0}
.vkvsrow select{width:100%;min-width:0}
.vkvskeybox{flex:none;display:flex;flex-direction:column;gap:4px}
.vkvskeylbl{display:inline-flex;align-items:center;gap:4px;font-size:11px;color:var(--muted)}
.vkvskey{min-width:44px;height:32px;padding:0 10px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-weight:600;justify-content:center}
.vkvsmeter{display:flex;align-items:center;gap:8px;min-width:0}
.vkvsmeter .bar{flex:1;height:10px;position:relative;overflow:visible}
.vkvsdiv{border-top:1px solid var(--line);padding-top:9px;display:flex;flex-direction:column;gap:8px}
.vkvsnsrow{display:flex;align-items:center;gap:10px;min-width:0}
.vkvsns{display:flex;align-items:center;gap:6px;flex:1;min-width:0}
.vkvsns>span{font-size:11.5px;color:var(--muted);flex:none}
.vkvsns>select{flex:1;min-width:0}
.vkvsecho{display:flex;align-items:center;gap:5px;flex:none;padding-left:10px;border-left:1px solid var(--line);font-size:12px;white-space:nowrap}
.vkvsecho input{margin:0;flex:none}
.vkvsvolrow{display:flex;align-items:center;gap:10px;min-width:0}
.vkvsvol{display:flex;align-items:center;gap:6px;flex:1;min-width:0;font-size:11.5px;color:var(--muted)}
.vkvsvol input{flex:1;min-width:0}
.vkvsvol b{color:var(--text);font-variant-numeric:tabular-nums;width:36px;text-align:right;flex:none}
.vkvsvidrow{display:flex;align-items:center;justify-content:space-between;gap:8px;min-width:0}
.vkvsvidchk{display:flex;align-items:center;gap:7px;font-size:12.5px;min-width:0;cursor:pointer}
.vkvsvidchk input{margin:0;flex:none}
.vkvsstatus{display:flex;align-items:center;justify-content:space-between;gap:8px;padding-left:21px;font-size:11.5px;color:var(--muted)}
.vkvsbadge{font-size:10.5px;font-weight:600;padding:2px 8px;border-radius:999px;border:1px solid;flex:none}
.vkvsbadge.ok{color:#6ee7b7;background:rgba(52,211,153,.12);border-color:rgba(52,211,153,.35)}
.vkvsbadge.warn{color:#fcd34d;background:rgba(245,158,11,.12);border-color:rgba(245,158,11,.35)}
.vkvshevc{border:1px solid rgba(245,158,11,.28);background:rgba(245,158,11,.08);border-radius:8px;padding:9px 10px;display:flex;flex-direction:column;gap:7px;font-size:11.5px;line-height:1.38}
.vkvshevc[hidden]{display:none}
.vkvshevc p{margin:0;color:var(--text)}
.vkvshevcact{display:flex;flex-wrap:wrap;align-items:center;gap:6px}
.vkvshevcact .btn{font-size:11.5px;padding:4px 9px}
.vkvshevcact .vkvsprice{margin-left:auto;font-size:10.5px;color:var(--muted)}
.vkvsdiag{flex-direction:row;align-items:center;justify-content:space-between;flex-wrap:wrap;padding:9px 12px}
.vkvsdiagl{display:inline-flex;align-items:center;gap:6px}
.vkvsdiagr{display:inline-flex;align-items:center;gap:6px;flex-wrap:wrap}
.vktip{position:relative;display:inline-flex;align-items:center;color:var(--muted);cursor:help;flex:none}
.vktip:hover,.vktip:focus{color:var(--text);outline:none}
.vktippop{position:absolute;right:0;bottom:calc(100% + 6px);width:240px;padding:8px 9px;border-radius:8px;background:var(--surface,#14151c);border:1px solid var(--line);color:var(--text);font-size:11.5px;font-weight:400;line-height:1.38;box-shadow:0 12px 28px rgba(0,0,0,.45);opacity:0;pointer-events:none;transform:translateY(3px);transition:opacity .12s,transform .12s;z-index:20;white-space:normal;text-align:left}
.vktip:hover .vktippop,.vktip:focus-within .vktippop{opacity:1;pointer-events:auto;transform:translateY(0)}`;document.head.appendChild(st)})();
