"use strict";
// Activities › Moonlight (after 1.0.18): play on another PC with the least delay. Sunshine shares
// the one PC, Moonlight plays on the other; this page starts, pairs and points them (moonlight.go).
const MOON={busy:false};
const moonKey=(k,d)=>{try{return localStorage.getItem("at_moon_"+k)||d}catch(e){return d}};
const moonKeep=(k,v)=>{try{localStorage.setItem("at_moon_"+k,v)}catch(e){}};
const moonDo=(n,action,b)=>api("/api/moonlight","POST",Object.assign({action},b||{}),n);
function actMoon(el){
 const ok=x=>x.os==="windows"&&can("remote.desktop",x.id),pcs=S.site.nodes.filter(ok);
 if(pcs.length<1){el.innerHTML=`<section class="card"><h3>Moonlight</h3><p class="small muted">Moonlight plays the games of one Windows PC on another. No Windows PC of this cluster is one you may use.</p></section>`;return}
 const by=id=>pcs.find(x=>x.id===id),me=by(S.me.node);
 const host=by(moonKey("host",""))||pcs.find(x=>x.online&&x!==me)||pcs[0];
 let play=by(moonKey("play",""));if(!play||play===host)play=me&&me!==host?me:pcs.find(x=>x!==host&&x.online)||pcs.find(x=>x!==host)||null;
 const opts=(l,s)=>l.map(x=>`<option value="${esc(x.id)}"${s&&x.id===s.id?" selected":""}>${esc(x.name)}${x.online?"":" (asleep)"}</option>`).join("");
 el.innerHTML=`<div class="row" style="margin-bottom:12px;gap:10px;flex-wrap:wrap"><label class="f">PC that shares<select id="mnh">${opts(pcs,host)}</select></label>
  <label class="f">PC you play on<select id="mnp">${play?opts(pcs.filter(x=>x!==host),play):'<option value="">No other Windows PC</option>'}</select></label></div><div id="mnv" class="col" style="gap:16px"><section class="card"><p class="small muted"><span class="spin"></span> Loading…</p></section></div>`;
 el.querySelector("#mnh").onchange=e=>{moonKeep("host",e.target.value);actMoon(el)};
 el.querySelector("#mnp").onchange=e=>{moonKeep("play",e.target.value);actMoon(el)};
 moonDraw(el.querySelector("#mnv"),host,play)}
async function moonDraw(v,host,play,err){
 const get=n=>n?n.online?api("/api/moonlight",undefined,undefined,n.id).catch(e=>({fail:e.message})):Promise.resolve({fail:n.name+" is asleep."}):Promise.resolve(null);
 const [h,p]=await Promise.all([get(host),get(play)]);if(!v.isConnected)return;
 const need=(n,r,id,prog,what)=>!r||r.fail||r[id]?"":`<div class="row" style="gap:10px;margin:6px 0"><p class="small warn grow" style="margin:0">${esc(n.name)} needs ${prog}, free and open source, ${what}.</p>${can("devices.config",n.id)?`<button class="btn sm pri" type="button" data-mninst="${id}" data-n="${esc(n.id)}">${svg("download",14)}Install ${prog}</button>`:'<span class="xs muted">Someone who manages that PC can install it.</span>'}</div>`;
 const fails=[h,p].filter(r=>r&&r.fail).map(r=>`<p class="small crit">${esc(r.fail)}</p>`).join("");
 const ready=h&&p&&!h.fail&&!p.fail&&h.sunshine&&p.moonlight;
 const sel=(k,l,d)=>`<select data-mnk="${k}">${l.map(x=>`<option value="${x[0]}"${String(x[0])===moonKey(k,d)?" selected":""}>${esc(x[1])}</option>`).join("")}</select>`;
 const chk=(k,label,d,title)=>`<label class="row nowrap small" style="gap:6px" title="${esc(title)}"><input type="checkbox" data-mnk="${k}"${moonKey(k,d)==="1"?" checked":""}>${esc(label)}</label>`;
 const cl=(h&&h.clients)||[],wait=(h&&h.waiting)||[],open=h&&h.openUntil>0&&h.ip;
 v.innerHTML=`<section class="card"><h3>Moonlight${play?`: play ${esc(host.name)} on ${esc(play.name)}`:""}</h3>
  <p class="small muted">The least delay between two Windows PCs: the picture, sound and controller go straight between Sunshine on ${esc(host.name)} and Moonlight on ${play?esc(play.name):"the other PC"}, with no browser in between. For friends who should not have to install anything, use Play Together.</p>
  ${fails}${need(host,h,"sunshine","Sunshine","to share its screen")}${play?need(play,p,"moonlight","Moonlight","to play"):`<p class="small warn">Choose a second Windows PC to play on, or let a friend in below.</p>`}
  ${h&&!h.fail&&!h.vigem?`<div class="row" style="gap:10px;margin:6px 0"><p class="small warn grow" style="margin:0">Controllers need the free ViGEmBus driver on ${esc(host.name)}.</p>${can("devices.config",host.id)?`<button class="btn sm" type="button" data-mninst="vigembus" data-n="${esc(host.id)}">${svg("download",14)}Install ViGEmBus</button>`:""}</div>`:""}
  ${ready&&!p.desktop?`<p class="small warn">Nobody is signed in to ${esc(play.name)}'s desktop, so Moonlight cannot open there yet.</p>`:""}
  <p class="xs muted hide" id="mninst"></p>
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:10px">
   <label class="f">Picture${sel("size",[["1280x720","720p"],["1920x1080","1080p"],["1920x1200","1200p"],["2560x1440","1440p"],["3840x2160","4K"]],"1920x1080")}</label>
   <label class="f">Frame rate${sel("fps",[[0,"Automatic"],[60,"60 fps"],[90,"90 fps"],[120,"120 fps"],[144,"144 fps"]],"0")}</label>
   <label class="f">Quality${sel("kbps",[[0,"Automatic"],[8000,"8 Mbps (weak connection)"],[15000,"15 Mbps"],[30000,"30 Mbps"],[50000,"50 Mbps"],[80000,"80 Mbps"]],"0")}</label></div>
  <div class="row" style="flex-wrap:wrap;gap:14px;margin-top:10px">${chk("hsound","Sound on "+host.name+" too","1","Off: that PC goes quiet while you play")}${chk("even","Smoother motion (adds delay)","0","Waits for the screen's next refresh: no tearing, up to a few frames later")}${chk("stats","Show delay figures","0","Moonlight's own figures in the corner of the picture")}</div>
  <p class="xs muted" style="margin-top:8px">Automatic is 120 fps at 50 Mbps on the home network and 60 fps at 15 Mbps away from it.</p>
  <div class="row" style="margin-top:10px;gap:8px"><button class="btn pri" type="button" id="mngo"${ready&&!MOON.busy?"":" disabled"}>${svg("play",16)}Play</button><button class="btn sm ghost" type="button" id="mnre"${ready?"":" disabled"} title="When Moonlight says this PC is not paired">Pair again</button>${h&&h.up?`<button class="btn sm ghost" type="button" id="mnstop" title="Ends everyone's game and closes Sunshine. It also closes by itself after 30 quiet minutes">Stop sharing</button>`:""}</div>
  <p class="small hide" id="mnst" role="status"></p><p class="small crit${err?"":" hide"}" id="mnerr">${esc(err||"")}</p>
  <p class="xs muted">To leave the game: Ctrl+Alt+Shift+Q, or Start+Select+L1+R1 on the controller.</p></section>
 ${h&&!h.fail&&h.sunshine?`<section class="card"><div class="row between"><h3>Players on ${esc(host.name)}</h3><button class="btn sm" type="button" id="mnref">${svg("refresh",14)}Refresh</button></div>
  ${h.streaming?`<p class="small good">${svg("check",14)} Someone is playing now.</p>`:""}
  ${cl.length?`<div class="col" style="gap:4px">${cl.map(c=>`<div class="row nowrap" style="gap:8px">${svg("user",14)}<span class="small ell grow">${esc(c.name.replace(/^Action Tunnel: /,""))}</span><button class="btn sm ghost" type="button" data-mnrm="${esc(c.uuid)}">Remove</button></div>`).join("")}</div>`:`<p class="small muted">Nobody is paired yet. Your own PCs pair by themselves when you press Play.</p>`}
  <label class="row nowrap small" style="gap:6px;margin-top:10px"><input type="checkbox" id="mndesk"${h.desk?" checked":""}>Players may also use the mouse and keyboard of ${esc(host.name)}</label>
  <p class="xs muted">Off: players only send their controllers. This goes for everyone who plays on this PC.</p>
  <h4 class="lbl" style="margin-top:14px">Let a friend in</h4>
  <p class="small muted">Your friend installs Moonlight (Windows, Mac, Linux, phone or TV), adds this PC by its address, opens it and reads you the 4-digit PIN. ${(h.addrs||[])[0]?`At home the address is <span class="mono">${esc(h.addrs[0])}</span>; f`:"F"}rom outside, open it to the internet first.</p>
  ${open?`<div class="row" style="gap:8px;flex-wrap:wrap">${copyField("Address",h.ip,h.ip)}</div><div class="row" style="gap:8px;margin-top:6px"><span class="small grow">Open to the internet until ${esc(when(h.openUntil))}. Friends are forgotten then.</span><button class="btn sm crit" type="button" id="mnclose">Close now</button></div>`
  :`<div class="row" style="gap:8px;margin-top:6px"><label class="f">Open to the internet for<select id="mnhrs"><option value="2">2 hours</option><option value="4" selected>4 hours</option><option value="12">12 hours</option></select></label><button class="btn sm" type="button" id="mnopen">${svg("globe",14)}Open</button></div>`}
  <div class="row end" style="gap:8px;margin-top:10px;flex-wrap:wrap">${wait.length>1?`<label class="f">Who<select id="mnwho">${wait.map(x=>`<option value="${esc(x.id)}">${esc(x.name||"Player")} (${esc(x.address||"")})</option>`).join("")}</select></label>`:""}
   <label class="f">Friend's name<input type="text" id="mnfn" maxlength="25" placeholder="e.g. Sam"></label><label class="f">PIN<input type="text" id="mnpin" inputmode="numeric" maxlength="4" size="5" autocomplete="off"></label><button class="btn sm pri" type="button" id="mnlet">Let in</button></div></section>`:""}`;
 const q=s=>v.querySelector(s),redraw=e=>moonDraw(v,host,play,e),on=(s,f)=>{const x=q(s);if(x)x.onclick=async()=>{x.disabled=true;let e;try{await f(x)}catch(z){e=z.message}redraw(e)}};
 v.querySelectorAll("[data-mnk]").forEach(x=>x.onchange=()=>moonKeep(x.dataset.mnk,x.type==="checkbox"?(x.checked?"1":"0"):x.value));
 v.querySelectorAll("[data-mninst]").forEach(b=>b.onclick=()=>moonInstall(v,b,redraw));
 v.querySelectorAll("[data-mnrm]").forEach(b=>b.onclick=async()=>{b.disabled=true;try{await moonDo(host.id,"unpair",{uuid:b.dataset.mnrm});redraw()}catch(e){redraw(e.message)}});
 on("#mnref",async()=>{});
 on("#mnclose",()=>moonDo(host.id,"close"));
 on("#mnopen",()=>moonAsk(host,()=>moonDo(host.id,"open",{hours:+q("#mnhrs").value})));
 on("#mnlet",()=>moonDo(host.id,"friend",{pin:q("#mnpin").value.trim(),name:q("#mnfn").value.trim(),id:(q("#mnwho")||{}).value||""}).then(()=>toast("They are in")));
 on("#mnstop",async()=>{if(await confirmDo(`Stop sharing ${esc(host.name)}? Anyone who is playing drops out.`,"Stop sharing",true))await moonDo(host.id,"stop")});
 const dk=q("#mndesk");if(dk)dk.onchange=async()=>{dk.disabled=true;try{await moonAsk(host,()=>moonDo(host.id,"desk",{desk:dk.checked}));redraw()}catch(e){redraw(e.message)}};
 const go=again=>async()=>{const st=q("#mnst"),say=t=>{st.classList.remove("hide");st.innerHTML=`<span class="spin"></span> ${esc(t)}`};
  MOON.busy=true;q("#mngo").disabled=q("#mnre").disabled=true;q("#mnerr").classList.add("hide");let e;
  try{await moonPlay(host,play,again,say);toast("Moonlight is opening on "+play.name,5000)}catch(z){e=z.message}
  MOON.busy=false;if(v.isConnected)redraw(e)};
 q("#mngo").onclick=go(false);q("#mnre").onclick=go(true)}
// moonAsk: a Sunshine that was set up by hand has its own sign-in; it is asked for once
async function moonAsk(host,f){try{return await f()}catch(e){if(!e.data||!e.data.login)throw e;
 const r=await dialog({title:"Sunshine's sign-in",ok:"Sign in",body:`<p class="small muted">Sunshine on ${esc(host.name)} was set up before, with a user name and password for its own page. Type them once.</p>`,
  fields:[{key:"user",label:"User name",required:true},{key:"pass",label:"Password",type:"password",required:true}],onOk:x=>moonDo(host.id,"login",{user:x.user,pass:x.pass})});
 if(!r)throw new Error("Sunshine's sign-in is needed to go on");return f()}}
async function moonPlay(host,play,again,say){
 say("Starting Sunshine on "+host.name+"…");await moonAsk(host,()=>moonDo(host.id,"ready"));
 say("Finding the fastest way between the two PCs…");
 const find=async()=>{const h=await api("/api/moonlight",undefined,undefined,host.id);return{h,l:(await moonDo(play.id,"probe",{addrs:h.addrs||[]})).paths||[]}};
 let {h,l}=await find();
 if(!l.length&&!h.ip){
  if(!await confirmDo(`${esc(play.name)} cannot reach ${esc(host.name)} on this network. Open ${esc(host.name)} to the internet for 4 hours, so the two connect directly? Only paired players get in.`,"Open"))throw new Error(play.name+" cannot reach "+host.name+" from this network.");
  say("Opening the router…");await moonDo(host.id,"open",{hours:4});({h,l}=await find())}
 if(!l.length)throw new Error(play.name+" cannot reach "+host.name+" directly. Play Together also works through the Cluster Master's relay.");
 const way=l[0];
 let r=await moonDo(host.id,"pair",{name:play.name,again});
 if(!r.paired){say("Pairing the two PCs…");await moonDo(play.id,"join",{addr:way.addr,pin:r.pin});
  for(;;){await new Promise(z=>setTimeout(z,700));const j=((await api("/api/moonlight",undefined,undefined,host.id)).jobs||{})[r.job]||{state:"error",error:"The pairing was lost: try again"};
   if(j.state==="done")break;if(j.state==="error")throw new Error(j.error)}
  await new Promise(z=>setTimeout(z,1200))} // Moonlight saves the pairing before its window goes
 say(`Opening Moonlight on ${play.name} (${way.ms<1?"under 1":Math.round(way.ms)} ms away)…`);
 const [w,ht]=moonKey("size","1920x1080").split("x").map(Number);
 await moonDo(play.id,"play",{addr:way.addr,home:way.home,width:w,height:ht,fps:+moonKey("fps","0"),kbps:+moonKey("kbps","0"),hostSound:moonKey("hsound","1")==="1",even:moonKey("even","0")==="1",stats:moonKey("stats","0")==="1"})}
async function moonInstall(v,b,redraw){const id=b.dataset.mninst,n=b.dataset.n,st=v.querySelector("#mninst");v.querySelectorAll("[data-mninst]").forEach(x=>x.disabled=true);st.classList.remove("hide");st.textContent="Starting…";
 try{await api("/api/deps/install","POST",{id},n);for(let i=0;i<400;i++){await new Promise(z=>setTimeout(z,1500));const j=await api("/api/deps/install?id="+id,undefined,undefined,n);if(!v.isConnected)return;st.textContent=j.message||j.error||"Working…";
  if(j.state==="done"){toast(j.message||"Installed",5000);return redraw()}if(j.state==="error")return redraw(j.error||"The install failed")}redraw("The install is taking too long: look again later")}
 catch(e){redraw(e.message)}}
