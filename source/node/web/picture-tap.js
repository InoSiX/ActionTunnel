// Play Together: hands each H.265 picture that came labelled VP8 (rtc_wrap265.go) from the browser's
// receiver to the page, which decodes it. Anything else goes on to the browser's own decoder.
onrtctransform=e=>{const r=e.transformer.readable.getReader(),w=e.transformer.writable.getWriter();
 (async()=>{for(;;){const {done,value}=await r.read();if(done)return;
  const b=value.data,a=new Uint8Array(b),h=a.length&&a[0]&1?3:10;
  if(a.length>h+7&&a[h]===65&&a[h+1]===84&&a[h+2]===53)postMessage({n:new DataView(b).getUint32(h+3),key:h===10,o:h+7,d:b},[b]);
  else await w.write(value)}})().catch(x=>postMessage({err:String(x)}))};
