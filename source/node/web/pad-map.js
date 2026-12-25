"use strict";
// A drawing of a standard controller with what is being sent lit up, and the person's own button
// layout for it (kept in this browser): "Configure", click a button in the drawing, press the one
// that should act as it. Numbers are the Gamepad API's standard buttons.
(function(){
const KEY="at_padmap";
const NAMES=["A","B","X","Y","LB","RB","LT","RT","View","Menu","L stick","R stick","D-pad up","D-pad down","D-pad left","D-pad right","Xbox"];
// An Xbox controller, 360×244. Each button's shape to light up carries class "h".
const circ=(i,x,y,r,l,col)=>`<g data-b="${i}"><circle class="h" cx="${x}" cy="${y}" r="${r}" fill="transparent" stroke="currentColor" stroke-opacity=".55" stroke-width="1.5"/><text x="${x}" y="${y+4}" text-anchor="middle" font-size="12" font-weight="700" fill="${col||"currentColor"}">${l}</text></g>`;
const shape=(i,d,l,x,y)=>`<g data-b="${i}"><path class="h" d="${d}" fill="transparent" stroke="currentColor" stroke-opacity=".55" stroke-width="1.5" stroke-linejoin="round"/>${l?`<text x="${x}" y="${y}" text-anchor="middle" font-size="9" fill="currentColor">${l}</text>`:""}</g>`;
const stick=(i,a,x,y)=>`<g data-b="${i}"><circle cx="${x}" cy="${y}" r="25" fill="currentColor" fill-opacity=".08" stroke="currentColor" stroke-opacity=".45" stroke-width="1.5"/><circle class="h" data-s="${a}" data-x="${x}" data-y="${y}" cx="${x}" cy="${y}" r="15" fill="transparent" stroke="currentColor" stroke-opacity=".8" stroke-width="2.5"/></g>`;
const DRAWING=`<path d="M110 52C128 48 140 58 152 58H208C220 58 232 48 250 52C284 58 302 76 312 104C326 142 340 196 330 222C322 242 300 240 284 220C264 196 250 188 228 188H132C110 188 96 196 76 220C60 240 38 242 30 222C20 196 34 142 48 104C58 76 76 58 110 52Z" fill="currentColor" fill-opacity=".07" stroke="currentColor" stroke-opacity=".45" stroke-width="2"/>
${shape(6,"M90 36C92 14 100 4 112 4S128 12 130 30C116 29 102 31 90 36Z","LT",110,22)}${shape(7,"M270 36C268 14 260 4 248 4S232 12 230 30C244 29 258 31 270 36Z","RT",250,22)}
${shape(4,"M76 56Q104 32 148 42L146 53Q112 45 84 64Z","LB",112,49)}${shape(5,"M284 56Q256 32 212 42L214 53Q248 45 276 64Z","RB",248,49)}
${circ(16,180,80,13,"◉")}${circ(8,156,108,9,"⧉")}${circ(9,204,108,9,"≡")}
${stick(10,0,100,108)}${stick(11,2,222,156)}
${circ(3,262,86,11.5,"Y","#eab308")}${circ(2,240,108,11.5,"X","#3b82f6")}${circ(1,284,108,11.5,"B","#ef4444")}${circ(0,262,130,11.5,"A","#22c55e")}
${shape(12,"M128 134H144V148L136 156L128 148Z")}${shape(13,"M128 178H144V164L136 156L128 164Z")}${shape(14,"M114 148H128L136 156L128 164H114Z")}${shape(15,"M158 148H144L136 156L144 164H158Z")}`;
let map={};try{map=JSON.parse(localStorage.getItem(KEY)||"{}")}catch(e){}
let configuring=0;
const save=()=>{try{localStorage.setItem(KEY,JSON.stringify(map))}catch(e){}};
// ---------- the keyboard as an Xbox controller ----------
// Only the controller's buttons and sticks are ever sent: no key reaches the other PC.
const KKEY="at_padkeys";
// 0–16 are the buttons above; 17–24 push the sticks
const CONTROLS=NAMES.concat(["L stick up","L stick down","L stick left","L stick right","R stick up","R stick down","R stick left","R stick right"]);
const DEFKEYS={Space:0,KeyC:1,KeyR:2,KeyF:3,KeyQ:4,KeyE:5,KeyU:6,KeyO:7,Backspace:8,Enter:9,KeyV:10,KeyB:11,ArrowUp:12,ArrowDown:13,ArrowLeft:14,ArrowRight:15,Home:16,
 KeyW:17,KeyS:18,KeyA:19,KeyD:20,KeyI:21,KeyK:22,KeyJ:23,KeyL:24};
const okKeys=o=>{const r={};for(const [k,v] of Object.entries(o||{}))if(/^[A-Za-z0-9]{1,24}$/.test(k)&&k!=="Escape"&&Number.isInteger(v)&&v>=0&&v<CONTROLS.length)r[k]=v;return r};
const okMap=o=>{const r={};for(const [k,v] of Object.entries(o||{}))if(/^([0-9]|1[0-6])$/.test(k)&&Number.isInteger(v)&&v>=0&&v<17)r[k]=v;return r};
let keys=null;try{keys=JSON.parse(localStorage.getItem(KKEY)||"null")}catch(e){}
keys=keys?okKeys(keys):Object.assign({},DEFKEYS);
const saveKeys=()=>{try{localStorage.setItem(KKEY,JSON.stringify(keys))}catch(e){}};
const held=new Set();
const btns=()=>Array.from({length:17},()=>({pressed:false,value:0}));
const kbPad={index:-1,kb:true,id:"Keyboard",mapping:"standard",connected:true,buttons:btns(),axes:[0,0,0,0]};
function kbUpdate(){const on=new Set([...held].map(c=>keys[c])),ax=(minus,plus)=>(on.has(plus)?1:0)-(on.has(minus)?1:0);
 kbPad.buttons=btns().map((_,i)=>on.has(i)?{pressed:true,value:1}:{pressed:false,value:0});
 kbPad.axes=[ax(19,20),ax(17,18),ax(23,24),ax(21,22)]}
let kbOn=false,binding=false;
const typing=t=>!!t&&(t.tagName==="TEXTAREA"||t.tagName==="SELECT"||t.isContentEditable||(t.tagName==="INPUT"&&!/^(checkbox|radio|button|range|file)$/.test(t.type)));
const kbKey=down=>e=>{if(!kbOn||binding||keys[e.code]===undefined||typing(e.target))return;
 if(down&&(e.ctrlKey||e.metaKey||e.altKey))return;
 e.preventDefault();down?held.add(e.code):held.delete(e.code);kbUpdate()};
const kbClear=()=>{held.clear();kbUpdate()};
addEventListener("keydown",kbKey(true));addEventListener("keyup",kbKey(false));
addEventListener("blur",kbClear);document.addEventListener("visibilitychange",kbClear);
const keyName=c=>c.replace(/^Key|^Digit/,"").replace(/^Arrow(.*)$/,"$1 arrow").replace(/^Numpad/,"Num ").replace(/(Left|Right)$/,(m,s)=>c.startsWith("Arrow")?m:" "+s.toLowerCase());
// the list of keys, each changed by clicking it and pressing another
function keysView(el){let waiting=-1;
 const stop=()=>{if(waiting<0)return;waiting=-1;binding=false;configuring--;removeEventListener("keydown",take,true);draw()};
 const take=e=>{e.preventDefault();e.stopImmediatePropagation();
  if(e.code&&e.code!=="Escape"){for(const [k,v] of Object.entries(keys))if(v===waiting)delete keys[k];keys[e.code]=waiting;saveKeys()}stop()};
 function draw(){const of=i=>Object.keys(keys).filter(k=>keys[k]===i).map(keyName).join(", ")||"—";
  el.innerHTML=`<details ${el.dataset.open?"open":""}><summary style="cursor:pointer;font-size:13px">Change the keys</summary><p style="margin:6px 0;font-size:12px">${waiting<0?"Click a key, then press the one you want.":"Press the key for "+CONTROLS[waiting]+" (Esc cancels)…"}</p>
   <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:4px;font-size:12px">${CONTROLS.map((n,i)=>`<div style="display:flex;justify-content:space-between;align-items:center;gap:6px"><span>${n}</span><button type="button" class="btn sm" data-k="${i}">${of(i).replace(/</g,"")}</button></div>`).join("")}</div>
   <p style="margin:6px 0 0"><button type="button" class="btn sm" data-k="reset">Reset keys</button></p></details>`;
  const d=el.querySelector("details");d.ontoggle=()=>{el.dataset.open=d.open?"1":"";if(!d.open)stop()};
  el.querySelectorAll("[data-k]").forEach(b=>b.onclick=()=>{b.blur();
   if(b.dataset.k==="reset"){stop();keys=Object.assign({},DEFKEYS);saveKeys();draw();return}
   const i=+b.dataset.k;stop();waiting=i;binding=true;configuring++;kbClear();addEventListener("keydown",take,true);draw()})}
 el.addEventListener("at-redraw",draw);draw()}

// ---------- export and import: the layout as a file, for another browser or Action Tunnel page ----------
const exportText=()=>JSON.stringify({type:"actiontunnel-controller",version:1,buttons:map,keys},null,1);
function importText(t){let o;try{o=JSON.parse(t)}catch(e){o=null}
 if(!o||o.type!=="actiontunnel-controller")throw new Error("This is not a controller layout file.");
 map=okMap(o.buttons);save();if(o.keys){keys=okKeys(o.keys);saveKeys();kbClear()}}
function download(){const a=document.createElement("a");a.href=URL.createObjectURL(new Blob([exportText()],{type:"application/json"}));a.download="controller-layout.json";
 document.body.appendChild(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(a.href),5000)}

// map[target] = the physical button that acts as it
const src=i=>map[i]===undefined?i:map[i];
function apply(gp){if(gp.kb||!Object.keys(map).length)return gp;
 const n=Math.max(17,gp.buttons.length),b=[];for(let i=0;i<n;i++)b.push(gp.buttons[src(i)]||{pressed:false,value:0});
 return{index:gp.index,id:gp.id,connected:gp.connected,buttons:b,axes:gp.axes}}
// swapped, so no button ends up doing two things
function assign(target,phys){const was=src(target);for(let i=0;i<17;i++)if(i!==target&&src(i)===phys){map[i]=was;if(map[i]===i)delete map[i]}
 map[target]=phys;if(phys===target)delete map[target];save()}
const down=g=>{const l=[];if(g)g.buttons.forEach((x,i)=>{if(x&&(x.pressed||x.value>0.5))l.push(i)});return l};
function view(el,getPads){let cfg=false,sel=-1,armed=false,t=0;
 el.innerHTML=`<svg viewBox="0 0 360 244" style="width:100%;max-width:420px;display:block;margin:8px auto;user-select:none" role="img" aria-label="Controller">${DRAWING}</svg>
  <p data-m="say" style="margin:4px 0;font-size:13px;text-align:center"></p>
  <p style="margin:4px 0;text-align:center"><button type="button" class="btn sm" data-m="cfg">Configure buttons</button> <button type="button" class="btn sm" data-m="reset" style="display:none">Reset</button></p>
  <p style="margin:4px 0;text-align:center"><button type="button" class="btn sm" data-m="exp" title="Save your button layout and keys to a file">Export layout</button> <button type="button" class="btn sm" data-m="imp" title="Load a layout saved on another browser or Action Tunnel page">Import layout</button><input type="file" accept=".json,application/json" data-m="file" style="display:none"></p>`;
 const q=s=>el.querySelector(s),say=q("[data-m=say]"),btn=q("[data-m=cfg]"),reset=q("[data-m=reset]");
 const words=()=>{say.textContent=!cfg?"":sel<0?"Click a button in the drawing to change it. Nothing is sent while configuring.":`Press the button that should act as ${NAMES[sel]}…`};
 btn.onclick=()=>{cfg=!cfg;configuring+=cfg?1:-1;sel=-1;btn.textContent=cfg?"Done":"Configure buttons";reset.style.display=cfg?"":"none";words()};
 reset.onclick=()=>{map={};save();sel=-1;words()};
 const file=q("[data-m=file]");q("[data-m=exp]").onclick=download;q("[data-m=imp]").onclick=()=>file.click();
 file.onchange=async()=>{const f=file.files[0];file.value="";if(!f)return;
  try{if(f.size>65536)throw new Error("This is not a controller layout file.");importText(await f.text());say.textContent="Layout imported.";
   document.querySelectorAll("[data-padkeys]").forEach(k=>k.dispatchEvent(new Event("at-redraw")))}catch(e){say.textContent=e.message}};
 el.querySelectorAll("[data-b]").forEach(g=>g.querySelector("title")||g.insertAdjacentHTML("afterbegin",`<title>${NAMES[+g.dataset.b]}</title>`));
 el.querySelectorAll("[data-b]").forEach(g=>g.onclick=()=>{if(!cfg)return;sel=+g.dataset.b;armed=false;words()});
 el.querySelectorAll("[data-b]").forEach(g=>g.style.cursor="pointer");
 const tick=()=>{if(!el.isConnected){if(t++>600){clearInterval(timer);if(cfg)configuring--}return}t=0;
  const raw=getPads()[0],held=down(raw),kb=!!(raw&&raw.kb);
  if(kb&&cfg)btn.onclick();btn.style.display=kb?"none":"";
  if(cfg&&sel>=0){if(!held.length)armed=true;else if(armed){assign(sel,held[0]);say.textContent=`${NAMES[sel]} is set.`;sel=-1}}
  const g=raw&&apply(raw),on=new Set(down(g));
  el.querySelectorAll("[data-b]").forEach(n=>{const i=+n.dataset.b,c=n.querySelector(".h");c.setAttribute("fill",i===sel?"#f59e0b":on.has(i)?"#4ade80":"transparent")});
  el.querySelectorAll("[data-s]").forEach(n=>{const k=+n.dataset.s,a=g?g.axes:[];n.setAttribute("cx",+n.dataset.x+(a[k]||0)*9);n.setAttribute("cy",+n.dataset.y+(a[k+1]||0)*9)})};
 const timer=setInterval(tick,30);words()}
window.ATMap={apply,view,assign,keysView,exportText,importText,keyboard:on=>{kbOn=!!on;kbClear()},kbPad,get:()=>JSON.stringify(map),set:j=>{try{const m=JSON.parse(j||"{}");if(JSON.stringify(m)!==JSON.stringify(map)){map=m;save()}}catch(e){}},DRAWING,configuring:()=>configuring>0,reset:()=>{map={};save()}};
})();
