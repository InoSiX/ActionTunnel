// The Download button and the transfer panel of "Browse and download" (webbrowse.go). It runs
// in a script world of its own, in a closed shadow root: the page cannot press its buttons.
(function(){
if(window!==window.top||window.atShow)return;
var host,root,btn,box,list,head,msg,state={dst:"",jobs:[]},hidden=false,seen=0,msgT=0;
var CSS=":host{all:initial}*{box-sizing:border-box;font-family:system-ui,Segoe UI,sans-serif}button{cursor:pointer;border:0;font:600 13px system-ui,Segoe UI,sans-serif}"+
".btn{position:fixed;right:18px;bottom:18px;background:#2f6fed;color:#fff;border-radius:22px;padding:11px 18px;box-shadow:0 6px 22px rgba(0,0,0,.4)}.btn:disabled{background:#5b6270}"+
".box{position:fixed;right:18px;bottom:72px;width:min(380px,calc(100vw - 36px));max-height:60vh;display:flex;flex-direction:column;background:#171b24;color:#e8eaf0;border:1px solid #303747;border-radius:12px;box-shadow:0 10px 34px rgba(0,0,0,.5);font-size:12px}"+
".h{display:flex;gap:8px;align-items:center;padding:9px 12px;border-bottom:1px solid #303747}.h b{flex:1;font-size:13px}.x{background:none;color:#9aa4b8;padding:2px 6px}.l{overflow:auto;padding:4px 12px 8px}"+
".j{padding:7px 0;border-bottom:1px solid #252b38}.j:last-child{border:0}.t{display:flex;gap:8px;align-items:center}.u{flex:1;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}"+
".p{height:5px;background:#2a3040;border-radius:3px;overflow:hidden;margin:5px 0}.p i{display:block;height:100%;background:#2f6fed}.s{color:#9aa4b8}.bad{color:#ff8a80}.ok{color:#7ddc8a}"+
".m{position:fixed;right:18px;bottom:72px;max-width:360px;background:#3a1d1d;color:#fff;border-radius:9px;padding:9px 13px;font-size:13px}";
function el(tag,cls,text){var e=document.createElement(tag);if(cls)e.className=cls;if(text!=null)e.textContent=text;return e}
function size(n){var u=["B","KB","MB","GB","TB"],i=0;while(n>=1024&&i<4){n/=1024;i++}return(i?n.toFixed(1):n)+" "+u[i]}
function send(o){try{window.atBrowse(JSON.stringify(o))}catch(e){}}
function click(b,f){b.addEventListener("click",function(e){if(e.isTrusted){e.preventDefault();e.stopPropagation();f()}})}
function build(){
 if(host&&host.isConnected)return true;
 if(!document.documentElement||!document.body)return false;
 host=el("div");host.id="at-browse-ui";host.style.cssText="position:fixed;z-index:2147483647;left:0;top:0;width:0;height:0";
 root=host.attachShadow({mode:"closed"});root.appendChild(el("style",null,CSS));
 btn=el("button","btn","⬇ Download this page");click(btn,function(){btn.disabled=true;btn.textContent="Adding…";send({a:"download"});setTimeout(function(){btn.disabled=false;btn.textContent="⬇ Download this page"},1500)});
 box=el("div","box");head=el("div","h");head.appendChild(el("b",null,"Downloads"));
 var x=el("button","x","Hide");click(x,function(){hidden=true;draw()});head.appendChild(x);
 var where=el("div","s");where.style.cssText="padding:6px 12px 0";list=el("div","l");box.appendChild(head);box.appendChild(where);box.appendChild(list);box._where=where;
 msg=el("div","m");msg.hidden=true;
 root.appendChild(box);root.appendChild(btn);root.appendChild(msg);
 document.documentElement.appendChild(host);return true
}
function words(j){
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
  var w=words(j);d.appendChild(el("div",w[1],w[0]));list.appendChild(d)});
 if(hidden&&busy&&!btn.disabled)btn.textContent="⬇ Download this page · "+busy+" running";
}
window.atShow=function(s){var same=JSON.stringify(s)===JSON.stringify(state)&&host&&host.isConnected;state=s;if(!same)draw()};
window.atSay=function(t){if(!build())return;msg.textContent=t;msg.hidden=false;clearTimeout(msgT);msgT=setTimeout(function(){msg.hidden=true},7000)};
if(document.readyState==="loading")document.addEventListener("DOMContentLoaded",draw);else draw();
})();
