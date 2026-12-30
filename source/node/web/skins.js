// ---------- skins (skin API 1.1, web) ----------
// A skin is a data package (.atskin zip) that changes how the interface looks and how its existing
// elements are arranged. It never adds a function: no scripts, no network, no new actions, no text
// of its own. The spec ships in the Skin Kit (Settings › Theme and units › Skin › Download skin kit).
// Ways back to the default look, none of which a skin can style or remove: the floating skin
// button, Settings › Theme and units › Skin, ?noskin=1 on the address, the boot watchdog (a skin
// that did not finish loading last time is switched off) and the runtime guard (a skin that hides,
// covers or shrinks a protected element is switched off for the session).
const SKIN={api:["1.0","1.1"],cur:null,active:false,why:"",log:[],obs:null,raf:0,guardT:0};
const SKIN_DB="at_skins",SKIN_MAX=8<<20,SKIN_FILE_MAX=2<<20;
const SKIN_TOKENS={"color.bg":"bg","color.surface":"surface","color.raised":"raised","color.line":"line","color.text":"text","color.muted":"muted","color.accent":"accent","color.on":"on",
 "color.good":"good","color.warn":"warn","color.crit":"crit","radius.card":"r","radius.control":"r-control","font.body":"font-body","font.mono":"font-mono","font.size":"font-size",
 "space.unit":"space","border.width":"border","shadow.card":"shadow","motion.fast":"motion-fast","motion.slow":"motion-slow"};
const SKIN_VARIANTS={button:["filled","outline","flat","bevelled"],iconButton:["filled","outline","flat","bevelled"],card:["flat","raised","outlined","glass","bevelled"],tile:["flat","raised","outlined","glass","bevelled"],
 tabs:["underline","pills","segmented","sidebar"],field:["outline","filled","bevelled"],select:["outline","filled","bevelled"],toggle:["outline","filled","bevelled"],banner:["filled","outline"],chip:["filled","outline"],dialog:["flat","raised"],toast:["flat","raised"]};
const SKIN_KINDS=["region","view","group","navItem","button","iconButton","field","select","toggle","tabs","tab","card","tile","ring","chart","table","list","listItem","banner","dialog","toast","chip","text"];
const SKIN_TB=[["brand",".mark"],["site","div.col"],["history","#navbf"],["search","#gsbox"],["fullgui","#fullgui"],["deploy","#deploybtn"],["update","#updbtn"],["clip","#clipbtn"],["map","#mapbtn"],["tunnels","#tunbtn"],["activity","#actbtn"],["bell","#bell"],["avatar","#avatar"]];
const SKIN_PANE_EXTRA=[["map","Map","Title bar button"],["xfer","File transfer","Files toolbar"],["usage","Disk usage","Files toolbar"],["clip","Universal clipboard","Title bar button"]];
const SKIN_NO_PANE=["wol","vpn","deploy","admin","settings"];
const SKIN_STATES=["disabled","selected","on","busy","warn","crit"];
const SKIN_PROTECTED=["shell.titlebar.bell","shell.titlebar.update","shell.nav.me","skin.button","shell.critical","shell.dialog"];

// ---------- the Interface Manifest (generated from the running app, so it lists only what exists) ----------
function skinManifest(){
 const views=NAV.map(([id,label])=>({id,label,nav:true,pane:!SKIN_NO_PANE.includes(id)})).concat(SKIN_PANE_EXTRA.map(([id,label,where])=>({id,label,nav:false,openFrom:where,pane:true})));
 const el=[];const add=(id,kind,parent,o)=>el.push(Object.assign({id,kind,parent},o||{}));
 [1,2,3,4].forEach(n=>add("shell.titlebar.island."+n,"card","shell.titlebar",{note:"drawn by the skin engine when layout.json uses islands"}));
 SKIN_TB.forEach(([k])=>add("shell.titlebar."+k,k==="search"?"field":k==="site"||k==="brand"?"group":"iconButton","shell.titlebar",{movable:"group",protected:k==="bell"||k==="update"||undefined}));
 NAV.forEach(([id,label])=>add("shell.nav."+id,"navItem","shell.nav",{action:"go",arg:id,label,icon:id,movable:"group"}));
 NAV_GROUPS.forEach(([g],i)=>add("shell.nav.group."+(i+1),"text","shell.nav",{label:g,movable:"group"}));
 add("shell.nav.more","navItem","shell.nav",{action:"go",arg:"more",label:"More",icon:"more",movable:"group"});
 add("shell.nav.guests","navItem","shell.nav",{label:"Guest links",icon:"link",movable:"group"});
 add("shell.nav.sites","group","shell.nav",{movable:"group"});
 add("shell.nav.me","group","shell.nav",{protected:true,movable:"group",note:"holds Sign out"});
 add("board.pane","group","shell.view",{note:"drawn by the skin engine for each board pane"});
 add("board.pane.title","text","board.pane",{});add("board.pane.open","iconButton","board.pane",{action:"go"});add("board.pane.popout","iconButton","board.pane",{action:"popOut"});
 add("board.pane.tab","tab","board.pane",{});
 return {skinApi:"1.1",app:(S.status&&S.status.version)||"",
  tokens:Object.fromEntries(Object.entries(SKIN_TOKENS).map(([t,v])=>[t,{cssVar:"--"+v,dark:skinTokenDefault(v,true),light:skinTokenDefault(v,false)}])),
  regions:["shell.app","shell.titlebar","shell.nav","shell.main","shell.view","shell.shortcuts","shell.dialog","shell.toast","shell.critical"],
  views,elements:el,kinds:SKIN_KINDS,states:SKIN_STATES,variants:SKIN_VARIANTS,icons:Object.keys(IC).sort(),protected:SKIN_PROTECTED,
  directives:{place:{at:["left","top","bottom","menu"],style:["bar","rail","dock"]},pin:{max:8},islands:{region:"shell.titlebar",children:SKIN_TB.map(([k])=>"shell.titlebar."+k),leftOver:"joins the last group"},board:{maxPanes:6,cols:12},density:["compact","normal","comfortable"],variant:{},order:{parents:["shell.nav"]},
   notYet:["move","group","collapse","grid"]},
  notes:["Views are not tagged element by element yet, so move, group, collapse and grid have no element ids to name and are refused. Style views through [data-kind] and [data-state]."]}}
function skinTokenDefault(v,dark){const p=PAL.find(x=>x[0]===theme.pal)||PAL[0],t=vars(p,dark);if(t[v])return t[v];
 return {good:dark?"#57D38C":"#1A7F4B",warn:dark?"#F2B33D":"#8A5A00",crit:dark?"#FF7A7A":"#B3261E",r:"14px","r-control":"10px","font-body":"Inter, system-ui","font-mono":"ui-monospace, monospace","font-size":"14px",space:"4px",border:"1px",shadow:"none","motion-fast":"120ms","motion-slow":"240ms"}[v]||""}

// ---------- zip ----------
async function skinUnzip(buf){
 const b=new Uint8Array(buf),dv=new DataView(buf);if(buf.byteLength>SKIN_MAX)throw new Error("The file is over 8 MB.");
 let e=-1;for(let i=b.length-22;i>=Math.max(0,b.length-65557);i--)if(dv.getUint32(i,true)===0x06054b50){e=i;break}
 if(e<0)throw new Error("This is not a zip file.");
 const n=dv.getUint16(e+10,true);let p=dv.getUint32(e+16,true);const out={},td=new TextDecoder();let total=0;
 for(let k=0;k<n;k++){if(dv.getUint32(p,true)!==0x02014b50)throw new Error("The zip's directory is damaged.");
  const flags=dv.getUint16(p+8,true),method=dv.getUint16(p+10,true),csize=dv.getUint32(p+20,true),usize=dv.getUint32(p+24,true),fl=dv.getUint16(p+28,true),xl=dv.getUint16(p+30,true),cl=dv.getUint16(p+32,true),ext=dv.getUint32(p+38,true),lo=dv.getUint32(p+42,true);
  const name=td.decode(b.subarray(p+46,p+46+fl));p+=46+fl+xl+cl;
  if(name.endsWith("/"))continue;
  if(flags&1)throw new Error(name+": encrypted files are not allowed.");
  if(((ext>>>16)&0xF000)===0xA000)throw new Error(name+": links are not allowed.");
  if(/(^|\/)\.\.(\/|$)|^\/|\\|:/.test(name))throw new Error(name+": paths outside the package are not allowed.");
  if(usize>SKIN_FILE_MAX)throw new Error(name+": over 2 MB.");total+=usize;if(total>SKIN_MAX)throw new Error("The skin unpacks to over 8 MB.");
  const ls=lo+30+dv.getUint16(lo+26,true)+dv.getUint16(lo+28,true),data=b.subarray(ls,ls+csize);
  let raw;if(method===0)raw=data;else if(method===8)raw=new Uint8Array(await new Response(new Blob([data]).stream().pipeThrough(new DecompressionStream("deflate-raw"))).arrayBuffer());else throw new Error(name+": unsupported compression.");
  if(raw.length!==usize)throw new Error(name+": size does not match the zip directory.");
  out[name]=raw}
 return out}
function skinZip(files){// store-only zip, for the skin kit
 const te=new TextEncoder(),crcT=skinZip.t||(skinZip.t=Array.from({length:256},(_,n)=>{let c=n;for(let k=0;k<8;k++)c=c&1?0xEDB88320^(c>>>1):c>>>1;return c>>>0}));
 const crc=d=>{let c=0xFFFFFFFF;for(let i=0;i<d.length;i++)c=crcT[(c^d[i])&255]^(c>>>8);return (c^0xFFFFFFFF)>>>0};
 const parts=[],cen=[];let off=0;
 for(const [name,v] of Object.entries(files)){const d=typeof v==="string"?te.encode(v):v,nm=te.encode(name),c=crc(d);
  const h=new DataView(new ArrayBuffer(30));h.setUint32(0,0x04034b50,true);h.setUint16(4,20,true);h.setUint16(6,0x800,true);h.setUint32(14,c,true);h.setUint32(18,d.length,true);h.setUint32(22,d.length,true);h.setUint16(26,nm.length,true);
  parts.push(new Uint8Array(h.buffer),nm,d);
  const ch=new DataView(new ArrayBuffer(46));ch.setUint32(0,0x02014b50,true);ch.setUint16(4,20,true);ch.setUint16(6,20,true);ch.setUint16(8,0x800,true);ch.setUint32(16,c,true);ch.setUint32(20,d.length,true);ch.setUint32(24,d.length,true);ch.setUint16(28,nm.length,true);ch.setUint32(42,off,true);
  cen.push(new Uint8Array(ch.buffer),nm);off+=30+nm.length+d.length}
 const cs=cen.reduce((a,x)=>a+x.length,0),end=new DataView(new ArrayBuffer(22));end.setUint32(0,0x06054b50,true);end.setUint16(8,Object.keys(files).length,true);end.setUint16(10,Object.keys(files).length,true);end.setUint32(12,cs,true);end.setUint32(16,off,true);
 return new Blob([...parts,...cen,new Uint8Array(end.buffer)],{type:"application/zip"})}

// ---------- storage (IndexedDB, per browser or app; pop-outs share it) ----------
function skinDB(){return new Promise((ok,no)=>{const r=indexedDB.open(SKIN_DB,1);r.onupgradeneeded=()=>r.result.createObjectStore("skins",{keyPath:"id"});r.onsuccess=()=>ok(r.result);r.onerror=()=>no(r.error)})}
async function skinStore(mode,f){const db=await skinDB();return new Promise((ok,no)=>{const tx=db.transaction("skins",mode),st=tx.objectStore("skins"),r=f(st);tx.oncomplete=()=>ok(r&&r.result);tx.onerror=()=>no(tx.error)})}
const skinList=()=>skinStore("readonly",s=>s.getAll()).then(x=>x||[]);
const skinGet=id=>skinStore("readonly",s=>s.get(id));
const skinPut=rec=>skinStore("readwrite",s=>s.put(rec));
const skinDel=id=>skinStore("readwrite",s=>s.delete(id));
function skinActiveId(){try{return localStorage.getItem("at_skin")||""}catch(e){return""}}
function skinSetActive(id){try{id?localStorage.setItem("at_skin",id):localStorage.removeItem("at_skin")}catch(e){}}

// ---------- validation (gates 1 and 2) ----------
const SKIN_FILE_RE=/^(skin|tokens|components|layout|android)\.json$|^web\/skin\.css$|^assets\/(icons\/[\w-]+\.svg|fonts\/[\w-]+\.woff2|bg\/[\w-]+\.(webp|png|jpg)|logo\.svg)$|^preview\/[\w.-]+\.(png|webp|jpg)$|^notes\.md$/;
function skinLum(c){const m=/^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(c||"");if(!m)return null;let h=m[1];if(h.length===3)h=h.split("").map(x=>x+x).join("");
 const v=[0,2,4].map(i=>parseInt(h.slice(i,i+2),16)/255).map(x=>x<=0.03928?x/12.92:Math.pow((x+0.055)/1.055,2.4));return 0.2126*v[0]+0.7152*v[1]+0.0722*v[2]}
function skinContrast(a,b){const x=skinLum(a),y=skinLum(b);if(x==null||y==null)return null;return (Math.max(x,y)+0.05)/(Math.min(x,y)+0.05)}
function skinHue(c){const m=/^#([0-9a-f]{6})$/i.exec(c||"");if(!m)return null;const [r,g,b]=[0,2,4].map(i=>parseInt(m[1].slice(i,i+2),16)/255),mx=Math.max(r,g,b),mn=Math.min(r,g,b),d=mx-mn;if(!d)return 0;
 let h=mx===r?((g-b)/d)%6:mx===g?(b-r)/d+2:(r-g)/d+4;return (h*60+360)%360}
function skinVerCmp(a,b){const x=String(a).split("."),y=String(b).split(".");for(let i=0;i<3;i++){if(y[i]==="*"||x[i]==="*")return 0;const d=(+x[i]||0)-(+y[i]||0);if(d)return d}return 0}
// A token value: a plain literal, and for colour tokens a hex, rgb()/rgba() or hsl()/hsla() colour.
function skinLiteral(k,v,shapeOnly){if(typeof v!=="string"||v.length>200||/var\(|calc\(|url\(|expression|[;{}<>\\]|!important/i.test(v))return false;
 return shapeOnly||!k.startsWith("color.")||/^(#[0-9a-f]{3}|#[0-9a-f]{6}|rgba?\([\d\s.,%]+\)|hsla?\([\d\s.,%deg]+\))$/i.test(v.trim())}
// Checks a whole package; returns {errors:[...], skin:{compiled parts}}.
async function skinCheck(files){
 const E=[],man=skinManifest(),dec=new TextDecoder(),txt=p=>dec.decode(files[p]),J=p=>{try{return JSON.parse(txt(p))}catch(e){E.push(p+": not valid JSON ("+e.message+")");return null}};
 const ids=new Set(man.elements.map(e=>e.id).concat(man.regions)),viewIds=new Set(man.views.map(v=>v.id)),paneOK=new Set(man.views.filter(v=>v.pane).map(v=>v.id));
 for(const p in files)if(!SKIN_FILE_RE.test(p))E.push(p+": file not allowed in a skin");
 if(!files["skin.json"])E.push("skin.json is missing");if(!files["tokens.json"])E.push("tokens.json is missing");
 if(E.length)return {errors:E};
 const sj=J("skin.json")||{},tj=J("tokens.json")||{},cj=files["components.json"]?J("components.json")||{}:{},lj=files["layout.json"]?J("layout.json")||{}:{directives:[]};
 const sk=["skinApi","name","author","version","minApp","maxApp","platforms","modes","description","notes"];
 for(const k of sk.slice(0,9))if(sj[k]==null)E.push("skin.json: "+k+" is missing");
 for(const k in sj)if(!sk.includes(k))E.push("skin.json: unknown key "+k);
 if(!SKIN.api.includes(sj.skinApi))E.push("skin.json: skinApi "+sj.skinApi+" is not supported (this app supports "+SKIN.api.join(", ")+")");
 if(typeof sj.name!=="string"||!sj.name.trim()||sj.name.length>40)E.push("skin.json: name must be 1 to 40 characters");
 if(typeof sj.description!=="string"||sj.description.length>120)E.push("skin.json: description must be at most 120 characters");
 if(!/^\d+\.\d+\.\d+$/.test(sj.version||""))E.push("skin.json: version must be like 1.0.0");
 if(!/^\d+\.\d+\.(\d+|\*)$/.test(sj.maxApp||"")||!/^\d+\.\d+\.\d+$/.test(sj.minApp||""))E.push("skin.json: minApp and maxApp must be like 0.9.9 and 0.9.*");
 const app=man.app;if(app&&/^\d/.test(app)&&sj.minApp&&sj.maxApp&&(skinVerCmp(app,sj.minApp)<0||skinVerCmp(app,sj.maxApp)>0))E.push(`skin.json: made for Action Tunnel ${sj.minApp} to ${sj.maxApp}; this is ${app}`);
 if(!Array.isArray(sj.platforms)||!sj.platforms.every(x=>["web","windows","linux","dsm","android"].includes(x)))E.push("skin.json: platforms may hold web, windows, linux, dsm, android");
 if(!Array.isArray(sj.modes)||!sj.modes.length||!sj.modes.every(x=>x==="dark"||x==="light"))E.push("skin.json: modes must hold dark, light or both");
 if(sj.notes!=null&&!(Array.isArray(sj.notes)&&sj.notes.every(x=>typeof x==="string")))E.push("skin.json: notes must be a list of strings");
 // tokens
 const tok={};for(const m of ["dark","light"]){const t=tj[m];if(t==null)continue;if(typeof t!=="object"){E.push("tokens.json: "+m+" must be an object");continue}tok[m]={};
  for(const [k,v] of Object.entries(t)){if(!SKIN_TOKENS[k]){E.push(`tokens.json: unknown token ${k}`);continue}
   if(!skinLiteral(k,v,true)){E.push(`tokens.json: ${k} must be a literal value`);continue}
   if(!skinLiteral(k,v))E.push(`tokens.json: ${k} must be a colour`);
   tok[m][k]=v.trim()}}
 for(const k in tj)if(k!=="dark"&&k!=="light")E.push("tokens.json: unknown key "+k);
 for(const m of (sj.modes||[])){const t=tok[m]||{},pal=PAL.find(x=>x[0]===theme.pal)||PAL[0],def=vars(pal,m==="dark"),val=k=>t[k]||def[SKIN_TOKENS[k]]||skinTokenDefault(SKIN_TOKENS[k],m==="dark");
  for(const [a,b,n] of [["color.text","color.bg",4.5],["color.text","color.surface",4.5],["color.muted","color.surface",3],["color.on","color.accent",4.5],["color.good","color.surface",3],["color.warn","color.surface",3],["color.crit","color.surface",3]]){
   if(!t[a]&&!t[b])continue;const r=skinContrast(val(a),val(b));
   if(r==null){if(t[a]&&t[b])E.push(`${m}: ${a} on ${b} must be hex colours to be checked`);continue}
   if(r<n)E.push(`${m}: ${a} on ${b} is ${r.toFixed(1)}:1, needs ${n}:1`)}
  if(t["color.good"]||t["color.warn"]||t["color.crit"]){const h=["color.good","color.warn","color.crit"].map(k=>skinHue(val(k)));
   if(h.every(x=>x!=null))for(let i=0;i<3;i++)for(let j=i+1;j<3;j++){let d=Math.abs(h[i]-h[j]);d=Math.min(d,360-d);if(d<30)E.push(`${m}: status colours must be at least 30° of hue apart`)}}}
 // components
 const comp={};for(const [k,v] of Object.entries(cj)){if(!SKIN_VARIANTS[k]){E.push("components.json: unknown kind "+k);continue}
  if(!v||!SKIN_VARIANTS[k].includes(v.variant)){E.push(`components.json: ${k} variant must be one of ${SKIN_VARIANTS[k].join(", ")}`);continue}
  for(const [tk,tv] of Object.entries(v.tokens||{})){if(!SKIN_TOKENS[tk])E.push(`components.json: ${k} has unknown token ${tk}`);
   else if(!skinLiteral(tk,tv))E.push(`components.json: ${k} token ${tk} must be a literal value`+(tk.startsWith("color.")?" (a colour)":""))}
  for(const kk in v)if(kk!=="variant"&&kk!=="tokens")E.push(`components.json: ${k} has unknown key ${kk}`);
  comp[k]=v}
 // layout
 const L={place:null,pin:null,islands:null,board:null,density:{},variant:[],order:[]};const dirs=Array.isArray(lj.directives)?lj.directives:(E.push("layout.json: needs a directives list"),[]);
 for(const k in lj)if(k!=="directives")E.push("layout.json: unknown key "+k);
 const v11=sj.skinApi==="1.1";
 for(const d of dirs){const kind=["place","order","move","group","collapse","variant","density","grid","pin","islands","board"].find(k=>k in d),bad=m=>E.push(`layout.json ${kind||"?"}: ${m}`);
  if(!kind){bad("unknown directive "+JSON.stringify(d).slice(0,80));continue}
  if(man.directives.notYet.includes(kind)){bad("not available yet: views are not tagged element by element in this app version");continue}
  if(kind==="place"){if(d.place!=="shell.nav")bad("only shell.nav can be placed in this version");
   else if(!man.directives.place.at.includes(d.at))bad("at must be left, top, bottom or menu");
   else if(d.style&&!man.directives.place.style.includes(d.style))bad("style must be bar, rail or dock");
   else if(d.style&&d.style!=="bar"&&!v11)bad("style needs skinApi 1.1");else L.place={at:d.at,style:d.style||"bar"}}
  else if(kind==="pin"){if(!v11)bad("needs skinApi 1.1");else if(d.pin!=="shell.nav"||!Array.isArray(d.ids)||d.ids.length>8)bad("pin takes shell.nav and up to 8 nav ids");
   else{const bad1=d.ids.filter(i=>!/^shell\.nav\./.test(i)||!ids.has(i)||/^shell\.nav\.(group\.\d+|sites|me|more)$/.test(i));if(bad1.length)bad("not nav tabs: "+bad1.join(", "));else L.pin=d.ids.map(i=>i.slice(10))}}
  else if(kind==="islands"){if(!v11)bad("needs skinApi 1.1");else if(d.islands!=="shell.titlebar"||!Array.isArray(d.groups))bad("islands takes shell.titlebar and a groups list");
   else if(!d.groups.length||d.groups.length>4||!d.groups.every(g=>Array.isArray(g)&&g.length))bad("groups must be 1 to 4 non-empty lists");
   else{// children left out join the last group, so an app update that adds a title bar button does not break the skin
    const flat=d.groups.flat(),need=SKIN_TB.map(([k])=>"shell.titlebar."+k);const miss=need.filter(i=>!flat.includes(i)),extra=flat.filter(i=>!need.includes(i)),dup=flat.filter((x,i)=>flat.indexOf(x)!==i);
    if(extra.length||dup.length)bad("title bar children are "+need.join(", ")+(extra.length?"; unknown "+extra.join(", "):"")+(dup.length?"; twice "+dup.join(", "):""));
    else{const g=d.groups.map(x=>x.slice());g[g.length-1].push(...miss);L.islands=g.map(x=>x.map(i=>i.slice(15)))}}}
  else if(kind==="board"){if(!v11){bad("needs skinApi 1.1");continue}if(L.board){bad("one board per skin");continue}
   if(!viewIds.has(d.board)){bad("unknown host view "+d.board);continue}
   const cols=d.cols||12;if(!(cols>=1&&cols<=12))bad("cols must be 1 to 12");
   const panes=Array.isArray(d.panes)?d.panes:[];if(!panes.length||panes.length>6){bad("1 to 6 panes");continue}const seen=[];let ok=true;
   for(const p of panes){const vs=p.tabs||[p.view];if(p.tabs&&!(p.tabs.length>=2&&p.tabs.length<=4)){bad("a tabs pane holds 2 to 4 views");ok=false}
    for(const v of vs){if(!viewIds.has(v)){bad("unknown view "+v);ok=false}else if(!paneOK.has(v)){bad(v+" cannot be a pane"+(v===d.board?" or host a board":""));ok=false}seen.push(v)}
    for(const ax of ["col","row"]){const r=p[ax];if(!Array.isArray(r)||r.length!==2||!(r[0]>=1&&r[1]>r[0]&&r[1]<=(ax==="col"?cols+1:13))){bad(`pane ${ax} must be [start, end] grid lines`);ok=false}}
    for(const kk in p)if(!["view","tabs","col","row"].includes(kk)){bad("unknown pane key "+kk);ok=false}
    if(p.tabs&&p.view){bad("a pane has view or tabs, not both");ok=false}}
   if(!seen.includes(d.board)){bad("the host view must be one of the panes");ok=false}
   if(new Set(seen).size!==seen.length){bad("a view can appear once on a board");ok=false}
   if(ok)L.board={host:d.board,cols,panes:panes.map(p=>({views:p.tabs||[p.view],col:p.col,row:p.row}))}}
  else if(kind==="density"){if(!["compact","normal","comfortable"].includes(d.density))bad("density must be compact, normal or comfortable");else if(d.view&&!viewIds.has(d.view))bad("unknown view "+d.view);else L.density[d.view||"*"]=d.density}
  else if(kind==="variant"){const target=d.variant,kindOf=SKIN_VARIANTS[target]?target:(man.elements.find(e=>e.id===target)||{}).kind;
   if(!kindOf||!SKIN_VARIANTS[kindOf])bad("unknown kind or element "+target);else if(!SKIN_VARIANTS[kindOf].includes(d.use))bad(`${target} variant must be one of ${SKIN_VARIANTS[kindOf].join(", ")}`);else L.variant.push({target,kind:kindOf,use:d.use})}
  else if(kind==="order"){if(d.order!=="shell.nav"||!Array.isArray(d.ids))bad("only shell.nav can be ordered in this version");else{const b2=d.ids.filter(i=>!ids.has(i)||!i.startsWith("shell.nav."));if(b2.length)bad("unknown ids "+b2.join(", "));else L.order=d.ids.map(i=>i.slice(10))}}}
 if(L.pin&&!(L.place&&L.place.style==="dock"))E.push("layout.json pin: needs place shell.nav with style dock");
 // assets
 const icons={},fonts={},imgs={};let logo="";
 for(const p in files){let m;
  if((m=/^assets\/icons\/([\w-]+)\.svg$/.exec(p))){if(!IC[m[1]]){E.push(`${p}: ${m[1]} is not an icon the app uses`);continue}const s=skinSVG(txt(p));if(s.err)E.push(p+": "+s.err);else icons[m[1]]=s.svg}
  else if(p==="assets/logo.svg"){const s=skinSVG(txt(p));if(s.err)E.push(p+": "+s.err);else logo=s.svg}
  else if((m=/^assets\/fonts\/([\w-]+)\.woff2$/.exec(p))){const f=files[p];if(!(f[0]===0x77&&f[1]===0x4F&&f[2]===0x46&&f[3]===0x32))E.push(p+": not a WOFF2 font");else fonts[m[1]]=skinB64(f,"font/woff2")}
  else if((m=/^assets\/bg\/([\w-]+\.(webp|png|jpg))$/.exec(p))){const f=files[p],ok=m[2]==="png"?f[0]===0x89&&f[1]===0x50:m[2]==="jpg"?f[0]===0xFF&&f[1]===0xD8:f[8]===0x57&&f[9]===0x45&&f[10]===0x42&&f[11]===0x50;
   if(!ok)E.push(p+": the file is not a real "+m[2]);else imgs["assets/bg/"+m[1]]=skinB64(f,{webp:"image/webp",png:"image/png",jpg:"image/jpeg"}[m[2]])}}
 // CSS
 let css="";if(files["web/skin.css"]){const r=skinCSS(txt("web/skin.css"),ids,imgs);E.push(...r.errors);css=r.css}
 return {errors:E,skin:{meta:sj,tokens:tok,components:comp,layout:L,css,icons,fonts,logo}}}
function skinB64(u8,type){let s="";for(let i=0;i<u8.length;i+=0x8000)s+=String.fromCharCode.apply(null,u8.subarray(i,i+0x8000));return `data:${type};base64,`+btoa(s)}
function skinSVG(src){
 const doc=new DOMParser().parseFromString(src,"image/svg+xml"),root=doc.documentElement;
 if(!root||root.nodeName!=="svg"||doc.querySelector("parsererror"))return {err:"not a valid SVG"};
 if(!root.getAttribute("viewBox"))return {err:"needs a viewBox"};
 const okTags=new Set(["svg","g","path","circle","ellipse","rect","line","polyline","polygon","defs","linearGradient","radialGradient","stop","title","clipPath","mask","use"]);
 for(const n of [root,...root.querySelectorAll("*")]){if(!okTags.has(n.nodeName))return {err:`<${n.nodeName}> is not allowed`};
  for(const a of [...n.attributes]){const v=a.value;if(/^on/i.test(a.name)||a.name==="style")return {err:`attribute ${a.name} is not allowed`};
   if(/href$/i.test(a.name)&&!/^#[\w-]+$/.test(v))return {err:"links other than #local are not allowed"};
   if(/url\(\s*['"]?(?!#)/i.test(v)||/javascript:|data:/i.test(v))return {err:"external references are not allowed"}}}
 root.removeAttribute("width");root.removeAttribute("height");
 return {svg:new XMLSerializer().serializeToString(root)}}
// The CSS subset: parsed, checked and rewritten under html[data-skin]. Selectors may use only
// [data-ui], [data-kind], [data-state], a leading [data-mode], combinators and five pseudo-classes.
function skinCSS(src,ids,imgs){
 const E=[],out=[];src=src.replace(/\/\*[\s\S]*?\*\//g,"");
 if(/@(?!keyframes\b)/.test(src))E.push("skin.css: only @keyframes is allowed among at-rules");
 if(/<|\\/.test(src))E.push("skin.css: < and \\ are not allowed");
 const famRe=/^(color|background(-color|-image|-size|-position|-repeat|-blend-mode)?|border(-(top|right|bottom|left))?(-(color|width|style|radius))?|border-(top|bottom)-(left|right)-radius|border-radius|box-shadow|text-shadow|text-transform|font(-(family|size|weight|style))?|letter-spacing|line-height|padding(-(top|right|bottom|left))?|margin(-(top|right|bottom|left))?|gap|row-gap|column-gap|(min|max)-(width|height)|grid(-[a-z]+)*|flex(-[a-z]+)?|order|align-[a-z]+|justify-[a-z]+|transform(-origin)?|transition(-[a-z]+)?|animation(-[a-z]+)?|filter|backdrop-filter|opacity|outline|outline-offset|outline-color|outline-style|outline-width|text-align|text-decoration)$/;
 const decoRe=/^(content|display|position|inset|top|right|bottom|left|width|height|z-index)$/;
 const selTok=/\s*(\[data-(ui|kind|state|mode)(~?=)("[\w.-]+"|'[\w.-]+'|[\w.-]+)\]|::?(hover|focus-visible|active|before|after)|[>+~]|\s+)/y;
 const decl=(body,deco,where)=>{const ok=[];for(let d of body.split(";")){d=d.trim();if(!d)continue;const i=d.indexOf(":");if(i<1){E.push(`skin.css ${where}: cannot read "${d.slice(0,40)}"`);continue}
  const p=d.slice(0,i).trim().toLowerCase();let v=d.slice(i+1).trim().replace(/!important/gi,"").trim();
  if(!(famRe.test(p)||(deco&&decoRe.test(p))||p==="position")){E.push(`skin.css ${where}: property ${p} is not allowed${decoRe.test(p)?" outside ::before/::after":""}`);continue}
  if(/expression|javascript:|behavior|-moz-binding|@import/i.test(v)){E.push(`skin.css ${where}: ${p} value refused`);continue}
  if(/url\(/i.test(v)){let bad=false;v=v.replace(/url\(\s*['"]?([^'")]+)['"]?\s*\)/gi,(m,u)=>{if(imgs[u])return `url("${imgs[u]}")`;bad=true;return m});if(bad){E.push(`skin.css ${where}: url() must name an image in assets/bg/`);continue}}
  if(p==="content"&&!/^(""|'')$/.test(v)&&!/^url\("data:image/.test(v)){E.push(`skin.css ${where}: content may only be "" or a package image`);continue}
  if(p==="position"&&(deco?v!=="absolute"&&v!=="relative":v!=="relative")){E.push(`skin.css ${where}: position must be ${deco?"absolute or relative":"relative (absolute only on ::before/::after)"}`);continue}
  if(p==="opacity"&&!deco&&parseFloat(v)<0.6){E.push(`skin.css ${where}: opacity below 0.6`);continue}
  if((p==="outline"||p==="outline-style"||p==="outline-width")&&(/\bnone\b|\bhidden\b/.test(v)||/^0(px)?(\s|$)/.test(v))&&!deco){E.push(`skin.css ${where}: outlines must stay visible`);continue}
  if(/^(display|visibility|pointer-events)$/.test(p)&&/none|hidden/.test(v)&&!deco){E.push(`skin.css ${where}: ${p}: ${v} is refused`);continue}
  if(/[{}]/.test(v)){E.push(`skin.css ${where}: bad value`);continue}
  ok.push(p+":"+v)}return ok.join(";")};
 const scope=sel=>{sel=sel.trim();let i=0,prefix="html[data-skin]",rest=sel;const m=/^\[data-mode=("?)(dark|light)\1\]/.exec(sel);
  if(m){prefix+=m[2]==="light"?".light":":not(.light)";rest=sel.slice(m[0].length);if(rest&&!/^\s/.test(rest))return {err:"[data-mode] must stand alone before a space"}}
  prefix+=":not(#at-skin-a):not(#at-skin-b)"; // two id weights, so skin rules beat the app's own #nav, #view… rules (inline styles and !important still win)
  if(/\[data-mode/.test(rest))return {err:"[data-mode] may only start a selector"};
  selTok.lastIndex=0;let s=rest;i=0;const r=new RegExp(selTok.source,"y");while(i<s.length){r.lastIndex=i;const t=r.exec(s);if(!t||!t[0].length)return {err:`"${s.slice(i,i+20)}" is not allowed in a selector`};
   if(t[2]==="ui"){const id=t[4].replace(/['"]/g,"");if(!ids.has(id))return {err:`unknown id ${id}`}}i=r.lastIndex}
  if(!rest.trim())return {err:"empty selector"};
  rest=rest.replace(/\[data-(ui|kind|state)(~?=)(["']?)([\w.-]+)\3\]/g,'[data-$1$2"$4"]'); // quoted, so ids with dots stay valid CSS
  return {sel:prefix+" "+rest.trim(),deco:/::(before|after)/.test(rest)}};
 // keyframes first
 src=src.replace(/@keyframes\s+([\w-]+)\s*\{((?:[^{}]*\{[^{}]*\})*)\s*\}/g,(m,name,body)=>{const frames=[];body.replace(/([\w%,\s.]+)\{([^{}]*)\}/g,(mm,k,b)=>{frames.push(k.trim()+"{"+decl(b,false,"@keyframes "+name)+"}")});out.push(`@keyframes skin-${name}{${frames.join("")}}`);return ""});
 src.replace(/([^{}]+)\{([^{}]*)\}/g,(m,sels,body)=>{const S2=[];let deco=true;for(const s of sels.split(",")){const r=scope(s);if(r.err){E.push(`skin.css "${s.trim().slice(0,60)}": ${r.err}`);return}S2.push(r.sel);deco=deco&&r.deco}
  const d=decl(body,deco,sels.trim().slice(0,40)).replace(/animation(-name)?:\s*([\w-]+)/g,(mm,a,n)=>`animation${a||""}:skin-${n}`);if(d)out.push(S2.join(",")+"{"+d+"}");return ""});
 if(/[{}]/.test(src.replace(/([^{}]+)\{([^{}]*)\}/g,"")))E.push("skin.css: unbalanced braces");
 return {errors:E,css:out.join("\n")}}

// ---------- applying a skin ----------
const SKIN_VAR_CSS={
 button:{filled:"background:var(--accent);color:var(--on);border-color:transparent",outline:"background:transparent;border:var(--border,1px) solid var(--line)",flat:"background:transparent;border-color:transparent",
  bevelled:"border:2px solid;border-color:#FFF #404040 #404040 #FFF;box-shadow:inset -1px -1px 0 #808080,inset 1px 1px 0 #DFDFDF;border-radius:var(--r-control,0)"},
 card:{flat:"box-shadow:none;border-color:transparent",raised:"box-shadow:var(--shadow,0 6px 20px rgba(0,0,0,.25))",outlined:"box-shadow:none;border:var(--border,1px) solid var(--line)",
  glass:"background:color-mix(in srgb,var(--surface) 80%,transparent);backdrop-filter:blur(14px);border:1px solid var(--line);box-shadow:var(--shadow,0 8px 30px rgba(0,0,0,.4))",
  bevelled:"border:2px solid;border-color:#FFF #404040 #404040 #FFF;box-shadow:inset -1px -1px 0 #808080,inset 1px 1px 0 #DFDFDF"},
 tabs:{underline:"border-bottom:1px solid var(--line)",pills:"border-bottom:0;gap:6px",segmented:"border:1px solid var(--line);border-radius:var(--r-control,10px);padding:2px;gap:2px;border-bottom-width:1px",sidebar:"flex-direction:column;border-bottom:0;border-right:1px solid var(--line)"},
 field:{outline:"background:transparent;border:1px solid var(--line)",filled:"background:var(--raised);border-color:transparent",bevelled:"border:2px solid;border-color:#404040 #FFF #FFF #404040"},
 banner:{filled:"",outline:"background:transparent"},chip:{filled:"",outline:"background:transparent;border:1px solid var(--line)"},dialog:{flat:"box-shadow:none",raised:""},toast:{flat:"box-shadow:none",raised:""}};
SKIN_VAR_CSS.iconButton=SKIN_VAR_CSS.button;SKIN_VAR_CSS.tile=SKIN_VAR_CSS.card;SKIN_VAR_CSS.select=SKIN_VAR_CSS.field;SKIN_VAR_CSS.toggle=SKIN_VAR_CSS.field;
function skinVariantCSS(kind,use,sel){const v=(SKIN_VAR_CSS[kind]||{})[use];if(!v)return"";let r=`${sel}{${v}}`;
 if(kind==="tabs"&&use==="pills")r+=`${sel}>[data-kind=tab]{border-radius:999px;border-bottom:0}${sel}>[data-kind=tab][data-state~=selected]{background:var(--raised)}`;
 if(kind==="tabs"&&use==="segmented")r+=`${sel}>[data-kind=tab]{border-radius:calc(var(--r-control,10px) - 2px);border-bottom:0}${sel}>[data-kind=tab][data-state~=selected]{background:var(--raised)}`;
 if((kind==="button"||kind==="iconButton")&&(use==="outline"||use==="flat"))r+=`${sel}.pri{color:var(--accent)}`;
 if((kind==="button"||kind==="iconButton")&&use==="bevelled")r+=`${sel}:active{border-color:#404040 #FFF #FFF #404040;box-shadow:inset 1px 1px 0 #808080}`;
 return r}
function skinBuildCSS(sk){
 const c=[],L=sk.layout,tv=t=>Object.entries(t||{}).map(([k,v])=>`--${SKIN_TOKENS[k]}:${v}!important`).join(";");
 c.push(`html[data-skin]:not(.light){${tv(sk.tokens.dark)}}html[data-skin].light{${tv(sk.tokens.light)}}`);
 for(const [k,v] of Object.entries(sk.components))if(v.tokens)c.push(`html[data-skin] [data-kind=${k}]{${Object.entries(v.tokens).map(([t,x])=>`--${SKIN_TOKENS[t]}:${x}`).join(";")}}`);
 const has=t=>(sk.tokens.dark&&sk.tokens.dark[t])||(sk.tokens.light&&sk.tokens.light[t]);
 if(has("font.body"))c.push(`html[data-skin]{font-family:var(--font-body)!important}html[data-skin] body{font-family:var(--font-body)}`);
 if(has("font.size"))c.push(`html[data-skin] body{font-size:var(--font-size)}`);
 if(has("radius.control"))c.push(`html[data-skin] [data-kind=button],html[data-skin] [data-kind=iconButton],html[data-skin] [data-kind=field],html[data-skin] [data-kind=select],html[data-skin] #nav button{border-radius:var(--r-control)}`);
 if(has("border.width"))c.push(`html[data-skin] [data-kind=card],html[data-skin] [data-kind=button]{border-width:var(--border)}`);
 if(has("shadow.card"))c.push(`html[data-skin] [data-kind=card]{box-shadow:var(--shadow)}`);
 if(has("motion.fast"))c.push(`html[data-skin] [data-kind=button],html[data-skin] [data-kind=tab]{transition-duration:var(--motion-fast)}`);
 for(const [name,url] of Object.entries(sk.fonts))c.push(`@font-face{font-family:"${name}";src:url("${url}") format("woff2");font-display:swap}`);
 for(const [k,v] of Object.entries(sk.components))c.push(skinVariantCSS(k,v.variant,`html[data-skin] [data-kind=${k}]`));
 for(const v of L.variant)c.push(skinVariantCSS(v.kind,v.use,SKIN_VARIANTS[v.target]?`html[data-skin] [data-kind=${v.kind}]`:`html[data-skin] [data-ui="${v.target}"]`));
 c.push(skinDensityCSS(L.density));
 c.push(sk.css);
 return c.join("\n")}
function skinDensityCSS(d){const r=[],rule=(sel,k)=>k==="compact"?`${sel} [data-kind=button]{min-height:30px;padding-top:0;padding-bottom:0}${sel} [data-kind=card]{padding:10px;gap:8px}${sel} [data-kind=tile]{padding:7px 10px}`:k==="comfortable"?`${sel} [data-kind=button]{min-height:42px}${sel} [data-kind=card]{padding:20px;gap:14px}${sel} [data-kind=tile]{padding:12px 16px}`:"";
 for(const [v,k] of Object.entries(d||{}))r.push(rule(v==="*"?"html[data-skin]":`html[data-skin][data-view="${v}"]`,k));return r.join("")}

// Tags the elements a skin may name: data-ui on shell parts, data-kind and data-state everywhere.
function skinTag(root){
 if(!SKIN.active)return;root=root||document;
 const tb=document.querySelector("header.tb");
 if(root===document){const ap=$("#app");if(ap!==NOWHERE)ap.dataset.ui="shell.app";const mw=document.querySelector(".mainwrap");if(mw)mw.dataset.ui="shell.main";const sc=$("#shortcuts");if(sc!==NOWHERE)sc.dataset.ui="shell.shortcuts";if(tb)tb.dataset.ui="shell.titlebar";const nv=$("#nav");if(nv!==NOWHERE)nv.dataset.ui="shell.nav";const v=$("#view");if(v!==NOWHERE)v.dataset.ui="shell.view";
  const dl=$("#dlg");if(dl!==NOWHERE)dl.dataset.ui="shell.dialog";const t=$("#toast");if(t!==NOWHERE){t.dataset.ui="shell.toast";t.dataset.kind="toast"}const cp=$("#critpop");if(cp!==NOWHERE)cp.dataset.ui="shell.critical";
  if(tb)for(const [k,sel] of SKIN_TB){const e=tb.querySelector(sel);if(e)e.dataset.ui="shell.titlebar."+k}
  let g=0;$$("#nav > *").forEach(e=>{if(e.classList.contains("navgrp"))e.dataset.ui="shell.nav.group."+(++g);else if(e.dataset.act==="go")e.dataset.ui="shell.nav."+e.dataset.arg;else if(e.classList.contains("sites"))e.dataset.ui="shell.nav.sites";else if(e.id==="navguestlinks"){e.dataset.ui="shell.nav.guests";if(!e.dataset.kind)e.dataset.kind="navItem"}else if(e.classList.contains("me"))e.dataset.ui="shell.nav.me"})}
 const q=s=>root.querySelectorAll?root.querySelectorAll(s):[];
 const set=(s,k)=>q(s).forEach(e=>{if(!e.dataset.kind)e.dataset.kind=k});
 set("#nav > button[data-act=go]","navItem");set(".btn.icon","iconButton");set(".btn","button");set(".card","card");set(".tile","tile");set(".tabs","tabs");set(".tabs > button,.tabs > a","tab");set(".pill,.chip","chip");set(".banner","banner");
 set("input[type=checkbox],input[type=radio]","toggle");set("input:not([type=checkbox]):not([type=radio]):not([type=hidden]):not([type=range]),textarea","field");set("select","select");set("dialog","dialog");
 q("[data-kind]").forEach(e=>{const s=[];if(e.disabled||e.getAttribute("aria-disabled")==="true")s.push("disabled");if(e.getAttribute("aria-current")||e.getAttribute("aria-selected")==="true"||e.classList.contains("on")||e.classList.contains("active"))s.push("selected");
  if(e.classList.contains("on")||e.checked)s.push("on");if(e.classList.contains("busy"))s.push("busy");if(e.classList.contains("warn"))s.push("warn");if(e.classList.contains("crit")||e.classList.contains("danger"))s.push("crit");
  const v=s.join(" ");if(e.dataset.state!==v){if(v)e.dataset.state=v;else delete e.dataset.state}})}
function skinWatch(){if(SKIN.obs)return;SKIN.obs=new MutationObserver(()=>{if(SKIN.raf)return;SKIN.raf=requestAnimationFrame(()=>{SKIN.raf=0;skinTag(document)})});
 SKIN.obs.observe(document.body,{childList:true,subtree:true,attributes:true,attributeFilter:["class","aria-current","aria-selected","disabled"]})}

function skinLayout(){
 const sk=SKIN.cur,L=sk&&sk.layout,h=document.documentElement;if(!skinOn()||!L)return;
 if(POP)return; // pop-outs and board panes take colours, components and CSS, not the shell layout
 if(L.place){h.dataset.navAt=L.place.at;h.dataset.navStyle=L.place.style}
 const nav=$("#nav");
 if(L.order&&L.order.length&&nav!==NOWHERE){const by=k=>nav.querySelector(`[data-act=go][data-arg="${k}"]`);let anchor=null;for(const k of L.order){const b=by(k);if(!b)continue;if(anchor)anchor.after(b);else{const first=nav.querySelector("[data-act=go]");if(first&&first!==b)first.before(b)}anchor=b}}
 if(L.pin&&nav!==NOWHERE){h.dataset.navPin="1";nav.querySelectorAll("button[data-act=go]").forEach(b=>b.classList.toggle("skin-unpinned",b.dataset.arg!=="more"&&!L.pin.includes(b.dataset.arg)))}
 if(L.place&&L.place.at==="menu"&&!$("#skinmenu").id){const tb=document.querySelector("header.tb"),b=document.createElement("button");b.id="skinmenu";b.className="btn icon ghost";b.title="Menu";b.setAttribute("aria-label","Menu");b.innerHTML=svg("more");
  b.addEventListener("click",e=>{e.stopPropagation();h.classList.toggle("skin-navopen")});document.addEventListener("click",e=>{if(!e.target.closest("#nav,#skinmenu"))h.classList.remove("skin-navopen")});if(tb)tb.prepend(b)}
 if(L.islands){const tb=document.querySelector("header.tb");if(tb&&!tb.querySelector(".skin-island")){const drags=[...tb.querySelectorAll(":scope>.tbdrag")];
  const groups=L.islands.map((g,i)=>{const d=document.createElement("div");d.className="skin-island card";d.dataset.ui="shell.titlebar.island."+(i+1);for(const k of g){const sel=(SKIN_TB.find(x=>x[0]===k)||[])[1];const e=sel&&tb.querySelector(sel);if(e)d.appendChild(e)}return d});
  groups.forEach((g,i)=>{tb.appendChild(g);if(i<groups.length-1){const sp=drags[i]||document.createElement("span");sp.className="tbdrag";tb.appendChild(sp)}});drags.slice(groups.length-1).forEach(d=>d.remove());h.dataset.islands="1"}}
 if(L.logo||sk.logo){const m=document.querySelector("header.tb .mark");if(m&&sk.logo&&!m.dataset.skinLogo){m.dataset.skinLogo="1";m.dataset.orig=m.innerHTML;m.innerHTML=sk.logo}}}
function skinUnlayout(){const h=document.documentElement;["navAt","navStyle","navPin","islands"].forEach(k=>delete h.dataset[k]);h.classList.remove("skin-navopen");
 $$(".skin-unpinned").forEach(b=>b.classList.remove("skin-unpinned"));const mb=$("#skinmenu");if(mb!==NOWHERE)mb.remove();
 const tb=document.querySelector("header.tb");if(tb&&tb.querySelector(".skin-island")){tb.querySelectorAll(".skin-island").forEach(g=>{g.replaceWith(...g.childNodes)})}
 const m=document.querySelector("header.tb .mark[data-skin-logo]");if(m){m.innerHTML=m.dataset.orig||"";delete m.dataset.skinLogo}}

// Board: the host view's page shows several views as panes, each the view's own pop-out (#/pop/<view>).
// Called by route(); returns true when it drew the board instead of the view.
function skinRoute(V){
 document.documentElement.dataset.view=S.view;
 if(skinOn()){clearTimeout(SKIN.guardT2);SKIN.guardT2=setTimeout(skinGuard,900)}
 const b=skinOn()&&SKIN.cur.layout.board;V.classList.remove("skin-board");
 if(!b||POP||S.view!==b.host||S.sub||innerWidth<820)return false;
 const lab=v=>(NAV.find(n=>n[0]===v)||SKIN_PANE_EXTRA.find(n=>n[0]===v)||[v,cap(v)])[1];
 V.classList.add("skin-board");V.style.setProperty("--skin-cols",b.cols);V.innerHTML="";
 for(const p of b.panes){const el=document.createElement("section");el.className="skin-pane card";el.dataset.ui="board.pane";el.dataset.kind="card";
  el.style.gridColumn=p.col.join("/");el.style.gridRow=p.row.join("/");const tabs=p.views.length>1;
  el.innerHTML=`<div class="skin-ph">${tabs?`<div class="tabs" data-kind="tabs">${p.views.map((v,i)=>`<button type="button" data-ui="board.pane.tab" data-kind="tab" data-pane-view="${esc(v)}" ${i?"":'aria-selected="true" data-state="selected"'}>${esc(lab(v))}</button>`).join("")}</div>`:`<span class="skin-dot"></span><b data-ui="board.pane.title">${esc(lab(p.views[0]))}</b>`}
   <span class="grow"></span><button class="btn icon ghost sm" data-ui="board.pane.open" data-act="go" data-arg="${esc(p.views[0])}" title="Open ${esc(lab(p.views[0]))}" aria-label="Open ${esc(lab(p.views[0]))}">${svg("window",16)}</button><button class="btn icon ghost sm" data-ui="board.pane.popout" data-act="popOut" data-arg="${esc(p.views[0])}" title="Pop out" aria-label="Pop out">${svg("popout",16)}</button></div>
   <iframe data-skin-pane="1" title="${esc(lab(p.views[0]))}" src="/#/pop/${encodeURIComponent(p.views[0])}"></iframe>`;
  if(tabs)el.querySelectorAll("[data-pane-view]").forEach(t=>t.addEventListener("click",()=>{const v=t.dataset.paneView;el.querySelectorAll("[data-pane-view]").forEach(x=>{const on=x===t;on?x.setAttribute("aria-selected","true"):x.removeAttribute("aria-selected")});
   el.querySelector("iframe").src="/#/pop/"+encodeURIComponent(v);el.querySelector("iframe").title=lab(v);const o=el.querySelector("[data-ui='board.pane.open']"),po=el.querySelector("[data-ui='board.pane.popout']");o.dataset.arg=v;po.dataset.arg=v;o.title=o.ariaLabel="Open "+lab(v)}));
  V.appendChild(el)}
 return true}

// ---------- runtime guard: protected elements must stay visible, uncovered and full size ----------
function skinGuard(){
 if(!skinOn()||POP)return;
 const fails=[],chk=(el,name)=>{if(!el||el===NOWHERE||el.closest(".hide"))return;const r=el.getBoundingClientRect();
  if(r.width<20||r.height<20){fails.push(name+" was shrunk or hidden");return}
  if(r.right<0||r.bottom<0||r.left>innerWidth||r.top>innerHeight){// one scroll away inside a scrolling panel (a long nav) is still reachable
   let sc=el.parentElement;while(sc&&sc!==document.body){const cs=getComputedStyle(sc);if(/(auto|scroll)/.test(cs.overflowY+cs.overflowX)&&(sc.scrollHeight>sc.clientHeight||sc.scrollWidth>sc.clientWidth))break;sc=sc.parentElement}
   const sr=sc&&sc!==document.body?sc.getBoundingClientRect():null;
   if(sr&&sr.width>=20&&sr.height>=20&&sr.right>0&&sr.bottom>0&&sr.left<innerWidth&&sr.top<innerHeight)return;
   fails.push(name+" was moved off the screen");return}
  let o=1;for(let e=el;e&&e.nodeType===1;e=e.parentElement){const cs=getComputedStyle(e);o*=parseFloat(cs.opacity);if(cs.visibility==="hidden"||cs.display==="none"){fails.push(name+" was hidden");return}}
  if(o<0.6){fails.push(name+" was faded below 60%");return}
  const x=Math.min(Math.max(r.left+r.width/2,0),innerWidth-1),y=Math.min(Math.max(r.top+r.height/2,0),innerHeight-1),hit=document.elementFromPoint(x,y);
  if(hit&&!el.contains(hit)&&!hit.contains(el)&&!hit.closest("#dlg,#critpop,#toast,#gsres"))fails.push(name+" was covered")};
 if($("#dlg").open||$("#critpop").id&&!$("#critpop").classList.contains("hide")&&$("#critpop").childElementCount){}
 else if(innerWidth>820){chk($("#bell"),"The notifications bell");const h=document.documentElement;if(h.dataset.navAt==="menu"&&!h.classList.contains("skin-navopen"))chk($("#skinmenu"),"The menu button (it holds Sign out)");else chk(document.querySelector("#nav .me [data-act=logout]"),"Sign out");const u=$("#updbtn");if(u!==NOWHERE&&!u.classList.contains("hide"))chk(u,"The update button")}
 chk($("#skinfab"),"The skin button");
 const cp=document.getElementById("critpop");if(cp&&cp.childElementCount)cp.querySelectorAll(".critc button").forEach(b=>chk(b,"A critical alert's button"));
 if(fails.length){skinMarkFailed(fails[0]);skinOff("Skin turned off: "+fails[0]+".",true)}}
async function skinMarkFailed(why){const id=skinActiveId();if(!id)return;const rec=await skinGet(id).catch(()=>null);if(rec){rec.failed=why;await skinPut(rec).catch(()=>{})}}

// ---------- on / off ----------
async function skinApply(rec,quiet){
 const st=document.getElementById("skincss")||Object.assign(document.createElement("style"),{id:"skincss"});
 try{localStorage.setItem("at_skin_boot",rec.id)}catch(e){}
 try{
  SKIN.cur=rec.skin;SKIN.active=true;SKIN.why="";
  st.textContent=skinBuildCSS(rec.skin);document.head.appendChild(st);
  window.SKIN_ICONS=Object.keys(rec.skin.icons).length?rec.skin.icons:null;
  skinMode();skinWatch();skinTag(document);skinLayout();
  if(S.me&&!POP){shell();route()}
  clearTimeout(SKIN.guardT);SKIN.guardT=setTimeout(()=>{skinGuard();if(SKIN.active)try{localStorage.removeItem("at_skin_boot")}catch(e){}},2500);
  if(!quiet)toast(`Skin "${rec.skin.meta.name}" is on. The skin button at the bottom right always brings back the default look.`,5000)
 }catch(e){console.error(e);skinMarkFailed(e.message);skinSetActive("");skinOff(`Skin "${rec.skin&&rec.skin.meta&&rec.skin.meta.name||rec.id}" could not load (${e.message}), so the default look is back.`,true)}}
function skinOn(){return SKIN.active&&!!SKIN.cur&&document.documentElement.dataset.skin!==undefined}
function skinMode(){// a skin that leaves out a mode shows the default look in that mode
 const h=document.documentElement,was=h.dataset.skin!==undefined,m=isDark()?"dark":"light";h.dataset.mode=m;
 if(!SKIN.active||!SKIN.cur){delete h.dataset.skin;return}
 if((SKIN.cur.meta.modes||[]).includes(m))h.dataset.skin=SKIN.cur.meta.name;else delete h.dataset.skin;
 const now=h.dataset.skin!==undefined;if(was!==now&&!POP){if(!now)skinUnlayout();if(S.me){shell();route()}}}
function skinOff(msg,forSession){
 SKIN.active=false;SKIN.why=msg||"";const h=document.documentElement;delete h.dataset.skin;
 const st=document.getElementById("skincss");if(st)st.remove();window.SKIN_ICONS=null;if(SKIN.obs){SKIN.obs.disconnect();SKIN.obs=null}
 skinUnlayout();const v=$("#view");if(v!==NOWHERE)v.classList.remove("skin-board");
 try{localStorage.removeItem("at_skin_boot");if(forSession)sessionStorage.setItem("at_skin_off",msg||"1")}catch(e){}
 if(S.me&&!POP){shell();route()}
 if(msg)toast(msg,7000);renderSkinFab()}
function skinNoSkin(){return /(^|[?&])noskin=1(&|$)/.test(location.search)||/[?&]noskin=1/.test(location.hash)}
async function skinBoot(){
 renderSkinFab();
 if(window.frameElement&&window.frameElement.dataset&&window.frameElement.dataset.skinPane)document.documentElement.classList.add("skin-inpane");
 const id=skinActiveId();if(!id)return;
 if(skinNoSkin()){SKIN.why="Default look for this visit (noskin=1 in the address).";renderSkinFab();return}
 let off="";try{off=sessionStorage.getItem("at_skin_off")||""}catch(e){}
 if(off&&!POP){SKIN.why=off;renderSkinFab();return}
 let boot="";try{boot=localStorage.getItem("at_skin_boot")||""}catch(e){}
 if(boot===id&&!POP){skinSetActive("");try{localStorage.removeItem("at_skin_boot")}catch(e){}
  const rec=await skinGet(id).catch(()=>null);if(rec){rec.failed="It did not finish loading last time.";await skinPut(rec).catch(()=>{})}
  SKIN.why=`Skin "${rec&&rec.skin.meta.name||id}" was turned off because it did not finish loading last time.`;setTimeout(()=>toast(SKIN.why,8000),800);renderSkinFab();return}
 const rec=await skinGet(id).catch(()=>null);if(!rec){skinSetActive("");return}
 // re-check against this app version (skins carry the manifest they were checked against)
 if(rec.app!==((S.status&&S.status.version)||rec.app)){const r=await skinCheck(rec.files).catch(e=>({errors:[e.message]}));
  if(r.errors.length){rec.failed=r.errors.slice(0,5).join("\n");await skinPut(rec).catch(()=>{});skinSetActive("");SKIN.why=`Skin "${rec.skin.meta.name}" no longer passes its checks on this version, so the default look is back.`;toast(SKIN.why,8000);renderSkinFab();return}
  rec.skin=r.skin;rec.app=S.status.version;await skinPut(rec).catch(()=>{})}
 await skinApply(rec,true)}

// ---------- import, the skin button, the panel and the kit ----------
async function skinImport(file){
 if(!file)return;if(!/\.(atskin|zip)$/i.test(file.name))throw new Error("Choose a .atskin file.");
 const files=await skinUnzip(await file.arrayBuffer()),r=await skinCheck(files);
 if(r.errors.length){const e=new Error("The skin was not imported:\n"+r.errors.slice(0,12).join("\n")+(r.errors.length>12?`\n…and ${r.errors.length-12} more`:""));e.list=r.errors;throw e}
 const id=r.skin.meta.name.toLowerCase().replace(/[^\w]+/g,"-");
 await skinPut({id,skin:r.skin,files,app:(S.status&&S.status.version)||"",imported:Date.now()});return id}
function renderSkinFab(){
 if(POP)return;let b=document.getElementById("skinfab");
 if(!b){b=document.createElement("button");b.id="skinfab";b.type="button";b.dataset.act="skinPanel";b.title="Skins and the default look";b.setAttribute("aria-label","Skins and the default look");document.body.appendChild(b)}
 b.innerHTML=`<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3a9 9 0 1 0 0 18c1.1 0 1.6-.8 1.6-1.6 0-.5-.2-.9-.5-1.2-.3-.3-.5-.7-.5-1.2 0-.9.7-1.6 1.6-1.6H16a5 5 0 0 0 5-5c0-4-4-7.4-9-7.4z"/><circle cx="7.5" cy="11" r="1.2"/><circle cx="10" cy="7" r="1.2"/><circle cx="15" cy="7" r="1.2"/></svg>`;
 b.classList.toggle("on",SKIN.active);b.classList.toggle("warn",!SKIN.active&&!!SKIN.why)}
async function skinPanelHTML(){
 const list=await skinList().catch(()=>[]),act=SKIN.active?skinActiveId():"";
 const row=r=>{const m=r.skin.meta,on=r.id===act;return `<div class="tile" style="gap:6px"><div class="row between nowrap"><div style="min-width:0"><b>${esc(m.name)}</b> <span class="xs muted">${esc(m.version)} · ${esc(m.author)} · skin API ${esc(m.skinApi)}</span><p class="xs muted">${esc(m.description)}</p></div>
  <div class="row nowrap" style="gap:6px">${on?`<span class="pill good">In use</span>`:`<button class="btn sm pri" data-act="skinUse" data-arg="${esc(r.id)}">Use</button>`}<button class="btn sm icon ghost" data-act="skinRemove" data-arg="${esc(r.id)}" title="Remove" aria-label="Remove ${esc(m.name)}">${svg("trash",16)}</button></div></div>
  ${r.failed?`<p class="xs warn">Turned off last time: ${esc(r.failed)}</p>`:""}${(m.notes||[]).length?`<details class="xs muted"><summary>Notes from the skin's author</summary>${m.notes.map(n=>`<p>${esc(n)}</p>`).join("")}</details>`:""}</div>`};
 return `${SKIN.why&&!SKIN.active?`<div class="banner warn small">${esc(SKIN.why)}</div>`:""}
  <p class="small muted">A skin changes how Action Tunnel looks and how its parts are arranged. It cannot add, remove or change what anything does. Skins are kept in this browser or app.</p>
  <div class="col" style="gap:8px">${list.length?list.map(row).join(""):'<p class="empty small">No skins yet. Import a .atskin file, or download the skin kit and hand it to an AI to make one.</p>'}</div>
  <div class="row" style="gap:8px;flex-wrap:wrap"><button class="btn sm" data-act="skinDefault" ${SKIN.active?"":"disabled"}>${svg("refresh",16)}Use default look</button>
   <button class="btn sm" data-act="skinPick">${svg("upload",16)}Import skin…</button><button class="btn sm" data-act="skinKit">${svg("download",16)}Download skin kit</button></div>
  <p class="xs muted">If a skin ever goes wrong, add <code>?noskin=1</code> to the address. A skin that does not finish loading is switched off on the next start.</p>`}
ACT.skinPanel=async()=>{await dialog({title:"Skins",body:`<div id="skinpanel" class="col" style="gap:12px">${await skinPanelHTML()}</div>`,cancel:"Close"})};
async function skinRefreshPanels(){for(const el of $$("#skinpanel,#skincard"))el.innerHTML=await skinPanelHTML()}
ACT.skinUse=async id=>{const rec=await skinGet(id);if(!rec)return;delete rec.failed;await skinPut(rec);try{sessionStorage.removeItem("at_skin_off")}catch(e){}
 if(SKIN.active)skinOff("",false);skinSetActive(id);await skinApply(rec);renderSkinFab();skinRefreshPanels()};
ACT.skinDefault=()=>{skinSetActive("");skinOff("The default look is back. Your skins are still in the list.");skinRefreshPanels()};
ACT.skinRemove=async id=>{if(!await confirmDo("Remove this skin from this browser or app?","Remove",true))return;if(skinActiveId()===id&&SKIN.active){skinSetActive("");skinOff("")}await skinDel(id);skinRefreshPanels()};
ACT.skinPick=()=>{const i=document.createElement("input");i.type="file";i.accept=".atskin,.zip";i.addEventListener("change",async()=>{try{const id=await skinImport(i.files[0]);toast("Skin imported.");skinRefreshPanels();
  if(await confirmDo("Use the skin you just imported?","Use it"))ACT.skinUse(id)}catch(e){await dialog({title:"Skin not imported",body:`<pre class="small" style="white-space:pre-wrap;max-height:50vh;overflow:auto">${esc(e.message)}</pre>`,cancel:"Close"})}});i.click()};
ACT.skinKit=async()=>{try{
 const get=async n=>{const r=await fetch("/assets/"+n,{credentials:"same-origin"});if(!r.ok)throw new Error("Could not load "+n);return n.endsWith(".json")?r.json():r.text()};
 const [spec,readme,ex,check]=await Promise.all([get("skinkit-spec.md"),get("skinkit-readme.md"),get("skinkit-examples.json"),get("skinkit-check.py")]);
 const files={"README-AI.md":readme,"SPEC.md":spec,"skin-manifest.json":JSON.stringify(skinManifest(),null,1),"atskin-check.py":check};
 for(const [name,fs] of Object.entries(ex))for(const [p,c] of Object.entries(fs))files[`examples/${name}/${p}`]=typeof c==="string"?c:JSON.stringify(c,null,2);
 const a=document.createElement("a");a.href=URL.createObjectURL(skinZip(files));a.download=`ActionTunnel-skin-kit-${(S.status&&S.status.version)||"dev"}.zip`;document.body.appendChild(a);a.click();setTimeout(()=>{URL.revokeObjectURL(a.href);a.remove()},2000)
}catch(e){toast(e.message,6000)}};
function skinCardHTML(){return `<section class="card"><div class="row between"><h3>Skin</h3>${SKIN.active?`<span class="pill good">${esc(SKIN.cur.meta.name)}</span>`:'<span class="pill">Default look</span>'}</div><div id="skincard" class="col" style="gap:12px"><p class="small muted">Loading…</p></div></section>`}
async function skinCardFill(){const el=document.getElementById("skincard");if(el)el.innerHTML=await skinPanelHTML()}
