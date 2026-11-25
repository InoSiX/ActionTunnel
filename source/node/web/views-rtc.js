"use strict";
// Remote screen over WebRTC (0.6.8): a Windows PC's screen in a window of Action Tunnel,
// with mouse and keyboard, in the Windows app or any modern browser, with nothing to
// install. This page makes the WebRTC offer; the PC's service answers and streams what
// its tray app captures. See rtc.go.

const RTC={};
ACT.rtcOpen=async id=>{const n=nodeById(id);if(!n)return;$("#dlg").open&&$("#dlg").close();
 if(RTC[id]){RTC[id].w.style.zIndex=43;return}
 const cfg=await api("/api/rtc/config",undefined,undefined,id);
 if(!cfg.ok){toast(cfg.why||"This PC cannot share its screen.",7000);return}
 rtcWindow(n,cfg)};

function rtcWindow(n,cfg){let st={};try{st=JSON.parse(localStorage.getItem("at_rtc")||"{}")}catch(e){}
 const q=Object.assign({q:"m",mon:0},st),Q={l:{fps:6,width:1280,quality:45},m:{fps:12,width:1600,quality:60},h:{fps:20,width:2560,quality:75}};
 const w=document.createElement("div");w.className="awin rtcw";w.setAttribute("role","dialog");w.setAttribute("aria-label","Screen of "+n.name);
 Object.assign(w.style,{left:Math.max(8,innerWidth/2-620)+"px",top:"56px",width:Math.min(1240,innerWidth-16)+"px",height:Math.min(820,innerHeight-70)+"px",zIndex:43});
 w.innerHTML=`<header class="awh"><span class="awt">${svg("pc",16)}<b>Screen · ${esc(n.name)}</b><span class="xs muted rtcst">Connecting…</span></span>
  <span class="row nowrap" style="gap:4px"><select class="rtcmon" title="Screen" style="min-height:28px;width:auto;font-size:12px"><option value="0">Screen 1</option></select>
  <select class="rtcq" title="Picture quality" style="min-height:28px;width:auto;font-size:12px"><option value="l">Low (slow connection)</option><option value="m">Medium</option><option value="h">High</option></select>
  <button class="btn sm ghost" data-rw="keys" title="Send Windows key, Alt+Tab or Ctrl+Shift+Esc">Keys</button>
  <button class="btn sm ghost icon" data-rw="full" title="Full screen" aria-label="Full screen">${svg("popout",16)}</button>
  <button class="btn icon ghost sm" data-rw="close" aria-label="Close">${svg("x",16)}</button></span></header>
  <div class="awb rtcb" style="padding:0;display:flex;align-items:center;justify-content:center;background:#000;position:relative;overflow:hidden">
   <canvas tabindex="0" style="max-width:100%;max-height:100%;outline:none;cursor:default;display:none"></canvas>
   <div class="rtcmsg" style="position:absolute;color:#ccc;text-align:center;padding:16px"><span class="spin"></span><p class="small">Connecting to ${esc(n.name)}…</p></div></div>`;
 document.body.appendChild(w);
 const cv=w.querySelector("canvas"),ctx=cv.getContext("2d"),stEl=w.querySelector(".rtcst"),msg=w.querySelector(".rtcmsg"),mon=w.querySelector(".rtcmon"),qs=w.querySelector(".rtcq");qs.value=q.q;
 const R=RTC[n.id]={w,pc:null,inp:null};let parts=[],frames=0,bytesIn=0,lastT=Date.now(),drawing=false,pending=null,closed=false;
 const say=(t,crit)=>{msg.style.display="";msg.innerHTML=`<p class="small ${crit?"crit":""}">${t}</p>`};
 const send=o=>{try{if(R.inp&&R.inp.readyState==="open")R.inp.send(JSON.stringify(o))}catch(e){}};
 const close=()=>{if(closed)return;closed=true;send({t:"bye"});setTimeout(()=>{try{R.pc&&R.pc.close()}catch(e){}},200);clearInterval(R.t);w.remove();delete RTC[n.id];document.removeEventListener("fullscreenchange",fs)};
 const save=()=>{try{localStorage.setItem("at_rtc",JSON.stringify({q:qs.value,mon:+mon.value}))}catch(e){}};
 // moving and front-most, like the other windows
 w.querySelector(".awh").addEventListener("pointerdown",e=>{if(e.target.closest("button,select"))return;e.preventDefault();const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up)};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>x.style.zIndex=40);w.style.zIndex=43});
 w.querySelector("[data-rw=close]").onclick=close;
 const fs=()=>{w.classList.toggle("rtcfull",document.fullscreenElement===w)};document.addEventListener("fullscreenchange",fs);
 w.querySelector("[data-rw=full]").onclick=()=>{document.fullscreenElement?document.exitFullscreen():w.requestFullscreen&&w.requestFullscreen().then(()=>cv.focus()).catch(()=>{})};
 qs.onchange=()=>{send(Object.assign({t:"q"},Q[qs.value]));save()};mon.onchange=()=>{send({t:"mon",i:+mon.value});save()};
 w.querySelector("[data-rw=keys]").onclick=async()=>{const k=await dialog({title:"Send keys to "+n.name,fields:[{key:"k",label:"Keys",type:"select",options:[["win","Windows key"],["alttab","Alt+Tab"],["tm","Ctrl+Shift+Esc (Task Manager)"],["lock","Windows+L (lock)"],["desk","Windows+D (desktop)"]]}],ok:"Send"});if(!k)return;
  const K={win:["MetaLeft"],alttab:["AltLeft","Tab"],tm:["ControlLeft","ShiftLeft","Escape"],lock:["MetaLeft","KeyL"],desk:["MetaLeft","KeyD"]}[k.k];K.forEach(c=>send({t:"k",code:c,key:"",down:true}));K.slice().reverse().forEach(c=>send({t:"k",code:c,key:"",down:false}));cv.focus()};
 // the picture: frames come in pieces of up to 60 KB (first byte 1 = more follows)
 const draw=async b=>{if(drawing){pending=b;return}drawing=true;
  try{const bmp=await createImageBitmap(new Blob([b],{type:"image/jpeg"}));if(cv.width!==bmp.width||cv.height!==bmp.height){cv.width=bmp.width;cv.height=bmp.height}ctx.drawImage(bmp,0,0);bmp.close&&bmp.close();
   if(cv.style.display==="none"){cv.style.display="";msg.style.display="none";cv.focus()}}catch(e){}
  drawing=false;if(pending){const p=pending;pending=null;draw(p)}};
 const onData=e=>{if(typeof e.data==="string"){note(e.data);return}const a=new Uint8Array(e.data);bytesIn+=a.length;parts.push(a.subarray(1));if(a[0]===1)return;
  const len=parts.reduce((s,p)=>s+p.length,0),all=new Uint8Array(len);let o=0;parts.forEach(p=>{all.set(p,o);o+=p.length});parts=[];
  if(all[0]===123){note(new TextDecoder().decode(all));return}frames++;draw(all)};
 const note=t=>{let j;try{j=JSON.parse(t)}catch(e){return}if(j.error){say(esc(j.error),true);stEl.textContent="Stopped";return}
  if(j.screen){const m=j.screen.monitors||1;if(mon.options.length!==m+(m>1?1:0)){mon.innerHTML=Array.from({length:m},(_,i)=>`<option value="${i}">Screen ${i+1}</option>`).join("")+(m>1?'<option value="-1">All screens</option>':"");mon.value=String(j.screen.monitor||0)}mon.style.display=m>1?"":"none"}};
 // input: positions are 0…1 across the picture
 const pos=e=>{const r=cv.getBoundingClientRect();return{x:(e.clientX-r.left)/r.width,y:(e.clientY-r.top)/r.height}};let lastMove=0;
 cv.addEventListener("pointermove",e=>{const t=Date.now();if(t-lastMove<30)return;lastMove=t;send(Object.assign({t:"m"},pos(e)))});
 cv.addEventListener("pointerdown",e=>{cv.focus();cv.setPointerCapture(e.pointerId);e.preventDefault();send(Object.assign({t:"d",b:e.button},pos(e)))});
 cv.addEventListener("pointerup",e=>{e.preventDefault();send(Object.assign({t:"u",b:e.button},pos(e)))});
 cv.addEventListener("contextmenu",e=>e.preventDefault());
 cv.addEventListener("wheel",e=>{e.preventDefault();send({t:"w",dy:Math.sign(e.deltaY)*120,dx:Math.sign(e.deltaX)*120})},{passive:false});
 const key=down=>e=>{e.preventDefault();e.stopPropagation();send({t:"k",code:e.code,key:e.key,down})};
 cv.addEventListener("keydown",key(true));cv.addEventListener("keyup",key(false));
 cv.addEventListener("blur",()=>["ShiftLeft","ShiftRight","ControlLeft","ControlRight","AltLeft","AltRight","MetaLeft"].forEach(c=>send({t:"k",code:c,key:"",down:false})));
 // connect
 (async()=>{try{
  const pc=R.pc=new RTCPeerConnection({iceServers:cfg.iceServers||[]});
  const scr=pc.createDataChannel("screen",{ordered:true});scr.binaryType="arraybuffer";scr.onmessage=onData;
  R.inp=pc.createDataChannel("input",{ordered:true});
  pc.onconnectionstatechange=()=>{const s=pc.connectionState;if(s==="failed"){say(`No path to ${esc(n.name)} was found. At home this works directly; away from home, connect the Action Tunnel VPN, or check that the relay holder's router forwards UDP port ${(nodeById(S.site.nodes.find(x=>x.relay)?.id)||{}).port+4||47114} (UPnP does it when it is on).`,true);stEl.textContent="Failed"}
   else if(s==="disconnected")stEl.textContent="Reconnecting…";else if(s==="closed")stEl.textContent="Closed"};
  await pc.setLocalDescription(await pc.createOffer());
  await new Promise(res=>{if(pc.iceGatheringState==="complete")return res();const t=setTimeout(res,4000);pc.addEventListener("icegatheringstatechange",()=>{if(pc.iceGatheringState==="complete"){clearTimeout(t);res()}})});
  const a=await api("/api/rtc/offer","POST",Object.assign({sdp:pc.localDescription.sdp,monitor:+q.mon},Q[q.q]),n.id);R.id=a.id;
  await pc.setRemoteDescription({type:"answer",sdp:a.sdp});
  R.t=setInterval(async()=>{if(closed)return;const dt=(Date.now()-lastT)/1000;lastT=Date.now();let via="";
   try{const s=await pc.getStats();s.forEach(r=>{if(r.type==="candidate-pair"&&r.state==="succeeded"&&r.nominated){const l=s.get(r.localCandidateId);via=l&&l.candidateType==="relay"?"through the relay holder":"direct"}})}catch(e){}
   if(pc.connectionState==="connected")stEl.textContent=`${via?via+" · ":""}${Math.round(frames/dt)} fps · ${bytes(bytesIn/dt)}/s`;frames=0;bytesIn=0},2000);
 }catch(e){say(esc(e.message),true);stEl.textContent="Failed"}})()}
