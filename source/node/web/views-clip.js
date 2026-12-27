"use strict";
// Universal clipboard (0.7.4). The account's last 100 items, kept on the Cluster Master and
// shared by every device: text, links and one-time codes (codes vanish after 60 seconds).
// Sending is a deliberate act here (browsers cannot read the clipboard in the background):
// type or paste into the box, or press "Send my clipboard". Windows PCs can share their
// clipboard by themselves (Settings › General › Universal clipboard).
// The history opens as a window over any page (the clipboard button in the title bar), can
// be popped out into a window of its own, or shrunk to the dock.

IC.clipboard='<rect x="6" y="4" width="12" height="17" rx="2"/><path d="M9 4V3h6v1M9 9h6M9 13h6M9 17h4"/>';
const CLIP={items:[],seq:-1,loop:0,auto:false,dev:""};CLIP.auto=true;try{CLIP.auto=localStorage.getItem("at_clipauto")!=="0"}catch(e){} // 0.9.9: "Copy what arrives" is on by default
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
   const w=clipScreen();if(last&&CLIP.auto&&w){if(w.atClip(last.text))clipSaid("From "+last.from+": on the remote PC's clipboard")}
   else if(last&&CLIP.auto&&(WV||document.hasFocus()))clipWrite(last.text).then(()=>toast("Copied from "+last.from),()=>{});
  }catch(e){await new Promise(z=>setTimeout(z,5000))}}}
const clipFrom=()=>(WV?"Windows app":IS_ANDROID_APP()?"Phone":"Browser")+" · "+(nodeName(S.me.node)||"");
function IS_ANDROID_APP(){return /ActionTunnelApp|; wv\)/.test(navigator.userAgent)}

function clipView(el){el.innerHTML=`<div class="clipview col" style="gap:10px">
  <div class="col" style="gap:6px"><textarea id="clipin" rows="2" placeholder="Type or paste here, then Send (Ctrl+Enter)" aria-label="Text to send" style="resize:vertical;min-height:44px"></textarea>
  <div class="row" style="gap:6px"><button class="btn sm pri" data-act="clipSend">${svg("up",14)}Send</button><button class="btn sm" data-act="clipSendCb" title="Reads this device's clipboard and sends it">${svg("clipboard",14)}Send my clipboard</button><span class="grow"></span>
  <label class="chk xs" title="When something arrives from another device and this page has the focus, copy it here"><input type="checkbox" data-change="clipAuto" ${CLIP.auto?"checked":""}><span>Copy what arrives</span></label><button class="btn sm ghost" data-act="clipClear" title="Remove everything that is not pinned">Clear</button></div></div>
  <div class="row" style="gap:6px"><label class="xs muted" for="clipdev">From</label><select id="clipdev" data-change="clipDev" style="max-width:220px;padding:4px 8px;font-size:12px"><option value="">Every device</option></select><span class="grow"></span><span class="xs muted" title="Pictures and files are not shared; send files with Files instead">Text only</span></div>
  ${WV&&can("devices.config",S.me.node)?`<label class="chk xs" id="clipautow" title="Every time you copy text on this PC (Ctrl+C or Copy in any program), it is sent to your devices. Copies that password managers mark as private are never sent."><input type="checkbox" data-change="clipSendAuto" disabled><span>Send every copy from this PC by itself</span></label>`:""}
  <div class="cliplist" id="cliplist"><p class="empty">Loading…</p></div><p class="xs muted" id="clipcount"></p></div>`;
 const t=el.querySelector("#clipin");t.addEventListener("keydown",e=>{if(e.key==="Enter"&&(e.ctrlKey||e.metaKey)){e.preventDefault();ACT.clipSend()}});
 CLIP.seq=-1;clipDraw();clipPoll();
 // 0.7.6: the Windows app sends every copy by itself when this is on (Settings › General › Universal clipboard)
 const aw=el.querySelector("#clipautow input");if(aw)nodeApi("/api/node/settings","GET",undefined,S.me.node).then(c=>{const n=c.node||c;aw.checked=!!(n.clipUser&&n.clipAuto);aw.disabled=false},()=>{})}
function clipDraw(){const L=$("#cliplist");if(L===NOWHERE)return;const now=Date.now()/1000;
 const all=CLIP.items.filter(i=>!i.exp||i.exp>now);
 // 0.7.6: filter by the device it came from
 const dv=$("#clipdev");if(dv!==NOWHERE){const devs=[...new Set(all.map(i=>i.from||"").filter(Boolean))].sort();const key=devs.join("\n");if(dv.dataset.k!==key){dv.dataset.k=key;dv.innerHTML='<option value="">Every device</option>'+devs.map(d=>`<option value="${esc(d)}" ${d===CLIP.dev?"selected":""}>${esc(d)}</option>`).join("")}}
 const l=all.filter(i=>!CLIP.dev||i.from===CLIP.dev).slice().sort((a,b)=>(b.pin-a.pin)||(b.seq-a.seq));
 L.innerHTML=l.length?l.map(i=>`<div class="clipit ${i.pin?"pin":""}" data-cid="${esc(i.id)}"><span class="acc" style="margin-top:2px">${svg(i.kind==="link"?"link":i.kind==="code"?"lock":"file",16)}</span>
  <div class="grow" style="min-width:0">${i.kind==="code"?`<div class="code">${esc(i.text.trim())}</div><span class="xs warn">Disappears in ${Math.max(0,Math.round(i.exp-now))} s</span>`:i.kind==="link"?`<a class="ctext" href="${esc(safeUrl(i.text.trim()))}" target="_blank" rel="noopener noreferrer">${esc(i.text)}</a>`:`<div class="ctext">${esc(i.text)}</div>`}
  <span class="xs muted">${esc(i.from||"")} · ${ago(i.t)}${i.text.length>300?` · <a href="#" data-act="clipMore" data-arg="${esc(i.id)}">more</a>`:""}</span></div>
  <span class="row nowrap" style="gap:2px"><button class="btn sm icon ghost" data-act="clipCopy" data-arg="${esc(i.id)}" title="Copy" aria-label="Copy">${svg("copy",15)}</button><button class="btn sm icon ghost" data-act="clipPin" data-arg="${esc(i.id)}" title="${i.pin?"Unpin":"Pin: kept when the history is full or cleared"}" aria-label="${i.pin?"Unpin":"Pin"}" aria-pressed="${!!i.pin}" style="${i.pin?"color:var(--accent)":""}">${svg("pin",15)}</button><button class="btn sm icon ghost" data-act="clipDel" data-arg="${esc(i.id)}" title="Remove" aria-label="Remove">${svg("x",15)}</button></span></div>`).join("")
  :'<p class="empty">Nothing yet. Send something from here, the phone app (Share › Action Tunnel) or a Windows PC (Ctrl+Alt+C).</p>';
 const c=$("#clipcount");if(c!==NOWHERE)c.textContent=l.length?`${l.length} of 100 · kept on ${nodeName(clipHost())}, the Cluster Master`:"";
 // codes count down
 clearTimeout(CLIP.tick);if(l.some(i=>i.exp))CLIP.tick=setTimeout(clipDraw,1000)}
const clipItem=a=>CLIP.items.find(i=>i.id===a);
ACT.clipSend=async()=>{const t=$("#clipin");const v=t.value;if(!v.trim()){t.focus();return}
 await api("/api/clip","POST",{text:v,from:clipFrom(),fromId:S.me.node},clipHost());t.value="";toast("Sent to your devices")};
ACT.clipSendCb=async()=>{let v="";try{v=await clipRead()}catch(e){toast("This browser does not let the page read the clipboard. Paste into the box with Ctrl+V instead.",6000);$("#clipin").focus();return}
 if(!v.trim()){toast("The clipboard holds no text");return}await api("/api/clip","POST",{text:v,from:clipFrom(),fromId:S.me.node},clipHost());toast("Clipboard sent to your devices")};
// opened over a remote screen, the window copies to that PC's clipboard, not this device's
const clipScreen=()=>{const c=document.getElementById("clipwin"),w=c&&c.closest(".rtcw,.vncw");return w&&w.atClip?w:null};
const clipSaid=t=>{const c=$("#clipcount");if(c!==NOWHERE)c.textContent=t};
ACT.clipCopy=a=>{const i=clipItem(a);if(!i)return;const t=i.kind==="code"?i.text.trim():i.text,w=clipScreen();if(!w){copyText(t);return}
 clipSaid(w.atClip(t)?"On the remote PC's clipboard: press Ctrl+V there":"Not connected to the remote PC")};
ACT.clipPin=async a=>{const i=clipItem(a);if(!i)return;i.pin=!i.pin;clipDraw();await api("/api/clip/pin","POST",{id:a,pin:i.pin},clipHost())};
ACT.clipDel=async a=>{CLIP.items=CLIP.items.filter(i=>i.id!==a);clipDraw();await api("/api/clip?id="+encodeURIComponent(a),"DELETE",undefined,clipHost())};
ACT.clipClear=async()=>{if(!await confirmDo("Remove every item that is not pinned, on all your devices?","Clear",true))return;await api("/api/clip?all=1","DELETE",undefined,clipHost());CLIP.items=CLIP.items.filter(i=>i.pin);clipDraw()};
ACT.clipMore=(a,b)=>{const r=b.closest(".clipit");if(r)r.classList.toggle("open")};
ACT.clipDev=v=>{CLIP.dev=v;clipDraw()};
ACT.clipSendAuto=async(v,t)=>{const on=t.checked;t.disabled=true;try{const c=await nodeApi("/api/node/settings","GET",undefined,S.me.node),n=c.node||c;
 await api("/api/node/settings","POST",{clipUser:n.clipUser||S.me.user,clipApply:n.clipUser?n.clipApply!==false:true,clipAuto:on},S.me.node);toast(on?"Every copy on this PC now goes to your devices":"Copies are sent only with Ctrl+Alt+C")}
 catch(e){t.checked=!on;toast(e.message,6000)}finally{t.disabled=false}};
ACT.clipAuto=(v,t)=>{CLIP.auto=t.checked;try{localStorage.setItem("at_clipauto",CLIP.auto?"1":"0")}catch(e){}};

// the page, and the pop-out window ("#/pop/clip")
VIEWS.clip=V=>{if(!POP)V.innerHTML=head("Universal clipboard","Your last 100 items, on every device you sign in to.",`<button class="btn" data-act="popOut" data-arg="clip">${svg("popout",16)}Pop out</button>`)+'<section class="card" id="clipc"></section>';else V.innerHTML='<div id="clipc" style="padding:4px"></div>';
 const pb=$("#popbar");if(POP&&pb!==NOWHERE){pb.dataset.t="";popShell()}clipView($("#clipc"))};

// the window over any page: the same title bar as addon windows (pop out, minimise, maximise, close)
ACT.clipOpen=(a,btn)=>{let w=document.getElementById("clipwin");if(w){w.remove();CLIP.loop++;return}
 let st={};try{st=JSON.parse(localStorage.getItem("at_clipwin")||"{}")}catch(e){}
 w=document.createElement("div");w.id="clipwin";w.className="awin"+(st.max?" awmax":"");w.setAttribute("role","dialog");w.setAttribute("aria-label","Universal clipboard");
 // 0.7.6: it opens just below the button that called it (its size is remembered)
 const ww=Math.min(st.w||440,innerWidth-16);let x=st.x!=null?st.x:Math.max(16,innerWidth-470),y=st.y!=null?st.y:70;
 const br=btn&&btn.getBoundingClientRect?btn.getBoundingClientRect():null;if(br&&br.width){x=Math.max(8,Math.min(innerWidth-ww-8,br.left+br.width/2-ww/2));y=br.bottom+6}
 const pos=clampWin(x,y,ww,Math.min(st.h||620,innerHeight-12));
 Object.assign(w.style,{left:pos.x+"px",top:pos.y+"px",width:pos.w+"px",height:Math.min(pos.h,Math.max(220,innerHeight-pos.y-12))+"px"});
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

// ---------- share the clipboard with a connected screen ----------
// A tick box on remote screens and VNC: while connected, text copied here goes to the PC and text
// copied there comes here, with no history and no account setting (that is the universal clipboard).
// Ticked unless it was unticked on this computer; a shortcut keeps its own.
const clipShareKept=()=>{try{return localStorage.getItem("at_clipshare")!=="0"}catch(e){return true}};
const clipShareKeep=on=>{try{localStorage.setItem("at_clipshare",on?"1":"0")}catch(e){}};
const CLIPSH_TIP="While connected, what you copy on this computer can be pasted on the PC, and what you copy on the PC can be pasted here. Text only.";
const CLIPSH_SEEN={}; // per PC: what this computer's clipboard held when last dealt with, so nothing goes round
const clipShNorm=t=>String(t||"").replace(/\r\n?/g,"\n");
// send(text) puts it on the PC (true when it went); active() says whether this screen is the one in use
function clipShare({node,name,send,active}){
 let on=false,timer=0,pending=null,reading=false;
 // whether the page may read the clipboard by itself: the desktop apps and Chromium can; Firefox and
 // Safari ask at every read, so there it goes across when Ctrl+V is pressed
 let canRead=!!WV;
 if(!WV&&navigator.permissions&&navigator.clipboard&&navigator.clipboard.readText)
  navigator.permissions.query({name:"clipboard-read"}).then(p=>{const set=()=>{canRead=p.state!=="denied"};p.onchange=set;set();push()}).catch(()=>{});
 const give=t=>{t=clipShNorm(t);if(!t||t===CLIPSH_SEEN[node])return;
  if(new TextEncoder().encode(JSON.stringify(t)).length>60000){CLIPSH_SEEN[node]=t;toast("Too long to share with "+name+": send it as a file instead",6000);return}
  if(send(t)){CLIPSH_SEEN[node]=t;pending=null}};
 const read=async()=>{try{return await clipRead()}catch(e){if(!WV&&e&&e.name==="NotAllowedError"&&document.hasFocus())canRead=false;return null}};
 const push=async()=>{if(!on||!canRead||reading||!active()||!document.hasFocus())return;reading=true;const t=await read();reading=false;if(on&&t!==null&&active())give(t)};
 const viaEvent=t=>new Promise((ok,no)=>{const f=e=>{e.preventDefault();e.clipboardData.setData("text/plain",t)};document.addEventListener("copy",f,{once:true});let done=false;try{done=document.execCommand("copy")}catch(e){}document.removeEventListener("copy",f);done?ok():no(new Error("copy refused"))});
 const write=t=>{pending=t;(WV||navigator.clipboard?clipWrite(t):viaEvent(t)).then(()=>{if(pending===t){pending=null;CLIPSH_SEEN[node]=t}},()=>{})};
 // a browser may refuse to write while the window is not in front: tried again at the next click,
 // unless something newer was copied here meanwhile
 const flush=async()=>{if(!on||pending===null)return push();
  if(canRead){const t=await read();if(t!==null&&clipShNorm(t)&&clipShNorm(t)!==CLIPSH_SEEN[node]){pending=null;give(t);return}}
  if(pending!==null)write(pending)};
 const paste=e=>{if(!on||canRead||!active()||!e.clipboardData)return;const t=e.clipboardData.getData("text/plain");if(t)give(t)};
 const blur=()=>{if(!canRead)pending=null};
 const set=v=>{v=!!v;if(v===on)return;on=v;const f=v?addEventListener:removeEventListener;
  f("focus",flush);f("pointerdown",flush,true);f("blur",blur);f("paste",paste,true);
  clearInterval(timer);if(v){delete CLIPSH_SEEN[node];push();timer=setInterval(push,1500)}else pending=null};
 return{set,push,isOn:()=>on,end:()=>set(false),
  got:t=>{t=clipShNorm(t);if(on&&t&&t!==CLIPSH_SEEN[node])write(t)},
  // Ctrl+V where the clipboard can't be read by itself: let the browser paste (which hands the
  // text over), then send the key
  pasteKey:(e,go)=>{if(!on||canRead||e.code!=="KeyV"||!(e.ctrlKey||e.metaKey))return false;e.stopPropagation();setTimeout(go,0);return true}}}
