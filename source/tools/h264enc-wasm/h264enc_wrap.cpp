// Action Tunnel: a small H.264 encoder for browsers without WebCodecs VideoEncoder (web/h264enc-shim.js)
// Cisco OpenH264 2.6.0 encoder (BSD-2), Constrained Baseline, Annex B, one slice, one thread.
#include <stdlib.h>
#include <string.h>
#include "codec_api.h"
extern "C" {
struct AtEnc { ISVCEncoder* e; unsigned char* yuv; unsigned char* out; int w, h, ocap, olen, key; };
static inline unsigned char c8(int v){ return v<0?0:v>255?255:(unsigned char)v; }
// w,h even; bitrate in bit/s; fps the most pictures a second
AtEnc* athe_create(int w,int h,int bitrate,float fps){ AtEnc* a=(AtEnc*)calloc(1,sizeof(AtEnc)); if(WelsCreateSVCEncoder(&a->e)!=0||!a->e){free(a);return 0;}
 SEncParamExt p; a->e->GetDefaultParams(&p);
 p.iUsageType=CAMERA_VIDEO_REAL_TIME; p.iPicWidth=w; p.iPicHeight=h; p.iTargetBitrate=bitrate; p.iMaxBitrate=bitrate*3/2; p.iRCMode=RC_BITRATE_MODE;
 p.fMaxFrameRate=fps; p.iTemporalLayerNum=1; p.iSpatialLayerNum=1; p.bEnableDenoise=false; p.bEnableBackgroundDetection=true; p.bEnableAdaptiveQuant=true;
 p.bEnableFrameSkip=true; p.bEnableLongTermReference=false; p.iLtrMarkPeriod=30; p.uiIntraPeriod=0; p.eSpsPpsIdStrategy=CONSTANT_ID; p.bPrefixNalAddingCtrl=false;
 p.iEntropyCodingModeFlag=0; p.iMultipleThreadIdc=1; p.iComplexityMode=LOW_COMPLEXITY; p.bEnableSceneChangeDetect=false;
 SSpatialLayerConfig* l=&p.sSpatialLayers[0]; l->iVideoWidth=w; l->iVideoHeight=h; l->fFrameRate=fps; l->iSpatialBitrate=bitrate; l->iMaxSpatialBitrate=bitrate*3/2;
 l->uiProfileIdc=PRO_BASELINE; l->sSliceArgument.uiSliceMode=SM_SINGLE_SLICE;
 if(a->e->InitializeExt(&p)!=0){WelsDestroySVCEncoder(a->e);free(a);return 0;}
 int fmt=videoFormatI420; a->e->SetOption(ENCODER_OPTION_DATAFORMAT,&fmt);
 a->w=w;a->h=h;a->yuv=(unsigned char*)malloc(w*h*3/2); return a; }
// rgba: w*h*4 bytes; answers the bytes of the coded picture (0: skipped by rate control, <0: error); ath_out has them
int athe_encode(AtEnc* a,const unsigned char* rgba,int key,int tsMs){ int w=a->w,h=a->h; unsigned char *Y=a->yuv,*U=Y+w*h,*V=U+w*h/4;
 for(int y=0;y<h;y++){const unsigned char* s=rgba+y*w*4; unsigned char* yo=Y+y*w;
  for(int x=0;x<w;x++,s+=4) yo[x]=c8(((66*s[0]+129*s[1]+25*s[2]+128)>>8)+16);
  if(!(y&1)){const unsigned char* s2=rgba+(y+1)*w*4; s=rgba+y*w*4; unsigned char* uo=U+(y>>1)*(w>>1); unsigned char* vo=V+(y>>1)*(w>>1);
   for(int x=0;x<w;x+=2,s+=8,s2+=8){int r=(s[0]+s[4]+s2[0]+s2[4])>>2,g=(s[1]+s[5]+s2[1]+s2[5])>>2,b=(s[2]+s[6]+s2[2]+s2[6])>>2;
    uo[x>>1]=c8(((-38*r-74*g+112*b+128)>>8)+128); vo[x>>1]=c8(((112*r-94*g-18*b+128)>>8)+128);}}}
 SSourcePicture pic; memset(&pic,0,sizeof pic); pic.iColorFormat=videoFormatI420; pic.iPicWidth=w; pic.iPicHeight=h;
 pic.iStride[0]=w; pic.iStride[1]=pic.iStride[2]=w>>1; pic.pData[0]=Y; pic.pData[1]=U; pic.pData[2]=V; pic.uiTimeStamp=tsMs;
 if(key) a->e->ForceIntraFrame(true);
 SFrameBSInfo bi; memset(&bi,0,sizeof bi); if(a->e->EncodeFrame(&pic,&bi)!=cmResultSuccess) return -1;
 a->key=bi.eFrameType==videoFrameTypeIDR||bi.eFrameType==videoFrameTypeI; if(bi.eFrameType==videoFrameTypeSkip) return 0;
 int n=0; for(int i=0;i<bi.iLayerNum;i++){SLayerBSInfo* L=&bi.sLayerInfo[i]; for(int j=0;j<L->iNalCount;j++) n+=L->pNalLengthInByte[j];}
 if(n>a->ocap){free(a->out);a->ocap=n+65536;a->out=(unsigned char*)malloc(a->ocap);} int o=0;
 for(int i=0;i<bi.iLayerNum;i++){SLayerBSInfo* L=&bi.sLayerInfo[i]; int m=0; for(int j=0;j<L->iNalCount;j++) m+=L->pNalLengthInByte[j]; memcpy(a->out+o,L->pBsBuf,m); o+=m;}
 a->olen=o; return o; }
unsigned char* athe_out(AtEnc* a){return a->out;} int athe_key(AtEnc* a){return a->key;}
void athe_destroy(AtEnc* a){ if(!a)return; a->e->Uninitialize(); WelsDestroySVCEncoder(a->e); free(a->yuv); free(a->out); free(a); }
void* athe_malloc(int n){return malloc(n);} void athe_free(void* p){free(p);}
}
#include <semaphore.h>
extern "C" int sem_timedwait(sem_t*, const struct timespec*) { return -1; }
