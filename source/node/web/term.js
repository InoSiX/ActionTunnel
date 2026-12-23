"use strict";
// ---------- terminal (0.7.4, open question 26) ----------
// A small VT100/xterm screen of our own (no third-party code): enough for shells, top, htop,
// nano, vim, less and PowerShell's line editor. The device runs the shell on a pseudo-terminal;
// what it prints is fed to write(), keys typed go out through onData, and a size change through
// onResize. Cells are [char, attribute key]; lines that scroll off the top are kept (1000) as HTML.
const VT_PAL=["#1e1e1e","#cd3131","#0dbc79","#e5e510","#2472c8","#bc3fbc","#11a8cd","#e5e5e5","#666666","#f14c4c","#23d18b","#f5f543","#3b8eea","#d670d6","#29b8db","#ffffff"];
function vtColor(c){if(c===null||c===undefined)return null;if(typeof c==="string")return c;if(c<16)return VT_PAL[c];
 if(c<232){c-=16;const v=x=>x?55+x*40:0;return `rgb(${v(Math.floor(c/36))},${v(Math.floor(c/6)%6)},${v(c%6)})`}const g=8+(c-232)*10;return `rgb(${g},${g},${g})`}
class VT{
 constructor(cols,rows){this.cols=cols;this.rows=rows;this.sb=[];this.onData=()=>{};this.onResize=()=>{};this.styles={};this.dirty=false;
  this.el=document.createElement("div");this.el.className="term";this.el.tabIndex=0;this.el.setAttribute("role","textbox");this.el.setAttribute("aria-label","Terminal");
  this.scr=document.createElement("pre");this.el.appendChild(this.scr);this.reset();this.keys();}
 reset(){this.fg=null;this.bg=null;this.bold=false;this.ul=false;this.inv=false;this.ak="";this.main=this.blank(this.rows);this.altb=null;this.buf=this.main;
  this.x=0;this.y=0;this.top=0;this.bot=this.rows-1;this.saved=null;this.curOn=true;this.appCur=false;this.paste=false;this.st=0;this.seq="";this.wp=false;this.draw()}
 line(){const l=new Array(this.cols);for(let i=0;i<this.cols;i++)l[i]=[" ",this.bgKey()];return l}
 bgKey(){return this.bg===null?"":`;${typeof this.bg==="string"?this.bg:this.bg};0;0;0`}
 blank(n){return Array.from({length:n},()=>{const l=new Array(this.cols);for(let i=0;i<this.cols;i++)l[i]=[" ",""];return l})}
 sgrKey(){this.ak=(this.fg===null&&this.bg===null&&!this.bold&&!this.ul&&!this.inv)?"":`${this.fg===null?"":this.fg};${this.bg===null?"":this.bg};${+this.bold};${+this.ul};${+this.inv}`}
 // ----- output -----
 write(s){for(let i=0;i<s.length;i++){const ch=s[i],c=s.charCodeAt(i);
   switch(this.st){
    case 0:if(c===27){this.st=1}else if(c<32||c===127){this.ctl(c)}else this.put(ch);break;
    case 1:this.st=0;if(ch==="["){this.st=2;this.seq=""}else if(ch==="]"){this.st=3;this.seq=""}else if("()*+".includes(ch)){this.st=4}
     else if(ch==="7")this.saved=[this.x,this.y,this.fg,this.bg,this.bold,this.ul,this.inv];else if(ch==="8")this.restore();
     else if(ch==="M"){this.wp=false;if(this.y===this.top)this.scrollDown(1);else if(this.y>0)this.y--}else if(ch==="D")this.lf();else if(ch==="E"){this.x=0;this.lf()}else if(ch==="c")this.reset();break;
    case 2:if(c>=0x40&&c<=0x7e){this.csi(this.seq,ch);this.st=0}else if(this.seq.length<64)this.seq+=ch;else this.st=0;break;
    case 3:if(c===7||(c===27)){this.st=c===27?5:0}else if(this.seq.length<512)this.seq+=ch;break; // OSC (title): ignored
    case 4:this.st=0;break;
    case 5:this.st=0;break;}}
  this.sched()}
 ctl(c){if(c===13){this.x=0;this.wp=false}else if(c===10||c===11||c===12)this.lf();else if(c===8){if(this.x>0)this.x--;this.wp=false}
  else if(c===9){this.x=Math.min(this.cols-1,(Math.floor(this.x/8)+1)*8)}}
 put(ch){if(this.wp){this.x=0;this.lf();this.wp=false}const l=this.buf[this.y];l[this.x]=[ch,this.ak];if(this.x===this.cols-1)this.wp=true;else this.x++}
 lf(){this.wp=false;if(this.y===this.bot)this.scrollUp(1);else if(this.y<this.rows-1)this.y++}
 scrollUp(n){for(let k=0;k<n;k++){const gone=this.buf.splice(this.top,1)[0];this.buf.splice(this.bot,0,this.line());
   if(this.buf===this.main&&this.top===0){this.sb.push(this.html(gone,-1));if(this.sb.length>1000)this.sb.splice(0,this.sb.length-1000)}}}
 scrollDown(n){for(let k=0;k<n;k++){this.buf.splice(this.bot,1);this.buf.splice(this.top,0,this.line())}}
 restore(){const s=this.saved;if(!s)return;[this.x,this.y,this.fg,this.bg,this.bold,this.ul,this.inv]=s;this.sgrKey();this.wp=false}
 erase(l,a,b){for(let i=a;i<b&&i<this.cols;i++)l[i]=[" ",this.bgKey()]}
 csi(seq,f){const priv=seq[0]==="?"||seq[0]===">"||seq[0]==="="?seq[0]:"",p=(priv?seq.slice(1):seq).split(";").map(x=>parseInt(x,10)||0),n=Math.max(1,p[0]||0);
  const cl=(v,a,b)=>Math.max(a,Math.min(b,v));this.wp=false;
  switch(f){
   case"A":this.y=cl(this.y-n,this.y>=this.top?this.top:0,this.rows-1);break;case"B":case"e":this.y=cl(this.y+n,0,this.y<=this.bot?this.bot:this.rows-1);break;
   case"C":case"a":this.x=cl(this.x+n,0,this.cols-1);break;case"D":this.x=cl(this.x-n,0,this.cols-1);break;
   case"E":this.x=0;this.y=cl(this.y+n,0,this.rows-1);break;case"F":this.x=0;this.y=cl(this.y-n,0,this.rows-1);break;
   case"G":case"`":this.x=cl(n-1,0,this.cols-1);break;case"d":this.y=cl(n-1,0,this.rows-1);break;
   case"H":case"f":this.y=cl((p[0]||1)-1,0,this.rows-1);this.x=cl((p[1]||1)-1,0,this.cols-1);break;
   case"J":{const m=p[0]||0;if(m===0){this.erase(this.buf[this.y],this.x,this.cols);for(let r=this.y+1;r<this.rows;r++)this.buf[r]=this.line()}
     else if(m===1){this.erase(this.buf[this.y],0,this.x+1);for(let r=0;r<this.y;r++)this.buf[r]=this.line()}else{for(let r=0;r<this.rows;r++)this.buf[r]=this.line();if(m===3)this.sb=[]}break}
   case"K":{const m=p[0]||0,l=this.buf[this.y];if(m===0)this.erase(l,this.x,this.cols);else if(m===1)this.erase(l,0,this.x+1);else this.erase(l,0,this.cols);break}
   case"L":if(this.y>=this.top&&this.y<=this.bot)for(let k=0;k<n;k++){this.buf.splice(this.bot,1);this.buf.splice(this.y,0,this.line())}break;
   case"M":if(this.y>=this.top&&this.y<=this.bot)for(let k=0;k<n;k++){this.buf.splice(this.y,1);this.buf.splice(this.bot,0,this.line())}break;
   case"P":{const l=this.buf[this.y];l.splice(this.x,Math.min(n,this.cols-this.x));while(l.length<this.cols)l.push([" ",this.bgKey()]);break}
   case"@":{const l=this.buf[this.y];for(let k=0;k<Math.min(n,this.cols-this.x);k++)l.splice(this.x,0,[" ",this.bgKey()]);l.length=this.cols;break}
   case"X":this.erase(this.buf[this.y],this.x,this.x+n);break;
   case"S":this.scrollUp(n);break;case"T":if(!priv)this.scrollDown(n);break;
   case"m":if(!priv)this.sgr(p);break;
   case"r":if(!priv){this.top=cl((p[0]||1)-1,0,this.rows-1);this.bot=cl((p[1]||this.rows)-1,this.top,this.rows-1);this.x=0;this.y=0}break;
   case"s":if(!priv)this.saved=[this.x,this.y,this.fg,this.bg,this.bold,this.ul,this.inv];break;case"u":this.restore();break;
   case"h":case"l":if(priv==="?"){const on=f==="h";p.forEach(m=>{if(m===1)this.appCur=on;else if(m===25)this.curOn=on;else if(m===2004)this.paste=on;
     else if(m===1049||m===1047||m===47){if(on&&!this.altb){if(m===1049)this.saved=[this.x,this.y,this.fg,this.bg,this.bold,this.ul,this.inv];this.altb=this.blank(this.rows);this.buf=this.altb}
      else if(!on&&this.altb){this.altb=null;this.buf=this.main;if(m===1049)this.restore()}}})}break;
   case"n":if(p[0]===6)this.onData(`\x1b[${this.y+1};${this.x+1}R`);else if(p[0]===5)this.onData("\x1b[0n");break;
   case"c":if(priv!==">")this.onData("\x1b[?1;2c");break;}}
 sgr(p){if(!p.length)p=[0];for(let i=0;i<p.length;i++){const v=p[i];
   if(v===0){this.fg=null;this.bg=null;this.bold=false;this.ul=false;this.inv=false}else if(v===1)this.bold=true;else if(v===4)this.ul=true;else if(v===7)this.inv=true;
   else if(v===22)this.bold=false;else if(v===24)this.ul=false;else if(v===27)this.inv=false;
   else if(v>=30&&v<=37)this.fg=v-30;else if(v>=90&&v<=97)this.fg=v-82;else if(v===39)this.fg=null;
   else if(v>=40&&v<=47)this.bg=v-40;else if(v>=100&&v<=107)this.bg=v-92;else if(v===49)this.bg=null;
   else if(v===38||v===48){let c=null;if(p[i+1]===5){c=p[i+2]||0;i+=2}else if(p[i+1]===2){c="#"+[p[i+2],p[i+3],p[i+4]].map(x=>((x||0)&255).toString(16).padStart(2,"0")).join("");i+=4}
    if(v===38)this.fg=c;else this.bg=c}}
  this.sgrKey()}
 // ----- drawing -----
 style(k){if(k==="")return"";if(this.styles[k]!==undefined)return this.styles[k];const[f,b,bo,u,iv]=k.split(";");
  let fg=f===""?null:vtColor(isNaN(+f)?f:+f),bg=b===""?null:vtColor(isNaN(+b)?b:+b);if(iv==="1"){const t=fg;fg=bg||"var(--bg)";bg=t||"var(--text)"}
  if(bo==="1"&&f!==""&&!isNaN(+f)&&+f<8)fg=VT_PAL[+f+8];
  return this.styles[k]=[fg?"color:"+fg:"",bg?"background:"+bg:"",bo==="1"?"font-weight:700":"",u==="1"?"text-decoration:underline":""].filter(Boolean).join(";")}
 html(l,cx){let out="",run="",rk=null;const flush=()=>{if(run){const st=this.style(rk);out+=st?`<span style="${st}">${run}</span>`:run}run=""};
  for(let i=0;i<l.length;i++){const[c,k]=l[i];const t=c==="<"?"&lt;":c==="&"?"&amp;":c===">"?"&gt;":c;
   if(i===cx){flush();out+=`<span class="tcur">${t}</span>`;rk=null;continue}if(k!==rk){flush();rk=k}run+=t}flush();return out.replace(/\s+$/,"")||""}
 sched(){if(this.dirty)return;this.dirty=true;requestAnimationFrame(()=>{this.dirty=false;this.draw()})}
 draw(){const atEnd=this.el.scrollHeight-this.el.scrollTop-this.el.clientHeight<30;const sc=this.buf===this.main?this.sb.join("\n")+(this.sb.length?"\n":""):"";
  this.scr.innerHTML=sc+this.buf.map((l,r)=>this.html(l,r===this.y&&this.curOn&&document.activeElement===this.el?this.x:-1)).join("\n");if(atEnd)this.el.scrollTop=this.el.scrollHeight}
 // ----- size -----
 fit(){const m=document.createElement("span");m.textContent="WWWWWWWWWW";this.scr.appendChild(m);const cw=m.getBoundingClientRect().width/10;m.remove();const chh=parseFloat(getComputedStyle(this.scr).lineHeight)||17;
  const r=this.el.getBoundingClientRect(),cols=Math.max(20,Math.floor((r.width-16)/(cw||8))),rows=Math.max(5,Math.floor((r.height-12)/(chh||17)));if(cols!==this.cols||rows!==this.rows)this.resize(cols,rows)}
 resize(cols,rows){const adj=b=>{if(!b)return b;b.forEach(l=>{while(l.length<cols)l.push([" ",""]);l.length=cols});
   while(b.length>rows){const g=b.shift();if(b===this.main)this.sb.push(this.html(g,-1));if(this.y>0)this.y--}while(b.length<rows)b.push(new Array(cols).fill(0).map(()=>[" ",""]));return b};
  this.cols=cols;this.rows=rows;adj(this.main);adj(this.altb);this.top=0;this.bot=rows-1;this.x=Math.min(this.x,cols-1);this.y=Math.min(this.y,rows-1);this.onResize(cols,rows);this.sched()}
 // ----- keys -----
 keys(){const E="\x1b",F={F1:E+"OP",F2:E+"OQ",F3:E+"OR",F4:E+"OS",F5:E+"[15~",F6:E+"[17~",F7:E+"[18~",F8:E+"[19~",F9:E+"[20~",F10:E+"[21~",F11:E+"[23~",F12:E+"[24~"};
  this.el.addEventListener("focus",()=>this.sched());this.el.addEventListener("blur",()=>this.sched());
  this.el.addEventListener("keydown",e=>{const k=e.key;let s=null;
   if(e.ctrlKey&&!e.altKey&&k==="c"&&String(getSelection()).length)return; // copy what is selected
   // 1.0.6: Ctrl+V, Ctrl+Shift+V and Shift+Insert are left to the browser, which then pastes (the paste event below)
   if(((e.ctrlKey||e.metaKey)&&!e.altKey&&k.toLowerCase()==="v")||(e.shiftKey&&k==="Insert"))return;
   if(e.ctrlKey&&e.shiftKey&&k==="C")return; // copy as in other terminals
   const ar={ArrowUp:"A",ArrowDown:"B",ArrowRight:"C",ArrowLeft:"D"}[k];
   if(ar)s=E+(this.appCur?"O":"[")+ar;else if(k==="Enter")s="\r";else if(k==="Backspace")s=e.ctrlKey?"\x08":"\x7f";else if(k==="Tab")s=e.shiftKey?E+"[Z":"\t";else if(k==="Escape")s=E;
   else if(k==="Home")s=E+"[H";else if(k==="End")s=E+"[F";else if(k==="PageUp")s=E+"[5~";else if(k==="PageDown")s=E+"[6~";else if(k==="Delete")s=E+"[3~";else if(k==="Insert")s=E+"[2~";
   else if(F[k])s=F[k];else if(e.ctrlKey&&k.length===1){const c=k.toUpperCase().charCodeAt(0);if(c>=64&&c<=95)s=String.fromCharCode(c-64);else if(k===" ")s="\x00"}
   else if(k.length===1&&!e.metaKey)s=(e.altKey?E:"")+k;
   if(s!==null){e.preventDefault();this.el.scrollTop=this.el.scrollHeight;this.onData(s)}});
  this.el.addEventListener("paste",e=>{e.preventDefault();this.pasteText(e.clipboardData.getData("text"))});
  // 1.0.6: right click as in the Windows console: copies the selected text, otherwise pastes. A long press on a touch screen is left alone
  this.el.addEventListener("contextmenu",e=>{if(e.pointerType==="touch")return;e.preventDefault();this.el.focus();const sel=String(getSelection());
   if(sel){clipWrite(sel).then(()=>{getSelection().removeAllRanges()}).catch(()=>toast("Could not copy: press Ctrl+C",4000));return}
   Promise.resolve().then(clipRead).then(t=>this.pasteText(t)).catch(()=>toast("Could not read the clipboard: press Ctrl+V",4000))})}
 pasteText(t){t=(t||"").replace(/\r?\n/g,"\r");if(!t)return;this.el.scrollTop=this.el.scrollHeight;this.onData(this.paste?"\x1b[200~"+t+"\x1b[201~":t)}
}
