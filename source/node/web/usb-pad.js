"use strict";
// after 1.0.2: game controllers held in this browser, sent to a Cluster Node as virtual Xbox 360
// controllers (usbip_vpad.go), for the USB over IP guest page (Play Together has its own, in
// play-guest.html). Any page can use it:
//
//   const link=ATPad.connect({iceServers, offer:sdp=>fetch(...).then(j=>j.sdp), wsUrl, mode,
//                            onStatus:s=>{}, onPad:(idx,info)=>{}});
//   link.close();
//
// Low Lag: a WebRTC data channel that is unordered and never retransmits, so a late packet is
// simply replaced by the next state (every message is a whole state, numbered; the node ignores
// older numbers). Lossless (or when WebRTC cannot connect within a few seconds): the WebSocket.
// The state is read from the Gamepad API every 4 ms while the page is visible and sent the
// moment it changes, plus every 100 ms so a lost packet is replaced quickly even when nothing moves.
(function(){
const ST=20,KA=100;
function enc(idx,seq,gp){const b=new ArrayBuffer(ST),v=new DataView(b);v.setUint8(0,1);v.setUint8(1,idx);v.setUint16(2,seq&65535,true);
 let btn=0;gp.buttons.forEach((x,i)=>{if(i<32&&(x.pressed||x.value>0.5))btn|=(1<<i)>>>0});v.setUint32(4,btn>>>0,true);
 const trig=i=>{const x=gp.buttons[i];return x?Math.round(Math.max(0,Math.min(1,x.value))*255):0};v.setUint8(8,trig(6));v.setUint8(9,trig(7));
 for(let i=0;i<4;i++){let a=gp.axes[i]||0;if(Math.abs(a)<0.02)a=0;v.setInt16(10+2*i,Math.round(Math.max(-1,Math.min(1,a))*32767),true)}
 return new Uint8Array(b)}
function same(a,b){if(!a||!b)return false;for(let i=4;i<18;i++)if(a[i]!==b[i])return false;return true}
// enough of the network addresses to start with (as rtcGathered in views-rtc.js, which the guest page lacks)
function gathered(pc){return new Promise(res=>{let quiet=0;const go=()=>{clearTimeout(quiet);clearTimeout(cap);pc.removeEventListener("icecandidate",on);res()},cap=setTimeout(go,2500);
 const on=e=>{if(!e.candidate)return go();clearTimeout(quiet);quiet=setTimeout(go,/ typ host/.test(e.candidate.candidate)?1500:400)};
 pc.addEventListener("icecandidate",on)})}
const IDLE={buttons:[],axes:[0,0,0,0]};
function connect(o){
 const L={closed:false,via:"",lag:0,pads:{},seq:{},last:{},sentAt:{},dc:null,ws:null,pc:null,timer:0,pings:{}};
 const status=s=>{try{o.onStatus&&o.onStatus(Object.assign({via:L.via,lag:L.lag},s||{}))}catch(_){}};
 const send=b=>{if(L.dc&&L.dc.readyState==="open"){try{L.dc.send(b);return true}catch(_){}}if(L.ws&&L.ws.readyState===1){try{L.ws.send(b);return true}catch(_){}}return false};
 const onMsg=d=>{const u=new Uint8Array(d);if(!u.length)return;
  if(u[0]===2&&u.length>=4){if(o.rumble&&o.rumble(u[1],u[2],u[3]))return;const gp=(navigator.getGamepads?navigator.getGamepads():[])[L.idx2gp?.[u[1]]??u[1]];const va=gp&&gp.vibrationActuator;
   if(va&&va.playEffect)va.playEffect("dual-rumble",{duration:250,strongMagnitude:u[2]/255,weakMagnitude:u[3]/255}).catch(()=>{});return}
  if(u[0]===3&&u.length>=8){const t=new DataView(u.buffer,u.byteOffset).getFloat32(4,true);const ms=performance.now()-t;if(ms>=0&&ms<10000){L.lag=L.lag?L.lag*0.7+ms*0.3:ms;status()}return}
  if(u[0]===0x7B){try{const j=JSON.parse(new TextDecoder().decode(u));if(j.t==="pad"){L.pads[j.pad]=j.num;o.onPad&&o.onPad(j.pad,j)}else if(j.t==="error")status({error:j.error})}catch(_){}}};
 const ws=()=>{if(L.closed||L.ws)return;const w=new WebSocket(o.wsUrl);w.binaryType="arraybuffer";L.ws=w;
  w.onopen=()=>{if(!L.dc||L.dc.readyState!=="open"){L.via="WebSocket";status()}};w.onmessage=e=>onMsg(e.data);
  w.onclose=()=>{L.ws=null;if(!L.closed&&!(L.dc&&L.dc.readyState==="open")){status({error:"The connection to the device closed."});setTimeout(ws,2000)}}};
 const rtc=async()=>{if(!window.RTCPeerConnection||o.mode==="lossless"||!o.offer){ws();return}
  try{const pc=new RTCPeerConnection({iceServers:o.iceServers||[]});L.pc=pc;
   const dc=pc.createDataChannel("pad",{ordered:false,maxRetransmits:0});dc.binaryType="arraybuffer";L.dc=dc;
   dc.onopen=()=>{L.via="WebRTC (direct)";status();if(L.ws){try{L.ws.close()}catch(_){}L.ws=null}};
   dc.onmessage=e=>onMsg(e.data);dc.onclose=()=>{if(!L.closed){L.dc=null;L.via="";ws()}};
   const found=gathered(pc);await pc.setLocalDescription(await pc.createOffer());await found;
   const sdp=await o.offer(pc.localDescription.sdp);await pc.setRemoteDescription({type:"answer",sdp});
   pc.addEventListener("connectionstatechange",()=>{if(pc.connectionState==="connected"){pc.getStats().then(st=>{st.forEach(x=>{if(x.type==="candidate-pair"&&x.nominated&&x.state==="succeeded"){const lc=st.get(x.localCandidateId);if(lc&&lc.candidateType==="relay"){L.via="WebRTC (relayed)";status()}}})}).catch(()=>{})}});
   setTimeout(()=>{if(!L.closed&&!(L.dc&&L.dc.readyState==="open"))ws()},6000)}
  catch(e){ws()}};
 // o.source: the pads to send (else the browser's). o.map: remap one. o.allow: false sends "nothing pressed".
 const tick=()=>{if(L.closed)return;const now=performance.now(),pads=(o.source&&o.source())||(navigator.getGamepads?navigator.getGamepads():[]);let any=false;
  for(let i=0;i<pads.length;i++){const gp=pads[i];if(!gp||!gp.connected)continue;const only=L.only||o.only;if(only&&!only.includes(gp.index))continue;any=true;
   const idx=gp.index&255,prev=L.last[idx];const st=enc(idx,0,o.allow&&!o.allow()?IDLE:o.map?o.map(gp):gp);
   if(!same(st,prev)||now-(L.sentAt[idx]||0)>=KA){L.seq[idx]=((L.seq[idx]||0)+1)&65535;st[2]=L.seq[idx]&255;st[3]=L.seq[idx]>>8;if(send(st)){L.last[idx]=st;L.sentAt[idx]=now}}}
  if(now-(L.pingAt||0)>1000){L.pingAt=now;const p=new ArrayBuffer(8),v=new DataView(p);v.setUint8(0,3);v.setFloat32(4,now,true);send(new Uint8Array(p))}
  L.any=any};
 L.timer=setInterval(tick,4);
 const raf=()=>{if(L.closed)return;tick();requestAnimationFrame(raf)};requestAnimationFrame(raf);
 rtc();
 L.pump=tick;
 L.close=()=>{if(L.closed)return;L.closed=true;clearInterval(L.timer);try{L.dc&&L.dc.close()}catch(_){}try{L.pc&&L.pc.close()}catch(_){}try{L.ws&&L.ws.close()}catch(_){}};
 return L}
window.ATPad={connect,encode:enc};
})();
