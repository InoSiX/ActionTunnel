// Microphone capture for Mumble (0.7.1): 20 ms pieces (960 samples at 48 kHz) to the page.
class MicCapture extends AudioWorkletProcessor{
 constructor(){super();this.buf=new Float32Array(960);this.n=0}
 process(inputs){const ch=inputs[0]&&inputs[0][0];if(ch){for(let i=0;i<ch.length;i++){this.buf[this.n++]=ch[i];if(this.n===960){this.port.postMessage(this.buf.slice(0));this.n=0}}}return true}}
registerProcessor("mic-capture",MicCapture);
