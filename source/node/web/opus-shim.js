"use strict";
// ---------- Opus for browsers without WebCodecs audio (1.0.1) ----------
// Voice, and the sound of a shared screen, use WebCodecs AudioEncoder/AudioDecoder with Opus.
// Firefox for Android and iPhones before iOS 26 have no such thing (or no Opus in it), so voice
// stayed silent there and could not send. This puts the same small part of that API in place,
// over libopus built to WebAssembly (opus.wasm, tools/opus-wasm), only where it is missing:
// AudioDecoder and AudioEncoder (codec "opus"), and AudioData / EncodedAudioChunk if they are
// missing too. Where the browser has them with Opus, nothing here is used.
// window.AT_OPUS_READY settles once it is known which is used (await it before configuring).
(()=>{
 const asset=p=>window.AT_BASE?window.AT_BASE+"?p=/assets/"+p:"/assets/"+p;
 let X=null,loading=null;
 const load=()=>loading||(loading=(async()=>{
  const r=await fetch(asset("opus.wasm"),{cache:"force-cache"});if(!r.ok)throw new Error("voice codec could not load ("+r.status+")");
  const imp={env:{emscripten_notify_memory_growth(){}},wasi_snapshot_preview1:{fd_close:()=>0,fd_write:()=>0,fd_seek:()=>0}};
  const {instance}=await WebAssembly.instantiate(await r.arrayBuffer(),imp);X=instance.exports;if(X._initialize)X._initialize();return X})());
 const heapF=()=>new Float32Array(X.memory.buffer),heapU=()=>new Uint8Array(X.memory.buffer);

 class PAudioData{
  constructor(i){this.format=i.format||"f32-planar";this.sampleRate=i.sampleRate;this.numberOfFrames=i.numberOfFrames;this.numberOfChannels=i.numberOfChannels;
   this.timestamp=i.timestamp||0;this.duration=Math.round(1e6*this.numberOfFrames/this.sampleRate);
   const n=this.numberOfFrames*this.numberOfChannels,src=i.data instanceof Float32Array?i.data:new Float32Array(i.data.buffer||i.data,i.data.byteOffset||0,n);
   if(this.format==="f32"){const p=new Float32Array(n),f=this.numberOfFrames,c=this.numberOfChannels;for(let k=0;k<c;k++)for(let j=0;j<f;j++)p[k*f+j]=src[j*c+k];this._d=p}else this._d=Float32Array.from(src.subarray(0,n));
   this.format="f32-planar"}
  allocationSize(o){return this.numberOfFrames*4*((o&&o.planeIndex!=null)?1:this.numberOfChannels)}
  copyTo(dest,o){const k=(o&&o.planeIndex)||0,f=this.numberOfFrames;if(!this._d)throw new DOMException("closed","InvalidStateError");dest.set(this._d.subarray(k*f,(k+1)*f))}
  clone(){return new PAudioData({format:"f32-planar",sampleRate:this.sampleRate,numberOfFrames:this.numberOfFrames,numberOfChannels:this.numberOfChannels,timestamp:this.timestamp,data:this._d})}
  close(){this._d=null}}
 class PChunk{
  constructor(i){this.type=i.type||"key";this.timestamp=i.timestamp||0;this.duration=i.duration||0;const d=i.data;
   this._b=d instanceof Uint8Array?Uint8Array.from(d):new Uint8Array(d.buffer?d.buffer.slice(d.byteOffset,d.byteOffset+d.byteLength):d);this.byteLength=this._b.length}
  copyTo(dest){(dest instanceof Uint8Array?dest:new Uint8Array(dest.buffer||dest,dest.byteOffset||0)).set(this._b)}}
 // planar samples of an AudioData (the browser's own or PAudioData)
 const planar=(a,c)=>{const f=a.numberOfFrames,out=[];for(let k=0;k<c;k++){const p=new Float32Array(f);try{a.copyTo(p,{planeIndex:Math.min(k,a.numberOfChannels-1),format:"f32-planar"})}catch(e){a.copyTo(p,{planeIndex:Math.min(k,a.numberOfChannels-1)})}out.push(p)}return out};
 const bytesOf=ch=>{const b=new Uint8Array(ch.byteLength);ch.copyTo(b);return b};
 const cfgOk=c=>!!c&&String(c.codec).toLowerCase()==="opus"&&[8000,12000,16000,24000,48000].includes(+c.sampleRate||48000)&&(+c.numberOfChannels||1)<=2;

 class PAudioDecoder{
  constructor(i){this._out=i.output;this._err=i.error||(()=>{});this.state="unconfigured";this._q=[];this._d=0;this.decodeQueueSize=0}
  static async isConfigSupported(c){return {supported:cfgOk(c),config:c}}
  configure(c){if(this.state==="closed")throw new DOMException("closed","InvalidStateError");if(!cfgOk(c))throw new DOMException("only Opus","NotSupportedError");
   this._rate=+c.sampleRate||48000;this._ch=+c.numberOfChannels||1;this.state="configured";this._free();
   load().then(()=>{if(this.state!=="configured")return;this._d=X.atd_create(this._rate,this._ch);if(!this._d){this._fail("Opus decoder");return}
    this._in=X.at_malloc(4000);this._pcm=X.at_malloc(5760*this._ch*4);const q=this._q;this._q=[];q.forEach(c=>this._run(c))},e=>this._fail(e.message))}
  decode(chunk){if(this.state!=="configured")throw new DOMException("not configured","InvalidStateError");const c={b:bytesOf(chunk),t:chunk.timestamp};if(!this._d){if(this._q.length<100)this._q.push(c);return}this._run(c)}
  _run(c){const n=Math.min(c.b.length,4000);heapU().set(c.b.subarray(0,n),this._in);const f=X.atd_decode(this._d,this._in,n,this._pcm,5760);if(f<0)return;
   const ch=this._ch,src=heapF().subarray(this._pcm>>2,(this._pcm>>2)+f*ch),pl=new Float32Array(f*ch);for(let k=0;k<ch;k++)for(let j=0;j<f;j++)pl[k*f+j]=src[j*ch+k];
   try{this._out(new PAudioData({format:"f32-planar",sampleRate:this._rate,numberOfFrames:f,numberOfChannels:ch,timestamp:c.t,data:pl}))}catch(e){console.warn(e)}}
  _fail(m){this.state="closed";this._free();try{this._err(new DOMException(m,"OperationError"))}catch(e){}}
  _free(){if(X&&this._d){X.atd_destroy(this._d);X.at_free(this._in);X.at_free(this._pcm)}this._d=0}
  async flush(){}
  reset(){this._q=[];this.state="unconfigured";this._free()}
  close(){this._q=[];this.state="closed";this._free()}}

 class PAudioEncoder{
  constructor(i){this._out=i.output;this._err=i.error||(()=>{});this.state="unconfigured";this._e=0;this._q=[];this.encodeQueueSize=0}
  static async isConfigSupported(c){return {supported:cfgOk(c),config:c}}
  configure(c){if(this.state==="closed")throw new DOMException("closed","InvalidStateError");if(!cfgOk(c))throw new DOMException("only Opus","NotSupportedError");
   this._rate=+c.sampleRate||48000;this._ch=+c.numberOfChannels||1;this._br=+c.bitrate||0;const o=c.opus||{};
   this._fs=Math.round(this._rate*(+o.frameDuration||20000)/1e6);this._app=o.application==="audio"?2049:o.application==="lowdelay"?2051:2048;
   this._buf=new Float32Array(this._fs*this._ch);this._fill=0;this._t=null;this.state="configured";this._free();
   load().then(()=>{if(this.state!=="configured")return;this._e=X.ate_create(this._rate,this._ch,this._app,this._br);if(!this._e){this._fail("Opus encoder");return}
    this._pcm=X.at_malloc(this._fs*this._ch*4);this._ob=X.at_malloc(4000);const q=this._q;this._q=[];q.forEach(a=>this._take(a))},e=>this._fail(e.message))}
  encode(a){if(this.state!=="configured")throw new DOMException("not configured","InvalidStateError");
   const x={p:planar(a,this._ch),t:a.timestamp,f:a.numberOfFrames};if(!this._e){if(this._q.length<50)this._q.push(x);return}this._take(x)}
  _take(x){const ch=this._ch,fs=this._fs;if(this._t==null)this._t=x.t;
   for(let j=0;j<x.f;j++){for(let k=0;k<ch;k++)this._buf[this._fill*ch+k]=x.p[k][j];if(++this._fill===fs){this._emit();this._fill=0}}}
  _emit(){heapF().set(this._buf,this._pcm>>2);const n=X.ate_encode(this._e,this._pcm,this._fs,this._ob,4000);const t=this._t;this._t+=Math.round(1e6*this._fs/this._rate);if(n<0)return;
   const ch=new PChunk({type:"key",timestamp:t,duration:Math.round(1e6*this._fs/this._rate),data:heapU().slice(this._ob,this._ob+n)});try{this._out(ch,{})}catch(e){console.warn(e)}}
  _fail(m){this.state="closed";this._free();try{this._err(new DOMException(m,"OperationError"))}catch(e){}}
  _free(){if(X&&this._e){X.ate_destroy(this._e);X.at_free(this._pcm);X.at_free(this._ob)}this._e=0}
  async flush(){}
  reset(){this._q=[];this._fill=0;this._t=null;this.state="unconfigured";this._free()}
  close(){this._q=[];this.state="closed";this._free()}}

 const put=(k,v)=>{try{Object.defineProperty(window,k,{value:v,writable:true,configurable:true})}catch(e){try{window[k]=v}catch(_){}}};
 let used=false;
 const install=(dec,enc)=>{used=true;if(typeof window.AudioData==="undefined")put("AudioData",PAudioData);if(typeof window.EncodedAudioChunk==="undefined")put("EncodedAudioChunk",PChunk);
  if(dec)put("AudioDecoder",PAudioDecoder);if(enc)put("AudioEncoder",PAudioEncoder);load().catch(e=>console.warn("opus.wasm",e))};
 if(typeof WebAssembly==="undefined"){window.AT_OPUS_READY=Promise.resolve(false);return}
 const noDec=typeof window.AudioDecoder==="undefined",noEnc=typeof window.AudioEncoder==="undefined";
 if(noDec||noEnc)install(noDec,noEnc);
 // the browser has the API: check that Opus is in it (decoding stereo, encoding mono, as voice does)
 window.AT_OPUS_READY=(async()=>{let d=noDec,e=noEnc;
  try{if(!noDec){const r=await AudioDecoder.isConfigSupported({codec:"opus",sampleRate:48000,numberOfChannels:2});d=!r.supported}}catch(_){d=true}
  try{if(!noEnc){const r=await AudioEncoder.isConfigSupported({codec:"opus",sampleRate:48000,numberOfChannels:1,bitrate:40000});e=!r.supported}}catch(_){e=true}
  if((d&&!noDec)||(e&&!noEnc))install(d&&!noDec,e&&!noEnc);
  if(used)try{await load()}catch(_){}
  return used})();
 window.AT_OPUS_SHIM=()=>used;
})();
