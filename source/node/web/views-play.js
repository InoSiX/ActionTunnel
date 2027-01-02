"use strict";
// Play Together: the room's window (opened when a link is made), and the live guest links shown
// with a Copy button on the Voice, Watch Together and Play Together screens.

// ---------- live links ----------
// The address of a link: the one the service gave, or (no internet address known) this page's own.
const liveUrl=(l,path)=>l.url||(l.token&&qrOrigin()?qrOrigin()+path+"#"+l.token:"");
function liveCopy(l,path){const u=liveUrl(l,path);return u?`<button class="btn sm" type="button" data-act="copy" data-arg="${esc(u)}" title="Copy the link, to send to others">${svg("copy",14)}Copy link</button>`:""}
// liveLinks fills el with a card of the links in force (nothing when there are none), kept current.
function liveLinks(el,list,path){let last="";const draw=async()=>{if(!el.isConnected)return false;let ls;try{ls=(await list()).map(l=>({l,u:liveUrl(l,typeof path==="function"?path(l):path)})).filter(x=>x.u)}catch(e){return}
  const h=ls.length?`<section class="card"><h3>Live guest links</h3><div class="col" style="gap:8px;margin-top:8px">${ls.map(({l,u})=>`<div class="row nowrap trow" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell">${esc(l.label||"Guest link")}</span><span class="xs muted">${l.meta.filter(Boolean).map(esc).join(" · ")}</span><span class="xs mono sel ell" tabindex="0">${esc(u)}</span></div><button class="btn sm" type="button" data-act="copy" data-arg="${esc(u)}">${svg("copy",14)}Copy</button></div>`).join("")}</div></section>`:"";
  if(h!==last){last=h;el.innerHTML=h}};
 draw();every(10000,draw)}

// ---------- the room's window ----------
// XInput button bits → the Gamepad API's standard buttons, for the drawing
const PLAY_BIT=[1<<12,1<<13,1<<14,1<<15,1<<8,1<<9,0,0,1<<5,1<<4,1<<6,1<<7,1<<0,1<<1,1<<2,1<<3,1<<10];
const playDown=g=>{const s=new Set();PLAY_BIT.forEach((b,i)=>{if(b&&g.buttons&b)s.add(i)});if(g.lt>40)s.add(6);if(g.rt>40)s.add(7);return s};
const playPadSvg=()=>`<svg viewBox="0 0 360 244" aria-hidden="true">${ATMap.DRAWING}</svg>`;
function playLight(svgEl,down,axes){if(!svgEl)return;
 svgEl.querySelectorAll("[data-b]").forEach(n=>{const c=n.querySelector(".h");if(c)c.setAttribute("fill",down.has(+n.dataset.b)?"#4ade80":"transparent")});
 svgEl.querySelectorAll("[data-s]").forEach(n=>{const k=+n.dataset.s;n.setAttribute("cx",+n.dataset.x+(axes[k]||0)*9);n.setAttribute("cy",+n.dataset.y+(axes[k+1]||0)*9)})}
const PLAY_CSS=`#plr{gap:8px}
.plclose{margin:0;padding:4px 10px;border-radius:8px;border:1px solid var(--line);background:var(--raised,rgba(255,255,255,.04));font-size:11px;line-height:1.35;text-align:center}
#plr>.card{padding:10px 12px}
#plr .pltop{display:flex;flex-direction:column;gap:8px}
#plr .pllinkrow{display:flex;align-items:center;gap:6px;min-width:0}
#plr .pllink{display:flex;align-items:center;gap:6px;flex:1;min-width:0}
#plr .pllink .mono{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;padding:5px 8px;border:1px solid var(--line);border-radius:8px;background:var(--bg,rgba(0,0,0,.2));font-size:11.5px}
#plr .plvstrip{display:flex;align-items:stretch;gap:6px;padding:5px;border:1px solid var(--line);border-radius:10px;background:var(--bg,rgba(0,0,0,.18))}
#plr .plvgrid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:5px;flex:1;min-width:0}
#plr .plvpill{display:flex;align-items:center;gap:6px;padding:4px 8px;border:1px solid var(--line);border-radius:7px;background:var(--card,var(--surface));min-width:0;font-size:11.5px}
#plr .plvpill.out{border-style:dashed;background:none;color:var(--muted)}#plr .plvpill.out .plvorb{background:none;border:1px solid var(--muted)}
#plr .plvpill.on{border-color:color-mix(in srgb,#34d399 50%,var(--line));background:color-mix(in srgb,#34d399 8%,var(--card,var(--surface)))}
#plr .plvorb{width:8px;height:8px;border-radius:50%;background:var(--muted);opacity:.45;flex:none;transition:background .12s,box-shadow .12s,opacity .12s}
#plr .plvorb.on{background:#34d399;opacity:1;box-shadow:0 0 0 2px rgba(52,211,153,.22),0 0 7px rgba(52,211,153,.8)}
#plr .plvname{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500}
#plr .plvlat{margin-left:auto;flex:none;font-size:10.5px;font-variant-numeric:tabular-nums;color:var(--muted)}
#plr .plvlat.good{color:var(--good,#34d399)}#plr .plvlat.warn{color:var(--warn,#fbbf24)}#plr .plvlat.crit{color:var(--crit,#f87171)}
#plr .plvgear{flex:none;width:28px;min-width:28px;padding:0;display:inline-flex;align-items:center;justify-content:center}
#plr .plvacts{display:flex;align-items:center;gap:5px;flex-wrap:wrap}
#plr .plvacts .btn{padding:3px 8px;font-size:11.5px}
#plr .vksrc .vktabs button{padding:5px 8px;font-size:12px}
#plr .vksrc .vkhint{margin:4px 0;font-size:11px}
#plr .vksrc>.vkhint{height:2.8em;line-height:1.4;overflow:hidden}
#plsrc{container-type:inline-size}
/* one row, three choices wide, the rest by scrolling sideways; the bar's place is kept while there is none,
   and the row is as high with nothing in it, so the window stays put from one tab to the other */
#plr .vksrc .vkgrid{--c:calc((100cqw - 16px)/3);--row:calc((var(--c) - 12px)*9/16 + 45px);grid-template-columns:none;grid-auto-flow:column;grid-auto-columns:var(--c);grid-template-rows:minmax(var(--row),auto);gap:6px;max-height:none;overflow-x:scroll;overflow-y:hidden;align-content:start;padding:2px}
#plr .vksrc .vkgrid::-webkit-scrollbar{height:12px}#plr .vksrc .vkgrid::-webkit-scrollbar-track,#plr .vksrc .vkgrid::-webkit-scrollbar-corner{background:transparent}
#plr .vksrc .vkgrid::-webkit-scrollbar-thumb{background:var(--line);border-radius:6px;border:3px solid transparent;background-clip:content-box}#plr .vksrc .vkgrid::-webkit-scrollbar-thumb:hover{background-color:var(--muted)}
#plr .vksrc .vkgrid>.vkhint{width:100cqw}
#plr .vksrc .vkcard{padding:4px;border-radius:8px;gap:2px}
#plr .vksrc .vkthumb{aspect-ratio:16/9;border-radius:5px}
#plr .vksrc .vkname{font-size:11px}
#plr .vksrc .vkextra{font-size:10px}
#plr .vksrc [data-ident]{margin-top:6px}#plr .vksrc [data-ident][hidden]{display:inline-flex;visibility:hidden}
#plr.two{display:grid!important;grid-template-columns:repeat(2,minmax(0,1fr));grid-template-rows:auto auto 1fr;align-items:start}
#plr.two>.plclose{grid-column:1/-1}#plr.two>.plshare{grid-column:1;grid-row:2/span 2}#plr.two>.pltop{grid-column:2;grid-row:2}#plr.two>#plcard{grid-column:2;grid-row:3}
#plr.two .plc{width:76px;height:76px;padding:7px}
#plr .vkvid{grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;margin-top:0}
#plr .plsndrow{display:flex;align-items:center;gap:8px;margin-top:8px;padding-top:8px;border-top:1px solid var(--line)}
#plr .plsndrow select{flex:1;min-width:0}
#plr .plvidbox{margin-top:8px;padding-top:8px;border-top:1px solid var(--line)}
#plr .plvidbox summary{display:flex;align-items:baseline;gap:8px;cursor:pointer;min-width:0}
#plr .plvidbox summary::before{content:"▸";color:var(--muted);font-size:11px;flex:none}#plr .plvidbox[open] summary::before{content:"▾"}
#plr .plvidbox summary b{flex:none;font-size:12.5px}
#plr .plvidsum{min-width:0;font-size:11px;color:var(--muted)}#plr .plvidbox[open] .plvidsum{display:none}
#plr .plvidbox #plvid{margin-top:8px}
#plr .plhead{display:flex;align-items:center;gap:8px}#plr .plhead h3{margin:0;flex:none}#plr .plhead #pledit{margin-left:auto;flex:none}
.plslots{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;margin-top:8px}
.plslot{display:flex;flex-direction:column;align-items:center;gap:4px;text-align:center;min-width:0;border:1px solid var(--line);border-radius:10px;padding:8px}
.plslot.empty{border-style:dashed;justify-content:center}
.plslot-hd{display:flex;align-items:center;justify-content:space-between;gap:6px;width:100%;font-size:11.5px}
.plslot-hd b{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.plslot-hd [data-ping]{flex:none;font-variant-numeric:tabular-nums}
.plc{width:108px;height:108px;border-radius:50%;border:2px solid var(--line);display:grid;place-items:center;padding:10px;background:none;color:inherit}
.plc svg{width:100%;height:auto;display:block}.plc.empty{border-style:dashed;font-size:30px;cursor:pointer}.plc.off{opacity:.45}
.plslot.sel,.plchip.sel{outline:2px solid var(--acc,#5b8cff)}.plslot.over,.plun.over{outline:2px dashed var(--acc,#5b8cff)}
.plslot select{width:100%;max-width:100%;font-size:11.5px}
.plun{flex:1;min-width:0;border:1px dashed var(--line);border-radius:10px;padding:3px 8px;display:flex;align-items:center;flex-wrap:wrap;gap:6px}
.plstats{margin-top:8px;padding-top:6px;border-top:1px solid var(--line);display:flex;flex-direction:column;gap:3px;font-size:11px;font-variant-numeric:tabular-nums}
.plstats-hd,.plstat{display:flex;align-items:baseline;gap:8px;min-width:0}.plstats-hd b{font-size:11.5px}.plstats-hd span{margin-left:auto}
.plstat b{flex:none;width:72px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.plstat span{min-width:0}
#plr.small .plstats{margin-top:5px;padding-top:4px;gap:1px;font-size:10px}#plr.small .plstats-hd b{font-size:10.5px}
.plchip{display:inline-flex;align-items:center;gap:6px;border:1px solid var(--line);border-radius:999px;padding:1px 8px 1px 6px}.plchip svg{width:24px}
/* a screen with little height (1080p and below, or a large Windows text scale): everything smaller, players side by side */
#plr.small{gap:5px;font-size:12px}
#plr.small>.card{padding:7px 9px;margin:0}
#plr.small .plclose{padding:2px 8px;font-size:10px}
#plr.small .btn{padding:3px 8px;font-size:11px;min-height:0}#plr.small .btn svg{width:12px;height:12px}
#plr.small h3{font-size:12px}
#plr.small .pltop{gap:5px}#plr.small .pllink .mono{padding:3px 7px;font-size:10.5px}
#plr.small .plvstrip{padding:3px}#plr.small .plvgrid{gap:3px}#plr.small .plvpill{padding:2px 7px;font-size:10.5px}
#plr.small .vksrc .vktabs button{padding:3px 6px;font-size:11px}
#plr.small .vksrc .vkhint{margin:2px 0;font-size:10px}
#plr.small .vksrc .vkname{font-size:10px}#plr.small .vksrc .vkextra{font-size:9px}
#plr.small .vksrc .vkgrid{--c:calc((100cqw - 22px)/4);--row:calc((var(--c) - 12px)*9/16 + 38px)}
#plr.small .vksrc [data-ident]{margin-top:2px}
#plr.small .plvidbox{margin-top:5px;padding-top:5px}
#plr.small .plslots{grid-template-columns:repeat(4,minmax(0,1fr));gap:5px;margin-top:5px}
#plr.small .plslot{padding:4px;gap:2px;font-size:11px}
#plr.small .plslot-hd{font-size:10.5px;gap:3px}
#plr.small .plslot .xs{font-size:10px}
#plr.small .plslot select{font-size:10px}
#plr.small .plc{width:58px;height:58px;padding:5px}#plr.small .plc.empty{font-size:20px}
#plr.small .plchip svg{width:18px}`;
const playSmall=()=>screen.availHeight<1200;
// the room's window in the compact vertical layout: narrow enough to sit beside a game, as tall as it needs
// (Windows and Linux apps; a browser popup is opened at PLAY_POP)
const PLAY_QUALITY=[[0,"Automatic"],[35,"Data saver"],[60,"Compact"],[100,"Standard"],[150,"Sharp"],[200,"Crisp"],[300,"Studio"],[400,"Maximum"]],playQualityName=p=>p?(PLAY_QUALITY.find(q=>q[0]===p)||[0,p+"%"])[1]:"Automatic quality";
const PLAY_CODEC_LABEL={av1:"AV1 (Zero-Copy)",h265:"H.265 (Zero-Copy)",h264:"H.264 (Zero-Copy)"};
const PLAY_SPEED=[[0,"Fastest"],[50,"Balanced"],[75,"High detail"],[100,"Maximum detail"]];
const PLAY_H264_PROF=[[0,"Auto (Main)"],[66,"Compatibility (Baseline)"],[77,"Balanced (Main)"],[100,"Sharpest (High)"]];
const PLAY_RATE=[["vbr","Variable (Peak VBR)"],["cbr","Constant (CBR)"]];
const PLAY_KEYS=[[0,"Default (lowest spikes)"],[10,"Lowest spikes"],[5,"Balanced recovery"],[2,"Fastest recovery"]];
const PLAY_W=500,PLAY_WIDE=940,PLAY_POP=()=>{let h=0;try{h=+localStorage.getItem("at_playh")||0}catch(e){}return "popup,width="+PLAY_W+",height="+(h>300?h:760)};
// the window is as tall as what is in it: asked again whenever that changes (the list of windows, the
// video options rolled open, a new row of voices, the Voice settings dialog). Too tall for the screen
// as one column, it goes to two side by side.
function playFit(root){const m=root.closest("main"),dlg=$("#dlg");if(!POP||!m||(!WV&&!window.opener))return;let lastW=PLAY_W,lastH=0,timer=0;
 const ask=()=>{timer=0;if(!root.isConnected)return;root.classList.toggle("small",playSmall());const bar=$("#popbar"),cs=getComputedStyle(m);
  const around=parseFloat(cs.paddingTop)+parseFloat(cs.paddingBottom)+(bar!==NOWHERE?bar.offsetHeight:40)+4;
  // the height the page would have in a window that wide
  const tall=(w,two)=>{root.classList.toggle("two",two);root.style.cssText=`display:flex;flex-direction:column;width:${w-26}px`;const h=Math.ceil(root.offsetHeight+around);root.style.cssText="";return h};
  let w=PLAY_W,h=tall(w,false);
  if(h>screen.availHeight-(WV?0:80)&&screen.availWidth>=PLAY_WIDE){w=PLAY_WIDE;h=tall(w,true)}
  const db=dlg!==NOWHERE&&dlg.open&&dlg.querySelector(".db");if(db)h=Math.max(h,Math.ceil((db.scrollHeight+136)/.88)); // a dialog is at most 88% of the window
  if(w===lastW&&Math.abs(h-lastH)<3)return;const wider=w-lastW;lastW=w;lastH=h;
  if(!db&&w===PLAY_W)try{localStorage.setItem("at_playh",h)}catch(e){} // the next room's window opens as tall
  if(WV)WV.postMessage("win:fit:"+w+":"+h);
  else resizeTo(wider?w+outerWidth-innerWidth:outerWidth,Math.min(screen.availHeight,h+outerHeight-innerHeight))};
 const soon=()=>{if(!timer)timer=setTimeout(ask,60)};
 new ResizeObserver(soon).observe(root);
 let small=playSmall();const moved=setInterval(()=>{if(!root.isConnected)return clearInterval(moved);if(playSmall()!==small){small=!small;root.classList.toggle("small",small);soon()}},1000);
 if(dlg!==NOWHERE)new MutationObserver(soon).observe(dlg,{attributes:true,childList:true,subtree:true});
 soon()}
VIEWS.playhost=V=>{const [node,link]=String(POP.arg).split("/"),pc=nodeName(node);
 const R={st:null,v:"",sv:"",src:null,edit:false,pick:"",key:"",srcKey:"",me:0,over:false,sndRefAt:0};
 try{const savedMe=localStorage.getItem("at_playme");if(savedMe!==null)R.me=+savedMe}catch(e){}
 V.innerHTML=`<style>${PLAY_CSS}</style><div class="col" id="plr">
  <p class="xs muted plclose" id="pltitlewrap">This window is the room: closing it ends the link and stops the sharing.</p>
  <section class="card pltop"><div class="pllinkrow"><div class="pllink" id="pllink"><span class="small muted"><span class="spin"></span> Opening the room…</span></div><div class="row" style="gap:5px;flex:none" id="plvtop"></div></div><p class="small warn hide" id="plwarn"></p><div id="plvoicebox"></div></section>
  <section class="card plshare"><div class="row between"><h3 class="small" style="margin:0">Shared with the room</h3><button class="btn sm ghost" type="button" id="plsrcref" title="Look again" aria-label="Look again">${svg("refresh",14)}</button></div><div id="plsrc"></div>
   <details class="plvidbox"><summary><b>Video &amp; sound</b><span class="plvidsum" id="plvidsum"></span></summary><div id="plvid"></div><label class="plsndrow"><span class="xs muted" style="flex:none">Sound</span><select id="plsnd" title="What the guests hear. Action Tunnel's voice chat is left out, and so are Discord and the other programs on the Exclude Audio List in Settings, Cluster (Windows 10 2004 or newer)."></select></label></details></section>
  <section class="card" id="plcard"><div class="plhead"><h3 class="small" title="Friends take the next open place with their first button press. Right-click a person to remove them.">Players</h3><div class="plun hide" data-slot="0" id="plun"></div><button class="btn sm" type="button" id="pledit" title="Move people between places">Edit</button></div><div id="plpeople"></div><div class="plstats hide" id="plstats"></div></section></div>`;
 const q=s=>V.querySelector(s),root=q("#plr");
 root.classList.toggle("small",playSmall());
 const post=async body=>{try{await api("/api/play/host","POST",{link,...body},node)}catch(e){toast(e.message,6000)}};
 // The controllers this PC makes for the guests are in the browser's list too. On the sharing PC
 // only its own count as "You": they were there first, and the pad host says how many they are.
 const locals=()=>{const l=navigator.getGamepads?[...navigator.getGamepads()].filter(g=>g&&g.connected):[];
  return S.me&&node===S.me.node&&R.st&&R.st.ownPads!=null?l.slice(0,R.st.ownPads):l};
 const guest=sid=>(R.st.guests||[]).find(g=>g.sid===sid);
 const url=()=>{if(!R.st)return "";const u=liveUrl(R.st,"/guest/play?n="+encodeURIComponent(node));return u||(R.st.token?location.origin+"/guest/play?n="+encodeURIComponent(node)+"#"+R.st.token:"")};
 function drawLink(){const u=url();q("#pllink").innerHTML=u?`<span class="mono sel" tabindex="0" title="${esc(u)}">${esc(u)}</span><button class="btn sm" type="button" data-act="copy" data-arg="${esc(u)}" title="Copy guest link">${svg("copy",14)}Copy</button>`:'<span class="small crit">No internet address is known for the cluster.</span>';
  drawVoice()}
 // the room's voice channel: compact 2x2 pill roster (up to 4) with talking orb, name, latency and settings gear
function drawVoice(){const el=q("#plvoicebox"),top=q("#plvtop"),ch=R.st&&R.st.voice;if(!el||!top||!ch||!canAny("voice.use"))return;
  const failed=MB.wantChan===ch&&!MB.me&&!MB.resume?MB.err:""; // could not join: say why, offer Join again
  const on=!failed&&MB.wantChan===ch&&MB.ws&&MB.ws.readyState<2,me=on&&MB.me?MB.users[MB.me]||{}:null,talking=MB.open?!!MB.vadOn||MB.held:MB.tx;
  // the others in the room's voice: live from our own connection, else as the sharing PC tells it
  const there=me?Object.values(MB.users).filter(u=>(u.channel||0)===(me.channel||0)&&u.session!==MB.me).map(u=>({name:u.name,talk:mbTalking(u),ms:+u.latency||0,via:u.via})):(R.st.here||[]).map(u=>({name:u.name,ms:+u.ms||0}));
  const myMs=VK.myLat();
  const k=JSON.stringify([R.anyway,R.st.window,failed,on,!!me,MB.open,MB.muted,talking,myMs,me&&me.via,there.map(u=>[u.name,u.talk,u.ms,u.via]),(R.st.guests||[]).map(g=>[g.name,g.slot])]);if(k===R.vk&&top.firstChild)return; // a rebuilt button loses the click on it
  if(R.talk)return; R.vk=k; // never rebuilt under a held talk button
  const echo=!WV&&S.me&&node===S.me.node&&!R.st.window&&!R.anyway;
  // the four players' places: "You", then whoever has seat 2, 3 and 4; others in voice take the free ones
  const plain=n=>String(n).replace(/ \(guest\)$/,"").toLowerCase(),rest=there.slice();
  const take=n=>{const i=rest.findIndex(u=>plain(u.name)===plain(n));return i<0?null:rest.splice(i,1)[0]};
  const seats=[2,3,4].map(n=>{const g=(R.st.guests||[]).find(x=>x.slot===n);return{n,g,u:g&&take(g.name)}});
  const roster=[me?{name:"You",talk:talking&&!MB.muted,ms:myMs,via:me.via,self:true}:{name:"You",out:on?"connecting…":"not in voice"},
   ...seats.map(x=>x.u||(!x.g&&rest.shift())||{name:x.g?x.g.name:"Player "+x.n,out:x.g?"not in voice":"empty"}),...rest];
  const pill=u=>`<div class="plvpill${u.out?" out":u.talk?" on":""}" title="${esc(u.name)}${u.out?" · "+u.out:u.ms?" · "+u.ms+" ms":""}"><span class="plvorb${u.talk?" on":""}"></span><span class="plvname">${esc(u.name)}</span>${VK.viaHTML(u.via)}<span class="plvlat ${u.self||!u.ms?"":VK.latCls(u.ms)}">${u.ms?u.ms+" ms":u.self?"host":""}</span></div>`;
  const strip=gear=>`<div class="plvstrip"${on?"":' style="margin-top:6px"'}><div class="plvgrid">${roster.map(pill).join("")}</div>${gear}</div>`;
  if(!on){
    top.innerHTML=`<button class="btn sm pri" type="button" data-pv="join" title="Talk with the people in this room">${svg("mic",14)}Join voice</button><button class="btn sm ghost plvgear" type="button" data-pv="set" title="Voice settings" aria-label="Voice settings">${svg("settings",14)}</button>`;
    el.innerHTML=strip("")+(echo?`<p class="xs warn" style="margin:6px 0 0">To talk, open this room in the Action Tunnel app: from a browser on ${esc(pc)} the guests would hear themselves. <button class="btn sm ghost" type="button" data-pv="anyway">I am not at ${esc(pc)}</button></p>`:"");
    if(failed)el.insertAdjacentHTML("beforeend",`<p class="xs crit" style="margin:6px 0 0">${esc(failed)}</p>`);
  }else{
    top.innerHTML=`<button class="btn sm ghost" type="button" data-pv="leave" title="Leave voice">Leave</button>`;
    el.innerHTML=strip(`<button class="btn sm ghost plvgear" type="button" data-pv="set" title="Voice settings" aria-label="Voice settings">${svg("settings",14)}</button>`)
      +`<div class="plvacts" style="margin-top:6px">${MB.open?`<span class="xs ${talking?"good":"muted"}" style="align-self:center;margin-right:4px">● ${talking?"Speaking…":"Mic is live"}</span>`:`<button class="btn sm${talking?" pri":""}" type="button" data-pv="talk">${svg("mic",14)}${talking?"Talking…":"Hold to talk"}</button>`}<button class="btn sm${MB.open?" pri":""}" type="button" data-pv="open">Open mic</button><button class="btn sm${MB.muted?" pri":""}" type="button" data-pv="mute">${MB.muted?"Unmute":"Mute"}</button></div>`;
    if(!WV&&!R.st.window)el.insertAdjacentHTML("beforeend",'<p class="xs warn" style="margin:4px 0 0">In a browser on the sharing PC, voices are part of the PC\'s sound and the guests hear themselves. Use the Windows app to keep them out.</p>');
  }
  q(".pltop").querySelectorAll("[data-pv]").forEach(b=>{const a=b.dataset.pv;
   if(a==="talk"){b.onpointerdown=e=>{e.preventDefault();R.talk=true;b.setPointerCapture(e.pointerId);mbTalk(true)};b.onpointerup=b.onpointercancel=()=>{R.talk=false;mbTalk(false)};return}
   b.onclick=()=>{if(a==="anyway")R.anyway=true;else if(a==="join"){MB.wantChan=ch;mbConnect({server:""})}else if(a==="open")ACT.mbOpen(null,{checked:!MB.open});else if(a==="mute")ACT.mbMute();else if(a==="set"){ACT.mbAudio(null,null,false,{noShare:true});return}else{MB.wantChan="";ACT.mbBye()}R.vk="";drawVoice()}})}
 // the same picker as a voice share: Windows and Screens with pictures, two screens with Ctrl
 let picker=null;
 const srcSel=()=>({mon:R.st.monitor,mon2:R.st.window?-1:R.st.monitor2,win:R.st.window||0});
 function drawSources(){const el=q("#plsrc");if(!picker)picker=VK.picker(el,{sel:srcSel(),identify:()=>rtcIdentify(node),pick:s=>post(s.win?{op:"source",window:s.win}:{op:"source",monitor:s.mon,monitor2:s.mon2})});
  picker.set(R.src,srcSel())}
 function drawVideo(){const el=q("#plvid"),st=R.st,
  native=(Array.isArray(st.nativeCodecs)&&st.nativeCodecs.length?st.nativeCodecs:["h264"]),
  curCodec=st.codec||(st.h264?"h264":"h265"),
  v={codec:native.includes(curCodec)?curCodec:native[0],mode:st.eco?"eco":"smooth",fps:st.fps||60,q:st.width||3840,pct:st.pct||0,
   encSpeed:st.encSpeed==null?50:st.encSpeed,h264Prof:st.h264Prof||0,rateCtrl:st.rateCtrl||"vbr",keySecs:st.keySecs||0};
  const sel=(k,label,tip,opts,val)=>`<label class="vkfld" title="${esc(tip)}"><span>${label}</span><select name="${k}" data-v="${k}" title="${esc(tip)}">${opts.map(([ov,t])=>`<option value="${ov}"${String(ov)===String(val)?" selected":""}>${t}</option>`).join("")}</select></label>`;
  const codecOpts=native.map(c=>[c,PLAY_CODEC_LABEL[c]||c.toUpperCase()+" (Zero-Copy)"]);
  const quality=sel("pct","Quality","How much data the picture may use. Higher presets improve fast-motion detail (up to 48 Mbit/s at 1440p and 80 Mbit/s at 4K). Automatic adapts down if a guest drops packets.",PLAY_QUALITY,v.pct);
  const effort=sel("encSpeed","Encoding effort","Controls how hard your GPU works on compression (QualityVsSpeed). Higher detail looks sharper at the same bitrate with ~1–2 ms extra encode time.",PLAY_SPEED,v.encSpeed);
  const prof=sel("h264Prof","H.264 profile","Used whenever H.264 is active. High enables 8x8 transform and CABAC for sharper detail; Baseline maximizes compatibility with older devices.",PLAY_H264_PROF,v.h264Prof);
  const rc=sel("rateCtrl","Bitrate mode","Peak VBR spends extra bits on busy scenes for better average quality. CBR keeps bandwidth flat for steadier throughput on tight connections.",PLAY_RATE,v.rateCtrl);
  const keys=sel("keySecs","Keyframe interval","How often a full reference frame is sent automatically. Shorter intervals recover faster from packet loss but create larger periodic bursts.",PLAY_KEYS,v.keySecs);
  if(el.contains(document.activeElement))return;
  const note=st.mixed?"Each guest gets the best codec their browser plays, so your PC may run multiple codecs at once.":"Uses the chosen codec while every guest can play it. When a guest who cannot joins or leaves, the picture pauses briefly while switching.";
  el.innerHTML=`<div class="vkvid">`
   +sel("codec","Codec","Auto-detected native GPU zero-copy codecs on this PC. AV1 offers the best quality per bit, H.265 is balanced, and H.264 works everywhere.",codecOpts,v.codec)
   +sel("mode","Mode","Smooth locks frame pacing for gaming. Eco sends frames only when the screen changes (up to 30 fps).",[["smooth","Smooth"],["eco","Eco (on change)"]],v.mode)
   +sel("fps","Frame rate","Target capture and encode frame rate. 60 fps feels most responsive for games; 30 fps cuts bandwidth and GPU load roughly in half.",[[60,"Smooth gaming (60 fps)"],[30,"Half rate (30 fps)"]],v.fps)
   +sel("q","Resolution","Maximum stream width. Full sends up to 4K native resolution; smaller widths reduce bandwidth and GPU scaling cost.",[[1280,"Compact (720p)"],[1920,"Standard (1080p)"],[2560,"Sharp (1440p)"],[3840,"Native (up to 4K)"]],v.q)
   +quality+effort+prof+rc+keys
   +`</div>`
   +`<div class="row between" style="margin-top:8px;gap:8px"><label class="row small" style="gap:6px"><input type="checkbox" data-one${st.mixed?"":" checked"}> Use one video codec for everyone</label><span class="muted" style="flex:none;cursor:help" title="${esc(note+" Changes here reach guests without reconnecting; two screens together are sent as H.264.")}">${svg("info",14)}</span></div>`;
  const send=(mixed)=>{const g=k=>el.querySelector(`[data-v="${k}"]`).value;const c=g("codec");
   post({op:"video",codec:c,width:+g("q"),fps:+g("fps"),eco:g("mode")==="eco",h264:c==="h264",pct:+g("pct"),
    encSpeed:+g("encSpeed"),h264Prof:+g("h264Prof"),rateCtrl:g("rateCtrl"),keySecs:+g("keySecs"),...(mixed===undefined?{}:{mixed})})};
  const one=el.querySelector("[data-one]");one.onchange=()=>{one.blur();send(!one.checked)};
  el.querySelectorAll("[data-v]").forEach(i=>i.onchange=()=>{i.blur();send()})}
// what is chosen, shown while the video options are rolled up
 function drawSum(){const st=R.st,w=st.width||3840,s=st.sound||0,app=((st.sources||{}).windows||[]).find(x=>x.h===s),c=st.codec||(st.h264?"h264":"h265");
  q("#plvidsum").textContent=[c.toUpperCase(),st.eco?"Eco":"Smooth",(st.fps||60)+" fps",playQualityName(st.pct||0),w>=3840?"Native":w>=2560?"1440p":w>=1920?"1080p":"720p",s===0?"sound automatic":s===-1?"all PC sound":s===-2?"no sound":"sound: "+(app?app.name||app.app:"closed program"),st.mixed?"codec per guest":""].filter(Boolean).join(" · ")}
// what the guests hear. Action Tunnel's own sound (the voice chat) is never part of it
 function refreshSoundSources(){const now=Date.now();if(now-R.sndRefAt<2000)return;R.sndRefAt=now;post({op:"sources"})}
 function drawSound(){const el=q("#plsnd"),s=R.st.sources;if(!el||!s)return;const cur=R.st.sound||0;
  const apps=new Map();for(const x of s.windows){if(!x.app||/^(ApplicationFrameHost|ActionTunnel\.Desktop)$/i.test(x.app))continue;if(!apps.has(x.app)||x.h===cur)apps.set(x.app,x)}
  const opts=[[0,"Automatic: "+(R.st.window?"only the shared window's program":"everything on this PC")],[-1,"Everything on this PC"],
   ...[...apps.values()].sort((a,b)=>(a.name||a.app).localeCompare(b.name||b.app)).map(x=>[x.h,(x.name||x.app)+" - "+x.title+" Only"]),[-2,"No sound"]];
  if(!opts.some(o=>o[0]===cur))opts.splice(-1,0,[cur,"A program that has closed"]);
  const html=opts.map(([v,t])=>`<option value="${v}"${v===cur?" selected":""}>${esc(t)}</option>`).join("");
  if(el.dataset.opts!==html){el.dataset.opts=html;el.innerHTML=html}
  el.onpointerdown=refreshSoundSources;el.onfocus=refreshSoundSources;
  el.onchange=()=>post({op:"sound",sound:+el.value})}
 // the players are only rebuilt when who sits where changes; buttons and pings update in place
 function drawPeople(){const gs=R.st.guests||[],mine=locals(),p1free=!!R.st.p1free;
  if(R.me!==-1&&!mine.some(g=>g.index===R.me)&&mine.length)R.me=mine[0].index;
  const seat=s=>gs.find(g=>g.slot===s),move=R.edit?' draggable="true"':"";
  const slot=s=>{const g=seat(s);return g?`<div class="plslot${R.pick===g.sid?" sel":""}" data-slot="${s}" data-sid="${esc(g.sid)}" title="Right-click to remove"${move}><div class="plslot-hd"><b>${esc(g.name)}</b><span class="xs muted" data-ping></span></div><div class="plc${g.connected?"":" off"}">${playPadSvg()}</div></div>`
    :`<div class="plslot empty" data-slot="${s}"><button type="button" class="plc empty" title="${R.edit?"Move here":"Copy the link to invite someone"}">+</button><span class="xs muted">Player ${s}</span></div>`};
  const un=gs.filter(g=>!g.slot);
  const p1g=p1free?seat(1):null;
  const p1Html=p1free?(p1g?`<div class="plslot${R.pick===p1g.sid?" sel":""}" data-slot="1" data-sid="${esc(p1g.sid)}" title="Right-click to remove"${move}><div class="plslot-hd"><b>${esc(p1g.name)} (P1)</b><span class="xs muted" data-ping></span></div><div class="plc${p1g.connected?"":" off"}">${playPadSvg()}</div><button class="btn sm ghost" type="button" id="plp1take" style="font-size:10.5px;padding:2px 6px">Take P1</button></div>`
    :`<div class="plslot empty" data-slot="1"><button type="button" class="plc empty" title="${R.edit?"Move here":"Copy the link to invite someone"}">+</button><span class="xs muted">Player 1 (open)</span><button class="btn sm ghost" type="button" id="plp1take" style="font-size:10.5px;padding:2px 6px">Take P1</button></div>`)
    :`<div class="plslot" data-slot="1"><div class="plslot-hd"><b>You (P1)</b></div><div class="plc${mine.length&&R.me!==-1?"":" off"}" id="plme">${playPadSvg()}</div>
    <select id="plmine" aria-label="Your controller"><option value="-1"${R.me===-1?" selected":""}>Unassigned</option>${mine.map(g=>`<option value="${g.index}"${g.index===R.me?" selected":""}>${esc((g.id||"Controller").replace(/\s*\(.*\)\s*$/,"").slice(0,30))} ${g.index+1}</option>`).join("")}</select></div>`;
  const otherSlots=p1free?[2,3]:[2,3,4];
  q("#plpeople").innerHTML=`<div class="plslots">${p1Html}${otherSlots.map(slot).join("")}</div>`;
  const u=q("#plun");u.classList.toggle("hide",!un.length&&!R.edit);
  u.innerHTML=(un.length?"":'<span class="xs muted">Unassigned: none</span>')+un.map(g=>`<span class="plchip${R.pick===g.sid?" sel":""}" data-sid="${esc(g.sid)}" title="Unassigned"${move}>${playPadSvg()}<span class="small">${esc(g.name)}</span> <span class="xs muted" data-ping></span></span>`).join("");
  const m=q("#plmine");if(m)m.onchange=()=>{const v=+m.value;R.me=v;try{localStorage.setItem("at_playme",v)}catch(e){}if(v===-1)post({op:"p1",free:true});else drawPeople()};
  const tk=q("#plp1take");if(tk)tk.onclick=e=>{e.stopPropagation();R.me=mine.length?mine[0].index:0;try{localStorage.setItem("at_playme",R.me)}catch(e){}post({op:"p1",free:false})};
  bind()}
 const place=(sid,s)=>{R.pick="";R.key="";const okSlot=R.st&&R.st.p1free?(s>=0&&s<=3):(s===0||s>=2&&s<=4);if(okSlot&&guest(sid))post({op:"move",guest:sid,slot:s});else drawPeople()};
 function bind(){const box=q("#plcard");
  box.querySelectorAll("[data-sid]").forEach(el=>{el.oncontextmenu=e=>{e.preventDefault();const g=guest(el.dataset.sid);if(!g)return;
     VK.menu(e.clientX,e.clientY,g.name,[{label:"Remove "+g.name+" from the room",cls:"crit",fn:()=>post({op:"remove",guest:g.sid})}])};
   el.ondragstart=e=>{e.dataTransfer.setData("text/plain",el.dataset.sid);e.dataTransfer.effectAllowed="move";R.over=true};el.ondragend=()=>{R.over=false}});
  box.querySelectorAll("[data-slot]").forEach(z=>{const s=+z.dataset.slot;
   z.ondragover=e=>{if(R.edit&&(s!==1||R.st&&R.st.p1free)){e.preventDefault();z.classList.add("over")}};z.ondragleave=()=>z.classList.remove("over");
   z.ondrop=e=>{e.preventDefault();R.over=false;place(e.dataTransfer.getData("text/plain"),s)}});
  box.onclick=e=>{if(!R.edit){if(e.target.closest(".plc.empty")&&url())copyText(url());return}
   const p=e.target.closest("[data-sid]"),z=e.target.closest("[data-slot]");
   if(R.pick&&z&&(!p||p.dataset.sid!==R.pick))place(R.pick,+z.dataset.slot);
   else if(p){R.pick=R.pick===p.dataset.sid?"":p.dataset.sid;drawPeople()}}}
 function lights(){if(!R.st)return;
  for(const g of R.st.guests||[]){const el=V.querySelector(`#plcard [data-sid="${g.sid}"]`);if(!el)continue;
   playLight(el.querySelector("svg"),playDown(g),(g.axes||[]).map((v,i)=>(i%2?-v:v)/32767));
   el.querySelector("[data-ping]").textContent=!g.connected?"connecting…":g.ping?g.ping+" ms"+(!R.st.pct&&g.pct<100?" · "+g.pct+"% quality":""):""}
  const me=locals().find(g=>g.index===R.me),el=q("#plme");
  if(me&&el){const s=new Set();me.buttons.forEach((b,i)=>{if(b.pressed||b.value>0.5)s.add(i)});playLight(el.querySelector("svg"),s,me.axes)}}
 // what each connected guest receives, as their page measures it
 function drawStats(){const el=q("#plstats"),gs=(R.st.guests||[]).filter(g=>g.connected),
  num=v=>v<10?v.toFixed(1):String(Math.round(v)),total=gs.reduce((a,g)=>a+(g.stream?g.stream.mbps:0),0);
  const line=s=>s?[s.codec,s.res,Math.round(s.fps)+" fps",num(s.mbps)+" Mbit/s",s.loss.toFixed(1)+" % lost",s.held?"held "+Math.round(s.held)+" ms":""].filter(Boolean).join(" · "):"measuring…";
  const h=gs.length?`<div class="plstats-hd"><b>Streaming stats</b>${gs.length>1&&total?`<span class="muted">${num(total)} Mbit/s in all</span>`:""}</div>`+gs.map(g=>`<div class="plstat"><b title="${esc(g.name)}">${esc(g.name)}</b><span class="muted">${esc(line(g.stream))}</span></div>`).join(""):"";
  if(h!==R.stats){R.stats=h;el.classList.toggle("hide",!h);el.innerHTML=h}}
 function apply(st){R.st=st;R.v=String(st.v);
  if(st.label){const n="Play Together - "+st.label;if(document.title!==n)document.title=n}
  const w=q("#plwarn");w.classList.toggle("hide",!st.padError);w.textContent=st.padError||"";
  const lk=[url(),st.voice].join();if(lk!==R.lk){R.lk=lk;drawLink()}
  if(st.sources!==undefined){R.src=st.sources;R.sv=String(st.sv)}
  st.sources=R.src; // sent only when the list is new
  const sk=JSON.stringify([R.sv,st.pct,st.monitor,st.monitor2,st.window,st.sound]);if(sk!==R.srcKey){R.srcKey=sk;drawSources();drawSound();drawSum()}
  const vk=[st.width,st.fps,st.eco,st.h264,st.codec,(st.nativeCodecs||[]).join(),st.mixed,st.pct,st.encSpeed,st.h264Prof,st.rateCtrl,st.keySecs].join();if(vk!==R.vidKey){R.vidKey=vk;drawVideo();drawSum()}
  people();lights();drawStats()
  if(!R.fitted&&R.src){R.fitted=true;playFit(root)}}
 function people(){if(!R.st||R.over)return;
  const k=JSON.stringify([R.edit,R.pick,R.me,!!R.st.p1free,(R.st.guests||[]).map(g=>[g.sid,g.name,g.slot,g.connected]),locals().map(g=>g.index)]);
  if(k!==R.key){R.key=k;drawPeople()}}
 q("#plsrcref").onclick=()=>post({op:"sources"});
 // fresh pictures while this window is the one looked at
 const looks=setInterval(()=>{if(!root.isConnected){clearInterval(looks);return}if(!document.hidden&&document.hasFocus())post({op:"sources"})},8000);
 q("#pledit").onclick=()=>{R.edit=!R.edit;R.pick="";R.over=false;q("#pledit").textContent=R.edit?"Done":"Edit";q("#pledit").classList.toggle("pri",R.edit);people();lights()};
 const tick=setInterval(()=>{if(!root.isConnected){clearInterval(tick);return}people();lights();drawVoice()},50);
 // closing the window ends the room at once (a reload asks again within seconds and keeps it)
 addEventListener("pagehide",()=>{if(!root.isConnected)return;const h={"X-AT":"1","Content-Type":"application/json"};if(S.me&&node!==S.me.node)h["X-AT-Node"]=node;
  fetch("/api/play/host",{method:"POST",headers:h,credentials:"same-origin",keepalive:true,body:JSON.stringify({link,op:"bye"})}).catch(()=>{})});
 // one question after another, answered when something changes: not slowed down as timers are in
 // a window that a game covers
 (async()=>{while(root.isConnected){try{apply(await api(`/api/play/host?link=${encodeURIComponent(link)}&v=${R.v}&sv=${R.sv}`,undefined,undefined,node))}
    catch(e){if(/room has ended/.test(e.message)){clearInterval(tick);V.innerHTML='<section class="card"><h3>Play Together</h3><p class="small muted">This room has ended. You can close this window.</p></section>';return}
     await new Promise(ok=>setTimeout(ok,1500))}}})()};
