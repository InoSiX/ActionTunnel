#include <stdlib.h>
#include "opus.h"
OpusDecoder* atd_create(int rate,int ch){int e;OpusDecoder*d=opus_decoder_create(rate,ch,&e);return e==OPUS_OK?d:0;}
int atd_decode(OpusDecoder*d,const unsigned char*in,int len,float*out,int maxFrames){return opus_decode_float(d,len?in:0,len,out,maxFrames,0);}
void atd_destroy(OpusDecoder*d){opus_decoder_destroy(d);}
OpusEncoder* ate_create(int rate,int ch,int app,int bitrate){int e;OpusEncoder*x=opus_encoder_create(rate,ch,app,&e);if(e!=OPUS_OK)return 0;if(bitrate>0)opus_encoder_ctl(x,OPUS_SET_BITRATE(bitrate));if(app==OPUS_APPLICATION_VOIP)opus_encoder_ctl(x,OPUS_SET_SIGNAL(OPUS_SIGNAL_VOICE));opus_encoder_ctl(x,OPUS_SET_INBAND_FEC(1));opus_encoder_ctl(x,OPUS_SET_PACKET_LOSS_PERC(5));return x;}
int ate_encode(OpusEncoder*x,const float*pcm,int frames,unsigned char*out,int max){return opus_encode_float(x,pcm,frames,out,max);}
void ate_destroy(OpusEncoder*x){opus_encoder_destroy(x);}
void* at_malloc(int n){return malloc(n);} void at_free(void*p){free(p);}
