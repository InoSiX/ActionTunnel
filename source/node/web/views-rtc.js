"use strict";
// Remote screen over WebRTC (0.6.8): a Windows PC's screen in a window of Action Tunnel,
// with mouse and keyboard, in the Windows app or any modern browser, with nothing to
// install. This page makes the WebRTC offer; the PC's service answers and streams what
// its tray app captures. See rtc.go.

const RTC={};
// "id" or "id/monitor" (0.6.9): one window per screen of the PC
ACT.rtcOpen=async a=>{const [id,m]=String(a).split("/"),n=nodeById(id);if(!n)return;$("#dlg").open&&$("#dlg").close();
 const key=id+"/"+(m==null?"x":m);if(RTC[key]){RTC[key].w.style.zIndex=43;return}
 const cfg=await api("/api/rtc/config",undefined,undefined,id);
 if(!cfg.ok){toast(cfg.why||"This PC cannot share its screen.",7000);return}
 rtcWindow(n,cfg,m==null?null:+m)};
// a screen in a pop-out of its own (0.6.9): "#/pop/screen/<device>/<monitor>"
VIEWS.screen=async V=>{const [id,m]=(POP?POP.arg:S.sub).split("/"),n=nodeById(id);V.innerHTML="";
 if(!n){V.innerHTML='<p class="empty">This device is not in the cluster.</p>';return}
 let cfg;try{cfg=await api("/api/rtc/config",undefined,undefined,id)}catch(e){V.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 if(!cfg.ok){V.innerHTML=`<p class="empty">${esc(cfg.why||"This PC cannot share its screen.")}</p>`;return}
 if(RTC[id+"/"+(+m||0)])return;rtcWindow(n,cfg,+m||0,true)};

// a phone's screen (0.6.9): the same window; the phone asks its owner first
ACT.phoneScreen=async dev=>{const d=(S.site.devices||[]).find(x=>x.id===dev);if(!d)return;$("#dlg").open&&$("#dlg").close();
 if(RTC["p:"+dev+"/x"]){RTC["p:"+dev+"/x"].w.style.zIndex=43;return}
 // 0.7.4: the phone answers only while the Action Tunnel app is open on it
 const pn=esc(d.name.split(" (")[0]);
 if(!d.online&&!await confirmDo(`<b>The Action Tunnel app must be open on ${pn}.</b><br><span class="small">Android only lets the app share its screen while it is in front. ${pn} was ${d.lastSeen?"last active "+ago(d.lastSeen):"not seen lately"}. Ask whoever has the phone to open Action Tunnel, then try. If notifications are on, the phone also shows the request; tapping it opens the app.</span>`,"Try anyway"))return;
 let cfg={iceServers:[]};try{cfg=await api("/api/rtc/config")}catch(e){}
 rtcWindow({id:"p:"+dev,name:d.name.split(" (")[0]},cfg,null,false,dev)};
function rtcWindow(n,cfg,fixed,pop,phone){let st={};try{st=JSON.parse(localStorage.getItem("at_rtc")||"{}")}catch(e){}
 const q=Object.assign({q:"m",mon:0},st),Q={l:{fps:10,width:1280,quality:45},m:{fps:24,width:1600,quality:60},h:{fps:30,width:2560,quality:75}};
 if(fixed!=null)q.mon=fixed;const rkey=n.id+"/"+(fixed==null?"x":fixed);
 const w=document.createElement("div");w.className="awin rtcw"+(pop?" popfill":"");w.setAttribute("role","dialog");w.setAttribute("aria-label","Screen of "+n.name);
 Object.assign(w.style,{left:Math.max(8,innerWidth/2-620)+"px",top:"56px",width:Math.min(1240,innerWidth-16)+"px",height:Math.min(820,innerHeight-70)+"px",zIndex:43});
 w.innerHTML=`<header class="awh"><span class="awt">${svg(phone?"phone":"pc",16)}<b>${fixed!=null?"Screen "+(fixed+1):"Screen"} · ${esc(n.name)}</b><span class="xs muted rtcst">Connecting…</span></span>
  <span class="row nowrap" style="gap:4px"><select class="rtcmon" title="Screen" style="min-height:28px;width:auto;font-size:12px;${fixed!=null?"display:none":""}"><option value="0">Screen 1</option></select>
  <select class="rtcq" title="Picture quality" style="min-height:28px;width:auto;font-size:12px"><option value="l">Low (slow connection)</option><option value="m">Medium</option><option value="h">High</option></select>
  <select class="rtcfps" title="Frames per second (most 60)" style="min-height:28px;width:auto;font-size:12px"><option value="">Auto fps</option>${[5,10,15,20,30,45,60].map(f=>`<option value="${f}">${f} fps</option>`).join("")}</select>
  ${phone?"":`<select class="rtcpath" title="Path: Auto uses the Cluster Master's relay only when no direct path is found; Direct only never does" style="min-height:28px;width:auto;font-size:12px"><option value="">Auto path</option><option value="d" ${st.direct?"selected":""}>Direct only</option></select>`}
  ${phone?`<button class="btn sm ghost icon" data-rw="g" data-g="back" title="Back" aria-label="Back">${svg("back",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="home" title="Home" aria-label="Home">${svg("home",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="recents" title="Recent apps" aria-label="Recent apps">${svg("window",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="notifications" title="Notifications" aria-label="Notifications">${svg("bell",16)}</button><button class="btn sm ghost icon" data-rw="g" data-g="lock" title="Lock the phone" aria-label="Lock">${svg("lock",16)}</button>`
   :`<button class="btn sm ghost" data-rw="keys" title="Send Windows key, Alt+Tab or Ctrl+Shift+Esc">Keys</button><button class="btn sm ghost icon" data-rw="clip" title="Clipboard: send text to this PC or get its clipboard" aria-label="Clipboard">${svg("clip",16)}</button>`}
  ${pop||phone?"":`<button class="btn sm ghost icon" data-rw="pop" title="Pop out this screen into a window of its own" aria-label="Pop out">${svg("window",16)}</button>`}
  <button class="btn sm ghost icon" data-rw="full" title="Full screen" aria-label="Full screen">${svg("popout",16)}</button>
  ${pop?"":`<button class="btn icon ghost sm" data-rw="close" aria-label="Close">${svg("x",16)}</button>`}</span></header>
  <div class="awb rtcb" style="padding:0;display:flex;align-items:center;justify-content:center;background:#000;position:relative;overflow:hidden">
   <canvas tabindex="0" style="max-width:100%;max-height:100%;outline:none;cursor:default;display:none"></canvas>
   <div class="rtcmsg" style="position:absolute;color:#ccc;text-align:center;padding:16px"><span class="spin"></span><p class="small">Connecting to ${esc(n.name)}…</p></div></div>`;
 document.body.appendChild(w);
 const cv=w.querySelector("canvas"),ctx=cv.getContext("2d"),stEl=w.querySelector(".rtcst"),msg=w.querySelector(".rtcmsg"),mon=w.querySelector(".rtcmon"),qs=w.querySelector(".rtcq"),fp=w.querySelector(".rtcfps");qs.value=q.q;fp.value=q.fps?String(q.fps):"";
 // the frame rate chosen on its own (0.7.0) wins over the quality preset's
 const QF=()=>Object.assign({},Q[qs.value],fp.value?{fps:Math.min(60,+fp.value)}:{});
 const R=RTC[rkey]={w,pc:null,inp:null};let parts=[],frames=0,bytesIn=0,lastT=Date.now(),drawing=false,pending=null,closed=false;
 const say=(t,crit)=>{msg.style.display="";msg.innerHTML=`<p class="small ${crit?"crit":""}">${t}</p>`};
 // 0.7.4: a phone without its accessibility service can only be watched: say so when someone tries to control it
 let voTold=0;const send=o=>{if(phone&&R.viewOnly&&o&&o.t!=="q"&&o.t!=="bye"){if(o.t!=="m"&&Date.now()-voTold>8000){voTold=Date.now();toast("View only: taps and typing do not reach this phone. On the phone, turn on Action Tunnel in Settings › Accessibility to allow control.",8000)}return}
  try{if(R.inp&&R.inp.readyState==="open")R.inp.send(JSON.stringify(o))}catch(e){}};
 const close=()=>{if(closed)return;closed=true;send({t:"bye"});setTimeout(()=>{try{R.pc&&R.pc.close()}catch(e){}},200);clearInterval(R.t);w.remove();delete RTC[rkey];document.removeEventListener("fullscreenchange",fs)};
 if(pop)addEventListener("beforeunload",()=>send({t:"bye"}));
 const save=()=>{try{localStorage.setItem("at_rtc",JSON.stringify({q:qs.value,mon:+mon.value,fps:fp.value?+fp.value:0,direct:!!st.direct}))}catch(e){}};
 // moving and front-most, like the other windows
 w.querySelector(".awh").addEventListener("pointerdown",e=>{if(e.target.closest("button,select"))return;e.preventDefault();const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up)};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>x.style.zIndex=40);w.style.zIndex=43});
 const cb=w.querySelector("[data-rw=close]");if(cb)cb.onclick=close;
 const pb=w.querySelector("[data-rw=pop]");if(pb)pb.onclick=()=>{const m=fixed!=null?fixed:Math.max(0,+mon.value);close();ACT.popOut("screen/"+n.id+"/"+m)};
 const fs=()=>{w.classList.toggle("rtcfull",document.fullscreenElement===w)};document.addEventListener("fullscreenchange",fs);
 w.querySelector("[data-rw=full]").onclick=()=>{document.fullscreenElement?document.exitFullscreen():w.requestFullscreen&&w.requestFullscreen().then(()=>cv.focus()).catch(()=>{})};
 qs.onchange=()=>{send(Object.assign({t:"q"},QF()));save()};{const pth=w.querySelector(".rtcpath");if(pth)pth.onchange=()=>{try{const v=JSON.parse(localStorage.getItem("at_rtc")||"{}");v.direct=st.direct=pth.value==="d";localStorage.setItem("at_rtc",JSON.stringify(v))}catch(e){}toast("The path applies the next time you open this screen.")}}fp.onchange=()=>{send(Object.assign({t:"q"},QF()));save()};mon.onchange=()=>{send({t:"mon",i:+mon.value});save()};
 w.querySelectorAll("[data-rw=g]").forEach(b=>b.onclick=()=>{send({t:"g",a:b.dataset.g});cv.focus()});
 // 0.7.4: clipboard both ways. Text goes to the PC's clipboard (then Ctrl+V there); "Get" asks for the PC's and copies it here.
 const clb=w.querySelector("[data-rw=clip]");if(clb)clb.onclick=async()=>{let mine="";try{mine=await navigator.clipboard.readText()}catch(e){}
  let get=false;const pr=dialog({title:"Clipboard · "+n.name,fields:[{key:"text",label:"Text for "+n.name+"'s clipboard",type:"textarea",value:mine}],body:'<p class="xs muted">Send puts the text on the PC\'s clipboard: paste it there with Ctrl+V. Get copies the PC\'s clipboard to this device.</p>',ok:"Send",extra:`<button class="btn" type="button" id="rtcclipget">${svg("download",14)} Get the PC's clipboard</button>`});
  const gb=$("#rtcclipget");if(gb!==NOWHERE)gb.onclick=()=>{get=true;$("#dlg").querySelector("[data-close]").click()};
  const k=await pr;if(get){R.wantClip=true;send({t:"clipget"});toast("Asking "+n.name+" for its clipboard…");return}if(!k)return;
  send({t:"clip",text:(k.text||"").slice(0,60000)});toast("On "+n.name+"'s clipboard: press Ctrl+V there");cv.focus()};
 const kb=w.querySelector("[data-rw=keys]");if(kb)kb.onclick=async()=>{const k=await dialog({title:"Send keys to "+n.name,fields:[{key:"k",label:"Keys",type:"select",options:[["win","Windows key"],["alttab","Alt+Tab"],["tm","Ctrl+Shift+Esc (Task Manager)"],["lock","Windows+L (lock)"],["desk","Windows+D (desktop)"],["cad","Ctrl+Alt+Del (secure sign-in)"]]}],ok:"Send"});if(!k)return;if(k.k==="cad"){send({t:"cad"});cv.focus();return}
  const K={win:["MetaLeft"],alttab:["AltLeft","Tab"],tm:["ControlLeft","ShiftLeft","Escape"],lock:["MetaLeft","KeyL"],desk:["MetaLeft","KeyD"]}[k.k];K.forEach(c=>send({t:"k",code:c,key:"",down:true}));K.slice().reverse().forEach(c=>send({t:"k",code:c,key:"",down:false}));cv.focus()};
 // a pop-out has the window's own title bar (0.7.0): the controls go there, not in a second bar
 if(pop){const hd=w.querySelector(".awh"),ctl=hd.querySelector(":scope > .row"),stx=hd.querySelector(".rtcst");ctl.classList.add("rtcctl");stx.classList.add("rtcctl");
  const place=()=>{const pb=$("#popbar");if(pb===NOWHERE)return;const g=pb.querySelector("[data-pw=gear]");if(!pb.contains(ctl)){pb.insertBefore(stx,g);pb.insertBefore(ctl,g)}};
  hd.remove();w.classList.add("nohead");place();R.place=place}
 // the picture: frames come in pieces of up to 60 KB (first byte 1 = more follows)
 const draw=async b=>{if(drawing){pending=b;return}drawing=true;
  try{const bmp=await createImageBitmap(new Blob([b],{type:"image/jpeg"}));if(cv.width!==bmp.width||cv.height!==bmp.height){cv.width=bmp.width;cv.height=bmp.height}ctx.drawImage(bmp,0,0);bmp.close&&bmp.close();
   if(cv.style.display==="none"){cv.style.display="";msg.style.display="none";cv.focus()}}catch(e){}
  drawing=false;if(pending){const p=pending;pending=null;draw(p)}};
 const onData=e=>{if(typeof e.data==="string"){note(e.data);return}const a=new Uint8Array(e.data);bytesIn+=a.length;parts.push(a.subarray(1));if(a[0]===1)return;
  const len=parts.reduce((s,p)=>s+p.length,0),all=new Uint8Array(len);let o=0;parts.forEach(p=>{all.set(p,o);o+=p.length});parts=[];
  if(all[0]===123){note(new TextDecoder().decode(all));return}frames++;draw(all)};
 const note=t=>{let j;try{j=JSON.parse(t)}catch(e){return}
  if(j.clip!==undefined&&R.wantClip){R.wantClip=false;const c=j.clip;(navigator.clipboard?navigator.clipboard.writeText(c):Promise.reject()).then(()=>toast(c?"Copied "+n.name+"'s clipboard here":n.name+"'s clipboard holds no text")).catch(()=>dialog({title:n.name+"'s clipboard",cancel:"Close",body:copyField("Text",c,c)}));return}
  if(j.error){say(esc(j.error),true);stEl.textContent="Stopped";return}
  if(j.asking){say(`<span class="spin"></span> Waiting for someone on ${esc(j.phone||n.name)} to allow it. The phone shows a request; Android then asks to start sharing the screen. The Action Tunnel app must be open on the phone.`);stEl.textContent="Asking the phone…";return}
  if(j.screen&&j.screen.phone){R.viewOnly=!j.screen.control;stEl.textContent=j.screen.control?"Sharing · control on":"Sharing · view only (turn on the Action Tunnel accessibility service on the phone to control it)";if(!j.screen.control)toast("View only: the phone's Action Tunnel accessibility service is off",7000)}
  if(j.screen){const m=j.screen.monitors||1;if(fixed==null&&mon.options.length!==m+(m>1?1:0)){mon.innerHTML=Array.from({length:m},(_,i)=>`<option value="${i}">Screen ${i+1}</option>`).join("")+(m>1?'<option value="-1">All screens</option>':"");mon.value=String(j.screen.monitor||0)}if(fixed==null)mon.style.display=m>1?"":"none"}};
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
  // 0.7.1: "Direct only" leaves out the Cluster Master's relay, so the picture never goes through it
  const direct=!!(st&&st.direct),ice=(cfg.iceServers||[]).map(x=>Object.assign({},x,{urls:(Array.isArray(x.urls)?x.urls:[x.urls]).filter(u=>!direct||!/^turns?:/.test(u))})).filter(x=>x.urls.length);
  const pc=R.pc=new RTCPeerConnection({iceServers:ice});
  const scr=pc.createDataChannel("screen",{ordered:true});scr.binaryType="arraybuffer";scr.onmessage=onData;
  R.inp=pc.createDataChannel("input",{ordered:true});
  pc.onconnectionstatechange=()=>{const s=pc.connectionState;if(s==="failed"){say(`No path to ${esc(n.name)} was found. At home this works directly; away from home, connect the Action Tunnel VPN, or check that the Cluster Master's router forwards UDP port ${(nodeById(S.site.nodes.find(x=>x.relay)?.id)||{}).port+4||47114} (UPnP does it when it is on).`,true);stEl.textContent="Failed"}
   else if(s==="disconnected")stEl.textContent="Reconnecting…";else if(s==="closed")stEl.textContent="Closed"};
  await pc.setLocalDescription(await pc.createOffer());
  await new Promise(res=>{if(pc.iceGatheringState==="complete")return res();const t=setTimeout(res,4000);pc.addEventListener("icegatheringstatechange",()=>{if(pc.iceGatheringState==="complete"){clearTimeout(t);res()}})});
  const a=phone?await api("/api/phonertc/offer","POST",{dev:phone,sdp:pc.localDescription.sdp}):await api("/api/rtc/offer","POST",Object.assign({sdp:pc.localDescription.sdp,monitor:+q.mon,direct},QF()),n.id);R.id=a.id;
  if(phone)setTimeout(()=>send(Object.assign({t:"q"},QF())),1500);
  await pc.setRemoteDescription({type:"answer",sdp:a.sdp});
  R.t=setInterval(async()=>{if(closed)return;if(R.place)R.place();const dt=(Date.now()-lastT)/1000;lastT=Date.now();let via="";
   try{const s=await pc.getStats();s.forEach(r=>{if(r.type==="candidate-pair"&&r.state==="succeeded"&&r.nominated){const l=s.get(r.localCandidateId);via=l&&l.candidateType==="relay"?"through the Cluster Master":"direct"}})}catch(e){}
   if(pc.connectionState==="connected")stEl.textContent=`${via?via+" · ":""}${Math.round(frames/dt)} fps · ${bytes(bytesIn/dt)}/s`;frames=0;bytesIn=0},2000);
 }catch(e){say(esc(e.message),true);stEl.textContent="Failed"}})()}
