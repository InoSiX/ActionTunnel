// Play Together's low-delay sound: hands each packet from the browser's receiver to the page,
// instead of on to the browser's own player (its buffer grows with every pause in the Wi-Fi).
onrtctransform=e=>{const r=e.transformer.readable.getReader();
 (async()=>{for(;;){const {done,value}=await r.read();if(done)return;postMessage({t:value.timestamp,d:value.data},[value.data])}})().catch(()=>{})};
