// On-demand launchd service. The signed console receives a single utun FD.
// No configuration files, external executable names or shell input cross IPC.
#include <stdint.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static bool decode(const uint8_t wire[8], unsigned *mtu, bool *ipv6) {
    if (memcmp(wire, "INF\001\000", 5) || wire[5] > 3) return false;
    *mtu = ((unsigned)wire[6] << 8) | wire[7];
    *ipv6 = (wire[5] & 1) != 0;
    return *mtu >= 1280 && *mtu <= 9000;
}

static bool validName(const char *name) {
    size_t n = strlen(name);
    return n >= 5 && n <= 14 && !strncmp(name,"utun",4) &&
           (n == 5 || name[4] != '0') && strspn(name + 4,"0123456789") == n - 4;
}

#ifdef INFIN_PROTOCOL_TEST
int main(void) {
    uint8_t wire[8] = {'I','N','F',1,0,0,5,220};
    unsigned mtu;
    bool v6;
    if (!decode(wire,&mtu,&v6) || mtu != 1500 || v6) return 1;
    for (unsigned i=0;i<65536;i++) {
        wire[5]=1; wire[6]=i>>8; wire[7]=i&255;
        if (decode(wire,&mtu,&v6) != (i>=1280 && i<=9000) || mtu!=i || !v6) return 2;
    }
    wire[6]=5; wire[7]=0;
    for (unsigned bits=0; bits<=255; bits++) {
        wire[5]=bits;
        if (decode(wire,&mtu,&v6)!=(bits<4) || (bits<4 && v6!=(bool)(bits&1))) return 5;
    }
    wire[5]=0;
    for (unsigned i=0;i<6;i++) {
        wire[i]^=128;
        if (decode(wire,&mtu,&v6)) return 3;
        wire[i]^=128;
    }
    return validName("utun0") && validName("utun17") && !validName("en0") &&
           !validName("utun-1") && !validName("utun1;") ? 0 : 4;
}
#else
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <SystemConfiguration/SystemConfiguration.h>
#include <errno.h>
#include <fcntl.h>
#include <launch.h>
#include <mach/message.h>
#include <net/if.h>
#include <poll.h>
#include <signal.h>
#include <spawn.h>
#include <sys/ioctl.h>
#include <sys/kern_control.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/sys_domain.h>
#include <sys/un.h>
#include <sys/wait.h>
#include <unistd.h>
#include <xpc/xpc.h>

#ifndef LOCAL_PEERTOKEN
#define LOCAL_PEERTOKEN 0x006
#endif

// The audit token identifies the connecting process even across PID reuse.
// Pin both slices of the actual signed console, not an executable filename.
static bool authorized(int conn) {
    uid_t uid; gid_t gid;
    audit_token_t token;
    socklen_t size = sizeof(token);
    if (getpeereid(conn,&uid,&gid) || uid==0 ||
        getsockopt(conn,SOL_LOCAL,LOCAL_PEERTOKEN,&token,&size) || size!=sizeof(token)) return false;
    // A distributed build cannot assume the UID of the Actions runner is
    // the user of this Mac. Only allow the active console user. Self-tests
    // run without privileges and accept only their own UID.
#if INFIN_DISTRIBUTION
    if (geteuid()==0) {
        uid_t active=0;
        CFStringRef user=SCDynamicStoreCopyConsoleUser(NULL,&active,NULL);
        if (!user) return false;
        bool allowed=active==uid && !CFEqual(user,CFSTR("loginwindow"));
        CFRelease(user);
        if (!allowed) return false;
    } else if (uid!=geteuid()) return false;
#else
    if (uid!=INFIN_OWNER) return false;
#endif
    CFDataRef data = CFDataCreate(NULL,(const UInt8 *)&token,sizeof(token));
    if (!data) return false;
    const void *keys[] = {kSecGuestAttributeAudit};
    const void *values[] = {data};
    CFDictionaryRef attributes = CFDictionaryCreate(NULL,keys,values,1,
        &kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
    SecCodeRef guest = NULL;
    SecRequirementRef req = NULL;
    bool valid = attributes &&
        SecCodeCopyGuestWithAttributes(NULL,attributes,kSecCSDefaultFlags,&guest)==errSecSuccess &&
        SecRequirementCreateWithString(CFSTR("cdhash H\"" INFIN_ARM_HASH "\" or cdhash H\"" INFIN_X86_HASH "\""),
            kSecCSDefaultFlags,&req)==errSecSuccess &&
        SecCodeCheckValidity(guest,kSecCSDefaultFlags,req)==errSecSuccess;
    if (guest) CFRelease(guest);
    if (req) CFRelease(req);
    if (attributes) CFRelease(attributes);
    CFRelease(data);
    return valid;
}

static bool run(char *const args[]) {
    pid_t pid;
    char *const env[] = {"PATH=/usr/bin:/bin:/usr/sbin:/sbin","LC_ALL=C",NULL};
    if (posix_spawn(&pid,args[0],NULL,NULL,args,env)) return false;
    int status;
    while(waitpid(pid,&status,0)<0) if(errno!=EINTR) return false;
    return WIFEXITED(status) && WEXITSTATUS(status)==0;
}

static const char *configure(int fd, unsigned mtu, bool ipv6) {
    struct ctl_info ctl = {0};
    strlcpy(ctl.ctl_name,"com.apple.net.utun_control",sizeof(ctl.ctl_name));
    if (ioctl(fd,CTLIOCGINFO,&ctl)) return "adapter";
    struct sockaddr_ctl addr = {0};
    addr.sc_len = sizeof(addr);
    addr.sc_family = AF_SYSTEM;
    addr.ss_sysaddr = AF_SYS_CONTROL;
    addr.sc_id = ctl.ctl_id; // Unit 0 requests a new, unused interface.
    if (connect(fd,(struct sockaddr *)&addr,sizeof(addr))) return "adapter";
    char name[IFNAMSIZ] = {0}, value[8];
    socklen_t len = sizeof(name);
    if (getsockopt(fd,SYSPROTO_CONTROL,2,name,&len) || !memchr(name,0,sizeof(name)) ||
        !validName(name)) return "adapter";
    snprintf(value,sizeof(value),"%u",mtu);
    if (!run((char *[]){"/sbin/ifconfig",name,"inet","172.19.0.1","172.19.0.1",
                       "netmask","255.255.255.252","mtu",value,"up",NULL})) return "address";
    if (ipv6 && !run((char *[]){"/sbin/ifconfig",name,"inet6","fdfe:dcba:9876::1",
                                "prefixlen","126","alias",NULL})) return "ipv6";
    // XNU can select the primary interface by zero destination alone.
    // Do not install a zero-start route, change default, or replace VPN routes.
    char *nets[] = {"1.0.0.0/8","2.0.0.0/7","4.0.0.0/6","8.0.0.0/5",
                    "16.0.0.0/4","32.0.0.0/3","64.0.0.0/2","128.0.0.0/1",
                    "100::/8","200::/7","400::/6","800::/5",
                    "1000::/4","2000::/3","4000::/2","8000::/1"};
    for (int i=0;i<(ipv6?16:8);i++) {
        if (!run((char *[]){"/sbin/route","-n","add",i<8?"-net":"-inet6",nets[i],
                           i<8?"172.19.0.1":"fdfe:dcba:9876::1","-ifp",name,NULL}))
            return i<8?"route":"route6";
    }
    return NULL;
}

// A supplemental resolver tied to this store session. Never overwrite the
// settings of a physical service. The caller cannot supply an address or key.
static SCDynamicStoreRef installDNS(void) {
    SCDynamicStoreRef store=SCDynamicStoreCreate(NULL,CFSTR("infin TUN DNS"),NULL,NULL);
    if (!store) return NULL;
    const void *server[]={CFSTR("172.19.0.2")}, *match[]={CFSTR("")};
    int priority=1;
    CFNumberRef order=CFNumberCreate(NULL,kCFNumberIntType,&priority);
    CFArrayRef servers=CFArrayCreate(NULL,server,1,&kCFTypeArrayCallBacks);
    CFArrayRef domains=CFArrayCreate(NULL,match,1,&kCFTypeArrayCallBacks);
    const void *keys[]={kSCPropNetDNSServerAddresses,kSCPropNetDNSSupplementalMatchDomains,kSCPropNetDNSSearchOrder};
    const void *values[]={servers,domains,order};
    CFDictionaryRef dns=(order && servers && domains) ? CFDictionaryCreate(NULL,keys,values,3,
        &kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks) : NULL;
    bool ok=dns && SCDynamicStoreAddTemporaryValue(store,
        CFSTR("State:/Network/Service/local.infin.menu.tun/DNS"),dns);
    if (dns) CFRelease(dns);
    if (domains) CFRelease(domains);
    if (servers) CFRelease(servers);
    if (order) CFRelease(order);
    if (!ok) { CFRelease(store); return NULL; }
    return store;
}

static void holdDNS(int conn) {
    struct pollfd peer={.fd=conn,.events=POLLIN};
    SCDynamicStoreRef store=NULL;
    // Only activate DNS after a reply from the core through its own utun.
    while (poll(&peer,1,store ? -1 : 40000)>0 && (peer.revents&POLLIN)) {
        uint8_t activate;
        if (read(conn,&activate,1)!=1 || activate!=1) break;
        if (!store) store=installDNS();
        if (!store || write(conn,"1",1)!=1) break;
    }
    if (store) CFRelease(store);
}

static void request(int conn) {
    if (!authorized(conn)) { (void)write(conn,"denied",6); return; }
    uint8_t wire[8];
    unsigned mtu; bool ipv6;
    if (recv(conn,wire,sizeof(wire),MSG_WAITALL)!=sizeof(wire) || !decode(wire,&mtu,&ipv6)) return;
    int fd=socket(AF_SYSTEM,SOCK_DGRAM,SYSPROTO_CONTROL);
    if (fd<0) { (void)write(conn,"adapter",7); return; }
    if (fcntl(fd,F_SETFD,FD_CLOEXEC)<0) { close(fd); return; }
    const char *error=configure(fd,mtu,ipv6);
    if (error) {
        (void)write(conn,error,strlen(error));
    } else {
        union { struct cmsghdr alignment; unsigned char data[CMSG_SPACE(sizeof(int))]; } control = {0};
        struct iovec io = { .iov_base=(void *)"ready", .iov_len=5 };
        struct msghdr reply = {0};
        reply.msg_iov=&io; reply.msg_iovlen=1;
        reply.msg_control=control.data; reply.msg_controllen=sizeof(control.data);
        struct cmsghdr *hdr=CMSG_FIRSTHDR(&reply);
        hdr->cmsg_level=SOL_SOCKET; hdr->cmsg_type=SCM_RIGHTS;
        hdr->cmsg_len=CMSG_LEN(sizeof(int));
        memcpy(CMSG_DATA(hdr),&fd,sizeof(fd));
        if (sendmsg(conn,&reply,0)==5 && (wire[5]&2)) {
            close(fd);
            alarm(0);
            holdDNS(conn);
            return;
        }
    }
    close(fd);
}

// Run only as the unprivileged builder. This validates the signed Go client
// and kernel peer credentials without installing a job or opening a tunnel.
static int selfTest(char *console) {
    char dir[]="/private/tmp/infin-probe-XXXXXXXX";
    if (geteuid()==0 || !mkdtemp(dir)) return 1;
    struct sockaddr_un addr={0};
    addr.sun_family=AF_UNIX;
    addr.sun_len=sizeof(addr);
    snprintf(addr.sun_path,sizeof(addr.sun_path),"%s/test",dir);
    int listener=socket(AF_UNIX,SOCK_STREAM,0), result=1;
    if (listener>=0 && fcntl(listener,F_SETFD,FD_CLOEXEC)>=0 &&
        !bind(listener,(struct sockaddr *)&addr,sizeof(addr)) && !listen(listener,1)) {
        pid_t pid;
        char *args[]={console,"--mac-tun-identity-check",addr.sun_path,NULL};
        char *env[]={"PATH=/usr/bin:/bin",NULL};
        if (!posix_spawn(&pid,console,NULL,NULL,args,env)) {
            struct pollfd item={.fd=listener,.events=POLLIN};
            if (poll(&item,1,5000)>0) {
                int conn=accept(listener,NULL,NULL);
                if (conn>=0) {
                    if (authorized(conn) && write(conn,"ok",2)==2) result=0;
                    close(conn);
                }
            }
            int status;
            if (waitpid(pid,&status,0)!=pid || !WIFEXITED(status) || WEXITSTATUS(status)) result=1;
        }
    }
    if (listener>=0) close(listener);
    unlink(addr.sun_path);
    rmdir(dir);
    return result;
}

int main(int argc,char **argv) {
    signal(SIGPIPE,SIG_IGN);
    if (argc==3 && !strcmp(argv[1],"--self-test")) return selfTest(argv[2]);
    if (geteuid()!=0 || argc!=1 || INFIN_OWNER==0) return 1;
    int *fds=NULL; size_t count=0;
    if (launch_activate_socket("Control",&fds,&count) || count!=1) return 1;
    int listener=fds[0];
    free(fds);
    if (fcntl(listener,F_SETFD,FD_CLOEXEC)<0) return 1;
    struct pollfd item={.fd=listener,.events=POLLIN};
    while (poll(&item,1,45000)>0 && (item.revents&POLLIN)) {
        int conn=accept(listener,NULL,NULL);
        if (conn<0) continue;
        struct timeval limit={.tv_sec=3};
        if (fcntl(conn,F_SETFD,FD_CLOEXEC)>=0 && fcntl(conn,F_SETFL,0)>=0 &&
            !setsockopt(conn,SOL_SOCKET,SO_RCVTIMEO,&limit,sizeof(limit)) &&
            !setsockopt(conn,SOL_SOCKET,SO_SNDTIMEO,&limit,sizeof(limit))) {
            alarm(10);
            request(conn);
            alarm(0);
        }
        close(conn);
    }
    close(listener);
    return 0;
}
#endif
