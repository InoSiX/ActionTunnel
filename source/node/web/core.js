"use strict";
// Action Tunnel web interface: core (theme, API, auth, shell, dialogs, charts).

const PAL=[["Glacier",212,18,"#55D2F1","#091F25","#0B748E"],["Graphite",220,6,"#63A3E3","#091725","#206BB6"],["Midnight",232,28,"#5188F6","#091225","#0C52DF"],["Ember",20,14,"#F47852","#251009","#C0360C"],["Forest",150,16,"#6CDA9A","#092515","#1F7A45"],["Moss",95,12,"#ACD671","#19240A","#4E6F20"],["Ocean",205,30,"#55BDF1","#091C25","#0D6FA0"],["Lagoon",185,22,"#63E3D9","#092522","#157971"],["Amethyst",265,18,"#9D63EE","#150925","#6617D3"],["Orchid",290,14,"#D963E3","#220925","#B222BF"],["Rose",340,12,"#ED5A8B","#250912","#CA1652"],["Coral",10,12,"#F16A55","#250D09","#C62810"],["Sunset",25,16,"#F89E4F","#251609","#A65107"],["Amber",38,14,"#FAC04C","#251C09","#8B5E04"],["Honey",48,14,"#F6D551","#251F09","#7E6607"],["Sand",35,18,"#D69B71","#24150A","#96582C"],["Slate",210,10,"#889FBF","#10161E","#4F6B92"],["Steel",205,12,"#71ACD6","#0A1924","#2E6F9E"],["Mint",160,14,"#68DFB7","#09251C","#197657"],["Sage",120,8,"#91BF88","#121E10","#497740"],["Cobalt",222,24,"#5182F6","#091125","#0C4BDF"],["Indigo",245,22,"#7F75F0","#0B0925","#2717D3"],["Plum",310,16,"#D671BC","#240A1D","#AE328F"],["Crimson",350,12,"#EE586C","#25090D","#CC142D"],["Mono",0,0,"#E0E0E0","#171717","#262626"]];
// $ returns a detached element when nothing matches, so late async renders after navigation are harmless
const ACT={};
const NOWHERE=document.createElement("div");const $=s=>document.querySelector(s)||NOWHERE, $$=s=>[...document.querySelectorAll(s)];
const esc=s=>String(s==null?"":s).replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
function safeUrl(u){const s=String(u==null?"":u).trim();if(!s)return"#";
 if(/^data:/i.test(s)){const c=s.replace(/[\r\n\t ]+/g,"");return /^data:image\/(png|jpe?g|gif|webp|bmp);base64,[A-Za-z0-9+/=]+$/i.test(c)?c:"#"}
 if(/[\x00-\x1f\x7f]/.test(s))return"#";
 if(/^blob:/i.test(s))return s;
 if(/^(\/(?!\/)|\.{1,2}\/|[#?])/.test(s))return s;
 try{const p=new URL(s,"https://a.invalid/").protocol;if(p==="http:"||p==="https:")return s}catch(_){}
 return"#"}
function clampWin(x,y,w,h){const W=Math.min(Math.max(360,+w||600),Math.max(360,innerWidth-16)),H=Math.min(Math.max(220,+h||480),Math.max(220,innerHeight-40));
 const maxX=Math.max(0,innerWidth-Math.min(W,240)),maxY=Math.max(0,innerHeight-48);
 return {x:Math.max(0,Math.min(maxX,Number.isFinite(+x)?+x:16)),y:Math.max(0,Math.min(maxY,Number.isFinite(+y)?+y:64)),w:W,h:H}}
const MARK='<span class="mark img" aria-hidden="true"><img src="/assets/icon-64.png" width="32" height="32" alt="" style="border-radius:8px;display:block"></span>';

// ---------- pop-out windows (0.6.8) ----------
// "#/pop/monitor/<device>" shows one part of Action Tunnel in a window of its own: in the
// Windows app a real window (moves, resizes, stays on top, transparency), in a browser a
// popup. Each pop-out keeps its own theme and settings (the gear in its title bar).
const POP=(()=>{const h=(location.hash||"").slice(2).split("/");if(h[0]!=="pop"||!h[1])return null;const key=h.slice(1).join("/");
 let cfg={};try{cfg=JSON.parse(localStorage.getItem("at_pop_"+key)||"{}")}catch(e){}return {kind:h[1],arg:h.slice(2).join("/"),key,cfg}})();
// the portable Remote Desktop tool (views-portable.js): a WebView2 window, but not the Windows app
const PORTABLE=window.AT_PORTABLE||null;if(PORTABLE)document.documentElement.classList.add("portable");
const WV=PORTABLE?null:window.chrome&&window.chrome.webview;
// 0.7.5: in the Windows app the clipboard is read and written by the app itself. WebView2's own
// permission prompt takes the focus from the page, and the read that asked for it then fails
// ("Document is not focused"), leaving only Ctrl+V.
const WVCLIP={n:0,w:{}};if(WV)WV.addEventListener("message",e=>{const d=e.data;if(typeof d==="string"&&d.startsWith("clip:")){const i=d.indexOf(":",5),id=d.slice(5,i),f=WVCLIP.w[id];if(f){delete WVCLIP.w[id];f(d.slice(i+1))}}});
function clipRead(){if(WV)return new Promise((ok,no)=>{const id=String(++WVCLIP.n);WVCLIP.w[id]=ok;WV.postMessage("win:clipread:"+id);setTimeout(()=>{if(WVCLIP.w[id]){delete WVCLIP.w[id];no(new Error("no answer"))}},4000)});return navigator.clipboard.readText()}
function clipWrite(t){if(WV){WV.postMessage("win:clipwrite:"+t);return Promise.resolve()}return navigator.clipboard.writeText(t)}
// 1.0: plain text and an HTML version together, so Notepad gets the text and Excel or Word
// paste the HTML as a real table. Falls back to a copy event, then to the text alone.
function clipRich(t,h){if(WV){WV.postMessage("win:cliprich:"+JSON.stringify({t,h}));return Promise.resolve()}
 const viaEvent=()=>new Promise((ok,no)=>{const f=e=>{e.preventDefault();e.clipboardData.setData("text/plain",t);e.clipboardData.setData("text/html",h)};
  document.addEventListener("copy",f,{once:true});let done=false;try{done=document.execCommand("copy")}catch(e){}document.removeEventListener("copy",f);done?ok():no(new Error("copy refused"))});
 if(navigator.clipboard&&window.ClipboardItem)return navigator.clipboard.write([new ClipboardItem({"text/plain":new Blob([t],{type:"text/plain"}),"text/html":new Blob([h],{type:"text/html"})})]).catch(viaEvent).catch(()=>clipWrite(t));
 return viaEvent().catch(()=>clipWrite(t))}
// ---------- theme ----------
let theme={mode:"system",pal:"Glacier",sync:true};
try{const t=JSON.parse(localStorage.getItem("at_theme"));if(t&&t.pal)theme=Object.assign(theme,t)}catch(e){}
if(POP&&POP.cfg.pal)theme={mode:POP.cfg.mode||"system",pal:POP.cfg.pal,sync:false};
function vars(p,dark){const h=p[1],s=p[2];return dark?{bg:`hsl(${h} ${s}% 7%)`,surface:`hsl(${h} ${s}% 10.5%)`,raised:`hsl(${h} ${s}% 14.5%)`,line:`hsl(${h} ${s}% 21%)`,text:`hsl(${h} ${Math.min(s,15)}% 92%)`,muted:`hsl(${h} ${Math.min(s,14)}% 68%)`,accent:p[3],on:p[4]}:{bg:`hsl(${h} ${s}% 96.5%)`,surface:"#fff",raised:`hsl(${h} ${s}% 93%)`,line:`hsl(${h} ${s}% 85%)`,text:`hsl(${h} ${Math.min(s,25)}% 12%)`,muted:`hsl(${h} ${Math.min(s,12)}% 36%)`,accent:p[5],on:"#fff"}}
function isDark(){return theme.mode==="dark"||(theme.mode==="system"&&matchMedia("(prefers-color-scheme: dark)").matches)}
function applyTheme(save){const p=PAL.find(x=>x[0]===theme.pal)||PAL[0],v=vars(p,isDark()),r=document.documentElement;for(const k in v)r.style.setProperty("--"+k,v[k]);r.classList.toggle("light",!isDark());r.style.colorScheme=isDark()?"dark":"light";
 const m=$('meta[name=theme-color]');if(m)m.content=v.surface;if(window.AT_WINBG)window.AT_WINBG();if(POP){if(window.popGlass&&document.documentElement.dataset.glass!==undefined)popGlass();if(window.skinMode)skinMode();return}try{localStorage.setItem("at_theme",JSON.stringify(theme))}catch(e){}
 if(save&&theme.sync&&S.me&&S.me.user)api("/api/me/prefs","POST",{theme}).catch(()=>{});if(window.skinMode)skinMode()}
applyTheme();matchMedia("(prefers-color-scheme: dark)").addEventListener("change",()=>applyTheme());

// ---------- state, API ----------
const S={gen:0,me:null,site:null,node:null,view:"home",sub:"",timers:[],adv:false,prefs:{},notesSeen:0};
try{S.adv=localStorage.getItem("at_adv")==="1";S.notesSeen=+localStorage.getItem("at_seen")||0;S.node=sessionStorage.getItem("at_node")||localStorage.getItem("at_node")}catch(e){}
async function api(path,method,body,node){
 const o={method:method||"GET",headers:{"X-AT":"1"},credentials:"same-origin"};
 if(node&&S.me&&node!==S.me.node)o.headers["X-AT-Node"]=node;
 if(body!==undefined){o.headers["Content-Type"]="application/json";o.body=JSON.stringify(body)}
 const g=S.gen,r=await fetch(path,o);let j={};
 // 0.7.1: an answer from another device than the one asked is refused (never shown under the wrong name)
 const who=r.headers.get("X-AT-Responder"),want=node||(S.me&&S.me.node),routed=!node&&r.headers.get("X-AT-Via");if(who&&want&&who!==want&&!routed){const e=new Error(`${nodeName(who)} answered instead of ${nodeName(want)}. Try again.`);e.stale=true;throw e}const ct=r.headers.get("content-type")||"";
 if(ct.includes("json")){try{j=await r.json()}catch(e){}}
 // 0.9.2: only this device's own refusal signs out; another device's comes as an error (an old
 // version may still pass its 401 on, marked X-AT-Via). The old page goes at once, so no stale data shows.
 if((r.status===401||r.status===423)&&!path.startsWith("/api/login")&&!j.totp&&!r.headers.get("X-AT-Via")){if(S.me){S.me=null;stopBg();$("#app").classList.add("hide");boot()}throw new Error(j.error||"Signed out")}
 if(r.ok&&o.method==="POST"&&/^\/api\/(jobs|savedjobs\/run|foldersync\/run)$/.test(path)&&window.xferStarted)window.xferStarted();
 if(!r.ok){const old=(r.status===404||r.status===405)&&!j.error;const e=new Error(j.error||(old?`${node?nodeName(node):"This device"} runs an older version of Action Tunnel that can't do this yet. Update it (Settings › Updates) and try again.`:"Request failed ("+r.status+")"));e.data=j;throw e}
 return j}
const nodeApi=(path,method,body)=>api(path,method,body,S.node);
let toastT;function toast(m,ms){const t=$("#toast");t.textContent=m;t.classList.remove("hide");clearTimeout(toastT);toastT=setTimeout(()=>t.classList.add("hide"),ms||3500)}

// ---------- format ----------
// units follow the profile (Settings › Theme and units): sizes in 1024 or 1000 steps, rates in bits or bytes, °C or °F
const bytes=n=>{if(!n||n<0)return"0 B";const si=S.prefs.units_size==="si",k=si?1000:1024,u=si?["B","kB","MB","GB","TB","PB"]:["B","KB","MB","GB","TB","PB"];let i=0;while(n>=k&&i<5){n/=k;i++}return n.toFixed(n<10&&i?1:0)+" "+u[i]};
const rate=n=>bytes(n)+"/s";
const bits=n=>{n*=8;const u=["b/s","Kb/s","Mb/s","Gb/s"];let i=0;while(n>=1000&&i<3){n/=1000;i++}return n.toFixed(n<10&&i?1:0)+" "+u[i]};
const fmtRate=n=>S.prefs.units==="bytes"?rate(n):bits(n);
const dur=s=>{s=Math.max(0,Math.floor(s));const d=Math.floor(s/86400),h=Math.floor(s%86400/3600),m=Math.floor(s%3600/60);return d?d+" d "+h+" h":h?h+" h "+m+" min":m?m+" min":s+" s"};
const ago=t=>{if(!t)return"never";const s=Math.floor(Date.now()/1000)-t;return s<45?"just now":s<3600?Math.floor(s/60)+" min ago":s<86400?Math.floor(s/3600)+" h ago":Math.floor(s/86400)+" d ago"};
const hc=()=>S.prefs.units_clock==="12"?{hour12:true}:S.prefs.units_clock==="24"?{hour12:false}:{};
const when=t=>t?new Date(t*1000).toLocaleString([], Object.assign({dateStyle:"medium",timeStyle:"short"},hc())):"";
const day=t=>t?new Date(t*1000).toLocaleDateString([], {day:"numeric",month:"short",year:"numeric"}):"";
const temp=c=>S.prefs.units_temp==="F"?Math.round(c*9/5+32)+"°F":Math.round(c)+"°C";
const pct=v=>Math.round(v||0)+"%";
const cap=s=>s?s[0].toUpperCase()+s.slice(1):"";

// ---------- icons ----------
const IC={shortcuts:'<rect x="3" y="3" width="18" height="18" rx="3"/><path d="M9 15l6-6M10 9h5v5"/>',mic:'<rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 10a7 7 0 0 0 14 0M12 17v4M8 21h8"/>',speaker:'<path d="M11 5L6 9H2v6h4l5 4V5z"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07M19.07 4.93a10 10 0 0 1 0 14.14"/>',speakeroff:'<path d="M11 5L6 9H2v6h4l5 4V5z"/><path d="M16 9l6 6M22 9l-6 6"/>',router:'<rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 16.5h.01M11 16.5h.01M8 9.5a6 6 0 0 1 8 0M5.5 7a9.5 9.5 0 0 1 13 0"/>',print:'<path d="M7 9V3h10v6M7 17H4v-7a1 1 0 0 1 1-1h14a1 1 0 0 1 1 1v7h-3"/><rect x="7" y="14" width="10" height="7"/>',qr:'<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><path d="M14 14h3v3h-3zM20 14v.01M14 20h.01M17 20h4v-3"/>',camera:'<path d="M4 8h3l2-3h6l2 3h3a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1z"/><circle cx="12" cy="13.5" r="3.5"/>',image:'<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="M21 16l-5-5-9 9"/>',download:'<path d="M12 4v11M7 10l5 5 5-5M5 20h14"/>',upload:'<path d="M12 20V9M7 14l5-5 5 5M5 4h14"/>',home:'<path d="M3 11l9-7 9 7v9a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z"/>',monitor:'<path d="M3 12h4l3-8 4 16 3-8h4"/>',tasks:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M7 9h10M7 13h6M7 17h8"/>',files:'<path d="M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z"/>',transfers:'<path d="M7 7h13l-3-3M17 17H4l3 3"/>',tools:'<path d="M14 7a4 4 0 0 0 5 5l-8 8a2.1 2.1 0 0 1-3-3z"/>',connectors:'<path d="M9 7V3M15 7V3M6 7h12v4a6 6 0 0 1-12 0zM12 17v4"/>',admin:'<path d="M12 3l8 3v6c0 4.5-3.4 8.2-8 9-4.6-.8-8-4.5-8-9V6z"/><path d="M9 12l2 2 4-4"/>',settings:'<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>',more:'<circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/>',bell:'<path d="M6 8a6 6 0 1 1 12 0c0 7 3 9 3 9H3s3-2 3-9M10.3 21a1.9 1.9 0 0 0 3.4 0"/>',folder:'<path d="M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z"/>',file:'<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z"/><path d="M14 3v5h5"/>',power:'<path d="M12 3v9M6.3 6.3a8 8 0 1 0 11.4 0"/>',moon:'<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/>',bolt:'<path d="M13 2L4 14h7l-1 8 9-12h-7z"/>',plus:'<path d="M12 5v14M5 12h14"/>',down:'<path d="M12 4v12M6 10l6 6 6-6M5 20h14"/>',up:'<path d="M12 20V8M6 14l6-6 6 6M5 4h14"/>',x:'<path d="M6 6l12 12M18 6L6 18"/>',check:'<path d="M5 12l5 5 9-10"/>',search:'<circle cx="11" cy="11" r="7"/><path d="M20 20l-4-4"/>',refresh:'<path d="M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7"/>',nas:'<rect x="4" y="3" width="16" height="18" rx="2"/><path d="M8 7h8M8 11h8M8 17h.01"/>',cloud:'<path d="M7 18a5 5 0 1 1 1-9.9A6 6 0 0 1 19 10a4 4 0 0 1-1 8z"/>',phone:'<rect x="7" y="2" width="10" height="20" rx="2"/><path d="M11 18h2"/>',pc:'<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>',globe:'<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>',warn:'<path d="M12 3l10 18H2zM12 10v5M12 18h.01"/>',edit:'<path d="M4 20h4L19 9l-4-4L4 16z"/>',keyboard:'<rect x="2" y="6" width="20" height="12" rx="2"/><path d="M6 10h.01M10 10h.01M14 10h.01M18 10h.01M7 14h10"/>',note:'<path d="M5 3h10l4 4v14H5z"/><path d="M15 3v4h4M8 12h8M8 16h6"/>',trash:'<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/>',play:'<path d="M7 4l13 8-13 8z"/>',pause:'<path d="M7 4h4v16H7zM13 4h4v16h-4z"/>',lock:'<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>', userplus:'<path d="M16 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/><circle cx="8.5" cy="7" r="4"/><path d="M20 8v6M17 11h6"/>',link:'<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>',eye:'<path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',eyeoff:'<path d="M3.5 12s3.5-5.5 8.5-5.5 8.5 5.5 8.5 5.5-3.5 5.5-8.5 5.5S3.5 12 3.5 12z"/><circle cx="12" cy="12" r="2.5"/><circle cx="12" cy="12" r="9.5" stroke-width="2"/><path d="M5.3 5.3l13.4 13.4" stroke-width="2"/>',back:'<path d="M15 6l-6 6 6 6"/>',more:'<circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/>',snow:'<path d="M12 2v20M4.9 7l14.2 10M4.9 17L19.1 7M9 4l3 3 3-3M9 20l3-3 3 3"/>',restart:'<path d="M4 12a8 8 0 1 0 2.3-5.7M4 4v5h5"/>',screenoff:'<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M3 3l18 18"/>',hub:'<circle cx="12" cy="12" r="3"/><circle cx="5" cy="5" r="2"/><circle cx="19" cy="5" r="2"/><circle cx="5" cy="19" r="2"/><circle cx="19" cy="19" r="2"/><path d="M7 7l3 3M17 7l-3 3M7 17l3-3M17 17l-3-3"/>',info:'<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5h.01"/>',pi:'<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 2v2M15 2v2M9 20v2M15 20v2M2 9h2M2 15h2M20 9h2M20 15h2"/>',chev:'<path d="M6 9l6 6 6-6"/>',chevup:'<path d="M6 15l6-6 6 6"/>',pie:'<path d="M12 3v9h9"/><path d="M21 12a9 9 0 1 1-9-9"/>',pin:'<path d="M9 4h6l-1 6 4 3v1H6v-1l4-3zM12 14v7"/>',popout:ATI.popout,full:ATI.full,exitfull:ATI.exitfull,copy:'<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3"/>',window:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18"/>',usb:'<path d="M12 21V5M10 7l2-3 2 3M12 17l-5-3v-3M12 14l5-3V8"/><circle cx="7" cy="10" r="1.5"/><rect x="15.5" y="5.5" width="3" height="3"/><circle cx="12" cy="19.5" r="1.5"/>',archive:'<rect x="3" y="4" width="18" height="4" rx="1"/><path d="M5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8M10 12h4"/>'};
const svg=(k,s)=>window.SKIN_ICONS&&SKIN_ICONS[k]?SKIN_ICONS[k].replace("<svg",`<svg width="${s||20}" height="${s||20}" aria-hidden="true"`):`<svg width="${s||20}" height="${s||20}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${IC[k]||""}</svg>`;

// ---------- permissions ----------
function can(perm,node){if(!S.me)return false;if(S.me.master)return true;const l=S.me.perms[perm];return !!l&&(l.includes("*")||l.includes(node||S.node))}
function canAny(perm){if(!S.me)return false;if(S.me.master)return true;return !!S.me.perms[perm]}
function hasCap(n,c){return n&&n.caps&&n.caps.includes(c)}

// profile pictures (0.7.0): the account's picture where it has one, else its first letter
function avatarInner(user,tag){const ch=(user||"?")[0].toUpperCase();return tag?`<img class="avimg" src="/api/avatar?user=${encodeURIComponent(user)}&v=${encodeURIComponent(tag)}" alt="" data-fallback="${esc(ch)}" onerror="this.replaceWith(document.createTextNode(this.dataset.fallback||'?'))">`:esc(ch)}
function avatarHTML(user,tag,size){return `<span class="av" style="${size?`width:${size}px;height:${size}px;font-size:${Math.round(size*.42)}px`:""}" aria-hidden="true">${avatarInner(user,tag)}</span>`}

// ---------- dialogs ----------
// 0.9.10: features that only exist through the ASUS router addon carry one badge: solid when an
// ASUS router addon is set up, dashed (with a note pointing at Addons) when none is.
// asusLinked() learns which (cached a minute); asusBadge() without an argument uses what it learnt.
const asusBadge=(on=S.asusOn!==false)=>`<span class="asusb${on?"":" off"}" title="${on?"Works through your ASUS router addon":"Needs an ASUS router, linked under Addons"}">${svg("router",13)}ASUS router</span>`;
const asusNote=(html,on)=>`<div class="asusn">${asusBadge(on)}<div>${html}</div></div>`;
async function asusLinked(){if(!S.conns2||!S.conns2.connectors||Date.now()-(S.conns2.t||0)>60000){try{S.conns2=await api("/api/connectors");S.conns2.t=Date.now()}catch(e){return S.asusOn}}
 return S.asusOn=(S.conns2.connectors||[]).some(c=>c.type==="asus")}
function fieldHTML(f){
 const v=f.value==null?"":f.value,k=esc(f.key),id="f_"+k,adv=f.adv?' data-adv="1"':"";if(f.adv&&!S.adv)return"";
 if(f.type==="check")return `<label class="chk"${adv}><input type="checkbox" name="${k}" ${v?"checked":""}><span>${esc(f.label)}</span></label>${f.help?`<p class="small muted">${esc(f.help)}</p>`:""}`;
 if(f.type==="html")return f.html;
 let inp;
 if(f.type==="select")inp=`<select id="${id}" name="${k}">${(f.options||[]).map(o=>{const ov=Array.isArray(o)?o[0]:o,ol=Array.isArray(o)?o[1]:o;return `<option value="${esc(ov)}" ${String(ov)===String(v)?"selected":""}>${esc(ol)}</option>`}).join("")}</select>`;
 else if(f.type==="textarea")inp=`<textarea id="${id}" name="${k}" ${f.mono?'class="mono"':""} placeholder="${esc(f.placeholder||"")}">${esc(v)}</textarea>`;
 else inp=`<input id="${id}" type="${esc(f.type||"text")}" name="${k}" value="${esc(v)}" placeholder="${esc(f.placeholder||"")}" ${f.required?"required":""} ${f.min!=null?`min="${esc(f.min)}"`:""} ${f.max!=null?`max="${esc(f.max)}"`:""} autocomplete="${esc(f.autocomplete||"off")}">`;
 if(f.browse)inp=`<span class="row nowrap" style="gap:6px">${inp}${browseBtn(f.browse)}</span>`;
 return `<label class="f"${adv} style="${f.wide?"flex-basis:100%":""}">${esc(f.label)}${inp}${f.help?`<span class="xs muted">${esc(f.help)}</span>`:""}</label>`}
// ---------- "Browse…" for every folder field (0.7.4) ----------
// cfg {abs:1,node}: any folder on that device, as a full path (shared folders, backups).
// cfg {base:"<id of the select>"} or {loc}: a folder inside a shared folder or storage; the part below it is filled in.
function browseBtn(cfg){return `<button type="button" class="btn sm" data-browse="${esc(JSON.stringify(cfg))}" title="Pick the folder">${svg("folder",14)} Browse…</button>`}
document.addEventListener("click",e=>{const b=e.target.closest&&e.target.closest("[data-browse]");if(!b)return;e.preventDefault();e.stopPropagation();
 const inp=b.parentElement.querySelector("input")||b.closest("label,form").querySelector("input");if(inp)folderPick(inp,JSON.parse(b.dataset.browse))},true);
// 0.9.8: NAS system folders (Synology @eaDir/@tmp/#recycle…, QNAP .@__thumb, Windows $RECYCLE.BIN)
// are hidden in every place that browses folders, unless the "Hide NAS system folders" box is cleared.
// One setting for all of them (kept in this browser), on by default.
const SYSDIRS=new Set(["#recycle","#snapshot",".@__thumb",".@__qini",".@upload_cache","$RECYCLE.BIN","System Volume Information","lost+found",".TemporaryItems",".AppleDouble",".Trashes",".fseventsd",".Spotlight-V100",".streams"]);
// after 1.0.5: "@…" folders are a NAS's own, so they are only hidden there, and the box only shows
// while a NAS (the device, or storage on the network) is what is being browsed
function locNas(loc){const p=(loc||"").split("/");if(p[0]==="s"){const s=((S.site||{}).storage||[]).find(x=>x.id===p[1]);return !s||s.type!=="cloud"}return p[0]==="n"&&!!isNas(nodeById(p[1]))}
function isSysDir(n,nas){return !!n&&((nas&&n[0]==="@")||SYSDIRS.has(n))}
function sysHide(){try{return localStorage.getItem("at_hide_sys")!=="0"}catch(e){return true}}
function sysSet(on){try{localStorage.setItem("at_hide_sys",on?"1":"0")}catch(e){}}
// a filter that keeps an entry (a name, or {name, dir|isDir}) unless it is a hidden system folder
function sysFilter(nas){return e=>{if(!sysHide())return true;if(typeof e==="string")return !isSysDir(e,nas);return !(e&&(e.dir||e.isDir)&&isSysDir(e.name,nas))}}
function sysChkHTML(id){return `<label class="chk xs" title="Hides @eaDir, @tmp, #recycle, #snapshot and other folders the NAS keeps for itself"><input type="checkbox" data-sysdirs ${id?`id="${id}"`:""} ${sysHide()?"checked":""}><span>Hide NAS system folders</span></label>`}
// wires every "Hide NAS system folders" box under root; redraw runs after a change
function sysChkWire(root,redraw){root.querySelectorAll("[data-sysdirs]").forEach(c=>c.onchange=()=>{sysSet(c.checked);document.querySelectorAll("[data-sysdirs]").forEach(o=>o.checked=c.checked);redraw&&redraw()})}
// asks for a new folder's name (a small dialog of its own, so the picker under it stays open)
function askFolderName(){return new Promise(res=>{const d=document.createElement("dialog");d.className="fpick";document.body.appendChild(d);
 d.innerHTML=`<div class="dh"><h3>New folder</h3></div><form class="db col" style="gap:8px"><label class="f">Folder name<input type="text" name="n" required maxlength="200" autocomplete="off"></label><p class="crit small hide" data-e></p></form><div class="df"><button class="btn" type="button" data-x>Cancel</button><button class="btn pri" type="button" data-ok>Create</button></div>`;
 const inp=d.querySelector("input"),done=v=>{d.close();d.remove();res(v)};
 const ok=()=>{const v=inp.value.trim();if(!v||/[\\/:*?"<>|]/.test(v)||v==="."||v===".."){const e=d.querySelector("[data-e]");e.textContent='Give a name without \\ / : * ? " < > |';e.classList.remove("hide");return}done(v)};
 d.querySelector("[data-x]").onclick=()=>done(null);d.querySelector("[data-ok]").onclick=ok;d.querySelector("form").onsubmit=e=>{e.preventDefault();ok()};
 d.addEventListener("cancel",e=>{e.preventDefault();done(null)});d.showModal();inp.focus()})}
async function folderPick(inp,cfg){const base=cfg.loc||(cfg.base?((document.getElementById(cfg.base)||{}).value||""):"");
 if(!cfg.abs&&!base){toast("Choose where it goes first");return}
 const d=document.createElement("dialog");d.className="fpick";document.body.appendChild(d);
 let cur=cfg.abs?(inp.value||"").trim():(inp.value||"").replace(/^[\\/]+|[\\/]+$/g,""),sep="/",tries=0,last=null;
 const close=()=>{d.close();d.remove();if(cfg.onClose)cfg.onClose()};
 const draw=()=>{const {dirs:all,roots,err}=last;const nas=cfg.abs?!!isNas(nodeById(cfg.node||(S.me||{}).node)):locNas(base),dirs=roots?all:all.filter(sysFilter(nas));const hid=all.length-dirs.length;
  const where=cfg.abs?(cur||"This device's drives"):((typeof locLabel==="function"?locLabel(base):base)+(cur?" › "+cur.split("/").join(" › "):""));
  d.innerHTML=`<div class="dh"><h3>${esc(cfg.title||"Choose a folder")}</h3><button class="btn icon ghost" data-x aria-label="Close">${svg("x")}</button></div>
   <div class="db">${cfg.intro?`<p class="small muted" style="margin-top:0">${esc(cfg.intro)}</p>`:""}<div class="row nowrap" style="gap:6px"><button class="btn sm ghost" data-up ${(!cur)?"disabled":""} title="Up">${svg("up",14)}</button><b class="small ell grow" title="${esc(where)}">${esc(where)}</b><button class="btn sm ghost" data-mk ${cfg.abs&&!cur?"disabled":""} title="New folder in here">${svg("folderplus",14)} New folder</button></div>
   ${err?`<p class="crit small">${esc(err)}</p>`:""}<div class="col fplist" style="gap:2px">${dirs.length?dirs.map(x=>`<button type="button" class="btn ghost" style="justify-content:flex-start" data-d="${esc(x)}">${svg(roots?"disk":"folder",16)}<span class="ell">${esc(x)}</span></button>`).join(""):'<p class="empty small">No folders in here.</p>'}</div>
   ${nas?`<div class="row" style="justify-content:space-between;margin-top:6px">${sysChkHTML()}${hid?`<span class="xs muted">${hid} system folder${hid===1?"":"s"} hidden</span>`:""}</div>`:""}</div>
   <div class="df">${cfg.noCancel?"":`<button class="btn" data-x>Cancel</button>`}<button class="btn pri" data-ok ${cfg.abs&&!cur?"disabled":""}>Use ${cur?"this folder":"the top"}</button></div>`;
  d.querySelectorAll("[data-x]").forEach(b=>b.onclick=close);
  sysChkWire(d,draw);
  d.querySelector("[data-up]").onclick=()=>{tries=0;cur=cfg.abs?last.parent:(cur.includes("/")?cur.slice(0,cur.lastIndexOf("/")):"");show()};
  d.querySelector("[data-mk]").onclick=async()=>{const n=await askFolderName();if(!n)return;
   try{if(cfg.abs)await api("/api/fs/dirs","POST",{path:cur,name:n},cfg.node);
    else await api("/api/fs/op","POST",{op:"mkdir",loc:cur?base.replace(/\/$/,"")+"/"+cur:base,name:n});
    cur=cfg.abs?(cur.endsWith(sep)?cur+n:cur+sep+n):(cur?cur+"/"+n:n);tries=0;show()}catch(e){toast(e.message,6000)}};
  d.querySelectorAll("[data-d]").forEach(b=>b.onclick=()=>{tries=0;const n=b.dataset.d;cur=cfg.abs?(roots?n:(cur.endsWith(sep)?cur+n:cur+sep+n)):(cur?cur+"/"+n:n);show()});
  d.querySelector("[data-ok]").onclick=()=>{inp.value=cur;inp.dispatchEvent(new Event("input",{bubbles:true}));inp.dispatchEvent(new Event("change",{bubbles:true}));close()}};
 const show=async()=>{let dirs=[],parent="",roots=false,err="";
  try{if(cfg.abs){const r=await api("/api/fs/dirs?path="+encodeURIComponent(cur),undefined,undefined,cfg.node);dirs=r.dirs;parent=r.parent||"";roots=!!r.roots;sep=r.sep||"/";cur=r.path}
   else{const r=await api("/api/fs/list?loc="+encodeURIComponent(cur?base.replace(/\/$/,"")+"/"+cur:base));dirs=(r.entries||[]).filter(x=>x.dir).map(x=>x.name);parent=cur.includes("/")?cur.slice(0,cur.lastIndexOf("/")):"";}}
  catch(e){if(tries++<3&&cur){cur=cfg.abs?(cur.replace(/[\\/][^\\/]*$/,"")||""):(cur.includes("/")?cur.slice(0,cur.lastIndexOf("/")):"");return show()}err=e.message}
  last={dirs,parent,roots,err};draw()};
 d.showModal();d.innerHTML='<div class="db"><p class="empty">Loading…</p></div>';d.addEventListener("cancel",e=>{e.preventDefault();if(!cfg.noCancel)close()});await show()}
function formValues(root){const o={};root.querySelectorAll("[name]").forEach(e=>{if(e.type==="radio"){if(e.checked)o[e.name]=e.value;return}o[e.name]=e.type==="checkbox"?e.checked:e.type==="number"?(e.value===""?0:+e.value):e.value});return o}
// dialog({title, body, fields, ok, okDanger, wide, onOk(values, dlg) -> close?})
function dialog(o){
 const d=$("#dlg");d.className=o.wide?"wide":o.big?"big":"";
 // abort listeners from any previous dialog on the singleton #dlg before replacing it
 if(d._ac){d._ac.abort();d._ac=null}
 d.onpaste=null;
 // a dialog opened over another one ends the first (it answers "cancelled"): before 0.6.9 the
 // first one's action waited for ever and left the busy ring spinning in the corner
 if(d._res){const r=d._res;d._res=null;r(null)}
 const ac=new AbortController();d._ac=ac;
 if(!d._origAdd){
  d._origAdd=d.addEventListener.bind(d);
  d.addEventListener=function(type,fn,opts){
   const sig=d._ac&&d._ac.signal;
   if(!sig)return d._origAdd(type,fn,opts);
   if(typeof opts==="boolean")opts={capture:opts,signal:sig};
   else if(opts&&typeof opts==="object")opts=opts.signal?opts:Object.assign({},opts,{signal:sig});
   else opts={signal:sig};
   return d._origAdd(type,fn,opts)};
 }
 d.innerHTML=`<div class="dh"><h3>${esc(o.title)}</h3><button class="btn icon ghost" data-close aria-label="Close">${svg("x")}</button></div>
 <form class="db" method="dialog" id="dform">${o.body||""}${o.fields?`<div class="row start">${o.fields.map(fieldHTML).join("")}</div>`:""}<p class="crit small hide" id="derr"></p></form>
 <div class="df">${o.extra||""}<button class="btn" data-close>${esc(o.cancel||"Cancel")}</button>${o.mid||""}${o.ok?`<button class="btn ${o.okDanger?"danger":"pri"}" id="dok">${esc(o.ok)}</button>`:""}</div>`;
 return new Promise(res=>{
  let done=false;const res1=res;res=v=>{if(done)return;done=true;if(d._res===res)d._res=null;res1(v)};d._res=res;
  const close=v=>{res(v);if(d.open)d.close()};
  d.querySelectorAll("[data-close]").forEach(b=>b.onclick=e=>{e.preventDefault();close(null)});
  const okb=d.querySelector("#dok");
  const go=async e=>{e&&e.preventDefault();const vals=formValues(d.querySelector("#dform"));if(!o.onOk){close(vals);return}
   okb.disabled=true;const bt=setTimeout(()=>okb.classList.add("busy"),180);try{const r=await o.onOk(vals,d);if(r!==false)close(r===undefined?vals:r)}catch(err){const x=d.querySelector("#derr");x.textContent=err.message;x.classList.remove("hide")}finally{clearTimeout(bt);okb.classList.remove("busy");okb.disabled=false}};
  if(okb&&o.hold){
   // power commands: the button acts only after it is held for three seconds
   // 0.9.2: timed with performance.now and checked when the timer fires, so a timer that fires
   // early (or a clock change) can never send before the full three seconds
   const HOLD=1000;let t=null,t0=0,raf=0;const base=okb.textContent;
   const stop=()=>{clearTimeout(t);cancelAnimationFrame(raf);t=null;okb.style.background="";};
   const tick=()=>{const f=Math.min(1,(performance.now()-t0)/HOLD);okb.style.background=`linear-gradient(90deg,var(--accent) ${f*100}%,transparent ${f*100}%)`;if(t)raf=requestAnimationFrame(tick)};
   const fire=()=>{const left=HOLD-(performance.now()-t0);if(left>15){t=setTimeout(fire,left);return}stop();go()};
   const start=()=>{if(t)return;t0=performance.now();t=setTimeout(fire,HOLD);tick()};
   okb.onpointerdown=e=>{e.preventDefault();start()};
   ["pointerup","pointerleave","pointercancel"].forEach(ev=>okb.addEventListener(ev,()=>{if(t){stop();okb.textContent="Keep holding for 1 second";setTimeout(()=>okb.textContent=base,1600)}},{signal:ac.signal}));
   okb.onclick=e=>e.preventDefault();
   okb.onkeydown=e=>{if(e.key===" "||e.key==="Enter"){e.preventDefault();start()}};
   okb.onkeyup=()=>{if(t){stop()}};
  }else if(okb)okb.onclick=go;
  d.querySelector("#dform").onsubmit=o.hold?(e=>e.preventDefault()):go;
  if(o.init)o.init(d,ac.signal);
  // 0.7.8: the close event of the dialog this one replaced arrives after this one is shown;
  // it must not cancel it (a confirmation opened from a menu answered "no" by itself, so
  // qBittorrent's Remove and Set category did nothing)
  d._origAdd("close",()=>{if(d._ac===ac&&!d.open){if(d._res===res)res(null);d._ac=null;ac.abort();d.onpaste=null;setTimeout(pwDrain,0)}},{signal:ac.signal});
  if(!d.open)d.showModal()})}
// 0.7.4: optional programs that are not bundled (their licences are not Apache 2.0): what each
// adds, and where to get it
const TOOLS={ffmpeg:{name:"ffmpeg",adds:"Video previews (thumbnails) in Files",lic:"LGPL/GPL",url:"https://ffmpeg.org/download.html",how:"Install it and make sure ffmpeg is on the PATH, or put ffmpeg(.exe) next to Action Tunnel. On Linux: sudo apt install ffmpeg"},
 tightvnc:{name:"TightVNC",adds:"Remote desktop through a VNC viewer",lic:"GPL",url:"https://www.tightvnc.com/download.php",how:"Run the installer on the PC and set a password; Action Tunnel finds it by itself"},
 pawnio:{name:"PawnIO",adds:"Temperatures, fan speeds and GPU data on Windows",lic:"GPL",url:"https://pawnio.eu",how:"Monitor › the PC › Install PawnIO, or run the installer from pawnio.eu on the PC"}};
function missingTool(k,on){const t=TOOLS[k];return `<div class="col" style="gap:4px;max-width:300px"><b class="small">${esc(t.name)} is not installed${on?" on "+esc(on):""}</b><span class="xs">${esc(t.adds)} needs it. ${esc(t.how)}.</span><span class="xs muted">Free, ${esc(t.lic)}; not bundled with Action Tunnel because of its licence.</span><a class="btn sm" href="${esc(safeUrl(t.url))}" target="_blank" rel="noopener noreferrer">${svg("link",14)}Get ${esc(t.name)}</a></div>`}
ACT.toolInfo=(a,b)=>dialog({title:TOOLS[a].name,cancel:"Close",body:missingTool(a,b&&b.dataset.on)});
// copyField shows a value with a Copy button (and selects it on click, so it can also be copied by hand)
// Rename: the name and the extension have a box each, so selecting all of the name leaves the
// extension alone. Folders and names without an extension have the one box. Answers the new name.
async function renameDialog(name,isDir){
 const m=isDir?null:/^(.+?)\.(tar\.(?:gz|bz2|xz|zst)|[^.\s]{1,16})$/i.exec(name),base=m?m[1]:name;let out=null;
 await dialog({title:"Rename",ok:"Rename",body:`<div class="row nowrap start rnrow"><label class="f">New name<input name="name" value="${esc(base)}" autocomplete="off" spellcheck="false"></label>${m?`<span class="rndot">.</span><label class="f rnext">Extension<input name="ext" value="${esc(m[2])}" autocomplete="off" spellcheck="false"></label>`:""}</div>`,
  // (a form with two boxes does not send itself on Enter)
  init:d=>{const i=d.querySelector('[name="name"]');setTimeout(()=>{i.focus();i.select()});d.querySelectorAll(".rnrow input").forEach(x=>x.onkeydown=e=>{if(e.key==="Enter"){e.preventDefault();d.querySelector("#dok").click()}})},
  onOk:v=>{const n=v.name,x=(v.ext||"").trim().replace(/^\.+/,"");if(!n.trim())throw new Error("Type a name");out=x?n+"."+x:n}});
 return out===name?null:out}
// Watch Together for a video in a shared folder, from a right-click menu
const canWatch=(loc,name)=>loc.startsWith("n/")&&fkind(name)==="video"&&canAny("files.read")&&canAny("watch.use");
// the media players' volume and mute, remembered on this device
function volLoad(){try{const s=JSON.parse(localStorage.getItem("at_vol"));if(s&&s.v>=0&&s.v<=100)return{v:+s.v,m:!!s.m}}catch(e){}return{v:100,m:false}}
function volSave(v,m){try{localStorage.setItem("at_vol",JSON.stringify({v:Math.round(v),m:!!m}))}catch(e){}}
function copyField(label,shown,value){return `<div class="copyf"><span class="xs muted">${esc(label)}</span><span class="mono sel" tabindex="0">${esc(shown)}</span><button class="btn sm" type="button" data-act="copy" data-arg="${esc(value)}">Copy</button></div>`}
async function copyText(t){try{await clipWrite(t);toast("Copied")}catch(e){const a=document.createElement("textarea");a.value=t;document.body.appendChild(a);a.select();try{document.execCommand("copy");toast("Copied")}catch(_){toast("Select the text and press Ctrl+C")}a.remove()}}
ACT.copy=a=>copyText(a);
// 0.7.4: the enlarged code is a modal <dialog> of its own, so it sits on the browser's top
// layer, above any open dialog, window or bar, and nothing can cover it
ACT.qrZoom=a=>{const o=document.createElement("dialog");o.className="qrzoom";o.innerHTML=`<img src="${esc(safeUrl(a))}" alt="QR code, enlarged"><p>Tap anywhere or press Esc to close</p>`;
 o.onclick=()=>o.close();o.onclose=()=>o.remove();document.body.appendChild(o);o.showModal()};
document.addEventListener("click",e=>{const s=e.target.closest(".sel");if(s){const r=document.createRange();r.selectNodeContents(s);const g=getSelection();g.removeAllRanges();g.addRange(r)}});
async function confirmDo(text,ok,danger,big){return !!(await dialog({big,title:"Confirm",body:`<p>${text}</p>`,ok:ok||"Continue",okDanger:danger}))}

// ---------- charts ----------
// 0.7.1: graphs with a soft gradient under the line (each graph has its own gradient id)
let _gid=0;
// 0.7.6: the GPU's sensors. LibreHardwareMonitor names the hardware after the card
// ("NVIDIA GeForce RTX 3080", "AMD Radeon RX 6800"), not "GPU", so the Home tile showed "–".
const GPU_HW=/gpu|nvidia|geforce|quadro|rtx|radeon|amd.*graphics|intel.*(arc|graphics|iris|uhd)/i;
function gpuSensors(m){return ((m&&m.sensors)||[]).filter(s=>GPU_HW.test(s.hw)||/^gpu\b/i.test(s.name))}
function gpuLoad(m){const l=gpuSensors(m).filter(s=>s.kind==="load");const g=l.find(s=>/^gpu core$/i.test(s.name))||l.find(s=>/d3d 3d|3d|core/i.test(s.name))||l[0];return g?g.value:null}
function gpuTemp(m){const l=gpuSensors(m).filter(s=>s.kind==="temp"&&s.value>0&&s.value<150);const g=l.find(s=>/^gpu core$/i.test(s.name))||l.find(s=>/core/i.test(s.name))||l[0];return g?g.value:null}
function sparkSVG(vals,max,cls,color){vals=vals||[];if(!vals.length)return`<svg class="${cls||"spark"}"></svg>`;max=max||Math.max(1,...vals);const c=color||"var(--accent)",id="sg"+(++_gid);
 const w=300,h=60,pts=vals.map((v,i)=>`${(i/Math.max(vals.length-1,1)*w).toFixed(1)},${(h-2-(Math.min(v,max)/max)*(h-4)).toFixed(1)}`).join(" ");
 return `<svg class="${cls||"spark"}" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" role="img" aria-label="trend"><defs><linearGradient id="${id}" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${c}" stop-opacity=".38"/><stop offset="1" stop-color="${c}" stop-opacity="0"/></linearGradient></defs><polyline points="0,${h} ${pts} ${w},${h}" fill="url(#${id})" stroke="none"/><polyline points="${pts}" fill="none" stroke="${c}" stroke-width="2" stroke-linejoin="round" vector-effect="non-scaling-stroke"/></svg>`}
// a ring gauge: the value as a gradient arc with a soft glow, the number in the middle
const RINGC={cpu:["#34d399","#22d3ee"],mem:["#a78bfa","#60a5fa"],fan:["#22d3ee","#38bdf8"],temp:["#fbbf24","#f87171"],gpu:["#f472b6","#a78bfa"],disk:["#60a5fa","#34d399"]};
function ringSVG(p,big,sub,kind,label){p=Math.max(0,Math.min(100,+p||0));const id="rg"+(++_gid),c=RINGC[kind]||["var(--accent)","var(--accent)"],r=40,C=2*Math.PI*r,hot=p>90?"crit":"";
 return `<svg class="ring" viewBox="0 0 100 100" role="img" aria-label="${esc(label||"")} ${Math.round(p)}%"><defs><linearGradient id="${id}" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="${c[0]}"/><stop offset="1" stop-color="${c[1]}"/></linearGradient><filter id="${id}f" x="-30%" y="-30%" width="160%" height="160%"><feGaussianBlur stdDeviation="2.2"/></filter></defs>
  <circle cx="50" cy="50" r="${r}" fill="none" stroke="var(--line)" stroke-width="7" opacity=".7"/>
  <circle cx="50" cy="50" r="${r}" fill="none" stroke="url(#${id})" stroke-width="7" stroke-linecap="round" stroke-dasharray="${(p/100*C).toFixed(1)} ${C.toFixed(1)}" transform="rotate(-90 50 50)" filter="url(#${id}f)" opacity=".55"/>
  <circle cx="50" cy="50" r="${r}" fill="none" stroke="url(#${id})" stroke-width="7" stroke-linecap="round" stroke-dasharray="${(p/100*C).toFixed(1)} ${C.toFixed(1)}" transform="rotate(-90 50 50)"/>
  ${label?`<text x="50" y="34" text-anchor="middle" class="rlbl">${esc(label)}</text>`:""}<text x="50" y="${label?57:55}" text-anchor="middle" class="rbig ${hot}">${esc(big)}</text>${sub?`<text x="50" y="${label?70:68}" text-anchor="middle" class="rsub">${esc(sub)}</text>`:""}</svg>`}
// a fan that turns faster as its speed rises
function fanRate(rpm){return rpm>0?Math.max(1/3,Math.min(4,rpm/1800)):0}
function fanSync(svgEl,rpm){if(!svgEl||!svgEl.getAnimations)return;const r=fanRate(rpm);const go=()=>{const a=svgEl.getAnimations().find(x=>x.animationName==="fanspin");if(a){if(Math.abs(a.playbackRate-r)>0.01)a.updatePlaybackRate(r);return true}return false};if(!go())requestAnimationFrame(go)}
function fanSVG(rpm,size,steady){const s=steady?1:(rpm>0?Math.max(.25,Math.min(3,1800/rpm)):0);return `<svg class="fanspin" width="${size||40}" height="${size||40}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" style="${s?`animation-duration:${s.toFixed(2)}s`:"animation:none"}"><circle cx="12" cy="12" r="2"/><path d="M12 10c0-4 1-7 4-7s2 4-2 7M14 12c4 0 7 1 7 4s-4 2-7-2M12 14c0 4-1 7-4 7s-2-4 2-7M10 12c-4 0-7-1-7-4s4-2 7 2"/></svg>`}
function lineChart(points,key,fmt,max){
 if(!points||points.length<2)return '<p class="muted small">Not enough history yet.</p>';
 const vals=points.map(p=>p[key]||0),mx=max||Math.max(1,...vals)*1.1,w=600,h=160,t0=points[0].t,t1=points[points.length-1].t;
 const xs=p=>((p.t-t0)/Math.max(1,t1-t0)*w).toFixed(1),ys=v=>(h-4-(v/mx)*(h-12)).toFixed(1);
 const pts=points.map(p=>xs(p)+","+ys(p[key]||0)).join(" ");const avg=vals.reduce((a,b)=>a+b,0)/vals.length,peak=Math.max(...vals);
 return `<svg class="chart" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" role="img" aria-label="${esc(key)} history"><line x1="0" x2="${w}" y1="${ys(mx/2)}" y2="${ys(mx/2)}" stroke="var(--line)" stroke-dasharray="4 4" vector-effect="non-scaling-stroke"/><polyline points="0,${h} ${pts} ${w},${h}" fill="var(--accent)" fill-opacity=".1"/><polyline points="${pts}" fill="none" stroke="var(--accent)" stroke-width="2" vector-effect="non-scaling-stroke"/></svg>
 <div class="row between small muted lcx"><span>${when(t0)}</span><span>average ${fmt(avg)} · peak ${fmt(peak)}</span><span>${when(t1)}</span></div>`}
const barHTML=(v,max,warnAt)=>{const p=Math.max(0,Math.min(100,100*v/(max||100)));const w=warnAt||90;return `<div class="bar ${w<=100&&p>w?"crit":w<=100&&p>w-10?"hot":""}"><i style="width:${p}%"></i></div>`};

// ---------- auth screens ----------
// 0.9.3: a phone locks, or the page goes to the background: the browser pauses its timers
// and may close its connections, and on Android it may reload the page later. Coming back,
// the device list and alerts are brought up to date at once, the polls start again, and voice
// that dropped meanwhile reconnects, while the page keeps its place.
let resumeAt=0,hiddenAt=0;
function pageResumed(){if(!S.me||Date.now()-resumeAt<2000)return;resumeAt=Date.now();hiddenAt=0;
 bgStart();
 refreshSite();pollNotes();pollActivity();
 // the page itself stays as it was (scroll, selection, what was typed); its own timers pick up again
 if(typeof mbResume==="function")mbResume()}
document.addEventListener("visibilitychange",()=>{if(document.visibilityState==="visible")pageResumed();else hiddenAt=Date.now()});
window.addEventListener("pageshow",e=>{if(e.persisted)pageResumed()});
window.addEventListener("online",pageResumed);
window.addEventListener("focus",pageResumed);
document.addEventListener("resume",pageResumed);
function stopBg(){(Array.isArray(S.bg)?S.bg:S.bg?[S.bg]:[]).forEach(clearInterval);S.bg=null;eventsStop()}
// The device tells an open page what changed (GET /api/events), and the page asks for that
// part. The timers remain for an older or unreachable device, and as a rare safety net.
function bgStart(tunnels){stopBg();const at={};
 // while events arrive, a timer acts only this often; a running transfer's progress is still followed
 const slow=(k,f,ms)=>()=>{if(!S.live||Date.now()-(at[k]||(at[k]=Date.now()))>=ms){at[k]=Date.now();f()}};
 const act=slow("act",pollActivity,60000);
 S.bg=[setInterval(slow("site",refreshSite,60000),15000),setInterval(slow("notes",pollNotes,120000),30000),
  setInterval(()=>{if(S.activity&&S.activity.active&&S.activity.active.length)pollActivity();else act()},8000)];
 if(tunnels)S.bg.push(setInterval(slow("tun",tunnels,60000),15000));
 eventsStart()}
const EVENT_DO={site:()=>refreshSite(),notes:()=>pollNotes(),activity:()=>pollActivity(),tunnels:()=>pollTunnels(),prompts:()=>ppPoll(),usb:()=>{if(typeof usbHubLoad==="function")usbHubLoad()}};
function eventsStop(){const e=S.events;S.events=null;S.live=false;if(e){e.stop=true;e.ctl&&e.ctl.abort()}}
async function eventsStart(){if(S.events||!S.me)return;const me=S.events={stop:false};
 while(!me.stop){me.ctl=new AbortController();let heard=Date.now();
  // a connection that has gone silent (the device sends something every minute) is dropped
  const watch=setInterval(()=>{if(Date.now()-heard>90000)me.ctl.abort()},15000);let gone=false;
  try{const r=await fetch("/api/events",{headers:{"X-AT":"1"},credentials:"same-origin",signal:me.ctl.signal});
   if(r.ok&&r.body&&(r.headers.get("content-type")||"").includes("event-stream")){const rd=r.body.getReader(),dec=new TextDecoder();let buf="";
    for(;;){const{done,value}=await rd.read();if(done||me.stop)break;heard=Date.now();buf+=dec.decode(value,{stream:true});
     let i;while((i=buf.indexOf("\n\n"))>=0){const m=buf.slice(0,i);buf=buf.slice(i+2);if(!m.startsWith("data:"))continue;
      S.live=true;try{JSON.parse(m.slice(5)).changed.forEach(t=>EVENT_DO[t]&&EVENT_DO[t]())}catch(e){}}}}
   else gone=r.status===404}catch(e){}
  clearInterval(watch);S.live=false;if(gone||me.stop)break;
  await new Promise(f=>setTimeout(f,5000))}}
let booting=null;
function bootError(msg){if(WV&&POP)WV.postMessage("splash:end");stopBg();const app=$("#app");if(app!==NOWHERE)app.classList.add("hide");
 const a=$("#auth");
 if(a!==NOWHERE){a.classList.remove("hide");a.innerHTML=`<div class="card" style="max-width:420px"><div class="row">${MARK}<div><h2>Could not start</h2><p class="small crit">${esc(msg||"Something went wrong while loading.")}</p></div></div><div class="row"><button class="btn pri" type="button" id="bootreload">Reload</button></div></div>`;const b=a.querySelector("#bootreload");if(b)b.onclick=()=>location.reload();return}
 document.body.innerHTML=`<div style="padding:24px;max-width:420px"><p>${esc(msg||"Cannot reach this device.")}</p><button class="btn pri" type="button" onclick="location.reload()">Reload</button></div>`}
async function boot(){if(booting)return booting;booting=boot1().catch(e=>{console.error(e);bootError(e&&e.message||"Startup failed.")}).finally(()=>booting=null);return booting}
async function boot1(again){
 S.timers.forEach(clearInterval);S.timers=[];
 // 0.8.9: the front door sent a signed-out visitor of a home web page here (/?next=/dsm/): back there after signing in
 try{const nx=new URLSearchParams(location.search).get("next");if(nx!==null){if(/^\/[a-z0-9][a-z0-9_-]*\/[^\\\s]*$/.test(nx))sessionStorage.setItem("atNext",nx);history.replaceState(null,"",location.pathname+location.hash)}}catch(_){}
 // 0.7.2: a link from Deployment › Deploy On that signs in: once, then the package downloads
 const inv=/^#\/invite\/([0-9a-f]{48})(?:\?dl=(.*))?$/.exec(location.hash);
 if(inv){history.replaceState(null,"",location.pathname+"#/");let msg="";
  try{const r=await api("/api/login/invite","POST",{token:inv[1]});msg=`Signed in as ${r.user}.`}catch(e){msg=e.message}
  if(inv[2]){try{const dl=decodeURIComponent(inv[2]);if(dl.startsWith("/api/deploy/dl?")){const l=document.createElement("a");l.href=dl;l.download="";document.body.appendChild(l);l.click();l.remove();msg+=" The download has started."}}catch(_){}}
  setTimeout(()=>toast(msg,9000),1500)}
 // 0.8.4: Master Recovery with the recovery key (signed in or not)
 if(/^#\/recover\/?$/.test(location.hash)){try{S.status=await fetch("/api/status").then(r=>r.json())}catch(_){S.status={}}
  stopBg();$("#app").classList.add("hide");const a=$("#auth");a.classList.remove("hide");return recoverScreen(a)}
 // 0.7.4: a sign-in QR code opened as a link
 const sq=/^#\/qrlogin\/(sq-[0-9a-f]+\.[0-9a-f]+)$/.exec(location.hash);
 if(sq){history.replaceState(null,"",location.pathname+"#/");let msg="";try{const r=await api("/api/login/qr","POST",{code:sq[1]});msg="Signed in as "+r.user+"."+(r.until?" You will be signed out at "+new Date(r.until*1000).toLocaleString()+".":"")}catch(e){msg=e.message}setTimeout(()=>toast(msg,9000),1500)}
 let st;try{st=await fetch("/api/status").then(r=>r.json())}catch(e){bootError("Cannot reach this device.");return}
 S.status=st;
 if(window.skinBoot&&!SKIN.booted){SKIN.booted=true;skinBoot().catch(e=>console.error(e))} // skins: applies the chosen skin, or reverts it
 if(st.loggedIn){try{const nx=sessionStorage.getItem("atNext");if(nx){sessionStorage.removeItem("atNext");location.href=nx;return}}catch(_){}
  // 0.9.2: kept aside until both answered, so a sign-out that lands in between can't leave S.me empty
  let me,site;try{me=await api("/api/me");site=await api("/api/site")}catch(e){if(!S.me&&!again)return boot1(true);bootError(e&&e.message||"Could not load your session.");return}
  if(!me||!site)return bootError("Could not load your session.");
  S.me=me;S.site=site;
  if(S.me.theme&&S.me.theme.pal&&S.me.theme.sync!==false&&!(POP&&POP.cfg.pal)){theme=Object.assign(theme,S.me.theme);applyTheme()}
  try{S.prefs=Object.assign({units:"bits",units_temp:"C",hidden:{}},S.me.layout||{})}catch(e){}
  if(!S.node||!S.site.nodes.some(n=>n.id===S.node))S.node=S.me.node;
  // the portable tool: only the computers and their screens (a screen window is a pop-out)
  if(PORTABLE&&!POP){$("#app").classList.add("hide");$("#auth").classList.remove("hide");portableHome($("#auth"));return}
  $("#auth").classList.add("hide");$("#app").classList.remove("hide");shell();route();
  if(PORTABLE)return;
  bgStart(pollTunnels);pollNotes();pollActivity();pollTunnels();return}
 // signed out: the background polls stop, so their 401 answers no longer redraw the sign-in
 // screen every few seconds (which cleared what was being typed, 0.6.2)
 stopBg();
 $("#app").classList.add("hide");const a=$("#auth");a.classList.remove("hide");
 if(st.setup)return setupScreen(a,st);
 if(st.lockdown)return lockdownScreen(a,st);
 if(PORTABLE)return portableLogin(a,st);
 loginScreen(a,st)}
function loginScreen(a,st,msg){if(WV&&POP)WV.postMessage("splash:end");
 a.innerHTML=`<form class="card" id="flogin"><div class="row">${MARK}<div><h2>Sign in</h2><p class="muted small">${esc(st.site||"")} · ${esc(st.name)}</p></div></div>
 ${msg?`<div class="banner">${esc(msg)}</div>`:""}
 <label class="f">User name<input type="text" name="user" autocomplete="username" required></label>
 <label class="f">Password<input type="password" name="password" autocomplete="current-password" required></label>
 <label class="f hide" id="totpf">Two-factor code<input type="text" name="totp" inputmode="numeric" autocomplete="one-time-code" maxlength="6"></label>
 <label class="chk small" title="Stays signed in for 30 days after you last use it, and through updates. Turn off on a shared computer: closing the browser then signs out."><input type="checkbox" name="stay" id="stayin" checked>Stay signed in</label>
 <button class="btn pri">Sign in</button><button class="btn" type="button" data-act="qrLogin">${svg("qr",16)}Sign in (QR code)</button><p class="crit small" id="aerr"></p>
 <p class="small muted">No account? Ask an administrator for an invite or a sign-in QR code.<br>Forgot your password? <a href="#" data-act="pwreset">Ask for a new one</a>.<br>Lost a device, or the master password? <a href="#/recover">Use the recovery card</a>.<br>A device was just stolen? <a href="#" data-act="lockNow">Lock the cluster down</a> first.</p></form><div id="pubpk"></div>`;
 pubPackages();
 a.querySelector("form").onsubmit=async e=>{e.preventDefault();const d=formValues(e.target);
  try{await api("/api/login","POST",d);boot()}catch(err){if(err.data&&err.data.totp){$("#totpf").classList.remove("hide");$("#totpf input").focus()}$("#aerr").textContent=err.message}}}
// 0.7.4: a sign-in QR code made by an administrator: camera, picture or pasted screenshot
ACT.qrLogin=async()=>{const t=await scanQR("Sign in (QR code)","Show the sign-in code you were given to the camera, or open a picture of it.",t=>qrKind(t)==="signin"?"":qrWrong(t,"signin"));if(!t)return;
 const st=document.getElementById("stayin");
 try{const r=await api("/api/login/qr","POST",{code:t,stay:st?st.checked:true});toast("Signed in as "+r.user+(r.until?". You will be signed out at "+new Date(r.until*1000).toLocaleString()+".":""),r.until?9000:undefined);boot()}catch(e){const x=$("#aerr");if(x!==NOWHERE)x.textContent=e.message;else toast(e.message,7000)}};
// 0.7.1: Action Tunnel for this device, without signing in (home network only)
async function pubPackages(){const el=document.getElementById("pubpk");if(!el)return;let r;try{r=await fetch("/api/public/packages").then(x=>x.ok?x.json():null)}catch(e){return}
 if(!r||!r.packages||!r.packages.length||!el.isConnected)return;const ua=navigator.userAgent,mine=/Android/i.test(ua)?"android":/Windows/i.test(ua)?"windows":/aarch64|arm64/i.test(ua)&&/Linux/i.test(ua)?"raspberry-pi-arm64":/Linux/i.test(ua)?"linux-x64":"";
 const l=r.packages.slice().sort((a,b)=>(b.platform===mine)-(a.platform===mine));
 // 0.7.3: a separate box under the sign-in card, rolled up by default except on Android
 // (where the app itself is what the visitor came for). Each button wraps its text, so long
 // names such as the Windows installer no longer run into the file size.
 el.innerHTML=`<details class="card fold pubpk"${mine==="android"?" open":""}><summary><span class="ico">${svg("download",16)}</span><span class="grow"><b>Deployable Packages</b><span class="xs muted" style="display:block">Action Tunnel ${esc(r.version||"")} · no account needed</span></span>${svg("chev",16).replace("<svg",'<svg class="chev"')}</summary>
  <div class="col" style="gap:6px;margin-top:10px">${l.map(p=>`<a class="btn pk ${p.platform===mine?"pri":""}" href="${esc(safeUrl(p.url))}" download>${svg("download",16)}<span class="pkt"><span>${esc(p.label)}${p.platform===mine?" · this device":""}</span><span class="xs ${p.platform===mine?"":"muted"}">${esc(p.name)} · ${bytes(p.size)}</span></span></a>`).join("")}</div></details>`}
// 0.8.3: forgot the password: choose a new one; the master or a user manager approves it
function resetScreen(a,st){
 a.innerHTML=`<form class="card" id="freset"><div class="row">${MARK}<h2>Forgot your password?</h2></div>
 <p class="muted small">Choose a new password here. It takes effect once the master of ${esc(st.site||"this cluster")} (or a user manager) approves the request, so tell them you asked. Until then your old password still works.</p>
 <label class="f">User name<input type="text" name="user" required autocomplete="username"></label>
 <label class="f">New password (10 characters or more)<input type="password" name="password" minlength="10" required autocomplete="new-password"></label>
 <label class="f">New password again<input type="password" name="again" minlength="10" required autocomplete="new-password"></label>
 <label class="f">Note for the master (optional)<input type="text" name="note" maxlength="200" placeholder="How they can tell it is you"></label>
 <button class="btn pri">Send request</button><p class="crit small" id="aerr"></p><a href="#" data-act="tologin" class="small">Back to sign in</a></form>`;
 a.querySelector("form").onsubmit=async e=>{e.preventDefault();const v=formValues(e.target);if(v.password!==v.again){$("#aerr").textContent="The passwords do not match.";return}
  try{const r=await api("/api/account/reset","POST",{user:v.user,password:v.password,note:v.note});loginScreen(a,st,r.message)}catch(err){$("#aerr").textContent=err.message}}}
// ---------- 0.8.4: the recovery card and Master Recovery ----------
// recCardHTML: the card as shown and printed: the 12 words in order, and the QR code
function recCardHTML(p,title){const w=p.words||String(p.phrase||"").split(" ");
 return `<div class="reccard" style="border:2px solid var(--line);border-radius:12px;padding:14px;display:flex;gap:16px;flex-wrap:wrap;align-items:center;background:var(--bg)">
  <div class="col grow" style="gap:8px;min-width:240px"><b>${esc(title||"Action Tunnel recovery key")}</b><span class="xs muted">${esc(p.site||"")}</span>
   <ol class="mono reclist">${w.map(x=>`<li>${esc(x)}</li>`).join("")}</ol></div>
  ${p.qr?`<img src="${esc(safeUrl(p.qr))}" alt="QR code of the recovery key" width="150" height="150" style="image-rendering:pixelated;background:#fff;border-radius:8px;padding:4px">`:""}</div>`}
// printRecCard prints the card on its own page (works in browsers and the Windows app)
let _recPrintCleanup=null;
function clearRecPrint(){if(_recPrintCleanup){const fn=_recPrintCleanup;_recPrintCleanup=null;fn()}}
function printRecCard(p){clearRecPrint();const f=document.createElement("iframe");f.style.cssText="position:fixed;width:0;height:0;border:0;right:0;bottom:0";document.body.appendChild(f);
 const w=p.words||String(p.phrase||"").split(" "),d=new Date().toLocaleDateString();
 f.contentDocument.write(`<!doctype html><html><head><title>Action Tunnel recovery card</title><style>body{font:14px system-ui,sans-serif;margin:32px;color:#000}.c{border:2px solid #000;border-radius:14px;padding:22px;max-width:640px}
  h1{font-size:20px;margin:0 0 4px}ol{display:grid;grid-template-columns:repeat(3,auto);justify-content:start;column-gap:44px;font:16px/1.9 ui-monospace,Consolas,monospace;padding-left:28px}img{width:180px;height:180px;image-rendering:pixelated;float:right;margin:0 0 8px 16px}p{font-size:12px;margin:6px 0}</style></head>
  <body><div class="c"><img src="${esc(safeUrl(p.qr))}"><h1>Action Tunnel recovery card</h1><p><b>${esc(p.site||"")}</b> · made ${esc(d)}</p><ol>${w.map(x=>`<li>${esc(x)}</li>`).join("")}</ol>
  <p><b>Keep this card somewhere safe, away from your devices.</b> With it you can take the cluster back after a phone or computer is lost or stolen, or the master password is forgotten: open any Action Tunnel device's address followed by <b>/#/recover</b>.</p>
  <p>Anyone who has this card can take over the cluster. Each card works once: a recovery gives you a new one.</p></div></body></html>`);
 f.contentDocument.close();
 let tid=0;const clean=()=>{clearTimeout(tid);if(_recPrintCleanup===clean)_recPrintCleanup=null;try{if(f.contentDocument&&f.contentDocument.body)f.contentDocument.body.innerHTML=""}catch(_){}f.remove()};
 _recPrintCleanup=clean;
 setTimeout(()=>{try{f.contentWindow.addEventListener("afterprint",clean,{once:true});f.contentWindow.focus();f.contentWindow.print()}catch(e){toast("Printing is not available here. Write the words down instead.",7000)}tid=setTimeout(clean,60000)},300)}
// recWordsHTML / recWordsWire: the card's 12 words typed into 12 boxes, one word each, numbered
// left to right, top to bottom like the printed card. Tab, Space moves on; a pasted card fills them all.
const recWordsHTML=()=>`<div class="recwords" role="group" aria-label="The 12 words on your recovery card">${Array.from({length:12},(_,i)=>`<label><span>${i+1}</span><input type="text" aria-label="Word ${i+1}" autocomplete="off" autocorrect="off" autocapitalize="none" spellcheck="false" enterkeyhint="${i<11?"next":"go"}" required></label>`).join("")}</div>`;
function recWordsWire(box){const f=[...box.querySelectorAll("input")];
 const words=t=>String(t).replace(/^\s*ATRK1\|[^|]*\|/i,"").split(/[^a-zA-Z]+/).filter(Boolean);
 // spread puts several words into box i onward (a whole card always starts at the first)
 const spread=(i,w)=>{if(w.length>=12)i=0;w=w.slice(0,12-i);w.forEach((x,k)=>f[i+k].value=x);f[Math.min(11,i+w.length)].focus()};
 f.forEach((el,i)=>{
  el.onpaste=e=>{const w=words(e.clipboardData.getData("text"));if(w.length>1){e.preventDefault();spread(i,w)}};
  // phone keyboards often send no key for Space, so the typed text is what is checked
  el.oninput=e=>{if(e.isComposing||!/[\s,]/.test(el.value))return;const w=words(el.value);if(w.length>1)spread(i,w);else{el.value=w[0]||"";if(w.length&&i<11)f[i+1].focus()}};
  el.onkeydown=e=>{if(e.key==="Backspace"&&!el.value&&i){e.preventDefault();f[i-1].focus()}
   else if(e.key==="Enter"&&i<11&&el.value.trim()){e.preventDefault();f[i+1].focus()}}});
 // value is the whole phrase, or "" while a box is still empty
 return{value:()=>f.every(el=>el.value.trim())?f.map(el=>el.value.trim()).join(" "):"",focus:()=>f[0].focus()}}
// rapi: the recovery page's calls; a wrong key must not look like a signed-out session
async function rapi(path,body){const r=await fetch(path,{method:"POST",headers:{"X-AT":"1","Content-Type":"application/json"},body:JSON.stringify(body),credentials:"same-origin"});let j={};try{j=await r.json()}catch(_){}
 if(!r.ok){const e=new Error(j.error||("Request failed ("+r.status+")"));e.data=j;throw e}return j}
// 0.8.5: the wizard: 1 prove it is you (card, or the local break-glass), 2 what to revoke,
// 3 the master account, 4 the new card, then the pairing codes
function recoverScreen(a){const st=S.status||{};let phrase="",info=null,req=null;
 const back=`<a href="#/" class="small" data-act="recback">Back to sign in</a>`;
 const steps=n=>`<div class="row xs muted" style="gap:10px;flex-wrap:wrap">${["Your card","What to revoke","Master account","New card"].map((t,i)=>`<span class="${i+1===n?"":"muted"}" style="${i+1===n?"font-weight:600;color:var(--fg)":""}">${i+1}. ${t}</span>`).join("")}</div>`;
 const lockBanner=()=>st.lockdown?`<div class="banner warn small">${svg("lock",16)}<span class="grow">The cluster is in Lockdown since ${esc(ago(st.lockdown.at))}. A recovery ends it.</span></div>`:"";
 const pendBanner=()=>(st.cardRequests||[]).map(p=>`<div class="banner warn small">${svg("warn",16)}<span class="grow">A new recovery card was requested on ${esc(p.node)} ${esc(ago(p.time))}. It replaces the current card on ${esc(new Date(p.effective*1000).toLocaleString())}. Not you? Type the current card's words above and <a href="#" data-cancel="${esc(p.id)}">cancel it</a>.</span></div>`).join("");
 const step1=()=>{a.innerHTML=`<form class="card" id="frec1" style="max-width:640px"><div class="row">${MARK}<div><h2>Master Recovery</h2><p class="muted small">${esc(st.site||"")} · ${esc(st.name||"")}</p></div></div>
  ${steps(1)}${lockBanner()}
  <p class="small">Lost a phone or computer, or forgot the master password? With the recovery card you can sign everyone out, revoke the lost devices for good, and give the master account a new key. The devices you keep stay in the cluster.</p>
  <p class="small muted" style="margin-bottom:-6px">The 12 words on your recovery card</p>
  ${recWordsHTML()}
  <div class="row" style="gap:8px"><button class="btn pri">Continue</button><button class="btn" type="button" id="recscan">${svg("qr",16)}Scan the card</button></div><p class="crit small" id="aerr"></p>
  ${pendBanner()}
  <p class="xs muted">Run this on a device you keep (your NAS or home PC), from your home network or the VPN. <a href="#" id="reclost">Lost the recovery card too?</a></p>${back}</form>`;
  const go=async t=>{$("#aerr").textContent="";const b=a.querySelector("button.pri");b.disabled=true;b.textContent="Checking…";
   try{info=await rapi("/api/recovery/check",{phrase:t});phrase=t;step2()}catch(e){$("#aerr").textContent=e.message}finally{if(b.isConnected){b.disabled=false;b.textContent="Continue"}}};
  const rw=recWordsWire(a.querySelector(".recwords"));rw.focus();
  a.querySelector("form").onsubmit=e=>{e.preventDefault();go(rw.value())};
  $("#recscan").onclick=async()=>{const t=await scanQR("Scan the recovery card","Hold the QR code of your recovery card in front of the camera, or open a photo of it.",t=>qrKind(t)==="recovery"||String(t).trim().split(/\s+/).length===12?"":qrWrong(t,"recovery"));if(t)go(t)};
  $("#reclost").onclick=e=>{e.preventDefault();lostCard(a,st)};
  a.querySelectorAll("[data-cancel]").forEach(l=>l.onclick=async e=>{e.preventDefault();const t=rw.value();
   if(!t){$("#aerr").textContent="Type the current card's 12 words first (or cancel with a local recovery code: Lost the recovery card too?).";return}
   try{await rapi("/api/recovery/cancel",{id:l.dataset.cancel,phrase:t});toast("Cancelled. The current card stays in force.",7000);st.cardRequests=(st.cardRequests||[]).filter(x=>x.id!==l.dataset.cancel);step1()}catch(err){$("#aerr").textContent=err.message}})};
 const step2=()=>{const ph=(info.devices||[]),nd=(info.nodes||[]).filter(n=>!n.self),vp=(info.vpn||[]).filter(v=>!v.dev);
  const seen=t=>t?"last seen "+ago(t):"never seen";
  const lap=nd.filter(n=>n.laptop),fixed=nd.length-lap.length,mode=req&&req.mode||"mobile";
  const opt=(v,title,sub)=>`<label class="chk"><input type="radio" name="mode" value="${v}" ${mode===v?"checked":""}><span class="grow">${title}<br><span class="small muted">${sub}</span></span></label>`;
  a.innerHTML=`<form class="card" id="frec2" style="max-width:640px"><div class="row">${MARK}<h2>What to revoke</h2></div>${steps(2)}
  <div class="banner good small">${svg("check",16)}<span class="grow">That is the right recovery key.</span></div>
  <p class="small">Revoked devices are signed out for good and can no longer reach the cluster, even with saved passwords or keys. Everyone else is signed out once and signs in again.</p>
  ${opt("mobile",`<b>Revoke every phone and laptop</b> <span class="small muted">(recommended)</span>`,`The devices that get lost or stolen: ${[ph.length?`${ph.length} phone(s)`:"",lap.length?`${lap.length} laptop(s) (${lap.map(n=>esc(n.name)).join(", ")})`:"",vp.length?"the VPN keys of computers":""].filter(x=>x).join(", ")||"none right now"}. ${fixed?`The ${fixed+1} stationary device(s) at home (${esc(info.selfName||"this device")}${nd.filter(n=>!n.laptop).map(n=>", "+esc(n.name)).join("")}) stay in the cluster. `:""}Phones are paired again in a minute with a QR code.`)}
  ${opt("all",`<b>Revoke every other device</b>`,`Keeps only ${esc(info.selfName||"this device")}. ${ph.length} phone(s) and ${nd.length} other Cluster Node(s) are revoked. Other PCs need Action Tunnel reinstalled to join again.`)}
  ${opt("pick",`<b>Choose which devices to revoke</b>`,`If you know which device was lost. Laptops and phones are ticked to start with.`)}
  <div id="recpick" class="col ${mode==="pick"?"":"hide"}" style="gap:8px">
  <div class="row between"><b class="small">Phones</b><a href="#" class="xs" data-all="ph">Select all</a></div>
  <div class="col" style="gap:4px">${ph.length?ph.map(d=>`<label class="chk small"><input type="checkbox" name="d_${esc(d.id)}" data-g="ph" checked><span class="grow">${esc(d.name)} <span class="muted">· ${esc(d.owner)} · ${esc(seen(d.lastSeen))}${d.ip?" from "+esc(d.ip):""}</span></span></label>`).join(""):'<p class="xs muted">No phones are paired.</p>'}</div>
  <div class="row between"><b class="small">Cluster Nodes</b><a href="#" class="xs" data-all="nd">Select all</a></div>
  <div class="col" style="gap:4px"><label class="chk small"><input type="checkbox" disabled><span class="grow">${esc(info.selfName||"")} <span class="muted">· this device, kept</span></span></label>${nd.map(n=>`<label class="chk small"><input type="checkbox" name="n_${esc(n.id)}" data-g="nd" ${n.laptop?"checked":""}><span class="grow">${esc(n.name)} <span class="muted">· ${esc(n.os||n.kind||"")}${n.laptop?" · laptop":""} · ${n.online?"online now":esc(seen(n.lastSeen))}${n.ip?" at "+esc(n.ip):""}</span></span></label>`).join("")}</div>
  ${vp.length?`<b class="small">VPN keys of computers</b><div class="col" style="gap:4px">${vp.map(v=>`<label class="chk small"><input type="checkbox" name="v_${esc(v.pub)}" data-g="vp"><span class="grow">${esc(v.name)} <span class="muted">· ${esc(v.user)}</span></span></label>`).join("")}</div><p class="xs muted">A revoked phone's VPN key is revoked with it.</p>`:""}
  </div>
  <div class="row" style="gap:8px"><button class="btn pri">Continue</button><a href="#" class="small" id="recprev">Back</a></div><p class="crit small" id="aerr"></p></form>`;
  a.querySelectorAll('input[name="mode"]').forEach(r=>r.onchange=()=>$("#recpick").classList.toggle("hide",a.querySelector('input[name="mode"]:checked').value!=="pick"));
  a.querySelectorAll("[data-all]").forEach(l=>l.onclick=e=>{e.preventDefault();a.querySelectorAll(`input[data-g="${l.dataset.all}"]`).forEach(c=>c.checked=true)});
  $("#recprev").onclick=e=>{e.preventDefault();step1()};
  a.querySelector("form").onsubmit=e=>{e.preventDefault();const v=formValues(e.target);
   const pick=pre=>Object.keys(v).filter(k=>k.startsWith(pre)&&v[k]).map(k=>k.slice(pre.length));
   const m=a.querySelector('input[name="mode"]:checked').value;
   req=Object.assign(req||{},{phrase,newPhrase:info.next.phrase,mode:m,
    revokeNodes:m==="all"?nd.map(n=>n.id):m==="mobile"?lap.map(n=>n.id):pick("n_"),revokeDevices:m==="pick"?pick("d_"):ph.map(d=>d.id),revokeVpn:m==="pick"?pick("v_"):vp.map(x=>x.pub)});step3()}};
 const step3=()=>{
  a.innerHTML=`<form class="card" id="frec3" style="max-width:640px"><div class="row">${MARK}<h2>Master account</h2></div>${steps(3)}
  <p class="small">The master account (<b>${esc(info.master||"")}</b>) gets a new key, because the old one may be on a lost device. Type the master password to seal it. <b>The password stays the same</b> unless you choose a new one.</p>
  <label class="f">Master password<input type="password" name="password" autocomplete="current-password" required></label>
  <label class="chk small"><input type="checkbox" name="newPassword" id="recnewpw">I forgot it, or it was saved on a lost device: set a new master password instead</label>
  <label class="f hide" id="recagain">New master password again<input type="password" name="again" autocomplete="new-password"></label>
  <label class="chk small"><input type="checkbox" name="totpOff">Turn off two-factor sign-in for the master (if the authenticator was on a lost phone)</label>
  ${info.internet?`<label class="chk small"><input type="checkbox" name="internetOff" checked>Turn off web access from the internet (the apps keep working; turn it back on in Settings)</label>`:""}
  <div class="row" style="gap:8px"><button class="btn pri">Continue</button><a href="#" class="small" id="recprev">Back</a></div><p class="crit small" id="aerr"></p></form>`;
  $("#recnewpw").onchange=e=>{$("#recagain").classList.toggle("hide",!e.target.checked);$("#recagain input").required=e.target.checked;
   a.querySelector('input[name="password"]').autocomplete=e.target.checked?"new-password":"current-password";a.querySelector('label.f').firstChild.textContent=e.target.checked?"New master password (10 characters or more)":"Master password"};
  $("#recprev").onclick=e=>{e.preventDefault();step2()};
  a.querySelector("form").onsubmit=e=>{e.preventDefault();const v=formValues(e.target);
   if(v.newPassword&&(v.password||"").length<10){$("#aerr").textContent="Choose a master password of at least 10 characters.";return}
   if(v.newPassword&&v.password!==v.again){$("#aerr").textContent="The passwords do not match.";return}
   Object.assign(req,{password:v.password,newPassword:!!v.newPassword,totpOff:!!v.totpOff,internetOff:!!v.internetOff});step4()}};
 const step4=()=>{const n=info.next;
  a.innerHTML=`<form class="card" id="frec4" style="max-width:640px"><div class="row">${MARK}<h2>Your new recovery card</h2></div>${steps(4)}
  <p class="small">The card you just used stops working. This is the new one. Print it or write the words down now: it is not shown again.</p>
  ${recCardHTML(n,"New recovery key")}
  <div class="row" style="gap:8px"><button class="btn" type="button" id="recprint">${svg("print",16)}Print the card</button></div>
  <p class="small">You are about to revoke <b>${req.revokeDevices.length}</b> phone(s), <b>${req.revokeNodes.length}</b> Cluster Node(s)${req.revokeVpn.length?` and <b>${req.revokeVpn.length}</b> VPN key(s)`:""}, and sign everyone out${st.lockdown?". This also ends the Lockdown":""}.</p>
  <label class="chk small"><input type="checkbox" id="recsaved">I printed the new card or wrote the 12 words down</label>
  <div class="row" style="gap:8px"><button class="btn danger" id="recgo" disabled>Recover the cluster</button><a href="#" class="small" id="recprev">Back</a></div><p class="crit small" id="aerr"></p></form>`;
  $("#recprint").onclick=()=>printRecCard(n);$("#recsaved").onchange=e=>$("#recgo").disabled=!e.target.checked;
  const rc=a.querySelector(".reccard");if(rc)rc.addEventListener("copy",()=>setTimeout(()=>{clearRecPrint();rc.innerHTML='<p class="small muted">Recovery phrase copied and cleared from screen.</p>'},0));
  $("#recprev").onclick=e=>{e.preventDefault();clearRecPrint();step3()};
  a.querySelector("form").onsubmit=async e=>{e.preventDefault();const b=$("#recgo");b.disabled=true;b.textContent="Recovering…";
   try{const r=await rapi("/api/recovery/run",req);clearRecPrint();phrase="";req.phrase="";req.newPhrase="";n.phrase="";n.words=[];n.qr="";history.replaceState(null,"",location.pathname+"#/");done(r)}
   catch(err){$("#aerr").textContent=err.message;b.disabled=false;b.textContent="Recover the cluster"}}};
 // 0.8.6: what a revoked Cluster Node knew about services outside the cluster
 const secretsHTML=r=>{const l=r.secrets||[];if(!r.nodesRevoked)return"";
  if(!l.length)return`<p class="small muted">A revoked Cluster Node had a copy of the cluster's settings, but this cluster saves no passwords or tokens for other services, so there is nothing else to change.</p>`;
  return`<div class="banner warn small">${svg("warn",16)}<span class="grow"><b>Change these too.</b> A revoked Cluster Node had a copy of the passwords and tokens this cluster uses for other services. The recovery cannot change them for you: change each one on its service, then save the new one in Action Tunnel.</span></div>
  <div class="col" style="gap:6px" id="recsecrets">${l.map(x=>`<div class="check"><span class="ico warn">${svg("lock",16)}</span><div class="grow"><b class="small">${esc(x.what)}</b><p class="small">${esc(x.do)}.</p><p class="xs">${x.link?`<a href="${esc(safeUrl(x.link))}" target="_blank" rel="noopener noreferrer">Open ${esc(x.link.replace(/^https?:\/\//,"").replace(/\/$/,""))}</a>`:""}${x.link&&x.in?" · ":""}${x.in?`then <a href="${esc(safeUrl(x.in))}" data-recin>${esc(x.txt)}</a>`:""}</p></div></div>`).join("")}</div>`};
 const done=r=>{S.me=null;
  if(!r.signedIn){if(!(r.secrets||[]).length){loginScreen(a,st,r.message);return}
   a.innerHTML=`<div class="card" style="max-width:640px"><div class="row">${MARK}<h2>The cluster is yours again</h2></div>${secretsHTML(r)}<div class="row"><button class="btn pri" type="button" id="recsign">Sign in</button></div></div>`;
   $("#recsign").onclick=()=>loginScreen(a,st,r.message);return}
  a.innerHTML=`<div class="card" id="frec5" style="max-width:640px"><div class="row">${MARK}<h2>The cluster is yours again</h2></div>
  <div class="banner good small">${svg("check",16)}<span class="grow">Recovered. ${r.revoked||0} device(s) revoked, everyone signed out. You are signed in here as ${esc(r.user)}.</span></div>
  <p class="small">Bring back the devices you kept:</p>
  <div class="col" style="gap:8px">
   <button class="btn" type="button" data-act="pairPhone">${svg("phone",16)}Pair a phone (QR code, 10 minutes)</button>
   <button class="btn" type="button" data-act="addNode">${svg("pc",16)}Add a PC, NAS or Pi</button>
  </div>
  ${secretsHTML(r)}
  <p class="xs muted">Cluster Nodes you kept sign in again by themselves. People sign in again with their passwords. Keep the new recovery card somewhere safe, away from your devices.${req.internetOff?" Web access from the internet is off; turn it back on in Settings › Cluster › Connection when you are ready.":""}</p>
  <div class="row"><button class="btn pri" type="button" id="recopen">Open Action Tunnel</button></div></div>`;
  $("#recopen").onclick=()=>boot();a.querySelectorAll("[data-recin]").forEach(l=>l.onclick=e=>{e.preventDefault();const h=l.getAttribute("href");history.replaceState(null,"",location.pathname+h);boot()})};
 step1()}
// 0.8.5: lost the card too: on the Primary or Secondary Cluster Master, the local break-glass
// asks for a new card, which replaces the old one after the wait unless it is cancelled
async function lostCard(a,st){let inf;
 try{inf=await rapi("/api/recovery/local",{})}catch(e){toast(e.message,7000);return}
 const back=`<a href="#" class="small" id="lcback">Back</a>`;
 const hosts=(inf.hosts||[]).join(" or ")||"the Cluster Master";
 const codeField=inf.local?`<p class="small good">You are signed in to DSM as an administrator of ${esc(inf.name)}: no code is needed.</p>`:`<label class="f">Local recovery code<input name="code" autocomplete="off" autocapitalize="characters" spellcheck="false" required placeholder="XXXX-XXXX-XXXX-XXXX"></label>
   <p class="xs muted">On ${esc(inf.name)}, as administrator, run <span class="mono">actiontunnel -recover-local</span> (Windows: in an administrator Command Prompt, in the Action Tunnel folder; Synology and Linux: with sudo over SSH). It prints a code that works once, for five minutes.</p>`;
 a.innerHTML=`<form class="card" id="flost" style="max-width:640px"><div class="row">${MARK}<h2>Lost the recovery card too?</h2></div>
  <p class="small">Without the card, nothing can be revoked at once. What you can do:</p>
  <ol class="small" style="margin:0;padding-left:20px;line-height:1.6"><li><b>Lock the cluster down now</b> (if a device was stolen): everyone is signed out and the VPN stops. <a href="#" data-act="lockNow">Lock down</a></li>
  <li><b>Ask for a new card</b> on ${esc(hosts)}, here below. Every device shows the request, and it replaces the old card after <b>${inf.waitHours} hours</b>, unless it is cancelled with the old card or with a local recovery code on the Cluster Master.</li>
  <li>Then run a <b>Master Recovery</b> with the new card to revoke the lost devices.</li></ol>
  ${(inf.pending||[]).map(p=>`<div class="banner warn small">${svg("warn",16)}<span class="grow">Waiting: a new card requested on ${esc(p.node)} ${esc(ago(p.time))} takes effect ${esc(new Date(p.effective*1000).toLocaleString())}. <a href="#" data-lcancel="${esc(p.id)}">Cancel it</a></span></div>`).join("")}
  ${inf.why?`<div class="banner warn small">${svg("warn",16)}<span class="grow">${esc(inf.why.charAt(0).toUpperCase()+inf.why.slice(1))}. Open this page on ${esc(hosts)}.</span></div>`:codeField+`<div class="row" style="gap:8px"><button class="btn pri">Continue</button></div>`}
  <p class="crit small" id="aerr"></p>${back}</form>`;
 $("#lcback").onclick=e=>{e.preventDefault();recoverScreen(a)};
 a.querySelectorAll("[data-lcancel]").forEach(l=>l.onclick=async e=>{e.preventDefault();const c=a.querySelector('input[name="code"]');
  if(!inf.local&&!(c&&c.value.trim())){$("#aerr").textContent="Enter the local recovery code first.";return}
  try{await rapi("/api/recovery/cancel",{id:l.dataset.lcancel,code:c?c.value:""});toast("Cancelled. The current card stays in force.",7000);lostCard(a,st)}catch(err){$("#aerr").textContent=err.message}});
 if(inf.why)return;
 a.querySelector("form").onsubmit=async e=>{e.preventDefault();const code=(formValues(e.target).code)||"";let r;
  try{r=await rapi("/api/recovery/local/check",{code})}catch(err){$("#aerr").textContent=err.message;return}
  const n=r.next;
  a.innerHTML=`<form class="card" id="flost2" style="max-width:640px"><div class="row">${MARK}<h2>Your new recovery card</h2></div>
  <p class="small">This card replaces the lost one <b>${r.waitHours} hours</b> after each device hears of the request. Until then the old card still works, and anyone who has it can cancel the request: if you find the old card, use it instead.</p>
  ${recCardHTML(n,"New recovery key")}
  <div class="row" style="gap:8px"><button class="btn" type="button" id="recprint">${svg("print",16)}Print the card</button></div>
  <label class="chk small"><input type="checkbox" id="recsaved">I printed the new card or wrote the 12 words down</label>
  <div class="row" style="gap:8px"><button class="btn danger" id="lcgo" disabled>Ask for this new card</button>${back}</div><p class="crit small" id="aerr"></p></form>`;
  $("#recprint").onclick=()=>printRecCard(n);$("#recsaved").onchange=e=>$("#lcgo").disabled=!e.target.checked;
  const rc=a.querySelector(".reccard");if(rc)rc.addEventListener("copy",()=>setTimeout(()=>{clearRecPrint();rc.innerHTML='<p class="small muted">Recovery phrase copied and cleared from screen.</p>'},0));
  $("#lcback").onclick=e=>{e.preventDefault();clearRecPrint();lostCard(a,st)};
  a.querySelector("form").onsubmit=async e=>{e.preventDefault();const b=$("#lcgo");b.disabled=true;
   try{const x=await rapi("/api/recovery/local/request",{code,newPhrase:n.phrase});clearRecPrint();n.phrase="";n.words=[];n.qr="";history.replaceState(null,"",location.pathname+"#/");
    a.innerHTML=`<div class="card" style="max-width:640px"><div class="row">${MARK}<h2>New card requested</h2></div><div class="banner good small">${svg("check",16)}<span class="grow">${esc(x.message)}</span></div>
     <p class="small">Every device now shows the request. On ${esc(new Date(x.effective*1000).toLocaleString())} open <span class="mono">/#/recover</span> and use the new card.</p><a href="#/" class="small" data-act="recback">Back to sign in</a></div>`}
   catch(err){$("#aerr").textContent=err.message;b.disabled=false}}}}
// 0.8.5: Lockdown: what the web interface shows while it lasts
function lockdownScreen(a,st){const l=st.lockdown||{};
 a.innerHTML=`<div class="card" id="flock" style="max-width:560px"><div class="row">${MARK}<div><h2>Cluster is in Lockdown</h2><p class="muted small">${esc(st.site||"")} · ${esc(st.name||"")}</p></div></div>
  <div class="banner warn small">${svg("lock",16)}<span class="grow">Locked down ${esc(ago(l.at))} from ${l.how==="account"?"the account "+esc(l.user||""):"the home network"} on ${esc(l.on||"")}.</span></div>
  <p class="small">Everyone was signed out, and the VPN, voice and chat are stopped on every device. Nobody can sign in until the cluster is recovered.</p>
  <p class="small"><b>Enter your recovery key to reclaim control.</b> You choose which devices to revoke; the ones you keep stay in the cluster.</p>
  <div class="row" style="gap:8px"><a class="btn pri" href="#/recover">${svg("lock",16)}Use the recovery card</a></div>
  ${(st.cardRequests||[]).map(p=>`<div class="banner warn small">${svg("warn",16)}<span class="grow">A new recovery card requested on ${esc(p.node)} takes effect ${esc(new Date(p.effective*1000).toLocaleString())}.</span></div>`).join("")}
  <p class="xs muted">Lost the card too? Open the recovery page on your Cluster Master at home and choose <i>Lost the recovery card too?</i></p></div>`}
// 0.8.5: Lockdown, from the sign-in screen (home network) or a signed-in account
ACT.lockNow=async()=>{if(!await confirmDo(`<b>Lock the whole cluster down?</b></p><p class="small">Everyone is signed out on every device, including you, and nobody can sign in again. The VPN, voice and chat stop. Devices keep their files and schedules.</p><p class="small"><b>Only the recovery card ends it</b> (a Master Recovery, where you also revoke the lost device). Use it when a phone or computer was stolen and you do not have the card at hand.`,"Lock down",true))return;
 try{const r=await rapi("/api/lockdown",{});toast(r.message||"Locked down.",9000);S.me=null;history.replaceState(null,"",location.pathname+"#/");boot()}catch(e){toast(e.message,9000)}};
ACT.recback=()=>{history.replaceState(null,"",location.pathname+"#/");boot()};
function codeField(st){if(st.local)return "";
 const where=st.dsm?`DSM could not confirm that you are signed in as a DSM administrator, so a code is needed. Sign in to DSM with an administrator account and reopen this window, or find the code in the DSM notifications (bell icon) or in Package Center › Installed › Action Tunnel › View log.`
  :st.nas?`You opened this NAS from its own address. Open Action Tunnel from the DSM main menu instead, where no code is needed. Or find the code in the DSM notifications (bell icon) or in Package Center › Installed › Action Tunnel › View log.`
  :`Only needed because you are setting this device up from another computer. Windows: tray icon › Show setup code. Pi or Linux: run <span class="mono">sudo actiontunnel -show-code</span>.`;
 return `<label class="f">Setup code<input type="text" name="code" inputmode="numeric" autocomplete="off" required><span class="xs muted">${where}</span></label>`}
// ---------- joining: handshake first, then sign-in ----------
// tgt: {addrs:[...], fp, site} from a typed address, a discovered site or a join QR code
function joinScreen(a,st,tgt){
 clearInterval(S.siteScan);
 const addrs=(tgt.addrs||[]).filter(Boolean);
 a.innerHTML=`<div class="card" id="fjoin"><div class="row">${MARK}<div><h2>Join ${esc(tgt.site||"a cluster")}</h2><p class="muted small">${esc(addrs.join(", "))}</p></div></div>
  <ol class="hs" id="hs"></ol>
  <form id="hscode" class="col${st.local?" hide":""}">${codeField(st)}<button class="btn">Check the address</button></form>
  <div id="hsact" class="row"></div><p class="crit small" id="aerr"></p><a href="#" data-act="setupback" class="small">Back</a></div>`;
 const hs=$("#hs"),act=$("#hsact"),err=$("#aerr");let code="";
 const line=(state,text)=>`<li class="${state}"><span class="hsi">${state==="ok"?"✓":state==="bad"?"✕":state==="run"?'<span class="spin"></span>':"•"}</span><span>${text}</span></li>`;
 const run=async()=>{
  err.textContent="";act.innerHTML="";let last=null;
  for(const ad of addrs){
   hs.innerHTML=line("run",`Contacting <b>${esc(ad)}</b>…`);
   let r;try{r=await api("/api/setup/probe","POST",{address:ad,code})}catch(e){
    if(/setup code/i.test(e.message)){$("#hscode").classList.remove("hide");hs.innerHTML="";err.textContent=e.message;return}
    r={ok:false,address:ad,stage:"connect",error:e.message}}
   if(r.ok&&tgt.fp&&r.fp!==tgt.fp){r={ok:false,address:r.address,stage:"tls",error:"A device answers there, but its certificate is not the one in the QR code. Make sure you scanned the code of your own cluster."}}
   if(r.ok){signIn(r);return}
   last=r;if(addrs.length>1)continue}
  const r=last||{stage:"connect",error:"No address to try."},st2=["dns","connect","tls","protocol"],at=st2.indexOf(r.stage);
  const steps=[["dns","Name found"+(r.resolved?` (${esc(r.resolved)})`:"")],["connect","Port open"],["tls","Action Tunnel answers"],["protocol","Cluster found"]];
  hs.innerHTML=steps.map((x,i)=>i<at?line("ok",x[1]):i===at?line("bad",x[1]):line("todo",x[1])).join("");
  err.innerHTML=esc(r.error||"No answer.")+(r.notSite?' <button type="button" class="btn sm" data-act="setupnew">Create the cluster here</button>':"");
  act.innerHTML=`<button class="btn pri" type="button" id="hsretry">Try again</button><button class="btn" type="button" data-act="setupback">Change the address</button>`;
  $("#hsretry").onclick=run};
 $("#hscode").onsubmit=e=>{e.preventDefault();code=formValues(e.target).code||"";$("#hscode").classList.add("hide");run()};
 const signIn=r=>{
  a.innerHTML=`<form class="card" id="fjoin"><div class="row">${MARK}<div><h2>Join ${esc(r.site)}</h2><p class="muted small">${esc(r.address)}</p></div></div>
  <ol class="hs">${line("ok",`Connected to <b>${esc(r.device)}</b>, Action Tunnel ${esc(r.version)} (${r.ms} ms)`)}${line("ok",`Cluster <b>${esc(r.site)}</b> found`)}</ol>
  <p class="xs muted">Certificate ${esc((r.fp||"").slice(0,16).replace(/(..)/g,"$1:").replace(/:$/,""))}… The sign-in goes only to this device.</p>
  <label class="f">Your user name on that cluster<input type="text" name="user" autocomplete="username" required></label>
  <label class="f">Password<input type="password" name="password" autocomplete="current-password" required></label>
  <label class="f hide" id="jtotp">Two-factor code<input type="text" name="totp" inputmode="numeric" maxlength="6" autocomplete="one-time-code"></label>
  <label class="chk"><input type="checkbox" name="upnp" checked><span>Open this device's port on the router automatically (UPnP), so phones and PCs away from home connect to it directly</span></label>
  <p class="xs muted">Your account needs permission to add devices (the master and admins have it).</p>
  <button class="btn pri">Join</button><p class="crit small" id="aerr"></p><a href="#" data-act="setupback" class="small">Back</a></form>`;
  a.querySelector("input[name=user]").focus();
  a.querySelector("form").onsubmit=async e=>{e.preventDefault();const d=formValues(e.target);d.address=r.address;d.fp=r.fp;d.code=code;const btn=e.target.querySelector("button.pri");btn.disabled=true;btn.textContent="Joining…";
   try{await api("/api/setup/join","POST",d);location.hash="#/welcome";boot()}catch(err){if(err.data&&err.data.totp){$("#jtotp").classList.remove("hide");$("#jtotp input").focus()}$("#aerr").textContent=err.message;
    if(err.data&&err.data.notSite)$("#aerr").insertAdjacentHTML("beforeend",' <button type="button" class="btn sm" data-act="setupnew">Create the cluster here</button>')}finally{btn.disabled=false;btn.textContent="Join"}}};
 if(st.local)run()}

// ---------- QR codes on computers: camera, image file or pasted screenshot ----------
function loadJsQR(){if(window.jsQR)return Promise.resolve();return new Promise((res,rej)=>{const s=document.createElement("script");const u="/assets/jsqr.js";s.src=window.AT_FIX?window.AT_FIX(u):u;s.onload=res;s.onerror=()=>rej(new Error("The QR reader could not be loaded"));document.head.appendChild(s)})}
function qrFromImageData(d){const r=window.jsQR(d.data,d.width,d.height,{inversionAttempts:"attemptBoth"});return r&&r.data}
async function qrFromBlob(blob){await loadJsQR();const url=URL.createObjectURL(blob);try{const img=await new Promise((res,rej)=>{const i=new Image();i.onload=()=>res(i);i.onerror=()=>rej(new Error("That file is not an image"));i.src=url});
  for(const max of[1600,800,2400]){const k=Math.min(1,max/Math.max(img.width,img.height)),c=document.createElement("canvas");c.width=Math.round(img.width*k);c.height=Math.round(img.height*k);const x=c.getContext("2d",{willReadFrequently:true});x.drawImage(img,0,0,c.width,c.height);const t=qrFromImageData(x.getImageData(0,0,c.width,c.height));if(t)return t}
  return null}finally{URL.revokeObjectURL(url)}}
// ---------- a wrong code says what it is, and where to find the right one ----------
// qrKind names what was scanned from its shape. Only the kind is ever shown: many of these codes
// hold keys or passwords. The Android app has the same list (QrKinds.kt).
function qrKind(t){t=String(t||"").trim();
 if(/^AT1\|/.test(t)||/^actiontunnel:/i.test(t))return"pair";
 if(/^atsignin:/.test(t))return"signin";
 if(/^ATRK1\|/i.test(t))return"recovery";
 if(t[0]==="{")try{const p=JSON.parse(t);if(p&&p.at==="join")return"join";if(p&&(p.c||p.code)&&(p.a||p.addr||p.addrs))return"pair"}catch(e){}
 if(/^otpauth(-migration)?:/i.test(t))return"totp";
 if(/^WIFI:/i.test(t))return"wifi";
 if(/^\s*\[Interface\]/.test(t))return"vpn";
 if(/^https?:\/\//i.test(t)){if(t.includes("#/qrlogin/"))return"signin";if(t.includes("#/invite/"))return"invite";if(t.includes("/api/deploy/dl?"))return"download";
  if(/^https?:\/\/[^\/?#]+\/(guest(\/(watch|chat|play|usb))?|voice)([?#]|$)/i.test(t))return"guest";return"web"}
 return"other"}
const QR_GOT={pair:"a phone pairing code",signin:"a sign-in code",join:"a join code for a PC or agent",recovery:"the code on the recovery card (keep it private)",invite:"a sign-in link from Deployment",download:"a download link for the Action Tunnel installer",guest:"a guest link (to watch, chat or play as a guest)",totp:"a two-factor code for an authenticator app",wifi:"a Wi-Fi network code",vpn:"a VPN (WireGuard) setup code",web:"a web address",other:"not an Action Tunnel code"};
const QR_NEED={signin:"You need a <b>sign-in code</b>. The master or an administrator makes one under <b>Deployment › QR codes › Sign in as a user</b>, or with the QR button beside your account in <b>Admin › Users</b>.",
 join:"You need the <b>join code</b>. On a device already in the cluster, open <b>Admin › Devices › Add a PC or agent</b>.",
 recovery:"You need the QR code on your <b>recovery card</b>, the printed or saved card with the 12 words. You can also type the words instead."};
// qrWrong: the message (HTML) for a code of the wrong kind
function qrWrong(t,want){const k=qrKind(t);let got=QR_GOT[k];
 if(k==="web")try{got+=" ("+esc(new URL(String(t).trim()).host)+")"}catch(e){}
 return(k==="other"?"That is "+got+". ":"You scanned "+got+". ")+QR_NEED[want]}
// scanQR opens the reader and resolves with the text of the first code found, or null. With
// check, a code it returns a message for is not accepted: the message shows and the reader stays open.
function scanQR(title,hint,check){let stream=null,timer=0,done=false;const stop=()=>{done=true;clearInterval(timer);if(stream)stream.getTracks().forEach(t=>t.stop())};
 return new Promise(resolve=>{
  let said="";
  const finish=t=>{if(done)return;const bad=check&&check(t);
   if(bad){const m=$("#qrmsg");if(bad!==said||m.innerHTML===""){said=bad;m.innerHTML=bad}m.classList.add("crit");return}
   stop();$("#dlg").close();resolve(t)};
  dialog({title,cancel:"Cancel",body:`<p class="small">${hint}</p>
   <div class="qrcam hide" id="qrcam"><video id="qrv" playsinline muted></video></div>
   <div class="row"><button class="btn" type="button" id="qrcamb">${svg("camera",16)}Use the camera</button><label class="btn" style="cursor:pointer">${svg("image",16)}Open an image…<input type="file" accept="image/*" id="qrfile" class="hide"></label></div>
   <p class="xs muted">Or press Ctrl+V to paste a screenshot of the code.</p><p class="small" id="qrmsg"></p>`,
   init:d=>{const msg=d.querySelector("#qrmsg");const plain=t=>{msg.classList.remove("crit");said="";msg.textContent=t};
    const tryBlob=async b=>{plain("Reading…");try{const t=await qrFromBlob(b);if(t){plain("");finish(t)}else plain("No QR code found in that image. Try a sharper or closer picture.")}catch(e){plain(e.message)}};
    d.querySelector("#qrfile").onchange=e=>{const f=e.target.files[0];if(f)tryBlob(f)};
    d.onpaste=e=>{const it=[...(e.clipboardData||{}).items||[]].find(i=>i.type.startsWith("image/"));if(it){e.preventDefault();tryBlob(it.getAsFile())}};
    d.querySelector("#qrcamb").onclick=async()=>{
     if(!navigator.mediaDevices||!navigator.mediaDevices.getUserMedia){plain("This window cannot use a camera. Open an image of the code instead.");return}
     try{await loadJsQR();stream=await navigator.mediaDevices.getUserMedia({video:{facingMode:"environment",width:{ideal:1280}}})}catch(e){plain(e.name==="NotAllowedError"?"Camera access was refused.":e.name==="NotFoundError"?"No camera was found on this computer.":"The camera cannot be used: "+e.message);return}
     const v=d.querySelector("#qrv");v.srcObject=stream;await v.play();d.querySelector("#qrcam").classList.remove("hide");plain("Hold the code in front of the camera.");
     const c=document.createElement("canvas"),x=c.getContext("2d",{willReadFrequently:true});
     timer=setInterval(()=>{if(!v.videoWidth)return;const k=Math.min(1,800/v.videoWidth);c.width=v.videoWidth*k|0;c.height=v.videoHeight*k|0;x.drawImage(v,0,0,c.width,c.height);const t=qrFromImageData(x.getImageData(0,0,c.width,c.height));if(t)finish(t)},300)}}
  }).then(()=>{stop();resolve(null)})})}
// parseJoinCode accepts the join QR code, or a plain address
function parseJoinCode(t){t=(t||"").trim();const k=qrKind(t);
 if(k==="join")try{const p=JSON.parse(t);if(Array.isArray(p.a)&&p.a.length)return{addrs:p.a.slice(0,8).map(String),fp:String(p.fp||""),site:String(p.site||"")}}catch(e){}
 if(k==="other"&&/^[\w.\-\[\]:]+$/.test(t))return{addrs:[t]};
 throw new Error(qrWrong(t,"join"))}
ACT.setupqr=async()=>{let tgt;const t=await scanQR("Scan the join code","On a device already in the cluster, open Admin › Devices › <b>Add a PC or agent</b>. It shows the join QR code.",t=>{try{tgt=parseJoinCode(t);return""}catch(e){return e.message}});
 if(t)joinScreen($("#auth"),S.status,tgt)};

// ---------- restoring a site from a backup ----------
function restoreScreen(a,st){
 clearInterval(S.siteScan);
 a.innerHTML=`<form class="card" id="frestore"><div class="row">${MARK}<div><h2>Restore from a backup</h2><p class="muted small">For a cluster whose devices are all gone, for example after reinstalling the only PC. If another Cluster Node still runs, join it instead: nothing is lost that way.</p></div></div>
 ${codeField(st)}
 <label class="f">Backup file (.atbackup)<input type="file" name="file" accept=".atbackup" required></label>
 <label class="f">Passphrase of the backup<input type="password" name="passphrase" autocomplete="off" required></label>
 <button class="btn pri">Restore</button><p class="crit small" id="aerr"></p><a href="#" data-act="setupback" class="small">Back</a></form>`;
 a.querySelector("form").onsubmit=async e=>{e.preventDefault();const f=e.target.querySelector("input[type=file]").files[0];if(!f)return;const btn=e.target.querySelector("button.pri");btn.disabled=true;btn.textContent="Restoring…";
  try{const data=await fileB64(f);const v=formValues(e.target);const r=await api("/api/setup/restore","POST",{data,passphrase:v.passphrase,code:v.code||""});toast("Cluster "+r.site+" restored. Sign in with your account.",6000);boot()}
  catch(err){$("#aerr").textContent=err.message}finally{btn.disabled=false;btn.textContent="Restore"}}}
function fileB64(f){return new Promise((res,rej)=>{const r=new FileReader();r.onload=()=>res(String(r.result).split(",")[1]||"");r.onerror=()=>rej(new Error("The file cannot be read"));r.readAsDataURL(f)})}
// downloadJSON saves an object as a file
function downloadJSON(name,obj){const b=new Blob([JSON.stringify(obj,null,2)],{type:"application/json"}),u=URL.createObjectURL(b),l=document.createElement("a");l.href=u;l.download=name;document.body.appendChild(l);l.click();l.remove();setTimeout(()=>URL.revokeObjectURL(u),5000)}
function pickFile(accept){return new Promise(res=>{const i=document.createElement("input");i.type="file";i.accept=accept||"";i.onchange=()=>res(i.files[0]||null);i.oncancel=()=>res(null);i.click()})}
function setupScreen(a,st,step,pre){
 clearInterval(S.siteScan);
 if(!step){
  a.innerHTML=`<div class="card"><div class="row">${MARK}<div><h2>Set up ${esc(st.name)}</h2><p class="muted small">Action Tunnel ${esc(st.version)}</p></div></div>
  ${st.former?'<div class="setup-hero col" id="rejoinbox" style="gap:8px"></div>':""}
  <div class="setup-hero col" style="gap:8px"><b>Add this device to your existing cluster</b><span class="small muted">Already using Action Tunnel on another PC or NAS? Join it here. Sign in with your account on that cluster.</span>
   <div id="sitelist" class="col" style="gap:6px"><p class="small muted">Looking for clusters on this network…</p></div>
   <form class="row end" id="fmanual"><label class="f grow">Or enter an address<input type="text" name="address" placeholder="192.168.1.20 or myhome.duckdns.org:47110" autocomplete="off" required></label><button class="btn">Join</button><button class="btn" type="button" data-act="setupqr" title="Scan the join QR code shown on a Cluster Node">${svg("qr",16)}Join (QR code)</button></form>
   <p class="xs muted">The QR code is under Admin › Devices › <b>Add a PC or agent</b> on any Cluster Node. Scan it with this computer's camera, or open a photo or screenshot of it.</p></div>
  <div class="row between" style="margin-top:4px"><span class="small muted">First Action Tunnel device you set up?</span><button class="btn sm" data-act="setupnew">Create a new cluster</button></div>
  <div class="row between"><span class="small muted">Reinstalled, and the cluster's other Cluster Nodes are gone?</span><button class="btn sm ghost" data-act="setuprestore">Restore from a backup</button></div></div>`;
  const scan=async()=>{try{const r=await fetch("/api/setup/sites").then(x=>x.json());const l=$("#sitelist");if(!l){clearInterval(S.siteScan);return}
   const h=r.sites.length?r.sites.map(x=>{const ad=Object.values(x.nodes)[0]||"";return `<div class="siteitem"><span class="dot on"></span><div class="grow"><b>${esc(x.name)}</b><div class="xs muted">${esc(Object.keys(x.nodes).join(", "))}</div></div><button class="btn pri sm" data-act="setupjoin" data-arg="${esc(ad)}" data-name="${esc(x.name)}">Join</button></div>`}).join("")
    :'<p class="small muted">No cluster found on this network yet. Still looking… Devices on another network or behind a VPN: enter the address below.</p>';
   // only redraw on change, so a click on Join is never lost to the 3-second refresh
   if(l.dataset.h!==h){l.dataset.h=h;l.innerHTML=h}}catch(e){}};
  scan();S.siteScan=setInterval(scan,3000);
  if(st.former)rejoinSetup(a,st);
  a.querySelector("#fmanual").onsubmit=e=>{e.preventDefault();setupScreen(a,st,"join",formValues(e.target).address)};return}
 if(step==="join"){joinScreen(a,st,typeof pre==="string"?{addrs:[pre]}:pre);return}
 if(step==="restore"){restoreScreen(a,st);return}
 a.innerHTML=`<form class="card" id="fsetup"><div class="row">${MARK}<h2>Create a new cluster</h2></div>
 <p class="muted small">You become the master: only the master approves other accounts and grants the admin role.</p>
 <p class="small"><b>This device will become the Cluster Master.</b> You can change the Cluster Master and choose a fallback device after installation in <b>Settings › Cluster › Cluster Masters</b>.</p>
 ${codeField(st)}
 <div class="row end"><label class="f grow">Cluster name<input type="text" name="site" value="Home cluster" maxlength="60"></label><label class="f grow">Name of this device<input type="text" name="name" value="${esc(st.name)}" maxlength="40"></label></div>
 <div class="row end"><label class="f grow">Master user name<input type="text" name="user" autocomplete="username" required></label><label class="f grow">Password (10+ characters)<input type="password" name="password" autocomplete="new-password" minlength="10" required></label></div>
 <label class="chk"><input type="checkbox" name="upnp" checked><span>Open this device's port on the router automatically (UPnP), so phones and PCs away from home connect to it directly</span></label>
 <label class="chk"><input type="checkbox" id="use2fa"><span>Turn on two-factor sign-in now (recommended)</span></label>
 <div id="tfa" class="hide col"></div>
 <button class="btn pri">Create cluster</button><p class="crit small" id="aerr"></p><a href="#" data-act="setupback" class="small">Back</a></form>`;
 let secret="";
 $("#use2fa").onchange=async e=>{const t=$("#tfa");if(!e.target.checked){t.classList.add("hide");secret="";return}
  const k=new Uint8Array(20);crypto.getRandomValues(k);const A="ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";let bitsS="";k.forEach(b=>bitsS+=b.toString(2).padStart(8,"0"));secret="";for(let i=0;i+5<=bitsS.length;i+=5)secret+=A[parseInt(bitsS.slice(i,i+5),2)];
  t.innerHTML=`<p class="small">Add this key to your authenticator app, then enter the code it shows.</p>${copyField("Key",secret.match(/.{1,4}/g).join(" "),secret)}<label class="f">Code from the app<input name="totp" inputmode="numeric" maxlength="6"></label>`;t.classList.remove("hide")};
 a.querySelector("form").onsubmit=async e=>{e.preventDefault();const d=formValues(e.target);d.totpSecret=secret;
  try{const r=await fetch("/api/setup/sites").then(x=>x.json());if(r.sites&&r.sites.length&&!await confirmDo(`${r.sites.map(x=>`<b>${esc(x.name)}</b> (${esc(Object.keys(x.nodes).join(", "))})`).join(", ")} already ${r.sites.length>1?"run":"runs"} on this network. Two clusters behind one router compete for its ports (the VPN's UDP 47112, and TCP 47110 when they share it). Join the existing cluster instead, or destroy it on its devices first.`,"Create anyway",true))return}catch(_){}try{await api("/api/setup","POST",d);location.hash="#/welcome";boot()}catch(err){$("#aerr").textContent=err.message}}}

// ---------- staged settings ("settings changed" banner) ----------
function renderPending(){const b=$("#pendbar");if(!b||!S.site)return;
 const ns=S.site.nodes.filter(n=>(n.pending||[]).length&&can("devices.config",n.id));
 if(!ns.length){b.classList.add("hide");b.innerHTML="";return}
 b.classList.remove("hide");
 b.innerHTML=`<h4>Settings changed · restart needed</h4>${ns.map(n=>`<div class="row between" style="align-items:flex-start"><div><b class="small">${esc(n.name)}</b>
  <table><tr class="xs muted"><td>Setting</td><td>Before</td><td>Now</td></tr>${n.pending.map(p=>`<tr><td>${esc(p.label)}</td><td class="b">${esc(p.before||"—")}</td><td><b>${esc(p.now||"—")}</b></td></tr>`).join("")}</table></div>
  <div class="row"><button class="btn sm" data-act="pendDiscard" data-arg="${esc(n.id)}">Discard</button><button class="btn sm pri" data-act="pendApply" data-arg="${esc(n.id)}">Restart ${esc(n.name)} now</button></div></div>`).join("")}
 <p class="xs muted">Keep changing settings on any page; they are applied together when you restart.</p>`}
async function applyPending(id){const n=nodeById(id),pend=(n&&n.pending)||[];const port=(pend.find(p=>p.label==="Port")||{}).now;
 const r=await api("/api/node/apply","POST",{},id);toast(r.message||"Restarting…",6000);
 if(n&&n.self){setTimeout(()=>{if(port&&+port!==+location.port)location.href=`${location.protocol}//${location.hostname}:${port}/`;else boot()},7000)}else setTimeout(refreshSite,8000)}

// ---------- shell ----------
// Transfers left the main list in 0.5: the button in the title bar shows them while
// anything runs or is scheduled (and More › Transfers always does). Cloud sits next to Files.
const NAV=[["home","Home"],["monitor","Monitor"],["tasks","Task Manager"],["files","Files"],["cloud","Remote Storage"],["backups","Backups"],["drop","File Drop"],["remote","Remote Desktop"],["shortcuts","Shortcuts"],["wol","Wake on LAN"],["vpn","VPN"],["transfers","Transfers"],["tools","Tools"],["activities","Activities"],["connectors","Addons"],["deploy","Deployment"],["admin","Admin"],["settings","Settings"]];
const NAV_GROUPS=[["Devices",["home","monitor","tasks","remote","shortcuts","wol"]],["Files & Backups",["files","cloud","backups","transfers","drop"]],["Network & Apps",["vpn","connectors","activities"]],["System",["tools","deploy","admin","settings"]]];
const MOBILE_DEFAULT=["home","monitor","files","remote"];
function mobileTabs(){let saved=[];try{saved=JSON.parse(localStorage.getItem("at_mobile_tabs")||"[]")}catch(e){}
 const valid=Array.isArray(saved)?saved.filter(k=>NAV.some(n=>n[0]===k)&&navVisible(k)).slice(0,4):[];
 return valid.length?valid:MOBILE_DEFAULT}
function navVisible(k){switch(k){case"activities":return canAny("chat.use")||canAny("voice.use")||canAny("watch.use")||canAny("remote.desktop");case"drop":return canAny("files.transfer")||canAny("devices.config");case"transfers":return canAny("files.transfer")||canAny("files.read")||canAny("devices.config");case"wol":return canAny("power.wake")||canAny("devices.config");case"backups":return(canAny("backups.own")||canAny("backups.all"))&&S.site&&(S.site.nodes.some(n=>n.os==="windows"&&can("devices.config",n.id))||canAny("files.transfer")||canAny("files.read"));case"remote":case"shortcuts":return canAny("remote.desktop");case"cloud":return canAny("nas.use")||canAny("nas.edit");case"tasks":return canAny("procs.view")||canAny("services.view");case"tools":return canAny("net.diag")||canAny("scripts.run")||canAny("logs.event");case"connectors":return canAny("connectors.view");
 case"admin":return canAny("users.manage")||canAny("users.approve")||canAny("devices.pair")||canAny("devices.config")||canAny("sched.view")||canAny("logs.audit")||canAny("nas.edit");default:return true}}
function shell(){
 $("#sitename").textContent=S.me.site||"Action Tunnel";$("#avatar").innerHTML=avatarInner(S.me.user,S.me.avatar);$("#bell").innerHTML=svg("bell");$("#mapbtn").innerHTML=svg("hub");$("#clipbtn").innerHTML=svg("clipboard");$("#clipbtn").classList.toggle("hide",!canAny("clip.use"));{const nb=$("#navback"),nf=$("#navfwd");if(nb!==NOWHERE&&nf!==NOWHERE){nb.innerHTML=svg("back",18);nf.innerHTML=svg("fwd",18);if(POP)$("#navbf").classList.add("hide");navNote()}}renderUpd();$("#deploybtn").innerHTML=svg("deploy",16)+"<span>Deployment</span>";
 const mob=mobileTabs(),navMap=Object.fromEntries(NAV);
 const navBtn=k=>`<button class="${mob.includes(k)?"":"desk"}" data-act="go" data-arg="${k}">${svg(k)}<span>${navMap[k]}</span>${k==="admin"?'<span class="badge hide" id="adminBadge"></span>':k==="transfers"?'<span class="badge hide" id="navactn"></span>':""}</button>`;
 const navHTML=NAV_GROUPS.map(([grp,keys])=>{const vis=keys.filter(navVisible);return vis.length?`<span class="navgrp">${esc(grp)}</span>`+vis.map(navBtn).join(""):""}).join("");
 $("#nav").innerHTML=navHTML+
  `<button class="mob" data-act="go" data-arg="more">${svg("more")}<span>More</span></button>
  ${guestLinksNavHTML()}
  ${sitesNav()}
  <div class="me"><div class="row nowrap" style="gap:10px"><span class="av" aria-hidden="true">${avatarInner(S.me.user,S.me.avatar)}</span><div class="grow" style="min-width:0"><b class="ell" style="display:block">${esc(S.me.user)}</b><span class="xs muted">${S.me.master?"Master":cap(S.me.role||"")}</span></div>
   <button class="btn icon ghost sm" data-act="go" data-arg="settings/account" title="Your account" aria-label="Your account">${svg("settings",16)}</button><button class="btn icon ghost sm" data-act="logout" title="Sign out" aria-label="Sign out">${svg("power",16)}</button></div></div>`;
 updateReach();updateBadges();renderPending();renderRelay();renderPair();renderConflicts();renderRejoin();if(!POP){renderShortcuts();restoreAddonWindows()}
 if(window.gsMount)gsMount(); // 0.9.2: search in the title bar
 clearInterval(clusTimer);if(CLUS_OPEN){clusRefresh(true);clusTimer=setInterval(()=>clusRefresh(),15000)}
 // in DSM's window: a link to the full web interface in its own tab (0.6.8)
 const fg=$("#fullgui");if(window.AT_BASE&&fg!==NOWHERE){const me=nodeById(S.me.node)||{};fg.href=`https://${location.hostname}:${me.port||47110}/`;fg.innerHTML=svg("link",16)+"<span>Full web interface</span>";fg.classList.remove("hide")}
 if(window.skinLayout&&SKIN.active)skinLayout()}
// ---------- sites (0.6.9) ----------
// Other sites this browser knows, above the signed-in user: one press opens the other
// site (its own address, its own sign-in). "Add site" saves another site's address.
function siteList(){let l=[];try{l=JSON.parse(localStorage.getItem("at_sites")||"[]")}catch(e){}
 const here=location.origin;if(S.me&&!l.some(x=>x.url===here)){l.unshift({url:here,name:S.me.site||"This cluster"});try{localStorage.setItem("at_sites",JSON.stringify(l))}catch(e){}}
 const me=l.find(x=>x.url===here);if(me&&S.me&&S.me.site&&me.name!==S.me.site){me.name=S.me.site;try{localStorage.setItem("at_sites",JSON.stringify(l))}catch(e){}}return l}
// ---------- Zero Account Tunnels toolbar indicator & Unlimited Guest Links nav button ----------
const isAndroidClient=()=>/ActionTunnelApp|Android/i.test(navigator.userAgent||"");
const isAdminUser=()=>!!(S.me&&(S.me.master||S.me.role==="admin"||can("users.manage","*")));
function guestLinksNavHTML(){
 if(!isAdminUser()||isAndroidClient()||window.AT_BASE)return"";
 return `<button class="desk" id="navguestlinks" data-act="guestLinksOpen" style="margin-top:auto;margin-bottom:4px" title="Unlimited duration guest links & safe-listed accounts (Chat & Voice)">${svg("link",16)}<span>Guest links</span><span class="badge hide" id="glBadge"></span></button>`;
}
async function pollTunnels(){
 try{const r=await api("/api/tunnels/status");S.tunnels=r.tunnels||[];renderTunnelBar()}catch(_){}
 if(isAdminUser()&&!isAndroidClient()){
  try{const g=await api("/api/guest/unlimited");const b=$("#glBadge");if(b!==NOWHERE&&b){const n=(g.links||[]).length+(g.accounts||[]).length;b.textContent=n;b.classList.toggle("hide",!n)}}catch(_){}
 }
}
function renderTunnelBar(){
 const b=$("#tunbtn");if(b===NOWHERE||!b)return;
 const ts=S.tunnels||[];
 if(!ts.length){b.classList.add("hide");return}
 b.classList.remove("hide");
 const svcs=[...new Set(ts.map(t=>t.serviceName||t.service))].join(", ");
 b.innerHTML=`<span class="dot on"></span><span>${ts.length} tunnel${ts.length===1?"":"s"}</span>`;
 b.title="Active Zero Account Tunnels: "+svcs+" (click to view or stop)";
}
ACT.tunnelsOpen=async()=>{
 await pollTunnels();
 const ts=S.tunnels||[];
 await dialog({title:"Active Zero Account Tunnels",cancel:"Close",wide:true,
  body:`<div id="tunlist">${ts.length?`<div class="col" style="gap:8px">${ts.map(t=>`<div class="row nowrap trow" style="gap:8px;background:var(--raised)"><span class="dot on"></span><div class="col grow" style="min-width:0;gap:2px"><div class="row" style="gap:6px"><b class="small">${esc(t.serviceName||t.service)}</b><span class="pill acc xs">${esc(t.providerName||t.provider)}</span>${t.nodeName?`<span class="xs muted">${esc(t.nodeName)}</span>`:""}</div><span class="mono xs ell">${esc(t.url)}</span></div><button type="button" class="btn sm ghost" data-tuncopy="${esc(t.url)}">Copy</button><button type="button" class="btn sm danger" data-tunstop="${esc(t.service)}" data-tunprov="${esc(t.provider)}" data-tunnode="${esc(t.node||"")}">Stop</button></div>`).join("")}</div>`:'<p class="small muted">No zero-account tunnels are currently active.</p>'}</div>`,
  init:d=>{
   d.querySelectorAll("[data-tuncopy]").forEach(b=>b.onclick=async e=>{e.preventDefault();try{await navigator.clipboard.writeText(b.dataset.tuncopy);toast("Copied tunnel URL")}catch(_){toast("Copy failed")}});
   d.querySelectorAll("[data-tunstop]").forEach(b=>b.onclick=async e=>{e.preventDefault();b.disabled=true;try{await api("/api/tunnels/stop","POST",{service:b.dataset.tunstop,provider:b.dataset.tunprov,node:b.dataset.tunnode});toast("Tunnel stopped");await pollTunnels();d.close()}catch(x){toast(x.message);b.disabled=false}});
  }});
};
ACT.guestLinksOpen=async()=>{
 if(!isAdminUser())return;
 const draw=async box=>{
  let r;try{r=await api("/api/guest/unlimited")}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
  const links=r.links||[],accs=r.accounts||[];
  box.innerHTML=`<p class="small muted">All unlimited duration guest links and safe-listed accounts for Chat and Voice. These logins only grant access to their respective activity, not Action Tunnel.</p>
   <h4 class="lbl" style="margin-top:10px">Unlimited duration links (${links.length})</h4>
   ${links.length?`<div class="col" style="gap:6px">${links.map(l=>`<div class="row nowrap trow" style="gap:8px;background:var(--raised)"><span class="pill acc xs">${esc(l.service==="chat"?"Chat":"Voice")}</span><div class="col grow" style="min-width:0"><span class="small ell">${esc(l.label||"Unlimited link")}${l.target?` <span class="xs muted">(${esc(l.target)})</span>`:""}</span><span class="xs muted">${[l.claimed?"Claimed by "+(l.claimedUser||"account"):"Unclaimed (first visitor creates login)",l.tunnel?"Zero-account tunnel":"","by "+l.by].filter(Boolean).map(esc).join(" · ")}</span></div><button type="button" class="btn sm danger" data-gldel="${esc(l.id)}" data-glsvc="${esc(l.service)}">Revoke</button></div>`).join("")}</div>`:'<p class="small muted">No unlimited duration links exist yet.</p>'}
   <h4 class="lbl" style="margin-top:14px">Safe-listed guest accounts (${accs.length})</h4>
   ${accs.length?`<div class="col" style="gap:6px">${accs.map(a=>`<div class="row nowrap trow" style="gap:8px;background:var(--raised)"><span class="pill good xs">${esc(a.service==="chat"?"Chat":"Voice")}</span><div class="col grow" style="min-width:0"><span class="small ell"><b>${esc(a.username)}</b>${a.label?" · "+esc(a.label):""}</span><span class="xs muted">${[a.chan||a.roomName||"",a.lastSeen?"last seen "+ago(a.lastSeen):"never signed in","by "+a.by].filter(Boolean).map(esc).join(" · ")}</span></div><button type="button" class="btn sm danger" data-glacc="${esc(a.id)}" data-glsvc="${esc(a.service)}">Remove</button></div>`).join("")}</div>`:'<p class="small muted">No safe-listed guest accounts yet.</p>'}`;
  box.querySelectorAll("[data-gldel]").forEach(b=>b.onclick=async e=>{e.preventDefault();if(!await confirmDo("Revoke this unlimited guest link?","Revoke",true))return;b.disabled=true;try{await api(`/api/guest/unlimited?service=${encodeURIComponent(b.dataset.glsvc)}&id=${encodeURIComponent(b.dataset.gldel)}`,"DELETE");draw(box);pollTunnels()}catch(x){toast(x.message);b.disabled=false}});
  box.querySelectorAll("[data-glacc]").forEach(b=>b.onclick=async e=>{e.preventDefault();if(!await confirmDo("Remove this guest account? They will lose access immediately.","Remove",true))return;b.disabled=true;try{await api(`/api/guest/unlimited?service=${encodeURIComponent(b.dataset.glsvc)}&account=${encodeURIComponent(b.dataset.glacc)}`,"DELETE");draw(box);pollTunnels()}catch(x){toast(x.message);b.disabled=false}});
 };
 await dialog({title:"Unlimited guest links & accounts",cancel:"Close",wide:true,body:'<div id="gllist"><p class="small muted"><span class="spin"></span> Loading…</p></div>',init:d=>draw(d.querySelector("#gllist"))});
};
function sitesNav(){if(window.AT_BASE)return`<div class="sites" style="border:0"></div>`;const l=siteList(),here=location.origin;
 return `<div class="sites" aria-label="Clusters"${isAdminUser()&&!isAndroidClient()?' style="margin-top:0"':''}><span class="lbl" style="padding:0 12px">CLUSTERS</span>${l.map((x,i)=>x.url===here?clusHereHTML(x)
  :`<div class="site"><button class="sitego" data-act="siteGo" data-arg="${i}" title="Open ${esc(x.name)} (${esc(x.url)})"><span class="dot"></span><span class="ell grow">${esc(x.name)}</span></button><button class="btn icon ghost sm sitex" data-act="siteDel" data-arg="${i}" title="Forget ${esc(x.name)}" aria-label="Forget ${esc(x.name)}">${svg("x",12)}</button></div>`).join("")}
  <button class="addsite" data-act="siteAdd">${svg("plus",16)}<span>Add cluster</span></button></div>`}
// ---------- cluster status in the side menu (0.9.2) ----------
// The cluster you are in is a button: it opens a list of every PC with its state (online,
// asleep, off, not answering), its role (Cluster Master, Secondary and how ready it is) and
// who is signed in to it (Windows and Linux sessions), and who is signed in to Action Tunnel.
// The choice to keep it open is remembered; while open it refreshes every 15 seconds.
IC.fwd='<path d="M9 6l6 6-6 6"/>';
IC.user='<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>';
IC.drop='<path d="M12 16V7M8 11l4-4 4 4"/><path d="M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"/>';
let CLUS_OPEN=false;try{CLUS_OPEN=localStorage.getItem("at_clus")==="1"}catch(e){}
let clusTimer=0,clusAt=0;
function clusDot(){const ns=(S.site&&S.site.nodes||[]).filter(n=>!n.staleOf),bad=ns.some(n=>n.relay&&!n.online),sr=S.site&&S.site.secReady;
 return bad||sr&&sr.level==="bad"?"warn":"on"}
function clusHereHTML(x){const ns=(S.site&&S.site.nodes||[]).filter(n=>!n.staleOf),on=ns.filter(n=>n.online).length;
 return `<div class="clus${CLUS_OPEN?" open":""}" id="clus"><button class="site on clusbtn" data-act="clusToggle" title="${esc(x.url)}" aria-expanded="${CLUS_OPEN}"><span class="dot ${clusDot()}"></span><span class="ell grow">${esc(x.name)}</span><span class="xs muted">${on}/${ns.length}</span><span class="chev">${svg("chev",14)}</span></button><div class="cluspanel" id="cluspanel">${CLUS_OPEN?clusPanelHTML():""}</div></div>`}
function secReadyLine(n,sr){if(!sr||sr.id!==n.id||sr.holding)return"";const t={ok:"Ready to take over",warn:"Can take over, with limits",bad:"Not ready to take over"}[sr.level]||"";
 return `<span class="xs ${sr.level==="ok"?"good":sr.level==="warn"?"warn":"crit"}" title="${esc((sr.checks||[]).filter(c=>c.level!=="ok").map(c=>c.text).join("\n")||"Every check passed")}">${t}</span>`}
function clusPanelHTML(){if(!S.site)return"";const sr=S.site.secReady;
 const ns=S.site.nodes.filter(n=>!n.staleOf).sort((a,b)=>(b.relay?2:0)+(sr&&sr.id===b.id?1:0)-((a.relay?2:0)+(sr&&sr.id===a.id?1:0))||(b.online?1:0)-(a.online?1:0)||a.name.localeCompare(b.name));
 const rows=ns.map(n=>{const m=S.metrics[n.id],st=n.online?["on","Online"]:notAnswering(n)?["warn","Seen, but not answering"]:["off",offLabel(n)+(n.lastSeen?" · seen "+ago(n.lastSeen):"")];
  const us=n.online&&m&&m.sys&&Array.isArray(m.sys.users)?m.sys.users.map(u=>typeof u==="string"?{user:u,state:"active"}:u).filter(u=>u.user):null;
  const uline=!n.online?"":us===null?(can("metrics.view",n.id)?`<span class="xs muted">…</span>`:""):us.length?us.map(u=>`<span class="cu${u.state==="active"?"":" idle"}" title="${esc(u.state==="disconnected"?"Signed in, disconnected (locked or switched away)":u.state==="active"?"Signed in, in use":"Signed in")}">${svg("user",11)}${esc(u.user)}</span>`).join(""):`<span class="xs muted">Nobody signed in</span>`;
  const role=n.relay?`<span class="pill acc xs">Master</span>`:sr&&sr.id===n.id?`<span class="pill xs">Secondary</span>`:"";
  return `<button class="crow" data-act="devInfo" data-arg="${esc(n.id)}"><span class="dot ${st[0]}"></span><span class="col grow" style="min-width:0;gap:1px;align-items:flex-start"><span class="row nowrap" style="gap:6px;width:100%"><b class="ell grow" style="text-align:left">${esc(n.name)}</b>${role}</span>
   <span class="xs muted ell" style="max-width:100%">${esc(st[1])}${n.online&&m&&m.cpu!=null?" · CPU "+Math.round(m.cpu)+"%":""}${n.online&&n.version?" · "+esc(n.version):""}</span>${secReadyLine(n,sr)}${uline?`<span class="cus">${uline}</span>`:""}</span></button>`}).join("");
 // who is signed in to Action Tunnel: browsers on this device, and phones active now
 const sess=[...new Set((S.site.webSessions||[]).filter(x=>x.expires*1000>Date.now()).map(x=>x.user))];
 const ph=(S.site.devices||[]).filter(d=>d.kind==="android"&&!d.staleOf&&d.online).map(d=>(d.owner||"")+" · "+d.name.split(" (")[0]);
 return rows+`<div class="cfoot"><span class="lbl">SIGNED IN TO ACTION TUNNEL</span>${sess.length?`<span class="xs">${svg("user",11)} ${sess.map(esc).join(", ")} <span class="muted">(on this device's web pages)</span></span>`:""}${ph.length?`<span class="xs">${svg("phone",11)} ${ph.map(esc).join(", ")}</span>`:""}${!sess.length&&!ph.length?`<span class="xs muted">Only you</span>`:""}</div>`}
async function clusRefresh(force){if(!CLUS_OPEN||!S.site||document.hidden)return;if(!force&&Date.now()-clusAt<14000)return;clusAt=Date.now();
 const ids=S.site.nodes.filter(n=>n.online&&!n.staleOf&&can("metrics.view",n.id)).map(n=>n.id);
 await Promise.all([refreshSite(),typeof fetchMetrics==="function"?fetchMetrics(ids):null]);clusDraw()}
function clusDraw(){const c=$("#clus");if(c===NOWHERE||!c)return;const p=c.querySelector("#cluspanel");if(p)p.innerHTML=CLUS_OPEN?clusPanelHTML():"";
 const d=c.querySelector(".clusbtn .dot");if(d)d.className="dot "+clusDot()}
ACT.clusToggle=()=>{CLUS_OPEN=!CLUS_OPEN;try{localStorage.setItem("at_clus",CLUS_OPEN?"1":"0")}catch(e){}const c=$("#clus");
 if(c&&c!==NOWHERE){c.classList.toggle("open",CLUS_OPEN);c.querySelector(".clusbtn").setAttribute("aria-expanded",CLUS_OPEN)}clusDraw();
 clearInterval(clusTimer);if(CLUS_OPEN){clusRefresh(true);clusTimer=setInterval(()=>clusRefresh(),15000)}};
ACT.siteGo=a=>{const x=siteList()[+a];if(x){const u=safeUrl(x.url+"/");if(u!=="#")location.href=u}};
ACT.siteDel=async a=>{const l=siteList(),x=l[+a];if(!x||!await confirmDo(`Forget <b>${esc(x.name)}</b> in this browser? Nothing changes on that cluster.`,"Forget"))return;l.splice(+a,1);try{localStorage.setItem("at_sites",JSON.stringify(l))}catch(e){}shell()};
ACT.siteAdd=async()=>{await dialog({title:"Add cluster",ok:"Save",body:`<p class="small">Another Action Tunnel cluster you use, such as a second home or the office. It is listed in the menu; pressing it opens that cluster, where you sign in with your account there.</p>`,
 fields:[{key:"name",label:"Name",required:true,placeholder:"e.g. Office"},{key:"url",label:"Address of one of its devices",required:true,placeholder:"office.example.com:47110 or 192.168.2.10:47110",wide:true}],
 onOk:async v=>{let u=v.url.trim();if(!/^https?:\/\//i.test(u))u="https://"+u;let o;try{o=new URL(u)}catch(e){throw new Error("That address is not valid")}if(!o.port&&o.protocol==="https:")o.port="47110";
  const url=o.origin;try{const c=new AbortController();setTimeout(()=>c.abort(),6000);await fetch(url+"/api/status",{mode:"no-cors",signal:c.signal})}catch(e){if(!await confirmDo(`${esc(url)} does not answer from here (or its certificate is not trusted yet). Save it anyway?`,"Save anyway"))return false}
  const l=siteList();if(l.some(x=>x.url===url))throw new Error("That cluster is already in the list");l.push({name:v.name.trim(),url});try{localStorage.setItem("at_sites",JSON.stringify(l))}catch(e){}shell();toast(v.name+" added")}})};
function updateReach(){const self=S.site.nodes.find(n=>n.self),relay=S.site.nodes.find(n=>n.relay);
 $("#reach").textContent=(self?"via "+self.name:"")+(relay&&!relay.self?" · relay "+relay.name:"")}
function updateBadges(){const b=$("#adminBadge");if(!b)return;api("/api/users").then(r=>{const n=r.users.filter(u=>u.status==="pending").length;b.textContent=n;b.classList.toggle("hide",!n)}).catch(()=>b.classList.add("hide"))}
async function refreshSite(){try{S.site=await api("/api/site");updateReach();renderPending();renderRelay();renderPair();renderUpd();renderConflicts();renderRejoin();clusDraw()}catch(e){}}
// the update button in the title bar (0.6.3): only while a device is behind the newest release
function verNewer(a,b){const x=(a||"").split(".").map(Number),y=(b||"").split(".").map(Number);for(let i=0;i<3;i++){if((x[i]||0)!==(y[i]||0))return (x[i]||0)>(y[i]||0)}return false}
// 0.8.0: the newest version is also the newest any device of the cluster runs, so a device left
// behind shows the button even when this one has not read the release list yet
function siteLatest(){if(!S.site)return"";let l=S.site.latest||"";(S.site.nodes||[]).forEach(n=>{if(n.version&&verNewer(n.version,l))l=n.version});return l}
function updPending(){const l=siteLatest();if(!l)return[];return S.site.nodes.filter(n=>n.version&&verNewer(l,n.version)&&can("devices.config",n.id))}
// 0.8.9: the item stays in the title bar when everything is up to date (a small refresh icon), so a
// new release can be looked for by hand instead of waiting for the hourly check
function renderUpd(){const b=$("#updbtn");if(!b||!S.site)return;const p=updPending(),l=siteLatest();
 if(p.length){b.className="btn sm warn";b.innerHTML=svg("down",16)+`<span>Update${p.length>1?" ("+p.length+")":""}</span>`;b.title="Updates available";b.setAttribute("aria-label",b.title);return}
 const me=nodeById(S.me&&S.me.node)||{};b.className="btn icon ghost";b.innerHTML=svg("refresh",18);b.title=`Action Tunnel ${l||me.version||""} · up to date. Check for a new release`.replace("  "," ");b.setAttribute("aria-label",b.title)}
let updChecked=0;
ACT.updAll=()=>{const p=updPending(),l=siteLatest();dialog({title:p.length?"Action Tunnel "+l+" is available":"Action Tunnel updates",cancel:"Close",
 body:(p.map(n=>`<div class="row between trow"><div><b>${esc(n.name)}</b><p class="xs muted">${esc(n.version)} → ${esc(l)}${n.online?"":" · asleep"}</p></div><button class="btn sm" type="button" data-act="devUpdate" data-arg="${esc(n.id)}">Update…</button></div>`).join("")||`<p class="good">Everything is up to date${l?" (newest release "+esc(l)+")":""}.</p>`)+
  `<p class="xs muted" id="updchk">${updChecked?"Checked "+ago(updChecked)+".":"New releases are looked for every hour. Check now to look at once."}</p>`,
 extra:`<button class="btn" type="button" id="updnow" title="Ask the update source for the newest release now">${svg("refresh",16)}Check now</button>`,
 init:d=>{const b=d.querySelector("#updnow");b.onclick=async e=>{e.preventDefault();b.disabled=true;const t=d.querySelector("#updchk");t.innerHTML='<span class="spin"></span> Checking…';
  try{const u=await api("/api/update/check");updChecked=Math.floor(Date.now()/1000);await refreshSite();if(u.error){t.className="xs crit";t.textContent=u.error;b.disabled=false;return}if(d.open)ACT.updAll()}
  catch(x){t.className="xs crit";t.textContent=x.message;b.disabled=false}}}})};
// The relay holder changed: phones and PCs outside the home reconnect through the new one.
function renderRelay(){const b=$("#relaybar"),c=S.site&&!S.site.stranded&&S.site.relayChange;let seen=0;try{seen=+localStorage.getItem("at_relay_seen")||0}catch(e){}
 const hb=S.site&&S.site.holdBack;let hbSeen="";try{hbSeen=sessionStorage.getItem("at_hb")||""}catch(e){}
 if((!c||c.time<=seen)&&hb&&hb.kind!=="settling"&&hb.kind!=="confirming"&&hbSeen!==hb.primary+hb.holder+hb.kind){b.classList.remove("hide");
  b.innerHTML=`${svg("warn",18)}<span class="grow"><b>${esc(hb.holderName)} is the Cluster Master, not ${esc(hb.primaryName)}</b> (since ${ago(hb.since)}): ${esc(hb.why)}.${hb.fix?" "+esc(hb.fix):""}</span><button class="btn sm" data-act="go" data-arg="settings/connection">Settings</button><button class="btn sm ghost" data-act="hbHide" data-arg="${esc(hb.primary+hb.holder+hb.kind)}">Hide</button>`;return}
 if(!c||c.time<=seen){b.classList.add("hide");return}
 b.classList.remove("hide");b.innerHTML=`${svg("warn",18)}<span class="grow"><b>Cluster Master changed: ${esc(c.fromName)} → ${esc(c.toName)}</b>, because ${esc(c.why)} (${ago(c.time)}). Connections from outside the home move to ${esc(c.toName)}; they may drop for a moment. If your router forwards the port by hand, point it at ${esc(c.toName)}.</span><button class="btn sm" data-act="relaySeen" data-arg="${esc(c.time)}">OK</button>`}
// the Cluster Master pair between two releases (pairupdate.go)
function renderPair(){const b=$("#pairbar"),u=S.site&&S.site.pairUpdate;let hide="";try{hide=sessionStorage.getItem("at_pu")||""}catch(e){}
 if(!u||u.key===hide){b.classList.add("hide");return}
 b.classList.remove("hide");b.innerHTML=`${svg("refresh",18)}<span class="grow">${esc(u.text)}</span><button class="btn sm ghost" data-act="puHide" data-arg="${esc(u.key)}">Hide</button>`}
ACT.puHide=a=>{try{sessionStorage.setItem("at_pu",a)}catch(e){}renderPair()};
// configurations that clash (0.6.5): another site on the network, devices that disagree on the
// relay holder, two devices wanting the same router port or internet name
function renderConflicts(){const b=$("#conflictbar"),l=(S.site&&S.site.conflicts)||[];let hide="";try{hide=sessionStorage.getItem("at_cf")||""}catch(e){}
 const key=l.map(c=>c.text).join("|");if(!l.length||key===hide){b.classList.add("hide");return}
 b.className="banner "+(l.some(c=>c.level==="bad")?"crit":"warn");b.innerHTML=`${svg("warn",18)}<span class="grow"><b>${l.length===1?"A configuration clashes":l.length+" configurations clash"}:</b> ${esc(l[0].text)}${l.length>1?` <span class="muted">(+${l.length-1} more)</span>`:""}</span><button class="btn sm" data-act="go" data-arg="map">Details</button><button class="btn sm ghost" data-act="cfHide">Hide</button>`}
ACT.cfHide=()=>{try{sessionStorage.setItem("at_cf",((S.site&&S.site.conflicts)||[]).map(c=>c.text).join("|"))}catch(e){}renderConflicts()};
ACT.hbHide=a=>{try{sessionStorage.setItem("at_hb",a)}catch(e){}renderRelay()};
ACT.relaySeen=a=>{try{localStorage.setItem("at_relay_seen",a)}catch(e){}renderRelay()};
// Rejoin (rejoin.go): a removed device says so and asks to be let back in; anyone who may
// pair devices answers the request, on whichever device they are using
let rejoinTimer=0;
function renderRejoin(){const b=$("#rejoinbar");if(!b||!S.site)return;const st=S.site.stranded,asks=S.site.rejoins||[];let h="";
 document.body.classList.toggle("oldcopy",!!st&&S.view!=="settings"&&S.view!=="admin"&&!cutoffShows());if(!st)S.oldCopy=false;
 const page=cutoffShows(),shown=document.getElementById("cutoff");
 if(page!==!!shown&&!POP&&S.view==="home"){route();return}
 if(st){const j=st.rejoin||{},busy=j.state==="waiting"||j.state==="joining";
  if(shown)cutoffDraw(shown);
  else h+=`<div class="banner crit">${svg("warn",18)}<span class="grow"><b>The other devices of ${esc(S.site.site)} refuse this one.</b> What you see here is an old copy${st.lastSync?", last synced "+esc(when(st.lastSync)):""}.${st.clock?" This device's clock looks wrong: set the time first.":st.why==="refused"?"":" It was removed from the cluster."}${busy?` Approve the request on any other device, signed in as an administrator. Check that it shows the code <b class="mono">${esc(j.code)}</b>.`:""}${j.message?" "+esc(j.message):""}</span><button class="btn sm ghost" data-act="cutoffPage">Details</button>${busy?'<button class="btn sm ghost" data-act="rejoinCancel">Cancel</button>':st.clock||!can("devices.pair")?"":'<button class="btn sm pri" data-act="rejoinStart">Ask to rejoin</button>'}</div>`;
  clearTimeout(rejoinTimer);if(busy)rejoinTimer=setTimeout(refreshSite,3000)}
 h+=asks.map(r=>`<div class="banner warn">${svg("warn",18)}<span class="grow"><b>${esc(r.name)} asks to rejoin</b> (from ${esc(r.ip)}${r.version?", version "+esc(r.version):""}). Approve only if it shows the code <b class="mono">${esc(r.code)}</b>.${r.revoked?" A Master Recovery revoked it: approve only if you still have this device.":""}</span><button class="btn sm pri" data-act="rejoinApprove" data-arg="${esc(r.id)}">Approve</button><button class="btn sm ghost" data-act="rejoinDeny" data-arg="${esc(r.id)}">Deny</button></div>`).join("");
 b.classList.toggle("hide",!h);if(b.dataset.h!==h){b.dataset.h=h;b.innerHTML=h}}
// 1.0.9: the page a cut-off device shows in place of Home, until its old copy is asked for
const cutoffShows=()=>!!(S.site&&S.site.stranded&&S.view==="home"&&!S.oldCopy&&!POP);
// the steps of a request to rejoin, with the code both screens show
function rejoinSteps(j,ver){const joining=j.state==="joining",found=joining||j.reached;
 const step=(on,done,t)=>`<li class="${done?"good":on?"":"muted"}">${done?"✓":on?'<span class="spin"></span>':"○"} ${t}</li>`;
 return `<p class="small">Approve the request on any other device, signed in as an administrator. Check that it shows this code:</p><div class="bigcode mono">${esc(j.code)}</div>
 <ul class="steps small">${step(false,true,"Running version "+esc(ver))}${step(!found,found,found?"A device of the cluster has the request":"Looking for the cluster")}${step(found&&!joining,joining,"An administrator approves")}${step(joining,false,"Join with a new identity and restart")}</ul>
 ${j.until?`<p class="xs muted">The request ends at ${esc(new Date(j.until*1000).toLocaleTimeString([],{hour:"numeric",minute:"2-digit"}))}.</p>`:""}${j.message?`<p class="small muted">${esc(j.message)}</p>`:""}`}
const ANSWERS={none:"No answer",refused:"Refused this device",removed:"Refused: removed",revoked:"Refused: revoked"};
function cutoffDraw(el){const s=S.site,st=s.stranded,j=st.rejoin||{},busy=j.state==="waiting"||j.state==="joining",me=s.nodes.find(n=>n.self)||{};
 const why=st.why==="revoked"?"A Master Recovery revoked it.":st.why==="removed"?"It was removed from the cluster.":"They no longer accept it.";
 const h=`<div class="banner crit">${svg("warn",18)}<span class="grow"><b>The other devices of ${esc(s.site)} refuse this one.</b> ${why} What the app would show is an old copy, so shared services are paused here until a device accepts it again.${st.clock?" <b>This device's clock looks wrong: set the time first.</b>":""}</span></div>
 <section class="card">${busy?`<h3>Asking to rejoin</h3>${rejoinSteps(j,me.version)}<div class="row"><button class="btn ghost" data-act="rejoinCancel">Cancel request</button></div>`
  :`<div class="row">${can("devices.pair")&&!st.clock?'<button class="btn pri" data-act="rejoinStart">Ask to rejoin</button>':""}<button class="btn" data-act="cutoffOld">View old copy</button></div>${can("devices.pair")?"":'<p class="small muted">Sign in as an administrator to ask to rejoin.</p>'}${j.message?`<p class="small muted">${esc(j.message)}</p>`:""}`}</section>
 <section class="card"><h3>This device</h3><dl class="kv"><dt>Name</dt><dd>${esc(me.name)}</dd><dt>Version</dt><dd>${esc(me.version)}</dd><dt>Certificate</dt><dd class="mono">${esc((me.fp||"").slice(0,16))}…</dd><dt>Last successful sync</dt><dd>${when(st.lastSync)?esc(when(st.lastSync)):"Not known"}</dd><dt>Refused since</dt><dd>${esc(when(st.since))}</dd><dt>Clock</dt><dd>${st.clock?'<span class="crit">Differs from the others</span>':"Agrees with the others"}</dd></dl></section>
 <section class="card"><h3>What each device answered</h3>${st.peers.map(p=>`<div class="row between trow"><b>${esc(p.name)}</b><span class="small ${p.answer==="none"?"muted":"crit"}">${esc(ANSWERS[p.answer]||p.answer)}${p.at?" · "+ago(p.at):""}</span></div>`).join("")||'<p class="small muted">No other device is listed.</p>'}</section>
 <section class="card"><h3>Paused on this device</h3><ul class="small"><li>VPN, voice and chat</li><li>File Drop, the front door and router port mappings</li><li>The Cluster Master role</li></ul><p class="small muted">Signing in here still works, and your files are untouched.</p></section>
 <div class="row">${can("users.manage")?`<button class="btn" data-act="diagLogs">${svg("download",16)}Download logs</button>`:""}<button class="btn" data-act="go" data-arg="settings/updates">Check for updates</button>${can("users.manage")?'<button class="btn danger" data-act="leave" data-arg="0">Leave and erase the old copy</button>':""}</div>`;
 if(el.dataset.h!==h){el.dataset.h=h;el.innerHTML=h}}
ACT.cutoffOld=()=>{S.oldCopy=true;route()};
ACT.cutoffPage=()=>{S.oldCopy=false;if(S.view==="home")route();else location.hash="#/home"};
ACT.rejoinStart=async()=>{try{await api("/api/rejoin/start","POST",{})}catch(e){toast(e.message,7000)}refreshSite()};
ACT.rejoinCancel=async()=>{try{await api("/api/rejoin/cancel","POST",{})}catch(e){toast(e.message,7000)}refreshSite()};
async function rejoinAnswer(id,what){const r=(S.site.rejoins||[]).find(x=>x.id===id);if(!r)return;
 if(what==="approve"&&!await confirmDo(`Let <b>${esc(r.name)}</b> back into the cluster? Its screen must show the code <b class="mono">${esc(r.code)}</b>.`,"Approve"))return;
 try{await api("/api/rejoin/"+what,"POST",{id,code:r.code});toast(what==="approve"?r.name+" is joining.":"Request denied.",6000)}catch(e){toast(e.message,7000)}refreshSite()}
ACT.rejoinApprove=id=>rejoinAnswer(id,"approve");
ACT.rejoinDeny=id=>rejoinAnswer(id,"deny");
// the setup screen of a device that already dropped its old copy
async function rejoinSetup(a,st){const box=a.querySelector("#rejoinbox");if(!box)return;
 const call=async extra=>{const i=box.querySelector("[name=code]");const r=await fetch("/api/setup/rejoin",{method:"POST",headers:{"X-AT":"1","Content-Type":"application/json"},body:JSON.stringify(Object.assign({code:i?i.value:box.dataset.code||""},extra))});
  const j=await r.json();if(!r.ok)throw new Error(j.error||"Request failed");if(i)box.dataset.code=i.value;return j};
 const draw=j=>{const busy=j.state==="waiting"||j.state==="joining";
  const f=st.former,rev=f.why==="revoked";
  box.innerHTML=`<b>${rev?"This device was revoked by a Master Recovery":"This device was removed from "+esc(f.site)}</b><span class="small muted">${f.at?esc(when(f.at))+(f.by?", run on "+esc(f.by):"")+". ":""}It no longer belongs to ${esc(f.site)}.</span>
  <div class="row" style="align-items:flex-start;gap:24px"><div class="small"><b>Closed on this device</b><ul><li>Everyone was signed out</li><li>Sign-in and pairing are off</li><li>Remote access with cluster accounts is off</li><li>VPN, voice, chat and port mappings are stopped</li></ul></div><div class="small"><b>Still yours</b><ul><li>Your files are untouched</li><li>The computer itself works as before</li><li>Its name, shared folders and settings are kept</li></ul></div></div>
  ${busy?rejoinSteps(j,st.version):st.local?"":codeField(st)}${!busy&&j.message?`<span class="small muted">${esc(j.message)}</span>`:""}<div class="row"><button class="btn ${busy?"ghost":"pri"}" type="button">${busy?"Cancel request":"Ask to rejoin"}</button>${st.local?'<a class="btn" href="/api/setup/logs" download="ActionTunnel-logs.zip">Download logs</a>':""}</div><p class="crit small"></p>`;
  box.querySelector("button").onclick=async()=>{try{draw(await call(busy?{cancel:true}:{}));if(!busy)poll()}catch(e){box.querySelector(".crit").textContent=e.message}}};
 const poll=()=>{clearTimeout(rejoinTimer);rejoinTimer=setTimeout(async()=>{if(!box.isConnected)return;
  try{const s=await fetch("/api/status").then(r=>r.json());if(!s.setup)return boot();const j=await call({status:true});draw(j);if(j.state==="waiting"||j.state==="joining")poll()}catch(e){poll()}},3000)};
 const j=st.former.rejoin||{};draw(j);if(j.state==="waiting"||j.state==="joining")poll()}
function nodeById(id){return S.site&&S.site.nodes.find(n=>n.id===id)}
function nodeName(id){const n=nodeById(id);if(n)return n.name;const g=S.site&&S.site.gone;return g&&id&&id in g?(g[id]?g[id]+" (removed)":"Removed device"):id}
function setNode(id){S.node=id;try{sessionStorage.setItem("at_node",id);localStorage.setItem("at_node",id)}catch(e){}}
// 0.9.3: with more than one device on offer the chips are drawn as tabs, and the rest of
// the page below them is put in a bordered panel (dtabWatch) like a tabbed window.
function nodeChips(filter){const ns=S.site.nodes.filter(n=>!filter||filter(n));
 return `<div class="chips${ns.length>1?" dtabs":""}" role="group" aria-label="Device">${ns.map(n=>`<button class="chip" data-act="pick" data-arg="${esc(n.id)}" aria-pressed="${n.id===S.node}" title="${esc(nodeState(n))}"><span class="dot ${n.online?"on":notAnswering(n)?"warn":"off"}"></span>${esc(n.name)}${S.view==="monitor"&&n.pawnio==="missing"?`<span class="warn" aria-label="No PawnIO">${svg("warn",14)}</span>`:""}</button>`).join("")}</div>`}
// a device that sends signs of life but does not accept connections
function dtabWrap(V){{const d=V.querySelector(".dtabs"),p=d&&d.querySelector('[aria-pressed="true"]');if(p&&d.scrollWidth>d.clientWidth)d.scrollLeft=p.offsetLeft-d.offsetLeft-8}const k=[...V.children],i=k.findIndex(c=>c.classList.contains("dtabs"));if(i<0)return;
 const rest=k.slice(i+1);if(!rest.length||rest.length===1&&rest[0].classList.contains("dpanel"))return;
 let p=rest.find(c=>c.classList.contains("dpanel"));if(!p){p=document.createElement("div");p.className="dpanel";k[i].after(p)}
 rest.forEach(c=>{if(c!==p)p.appendChild(c)})}
function dtabWatch(){const V=document.getElementById("view");if(!V||V._dtab)return;V._dtab=new MutationObserver(()=>dtabWrap(V));V._dtab.observe(V,{childList:true});dtabWrap(V)}
const notAnswering=n=>!n.online&&n.seen&&n.answering===false;
// 0.7.4: why a device is offline, as it said before leaving; "Status unknown" when it went quiet
const OFFL={shutdown:"Shut down",sleep:"Asleep",restart:"Restarting",stopped:"Service stopped",unknown:"Status unknown (???)"};
const offLabel=n=>n.refused?"Refuses this device":(n.off&&n.off!=="unknown"&&OFFL[n.off])||(n.wake==="ready"||n.wake==="sleep-only"?"Asleep":OFFL.unknown); // 0.7.6: a quiet PC that can be woken is called asleep
function nodeState(n){return n.refused?"Refuses this device":n.online?(n.link?"Online, away from home":"Online"):notAnswering(n)?(n.atHome===false?"Away from home, can't be reached":"Seen, but not answering"):offLabel(n)+(n.lastSeen?", last seen "+ago(n.lastSeen):"")}
// explains "not answering", with what to check on the device
ACT.notAnsweringInfo=a=>{const n=nodeById(a)||{};
 if(n.atHome===false)return dialog({title:(n.name||"Device")+" is away from home",cancel:"Close",body:`<p class="small">${esc(n.name)} sends signs of life (last ${ago(n.lastSeen)}). It is on another network, such as a hotspot, so it can reach home but nothing at home can connect in to it.</p>
 <p class="small">It normally opens its own link to the Cluster Master within a minute, and is then reached from home with nothing to set up.</p>
 <p class="small"><b>If it stays like this</b></p><ul class="small"><li>Update Action Tunnel on it.</li><li>On ${esc(n.name)}, set Settings › Connection to <b>Through the Cluster Master</b> or <b>Direct</b>.</li></ul>`});
 dialog({title:(n.name||"Device")+" is not answering",cancel:"Close",body:`<p class="small">${esc(n.name)} sends signs of life (last ${ago(n.lastSeen)}), but connections to it fail. Until it answers, it is shown as offline and nothing is sent to it.</p>
 <p class="small"><b>Usual causes</b></p><ul class="small">${n.netWarn?`<li><b>${esc(n.netWarn)}</b></li>`:""}<li>It has just woken up and the service is still starting. Wait a minute.</li><li>Another firewall or antivirus blocks TCP port ${esc(n.port||47110)}.</li><li>Its address changed (DHCP) and the old one is still cached. Admin › Devices › its entry › reconnect, or restart the service there.</li></ul>
 <p class="xs muted">The service's log is at C:\\ProgramData\\ActionTunnel\\actiontunnel.log on Windows, or <span class="mono">journalctl -u actiontunnel</span> on Linux.</p>`})};
const head=(t,sub,right)=>`<div class="ph"><div><h2>${esc(t)}</h2>${sub?`<p class="muted small">${sub}</p>`:""}</div><div class="row">${right||""}</div></div>`;
const tabs=(list,cur,act)=>`<div class="tabs" role="tablist">${list.map(t=>`<button role="tab" aria-selected="${t[0]===cur}" data-act="${esc(act||"tab")}" data-arg="${esc(t[0])}">${esc(t[1])}${t[2]!=null&&typeof t[2]!=="boolean"?` <span class="pill">${esc(t[2])}</span>`:""}</button>`).join("")}</div>`;

// ---------- router ----------
const VIEWS={};
// 0.9.3: these tabs hold lists, tables, grids or panes, so they widen with the window
// instead of stopping at 1240 px; forms (Settings, Deployment, VPN, Wake on LAN) stay compact.
const WIDE_VIEWS=["home","monitor","tasks","files","cloud","backups","remote","shortcuts","transfers","tools","activities","connectors","admin","map"];
function go(v){location.hash="#/"+v}
function route(){
 const raw=(location.hash||"#/home").slice(2),qi=raw.indexOf("?"),pathPart=qi<0?raw:raw.slice(0,qi),qPart=qi<0?"":raw.slice(qi+1);
 let h=pathPart.split("/");
 if(POP){
  // a pop-out stays on its own route. A link or tab that changes the hash is either a tab of
  // this window (remembered in POP.sub) or another page, which opens in the main window.
  if(!/^#\/pop\//.test(location.hash||"#/pop/")){history.replaceState(history.state,"","#/pop/"+POP.key);
   if(h[0]!==POP.kind){popMain(raw);return}
   POP.sub=h.slice(1).join("/")}
  popShell();h=[POP.kind].concat(POP.sub?POP.sub.split("/"):[]);if(POP.arg&&S.node!==POP.arg&&nodeById(POP.arg))S.node=POP.arg}
 S.view=h[0]||"home";S.sub=h.slice(1).join("/");
 if(!POP&&qPart){const qn=new URLSearchParams(qPart).get("node");if(qn&&nodeById(qn)){S.node=qn;try{sessionStorage.setItem("at_node",qn)}catch(e){}}}
 // 0.7.4: opening a tab starts on an online device: this one if it is up, else the first one up
 if(!POP&&!/(^|&)at=/.test(qPart)&&S.view!==S.lastView&&S.site&&S.site.nodes){const cur=nodeById(S.node);if(!cur||!cur.online){const me=nodeById(S.me&&S.me.node),on=me&&me.online?me:S.site.nodes.find(n=>n.online);if(on)S.node=on.id}}
 S.lastView=S.view;
 document.body.classList.toggle("vwide",WIDE_VIEWS.includes(S.view)); // 0.9.3: tabs with lists and grids use the whole window
 S.timers.forEach(clearInterval);S.timers=[];S.gen++;
 if(S.view!=="files"&&S.view!=="xfer"&&S.view!=="folder"&&typeof xfThumbClearAll==="function")xfThumbClearAll();
 const top=S.view==="more"?"more":S.view,mob=mobileTabs();
 $$("#nav button[data-act=go]").forEach(b=>{const on=b.dataset.arg===top||(top==="more"&&b.dataset.arg==="more")||(!mob.includes(top)&&b.dataset.arg==="more"&&innerWidth<=820&&b.classList.contains("mob"));on?b.setAttribute("aria-current","page"):b.removeAttribute("aria-current")});
 const V=$("#view");dtabWatch();const f=VIEWS[S.view];if(!f){V.innerHTML=head("Not found");return}
 document.body.classList.toggle("oldcopy",!!(S.site&&S.site.stranded)&&S.view!=="settings"&&S.view!=="admin"&&!cutoffShows());
 if(cutoffShows()){V.innerHTML=head("Cut off")+'<div id="cutoff" class="col"></div>';cutoffDraw($("#cutoff"));renderRejoin();return}
 const gone=document.getElementById("cutoff");if(gone)gone.remove();
 if(window.skinRoute&&skinRoute(V)){const mw=document.querySelector(".mainwrap");if(mw)mw.scrollTop=0;return} // 1.0: a skin's board
 try{f(V)}catch(e){V.innerHTML=`<div class="banner crit">${esc(e.message)}</div>`;console.error(e)}
 if(POP)popHoist(V);
 if(S.site&&S.site.stranded){renderRelay();renderRejoin()} // the banner follows the page shown
 const mw=document.querySelector(".mainwrap");if(mw)mw.scrollTop=0}
// 1.0: back and forward buttons in the title bar. The browser keeps the real history, so the
// buttons, Alt+Left/Right and a mouse's back button all agree. Each history entry is stamped with
// its place (history.state.atn) and the pages are listed per window (sessionStorage), only to
// grey out a button with nowhere to go and to name the page in its tooltip.
const NAVH={l:[],i:-1};try{const o=JSON.parse(sessionStorage.getItem("at_navh")||"null");if(o&&Array.isArray(o.l)){NAVH.l=o.l;NAVH.i=o.i}}catch(e){}
function navNote(){const h=location.hash||"#/home";if(/^#\/recover/.test(h))return;const st=history.state;
 if(st&&typeof st.atn==="number"&&st.atn>=0){NAVH.i=st.atn;if(NAVH.l.length<=st.atn)NAVH.l.length=st.atn+1;NAVH.l[st.atn]=h}
 else{NAVH.i++;NAVH.l=NAVH.l.slice(0,NAVH.i);NAVH.l[NAVH.i]=h;try{history.replaceState(Object.assign({},st||{},{atn:NAVH.i}),"")}catch(e){}}
 try{sessionStorage.setItem("at_navh",JSON.stringify(NAVH))}catch(e){}navBtns()}
// a page's title for the buttons' tooltips: "Back to Files", "Forward to Settings › Theme"
function navTitle(h){if(!h)return"";const p=h.replace(/^#\//,"").split("?")[0].split("/"),m=Object.fromEntries(NAV);let t=m[p[0]]||(p[0]==="map"?"Network map":p[0]==="more"?"More":cap(p[0]||"home"));
 if(p[1])t+=" › "+cap(decodeURIComponent(p[1]).replace(/[-_]/g," "));return t}
function navBtns(){const b=document.getElementById("navback"),f=document.getElementById("navfwd");if(!b||!f)return;
 const cb=NAVH.i>0,cf=NAVH.i<NAVH.l.length-1;b.disabled=!cb;f.disabled=!cf;
 b.title=cb?"Back to "+navTitle(NAVH.l[NAVH.i-1])+" (Alt+Left)":"Back";f.title=cf?"Forward to "+navTitle(NAVH.l[NAVH.i+1])+" (Alt+Right)":"Forward"}
ACT.navBack=()=>{if(NAVH.i>0)history.back()};
ACT.navFwd=()=>{if(NAVH.i<NAVH.l.length-1)history.forward()};
// a dialog belongs to the page it was opened on: Back (or any other move) cancels it. One with no
// way to cancel stays.
const showModal0=HTMLDialogElement.prototype.showModal;
HTMLDialogElement.prototype.showModal=function(){this.atHash=location.hash;return showModal0.call(this)};
function closeLeftDialogs(){[...document.querySelectorAll("dialog[open]")].reverse().forEach(d=>{if(d.atHash===undefined||d.atHash===location.hash)return;const b=d.querySelector("[data-close],[data-x]");if(b)b.click()})}
addEventListener("hashchange",()=>{closeLeftDialogs();if(/^#\/recover\/?$/.test(location.hash)){boot();return}navNote();if(S.me)route()});
function every(ms,f){f();S.timers.push(setInterval(f,ms))}
// liveFor: true while the view that started a request is still the one on screen (0.7.1)
function liveFor(g){return g===S.gen}

VIEWS.more=V=>{const mob=typeof skinOn==="function"&&skinOn()&&SKIN.cur.layout.pin&&innerWidth>820?SKIN.cur.layout.pin:mobileTabs();V.innerHTML=head("More","",`<button class="btn sm" data-act="mobileBarEdit">Customize bottom bar</button>`)+`${NAV_GROUPS.map(([grp,keys])=>{const vis=keys.filter(k=>!mob.includes(k)&&navVisible(k));return vis.length?`<h3 class="moregrp">${esc(grp)}</h3><div class="card">${vis.map(k=>NAV.find(n=>n[0]===k)).filter(Boolean).map(n=>`<button class="btn" style="justify-content:flex-start;min-height:52px" data-act="go" data-arg="${n[0]}">${svg(n[0])}${n[1]}</button>`).join("")}</div>`:""}).join("")}<div class="card"><button class="btn" style="justify-content:flex-start;min-height:52px" data-act="logout">${svg("lock")}Sign out</button></div>`};
ACT.mobileBarEdit=async()=>{const cur=mobileTabs(),opts=NAV.filter(n=>navVisible(n[0]));
 await dialog({title:"Customize bottom bar",ok:"Save",body:`<p class="small muted">Choose up to 4 tabs to pin to the bottom bar on phones. The rest stay in More.</p><div class="chips">${opts.map(([k,l])=>`<label class="chip"><input type="checkbox" data-mob="${esc(k)}" ${cur.includes(k)?"checked":""}> ${esc(l)}</label>`).join("")}</div>`,
  onOk:(_,d)=>{const picked=[...d.querySelectorAll("[data-mob]:checked")].map(i=>i.dataset.mob);if(!picked.length)throw new Error("Pick at least one tab");if(picked.length>4)throw new Error("Choose at most 4 tabs");try{localStorage.setItem("at_mobile_tabs",JSON.stringify(picked))}catch(e){}shell();route()}})};

// ---------- notifications ----------
// Critical events (0.6.5): an administrator sees each one as a popup on whichever device they
// use. It stays until it is dismissed, then fades away. Dismissed ones are remembered.
function noteAction(n){const nd=(S.site&&S.site.nodes||[]).find(x=>x.name===n.node||x.id===n.node),nq=nd?"?node="+encodeURIComponent(nd.id):"";
 switch(n.type){case"unexpected_wake":return nd?["See what can wake it",wakePath(nd.id)]:null;case"memory":return ["Open Task Manager","tasks"+nq];case"temp":case"cpu":case"fan":case"disk_free":return ["Open Monitor","monitor"+nq];case"transfer":return ["Open Transfers","transfers"];case"website_human":return ["Open Backups › Websites","backups/websites"];case"offline":case"online":return ["Network map","map"];case"crash":return ["Open Logs","tools/logs"+nq];default:return null}}
function critPopups(notes){if(!S.me||!(S.me.master||S.me.role==="admin"||can("users.manage","*")))return;
 let seen=[];try{seen=JSON.parse(localStorage.getItem("at_crit")||"[]")}catch(e){}
 const fresh=(notes||[]).filter(n=>n.level==="critical"&&!seen.includes(n.id)&&Date.now()/1000-n.t<7*86400);if(!fresh.length)return;
 let box=document.getElementById("critpop");if(!box){box=document.createElement("div");box.id="critpop";box.setAttribute("role","alertdialog");box.setAttribute("aria-live","assertive");document.body.appendChild(box)}
 fresh.forEach(n=>{if(box.querySelector(`[data-crit="${CSS.escape(n.id)}"]`))return;const nd=(S.site&&S.site.nodes||[]).find(x=>x.name===n.node||x.id===n.node),na=noteAction(n);
  box.insertAdjacentHTML("beforeend",`<div class="critc" data-crit="${esc(n.id)}"><div class="row nowrap" style="gap:10px;align-items:flex-start"><span class="crit">${svg("warn",22)}</span><div class="grow"><p class="xs" style="letter-spacing:.06em;color:var(--crit);font-weight:700">CRITICAL · ${esc(n.node||"")} · ${ago(n.t)}</p><b>${esc(n.title)}</b><p class="small" style="margin-top:4px">${esc(n.body)}</p></div></div>
   <div class="row" style="justify-content:flex-end;gap:8px;margin-top:10px">${na?`<button class="btn sm" data-act="go" data-arg="${esc(na[1])}">${esc(na[0])}</button>`:""}${nd?`<button class="btn sm" data-act="diagLogs" data-arg="${esc(nd.id)}">${svg("download",14)}Download logs</button>`:""}<button class="btn sm" data-critack="${esc(n.id)}" title="Hide this alert and its repeats on all your devices until it changes">${svg("check",14)}Acknowledge</button><button class="btn sm pri" data-critok="${esc(n.id)}">Dismiss</button></div></div>`)});
 box.onclick=e=>{const ak=e.target.closest("[data-critack]");if(ak){const n=(S.notes||[]).find(x=>x.id===ak.dataset.critack);
   box.querySelectorAll(".critc").forEach(c=>{const m=(S.notes||[]).find(x=>x.id===c.dataset.crit);if(c.dataset.crit===ak.dataset.critack||(n&&m&&m.key===n.key)){c.classList.add("gone");setTimeout(()=>{c.remove();if(!box.children.length)box.remove()},600)}});
   if(n)ackNote(n);return}
  const b=e.target.closest("[data-critok]");if(!b)return;const id=b.dataset.critok,c=b.closest(".critc");
  try{const l=JSON.parse(localStorage.getItem("at_crit")||"[]");l.push(id);localStorage.setItem("at_crit",JSON.stringify(l.slice(-200)))}catch(err){}
  c.classList.add("gone");setTimeout(()=>{c.remove();if(!box.children.length)box.remove()},600)}}
// Acknowledge (0.8.6): hides an alert and every repeat of it for this account, on all its
// devices and apps, until the alert changes (another version, another error). The server
// keeps the list; "Show again" undoes it.
async function ackNote(n){S.notes=(S.notes||[]).filter(x=>x.key!==n.key);pollBell();
 try{await api("/api/notifications/ack","POST",{key:n.key,type:n.type,node:n.node,title:n.title,body:n.body,level:n.level});toast("Acknowledged. Its repeats stay hidden on all your devices until it changes.")}catch(err){toast(err.message)}}
function pollBell(){const n=(S.notes||[]).filter(x=>x.t>S.notesSeen).length;const b=$("#bell");if(b)b.innerHTML=svg("bell")+(n?`<span class="pill acc" style="position:absolute;margin:-18px 0 0 18px;padding:0 6px">${n}</span>`:"")}
async function pollNotes(){try{const r=await api("/api/notifications");S.notes=r.notes;S.acked=r.acked||[];critPopups(r.notes);notePopups(r.notes);const n=r.notes.filter(x=>x.t>S.notesSeen).length;
 $("#bell").innerHTML=svg("bell")+(n?`<span class="pill acc" style="position:absolute;margin:-18px 0 0 18px;padding:0 6px">${n}</span>`:"")}catch(e){}}
async function showNotes(){const l=S.notes||[];S.notesSeen=Math.floor(Date.now()/1000);try{localStorage.setItem("at_seen",S.notesSeen)}catch(e){}pollNotes();
 const item=n=>{const na=noteAction(n);return `<div class="check" data-note="${esc(n.id)}"><span class="ico ${n.level==="warning"||n.level==="critical"?"warn":"acc"}">${svg(n.level==="info"?"bell":"warn",16)}</span><div class="grow"><b>${esc(n.title)}</b><p class="small">${esc(n.body)}</p><p class="xs muted">${esc(nodeName(n.node)||n.node)} · ${ago(n.t)}${na?` · <a href="#/${esc(na[1])}" data-act="go" data-arg="${esc(na[1])}">${esc(na[0])}</a>`:""}</p></div>${n.key?`<button class="btn icon ghost sm" type="button" data-ack="${esc(n.id)}" title="Acknowledge: hide this alert and its repeats on all your devices until it changes" aria-label="Acknowledge">${svg("check",14)}</button>`:""}<button class="btn icon ghost sm" type="button" data-dismiss="${esc(n.id)}" title="Dismiss" aria-label="Dismiss">${svg("x",14)}</button></div>`};
 const ackItem=k=>`<div class="check" data-ackd="${esc(k.key)}"><span class="ico muted">${svg("check",16)}</span><div class="grow"><b>${esc(k.title)}</b><p class="small">${esc(k.body)}</p><p class="xs muted">${esc(nodeName(k.node)||k.node)} · acknowledged ${ago(k.t)}${k.repeats?` · repeated ${k.repeats}× since, last ${ago(k.last)}`:""}</p></div><button class="btn sm ghost" type="button" data-unack="${esc(k.key)}">Show again</button></div>`;
 const acked=S.acked||[];
 dialog({title:"Notifications",body:`<div id="notel">${l.length?l.map(item).join(""):'<p class="empty">Nothing new.</p>'}</div>${acked.length?`<details style="margin-top:12px"><summary class="small muted">Acknowledged (${acked.length})</summary><div id="ackl">${acked.map(ackItem).join("")}</div></details>`:""}`,cancel:"Close",extra:l.length?`<button class="btn" type="button" id="noteclr">Clear all</button>`:"",
  init:d=>{const empty=()=>{if(!d.querySelector("[data-note]")){d.querySelector("#notel").innerHTML='<p class="empty">Nothing new.</p>';const c=d.querySelector("#noteclr");if(c)c.remove()}};
   d.querySelectorAll("[data-ack]").forEach(b=>b.onclick=async e=>{e.preventDefault();const n=(S.notes||[]).find(x=>x.id===b.dataset.ack);if(!n)return;
    d.querySelectorAll("[data-note]").forEach(x=>{const m=(S.notes||[]).find(y=>y.id===x.dataset.note);if(m&&m.key===n.key)x.remove()});await ackNote(n);empty()});
   d.querySelectorAll("[data-unack]").forEach(b=>b.onclick=async e=>{e.preventDefault();b.closest("[data-ackd]").remove();S.acked=(S.acked||[]).filter(x=>x.key!==b.dataset.unack);
    try{await api("/api/notifications/ack","POST",{unack:b.dataset.unack});toast("Shown again.");pollNotes()}catch(err){toast(err.message)}});
   d.querySelectorAll("[data-dismiss]").forEach(b=>b.onclick=async e=>{e.preventDefault();const id=b.dataset.dismiss;b.closest("[data-note]").remove();S.notes=(S.notes||[]).filter(x=>x.id!==id);empty();try{await api("/api/notifications/read","POST",{ids:[id]})}catch(err){toast(err.message)}});
   const c=d.querySelector("#noteclr");if(c)c.onclick=async e=>{e.preventDefault();d.querySelectorAll("[data-note]").forEach(x=>x.remove());S.notes=[];empty();try{await api("/api/notifications/read","POST",{all:true})}catch(err){toast(err.message)}}}})}

// ---------- global events ----------
document.addEventListener("click",async e=>{
 const b=e.target.closest("[data-act]");if(!b)return;const act=b.dataset.act,arg=b.dataset.arg;
 if(b.tagName==="A")e.preventDefault();
 try{
  if(act==="go"){const dg=b.closest("#dlg");if(dg&&dg.open)dg.close();go(arg)}
  else if(act==="logout"){await api("/api/logout","POST",{});S.me=null;boot()}
  else if(act==="pwreset")resetScreen($("#auth"),S.status);
  else if(act==="tologin")loginScreen($("#auth"),S.status);
  else if(act==="setupnew")setupScreen($("#auth"),S.status,1);
  else if(act==="setupback")setupScreen($("#auth"),S.status);
  else if(act==="setupjoin"){clearInterval(S.siteScan);setupScreen($("#auth"),S.status,"join",{addrs:[arg],site:b.dataset.name||""})}
  else if(act==="setuprestore")setupScreen($("#auth"),S.status,"restore");
  else if(act==="notes")showNotes();
  else if(act==="pick"){S.phone=null;setNode(arg);go(S.view+(S.sub?"/"+S.sub:"")+"?node="+encodeURIComponent(arg))}
  else if(ACT[act])await busy(b,()=>ACT[act](arg,b,e));
 }catch(err){toast(err.message,5000)}
});
// busy (0.6.8): while an action runs, its button turns into a spinner in the theme's colour.
// While the action waits for a dialog to be answered nothing spins; when the button was
// redrawn meanwhile, a spinner shows in the corner instead.
let busyN=0;
function ringOn(on){let r=document.getElementById("busyring");if(on&&!r){r=document.createElement("div");r.id="busyring";r.setAttribute("aria-hidden","true");document.body.appendChild(r)}else if(!on&&r)r.remove()}
async function busy(b,f){const t0=Date.now();let ring=false;
 const tick=()=>{const d=document.querySelector("dialog[open]"),waiting=d&&!d.contains(b),show=!waiting&&Date.now()-t0>180;
  b.classList.toggle("busy",show&&b.isConnected);if(show&&b.isConnected)b.setAttribute("aria-busy","true");
  const r=show&&!b.isConnected&&Date.now()-t0<20000;if(r!==ring){ring=r;busyN+=r?1:-1;ringOn(busyN>0)}};
 const iv=setInterval(tick,100);
 try{return await f()}finally{clearInterval(iv);b.classList.remove("busy");b.removeAttribute("aria-busy");if(ring){busyN--;ringOn(busyN>0)}}}
// the same for actions started from code (api calls a page waits on)
async function withBusy(f){busyN++;ringOn(true);try{return await f()}finally{busyN--;ringOn(busyN>0)}}
document.addEventListener("change",e=>{const t=e.target.closest("[data-change]");if(t&&ACT[t.dataset.change])Promise.resolve(ACT[t.dataset.change](t.value,t,e)).catch(err=>toast(err.message))});
document.addEventListener("input",e=>{const t=e.target.closest("[data-input]");if(t&&ACT[t.dataset.input])ACT[t.dataset.input](t.value,t,e)});

// ---------- shared actions ----------
async function powerMenu(nodeId){const n=nodeById(nodeId);const acts=[["sleep","Sleep","power.sleep"],["hibernate","Hibernate","power.sleep"],["restart","Restart","power.restart"],["shutdown","Shut down","power.restart"],["lock","Lock","power.lock"],["signout","Sign out the desktop user","power.lock"],["displayoff","Turn the display off","power.lock"]].filter(a=>can(a[2],nodeId));
 if(!acts.length){toast("Your account has no power permissions on this device");return}
 const r=await dialog({title:"Power · "+n.name,fields:[{key:"action",label:"Action",type:"select",options:acts.map(a=>[a[0],a[1]])},{key:"delay",label:"Delay (minutes)",type:"number",value:0,min:0},
  {key:"when",label:"When",type:"select",options:[["","Now (or after the delay)"],["transfers","When all copies have finished"]]},{key:"force",label:"Skip the countdown shown to whoever is using the PC",type:"check"}],ok:"Hold to send",hold:true,
  body:`<p class="small muted">Hold the button for 1 second to send.</p>`});
 if(!r)return;let close;
 if(r.action==="sleep"||r.action==="hibernate"){const g=await sleepGuard(nodeId,r.action,r.when);if(g===null)return;if(g&&g.close.length){close=g.close;r.force=true}}
 await sendPower(nodeId,{action:r.action,delay:(+r.delay||0)*60,when:r.when,force:r.force,close});toast("Sent to "+n.name)}
ACT.power=a=>powerMenu(a);
// 0.10.0: check live sleep blockers (and any recent ignored sleep) before sleeping,
// and let an admin close the apps that hold the PC awake. false: nothing to say, null: cancelled, else {close}.
async function sleepGuard(nid,action,when){let r;try{r=await withBusy(()=>api("/api/power/sleepcheck?live=1",undefined,undefined,nid))}catch(e){return false}
 if(!r)return false;const n=nodeById(nid),name=n?n.name:"the device",ig=r.ignored,hs=r.holders||[];
 // blocks: stops a sleep someone asks for. Other power requests only stop the idle timer (the
 // PC ends them when told to sleep), so they are not mentioned unless the last sleep failed.
 const hard=hs.filter(h=>h.blocks&&!(when==="transfers"&&h.kind==="copies"));
 const busy=hs.filter(h=>/^(copies|viewer|remote)$/.test(h.kind)&&!(when==="transfers"&&h.kind==="copies"));
 if(!ig&&!hard.length&&!busy.length)return false;
 const list=ig||hard.length?hs:busy;
 const kind={app:"App",service:"Service",driver:"Driver",remote:"Remote session",viewer:"Screen viewer",copies:"Copies",system:"Windows"};
 const closable=r.admin&&(ig||hard.length)?hs.filter(h=>h.closable):[];
 const canSleep=hard.every(h=>closable.includes(h));
 const v=await dialog({title:(PW_ACT[action]||"Sleep")+(hard.length?" blocked · ":ig?" may be ignored · ":" · ")+name,
  body:`${hard.length?`<p class="small">${esc(name)} is being kept awake right now:</p>`:ig?`<p class="small">${esc(name)} did not go to sleep the last time (${esc(ago(ig.t))}, asked by ${esc(ig.by||"someone")}), so this may not work either.</p>${list.length?'<p class="small"><b>Keeping it awake now:</b></p>':""}`:`<p class="small">${esc(name)} is in use. Sleeping interrupts:</p>`}${list.length?`<ul class="small" style="margin:4px 0 8px 18px">${list.map(h=>`<li><span class="muted">${esc(kind[h.kind]||h.kind)}:</span> ${esc(h.name)}${h.reason?` <span class="muted">(${esc(h.reason)})</span>`:""}</li>`).join("")}</ul>`:`<p class="small muted">${esc(r.why||"")}</p>`}${!canSleep?`<p class="xs muted">${r.admin?"These cannot be closed from here.":"An admin can close them before sleeping."}</p>`:""}${canSleep?`<p class="xs muted">Hold the button for 1 second.</p>`:""}`,
  fields:closable.map((h,i)=>({key:"c"+i,label:"Close "+h.name+" first, then sleep at once",type:"check"})),
  cancel:canSleep?"Cancel":"OK",ok:canSleep?"Hold to "+(action==="hibernate"?"hibernate":"sleep"):"",hold:canSleep});
 if(!v)return null;return {close:closable.filter((h,i)=>v["c"+i]).map(h=>h.name)}}
ACT.sleep=async a=>{const n=nodeById(a);const g=await sleepGuard(a,"sleep");if(g===null)return;
 if(g){await sendPower(a,{action:"sleep",close:g.close,force:g.close.length>0});toast(g.close.length?"Closed "+g.close.join(", ")+"; "+n.name+" is going to sleep":n.name+" is going to sleep");return}
 if(await dialog({title:"Sleep",body:`<p>Put <b>${esc(n.name)}</b> to sleep? Hold the button for 1 second.</p>`,ok:"Hold to sleep",hold:true})){await sendPower(a,{action:"sleep"});toast(n.name+" is going to sleep")}};
ACT.wake=async a=>{const r=await api("/api/wake","POST",{id:a});toast("Wake sent by "+(r.senders||[]).join(", ")+". "+(r.typical||"Waiting for it to come online…"),8000);
 const lim=Math.max(90,(r.avg||0)*2+30),t0=Date.now(),id=setInterval(async()=>{await refreshSite();const n=nodeById(a);if(n&&n.online){clearInterval(id);toast(n.name+" is online after "+Math.round((Date.now()-t0)/1000)+" s");route()}else if(Date.now()-t0>lim*1000){clearInterval(id);toast("No response after "+lim+" seconds. Check the Wake-on-LAN readiness of that device.",7000)}},5000)};
// 0.10.0: the Waking pill counts down the device's usual wake time
function wakeCd(at,avg){if(!avg)return"Waking…";const left=Math.round(avg-(Date.now()/1000-at));return left>0?"Waking… "+Math.floor(left/60)+":"+String(left%60).padStart(2,"0"):"Waking… any moment"}
function wakePill(n,cls){const w=n&&n.waking;if(!w||w.state!=="waking")return"";const avg=w.avg||n.wakeAvg||0;
 return `<span class="${cls||"pill warn xs"}" data-wakecd="${w.at}" data-wakeavg="${avg}" title="Wake-up ${esc(w.by||"")}, ${ago(w.at)}${avg?". Usually takes about "+avg+" s":""}">${wakeCd(w.at,avg)}</span>`}
setInterval(()=>document.querySelectorAll("[data-wakecd]").forEach(el=>{el.textContent=wakeCd(+el.dataset.wakecd,+el.dataset.wakeavg)}),1000);
// ---------- the cancel prompt on a PC, as a pill beside its name ----------
S.prompts={};
const PP_WORD={shutdown:"Turning off",sleep:"Going Zzz",hibernate:"Going Zzz",restart:"Restarting",signout:"Signing out"};
function ppText(p){const w=PP_WORD[p.action]||"Power action";if(p.stage==="message")return w+": on hold";const left=Math.max(0,Math.round((p.end-Date.now())/1000));return w+": "+Math.floor(left/60)+":"+String(left%60).padStart(2,"0")}
function promptPill(id){const p=S.prompts[id];return `<span class="pill warn xs num" data-pprompt="${esc(id)}" title="Its screen asks whoever is there, who can cancel"${p?"":" hidden"}>${p?esc(ppText(p)):""}</span>`}
function ppPaint(){document.querySelectorAll("[data-pprompt]").forEach(el=>{const p=S.prompts[el.dataset.pprompt];el.hidden=!p;if(p)el.textContent=ppText(p)})}
async function ppPoll(){if(!S.me||!S.site||document.hidden)return;try{const r=await api("/api/power/prompts");const m={};for(const[id,p]of Object.entries(r.prompts||{}))m[id]={action:p.action,stage:p.stage,end:Date.now()+p.left*1000};S.prompts=m}catch(e){S.prompts={}}ppPaint()}
let ppAt=0;setInterval(()=>{if(!S.live||Date.now()-ppAt>60000){ppAt=Date.now();ppPoll()}},3000);setInterval(ppPaint,1000);
// why a device is offline, beside its name (as on the phone app)
function offPill(n){if(n.online||(n.waking&&(n.waking.state==="waking"||n.waking.state==="failed")))return"";const t=notAnswering(n)?"Not answering":offLabel(n);
 return `<span class="pill ${t==="Asleep"||t==="Restarting"?"warn":"crit"} xs" title="${esc(nodeState(n))}">${esc(t)}</span>`}
// ---------- wake-ups nobody asked for, and the power history ----------
// a wake-up by a scheduled task or wake timer links to where it is changed or disabled
const wakePath=id=>"tools/wol?node="+encodeURIComponent(id)+"&at=wake";
const wakeWinText=w=>w?`<div class="xs muted mono" style="white-space:pre-line;overflow-wrap:anywhere;margin-top:4px">powercfg /lastwake\n${esc(w)}</div>`:"";
const wakeLink=id=>can("metrics.view",id)?`<a href="#/${esc(wakePath(id))}" data-act="go" data-arg="${esc(wakePath(id))}">See what can wake it</a>`:"";
function wokeBanners(){const seen=(S.prefs&&S.prefs.wakeSeen)||{};return (S.site.nodes||[]).filter(n=>n.woke&&!(seen[n.id]>=n.woke.t)).map(n=>`<div class="banner warn" style="flex-wrap:wrap"><span>${svg("warn",18)}</span><div class="grow" style="flex:1 1 220px"><b>${esc(n.name)} woke up by itself</b><div class="small">${esc(n.woke.msg||"")} <span class="muted">${esc(ago(n.woke.t))}</span></div><div class="small">${wakeLink(n.id)}${wakeWinText(n.woke.win)}</div></div><button class="btn sm" data-act="powerHistory" data-arg="${esc(n.id)}">History</button><button class="btn sm ghost" data-act="wokeSeen" data-arg="${esc(n.id)}">Dismiss</button></div>`).join("")}
ACT.wokeSeen=async a=>{const n=nodeById(a);if(!n||!n.woke)return;S.prefs.wakeSeen=Object.assign({},S.prefs.wakeSeen,{[a]:n.woke.t});await savePrefs();route()};
const PL_RESULT={blocked:"Blocked",ignored:"Did not happen",cancelled:"Cancelled",failed:"Failed",woke:"Woke by itself"};
ACT.powerHistory=async id=>{const r=await api("/api/power/history?node="+encodeURIComponent(id));const n=nodeById(id),es=r.entries||[];
 const d=$("#dlg");if(d!==NOWHERE&&d.open)d.close();
 await dialog({title:"Power history · "+(n?n.name:id),cancel:"Close",wide:true,body:es.length?`<div class="col" style="gap:0">${es.map(e=>`<div class="trow"><div class="row between nowrap" style="gap:8px"><b class="small">${esc(e.action==="wake"?"Wake":PW_ACT[e.action]||e.action)} <span class="pill ${e.result==="failed"?"crit":"warn"} xs">${esc(PL_RESULT[e.result]||e.result)}</span></b><span class="xs muted" style="white-space:nowrap">${esc(when(e.t))}</span></div>${e.holders&&e.holders.length?`<ul class="small" style="margin:4px 0 0 18px">${e.holders.map(h=>`<li><b>${esc(h.name)}</b>${h.reason?` <span class="muted">(${esc(h.reason)})</span>`:""}</li>`).join("")}</ul>`:`<div class="small">${esc(e.msg||"")}</div>${e.result==="woke"?`<div class="small">${wakeLink(id)}</div>${wakeWinText(e.win)}`:""}`}${e.by?`<div class="xs muted">Asked by ${esc(e.by)}</div>`:""}</div>`).join("")}</div>`:'<p class="small muted">Nothing yet: every request has been followed, and every wake-up was asked for.</p>'})};
ACT.cancelpower=async a=>{await api("/api/power","POST",{action:"cancel"},a);toast("Pending action cancelled");pwWatch(a)};
// ---------- power status (0.7.0) ----------
// Every power action sent from here is followed in a small panel in the corner: the delay,
// the wait for copies, the countdown shown on the PC (with its time left), the person there
// writing an answer, then done, failed or cancelled. When the person at the PC cancels with
// a message, this window shows it as a popup (the notification is sent as well).
try{S.cid=localStorage.getItem("at_cid")||("c"+Math.random().toString(36).slice(2,12));localStorage.setItem("at_cid",S.cid)}catch(e){S.cid="c"+Math.random().toString(36).slice(2,12)}
const PWW={};
async function sendPower(nodeId,body){const r=await api("/api/power","POST",Object.assign({client:S.cid},body),nodeId);pwWatch(nodeId,r&&r.pending);return r}
function pwWatch(nid,pending){PWW[nid]=Object.assign(PWW[nid]||{},{t0:Date.now(),id:pending?pending.id:(PWW[nid]||{}).id,action:pending?pending.action:(PWW[nid]||{}).action,st:pending?{pending}:(PWW[nid]||{}).st,done:0,miss:0});
 if(!S.pwT)S.pwT=setInterval(pwPoll,2000);pwPoll()}
const PW_ACT={sleep:"Sleep",hibernate:"Hibernate",restart:"Restart",shutdown:"Shut down",lock:"Lock",signout:"Sign out",displayoff:"Display off"};
async function pwPoll(){const ids=Object.keys(PWW);if(!ids.length){clearInterval(S.pwT);S.pwT=0;pwDraw();return}
 await Promise.all(ids.map(async nid=>{const w=PWW[nid];if(w.done&&Date.now()-w.done>(w.out&&w.out.state==="ignored"?60000:15000)){delete PWW[nid];return}if(w.done)return;
  try{const r=await api("/api/power",undefined,undefined,nid);w.miss=0;w.st=r;w.skew=Date.now()/1000-r.now;
   const l=r.last;if(!r.pending&&l&&(w.id?l.id===w.id:l.t>=w.t0/1000-(w.skew||0)-5)&&l.state==="done"&&(l.action==="sleep"||l.action==="hibernate")&&Date.now()-w.t0<120000){w.st={pending:{stage:"sleeping",action:l.action}};w.action=l.action}
   else if(!r.pending&&l&&(w.id?l.id===w.id:l.t>=w.t0/1000-(w.skew||0)-5)){w.done=Date.now();w.out=l;if(l.state==="cancelled"&&l.msg&&!/^cancelled by /.test(l.msg))pwPopup(nid,l)}
   else if(!r.pending&&!l&&Date.now()-w.t0>8000){w.done=Date.now();w.out={state:"gone"}}}
  catch(e){w.miss++;// the device went to sleep or is restarting: that is the action working
   if(w.miss>=2&&w.st&&(w.st.pending||{}).stage){w.done=Date.now();w.out={state:"done",action:w.action}}else if(w.miss>=4){w.done=Date.now();w.out={state:"failed",msg:e.message}}}}));
 pwDraw()}
function pwDraw(){let el=document.getElementById("pwstat");const ids=Object.keys(PWW);if(!ids.length){if(el)el.remove();return}
 if(!el){el=document.createElement("div");el.id="pwstat";el.setAttribute("role","status");el.setAttribute("aria-live","polite");document.body.appendChild(el)}
 const mmss=s=>{s=Math.max(0,Math.round(s));return Math.floor(s/60)+":"+String(s%60).padStart(2,"0")};
 el.innerHTML=ids.map(nid=>{const w=PWW[nid],n=nodeById(nid),name=n?n.name:nid,p=(w.st||{}).pending,act=PW_ACT[(p||w.out||{}).action||w.action]||"Power action",now=Date.now()/1000-(w.skew||0);let line="",cls="",cancel=false;
  if(w.out){const o=w.out;cls=o.state==="done"?"good":o.state==="failed"?"crit":"warn";
   line=esc(o.state==="done"?(o.action==="lock"?"Locked":o.action==="displayoff"?"Display turned off":o.action==="signout"?"Signed out":"Sent: "+name+(o.action==="restart"?" is restarting":o.action==="shutdown"?" is shutting down":" is going to sleep")):o.state==="failed"?"Failed: "+(o.msg||""):o.state==="ignored"?(o.action==="shutdown"?"Did not shut down. ":o.action==="restart"?"Did not restart. ":"Did not go to sleep. ")+(o.msg||""):o.state==="gone"?"No action pending":"Cancelled"+(o.msg?(/^cancelled by /.test(o.msg)?" ("+o.msg.slice(10)+")":": “"+o.msg+"”"):" at the PC"))}
  else if(p){cancel=p.stage!=="sleeping";const left=p.until?p.until-now:0;
   line=p.stage==="countdown"?`Countdown on ${esc(name)}: ${mmss(left)} left`:p.stage==="message"?`Someone at ${esc(name)} is writing an answer…`:p.stage==="transfers"?"Waiting for the copies to finish":p.stage==="sleeping"?`Waiting for ${esc(name)} to go to sleep…`:p.at&&p.at>now?`In ${mmss(p.at-now)} (at ${new Date(p.at*1000).toLocaleTimeString([],Object.assign({hour:"2-digit",minute:"2-digit"},hc()))})`:"Starting…";
   if(p.stage==="countdown"&&p.until){const tot=Math.max(1,p.until-((w.cdStart)||(w.cdStart=now)));line+=`<span class="pwbar"><i style="width:${Math.min(100,100*left/tot)}%"></i></span>`}}
  else line='<span class="spin"></span> Sending…';
  return `<div class="pwrow"><span class="${cls||"acc"}">${svg("power",18)}</span><div class="grow"><b class="small">${esc(act)} · ${esc(name)}</b><div class="xs ${cls?cls:"muted"}">${line}</div></div>${cancel&&can("power.sleep",nid)?`<button class="btn sm" data-act="cancelpower" data-arg="${esc(nid)}">Cancel</button>`:""}<button class="btn icon ghost sm" data-pwx="${esc(nid)}" aria-label="Hide">${svg("x",14)}</button></div>`}).join("");
 el.onclick=e=>{const x=e.target.closest("[data-pwx]");if(x){delete PWW[x.dataset.pwx];pwDraw()}}}
const PW_SHOWN=new Set(),PW_Q=[];
function pwDrain(){if(!PW_Q.length)return;const d=$("#dlg");if(d!==NOWHERE&&(d.open||d._res))return;const [nid,o]=PW_Q.shift();pwShow(nid,o)}
function pwPopup(nid,o){const key=o.id||o.noteId;if(PW_SHOWN.has(key))return;PW_SHOWN.add(key);if(o.noteId)PW_SHOWN.add(o.noteId);
 const d=$("#dlg");if(d!==NOWHERE&&(d.open||d._res)){PW_Q.push([nid,o]);return}
 pwShow(nid,o)}
function pwShow(nid,o){const n=nodeById(nid),name=n?n.name:(o.node||"the device");
 dialog({title:(PW_ACT[o.action]||"Power action")+" cancelled · "+name,cancel:"OK",body:`<div class="row nowrap" style="gap:12px;align-items:flex-start"><span class="warn">${svg("power",28)}</span><div><p>Someone at <b>${esc(name)}</b> cancelled it${o.msg?" and wrote:":"."}</p>${o.msg?`<blockquote class="pwmsg">${esc(o.msg)}</blockquote>`:""}<p class="xs muted">${new Date((o.t||Date.now()/1000)*1000).toLocaleTimeString()}</p></div></div>`,
  extra:n&&can("power.sleep",n.id)?`<button class="btn" type="button" id="pwagain">Send again…</button>`:"",
  init:d=>{const b=d.querySelector("#pwagain");if(b)b.onclick=()=>{d.close();powerMenu(n.id)}}})}
// notes that answer this window (its power actions) pop up too, for ones it no longer watches
function notePopups(notes){if((notes||[]).some(x=>x.type==="website_human"&&x.client&&x.client===S.cid&&Date.now()/1000-x.t<900)&&typeof pollActivity==="function")pollActivity();
 (notes||[]).filter(x=>x.type==="power_cancelled"&&x.client&&x.client===S.cid&&Date.now()/1000-x.t<3600).forEach(x=>{if(PW_SHOWN.has(x.id))return;let seen=[];try{seen=JSON.parse(localStorage.getItem("at_pwseen")||"[]")}catch(e){}if(seen.includes(x.id))return;
 try{localStorage.setItem("at_pwseen",JSON.stringify(seen.concat(x.id).slice(-100)))}catch(e){}const m=/wrote: "([\s\S]*)"$/.exec(x.body||"");const nd=(S.site&&S.site.nodes||[]).find(y=>y.name===x.node);
 if(nd&&PWW[nd.id]&&PWW[nd.id].out)return;pwPopup(nd?nd.id:"",{noteId:x.id,id:x.id,action:(/: (\w+) cancelled$/.exec(x.title)||[])[1],msg:m?m[1]:"",t:x.t,node:x.node})})}
ACT.tab=a=>{location.hash="#/"+S.view+"/"+a};
ACT.toggleAdv=async()=>{S.adv=!S.adv;try{localStorage.setItem("at_adv",S.adv?"1":"0")}catch(e){}route()};
async function savePrefs(){try{await api("/api/me/prefs","POST",{layout:S.prefs})}catch(e){toast(e.message)}}
ACT.pendApply=a=>applyPending(a);
ACT.pendDiscard=async a=>{if(!await confirmDo("Discard the staged changes? The current values stay.","Discard"))return;await api("/api/node/apply","POST",{discard:true},a);await refreshSite();toast("Changes discarded");route()};

// ---------- remote desktop ----------
// 0.7.8: straight to one way in, from its own button (port 3389: Remote Desktop, 5900: VNC)
ACT.rdpKind=(a,b)=>ACT.rdp(a,b&&b.dataset.port);
ACT.rdp=async(id,kind)=>{const n=nodeById(id);
 const r=kind?{port:String(kind)}:await dialog({title:"Remote desktop · "+n.name,fields:[{key:"port",label:"Connect with",type:"select",value:hasRtc(n)?"rtc":n.os==="windows"?"3389":"5900",options:(hasRtc(n)?[["rtc","Screen in this window (WebRTC, nothing to install)"]]:[]).concat([["3389","Windows Remote Desktop"],["5900","VNC"]])}],
  body:'<p class="small">The connection travels inside Action Tunnel, encrypted, through the device you are connected to. Nothing is opened on your router.</p>',ok:"Connect"});
 if(!r)return;
 if(r.port==="rtc"){await ACT.rtcOpen(id);return}
 if(r.port==="5900"&&vncCanEmbed()){await vncWeb(n);return}
 if(!S.status.local){await rdpElsewhere();return}
 let t0={at:0,viewers:0};if(r.port==="5900"&&n.vnc&&n.vnc.builtin){try{const b=(await api("/api/vnc/builtin",undefined,undefined,id)).state;t0={at:(b.last||{}).at||0,viewers:b.viewers||0}}catch(e){}}
 const o=await api("/api/rdp/open","POST",{node:id,port:+r.port,mode:r.port==="5900"&&n.vnc&&n.vnc.builtin&&typeof vncMode==="function"?vncMode(n):""});
 const wv=window.chrome&&window.chrome.webview;
 if(wv&&o.port&&r.port==="3389"){wv.postMessage("rdp:"+o.address);toast("Opening Remote Desktop to "+n.name+"…",5000);return}
 // 0.7.9: VNC connects by itself where a VNC viewer is installed (the Windows app finds it).
 // 0.8.9: a server that signs in only with a user name and password (a Raspberry Pi's wayvnc,
 // RSA-AES or VeNCrypt) is opened in TigerVNC or RealVNC Viewer: TightVNC Viewer can't sign in
 const uo=r.port==="5900"&&!!(n.vnc&&n.vnc.auth==="user");
 if(wv&&o.port&&r.port==="5900"){const got=await new Promise(ok=>{const rid=String(++WVCLIP.n);WVCLIP.w[rid]=ok;wv.postMessage("vnc:"+rid+":"+o.address+(uo?":u":""));setTimeout(()=>{if(WVCLIP.w[rid]){delete WVCLIP.w[rid];ok("")}},6000)});
  if(got==="ok"){toast("Opening VNC to "+n.name+"…",5000);if(n.vnc&&n.vnc.builtin)vncWatch(n,o.address,t0);return}}
 const url=URL.createObjectURL(new Blob([o.rdp],{type:"application/x-rdp"}));
 try{await dialog({title:"Remote desktop · "+n.name,cancel:"Done",body:`<p class="small">${r.port==="3389"?`Open the connection file, or start Remote Desktop Connection (mstsc) and connect to:`:`Point your VNC viewer at:`}</p>${copyField("Address",o.address,o.address)}
  ${r.port==="3389"?`<a class="btn pri" id="rdpdl" download="${esc(n.name)}.rdp" href="${esc(safeUrl(url))}" style="align-self:flex-start">Download the connection file</a>`:`${wv?`<button class="btn pri" type="button" id="vncpick" style="align-self:flex-start">Choose VNC viewer…</button>`:`<a class="btn pri" href="vnc://${esc(o.address)}" style="align-self:flex-start">Open in my VNC viewer</a>`}${uo?`<p class="xs muted">${esc(n.name)} signs in with its user name and password (${esc((n.vnc&&n.vnc.server)||"VNC")}), which TightVNC Viewer and UltraVNC can't do. Install <a href="https://github.com/TigerVNC/tigervnc/releases" target="_blank" rel="noopener noreferrer">TigerVNC Viewer</a> (not TigerVNC Server) or <a href="https://www.realvnc.com/en/connect/download/viewer/" target="_blank" rel="noopener noreferrer">RealVNC Viewer</a>; they open by themselves once installed.</p>`:`<p class="xs muted">No VNC viewer was found on this PC. TightVNC Viewer, TigerVNC Viewer, RealVNC Viewer and UltraVNC open by themselves once installed.</p>`}`}<p class="xs muted">The address works on this PC only, while Action Tunnel runs. It closes after 15 minutes without a connection.</p>`,
  init:d=>{const a=d.querySelector("#rdpdl");if(a)a.addEventListener("click",()=>setTimeout(()=>URL.revokeObjectURL(url),60000),{once:true});
   const vp=d.querySelector("#vncpick");if(vp&&wv)vp.onclick=async()=>{const got=await new Promise(ok=>{const rid=String(++WVCLIP.n);WVCLIP.w[rid]=ok;wv.postMessage("win:pickvnc:"+rid+":"+o.address);setTimeout(()=>{if(WVCLIP.w[rid]){delete WVCLIP.w[rid];ok("")}},60000)});if(got==="ok"){toast("Opening VNC to "+n.name+"…",5000);const dlg=$("#dlg");if(dlg!==NOWHERE&&dlg.open)dlg.close()}}}})}
 finally{setTimeout(()=>URL.revokeObjectURL(url),60000)}};
// after 1.0.5: status.local only says whether this page came from this computer's own
// service (localhost), not whether the computer is in the cluster: a cluster PC that browses
// another device's address is offered its own page, where remote desktop can start
async function rdpElsewhere(){const phone=/Android|iPhone|iPad|iPod/i.test(navigator.userAgent),url="https://localhost:"+((S.status&&S.status.port)||47110)+"/"+location.hash;
 await dialog({title:"Remote desktop",cancel:"Close",body:phone?`<p class="small">Start remote desktop from the Action Tunnel Android app, or from a PC.</p>`:`<p class="small">Remote Desktop starts from the Action Tunnel page of the computer you are sitting at. This page came over the network, from <b>${esc((S.status&&S.status.name)||"another device")}</b>.</p><p class="small">If Action Tunnel is installed on this computer, open its own page, sign in and connect from there:</p><a class="btn pri" href="${esc(url)}" target="_blank" rel="noopener" style="align-self:flex-start">Open this computer's Action Tunnel</a><p class="xs muted">The browser may warn about the certificate the first time. If nothing answers, Action Tunnel is not running on this computer.</p>`})}
// after 1.0.4: the Windows app only knows it started a VNC viewer. Action Tunnel VNC on the
// device says when a viewer arrived and got the screen, or why not; without either in 15 s
// the viewer never connected (closed, waiting behind this window, or asking something).
// A device still on 1.0.4 reports no last connection, only how many viewers it has
async function vncWatch(n,addr,prev){const wv=window.chrome&&window.chrome.webview;
 for(let i=0;i<10;i++){await new Promise(ok=>setTimeout(ok,1500));let b;try{b=(await api("/api/vnc/builtin",undefined,undefined,n.id)).state}catch(e){continue}
  if(b&&(b.viewers||0)>prev.viewers){toast("VNC connected to "+n.name,4000);return}
  const l=b&&b.last;if(!l||l.at===prev.at)continue;
  if(l.shown){toast("VNC connected to "+n.name,4000);return}
  if(l.error){await dialog({title:"VNC to "+n.name,cancel:"Close",body:`<p class="small crit">${esc(l.error)}</p>`});return}}
 await dialog({title:"VNC to "+n.name,cancel:"Close",body:`<p class="small">A VNC viewer was started on this PC, but nothing reached ${esc(n.name)} in 15 seconds. Look for its window (it may be behind this one, or asking a question), or open another viewer at this address:</p>${copyField("Address",addr,addr)}${wv?`<button class="btn pri" type="button" id="vncpick2" style="align-self:flex-start">Choose VNC viewer…</button>`:""}<p class="xs muted">No password is needed. Any viewer works: TigerVNC, RealVNC Viewer, TightVNC, UltraVNC.</p>`,
  init:d=>{const vp=d.querySelector("#vncpick2");if(vp&&wv)vp.onclick=async()=>{const got=await new Promise(ok=>{const rid=String(++WVCLIP.n);WVCLIP.w[rid]=ok;wv.postMessage("win:pickvnc:"+rid+":"+addr);setTimeout(()=>{if(WVCLIP.w[rid]){delete WVCLIP.w[rid];ok("")}},60000)});if(got==="ok"){const dlg=$("#dlg");if(dlg!==NOWHERE&&dlg.open)dlg.close();vncWatch(n,addr,prev)}}}})}
ACT.rdpEnable=async id=>{const r=await api("/api/rdp/enable","POST",{},id);toast(r.message,8000)};

// a device's own web interface (DSM), 0.6.3: at home its home address; away, the site's internet
// name on the same port; when that does not answer, through the relay, with a warning
// DSM in an Action Tunnel window (0.6.8). In the Windows app: a window of its own, where DSM
// works as in a browser tab. In a browser: a window on the page with DSM in a frame, through
// this device's relay, which lets DSM 7.2 be shown there (its iframe protection refuses
// frames from other addresses).
// "accept its certificate when self-signed or expired" (0.6.9): per device, saved with the account
const dsmAnyCert=id=>!!((S.prefs.dsmAnyCert||{})[id]);
ACT.dsmCert=async a=>{const n=nodeById(a);if(!n)return;const on=dsmAnyCert(a);
 const r=await dialog({title:(isNas(n)?"DSM":"Web interface")+" window · "+n.name,ok:"Save",fields:[{key:"any",label:"Accept its certificate when it is self-signed or expired",type:"check",value:on,help:"The connection stays encrypted, but Action Tunnel no longer checks that it really is "+n.name+". Use it for a device on your own network that has no certificate from a public authority (a Synology does not, by default). Otherwise the Windows app asks each time."}]});
 if(!r)return;S.prefs.dsmAnyCert=Object.assign({},S.prefs.dsmAnyCert||{},{[a]:!!r.any});if(!r.any)delete S.prefs.dsmAnyCert[a];await savePrefs();toast(r.any?"Its certificate is accepted from now on":"Its certificate is checked again")};
ACT.dsmWindow=async id=>{const n=nodeById(id);if(!n||!n.webUi)return;
 if(WV){WV.postMessage("win:dsm:"+JSON.stringify({url:await webUiUrl(n),title:(isNas(n)?"DSM":"Web interface")+" · "+n.name,node:n.id,key:"dsm:"+n.id,icon:isNas(n)?"dsm":"web",insecure:dsmAnyCert(n.id)}));return}
 openDsmFrame(n)};
// the address of a device's web interface from here: at home its own; away the site's
// internet name if that answers, else a one-time link through the relay
// 0.7.6: HTTPS or HTTP, whichever the page answers on; the cluster remembers it for every app
async function webResolve(q,fallback){try{return (await api("/api/webui/resolve","POST",q)).url||fallback}catch(e){return fallback}}
async function webUiUrl(n){const local=/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|127\.|localhost)/.test(location.hostname);
 const base=await webResolve({node:n.id},n.webUi);
 if(local)return base;const u=new URL(base),dd=n.ddns||(S.site.settings||{}).ddns||"";
 if(dd){const t=`${u.protocol}//${dd}:${u.port||(u.protocol==="https:"?443:80)}${u.pathname}`;try{const c=new AbortController();setTimeout(()=>c.abort(),4000);await fetch(t,{mode:"no-cors",signal:c.signal});return t}catch(e){}}
 return (await api("/api/webui/ticket","POST",{node:n.id})).url}
async function openDsmFrame(n){const key="dsm_"+n.id;let st={};try{st=JSON.parse(localStorage.getItem("at_aw_"+key)||"{}")}catch(e){}
 const old=document.querySelector(`.awin[data-dsm="${CSS.escape(n.id)}"]`);if(old){old.style.zIndex=42;return}
 let r;try{r=await api("/api/webui/ticket","POST",{node:n.id})}catch(e){toast(e.message,6000);return}
 const w=document.createElement("div");w.className="awin dsm";w.dataset.dsm=n.id;w.setAttribute("role","dialog");w.setAttribute("aria-label","DSM · "+n.name);
 const pos=clampWin(st.x!=null?st.x:Math.max(16,innerWidth/2-560),st.y!=null?st.y:64,st.w||1120,st.h||Math.min(760,innerHeight-90));
 Object.assign(w.style,{left:pos.x+"px",top:pos.y+"px",width:pos.w+"px",height:pos.h+"px",zIndex:42});
 w.innerHTML=`<header class="awh"><span class="awt">${svg(devIcon(n),16)}<b>${isNas(n)?"DSM":"Web interface"} · ${esc(n.name)}</b></span><span class="row nowrap" style="gap:4px"><button class="btn sm ghost" data-act="dsmCert" data-arg="${esc(n.id)}" title="Certificate: ${dsmAnyCert(n.id)?"self-signed and expired accepted":"checked"}">${svg("lock",16)}</button><button class="btn sm ghost" data-dw="reload" title="Reload">${svg("refresh",16)}</button><button class="btn sm ghost" data-dw="pop" title="Pop out into a window of its own">${svg("popout",16)}</button><button class="btn sm ghost" data-dw="tab" title="Open in a browser tab instead">${svg("link",16)}</button><button class="btn icon ghost sm" data-dw="close" aria-label="Close">${svg("x",16)}</button></span></header>
  <div class="awb"><iframe class="dsmf" src="${esc(safeUrl(r.url))}" title="DSM of ${esc(n.name)}" allow="clipboard-write; fullscreen" referrerpolicy="no-referrer"></iframe></div>
  <p class="xs muted" style="margin:0;padding:4px 10px;border-top:1px solid var(--line)">Shown through ${esc(nodeName(S.me.node))}. If DSM stays blank: the browser has not accepted this device's certificate yet (<a href="${esc(safeUrl(r.url.replace(/__at\/open.*$/,"")))}" target="_blank" rel="noopener noreferrer">open it once</a>), or turn off DSM's Control Panel › Security › <i>Do not allow DSM to be embedded with iFrame</i>.</p>`;
 document.body.appendChild(w);
 const save=()=>{try{localStorage.setItem("at_aw_"+key,JSON.stringify({x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight}))}catch(e){}};
 w.querySelector(".awh").addEventListener("pointerdown",e=>{if(e.target.closest("button"))return;e.preventDefault();const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;w.classList.add("moving");const fr=w.querySelector("iframe");fr.style.pointerEvents="none";
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);w.classList.remove("moving");fr.style.pointerEvents="";save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 new ResizeObserver(()=>{clearTimeout(w._rs);w._rs=setTimeout(save,400)}).observe(w);
 w.addEventListener("pointerdown",()=>{document.querySelectorAll(".awin").forEach(x=>x.style.zIndex=40);w.style.zIndex=42});
 w.querySelector("[data-dw=close]").onclick=()=>w.remove();
 w.querySelector("[data-dw=reload]").onclick=async()=>{try{const t=await api("/api/webui/ticket","POST",{node:n.id});w.querySelector("iframe").src=safeUrl(t.url)}catch(e){toast(e.message)}};
 w.querySelector("[data-dw=tab]").onclick=()=>{w.remove();ACT.openWebUi(n.id)};
 w.querySelector("[data-dw=pop]").onclick=async()=>{const pw=window.open("about:blank","dsm_"+n.id,`popup,width=${w.offsetWidth},height=${w.offsetHeight}`);if(pw)pw.opener=null;
  try{const t=await api("/api/webui/ticket","POST",{node:n.id});if(pw){pw.opener=null;pw.location.href=safeUrl(t.url);w.remove()}else toast("The browser blocked the window: allow pop-ups for this page")}catch(e){if(pw)pw.close();toast(e.message)}}}

ACT.openWebUi=async id=>{const n=nodeById(id);if(!n||!n.webUi)return;const w=window.open("about:blank","_blank");if(w)w.opener=null;
 const local=/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|127\.|localhost)/.test(location.hostname);
 const go=u=>{const su=safeUrl(u);if(su==="#"){if(w)w.close();return}if(w){w.opener=null;w.location.href=su}else{if(!window.open(su,"_blank","noopener,noreferrer"))location.href=su}};
 const base=await webResolve({node:n.id},n.webUi);
 if(local){go(base);return}
 const u=new URL(base),dd=n.ddns||(S.site.settings||{}).ddns||"";
 if(dd){const t=`${u.protocol}//${dd}:${u.port||(u.protocol==="https:"?443:80)}${u.pathname}`;
  try{const c=new AbortController();setTimeout(()=>c.abort(),4000);await fetch(t,{mode:"no-cors",signal:c.signal});go(t);return}catch(e){}}
 try{const r=await api("/api/webui/ticket","POST",{node:id});toast((dd?dd+" does not answer on that port (the router does not forward it). ":"")+r.warning,9000);go(r.url)}catch(e){if(w)w.close();toast(e.message)}};
// 0.7.2: every list of 5 or more checkboxes gets "All" and "None" buttons. Each box that
// changes fires its usual change event, so the page reacts as if it had been clicked.
(function(){let t=0;const scan=()=>{t=0;const groups=new Map();
 document.querySelectorAll('input[type=checkbox]:not([role=switch])').forEach(i=>{const l=i.closest("label")||i;let g=l.parentElement;if(!g)return;
  if(g.querySelectorAll('input[type=checkbox]:not([role=switch])').length<2&&g.parentElement)g=g.parentElement;
  if(g.closest("[data-nochkall]")||g.querySelector("[data-fsall]"))return;if(!groups.has(g))groups.set(g,[]);groups.get(g).push(i)});
 groups.forEach((list,g)=>{if(list.length<5||!g.parentElement)return;const prev=g.previousElementSibling;if(prev&&prev.classList.contains("chkall"))return;
  const bar=document.createElement("div");bar.className="chkall row nowrap";bar.style.cssText="gap:4px;margin:4px 0";
  bar.innerHTML='<button type="button" class="btn sm ghost" data-ca="1">Tick all</button><button type="button" class="btn sm ghost" data-ca="0">Untick all</button>';
  bar.addEventListener("click",e=>{const b=e.target.closest("[data-ca]");if(!b)return;e.preventDefault();const on=b.dataset.ca==="1";
   // 0.7.7: one box at a time over the live list, until every box matches: a list that redraws
   // after each change (or disables a folder's contents) used to keep only the first change
   const live=()=>{const x=bar.nextElementSibling;return x&&x!==bar?x:g};
   const most=live().querySelectorAll('input[type=checkbox]').length*2+4;for(let k=0;k<most;k++){const x=[...live().querySelectorAll('input[type=checkbox]:not([role=switch]):not(:disabled)')].find(y=>y.checked!==on);if(!x)break;
    x.checked=on;x.dispatchEvent(new Event("input",{bubbles:true}));x.dispatchEvent(new Event("change",{bubbles:true}))}});
  g.parentElement.insertBefore(bar,g)})};
 new MutationObserver(()=>{if(!t)t=setTimeout(scan,120)}).observe(document.documentElement,{childList:true,subtree:true})})();

// ---------- 0.7.7: tile previews in a floating bubble ----------
// hoverPreview(root, selector, key, render): pointing at an item of root shows render(key(item))
// in a bordered bubble to the centre-left of the pointer (to its right when there is no room).
// It lives inside the open dialog so it stays above it, and goes when the pointer leaves.
function hoverPreview(root,sel,key,render){let bub=null,cur=null;
 const host=()=>root.closest("dialog")||document.body;
 const hide=()=>{if(bub){bub.remove();bub=null}cur=null};
 const place=(x,y)=>{if(!bub)return;const w=bub.offsetWidth,h=bub.offsetHeight,gap=18;
  let l=x-gap-w;if(l<8)l=Math.min(innerWidth-w-8,x+gap);const t=Math.max(8,Math.min(innerHeight-h-8,y-h/2));bub.style.left=l+"px";bub.style.top=t+"px"};
 root.addEventListener("pointermove",e=>{if(e.pointerType==="touch")return;const it=e.target.closest(sel);if(!it||!root.contains(it)){hide();return}
  const k=key(it);if(k!==cur){cur=k;let h="";try{h=render(k)}catch(er){}if(!h){hide();return}
   if(!bub){bub=document.createElement("div");bub.className="hbub";bub.setAttribute("aria-hidden","true");host().appendChild(bub)}
   bub.innerHTML=h;bub.querySelectorAll("button,a,input").forEach(b=>{b.disabled=true;b.tabIndex=-1;b.removeAttribute("data-act");b.removeAttribute("href")})}
  place(e.clientX,e.clientY)});
 root.addEventListener("pointerleave",hide);
 const d=root.closest("dialog");if(d)d.addEventListener("close",hide,{once:true})}
// 0.8.9: a hold-to-talk button that stays held on phones: the press is captured, so sliding the
// finger, the page scrolling or a long-press menu no longer lets go; only lifting the finger does
function pttBind(b,dn,up){if(!b||b.dataset.ptt)return;b.dataset.ptt=1;const st=b.style;st.touchAction="none";st.userSelect=st.webkitUserSelect="none";st.webkitTouchCallout="none";
 b.addEventListener("contextmenu",e=>e.preventDefault());let id=null;
 b.addEventListener("pointerdown",e=>{if(e.button>0||id!==null)return;e.preventDefault();id=e.pointerId;try{b.setPointerCapture(id)}catch(_){}dn()});
 const end=e=>{if(id===null||e.pointerId!==id)return;id=null;up()};["pointerup","pointercancel","lostpointercapture"].forEach(x=>b.addEventListener(x,end))}

// 0.8.8: a way out of full screen that always works, even when the keys go to a remote PC (Keyboard
// Lock takes Esc) or the player's controls have hidden: a small see-through button at the far left
// of the full-screen element, solid under the pointer. Shown only while el is full screen (CSS).
function fsExitBtn(el){if(!el||el.querySelector(":scope>.fsexit"))return;const b=document.createElement("button");b.type="button";b.className="fsexit";b.title="Exit Fullscreen";b.setAttribute("aria-label","Exit Fullscreen");
 b.innerHTML=svg("exitfull",16);
 ["pointerdown","pointerup","mousedown","mouseup","dblclick"].forEach(x=>b.addEventListener(x,e=>e.stopPropagation()));
 b.addEventListener("click",e=>{e.preventDefault();e.stopPropagation();const fe=document.fullscreenElement||document.webkitFullscreenElement,ex=document.exitFullscreen||document.webkitExitFullscreen;if(fe&&ex){const p=ex.call(document);if(p&&p.catch)p.catch(()=>{})}});
 el.appendChild(b);return b}
