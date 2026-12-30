"use strict";
// Pop-out windows (0.6.8). A part of Action Tunnel (for now a device's Monitor) in a
// window of its own. The Windows app opens a real window: it moves by its title bar,
// resizes from its edges, can stay on top and be see-through. A browser opens a popup.
// The gear sets this window's own theme, transparency and "on top"; the window remembers
// them (and the Windows app its place on the screen).

// The Linux and Pi app draws pages with the system's WebKitGTK, which Debian and Ubuntu build
// without WebRTC: a remote screen opens in the computer's web browser instead
function rtcInBrowser(a){if(!WV||window.RTCPeerConnection||!/^(screen|shortcut|phone)\//.test(a))return false;
 WV.postMessage("win:web:#/pop/"+a);return true}

ACT.popOut=a=>{if(!a)return;$("#dlg").open&&$("#dlg").close();
 if(rtcInBrowser(a)){toast("Opening in your web browser, because the app cannot show remote screens on this computer. Sign in there if it asks.",8000);return}
 // the window can take a few seconds to appear: say the press was taken
 if(/^(screen|shortcut)\//.test(a))toast("Opening the screen…",4000);
 if(WV){WV.postMessage("win:pop:"+a);return}
 const base=location.href.split("#")[0];
 const w=window.open(base+"#/pop/"+a,"atpop_"+a.replace(/\W/g,"_"),a==="xfer"||a==="dupes"?"popup,width=1240,height=780":a==="folder"?"popup,width=980,height=700":a==="sharepick"?"popup,width=500,height=640":a.startsWith("tile/")?"popup,width=380,height=320":a.startsWith("playhost/")?PLAY_POP():"popup,width=760,height=640");
 if(!w){toast("The browser blocked the window. Allow popups for this address and try again.",6000);return}
 try{w.focus()}catch(e){}};

// a page that is not part of this pop-out opens in the main window
function popMain(page){if(WV){WV.postMessage("win:main:"+page);return}
 const o=window.opener;try{if(o&&!o.closed){o.location.hash="#/"+page;o.focus();return}}catch(e){}
 window.open(location.href.split("#")[0]+"#/"+page,"atmain")}

const POPKINDS={folder:["Files","folder"],monitor:["Monitor","monitor"],tile:["Tile","monitor"],addon:["Addon","connectors"],screen:["Screen","pc"],shortcut:["Screen","pc"],media:["Viewer","play"],site:["Offline website","globe"],chat:["Chat","chat"],voice:["Voice","audio"],share:["Screen","pc"],sharepick:["Share settings","pc"],clip:["Universal clipboard","clipboard"],transfers:["Transfers","transfers"],usage:["Disk usage","pie"],xfer:["File transfer","transfers"],dupes:["Duplicate copies","copy"],watch:["Watch Together","play"],rooms:["Watch Together","play"],phone:["Screen","phone"],shell:["Shell","code"],playhost:["Play Together","play"],usbpad:["Controller","usb"]};
// plain windows (0.7.1): minimise, maximise, close and the theme; no transparency or keep-on-top
const popPlain=()=>POP&&/^(media|site|dupes|playhost|sharepick)$/.test(POP.kind);
function popTitle(){if(!POP)return"";const k=POPKINDS[POP.kind]||[cap(POP.kind),"window"];
 // the mini player's title is the media's own name
 if(POP.mini&&POP.kind==="watch"&&WT.w&&WT.w.room)return WT.w.room.title||WT.w.room.name||"Watch Together";
 if(POP.kind==="media"){const d=mediaData(POP.arg);return d?d.names[d.k]||"Viewer":"Viewer"}
 if(POP.kind==="site"){return (POP.title||"Offline website")}
 if(POP.kind==="clip")return "Universal clipboard";
 if(POP.kind==="transfers")return "Transfers";
 if(POP.kind==="usage")return "Disk usage";
 if(POP.kind==="xfer")return "File transfer";
 if(POP.kind==="folder")return "Files";
 if(POP.kind==="dupes")return "Copies"+(DC.d?" · "+DC.d.name:"");
 if(POP.kind==="share")return String(VK.unhex(POP.arg)).split("@")[0]+(VK.popCam?"'s webcam":"'s screen");
 if(POP.kind==="sharepick")return "Share settings";
 if(POP.kind==="watch")return WT.w&&WT.w.room?wtTitle(WT.w.room):"Watch Together";
 if(POP.kind==="addon"){const c=((S.conns2||{}).connectors||[]).find(x=>x.id===POP.arg);return c?c.name:"Addon"}
 if(POP.kind==="phone"){const d=(S.site.devices||[]).find(x=>x.id===POP.arg);return "Screen · "+(d?d.name.split(" (")[0]:"phone")}
 if(POP.kind==="shell"){const n=nodeById(POP.arg);return "Shell"+(n?" · "+n.name:"")}
 if(POP.kind==="shortcut")return POP.title||"Shortcut";
 if(POP.kind==="screen"){const [nid,mon]=POP.arg.split("/"),n=nodeById(nid);return (+mon===-1?"All screens":"Screen "+((+mon||0)+1))+(n?" · "+n.name:"")}
 if(POP.kind==="tile"){const [nid]=POP.arg.split("/"),n=nid.startsWith("p:")?(S.site.devices||[]).find(x=>x.id===nid.slice(2)):nodeById(nid);return (POP.tileTitle||"Tile")+(n?" · "+n.name.split(" (")[0]:"")}
 const n=nodeById(POP.arg);return k[0]+(n?" · "+n.name:"")}

// Transparency (0.6.9): two sliders in the title bar. "Background" makes the window's
// background and title bar see-through while text and controls stay solid; "Content"
// fades the whole window. With the mouse over the window it is solid again, so it can be
// read and used; it goes back when the mouse leaves. Windows app only.
IC.tiles='<rect x="3" y="3" width="8" height="8" rx="2"/><rect x="13" y="3" width="8" height="8" rx="2"/><rect x="3" y="13" width="8" height="8" rx="2"/><rect x="13" y="13" width="8" height="8" rx="2"/>';
const PW={hover:false,focus:document.hasFocus(),preview:0};
// 0.7.0: the background and title bar can go fully clear (100) while tiles are shown, and the
// tiles' own background has a slider of its own, so tiles can float on the desktop. With no
// tile on show the window stays at least a little visible, so it cannot be lost.
const popHasTiles=()=>!!document.querySelector("#view .tile");
const popTiles=()=>POP&&/^(monitor|tile|addon)$/.test(POP.kind);
const popBgT=()=>popTiles()?Math.max(0,Math.min(popHasTiles()?100:90,+POP.cfg.bgT||0)):0;
const popTileT=()=>popTiles()?Math.max(0,Math.min(100,POP.cfg.tileT!=null?+POP.cfg.tileT:popBgT())):0;
const popFgT=()=>POP?Math.max(0,Math.min(90,POP.cfg.fgT!=null?+POP.cfg.fgT:Math.round(100-(POP.cfg.opacity||1)*100))):0;
// The computers a screen window can show: the Windows PCs whose screen you may see.
function popPcs(){if(!POP||(POP.kind!=="screen"&&POP.kind!=="shortcut"))return[];
 return((S.site||{}).nodes||[]).filter(n=>hasRtc(n)&&canRemote(n)&&can("remote.desktop",n.id))}
const popPcNow=()=>POP.kind==="screen"?POP.arg.split("/")[0]:((typeof scGet==="function"&&scGet(POP.arg))||{}).node;
function popPcMenu(at){const had=document.querySelector(".pbpcs");if(had){had.remove();return}
 const m=document.createElement("div"),now=popPcNow();m.className="scmenu pbpcs";m.setAttribute("role","menu");
 m.innerHTML=popPcs().sort((a,c)=>c.online-a.online||a.name.localeCompare(c.name)).map(n=>`<button type="button" role="menuitemradio" aria-checked="${n.id===now}" data-pc="${esc(n.id)}" ${n.online||n.id===now?"":"disabled"}><span class="dot ${n.online?"on":""}"></span> ${esc(n.name)}${n.online?"":" · offline"}</button>`).join("");
 document.body.appendChild(m);const r=at.getBoundingClientRect();m.style.left=Math.max(8,Math.min(innerWidth-m.offsetWidth-8,r.left))+"px";m.style.top=(r.bottom+4)+"px";
 const off=e=>{if(e.type==="keydown"&&e.key!=="Escape")return;if(e.type==="pointerdown"&&(m.contains(e.target)||at.contains(e.target)))return;m.remove()};
 addEventListener("pointerdown",off,true);addEventListener("keydown",off,true);
 m.addEventListener("click",e=>{const x=e.target.closest("[data-pc]");if(!x)return;m.remove();if(x.dataset.pc!==now)popPcGo(x.dataset.pc)})}
// The same window shows the other computer: its connections end and the page loads again there.
function popPcGo(id){Object.values(RTC).forEach(R=>{try{R.end&&R.end()}catch(e){}});
 try{sessionStorage.removeItem("at_rtctabs")}catch(e){} // the screen and window tabs were the other PC's
 const route="screen/"+id+"/0";
 history.replaceState(null,"","#/pop/"+route);
 if(WV){WV.postMessage("win:route:"+route);scStart("screen-"+id,(nodeById(id)||{}).name||"Remote PC")}else window.name="atpop_"+route.replace(/\W/g,"_");
 location.reload()}
function popShell(){const b=$("#popbar");if(b===NOWHERE)return;document.body.classList.add("popwin");if(POP&&(POP.kind==="monitor"||POP.kind==="tile"))document.body.classList.add("popmon");
 const t=popTitle();document.title=t+" · Action Tunnel";
 // the Windows app gives each kind of addon its own window and taskbar icon
 if(WV&&POP.kind==="addon"&&!POP.icon){const c=((S.conns2||{}).connectors||[]).find(x=>x.id===POP.arg);if(c){POP.icon=c.type;WV.postMessage("win:icon:"+c.type)}}
 if(b.dataset.t===t)return;b.dataset.t=t;const K=POPKINDS[POP.kind]||["","window"];
 popUnroll(b);
 // a viewed file: previous, its number and next sit in the middle of the bar; Watch together and
 // Download beside the settings button
 const md=POP.kind==="media"?mediaData(POP.arg):null;let nav="",acts="";
 if(md&&md.names.length){const n=md.names[md.k],fk=fkind(n),sz=(md.sizes||{})[n],loc=joinLoc(md.loc,n),dis=md.names.length>1?"":"disabled";
  nav=`<span class="mpnav"${sz?` title="${esc(n)} · ${bytes(sz)}"`:""}><button data-mp="p" title="Previous (←)" aria-label="Previous" ${dis}>${svg("back",16)}</button><span class="mpnum">${md.k+1} of ${md.names.length}</span><button data-mp="n" class="mpnext" title="Next (→)" aria-label="Next" ${dis}>${svg("back",16)}</button></span>`;
  acts=((fk==="video"||fk==="audio")&&md.loc.startsWith("n/")?`<button class="pbtx" data-act="watchFile" data-arg="${esc(loc)}" title="Create a room where others watch or listen with you, in step">${svg("play",14)}Watch together</button>`:"")+
   `<a class="pbdl" href="${esc("/api/fs/read?loc="+encodeURIComponent(loc))}" download="${esc(n)}" title="Download" aria-label="Download">${svg("download",16)}</a>`}
 const mini=popPixel()&&(POP.kind==="media"||POP.kind==="watch")?`<button data-pw="unmini" title="Back to the full window" aria-label="Back to the full window">${svg("window",16)}</button>`:"";
 const pick=popPcs().length>1,pcName=pick?(nodeById(popPcNow())||{}).name||t:""; // the screen buttons already say which screen // a screen window's title lists the computers
 b.innerHTML=`<span class="pbicon" style="color:var(--accent);display:flex">${svg(K[1],16)}</span>${pick?`<b class="pbpick"><button type="button" data-pcpick title="Show another computer's screen" aria-haspopup="menu"><span style="white-space:nowrap">${esc(pcName)}</span><svg width="10" height="10" viewBox="0 0 12 12" aria-hidden="true"><path d="M2 4l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.4"/></svg></button></b>`:`<b>${esc(t)}</b>`}<span class="pbfill"></span>${nav}
  <span id="pbtools" class="pbtools"></span>${acts}
  ${WV&&!popPlain()?`${popTiles()?`<label class="pslide" title="Window background and title bar transparency">${svg("window",14)}<input type="range" data-pws="bgT" min="0" max="100" step="5" value="${popBgT()}" aria-label="Window and title bar transparency"></label>
  <label class="pslide" title="Tile background transparency (text stays solid)">${svg("tiles",14)}<input type="range" data-pws="tileT" min="0" max="100" step="5" value="${popTileT()}" aria-label="Tile background transparency"></label>`:""}
  <label class="pslide" title="Transparency of everything in the window">${svg("eye",14)}<input type="range" data-pws="fgT" min="0" max="90" step="5" value="${popFgT()}" aria-label="Content transparency"></label>
  <button data-pw="top" aria-pressed="${!!POP.cfg.top}" title="Keep on top of other windows" aria-label="Keep on top">${svg("pin",16)}</button>`:""}
  <button data-pw="gear" title="This window's theme" aria-label="Window theme">${svg("settings",16)}</button>
  ${WV?`<button data-pw="min" title="Minimise" aria-label="Minimise"><svg width="12" height="12" viewBox="0 0 12 12"><path d="M1 6h10" stroke="currentColor"/></svg></button>`:""}
  ${WV?`<button data-pw="max" title="Maximise" aria-label="Maximise"><svg width="12" height="12" viewBox="0 0 12 12"><rect x="1.5" y="1.5" width="9" height="9" fill="none" stroke="currentColor"/></svg></button>`:""}
  ${mini}<button data-pw="close" class="x" title="Close" aria-label="Close"><svg width="12" height="12" viewBox="0 0 12 12"><path d="M1.5 1.5l9 9M10.5 1.5l-9 9" stroke="currentColor"/></svg></button>`;
 if(!b.dataset.wired){b.dataset.wired="1";popRollWire(b);
  b.addEventListener("click",e=>{const pc=e.target.closest("[data-pcpick]");if(pc){popPcMenu(pc);return}
   const s=e.target.closest("[data-mp]");if(s){if(POP.step)POP.step(s.dataset.mp==="n"?1:-1);return}
   const x=e.target.closest("[data-pw]");if(!x)return;const k=x.dataset.pw;
   if(k==="close"){if(WV)WV.postMessage("win:close");else window.close()}
   else if(k==="min")WV&&WV.postMessage("win:min");
   else if(k==="max")WV&&WV.postMessage("win:max");
   else if(k==="top"){POP.cfg.top=!POP.cfg.top;popSave();x.setAttribute("aria-pressed",POP.cfg.top)}
   else if(k==="unmini")popMini(false);
   else if(k==="gear")popSettings()});
  // the sliders show their effect while they move, even with the mouse over the window
  b.addEventListener("input",e=>{const x=e.target.closest("[data-pws]");if(!x)return;POP.cfg[x.dataset.pws]=+x.value;delete POP.cfg.opacity;PW.preview=Date.now();popApply();clearTimeout(PW.pt);PW.pt=setTimeout(()=>{popSave()},1600)});
  b.addEventListener("dblclick",e=>{if(e.target.closest("button,a,input,.pbmenu"))return;if(POP.mini)popMini(false);else if(WV)WV.postMessage("win:max")});
  // 0.7.2: in the Windows app the window reports the pointer from its bounds ("win:hover:1/0");
  // the page's own enter/leave fire over see-through (click-through) pixels and made it blink
  const de=document.documentElement,setH=h=>{if(PW.hover===h)return;PW.hover=h;popApply()};
  // 0.9.3: the window turns solid only while the pointer is over it AND it is the active window,
  // so passing over a see-through window (or one behind another) leaves it see-through
  const setF=f=>{if(PW.focus===f)return;PW.focus=f;popApply()};
  if(WV){WV.addEventListener("message",e=>{if(e.data==="win:hover:1"){PW.native=true;setH(true)}else if(e.data==="win:hover:0"){PW.native=true;setH(false)}
   else if(e.data==="win:maximized"||e.data==="win:normal")PW.max=e.data==="win:maximized";
   else if(e.data==="win:focus:1"){PW.nfocus=true;setF(true)}else if(e.data==="win:focus:0"){PW.nfocus=true;setF(false)}})}
  addEventListener("focus",()=>{if(!PW.nfocus)setF(true)});addEventListener("blur",()=>{if(!PW.nfocus)setF(false)});
  de.addEventListener("mouseenter",()=>{if(!PW.native)setH(true)});
  de.addEventListener("mouseleave",e=>{if(PW.native)return;if(e.clientX>0&&e.clientY>0&&e.clientX<innerWidth-1&&e.clientY<innerHeight-1)return;setH(false)});
  popApply()}}

// A narrow window (after 1.0.2): Close is always on the bar. Whatever else does not fit beside it
// moves into a drop-down behind an arrow, stacked, and comes back when there is room. The items
// themselves move (not copies), so their values and handlers keep working. A comment holds each
// one's place on the bar.
const PR_NOTUNIT=".pbicon,b,input.wtren,.mpnav,.pbmid,.pbfill,.pbmenu,.pbmore,[data-pw=close]";
function popUnits(b){const out=[],walk=p=>{for(const n of p.childNodes){
  if(n.nodeType===8){if(n._u)out.push(n._u);continue}
  if(n.nodeType!==1||n.matches(PR_NOTUNIT))continue;
  // the remote screen's controls roll up one by one, not as one block
  if(n.matches(".rtcbtns"))walk(n);else out.push(n)}};
 walk(b);return out}
// the lowest number rolls up first
const popRank=u=>u.matches(".rtcst")?0:u.matches(".pslide")?1:u.matches("[data-pw=top]")?3:u.matches("[data-pw=gear],[data-pw=rename]")?4:u.matches(".pbtools,[data-rw=full],[data-rw=set]")?5:u.matches("[data-pw=min]")?6:u.matches("[data-pw=max]")?7:2;
function popUnroll(b){popUnits(b).forEach(u=>{if(u._home){u._home.replaceWith(u);u._home=null}});
 b.querySelectorAll(":scope>.pbmenu,:scope>.pbmore").forEach(x=>x.remove())}
function popRollOpen(b,on){const m=b.querySelector(":scope>.pbmenu"),a=b.querySelector(":scope>.pbmore");if(!m||!a)return;
 m.hidden=!on;a.setAttribute("aria-expanded",on)}
function popRoll(b){const close=b.querySelector(":scope>[data-pw=close]"),title=b.querySelector(":scope>b"),icon=b.querySelector(":scope>.pbicon");
 if(!close||!b.clientWidth)return;
 // the mini player's bar is its title, restore and Close only
 if(POP.mini){popUnroll(b);popMarquee(b);return}
 let more=b.querySelector(":scope>.pbmore"),menu=b.querySelector(":scope>.pbmenu");
 if(!more){more=document.createElement("button");more.type="button";more.className="pbmore";more.hidden=true;more.title="More";more.setAttribute("aria-label","More");more.setAttribute("aria-expanded","false");
  more.innerHTML='<svg width="12" height="12" viewBox="0 0 12 12"><path d="M2 4l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.4"/></svg>';
  menu=document.createElement("div");menu.className="pbmenu";menu.hidden=true;close.before(menu);
  // the arrow goes left of the window's buttons, so they never move
  (b.querySelector(":scope>[data-pw=top]")||b.querySelector(":scope>[data-pw=gear]")||b.querySelector(":scope>[data-pw=min]")||close).before(more)}
 const units=popUnits(b),gap=6;
 // an item in the drop-down keeps the width it had on the bar; the status text keeps its widest
 units.forEach(u=>{if(u._home)return;const w=u.offsetWidth;u._w=w&&u.matches(".rtcst")?Math.max(w,u._w||0):w});
 const width=u=>u._w?u._w+gap:0;
 const lead=b.clientWidth?16+(icon?icon.offsetWidth+gap:0)+(title&&title.classList.contains("pbpick")?title.offsetWidth:Math.min(90,title&&title.offsetWidth?title.scrollWidth:90))+gap:0;
 const roll=new Set();
 // roll up the lowest ranked until what is left fits in room
 const fitIn=(list,room)=>{let need=list.reduce((s,u)=>s+width(u),0);if(need<=room)return;room-=36+gap;
  list.map((u,i)=>[popRank(u),-i,u]).sort((a,c)=>a[0]-c[0]||a[1]-c[1]).forEach(([,,u])=>{if(need>room&&u._w){roll.add(u);need-=width(u)}})};
 // a remote screen's screen buttons stay in the middle: each side fits in its own half
 const mid=b.querySelector(":scope>.pbmid"),mw=mid?mid.offsetWidth:0,half=(b.clientWidth-mw)/2,centred=mw>0&&half>=240&&half>=lead+44; // a long computer name takes the room, never the other way
 if(mid)mid.classList.toggle("flow",!centred);
 if(centred){const left=u=>!!((u._home||u).compareDocumentPosition(mid)&Node.DOCUMENT_POSITION_FOLLOWING);
  fitIn(units.filter(left),half-lead-gap);fitIn(units.filter(u=>!left(u)),half-close.offsetWidth-gap*2)}
 else{const nav=b.querySelector(":scope>.mpnav");
  fitIn(units,b.clientWidth-lead-gap-close.offsetWidth-(nav?nav.offsetWidth+gap:0)-(mw?mw+gap:0))}
 units.forEach(u=>{if(roll.has(u)&&!u._home){const h=document.createComment("rolled");h._u=u;u.before(h);u._home=h;menu.append(u)}
  else if(!roll.has(u)&&u._home){u._home.replaceWith(u);u._home=null}});
 // the drop-down lists them in the bar's order (moved only when that changed: a slider may be in use)
 units.filter(u=>u._home).forEach((u,i)=>{if(menu.children[i]!==u)menu.insertBefore(u,menu.children[i]||null)});
 // icon-only buttons and the sliders get their names in the drop-down
 menu.querySelectorAll("button,a.pbdl,label.pslide").forEach(x=>{const n=x.matches("label")?x.querySelector("input"):x,t=n&&(n.getAttribute("aria-label")||n.getAttribute("title"));
  if(t&&!x.textContent.trim()&&x.dataset.lbl!==t)x.dataset.lbl=t});
 more.hidden=!roll.size;if(!roll.size)popRollOpen(b,false);
 popCenter(b)}
// The arrows and the number sit in the middle of the window while both sides leave room for that;
// in a narrow window they take their place in the row instead.
function popCenter(b){const nav=b.querySelector(":scope>.mpnav"),t=b.querySelector(":scope>b");if(!t)return;
 if(!nav){t.style.maxWidth="";return}
 let right=4;for(let n=nav.nextElementSibling;n;n=n.nextElementSibling)if(!n.matches(".pbmenu")&&n.offsetWidth)right+=n.offsetWidth+6;
 const half=(b.clientWidth-nav.offsetWidth)/2,left=half-12-((b.querySelector(":scope>.pbicon")||{}).offsetWidth||0)-12,mid=half>=right+6&&left>=60;
 nav.classList.toggle("mid",mid);t.style.maxWidth=mid?left+"px":""}
// A title too long for the mini player scrolls to its end and back.
function popMarquee(b){const t=b.querySelector(":scope>b");if(!t)return;t.style.maxWidth="";
 let s=t.firstElementChild;if(!s){s=document.createElement("span");s.textContent=t.textContent;t.textContent="";t.append(s)}
 const over=Math.ceil(s.scrollWidth||s.offsetWidth)-t.clientWidth,on=t.classList.contains("scroll");
 if(over>1){if(!on||t._over!==over){t._over=over;t.style.setProperty("--mq",-over+"px");t.style.setProperty("--mqt",Math.max(6,over/20+4)+"s");t.classList.add("scroll")}}
 else if(on&&s.offsetWidth<=t.clientWidth){t.classList.remove("scroll");t._over=0}}
// The mini player (Windows app): the pop-out itself becomes a small window on top of the others.
// The browser's own picture-in-picture window is labelled with the page's address, which a page
// cannot change, so the Windows app does not use it.
function popMini(on,vid){if(!POP||!!POP.mini===on)return;
 if(on&&document.fullscreenElement){document.exitFullscreen().then(()=>setTimeout(()=>popMini(true,vid),200)).catch(()=>{});return}
 POP.mini=on;document.body.classList.toggle("popmini",on);const b=$("#popbar");popRollOpen(b,false);
 if(on){const vw=vid&&vid.videoWidth||16,vh=vid&&vid.videoHeight||9,r=Math.max(.3,Math.min(1.8,vh/vw));
  const w=r>1?Math.max(240,Math.round(400/r)):420;WV.postMessage("win:mini:"+w+":"+(40+Math.round(w*r)))}
 else WV.postMessage("win:mini:0");
 const t=popTitle();document.title=t+" · Action Tunnel";b.dataset.t=POP.kind==="watch"&&WT.w&&WT.w.room?wtTitle(WT.w.room):t;
 const tb=b.querySelector(":scope>b");if(tb){tb.classList.remove("scroll");tb._over=0;tb.textContent=t}
 popRoll(b)}
function popRollWire(b){let raf=0;const opts={subtree:true,childList:true,characterData:true,attributes:true,attributeFilter:["style","class","hidden"]};
 const mo=new MutationObserver(()=>later());
 const later=()=>{if(!raf)raf=requestAnimationFrame(()=>{raf=0;popRoll(b);mo.takeRecords()})};
 mo.observe(b,opts);new ResizeObserver(later).observe(b);
 b.addEventListener("click",e=>{const a=e.target.closest(".pbmore");if(a)popRollOpen(b,a.getAttribute("aria-expanded")!=="true")});
 // a press anywhere else closes the drop-down; its own items, and what they open, leave it open
 document.addEventListener("pointerdown",e=>{if(!e.target.closest(".pbmenu,.pbmore,.rtcdrop,.ctxmenu,dialog,#toast"))popRollOpen(b,false)},true);
 document.addEventListener("keydown",e=>{if(e.key==="Escape")popRollOpen(b,false)});
 // a press inside a frame (PDF, saved website) never reaches this page: it takes the focus instead
 addEventListener("blur",()=>setTimeout(()=>{if(document.activeElement&&document.activeElement.tagName==="IFRAME")popRollOpen(b,false)}));
 later()}

function popSave(){try{localStorage.setItem("at_pop_"+POP.key,JSON.stringify(POP.cfg))}catch(e){}popApply()}
// the page's own background colours with the chosen transparency
// 0.9.2: the Windows app's window composes per pixel with the desktop ("glass"), so the content
// slider fades the page itself (text, tiles, title bar and buttons) and the window's own frame
// line goes too. A whole-window fade (Form.Opacity) did not reach the WebView2 content. The Linux
// app has no glass: there the window itself fades.
const popPixel=()=>WV&&!(window.webkit&&window.webkit.messageHandlers);
function popGlass(){if(!POP)return;const solid=popSolid(),a=solid?1:1-popBgT()/100,ta=solid?1:1-popTileT()/100,fa=solid||!popPixel()?1:1-popFgT()/100,r=document.documentElement;
 r.dataset.popfocus=PW.focus?"1":"0";
 const sp=PAL.find(x=>x[0]===theme.pal)||PAL[0];r.style.setProperty("--popsolid",vars(sp,isDark()).surface);
 if(fa<1)r.style.setProperty("--popfade",fa.toFixed(2));else r.style.removeProperty("--popfade");
 if(a<1)r.style.setProperty("--popbar-fg",a.toFixed(2));else r.style.removeProperty("--popbar-fg");
 if(a>=1&&ta>=1&&fa>=1){r.style.removeProperty("--popborder");if(r.dataset.glass){delete r.dataset.glass;r.style.removeProperty("--popbar");applyTheme()}return}
 const p=PAL.find(x=>x[0]===theme.pal)||PAL[0],v=vars(p,isDark());r.dataset.glass="1";const mix=(c,x)=>`color-mix(in srgb, ${c} ${Math.round(x*100)}%, transparent)`;
 r.style.setProperty("--bg",mix(v.bg,a));r.style.setProperty("--popbar",mix(v.surface,a));
 if(a<1)r.style.setProperty("--popborder",a<=0?"transparent":mix(`color-mix(in srgb,${v.line} 72%,${v.text} 28%)`,a));else r.style.removeProperty("--popborder");
 ["surface","raised"].forEach(k=>r.style.setProperty("--"+k,mix(v[k],ta)));
 // fully clear tiles lose their outline as well: only the text floats
 if(v.line)r.style.setProperty("--line",mix(v.line,Math.min(1,ta*1.5)))}
// 0.9.2: a message goes to the window only when its value changes. Setting "keep on top" again
// (even to off) lifted the window over the others each time the pointer crossed it.
const popSolid=()=>PW.hover&&PW.focus&&Date.now()-PW.preview>1500;
function popSend(k,v){PW.sent=PW.sent||{};if(PW.sent[k]===v)return;PW.sent[k]=v;WV.postMessage("win:"+k+":"+v)}
// Every pop-out of the Windows app is borderless, whatever its kind: a window that keeps Windows'
// frame shows a strip above the page's own title bar, which looks like a second title bar. Keep
// "frame" above every early return, so a new kind of pop-out cannot miss it (popframe_test.go).
function popFrameless(){if(!popPixel())return;popSend("frame",0);document.body.classList.add("popbare")}
function popApply(){if(!WV)return;popFrameless();
 if(popPlain()){popSend("opacity",1);return}
 const solid=popSolid(),px=popPixel();
 if(popBgT()>0||popTileT()>0||(px&&popFgT()>0))popSend("glass",1);
 popSend("opacity",solid||px?1:+(1-popFgT()/100).toFixed(2));popSend("top",POP.cfg.top?1:0);
 popGlass();
 // after a slider preview, become solid again if the mouse is still over the window
 if(PW.hover&&PW.focus&&!solid){clearTimeout(PW.st);PW.st=setTimeout(popApply,1600)}}

async function popSettings(){const c=POP.cfg;
 const r=await dialog({title:"This window",ok:"Save",
  body:`<p class="xs muted">Only this ${esc(popTitle())} window. The rest of Action Tunnel keeps its own theme.${WV?" Transparency and keep-on-top are in the title bar.":""}</p>
   <div class="swatches" id="popsw">${["(same as Action Tunnel)"].concat(PAL.map(p=>p[0])).map(n=>{const p=PAL.find(x=>x[0]===n);const on=n==="(same as Action Tunnel)"?!c.pal:c.pal===n;
    return `<button type="button" class="swatch" data-psw="${esc(p?n:"")}" aria-pressed="${on}" style="${on?"outline:2px solid var(--accent);outline-offset:2px;":""}${p?`background:hsl(${p[1]} ${p[2]}% 10%);color:#eee`:""}"><span>${p?`<i style="background:${p[3]}"></i><i style="background:${p[5]}"></i>`:""}</span>${esc(n)}</button>`}).join("")}</div>
   <label class="f">Light or dark<select name="mode">${[["system","Like Windows"],["dark","Dark"],["light","Light"]].map(([v,l])=>`<option value="${v}" ${(c.mode||"system")===v?"selected":""}>${l}</option>`).join("")}</select></label>
   ${WV?"":`<p class="xs muted">Transparency and "keep on top" are in the Windows app's pop-out windows.</p>`}`,
  init:d=>{let pick=c.pal||"";d.querySelector("#popsw").onclick=e=>{const x=e.target.closest("[data-psw]");if(!x)return;pick=x.dataset.psw;d.querySelectorAll("[data-psw]").forEach(y=>{const on=y===x;y.setAttribute("aria-pressed",on);y.style.outline=on?"2px solid var(--accent)":"";y.style.outlineOffset="2px"});d.dataset.pick=pick};d.dataset.pick=pick},
  onOk:(v,d)=>({pal:d.dataset.pick,mode:v.mode})});
 if(!r)return;
 Object.assign(POP.cfg,r);if(!r.pal)delete POP.cfg.pal;
 if(POP.cfg.pal)theme={mode:POP.cfg.mode||"system",pal:POP.cfg.pal,sync:false};
 else{try{const t=JSON.parse(localStorage.getItem("at_theme"));theme=Object.assign({mode:"system",pal:"Glacier"},t||{},S.me&&S.me.theme&&S.me.theme.sync!==false?S.me.theme:{});theme.mode=POP.cfg.mode||theme.mode}catch(e){}}
 applyTheme();popSave()}

// ---------- an addon in a pop-out (0.6.9): "#/pop/addon/<id>" ----------
VIEWS.addon=async V=>{const id=POP?POP.arg:S.sub;V.innerHTML='<p class="empty">Loading…</p>';
 if(!S.conns2||!S.conns2.connectors){try{S.conns2=await api("/api/connectors");S.conns2.t=Date.now()}catch(e){V.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}}
 const c=S.conns2.connectors.find(x=>x.id===id);if(!c){V.innerHTML='<p class="empty">This addon was removed.</p>';return}
 const pb=$("#popbar");if(pb!==NOWHERE){pb.dataset.t="";popShell()}
 V.innerHTML=`<div id="popaddon"></div>`;const el=$("#popaddon");
 const draw=async()=>{if(!el.isConnected)return;const h=nodeById(c.host);
  if(h&&!h.online){el.innerHTML=`<div class="banner warn"><span class="grow">${esc(h.name)} runs ${esc(c.name)} and is asleep.</span>${can("power.wake",h.id)?`<button class="btn pri sm" data-act="wake" data-arg="${esc(h.id)}">${svg("bolt",16)}Wake ${esc(h.name)}</button>`:""}</div>`;return}
  try{const v=await api("/api/connector?id="+c.id,undefined,undefined,c.host);addonBody(el,c,v)}catch(e){el.innerHTML=`<p class="warn">${esc(e.message)}</p>`}};
 every(5000,draw)};
// what an addon shows in a window: its own screen (qBittorrent, OctoPrint), or the generic one
function addonBody(el,c,v){
 if(c.type==="qbittorrent"&&v.status==="connected"&&v.raw){qbitView(el,c,v);if(QB.sel[c.id])qbDetail(el,c);return}
 if(c.type==="octoprint"&&v.status==="connected"&&v.raw){octoView(el,c,v);return}
 drawConn(c,v,el);const cb=el.querySelector(".row[style*=border-top]");if(cb)cb.remove()}

// ---------- media pop-out (0.7.1): "#/pop/media/<id>" ----------
// Files opens a picture, video, music, PDF or text file in a window of its own (double-click,
// or right-click › Open in a window). The list of files to step through is kept in this
// browser's storage under the id, so the window route stays short and plain.
function mediaData(id){try{return JSON.parse(localStorage.getItem("at_media_"+id)||"null")}catch(e){return null}}
function mediaPop(i,name){if(IN_DSM){dsmOpen(F.panes[i],name);return}const P=F.panes[i],names=P.ents.filter(e=>!e.dir&&poppable(e.name)&&fileMatch(P.filter,e.name)).map(e=>e.name);
 const k=Math.max(0,names.indexOf(name));const id=Math.random().toString(36).slice(2,12);
 try{Object.keys(localStorage).filter(x=>x.startsWith("at_media_")).slice(0,-20).forEach(x=>localStorage.removeItem(x));
  localStorage.setItem("at_media_"+id,JSON.stringify({loc:P.loc,names,k,sizes:Object.fromEntries(P.ents.filter(e=>names.includes(e.name)).map(e=>[e.name,e.size]))}))}catch(e){fviewFallback(i,name);return}
 ACT.popOut("media/"+id)}
function fviewFallback(i,name){if(viewable(name))ACT.fview(name,{dataset:{pane:i,inline:1}});else textView(joinLoc(F.panes[i].loc,name))}
VIEWS.media=V=>{const id=POP?POP.arg:S.sub,d=mediaData(id);if(!d||!d.names.length){V.innerHTML='<p class="empty">This file list is no longer available. Open the file again from Files.</p>';return}
 document.body.classList.add("mediapop");
 const src=n=>"/api/fs/read?preview=1&loc="+encodeURIComponent(joinLoc(d.loc,n));
 const show=()=>{const n=d.names[d.k],k=fkind(n),sz=(d.sizes||{})[n];try{localStorage.setItem("at_media_"+id,JSON.stringify(d))}catch(e){}
  if(POP&&POP.mini&&k!=="video")popMini(false);
  const pb=$("#popbar");if(pb!==NOWHERE){pb.dataset.t="";popShell()}document.title=n+" · Action Tunnel";
  V.innerHTML=`<div class="mpop"><div class="mpbody">${k==="image"?`<img src="${src(n)}" alt="${esc(n)}">`:k==="video"||k==="audio"?`<div class="mpplay"></div>`:/\.pdf$/i.test(n)?`<iframe src="${src(n)}" title="${esc(n)}" referrerpolicy="no-referrer"></iframe>`:`<pre class="ftext" tabindex="0"><span class="spin"></span></pre>`}</div></div>`;
  // 0.8.2b: video and music play in the media player (its bar, keys and full screen), without a room
  const pl=V.querySelector(".mpplay");if(pl)wtSolo(pl,{src:src(n),name:n,loc:joinLoc(d.loc,n),audio:k==="audio"});
  const pre=V.querySelector("pre.ftext");if(pre){const big=sz>4<<20;fetch(src(n),{credentials:"same-origin",headers:big?{Range:"bytes=0-4194303"}:{}}).then(async r=>{if(!r.ok)throw new Error("Could not read it ("+r.status+")");pre.textContent=(await r.text()).slice(0,4<<20)||"(empty)"}).catch(e=>{pre.innerHTML=`<span class="crit">${esc(e.message)}</span>`})}};
 const step=x=>{d.k=(d.k+x+d.names.length)%d.names.length;show()};
 if(POP)POP.step=step;
 document.onkeydown=e=>{if(e.target.closest("input,textarea,select"))return;if(e.key==="ArrowRight"||e.key==="PageDown")step(1);else if(e.key==="ArrowLeft"||e.key==="PageUp")step(-1);else if(e.key===" "){const m=V.querySelector("video,audio");if(m){e.preventDefault();m.paused?m.play():m.pause()}}};
 show()};

// ---------- a saved website in a pop-out (0.7.1): "#/pop/site/<copy id>" ----------
// A plain window (minimise, maximise, close and the theme) with the saved copy in it. The copy
// runs sandboxed: its scripts work, but cannot reach Action Tunnel or the signed-in account.
function webCopyCleanup(){
 const ot=document.getElementById("at-ftree");if(ot)ot.remove();
 const op=document.getElementById("at-jspop");if(op)op.remove();
 if(window._atSiteMsg){removeEventListener("message",window._atSiteMsg);window._atSiteMsg=null}
 if(window._atSiteKey){removeEventListener("keydown",window._atSiteKey);window._atSiteKey=null}
}
function webCopyEnsureCSS(){
 if(document.getElementById("atjscss"))return;
 const st=document.createElement("style");st.id="atjscss";
 st.textContent=`.at-jspop{position:fixed;top:44px;right:12px;width:min(380px,calc(100vw - 24px));max-height:calc(100vh - 96px);display:flex;flex-direction:column;background:var(--surface);color:var(--text);border:1px solid var(--line);border-radius:10px;box-shadow:0 12px 36px rgba(0,0,0,.45);z-index:200;overflow:hidden}
  .at-jspop-h{display:flex;align-items:center;gap:8px;padding:8px 10px;border-bottom:1px solid var(--line);background:var(--raised);cursor:move;user-select:none}
  .at-jspop-b{overflow:auto;padding:8px 10px;display:flex;flex-direction:column;gap:6px}
  .at-jsrow{display:flex;align-items:flex-start;gap:8px;padding:6px 8px;border:1px solid var(--line);border-radius:7px;background:var(--bg)}
  .at-jsrow.blk{opacity:.68}
  .at-jsflag{display:inline-block;padding:1px 5px;border-radius:4px;font-size:10px;font-weight:700;letter-spacing:.02em;margin-right:3px}
  .at-jsflag.f-popup,.at-jsflag.f-click-hijack{background:rgba(244,63,94,.2);color:#fb7185}
  .at-jsflag.f-obfuscated{background:rgba(245,158,11,.2);color:#fbbf24}
  .at-jsflag.f-3rd-party{background:rgba(99,102,241,.2);color:#a5b4fc}
  .at-jsf{display:flex;align-items:center;gap:6px;padding:8px 10px;border-top:1px solid var(--line);background:var(--raised)}
  .at-ftree{position:fixed;top:44px;left:12px;width:min(420px,calc(100vw - 24px));max-height:calc(100vh - 96px);display:flex;flex-direction:column;background:var(--surface);color:var(--text);border:1px solid var(--line);border-radius:10px;box-shadow:0 12px 36px rgba(0,0,0,.45);z-index:201;overflow:hidden}
  .at-ft-row{display:flex;align-items:center;gap:6px;padding:3px 6px;border-radius:5px;position:relative;overflow:hidden;font-size:12px}
  .at-ft-bar{position:absolute;left:0;top:0;bottom:0;background:color-mix(in srgb,var(--accent) 18%,transparent);pointer-events:none;z-index:0}
  .at-ft-row>*:not(.at-ft-bar){position:relative;z-index:1}
  .at-ft-det>summary{list-style:none;cursor:pointer}
  .at-ft-det>summary::-webkit-details-marker{display:none}
  .at-ft-kids{padding-left:14px;border-left:1px solid var(--line);margin-left:8px}`;
 document.head.appendChild(st);
}
const webCopySandbox=allowPopups=>allowPopups?"allow-scripts allow-forms allow-popups allow-modals allow-downloads":"allow-scripts allow-forms allow-downloads";
function webCopyMountViewer({id,t,frame:f,stat,toolsSlot,btnCls}){
 webCopyEnsureCSS();webCopyCleanup();
 const canEdit=canAny("files.transfer");
 const hidden=Object.assign({},t.hidden||{});
 let blockedScripts=new Set(t.blockedScripts||[]);
 let allowPopups=!!t.allowPopups;
 let pageScripts=[],popupBlocked=0,jsOpen=false,jsDirty=false;
 let treeOpen=false,treeData=null,treeLoading=false,treeErr="",treePos=null;
 let curPage="",picking=false,videoCount=0,wantPage=false;
 const h5Key="at_wc_html5_"+id;
 // the generic player unless it was switched off for this copy (1.0.7)
 let html5Mode=true;try{html5Mode=localStorage.getItem(h5Key)!=="0"}catch(e){}
 // Back: the pages of the copy seen so far. A sandboxed frame's history cannot be used from
 // here, and a page that is not ours (nothing says "ready") leaves only this way out.
 const trail=[];let heard=false,strayed=false;
 f.addEventListener("load",()=>{strayed=!heard;heard=false});
 f._atBack=()=>{if(!strayed&&trail.length>1)trail.pop();if(trail.length){curPage=trail[trail.length-1];f.src=reloadUrl()}else f.src=safeUrl(t.url)};
 const relFromPath=p=>{if(!p)return"";const m=/^\/webcopy\/[^/]+\/(.*)$/.exec(p);return m?decodeURIComponent(m[1]):""};
 curPage=relFromPath(t.url);
 const sbAttr=()=>webCopySandbox(allowPopups);
 const post=msg=>{try{f.contentWindow&&f.contentWindow.postMessage(msg,"*")}catch(_){}};
 const countPage=()=>((hidden[curPage]||[]).length);
 const isScriptBlocked=s=>blockedScripts.has(s.id)||(s.host&&blockedScripts.has("host:"+s.host));
 const flaggedCount=()=>pageScripts.filter(s=>(s.flags||[]).length>0).length;
 const cls=btnCls?` class="${btnCls}"`:"";
 if(!IC.linkurl)IC.linkurl='<path d="M10 14a4 4 0 0 0 6 .4l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-6-.4l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>';
 const drawTools=()=>{const slot=typeof toolsSlot==="function"?toolsSlot():toolsSlot;if(!slot||slot===NOWHERE)return;const n=countPage(),fl=flaggedCount(),bl=blockedScripts.size;
  const scTitle=`Scripts & popups${fl?" ("+fl+" flagged)":""}${bl?" · "+bl+" blocked":""}${popupBlocked?" · "+popupBlocked+" popup(s) blocked":""}`;
  const vTitle=html5Mode?"Switch back to the page's video player":"Replace video player with generic HTML5 player (←/→ ±10s, ↑/↓ volume)";
  slot.innerHTML=`<button${cls} data-svt="tree" aria-pressed="${treeOpen}" title="Saved files & disk space tree" aria-label="Saved files tree"${treeOpen?' style="color:var(--accent)"':""}>${svg("folder",16)}</button>`+
   `<button${cls} data-svt="html5" aria-pressed="${html5Mode}" title="${esc(vTitle)}" aria-label="${esc(vTitle)}"${html5Mode?' style="color:var(--accent)"':""}>${svg("video",16)}</button>`+
   `<button${cls} data-svt="link" title="Copy this page's original address" aria-label="Copy this page's original address">${svg("linkurl",16)}</button>`+
   (canEdit?`<button${cls} data-svt="scripts" aria-pressed="${jsOpen}" title="${esc(scTitle)}" aria-label="Scripts and popups"${jsOpen?' style="color:var(--accent)"':(popupBlocked||fl?' style="color:var(--warn,#f59e0b)"':"")}>${svg("admin",16)}</button>`+
   (n?`<button${cls} data-svt="hidden" title="Manage ${n} hidden element${n===1?"":"s"} on this page" aria-label="Manage hidden elements">${svg("eye",16)}</button>`:"")+
   `<button${cls} data-svt="pick" aria-pressed="${picking}" title="${picking?"Click an element on the page to hide it (Esc to stop)":"Hide elements on this saved copy"}" aria-label="Hide elements"${picking?' style="color:var(--crit)"':""}>${svg("eyeoff",16)}</button>`:"");
  slot.onclick=e=>{const b=e.target.closest("[data-svt]");if(!b)return;
   if(b.dataset.svt==="pick")setPick(!picking);
   else if(b.dataset.svt==="hidden")manageHidden();
   else if(b.dataset.svt==="link"){wantPage=true;post({at:"getPage"})}
   else if(b.dataset.svt==="html5"){html5Mode=!html5Mode;try{localStorage.setItem(h5Key,html5Mode?"1":"0")}catch(_){}
    post({at:"videoPlayer",mode:html5Mode?"html5":"page"});drawTools();
    if(stat)stat.textContent=html5Mode?"Generic HTML5 video player enabled (←/→ ±10s, ↑/↓ volume, Space play/pause).":"Using the page's own video player.";
    toast(html5Mode?"Generic HTML5 video player on (←/→ ±10s, ↑/↓ volume)":"Switched back to page's video player",2600)}
   else if(b.dataset.svt==="scripts"){jsOpen=!jsOpen;drawTools();drawJSPanel()}
   else if(b.dataset.svt==="tree"){treeOpen=!treeOpen;drawTools();drawTreePanel();if(treeOpen&&!treeData&&!treeLoading)loadTree()}}};
 const loadTree=async()=>{treeLoading=true;treeErr="";drawTreePanel();
  try{treeData=await api("/api/webcopies/tree?id="+encodeURIComponent(id))}catch(e){treeErr=e.message}
  treeLoading=false;drawTreePanel()};
 const renderTreeNode=(nd,total,open)=>{const pct=total>0?Math.max(0,Math.min(100,100*nd.size/total)):0;
  const bar=`<span class="at-ft-bar" style="width:${pct.toFixed(1)}%"></span>`;
  const right=`<span class="xs muted num" style="flex:none">${bytes(nd.size)} <span style="opacity:.7">(${pct.toFixed(pct>=10?0:1)}%)</span></span>`;
  if(!nd.dir)return `<div class="at-ft-row">${bar}${svg("file",13)}<span class="ell grow" title="${esc(nd.path)}">${esc(nd.name)}</span>${right}</div>`;
  const kids=(nd.kids||[]).map(k=>renderTreeNode(k,total,false)).join("");
  return `<details class="at-ft-det"${open?" open":""}><summary class="at-ft-row">${bar}${svg("folder",13)}<b class="ell grow" title="${esc(nd.path||nd.name)}">${esc(nd.name)} <span class="xs muted" style="font-weight:400">(${nd.files})</span></b>${right}</summary><div class="at-ft-kids">${kids||'<p class="xs muted" style="padding:2px 6px">Empty</p>'}</div></details>`};
 const drawTreePanel=()=>{let p=document.getElementById("at-ftree");
  if(!treeOpen){if(p)p.remove();return}
  if(!p){p=document.createElement("div");p.id="at-ftree";p.className="at-ftree";document.body.appendChild(p);
   if(treePos){p.style.left=treePos.x+"px";p.style.top=treePos.y+"px"}}
  const rt=treeData&&treeData.tree,total=rt?rt.size:0;
  const body=treeLoading?`<p class="xs muted" style="padding:12px 6px">Scanning saved files…</p>`:
   treeErr?`<p class="xs crit" style="padding:12px 6px">${esc(treeErr)}</p>`:
   rt?renderTreeNode(rt,total,true)+(treeData.truncated?`<p class="xs muted" style="padding:6px">Showing first ${treeData.entries} items.</p>`:""):
   `<p class="xs muted" style="padding:12px 6px">No files found.</p>`;
  p.innerHTML=`<div class="at-jspop-h" data-ftdrag>${svg("folder",15)}<b class="small grow">Saved files${rt?` · ${bytes(total)} (${rt.files})`:""}</b><button class="btn sm icon ghost" type="button" data-ftrel title="Refresh" aria-label="Refresh">${svg("refresh",14)}</button><button class="btn sm icon ghost" type="button" data-ftx aria-label="Close">${svg("x",14)}</button></div>
   <div class="at-jspop-b">${body}</div>`;
  const hdr=p.querySelector("[data-ftdrag]");
  hdr.onpointerdown=e=>{if(e.target.closest("button"))return;const r=p.getBoundingClientRect(),ox=e.clientX-r.left,oy=e.clientY-r.top;
   const mv=ev=>{const x=Math.max(8,Math.min(innerWidth-r.width-8,ev.clientX-ox)),y=Math.max(36,Math.min(innerHeight-80,ev.clientY-oy));
    treePos={x,y};p.style.left=x+"px";p.style.top=y+"px"};
   const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up)};
   addEventListener("pointermove",mv);addEventListener("pointerup",up)};
  p.querySelector("[data-ftx]").onclick=()=>{treeOpen=false;drawTools();drawTreePanel()};
  p.querySelector("[data-ftrel]").onclick=()=>{if(!treeLoading)loadTree()}};
 const setPick=v=>{picking=!!v;post({at:"pick",on:picking});drawTools();
  if(stat)stat.textContent=picking?"Hide mode: click any element on the page to hide it permanently (Esc to stop).":"Saved copy · works without the internet."};
 const reloadUrl=()=>{const m=/^(\/webcopy\/[^/]+\/)/.exec(t.url);return m&&curPage?m[1]+curPage.split("/").map(encodeURIComponent).join("/"):safeUrl(t.url)};
 const reloadFrame=()=>{jsDirty=false;popupBlocked=0;f.setAttribute("sandbox",sbAttr());f.src=reloadUrl();drawJSPanel();drawTools()};
 const saveScripts=async(body)=>{const r=await api("/api/webcopies/scripts","POST",Object.assign({id},body));
  blockedScripts=new Set(r.blockedScripts||[]);allowPopups=!!r.allowPopups;jsDirty=true;drawTools();drawJSPanel()};
 let panelPos=null;
 const drawJSPanel=()=>{let p=document.getElementById("at-jspop");
  if(!jsOpen){if(p)p.remove();return}
  if(!p){p=document.createElement("div");p.id="at-jspop";p.className="at-jspop";document.body.appendChild(p);
   if(panelPos){p.style.left=panelPos.x+"px";p.style.top=panelPos.y+"px";p.style.right="auto"}}
  const items=pageScripts.map((s,i)=>{const blk=isScriptBlocked(s);
   const badges=(s.flags||[]).map(fl=>`<span class="at-jsflag f-${esc(fl)}">${esc(fl)}</span>`).join("");
   const sub=s.kind==="external"?(s.host||s.src):"inline script";
   return `<div class="at-jsrow${blk?" blk":""}"><div class="grow" style="min-width:0"><div class="row nowrap" style="gap:4px;flex-wrap:wrap">${badges}<b class="xs ell" title="${esc(s.src||s.label)}">${esc(s.label)}</b></div><span class="xs muted ell" style="display:block">${esc(sub)}</span></div>
    <label class="sw" title="${blk?"Enable this script":"Block this script"}"><input type="checkbox" data-jsi="${i}" ${blk?"":"checked"}><i></i></label></div>`}).join("");
  p.innerHTML=`<div class="at-jspop-h" data-jsdrag>${svg("admin",15)}<b class="small grow">Scripts &amp; popups</b>${popupBlocked?`<span class="pill warn">${popupBlocked} blocked</span>`:""}<button class="btn sm icon ghost" type="button" data-jsx aria-label="Close">${svg("x",14)}</button></div>
   <div class="at-jspop-b">
    <div class="row between nowrap" style="gap:8px;padding:4px 2px"><div class="grow"><b class="xs" style="display:block">Block popups &amp; modals</b><span class="xs muted">${allowPopups?"Popups allowed for this copy":"Blocks window.open() and forced _blank popups"}</span></div><label class="sw"><input type="checkbox" data-jspopup ${allowPopups?"":"checked"}><i></i></label></div>
    <div class="row" style="gap:4px;flex-wrap:wrap"><button class="btn sm" type="button" data-jsbulk="flagged">Block flagged</button><button class="btn sm" type="button" data-jsbulk="3p">Block 3rd-party</button><button class="btn sm ghost" type="button" data-jsbulk="none">Allow all</button></div>
    ${pageScripts.length?items:`<p class="xs muted" style="padding:8px 2px">No scripts detected on this page.</p>`}
   </div>
   <div class="at-jsf"><span class="xs muted grow">${jsDirty?"Reload to apply changes.":"Saved per website copy."}</span><button class="btn sm ${jsDirty?"pri":""}" type="button" data-jsrel>${svg("refresh",13)}Reload</button></div>`;
  const hdr=p.querySelector("[data-jsdrag]");
  hdr.onpointerdown=e=>{if(e.target.closest("button"))return;const r=p.getBoundingClientRect(),ox=e.clientX-r.left,oy=e.clientY-r.top;
   const mv=ev=>{const x=Math.max(8,Math.min(innerWidth-r.width-8,ev.clientX-ox)),y=Math.max(36,Math.min(innerHeight-80,ev.clientY-oy));
    panelPos={x,y};p.style.left=x+"px";p.style.top=y+"px";p.style.right="auto"};
   const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up)};
   addEventListener("pointermove",mv);addEventListener("pointerup",up)};
  p.querySelector("[data-jsx]").onclick=()=>{jsOpen=false;drawTools();drawJSPanel()};
  p.querySelector("[data-jsrel]").onclick=reloadFrame;
  p.querySelector("[data-jspopup]").onchange=e=>saveScripts({action:"popups",allowPopups:!e.target.checked}).catch(err=>toast(err.message));
  p.querySelectorAll("[data-jsi]").forEach(inp=>inp.onchange=e=>{const s=pageScripts[+e.target.dataset.jsi];if(!s)return;
   const wantBlock=!e.target.checked;
   if(!wantBlock&&s.host&&blockedScripts.has("host:"+s.host)){
    const next=[...blockedScripts].filter(x=>x!=="host:"+s.host&&x!==s.id);
    saveScripts({action:"set",blockedScripts:next}).catch(err=>toast(err.message));return}
   saveScripts({action:"toggle",scriptId:s.id,blocked:wantBlock}).catch(err=>toast(err.message))});
  p.querySelectorAll("[data-jsbulk]").forEach(b=>b.onclick=()=>{const mode=b.dataset.jsbulk;
   let next=new Set(blockedScripts);
   if(mode==="none"){pageScripts.forEach(s=>{next.delete(s.id);if(s.host)next.delete("host:"+s.host)})}
   else if(mode==="flagged"){pageScripts.filter(s=>(s.flags||[]).some(x=>x==="popup"||x==="click-hijack"||x==="obfuscated")).forEach(s=>next.add(s.id))}
   else if(mode==="3p"){pageScripts.filter(s=>(s.flags||[]).includes("3rd-party")).forEach(s=>next.add(s.host?"host:"+s.host:s.id))}
   saveScripts({action:"set",blockedScripts:[...next]}).catch(err=>toast(err.message))})};
 const manageHidden=async()=>{const list=(hidden[curPage]||[]).slice();
  if(!list.length){toast("No hidden elements on this page");return}
  await dialog({title:"Hidden elements on this page",cancel:"Close",
   extra:`<button class="btn danger" type="button" id="hcclear">Restore all</button>`,
   body:`<p class="small muted">These elements are hidden whenever you open this page.</p><div class="col" style="gap:6px;margin-top:8px">${list.map((s,i)=>`<div class="row between nowrap trow" style="gap:8px"><code class="xs ell grow" title="${esc(s)}">${esc(s)}</code><button class="btn sm ghost" type="button" data-unhide="${i}">Restore</button></div>`).join("")}</div>`,
   init:d=>{d.querySelectorAll("[data-unhide]").forEach(b=>b.onclick=async()=>{const sel=list[+b.dataset.unhide];
     const r=await api("/api/webcopies/hide","POST",{id,page:curPage,selector:sel,action:"remove"});
     hidden[curPage]=r.list||[];if(!hidden[curPage].length)delete hidden[curPage];
     post({at:"setHidden",list:hidden[curPage]||[]});b.closest(".row").remove();drawTools();
     if(!d.querySelector("[data-unhide]"))d.close()});
    const clr=d.querySelector("#hcclear");if(clr)clr.onclick=async()=>{
     await api("/api/webcopies/hide","POST",{id,page:curPage,action:"clear"});
     delete hidden[curPage];post({at:"setHidden",list:[]});drawTools();toast("Restored all elements on this page");d.close()}}})};
 window._atSiteMsg=async e=>{if(!f.isConnected||e.source!==f.contentWindow)return;const d=e.data;if(!d||typeof d!=="object")return;
  if(d.at==="ready"){const np=relFromPath(d.path);if(np){curPage=np;heard=true;if(trail[trail.length-1]!==np)trail.push(np)}if(Array.isArray(d.scripts))pageScripts=d.scripts;if(typeof d.videos==="number")videoCount=d.videos;popupBlocked=0;if(picking)post({at:"pick",on:true});if(html5Mode)post({at:"videoPlayer",mode:"html5"});drawTools();if(jsOpen)drawJSPanel()}
  else if(d.at==="scripts"){if(Array.isArray(d.list))pageScripts=d.list;if(jsOpen)drawJSPanel();drawTools()}
  else if(d.at==="videoState"){if(typeof d.count==="number")videoCount=d.count;drawTools()}
  else if(d.at==="popupBlocked"){popupBlocked++;drawTools();if(jsOpen)drawJSPanel();if(stat)stat.textContent=`Blocked ${popupBlocked} popup attempt${popupBlocked===1?"":"s"} on this page.`}
  else if(d.at==="pickEnd"){setPick(false)}
  // 1.0.3: right-click in the copy: the Windows app's Copy image link takes the original address
  else if(d.at==="ctx"){if(WV)WV.postMessage("win:ctxsrc:"+(/^https?:\/\//i.test(d.src||"")?String(d.src).slice(0,4000):""))}
  else if(d.at==="page"&&wantPage){wantPage=false;const u=String(d.url||"");if(/^https?:\/\//i.test(u))copyText(u);else toast("This copy does not know its original address")}
  else if(d.at==="picked"&&d.selector&&canEdit){const pg=relFromPath(d.path)||curPage;
   try{const r=await api("/api/webcopies/hide","POST",{id,page:pg,selector:d.selector,action:"add"});
    hidden[r.page||pg]=r.list||[];drawTools();toast("Hidden "+(d.label||"element")+" (saved for future visits)")}
   catch(err){toast(err.message,5000)}}};
 window._atSiteKey=e=>{if(!f.isConnected){webCopyCleanup();return}
  if(!html5Mode||picking||e.target&&e.target.closest("input,textarea,select,[contenteditable]")||$("#dlg").open)return;
  if(e.key==="ArrowLeft"||e.key==="ArrowRight"||e.key==="ArrowUp"||e.key==="ArrowDown"||e.key===" "){
   e.preventDefault();post({at:"videoKey",key:e.key})}};
 addEventListener("message",window._atSiteMsg);
 addEventListener("keydown",window._atSiteKey);
 drawTools();
}
VIEWS.site=async V=>{const id=POP?POP.arg:S.sub;V.innerHTML='<p class="empty">Opening the saved copy…</p>';document.body.classList.add("mediapop");
 let t;try{t=await api("/api/webcopies/open","POST",{id})}catch(e){V.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 if(POP){POP.title=t.title;const pb=$("#popbar");if(pb!==NOWHERE){pb.dataset.t="";popShell()}}
 V.innerHTML=`<div class="mpop"><div class="mpbody" style="background:#fff"><iframe src="${esc(safeUrl(t.url))}" title="${esc(t.title)}" sandbox="${webCopySandbox(!!t.allowPopups)}" allowfullscreen></iframe></div>
  <div class="mpbar"><button class="btn sm ghost" data-sv="back" aria-label="Back">${svg("back",16)}</button><button class="btn sm ghost" data-sv="home" aria-label="First page" title="First page">${svg("home",16)}</button><span class="ell small grow muted" data-svstat>Saved copy · works without the internet. <b style="color:var(--crit)">✕</b> marks links to pages that are not in the copy.</span></div></div>`;
 const f=V.querySelector("iframe"),stat=V.querySelector("[data-svstat]");
 webCopyMountViewer({id,t,frame:f,stat,toolsSlot:()=>$("#pbtools"),btnCls:""});
 V.onclick=e=>{const b=e.target.closest("[data-sv]");if(!b)return;if(b.dataset.sv==="home")f.src=safeUrl(t.url);else if(f._atBack)f._atBack()}};

// ---------- 0.9.3: the Monitor's controls in the title bar ----------
// In a Monitor pop-out everything that is not a tile moves into the title bar as small icon
// buttons (System info, Check metrics, Edit, Options, the edit-mode buttons, the PawnIO warning),
// so the window holds only tiles.
const HOIST_IC={monAdd:"plus",monLayout:"tiles",monReset:"restart",monEdit:"edit",metricsCheck:"search",sysInfo:"info",monOpts:"more",pawnInfo:"warn"};
function popHoist(V){const slot=$("#pbtools");if(slot===NOWHERE)return;
 if(POP&&POP.kind==="tile"){document.body.classList.add("popmon");const tid=MG.single;slot.innerHTML=tid?`<button data-act="monTile" data-arg="${esc(tid)}" title="Tile options" aria-label="Tile options">${svg("more",16)}</button>`:"";return}
 if(!POP||POP.kind!=="monitor"){slot.innerHTML="";return}
 document.body.classList.add("popmon");
 const ph=V.querySelector(":scope>.ph"),pw=V.querySelector(":scope>#pawnb");
 // the PawnIO warning comes and goes: it goes first, so the other buttons stay where they are
 const bs=[...V.querySelectorAll(":scope>#pawnb [data-act]"),...V.querySelectorAll(":scope>.ph .row [data-act]")];
 slot.innerHTML=(MG.edit?`<span class="pbsub">Editing</span>`:"")+bs.map(b=>{const a=b.dataset.act,ic=a==="monEdit"&&MG.edit?"check":HOIST_IC[a]||"more",l=b.textContent.trim(),t=b.getAttribute("title")||l;
  return `<button data-act="${esc(a)}"${b.dataset.arg!=null?` data-arg="${esc(b.dataset.arg)}"`:""} title="${esc(t)}" aria-label="${esc(l||t)}"${a==="pawnInfo"?' class="pbwarn"':""}>${svg(ic,16)}</button>`}).join("");
 if(ph)ph.remove();if(pw)pw.remove()}

// ---------- 0.9.3: drag the window from any empty space ----------
// Empty space: not a control, link, text, picture, video or a tile being arranged. The pointer
// there is a grabbing hand; pressing and moving it moves the window (a plain click still clicks).
// The Windows app moves the window itself ("win:grab" until "win:grabend"); a browser popup
// moves with moveBy. The Linux app keeps the desktop's own title bar for that.
const POPNODRAG="button,a,input,select,textarea,label,summary,option,video,audio,canvas,iframe,img,pre,code,[contenteditable],[contenteditable] *,[draggable=true],[data-act],[tabindex],[role=slider],[role=button],.rz,.mgrid.editing .tile,dialog,.rtcdrop,.ctxmenu,[data-nodrag]";
function popEmpty(t){if(!POP||!t||t.nodeType!==1||t.closest(POPNODRAG)||t.closest("#popbar")||!t.closest("#app"))return false;
 for(const c of t.childNodes)if(c.nodeType===3&&c.textContent.trim())return false;
 return true}
const popCanDrag=()=>!!POP&&(popPixel()||!WV)&&!document.fullscreenElement;
const PD={};
// a borderless window (0.9.3, Windows app) resizes from its outermost pixels: the page asks the
// window to start the resize (a WM_NCHITTEST code) and shows the resize arrows there
const EDGECUR={10:"ew-resize",11:"ew-resize",12:"ns-resize",15:"ns-resize",13:"nwse-resize",17:"nwse-resize",14:"nesw-resize",16:"nesw-resize"};
function popEdge(e){if(!WV||!PW.sent||PW.sent.frame!==0||PW.max||document.fullscreenElement)return 0;const k=6,c=k*3,x=e.clientX,y=e.clientY,w=innerWidth,h=innerHeight;
 const l=x<k,r=x>=w-k,t=y<k,b=y>=h-k,lc=x<c,rc=x>=w-c,tc=y<c,bc=y>=h-c;
 // each corner is also a square, so it can be caught without hitting the thin strip
 const q=12,ql=x<q,qr=x>=w-q,qt=y<q,qb=y>=h-q;
 return (ql&&qt)||(t&&lc)||(l&&tc)?13:(qr&&qt)||(t&&rc)||(r&&tc)?14:(ql&&qb)||(b&&lc)||(l&&bc)?16:(qr&&qb)||(b&&rc)||(r&&bc)?17:l?10:r?11:t?12:b?15:0}
document.addEventListener("pointermove",e=>{if(PD.on)return;const ed=popEdge(e),r=document.documentElement;if(ed){r.dataset.pedge=EDGECUR[ed];r.style.setProperty("--pedge",EDGECUR[ed])}else if(r.dataset.pedge){delete r.dataset.pedge}},true);
document.addEventListener("pointerdown",e=>{if(e.button!==0)return;const ed=popEdge(e);if(!ed)return;e.preventDefault();e.stopPropagation();WV.postMessage("win:size:"+ed)},true);
document.addEventListener("pointermove",e=>{if(!popCanDrag())return;const r=document.documentElement;
 if(PD.on){if(!PD.moving&&Math.hypot(e.screenX-PD.x,e.screenY-PD.y)>4){PD.moving=true;r.dataset.pgrab="2";if(WV)WV.postMessage("win:grab")}
  if(PD.moving&&!WV){try{window.moveBy(e.screenX-PD.lx,e.screenY-PD.ly)}catch(_){}}PD.lx=e.screenX;PD.ly=e.screenY;return}
 if(popEdge(e)){PD.last=null;delete r.dataset.pgrab;return}
 if(e.target!==PD.last){PD.last=e.target;if(popEmpty(e.target))r.dataset.pgrab="1";else delete r.dataset.pgrab}},true);
document.addEventListener("pointerdown",e=>{if(!popCanDrag()||e.button!==0||popEdge(e)||e.pointerType==="touch"||!popEmpty(e.target))return;
 Object.assign(PD,{on:true,moving:false,x:e.screenX,y:e.screenY,lx:e.screenX,ly:e.screenY});
 try{e.target.setPointerCapture(e.pointerId)}catch(_){}e.preventDefault()},true);
const popDragEnd=()=>{if(!PD.on)return;PD.on=false;if(PD.moving){PD.ate=true;setTimeout(()=>{PD.ate=false},0);if(WV)WV.postMessage("win:grabend")}PD.moving=false;PD.last=null;delete document.documentElement.dataset.pgrab};
document.addEventListener("pointerup",popDragEnd,true);document.addEventListener("pointercancel",popDragEnd,true);
// a press that became a window move is not also a click
document.addEventListener("click",e=>{if(PD.ate){PD.ate=false;e.stopPropagation();e.preventDefault()}},true);
