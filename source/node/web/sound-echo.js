// The Play Together applet plays the game's sound itself, so the browser cannot take it out of the
// microphone. This does: the applet says what it plays (ref), and what the microphone hears of it is
// learned (a frequency-domain filter of 213 ms) and taken away; what is left of it is turned down.
"use strict";
const N=512,F=2*N,H=N+1,P=20;
const COS=new Float64Array(N),SIN=new Float64Array(N),REV=new Uint16Array(F);
for(let i=0;i<N;i++){COS[i]=Math.cos(2*Math.PI*i/F);SIN[i]=Math.sin(2*Math.PI*i/F)}
for(let i=0,b=Math.log2(F);i<F;i++){let r=0;for(let k=0;k<b;k++)r|=(i>>k&1)<<(b-1-k);REV[i]=r}
function fft(re,im,inv){for(let i=0;i<F;i++){const j=REV[i];if(j>i){let t=re[i];re[i]=re[j];re[j]=t;t=im[i];im[i]=im[j];im[j]=t}}
 for(let s=2;s<=F;s<<=1){const h=s>>1,st=F/s;for(let i=0;i<F;i+=s)for(let k=0;k<h;k++){const c=COS[k*st],d=inv?SIN[k*st]:-SIN[k*st],a=i+k,b=a+h,x=re[b]*c-im[b]*d,y=re[b]*d+im[b]*c;re[b]=re[a]-x;im[b]=im[a]-y;re[a]+=x;im[a]+=y}}
 if(inv)for(let i=0;i<F;i++){re[i]/=F;im[i]/=F}}
class Echo{
 constructor(){const z=()=>new Float64Array(H),many=()=>Array.from({length:P},z);
  this.xr=many();this.xi=many();this.at=0;this.wr=many();this.wi=many();this.unsure=many();for(const u of this.unsure)u.fill(.05);
  this.last=new Float64Array(N);this.re=new Float64Array(F);this.im=new Float64Array(F);this.other=z();
  this.pe=new Float64Array(N);this.py=new Float64Array(N);this.ola=new Float64Array(N);this.see=z();this.syy=z();this.g=z().fill(1);this.num=1e-9;this.den=1e-6;this.leak=1;
  this.win=new Float64Array(F);for(let i=0;i<F;i++)this.win[i]=Math.sin(Math.PI*(i+.5)/F)}
 // mic, ref: N samples each; returns the N samples before them, cleaned
 run(mic,ref){const {re,im,xr,xi,wr,wi,unsure,other}=this;let loud=0;
  for(let i=0;i<N;i++){re[i]=this.last[i];re[N+i]=ref[i];this.last[i]=ref[i];loud+=ref[i]*ref[i]}im.fill(0);fft(re,im);
  const at=this.at=(this.at+P-1)%P;for(let k=0;k<H;k++){xr[at][k]=re[k];xi[at][k]=im[k]}
  // what the filter makes of the last 213 ms: the echo
  for(let k=0;k<H;k++){let a=0,b=0;for(let p=0;p<P;p++){const q=(at+p)%P,x=xr[q][k],y=xi[q][k],u=wr[p][k],v=wi[p][k];a+=x*u-y*v;b+=x*v+y*u}re[k]=a;im[k]=b}
  for(let k=1;k<N;k++){re[F-k]=re[k];im[F-k]=-im[k]}im[0]=im[N]=0;fft(re,im,true);
  const yf=re.slice(N),e=new Float64Array(N);for(let i=0;i<N;i++)e[i]=mic[i]-yf[i];
  // learning (a Kalman filter for each frequency): fast where little is known, hardly at all while somebody talks
  re.fill(0);re.set(e,N);im.fill(0);fft(re,im);const er=re.slice(0,H),ei=im.slice(0,H),K=.9995,sum=new Float64Array(H);
  for(let p=0;p<P;p++){const q=(at+p)%P,x=xr[q],y=xi[q],u=unsure[p];for(let k=0;k<H;k++)sum[k]+=(x[k]*x[k]+y[k]*y[k])*u[k]}
  for(let k=0;k<H;k++){const E=er[k]**2+ei[k]**2;other[k]=.8*other[k]+.2*E}
  for(let p=0;p<P;p++){const q=(at+p)%P,x=xr[q],y=xi[q],u=unsure[p],a=wr[p],b=wi[p];
   for(let k=0;k<H;k++){const m=u[k]/(sum[k]+2*other[k]+1e-6),X2=x[k]*x[k]+y[k]*y[k];a[k]+=m*(x[k]*er[k]+y[k]*ei[k]);b[k]+=m*(x[k]*ei[k]-y[k]*er[k]);
    u[k]=Math.max(1e-9,K*K*(1-.5*m*X2)*u[k]+(1-K*K)*(a[k]*a[k]+b[k]*b[k]))}}
  // each part stays N samples long: two at a time, as one is the real and one the imaginary half
  if(loud>1e-5)for(let p=0;p<P;p+=2){const a=wr[p],b=wi[p],c=wr[p+1],d=wi[p+1];for(let k=0;k<H;k++){const i0=k%N?b[k]:0,d0=k%N?d[k]:0;re[k]=a[k]-d0;im[k]=i0+c[k];if(k%N){re[F-k]=a[k]+d0;im[F-k]=-i0+c[k]}}
   fft(re,im,true);re.fill(0,N);im.fill(0,N);fft(re,im);
   for(let k=0;k<H;k++){const j=(F-k)%F;a[k]=(re[k]+re[j])/2;b[k]=(im[k]-im[j])/2;c[k]=(im[k]+im[j])/2;d[k]=(re[j]-re[k])/2}}
 // what the filter leaves over
  const w=this.win,yr=new Float64Array(F),yi=new Float64Array(F);for(let i=0;i<N;i++){re[i]=this.pe[i]*w[i];re[N+i]=e[i]*w[N+i];yr[i]=this.py[i]*w[i];yr[N+i]=yf[i]*w[N+i];this.pe[i]=e[i];this.py[i]=yf[i]}
  im.fill(0);fft(re,im);fft(yr,yi);let nu=0,de=0;
  for(let k=0;k<H;k++){const E=re[k]**2+im[k]**2,Y2=yr[k]**2+yi[k]**2,a=E-this.see[k],c=Y2-this.syy[k];nu+=a*c;de+=c*c;this.see[k]+=.1*a;this.syy[k]+=.1*c}
  if(de>1e-9){const al=Math.min(.05,.05*de/(this.den+1e-12)+.01);this.num=(1-al)*this.num+al*nu;this.den=(1-al)*this.den+al*de;this.leak=Math.max(.01,Math.min(1,this.num/this.den))}
  for(let k=0;k<H;k++){const E=re[k]**2+im[k]**2,Y2=Math.max(yr[k]**2+yi[k]**2,.7*this.syy[k]);let g=Y2<1e-10?1:Math.max(.03,1-3*this.leak*Y2/(E+1e-12));this.g[k]=g<this.g[k]?.3*this.g[k]+.7*g:.6*this.g[k]+.4*g;re[k]*=this.g[k];im[k]*=this.g[k];if(k&&k<N){re[F-k]=re[k];im[F-k]=-im[k]}}
  fft(re,im,true);const out=new Float32Array(N);for(let i=0;i<N;i++){out[i]=this.ola[i]+re[i]*w[i];this.ola[i]=re[N+i]*w[N+i]}
  return out}}
// ref and mic are counted by the same sound hardware: once lined up they stay so
class Line{
 constructor(out){this.e=new Echo();this.out=out;this.m=[];this.mn=0;this.r=new Float32Array(48000);this.rn=0;this.on=false;this.wait=0}
 ref(p){const n=p.length;if(this.rn+n>this.r.length)this.dropRef(this.rn+n-9600);for(let i=0;i<n;i++)this.r[this.rn+i]=p[i]/32768;this.rn+=n;this.pump()}
 dropRef(n){n=Math.min(n,this.rn);this.r.copyWithin(0,n,this.rn);this.rn-=n}
 mic(f){for(const x of f)this.m.push(x);this.pump()}
 pump(){while(this.m.length>=N){
   if(!this.on&&this.rn>=N+480){this.on=true;this.dropRef(this.rn-N-480)}
   if(this.on&&this.rn>9600)this.dropRef(this.rn-N-480); // far behind: lined up anew
   const ref=new Float64Array(N);
   if(this.on){if(this.rn<N){if(this.m.length<N+2880)return;this.on=false} // late: a moment's wait, then it has stopped
    else{for(let i=0;i<N;i++)ref[i]=this.r[i];this.dropRef(N)}}
   this.out(this.e.run(this.m.splice(0,N),ref))}}}
if(typeof WorkerGlobalScope!=="undefined"&&self instanceof WorkerGlobalScope){let line=null;
 onmessage=async ev=>{const d=ev.data;if(d.ref){if(line)line.ref(new Int16Array(d.ref));return}if(!d.from)return;
  const wr=d.to.getWriter(),rd=d.from.getReader();let t=0,gain=1;
  line=new Line(o=>{let q=0;for(const x of o)q+=x*x;const l=Math.sqrt(q/N);if(l>.004)gain+=(Math.max(1,Math.min(6,.08/l))-gain)*(l*gain>.1?.1:.01); // the browser's own level control is off meanwhile
   for(let i=0;i<N;i++)o[i]=Math.max(-1,Math.min(1,o[i]*gain));
   wr.write(new AudioData({format:"f32-planar",sampleRate:48000,numberOfFrames:N,numberOfChannels:1,timestamp:t,data:o})).catch(()=>{});t+=N/48000*1e6});
  let step=null;for(;;){const {value:a,done}=await rd.read();if(done)break;const f=new Float32Array(a.numberOfFrames);a.copyTo(f,{planeIndex:0,format:"f32-planar"});const sr=a.sampleRate;a.close();
   if(sr===48000){line.mic(f);continue}
   // another rate: straight lines between the samples do for a voice
   if(!step||step.sr!==sr)step={sr,at:0,last:0};const o=[],k=sr/48000;while(step.at<f.length){const i=Math.floor(step.at),x=i?f[i-1]:step.last;o.push(x+(f[i]-x)*(step.at-i));step.at+=k}step.at-=f.length;step.last=f[f.length-1];line.mic(o)}
  wr.close().catch(()=>{});close()}}
else if(typeof module!=="undefined")module.exports={Echo,Line,N};
