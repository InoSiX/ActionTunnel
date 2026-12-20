// Action Tunnel: a small H.264 decoder for browsers without WebCodecs (web/h264-shim.js)
#include <stdlib.h>
#include <string.h>
#include "codec_api.h"
extern "C" {
struct AtDec { ISVCDecoder* d; unsigned char* rgba; int cap, w, h; };
static inline unsigned char clamp8(int v){ return v<0?0:v>255?255:(unsigned char)v; }
AtDec* ath_create(){ AtDec* a=(AtDec*)calloc(1,sizeof(AtDec)); if(WelsCreateDecoder(&a->d)!=0||!a->d){free(a);return 0;}
 SDecodingParam p; memset(&p,0,sizeof p); p.sVideoProperty.eVideoBsType=VIDEO_BITSTREAM_AVC; p.eEcActiveIdc=ERROR_CON_SLICE_COPY;
 if(a->d->Initialize(&p)!=0){WelsDestroyDecoder(a->d);free(a);return 0;} return a; }
// decodes one access unit (Annex B); answers 1 when a picture is ready in ath_rgba (ath_w x ath_h), 0 when not yet, <0 on error.
// 1.0.2: a picture made up for lost or broken data (grey blocks under a strip of the real one) is
// not shown: answers 2, and the page waits for the sharer's next keyframe
int ath_decode(AtDec* a,const unsigned char* buf,int len){ unsigned char* pd[3]={0,0,0}; SBufferInfo bi; memset(&bi,0,sizeof bi);
 DECODING_STATE s=a->d->DecodeFrameNoDelay(buf,len,pd,&bi); if(bi.iBufferStatus!=1) return (s&~dsFramePending)?-(int)s:0;
 if(s&(dsRefLost|dsBitstreamError|dsDepLayerLost|dsNoParamSets|dsDataErrorConcealed|dsRefListNullPtrs)) return 2;
 int w=bi.UsrData.sSystemBuffer.iWidth,h=bi.UsrData.sSystemBuffer.iHeight,ys=bi.UsrData.sSystemBuffer.iStride[0],cs=bi.UsrData.sSystemBuffer.iStride[1];
 if(w*h*4>a->cap){free(a->rgba);a->cap=w*h*4;a->rgba=(unsigned char*)malloc(a->cap);} a->w=w;a->h=h;
 for(int y=0;y<h;y++){const unsigned char* Y=pd[0]+y*ys; const unsigned char* U=pd[1]+(y>>1)*cs; const unsigned char* V=pd[2]+(y>>1)*cs; unsigned char* o=a->rgba+y*w*4;
  for(int x=0;x<w;x++){int c=(Y[x]-16)*298,d=U[x>>1]-128,e=V[x>>1]-128;
   o[0]=clamp8((c+409*e+128)>>8);o[1]=clamp8((c-100*d-208*e+128)>>8);o[2]=clamp8((c+516*d+128)>>8);o[3]=255;o+=4;}}
 return 1; }
unsigned char* ath_rgba(AtDec* a){return a->rgba;} int ath_w(AtDec* a){return a->w;} int ath_h(AtDec* a){return a->h;}
void ath_destroy(AtDec* a){ if(!a)return; a->d->Uninitialize(); WelsDestroyDecoder(a->d); free(a->rgba); free(a); }
void* ath_malloc(int n){return malloc(n);} void ath_free(void* p){free(p);}
}
// threads are not used (one decoding thread); emscripten's libc has no sem_timedwait
#include <semaphore.h>
extern "C" int sem_timedwait(sem_t*, const struct timespec*) { return -1; }
