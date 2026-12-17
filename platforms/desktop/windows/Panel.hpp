#pragma once
#include "Bridge.hpp"
#include <objidl.h>
#include <gdiplus.h>
#include <cmath>
#include <map>
#include <set>
#include <utility>
using namespace Gdiplus;
constexpr DWORD ink=0x17263f, muted=0x65758f, blue=0x315ff1, aqua=0x00a982, canvas=0xf3f6fb, border=0xe1e7f1, white=0xffffff, navy=0x182438;
inline Color color(DWORD rgb,int alpha=255){return Color(BYTE(alpha),BYTE(rgb>>16),BYTE(rgb>>8),BYTE(rgb));}
inline wstring number(double n) {
    wchar_t buf[60];swprintf_s(buf,L"%.1f",n);return buf;
}
inline wstring speed(double n,bool rate=false){
    const wchar_t* units[]={L"B",L"KB",L"MB",L"GB",L"TB"};int k=0;
    while(n>=1024&&k<4){n/=1024;k++;}
    return (k==0?std::to_wstring((long long)n):number(n))+L" "+units[k]+(rate?L"/s":L"");
}
struct Hit{
    int id;
    RECT rc;
    bool contains(int x,int y) const {return x>=rc.left&&x<rc.right&&y>=rc.top&&y<rc.bottom;}
};
struct Canvas {
    Graphics g;
    int width,height;
    vector<Hit>& targets;
    int hover,key;
    float ratio;
    std::map<int,HFONT> fonts;
    ~Canvas(){for(auto& item:fonts) DeleteObject(item.second);}
    Canvas(HDC dc,int w,int h,float scale,vector<Hit>& hits,int over,int focus):
        g(dc),width(w),height(h),targets(hits),hover(over),key(focus),ratio(scale){
        g.SetPageUnit(UnitPixel);g.ScaleTransform(scale,scale);
        g.SetSmoothingMode(SmoothingModeAntiAlias);
        g.SetTextRenderingHint(TextRenderingHintClearTypeGridFit);
        g.Clear(color(canvas));targets.clear();
    }
    void text(const wstring& s,float x,float y,float w,float h,int size,DWORD c=ink,bool bold=false,int align=0,bool en=false) {
        if(w<2||h<2||s.empty())return;
        int k=size*4+bold+2*en;
        auto& f=fonts[k];
        if(!f)f=CreateFontW(-int(size*ratio+.5f),0,0,0,bold?FW_SEMIBOLD:FW_NORMAL,FALSE,FALSE,FALSE,
                DEFAULT_CHARSET,OUT_DEFAULT_PRECIS,CLIP_DEFAULT_PRECIS,CLEARTYPE_QUALITY,DEFAULT_PITCH,
                en?L"Segoe UI":L"Microsoft YaHei UI");
        auto px=[&](float v)->LONG{return LONG(v*ratio+.5f);};
        RECT r{px(x),px(y),px(x+w),px(y+h)};
        HDC d=g.GetHDC();
        auto old=SelectObject(d,f);
        SetBkMode(d,TRANSPARENT);
        SetTextColor(d,RGB((c>>16)&255,(c>>8)&255,c&255));
        DrawTextW(d,s.c_str(),int(s.size()),&r,DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS|DT_NOPREFIX|(align==1?DT_CENTER:align==2?DT_RIGHT:DT_LEFT));
        SelectObject(d,old);g.ReleaseHDC(d);
    }
    void rect(float x,float y,float w,float h,DWORD c,float radius=0,DWORD edge=0){
        SolidBrush fill(color(c)); if(w<=0||h<=0)return;
        if(radius<=0){g.FillRectangle(&fill,x,y,w,h);return;}
        float d=std::min({w,h,radius*2});
        GraphicsPath path;
        path.AddArc(x,y,d,d,180,90);path.AddArc(x+w-d,y,d,d,270,90);
        path.AddArc(x+w-d,y+h-d,d,d,0,90);path.AddArc(x,y+h-d,d,d,90,90);path.CloseFigure();
        g.FillPath(&fill,&path);
        if(edge){Pen line(color(edge),1);g.DrawPath(&line,&path);}
    }
    void line(float x,float y,float dx,float dy,DWORD c,float weight=1.5){
        Pen p(color(c),weight);p.SetStartCap(LineCapRound);p.SetEndCap(LineCapRound);
        g.DrawLine(&p,x,y,x+dx,y+dy);
    }
    void dot(float x,float y,float r,DWORD c){
        SolidBrush b(color(c));g.FillEllipse(&b,x-r,y-r,2*r,2*r);
    }
    void ring(float x,float y,float r,DWORD c,float size=1.5){
        Pen p(color(c),size);g.DrawEllipse(&p,x-r,y-r,2*r,2*r);
    }
    void symbol(int idx,int x,int y,DWORD c){
        auto bar=[&](int a,int b,int dx,int dy){line(x+a,y+b,dx,dy,c,1.6f);};
        Pen p(color(c),1.55f);
        switch(idx){
        case 0:
            for(int i:{-8,2})for(int j:{-8,2})g.DrawRectangle(&p,x+i,y+j,6,6);
            break;
        case 1:ring(x,y,8,c);g.DrawEllipse(&p,x-4,y-8,8,16);bar(-8,0,16,0);break;
        case 2:bar(-8,-3,8,-5);bar(0,-8,8,5);bar(-8,-3,8,5);bar(0,2,8,-5);bar(-8,3,8,5);bar(0,8,8,-5);break;
        case 3:bar(-4,0,8,-5);bar(-4,0,8,5);ring(x-6,y,2.5,c);ring(x+6,y-6,2.5,c);ring(x+6,y+6,2.5,c);break;
        case 4:bar(-9,0,4,0);bar(-5,0,3,-7);bar(-2,-7,4,14);bar(2,7,3,-7);bar(5,0,4,0);break;
        case 5:bar(-6,-5,12,0);bar(-6,0,8,0);bar(-6,5,12,0);for(int i:{-5,0,5})dot(x-9,y+i,1,c);break;
        case 6:for(int i:{-7,1}){g.DrawRectangle(&p,x-8,y+i,16,6);dot(x-4,y+i+3,1,c);}break;
        case 7:
            for(int i:{-5,0,5}){int r=i==0?3:-3;bar(-8,i,r+6,0);bar(r+2,i,6-r,0);ring(x+r,y+i,1.9,c,1.3f);}break;
        case 8:g.DrawRectangle(&p,x-7,y-8,14,16);bar(-3,-4,6,0);bar(-3,0,6,0);bar(-3,4,4,0);break;
        case 9:g.DrawRectangle(&p,x-8,y-5,16,12);bar(-7,-5,0,-3);bar(-7,-8,6,0);bar(-1,-8,3,3);break;
        case 10:ring(x,y-3,5,c);bar(-7,0,14,0);g.DrawRectangle(&p,x-7,y,14,8);dot(x,y+4,1.3f,c);break;
        case 11:g.DrawRectangle(&p,x-6,y-6,12,12);g.DrawRectangle(&p,x-2,y-2,4,4);
            for(int i:{-3,3}){bar(-9,i,3,0);bar(6,i,3,0);bar(i,-9,0,3);bar(i,6,0,3);}break;
        case 12:g.DrawArc(&p,x-7,y-7,14,14,35,288);bar(6,-8,0,6);bar(6,-2,-5,0);break;
        case 13:g.DrawArc(&p,x-7,y-7,14,14,-56,292);bar(0,-9,0,8);break;
        case 14:bar(-6,0,12,0);bar(0,-6,0,12);break;
        case 15:bar(-2,-4,4,4);bar(2,0,-4,4);break;
        case 16:case 17:{int d=idx==16?1:-1;bar(0,-6*d,0,12*d);bar(0,6*d,-5,-5*d);bar(0,6*d,5,-5*d);break;}
        case 18:bar(-6,0,4,4);bar(-2,4,8,-8);break;
        }
    }
    bool hot(int id)const{return hover==id||key==id;}
    void target(int id,int x,int y,int w,int h){
        targets.push_back({id,{x,y,x+w,y+h}});
        if(key==id){Pen p(color(0x85a6ff),1.5);p.SetDashStyle(DashStyleDot);g.DrawRectangle(&p,x+1,y+1,w-2,h-2);}
    }
    void button(int id,int x,int y,int w,const wstring& title,int icon=-1,bool main=false,int h=34,DWORD tint=blue){
        DWORD fg=main?white:tint;
        rect(x,y,w,h,main?(hot(id)?0x1b4ddd:blue):(hot(id)?0xeaf0fe:white),7,main?0:border);
        if(icon>=0)symbol(icon,x+(title.empty()?w/2:19),y+h/2,fg);
        int start=icon==-1?0:21;
        text(title,x+start,y,w-start,h,14,fg,true,1);
        target(id,x,y,w,h);
    }
};

// Only one chunk is outstanding. Indexes are discarded if the saved list or
// the running core changes. Results never select a node or edit the profile.
struct NodeTest {
    int first=0,until=0,limit=0,failed=0;
    bool all=false,cancelled=false,aborted=false;
    string kind;
    vector<int> order;
    ULONGLONG start=0;
    bool active()const{return first<limit;}
    bool transfer()const{return kind=="upload"||kind=="bandwidth";}
    bool contains(int index)const{
        for(int n=first;n<until;n++)if(order[n]==index)return true;
        return false;
    }
    bool more()const{return !cancelled&&until<limit;}
};

namespace connection_detail {
inline string field(const Json& obj,const char* key){
    auto it=obj.find(key);
    return it!=obj.end()&&it->is_string()?it->get<string>():string{};
}
inline const Json& metadata(const Json& row){
    static const Json empty;
    auto it=row.find("metadata");
    return it==row.end()?empty:*it;
}
// Render individual labels only. A rule from the private SOCKS dispatch
// includes its random auth_user and must not be copied into the interface.
inline wstring label(string value){
    if(value.empty())return {};
    if(value.size()>1024||value.find_first_of("@?\\")!=string::npos)return L"已隐藏";
    auto text=wide(value);
    int run=0;
    for(char& c:value){
        if(static_cast<unsigned char>(c)<32)return L"已隐藏";
        if(c>='A'&&c<='Z')c+='a'-'A';
        if((c>='a'&&c<='z')||(c>='0'&&c<='9')||c=='_'||c=='-'){
            if(++run>=32)return L"已隐藏";
        }else run=0;
    }
    for(auto hint:{"://","infin-","auth_user","authorization","token","password","passwd","secret","uuid","cookie","key=","key:","bearer "})
        if(value.find(hint)!=string::npos)return L"已隐藏";
    return text;
}
inline wstring destination(const Json& row){
    const auto& m=metadata(row);
    auto host=field(m,"host");
    if(host.empty())host=field(m,"destinationIP");
    if(host.empty())return L"—";
    auto port=field(m,"destinationPort");
    if(port.empty()||port.size()>5||port.find_first_not_of("0123456789")!=string::npos)return label(host);
    if(host.find(':')!=string::npos)host="["+host+"]";
    return label(host)+L":"+wide(port);
}
inline wstring rule(const Json& row){
    auto value=field(row,"rule");
    if(field(metadata(row),"type").find("/infin-")!=string::npos||value.find("auth_user")!=string::npos||
       value.find("infin-")!=string::npos)return L"内部转接";
    if(value=="final"||value=="FINAL")return L"FINAL · 未命中其他规则";
    return label(value);
}
inline wstring labels(const Json& row,const char* key,bool reverse=false){
    auto it=row.find(key);
    if(it==row.end()||!it->is_array())return {};
    wstring result;
    for(size_t i=0;i<it->size()&&i<48;i++){
        auto& entry=(*it)[reverse?it->size()-1-i:i];
        if(!entry.is_string()||entry.get_ref<const string&>().empty())continue;
        if(!result.empty())result+=reverse?L"  →  ":L" · ";
        result+=label(entry.get<string>());
    }
    return result;
}
}

struct View {
    Json states,stats,logs;
    bool lab=false,gateway=false,mesh=false,httpsDebug=false,live=false,ready=false,system=false,tun=false,smart=false,smartActive=false,available=false;
    int page=0,scroll=0,maxScroll=0,mode=0,port=2080;
    wstring version,picked,notice,smartGroup,recent,last,policyGroup,manualGroup,networkChoice;
    wstring finalTag,finalChoice,finalRecent;
    string finalKind;
    bool stalePolicy=false;
    int networkRule=0;
    std::set<wstring> smartMembers;
    string strategy;
    const wstring& controlledGroup()const{return manualGroup.empty()?policyGroup:manualGroup;}
    bool otherScope()const{return !scope.empty()&&scope!=controlledGroup();}
    bool scopedSmart()const{return smart&&!otherScope()&&!stalePolicy&&mode!=2;}
    bool resettable()const{return scopedSmart()&&smartActive&&live&&!stalePolicy;}
    bool managed()const{return strategy=="subnet"||strategy=="fallback"||strategy=="load-balance"||strategy=="urltest";}
    bool inspectOnly()const{return mode==2||stalePolicy||otherScope()||managed()||!manualGroup.empty();}
    bool canPick(const wstring& node)const{
        return !inspectOnly()&&(!smart||(resettable()&&!smartGroup.empty()&&smartMembers.contains(node)));
    }
    wstring policy()const{
        if(strategy=="subnet")return policyGroup.empty()?L"按网络选择":L"按网络 · "+policyGroup;
        if(strategy=="urltest")return L"自动优选";
        if(strategy=="fallback")return L"故障转移";
        if(strategy=="load-balance")return L"负载均衡";
        if(smart)return smartGroup.empty()||smartGroup==L"PROXY"||smartGroup==L"Smart"?L"Smart":L"Smart · "+smartGroup;
        if(!manualGroup.empty())return L"手选 · "+manualGroup;
        return picked==L"AUTO"?L"自动测速":L"手动选择";
    }
    wstring networkTarget()const{
        if(!live)return L"未启动";
        if(stalePolicy)return L"请应用配置";
        if(networkChoice.empty())return L"等待读取";
        return networkChoice;
    }
    bool distinctFinal()const{return mode==0&&!finalTag.empty()&&finalTag!=L"PROXY";}
    wstring proxyChoice()const{
        if(mode==2)return L"直连时停用";
        if(stalePolicy)return L"待核对";
        if(smart&&smartActive&&live&&!picked.empty())return smartGroup+L" → "+picked;
        if(strategy=="subnet"&&live&&!networkChoice.empty())return policyGroup+L" → "+networkChoice;
        if(!manualGroup.empty())return picked.empty()?manualGroup:manualGroup+L" → "+picked;
        if(managed()||smart||picked==L"AUTO")return policy();
        return picked.empty()?L"暂未选择":picked;
    }
    wstring nodeHint()const{
        if(mode==2)return L"直连模式 · 代理停用";
        if(stalePolicy)return L"运行策略待核对";
        if(otherScope())return L"仅筛选测速范围";
        if(!manualGroup.empty())return L"组内手选 · "+manualGroup;
        if(managed())return proxyChoice();
        if(distinctFinal())return L"仅调整 PROXY · 兜底 "+finalTag;
        return live?L"延迟测试 · gstatic":L"无需启动代理";
    }
    wstring finalPath()const{
        if(stalePolicy)return L"待核对 · "+finalTag;
        if(finalTag==L"DIRECT")return L"本地直连";
        if(finalTag==L"REJECT")return L"拒绝连接";
        if(live&&!stalePolicy&&!finalChoice.empty())return finalTag+L" → "+finalChoice;
        if(finalKind=="smart"){
            if(live&&!stalePolicy&&!finalRecent.empty())return finalTag+L" · 近期常用 "+finalRecent;
            return finalTag+L" · Smart";
        }
        if(finalKind=="subnet")return finalTag+L" · 按网络选择";
        return finalTag;
    }
    wstring overviewSelection()const{
        if(mode==2)return L"直连模式 · 流量从本机发出";
        if(distinctFinal()&&!stalePolicy)return (live?L"未命中规则  ":L"配置兜底  ")+finalPath();
        if(stalePolicy)return L"运行策略与配置不一致或暂时不可读";
        if(strategy=="subnet")return policy()+L" → "+networkTarget();
        if(managed())return L"默认策略  "+policy();
        if(smart)return policy()+L"  ·  "+smartStatus();
        if(picked==L"AUTO")return L"自动测速选路";
        if(picked.empty())return L"请在策略组中核对默认出口";
        return (live?L"默认节点  ":L"配置默认  ")+picked;
    }
    wstring smartStatus()const{
        if(mode==2)return L"直连模式 · 未使用代理";
        if(stalePolicy)return L"运行策略待核对";
        if(!live)return L"自动选路 · 未启动";
        if(!smartActive)return L"配置尚未生效";
        if(!picked.empty())return L"已固定  "+picked;
        return recent.empty()?L"自动选路 · 暂无成功样本":L"自动选路 · 近期常用  "+recent;
    }
    vector<wstring> nodes,profiles;
    vector<int> visibleNodes;
    std::map<wstring,wstring> delays,rates,warmDelays,udp,uploads,stages,measured;
    std::map<wstring,int> latency;
    std::map<wstring,wstring> types;
    string network,nodeRevision;
    wstring search,scope;
    std::map<wstring,std::set<wstring>> scopes;
    int pid=0,downMiB=4,upMiB=4,streams=1,seconds=20,budget=64;
    bool byDelay=false;
    void filterNodes(){
        visibleNodes.clear();
        for(int i=0;i<int(nodes.size());i++){
            const auto& name=nodes[i];
            if(!scope.empty()&&scopes.contains(scope)&&!scopes.at(scope).contains(name))continue;
            if(!search.empty()){
                auto full=name+L" "+types[name];
                if(FindNLSStringEx(LOCALE_NAME_INVARIANT,FIND_FROMSTART|NORM_IGNORECASE,full.c_str(),-1,search.c_str(),-1,nullptr,nullptr,nullptr,0)<0)continue;
            }
            visibleNodes.push_back(i);
        }
        if(byDelay){
            auto rank=[&](int i){auto it=latency.find(nodes[i]);return it==latency.end()?INT_MAX:it->second;};
            std::stable_sort(visibleNodes.begin(),visibleNodes.end(),[&](int a,int b){return rank(a)<rank(b);});
        }
    }
    std::map<wstring,wstring>& results(const string& kind){
        return kind=="upload"?uploads:kind=="bandwidth"?rates:kind=="udp"?udp:delays;
    }
    string expanded;
    string rowId(int index)const{
        return index>=0&&stats.is_array()&&size_t(index)<stats.size()
            ?connection_detail::field(stats[index],"id"):string{};
    }
    int expandedIndex()const{
        if(!expanded.empty()&&stats.is_array()){
            for(int i=0;i<int(stats.size());i++)if(rowId(i)==expanded)return i;
        }
        return -1;
    }
    NodeTest test;
    wstring testInfo;
    void clearMeasurements(){
        delays.clear();rates.clear();warmDelays.clear();udp.clear();uploads.clear();latency.clear();
        stages.clear();measured.clear();test={};testInfo.clear();filterNodes();
    }
    void finishMeasurement(Reply& r){
        if(!test.active())return;
        if(test.aborted||!r.problem.empty()||!r.result.is_object()){
            testInfo=L"已完成 "+std::to_wstring(test.first)+L" 项";
            if(test.aborted)r.problem.clear();
            test={};filterNodes();return;
        }
        auto& values=results(test.kind);
        const bool speed=test.transfer();
        for(int i=test.first;i<test.until;i++){
            const auto& name=nodes.at(test.order.at(i));
            const Json *row=nullptr;
            auto list=r.result.find("results");
            if(list!=r.result.end()&&list->is_array()&&size_t(i-test.first)<list->size()){
                const auto& entry=(*list)[i-test.first];
                if(entry.is_object()&&entry.value("name","")==utf(name))row=&entry;
            }
            if(!row){values[name]=L"";test.failed++;continue;}
            SYSTEMTIME time{};GetLocalTime(&time);
            wchar_t stamp[16];swprintf_s(stamp,L"%02u:%02u:%02u",time.wHour,time.wMinute,time.wSecond);
            measured[name]=stamp;
            if(test.kind=="udp"){
                auto code=row->value("udp","");
                if(code=="ok")values[name]=std::to_wstring(row->value("udpMs",0))+L" ms";
                else{values[name]=code=="unsupported"?L"不支持":code=="timeout"?L"无回包":L"失败";test.failed++;}
                continue;
            }
            if(!speed){warmDelays.erase(name);latency.erase(name);stages.erase(name);}
            const char* key=speed?"bps":"delay";
            auto value=!row->contains("error")&&row->contains(key)&&(*row)[key].is_number()?(*row)[key].get<double>():-1.;
            if(value<0||!std::isfinite(value)||(speed&&value==0)){
                values[name]=L"";
                test.failed++;
                if(row->value("error","").find("限流")!=string::npos)r.problem=L"测速站限流，请稍后重试。";
            }else if(speed){
                wchar_t label[60];
                swprintf_s(label,L"%.2f",value/1048576.);
                values[name]=value<5243?L"< 0.01":label;
            }else{
                values[name]=std::to_wstring(int(value))+L" ms";
                latency[name]=int(value);
                auto warm=row->find("warmDelay");
                if(warm!=row->end()&&warm->is_number_integer()&&warm->get<int>()>=0)warmDelays[name]=std::to_wstring(warm->get<int>())+L" ms";
                if(auto x=row->find("stages");x!=row->end()&&x->is_object()){
                    const auto reason=x->value("reuse","");
                    auto ms=[&](const char* key){return std::to_wstring(x->value(key,0))+L" ms";};
                    stages[name]=L"通道 "+ms("connectMs")+L" · TLS "+ms("tlsMs")+L" · 等待 "+ms("waitMs")
                        +(reason=="ok"?L" · 复用 "+warmDelays[name]:reason=="closed"?L" · 服务端关闭":reason=="status"?L" · 复用响应异常":reason=="timeout"?L" · 复用超时":L" · 复用断开");
                }
            }
        }
        test.first=test.until;
        if(test.cancelled||!test.active()||r.summary.is_null()||!r.problem.empty()){
            if(test.all)testInfo=L"通过 "+std::to_wstring(test.first-test.failed)+L" / "+std::to_wstring(test.first)
                +(test.first<test.limit?L" · 已停止":L"");
            else testInfo=test.failed?L"未通过，点击重试":L"点击结果可重测";
            test={};filterNodes();
        }
    }
    std::array<double,60> down{},up{};
    double received=0,sent=0; ULONGLONG updated=0;
    int count=0;
    bool busy=true,editing=false,background=false,needsApply=false;
    void update(Reply &r) {
        if(r.kind!="poll"&&!r.measurement())busy=false;
        if(!r.summary.is_null()){
            auto& s=r.summary;
            bool wasLive=live;
            mesh=s.value("mesh",false);httpsDebug=s.value("httpsDebug",false);
            lab=s.value("lab",false);gateway=s.value("gateway",false);live=s.value("running",false);ready=s.value("ready",false);system=s.value("system",false);
            strategy=s.value("strategy","");smart=s.value("smart",false);tun=s.value("tun",false);available=s.value("available",false);
            mode=std::clamp(s.value("mode",0),0,2);
            version=wide(s.value("version",""));picked=wide(s.value("picked",""));
            policyGroup=wide(s.value("policyGroup",""));
            manualGroup=wide(s.value("manualGroup",""));
            finalTag=wide(s.value("finalTag",""));finalKind=s.value("finalKind","");
            finalChoice=wide(s.value("finalChoice",""));finalRecent=wide(s.value("finalRecent",""));
            networkChoice=wide(s.value("networkChoice",""));networkRule=s.value("networkRule",0);
            stalePolicy=s.value("stalePolicy",false);
            smartGroup=wide(s.value("smartGroup",""));smartActive=s.value("smartActive",false);
            recent=wide(s.value("recent",""));last=wide(s.value("last",""));
            smartMembers.clear();
            for(auto& k:s["smartMembers"])if(k.is_string())smartMembers.insert(wide(k.get<string>()));
            port=s.value("port",2080);if(!port)port=2080;
            auto oldNodes=std::move(nodes),oldProfiles=std::move(profiles);
            nodes.clear();profiles.clear();
            for(auto& k:s["nodes"])if(k.is_string())nodes.push_back(wide(k.get<string>()));
            for(auto& k:s["profiles"])if(k.is_string())profiles.push_back(wide(k.get<string>()));
            std::map<wstring,std::set<wstring>> latestScopes;
            if(s.contains("nodeScopes")&&s["nodeScopes"].is_object())
                for(const auto& [k,v]:s["nodeScopes"].items()){
                    auto label=wide(k);
                    if(label.empty()||!v.is_array())continue;
                    for(const auto& name:v)if(name.is_string())latestScopes[label].insert(wide(name.get<string>()));
                }
            const bool changedScopes=latestScopes!=scopes;
            scopes=std::move(latestScopes);
            if(!scopes.contains(scope))scope.clear();
            auto prior=network,oldRevision=nodeRevision;
            const int oldPid=pid;
            network=s.value("network","");nodeRevision=s.value("nodeRev","");pid=s.value("pid",0);
            downMiB=s.value("probe_down",4);upMiB=s.value("probe_up",4);streams=s.value("probe_streams",1);
            seconds=s.value("probe_seconds",20);budget=s.value("probe_budget",64);
            if(changedScopes||oldNodes!=nodes||oldProfiles!=profiles||wasLive!=live||r.kind=="update"||r.kind=="rollback"||r.kind=="bundled"||oldRevision!=nodeRevision||prior!=network||pid!=oldPid){
                bool invalidated=test.active();
                types.clear();
                if(s.contains("nodeTypes")&&s["nodeTypes"].is_object())
                    for(auto& name:nodes)types[name]=wide(s["nodeTypes"].value(utf(name),""));
                clearMeasurements();
                if(invalidated)r.problem=L"网络、订阅或内核变更，旧测速结果已丢弃。";
            }
            if(!live||!wasLive){received=sent=0;updated=0;up.fill(0);down.fill(0);count=0;stats=nullptr;}
        }
        if(r.measurement())finishMeasurement(r);

        if(page==8&&r.result.is_object()&&r.result.contains("lines"))logs=r.result["lines"];
        if(live&&!r.traffic.is_null()){
            Json &t=r.traffic;
            double d=t.value("downloadTotal",0.),u=t.value("uploadTotal",0.);
            count=t.value("count",t.contains("connections")?int(t["connections"].size()):0);
            ULONGLONG now=GetTickCount64();
            if(!updated||now-updated>650){
                std::rotate(down.begin(),down.begin()+1,down.end());std::rotate(up.begin(),up.begin()+1,up.end());
                double dt=std::max(.001,(now-updated)/1000.);
                down.back()=updated?std::max(0.,(d-received)/dt):0;
                up.back()=updated?std::max(0.,(u-sent)/dt):0;
                updated=now;received=d;sent=u;
            }
            if(page==4&&r.page==4)stats=std::move(t["connections"]);
        }
    }
};
enum ActionId { Run=40,Refresh,Proxy,Edit,Import,Manage,SmartReset,Backup,Select,Net,Mode,Help,Roll,Update,Quit,Hide,TestAll,StopTests,StopQueue,SortNodes,CollapseRow,Bundled,ScopeNodes,BatchOptions,FinalRoute,ProxyRoute,Pick=10000,Test=10000000,Download=20000000,Udp=23000000,Upload=26000000,ConnectionRow=30000000 };
constexpr int navWidth=180;
inline constexpr const wchar_t* titles[]={L"概览",L"代理节点",L"订阅管理",L"策略组",L"连接",L"路由规则",L"DNS",L"网络设置",L"运行日志",L"配置文件",L"安全与备份",L"内核管理"};
inline int drawConnectionDetails(Canvas& c,const View& v,const Json& row,int L,int R){
    using namespace connection_detail;
    vector<std::pair<wstring,wstring>> details;
    auto add=[&](const wchar_t* key,const wstring& value){if(!value.empty())details.emplace_back(key,value);};
    add(L"命中规则",rule(row));
    // sing-box returns the endpoint first. A Smart hop may end at the
    // relay itself. Never infer its physical exit from a different flow.
    add(L"出站链",labels(row,"chains",true));
    auto chain=row.find("chains");
    if(chain!=row.end()&&chain->is_array()&&!chain->empty()&&chain->front().is_string()){
        auto terminal=chain->front().get<string>();
        if(std::find(v.nodes.begin(),v.nodes.end(),wide(terminal))!=v.nodes.end())add(L"出站节点",label(terminal));
    }
    if(auto d=row.find("decision");d!=row.end()&&d->is_object()){
        auto node=field(*d,"winner");
        if(d->value("multiple",false))add(L"策略出口",L"同一 UDP 会话有多个目标");
        else if(!node.empty())add(L"实际出口",label(node)+L"  ·  已按连接编号核对");
        if(d->contains("attempts")&&(*d)["attempts"].is_array()&&(*d)["attempts"].size()>1)
            add(L"建连尝试",std::to_wstring((*d)["attempts"].size())+L" 次，详见时间线");
    }
    if(auto t=row.find("timeline");t!=row.end()&&t->is_object()){
        auto us=[&](const char* k)->long long{auto i=t->find(k);return i!=t->end()&&i->is_number()?i->get<long long>():0LL;};
        auto ms=[&](long long v)->wstring{return v<=0?L"未观测":v<1000?L"＜1 ms":std::to_wstring((v+500)/1000)+L" ms";};
        auto diff=[&](const char* to,const char* from){return ms(us(from)>0?us(to)-us(from):0);};
        add(L"阶段用时",L"DNS "+ms(us("dnsUs"))+L"  ·  建连 "+diff("connectedUs","routeUs")+L"  ·  首包 "+diff("receivedUs","sentUs"));
        if(t->value("failed",false))add(L"连接状态",L"建立出站通道失败");
    }
    add(L"标签",labels(row,"tags"));
    if(details.empty())add(L"连接详情",L"内核未提供命中规则或出站链");
    int height=58+int(details.size())*24,y=c.height-35-height;
    c.rect(L+13,y,R-L-26,height,0xf4f7ff,9,0xdbe5fa);
    c.text(destination(row),L+27,y+6,R-L-147,32,14,ink,true);
    c.button(CollapseRow,R-99,y+7,71,L"收起",-1,false,28);
    int next=y+43;
    for(auto& [caption,value]:details){
        c.text(caption,L+27,next,76,24,13,muted);
        c.text(value,L+106,next,R-L-136,24,13,ink);
        next+=24;
    }
    return y-10;
}
inline void drawPanel(Canvas& c,View& v, HICON logo){
    int W=c.width,H=c.height,L=navWidth+21,R=W-21,content=R-L;
    int right=std::clamp(content*35/100,244,320),left=content-right-16,x=R-right;
    c.rect(0,0,navWidth,H,navy);
    if(logo){
        Bitmap mark(logo); c.g.DrawImage(&mark,20,19,37,37);
    }
    c.text(L"infin",66,9,110,53,28,white,true,0,true);
    int row=std::clamp((H-180)/11,36,44),pos=80;
    for(int item:{0,1,2,3,4,5,6,7,8,9,10}) {
        if(item==5||item==9){c.line(22,pos+5,136,0,0x334259,1);pos+=16;}
        bool sel=v.page==item;
        if(sel||c.hot(item))c.rect(11,pos,158,row-4,sel?blue:0x263955,8);
        auto fg=sel?white:0xc4d2e7;
        c.symbol(item,32,pos+(row-4)/2,fg);
        c.text(titles[item],54,pos,104,row-4,14,fg,sel);
        c.target(item,11,pos,158,row-4);pos+=row;
    }
    if(c.hot(11)||v.page==11)c.rect(11,H-60,158,50,v.page==11?blue:0x263955,8);
    c.symbol(11,31,H-36,0xc2cfe1);c.text(L"内核管理",54,H-58,120,24,14,white);
    c.text(v.version.empty()?L"sing-box":L"sing-box  "+v.version,54,H-36,126,21,12,v.page==11?0xe2ecff:0x9cb4da,false,0,true);
    c.target(11,11,H-60,158,50);
    if(v.editing){
        c.text(titles[v.page],L,0,content,62,18,ink,true);
        c.text(L"加载中…",L,62,content,42,14,muted);
        return;
    }
    c.rect(navWidth,0,W-navWidth,62,white);
    c.line(navWidth,62,W-navWidth,0,border,1);
    c.text(titles[v.page],L,0,126,62,18,ink,true);
    int statusX=L+(v.page==0||v.page==4?68:105);
    c.dot(statusX,31,4,v.live?aqua:0x95a5bc);
    c.text(v.background?L"刷新来源中":v.busy?L"处理中…":v.needsApply&&v.live?L"有更改待应用":v.mesh&&v.httpsDebug?L"跨网 · HTTPS":v.httpsDebug?L"HTTPS 调试":v.mesh?L"跨网接入":v.lab&&v.gateway?L"调试 · 接入":v.lab?L"调试中":v.gateway?L"接入中":v.live?L"运行中":v.available?L"已停止":L"服务未就绪",
           statusX+10,0,135,62,13,v.live?0x078864:muted);
    if(v.page==1&&!v.nodes.empty()){
        c.rect(L+192,14,content-470,34,white,6,border);
        c.text(L"搜索",L+201,14,32,34,13,muted);
        c.button(SortNodes,R-270,14,111,v.byDelay?L"恢复顺序":L"按延迟排序");
    }
    const bool primary=v.live||v.ready||v.page==4||v.page==8;
    c.button(Refresh,R-(primary?149:35),14,35,L"",12);
    if(primary)c.button(Run,R-105,14,105,v.live?L"停止":v.ready?L"启动":L"添加订阅",(!v.live&&!v.ready)?14:13,true);
    int y=82;
    if(!v.notice.empty()){
        c.rect(L,y,content,36,0xfff2df,7);c.text(v.notice,L+13,y,content-26,36,13,0x985619);
        y+=48;
    }
    if(v.page==0) {
        int top=std::clamp((H-y)*57/100,224,346);
        c.rect(L,y,left,top,white,11,border);
        c.text(L"实时流量",L+18,y+11,140,32,16,ink,true);
        c.text(L"连接详情  ›",L+left-113,y+10,95,32,13,blue,false,2);
        c.target(4,L+left-118,y+8,109,37);
        int gap=(left-38)/3;
        for(int i=0;i<3;i++){
            int col=L+18+gap*i;
            auto fg=i==0?blue:i==1?aqua:muted;
            c.symbol(i==0?16:i==1?17:4,col+7,y+66,fg);
            c.text(i==0?L"下载":i==1?L"上传":L"连接",col+21,y+53,70,26,13,fg);
            c.text(!v.live?L"—":i==2?std::to_wstring(v.count):speed(i?v.up.back():v.down.back(),true),
                   col,y+74,gap,33,left<470?16:20,ink,true,0,true);
        }
        int graphX=L+19,graphW=left-38,graphY=y+119,graphH=top-171;
        for(int i=0;i<4;i++)c.line(graphX,graphY+i*graphH/3,graphW,0,0xe7edf8,1);
        if(!v.live)c.text(L"启动后显示实时流量",graphX,graphY,graphW,graphH,13,0x8192ac,false,1);
        else{
            double maxRate=1024;
            for(auto& arr:{v.up,v.down})for(auto val:arr)maxRate=std::max(maxRate,val);
            for(int i=0;i<2;i++){
                auto& arr=i?v.up:v.down;
                PointF points[60];
                for(int j=0;j<60;j++)points[j]=PointF(graphX+float(j)*graphW/59,graphY+graphH-float(arr[j]/maxRate)*graphH);
                Pen pen(color(i?aqua:blue),1.8f);c.g.DrawLines(&pen,points,60);
            }
        }
        c.text(L"累计下载   "+speed(v.received),graphX,y+top-42,graphW/2,33,12,muted);
        c.text(L"累计上传   "+speed(v.sent),graphX+graphW/2,y+top-42,graphW/2,33,12,muted);
        int sub=y+top+16,subH=H-21-sub;
        c.rect(L,sub,left,subH,white,11,border);
        c.text(L"订阅与节点",L+18,sub+10,134,32,16,ink,true);
        if(!v.nodes.empty()){
            c.text(std::to_wstring(v.profiles.size())+L" 个订阅  ·  "+std::to_wstring(v.nodes.size())+L" 个节点",L+left-217,sub+9,196,34,13,muted,false,2);
            c.text(v.profiles.empty()?L"当前方案":v.profiles.front(),L+19,sub+52,left-34,27,16,ink,true);
            c.text(v.overviewSelection(),L+19,sub+80,left-39,25,14,muted);
            c.button(Select,L+19,sub+std::min(121,subH-48),100,L"查看节点",-1,true);
            c.button(Manage,L+130,sub+std::min(121,subH-48),100,L"管理订阅");
        }else{
            c.rect(L+18,sub+53,44,44,0xecf2ff,11);c.symbol(2,L+40,sub+75,blue);
            c.text(L"添加第一个订阅",L+75,sub+46,left-85,29,16,ink,true);
            c.text(L"支持订阅地址、节点链接和配置文件",L+75,sub+74,left-85,23,13,muted);
            int btnY=sub+std::min(115,subH-45);
            c.button(Import,L+75,btnY,114,L"导入订阅",14,true);
            c.button(Backup,L+200,btnY,108,L"恢复备份");
        }
        if(subH>230){
            c.line(L+18,sub+subH-49,left-36,0,border,1);
            c.text(L"Ctrl + O  导入订阅        Ctrl + 2  查看节点",L+19,sub+subH-46,left-39,42,12,muted);
        }
        int tH=std::clamp((H-y-38)/2,202,278);
        auto field=[&](int id,int sym,int yy,int hh,const wstring& k,const wstring& val,bool toggle=false,bool checked=false){
            if(c.hot(id))c.rect(x+9,yy+1,right-18,hh-2,0xf1f6fe,6);
            c.symbol(sym,x+24,yy+hh/2,muted);
            c.text(k,x+42,yy,79,hh,14);
            if(toggle){
                c.rect(R-53,yy+hh/2-10,36,20,checked?blue:0xc5d0e0,10);
                c.dot(R-(checked?27:43),yy+hh/2,7,white);
            }else{
                c.text(val,x+117,yy,right-153,hh,13,muted,false,2);
                c.symbol(15,R-21,yy+hh/2,0x8b99b3);
            }
            c.target(id,x+9,yy,right-18,hh);
        };
        c.rect(x,y,right,tH,white,11,border);
        c.text(L"代理模式",x+17,y+11,right-35,32,16,ink,true);
        int size=(right-34)/3;
        c.rect(x+15,y+54,right-30,37,0xf1f4f9,8);
        for(int i=0;i<3;i++){
            int xx=x+17+i*size;
            if(v.mode==i)c.rect(xx,y+56,size,33,white,6,border);
            c.text(i==0?L"规则":i==1?L"全局":L"直连",xx,y+56,size,33,14,v.mode==i?blue:ink,v.mode==i,1);
            c.target(Mode+i+200,xx,y+54,size,37);
        }
        int step=(tH-108)/3;
        field(v.distinctFinal()?FinalRoute:ProxyRoute,3,y+100,step,v.distinctFinal()?L"未命中规则":L"默认策略",
              v.mode==2?L"本地直连":v.distinctFinal()?v.finalPath():v.policy());
        if(v.distinctFinal()||v.mode==2){
            field(ProxyRoute,3,y+100+step,step,L"PROXY 选择",v.proxyChoice());
        }else if(v.strategy=="subnet"){
            field(ProxyRoute,3,y+100+step,step,v.networkRule<0?L"临时固定":v.networkRule>0?L"网络命中":L"网络出口",v.networkTarget());
        }else if(v.stalePolicy)field(ProxyRoute,3,y+100+step,step,L"运行策略",L"待核对");
        else if(v.smart){
            field(Select,1,y+100+step,step,v.picked.empty()?L"近期常用":L"已固定",
                  !v.picked.empty()?v.picked:!v.live?L"未启动":!v.smartActive?L"未生效":v.recent.empty()?L"暂无样本":v.recent);
        }else field(Select,1,y+100+step,step,L"代理节点",v.picked==L"AUTO"?L"自动测速":v.picked.empty()?(v.managed()?L"自动选择":L"选择节点"):v.picked);
        field(5,5,y+100+step*2,step,L"路由规则",L"管理");
        int sy=y+tH+16,bH=H-sy-21;
        c.rect(x,sy,right,bH,white,11,border);
        c.text(L"网络设置",x+17,sy+11,120,32,16,ink,true);
        int pitch=std::clamp((bH-55)/4,32,53);
        field(Proxy,1,sy+48,pitch,L"系统代理",L"",true,v.system);
        field(Net,4,sy+48+pitch,pitch,L"TUN 模式",v.tun?L"已启用":L"关闭");
        field(7,7,sy+48+pitch*2,pitch,L"混合端口",std::to_wstring(v.port));
        field(6,6,sy+48+pitch*3,pitch,L"DNS",L"管理");
    }else{
        c.rect(L,y,content,H-y-21,white,11,border);
        int step=v.page==1?58:42;
        int rows=v.page==1?(int)v.visibleNodes.size():v.page==4?(int)v.stats.size():(int)v.logs.size();
        c.text(v.page==1?L"节点列表  ·  "+std::to_wstring(rows):v.page==4?L"当前连接  ·  "+std::to_wstring(rows):L"本机服务日志",L+19,y+13,v.page==1?130:content-260,34,16,ink,true);
        if(v.page==1&&!v.nodes.empty()){
            bool canReset=v.resettable();
            bool scopeLink=v.inspectOnly()||v.smart;
            if(canReset||scopeLink)c.button(SmartReset,R-347,y+13,86,canReset?L"恢复自动":L"查看策略");
            wstring hint=v.testInfo;
            if(v.test.aborted)hint=L"正在取消…";
            else if(v.test.active())hint=L"进度 "+std::to_wstring(v.test.first)+L"/"+std::to_wstring(v.test.limit)
                +L" · "+std::to_wstring((GetTickCount64()-v.test.start)/1000)+L" 秒";
            if(hint.empty())hint=v.nodeHint();
            c.text(hint,L+153,y+13,std::max(0,content-((canReset||scopeLink)?504:412)),34,13,muted);
            if(v.test.active())c.button(StopTests,R-231,y+13,101,L"立即取消");
            else {c.button(TestAll,R-253,y+13,86,L"批量延迟");c.button(BatchOptions,R-161,y+13,35,L"⋯");}
            c.text(v.network.empty()?L"网络未识别":L"网络 "+wide(v.network.substr(0,6)),L+19,y+50,120,26,12,muted);
            if(v.test.more())c.button(StopQueue,L+139,y+48,100,L"停止后续",-1,false,29);
            else if(!v.scopes.empty())c.button(ScopeNodes,L+133,y+48,std::min(194,content-508),v.scope.empty()?L"全部节点  ▾":v.scope+L"  ▾",-1,false,28);
            else c.text(L"DNS 由代理处理",L+137,y+50,content-508,26,12,muted);
            for(int j=0;j<4;j++){
                const wchar_t* headings[]={L"首响",L"UDP 应答",L"↓ MiB/s",L"↑ MiB/s"};
                c.text(headings[j],R-367+j*89,y+50,84,26,12,muted,true,1);
            }
        }
        c.button(Manage,R-120,y+13,102,v.page==1?L"管理与设置":v.page==4?L"历史与统计":L"详细信息");
        if(v.page==1&&!v.nodes.empty())y+=31;
        if(v.page==4&&rows)c.text(L"选择连接，查看命中规则和出站链",L+155,y+13,content-295,34,13,muted);
        if(v.page==1&&v.smart){
            auto line=v.otherScope()?v.scope+L" · 点节点查看本组策略":v.policy()+L"  ·  "+v.smartStatus();
            c.text(line,L+19,y+48,content-245,26,13,blue,true);
            if(v.scopedSmart())c.text(L"近 5 分钟 · 按成功样本统计",R-217,y+48,198,26,12,muted,false,2);
            y+=29;
        }
        y+=58;
        int bottom=H-29,expanded=-1;
        if(v.page==4){
            expanded=v.expandedIndex();
            if(expanded<0)v.expanded.clear();
            else bottom=drawConnectionDetails(c,v,v.stats[expanded],L,R);
        }
        int visible=std::max(1,(bottom-y)/step);
        v.maxScroll=std::max(0,rows-visible);
        v.scroll=std::clamp(v.scroll,0,v.maxScroll);
        if(!rows){
            c.text(v.page==1?(!v.nodes.empty()?L"没有匹配的节点":L"暂无可用节点"):v.page==4?L"暂无活跃连接":L"暂无日志",L,y,content,140,15,muted,false,1);
            if(v.page==1&&v.nodes.empty())c.button(Import,L+(content-114)/2,y+99,114,L"导入订阅",14,true);
        }
        if(v.maxScroll)c.rect(R-8,y+float(v.scroll)/rows*(visible*step),4,float(visible)/rows*(visible*step),0xc2cfe0,2);
        for(int i=v.scroll;i<std::min(rows,v.scroll+visible);i++){
            c.line(L+18,y,content-36,0,border,1);
            if(v.page==1){
                const int index=v.visibleNodes.at(i);
                const auto& name=v.nodes.at(index);
                bool sel=v.mode!=2&&!v.otherScope()&&!v.stalePolicy&&name==v.picked,member=v.smartMembers.contains(name);
                bool frequent=v.scopedSmart()&&name==v.recent,latest=v.scopedSmart()&&name==v.last;
                if(c.hot(Pick+index))c.rect(L+12,y+4,content-387,step-8,0xf4f7fc,6);
                if(sel){c.dot(L+32,y+29,10,blue);c.symbol(18,L+32,y+29,white);}
                else if(frequent){c.ring(L+32,y+29,9,aqua);c.dot(L+32,y+29,5,aqua);}
                else if(v.scopedSmart()&&!member)c.symbol(15,L+32,y+29,muted);
                else c.ring(L+32,y+29,8,0xb1c1d7);
                wstring note=v.types[name];
                if(v.scopedSmart()){
                    if(sel)note+=L" · 已固定";
                    else if(!member)note+=L" · 组外节点";
                    if(frequent)note+=L" · 近期常用";
                    if(latest)note+=L" · 最近成功";
                }
                if(auto stamp=v.measured.find(name);stamp!=v.measured.end())note+=L" · "+stamp->second;
                if(auto phase=v.stages.find(name);phase!=v.stages.end()){
                    if(content>840)note+=L" · "+phase->second;
                    else note=(v.measured.contains(name)?v.measured[name]+L" · ":L"")+phase->second;
                }
                c.text(name,L+50,y+4,content-430,27,15,sel?blue:ink,sel||frequent);
                c.text(note,L+50,y+29,content-428,23,12,sel?blue:frequent?0x078864:muted);
                c.target(Pick+index,L+13,y+1,content-390,step-2);
                auto testButton=[&](const string& kind,int id,const wchar_t* hint,int xx,int width){
                    auto& values=v.results(kind);
                    auto it=values.find(name);
                    const bool measured=it!=values.end();
                    bool failed=measured&&(it->second.empty()||(kind=="udp"&&!it->second.ends_with(L"ms")));
                    wstring label=measured?(it->second.empty()?L"失败":it->second):hint;
                    if(v.test.active()||v.busy){
                        if(v.test.contains(index)&&kind==v.test.kind)label=L"测试中";
                        c.text(label,xx,y+12,width,34,13,muted,false,1);
                    }else c.button(id+index,xx,y+12,width,label,-1,false,34,failed?0xbd4826:measured?0x078864:blue);
                };
                testButton("delay",Test,L"测延迟",R-367,84);
                testButton("udp",Udp,L"测 UDP",R-275,79);
                testButton("bandwidth",Download,L"下载",R-188,80);
                testButton("upload",Upload,L"上传",R-100,80);
            }else if(v.page==4){
                const auto& row=v.stats[i];
                if(!row.is_object()){y+=step;continue;}
                bool selected=i==expanded;
                if(selected||c.hot(ConnectionRow+i))c.rect(L+11,y+3,content-23,step-6,selected?0xeaf0fe:0xf4f7fc,6);
                c.text(connection_detail::destination(row),L+18,y,content-337,step,14,selected?blue:ink,selected);
                auto net=connection_detail::field(connection_detail::metadata(row),"network");
                c.text(net=="tcp"?L"TCP":net=="udp"?L"UDP":connection_detail::label(net),R-309,y,58,step,13,muted);
                c.text(L"↓ "+speed(row.value("download",0.))+L"    ↑ "+speed(row.value("upload",0.)),R-254,y,203,step,13,blue,false,2);
                if(!v.rowId(i).empty()){
                    if(selected)c.text(L"⌄",R-43,y,26,step,18,blue,true,1);
                    else c.symbol(15,R-30,y+21,muted);
                    c.target(ConnectionRow+i,L+11,y+2,content-23,step-4);
                }
            }else if(v.logs[i].is_string())c.text(wide(v.logs[i].get<string>()),L+19,y,content-38,step,13,muted);
            y+=step;
        }
    }
}
