"use strict";
// ---------- Diagnostics (1.0.7) ----------
// Every activity page records what went wrong on it (script errors, failed requests, players that
// gave up, error messages shown), and its Diagnostics button copies that or saves it as a .txt.
// Tokens, keys and query strings are taken out. Loaded before the other scripts.
window.ATD=(()=>{
 const log=[],states={},MAX=400,t0=new Date();
 const clean=s=>String(s??"").replace(/(https?|wss?):\/\/[^\s"'<>)]+/g,u=>u.replace(/[?#].*$/,"?…")).replace(/(\/(?:api|assets|guest|voice|chat|d)\/[^\s"'<>)?#]*)[?#][^\s"'<>)]*/g,"$1?…")
  .replace(/atw:[^\s"'&]+/g,"atw:…").replace(/#[A-Za-z0-9_-]{16,}/g,"#…").replace(/\b[A-Fa-f0-9]{24,}\b/g,"…").replace(/\b(token|sid|ticket|password|key)=[^&\s"']+/gi,"$1=…");
 const stamp=()=>{const d=new Date(),p=(n,w)=>String(n).padStart(w||2,"0");return p(d.getHours())+":"+p(d.getMinutes())+":"+p(d.getSeconds())+"."+p(d.getMilliseconds(),3)};
 let last="",lastAt=0,repeats=0;
 const framed=window.parent!==window;
 function add(kind,msg){const line=`[${kind}] ${clean(msg).slice(0,600)}`,now=Date.now();
  if(line===last&&now-lastAt<30000){repeats++;return}
  if(repeats){log.push(`  (the line above ${repeats} more times)`);repeats=0}
  last=line;lastAt=now;log.push(stamp()+" "+line);if(log.length>MAX)log.splice(0,log.length-MAX);
  // a page shown inside another (the room's voice) tells the outer one too
  if(framed)try{window.parent.postMessage({t:"at-diag",line},location.origin)}catch(_){}}
 const why=e=>e&&(e.stack||(e.name?e.name+": "+e.message:e.message))||String(e);
 addEventListener("message",e=>{if(e.origin===location.origin&&e.data&&e.data.t==="at-diag")add("inner frame",e.data.line)});
 addEventListener("error",e=>{const el=e.target;
  if(el&&el.tagName){if(/^(VIDEO|AUDIO)$/.test(el.tagName))add("player",`error ${el.error?el.error.code+" "+el.error.message:""} ready=${el.readyState} net=${el.networkState} t=${(el.currentTime||0).toFixed(1)}`);
   else if(el.tagName==="SCRIPT")add("script","did not load: "+el.src);return}
  add("error",`${e.message} (${String(e.filename||"").split("/").pop()}:${e.lineno})`)},true);
 addEventListener("unhandledrejection",e=>add("promise",why(e.reason)));
 addEventListener("offline",()=>add("network","offline"));addEventListener("online",()=>add("network","online again"));
 for(const k of ["error","warn"]){const f=console[k];console[k]=function(...a){try{add("console "+k,a.map(x=>x instanceof Error?why(x):typeof x==="object"?JSON.stringify(x):String(x)).join(" "))}catch(_){}return f.apply(this,a)}}
 if(window.fetch){const f=window.fetch;window.fetch=async function(u,o){const what=()=>((o&&o.method)||"GET")+" "+String((u&&u.url)||u).split(/[?#]/)[0];
   try{const r=await f.call(this,u,o);
    if(r.status>=400){let m="";try{if(/json/.test(r.headers.get("content-type")||""))m=(await r.clone().json()).error||""}catch(_){}add("request",what()+" → "+r.status+" "+m)}
    return r}
   catch(e){if(!e||e.name!=="AbortError")add("request",what()+" failed: "+why(e));throw e}}}
 // error messages the page shows: red text, warning banners and the pop-up line
 const SHOWN=".crit:not(.vklat),.banner.warn,#toast:not(.hide)";
 const watch=()=>new MutationObserver(ms=>{const seen=new Set();
  for(const m of ms){const n=m.target.nodeType===1?m.target:m.target.parentElement;if(!n)continue;
   const el=n.closest(SHOWN);if(el)seen.add(el);
   for(const a of m.addedNodes)if(a.nodeType===1){if(a.matches(SHOWN))seen.add(a);else if(a.firstElementChild)a.querySelectorAll(SHOWN).forEach(x=>seen.add(x))}}
  for(const el of seen){const t=(el.textContent||"").trim().replace(/\s+/g," ");if(t.length>3&&el.atdText!==t&&!/^\d+\s*ms$/.test(t)){el.atdText=t;add("shown",t)}}
 }).observe(document.body,{childList:true,subtree:true,characterData:true});
 if(document.body)watch();else addEventListener("DOMContentLoaded",watch);

 // the lines every report ends with
 const section=()=>{const out=["","=== What the page recorded (opened "+t0.toISOString()+") ==="];
  for(const [name,fn] of Object.entries(states)){try{const s=fn();if(!s)continue;out.push("",`--- ${name} ---`);for(const [k,v] of Object.entries(s))if(v!==undefined&&v!==null&&v!=="")out.push(clean(`${k}: ${typeof v==="object"?JSON.stringify(v):v}`));}catch(_){}}
  out.push("",...(log.length?log:["(no errors recorded)"]));if(repeats)out.push(`  (the line above ${repeats} more times)`);return out.join("\n")+"\n"};
 async function report(activity){
  const extra={activity:activity||document.title};
  if(typeof VK!=="undefined"&&VK.diagText)try{return await VK.diagText(extra)}catch(e){add("diagnostics",why(e))}
  return ["Diagnostics Report","Generated (ISO): "+new Date().toISOString(),"Generated (local): "+new Date(),"Activity: "+extra.activity,"Page Path: "+location.pathname,
   "App Version: "+((window.S&&S.status&&S.status.version)||window.ATD.version||"unknown"),"User-Agent: "+navigator.userAgent,"Secure Context: "+window.isSecureContext,"Online: "+navigator.onLine,
   `Viewport: ${innerWidth}x${innerHeight} @ ${devicePixelRatio||1}x`].join("\n")+"\n"+section()}
 async function copy(txt){try{await navigator.clipboard.writeText(txt);return true}catch(_){
   // plain http at home has no clipboard API
   try{const ta=document.createElement("textarea");ta.value=txt;ta.style.cssText="position:fixed;opacity:0";(document.querySelector("#atd")||document.body).appendChild(ta);ta.select();const ok=document.execCommand("copy");ta.remove();return ok}catch(__){return false}}}
 function save(txt){const url=URL.createObjectURL(new Blob([txt],{type:"text/plain;charset=utf-8"})),a=document.createElement("a");
  a.href=url;a.download="actiontunnel-diagnostics-"+new Date().toISOString().replace(/[:.]/g,"-").slice(0,19)+".txt";document.body.appendChild(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(url),60000)}
 async function open(activity){
  const old=document.querySelector("#atd");if(old)old.remove();
  const d=document.createElement("dialog");d.id="atd";
  d.style.cssText="width:min(720px,94vw);max-height:90vh;padding:16px;border:1px solid #8886;border-radius:12px;background:var(--surface,Canvas);color:var(--fg,CanvasText);font:14px system-ui,sans-serif";
  const btn="padding:8px 14px;border-radius:8px;border:1px solid #8886;background:transparent;color:inherit;font:inherit;cursor:pointer";
  d.innerHTML=`<div style="font-weight:600;margin-bottom:6px">Diagnostics</div><div style="opacity:.75;font-size:12px;margin-bottom:8px">Errors this page has recorded, and what this device can play. No passwords or invite links.</div>
<textarea readonly wrap="off" style="box-sizing:border-box;width:100%;height:46vh;font:11px ui-monospace,monospace;background:transparent;color:inherit;border:1px solid #8886;border-radius:8px;padding:8px">Collecting…</textarea>
<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-top:10px"><button type="button" data-a="copy" style="${btn}">Copy</button><button type="button" data-a="save" style="${btn}">Save as .txt</button><span data-m style="font-size:12px;opacity:.75;flex:1"></span><button type="button" data-a="close" style="${btn}">Close</button></div>`;
  document.body.appendChild(d);const ta=d.querySelector("textarea"),msg=d.querySelector("[data-m]");
  d.addEventListener("close",()=>d.remove());
  d.addEventListener("click",async e=>{const a=e.target.dataset&&e.target.dataset.a;if(!a)return;e.stopPropagation();
   if(a==="close")d.close();else if(a==="save"){save(ta.value);msg.textContent="Saved"}else msg.textContent=await copy(ta.value)?"Copied":"Copy failed: use Save as .txt"});
  if(d.showModal)d.showModal();else d.setAttribute("open","");
  ta.value=await report(activity)}
 // the button at the foot of a guest page
 function foot(activity){const put=()=>{const p=document.createElement("div");p.style.cssText="position:relative;z-index:2147483000;width:max-content;margin:0 auto;padding:10px";
   p.innerHTML='<button type="button" id="atdbtn" style="padding:6px 12px;border-radius:999px;border:1px solid #8886;background:transparent;color:inherit;font:12px system-ui,sans-serif;opacity:.75;cursor:pointer">Diagnostics</button>';
   p.firstChild.onclick=()=>open(activity);document.body.appendChild(p)};
  if(framed)return;if(document.body)put();else addEventListener("DOMContentLoaded",put)}
 return {log:add,section,report,open,foot,state:(name,fn)=>{states[name]=fn}};
})();
