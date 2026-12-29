// Microphone capture for Mumble (0.7.1): 20 ms pieces (960 samples at 48 kHz) to the page.
class MicCapture extends AudioWorkletProcessor{
 constructor(){super();this.buf=new Float32Array(960);this.n=0}
 process(inputs){const ch=inputs[0]&&inputs[0][0];if(ch){for(let i=0;i<ch.length;i++){this.buf[this.n++]=ch[i];if(this.n===960){this.port.postMessage(this.buf.slice(0));this.n=0}}}return true}}
registerProcessor("mic-capture",MicCapture);
// What is heard, as 10 ms of 16-bit stereo; silence is left out after a moment. Itself puts out nothing.
class MixTap extends AudioWorkletProcessor{
 constructor(){super();this.b=new Int16Array(960);this.n=0;this.loud=false;this.tail=0}
 process(inputs){const i=inputs[0],l=i&&i[0],r=i&&(i[1]||i[0]),n=l?l.length:128;
  for(let k=0;k<n;k++){const a=l?l[k]:0,b=l?r[k]:0;if(a>1e-4||a<-1e-4||b>1e-4||b<-1e-4)this.loud=true;
   this.b[this.n++]=Math.max(-1,Math.min(1,a))*32767;this.b[this.n++]=Math.max(-1,Math.min(1,b))*32767;
   if(this.n===960){if(this.loud)this.tail=30;if(this.tail>0){this.tail--;const o=this.b.slice(0).buffer;this.port.postMessage(o,[o])}this.loud=false;this.n=0}}
  return true}}
registerProcessor("mix-tap",MixTap);
