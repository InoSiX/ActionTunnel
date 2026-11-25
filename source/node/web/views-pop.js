"use strict";
// Pop-out windows (0.6.8). A part of Action Tunnel (for now a device's Monitor) in a
// window of its own. The Windows app opens a real window: it moves by its title bar,
// resizes from its edges, can stay on top and be see-through. A browser opens a popup.
// The gear sets this window's own theme, transparency and "on top"; the window remembers
// them (and the Windows app its place on the screen).

ACT.popOut=a=>{if(!a)return;$("#dlg").open&&$("#dlg").close();
 if(WV){WV.postMessage("win:pop:"+a);return}
 const base=location.href.split("#")[0];
 const w=window.open(base+"#/pop/"+a,"atpop_"+a.replace(/\W/g,"_"),"popup,width=760,height=640");
 if(!w)toast("The browser blocked the window. Allow popups for this address and try again.",6000)};

const POPKINDS={monitor:["Monitor","monitor"],addon:["Addon","connectors"],screen:["Screen","pc"]};
function popTitle(){if(!POP)return"";const k=POPKINDS[POP.kind]||[cap(POP.kind),"window"];
 if(POP.kind==="addon"){const c=((S.conns2||{}).connectors||[]).find(x=>x.id===POP.arg);return c?c.name:"Addon"}
 if(POP.kind==="screen"){const [nid,mon]=POP.arg.split("/"),n=nodeById(nid);return "Screen "+((+mon||0)+1)+(n?" · "+n.name:"")}
 const n=nodeById(POP.arg);return k[0]+(n?" · "+n.name:"")}

// Transparency (0.6.9): two sliders in the title bar. "Background" makes the window's
// background and title bar see-through while text and controls stay solid; "Content"
// fades the whole window. With the mouse over the window it is solid again, so it can be
// read and used; it goes back when the mouse leaves. Windows app only.
IC.tiles='<rect x="3" y="3" width="8" height="8" rx="2"/><rect x="13" y="3" width="8" height="8" rx="2"/><rect x="3" y="13" width="8" height="8" rx="2"/><rect x="13" y="13" width="8" height="8" rx="2"/>';
const PW={hover:false,preview:0};
// 0.7.0: the background and title bar can go fully clear (100) while tiles are shown, and the
// tiles' own background has a slider of its own, so tiles can float on the desktop. With no
// tile on show the window stays at least a little visible, so it cannot be lost.
const popHasTiles=()=>!!document.querySelector("#view .tile");
const popBgT=()=>POP?Math.max(0,Math.min(popHasTiles()?100:90,+POP.cfg.bgT||0)):0;
const popTileT=()=>POP?Math.max(0,Math.min(100,POP.cfg.tileT!=null?+POP.cfg.tileT:popBgT())):0;
const popFgT=()=>POP?Math.max(0,Math.min(75,POP.cfg.fgT!=null?+POP.cfg.fgT:Math.round(100-(POP.cfg.opacity||1)*100))):0;
function popShell(){const b=$("#popbar");if(b===NOWHERE)return;document.body.classList.add("popwin");
 const t=popTitle();document.title=t+" · Action Tunnel";
 if(b.dataset.t===t)return;b.dataset.t=t;const K=POPKINDS[POP.kind]||["","window"];
 b.innerHTML=`<span style="color:var(--accent);display:flex">${svg(K[1],16)}</span><b>${esc(t)}</b>
  ${WV?`<label class="pslide" title="Window background and title bar transparency">${svg("window",14)}<input type="range" data-pws="bgT" min="0" max="100" step="5" value="${popBgT()}" aria-label="Window and title bar transparency"></label>
  <label class="pslide" title="Tile background transparency (text stays solid)">${svg("tiles",14)}<input type="range" data-pws="tileT" min="0" max="100" step="5" value="${popTileT()}" aria-label="Tile background transparency"></label>
  <label class="pslide" title="Transparency of everything in the window">${svg("eye",14)}<input type="range" data-pws="fgT" min="0" max="75" step="5" value="${popFgT()}" aria-label="Content transparency"></label>
  <button data-pw="top" aria-pressed="${!!POP.cfg.top}" title="Keep on top of other windows" aria-label="Keep on top">${svg("pin",16)}</button>`:""}
  <button data-pw="gear" title="This window's theme" aria-label="Window theme">${svg("settings",16)}</button>
  ${WV?`<button data-pw="min" title="Minimise" aria-label="Minimise"><svg width="12" height="12" viewBox="0 0 12 12"><path d="M1 6h10" stroke="currentColor"/></svg></button>`:""}
  <button data-pw="close" class="x" title="Close" aria-label="Close"><svg width="12" height="12" viewBox="0 0 12 12"><path d="M1.5 1.5l9 9M10.5 1.5l-9 9" stroke="currentColor"/></svg></button>`;
 if(!b.dataset.wired){b.dataset.wired="1";
  b.addEventListener("click",e=>{const x=e.target.closest("[data-pw]");if(!x)return;const k=x.dataset.pw;
   if(k==="close"){if(WV)WV.postMessage("win:close");else window.close()}
   else if(k==="min")WV&&WV.postMessage("win:min");
   else if(k==="top"){POP.cfg.top=!POP.cfg.top;popSave();x.setAttribute("aria-pressed",POP.cfg.top)}
   else if(k==="gear")popSettings()});
  // the sliders show their effect while they move, even with the mouse over the window
  b.addEventListener("input",e=>{const x=e.target.closest("[data-pws]");if(!x)return;POP.cfg[x.dataset.pws]=+x.value;delete POP.cfg.opacity;PW.preview=Date.now();popApply();clearTimeout(PW.pt);PW.pt=setTimeout(()=>{popSave()},1600)});
  b.addEventListener("dblclick",e=>{if(!e.target.closest("button,input")&&WV)WV.postMessage("win:max")});
  const de=document.documentElement;de.addEventListener("mouseenter",()=>{PW.hover=true;popApply()});de.addEventListener("mouseleave",()=>{PW.hover=false;popApply()});
  popApply()}}

function popSave(){try{localStorage.setItem("at_pop_"+POP.key,JSON.stringify(POP.cfg))}catch(e){}popApply()}
// the page's own background colours with the chosen transparency
function popGlass(){if(!POP)return;const solid=PW.hover&&Date.now()-PW.preview>1500,a=solid?1:1-popBgT()/100,ta=solid?1:1-popTileT()/100,r=document.documentElement;
 if(a>=1&&ta>=1){if(r.dataset.glass){delete r.dataset.glass;r.style.removeProperty("--popbar");applyTheme()}return}
 const p=PAL.find(x=>x[0]===theme.pal)||PAL[0],v=vars(p,isDark());r.dataset.glass="1";const mix=(c,x)=>`color-mix(in srgb, ${c} ${Math.round(x*100)}%, transparent)`;
 r.style.setProperty("--bg",mix(v.bg,a));r.style.setProperty("--popbar",mix(v.surface,a));
 ["surface","raised"].forEach(k=>r.style.setProperty("--"+k,mix(v[k],ta)));
 // fully clear tiles lose their outline as well: only the text floats
 if(v.line)r.style.setProperty("--line",mix(v.line,Math.min(1,ta*1.5)))}
function popApply(){if(!WV)return;const solid=PW.hover&&Date.now()-PW.preview>1500;
 if(popBgT()>0||popTileT()>0)WV.postMessage("win:glass:1");
 WV.postMessage("win:opacity:"+(solid?1:1-popFgT()/100));WV.postMessage("win:top:"+(POP.cfg.top?1:0));popGlass();
 // after a slider preview, become solid again if the mouse is still over the window
 if(PW.hover&&!solid){clearTimeout(PW.st);PW.st=setTimeout(popApply,1600)}}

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
  if(h&&!h.online){el.innerHTML=`<div class="banner warn"><span class="grow">${esc(h.name)} runs ${esc(c.name)} and is asleep.</span>${can("power.wake",h.id)?`<button class="btn pri sm" data-act="wake" data-arg="${h.id}">${svg("bolt",16)}Wake ${esc(h.name)}</button>`:""}</div>`;return}
  try{const v=await api("/api/connector?id="+c.id,undefined,undefined,c.host);addonBody(el,c,v)}catch(e){el.innerHTML=`<p class="warn">${esc(e.message)}</p>`}};
 every(5000,draw)};
// what an addon shows in a window: its own screen (qBittorrent, OctoPrint), or the generic one
function addonBody(el,c,v){
 if(c.type==="qbittorrent"&&v.status==="connected"&&v.raw){qbitView(el,c,v);if(QB.sel[c.id])qbDetail(el,c);return}
 if(c.type==="octoprint"&&v.status==="connected"&&v.raw){octoView(el,c,v);return}
 drawConn(c,v,el);const cb=el.querySelector(".row[style*=border-top]");if(cb)cb.remove()}
