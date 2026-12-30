"use strict";
// The portable Remote Desktop tool (ActionTunnelRemote.exe, remoteportable.go). It sets
// window.AT_PORTABLE and shows this cluster's page in a window of its own: a sign-in that
// always asks for the two-factor code, then the computers with their screens. Nothing else
// of Action Tunnel is offered (and the server refuses it for such a sign-in).
function portableLogin(a,st,msg){
 a.innerHTML=`<form class="card" id="flogin" style="max-width:380px"><div class="row">${MARK}<div><h2>Sign in</h2><p class="muted small">${esc(st.site||"")} · ${esc(st.name)}</p></div></div>
 ${msg?`<div class="banner">${esc(msg)}</div>`:""}
 <label class="f">User name<input type="text" name="user" autocomplete="off" value="${esc(PORTABLE.user||"")}" required></label>
 <label class="f">Password<input type="password" name="password" autocomplete="off" required></label>
 <label class="f">Two-factor code<input type="text" name="totp" inputmode="numeric" autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" required></label>
 <button class="btn pri">Sign in</button><p class="crit small" id="aerr" role="alert"></p>
 <p class="small muted">The account needs two-factor sign-in turned on (Settings › You).</p></form>`;
 (PORTABLE.user?a.querySelector("[name=password]"):a.querySelector("[name=user]")).focus();
 a.querySelector("form").onsubmit=async e=>{e.preventDefault();const d=formValues(e.target);d.kind="portable";
  try{const r=await api("/api/login","POST",d);
   // an older version would have signed in as an ordinary browser, two-factor or not
   if(!r.portable){await api("/api/logout","POST",{}).catch(()=>{});$("#aerr").textContent="This Action Tunnel runs an older version that the portable tool can't use. Update it first.";return}
   boot()}catch(err){$("#aerr").textContent=err.message}}}

let portableT=0;
function portableHome(a){
 clearInterval(portableT);
 const vncOn=n=>!!(n.vnc&&(n.vnc.on||n.vnc.server||(n.vnc.builtin&&n.vnc.builtin.on)));
 let sig="";
 const draw=()=>{const ns=S.site.nodes.filter(n=>canRemote(n)&&can("remote.desktop",n.id)&&(hasRtc(n)||vncOn(n))).sort((x,y)=>y.online-x.online||x.name.localeCompare(y.name));
  const next=JSON.stringify(ns.map(n=>[n.id,n.name,n.online,n.monitors,vncOn(n)]));if(next===sig)return;sig=next;
  const row=n=>{const m=n.monitors||1,rtc=hasRtc(n)?(m>1?Array.from({length:m},(_,i)=>`<button type="button" class="btn sm pri" data-act="rtcOpen" data-arg="${esc(n.id)}/${i}" title="Screen ${i+1} (WebRTC)">Screen ${i+1}</button>`).join(""):`<button type="button" class="btn sm pri" data-act="rtcOpen" data-arg="${esc(n.id)}/0" title="The screen over WebRTC">Screen</button>`):"";
   return `<div class="row between trow" style="gap:10px"><div class="row nowrap grow" style="gap:8px;min-width:0"><span class="dot ${n.online?"on":""}"></span><b>${esc(n.name)}</b>${n.online?"":'<span class="small muted">offline</span>'}</div>
    <div class="row" style="gap:6px">${n.online?rtc+(vncOn(n)?`<button type="button" class="btn sm" data-pvnc="${esc(n.id)}">VNC</button>`:""):""}</div></div>`};
  a.innerHTML=`<div class="card" style="width:min(640px,100%)"><div class="row between"><div class="row">${MARK}<div><h2>Remote screens</h2><p class="muted small">${esc(S.me.site||"")} · signed in as ${esc(S.me.user)}</p></div></div><button type="button" class="btn sm" data-pout>Sign out</button></div>
   ${ns.map(row).join("")||'<p class="small muted">No computer here shares its screen with this account.</p>'}</div>`;
  a.querySelectorAll("[data-pvnc]").forEach(b=>b.onclick=()=>vncWeb(nodeById(b.dataset.pvnc)));
  a.querySelector("[data-pout]").onclick=async()=>{clearInterval(portableT);await api("/api/logout","POST",{}).catch(()=>{});S.me=null;vncWebClose();boot()}};
 draw();
 portableT=setInterval(async()=>{if(!S.me){clearInterval(portableT);return}try{S.site=await api("/api/site");draw()}catch(e){}},10000)}
