"use strict";
// ---------- H.264 sending for browsers without WebCodecs video (1.0.3) ----------
// Voice sends a camera (and a screen) as H.264 Baseline, Annex B, made by WebCodecs VideoEncoder.
// Firefox for Android has no WebCodecs at all, so it could not send a camera. This puts the part
// of VideoEncoder (and VideoFrame) the voice kit uses in place, over Cisco's OpenH264 encoder built
// to WebAssembly (h264enc.wasm, tools/h264enc-wasm), only where VideoEncoder is missing. The wasm
// is fetched the first time something is sent, not when the page opens.
(()=>{
 if(typeof window.VideoEncoder!=="undefined"||typeof WebAssembly==="undefined")return;
 const asset=p=>window.AT_BASE?window.AT_BASE+"?p=/assets/"+p:"/assets/"+p;
 let X=null,loading=null;
 const load=()=>loading||(loading=(async()=>{
  const r=await fetch(asset("h264enc.wasm"),{cache:"force-cache"});if(!r.ok)throw new Error("video encoder could not load ("+r.status+")");
  const imp={env:{emscripten_notify_memory_growth(){}},wasi_snapshot_preview1:{fd_close:()=>0,fd_write:()=>0,fd_seek:()=>0,clock_time_get:()=>0}};
  const {instance}=await WebAssembly.instantiate(await r.arrayBuffer(),imp);X=instance.exports;if(X._initialize)X._initialize();return X})().catch(e=>{loading=null;throw e}));
 const isAvc=c=>/^avc1\./i.test(String((c&&c.codec)||""));
 // the most this encoder is asked to do on a phone's processor
 const MAXPX=1280*720;
 // VideoFrame: a canvas holding the picture (drawImage takes it as it takes a VideoFrame)
 const pool=[];let pi=0;
 function PVideoFrame(src,init){const w=src.displayWidth||src.videoWidth||src.width||0,h=src.displayHeight||src.videoHeight||src.height||0;
  if(!w||!h)throw new DOMException("the picture has no size yet","InvalidStateError");
  const cv=pool[pi]||(pool[pi]=document.createElement("canvas"));pi=(pi+1)%3;if(cv.width!==w||cv.height!==h){cv.width=w;cv.height=h}
  cv.getContext("2d",{willReadFrequently:true}).drawImage(src,0,0,w,h);
  cv.displayWidth=cv.codedWidth=w;cv.displayHeight=cv.codedHeight=h;cv.timestamp=(init&&init.timestamp)||0;cv.close=()=>{};return cv}
 class PChunk{constructor(type,ts,b){this.type=type;this.timestamp=ts;this.duration=0;this._b=b;this.byteLength=b.length}
  copyTo(dest){(dest instanceof Uint8Array?dest:new Uint8Array(dest.buffer||dest,dest.byteOffset||0)).set(this._b)}}
 class PVideoEncoder{
  constructor(i){this._out=i.output;this._err=i.error||(()=>{});this.state="unconfigured";this._e=0;this.encodeQueueSize=0;this._cv=document.createElement("canvas")}
  static async isConfigSupported(c){const ok=isAvc(c)&&c.width>0&&c.height>0&&c.width*c.height<=MAXPX&&!(c.avc&&c.avc.format==="avc");return {supported:ok,config:c}}
  configure(c){if(this.state==="closed")throw new DOMException("closed","InvalidStateError");if(!isAvc(c))throw new DOMException("only H.264 here","NotSupportedError");
   this._free();this.state="configured";this._c=c;this._w=Math.max(2,c.width&~1);this._h=Math.max(2,c.height&~1);
   this._cv.width=this._w;this._cv.height=this._h;this._ctx=this._cv.getContext("2d",{willReadFrequently:true});
   this.encodeQueueSize=1;// not ready until the wasm is in
   load().then(()=>{if(this.state!=="configured"||this._c!==c)return;this._e=X.athe_create(this._w,this._h,Math.round(c.bitrate||1e6),c.framerate||15);
    if(!this._e){this._fail("H.264 encoder");return}this._in=X.athe_malloc(this._w*this._h*4);this.encodeQueueSize=0;this._key=true},e=>this._fail(e.message))}
  encode(f,o){if(this.state!=="configured")throw new DOMException("not configured","InvalidStateError");if(!this._e)return;// still loading: the frame is skipped
   const w=this._w,h=this._h;this._ctx.drawImage(f,0,0,w,h);const px=this._ctx.getImageData(0,0,w,h).data;
   new Uint8Array(X.memory.buffer,this._in,w*h*4).set(px);
   const key=!!(o&&o.keyFrame)||this._key,ts=f.timestamp||0,n=X.athe_encode(this._e,this._in,key?1:0,Math.round(ts/1000));
   if(n<0){this._fail("the picture could not be coded");return}if(n===0)return;this._key=false;
   const b=new Uint8Array(X.memory.buffer,X.athe_out(this._e),n).slice(),ch=new PChunk(X.athe_key(this._e)?"key":"delta",ts,b);
   queueMicrotask(()=>{if(this.state==="configured")try{this._out(ch,{})}catch(e){console.warn(e)}})}
  _fail(m){this.state="closed";this._free();try{this._err(new DOMException(m,"OperationError"))}catch(e){}}
  _free(){if(X&&this._e){X.athe_destroy(this._e);if(this._in)X.athe_free(this._in)}this._e=0;this._in=0}
  async flush(){}
  reset(){this.state="unconfigured";this._free()}
  close(){this.state="closed";this._free()}}
 const put=(k,v)=>{try{Object.defineProperty(window,k,{value:v,writable:true,configurable:true})}catch(e){try{window[k]=v}catch(_){}}};
 put("VideoEncoder",PVideoEncoder);if(typeof window.VideoFrame==="undefined")put("VideoFrame",PVideoFrame);
 if(typeof window.EncodedVideoChunk==="undefined")put("EncodedVideoChunk",class{constructor(i){const d=i.data;this.type=i.type||"key";this.timestamp=i.timestamp||0;this._b=d instanceof Uint8Array?Uint8Array.from(d):new Uint8Array(d);this.byteLength=this._b.length}copyTo(x){(x instanceof Uint8Array?x:new Uint8Array(x)).set(this._b)}});
 window.AT_H264ENC_SHIM=true;
})();
