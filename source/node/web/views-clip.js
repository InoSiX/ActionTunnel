"use strict";
// Universal clipboard (0.7.4). The account's last 100 items, kept on the Cluster Master and
// shared by every device: text, links and one-time codes (codes vanish after 60 seconds).
// Sending is a deliberate act here (browsers cannot read the clipboard in the background):
// type or paste into the box, or press "Send my clipboard". Windows PCs can share their
// clipboard by themselves (Settings › General › Universal clipboard).
// The history opens as a window over any page (the clipboard button in the title bar), can
// be popped out into a window of its own, or shrunk to the dock.

IC.clipboard='<rect x="6" y="4" width="12" height="17" rx="2"/><path d="M9 4V3h6v1M9 9h6M9 13h6M9 17h4"/>';
const CLIP={items:[],seq:-1,loop:0,auto:false};try{CLIP.auto=localStorage.getItem("at_clipauto")==="1"}catch(e){}
const clipHost=()=>roleId("clipboard")||S.me.node;

// one long poll per page: the history, then each change as it happens
async function clipPoll(){const my=++CLIP.loop;
 while(my===CLIP.loop&&document.querySelector(".clipview")){
  try{const r=await api("/api/clip?since="+CLIP.seq+(CLIP.seq>=0?"&wait=1":""),"GET",undefined,clipHost());if(my!==CLIP.loop)return;
   const fresh=CLIP.seq>=0?r.items.filter(i=>!CLIP.items.some(x=>x.id===i.id)):[];
   if(CLIP.seq<0)CLIP.items=r.items;else{const ids=new Set(r.items.map(i=>i.id));CLIP.items=CLIP.items.filter(i=>!ids.has(i.id)).concat(r.items)}
   CLIP.seq=r.seq;clipDraw();
   // "copy what arrives": the browser allows it only while this page has the focus
   const last=fresh.filter(i=>i.fromId!==S.me.node&&i.from!==clipFrom()).pop();
   if(last&&CLIP.auto&&document.hasFocus())navigator.clipboard.writeText(last.text).then(()=>toast("Copied from "+last.from),()=>{});
  }catch(e){await new Promise(z=>setTimeout(z,5000))}}}
const clipFrom=()=>(WV?"Windows app":IS_ANDROID_APP()?"Phone":"Browser")+" · "+(nodeName(S.me.node)||"");
function IS_ANDROID_APP(){return /ActionTunnelApp|; wv\)/.test(navigator.userAgent)}

function clipView(el){el.innerHTML=`<div class="clipview col" style="gap:10px">
  <div class="col" style="gap:6px"><textarea id="clipin" rows="2" placeholder="Type or paste here, then Send (Ctrl+Enter)" aria-label="Text to send" style="resize:vertical;min-height:44px"></textarea>
  <div class="row" style="gap:6px"><button class="btn sm pri" data-act="clipSend">${svg("up",14)}Send</button><button class="btn sm" data-act="clipSendCb" title="Reads this device's clipboard and sends it">${svg("clipboard",14)}Send my clipboard</button><span class="grow"></span>
  <label class="chk xs" title="When something arrives from another device and this page has the focus, copy it here"><input type="checkbox" data-change="clipAuto" ${CLIP.auto?"checked":""}><span>Copy what arrives</span></label><button class="btn sm ghost" data-act="clipClear" title="Remove everything that is not pinned">Clear</button></div></div>
  <div class="cliplist" id="cliplist"><p class="empty">Loading…</p></div><p class="xs muted" id="clipcount"></p></div>`;
 const t=el.querySelector("#clipin");t.addEventListener("keydown",e=>{if(e.key==="Enter"&&(e.ctrlKey||e.metaKey)){e.preventDefault();ACT.clipSend()}});
 CLIP.seq=-1;clipDraw();clipPoll()}
function clipDraw(){const L=$("#cliplist");if(L===NOWHERE)return;const now=Date.now()/1000;
 const l=CLIP.items.filter(i=>!i.exp||i.exp>now).slice().sort((a,b)=>(b.pin-a.pin)||(b.seq-a.seq));
 L.innerHTML=l.length?l.map(i=>`<div class="clipit ${i.pin?"pin":""}" data-cid="${esc(i.id)}"><span class="acc" style="margin-top:2px">${svg(i.kind==="link"?"link":i.kind==="code"?"lock":"file",16)}</span>
  <div class="grow" style="min-width:0">${i.kind==="code"?`<div class="code">${esc(i.text.trim())}</div><span class="xs warn">Disappears in ${Math.max(0,Math.round(i.exp-now))} s</span>`:i.kind==="link"?`<a class="ctext" href="${esc(i.text.trim())}" target="_blank" rel="noopener noreferrer">${esc(i.text)}</a>`:`<div class="ctext">${esc(i.text)}</div>`}
  <span class="xs muted">${esc(i.from||"")} · ${ago(i.t)}${i.text.length>300?` · <a href="#" data-act="clipMore" data-arg="${esc(i.id)}">more</a>`:""}</span></div>
  <span class="row nowrap" style="gap:2px"><button class="btn sm icon ghost" data-act="clipCopy" data-arg="${esc(i.id)}" title="Copy" aria-label="Copy">${svg("copy",15)}</button><button class="btn sm icon ghost" data-act="clipPin" data-arg="${esc(i.id)}" title="${i.pin?"Unpin":"Pin: kept when the history is full or cleared"}" aria-label="${i.pin?"Unpin":"Pin"}" aria-pressed="${!!i.pin}" style="${i.pin?"color:var(--accent)":""}">${svg("pin",15)}</button><button class="btn sm icon ghost" data-act="clipDel" data-arg="${esc(i.id)}" title="Remove" aria-label="Remove">${svg("x",15)}</button></span></div>`).join("")
  :'<p class="empty">Nothing yet. Send something from here, the phone app (Share › Action Tunnel) or a Windows PC (Ctrl+Alt+C).</p>';
 const c=$("#clipcount");if(c!==NOWHERE)c.textContent=l.length?`${l.length} of 100 · kept on ${nodeName(clipHost())}, the Cluster Master`:"";
 // codes count down
 clearTimeout(CLIP.tick);if(l.some(i=>i.exp))CLIP.tick=setTimeout(clipDraw,1000)}
const clipItem=a=>CLIP.items.find(i=>i.id===a);
ACT.clipSend=async()=>{const t=$("#clipin");const v=t.value;if(!v.trim()){t.focus();return}
 await api("/api/clip","POST",{text:v,from:clipFrom(),fromId:S.me.node},clipHost());t.value="";toast("Sent to your devices")};
ACT.clipSendCb=async()=>{let v="";try{v=await navigator.clipboard.readText()}catch(e){toast("This browser does not let the page read the clipboard. Paste into the box with Ctrl+V instead.",6000);$("#clipin").focus();return}
 if(!v.trim()){toast("The clipboard holds no text");return}await api("/api/clip","POST",{text:v,from:clipFrom(),fromId:S.me.node},clipHost());toast("Clipboard sent to your devices")};
ACT.clipCopy=a=>{const i=clipItem(a);if(i)copyText(i.kind==="code"?i.text.trim():i.text)};
ACT.clipPin=async a=>{const i=clipItem(a);if(!i)return;i.pin=!i.pin;clipDraw();await api("/api/clip/pin","POST",{id:a,pin:i.pin},clipHost())};
ACT.clipDel=async a=>{CLIP.items=CLIP.items.filter(i=>i.id!==a);clipDraw();await api("/api/clip?id="+encodeURIComponent(a),"DELETE",undefined,clipHost())};
ACT.clipClear=async()=>{if(!await confirmDo("Remove every item that is not pinned, on all your devices?","Clear",true))return;await api("/api/clip?all=1","DELETE",undefined,clipHost());CLIP.items=CLIP.items.filter(i=>i.pin);clipDraw()};
ACT.clipMore=(a,b)=>{const r=b.closest(".clipit");if(r)r.classList.toggle("open")};
ACT.clipAuto=(v,t)=>{CLIP.auto=t.checked;try{localStorage.setItem("at_clipauto",CLIP.auto?"1":"0")}catch(e){}};

// the page, and the pop-out window ("#/pop/clip")
VIEWS.clip=V=>{if(!POP)V.innerHTML=head("Universal clipboard","Your last 100 items, on every device you sign in to.",`<button class="btn" data-act="popOut" data-arg="clip">${svg("popout",16)}Pop out</button>`)+'<section class="card" id="clipc"></section>';else V.innerHTML='<div id="clipc" style="padding:4px"></div>';
 const pb=$("#popbar");if(POP&&pb!==NOWHERE){pb.dataset.t="";popShell()}clipView($("#clipc"))};

// the window over any page: the same title bar as addon windows (pop out, minimise, maximise, close)
ACT.clipOpen=()=>{let w=document.getElementById("clipwin");if(w){w.remove();CLIP.loop++;return}
 let st={};try{st=JSON.parse(localStorage.getItem("at_clipwin")||"{}")}catch(e){}
 w=document.createElement("div");w.id="clipwin";w.className="awin"+(st.max?" awmax":"");w.setAttribute("role","dialog");w.setAttribute("aria-label","Universal clipboard");
 Object.assign(w.style,{left:(st.x!=null?st.x:Math.max(16,innerWidth-470))+"px",top:(st.y!=null?st.y:70)+"px",width:(st.w||440)+"px",height:(st.h||Math.min(620,innerHeight-100))+"px"});
 w.innerHTML=`<header class="awh"><span class="awt"><span class="acc" style="display:flex">${svg("clipboard",18)}</span><b class="ell">Universal clipboard</b></span><span class="awctl">${awBtns(true)}</span></header><div class="awb"></div>`;
 document.body.appendChild(w);const save=()=>{try{const m=w.classList.contains("awmax"),o=m?Object.assign(st,{max:true}):{x:w.offsetLeft,y:w.offsetTop,w:w.offsetWidth,h:w.offsetHeight,max:false};localStorage.setItem("at_clipwin",JSON.stringify(o))}catch(e){}};
 const hd=w.querySelector(".awh");hd.addEventListener("pointerdown",e=>{if(e.target.closest("button")||e.button>0)return;e.preventDefault();if(w.classList.contains("awmax")){w.classList.remove("awmax");w.style.top="0px"}
  const x0=e.clientX-w.offsetLeft,y0=e.clientY-w.offsetTop;try{hd.setPointerCapture(e.pointerId)}catch(_){}
  const mv=ev=>{w.style.left=Math.min(innerWidth-80,Math.max(-w.offsetWidth+120,ev.clientX-x0))+"px";w.style.top=Math.min(innerHeight-40,Math.max(0,ev.clientY-y0))+"px"};
  const up=()=>{removeEventListener("pointermove",mv);removeEventListener("pointerup",up);save()};addEventListener("pointermove",mv);addEventListener("pointerup",up)});
 hd.addEventListener("dblclick",e=>{if(!e.target.closest("button")){w.classList.toggle("awmax");save()}});
 new ResizeObserver(()=>{clearTimeout(w._rs);w._rs=setTimeout(save,400)}).observe(w);
 const close=()=>{w.remove();CLIP.loop++};
 w.querySelector("[data-aw=close]").onclick=close;w.querySelector("[data-aw=max]").onclick=()=>{w.classList.toggle("awmax");save()};
 w.querySelector("[data-aw=pop]").onclick=()=>{close();ACT.popOut("clip")};
 w.querySelector("[data-aw=min]").onclick=()=>{close();clipDock()};
 clipView(w.querySelector(".awb"))};
// minimised: a small dock with the newest item and a Copy button
function clipDock(){let dk=document.getElementById("adocks");if(!dk){dk=document.createElement("div");dk.id="adocks";document.body.appendChild(dk)}
 const w=document.createElement("div");w.className="adock";w.id="clipdock";
 w.innerHTML=`<header class="awh"><span class="awt"><span class="acc" style="display:flex">${svg("clipboard",16)}</span><b class="ell">Clipboard</b></span><span class="awctl">${awBtns(false)}</span></header><div class="awb"><div class="clipview"><div class="cliplist" id="cliplist"></div></div></div>`;
 dk.appendChild(w);const end=()=>{w.remove();CLIP.loop++};
 w.querySelector("[data-aw=close]").onclick=end;w.querySelector("[data-aw=expand]").onclick=()=>{end();ACT.clipOpen()};w.querySelector("[data-aw=pop]").onclick=()=>{end();ACT.popOut("clip")};
 CLIP.seq=-1;clipPoll();
 // the dock shows only the newest three
 const st=document.createElement("style");st.textContent="#clipdock .clipit:nth-child(n+4){display:none}#clipdock .clipit .ctext{max-height:2.6em}";w.appendChild(st)}
