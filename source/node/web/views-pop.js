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

function popTitle(){if(!POP)return"";const n=nodeById(POP.arg);
 return ({monitor:"Monitor"}[POP.kind]||cap(POP.kind))+(n?" · "+n.name:"")}

function popShell(){const b=$("#popbar");if(b===NOWHERE)return;document.body.classList.add("popwin");
 const t=popTitle();document.title=t+" · Action Tunnel";
 if(b.dataset.t===t)return;b.dataset.t=t;
 b.innerHTML=`<span style="color:var(--accent);display:flex">${svg(POP.kind==="monitor"?"monitor":"connectors",16)}</span><b>${esc(t)}</b>
  ${WV?`<button data-pw="top" aria-pressed="${!!POP.cfg.top}" title="Keep on top of other windows" aria-label="Keep on top">${svg("pin",16)}</button>`:""}
  <button data-pw="gear" title="This window's theme${WV?" and transparency":""}" aria-label="Window settings">${svg("settings",16)}</button>
  ${WV?`<button data-pw="min" title="Minimise" aria-label="Minimise"><svg width="12" height="12" viewBox="0 0 12 12"><path d="M1 6h10" stroke="currentColor"/></svg></button>`:""}
  <button data-pw="close" class="x" title="Close" aria-label="Close"><svg width="12" height="12" viewBox="0 0 12 12"><path d="M1.5 1.5l9 9M10.5 1.5l-9 9" stroke="currentColor"/></svg></button>`;
 if(!b.dataset.wired){b.dataset.wired="1";
  b.addEventListener("click",e=>{const x=e.target.closest("[data-pw]");if(!x)return;const k=x.dataset.pw;
   if(k==="close"){if(WV)WV.postMessage("win:close");else window.close()}
   else if(k==="min")WV&&WV.postMessage("win:min");
   else if(k==="top"){POP.cfg.top=!POP.cfg.top;popSave();x.setAttribute("aria-pressed",POP.cfg.top)}
   else if(k==="gear")popSettings()});
  b.addEventListener("dblclick",e=>{if(!e.target.closest("button")&&WV)WV.postMessage("win:max")});
  popApply()}}

function popSave(){try{localStorage.setItem("at_pop_"+POP.key,JSON.stringify(POP.cfg))}catch(e){}popApply()}
function popApply(){if(!WV)return;WV.postMessage("win:opacity:"+(POP.cfg.opacity||1));WV.postMessage("win:top:"+(POP.cfg.top?1:0))}

async function popSettings(){const c=POP.cfg,cur=c.pal||theme.pal;
 const r=await dialog({title:"This window",ok:"Save",
  body:`<p class="xs muted">Only this ${esc(popTitle())} window. The rest of Action Tunnel keeps its own theme.</p>
   <div class="swatches" id="popsw">${["(same as Action Tunnel)"].concat(PAL.map(p=>p[0])).map(n=>{const p=PAL.find(x=>x[0]===n);const on=n==="(same as Action Tunnel)"?!c.pal:c.pal===n;
    return `<button type="button" class="swatch" data-psw="${esc(p?n:"")}" aria-pressed="${on}" style="${on?"outline:2px solid var(--accent);outline-offset:2px;":""}${p?`background:hsl(${p[1]} ${p[2]}% 10%);color:#eee`:""}"><span>${p?`<i style="background:${p[3]}"></i><i style="background:${p[5]}"></i>`:""}</span>${esc(n)}</button>`}).join("")}</div>
   <label class="f">Light or dark<select name="mode">${[["system","Like Windows"],["dark","Dark"],["light","Light"]].map(([v,l])=>`<option value="${v}" ${(c.mode||"system")===v?"selected":""}>${l}</option>`).join("")}</select></label>
   ${WV?`<label class="f">Transparency <span id="popop" class="num">${Math.round(100-(c.opacity||1)*100)}%</span><input type="range" name="opacity" min="0" max="75" step="5" value="${Math.round(100-(c.opacity||1)*100)}" style="accent-color:var(--accent)"></label>
   <label class="chk"><input type="checkbox" name="top" ${c.top?"checked":""}><span>Keep on top of other windows</span></label>`:`<p class="xs muted">Transparency and "keep on top" are in the Windows app's pop-out windows.</p>`}`,
  init:d=>{let pick=c.pal||"";d.querySelector("#popsw").onclick=e=>{const x=e.target.closest("[data-psw]");if(!x)return;pick=x.dataset.psw;d.querySelectorAll("[data-psw]").forEach(y=>{const on=y===x;y.setAttribute("aria-pressed",on);y.style.outline=on?"2px solid var(--accent)":"";y.style.outlineOffset="2px"});d.dataset.pick=pick};d.dataset.pick=pick;
   const rg=d.querySelector("input[name=opacity]");if(rg)rg.oninput=()=>{d.querySelector("#popop").textContent=rg.value+"%";WV&&WV.postMessage("win:opacity:"+(1-rg.value/100))}},
  onOk:(v,d)=>({pal:d.dataset.pick,mode:v.mode,opacity:v.opacity!=null?1-v.opacity/100:1,top:!!v.top})});
 if(!r){popApply();return}
 Object.assign(POP.cfg,r);if(!r.pal)delete POP.cfg.pal;popSave();
 if(POP.cfg.pal)theme={mode:POP.cfg.mode||"system",pal:POP.cfg.pal,sync:false};
 else{try{const t=JSON.parse(localStorage.getItem("at_theme"));theme=Object.assign({mode:"system",pal:"Glacier"},t||{},S.me&&S.me.theme&&S.me.theme.sync!==false?S.me.theme:{});theme.mode=POP.cfg.mode||theme.mode}catch(e){}}
 applyTheme();const tb=$('#popbar [data-pw=top]');if(tb!==NOWHERE)tb.setAttribute("aria-pressed",!!POP.cfg.top)}
