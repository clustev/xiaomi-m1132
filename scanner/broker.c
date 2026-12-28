/* Only a private socketpair connects the unprivileged HTTP process to this
 * supervisor. Requests contain six numbers for a scan or '?' for status. */
#define _GNU_SOURCE
#include <stdlib.h>
#include <stdio.h>
#include <string.h>
#include <stdint.h>
#include <signal.h>
#include <errno.h>
#include <unistd.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <sys/stat.h>
#include <poll.h>
#include <grp.h>
#include <fcntl.h>
static volatile sig_atomic_t quit;
static void finish(int signum){(void)signum;quit=1;}
static int receive(int s,char *buf){
 struct iovec vec={buf,100};char control[CMSG_SPACE(sizeof(int))]={0};
 struct msghdr m={.msg_iov=&vec,.msg_iovlen=1,.msg_control=control,.msg_controllen=sizeof control};
 ssize_t n=recvmsg(s,&m,0);
 if(n<=0||m.msg_flags&(MSG_CTRUNC|MSG_TRUNC))return -1;
 struct cmsghdr *c=CMSG_FIRSTHDR(&m);
 if(!c||c->cmsg_level!=SOL_SOCKET||c->cmsg_type!=SCM_RIGHTS||c->cmsg_len!=CMSG_LEN(sizeof(int)))return -1;
 int fd;memcpy(&fd,CMSG_DATA(c),sizeof fd);buf[n]=0;
 struct stat st;if(fstat(fd,&st)||!S_ISFIFO(st.st_mode)){close(fd);return -1;}return fd;
}
int main(int argc,char **argv){
 if(argc!=3)return 2;
 int sv[2];if(socketpair(AF_UNIX,SOCK_SEQPACKET,0,sv))return 1;
 pid_t web=fork();
 if(web<0)return 1;
 if(!web){
 close(sv[0]);if(dup2(sv[1],3)<0)return 1;if(sv[1]!=3)close(sv[1]);
 if(setgroups(0,NULL)||setgid(99)||setuid(99))return 1;
 execl("./airscan","airscan",argv[1],argv[2],(char*)0);return 1;
 }
 close(sv[1]);int s=sv[0];signal(SIGPIPE,SIG_IGN);
 struct sigaction sa={.sa_handler=finish};sigaction(SIGTERM,&sa,0);sigaction(SIGINT,&sa,0);
 while(!quit){
 char msg[101],*args[8]={"hp-scan",0},nums[6][8];unsigned a[6];
 int fd=receive(s,msg);if(fd<0)break;
 int query=!strcmp(msg,"?");
 if(query)args[1]="status";
 else if(sscanf(msg,"%4u %4u %4u %4u %4u %4u",a,a+1,a+2,a+3,a+4,a+5)!=6){close(fd);break;}
 else
 for(int j=0;j<6;j++){snprintf(nums[j],8,"%u",a[j]);args[j+1]=nums[j];}
 pid_t child=fork();
 if(!child){
 close(s);if(dup2(fd,1)<0)_exit(1);close(fd);
 alarm(query?4:(a[0]==600?240:110));execv("./hp-scan",args);_exit(1);
 }
 close(fd);if(child<0)break;
 int status=1,canceled=0;
 for(;;){
 pid_t r=waitpid(child,&status,WNOHANG);
 if(r==child)break;
 if(r<0&&errno!=EINTR){status=1;break;}
 struct pollfd p={s,POLLIN,0};int ev=poll(&p,1,100);
 if(ev>0){char c;if(recv(s,&c,1,0)!=1||c!='!')quit=1;}
 if(quit||ev>0){
 if(!canceled++)kill(child,SIGTERM);
 if(canceled>2)usleep(100000);
 }
 }
 char ok=(!canceled&&WIFEXITED(status)&&WEXITSTATUS(status)==0)?'Y':'N';
 if(send(s,&ok,1,0)!=1)break;
 }
 close(s);kill(web,SIGTERM);waitpid(web,NULL,0);return 0;
}
