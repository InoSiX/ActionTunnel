// The Download button and the transfer panel of "Browse and download" (webbrowse.go). It runs
// in a script world of its own, in a closed shadow root: the page cannot press its buttons.
(function(){
if(window!==window.top||window.atShow)return;
var host,root,btn,sel,cm,allComments=false,marks,picking=false,picks={},count=0,tick=0,box,list,head,msg,state={dst:"",jobs:[]},hidden=false,seen=0,msgT=0,heard=Date.now();
var CSS=":host{all:initial}*{box-sizing:border-box;font-family:system-ui,Segoe UI,sans-serif}button{cursor:pointer;border:0;font:600 13px system-ui,Segoe UI,sans-serif}"+
".btn{position:fixed;right:18px;bottom:18px;background:#2f6fed;color:#fff;border-radius:22px;padding:11px 18px;box-shadow:0 6px 22px rgba(0,0,0,.4)}.btn:disabled{background:#5b6270}"+
".sel{position:fixed;right:18px;bottom:68px;background:#2a3040;color:#fff;border-radius:18px;padding:8px 14px;box-shadow:0 6px 22px rgba(0,0,0,.4)}.sel.on{background:#15803d}.mk{position:fixed;pointer-events:none;border:3px solid #22c55e;background:rgba(34,197,94,.24);border-radius:6px}.mk i{position:absolute;right:3px;top:3px;width:22px;height:22px;border-radius:50%;background:#16a34a;color:#fff;font:700 15px/22px system-ui,sans-serif;text-align:center;font-style:normal}.box{position:fixed;right:18px;bottom:160px;width:min(380px,calc(100vw - 36px));max-height:60vh;display:flex;flex-direction:column;background:#171b24;color:#e8eaf0;border:1px solid #303747;border-radius:12px;box-shadow:0 10px 34px rgba(0,0,0,.5);font-size:12px}"+
".h{display:flex;gap:8px;align-items:center;padding:9px 12px;border-bottom:1px solid #303747}.h b{flex:1;font-size:13px}.x{background:none;color:#9aa4b8;padding:2px 6px}.l{overflow:auto;padding:4px 12px 8px}"+
".j{padding:7px 0;border-bottom:1px solid #252b38}.j:last-child{border:0}.t{display:flex;gap:8px;align-items:center}.u{flex:1;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}"+
".p{height:5px;background:#2a3040;border-radius:3px;overflow:hidden;margin:5px 0}.p i{display:block;height:100%;background:#2f6fed}.s{color:#9aa4b8}.bad{color:#ff8a80}.ok{color:#7ddc8a}"+
".m{position:fixed;right:18px;bottom:160px;max-width:360px;background:#3a1d1d;color:#fff;border-radius:9px;padding:9px 13px;font-size:13px}";
function el(tag,cls,text){var e=document.createElement(tag);if(cls)e.className=cls;if(text!=null)e.textContent=text;return e}
function size(n){var u=["B","KB","MB","GB","TB"],i=0;while(n>=1024&&i<4){n/=1024;i++}return(i?n.toFixed(1):n)+" "+u[i]}
function send(o){try{window.atBrowse(JSON.stringify(o))}catch(e){}}
function click(b,f){b.addEventListener("click",function(e){if(e.isTrusted){e.preventDefault();e.stopPropagation();f()}})}
// Choosing linked pages: the page's own clicks are held back, and a click on a link marks it
function label(){if(!btn||btn.disabled)return;var busy=(state.jobs||[]).filter(function(j){return!j.finished}).length;
 btn.textContent=count?"⬇ Download this page + "+count+" linked":"⬇ Download this page"+(hidden&&busy?" · "+busy+" running":"");
 sel.textContent=picking?"✕ Stop choosing"+(count?" (clears "+count+")":""):"☑ Choose linked pages";sel.className="sel"+(picking?" on":"")}
function pickURL(a){try{var u=new URL(a.href,location.href);if(u.protocol!=="http:"&&u.protocol!=="https:")return"";u.hash="";return u.href}catch(e){return""}}
function mark(){
 if(!marks)return;marks.textContent="";if(!picking||!count)return;
 var found={};[].forEach.call(document.querySelectorAll("a[href]"),function(a){var u=pickURL(a);if(picks[u])(found[u]=found[u]||[]).push(a)});
 Object.keys(found).forEach(function(u){
  var all=found[u],pics=all.filter(function(a){return a.querySelector("img,video,picture,canvas,svg")});
  (pics.length?pics:all).forEach(function(a){
   var r=(a.querySelector("img,video,picture,canvas")||a).getBoundingClientRect();
   if(r.width<2||r.height<2)r=a.getBoundingClientRect();
   if(r.width<2||r.bottom<0||r.top>innerHeight)return;
   var d=el("div","mk");d.style.cssText="left:"+r.left+"px;top:"+r.top+"px;width:"+r.width+"px;height:"+r.height+"px";d.appendChild(el("i",null,"✓"));marks.appendChild(d)})})
}
function choose(on){picking=on;picks={};count=0;clearInterval(tick);if(on)tick=setInterval(mark,400);mark();label()}
["click","auxclick","dblclick","mousedown","mouseup","pointerdown","pointerup","touchend","contextmenu"].forEach(function(n){
 window.addEventListener(n,function(e){
  if(!picking)return;var path=e.composedPath();if(path.indexOf(host)>=0)return;
  e.stopImmediatePropagation();if(n==="touchend")return;e.preventDefault();
  if(n!=="click"||!e.isTrusted)return;
  var a=null;for(var i=0;i<path.length&&!a;i++)if(path[i].tagName&&path[i].tagName.toLowerCase()==="a"&&path[i].href)a=path[i];
  var u=a&&pickURL(a);if(!u)return;
  if(picks[u]){delete picks[u];count--}else if(count<100){picks[u]=1;count++}
  mark();label()},true)});
addEventListener("scroll",function(){if(picking)mark()},true);addEventListener("resize",function(){if(picking)mark()});
function build(){
 if(host&&host.isConnected)return true;
 if(!document.documentElement||!document.body)return false;
 var old;while((old=document.getElementById("at-browse-ui")))old.remove();
 host=el("div");host.id="at-browse-ui";host.style.cssText="position:fixed;z-index:2147483647;left:0;top:0;width:0;height:0";
 root=host.attachShadow({mode:"closed"});root.appendChild(el("style",null,CSS));
 btn=el("button","btn","⬇ Download this page");click(btn,function(){if(Date.now()-heard>8000){atSay("This window lost its connection to Action Tunnel. In Action Tunnel, press Browse and download to reconnect it.");return}var links=Object.keys(picks);choose(false);btn.disabled=true;btn.textContent="Adding…";send({a:"download",links:links,comments:allComments});setTimeout(function(){btn.disabled=false;label()},1500)});
 cm=el("button","sel","☐ All comments");cm.style.bottom="114px";cm.title="For videos saved with yt-dlp. Off: only the comments already loaded on the page. On: fetch every comment, which can be slow.";click(cm,function(){allComments=!allComments;cm.textContent=(allComments?"☑":"☐")+" All comments";cm.className="sel"+(allComments?" on":"")});
 sel=el("button","sel","☑ Choose linked pages");sel.title="Click links to save those pages too; they open from this page's saved copy";click(sel,function(){choose(!picking)});marks=el("div");
 box=el("div","box");head=el("div","h");head.appendChild(el("b",null,"Downloads"));
 var x=el("button","x","Hide");click(x,function(){hidden=true;draw()});head.appendChild(x);
 var where=el("div","s");where.style.cssText="padding:6px 12px 0";list=el("div","l");box.appendChild(head);box.appendChild(where);box.appendChild(list);box._where=where;
 msg=el("div","m");msg.hidden=true;
 root.appendChild(marks);root.appendChild(box);root.appendChild(cm);root.appendChild(sel);root.appendChild(btn);root.appendChild(msg);
 document.documentElement.appendChild(host);return true
}
function words(j){
 if(j.need)return["This video is not a plain MP4. Saving it needs yt-dlp on this computer.","s"];
 if(j.status==="done"&&j.note)return["Page saved. "+j.note,"s bad"];
 if(j.status==="done")return["Saved · "+j.filesDone+" files · "+size(j.done)+(j.skipped?" · "+j.skipped+" skipped":""),"s ok"];
 if(j.status==="failed")return["Failed: "+j.error,"s bad"];
 if(j.status==="canceled")return["Canceled","s"];
 if(j.status==="queued")return["Waiting for another download","s"];
 var t=j.phase||(j.filesDone+" of "+j.files+" files · "+size(j.done)+(j.total>j.done?" of "+(j.est?"about ":"")+size(j.total):""));
 return[t+(j.speed>0?" · "+size(Math.round(j.speed))+"/s":""),"s"]
}
function draw(){
 if(!build())return;
 var jobs=state.jobs||[],busy=jobs.filter(function(j){return!j.finished}).length;
 if(jobs.length>seen)hidden=false;seen=jobs.length;
 box.style.display=jobs.length&&!hidden?"flex":"none";
 box._where.textContent="Saving to "+state.dst;btn.title="Saves this page as you see it to "+state.dst;
 list.textContent="";
 jobs.forEach(function(j){
  var d=el("div","j"),t=el("div","t"),u=el("span","u",j.url.replace(/^https?:\/\//,""));u.title=j.url;t.appendChild(u);
  if(!j.finished){var c=el("button","x","Cancel");click(c,function(){send({a:"cancel",id:j.id})});t.appendChild(c)}
  d.appendChild(t);
  if(!j.finished){var p=el("div","p"),i=el("i");i.style.width=(j.total>0?Math.min(100,100*j.done/j.total):3)+"%";p.appendChild(i);d.appendChild(p)}
  var w=words(j);d.appendChild(el("div",w[1],w[0]));
  if(j.need){var a=el("div","t"),ib=el("button","sel","Install yt-dlp"),sk=el("button","x","Skip the video");ib.style.position=sk.style.position="static";click(ib,function(){ib.disabled=true;ib.textContent="Installing…";send({a:"install",id:j.id})});click(sk,function(){send({a:"skip",id:j.id})});a.appendChild(ib);a.appendChild(sk);d.appendChild(a)}
  if(j.needSignIn&&j.finished){var sb=el("button","sel","Use my sign-in and try again (recommended)");sb.style.position="static";sb.title="Only this site's cookies are used. A site may act against an account used for downloading.";click(sb,function(){sb.disabled=true;send({a:"signin",id:j.id})});d.appendChild(sb)}
  list.appendChild(d)});
 label();
}
window.atShow=function(s){heard=Date.now();var same=JSON.stringify(s)===JSON.stringify(state)&&host&&host.isConnected;state=s;if(!same)draw()};
window.atSay=function(t){if(!build())return;msg.textContent=t;msg.hidden=false;clearTimeout(msgT);msgT=setTimeout(function(){msg.hidden=true},7000)};
if(document.readyState==="loading")document.addEventListener("DOMContentLoaded",draw);else draw();
})();
