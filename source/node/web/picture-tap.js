// Play Together in the Windows applet: hands each H.265 picture from the browser's receiver to the
// page, which decodes it with WebCodecs. WebView2's own player for it crashes. H.264 passes through.
const is265=v=>{try{const m=v.getMetadata().mimeType;if(m)return /h265|hevc/i.test(m)}catch(_){}
 const a=new Uint8Array(v.data,0,Math.min(8,v.data.byteLength)),i=a[2]===1?3:4;return !(a[i]&129)&&a[i+1]===1}; // an H.265 unit starts with two bytes, the second is 1
onrtctransform=e=>{const r=e.transformer.readable.getReader(),w=e.transformer.writable.getWriter();
 (async()=>{for(;;){const {done,value}=await r.read();if(done)return;if(is265(value))postMessage({t:value.timestamp,d:value.data},[value.data]);else await w.write(value)}})().catch(x=>postMessage({err:String(x)}))};
