#pragma once

// The route callback only schedules a settled snapshot. It must never query
// IP Helper synchronously or block the system route-notification thread.
namespace linknotice {
enum class Kind { None, Switch, Fault, Proxy };
struct Event {
    Kind kind=Kind::None;
    wstring title, body;
    bool warning=false;
};
enum class Access { Unknown, Offline, Local, Portal, Connected, Route };
struct Path {
    Access access=Access::Unknown;
    unsigned long long adapter=0,gateway=0;
    unsigned type=0;
    bool operator==(const Path&)const=default;
};
inline wstring medium(const Path& p){
    if(p.type==71)return L"Wi-Fi";
    if(p.type==6)return L"以太网";
    if(p.type==243||p.type==244)return L"移动网络";
    return L"网络接口";
}
inline bool limited(Access a){return a==Access::Offline||a==Access::Local||a==Access::Portal;}

struct Monitor {
    Path current{},candidate{};
    ULONGLONG since=0, lastSwitch=0,lastBad=0,firstDrop=0,lastFlap=0;
    unsigned drops=0;
    int pid=0;
    long long generation=0;
    bool outage=false, proxyDown=false, crashed=false, controllerLost=false;
    // Startup establishes a baseline. An unknown OS status never clears an
    // outage. A brief route gap during Wi-Fi roaming does not mean offline.
    Event observe(Path p,ULONGLONG now){
        if(p.access==Access::Unknown){candidate={};return {};}
        if(current.access==Access::Unknown){current=p;candidate=p;outage=limited(p.access);return {};}
        if(p!=candidate){
            bool brief=limited(candidate.access)&&!limited(current.access)&&p==current&&now-since>=500;
            candidate=p;since=now;
            if(brief){
                if(!drops||now-firstDrop>30000){drops=0;firstDrop=now;}
                if(++drops>=3&&(!lastFlap||now-lastFlap>=60000)){
                    lastFlap=now;drops=0;
                    return {Kind::Fault,L"网络频繁波动",L"30 秒内检测到至少 3 次短暂的连接中断或受限。",true};
                }
            }
            return {};
        }
        if(p==current)return {};
        ULONGLONG settle=p.access==Access::Offline?2500:limited(p.access)?6500:1200;
        if(now-since<settle)return {};
        auto prev=current;
        current=p;
        if(limited(p.access)){
            proxyDown=false;
            if(outage && (prev.access==p.access||prev.access==Access::Offline))return {};
            outage=true;
            if(p.access==Access::Offline)return {Kind::Fault,L"网络不可用",L"Windows 未检测到可用的网络连接。请检查 Wi-Fi 或网线。",true};
            if(p.access==Access::Portal)return {Kind::Fault,L"网络访问受限",L"当前网络可能需要登录。请检查 Windows 网络提示。",true};
            return {Kind::Fault,L"互联网连接可能受限",L"Windows 仅检测到本地连接。请检查路由器或网络登录状态。",true};
        }
        if(outage){
            outage=false;
            if(p.access==Access::Connected)return {Kind::Fault,L"网络已恢复",L"Windows 已重新检测到互联网连接。"};
            return {Kind::Fault,L"网络接口已恢复",L"默认路由已恢复，互联网可用性尚未确认。"};
        }
        bool switched=p.adapter&&prev.adapter&&(prev.adapter!=p.adapter||prev.gateway!=p.gateway);
        if(!switched)return {};
        proxyDown=false;
        if(lastSwitch && now-lastSwitch<20000)return {};
        lastSwitch=now;
        auto a=medium(prev),b=medium(p);
        return {Kind::Switch,L"网络已改变",a!=b?L"首选连接已从 "+a+L" 切换到 "+b+L"。":prev.adapter!=p.adapter?L"Windows 已更换首选网络接口。":L"当前连接的默认网关已改变。"};
    }
    bool waiting()const{return candidate.access!=Access::Unknown&&candidate!=current;}
    Event proxy(const string& link,ULONGLONG now,int activePID=0,long long epoch=0){
        if(pid!=activePID||generation!=epoch){pid=activePID;generation=epoch;proxyDown=false;}
        if(link=="unknown")return {};
        if(link=="service"){
            if(controllerLost)return {};
            controllerLost=true;
            return {Kind::Proxy,L"本机服务已退出",L"无法继续监测代理。请打开 infin 刷新状态。",true};
        }
        controllerLost=false;
        if(link=="crash"){
            if(crashed)return {};
            crashed=true;proxyDown=false;
            return {Kind::Proxy,L"代理内核意外退出",L"请打开 infin 的运行日志，检查端口、路由和权限。",true};
        }
        crashed=false;
        if(link=="stopped"||outage){proxyDown=false;return {};}
        if(link=="ok"){
            if(!proxyDown)return {};
            proxyDown=false;
            return {Kind::Proxy,L"代理连接已恢复",L"已连续收到两次正常响应。"};
        }
        if(proxyDown||(lastBad&&now-lastBad<60000))return {};
        Event e{Kind::Proxy,L"代理连接异常",L"",true};
        if(link=="silent")e.body=L"多个站点连续出现异常，最近一次请求发出后 3 秒未收到响应。";
        else if(link=="connect")e.body=L"多个站点连续出现异常，最近一次无法通过所选线路建立连接。请检查节点。";
        else if(link=="gate")e.body=L"最近一次策略组检测未找到可用线路。请检查节点和测速地址。";
        else if(link=="closed")e.body=L"多个站点连续出现异常，最近一次连接在返回数据前已关闭。";
        else if(link=="slow"){e.title=L"代理线路波动";e.body=L"多个站点连续出现异常，最近一次线路握手超过 2 秒。";}
        else return {};
        proxyDown=true;lastBad=now;
        return e;
    }
};

// These IP Helper APIs are not declared by all MinGW SDKs. Use their Windows
// ABI when available and fall back to local route information on older builds.
struct Hint { int level,cost; BOOLEAN approaching,over,roaming; };
static_assert(sizeof(Hint)==12);
using HintCallback=void (WINAPI *)(PVOID,Hint);
using Subscribe=ULONG (WINAPI *)(HintCallback,PVOID,BOOLEAN,HANDLE*);
using ReadHint=ULONG (WINAPI *)(Hint*);
inline HANDLE subscribe(HintCallback cb,HWND hwnd){
    auto fn=reinterpret_cast<Subscribe>(GetProcAddress(GetModuleHandleW(L"iphlpapi.dll"),"NotifyNetworkConnectivityHintChange"));
    HANDLE h=nullptr;
    return fn&&fn(cb,hwnd,FALSE,&h)==NO_ERROR?h:nullptr;
}
inline Path snapshot(){
    static auto get=reinterpret_cast<ReadHint>(GetProcAddress(GetModuleHandleW(L"iphlpapi.dll"),"GetNetworkConnectivityHint"));
    Hint h{};
    if(!get||get(&h)!=NO_ERROR)h.level=0;
    Path best;
    // Prefer a physical gateway over a TUN route. Ignore IP renumbering,
    // transient IPv6 privacy addresses and unrelated virtual adapters.
    unsigned long long score=~0ULL;
    PMIB_IPFORWARD_TABLE2 t=nullptr;
    if(GetIpForwardTable2(AF_UNSPEC,&t)!=NO_ERROR)return {};
    for(ULONG i=0;i<t->NumEntries;++i){
        const auto& row=t->Table[i];
        if(row.DestinationPrefix.PrefixLength||!row.ValidLifetime||row.Loopback)continue;
        MIB_IF_ROW2 nic{};nic.InterfaceLuid=row.InterfaceLuid;
        if(GetIfEntry2(&nic)!=NO_ERROR||nic.OperStatus!=IfOperStatusUp||nic.Type==IF_TYPE_SOFTWARE_LOOPBACK)continue;
        MIB_IPINTERFACE_ROW ip{};ip.Family=row.DestinationPrefix.Prefix.si_family;ip.InterfaceLuid=row.InterfaceLuid;
        if(GetIpInterfaceEntry(&ip)!=NO_ERROR||!ip.Connected)continue;
        bool v4=ip.Family==AF_INET;
        unsigned long long rank=(nic.InterfaceAndOperStatusFlags.HardwareInterface?0ULL:1ULL<<40)
            +(v4?0ULL:1ULL<<36)+ip.Metric+row.Metric;
        if(rank>score||(rank==score&&nic.InterfaceLuid.Value>=best.adapter))continue;
        score=rank;
        best.adapter=nic.InterfaceLuid.Value;
        best.type=nic.Type;
        const BYTE* addr=v4?reinterpret_cast<const BYTE*>(&row.NextHop.Ipv4.sin_addr):reinterpret_cast<const BYTE*>(&row.NextHop.Ipv6.sin6_addr);
        best.gateway=0;
        for(int k=0;k<(v4?4:16);++k)best.gateway=(best.gateway^addr[k])*1099511628211ULL;
    }
    FreeMibTable(t);
    switch(h.level){
        case 1: best.access=Access::Offline;break;
        case 2: best.access=best.adapter?Access::Local:Access::Offline;break;
        case 3: best.access=Access::Connected;break;
        case 4: best.access=Access::Portal;break;
        default: best.access=best.adapter?Access::Route:Access::Offline;
    }
    return best;
}
}
