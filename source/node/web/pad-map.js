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
// map[target] = the physical button that acts as it
const src=i=>map[i]===undefined?i:map[i];
function apply(gp){if(!Object.keys(map).length)return gp;
 const n=Math.max(17,gp.buttons.length),b=[];for(let i=0;i<n;i++)b.push(gp.buttons[src(i)]||{pressed:false,value:0});
 return{index:gp.index,id:gp.id,connected:gp.connected,buttons:b,axes:gp.axes}}
// swapped, so no button ends up doing two things
function assign(target,phys){const was=src(target);for(let i=0;i<17;i++)if(i!==target&&src(i)===phys){map[i]=was;if(map[i]===i)delete map[i]}
 map[target]=phys;if(phys===target)delete map[target];save()}
const down=g=>{const l=[];if(g)g.buttons.forEach((x,i)=>{if(x&&(x.pressed||x.value>0.5))l.push(i)});return l};
function view(el,getPads){let cfg=false,sel=-1,armed=false,t=0;
 el.innerHTML=`<svg viewBox="0 0 360 244" style="width:100%;max-width:420px;display:block;margin:8px auto;user-select:none" role="img" aria-label="Controller">${DRAWING}</svg>
  <p data-m="say" style="margin:4px 0;font-size:13px;text-align:center"></p>
  <p style="margin:4px 0;text-align:center"><button type="button" class="btn sm" data-m="cfg">Configure buttons</button> <button type="button" class="btn sm" data-m="reset" hidden>Reset</button></p>`;
 const q=s=>el.querySelector(s),say=q("[data-m=say]"),btn=q("[data-m=cfg]"),reset=q("[data-m=reset]");
 const words=()=>{say.textContent=!cfg?"":sel<0?"Click a button in the drawing to change it. Nothing is sent while configuring.":`Press the button that should act as ${NAMES[sel]}…`};
 btn.onclick=()=>{cfg=!cfg;configuring+=cfg?1:-1;sel=-1;btn.textContent=cfg?"Done":"Configure buttons";reset.hidden=!cfg;words()};
 reset.onclick=()=>{map={};save();sel=-1;words()};
 el.querySelectorAll("[data-b]").forEach(g=>g.querySelector("title")||g.insertAdjacentHTML("afterbegin",`<title>${NAMES[+g.dataset.b]}</title>`));
 el.querySelectorAll("[data-b]").forEach(g=>g.onclick=()=>{if(!cfg)return;sel=+g.dataset.b;armed=false;words()});
 el.querySelectorAll("[data-b]").forEach(g=>g.style.cursor="pointer");
 const tick=()=>{if(!el.isConnected){if(t++>600){clearInterval(timer);if(cfg)configuring--}return}t=0;
  const raw=getPads()[0],held=down(raw);
  if(cfg&&sel>=0){if(!held.length)armed=true;else if(armed){assign(sel,held[0]);say.textContent=`${NAMES[sel]} is set.`;sel=-1}}
  const g=raw&&apply(raw),on=new Set(down(g));
  el.querySelectorAll("[data-b]").forEach(n=>{const i=+n.dataset.b,c=n.querySelector(".h");c.setAttribute("fill",i===sel?"#f59e0b":on.has(i)?"#4ade80":"transparent")});
  el.querySelectorAll("[data-s]").forEach(n=>{const k=+n.dataset.s,a=g?g.axes:[];n.setAttribute("cx",+n.dataset.x+(a[k]||0)*9);n.setAttribute("cy",+n.dataset.y+(a[k+1]||0)*9)})};
 const timer=setInterval(tick,30);words()}
window.ATMap={apply,view,assign,get:()=>JSON.stringify(map),set:j=>{try{const m=JSON.parse(j||"{}");if(JSON.stringify(m)!==JSON.stringify(map)){map=m;save()}}catch(e){}},DRAWING,configuring:()=>configuring>0,reset:()=>{map={};save()}};
})();
