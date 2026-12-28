/* HP M1132 flatbed on interface 2, read-only HP EWS status on interface 1. */
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <unistd.h>
#include <fcntl.h>
#include <signal.h>
#include <errno.h>
#include <glob.h>
#include <sys/ioctl.h>
#include <linux/usbdevice_fs.h>
#include <arpa/inet.h>
typedef unsigned char u8;
typedef uint32_t u32;
static int fd=-1,locked,scanning,claimed;
static unsigned iface=2;
enum { A4_BOTTOM=1169, A4_ROWS_300=3508 };
static volatile sig_atomic_t stop;
static void cancel(int s){(void)s;stop=1;}
static int attr(char *dir,char *leaf,int base){
 char p[320],b[32]; snprintf(p,sizeof p,"%s/%s",dir,leaf);
 FILE *f=fopen(p,"r");if(!f)return -1;
 int x=fgets(b,sizeof b,f)?strtol(b,0,base):-1;fclose(f);return x;
}
static int connect_hp(void){
 glob_t g; if(glob("/sys/bus/usb/devices/*",0,0,&g))return -1;
 for(size_t i=0;i<g.gl_pathc;i++){
 char *d=g.gl_pathv[i],dev[128];
 if(attr(d,"idVendor",16)!=0x03f0||attr(d,"idProduct",16)!=0x042a)continue;
 snprintf(dev,sizeof dev,"/dev/bus/usb/%03d/%03d",attr(d,"busnum",10),attr(d,"devnum",10));
 fd=open(dev,O_RDWR|O_CLOEXEC);
 if(fd<0)continue;
 if(ioctl(fd,USBDEVFS_CLAIMINTERFACE,&iface)<0){perror("claim 2");close(fd);fd=-1;break;}
 claimed=1;break;
 }
 globfree(&g);return fd;
}
static int bulk(int ep,void *buf,int len,int timeout){
 struct usbdevfs_bulktransfer t={.ep=ep,.len=len,.timeout=timeout,.data=buf};
 int r=ioctl(fd,USBDEVFS_BULK,&t);
 if(r<0)perror("USB bulk");return r;
}
/* Forward only this fixed GET. The unprivileged process decodes HTTP/XML. */
static int printer_status(void){
 static char request[]="GET /DevMgmt/ProductStatusDyn.xml HTTP/1.1\r\n"
                       "Host: localhost\r\nConnection: close\r\n\r\n";
 unsigned char buf[16384];
 if(bulk(2,request,sizeof request-1,1200)!=(int)sizeof request-1)return 1;
 unsigned total=0;
 for(unsigned i=0;i<32;i++){
  struct usbdevfs_bulktransfer t={.ep=0x82,.len=sizeof buf,
    .timeout=total?250:1500,.data=buf};
  int n=ioctl(fd,USBDEVFS_BULK,&t);
  if(n<0 && errno!=ETIMEDOUT)return 1;
  if(n<=0)break;
  total+=n;
  if(total>65536 || fwrite(buf,1,n,stdout)!=(size_t)n)return 1;
 }
 return !total || fflush(stdout);
}
static u8 input[16384],body[512*1024],row[8192*3];
static int avail,offset;
static int take(void *v,size_t n,int ms){
 u8 *p=v;
 while(n){
 if(avail==0){int k=bulk(0x85,input,sizeof input,ms);if(k<=0)return -1;offset=0;avail=k;}
 int k=n<(unsigned)avail?(int)n:avail;
 memcpy(p,input+offset,k);p+=k;offset+=k;avail-=k;n-=k;
 }return 0;
}
static int sendmsg_hp(u32 id,u32 *data){
 u32 h[33]={htonl(0x41535001),htonl(id),0,0,0,htonl(data?100:0)};
 if(data)for(int i=0;i<25;i++)h[8+i]=htonl(data[i]);
 int n=data?132:32;return bulk(5,h,n,3000)==n?0:-1;
}
static int packet(u32 *h,int ms){
 if(take(h,32,ms))return -1;
 for(int i=0;i<8;i++)h[i]=ntohl(h[i]);
 if(h[0]!=0x41535001||h[5]>sizeof body)return -1;
 return take(body,h[5],ms);
}
static int command(int id,u32 *data){
 u32 h[8];
 if(sendmsg_hp(id,id==7?data:NULL)||packet(h,5000))return -1;
 if(h[1]==21&&id==0&&packet(h,5000))return -1;
 if(id==0&&h[1]==0&&h[4]==2)return 2; /* carriage still returning */
 if(h[1]!=(unsigned)id||h[4]){fprintf(stderr,"command %d reply %u status %u\n",id,h[1],h[4]);return -1;}
 if(id==6){
 if(h[5]!=100)return -1;
 for(int i=0;i<25;i++){u32 w;memcpy(&w,body+i*4,4);data[i]=ntohl(w);}
 }return 0;
}
static void release_hp(void){
 if(scanning){
 u32 h[8];sendmsg_hp(3,NULL);
 for(int i=0;i<32;i++)if(packet(h,6000)||h[1]==4||h[1]==12)break;
 }
 if(locked&&command(1,NULL))fprintf(stderr,"unlock failed\n");
 if(claimed)ioctl(fd,USBDEVFS_RELEASEINTERFACE,&iface);
 if(fd>=0)close(fd);
}
static int image(unsigned width,unsigned output_height,unsigned channels,unsigned tolerance,unsigned dpi){
 u32 h[8];unsigned rows=0,stride=0,carry=0;u8 line[8192*3];
 while(!stop){
 if(packet(h,25000))return 1;
 if(h[1]==12){
 scanning=0;fprintf(stderr,"image %ux%u channels=%u requested_rows=%u\n",width,rows,channels,output_height);
 if(!rows||output_height-rows>tolerance)return 1;
 memset(row,255,width*channels);
 while(rows<output_height){if(fwrite(row,channels,width,stdout)!=width)return 1;rows++;}
 return fflush(stdout);
 }
 if(h[1]==4){scanning=0;return 1;}
 if(h[1]==9 && dpi==600){
  if(h[5]!=100)return 1;
  u32 applied;memcpy(&applied,body+12,sizeof applied);
  fprintf(stderr,"HP applied dpi=%u\n",ntohl(applied));
  if(ntohl(applied)!=dpi)return 1;
 }
 if(h[1]==24){if(sendmsg_hp(24,NULL))return 1;continue;}
 if(h[1]!=5)continue;
 if(h[5]<=24)return 1;
 u32 b[6];memcpy(b,body,24);
 for(int i=0;i<6;i++)b[i]=ntohl(b[i]);
 if(b[3]!=1||b[0]!=(channels==3?10:6)||!b[5]||b[5]>8192)return 1;
 if(!stride){
 stride=b[5];if(width>stride)width=stride;
 printf("P%u\n%u %u\n255\n",channels==3?6:5,width,output_height);
 }
 if(b[5]!=stride)return 1;
 for(unsigned p=24;p<h[5];){
 unsigned n=stride*channels-carry;if(n>h[5]-p)n=h[5]-p;
 memcpy(line+carry,body+p,n);carry+=n;p+=n;
 if(carry<stride*channels)continue;
 carry=0;if(rows>=output_height)continue;
 if(channels==3)for(unsigned x=0;x<width;x++){row[3*x]=line[stride+x];row[3*x+1]=line[2*stride+x];row[3*x+2]=line[x];}
 if(fwrite(channels==3?row:line,channels,width,stdout)!=width)return 1;
 rows++;
 }
 }return 1;
}
int main(int argc,char **argv){
 if(argc!=2&&argc!=7)return 2;
 int probe=argc==2&&!strcmp(argv[1],"probe");
 int status=argc==2&&!strcmp(argv[1],"status");
 if(argc==2&&!probe&&!status)return 2;
 if(status)iface=1;
 signal(SIGPIPE,SIG_IGN);signal(SIGTERM,cancel);signal(SIGINT,cancel);
 if(connect_hp()<0){fprintf(stderr,"HP M1132 unavailable\n");return 1;}
 atexit(release_hp);
 if(status)return printer_status();
 u32 v[25]={0};
 if(sendmsg_hp(21,NULL))return 1;
 for(unsigned retry=0;;retry++){
  if(stop)return 1;
  int result=command(0,NULL);
  if(!result)break;
  if(result!=2||retry==12){fprintf(stderr,"scanner lock failed: %d\n",result);return 1;}
  sleep(1);
 }
 locked=1;
 if((!probe&&command(8,NULL))||command(6,v))return 1;
 if(probe){printf("HP M1132 interface=2 dpi=%u limits=%u,%u,%u,%u color=%u\n",v[3],v[20],v[21],v[22],v[23],v[24]);return 0;}
 unsigned dpi=atoi(argv[1]),rgb=atoi(argv[2]),x=atoi(argv[3]),y=atoi(argv[4]),w=atoi(argv[5]),h=atoi(argv[6]);
 if((dpi!=150&&dpi!=300&&dpi!=600)||rgb>1||x>=850||y>=A4_BOTTOM||w>850-x||h>A4_BOTTOM-y||!w||!h)return 2;
 if(y<v[20]||x<v[21]||y+h>v[22]||x+w>v[23])return 2;
 /* Request the full A4 window. The M1132 returns 1753/3506 RGB
    rows at 150/300 dpi. Accept at most that sub-mm rounding gap. */
 unsigned output_rows=(h==A4_BOTTOM)?A4_ROWS_300*dpi/300:h*dpi/100;
 unsigned tolerance=(y+h==A4_BOTTOM)?dpi/150:0;
 v[3]=dpi;v[16]=y;v[17]=x;v[18]=y+h;v[19]=x+w;v[24]=rgb;
 if(stop||command(7,v)||stop||command(2,NULL))return 1;
 /* 827 hundredths cover the 2480-unit eSCL A4 width. Crop the
    two extra pixels at 600 dpi instead of stretching the image. */
 unsigned width=(dpi==600&&w==827)?4960:w*dpi/100;
 scanning=1;return image(width,output_rows,rgb?3:1,tolerance,dpi);
}
