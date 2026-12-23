"use strict";
// OctoPrint (0.6.9): a 3D printer's own screen, on the Addons page, in its window over the
// page (the shortcut bar) and in a pop-out. State, temperatures with their targets, the
// job with progress and time left, the webcam, the controls and the files on OctoPrint.

const OP={cam:{},camT:{},live:{},all:{}};
const OP_FILES=10; // files shown until "Show all" is pressed
// the live webcam (0.7.0): OctoPrint's MJPEG stream passed through the addon's host; the still
// picture every few seconds when the stream cannot be had
function octoStreamURL(c){return `/api/connector/stream?id=${encodeURIComponent(c.id)}&node=${encodeURIComponent(c.host)}&t=${Date.now()}`}
function octoCamHTML(c,r,big){if(!r.webcam)return"";
 if(r.stream&&OP.live[c.id]!==false)return `<button class="opcam${big?" big":""}" data-act="octoCam" data-arg="${esc(c.id)}" title="Webcam · press for a larger picture"><img alt="Webcam (live)" data-oplive="${esc(c.id)}" src="${esc(octoStreamURL(c))}" onerror="octoLiveFail(this)"><span class="xs muted"></span></button>`;
 return `<button class="opcam${big?" big":""}" data-act="octoCam" data-arg="${esc(c.id)}" title="Webcam · press for a larger picture"><img alt="Webcam" data-opcam="${esc(c.id)}" ${OP.cam[c.id]?`src="${esc(safeUrl(OP.cam[c.id]))}"`:""}><span class="xs muted">${OP.cam[c.id]?"":"Loading the webcam…"}</span></button>`}
function octoLiveFail(img){const id=img.dataset.oplive;OP.live[id]=false;const c=((S.conns2||{}).connectors||[]).find(x=>x.id===id);const b=img.closest(".opcam");if(c&&b){b.outerHTML=octoCamHTML(c,{webcam:true});octoSnap(c)}}
function octoView(el,c,v){S.cview={c,v};const r=v.raw||{},ctl=can("connectors.control",c.host),t=r.temps||{},fl=r.flags||{};
 // only what OctoPrint accepts in the printer's current state is offered
 const st=String(r.state||""),cancelling=fl.cancelling||/^Cancelling/.test(st),finishing=fl.finishing||/^Finishing/.test(st),pausing=fl.pausing||/^Pausing/.test(st),paused=fl.paused||/^Paus/.test(st);
 const busy=fl.printing||paused||cancelling||finishing||/^(Printing|Starting|Resuming|Transferring)/.test(st),ready=!busy&&!!(fl.operational||/^Operational/.test(st));
 const linked=ready||busy,connecting=!linked&&/connecting|detecting|opening/i.test(st),canConnect=!linked&&!connecting&&r.psu!==false;
 const hot=Object.values(t).some(x=>x&&x.target>0),banner=!!r.printerError&&!linked;
 const heat=(k,l)=>{const x=t[k];if(!x)return"";const pctT=x.target>0?Math.min(100,100*x.actual/x.target):0;
  return `<div class="tile"><div class="row between nowrap"><span class="lbl">${l}</span>${ctl&&linked&&!cancelling?`<button class="btn icon ghost sm" data-act="octoTemp" data-arg="${k}" title="Set the ${l.toLowerCase()} temperature" aria-label="Set temperature">${svg("edit",14)}</button>`:""}</div><b>${Math.round(x.actual)} °C</b><span class="xs muted">${x.target>0?"target "+Math.round(x.target)+" °C":"off"}</span>${x.target>0?barHTML(pctT,100,101):""}</div>`};
 if(!el.querySelector(".opw")){el.innerHTML=`<div class="opw col" style="gap:12px"><div class="op-top"><div class="ophead" style="flex:1;min-width:0"></div><div class="opcamw"></div></div><div class="opjob"></div><div class="opacts row"></div><div class="opfiles scroll"></div><div class="opmore"></div></div>`}
 if(!r.webcam)delete OP.live[c.id]; // a camera that comes back is tried live again
 const cw=el.querySelector(".opcamw");if(cw.dataset.k!==String(!!r.webcam)+(r.stream&&OP.live[c.id]!==false)){cw.dataset.k=String(!!r.webcam)+(r.stream&&OP.live[c.id]!==false);cw.innerHTML=octoCamHTML(c,r)}
 const psu=r.psu===true||r.psu===false?`<div class="tile"><div class="row between nowrap"><span class="lbl">Printer power</span></div><b style="font-size:17px" class="${r.psu?"acc":"muted"}">${r.psu?"On":"Off"}</b>${ctl?`<button class="btn sm ${r.psu?"":"pri"}" data-act="octoPSU" title="PSU Control: toggle the printer's power">${svg("bolt",14)}${r.psu?"Turn off":"Turn on"}</button>`:""}</div>`:"";
 el.querySelector(".ophead").innerHTML=`<div class="grid" style="grid-template-columns:repeat(auto-fill,minmax(130px,1fr))">
   <div class="tile"><span class="lbl">State</span><b style="font-size:17px" class="${/error|offline|closed/i.test(r.state)?"crit":busy?"acc":""}">${esc(r.state||"?")}</b><span class="xs muted">${esc(r.port||"")}</span></div>${heat("tool0","Hotend")}${heat("bed","Bed")}${heat("chamber","Chamber")}
   ${r.total?`<div class="tile"><span class="lbl">Storage</span><b style="font-size:17px">${bytes(r.free)}</b><span class="xs muted">free of ${bytes(r.total)}</span></div>`:""}${psu}</div>
   ${banner?`<div class="banner warn small"><span class="grow">${esc(r.printerError)}</span>${ctl&&canConnect?`<button class="btn sm" data-act="octoConnect">Connect printer…</button>`:""}</div>`:""}`;
 el.querySelector(".opjob").innerHTML=r.file?`<section class="card" style="padding:12px;gap:6px"><div class="row between"><b class="ell">${esc(r.file)}</b><span class="num">${(r.progress||0).toFixed(1)}%</span></div>${barHTML(r.progress||0,100,101)}
   <div class="row between xs muted"><span>Printing for ${dur(r.elapsed||0)}</span><span>${r.left>0?dur(r.left)+" left · done about "+new Date(Date.now()+r.left*1000).toLocaleTimeString([],Object.assign({hour:"2-digit",minute:"2-digit"},hc())):r.estimated?"about "+dur(r.estimated)+" in all":""}</span></div></section>`:"";
 el.querySelector(".opacts").innerHTML=ctl?[
   busy&&!paused&&!cancelling&&!finishing?`<button class="btn sm" data-act="connAct" data-arg="pause">${svg("pause",14)}Pause</button>`:"",
   paused&&!pausing&&!cancelling?`<button class="btn sm pri" data-act="connAct" data-arg="resume">${svg("play",14)}Resume</button>`:"",
   busy&&!cancelling&&!finishing?`<button class="btn sm danger" data-act="connAct" data-arg="cancel">${svg("x",14)}Cancel</button>`:"",
   ready&&r.file?`<button class="btn sm pri" data-act="octoStart">${svg("play",14)}Print ${esc(r.file)}</button>`:"",
   ready?`<button class="btn sm" data-act="connAct" data-arg="preheat">Preheat</button>`:"",ready&&hot?`<button class="btn sm" data-act="connAct" data-arg="cool">Cool down</button>`:"",
   ready||paused&&!pausing&&!cancelling?`<button class="btn sm" data-act="connAct" data-arg="home">Home</button><button class="btn sm" data-act="octoJog">Move…</button>`:"",
   `<button class="btn sm" data-act="octoUpload">${svg("upload",14)}Upload G-code</button>`,
   ready||connecting?`<button class="btn sm ghost" data-act="connAct" data-arg="disconnect">Disconnect</button>`:"",
   canConnect&&!banner?`<button class="btn sm" data-act="octoConnect">Connect printer…</button>`:"",
   r.psu===true||r.psu===false?`<button class="btn sm" data-act="octoPSU">${svg("bolt",14)}Power ${r.psu?"off":"on"}</button>`:""].join(""):"";
 const items=v.items||[],all=!!OP.all[c.id];
 // Print and Load need an idle printer; the file being printed cannot be deleted
 items.forEach(i=>{i.actions=(i.actions||[]).filter(a=>a==="delete"?!(busy&&i.cells.name===r.filePath):ready)});
 el.querySelector(".opfiles").innerHTML=`<table class="small"><thead><tr><th>File</th><th>Size</th><th>Print time</th><th>Uploaded</th><th></th></tr></thead><tbody>${(all?items:items.slice(0,OP_FILES)).map(i=>`<tr><td class="ell" style="max-width:340px" title="${esc(i.cells.name)}">${esc(i.cells.name)}</td><td>${esc(i.cells.size)}</td><td>${i.raw.est?dur(i.raw.est):"–"}</td><td class="muted">${i.raw.date?ago(i.raw.date):""}</td>
  <td class="r" style="white-space:nowrap">${ctl?(ready?`<button class="btn sm" data-act="connItem" data-arg="print" data-item="${esc(i.id)}">${svg("play",14)}Print</button> `:"")+(i.actions.length?`<button class="btn sm ghost" data-act="connItemMore" data-item="${esc(i.id)}" aria-label="More">⋯</button>`:""):""}</td></tr>`).join("")||'<tr><td colspan="5" class="empty">No files on OctoPrint</td></tr>'}</tbody></table>`;
 el.querySelector(".opmore").innerHTML=items.length>OP_FILES?`<button class="btn sm ghost" data-act="octoMore" aria-expanded="${all}">${all?"Show fewer":`Show all ${items.length} files`}</button>`:"";
 if(r.webcam&&!(r.stream&&OP.live[c.id]!==false)&&(!OP.camT[c.id]||Date.now()-OP.camT[c.id]>4000))octoSnap(c)}
async function octoSnap(c){OP.camT[c.id]=Date.now();try{const d=(await api(`/api/connector/detail?id=${encodeURIComponent(c.id)}&tab=snapshot`,undefined,undefined,c.host)).data;
 const ct=String(d.type||"image/jpeg").split(";")[0].trim().toLowerCase(),u=safeUrl(`data:${ct};base64,${d.data||""}`);if(u==="#")throw new Error("Unsupported webcam image type");
 OP.cam[c.id]=u;document.querySelectorAll(`img[data-opcam="${CSS.escape(c.id)}"]`).forEach(i=>{i.src=OP.cam[c.id];const s=i.nextElementSibling;if(s)s.textContent=""})}catch(e){document.querySelectorAll(`img[data-opcam="${CSS.escape(c.id)}"]`).forEach(i=>{const s=i.nextElementSibling;if(s)s.textContent=e.message})}}
ACT.octoCam=a=>{const c=((S.conns2||{}).connectors||[]).find(x=>x.id===a);if(!c)return;
 if(OP.live[a]!==false&&document.querySelector(`img[data-oplive="${CSS.escape(a)}"]`)){dialog({title:"Webcam · "+c.name,wide:true,cancel:"Close",body:`<img src="${esc(octoStreamURL(c))}" alt="Webcam (live)" style="width:100%;border-radius:10px;background:#000">`});return}
 if(!OP.cam[a])return;let t=0;
 dialog({title:"Webcam · "+c.name,wide:true,cancel:"Close",body:`<img data-opcam="${esc(a)}" src="${esc(safeUrl(OP.cam[a]))}" alt="Webcam" style="width:100%;border-radius:10px;background:#000"><span class="xs muted"></span>`,
  init:d=>{t=setInterval(()=>{if(!d.open){clearInterval(t);return}octoSnap(c)},2000)}}).then(()=>clearInterval(t))};
ACT.octoMore=(a,b)=>{const {c,v}=S.cview;OP.all[c.id]=!OP.all[c.id];octoView(b.closest(".opw").parentElement,c,v)};
ACT.octoTemp=async a=>{const {c,v}=S.cview,x=((v.raw||{}).temps||{})[a]||{};
 const r=await dialog({title:(a==="bed"?"Bed":a==="chamber"?"Chamber":"Hotend")+" temperature",fields:[{key:"target",label:"Target (°C, 0 = off)",type:"number",value:Math.round(x.target||0),min:0,max:a==="bed"?130:300}],ok:"Set"});if(!r)return;
 await api("/api/connector/action","POST",{id:c.id,action:"settemp",args:{heater:a==="bed"?"bed":"tool0",target:String(r.target)}},c.host);toast("Target set")};
ACT.octoStart=async()=>{const {c,v}=S.cview;if(!await confirmDo(`Start printing <b>${esc((v.raw||{}).file)}</b>?`,"Print"))return;await api("/api/connector/action","POST",{id:c.id,action:"start"},c.host);toast("Printing")};
ACT.octoJog=async()=>{const {c}=S.cview;await dialog({title:"Move the print head",cancel:"Close",body:`<p class="small muted">Each press moves by the step chosen.</p><label class="f">Step<select id="opstep"><option>0.1</option><option>1</option><option selected>10</option><option>50</option></select></label>
  <div class="row" style="gap:6px">${[["X−","x",-1],["X+","x",1],["Y−","y",-1],["Y+","y",1],["Z−","z",-1],["Z+","z",1]].map(([l,ax,sg])=>`<button type="button" class="btn" data-jog="${ax}" data-sg="${sg}">${l}</button>`).join("")}<button type="button" class="btn" data-jog="home">Home</button></div>`,
  init:(d,signal)=>d.addEventListener("click",async e=>{const b=e.target.closest("[data-jog]");if(!b)return;e.preventDefault();const st=+d.querySelector("#opstep").value;
   try{if(b.dataset.jog==="home")await api("/api/connector/action","POST",{id:c.id,action:"home"},c.host);else{const args={x:"0",y:"0",z:"0"};args[b.dataset.jog]=String(st*+b.dataset.sg);await api("/api/connector/action","POST",{id:c.id,action:"jog",args},c.host)}}catch(err){toast(err.message)}},{signal})})};
ACT.octoUpload=async()=>{const {c}=S.cview;await dialog({title:"Upload G-code to "+c.name,ok:"Upload",body:`<label class="f">.gcode file<input type="file" id="opfile" accept=".gcode,.gco,.g,.bgcode"></label>${/^Operational/.test(((S.cview.v||{}).raw||{}).state)?'<label class="chk"><input type="checkbox" name="print"><span>Start printing it once uploaded</span></label>':""}`,
 onOk:async(v,d)=>{const f=d.querySelector("#opfile").files[0];if(!f)throw new Error("Choose a file");if(f.size>200<<20)throw new Error("The file is larger than 200 MB");
  await api("/api/connector/action","POST",{id:c.id,action:"upload",args:{file:await fileB64(f),name:f.name,print:String(!!v.print)}},c.host);toast("Uploaded")}})};

// PSU Control (0.7.0): the printer's power, like the lightning button in OctoPrint's bar
ACT.octoPSU=async()=>{const {c,v}=S.cview,on=(v.raw||{}).psu===true;if(on&&!await confirmDo("Turn the printer's power off?","Turn off",true))return;
 await api("/api/connector/action","POST",{id:c.id,action:on?"psuOff":"psuOn"},c.host);toast(on?"Printer power off":"Printer power on")};
// Connect with the port, speed and profile chosen (0.7.0): OctoPrint does not always find the port by itself
ACT.octoConnect=async()=>{const {c,v}=S.cview,k=(v.raw||{}).conn||{};const opt=(l,cur,auto)=>[["",auto]].concat((l||[]).map(x=>Array.isArray(x)?x:[String(x),String(x)])).concat(cur&&!(l||[]).some(x=>String(Array.isArray(x)?x[0]:x)===String(cur))?[[cur,cur+" (saved)"]]:[]);
 const r=await dialog({title:"Connect "+c.name,fields:[{key:"port",label:"Serial port",type:"select",value:k.port||"",options:opt(k.ports,k.port,"AUTO (let OctoPrint find it)")},
  {key:"baudrate",label:"Baud rate",type:"select",value:k.baud||"",options:opt(k.bauds,k.baud,"AUTO")},
  {key:"profile",label:"Printer profile",type:"select",value:k.profile||"",options:opt((k.profiles||[]).map(p=>[p.id,p.name]),k.profile,"Default")},
  {key:"save",label:"Save these as OctoPrint's connection settings",type:"check",value:false},
  {key:"autoconnect",label:"Connect automatically when OctoPrint starts",type:"check",value:!!k.auto},
  {key:"remember",label:"Remember them in this addon (used by Connect from now on)",type:"check",value:true}],ok:"Connect"});if(!r)return;
 await api("/api/connector/action","POST",{id:c.id,action:"connect",args:{port:r.port,baudrate:r.baudrate,profile:r.profile,save:String(!!r.save),autoconnect:String(!!r.autoconnect)}},c.host);toast("Connecting the printer…");
 if(r.remember&&can("connectors.config")){const s=Object.assign({},c.settings,{port:r.port,baud:r.baudrate,profile:r.profile});try{await api("/api/connectors","POST",{id:c.id,name:c.name,type:c.type,host:c.host===S.site.relay?"":c.host,settings:s,rules:c.rules||[]});c.settings=s}catch(e){toast(e.message)}}};
