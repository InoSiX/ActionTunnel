"use strict";
// Activities (0.7.0): Chat, an IRC server on the Cluster Master where everyone shows as
// account@device, and Website backup, whole websites saved so they work offline.

IC.activities='<path d="M4 5h16v10H8l-4 4z"/><path d="M8 9h8M8 12h5"/>';
IC.chat='<path d="M4 5h16v10H8l-4 4z"/>';
const masterId=()=>(S.site&&S.site.nodes.find(n=>n.relay)||{}).id||S.me.node;
// 0.7.4: the device that runs a shared service now (the Cluster Master unless the role is moved to the secondary).
const roleId=r=>((S.site&&S.site.svcRoles||[]).find(x=>x.role===r)||{}).holder||masterId();
VIEWS.activities=V=>{let t=S.sub||"chat";
 const may={chat:canAny("chat.use"),voice:canAny("voice.use"),media:canAny("watch.use"),play:canAny("remote.desktop")};
 if(may[t]===false)t=Object.keys(may).find(k=>may[k])||t;if(t==="websites"){go("backups/websites");return}
 // 0.8.0: the media player (watch together) is here, with chat and voice
 V.innerHTML=head("Activities","Things to do together in the cluster",`<button class="btn sm ghost" data-act="actDiag" title="Copy or save what went wrong">Diagnostics</button>`)+tabs((canAny("chat.use")?[["chat","Chat"]]:[]).concat(canAny("voice.use")?[["voice","Voice (Mumble)"]]:[]).concat(canAny("files.read")&&canAny("watch.use")?[["media","Watch Together"]]:[]).concat(canAny("remote.desktop")?[["play","Play Together"]]:[]),t)+`<div id="actv"></div>`;
 if(t==="media")return toolsWatch($("#actv"));if(t==="play")return actPlay($("#actv"));if(t==="voice")return voiceView($("#actv"));chatView($("#actv"))};

ACT.actDiag=()=>ATD.open("Activities: "+({media:"Watch Together",play:"Play Together",voice:"Voice"}[S.sub]||"Chat"));

// ---------- Chat ----------
const CH={seq:0,msgs:[],chans:[],me:"",cur:"#general",avatars:{},loop:0,unread:{},showJP:false};
// 0.7.1: "joined" and "left" lines are hidden unless asked for
try{CH.showJP=localStorage.getItem("at_chatjp")==="1"}catch(e){}
const chatOn=()=>(S.view==="activities"&&(S.sub||"chat")==="chat")||S.view==="chat";
try{CH.joined=JSON.parse(localStorage.getItem("at_chatch")||'["#general"]')}catch(e){CH.joined=["#general"]}
try{CH.cur=localStorage.getItem("at_chatcur")||"#general"}catch(e){}
function chatSave(){try{localStorage.setItem("at_chatch",JSON.stringify(CH.joined));localStorage.setItem("at_chatcur",CH.cur)}catch(e){}}
function chatView(el){const m=nodeById(roleId("chat"));CH.loop++;
 el.innerHTML=`<section class="card chatc"><div class="chatl"><div class="row between"><b class="small">Channels</b><button class="btn icon ghost sm" data-act="chatJoin" title="Join or create a channel" aria-label="Join a channel">${svg("plus",16)}</button></div><div id="chchans" class="col" style="gap:2px"></div>
  <p class="xs muted" style="margin-top:auto">IRC programs (TLS): <button class="btn sm" type="button" data-act="copy" data-arg="${esc(m?(((m.nets||[])[0]||{}).ip||m.name)+":6697":"")}">Copy server address</button> Server password: <i>account:password</i>.</p></div>
  <div class="chatm"><div class="row between nowrap chhd" style="padding:8px 12px;border-bottom:1px solid var(--line);gap:8px"><div class="ell"><b id="chname"></b> <span class="xs muted" id="chtopic"></span></div><span class="row nowrap" style="gap:4px"><span class="xs muted ell" id="chme"></span><button class="btn sm ghost" data-act="chatInvite" title="Invite guests to chat (link or unlimited guest login)">${svg("user",14)}<span>Invite</span></button><label class="swl" title="Show the lines that say someone joined or left"><span class="sw"><input type="checkbox" id="chjp" data-change="chatJP" role="switch" ${CH.showJP?"checked":""}><i></i></span><span class="xs">Joins/leaves</span></label>${POP?"":`<button class="btn sm ghost icon" data-act="popOut" data-arg="chat/x" title="Pop out: the chat in a window of its own" aria-label="Pop out">${svg("popout",16)}</button>`}</span></div>
   <div id="chlog" class="chlog" role="log" aria-live="polite"><p class="empty">Connecting to the chat on ${esc(m?m.name:"the Cluster Master")}…</p></div>
   <form id="chform" class="row nowrap" style="padding:8px;border-top:1px solid var(--line);gap:6px" autocomplete="off"><button type="button" class="btn icon ghost" data-act="chatFile" title="Send a file to the channel (IRC programs receive it by DCC)" aria-label="Send a file">${svg("clip",18)}</button><input id="chin" placeholder="Message · /me waves · /join #name · /topic …" maxlength="2000" aria-label="Message"><button class="btn pri">Send</button></form></div>
  <div class="chatu"><b class="small">Here</b><div id="chusers" class="col" style="gap:4px;margin-top:6px"></div></div></section>`;
 $("#chform").onsubmit=async e=>{e.preventDefault();const i=$("#chin"),t=i.value.trim();if(!t)return;i.value="";
  try{const r=await api("/api/chat","POST",{chan:CH.cur,text:t,device:S.me.node},roleId("chat"));if(r.chan){if(!CH.joined.includes(r.chan))CH.joined.push(r.chan);CH.cur=r.chan;chatSave();chatDraw()}if(r.left){CH.joined=CH.joined.filter(x=>x!==r.left);if(!CH.joined.length)CH.joined=["#general"];CH.cur=CH.joined[0];chatSave();chatDraw()}}
  catch(err){toast(err.message);i.value=t}};
 const lg=$("#chlog");lg.addEventListener("dragover",e=>{if([...e.dataTransfer.types].includes("Files")){e.preventDefault();lg.classList.add("drop")}});lg.addEventListener("dragleave",()=>lg.classList.remove("drop"));
 lg.addEventListener("drop",e=>{e.preventDefault();lg.classList.remove("drop");[...e.dataTransfer.files].forEach(chatUpload)});
 chatDraw();chatPump()}
async function chatPump(){const id=++CH.loop;let fails=0;
 while(id===CH.loop&&chatOn()){
  try{const r=await api(`/api/chat?since=${CH.seq}&wait=${CH.seq?1:0}&chans=${encodeURIComponent(CH.joined.join(","))}&device=${encodeURIComponent(S.me.node)}`,undefined,undefined,roleId("chat"));if(id!==CH.loop)return;fails=0;
   const fresh0=r.msgs.filter(x=>x.seq>CH.seq),gone=new Set(fresh0.filter(x=>x.kind==="delete").map(x=>+x.text)),fresh=fresh0.filter(x=>x.kind!=="delete"&&!gone.has(x.seq));
   // 0.7.7: a line deleted by the master goes from everyone's view
   CH.msgs=CH.msgs.filter(x=>!gone.has(x.seq)).concat(fresh).slice(-3000);CH.seq=r.seq;CH.chans=r.channels;CH.me=r.me;Object.assign(CH.avatars,r.avatars||{});
   fresh.forEach(x=>{if(x.chan!==CH.cur&&(x.kind==="msg"||x.kind==="action")&&x.nick!==CH.me)CH.unread[x.chan]=(CH.unread[x.chan]||0)+1});chatDraw(fresh.length>0)}
  catch(e){fails++;const l=$("#chlog");if(l!==NOWHERE&&!CH.msgs.length)l.innerHTML=`<p class="empty">${esc(e.message)}</p>`;await new Promise(r=>setTimeout(r,Math.min(15000,2000*fails)))}}}
function chatDraw(scroll){if($("#chlog")===NOWHERE)return;
 const chans=[...new Set(CH.joined.concat(CH.cur))];
 $("#chchans").innerHTML=chans.map(c=>`<button class="chch" aria-pressed="${c===CH.cur}" data-act="chatGo" data-arg="${esc(c)}"><span class="ell grow">${esc(c)}</span>${CH.unread[c]?`<span class="pill acc">${CH.unread[c]}</span>`:""}</button>`).join("")+
  CH.chans.filter(c=>!chans.includes(c.name)).map(c=>`<button class="chch muted" data-act="chatGo" data-arg="${esc(c.name)}" title="Join"><span class="ell grow">${esc(c.name)}</span><span class="xs">${c.members.length}</span></button>`).join("");
 const ch=CH.chans.find(c=>c.name===CH.cur)||{members:[],topic:""};
 $("#chname").textContent=CH.cur;$("#chtopic").textContent=ch.topic?"· "+ch.topic:"";$("#chme").textContent=CH.me?"You are "+CH.me:"";
 $("#chusers").innerHTML=ch.members.map(u=>`<div class="row nowrap" style="gap:6px" title="${esc(u.nick)}${u.irc?" (IRC program)":""}">${avatarHTML(u.user,CH.avatars[u.user],22)}<span class="small ell">${esc(u.nick)}</span></div>`).join("")||'<p class="xs muted">Nobody else yet</p>';
 const log=$("#chlog"),atEnd=log.scrollHeight-log.scrollTop-log.clientHeight<60,l=CH.msgs.filter(x=>x.chan===CH.cur);
 let last="",lastT=0;
 log.innerHTML=l.length?l.map(x=>{const t=new Date(x.t*1000),time=t.toLocaleTimeString([],Object.assign({hour:"2-digit",minute:"2-digit"},hc()));
  if((x.kind==="join"||x.kind==="part")&&!CH.showJP)return"";
  const del=chatCanDelete()?`<button class="chdel" data-act="chatDel" data-arg="${x.seq}" title="Delete this message for everyone" aria-label="Delete message">${svg("trash",13)}</button>`:"";
  if(x.kind==="file"&&x.file){const same=false;last="";const mine=x.nick===CH.me;return `<div class="chmsg${mine?" mine":""}"><span class="chav">${avatarHTML(x.user,CH.avatars[x.user],32)}</span><div class="grow" style="min-width:0"><div class="row nowrap" style="gap:8px"><b class="small">${esc(x.nick)}</b><span class="xs muted">${time}</span>${del}</div>
   <a class="chfile" href="/api/chat/file?id=${encodeURIComponent(x.file.id)}&node=${encodeURIComponent(roleId("chat"))}" download="${esc(x.file.name)}">${svg("file",22)}<span class="col" style="min-width:0"><b class="small ell">${esc(x.file.name)}</b><span class="xs muted">${bytes(x.file.size)} · download</span></span>${svg("download",16)}</a></div></div>`}
  if(x.kind==="join"||x.kind==="part"||x.kind==="topic"){last="";return `<p class="chev xs muted">${time} · <b>${esc(x.nick)}</b> ${x.kind==="topic"?"set the topic: "+esc(x.text):x.kind==="join"?"joined":"left"+(x.text&&x.text!=="left"?" ("+esc(x.text)+")":"")}</p>`}
  const same=last===x.nick&&x.t-lastT<300;last=x.nick;lastT=x.t;const mine=x.nick===CH.me;
  return `<div class="chmsg${same?" cont":""}${mine?" mine":""}">${same?'<span class="chav"></span>':`<span class="chav">${avatarHTML(x.user,CH.avatars[x.user],32)}</span>`}<div class="grow" style="min-width:0">${same?"":`<div class="row nowrap" style="gap:8px"><b class="small">${esc(x.nick)}</b><span class="xs muted">${time}</span></div>`}
   <div class="chtext${x.kind==="action"?" act":""}">${x.kind==="action"?"* "+esc(x.nick)+" ":""}${chatLinks(x.text)}${del}</div></div></div>`}).join(""):`<p class="empty">No messages in ${esc(CH.cur)} yet. Say hello.</p>`;
 if(scroll===undefined||atEnd||scroll===true&&atEnd)log.scrollTop=log.scrollHeight}
const chatLinks=t=>VK.links(t).replace(/\n/g,"<br>");
// 0.7.7: the master (or an account that manages users) can delete any message
const chatCanDelete=()=>!!(S.me.master||can("users.manage","*"));
ACT.chatDel=async a=>{const m=CH.msgs.find(x=>x.seq===+a);if(!m)return;
 if(!await confirmDo(`Delete ${esc(m.nick)}'s message for everyone?${m.text?`<br><span class="small muted">${esc(m.text.slice(0,140))}</span>`:m.file?`<br><span class="small muted">${esc(m.file.name)} (the file is deleted too)</span>`:""}`,"Delete",true))return;
 try{await api("/api/chat?seq="+encodeURIComponent(a)+"&device="+encodeURIComponent(S.me.node),"DELETE",undefined,roleId("chat"));CH.msgs=CH.msgs.filter(x=>x.seq!==+a);chatDraw(false)}catch(e){toast(e.message)}};
ACT.chatGo=a=>{CH.cur=a;CH.unread[a]=0;if(!CH.joined.includes(a)){CH.joined.push(a);CH.seq=Math.max(0,CH.seq);chatPump()}chatSave();chatDraw(true);$("#chin").focus()};
ACT.chatJoin=async()=>{const r=await dialog({title:"Join a channel",fields:[{key:"name",label:"Channel (a new name creates it)",value:"#",required:true}],ok:"Join"});if(!r)return;let n=r.name.trim();if(!n.startsWith("#"))n="#"+n;
 try{await api("/api/chat","POST",{chan:CH.cur,text:"/join "+n,device:S.me.node},roleId("chat"));if(!CH.joined.includes(n))CH.joined.push(n);CH.cur=n;chatSave();chatPump()}catch(e){toast(e.message)}};
// ---------- Chat guest links & unlimited accounts ----------
ACT.chatInvite=()=>dialog({title:"Invite guests to chat",cancel:"Close",wide:true,body:'<div id="chgv"><p class="small muted"><span class="spin"></span> Loading…</p></div>',
 init:d=>{d.querySelector("#dform").addEventListener("submit",e=>e.preventDefault(),true);chgList(d.querySelector("#chgv"))}});
async function chgList(box,err){let r;try{r=await api("/api/chat/guests")}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const admin=!!r.isAdmin,links=r.links||[],accs=r.accounts||[];
 const hrs=admin?MBG_HOURS.concat([["unlimited","Unlimited (creates Chat login)"]]):MBG_HOURS;
 const sel=(k,o,v)=>`<select name="${k}">${o.map(x=>`<option value="${esc(x[0])}"${x[0]===v?" selected":""}>${esc(x[1])}</option>`).join("")}</select>`;
 box.innerHTML=`<p class="small muted">A link friends open in a web browser to join ${esc(CH.cur||"#general")} without an Action Tunnel account.${admin?" Unlimited links let the first visitor create a Chat-only username & password to return anytime without a link.":""}</p>
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:8px"><label class="f">Who it's for (optional)<input type="text" name="label" maxlength="60" placeholder="e.g. Sam"></label>
  <label class="f">Lasts${sel("hours",hrs,24)}</label>
  <label class="f">Channel<input type="text" name="chan" maxlength="40" value="${esc(CH.cur||"#general")}"></label>
  ${tunSelect(r.tunnel)}</div>
  <p class="xs muted">Turn the zero-account tunnel on if friends can't reach your router port directly.</p>
  <div class="row" style="margin-top:10px"><button class="btn pri" type="button" id="chgmk">${svg("link",16)}Make a chat invite link</button></div><p class="small crit${err?"":" hide"}" id="chgerr">${esc(err||"")}</p>
  ${links.length?`<h4 class="lbl" style="margin-top:14px">Links in force</h4><div class="col" style="gap:6px">${links.map(g=>`<div class="row nowrap trow" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell">${esc(g.label||"Chat guest link")} ${g.unlimited?`<span class="pill acc xs">${g.claimed?"Unlimited · Claimed":"Unlimited · Unclaimed"}</span>`:""}</span><span class="xs muted">${[g.chan||"#general",g.unlimited?"never expires":"until "+when(g.exp),g.tunnel?"through the tunnel":"",g.here?g.here+" in now":"",g.uses?"used "+g.uses+"×":"","by "+g.by].filter(Boolean).map(esc).join(" · ")}</span></div><button class="btn sm ghost crit" type="button" data-chgend="${esc(g.id)}">End</button></div>`).join("")}</div>`:""}
  ${admin&&accs.length?`<h4 class="lbl" style="margin-top:14px">Chat guest accounts (safe list)</h4><div class="col" style="gap:6px">${accs.map(a=>`<div class="row nowrap trow" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell"><b>${esc(a.username)}</b>${a.label?" · "+esc(a.label):""}</span><span class="xs muted">${[a.chan||"#general",a.lastSeen?"last seen "+ago(a.lastSeen):"never signed in","by "+a.by].map(esc).join(" · ")}</span></div><button class="btn sm ghost crit" type="button" data-chgacc="${esc(a.id)}">Remove</button></div>`).join("")}</div>`:""}`;
 const v=k=>box.querySelector(`[name="${k}"]`).value;
 box.querySelectorAll("[data-chgend]").forEach(b=>b.onclick=async()=>{b.disabled=true;try{await api("/api/chat/guests?id="+encodeURIComponent(b.dataset.chgend),"DELETE");chgList(box)}catch(e){chgList(box,e.message)}});
 box.querySelectorAll("[data-chgacc]").forEach(b=>b.onclick=async()=>{if(!await confirmDo("Remove this chat guest account? They will lose access immediately.","Remove account",true))return;b.disabled=true;try{await api("/api/chat/guests?account="+encodeURIComponent(b.dataset.chgacc),"DELETE");chgList(box)}catch(e){chgList(box,e.message)}});
 box.querySelector("#chgmk").onclick=async e=>{const b=e.currentTarget,er=box.querySelector("#chgerr");b.disabled=true;b.lastChild.textContent="Making…";er.classList.add("hide");
  try{const h=v("hours"),unlim=h==="unlimited",tp=v("tunnel"),m=await api("/api/chat/guests","POST",{hours:unlim?0:+h,unlimited:unlim,chan:v("chan").trim()||"#general",label:v("label").trim(),tunnel:tp!=="none",tunnelProvider:tp!=="none"?tp:""});m.noTunnel=tp!=="none"&&!m.tunnel;await chgMade(box,m)}
  catch(x){er.textContent=x.message;er.classList.remove("hide");b.disabled=false;b.lastChild.textContent="Make a chat invite link"}}}
async function chgMade(box,m){if(!m.url&&m.token&&qrOrigin())m.url=qrOrigin()+"/guest/chat#"+m.token;
 const back=`<div class="row" style="margin-top:12px;gap:8px"><button class="btn sm ghost" type="button" id="chgback">${svg("plus",14)}Another link</button></div>`;
 if(!m.url){box.innerHTML=`<p class="small crit">${esc(m.warn||"No internet address is known for the cluster.")}</p>`+back}
 else{let qr="";try{qr=(await api("/api/site/qr?addr="+encodeURIComponent(m.url))).qr||""}catch(e){}
  box.innerHTML=`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap">${qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(qr))}" title="Enlarge"><img src="${esc(safeUrl(qr))}" width="220" height="220" alt="QR code of the chat invite link"></button>`:""}
   <div class="col grow" style="gap:8px;min-width:220px;flex-basis:300px"><h4>${m.unlimited?"Unlimited chat link ready":"Chat invite link ready"}</h4>${noTunnelNote(m)}${copyField("Link",m.url,m.url)}
   <p class="small">${m.unlimited?"The first person to open it will create a Chat-only username & password and be added to the safe list (no link needed after).":"Friends open it (or scan the code) in a browser, type a name and chat. It works until "+esc(when(m.exp))+"."} Copy it now: it is shown only this once.</p>
   ${m.warn&&!m.noTunnel?`<p class="small warn">${esc(m.warn)}</p>`:""}</div></div>`+back}
 box.querySelector("#chgback").onclick=()=>chgList(box)}

// ---------- Website backup ----------
// 0.7.1: the list refreshes in place while a download runs (no more blinking "Loading…"),
// shows the download rate and why items were skipped, and the saved copies can be opened
// in a viewer window that works without the internet.
async function websitesView(el){const again=el.dataset.wv==="1";if(!again)el.innerHTML='<p class="empty">Loading…</p>';el.dataset.wv="1";let r,jobs=[],copies=[];
 let flt=S.webFilters||null,uscr=S.userScripts||null;const needMeta=!again||el.dataset.wmeta==="1";if(needMeta)delete el.dataset.wmeta;
 try{const reqs=[api("/api/websites"),api("/api/jobs").then(x=>x.jobs).catch(()=>[]),api("/api/webcopies").then(x=>x.copies).catch(()=>[])];
  if(needMeta)reqs.push(api("/api/websites/filters").catch(()=>null),api("/api/websites/userscripts").catch(()=>null));
  const res=await Promise.all(reqs);r=res[0];jobs=res[1];copies=res[2];if(needMeta){flt=res[3];uscr=res[4]}}catch(e){if(!again)el.innerHTML=`<p class="empty">${esc(e.message)}</p>`;else websitesNext(el,true);return}
 if(!el.isConnected)return;S.webcopies=copies;const scroll=document.querySelector(".mainwrap")?document.querySelector(".mainwrap").scrollTop:0;
 S.websites=r.websites;const mn=nodeName(r.master||roleId("websites"));
 const last=id=>jobs.filter(j=>j.mode==="website"&&j.website===id).sort((a,b)=>(b.created||0)-(a.created||0))[0];
 const busy=jobs.some(j=>j.mode==="website"&&!j.finished),wasOpen=(el.querySelector("details.wsrc")||{}).open;
 let gc=el.querySelector("#wcsec-host"),wc=el.querySelector("#wsrc-host");
 if(!gc||!wc){el.innerHTML=`<div id="wflt-host"></div><div id="wus-host"></div><div id="wcsec-host"></div><div id="wsrc-host"></div>`;gc=el.querySelector("#wcsec-host");wc=el.querySelector("#wsrc-host")}
 S.webFilters=flt;const fh=el.querySelector("#wflt-host"),fsig=JSON.stringify(flt);
 if(fh&&fh.dataset.sig!==fsig){fh.dataset.sig=fsig;fh.innerHTML=flt?webFiltersHTML(flt):""}
 S.userScripts=uscr;const uh=el.querySelector("#wus-host"),usig=JSON.stringify(uscr);
 if(uh&&uh.dataset.sig!==usig){uh.dataset.sig=usig;uh.innerHTML=uscr?userScriptsHTML(uscr):""}
 // Update the saved-copies gallery in place so existing thumbnail iframes are never detached
 // (re-inserting an iframe reloads it from scratch, flashing white every refresh).
 const galSig=copies.map(c=>`${c.id}:${c.copy.saved}:${c.copy.files}:${c.copy.bytes}:${c.copy.videos||0}`).sort().join("|");
 if(gc.dataset.sig!==galSig){
  if(!copies.length){gc.innerHTML=`<section class="card"><p class="empty">No saved websites yet. ${canAny("files.transfer")?`Press <b>Add a website</b>: Action Tunnel asks for its address and where to keep the copy, then saves it so it opens and works without the internet.`:""}</p></section>`}
  else{
   let gal=gc.querySelector(".wcgal");
   if(!gal){gc.innerHTML=webGallery(copies);gal=gc.querySelector(".wcgal")}
   else{
    const l=copies.slice().sort((a,b)=>b.copy.saved-a.copy.saved),want=new Set(l.map(x=>x.id));
    gal.querySelectorAll(".wc").forEach(n=>{if(!want.has(n.dataset.wc))n.remove()});
    l.forEach((item,idx)=>{const cur=gal.querySelector(`.wc[data-wc="${CSS.escape(item.id)}"]`);
     if(!cur){const tmp=document.createElement("div");tmp.innerHTML=webCardHTML(item);const elNew=tmp.firstElementChild;
      const at=gal.children[idx];if(at)gal.insertBefore(elNew,at);else gal.appendChild(elNew)}
     else{const sig=`${item.copy.saved}:${item.copy.files}:${item.copy.bytes}:${item.copy.videos||0}`;
      if(cur.dataset.sig!==sig){cur.dataset.sig=sig;const meta=cur.querySelector(".wcmeta");
       if(meta)meta.innerHTML=`<b class="ell" title="${esc(item.copy.title)}">${esc(item.copy.title)}</b><span class="xs muted ell">${esc(item.copy.url)}</span><span class="xs muted">${day(item.copy.saved)} · ${item.copy.files} files · ${bytes(item.copy.bytes)}${item.copy.videos?` · ${item.copy.videos} video${item.copy.videos>1?"s":""}`:""}</span>`}}})}
  }
  gc.dataset.sig=galSig;const gNow=gc.querySelector(".wcgal");if(gNow)fillThumbs(gNow)}
 const list=`<details class="card wsrc" ${busy||wasOpen||!copies.length?"open":""}><summary class="row between" style="cursor:pointer"><span><b>Websites to save</b> <span class="pill">${r.websites.length}</span>${busy?' <span class="pill acc">saving…</span>':""}</span><span class="xs muted">Addresses, where the copies go, Save now</span></summary><p class="small muted">A whole website saved so it opens and works from the copy: its pages and everything they use (scripts, styles, pictures, fonts, videos and sound). ${esc(mn)}, the Cluster Master, downloads unless you choose another device.</p>
  ${r.websites.length?`<div class="col" style="gap:8px;margin-top:8px">${r.websites.map(w=>{const x=w.site,j=last(w.id),st=j?j.status:"";
   return `<div class="card" style="padding:12px"><div class="row between nowrap"><div class="row nowrap" style="gap:10px;min-width:0">${svg("globe",22)}<div style="min-width:0"><b class="ell" style="display:block">${esc(x.name)}</b><a class="xs ell" href="${esc(safeUrl(x.url))}" target="_blank" rel="noopener noreferrer" style="display:block">${esc(x.url)}</a></div></div>
    <div class="row nowrap" style="gap:6px">${canAny("files.transfer")?`<button class="btn sm pri" data-act="webOpenRun" data-arg="${esc(w.id)}" title="Open it in your browser and press Download on the pages you want">${svg("download",14)}Save now</button><button class="btn sm" data-act="webRun" data-arg="${esc(w.id)}" ${st==="running"||st==="queued"||st==="waiting"?"disabled":""} title="Download by itself, with this website's settings">In background</button><button class="btn sm icon ghost" data-act="webAssist" data-arg="${esc(w.id)}" ${st==="running"||st==="queued"||st==="waiting"?"disabled":""} aria-label="Open in a visible browser and save" title="Open in a visible browser: use the page yourself first (a check, an age question), then save it">${svg("eye",14)}</button><button class="btn sm icon ghost" data-act="webAdd" data-arg="${esc(w.id)}" aria-label="Edit" title="Edit">${svg("edit",14)}</button><button class="btn sm icon ghost danger" data-act="webDel" data-arg="${esc(w.id)}" aria-label="Remove" title="Remove">${svg("trash",14)}</button>`:""}</div></div>
    <p class="xs muted" style="margin-top:6px">Into ${esc(locLabel(x.dst))} · on ${esc(x.exec?nodeName(x.exec):mn)} · ${(x.depth??0)?(x.depth??0)+" links deep":"this page only"}, ${x.maxPages||500} pages and ${bytes((x.maxMb||4096)*1048576)} at most${x.subs?" · subdomains too":""}</p>
    ${j?webJobLine(j,x):""}</div>`}).join("")}</div>`
   :`<p class="small muted">None yet.</p>`}</details>`;
 if(wc.websList!==list){wc.websList=list;wc.innerHTML=list}
 const mw=document.querySelector(".mainwrap");if(mw&&again)mw.scrollTop=scroll;
 websitesNext(el,busy)}
// The page keeps itself current while it is open: a download can also start somewhere else (the
// browsing window, another device), and its copy is listed a moment after it finishes.
function websitesNext(el,busy){clearTimeout(S.webT);S.webT=setTimeout(()=>{if(!el.isConnected||S.view!=="backups"||S.sub!=="websites")return;if(document.hidden)websitesNext(el,busy);else websitesView(el)},busy?3000:5000)}
// the ad filters, at the top of the page: on/off, update, and your own lists
function webFiltersHTML(f){const edit=canAny("files.transfer"),on=f.on;
 return `<section class="card" style="padding:12px"><div class="row between"><div><b>Ad filters</b> <span class="pill${on?" acc":""}">${on?"On":"Off"}</span><div class="xs muted">${on?"Backups leave out ads and trackers.":"Backups keep ads and trackers."}</div></div>
  ${edit?`<div class="row" style="gap:6px"><button class="btn sm${on?"":" pri"}" data-act="webFilterOn" data-arg="${on?"off":"on"}" aria-pressed="${on}">${svg("power",14)}${on?"Turn filters off":"Turn filters on"}</button><button class="btn sm" data-act="webFilterUpdate">${svg("refresh",14)}Update lists</button><button class="btn sm" data-act="webFilterAdd">${svg("plus",14)}Add filter list</button></div>`:""}</div>
  <div class="col" style="gap:4px;margin-top:8px">${f.lists.map(l=>`<div class="row between nowrap" style="gap:8px"><span class="small ell" title="${esc(l.url||"")}">${esc(l.name)} <span class="xs muted">${l.url?(l.updated?"updated on this device "+esc(when(l.updated)):"downloads at the next backup"):"your own text"}${l.rules?" · "+l.rules+" rules":""}</span></span>${edit&&!l.builtin?`<button class="btn sm icon ghost danger" data-act="webFilterDel" data-arg="${esc(l.id)}" aria-label="Remove list" title="Remove list">${svg("trash",14)}</button>`:""}</div>`).join("")}</div></section>`}
const webFilterPost=b=>{const el=document.getElementById("wvl");if(el)el.dataset.wmeta="1";return api("/api/websites/filters","POST",b)};
ACT.webFilterOn=async a=>{try{await webFilterPost({action:a})}catch(e){toast(e.message,6000)}route()};
ACT.webFilterUpdate=async()=>{toast("Updating the lists…");try{const x=await webFilterPost({action:"update"});toast(x.failed&&x.failed.length?"Not updated: "+x.failed.join("; "):"Filter lists are up to date",x.failed&&x.failed.length?8000:3000)}catch(e){toast(e.message,6000)}route()};
ACT.webFilterDel=async a=>{const l=((S.webFilters||{}).lists||[]).find(x=>x.id===a);if(!l||!await confirmDo(`Remove the filter list <b>${esc(l.name)}</b>?`,"Remove",true))return;try{await webFilterPost({action:"remove",id:a})}catch(e){toast(e.message,6000)}route()};
ACT.webFilterAdd=async()=>{const r=await dialog({title:"Add a filter list",ok:"Check and add",
  body:`<p class="small muted">A list in Adblock Plus format, like EasyList. Give its address (it is then updated daily), or choose a file or paste the rules.</p>`,
  fields:[{key:"name",label:"Name (optional)",value:""},{key:"url",label:"List address",value:"",placeholder:"https://example.com/list.txt",wide:true},
   {type:"html",key:"file",html:`<label class="f">Or a file<input type="file" data-flfile accept=".txt,text/plain"></label>`},{key:"text",label:"Or the rules",type:"textarea",mono:true,value:"",placeholder:"||ads.example.com^",wide:true}],
  init:d=>{const inp=d.querySelector("[data-flfile]");inp.onchange=async()=>{const f=inp.files[0];if(!f)return;if(f.size>524288){toast("A file is 512 KB at most; give the list's address instead",6000);inp.value="";return}d.querySelector('[name="text"]').value=await f.text();const n=d.querySelector('[name="name"]');if(!n.value)n.value=f.name.replace(/\.txt$/i,"")}},
  onOk:async v=>{const url=v.url.trim(),text=(v.text||"").trim();if(!url&&!text)throw new Error("Give the list's address, a file, or its rules");
   const x=await webFilterPost({action:"add",name:v.name,url,text:url?"":text});toast(`Added: ${x.rules} rules${x.skipped?`, ${x.skipped} lines of a kind that is not used`:""}`,6000);return x}});
 if(r)route()};
// userscripts (1.0.7): Tampermonkey-style scripts run on the pages they name
function userScriptsHTML(u){const edit=canAny("scripts.edit");
 return `<section class="card" style="padding:12px"><div class="row between"><div><b>Userscripts</b> <span class="pill">${u.scripts.length}</span><div class="xs muted">Tampermonkey-style scripts, run on matching pages while a backup downloads through a browser.</div></div>
  ${edit?`<button class="btn sm" data-act="userScriptEdit">${svg("plus",14)}Add userscript</button>`:""}</div>
  <div class="col" style="gap:4px;margin-top:8px">${u.scripts.map(s=>`<div class="row between nowrap" style="gap:8px"><span class="small ell" title="${esc(s.match.join("\n"))}">${esc(s.name)} <span class="xs muted">${s.version?esc(s.version)+" · ":""}${esc(s.match.join(", "))}${s.viewer?" · also in saved copies":""}${s.on?"":" · off"}</span></span>${edit?`<span class="row nowrap" style="gap:4px"><button class="btn sm icon ghost" data-act="userScriptOn" data-arg="${esc(s.id)}" aria-pressed="${s.on}" aria-label="${s.on?"Turn off":"Turn on"}" title="${s.on?"Turn off":"Turn on"}"${s.on?' style="color:var(--accent)"':""}>${svg("power",14)}</button><button class="btn sm icon ghost" data-act="userScriptEdit" data-arg="${esc(s.id)}" aria-label="Edit" title="Edit">${svg("edit",14)}</button><button class="btn sm icon ghost danger" data-act="userScriptDel" data-arg="${esc(s.id)}" aria-label="Remove" title="Remove">${svg("trash",14)}</button></span>`:""}</div>`).join("")}</div></section>`}
const userScriptPost=b=>{const el=document.getElementById("wvl");if(el)el.dataset.wmeta="1";return api("/api/websites/userscripts","POST",b)};
const userScriptByID=id=>((S.userScripts||{}).scripts||[]).find(x=>x.id===id);
ACT.userScriptOn=async a=>{const s=userScriptByID(a);if(!s)return;try{await userScriptPost({action:s.on?"off":"on",id:a})}catch(e){toast(e.message,6000)}route()};
ACT.userScriptDel=async a=>{const s=userScriptByID(a);if(!s||!await confirmDo(`Remove the userscript <b>${esc(s.name)}</b>?`,"Remove",true))return;try{await userScriptPost({action:"remove",id:a})}catch(e){toast(e.message,6000)}route()};
ACT.userScriptEdit=async a=>{const s=a?userScriptByID(a):null;
 const r=await dialog({title:s?"Edit userscript":"Add a userscript",ok:"Save",
  body:`<p class="small muted">Paste a Tampermonkey-style script or choose its .user.js file. Its @match and @include lines decide the pages. Add only scripts you trust: they run with the page's sign-ins.</p>`,
  fields:[{type:"html",key:"file",html:`<label class="f">File<input type="file" data-usfile accept=".js,text/javascript"></label>`},
   {key:"code",label:"Script",type:"textarea",mono:true,value:s?s.code:"",placeholder:"// ==UserScript==\n// @name  My script\n// @match https://example.com/*\n// ==/UserScript==",wide:true},
   {key:"viewer",label:"Also run when viewing saved copies",type:"check",value:!!(s&&s.viewer)}],
  init:d=>{const inp=d.querySelector("[data-usfile]");inp.onchange=async()=>{const f=inp.files[0];if(!f)return;if(f.size>262144){toast("A userscript is 256 KB at most",6000);inp.value="";return}d.querySelector('[name="code"]').value=await f.text()}},
  onOk:async v=>{if(!v.code.trim())throw new Error("Paste the script or choose its file");return userScriptPost({action:"save",id:a||"",code:v.code,viewer:!!v.viewer})}});
 if(r)route()};
ACT.webOpen=a=>{const loc=String(a||"").split("/").filter(Boolean).join("/");F.panes[0].loc=loc;F.single=true;if(typeof XF!=="undefined")XF.pending={loc,single:true};go("files")};
ACT.webDel=async a=>{const w=(S.websites||[]).find(x=>x.id===a);if(!w||!await confirmDo(`Remove <b>${esc(w.site.name)}</b> from the list? Copies already saved stay.`,"Remove",true))return;await api("/api/websites?id="+encodeURIComponent(a),"DELETE");route()};
// the wizard: the address, where to keep it, then (optionally) how much of it
// Shown once per account, before its first website download. Nothing is blocked.
async function webNotice(){if(S.prefs&&S.prefs.webNotice)return true;
 if(!await dialog({title:"Before you download from websites",ok:"I understand",body:`<p class="small">Action Tunnel is a tool that saves what you point it at. You choose what to download, and <b>you are responsible for having the right to do it</b>, including under copyright law and the website's own terms.</p><p class="small muted">Downloading some content may be against those terms or illegal where you are. The makers of Action Tunnel accept no liability for how it is used.</p>`}))return false;
 S.prefs=S.prefs||{};S.prefs.webNotice=1;savePrefs();return true}
ACT.webAdd=async a=>{if(!a&&!await webNotice())return;const w=a?((S.websites||[]).find(x=>x.id===a)||{}).site:null;if(!F.roots)try{F.roots=await api("/api/fs/roots")}catch(e){toast(e.message);return}
 const x=w||{url:"https://",depth:0,maxPages:500,maxMb:4096,exec:""},mn=nodeName(roleId("websites"));let defRoot=x.dst||"";
 if(!defRoot){const m=F.roots.nodes.find(n=>n.id===roleId("websites")&&n.folders.length)||F.roots.nodes.find(n=>n.folders.length);defRoot=m?`n/${m.id}/${m.folders[0]}`:""}
 const rootOf=l=>l.split("/").slice(0,l.startsWith("n/")?3:2).join("/"),subOf=l=>l.split("/").slice(l.startsWith("n/")?3:2).join("/");
 const r=await dialog({title:a?"Edit website":"Add a website",ok:a?"Save":"Save and download now",
  body:`<p class="small muted">Step 1: the address. Step 2: where the copy goes (by default on ${esc(mn)}, the Cluster Master, which also does the downloading).</p>`,
  fields:[{key:"url",label:"Website address",value:x.url,required:true,placeholder:"https://example.com/"},{key:"name",label:"Name in the list (optional)",value:x.name||""},
   {key:"root",label:"Save on",type:"select",value:rootOf(defRoot),options:[]},{key:"sub",label:"Folder in it",browse:{base:"f_root"},value:defRoot?subOf(defRoot)||"Website backups":"Website backups"},
   {key:"exec",label:"Download with",type:"select",value:x.exec||"",options:[["",mn+" (runs website downloads; a PC with a browser when it has none)"]].concat(S.site.nodes.filter(n=>n.id!==roleId("websites")).map(n=>[n.id,n.name]))},
   {key:"depth",label:"Links to follow from the first page (0 = only that page)",type:"number",value:x.depth??0,min:0,max:20},{key:"maxPages",label:"Pages at most",type:"number",value:x.maxPages||500,min:1,max:20000},
   {key:"maxMb",label:"Size at most (MB)",type:"number",value:x.maxMb||4096,min:10,max:200000},{key:"subs",label:"Also pages on its subdomains (blog.example.com…)",type:"check",value:!!x.subs},
   {key:"browser",label:"Download through a hidden browser (Edge or Chrome), so the site sees an ordinary visitor and its players reveal their video links",type:"check",value:!x.direct},
   {key:"ads",label:"Block ads and trackers on this website (with the ad filters above the list)",type:"check",value:!x.noAdblock},
   {key:"vids",label:"Save the videos on its pages, also ones its player loads from other servers (CDNs)",type:"check",value:!x.noVideos},{key:"allq",label:"Every quality of streamed videos (otherwise only the best)",type:"check",value:!!x.allQualities},
   {key:"allc",label:"All comments of saved videos (can be slow). Off: only the comments the page had loaded",type:"check",value:!!x.allComments}],
  init:d=>{d.querySelector('[name="root"]').innerHTML=rootOptions(rootOf(defRoot)||"")},
  onOk:async v=>{let u=v.url.trim();if(!/^https?:\/\//i.test(u))u="https://"+u;const dst=[v.root,v.sub.trim().replace(/^\/+|\/+$/g,"")].filter(Boolean).join("/");
   const rec={url:u,name:v.name.trim(),dst,exec:v.exec,depth:+v.depth,maxPages:+v.maxPages,maxMb:+v.maxMb,subs:!!v.subs,noVideos:!v.vids,allQualities:!!v.allq,allComments:!!v.allc,direct:!v.browser,noAdblock:!v.ads};
   const s=await api("/api/websites","POST",Object.assign({id:a||""},rec));return {id:s.id,rec}}});
 if(!r)return;if(!a)await webStart(r.id,r.rec);else route()};
// Browse and download (1.0.7): the main way to save a page. The window opens on the computer
// this page is on; elsewhere (a phone, another device's page) the background download is used.
const browseInfo=async()=>{try{return await api("/api/webbrowse")}catch(e){return {available:false,reason:e.message,browsers:[]}}};
const wbLast=()=>{try{return JSON.parse(localStorage.getItem("at_webbrowse")||"{}")}catch(e){return {}}};
// Offered once, before the first browsing window (ticked); the answer is kept with the account.
// After that it comes up only when a video fails for want of a sign-in.
const webSignIn=()=>!(S.prefs&&S.prefs.webSignIn===false);
async function webAskSignIn(){if(S.prefs&&S.prefs.webSignIn!==undefined)return true;let on=true;
 if(!await dialog({title:"Videos that need your sign-in",ok:"Continue",fields:[{key:"signIn",label:"Use my sign-in from the browsing window for videos (recommended). Only that site's cookies are used. A site may act against an account used for downloading.",type:"check",value:true}],onOk:async v=>{on=!!v.signIn;return true}}))return false;
 S.prefs=S.prefs||{};S.prefs.webSignIn=on;savePrefs();return true}
async function webBrowseGo(browser,dst,url){try{await api("/api/webbrowse","POST",{browser,dst,url,signIn:webSignIn()});toast("The browser is open. Press Download on any page you want to keep.",6000)}catch(e){toast(e.message,8000)}}
ACT.webOpenRun=async a=>{const w=(S.websites||[]).find(x=>x.id===a);if(!w||!await webNotice())return;const i=await browseInfo();
 if(i.available&&!await webAskSignIn())return;
 if(!i.available){toast("Downloading in the background: "+i.reason,6000);return webStart(a,w.site)}
 const last=wbLast().browser;await webBrowseGo(i.browsers.some(b=>b.id===last)?last:"",w.site.dst,w.site.url)};
ACT.webBrowse=async()=>{if(!await webNotice())return;const i=await browseInfo();
 if(i.available&&!await webAskSignIn())return;
 if(!i.available){await dialog({title:"Browse and download",cancel:"Close",body:`<p class="small">This opens a browser on the computer you are using: ${esc(i.reason)}.</p><p class="small muted">Open Action Tunnel on a Windows PC with Edge or Chrome, or use <b>Add a website</b> to download in the background.</p>`});return}
 if(!F.roots)try{F.roots=await api("/api/fs/roots")}catch(e){toast(e.message);return}
 // 1.0.7: it starts where the website backups already go (the list's folder), else the folder
 // "Add a website" offers: "Website backups" on the Cluster Master
 let sites=S.websites;if(!sites)try{sites=(await api("/api/websites")).websites}catch(e){}
 const used=((sites||[]).find(w=>w.site.dst)||{}).site,m=F.roots.nodes.find(n=>n.id===roleId("websites")&&n.folders.length)||F.roots.nodes.find(n=>n.folders.length);
 const def=used?used.dst:m?`n/${m.id}/${pickFolder(m)}/Website backups`:"";
 const last=wbLast();let dst=def;
 await dialog({title:"Browse and download",ok:"Open browser",
  body:`<p class="small muted">Browse as usual and press <b>Download this page</b> on anything you want to keep. Each one is saved as you see it, as its own transfer, and you can browse on meanwhile.</p>`,
  fields:[{key:"browser",label:"Browser",type:"select",value:last.browser||i.browsers[0].id,options:i.browsers.map(b=>[b.id,b.name])},{key:"url",label:"Start at (optional)",value:""}],
  init:d=>{const f=document.createElement("label");f.className="f";f.style.marginTop="10px";
   f.innerHTML=`Saves in folder<span class="row nowrap" style="gap:6px"><input type="text" readonly class="grow" data-dst><button type="button" class="btn" data-pick>${svg("folder",14)} Browse…</button></span>`;
   d.querySelector("#dform").appendChild(f);const inp=f.querySelector("[data-dst]");
   const show=()=>{inp.value=xfLocText(F.roots,dst);inp.title=inp.value};show();
   f.querySelector("[data-pick]").onclick=async e=>{e.preventDefault();const v=await xfFolderDialog(F.roots,dst);if(v){dst=v;show()}}},
  onOk:async v=>{if(!dst)throw new Error("Choose the folder to save in with Browse");
   await api("/api/webbrowse","POST",{browser:v.browser,dst,url:v.url.trim(),signIn:webSignIn()});
   try{localStorage.setItem("at_webbrowse",JSON.stringify({browser:v.browser}))}catch(e){}return true}})};
ACT.webRun=a=>{const w=(S.websites||[]).find(x=>x.id===a);if(w)webStart(a,w.site)};
// runs it; when the Cluster Master cannot get the site, offers to download from this device
// visible (1.0.3): the page opens in a browser the person sees and can use; it is saved when they say so
async function webStart(id,x,exec,visible){if(!await webNotice())return;let j;if(visible){x=Object.assign({},x,{direct:false});if(!exec&&x.exec&&!hasCap(nodeById(x.exec),"browser"))x=Object.assign(x,{exec:""})}try{j=await api("/api/jobs","POST",{mode:"website",src:[x.url],dst:x.dst,depth:x.depth,maxPages:x.maxPages,maxMb:x.maxMb,subs:!!x.subs,noVideos:!!x.noVideos,allQualities:!!x.allQualities,allComments:!!x.allComments,direct:!!x.direct,noAdblock:!!x.noAdblock,assist:!!visible,website:id,exec:exec||x.exec||"",wake:true,client:S.cid||"",name:"Website "+(x.name||x.url)})}catch(e){toast(e.message,6000);return}
 toast("Saving "+(x.name||x.url)+" on "+j.nodeName+"…",5000);route();
 const t0=Date.now(),poll=async()=>{let l;try{l=(await api("/api/jobs")).jobs}catch(e){return}const k=l.find(y=>y.id===j.id);if(!k)return;
  if(!k.finished){if(k.status==="attention"&&k.attention&&k.attention.kind==="human")maybeOpenHumanCheck(k);if(Date.now()-t0<6*3600e3)setTimeout(poll,3000);return}
  if(k.status==="done"){toast(`${x.name||x.url} saved: ${k.filesDone} files, ${bytes(k.done)}`,7000);return}
  if(k.status!=="failed")return;
  if(k.gate&&k.gate.hard&&!visible){if(await dialog({title:webGateText(k.gate).title,ok:"Open in a visible browser",cancel:"Close",body:`<p>${esc(k.error||"")}</p><p class="small">${esc(webGateText(k.gate).how)}</p>`}))webStart(id,x,"",true);return}
  const here=S.me.node;if(k.node!==here&&nodeById(here)){
   if(await dialog({title:"Download from this device instead?",ok:"Download from "+nodeName(here),body:`<p>${esc(nodeName(k.node))} could not save <b>${esc(x.name||x.url)}</b>:</p><p class="small crit">${esc(k.error||"")}</p><p class="small">Some sites refuse other networks or automatic downloads. ${esc(nodeName(here))}, the device you are using, can try instead; the copy still goes to ${esc(locLabel(x.dst))}.</p>`}))webStart(id,x,here)}
  else dialog({title:"The website could not be saved",cancel:"Close",body:`<p class="small crit">${esc(k.error||"")}</p>`})};
 setTimeout(poll,3000)}

// 1.0.3: a page that wanted something before it showed itself
function webGateText(g){let h="This page";try{h=new URL(g.url).host}catch(e){}
 const how="Action Tunnel can open it in a real browser window that you see and use here. Answer what it asks, then press Save this page.";
 return {human:{title:h+" checks for a person",how},script:{title:h+" runs a verification script",how:how+" Most of these scripts let a real browser through without asking anything."},age:{title:h+" asks for your age",how},consent:{title:h+" wants an answer first",how},refused:{title:h+" refuses direct downloads",how}}[g.kind]||{title:h+" could not be saved",how}}
ACT.webAssist=a=>{const w=(S.websites||[]).find(x=>x.id===a);if(w)webStart(a,w.site,"",true)};
// one line per website: what its last download did, its rate, and why things were skipped
function webJobLine(j,x){const st=j.status,run=!j.finished,rs=Object.entries(j.reasons||{}).sort((a,b)=>b[1]-a[1]);
 const isHuman=run&&j.attention&&j.attention.kind==="human";
 const why=rs.length?`<details class="xs" style="margin-top:4px"><summary class="muted">${j.skipped} skipped: ${esc(rs.slice(0,2).map(([k,n])=>n+" "+k).join(", "))}${rs.length>2?"…":""}</summary>
  <ul style="margin:6px 0 0 16px">${rs.map(([k,n])=>`<li><b class="num">${n}</b> ${esc(k)}</li>`).join("")}</ul>${(j.skipLog||[]).length?`<div class="mono xs muted" style="max-height:140px;overflow:auto;margin-top:6px">${j.skipLog.slice().reverse().map(l=>esc(l)).join("<br>")}</div>`:""}</details>`:"";
 const inst=run&&j.attention&&j.attention.kind==="install"?`<div class="banner warn" style="margin-top:6px"><div class="grow"><b>${esc(j.attention.msg)}</b></div>${installBtns(j)}</div>`:"";
 const note=j.note?`<p class="small warn" style="margin-top:4px">${esc(j.note)}</p>`:"";
 const head=st==="done"?`Saved ${ago(j.finished)} · ${j.filesDone} files · ${bytes(j.done)}`:st==="failed"?"Failed: "+esc(j.error||""):st==="canceled"?"Canceled":
  `${esc(cap(st))} on ${esc(j.nodeName)} · ${j.filesDone} saved of ${j.files} found · ${xferNums(j)}${j.speed>0?` · <b>${fmtRate(j.speed)}</b>${xferLeft(j)}`:j.phase==="joining"?" · joining the video's pieces":run&&st==="running"?" · waiting for the site…":""}`;
 const hc=isHuman?`<div class="banner warn" style="margin-top:6px"><div class="grow"><b>${esc(j.attention.msg)}</b></div><button class="btn sm pri" data-act="webHuman" data-id="${esc(j.id)}" data-node="${esc(j.node||"")}" data-url="${esc(j.attention.url||"")}" data-nodename="${esc(j.nodeName||"")}">${j.attention.gate==="assist"?"Show the page":"Open the page"}</button></div>`:"";
 const gt=!run&&j.gate&&canAny("files.transfer")?`<div class="banner warn" style="margin-top:6px"><div class="grow"><b>${esc(webGateText(j.gate).title)}</b>${j.gate.hard?"":`<p class="xs">The page was saved with that question over it. If something is missing from the copy, open the page yourself and save it from there.</p>`}</div><button class="btn sm ${j.gate.hard?"pri":""}" data-act="webAssist" data-arg="${esc(j.website||"")}">Open in a visible browser</button></div>`:"";
 const si=!run&&j.needSignIn&&canAny("files.transfer")?`<div class="banner warn" style="margin-top:6px"><div class="grow"><b>This video needs your sign-in.</b><p class="xs">Open the page in the browsing window, sign in there, then press Download.</p></div><button class="btn sm pri" data-act="webOpenRun" data-arg="${esc(j.website||"")}">Open the page</button></div>`:"";
 return `<div class="small" style="margin-top:4px">${hc}${inst}${gt}${si}<div class="row between"><span class="${st==="failed"?"crit":st==="done"?"good":isHuman?"warn":"acc"}">${head}</span><span class="row nowrap" style="gap:4px">${run?`<button class="btn sm ghost" data-act="jobact" data-arg="cancel" data-id="${esc(j.id)}" data-node="${esc(j.node||"")}">Cancel</button>`:""}${st==="done"?`<button class="btn sm ghost" data-act="webOpen" data-arg="${esc(x.dst)}">Show in Files</button>`:""}</span></div>
  ${run&&!isHuman?barHTML(xferPct(j),100,101):""}${run&&j.current&&!isHuman?`<p class="xs muted ell" title="${esc(j.current)}">${esc(j.current)}</p>`:""}${note}${why}</div>`}
// yt-dlp is offered where a download waits for it: Install puts it on the downloading device
const installBtns=j=>`<button class="btn sm pri" data-act="webToolInstall" data-node="${esc(j.node||"")}">Install yt-dlp</button><button class="btn sm" data-act="jobans" data-arg="skip" data-id="${esc(j.id)}" data-node="${esc(j.node||"")}" data-item="">Skip the video</button>`;
ACT.webToolInstall=async(a,b)=>{b.disabled=true;b.textContent="Installing…";try{await api("/api/deps/install","POST",{id:"ytdlp"},b.dataset.node||undefined);toast("Installing yt-dlp. The download carries on when it is ready.",5000)}catch(e){b.disabled=false;b.textContent="Install yt-dlp";toast(e.message,8000)}};

// ---- interactive human check modal (shown to the user making the request) ----
const HC_CLOSED=new Set();let HC_OPEN="";
function hcEnsureCSS(){if(document.getElementById("hccss"))return;const st=document.createElement("style");st.id="hccss";
 st.textContent=`dialog.hcdlg{max-width:min(96vw,1080px);width:min(96vw,960px);padding:0}
 .hcwrap{position:relative;background:#111;border:1px solid var(--line);border-radius:8px;overflow:hidden;min-height:240px;display:flex;align-items:center;justify-content:center}
 .hcimg{display:block;width:100%;height:auto;max-height:68vh;object-fit:contain;cursor:pointer;user-select:none;-webkit-user-drag:none;touch-action:manipulation}
 .hcbar{display:flex;flex-wrap:wrap;gap:6px;align-items:center;margin-top:8px}
 .hcbar input[type="text"]{flex:1;min-width:140px}`;
 document.head.appendChild(st)}
function maybeOpenHumanCheck(j){if(!j||!j.attention||j.attention.kind!=="human"||j.finished)return;
 const key=j.id+"|"+(j.attention.url||"");
 if(HC_OPEN===j.id||HC_CLOSED.has(key))return;
 openHumanCheck(j.id,j.node||"",j.attention.url||"",j.nodeName||"",j.attention.gate||"")}
ACT.webHuman=(a,b)=>{openHumanCheck(b.dataset.id,b.dataset.node||"",b.dataset.url||"",b.dataset.nodename||"")};
function openHumanCheck(jobId,nodeId,siteUrl,nodeNameStr,gate){const free=gate==="assist",HT=free?"Website":"Human check";if(!jobId)return;
 hcEnsureCSS();
 const old=document.querySelector("dialog.hcdlg");if(old){old._stop&&old._stop();old.remove()}
 HC_OPEN=jobId;
 const key=jobId+"|"+(siteUrl||"");
 let host="";try{host=new URL(siteUrl).host}catch(e){host=siteUrl||"the website"}
 const d=document.createElement("dialog");d.className="hcdlg";
 d.innerHTML=`<div class="dh"><div style="min-width:0"><h3 class="ell">${HT} · ${esc(host)}</h3><span class="xs muted ell" style="display:block">${free?"This is the page in a browser":"Answer what the page asks to continue the backup"}${nodeNameStr?" on "+esc(nodeNameStr):""}. Click, scroll and type in it here</span></div><button class="btn icon ghost" data-hcx aria-label="Close">${svg("x")}</button></div>
  <div class="db"><div class="hcwrap"><img class="hcimg hide" alt="Browser check view" draggable="false"><p class="small muted" data-hcwait>Loading browser view…</p></div>
  <p class="small muted" data-hcstat style="margin-top:8px">Waiting for you…</p>
  <form class="hcbar" data-hcform><input type="text" data-hctxt placeholder="Type text here if asked, then Send" maxlength="256" autocomplete="off"><button class="btn sm" type="submit">Send text</button><button class="btn sm" type="button" data-hcbtn="reload">${svg("refresh",14)}Reload</button></form></div>
  <div class="df"><button class="btn sm danger" type="button" data-hccancel>Cancel backup</button><span class="grow"></span><button class="btn" type="button" data-hcx>Close (keep waiting)</button><button class="btn pri" type="button" data-hccont title="Save the page as it is now">Save this page</button></div>`;
 document.body.appendChild(d);
 const img=d.querySelector(".hcimg"),waitEl=d.querySelector("[data-hcwait]"),statEl=d.querySelector("[data-hcstat]");
 let alive=true,timer=0,busySend=false;
 const stop=(markClosed)=>{if(!alive)return;alive=false;clearTimeout(timer);if(HC_OPEN===jobId)HC_OPEN="";if(markClosed)HC_CLOSED.add(key);if(d.open)d.close();d.remove()};
 d._stop=()=>stop(false);
 const qUrl="/api/websites/human?id="+encodeURIComponent(jobId);
 const act=async body=>{if(!alive)return;try{await api("/api/websites/human","POST",Object.assign({id:jobId},body),nodeId||undefined);setTimeout(()=>alive&&poll(),180)}catch(e){if(alive)statEl.textContent=e.message}};
 const poll=async()=>{if(!alive)return;
  try{const r=await api(qUrl,undefined,undefined,nodeId||undefined);if(!alive)return;
   if(!r.active){statEl.textContent=r.passed?"Continuing the backup…":"The browser window was closed.";
    if(r.passed){HC_CLOSED.delete(key);toast("Continuing the backup",4000)}
    setTimeout(()=>stop(false),r.passed?900:400);return}
   if(r.frame){img.src=r.frame;img.classList.remove("hide");waitEl.classList.add("hide")}
   else if(r.error){statEl.textContent="Waiting for browser view… ("+r.error+")"}
   if(r.url&&r.url!==siteUrl){siteUrl=r.url;try{d.querySelector("h3").textContent=HT+" · "+new URL(r.url).host}catch(e){}}
   if(!r.error)statEl.textContent=free?"When the page looks right, press Save this page.":"The backup continues by itself once the page lets you in. If it does not, press Save this page."}
  catch(e){if(alive)statEl.textContent=e.message}
  if(alive)timer=setTimeout(poll,450)};
 const normXY=e=>{const rect=img.getBoundingClientRect();if(!rect.width||!rect.height)return null;
  const natW=img.naturalWidth||rect.width,natH=img.naturalHeight||rect.height;
  const imgRatio=natW/natH,boxRatio=rect.width/rect.height;
  let drawW=rect.width,drawH=rect.height,offX=0,offY=0;
  if(imgRatio>boxRatio){drawH=rect.width/imgRatio;offY=(rect.height-drawH)/2}else{drawW=rect.height*imgRatio;offX=(rect.width-drawW)/2}
  const x=(e.clientX-rect.left-offX)/drawW,y=(e.clientY-rect.top-offY)/drawH;
  if(x<0||x>1||y<0||y>1)return null;return {x,y}};
 img.addEventListener("click",e=>{if(busySend)return;const pt=normXY(e);if(!pt)return;
  busySend=true;act({action:"click",x:pt.x,y:pt.y,button:"left",clickCount:1}).finally(()=>{busySend=false})});
 img.addEventListener("wheel",e=>{e.preventDefault();const pt=normXY(e);if(!pt)return;
  act({action:"wheel",x:pt.x,y:pt.y,dx:e.deltaX,dy:e.deltaY})},{passive:false});
 d.addEventListener("keydown",e=>{if(e.target&&(e.target.tagName==="INPUT"||e.target.tagName==="TEXTAREA"))return;
  if(["Enter","Tab","Backspace","Escape"," ","ArrowUp","ArrowDown","ArrowLeft","ArrowRight"].includes(e.key)){e.preventDefault();act({action:"key",key:e.key,code:e.code,vk:e.keyCode||0})}});
 d.querySelector("[data-hcform]").onsubmit=e=>{e.preventDefault();const inp=d.querySelector("[data-hctxt]"),v=inp.value;if(!v)return;inp.value="";act({action:"text",text:v})};
 d.querySelector('[data-hcbtn="reload"]').onclick=()=>act({action:"reload"});
 d.querySelector("[data-hccont]").onclick=()=>act({action:"continue"});
 d.querySelector("[data-hccancel]").onclick=async()=>{if(!await confirmDo("Cancel this website backup?","Cancel backup",true))return;
  try{await api("/api/jobs/action","POST",{id:jobId,node:nodeId||"",action:"cancel"});toast("Backup canceled");stop(true)}catch(e){toast(e.message)}};
 d.querySelectorAll("[data-hcx]").forEach(b=>b.onclick=()=>stop(true));
 d.addEventListener("cancel",e=>{e.preventDefault();stop(true)});
 d.showModal();poll()}

// ---- saved copies: a gallery with each site's picture and title, as tiles or a list ----
const WC={tickets:{}};
function webCardHTML({id,copy:c}){const sig=`${c.saved}:${c.files}:${c.bytes}:${c.videos||0}`;
 return `<div class="wc" data-wc="${esc(id)}" data-sig="${esc(sig)}"><button class="wcthumb" data-act="wcView" data-arg="${esc(id)}" title="View ${esc(c.title)}" aria-label="View ${esc(c.title)}"><span class="wcph">${svg("globe",28)}</span></button>
   <div class="wcmeta"><b class="ell" title="${esc(c.title)}">${esc(c.title)}</b><span class="xs muted ell">${esc(c.url)}</span><span class="xs muted">${day(c.saved)} · ${c.files} files · ${bytes(c.bytes)}${c.videos?` · ${c.videos} video${c.videos>1?"s":""}`:""}</span></div>
   <div class="row nowrap wcbtn" style="gap:4px"><button class="btn sm" data-act="wcView" data-arg="${esc(id)}" title="View it here">${svg("eye",14)}View</button>${c.videos?`<button class="btn sm icon ghost" data-act="wcVideos" data-arg="${esc(id)}" title="Videos found on this site" aria-label="Videos">${svg("play",14)}</button>`:""}<button class="btn sm icon ghost" data-act="wcOpen" data-arg="${esc(id)}" title="Pop out" aria-label="Pop out">${svg("popout",14)}</button><button class="btn sm icon ghost" data-act="webOpen" data-arg="${esc(c.loc)}" title="Show in Files" aria-label="Show in Files">${svg("folder",14)}</button>${canAny("files.transfer")?`<button class="btn sm icon ghost danger" data-act="wcDel" data-arg="${esc(id)}" title="Delete this copy and its files" aria-label="Delete">${svg("trash",14)}</button>`:""}</div></div>`}
function webGallery(copies){if(!copies.length)return"";const mode=(S.prefs.wcMode||"tiles");
 const l=copies.slice().sort((a,b)=>b.copy.saved-a.copy.saved);
 return `<section class="card wcsec"><div class="row between"><div><h3>Saved copies</h3><p class="small muted">View a copy here, or pop it out into a window of its own. It works without the internet; links to pages that are not in the copy show a <b class="crit">✕</b>.</p></div>
  <div class="seg" role="group" aria-label="Show as"><button class="btn sm ${mode==="tiles"?"pri":"ghost"}" data-act="wcMode" data-arg="tiles" aria-pressed="${mode==="tiles"}">${svg("tiles",14)}Tiles</button><button class="btn sm ${mode==="list"?"pri":"ghost"}" data-act="wcMode" data-arg="list" aria-pressed="${mode==="list"}">${svg("tasks",14)}List</button></div></div>
  <div class="wcgal ${mode}">${l.map(webCardHTML).join("")}</div></section>`}
// a live, script-free picture of the saved first page
async function wcTicket(id){const t=WC.tickets[id];if(t&&t.at>Date.now()-6*3600e3)return t;const r=await api("/api/webcopies/open","POST",{id});WC.tickets[id]={url:r.url,title:r.title,at:Date.now()};return WC.tickets[id]}
function fillThumbs(root){root.querySelectorAll(".wc").forEach(async w=>{const b=w.querySelector(".wcthumb");if(b.dataset.done)return;b.dataset.done="1";
 try{const t=await wcTicket(w.dataset.wc);const f=document.createElement("iframe");f.setAttribute("sandbox","");f.setAttribute("loading","lazy");f.setAttribute("tabindex","-1");f.setAttribute("aria-hidden","true");f.src=t.url;f.onload=()=>b.classList.add("loaded");b.appendChild(f)}catch(e){}})}
function keepThumbs(from,to){from.querySelectorAll(".wc").forEach(w=>{const n=to.querySelector(`.wc[data-wc="${CSS.escape(w.dataset.wc)}"] .wcthumb`),o=w.querySelector(".wcthumb");if(n&&o&&o.dataset.done)n.replaceWith(o)})}
ACT.wcMode=async a=>{S.prefs.wcMode=a;const g=document.querySelector(".wcgal");if(g){g.classList.toggle("tiles",a==="tiles");g.classList.toggle("list",a==="list");document.querySelectorAll('[data-act="wcMode"]').forEach(b=>{const on=b.dataset.arg===a;b.className="btn sm "+(on?"pri":"ghost");b.setAttribute("aria-pressed",on)})}savePrefs()};
ACT.wcOpen=a=>{ACT.wcClose();ACT.popOut("site/"+a)};
// 0.9.3: the copy's list of videos (Videos.html, next to its first page)
ACT.wcVideos=async a=>{await ACT.wcView(a);const f=document.querySelector("#wcview iframe");if(!f)return;try{const t=await wcTicket(a);f.src=t.url.split("/").slice(0,3).join("/")+"/Videos.html"}catch(e){toast(e.message)}};
// 0.7.3: the copy inside this page (in a frame), with the same buttons as the pop-out
ACT.wcView=async a=>{const host=document.getElementById("wcview");if(!host){ACT.wcOpen(a);return}const c=(S.webcopies||[]).find(x=>x.id===a);
 webCopyCleanup();
 host.innerHTML=`<section class="card wcv"><div class="row between nowrap"><div class="row nowrap" style="gap:8px;min-width:0">${svg("globe",18)}<b class="ell">${esc(c?c.copy.title:"Saved copy")}</b></div><span class="spin"></span></div></section>`;
 let t;try{t=await api("/api/webcopies/open","POST",{id:a});WC.tickets[a]={url:t.url,title:t.title,at:Date.now()}}catch(e){host.innerHTML=`<section class="card wcv"><p class="crit small">${esc(e.message)}</p><button class="btn sm" data-act="wcClose">Close</button></section>`;return}
 host.dataset.id=a;
 host.innerHTML=`<section class="card wcv"><div class="row between nowrap wcvbar" style="gap:8px"><div class="row nowrap" style="gap:8px;min-width:0">${svg("globe",18)}<div style="min-width:0"><b class="ell" style="display:block">${esc(t.title||(c&&c.copy.title)||"Saved copy")}</b>${c?`<span class="xs muted ell" style="display:block">Saved ${day(c.copy.saved)} from ${esc(c.copy.url)}</span>`:""}</div></div>
   <div class="row nowrap" style="gap:4px;flex:none"><span class="row nowrap" data-wctools style="gap:2px"></span><button class="btn sm icon ghost" data-act="wcNav" data-arg="back" title="Back" aria-label="Back">${svg("back",16)}</button><button class="btn sm icon ghost" data-act="wcNav" data-arg="home" title="First page" aria-label="First page">${svg("home",16)}</button><button class="btn sm icon ghost" data-act="wcOpen" data-arg="${esc(a)}" title="Pop out" aria-label="Pop out">${svg("popout",16)}</button><button class="btn sm icon ghost" data-act="wcClose" title="Close" aria-label="Close">${svg("x",16)}</button></div></div>
  <div class="wcvframe"><iframe src="${esc(safeUrl(t.url))}" title="${esc(t.title||"Saved copy")}" sandbox="${webCopySandbox(!!t.allowPopups)}" allowfullscreen></iframe></div>
  <p class="xs muted" data-svstat>Links that are not in this copy do nothing.</p></section>`;
 const f=host.querySelector("iframe"),stat=host.querySelector("[data-svstat]");
 webCopyMountViewer({id:a,t,frame:f,stat,toolsSlot:()=>host.querySelector("[data-wctools]"),btnCls:"btn sm icon ghost"});
 host.scrollIntoView({block:"start",behavior:"smooth"})};
ACT.wcNav=a=>{const host=document.getElementById("wcview"),f=host&&host.querySelector("iframe");if(!f)return;if(a==="home"){const t=WC.tickets[host.dataset.id];if(t)f.src=safeUrl(t.url)}else{try{f.contentWindow.history.back()}catch(_){}}};
ACT.wcClose=()=>{webCopyCleanup();const host=document.getElementById("wcview");if(host){host.innerHTML="";delete host.dataset.id}};
ACT.wcDel=async a=>{const c=(S.webcopies||[]).find(x=>x.id===a);if(!c)return;
 // 0.7.4: deleting a saved copy deletes its folder on disk too (unless unticked)
 const r=await dialog({title:"Delete "+c.copy.title,ok:"Delete",okDanger:true,body:`<p class="small">Delete the saved copy of <b>${esc(c.copy.title)}</b> from ${day(c.copy.saved)}?</p>`,
  fields:[{key:"files",label:`Also delete its files in ${locLabel(c.copy.loc)} (${c.copy.files} files, ${bytes(c.copy.bytes)}). This cannot be undone.`,type:"check",value:true}]});
 if(!r)return;
 if(r.files){try{await api("/api/fs/op","POST",{op:"delete",loc:c.copy.loc})}catch(e){if(!/not found|no such|cannot find/i.test(e.message)){toast("The files could not be deleted: "+e.message,8000);return}}}
 await api("/api/webcopies?id="+encodeURIComponent(a),"DELETE");toast(r.files?"Deleted, with its files":"Removed from the list; the files stay");
 // only that card goes: drawing the page again would reload every other copy's picture
 S.webcopies=(S.webcopies||[]).filter(x=>x.id!==a);const card=document.querySelector(`.wc[data-wc="${CSS.escape(a)}"]`);
 if(!card||!S.webcopies.length){route();return}
 const host=document.getElementById("wcview");if(host&&host.dataset.id===a)ACT.wcClose();card.remove()};

ACT.chatJP=(v,t)=>{CH.showJP=t&&t.type==="checkbox"?t.checked:!CH.showJP;try{localStorage.setItem("at_chatjp",CH.showJP?"1":"0")}catch(e){}const b=$("#chjp");if(b!==NOWHERE)b.checked=CH.showJP;chatDraw()};
IC.clip='<path d="M21 11l-8.5 8.5a5 5 0 0 1-7-7L14 4a3.5 3.5 0 0 1 5 5l-8.5 8.5a2 2 0 0 1-3-3L15 7"/>';
ACT.chatFile=()=>{const i=document.createElement("input");i.type="file";i.multiple=true;i.onchange=()=>[...i.files].forEach(chatUpload);i.click()};
// a file for the channel (0.7.1): uploaded to the Cluster Master, shown to everyone; IRC programs get a DCC offer
function chatUpload(f){if(f.size>4*1024**3){toast(f.name+" is too large (4 GB at most)");return}
 const x=new XMLHttpRequest(),q=`chan=${encodeURIComponent(CH.cur)}&name=${encodeURIComponent(f.name)}&device=${encodeURIComponent(S.me.node)}`;x.open("POST","/api/chat/file?"+q);x.setRequestHeader("X-AT","1");
 if(roleId("chat")!==S.me.node)x.setRequestHeader("X-AT-Node",roleId("chat"));
 const t=document.createElement("div");t.className="chup small";t.innerHTML=`${svg("up",14)}<span class="ell grow">${esc(f.name)}</span><span class="num">0%</span>`;const log=$("#chlog");if(log!==NOWHERE)log.after(t);
 x.upload.onprogress=e=>{if(e.lengthComputable)t.querySelector(".num").textContent=Math.round(100*e.loaded/e.total)+"%"};
 x.onload=()=>{t.remove();if(x.status>=300){let m="";try{m=JSON.parse(x.responseText).error}catch(e){}toast("Could not send "+f.name+": "+(m||x.status),6000)}};x.onerror=()=>{t.remove();toast("Could not send "+f.name)};x.send(f)}
// the chat in a pop-out (0.7.1): "#/pop/chat/x"
VIEWS.chat=V=>{document.body.classList.add("mediapop");V.innerHTML='<div id="actv" class="chatpop"></div>';chatView($("#actv"))};

// ---------- Voice: a Mumble client (0.7.1) ----------
// The device this page is connected to (this PC in the Windows app) connects to the Mumble
// server, never through the Cluster Master. Voice is Opus, encoded and decoded here.
// Auto-disconnect after 20 minutes with no sound from parties (unless watching a video in Watch Together).
const MB_IDLE_MS=20*60*1000;
const MB={ws:null,users:{},chans:{},me:0,log:[],talk:{},dec:{},next:{},ctx:null,enc:null,mic:null,tx:false,open:false,last:false,ts:0,muted:false,deaf:false,cfg:{},lastSoundAt:0,idleT:0};
function mbWatchPlaying(){
 if(typeof WT!=="undefined"&&WT.w&&!WT.w.closed&&WT.w.room&&WT.w.room.loc&&WT.w.room.playing)return true;
 try{return Date.now()-(+localStorage.getItem("at_wtplay")||0)<5000}catch(e){return false}}
function mbSoundNow(){MB.lastSoundAt=Date.now()}
function mbIdleStart(){clearInterval(MB.idleT);MB.lastSoundAt=Date.now();
 MB.idleT=setInterval(()=>{
  if(!MB.me||!MB.ws||MB.ws.readyState>1){mbIdleStop();mbDock();return}
  // a share being watched (theirs or mine) is use of the channel too, however quiet it is;
  // VK.heardAt covers the sound that does not come through mbVoice (WebRTC tracks, share sound)
  if(VK.heardAt)MB.lastSoundAt=Math.max(MB.lastSoundAt,Math.min(Date.now(),VK.heardAt));
  if(mbWatchPlaying()||(VK.share&&!VK.share.idle)||VK.watching()){MB.lastSoundAt=Date.now()}
  else if(Date.now()-MB.lastSoundAt>=MB_IDLE_MS){
   mbIdleStop();
   if(typeof WT!=="undefined"&&WT.w)WT.w.voiceOn=false;
   MB.wantChan="";MB.noRetry=true;MB.resume=null;
   mbSend({t:"bye"});try{MB.ws.close()}catch(e){}
   MB.rejoin=null;MB.ws=null;MB.me=0;mbMicOff();mbGlobalPtt(false);VK.reset();
   MB.err="Disconnected from voice after inactivity (no sound).";
   MB.log.push({sys:1,text:MB.err});
   toast("Disconnected from voice after inactivity",6000);
   mbDraw();if(typeof wtVoiceDraw==="function")wtVoiceDraw();if(typeof WT!=="undefined"&&WT.w&&typeof wtPeople==="function")wtPeople(WT.w,true);
   return}
  mbDock()},1000)}
function mbIdleStop(){clearInterval(MB.idleT);MB.idleT=0}
function mbDock(){
 const old=document.getElementById("voicedock");
 if(POP||mbHere()||!MB.me||!MB.ws||MB.ws.readyState>1){if(old)old.remove();return}
 const me=MB.users[MB.me]||{},cur=me.channel||0,ch=MB.chans[cur]||{name:"Root"};
 const here=Object.values(MB.users).filter(u=>(u.channel||0)===cur);
 const talking=here.filter(u=>mbTalking(u)).map(u=>String(u.name||"").split("@")[0]);
 const ms=VK.myLat();
 const state=MB.deaf?"Deafened":MB.muted?"Muted":talking.length?"Speaking: "+talking.join(", "):here.length+(here.length===1?" person":" people")+" in channel";
 const sig=`${cur}|${ch.name}|${here.length}|${talking.join(",")}|${MB.muted}|${MB.deaf}|${ms}`;
 let w=old;
 if(!w){
  let dk=document.getElementById("adocks");if(!dk){dk=document.createElement("div");dk.id="adocks";document.body.appendChild(dk)}
  w=document.createElement("div");w.className="adock vdock";w.id="voicedock";w.setAttribute("role","status");w.setAttribute("aria-label","Voice channel status");
  dk.appendChild(w)}
 if(w.dataset.sig===sig)return;w.dataset.sig=sig;
 w.innerHTML=`<header class="awh"><span class="awt"><span class="vddot${talking.length?" talk":""}"></span><b class="ell">Voice Connected</b>${VK.latHTML(ms)}</span>
  <span class="awctl"><button class="awbtn" data-act="go" data-arg="activities/voice" title="Open Voice" aria-label="Open Voice">${svg("mic",14)}</button><button class="awbtn x" data-act="mbBye" title="Disconnect from voice" aria-label="Disconnect">${svg("x",14)}</button></span></header>
  <div class="awb"><button type="button" class="vdch" data-act="go" data-arg="activities/voice" title="Open voice channel"><span class="col grow" style="gap:1px;min-width:0"><b class="small ell">${esc(ch.name||"Root")}</b><span class="xs ${talking.length?"good":"muted"} ell">${esc(state)}</span></span></button>
  <div class="vdbtns"><button class="btn sm ${MB.muted?"pri":"ghost"}" data-act="mbMute" aria-pressed="${MB.muted}">${MB.muted?"Unmute":"Mute"}</button><button class="btn sm ${MB.deaf?"pri":"ghost"}" data-act="mbDeaf" aria-pressed="${MB.deaf}">${MB.deaf?"Undeafen":"Deafen"}</button><button class="btn sm danger" data-act="mbBye">Disconnect</button></div></div>`}
try{MB.cfg=JSON.parse(localStorage.getItem("at_mumble")||"{}");if(MB.cfg&&"password" in MB.cfg){delete MB.cfg.password;localStorage.setItem("at_mumble",JSON.stringify(MB.cfg))}}catch(e){}
function voiceView(el){el.innerHTML=`<section class="card mbc" id="mbc"></section><div id="mblive" style="margin-top:12px"></div>`;mbDraw();
 liveLinks(el.querySelector("#mblive"),async()=>(await api("/api/voice/guests")).links.map(x=>({...x,meta:[x.unlimited?"never expires":"until "+when(x.exp),x.here?x.here+" in now":"","by "+x.by]})),x=>x.tunnel?"/voice":"/guest")}
// 0.9.9: a shared screen in a window of its own; the page that is in voice feeds it
VK.popFn=name=>ACT.popOut("share/"+VK.hex(name));
VIEWS.share=V=>{document.body.classList.add("mediapop");const name=VK.unhex(POP?POP.arg:S.sub);
 V.innerHTML=`<div class="vkpop"><div class="vkv" id="vkpv"><canvas></canvas><div class="vkvbar"><span class="vkvn">${esc(String(name).split("@")[0])}'s screen</span><button type="button" data-vk="snd">🔊</button><input type="range" class="vksvol" data-vk="svol" min="0" max="200" step="5" value="100" aria-label="Screen sound volume" title="Screen sound volume"><button type="button" data-vk="full" title="Full screen" aria-label="Full screen">${atIcon("full",14)}</button></div><div class="vkvwait">Waiting for the picture…</div></div></div>`;
 const el=$("#vkpv");el.querySelector('[data-vk="full"]').onclick=e=>{e.stopPropagation();VK.fullToggle(el)};el.querySelector(".vkvbar").ondblclick=e=>e.stopPropagation();el.ondblclick=()=>VK.fullToggle(el);VK.popView(el,name)};
// Share settings as a window of its own (the Windows app), before the share starts and while it
// runs. It shows and sends choices; the page that is in voice shares (VK.winHost).
VIEWS.sharepick=V=>{document.body.classList.add("mediapop");
 const bc=new BroadcastChannel("at_vkpick"),post=m=>{try{bc.postMessage(m)}catch(e){}};
 let done=false,st=null,apps=false,shown=false,sel={mon:-1,mon2:-1,win:0},pk=null,snd=null,timer=0;
 const close=()=>{if(done)return;done=true;clearInterval(timer);try{bc.close()}catch(e){}if(WV)WV.postMessage("win:close");else window.close()};
 V.innerHTML='<div class="vksp" style="display:flex;flex-direction:column;gap:10px;padding:12px;box-sizing:border-box"><p class="vkhint"><span class="spin"></span> Loading…</p></div>';
 const box=V.firstElementChild;
 const look=async()=>{if(done||!V.isConnected){clearInterval(timer);return}if(document.hidden||look.busy)return;look.busy=true;const src=await VK.srcList();look.busy=false;if(!V.isConnected)return;if(src)pk.set(src,st.sharing?sel:null);else pk.none("The list of windows did not come. The main screen is shared.")};
 const values=()=>{const v={};box.querySelectorAll("[data-v]").forEach(el=>{v[el.dataset.v]=el.value});return v};
 const paint=()=>{if(done||!st||!apps)return;
  if(!shown){shown=true;sel=Object.assign({},st.sel);VK.cfg.oneCodec=st.one;
   box.innerHTML=VK.setHTML({picker:true,vid:st.vid,on:st.sharing,sound:VK.apps?VK.sndSelHTML(st.snd):""});
   snd=box.querySelector('[data-p="snd"]');VK.oneBind(box);
   box.querySelector("[data-one]").addEventListener("change",e=>{if(st.sharing)post({t:"one",on:e.target.checked})});
   box.querySelectorAll("[data-v]").forEach(el=>el.onchange=()=>{if(st.sharing)post({t:"vid",k:el.dataset.v,val:el.value})});
   if(snd)snd.onchange=()=>{if(st.sharing)post({t:"snd",snd:+snd.value})};
   pk=VK.picker(box.querySelector('[data-p="pick"]'),{sel,pick:s=>{const was=sel.win;sel=s;if(st.sharing)post({t:"sel",sel});
     const want=snd?VK.sndFollow(snd,s,was):null;if(want!==null&&st.sharing)post({t:"snd",snd:want})}});
   box.querySelector(".vkpend button").onclick=e=>{const b=e.currentTarget;if(b.dataset.p==="stop"){post({t:"stop"});return}
    b.disabled=true;const one=box.querySelector("[data-one]");post({t:"start",sel,vid:values(),one:one.checked,snd:snd?+snd.value:0})};
   look();timer=setInterval(look,3000);return}
  // changed elsewhere, or the share has just started
  if(!st.sharing)return;sel=Object.assign({},st.sel);
  box.querySelectorAll("[data-v]").forEach(el=>{el.value=String(st.vid[el.dataset.v])});
  const one=box.querySelector("[data-one]");one.checked=st.one;box.querySelector("[data-onenote]").textContent=VK.oneNote(st.one);
  if(snd){if(![...snd.options].some(o=>+o.value===st.snd))snd.add(new Option("The program chosen before",st.snd));snd.value=String(st.snd)}
  const b=box.querySelector(".vkpend button");b.dataset.p="stop";b.textContent="Stop sharing";b.disabled=false};
 bc.onmessage=e=>{const m=e.data||{};if(m.t==="state"){st=m;paint()}else if(m.t==="end")close()};
 VK.appList().then(()=>{apps=true;paint()});
 post({t:"hello"});
 // opened with nothing to share (the app brought it back at its start): close
 setTimeout(()=>{if(!st)close()},4000);
 addEventListener("pagehide",()=>{clearInterval(timer);if(!done){done=true;post({t:"cancel"});try{bc.close()}catch(e){}}});
};
VIEWS.voice=V=>{document.body.classList.add("mediapop","voicepop");V.innerHTML='<div class="chatpop"><section class="card mbc" id="mbc" style="margin:0;border-radius:0"></section></div>';
 // 0.7.7: the window takes over the session the main window had (or had last), rather than a second one
 const h=mbHandTake();if(h&&!MB.me)mbConnect(h.v,h);mbDraw();mbFit();
 S.timers.push(setInterval(()=>{try{localStorage.setItem("at_mbpop",String(Date.now()))}catch(e){}},2000));
 addEventListener("pagehide",()=>{if(MB.me){mbHandGive(true);try{MB.ws.close()}catch(e){}}try{localStorage.removeItem("at_mbpop")}catch(e){}})};
// ---- 0.7.7: one voice session, wherever it is shown ----
// Popping out moves the session: the main window leaves and the window joins with the same
// server, name and channel (and mute, deafen and open microphone). Closing the window hands it
// back. The two windows are one browser profile, so they talk through local storage.
MB.lastV=null;
function mbHandGive(back){const me=MB.users[MB.me]||{},v0=MB.lastV||{server:""},v={server:v0.server||"",user:v0.user||""};const h={v,channel:me.channel||0,open:MB.open,muted:MB.muted,deaf:MB.deaf,back:!!back,at:Date.now()};
 try{localStorage.setItem("at_mbhand",JSON.stringify(h))}catch(e){}}
function mbHandTake(){let h=null;try{h=JSON.parse(localStorage.getItem("at_mbhand")||"null");localStorage.removeItem("at_mbhand")}catch(e){}return h&&Date.now()-h.at<30000?h:null}
const mbPopOpen=()=>{try{return Date.now()-(+localStorage.getItem("at_mbpop")||0)<6000}catch(e){return false}};
ACT.mbPop=()=>{if(MB.me){mbIdleStop();mbHandGive(false);MB.noRetry=true;mbSend({t:"bye"});MB.handed=true;try{MB.ws.close()}catch(e){}MB.ws=null;MB.me=0;mbMicOff();mbGlobalPtt(false);mbDock()}ACT.popOut("voice/x");setTimeout(mbDraw,300)};
addEventListener("storage",e=>{if(POP||e.key!=="at_mbhand"||!e.newValue)return;let h;try{h=JSON.parse(e.newValue)}catch(_){return}
 if(h&&h.back&&Date.now()-h.at<30000){mbHandTake();MB.handed=false;mbConnect(h.v,h);toast("Voice is back in this window")}});
// the window asks to be as big as its controls need in one line (Windows app); smaller, they wrap
function mbFit(){if(!WV||!POP)return;setTimeout(()=>{const ctl=document.querySelector(".mbctl"),frm=$("#mbt"),bar=$("#popbar");
 const line=ctl?[...ctl.querySelectorAll(":scope>:not(.mbend),.mbend>*")].reduce((n,e)=>n+e.offsetWidth+6,16):440,w=Math.max(720,272+line+24),h=Math.max(520,(bar!==NOWHERE?bar.offsetHeight:40)+360+(frm!==NOWHERE?frm.offsetHeight:52)+52+16);
 try{WV.postMessage("win:fit:"+Math.round(w)+":"+Math.round(h))}catch(e){}},400)}
function mbDraw(){mbDock();const el=$("#mbc");if(el===NOWHERE)return;
 if(!POP&&MB.handed&&(!MB.ws||!MB.me)&&mbPopOpen()){el.innerHTML=`<div class="col" style="gap:10px;padding:16px"><h3>Voice is in its own window</h3><p class="small muted">Close that window to bring voice back here.</p><div><button class="btn" data-act="popOut" data-arg="voice/x">${svg("popout",16)}Show the window</button></div></div>`;setTimeout(()=>{if($("#mbc")!==NOWHERE&&!mbPopOpen()){MB.handed=false;mbDraw()}},6500);return}
 if(!MB.ws||MB.ws.readyState>1||!MB.me){const c=MB.cfg;
  el.innerHTML=`<div class="col" style="gap:10px;max-width:520px;padding:16px"><h3>Mumble voice chat</h3><p class="small muted">${esc(nodeName(roleId("voice")))} hosts the cluster's own voice server: join it with one click, nothing to set up. ${esc(nodeName(S.me.node))}, the device this ${WV?"app":"page"} is connected to, connects to it for you.</p>
   <div class="row" style="gap:8px"><button class="btn pri" data-act="mbCluster">${svg("mic",16)}Join cluster voice</button>${POP?"":`<button type="button" class="btn ghost" data-act="mbPop">${svg("popout",16)}Pop out</button>`}<button type="button" class="btn ghost" data-act="mbInvite" title="A link friends open in a web browser to join voice, without an account">${svg("user",16)}Invite</button></div>
   <p class="xs muted" id="mbinfo"></p>
   <details${c.server?" open":""}><summary class="small">Another Mumble server</summary>
   ${typeof AudioEncoder==="undefined"?'<div class="banner warn small">This browser cannot send or play voice (it lacks WebCodecs). Text works; use the Windows app, Chrome or Edge for voice.</div>':""}
   <form id="mbf" class="col" style="gap:8px"><label class="f">Server<input name="server" required placeholder="mumble.example.com or 192.168.1.5:64738" value="${esc(c.server||"")}"></label>
   <label class="f">Your name there<input name="user" value="${esc(c.user||S.me.user)}" maxlength="64"></label><label class="f">Password (if the server asks for one)<input name="password" type="password" autocomplete="off"></label>
   <div class="row" style="gap:8px"><button class="btn">${svg("mic",16)}Connect</button></div></form></details><p class="crit small" id="mberr">${esc(MB.err||"")}</p></div>`;
  api("/api/mumble/info").then(i=>{const e=$("#mbinfo");if(e===NOWHERE)return;e.textContent=i.builtin?(i.addresses&&i.addresses.length?`Mumble programs: ${i.addresses.join(" or ")} · your Action Tunnel account and password.`:""):"The cluster's voice server is switched off (Settings › Cluster › Connection)."}).catch(()=>{});
  $("#mbf").onsubmit=e=>{e.preventDefault();const v=formValues(e.target);MB.cfg={server:v.server.trim(),user:v.user.trim(),pins:MB.cfg.pins||{}};try{localStorage.setItem("at_mumble",JSON.stringify(MB.cfg))}catch(_){}mbConnect(v)};return}
 const me=MB.users[MB.me]||{},cur=me.channel||0;
 const kids=p=>Object.values(MB.chans).filter(c=>c.id!==0&&(+c.parent)===p).sort((a,b)=>(a.position-b.position)||String(a.name).localeCompare(b.name));
 const tree=(c,d)=>`<button class="mbch${c.id===cur?" on":""}" data-act="mbJoin" data-arg="${c.id}" style="padding-left:${8+d*14}px" title="Join ${esc(c.name)}">${svg("mic",13)}<span class="ell grow">${esc(c.name||"Root")}</span></button>
  ${Object.values(MB.users).filter(u=>(u.channel||0)===c.id).sort((a,b)=>a.name.localeCompare(b.name)).map(u=>`<div class="mbu${mbTalking(u)?" talk":""}" data-sess="${u.session}" ${MB.mod&&u.session!==MB.me?'draggable="true"':""} style="padding-left:${18+d*12}px" title="${esc(u.name)} · right-click for more"><span class="dot"></span><span class="ell grow">${esc(u.name)}${u.session===MB.me?" (you)":""}</span>${VK.marks(u.session===MB.me?Object.assign({},u,{latency:VK.myLat()||u.latency}):u)}${VK.lmute(u.name)&&u.session!==MB.me?'<span class="xs muted" title="Muted for you">silenced</span>':""}${u.selfDeaf||u.deaf?svg("x",12):u.selfMute||u.mute?'<span class="xs muted">muted</span>':""}</div>`).join("")}
  ${kids(c.id).map(k=>tree(k,d+1)).join("")}`;
 const root=MB.chans[0]||{id:0,name:"Root"};
 const logHTML=()=>MB.log.map(l=>`<p class="small"${l.sys?' style="color:var(--muted)"':""}>${l.from?`<b>${esc(l.from)}</b>: `:""}${l.html?mbSafe(l.text):l.sys?esc(l.text):VK.links(l.text)}${MB.mod&&l.id?` <button type="button" class="chdel" data-act="mbDelText" data-arg="${l.id}" title="Delete this message for everyone" aria-label="Delete message">${svg("trash",13)}</button>`:""}</p>`).join("");
 // already showing: only the tree and the messages change (the text box keeps what is typed)
 if($("#mbtree")!==NOWHERE){$("#mbtree").innerHTML=tree(root,0);const lg=$("#mblog");const stamp=MB.log.length+":"+(MB.logV||0)+":"+MB.mod;if(lg.dataset.n!==stamp){const end=lg.scrollHeight-lg.scrollTop-lg.clientHeight<60;lg.innerHTML=logHTML();lg.dataset.n=stamp;if(end)lg.scrollTop=lg.scrollHeight}
  const ci=$("#mbin");if(ci!==NOWHERE)ci.placeholder="Message to "+((MB.chans[cur]||root).name||"the channel");
  [["mbMute",MB.muted,"Unmute","Mute"],["mbDeaf",MB.deaf,"Undeafen","Deafen"]].forEach(([k,on,a,b])=>{const x=document.querySelector(`[data-act="${k}"]`);if(x){x.textContent=on?a:b;x.className="btn sm "+(on?"pri":"ghost");x.setAttribute("aria-pressed",on)}});mbPtt();mbExtras(cur);return}
 el.innerHTML=`<div class="mbl"><div class="col" style="gap:6px;margin-bottom:4px"><b class="small ell">${esc(MB.cfg.server||"Cluster voice · "+nodeName(roleId("voice")))}</b><div class="row" style="gap:6px">${MB.cfg.server?"":`<button class="btn sm" style="flex:1" data-act="mbInvite" title="Invite guests: a link friends open in a web browser to join voice">${svg("user",14)}Invite</button>`}<button class="btn sm danger" style="flex:1" data-act="mbBye">${svg("x",14)}Leave</button></div></div><div class="col" id="mbtree" style="gap:1px;margin-top:6px;overflow:auto">${tree(root,0)}</div></div>
  <div class="mbm"><div id="mbshares" class="vkshares" aria-label="Shared screens"></div><div id="mblog" class="chlog" role="log" aria-live="polite" data-n="${MB.log.length}:${MB.logV||0}:${MB.mod}">${logHTML()}</div>
   <form id="mbt" class="row nowrap" style="gap:6px;padding:8px;border-top:1px solid var(--line)" autocomplete="off"><input id="mbin" placeholder="Message to ${esc((MB.chans[cur]||root).name||"the channel")}" maxlength="2000"><button class="btn">Send</button></form>
   <div class="row mbctl" style="gap:6px;padding:8px;border-top:1px solid var(--line)"><button class="btn pri mbptt${MB.tx?" on":""}" id="mbptt" title="Hold to talk (or hold ${esc(keyName(MBDEV.ptt))})">${svg("mic",16)}${MB.tx?"Talking…":"Hold to talk"}</button>
   <label class="swl" title="Sends whenever you speak louder than the voice activation level (Audio settings)"><span class="sw"><input type="checkbox" data-change="mbOpen" ${MB.open?"checked":""} role="switch"><i></i></span><span class="small">Open microphone</span></label>
   <button class="btn sm ghost" data-act="mbKey" title="The key or mouse button to hold while talking">${svg("keyboard",14)}<span id="mbkey">${esc(keyName(MBDEV.ptt))}</span></button>${VK.showShare()&&!mbInWatch()?`<button class="btn sm ghost" data-act="mbShare" id="mbshare" title="Share your screen (or a window) with those in your channel">${svg("pc",14)}<span>${VK.share&&!VK.share.cam?"Stop sharing":"Share"}</span></button>`:""}${VK.share&&VK.share.app?`<button class="btn sm ghost" data-act="mbShareSnd" title="Choose what is heard with your screen">${svg("speaker",14)}<span>Sound</span></button>`:""}${VK.canCam()&&!mbInWatch()?`<button class="btn sm ghost" data-act="mbCam" id="mbcam" title="Share your camera with those in your channel">${svg("camera",14)}<span>${VK.share&&VK.share.cam?"Stop camera":"Camera"}</span></button>`:""}<span class="mbend"><span id="mblat" class="xs muted" title="Latency: this page to the voice server and back"></span>
   <button class="btn sm ghost icon" data-act="mbAudio" title="Microphone, speakers and push-to-talk key" aria-label="Audio settings">${svg("settings",16)}</button><button class="btn sm ${MB.muted?"pri":"ghost"}" data-act="mbMute" aria-pressed="${MB.muted}">${MB.muted?"Unmute":"Mute"}</button><button class="btn sm ${MB.deaf?"pri":"ghost"}" data-act="mbDeaf" aria-pressed="${MB.deaf}">${MB.deaf?"Undeafen":"Deafen"}</button>${POP?"":`<button class="btn sm ghost icon" data-act="mbPop" title="Pop out: voice moves to a window of its own" aria-label="Pop out">${svg("popout",16)}</button>`}</span></div></div>`;
 const lg=$("#mblog");lg.scrollTop=lg.scrollHeight;mbExtras(cur);mbTreeWire();
 $("#mbt").onsubmit=e=>{e.preventDefault();const i=$("#mbin"),t=i.value.trim();if(!t)return;i.value="";const ref=MB.ref=(MB.ref||0)+1;mbSend({t:"text",text:esc(t),channel:cur,ref});MB.log.push({from:me.name,text:t,ref});mbDraw();$("#mbin").focus()};
 pttBind($("#mbptt"),()=>mbTalk(true),()=>mbTalk(false))}
// ---- 0.9.5: own light, shared screens, latency, right-click menu, drag to move ----
const mbInWatch=()=>{if(MB.wantChan)return true;const me=MB.me&&MB.users[MB.me],ch=me&&MB.chans[me.channel||0];return !!(ch&&String(ch.name||"").startsWith("Watch: "))};
const mbTalking=u=>u.session===MB.me?(MB.open?!!MB.vadOn||MB.held:MB.tx)&&!MB.muted:MB.talk[u.session]>Date.now();
function mbExtras(cur){const inW=mbInWatch();if(inW&&VK.share)VK.shareStop();const shEl=document.getElementById("mbshares");if(inW){if(shEl)shEl.innerHTML=""}else VK.sync(shEl,MB.users,MB.me,cur,mbSend);const l=$("#mblat");if(l!==NOWHERE){const ms=VK.myLat();l.innerHTML=ms?`Latency <b class="vklat ${VK.latCls(ms)}">${ms} ms</b>`:""}
 const sb=$("#mbshare");if(sb!==NOWHERE){sb.hidden=inW;const on=!!VK.share&&!VK.share.cam,t=on?"Stop sharing":"Share";if(sb.lastChild.textContent!==t){sb.lastChild.textContent=t;sb.classList.toggle("pri",on);sb.classList.toggle("ghost",!on)}}
 const cb=$("#mbcam");if(cb!==NOWHERE){const on=!!(VK.share&&VK.share.cam);cb.lastChild.textContent=on?"Stop camera":"Camera";cb.classList.toggle("pri",on);cb.classList.toggle("ghost",!on)}}
function mbTreeWire(){const t=$("#mbtree");if(t===NOWHERE||t.dataset.w)return;t.dataset.w=1;
 t.addEventListener("contextmenu",e=>{const r=e.target.closest(".mbu[data-sess]");if(!r)return;e.preventDefault();mbMenu(+r.dataset.sess,e.clientX,e.clientY)});
 // a moderator drags a person onto a channel to move them there
 t.addEventListener("dragstart",e=>{const r=e.target.closest(".mbu[data-sess]");if(!r||!MB.mod)return;e.dataTransfer.setData("text/x-at-voice",r.dataset.sess);e.dataTransfer.effectAllowed="move"});
 t.addEventListener("dragover",e=>{const c=e.target.closest(".mbch");if(!c||![...e.dataTransfer.types].includes("text/x-at-voice"))return;e.preventDefault();t.querySelectorAll(".vkdrop").forEach(x=>x!==c&&x.classList.remove("vkdrop"));c.classList.add("vkdrop")});
 t.addEventListener("dragleave",e=>{const c=e.target.closest(".mbch");if(c&&!c.contains(e.relatedTarget))c.classList.remove("vkdrop")});
 t.addEventListener("dragend",()=>t.querySelectorAll(".vkdrop").forEach(x=>x.classList.remove("vkdrop")));
 t.addEventListener("drop",e=>{const c=e.target.closest(".mbch");t.querySelectorAll(".vkdrop").forEach(x=>x.classList.remove("vkdrop"));const s=+e.dataTransfer.getData("text/x-at-voice");if(!c||!s)return;e.preventDefault();
  const u=MB.users[s],ch=+c.dataset.arg;if(u&&(u.channel||0)!==ch)mbSend({t:"move",session:s,channel:ch})})}
function mbMenu(s,x,y){const u=MB.users[s];if(!u)return;const redraw=()=>{mbDraw();if(typeof wtVoiceDraw==="function")wtVoiceDraw();if(typeof wtVoicePeople==="function")wtVoicePeople()},me=MB.users[MB.me]||{},cur=me.channel||0;
 if(s===MB.me){const ms=VK.myLat();VK.menu(x,y,u.name+" (you)",[{sub:(ms?`Latency ${ms} ms · `:"")+(MB.open?"Open microphone":"Push to talk: "+keyName(MBDEV.ptt))},...(VK.share&&!mbInWatch()?[{label:"Show the preview of my screen",fn:()=>VK.previewShow()}]:[]),{label:"Voice settings…",fn:()=>ACT.mbAudio()}]);return}
 const it=VK.personItems(u,redraw).filter(z=>!mbInWatch()||!z||!z.label||!/screen/i.test(z.label));it.push(null,{label:"Send a private message…",fn:async()=>{const r=await dialog({title:"Private message to "+u.name,fields:[{key:"t",label:"Message",required:true}],ok:"Send"});if(r&&r.t.trim()){const ref=MB.ref=(MB.ref||0)+1;mbSend({t:"text",text:esc(r.t.trim()),session:s,ref});MB.log.push({from:"To "+u.name,text:r.t.trim(),ref});mbDraw()}}});
 const mine=!!(u.guestBy&&S.me&&String(u.guestBy).toLowerCase()===String(S.me.user||"").toLowerCase());
 if(MB.mod){it.push(null);Object.values(MB.chans).filter(c=>c.id!==(u.channel||0)).sort((a,b)=>(a.position-b.position)||String(a.name).localeCompare(b.name)).slice(0,15).forEach(c=>it.push({label:"Move to "+(c.name||"Root"),fn:()=>mbSend({t:"move",session:s,channel:c.id})}));
  if((u.channel||0)!==cur)it.push({label:"Move to my channel",fn:()=>mbSend({t:"move",session:s,channel:cur})});
  it.push({label:u.mute?"Let them talk again":"Mute for everyone",fn:()=>mbSend({t:"smute",session:s,on:!u.mute})},{label:u.deaf?"Undeafen for everyone":"Deafen for everyone",fn:()=>mbSend({t:"sdeaf",session:s,on:!u.deaf})})}
 if(MB.mod||mine)it.push(null,{label:u.guestBy?"Remove this guest from voice…":"Remove from voice…",cls:"crit",fn:async()=>{const r=await dialog({big:true,title:"Remove "+u.name+" from voice?",body:u.guestBy?`<p class="small muted">They came in by ${mine?"your":esc(u.guestBy)+"'s"} guest link. They can join again by it while it lasts: end the link under Invite to keep them out.</p>`:"",fields:[{key:"why",label:"Reason (everyone sees it; optional)"}],ok:"Remove",okDanger:true});if(r)mbSend({t:"kick",session:s,text:r.why||""})}});
 VK.menu(x,y,u.name,it)}
// the Windows app: the Share settings window (movable outside the main window); a browser asks
// in-page before its own picker. Answers "native", "standard" or "" (cancelled).
async function mbShareDialog(){const app=VK.canNativeShare();
 if(VK.winOK()){
  const res=await VK.winPick();
  if(!res)return "";
  for(const k of ["codec","mode","fps","q"])if(res.vid&&res.vid[k]!==undefined)VK.vidSet(k,res.vid[k]);
  VK.cfg.oneCodec=!!res.one;VK.cfgSave();
  VK.sel=res.sel||{mon:-1,mon2:-1,win:0};VK.sndChoice=+res.snd||0;
  return "native";
 }
 let sel={mon:-1,mon2:-1,win:0};
 const snd=app&&VK.apps&&VK.cfg.shareSound?`<label class="vkfld" style="margin-top:8px"><span>Sound</span><select name="snd">${VK.sndOptions(0).map(([v,t])=>`<option value="${v}">${esc(t)}</option>`).join("")}</select></label>`:"";
 const r=await dialog({title:"Share your screen",wide:app,ok:"Start sharing",
  body:(app?'<div id="vkpick"></div>':'<p class="small muted">Your browser asks which screen, window or tab next.</p>')+VK.vidHTML(VK.vidNow())+snd+VK.oneHTML()+`<p class="xs muted">You can change these while sharing.</p>`+(app?'<label class="vkchk"><input type="checkbox" name="own"> Use the browser\'s own picker instead (to share a single tab)</label>':""),
  init:(d,sig)=>{VK.oneBind(d);if(!app)return;const list=d.querySelector('[name="snd"]');
   const pk=VK.picker(d.querySelector("#vkpick"),{sel,pick:s=>{const was=sel.win;sel=s;if(list)VK.sndFollow(list,s,was)}});
   let busy=false;const look=async()=>{if(busy||document.hidden)return;busy=true;const src=await VK.srcList();busy=false;if(sig.aborted)return;if(src)pk.set(src);else pk.none("The list of windows did not come. The main screen is shared.")};
   look();const t=setInterval(look,3000);sig.addEventListener("abort",()=>clearInterval(t))}});
 if(!r)return "";
 for(const k of ["codec","mode","fps","q"])if(r[k]!==undefined)VK.vidSet(k,r[k]);
 VK.cfg.oneCodec=!!r.one;VK.cfgSave();
 VK.sel=sel;VK.sndChoice=+r.snd||0;
 return app&&!r.own?"native":"standard"}
ACT.mbShare=async()=>{if(mbInWatch()){toast("Screen sharing is not available in Watch Together");return}if(VK.share&&!VK.share.cam){VK.shareStop();mbDraw();return}
 if(!VK.canShare()&&!VK.canNativeShare()){toast(VK.noShareWhy(),8000);return}
 if(VK.share)VK.shareStop();
 let mode="standard";
 // the Windows app captures the sound itself, without Action Tunnel's voice chat
 VK.sndChoice=0;if(VK.canNativeShare())await VK.appList();else VK.apps=null;
 if(!VK.isMobile()){const r=await mbShareDialog();if(!r)return;mode=r}
 try{if(mode==="native"){await VK.nativeShareStart(MB.ws,mbSend,()=>mbDraw());if(VK.winOK()){if(VK.share&&VK.apps&&!VK.cfg.shareSound&&VK.sndChoice!==-2)VK.appSound(VK.share,VK.sndChoice);VK.winState()}toast("Sharing your screen with your channel")}else{await VK.shareStart(MB.ws,mbSend,()=>mbDraw());toast("Sharing your screen with your channel")}mbDraw()}catch(e){if(e&&e.name!=="NotAllowedError")toast(e.message,6000)}};
ACT.mbShareSnd=(a,b)=>VK.sndMenu(b&&b.getBoundingClientRect?b:document.getElementById("mbshare"));
// 1.0.3: the camera, in place of a shared screen (with a list when there is more than one camera)
ACT.mbCam=async(a,b)=>{if(mbInWatch()){toast("Cameras are not available in Watch Together");return}if(VK.share&&VK.share.cam){VK.shareStop();mbDraw();return}
 const r=b&&b.getBoundingClientRect?b.getBoundingClientRect():{left:20,bottom:60};
 try{const id=await VK.camPick(r.left,r.bottom+4);if(id===null)return;await VK.camStart(MB.ws,mbSend,()=>mbDraw(),id);toast("Sharing your camera with your channel");mbDraw()}
 catch(e){mbDraw();if(e&&e.name!=="NotAllowedError")toast(e.message,6000);else toast("Camera access was refused. Allow the camera for this site in the browser's settings.",6000)}};
// ---- 0.9.2: Invite guests (voice guest links), as on Android since 0.8.7 ----
// A link (and its QR code) friends open in a web browser to join the cluster's voice, without
// Action Tunnel or an account. Lists the links in force (who is in by each, End) and makes new ones.
const MBG_HOURS=[[1,"1 hour"],[4,"4 hours"],[24,"1 day"],[72,"3 days"],[168,"7 days"]];
ACT.mbInvite=()=>dialog({title:"Invite guests",cancel:"Close",wide:true,body:'<div id="mbgv"><p class="small muted"><span class="spin"></span> Loading…</p></div>',
 init:d=>{d.querySelector("#dform").addEventListener("submit",e=>e.preventDefault(),true);mbgList(d.querySelector("#mbgv"))}});
// The guest-link tunnel picker (voice, chat, Watch Together), starting at the cluster setting.
const tunSelect=cur=>`<label class="f">Zero-account tunnel<select name="tunnel">${[["none","Off (direct link)"],["cloudflare","Cloudflare Quick Tunnel (free, no port forward)"],["localhostrun","localhost.run (slow fallback)"]].map(o=>`<option value="${o[0]}"${o[0]===(cur||"none")?" selected":""}>${o[1]}</option>`).join("")}</select></label>`;
// Asked for a tunnel and got none: say so above the link, with the reason.
const noTunnelNote=m=>m.noTunnel?`<p class="small crit"><b>No zero-account link.</b> ${esc(m.warn||"The tunnel did not start.")} The link below is a direct one.</p>`:"";
async function mbgList(box,err){let r;try{r=await api("/api/voice/guests")}catch(e){box.innerHTML=`<p class="small crit">${esc(e.message)}</p>`;return}
 const admin=!!r.isAdmin,accs=r.accounts||[];
 const rooms=[[0,"Lobby"]].concat((r.rooms||[]).map(x=>[x.id,x.name])),links=r.links||[];
 // 0.9.5: they start in the channel you are in now (a channel of your own is made again if it empties meanwhile)
 const mc=MB.me&&!MB.cfg.server?((MB.users[MB.me]||{}).channel||0):0;if(mc&&MB.chans[mc]&&!rooms.some(x=>x[0]===mc))rooms.push([mc,MB.chans[mc].name+" (your channel)"]);
 const hrs=admin?MBG_HOURS.concat([["unlimited","Unlimited (creates Voice login)"]]):MBG_HOURS;
 const sel=(k,o,v)=>`<select name="${k}">${o.map(x=>`<option value="${esc(x[0])}"${x[0]===v?" selected":""}>${esc(x[1])}</option>`).join("")}</select>`;
 box.innerHTML=`<p class="small muted">A link friends open in Chrome, Edge or Safari to join voice, without an Action Tunnel account.${admin?" Unlimited links let the first visitor create a Voice-only username & password to return anytime without a link.":""}</p>
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:8px"><label class="f">Who it's for (optional)<input type="text" name="label" maxlength="60" placeholder="e.g. Sam"></label>
  <label class="f">Lasts${sel("hours",hrs,24)}</label><label class="f">They start in${sel("room",rooms,mc&&rooms.some(x=>x[0]===mc)?mc:0)}</label>
  ${tunSelect(r.tunnel)}</div>
  <p class="xs muted">Turn the zero-account tunnel on if friends can't reach your router port directly.</p>
  <div class="row" style="margin-top:10px"><button class="btn pri" type="button" id="mbgmk">${svg("link",16)}Make a guest link</button></div><p class="small crit${err?"":" hide"}" id="mbgerr">${esc(err||"")}</p>
  ${links.length?`<h4 class="lbl" style="margin-top:14px">Links in force</h4><div class="col" style="gap:6px">${links.map(g=>`<div class="row nowrap trow" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell">${esc(g.label||"Guest link")} ${g.unlimited?`<span class="pill acc xs">${g.claimed?"Unlimited · Claimed":"Unlimited · Unclaimed"}</span>`:""}</span><span class="xs muted">${[g.unlimited?"never expires":"until "+when(g.exp),g.tunnel?"through the tunnel":"",g.here?g.here+" in now":"",g.uses?"used "+g.uses+"×":"","by "+g.by].filter(Boolean).map(esc).join(" · ")}</span></div><button class="btn sm ghost crit" type="button" data-mbgend="${esc(g.id)}">End</button>${liveCopy(g,g.tunnel?"/voice":"/guest")}</div>`).join("")}</div>`:""}
  ${admin&&accs.length?`<h4 class="lbl" style="margin-top:14px">Voice guest accounts (safe list)</h4><div class="col" style="gap:6px">${accs.map(a=>`<div class="row nowrap trow" style="gap:8px"><div class="col grow" style="min-width:0"><span class="small ell"><b>${esc(a.username)}</b>${a.label?" · "+esc(a.label):""}</span><span class="xs muted">${[a.roomName||"Lobby",a.lastSeen?"last seen "+ago(a.lastSeen):"never signed in","by "+a.by].map(esc).join(" · ")}</span></div><button class="btn sm ghost crit" type="button" data-mbgacc="${esc(a.id)}">Remove</button></div>`).join("")}</div>`:""}`;
 const v=k=>box.querySelector(`[name="${k}"]`).value;
 box.querySelectorAll("[data-mbgend]").forEach(b=>b.onclick=async()=>{b.disabled=true;try{await api("/api/voice/guests?id="+encodeURIComponent(b.dataset.mbgend),"DELETE");mbgList(box)}catch(e){mbgList(box,e.message)}});
 box.querySelectorAll("[data-mbgacc]").forEach(b=>b.onclick=async()=>{if(!await confirmDo("Remove this voice guest account? They will be disconnected immediately.","Remove account",true))return;b.disabled=true;try{await api("/api/voice/guests?account="+encodeURIComponent(b.dataset.mbgacc),"DELETE");mbgList(box)}catch(e){mbgList(box,e.message)}});
 box.querySelector("#mbgmk").onclick=async e=>{const b=e.currentTarget,er=box.querySelector("#mbgerr");b.disabled=true;b.lastChild.textContent="Making…";er.classList.add("hide");
  try{const rm=+v("room"),h=v("hours"),unlim=h==="unlimited",tp=v("tunnel"),m=await api("/api/voice/guests","POST",{hours:unlim?0:+h,unlimited:unlim,room:rm,roomName:rm&&MB.chans[rm]?MB.chans[rm].name||"":"",label:v("label").trim(),tunnel:tp!=="none",tunnelProvider:tp!=="none"?tp:""});m.noTunnel=tp!=="none"&&!m.tunnel;await mbgMade(box,m)}
  catch(x){er.textContent=x.message;er.classList.remove("hide");b.disabled=false;b.lastChild.textContent="Make a guest link"}}}
async function mbgMade(box,m){if(!m.url&&m.token&&qrOrigin())m.url=qrOrigin()+(m.tunnel?"/voice":"/guest")+"#"+m.token; // no internet address: this page's own (works at home)
 const back=`<div class="row" style="margin-top:12px;gap:8px"><button class="btn sm ghost" type="button" id="mbgback">${svg("plus",14)}Another link</button></div>`;
 if(!m.url){box.innerHTML=`<p class="small crit">${esc(m.warn||"No internet address is known for the cluster.")}</p>`+back}
 else{let qr="";try{qr=(await api("/api/site/qr?addr="+encodeURIComponent(m.url))).qr||""}catch(e){}
  box.innerHTML=`<div class="row" style="align-items:flex-start;gap:16px;flex-wrap:wrap">${qr?`<button class="qrbtn" type="button" data-act="qrZoom" data-arg="${esc(safeUrl(qr))}" title="Enlarge"><img src="${esc(safeUrl(qr))}" width="220" height="220" alt="QR code of the guest link"></button>`:""}
   <div class="col grow" style="gap:8px;min-width:220px;flex-basis:300px"><h4>${m.unlimited?"Unlimited voice link ready":"Guest link ready"}</h4>${noTunnelNote(m)}${copyField("Link",m.url,m.url)}
   <p class="small">${m.unlimited?"The first person to open it will create a Voice-only username & password and be added to the safe list (no link needed after).":"Friends open it (or scan the code) in Chrome, Edge or Safari, type a name and talk. It works until "+esc(when(m.exp))+"."} It can be copied again from the list of links.</p>
   ${m.warn&&!m.noTunnel?`<p class="small warn">${esc(m.warn)}</p>`:""}<p class="xs muted">Their browser may warn about the certificate the first time; they can continue.</p>
   ${navigator.share?`<div><button class="btn sm" type="button" id="mbgshare">Share…</button></div>`:""}</div></div>`+back;
  const sh=box.querySelector("#mbgshare");if(sh)sh.onclick=()=>navigator.share({title:"Voice chat",text:"Join me in voice chat: "+m.url}).catch(()=>{})}
 box.querySelector("#mbgback").onclick=()=>mbgList(box)}
// Mumble messages are HTML: only text, line breaks, links and pictures are kept. 0.7.7: pictures
// (an <img> with a data: URL, as Mumla on Android and Mumble send them) show; before, only
// the text was kept, so a picture from a phone arrived as an empty line.
const mbSafe=h=>{const d=new DOMParser().parseFromString(h,"text/html");let out="";
 const walk=(n,inA)=>{for(const c of n.childNodes){if(c.nodeType===3){out+=inA?esc(c.textContent):VK.links(c.textContent);continue}if(c.nodeType!==1)continue;const t=c.tagName;
  if(t==="BR"){out+="<br>";continue}
  if(t==="IMG"){const src=c.getAttribute("src")||"";if(/^data:image\/(png|jpe?g|gif|webp|bmp);base64,[A-Za-z0-9+/=\s]+$/i.test(src))out+=`<img class="mbimg" src="${esc(src.replace(/\s+/g,""))}" alt="Picture" data-act="mbImg" title="Open the picture">`;else out+="[picture]";continue}
  if(t==="A"){const href=c.getAttribute("href")||"";if(/^https?:\/\//i.test(href)){out+=`<a href="${esc(href)}" target="_blank" rel="noopener noreferrer">`;walk(c,true);out+="</a>"}else walk(c,inA);continue}
  if(/^(P|DIV|LI|TR)$/.test(t)&&out&&!out.endsWith("<br>"))out+="<br>";
  if(/^(SCRIPT|STYLE|IFRAME|OBJECT|EMBED|SVG|MATH)$/.test(t))continue;walk(c,inA)}};
 walk(d.body);return out.replace(/^(<br>)+|(<br>)+$/g,"")};
ACT.mbDelText=async a=>{const l=MB.log.find(x=>x.id===+a);if(!l)return;
 if(!await confirmDo(`Delete ${esc(l.from||"this")}'s message for everyone?`,"Delete",true))return;mbSend({t:"textdel",id:+a})};
// a picture in the messages opens bigger
ACT.mbImg=(a,b)=>{const src=safeUrl(b.getAttribute("src"));if(!src||src==="#")return;dialog({title:"Picture",wide:true,cancel:"Close",body:`<img src="${esc(src)}" alt="Picture" style="max-width:100%;max-height:70vh;object-fit:contain;border-radius:8px">`,
 extra:`<a class="btn" href="${esc(src)}" download="mumble-picture.${(/^data:image\/(\w+)/.exec(src)||[,"png"])[1].replace("jpeg","jpg")}">${svg("download",16)}Save</a>`})};
// 0.9.3: back from the background: voice that closed meanwhile connects again, in the same channel
function mbResume(){const r=MB.resume;if(!r)return;MB.resume=null;if(MB.ws&&MB.ws.readyState<2)return;MB.rejoin=r;try{mbConnect(r.v,r.hand)}catch(e){}}
// phones: hold the microphone while in voice so the page stays connected when left (not in a
// watch room, where the phone's call mode would spoil the video's sound)
const mbKeep=()=>VK.keeps()&&!MB.wantChan&&!(typeof WT!=="undefined"&&WT.w);
setInterval(()=>{if(VK.held&&!MB.me&&!MB.resume&&!MB.rejoin&&!(MB.ws&&MB.ws.readyState<2))VK.micRelease()},1000);
document.addEventListener("visibilitychange",()=>{if(document.visibilityState!=="visible"||!MB.me)return;const ws=MB.ws;
 VK.probe(ws,mbSend,()=>{if(ws!==MB.ws)return;const h=ws.onclose;ws.onclose=null;try{ws.close()}catch(e){}MB.tries=0;h&&h();mbResume()});
 setTimeout(()=>{if(!MB.me||document.hidden)return;if(MB.stream&&!VK.micLive(MB.stream)){mbMicOff();VK.micRelease();if(MB.open&&!MB.muted)mbTalk(true,"open")}if(mbKeep())VK.micHold(MBDEV.in)},1000)});
function mbSend(o){if(MB.ws&&MB.ws.readyState===1)MB.ws.send(JSON.stringify(o))}
function mbConnect(v,hand){if(MB.ws)try{MB.ws.close()}catch(e){}MB.err="";MB.users={};MB.chans={};MB.me=0;MB.log=[];MB.lastV=v;MB.handed=false;
 try{MB.ctx=MB.ctx||new AudioContext({sampleRate:48000})}catch(e){}if(MB.ctx&&MB.ctx.state==="suspended")MB.ctx.resume();mbSink();
 const ws=MB.ws=new WebSocket((location.protocol==="https:"?"wss://":"ws://")+location.host+"/api/mumble");ws.binaryType="arraybuffer";
 ws.onopen=()=>{if(ws!==MB.ws)return;ws.send(JSON.stringify({t:"connect",server:v.server||"",user:v.server?v.user:"",password:v.password||"",device:S.me.node,pin:v.server?(MB.cfg.pins||{})[v.server]||"":""}))};
 ws.onmessage=e=>{if(ws!==MB.ws)return;ws.seen=Date.now();if(typeof e.data!=="string"){const b=new Uint8Array(e.data);if(!VK.binIn(b))mbVoice(b);return}let m;try{m=JSON.parse(e.data)}catch(_){return}
  if(VK.onMsg(m)){if(m.t==="lat")mbDraw();return}
  switch(m.t){case"ready":MB.me=m.me;MB.rejoin=null;if(mbKeep())VK.micHold(MBDEV.in);MB.mod=!!((+m.perms||0)&0x20);MB.tries=0;mbIdleStart();VK.pingStart(mbSend);VK.udpStart(mbSend,b=>{if(ws===MB.ws)mbVoice(b)},{ctx:()=>MB.ctx,name:s=>(MB.users[s]||{}).name||"",talk:h=>{if(ws===MB.ws){mbSoundNow();mbVoice(h)}}});mbGlobalPtt(true);setTimeout(()=>mbSend({t:"ptt",on:MBDEV.mode!=="open"}),250);if(!hand&&MBDEV.mode==="open"&&!MB.muted){MB.open=true;setTimeout(()=>mbTalk(true,"open"),300)} // 0.8.0: the chosen way of talking from the start
   if(MB.wantChan)setTimeout(()=>mbSend({t:"mkchan",name:MB.wantChan}),200); // 0.7.9: a watch room's voice channel
   if(hand){const hh=hand;hand=null;if(hh.channel)setTimeout(()=>mbSend({t:"join",channel:hh.channel}),150);if(hh.deaf){MB.deaf=true;MB.muted=true;mbSend({t:"deaf",on:true})}else if(hh.muted){MB.muted=true;mbSend({t:"mute",on:true})}if(hh.open&&!MB.muted){MB.open=true;mbTalk(true,"open")}}if(m.fp){MB.cfg.pins=MB.cfg.pins||{};MB.cfg.pins[MB.cfg.server]=m.fp;delete MB.cfg.password;try{localStorage.setItem("at_mumble",JSON.stringify(MB.cfg))}catch(_){}}break;
   case"state":m.users.forEach(u=>MB.users[u.session]=u);m.channels.forEach(c=>MB.chans[c.id]=c);break;
   case"user":{const old=MB.users[m.session];if(MB.me&&!old)MB.log.push({sys:1,text:m.name+" connected"});else if(old&&MB.me&&old.channel!==m.channel&&m.session!==MB.me&&(m.channel===(MB.users[MB.me]||{}).channel))MB.log.push({sys:1,text:m.name+" joined the channel"});MB.users[m.session]=Object.assign(old||{},m);break}
   case"userGone":{const u=MB.users[m.session];if(m.session===MB.me){mbRemoved(VK.gone(m,"",true)||"You were removed from voice");VK.kickVoice(m);break}
    if(u){const why=VK.gone(m,u.name);MB.log.push({sys:1,text:why||u.name+" left"});if(why)toast(why,8000)}delete MB.users[m.session];break}
   case"channel":MB.chans[m.id]=Object.assign(MB.chans[m.id]||{},m);break;case"channelGone":delete MB.chans[m.id];break;
   case"text":MB.log.push({from:m.welcome?"":m.from,text:m.text,html:1,sys:m.welcome,id:m.id});break;
   case"textid":{const l=MB.log.find(x=>x.ref===m.ref&&!x.id);if(l){l.id=m.id;MB.logV=(MB.logV||0)+1}break}
   case"textdel":MB.log=MB.log.filter(x=>x.id!==m.id);MB.logV=(MB.logV||0)+1;break;
   case"notice":toast(m.text,5000);break;
   case"error":MB.err=m.text;MB.me=0;MB.noRetry=true;MB.rejoin=null;mbIdleStop();break;case"closed":if(MB.me){toast(m.text,5000);try{ws.close()}catch(e){}}break}
  if(MB.log.length>500)MB.log=MB.log.slice(-500);mbDraw();if(typeof wtVoiceDraw==="function")wtVoiceDraw()};
 ws.onclose=()=>{if(ws!==MB.ws)return;mbIdleStop();const again=MB.rejoin;if(MB.me||again&&!MB.noRetry){const me=MB.users[MB.me]||{};
   // 0.9.3: closed while the phone was locked or the page hidden: joined again on return.
   // 0.9.5: and any connection that drops (not a Leave) tries again by itself, in the same
   // channel, a few times, also while the page is in the background
   if(MB.lastV&&!MB.noRetry)MB.resume=MB.me?{v:MB.lastV,hand:{channel:me.channel,muted:MB.muted,deaf:MB.deaf,open:MB.open}}:again;MB.rejoin=null;
   MB.err=MB.resume?"The connection dropped. Reconnecting…":"The connection closed.";MB.me=0;
   if(MB.resume&&(MB.tries=(MB.tries||0)+1)<=8)setTimeout(mbResume,Math.min(30000,1500*MB.tries))}MB.noRetry=false;mbMicOff();mbGlobalPtt(false);VK.reset();mbDraw();if(typeof wtVoiceDraw==="function")wtVoiceDraw()};
 const el=$("#mberr");if(el!==NOWHERE)el.innerHTML='<span class="spin"></span> Connecting…'}
// a moderator removed this person: say why, and do not join again by itself
function mbRemoved(why){MB.rejoin=null;mbIdleStop();MB.wantChan="";MB.noRetry=true;MB.resume=null;if(typeof WT!=="undefined"&&WT.w){WT.w.voiceOn=false;WT.w.voiceLeft=true}
 try{MB.ws.close()}catch(e){}MB.ws=null;MB.me=0;mbMicOff();mbGlobalPtt(false);VK.reset();MB.err=why;MB.log.push({sys:1,text:why});
 if(typeof WT!=="undefined"&&WT.w&&typeof wtPeople==="function")wtPeople(WT.w,true)}
// voice in: [session 4 bytes][last 1 byte][opus]
function mbVoice(b){if(b.length>=6)mbSoundNow();if(MB.deaf||!MB.ctx||typeof AudioDecoder==="undefined")return;const dv=new DataView(b.buffer,b.byteOffset),s=dv.getUint32(0);VK.arrive(s,b[4]&1);
 const now=Date.now(),was=(MB.talk[s]||0)>now;MB.talk[s]=now+350;clearTimeout(MB.talkT);MB.talkT=setTimeout(()=>mbDraw(),400);if(!was||!MB.talkDrawn||now-MB.talkDrawn>500){MB.talkDrawn=now;mbDraw()}
 let d=MB.dec[s];if(!d||d.state==="closed"){d=MB.dec[s]=new AudioDecoder({output:a=>mbPlay(s,a),error:()=>{delete MB.dec[s]}});d.configure({codec:"opus",sampleRate:48000,numberOfChannels:1});d._ts=0}
 const data=b.subarray(5);if(!data.length)return;try{d.decode(new EncodedAudioChunk({type:"key",timestamp:(d._ts+=20000),data}))}catch(e){}}
// 0.9.5: through each person's own volume (right-click their name)
function mbPlay(s,a){VK.play(MB.ctx,s,(MB.users[s]||{}).name||"",a,MB.next)}
// voice out
async function mbMicOn(){if(MB.enc)return true;if(typeof AudioEncoder==="undefined"){toast("This browser cannot send voice (no WebCodecs)");return false}
 try{if(window.AT_OPUS_READY)await window.AT_OPUS_READY;const c=MB.ctx||(MB.ctx=new AudioContext({sampleRate:48000}));await Promise.race([c.resume().catch(()=>{}),new Promise(ok=>setTimeout(ok,1500))]);
  MB.stream=await VK.micGet(MBDEV.in,mbKeep());const btW=VK.btMicWarn(MB.stream);if(btW||VK.micFell)toast(VK.micFell||btW,7000);
  await c.audioWorklet.addModule(VK.asset("mumble-worklet.js"));const node=new AudioWorkletNode(c,"mic-capture");MB.mic=await VK.micChain(c,MB.stream,node);MB.mic.node=node;
  MB.enc=new AudioEncoder({output:ch=>{const d=new Uint8Array(ch.byteLength+1);ch.copyTo(d.subarray(1));d[0]=MB.last?1:0;if(VK.udpSend(d)||(MB.ws&&MB.ws.readyState===1&&(MB.ws.send(d),true)))mbSoundNow();if(MB.last){MB.last=false;if(!MB.open)MB.sending=false}},error:e=>toast("Microphone: "+e.message)});
  MB.enc.configure({codec:"opus",sampleRate:48000,numberOfChannels:1,bitrate:40000,opus:{frameDuration:20000,application:"voip"}});
  let t=0;node.port.onmessage=e=>{if(!MB.sending||MB.muted)return;
   // 0.7.7: open microphone sends only while the voice is over the activation level (plus 0.4 s)
   if(MB.open&&!MB.held){let q=0;const x=e.data;for(let i=0;i<x.length;i++)q+=x[i]*x[i];const db=20*Math.log10(Math.sqrt(q/x.length)+1e-9);MB.lvl=db;
    // 0.9.5: the echo guard raises the level needed to start while others are heard
    if(db>=(+MBDEV.vad||-50)+(MB.vadOn?0:VK.guard()))MB.hang=20;else if(MB.hang>0)MB.hang--;
    const on=MB.hang>0;if(on!==MB.vadOn){MB.vadOn=on;mbPtt();if(!on){MB.last=true;const a=new AudioData({format:"f32-planar",sampleRate:48000,numberOfFrames:960,numberOfChannels:1,timestamp:(t+=20000),data:e.data});MB.enc.encode(a);a.close();return}}
    if(!on)return}const a=new AudioData({format:"f32-planar",sampleRate:48000,numberOfFrames:960,numberOfChannels:1,timestamp:(t+=20000),data:e.data});MB.enc.encode(a);a.close();if(MB.stopAfter&&--MB.stopAfter===0){MB.last=true}};return true}
 catch(e){toast("The microphone could not be used: "+VK.micWhy(e),6000);mbMicOff();return false}}
function mbMicOff(){MB.sending=false;MB.tx=false;try{MB.mic&&MB.mic.disconnect()}catch(e){}try{MB.enc&&MB.enc.close()}catch(e){}try{VK.micStop(MB.stream)}catch(e){}MB.mic=MB.enc=MB.stream=null}
// src "open": the open microphone switched on (sends by voice level); otherwise a key or button is held
async function mbTalk(on,src){if(on){if(MB.muted){toast("You are muted");return}if(!await mbMicOn())return;MB.stopAfter=0;MB.last=false;MB.sending=true;MB.tx=true;MB.held=src!=="open"}
 else{const was=MB.held;MB.held=false;if(!MB.open){MB.stopAfter=2;MB.tx=false}else if(was)MB.vadOn=true /* the level decides again, and ends the speech when quiet */}mbPtt()}
const mbHere=()=>$("#mbc")!==NOWHERE||$("#wtvoice")!==NOWHERE||$("#plvoicebox")!==NOWHERE;
// 0.9.5: your own name lights up too while you are heard
function mbSelfLight(){const r=document.querySelector(`#mbtree .mbu[data-sess="${MB.me}"]`);if(r)r.classList.toggle("talk",mbTalking(MB.users[MB.me]||{session:MB.me}))}
function mbPtt(){mbSelfLight();mbDock();if(typeof WT!=="undefined"&&WT.w&&!WT.w.closed){wtVoicePeople();wtPeople(WT.w)}const wb=$("#wtptt");if(wb!==NOWHERE){const tk=MB.open?!!MB.vadOn||MB.held:MB.tx;wb.classList.toggle("on",tk);wb.innerHTML=svg("mic",14)+(MB.open?(tk?"Speaking…":"Open mic"):MB.tx?"Talking…":"Hold to talk")}
 const b=$("#mbptt");if(b===NOWHERE)return;const talking=MB.open?!!MB.vadOn||MB.held:MB.tx;b.classList.toggle("on",talking);b.innerHTML=svg("mic",16)+(MB.open?(talking?"Speaking…":"Open mic"):MB.tx?"Talking…":"Hold to talk")}
ACT.mbOpen=async(v,t)=>{MB.open=t.checked;MBDEV.mode=MB.open?"open":"ptt";mbDevSave();mbSend({t:"ptt",on:!MB.open});MB.held=false;MB.vadOn=false;MB.hang=0;await mbTalk(MB.open,"open");if(!MB.open){MB.stopAfter=2;MB.tx=false}mbPtt();if(typeof wtVoiceDraw==="function")wtVoiceDraw()};
// 0.7.7: the push-to-talk key (or mouse button) chosen right from the voice controls
ACT.mbKey=()=>{const sp=$("#mbkey");if(sp===NOWHERE)return;sp.textContent="Press a key or mouse button…";
 const done=c=>{removeEventListener("keydown",kd,true);removeEventListener("mousedown",md,true);if(c){MBDEV.ptt=c;mbDevSave();if(MB.me)mbGlobalPtt(true);toast("Push to talk: "+keyName(c))}sp.textContent=keyName(MBDEV.ptt)};
 const kd=ev=>{ev.preventDefault();ev.stopPropagation();done(ev.code==="Escape"?"":ev.code)},md=ev=>{const c=mbMouseCode(ev.button);if(!c)return;ev.preventDefault();ev.stopPropagation();done(c)};
 setTimeout(()=>{addEventListener("keydown",kd,true);addEventListener("mousedown",md,true)},50)};
const mbMouseCode=b=>({1:"MouseMiddle",3:"Mouse4",4:"Mouse5"})[b]||"";
ACT.mbJoin=a=>{const ch=MB.chans[+a];if(ch&&String(ch.name||"").startsWith("Watch: ")&&VK.share)VK.shareStop();mbSend({t:"join",channel:+a})};
ACT.mbMute=()=>{MB.muted=!MB.muted;mbSend({t:"mute",on:MB.muted});if(MB.muted){MB.stopAfter=2;MB.tx=false}mbDraw();if(typeof wtVoiceDraw==="function")wtVoiceDraw()};
ACT.mbDeaf=()=>{MB.deaf=!MB.deaf;MB.muted=MB.deaf||MB.muted;mbSend({t:"deaf",on:MB.deaf});mbDraw();if(typeof wtVoiceDraw==="function")wtVoiceDraw()};
ACT.mbBye=()=>{MB.rejoin=null;mbIdleStop();MB.noRetry=true;MB.resume=null;mbSend({t:"bye"});try{MB.ws.close()}catch(e){}MB.ws=null;MB.me=0;mbMicOff();mbGlobalPtt(false);VK.reset();mbDraw()};
ACT.mbCluster=()=>{MB.cfg=Object.assign(MB.cfg,{server:""});try{localStorage.setItem("at_mumble",JSON.stringify(MB.cfg))}catch(_){}mbConnect({server:""})};
// hold the space bar to talk, when no text box has the focus
// (0.7.6: or the key chosen under Audio settings; a key with Ctrl/Alt or a function key also works while typing)
const mbKeyOk=e=>e.code===MBDEV.ptt&&(MBDEV.ptt!=="Space"||!e.target.closest("input,textarea,select,button"))&&(!e.target.closest("input,textarea")||/^F\d+$|^Pause$|^ScrollLock$/.test(MBDEV.ptt));
addEventListener("keydown",e=>{if(e.repeat||!MB.me||!mbHere()||!mbKeyOk(e))return;e.preventDefault();mbTalk(true)});
addEventListener("keyup",e=>{if(e.code!==MBDEV.ptt||!MB.me||!MB.tx||MB.open&&!MB.held)return;mbTalk(false)});
addEventListener("mousedown",e=>{if(!MB.me||!mbHere()||mbMouseCode(e.button)!==MBDEV.ptt||!MBDEV.ptt.startsWith("Mouse"))return;e.preventDefault();if(!MB.tx||MB.open)mbTalk(true)});
addEventListener("mouseup",e=>{if(!MB.me||mbMouseCode(e.button)!==MBDEV.ptt||!MBDEV.ptt.startsWith("Mouse"))return;e.preventDefault();if(MB.tx||MB.held)mbTalk(false)});

// ---- 0.7.6: the microphone and speakers to use, a test for each, and the push-to-talk key ----
const MBDEV={in:"",out:"",ptt:"Space",vad:-50};try{Object.assign(MBDEV,JSON.parse(localStorage.getItem("at_mbdev")||"{}"))}catch(e){}
const mbDevSave=()=>{try{localStorage.setItem("at_mbdev",JSON.stringify(MBDEV))}catch(e){}};
function mbAudioIn(id){return VK.audioIn(id!==undefined?id:MBDEV.in)}
// the Windows app watches the push-to-talk key in every program, not only while this window has the focus
const mbVk=c=>{let m;if(c==="Space")return 32;if((m=/^Key([A-Z])$/.exec(c)))return m[1].charCodeAt(0);if((m=/^Digit(\d)$/.exec(c)))return 48+ +m[1];if((m=/^F(\d+)$/.exec(c)))return 111+ +m[1];
 return {MouseMiddle:4,Mouse4:5,Mouse5:6,ControlLeft:162,ControlRight:163,AltLeft:164,AltRight:165,ShiftLeft:160,ShiftRight:161,CapsLock:20,Pause:19,ScrollLock:145,Backquote:192,Insert:45,Home:36,End:35,PageUp:33,PageDown:34,Numpad0:96,NumpadAdd:107,NumpadSubtract:109,NumpadMultiply:106,NumpadDivide:111}[c]||0};
function mbGlobalPtt(on){if(!WV)return;try{WV.postMessage("win:ptt:"+(on?mbVk(MBDEV.ptt):0))}catch(e){}}
if(WV)WV.addEventListener("message",e=>{if(e.data==="ptt:1"&&MB.me&&(!MB.tx||MB.open)&&!document.hasFocus())mbTalk(true);else if(e.data==="ptt:0"&&(MB.tx||MB.held)&&(!MB.open||MB.held))mbTalk(false)});
function mbSink(){if(MB.ctx&&MB.ctx.setSinkId&&MBDEV.out!==undefined)MB.ctx.setSinkId(MBDEV.out||"").catch(()=>{});if(typeof VK!=="undefined"&&VK.setSink)VK.setSink(MBDEV.out||"")}
const keyName=c=>({MouseMiddle:"Middle mouse button",Mouse4:"Mouse button 4 (back)",Mouse5:"Mouse button 5 (forward)",Space:"Space bar",ControlLeft:"Left Ctrl",ControlRight:"Right Ctrl",AltLeft:"Left Alt",AltRight:"Right Alt",ShiftLeft:"Left Shift",ShiftRight:"Right Shift",CapsLock:"Caps Lock",Backquote:"` (backquote)"})[c]||c.replace(/^Key/,"").replace(/^Digit/,"").replace(/^Numpad/,"Numpad ");
// withVideo (0.8.2b): from the media player, which adds its video setting at the end
// opts.noShare: omit screen-share settings (for Watch Together where sharing isn't available)
ACT.mbAudio=async(a,b,withVideo,opts)=>{
 const noShare=!!(opts&&opts.noShare)||mbInWatch();
 // labels are only given once the page may use a microphone
 try{if(!VK.held){const s=await navigator.mediaDevices.getUserMedia({audio:true});s.getTracks().forEach(t=>t.stop())}}catch(e){}
 let devs=[];try{devs=await navigator.mediaDevices.enumerateDevices()}catch(e){}
 const ins=devs.filter(d=>d.kind==="audioinput"&&d.deviceId!=="default"&&d.deviceId!=="communications"),outs=devs.filter(d=>d.kind==="audiooutput"&&d.deviceId!=="default"&&d.deviceId!=="communications");
 const defIn=(devs.find(d=>d.kind==="audioinput"&&d.deviceId==="default")||{}).label||"",defOut=(devs.find(d=>d.kind==="audiooutput"&&d.deviceId==="default")||{}).label||"";
 const opt=(l,cur,def)=>`<option value="">${esc("In use now"+(def?": "+def.replace(/^Default - /,""):" (the system's choice)"))}</option>`+l.map((d,i)=>`<option value="${esc(d.deviceId)}" ${d.deviceId===cur?"selected":""}>${esc(d.label||"Device "+(i+1))}</option>`).join("");
 let ptt=MBDEV.ptt,stopTest=()=>{};
 const isOpen=MB.me?MB.open:MBDEV.mode==="open"; // not in voice yet: the saved choice
 const pttTip="Press the button, then the key to hold while talking. Space works when no text box has the focus; function keys (F1–F12), Pause and Scroll Lock work even while typing.";
 const micTestTip="Speak: the bar moves when the microphone hears you. You also hear yourself through the speakers below.";
 const echoTip="While others are heard, the open microphone needs a louder voice, so their voice coming back from your speakers is not sent back to them.";
 const r=await dialog({title:withVideo?"Voice and video settings":"Voice settings",ok:"Save",body:`<div class="vkvs">
  <div class="vkvscard">
   <div class="vkvshead"><b>${svg("mic",14)}Microphone</b><span class="xs muted" id="mdmstat">Input</span></div>
   <div class="vkvsrow">
    <label class="fld"><span>How you are heard</span><select id="mdmode"><option value="ptt" ${isOpen?"":"selected"}>Push to talk (hold key)</option><option value="open" ${isOpen?"selected":""}>Open microphone (voice activation)</option></select></label>
    <div class="vkvskeybox" id="mdpttf" ${isOpen?"hidden":""}><span class="vkvskeylbl">Key ${VK.tip(pttTip)}</span><button class="btn sm vkvskey" type="button" id="mdptt">${esc(keyName(ptt))}</button></div>
   </div>
   <label class="fld" id="mdvadf" ${isOpen?"":"hidden"}><span>Voice activation level: <b id="mdvadv">${+MBDEV.vad||-50} dB</b></span><input type="range" id="mdvad" min="-70" max="-10" step="1" value="${+MBDEV.vad||-50}"></label>
   <label class="fld"><span>Input device</span><select id="mdin">${opt(ins,MBDEV.in,defIn)}</select></label>
   <div class="vkvsmeter"><button class="btn sm" type="button" id="mdtin">${svg("audio",14)}Test mic</button><div class="bar mdmeter"><i id="mdlvl" style="width:0%;transition:width .08s"></i><b id="mdmark" title="Voice activation level" ${isOpen?"":"hidden"}></b></div>${VK.tip(micTestTip)}</div>
   <div class="vkvsdiv">
    <div class="vkvsnsrow">
     <label class="vkvsns"><span>Noise removal</span><select id="vkns"><option value="off"${VK.cfg.ns==="off"?" selected":""}>Off</option><option value="normal"${VK.cfg.ns==="normal"?" selected":""}>Normal (browser's own)</option><option value="strong"${VK.cfg.ns==="strong"?" selected":""}>Strong (RNNoise)</option></select></label>
     <div class="vkvsecho"><label class="row" style="gap:5px;cursor:pointer"><input type="checkbox" id="vkecho"${VK.cfg.echo?" checked":""}>Echo guard</label>${VK.tip(echoTip)}</div>
    </div>
   </div>
  </div>
  <div class="vkvscard">
   <div class="vkvshead"><b>${svg("audio",14)}Speakers &amp; Output</b><span class="xs muted">Output</span></div>
   <label class="fld"><span>Speakers or headset</span><select id="mdout" ${"setSinkId" in AudioContext.prototype?"":"disabled title=\"This browser always uses the system's choice\""}>${opt(outs,MBDEV.out,defOut)}</select><span class="xs muted">Only the voices play there. Games and other programs on this PC keep the device that Windows gives them.</span></label>
   <div class="vkvsvolrow"><button class="btn sm" type="button" id="mdtout">${svg("audio",14)}Test sound</button><label class="vkvsvol"><span>Volume</span><input type="range" id="mdov" min="0" max="200" step="5" value="${Math.round((VK.outVol==null?1:VK.outVol)*100)}"><b id="mdovv">${Math.round((VK.outVol==null?1:VK.outVol)*100)}%</b></label></div>
  </div>
  ${withVideo&&WV?wtHwHtml():""}
  ${VK.diagRowHTML()}
 </div>`,init:d=>{
  d.classList.add("vkvsdlg");
  wtHwWire(d);
  const lvl=d.querySelector("#mdlvl"),bin=d.querySelector("#mdtin"),ms=d.querySelector("#mdmstat");
  stopTest=()=>{if(bin._s){bin._s.getTracks().forEach(t=>t.stop());bin._c.close().catch(()=>{});bin._s=null;cancelAnimationFrame(bin._r);lvl.style.width="0%";bin.innerHTML=svg("audio",14)+"Test mic";if(ms)ms.textContent="Input"}};
  bin.onclick=async e=>{e.preventDefault();if(bin._s){stopTest();return}
   try{const want=d.querySelector("#mdin").value,s=await VK.micOpen(mbAudioIn(want),want);if(VK.micFell)toast(VK.micFell,6000);const c=new AudioContext();if(c.setSinkId)await c.setSinkId(d.querySelector("#mdout").value||"").catch(()=>{});
    const src=c.createMediaStreamSource(s),an=c.createAnalyser();an.fftSize=1024;src.connect(an);const dl=c.createDelay(1);dl.delayTime.value=0.25;src.connect(dl);dl.connect(c.destination);
    bin._s=s;bin._c=c;bin.innerHTML=svg("x",14)+"Stop test";if(ms)ms.innerHTML='<span style="color:#6ee7b7">● Monitoring</span>';const buf=new Float32Array(an.fftSize);
    const tick=()=>{an.getFloatTimeDomainData(buf);let q=0;for(const v of buf)q+=v*v;const db=20*Math.log10(Math.sqrt(q/buf.length)+1e-9);lvl.style.width=Math.max(0,Math.min(100,(db+70)/60*100))+"%";lvl.style.background=db>=+d.querySelector("#mdvad").value?"var(--good)":"var(--muted)";bin._r=requestAnimationFrame(tick)};tick();
    setTimeout(stopTest,15000)}catch(x){toast("The microphone could not be used: "+x.message,6000)}};
  d.querySelector("#mdin").onchange=()=>{if(bin._s){stopTest();bin.click()}};
  d.querySelector("#mdtout").onclick=async e=>{e.preventDefault();const c=new AudioContext();try{if(c.setSinkId)await c.setSinkId(d.querySelector("#mdout").value||"")}catch(x){toast(x.message)}
   const o=c.createOscillator(),g=c.createGain();o.connect(g);g.connect(c.destination);[523.25,659.25,783.99].forEach((f,i)=>o.frequency.setValueAtTime(f,c.currentTime+i*0.25));g.gain.setValueAtTime(0.2,c.currentTime);g.gain.exponentialRampToValueAtTime(0.001,c.currentTime+0.9);o.start();o.stop(c.currentTime+0.95);setTimeout(()=>c.close().catch(()=>{}),1200)};
  const kb=d.querySelector("#mdptt");kb.onclick=e=>{e.preventDefault();kb.textContent="Press a key or mouse button…";
   const fin=()=>{kb.textContent=keyName(ptt);removeEventListener("keydown",h,true);removeEventListener("mousedown",m,true)};
   const h=ev=>{ev.preventDefault();ev.stopPropagation();if(ev.code!=="Escape")ptt=ev.code;fin()},m=ev=>{const c=mbMouseCode(ev.button);if(!c)return;ev.preventDefault();ev.stopPropagation();ptt=c;fin()};
   setTimeout(()=>{addEventListener("keydown",h,true);addEventListener("mousedown",m,true)},50)};
  // only what applies to the chosen way of being heard: the key for push to talk, the level for the open microphone
  const mode=d.querySelector("#mdmode");mode.onchange=()=>{const open=mode.value==="open";d.querySelector("#mdpttf").hidden=open;d.querySelector("#mdvadf").hidden=!open;d.querySelector("#mdmark").hidden=!open};
  const vad=d.querySelector("#mdvad"),mark=d.querySelector("#mdmark"),vv=d.querySelector("#mdvadv");const sv=()=>{mark.style.left=((+vad.value+70)/60*100)+"%";vv.textContent=vad.value+" dB"};vad.oninput=sv;sv();
  const ov=d.querySelector("#mdov"),ovv=d.querySelector("#mdovv");if(ov)ov.oninput=()=>{ovv.textContent=ov.value+"%";VK.setOutVol(+ov.value/100)};
  VK.diagWire(d,()=>{
   const w=(typeof WT!=="undefined"&&WT.w)?WT.w:null;
   const vid=w&&w.vid,mse=w&&w.mse&&w.mse.info;
   const curCh=(MB.me&&MB.chans[(MB.users[MB.me]||{}).channel||0])||{};
   return {
    activity:withVideo?"Watch Together":"Voice",
    audioCtx:MB.ctx,
    voice:{
     connected:!!(MB.ws&&MB.ws.readyState===1&&MB.me),
     channel:curCh.name||"",
     usersInRoom:Object.keys(MB.users||{}).length,
     mode:MB.open?"open":"ptt",
     pttKey:MBDEV.ptt,
     vadDb:MBDEV.vad,
     muted:!!MB.muted,
     deafened:!!MB.deaf,
     server:MB.cfg.server||"cluster-builtin",
    },
    watch:w?{
     roomId:w.id,
     host:w.room&&w.room.host,
     members:w.room&&w.room.members?w.room.members.length:0,
     file:w.room&&w.room.name,
     playing:w.room&&w.room.playing,
     rate:w.room&&w.room.rate,
     clockOffsetMs:Math.round(w.off||0),
     rttMs:Math.round(w.rtt||0),
     playbackMode:mse?"MSE/transcode":"direct",
     mseType:mse?mse.type:"",
     videoMode:mse?mse.vm:"",
     videoEncoder:mse&&mse.vm==="x"&&mse.probe?mse.probe.vxEnc||"":"",
     videoHardware:mse&&mse.vm==="x"&&mse.probe?!!mse.probe.vxHw:false,
     sourceVideoCodec:mse&&mse.probe&&mse.probe.video?mse.probe.video.codec||"":"",
     audioMode:mse?mse.am:"",
     sourceAudioCodec:mse&&mse.probe&&mse.probe.audio?mse.probe.audio.codec||"":"",
     selectedAudioCodec:mse?mse.ac:"",
     probe:mse?mse.probe:"",
     videoReadyState:vid?vid.readyState:"",
     videoNetworkState:vid?vid.networkState:"",
     videoSize:vid?`${vid.videoWidth}x${vid.videoHeight}`:"",
     videoVolume:vid?Math.round(vid.volume*100)+"%":"",
     videoMuted:vid?vid.muted:"",
     videoError:vid&&vid.error?vid.error.message||("code "+vid.error.code):"",
     webkitAudioDecodedBytes:vid&&"webkitAudioDecodedByteCount" in vid?vid.webkitAudioDecodedByteCount:undefined,
     webkitVideoDecodedBytes:vid&&"webkitVideoDecodedByteCount" in vid?vid.webkitVideoDecodedByteCount:undefined,
     mozHasAudio:vid&&"mozHasAudio" in vid?vid.mozHasAudio:undefined,
     lastError:w.lastErr||"",
     hwDecode:typeof wtHw==="function"?wtHw():undefined,
    }:undefined,
   };
  });
 },onOk:(v,d)=>{d._mode=d.querySelector("#mdmode").value;MBDEV.mode=d._mode;MBDEV.in=d.querySelector("#mdin").value;MBDEV.out=d.querySelector("#mdout").value;MBDEV.ptt=ptt;MBDEV.vad=+d.querySelector("#mdvad").value;const ov=d.querySelector("#mdov");if(ov)VK.setOutVol(+ov.value/100);d._ns=VK.cfg.ns;VK.cfgRead(d);d._nsChanged=d._ns!==VK.cfg.ns;return true}});
 stopTest();
 if(!r)return;mbDevSave();mbSink();
 // 0.8.0: push to talk or open microphone is chosen here as well (one settings dialog)
 {const on=MBDEV.mode==="open";mbSend({t:"ptt",on:!on});if(MB.open!==on){MB.open=on;MB.held=false;MB.vadOn=false;MB.hang=0;if(MB.me){await mbTalk(on,"open");if(!on){MB.stopAfter=2;MB.tx=false}}if(typeof wtVoiceDraw==="function")wtVoiceDraw();mbDraw()}}
 // a new microphone takes effect at once
 if(MB.enc){const was=MB.tx;mbMicOff();if(!VK.cfg.stay)VK.micRelease();if(was||MB.open)mbTalk(true,MB.open?"open":undefined)}else if(!VK.cfg.stay)VK.micRelease();if(MB.me&&mbKeep())VK.micHold(MBDEV.in);
 if(MB.me)mbGlobalPtt(true);toast("Saved. Push to talk: "+keyName(MBDEV.ptt))};
