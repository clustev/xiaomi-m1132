/* Streaming AirPrint (URF) to PBM for the M1132. */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
typedef struct { unsigned dpi[2],width,height,bpp,stride; } header_t;
static unsigned char in[48000],out[1800];
static unsigned be(const unsigned char *p){
  return ((unsigned)p[0]<<24)|((unsigned)p[1]<<16)|(p[2]<<8)|p[3];
}
static int scanline(unsigned stride, unsigned unit){
  unsigned i=0;
  while(i<stride){
    int op=getchar();
    if(op<0)return 0;
    if(op==128){memset(in+i,255,stride-i);break;}
    unsigned size=(op>128?257-op:op+1)*unit;
    if(size>stride-i)return 0;
    unsigned n=op>128?size:unit;
    if(fread(in+i,1,n,stdin)!=n)return 0;
    if(size>n){
      if(unit==1)memset(in+i+1,in[i],size-1);
      else for(unsigned k=unit;k<size;k+=unit)memcpy(in+i+k,in+i,unit);
    }
    i+=size;
  }
  return 1;
}
static const unsigned char dot[8][8]={
 {0,48,12,60,3,51,15,63},{32,16,44,28,35,19,47,31},
 {8,56,4,52,11,59,7,55},{40,24,36,20,43,27,39,23},
 {2,50,14,62,1,49,13,61},{34,18,46,30,33,17,45,29},
 {10,58,6,54,9,57,5,53},{42,26,38,22,41,25,37,21}};
int main(void){
  unsigned char hdr[32];
  if(fread(hdr,1,12,stdin)!=12 || memcmp(hdr,"UNIRAST\0",8))return 1;
  unsigned total=be(hdr+8);
  header_t h;
  unsigned pages=0;
  for(;;){
    size_t bytes=fread(hdr,1,32,stdin);
    if(!bytes && feof(stdin))break;
    if(bytes!=32 || pages>=500)return 1;
    h.width=be(hdr+12); h.height=be(hdr+16);
    h.dpi[0]=h.dpi[1]=be(hdr+20);
    h.bpp=hdr[0];
    h.stride=(h.width*h.bpp+7)/8;
    if(!h.width || !h.height || h.width>12000 || h.height>10000 ||
       (h.dpi[0]!=300 && h.dpi[0]!=600 && h.dpi[0]!=1200) ||
       (h.dpi[1]!=300 && h.dpi[1]!=600) ||
       (h.bpp!=1 && h.bpp!=8 && h.bpp!=24) ||
       h.stride>sizeof in || h.stride < (h.width*h.bpp+7)/8) {
      fprintf(stderr,"ERROR: Invalid raster %ux%u %u bpp at %ux%u\n",h.width,h.height,h.bpp,h.dpi[0],h.dpi[1]);return 1;
    }
    unsigned dx=1200/h.dpi[0],dy=600/h.dpi[1],w=h.width*dx,ht=h.height*dy;
    if(w>10300 || ht>8500)return 1;
    printf("P4\n%u %u\n",w,ht);
    unsigned left=0;
    for(unsigned y=0;y<h.height;y++){
      if(!left){
        int rep=getchar();
        if(rep<0 || (unsigned)rep>=h.height-y || !scanline(h.stride,(h.bpp+7)/8))return 1;
        left=rep+1;
      }
      left--;
      for(unsigned j=0;j<dy;j++){
        memset(out,0,(w+7)/8);
        const unsigned char *t=dot[(y*dy+j)&7];
        for(unsigned x=0;x<h.width;x++){
          unsigned v=h.bpp==24?(in[x*3]*77+in[x*3+1]*150+in[x*3+2]*29)>>8:
                     h.bpp==8?in[x]:((in[x/8]&(128>>(x&7)))?255:0);
          if(v==255)continue;
          for(unsigned k=x*dx;k<(x+1)*dx;k++)if(v<4u*t[(k/2)&7]+2u)out[k/8]|=128>>(k&7);
        }
        if(fwrite(out,1,(w+7)/8,stdout)!=(w+7)/8)return 1;
      }
    }
    pages++;
  }
  return pages>0 && (!total || total==pages || total==0xffffffffu) && !fflush(stdout)?0:1;
}
