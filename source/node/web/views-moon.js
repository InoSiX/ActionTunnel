"use strict";
// Activities › Moonlight: a room on this PC that guests join by its link, with less delay than
// Play Together. Sunshine shares the screen here, the guests play in Moonlight (moonlight.go).
const moonDo=(action,b)=>api("/api/moonlight","POST",Object.assign({action},b||{}),S.me.node);
function actMoon(el){const me=nodeById(S.me.node);
 if(!me||me.os!=="windows"||!can("remote.desktop",me.id)){el.innerHTML=`<section class="card"><h3>Moonlight</h3><p class="small muted">A Moonlight room shares the Windows PC you make it on. ${me&&me.os==="windows"?"You may not share this one.":"Open Action Tunnel on that PC to make one."}</p></section>`;return}
 el.innerHTML='<div class="col" style="gap:16px" id="mnv"><section class="card"><p class="small muted"><span class="spin"></span> Loading…</p></section></div>';
 const v=el.querySelector("#mnv");let last="",busy=false;
 const draw=async(err,quiet)=>{let r;try{r=await api("/api/moonlight",undefined,undefined,me.id)}catch(e){if(!quiet&&v.isConnected)v.innerHTML=`<section class="card"><p class="small crit">${esc(e.message)}</p></section>`;return}
  const sig=JSON.stringify(r);if(!v.isConnected||quiet&&(busy||sig===last))return;last=sig;moonHTML(v,me,r,err);moonWire(v,me,r,draw,x=>busy=x)};
 draw();const t=setInterval(()=>{if(!v.isConnected)return clearInterval(t);if(!document.hidden&&v.querySelector("#mnend"))draw("",true)},4000)}
function moonHTML(v,me,r,err){const rm=r.room,cfg=can("devices.config",me.id),e=`<p class="small crit${err?"":" hide"}" id="mnerr" role="alert">${esc(err||"")}</p>`;
 const miss=[r.sunshine?"":["sunshine","Sunshine","shares the screen"],r.vigem?"":["vigembus","ViGEmBus","makes guests' controllers work"]].filter(Boolean);
 const desk=`<label class="row nowrap small" style="gap:6px;margin-top:10px"><input type="checkbox" id="mndesk"${r.desk?" checked":""}>Guests may also use this PC's mouse and keyboard</label>`;
 if(!rm){v.innerHTML=`<section class="card"><h3>Moonlight</h3>
  <p class="small muted">Share ${esc(me.name)}'s screen and play together with the least delay. Make a room and send its link: guests join with their own controllers. They play in Moonlight, a free program they install once. For guests who should not install anything, use Play Together.</p>
  ${miss.length?`<div class="row" style="gap:10px;margin:8px 0"><p class="small warn grow" style="margin:0">First time on this PC: ${miss.map(x=>`${x[1]} ${x[2]}`).join(", and ")}. Free and open source.</p>${cfg?`<button class="btn sm pri" type="button" id="mninst" data-ids="${miss.map(x=>x[0]).join(",")}">${svg("download",14)}Install</button>`:'<span class="xs muted">Someone who manages this PC can install it.</span>'}</div><p class="xs muted hide" id="mninstst" role="status"></p>`:""}
  <div class="row end" style="flex-wrap:wrap;gap:10px;margin-top:10px"><label class="f">Room name (optional)<input type="text" name="label" maxlength="60" placeholder="e.g. Friday racing"></label>
   <label class="f">Lasts<select name="hours"><option value="2">2 hours</option><option value="4" selected>4 hours</option><option value="12">12 hours</option><option value="24">1 day</option></select></label>${tunSelect("none")}</div>
  <p class="xs muted">The tunnel only carries the link's page. The game always goes straight between the two computers, so the room opens this PC to the internet on your router until it ends.</p>${desk}
  <div class="row" style="margin-top:12px"><button class="btn pri" type="button" id="mnmk"${r.sunshine?"":" disabled"}>${svg("play",16)}Make a room</button></div>${e}</section>`;return}
 const url=rm.url||(qrOrigin()?qrOrigin()+"/guest/moon?n="+encodeURIComponent(me.id)+"#"+rm.token:"");
 v.innerHTML=`<section class="card"><div class="row between"><h3>${esc(rm.label||"Moonlight room")}</h3><span class="pill${r.playing?" acc":""}">${r.playing?"Playing":"Open"}</span></div>
  ${url?`<p class="small">Send this link to your guests:</p>${copyField("Link",url,url)}`:'<p class="small crit">No address is known for the link.</p>'}${rm.warn?`<p class="small warn">${esc(rm.warn)}</p>`:""}
  ${r.vigem?"":`<p class="small warn">ViGEmBus is not installed here, so guests can only watch.</p>`}
  <h4 class="lbl" style="margin-top:14px">Guests (${rm.guests.length} of ${rm.max})</h4>
  ${rm.guests.length?`<div class="col" style="gap:4px">${rm.guests.map(g=>`<div class="row nowrap" style="gap:8px">${svg("user",14)}<span class="small ell grow">${esc(g.name)} <span class="xs muted">· ${g.in?"in":"joining"}</span></span><button class="btn sm ghost" type="button" data-mnrm="${esc(g.sid)}" data-in="${g.in?1:""}">Remove</button></div>`).join("")}</div>`:'<p class="small muted">Nobody yet.</p>'}${desk}
  <p class="xs muted" style="margin-top:10px">Open until ${esc(when(rm.exp))}, or until 30 minutes pass with nobody in it.</p>
  <div class="row" style="margin-top:8px;gap:8px"><button class="btn crit" type="button" id="mnend">End room</button>${navigator.share&&url?'<button class="btn" type="button" id="mnshare">Share…</button>':""}</div>${e}</section>`;
 const sh=v.querySelector("#mnshare");if(sh)sh.onclick=()=>navigator.share({title:"Moonlight",text:"Play with me: "+url}).catch(()=>{})}
function moonWire(v,me,r,draw,setBusy){const q=s=>v.querySelector(s);
 const run=async(b,f)=>{b.disabled=true;setBusy(true);let e="";try{await f()}catch(x){e=x.message}setBusy(false);draw(e)};
 const mk=q("#mnmk");if(mk)mk.onclick=()=>run(mk,()=>{mk.lastChild.textContent="Making the room…";const g=k=>q(`[name="${k}"]`).value;return moonAsk(()=>moonDo("create",{label:g("label").trim(),hours:+g("hours"),tunnel:g("tunnel")}))});
 const en=q("#mnend");if(en)en.onclick=async()=>{if(await confirmDo("End the room? Everyone who is playing drops out.","End room",true))run(en,()=>moonDo("end"))};
 v.querySelectorAll("[data-mnrm]").forEach(b=>b.onclick=async()=>{if(!b.dataset.in||!r.playing||r.room.guests.length<2||await confirmDo("Remove this guest? The picture stops for the others too; they press Play to come back.","Remove",true))run(b,()=>moonDo("remove",{sid:b.dataset.mnrm}))});
 const dk=q("#mndesk");dk.onchange=()=>run(dk,()=>moonAsk(()=>moonDo("desk",{desk:dk.checked})));
 const ins=q("#mninst");if(ins)ins.onclick=()=>run(ins,async()=>{const st=q("#mninstst");st.classList.remove("hide");
  for(const id of ins.dataset.ids.split(",")){st.textContent="Starting…";await api("/api/deps/install","POST",{id},me.id);
   for(let i=0;;i++){if(i>400)throw new Error("The install is taking too long: look again later");await new Promise(z=>setTimeout(z,1500));if(!v.isConnected)return;const j=await api("/api/deps/install?id="+id,undefined,undefined,me.id);st.textContent=j.message||"Working…";if(j.state==="done")break;if(j.state==="error")throw new Error(j.error||"The install failed")}}
  toast("Installed")})}
// a Sunshine that was set up by hand has its own sign-in; it is asked for once
async function moonAsk(f){try{return await f()}catch(e){if(!e.data||!e.data.login)throw e;
 const r=await dialog({title:"Sunshine's sign-in",ok:"Sign in",body:`<p class="small muted">Sunshine on this PC was set up before, with a user name and password for its own page. Type them once.</p>`,
  fields:[{key:"user",label:"User name",required:true},{key:"pass",label:"Password",type:"password",required:true}],onOk:x=>moonDo("login",{user:x.user,pass:x.pass})});
 if(!r)throw new Error("Sunshine's sign-in is needed to go on");return f()}}
