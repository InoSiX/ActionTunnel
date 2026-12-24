"use strict";
// ---------- Messages in a phone backup, a page at a time ----------
// Conversations come 50 to a page and a conversation's messages 100 to a page, newest
// first; leaving a conversation goes back to the page (and row) it was opened from.
// The rest of the viewer is views-phonebk.js.

const PBS={list:50,msg:100};
// pbSmsReset: back to the first page (another backup, kind, copy or search).
function pbSmsReset(){PB.page=0;PB.tpage=0;PB.back=null}
// The part of the list or conversation to ask for. A conversation's page 0 holds its newest
// messages; the server numbers them oldest first, so the offset counts back from the total.
function pbSmsRange(){
 if(!PB.thread)return `&n=${PBS.list}&off=${PB.page*PBS.list}`+(PB.q?"&q="+encodeURIComponent(PB.q):"");
 const total=PB.thread.total??PB.thread.count??0,end=Math.max(0,total-PB.tpage*PBS.msg),off=Math.max(0,end-PBS.msg);
 return `&thread=${encodeURIComponent(PB.thread.address)}&off=${off}&n=${end-off||PBS.msg}`}
// pbSmsStale: the answer shows the page asked for is not there (another copy was picked): ask again.
function pbSmsStale(r){
 if(PB.thread){if((PB.thread.total??PB.thread.count??0)===r.total)return false;PB.thread.total=r.total;PB.tpage=0;return true}
 if(PB.page&&!(r.items||[]).length){PB.page=0;return true}return false}

// pbPager: the two page buttons under or over a list; kind "l" the list, "t" a conversation.
function pbPager(kind,[left,right],hasLeft,hasRight,label,[lw,rw]){if(!hasLeft&&!hasRight)return"";
 const b=(p,on,w)=>`<button class="btn sm ghost" data-act="pbPage" data-arg="${kind}${p}" ${on?"":"disabled"}>${w}</button>`;
 return `<div class="row between pbpager">${b(left,hasLeft,lw)}<span class="small muted">${label}</span>${b(right,hasRight,rw)}</div>`}

function pbSmsHtml(r){const it=r.items||[];
 if(!it.length)return `<p class="empty">${(r.snapshots||[]).length?"Nothing here.":"Not in this backup. On the phone, turn it on under Phone backup › What to back up."}</p>`;
 if(!PB.thread){PB.threads=it;const off=PB.page*PBS.list,
  pg=pbPager("l",[PB.page-1,PB.page+1],PB.page>0,off+it.length<r.total,`${off+1}–${off+it.length} of ${r.total} conversations`,["‹ Previous","Next ›"]);
  return `<div class="pblist">${it.map((c,i)=>`<div class="click" data-act="pbThread" data-arg="${i}" data-addr="${esc(c.address)}"><span style="color:#7e57c2">${svg("pbmsg",20)}</span><div class="grow" style="min-width:0"><b>${esc(c.name||c.address)}</b>
  <div class="small muted" style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis">${c.out?"You: ":""}${esc(c.last)}</div></div><span class="small muted" style="text-align:right">${esc(ago(c.date))}<br>${c.count}</span></div>`).join("")}</div>${pg}`}
 const end=Math.max(0,r.total-PB.tpage*PBS.msg),start=end-it.length;
 const older=start>0,newer=PB.tpage>0;
 const pg=pbPager("t",[PB.tpage+1,PB.tpage-1],older,newer,`Messages ${start+1}–${end} of ${r.total}`,["‹ Older","Newer ›"]);
 return pg+`<div class="col" style="gap:0">${it.map(x=>`<div class="pbbub ${x.out?"out":""}">${esc(x.body||"")}${(x.media||[]).map(t=>`<div class="xs muted">[${esc(t)}]</div>`).join("")}<div class="xs muted">${esc(new Date(x.date*1000).toLocaleString())}</div></div>`).join("")}</div>`+pg}

// pbSmsPlace: where to be after a page is drawn.
function pbSmsPlace(){const l=$("#pbl");if(l===NOWHERE)return;
 if(PB.thread){if(PB.end!=null){const e=PB.end?l.lastElementChild:l;if(e)e.scrollIntoView({block:PB.end?"end":"nearest"});PB.end=null}return}
 if(PB.back){const row=[...l.querySelectorAll("[data-addr]")].find(e=>e.dataset.addr===PB.back);if(row)row.scrollIntoView({block:"center"});PB.back=null}
 else if(PB.end===false){l.scrollIntoView({block:"nearest"});PB.end=null}}

ACT.pbPage=a=>{if(!a)return;const n=Math.max(0,+a.slice(1));
 if(a[0]==="t"){PB.end=n>PB.tpage;PB.tpage=n}else{PB.end=false;PB.page=n}
 pbFetch()};
ACT.pbThread=a=>{const c=(PB.threads||[])[+a];if(!c)return;PB.thread={...c};PB.back=c.address;PB.tpage=0;PB.end=true;pbItems($("#pbmain"))};
