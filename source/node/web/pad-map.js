"use strict";
// A drawing of a standard controller with what is being sent lit up, and the person's own button
// layout for it (kept in this browser): "Configure", click a button in the drawing, press the one
// that should act as it. Numbers are the Gamepad API's standard buttons.
(function(){
const KEY="at_padmap";
const NAMES=["A","B","X","Y","LB","RB","LT","RT","View","Menu","L stick","R stick","D-pad up","D-pad down","D-pad left","D-pad right","Xbox"];
// [button, x, y, radius, label]
const AT=[[0,268,132,13,"A"],[1,294,108,13,"B"],[2,242,108,13,"X"],[3,268,84,13,"Y"],[4,88,46,15,"LB"],[5,272,46,15,"RB"],[6,88,16,14,"LT"],[7,272,16,14,"RT"],
 [8,152,96,10,"⧉"],[9,208,96,10,"≡"],[10,92,104,21,"LS"],[11,226,164,21,"RS"],[12,136,142,11,"▲"],[13,136,188,11,"▼"],[14,113,165,11,"◀"],[15,159,165,11,"▶"],[16,180,66,14,"◉"]];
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
 el.innerHTML=`<svg viewBox="0 0 360 214" style="width:100%;max-width:420px;display:block;margin:8px auto;user-select:none" role="img" aria-label="Controller">
  <path d="M96 56h168c38 0 62 30 72 74 10 46 8 78-18 80-24 2-40-36-66-42H108c-26 6-42 44-66 42-26-2-28-34-18-80 10-44 34-74 72-74z" fill="none" stroke="currentColor" stroke-opacity=".35" stroke-width="2"/>
  ${AT.map(([i,x,y,r,l])=>`<g data-b="${i}"><title>${NAMES[i]}</title><circle cx="${x}" cy="${y}" r="${r}" fill="transparent" stroke="currentColor" stroke-opacity=".55" stroke-width="1.5"/><text x="${x}" y="${y+4}" text-anchor="middle" font-size="11" fill="currentColor">${l}</text></g>`).join("")}
  <circle data-s="0" cx="92" cy="104" r="6" fill="currentColor" fill-opacity=".5" pointer-events="none"/><circle data-s="2" cx="226" cy="164" r="6" fill="currentColor" fill-opacity=".5" pointer-events="none"/></svg>
  <p data-m="say" style="margin:4px 0;font-size:13px;text-align:center"></p>
  <p style="margin:4px 0;text-align:center"><button type="button" class="btn sm" data-m="cfg">Configure buttons</button> <button type="button" class="btn sm" data-m="reset" hidden>Reset</button></p>`;
 const q=s=>el.querySelector(s),say=q("[data-m=say]"),btn=q("[data-m=cfg]"),reset=q("[data-m=reset]");
 const words=()=>{say.textContent=!cfg?"":sel<0?"Click a button in the drawing to change it. Nothing is sent while configuring.":`Press the button that should act as ${NAMES[sel]}…`};
 btn.onclick=()=>{cfg=!cfg;configuring+=cfg?1:-1;sel=-1;btn.textContent=cfg?"Done":"Configure buttons";reset.hidden=!cfg;words()};
 reset.onclick=()=>{map={};save();sel=-1;words()};
 el.querySelectorAll("[data-b]").forEach(g=>g.onclick=()=>{if(!cfg)return;sel=+g.dataset.b;armed=false;words()});
 el.querySelectorAll("[data-b]").forEach(g=>g.style.cursor="pointer");
 const tick=()=>{if(!el.isConnected){if(t++>600){clearInterval(timer);if(cfg)configuring--}return}t=0;
  const raw=getPads()[0],held=down(raw);
  if(cfg&&sel>=0){if(!held.length)armed=true;else if(armed){assign(sel,held[0]);say.textContent=`${NAMES[sel]} is set.`;sel=-1}}
  const g=raw&&apply(raw),on=new Set(down(g));
  el.querySelectorAll("[data-b]").forEach(n=>{const i=+n.dataset.b,c=n.querySelector("circle");c.setAttribute("fill",i===sel?"#f59e0b":on.has(i)?"#4ade80":"transparent")});
  el.querySelectorAll("[data-s]").forEach(n=>{const k=+n.dataset.s,a=g?g.axes:[],bx=k?226:92,by=k?164:104;n.setAttribute("cx",bx+(a[k]||0)*14);n.setAttribute("cy",by+(a[k+1]||0)*14)})};
 const timer=setInterval(tick,30);words()}
window.ATMap={apply,view,assign,configuring:()=>configuring>0,reset:()=>{map={};save()}};
})();
