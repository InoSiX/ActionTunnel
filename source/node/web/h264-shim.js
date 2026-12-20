"use strict";
// ---------- H.264 for browsers without WebCodecs video (1.0.1) ----------
// Shared screens arrive as H.264 (Baseline, Annex B) and are shown with WebCodecs VideoDecoder.
// Firefox for Android has none, so a shared screen showed "This browser cannot show shared
// screens" there. This puts the part of VideoDecoder the voice kit uses in place, over Cisco's
// OpenH264 decoder built to WebAssembly (h264.wasm, tools/h264-wasm), only where VideoDecoder is
// missing. Each picture comes out as a canvas (with displayWidth/displayHeight and close()), which
// drawImage takes as it takes a VideoFrame. VP8/VP9 shares still need the browser's own decoder.
(()=>{
 if(typeof window.VideoDecoder!=="undefined"||typeof WebAssembly==="undefined")return;
 const asset=p=>window.AT_BASE?window.AT_BASE+"?p=/assets/"+p:"/assets/"+p;
 let X=null,loading=null;
 const load=()=>loading||(loading=(async()=>{
  const r=await fetch(asset("h264.wasm"),{cache:"force-cache"});if(!r.ok)throw new Error("video decoder could not load ("+r.status+")");
  const imp={env:{emscripten_notify_memory_growth(){}},wasi_snapshot_preview1:{fd_close:()=>0,fd_write:()=>0,fd_seek:()=>0,clock_time_get:()=>0}};
  const {instance}=await WebAssembly.instantiate(await r.arrayBuffer(),imp);X=instance.exports;if(X._initialize)X._initialize();return X})());
 const bad=[],lax=()=>{const t=performance.now();while(bad.length&&t-bad[0]>30000)bad.shift();return bad.length>6};
 const isAvc=c=>/^avc[13]\./i.test(String((c&&c.codec)||""));
 class PChunk{constructor(i){this.type=i.type||"key";this.timestamp=i.timestamp||0;this.duration=i.duration||0;const d=i.data;
   this._b=d instanceof Uint8Array?Uint8Array.from(d):new Uint8Array(d.buffer?d.buffer.slice(d.byteOffset,d.byteOffset+d.byteLength):d);this.byteLength=this._b.length}
  copyTo(dest){(dest instanceof Uint8Array?dest:new Uint8Array(dest.buffer||dest,dest.byteOffset||0)).set(this._b)}}
 class PVideoDecoder{
  constructor(i){this._out=i.output;this._err=i.error||(()=>{});this.state="unconfigured";this._d=0;this._q=[];this.decodeQueueSize=0;this._cv=document.createElement("canvas")}
  static async isConfigSupported(c){return {supported:isAvc(c),config:c}}
  configure(c){if(this.state==="closed")throw new DOMException("closed","InvalidStateError");if(!isAvc(c))throw new DOMException("only H.264 here","NotSupportedError");
   this.state="configured";this._free();
   load().then(()=>{if(this.state!=="configured")return;this._d=X.ath_create();if(!this._d){this._fail("H.264 decoder");return}this._cap=0;this._in=0;const q=this._q;this._q=[];q.forEach(b=>this._run(b))},e=>this._fail(e.message))}
  decode(chunk){if(this.state!=="configured")throw new DOMException("not configured","InvalidStateError");
   const b=chunk._b||(()=>{const u=new Uint8Array(chunk.byteLength);chunk.copyTo(u);return u})();
   if(!this._d){if(this._q.length<30)this._q.push(b);return}this._run(b)}
  _run(b){if(b.length>this._cap){if(this._in)X.ath_free(this._in);this._cap=b.length+65536;this._in=X.ath_malloc(this._cap)}
   new Uint8Array(X.memory.buffer).set(b,this._in);const r=X.ath_decode(this._d,this._in,b.length);
   // 1.0.2: broken or made-up pictures are not shown; the decoder is reset and the voice kit asks for
   // a keyframe (the last good picture stays up meanwhile instead of grey blocks)
   // (more than 6 of those in 30 s: this stream breaks it all the time, so pictures show as before)
   const lost=r===2||(r<0&&(-r)&(2|4|8|32|64));
   if(lost&&!lax()){bad.push(performance.now());window.AT_H264_BAD=(window.AT_H264_BAD||0)+1;this._fail("a picture was lost (waiting for the next keyframe)");return}
   if(r<0){if(++this._bad>30)this._fail("the picture could not be decoded");return}this._bad=0;if(r!==1&&r!==2)return;
   const w=X.ath_w(this._d),h=X.ath_h(this._d),cv=this._cv;if(cv.width!==w||cv.height!==h){cv.width=w;cv.height=h;this._ctx=null}
   const ctx=this._ctx||(this._ctx=cv.getContext("2d"));const px=new Uint8ClampedArray(X.memory.buffer,X.ath_rgba(this._d),w*h*4);
   ctx.putImageData(new ImageData(new Uint8ClampedArray(px),w,h),0,0);
   cv.displayWidth=w;cv.displayHeight=h;cv.codedWidth=w;cv.codedHeight=h;if(!cv.close)cv.close=()=>{};
   try{this._out(cv)}catch(e){console.warn(e)}}
  _fail(m){this.state="closed";this._free();try{this._err(new DOMException(m,"OperationError"))}catch(e){}}
  _free(){if(X&&this._d){X.ath_destroy(this._d);if(this._in)X.ath_free(this._in)}this._d=0;this._in=0;this._cap=0;this._bad=0}
  async flush(){}
  reset(){this._q=[];this.state="unconfigured";this._free()}
  close(){this._q=[];this.state="closed";this._free()}}
 const put=(k,v)=>{try{Object.defineProperty(window,k,{value:v,writable:true,configurable:true})}catch(e){try{window[k]=v}catch(_){}}};
 put("VideoDecoder",PVideoDecoder);if(typeof window.EncodedVideoChunk==="undefined")put("EncodedVideoChunk",PChunk);
 window.AT_H264_SHIM=true;load().catch(e=>console.warn("h264.wasm",e));
})();
