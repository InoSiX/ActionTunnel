// ---------- The filing scientist (1.0.23): the picture beside a file transfer's progress ----------
// He carries the files toward a cabinet that stands at 100 %, walking or (fast transfers)
// running, and files them. At 100 % he shuts the drawer, then wipes his brow and polishes his
// glasses for as long as the transfer still has something to do (checking the copy, deleting).
// scientist.webp: 210x172 cells, 12 to a row, see-through, drawn from Anthony's animations.
// XferScene.kt reads the same sheet.
(function(){
const CW=210,CH=172,COLS=12;
const SET={walk:[0,14],run:[14,18],walkStop:[32,7],runStop:[39,6],walkFile:[45,17],runFile:[62,21],close:[83,26],phew:[109,30],closed:[139,1]};
// how far along the transfer each part of the story starts
const ARRIVE=.72,FILE=.78;
// after 100 %: the drawer, then "phew" forward and back again so that it ends as it began
const CLOSE_FPS=14,PHEW_FPS=12,PHEW_LOOP=45;
const img=new Image();let asked=false,ticking=false;
const st=new Map(); // key -> what is shown for one transfer
const now=()=>performance.now();
function state(key){let s=st.get(key);if(!s){s={p:-1,target:0,at:now(),pps:0,bps:0,fast:false,hold:false,done:false,clock:0,endAt:0,until:0,anim:false,last:now(),moved:now(),seen:now()};st.set(key,s)}return s}
// frac 0..1, bps bytes a second (0 = not known), total bytes (0 = not known), how: "run"|"hold"|"done"
function set(key,frac,bps,total,how){
 const s=state(key),t=now();let f=how==="done"?1:Math.max(0,Math.min(1,frac||0));
 if(s.p<0)s.p=f;
 if(f<s.target-.05||s.endAt&&f<.999){s.p=f;s.target=f;s.endAt=0;s.until=0} // run again, or more files found
 if(f!==s.target){s.target=f;s.at=t;s.moved=t}
 s.done=how==="done";s.hold=how==="hold";s.bps=bps||0;s.pps=total>0&&!s.hold&&!s.done?s.bps/total:0;s.seen=t;
 if(s.bps>15e6)s.fast=true;else if(s.bps<11e6)s.fast=false;
 if(!asked){asked=true;img.onload=()=>start();img.src="/assets/scientist.webp"}
 start();}
function html(key,frac,bps,total,how){set(key,frac,bps,total,how);
 return `<canvas class="xsc" data-xsc="${String(key).replace(/[&"<>]/g,"_")}" aria-hidden="true" style="display:block;width:100%;height:76px"></canvas>`}
function start(){if(!ticking){ticking=true;requestAnimationFrame(tick)}}
const still=window.matchMedia&&matchMedia("(prefers-reduced-motion: reduce)");
function cell(g,n,x,y,k){g.drawImage(img,(n%COLS)*CW,Math.floor(n/COLS)*CH,CW,CH,Math.round(x),y,Math.round(CW*k),Math.round(CH*k))}
const part=(set,u)=>set[0]+Math.max(0,Math.min(set[1]-1,Math.floor(u*set[1])));
function step(s,t){
 const dt=Math.min(.25,(t-s.last)/1000);if(dt<=0)return;s.last=t;
 // between two polls he goes on at the transfer's rate, a few seconds at most
 const goal=s.done?1:Math.min(s.target+s.pps*Math.min(3.5,(t-s.at)/1000),Math.max(s.target,.98));
 // never faster than this, so that a quick transfer is still seen to end with the drawer
 const top=s.p>=ARRIVE?.14:.45;
 if(goal>s.p)s.p=Math.min(goal,s.p+Math.min(top*dt,Math.max((goal-s.p)*dt*2,.004*dt)));
 s.legs=!s.hold&&!s.done&&!(still&&still.matches)&&(s.bps>0||t-s.moved<5000);

 if(s.p>=.999&&!s.endAt)s.endAt=t;
 if(s.legs){const l=Math.log10(Math.max(1,s.bps));
  const fps=s.fast?16+10*Math.max(0,Math.min(1,(l-7.2)/1.3)):7+9*Math.max(0,Math.min(1,(l-5)/2.2));
  s.clock+=dt*fps}}
// what he does once the cabinet is full
function ending(s,t){
 const e=(t-s.endAt)/1000,i=Math.floor(e*CLOSE_FPS),calm=still&&still.matches;
 s.anim=!calm;
 if(i<SET.close[1]&&!calm)return SET.close[0]+i;
 const u=Math.max(0,Math.floor((e-SET.close[1]/CLOSE_FPS)*PHEW_FPS));
 // over: he finishes the round he is in and stands
 if(!s.done)s.until=0;else if(!s.until)s.until=(Math.floor(u/PHEW_LOOP)+1)*PHEW_LOOP;
 if(calm||s.done&&u>=s.until){s.anim=false;return SET.phew[0]}
 const k=u%PHEW_LOOP;return SET.phew[0]+(k<30?k:28-2*(k-30))}
function draw(c,s,t){
 const w=c.clientWidth,h=c.clientHeight;if(!w||!h||!img.complete||!img.naturalWidth)return;
 const d=window.devicePixelRatio||1,W=Math.round(w*d),H=Math.round(h*d);
 const k=H/CH,home=W-CW*k-6*d,p=s.p;
 let n,x=home,cab=false;s.anim=false;
 if(p<ARRIVE){const set=s.fast?SET.run:SET.walk;n=set[0]+Math.floor(s.clock)%set[1];
  x=-22*k+(home+22*k)*(p/ARRIVE);s.skid=s.fast;cab=true}
 else if(p<FILE){n=part(s.skid?SET.runStop:SET.walkStop,(p-ARRIVE)/(FILE-ARRIVE));cab=true}
 else if(p<.999)n=part(s.skid?SET.runFile:SET.walkFile,(p-FILE)/(1-FILE));
 else n=ending(s,t);
 const sig=W+"x"+H+":"+n+":"+Math.round(x);if(c._sig===sig)return;c._sig=sig;
 if(c.width!==W||c.height!==H){c.width=W;c.height=H}
 const g=c.getContext("2d");g.clearRect(0,0,W,H);
 if(cab)cell(g,SET.closed[0],home,0,k);
 cell(g,n,x,0,k)}
// runs only while one of these pictures is on the page
function tick(){
 const t=now(),all=document.querySelectorAll("canvas.xsc");let busy=false;
 all.forEach(c=>{const s=st.get(c.dataset.xsc);if(s){const p=s.p;step(s,t);s.seen=t;draw(c,s,t);if(s.legs||s.anim||s.p!==p)busy=true}});
 if(!all.length)ticking=false;
 // nothing moving (paused, finished): look again now and then instead of every frame
 else if(busy)requestAnimationFrame(tick);else setTimeout(()=>requestAnimationFrame(tick),300);
 for(const[k,s]of st)if(t-s.seen>120000)st.delete(k)}
// ---- transfer jobs (/api/jobs) ----
const over=new Map(); // id -> when a watched job was first seen finished
// watched: this page showed him working on it
const watched=id=>st.has("job:"+id);
window.xsJob=j=>{
 const key="job:"+j.id,done=!!j.finished&&j.status==="done";
 if(done?!watched(j.id):(j.finished||!/^(running|paused|waiting|verifying|joining|receiving|sending|uploading|downloading)$/.test(j.status)))return "";
 const moving=!j.finished&&j.status!=="paused"&&j.status!=="waiting";
 return html(key,j.total?j.done/j.total:0,moving?j.speed:0,j.total,done?"done":moving?"run":"hold")};
// keep a job that has just finished in a list of running ones long enough to see the drawer shut
window.xsKeep=j=>{if(!j.finished)return true;if(j.status!=="done"||!watched(j.id))return false;
 if(!over.has(j.id))over.set(j.id,now());return now()-over.get(j.id)<10000};
window.xsHTML=html;window.xsSet=set;window.xsSeen=key=>st.has(key);
})();
