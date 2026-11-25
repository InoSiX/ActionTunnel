"use strict";
// Activities (0.7.0): Chat, an IRC server on the Cluster Master where everyone shows as
// account@device, and Website backup, whole websites saved so they work offline.

IC.activities='<path d="M4 5h16v10H8l-4 4z"/><path d="M8 9h8M8 12h5"/>';
IC.chat='<path d="M4 5h16v10H8l-4 4z"/>';
const masterId=()=>(S.site&&S.site.nodes.find(n=>n.relay)||{}).id||S.me.node;
VIEWS.activities=V=>{const t=S.sub||"chat";
 V.innerHTML=head("Activities","Things to do together in the cluster")+tabs([["chat","Chat"],["websites","Website backup"]],t)+`<div id="actv"></div>`;
 if(t==="websites")return websitesView($("#actv"));chatView($("#actv"))};

// ---------- Chat ----------
const CH={seq:0,msgs:[],chans:[],me:"",cur:"#general",avatars:{},loop:0,unread:{}};
try{CH.joined=JSON.parse(localStorage.getItem("at_chatch")||'["#general"]')}catch(e){CH.joined=["#general"]}
try{CH.cur=localStorage.getItem("at_chatcur")||"#general"}catch(e){}
function chatSave(){try{localStorage.setItem("at_chatch",JSON.stringify(CH.joined));localStorage.setItem("at_chatcur",CH.cur)}catch(e){}}
function chatView(el){const m=nodeById(masterId());
 el.innerHTML=`<section class="card chatc"><div class="chatl"><div class="row between"><b class="small">Channels</b><button class="btn icon ghost sm" data-act="chatJoin" title="Join or create a channel" aria-label="Join a channel">${svg("plus",16)}</button></div><div id="chchans" class="col" style="gap:2px"></div>
  <p class="xs muted" style="margin-top:auto">IRC programs: <span class="mono">${esc(m?((m.nets||[])[0]||{}).ip||m.name:"")}</span>:6697 (TLS). Server password: <i>account:password</i>.</p></div>
  <div class="chatm"><div class="row between" style="padding:8px 12px;border-bottom:1px solid var(--line)"><div><b id="chname"></b> <span class="xs muted" id="chtopic"></span></div><span class="xs muted" id="chme"></span></div>
   <div id="chlog" class="chlog" role="log" aria-live="polite"><p class="empty">Connecting to the chat on ${esc(m?m.name:"the Cluster Master")}…</p></div>
   <form id="chform" class="row nowrap" style="padding:8px;border-top:1px solid var(--line);gap:6px" autocomplete="off"><input id="chin" placeholder="Message · /me waves · /join #name · /topic …" maxlength="2000" aria-label="Message"><button class="btn pri">Send</button></form></div>
  <div class="chatu"><b class="small">Here</b><div id="chusers" class="col" style="gap:4px;margin-top:6px"></div></div></section>`;
 $("#chform").onsubmit=async e=>{e.preventDefault();const i=$("#chin"),t=i.value.trim();if(!t)return;i.value="";
  try{const r=await api("/api/chat","POST",{chan:CH.cur,text:t,device:S.me.node},masterId());if(r.chan){if(!CH.joined.includes(r.chan))CH.joined.push(r.chan);CH.cur=r.chan;chatSave();chatDraw()}if(r.left){CH.joined=CH.joined.filter(x=>x!==r.left);if(!CH.joined.length)CH.joined=["#general"];CH.cur=CH.joined[0];chatSave();chatDraw()}}
  catch(err){toast(err.message);i.value=t}};
 chatDraw();chatPump()}
async function chatPump(){const id=++CH.loop;let fails=0;
 while(id===CH.loop&&S.view==="activities"&&(S.sub||"chat")==="chat"){
  try{const r=await api(`/api/chat?since=${CH.seq}&wait=${CH.seq?1:0}&chans=${encodeURIComponent(CH.joined.join(","))}&device=${encodeURIComponent(S.me.node)}`,undefined,undefined,masterId());if(id!==CH.loop)return;fails=0;
   const fresh=r.msgs.filter(x=>x.seq>CH.seq);CH.msgs=CH.msgs.concat(fresh).slice(-3000);CH.seq=r.seq;CH.chans=r.channels;CH.me=r.me;Object.assign(CH.avatars,r.avatars||{});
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
  if(x.kind==="join"||x.kind==="part"||x.kind==="topic"){last="";return `<p class="chev xs muted">${time} · <b>${esc(x.nick)}</b> ${x.kind==="topic"?"set the topic: "+esc(x.text):x.kind==="join"?"joined":"left"+(x.text&&x.text!=="left"?" ("+esc(x.text)+")":"")}</p>`}
  const same=last===x.nick&&x.t-lastT<300;last=x.nick;lastT=x.t;const mine=x.nick===CH.me;
  return `<div class="chmsg${same?" cont":""}${mine?" mine":""}">${same?'<span class="chav"></span>':`<span class="chav">${avatarHTML(x.user,CH.avatars[x.user],32)}</span>`}<div class="grow" style="min-width:0">${same?"":`<div class="row nowrap" style="gap:8px"><b class="small">${esc(x.nick)}</b><span class="xs muted">${time}</span></div>`}
   <div class="chtext${x.kind==="action"?" act":""}">${x.kind==="action"?"* "+esc(x.nick)+" ":""}${chatLinks(x.text)}</div></div></div>`}).join(""):`<p class="empty">No messages in ${esc(CH.cur)} yet. Say hello.</p>`;
 if(scroll===undefined||atEnd||scroll===true&&atEnd)log.scrollTop=log.scrollHeight}
const chatLinks=t=>esc(t).replace(/https?:\/\/[^\s<]+/g,u=>`<a href="${u}" target="_blank" rel="noopener noreferrer">${u}</a>`).replace(/\n/g,"<br>");
ACT.chatGo=a=>{CH.cur=a;CH.unread[a]=0;if(!CH.joined.includes(a)){CH.joined.push(a);CH.seq=Math.max(0,CH.seq);chatPump()}chatSave();chatDraw(true);$("#chin").focus()};
ACT.chatJoin=async()=>{const r=await dialog({title:"Join a channel",fields:[{key:"name",label:"Channel (a new name creates it)",value:"#",required:true}],ok:"Join"});if(!r)return;let n=r.name.trim();if(!n.startsWith("#"))n="#"+n;
 try{await api("/api/chat","POST",{chan:CH.cur,text:"/join "+n,device:S.me.node},masterId());if(!CH.joined.includes(n))CH.joined.push(n);CH.cur=n;chatSave();chatPump()}catch(e){toast(e.message)}};

// ---------- Website backup ----------
async function websitesView(el){el.innerHTML='<p class="empty">Loading…</p>';let r,jobs=[];
 try{[r,jobs]=await Promise.all([api("/api/websites"),api("/api/jobs").then(x=>x.jobs).catch(()=>[])])}catch(e){el.innerHTML=`<p class="empty">${esc(e.message)}</p>`;return}
 S.websites=r.websites;const mn=nodeName(r.master||masterId());
 const last=id=>jobs.filter(j=>j.mode==="website"&&j.website===id).sort((a,b)=>(b.created||0)-(a.created||0))[0];
 el.innerHTML=`<section class="card"><div class="row between"><div><h3>Saved websites</h3><p class="small muted">A whole website saved so it opens and works from the copy: its pages and everything they use (scripts, styles, pictures, fonts, videos and sound). ${esc(mn)}, the Cluster Master, downloads unless you choose another device.</p></div>${canAny("files.transfer")?`<button class="btn pri" data-act="webAdd">${svg("plus",16)}Add a website</button>`:""}</div>
  ${r.websites.length?`<div class="col" style="gap:8px;margin-top:8px">${r.websites.map(w=>{const x=w.site,j=last(w.id),st=j?j.status:"";
   return `<div class="card" style="padding:12px"><div class="row between nowrap"><div class="row nowrap" style="gap:10px;min-width:0">${svg("globe",22)}<div style="min-width:0"><b class="ell" style="display:block">${esc(x.name)}</b><a class="xs ell" href="${esc(x.url)}" target="_blank" rel="noopener noreferrer" style="display:block">${esc(x.url)}</a></div></div>
    <div class="row nowrap" style="gap:6px">${canAny("files.transfer")?`<button class="btn sm pri" data-act="webRun" data-arg="${esc(w.id)}" ${st==="running"||st==="queued"||st==="waiting"?"disabled":""}>${svg("download",14)}Save now</button><button class="btn sm icon ghost" data-act="webAdd" data-arg="${esc(w.id)}" aria-label="Edit" title="Edit">${svg("edit",14)}</button><button class="btn sm icon ghost danger" data-act="webDel" data-arg="${esc(w.id)}" aria-label="Remove" title="Remove">${svg("trash",14)}</button>`:""}</div></div>
    <p class="xs muted" style="margin-top:6px">Into ${esc(locLabel(x.dst))} · on ${esc(x.exec?nodeName(x.exec):mn)} · ${x.depth||3} links deep, ${x.maxPages||500} pages and ${bytes((x.maxMb||4096)*1048576)} at most${x.subs?" · subdomains too":""}</p>
    ${j?`<div class="row between small" style="margin-top:4px"><span class="${st==="failed"?"crit":st==="done"?"good":"acc"}">${st==="done"?`Saved ${ago(j.finished)} · ${j.filesDone} files · ${bytes(j.done)}${j.skipped?" · "+j.skipped+" could not be saved":""}`:st==="failed"?"Failed: "+esc(j.error||""):`${esc(cap(st))} on ${esc(j.nodeName)} · ${j.filesDone} of ${j.files} files · ${bytes(j.done)}`}</span>${st==="done"?`<button class="btn sm ghost" data-act="webOpen" data-arg="${esc(x.dst)}">Show in Files</button>`:""}</div>`:""}</div>`}).join("")}</div>`
   :`<p class="empty">No websites saved yet. Add one: Action Tunnel asks for its address and where to keep the copy.</p>`}</section>`;
 // follow running ones
 if(jobs.some(j=>j.mode==="website"&&!j.finished)){clearTimeout(S.webT);S.webT=setTimeout(()=>{if(S.view==="activities"&&S.sub==="websites")websitesView(el)},3000)}}
ACT.webOpen=a=>{F.panes[0].loc=a;go("files")};
ACT.webDel=async a=>{const w=(S.websites||[]).find(x=>x.id===a);if(!w||!await confirmDo(`Remove <b>${esc(w.site.name)}</b> from the list? Copies already saved stay.`,"Remove",true))return;await api("/api/websites?id="+encodeURIComponent(a),"DELETE");route()};
// the wizard: the address, where to keep it, then (optionally) how much of it
ACT.webAdd=async a=>{const w=a?((S.websites||[]).find(x=>x.id===a)||{}).site:null;if(!F.roots)try{F.roots=await api("/api/fs/roots")}catch(e){toast(e.message);return}
 const x=w||{url:"https://",depth:3,maxPages:500,maxMb:4096,exec:""},mn=nodeName(masterId());let defRoot=x.dst||"";
 if(!defRoot){const m=F.roots.nodes.find(n=>n.id===masterId()&&n.folders.length)||F.roots.nodes.find(n=>n.folders.length);defRoot=m?`n/${m.id}/${m.folders[0]}`:""}
 const rootOf=l=>l.split("/").slice(0,l.startsWith("n/")?3:2).join("/"),subOf=l=>l.split("/").slice(l.startsWith("n/")?3:2).join("/");
 const r=await dialog({title:a?"Edit website":"Add a website",ok:a?"Save":"Save and download now",
  body:`<p class="small muted">Step 1: the address. Step 2: where the copy goes (by default on ${esc(mn)}, the Cluster Master, which also does the downloading).</p>`,
  fields:[{key:"url",label:"Website address",value:x.url,required:true,placeholder:"https://example.com/"},{key:"name",label:"Name in the list (optional)",value:x.name||""},
   {key:"root",label:"Save on",type:"select",value:rootOf(defRoot),options:[]},{key:"sub",label:"Folder in it",value:defRoot?subOf(defRoot)||"Website backups":"Website backups"},
   {key:"exec",label:"Download with",type:"select",value:x.exec||"",options:[["",mn+" (Cluster Master)"]].concat(S.site.nodes.filter(n=>n.id!==masterId()).map(n=>[n.id,n.name]))},
   {key:"depth",label:"Links to follow from the first page",type:"number",value:x.depth||3,min:0,max:20},{key:"maxPages",label:"Pages at most",type:"number",value:x.maxPages||500,min:1,max:20000},
   {key:"maxMb",label:"Size at most (MB)",type:"number",value:x.maxMb||4096,min:10,max:200000},{key:"subs",label:"Also pages on its subdomains (blog.example.com…)",type:"check",value:!!x.subs}],
  init:d=>{d.querySelector('[name="root"]').innerHTML=rootOptions(rootOf(defRoot)||"")},
  onOk:async v=>{let u=v.url.trim();if(!/^https?:\/\//i.test(u))u="https://"+u;const dst=[v.root,v.sub.trim().replace(/^\/+|\/+$/g,"")].filter(Boolean).join("/");
   const rec={url:u,name:v.name.trim(),dst,exec:v.exec,depth:+v.depth,maxPages:+v.maxPages,maxMb:+v.maxMb,subs:!!v.subs};
   const s=await api("/api/websites","POST",Object.assign({id:a||""},rec));return {id:s.id,rec}}});
 if(!r)return;if(!a)await webStart(r.id,r.rec);else route()};
ACT.webRun=a=>{const w=(S.websites||[]).find(x=>x.id===a);if(w)webStart(a,w.site)};
// runs it; when the Cluster Master cannot get the site, offers to download from this device
async function webStart(id,x,exec){let j;try{j=await api("/api/jobs","POST",{mode:"website",src:[x.url],dst:x.dst,depth:x.depth,maxPages:x.maxPages,maxMb:x.maxMb,subs:!!x.subs,website:id,exec:exec||x.exec||"",wake:true,name:"Website "+(x.name||x.url)})}catch(e){toast(e.message,6000);return}
 toast("Saving "+(x.name||x.url)+" on "+j.nodeName+"…",5000);route();
 const t0=Date.now(),poll=async()=>{let l;try{l=(await api("/api/jobs")).jobs}catch(e){return}const k=l.find(y=>y.id===j.id);if(!k)return;
  if(!k.finished){if(Date.now()-t0<6*3600e3)setTimeout(poll,4000);return}
  if(k.status==="done"){toast(`${x.name||x.url} saved: ${k.filesDone} files, ${bytes(k.done)}`,7000);return}
  if(k.status!=="failed")return;
  const here=S.me.node;if(k.node!==here&&nodeById(here)){
   if(await dialog({title:"Download from this device instead?",ok:"Download from "+nodeName(here),body:`<p>${esc(nodeName(k.node))} could not save <b>${esc(x.name||x.url)}</b>:</p><p class="small crit">${esc(k.error||"")}</p><p class="small">Some sites refuse other networks or automatic downloads. ${esc(nodeName(here))}, the device you are using, can try instead; the copy still goes to ${esc(locLabel(x.dst))}.</p>`}))webStart(id,x,here)}
  else dialog({title:"The website could not be saved",cancel:"Close",body:`<p class="small crit">${esc(k.error||"")}</p>`})};
 setTimeout(poll,3000)}
