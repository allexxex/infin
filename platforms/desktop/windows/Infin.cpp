#include "Panel.hpp"
#include "PolicyNavigation.hpp"
#include "InlineView.hpp"
#include <objbase.h>
#include <windowsx.h>
#include <dwmapi.h>
#include <winver.h>
#include <chrono>
#include <winsock2.h>
#include <ws2tcpip.h>
#include <iphlpapi.h>
#include <netioapi.h>
#include "NetworkNotice.hpp"
#include "WebImport.hpp"

constexpr wchar_t cls[]=L"infin.native.main";
constexpr UINT WM_TRAY=WM_APP+4, WM_REOPEN=WM_APP+5, WM_INLINE=WM_APP+6, WM_PATH_CHANGED=WM_APP+7;
// Notifications never test a remote site. Re-read the same OS path signature used by the probe worker.
static void WINAPI routeChanged(PVOID context, PMIB_IPFORWARD_ROW2, MIB_NOTIFICATION_TYPE){
    PostMessageW(static_cast<HWND>(context),WM_PATH_CHANGED,0,0);
}
static void WINAPI addressChanged(PVOID context, PMIB_UNICASTIPADDRESS_ROW, MIB_NOTIFICATION_TYPE){
    PostMessageW(static_cast<HWND>(context),WM_PATH_CHANGED,0,0);
}
static void WINAPI hintChanged(PVOID context,linknotice::Hint){
    PostMessageW(static_cast<HWND>(context),WM_PATH_CHANGED,0,0);
}
const UINT trayCreated=RegisterWindowMessageW(L"TaskbarCreated");
constexpr UINT AutoLaunch=510,AutoUpdate=511,DoH=512;
constexpr UINT TraySystem=513,TrayTun=514,TrayCancel=515;
constexpr wchar_t runKey[]=L"Software\\Microsoft\\Windows\\CurrentVersion\\Run";

namespace instance {
constexpr wchar_t marker[]=L"infin.desktop.fileVersion";
using Version=ULONGLONG;
Version versionOf(const void* data){
    void* value=nullptr;
    UINT size=0;
    if(!data||!VerQueryValueW(data,L"\\",&value,&size)||size<sizeof(VS_FIXEDFILEINFO))return 0;
    auto info=static_cast<const VS_FIXEDFILEINFO*>(value);
    if(info->dwSignature!=VS_FFI_SIGNATURE)return 0;
    return (Version(info->dwFileVersionMS)<<32)|info->dwFileVersionLS;
}
// Read the mapped executable. Its original path may already contain a newer installation.
const Version current=[](){
    auto resource=FindResourceW(nullptr,MAKEINTRESOURCEW(VS_VERSION_INFO),RT_VERSION);
    auto data=resource?LoadResource(nullptr,resource):nullptr;
    return versionOf(data?LockResource(data):nullptr);
}();
wstring label(Version v){
    if(!v)return L"infin（版本未知）";
    auto name=L"infin "+std::to_wstring(v>>48)+L"."+std::to_wstring(LOWORD(v>>32))+L"."+std::to_wstring(HIWORD(v));
    if(LOWORD(v))name+=L"."+std::to_wstring(LOWORD(v));
    return name;
}
const wstring name=label(current);
wstring imagePath(HANDLE process){
    DWORD n=32768;
    wstring path(n,0);
    if(!process||!QueryFullProcessImageNameW(process,0,path.data(),&n))return {};
    path.resize(n);
    return path;
}
Version fileVersion(const wstring& path){
    DWORD unused=0,bytes=GetFileVersionInfoSizeW(path.c_str(),&unused);
    if(!bytes)return 0;
    vector<BYTE> data(bytes);
    return GetFileVersionInfoW(path.c_str(),0,bytes,data.data())?versionOf(data.data()):0;
}
bool acquire(Handle& single,bool silent,bool testing,const wstring& uri){
    for(int wait=0;;){
        single.h=CreateMutexW(nullptr,FALSE,L"Local\\infin.desktop.v1");
        if(single.h&&GetLastError()!=ERROR_ALREADY_EXISTS)return true;
        // Holding a duplicate handle here would keep the mutex alive after the other app exits.
        single.close();
        if(testing||silent)return false;
        HWND prev=FindWindowW(cls,nullptr);
        Version running=prev?reinterpret_cast<Version>(GetPropW(prev,marker)):0;
        if(!running&&wait++<15){Sleep(30);continue;}
        DWORD pid=0;
        if(prev)GetWindowThreadProcessId(prev,&pid);
        Handle process;
        if(pid)process.h=OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION,FALSE,pid);
        auto other=imagePath(process.h),here=imagePath(GetCurrentProcess());
        bool samePath=!other.empty()&&CompareStringOrdinal(other.c_str(),-1,here.c_str(),-1,TRUE)==CSTR_EQUAL;
        if(samePath&&current&&running==current){
            AllowSetForegroundWindow(pid);
            if(!uri.empty()){
                if(!webimport::send(prev,uri))MessageBoxW(nullptr,L"请先处理已打开的导入，或等待 infin 就绪后重试。",L"infin",MB_OK|MB_ICONINFORMATION);
                return false;
            }
            if(PostMessageW(prev,WM_REOPEN,0,0))return false;
        }
        // Pre-marker builds can be identified for display only. Never activate one.
        if(!running&&!samePath&&!other.empty())running=fileVersion(other);
        wstring text=L"托盘中正在运行 "+label(running);
        if(!samePath&&!other.empty())text+=L"\n"+other;
        text+=L"\n\n本次要打开 "+name;
        if(!samePath&&!here.empty())text+=L"\n"+here;
        text+=L"\n\n请右键点击 infin 托盘图标，选择「停止并退出」，再点「重试」。"
              L"\n退出会断开代理连接。点「取消」可保留当前连接。";
        if(MessageBoxW(nullptr,text.c_str(),L"infin 已在运行",MB_RETRYCANCEL|MB_ICONINFORMATION|MB_DEFBUTTON2)!=IDRETRY)return false;
        wait=0;
    }
}
}

struct Application {
    HWND hwnd=nullptr;
    HICON logo=nullptr;
    NOTIFYICONDATAW tray={};
    Worker worker;
    View view;
    InlineView surface;
    wstring importURI;
    void deliverImport(){
        if(inlineReady&&!importURI.empty()&&surface.message(importURI))importURI.clear();
    }
    bool inlineReady=false,pollFailed=false,waitingForWindow=false;
    wstring trayNetwork=L"unknown";
    bool darkTitle=false;
    // The caption and buttons stay native. Unsupported attributes leave the
    // system defaults in place. Keep these colors in step with studio.css.
    void applyTitleTheme(){
        HIGHCONTRASTW hc{sizeof(HIGHCONTRASTW)};
        const bool systemColors=!SystemParametersInfoW(SPI_GETHIGHCONTRAST,sizeof(hc),&hc,0)
                                || (hc.dwFlags&HCF_HIGHCONTRASTON);
        const BOOL dark=darkTitle&&!systemColors;
        const COLORREF background=systemColors?DWMWA_COLOR_DEFAULT:(dark?RGB(24,27,35):RGB(255,255,255));
        const COLORREF foreground=systemColors?DWMWA_COLOR_DEFAULT:(dark?RGB(247,248,253):RGB(25,36,59));
        DwmSetWindowAttribute(hwnd,DWMWA_USE_IMMERSIVE_DARK_MODE,&dark,sizeof(dark));
        DwmSetWindowAttribute(hwnd,DWMWA_CAPTION_COLOR,&background,sizeof(background));
        DwmSetWindowAttribute(hwnd,DWMWA_TEXT_COLOR,&foreground,sizeof(foreground));
        RedrawWindow(hwnd,nullptr,nullptr,RDW_FRAME|RDW_INVALIDATE|RDW_NOCHILDREN);
    }
    unsigned generation=0;
    wstring revealGroup;
    int wanted=-1,lastVisible=-1,deferred=-1,resumePage=-1;
    std::array<int,12> offsets{};
    std::deque<wstring> events;
    vector<Hit> hits;
    int hover=-1,focus=-1,pressed=-1;
    float dpi=1;
    float zoom() const {
        RECT r; GetClientRect(hwnd,&r);
        if(r.right<=0||r.bottom<=0)return dpi;
        return std::min({dpi,r.right/900.f,r.bottom/600.f});
    }
    bool quitting=false,pending=false,testing=false,onTray=false;
    void invalidate(){InvalidateRect(hwnd,nullptr,FALSE);}
    void info(const wstring& msg){MessageBoxW(hwnd,msg.c_str(),L"infin",MB_OK|MB_ICONINFORMATION);}
    bool confirm(const wstring& msg){return MessageBoxW(hwnd,msg.c_str(),L"infin",MB_YESNO|MB_DEFBUTTON2|MB_ICONQUESTION)==IDYES;}
    linknotice::Monitor links;
    std::deque<wstring> linkLog;
    linknotice::Event banner;
    static constexpr const wchar_t* muteKeys[]={L"MuteSwitch",L"MuteNetwork",L"MuteProxy"};
    void notifyLink(const linknotice::Event& e){
        if(testing||quitting||e.kind==linknotice::Kind::None)return;
        SYSTEMTIME t{};GetLocalTime(&t);
        wchar_t stamp[20];swprintf_s(stamp,L"%02u:%02u:%02u  ",t.wHour,t.wMinute,t.wSecond);
        auto line=stamp+e.title+L" · "+e.body;
        linkLog.push_front(line);
        if(linkLog.size()>10)linkLog.pop_back();
        if(setting(muteKeys[int(e.kind)-1]))return;
        banner=e;SetTimer(hwnd,8,6500,nullptr);invalidate();
        if(onTray){
            auto balloon=tray;
            balloon.uFlags=NIF_INFO;
            balloon.dwInfoFlags=(e.warning?NIIF_WARNING:NIIF_INFO)|NIIF_NOSOUND|NIIF_RESPECT_QUIET_TIME;
            wcsncpy_s(balloon.szInfoTitle,(L"infin · "+e.title).c_str(),_TRUNCATE);
            wcsncpy_s(balloon.szInfo,e.body.c_str(),_TRUNCATE);
            Shell_NotifyIconW(NIM_MODIFY,&balloon);
        }
    }
    void checkLink(){
        KillTimer(hwnd,7);
        if(testing||quitting)return;
        notifyLink(links.observe(linknotice::snapshot(),GetTickCount64()));
        if(links.waiting())SetTimer(hwnd,7,550,nullptr);
    }
    void addTray(){
        if(testing)return;
        tray.cbSize=sizeof(tray);tray.hWnd=hwnd;tray.uID=1;
        tray.uFlags=NIF_ICON|NIF_MESSAGE|NIF_TIP;tray.uCallbackMessage=WM_TRAY;
        tray.hIcon=LoadIconW(GetModuleHandleW(nullptr),MAKEINTRESOURCEW(101));
        wcscpy_s(tray.szTip,instance::name.c_str());
        onTray=Shell_NotifyIconW(NIM_ADD,&tray);
    }
    void tip(){
        if(!onTray)return;
        auto label=instance::name+(view.live?L" · 运行中":L" · 已停止")+(view.mesh?L" · 跨网":L"")+(view.httpsDebug?L" · HTTPS 调试":L"");
        wcscpy_s(tray.szTip,label.c_str());
        Shell_NotifyIconW(NIM_MODIFY,&tray);
    }
    void paint(HDC dest){
        RECT r;GetClientRect(hwnd,&r);
        if(r.right<1||r.bottom<1)return;
        // The full-window controller owns painting and hit testing once attached.
        if(inlineReady){hits.clear();return;}
        if(view.editing&&!testing){
            hits.clear();
            FillRect(dest,&r,GetSysColorBrush(COLOR_WINDOW));
            SetBkMode(dest,TRANSPARENT);
            SetTextColor(dest,GetSysColor(COLOR_WINDOWTEXT));
            DrawTextW(dest,L"infin  ·  正在打开工作区…",-1,&r,DT_CENTER|DT_VCENTER|DT_SINGLELINE);
            return;
        }
        HDC mem=CreateCompatibleDC(dest);
        const int width=int(r.right);
        HBITMAP bitmap=CreateCompatibleBitmap(dest,width,r.bottom);
        auto old=SelectObject(mem,bitmap);
        {
            auto scale=zoom();
            Canvas c(mem,int(r.right/scale+.5f),int(r.bottom/scale+.5f),scale,hits,hover,focus);
            drawPanel(c,view,logo);
            if(banner.kind!=linknotice::Kind::None&&!view.editing&&view.page!=1){
                int x=navWidth+238, span=c.width-x-193;
                if(span>170){
                    auto fg=banner.warning?0x94500b:0x076b59;
                    c.rect(x,7,span,48,banner.warning?0xfff2df:0xe6f6f1,7);
                    c.text(banner.title,x+12,10,span-24,20,13,fg,true);
                    c.text(banner.body,x+12,29,span-24,21,12,fg);
                }
            }
        }
        BitBlt(dest,0,0,width,r.bottom,mem,0,0,SRCCOPY);
        SelectObject(mem,old);DeleteObject(bitmap);DeleteDC(mem);
    }
    int hit(int x,int y){
        auto scale=zoom();
        for(auto& h:hits)if(h.contains(int(x/scale),int(y/scale)))return h.id;
        return -1;
    }
    void selectFocus(int delta){
        if(hits.empty())return;
        int index=delta>0?-1:0;
        for(int i=0;i<int(hits.size());i++)if(hits[i].id==focus){index=i;break;}
        focus=hits[(index+delta+int(hits.size()))%int(hits.size())].id;invalidate();
    }
    void request(string kind,Json body=nullptr,int tab=-1){
        if(kind!="poll"){
            view.busy=true;
            view.notice.clear();
            pollFailed=false;
            invalidate();
        } else {pending=worker.request({"poll",nullptr,view.page});return;}
        worker.request({std::move(kind),std::move(body),tab>=0?tab:view.page});
    }
    // Keep the Windows message loop and a single timer while all scheduled
    // sources are current. Reopen the protected profile only when one is due.
    long long refreshAt=0,retryAfter=0;
    static long long wallMillis(){
        return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count();
    }
    void armSources(){
        KillTimer(hwnd,5);
        if(testing||quitting||view.editing||view.background||!refreshAt)return;
        auto delay=std::max(refreshAt,retryAfter)-wallMillis();
        SetTimer(hwnd,5,(UINT)std::clamp(delay,500ll,3600000ll),nullptr);
    }
    void checkSources(){
        KillTimer(hwnd,5);
        if(testing||quitting||view.editing||view.background||!refreshAt)return;
        if(std::max(refreshAt,retryAfter)>wallMillis()){armSources();return;}
        if(view.busy||pending||view.test.active()||pressed!=-1){
            SetTimer(hwnd,5,1500,nullptr);return;
        }
        view.background=true;
        request("sync");
    }
    void finishSources(bool retry){
        KillTimer(hwnd,6);
        ++generation;surface.close();events.clear();
        view.background=false;
        retryAfter=wallMillis()+(retry?60000:2000);
        request("refresh");armSources();
    }
    void backgroundSource(const wstring& address){
        if(address.empty()){finishSources(true);return;}
        const unsigned session=++generation;
        SetTimer(hwnd,6,65000,nullptr);
        surface.open(hwnd,paneRect(),address,-1,[this,session](wstring message){
            if(quitting||session!=generation||!view.background)return;
            events.emplace_back(std::move(message));
            PostMessageW(hwnd,WM_INLINE,0,0);
        });
        surface.visible(false);
    }
    bool pathDirty=false;
    void checkPath(){
        if(pathDirty&&!quitting&&view.page==1&&!view.editing&&IsWindowVisible(hwnd)&&!IsIconic(hwnd))SetTimer(hwnd,4,500,nullptr);
    }
    HWND searchBox=nullptr;
    HFONT searchFont=nullptr;
    int searchHeight=0;
    void layoutSearch(){
        const bool show=view.page==1&&!view.editing&&!view.nodes.empty()&&!IsIconic(hwnd);
        if(!show){if(searchBox&&IsWindowVisible(searchBox))ShowWindow(searchBox,SW_HIDE);return;}
        if(!searchBox){
            searchBox=CreateWindowExW(0,L"EDIT",L"",WS_CHILD|ES_AUTOHSCROLL|WS_TABSTOP,0,0,0,0,hwnd,nullptr,GetModuleHandleW(nullptr),nullptr);
            if(!searchBox)return;
            SendMessageW(searchBox,EM_SETLIMITTEXT,128,0);
            SendMessageW(searchBox,0x1501,TRUE,(LPARAM)L"名称或协议  Ctrl+F");
        }
        auto scale=zoom();
        int height=int(15*scale);
        if(height!=searchHeight){
            auto next=CreateFontW(-height,0,0,0,FW_NORMAL,FALSE,FALSE,FALSE,DEFAULT_CHARSET,OUT_DEFAULT_PRECIS,CLIP_DEFAULT_PRECIS,CLEARTYPE_QUALITY,DEFAULT_PITCH,L"Microsoft YaHei UI");
            if(next){SendMessageW(searchBox,WM_SETFONT,(WPARAM)next,TRUE);if(searchFont)DeleteObject(searchFont);searchFont=next;searchHeight=height;}
        }
        RECT r;GetClientRect(hwnd,&r);
        SetWindowPos(searchBox,nullptr,int((navWidth+257)*scale),int(21*scale),std::max(12,int(r.right-(navWidth+565)*scale)),int(21*scale),SWP_NOZORDER|SWP_NOACTIVATE|SWP_SHOWWINDOW);
    }
    void cancelMeasurement(){
        if(!view.test.active())return;
        view.test.cancelled=true;view.test.aborted=true;
        worker.cancelProbe=true;
        invalidate();
    }
    void nextMeasurement(){
        auto& test=view.test;
        if(!test.active())return;
        test.until=std::min(test.first+(test.transfer()?1:4),test.limit);
        Json args={{"kind",test.kind},{"id","desktop-"+std::to_string(test.start)+"-"+std::to_string(test.first)},{"network",view.network}};
        if(view.live){
            if(view.pid<=0){test={};view.notice=L"内核状态未知，请先刷新。";invalidate();return;}
            args["pid"]=view.pid;
        }
        if(test.transfer()){
            args["streams"]=view.streams;
            args["seconds"]=view.seconds;
            args["bytes"]=(test.kind=="upload"?view.upMiB:view.downMiB)*1048576;
        }
        for(int n=test.first;n<test.until;n++)args["names"].push_back(utf(view.nodes[test.order[n]]));
        worker.cancelProbe=false;
        if(!worker.request({"probe",std::move(args),1})){
            test={};view.notice=L"本机服务暂不可用，请刷新后重试。";
        }
        invalidate();
    }
    void batchMenu(){
        HMENU menu=CreatePopupMenu();
        if(!menu)return;
        AppendMenuW(menu,MF_STRING,1,L"测延迟");
        AppendMenuW(menu,MF_STRING,2,L"测 UDP 应答…");
        AppendMenuW(menu,MF_STRING,3,L"下载测速…");
        AppendMenuW(menu,MF_STRING,4,L"上传测速…");
        POINT pt;GetCursorPos(&pt);
        UINT choice=TrackPopupMenu(menu,TPM_RETURNCMD|TPM_NONOTIFY|TPM_RIGHTBUTTON,pt.x,pt.y,0,hwnd,nullptr);
        DestroyMenu(menu);
        if(choice>=1&&choice<=4)startMeasurement(-1,std::array<string,4>{"delay","udp","bandwidth","upload"}[choice-1]);
    }
    void scopeMenu(){
        HMENU menu=CreatePopupMenu();if(!menu)return;
        vector<wstring> ids{L""};
        AppendMenuW(menu,MF_STRING|(view.scope.empty()?MF_CHECKED:0),1,L"全部节点");
        for(const auto& [name,members]:view.scopes){
            ids.push_back(name);
            wstring item;
            for(wchar_t x:name){if(x=='&')item+=L'&';item+=(x<32?L' ':x);}
            item+=L"  ("+std::to_wstring(members.size())+L")";
            AppendMenuW(menu,MF_STRING|(name==view.scope?MF_CHECKED:0),ids.size(),item.c_str());
        }
        POINT pt;GetCursorPos(&pt);
        UINT choice=TrackPopupMenu(menu,TPM_RETURNCMD|TPM_NONOTIFY|TPM_RIGHTBUTTON,pt.x,pt.y,0,hwnd,nullptr);
        DestroyMenu(menu);
        if(choice>0&&choice<=ids.size()){
            view.scope=ids[choice-1];view.filterNodes();view.testInfo.clear();
            view.scroll=0;pressed=focus=-1;invalidate();
        }
    }
    void startMeasurement(int index,string kind){
        if(view.page!=1||view.visibleNodes.empty()||view.test.active()||view.busy)return;
        const bool all=index<0;
        const bool upload=kind=="upload";
        if(!all&&(index<0||size_t(index)>=view.nodes.size()))return;
        const auto order=all?view.visibleNodes:vector<int>{index};
        if(upload||kind=="bandwidth"||kind=="udp"){
            const auto name=all?L"筛选出的 "+std::to_wstring(order.size())+L" 个节点":L"「"+view.nodes[index]+L"」";
            auto rev=view.nodeRevision,network=view.network;
            if(kind=="udp"){
                if(!confirm(L"通过"+name+L"向 1.1.1.1:53 查询 example.com，检查是否收到 UDP 回包？"))return;
            }else{
                int amount=upload?view.upMiB:view.downMiB;
                auto total=order.size()*amount;
                if(total>size_t(view.budget)){info(L"共需 "+std::to_wstring(total)+L" MiB，超过总预算 "+std::to_wstring(view.budget)+L" MiB。请缩小范围或在测速设置中调整。");return;}
                if(!confirm(L"将通过"+name+(upload?L"向 speed.cloudflare.com 上传 ":L"从 speed.cloudflare.com 下载 ")+
                    std::to_wstring(amount)+L" MiB / 节点，共 "+std::to_wstring(total)+L" MiB，使用 "+
                    std::to_wstring(view.streams)+L" 路并发。套餐另计协议开销。"+
                    (upload?L"\n只上传临时随机数据。":L"")+L"\n不切换当前节点。是否继续？"))return;
            }
            if(view.busy||view.page!=1||rev!=view.nodeRevision||network!=view.network||(all&&view.visibleNodes!=order))return;
        }
        view.notice.clear();view.testInfo.clear();pollFailed=false;
        auto& test=view.test;
        test={};
        test.kind=std::move(kind);test.all=all;test.start=GetTickCount64();
        test.order=order;test.limit=int(test.order.size());
        nextMeasurement();
        timer();
    }
    void timer(){
        layoutSearch();
        KillTimer(hwnd,1);
        KillTimer(hwnd,3);
        if(view.test.active()&&IsWindowVisible(hwnd)&&!IsIconic(hwnd))SetTimer(hwnd,3,500,nullptr);
        if(IsWindowVisible(hwnd)&&!IsIconic(hwnd)&&view.live&&!view.editing)
            SetTimer(hwnd,1,view.page==0||view.page==4?1500:5500,nullptr);
    }
    void park(){
        KillTimer(hwnd,1);
        if(!view.editing&&!view.busy&&!view.live)worker.request({"park"});
    }
    void hide(){
        if(!onTray){ShowWindow(hwnd,SW_MINIMIZE);return;}
        visibility(false);ShowWindow(hwnd,SW_HIDE);park();
    }
    RECT paneRect()const{
        RECT r{};GetClientRect(hwnd,&r);
        return r;
    }
    void setPage(int page){
        if(!view.editing)offsets[view.page]=view.scroll;
        view.expanded.clear();
        view.page=page;view.scroll=offsets[page];view.maxScroll=0;layoutSearch();checkPath();
        hover=focus=pressed=-1;view.notice.clear();pollFailed=false;
        hits.erase(std::remove_if(hits.begin(),hits.end(),[](auto& h){return h.rc.left>=navWidth;}),hits.end());
        SetWindowTextW(hwnd,(wstring(L"infin · ")+titles[page]).c_str());
        invalidate();
    }
    void resizePane(){
        if(view.editing&&!IsIconic(hwnd))surface.resize(paneRect());
    }
    void visibility(bool on){
        if(on)checkPath();
        if(!view.editing)return;
        surface.visible(on);
        if(inlineReady&&lastVisible!=int(on)){
            lastVisible=int(on);
            surface.script(on?L"window.infinVisible?.(true)":L"window.infinVisible?.(false)");
        }
    }
    void raise(){
        ShowWindow(hwnd,IsIconic(hwnd)?SW_RESTORE:SW_SHOW);
        SetForegroundWindow(hwnd);
        if(view.editing)visibility(true);
        else if(waitingForWindow&&!view.busy){
            waitingForWindow=false;view.editing=true;request("startup");
        }
        else if(!view.busy&&(!view.available||view.live))request("refresh");
        timer();
    }
    void clearPane(){
        ++generation;KillTimer(hwnd,2);
        inlineReady=false;lastVisible=-1;wanted=-1;deferred=-1;trayNetwork=L"unknown";
        surface.close();events.clear();
        view.editing=false;view.busy=false;revealGroup.clear();
        // The refreshed node, network, profile and process revisions invalidate
        // stale tests. Leaving an unchanged settings page does not.
    }
    void quit(bool force=false){
        if(quitting)return;
        if(!force&&inlineReady){
            raise();surface.script(L"window.infinLeave?.('quit')");return;
        }
        quitting=true;
        KillTimer(hwnd,1);clearPane();ShowWindow(hwnd,SW_HIDE);
        if(onTray)Shell_NotifyIconW(NIM_DELETE,&tray);
        worker.stop();
        DestroyWindow(hwnd);
    }
    void showPage(int tab,bool reload=false){
        if(!reload&&!view.editing&&view.page==tab)return;
        setPage(tab);
        view.logs=view.stats=nullptr;
        if(reload||view.live||tab==8||!view.available)request("refresh");
    }
    void failPane(wstring problem=L"无法载入设置，请检查 Microsoft Edge WebView2 运行环境后重试。"){
        clearPane();setPage(0);view.notice=problem;armSources();
        if(!view.live)worker.request({"park"});
        timer();
    }
    void attach(const wstring& address,int tab){
        if(address.empty()){failPane();return;}
        if(!view.editing)setPage(tab);
        view.editing=true;view.busy=false;inlineReady=false;timer();
        const unsigned session=++generation;
        SetTimer(hwnd,2,25000,nullptr);
        surface.open(hwnd,paneRect(),address,tab,[this,session](wstring message){
            if(quitting||session!=generation)return;
            // Never destroy the controller inside one of its COM callbacks.
            events.emplace_back(std::move(message));
            PostMessageW(hwnd,WM_INLINE,0,0);
        });
        visibility(IsWindowVisible(hwnd)&&!IsIconic(hwnd));
    }
    void switchPane(int tab){
        if(!inlineReady){wanted=tab;return;}
        surface.script(L"window.infinSwitch?.("+std::to_wstring(tab)+L")");
    }
    void edit(int tab){
        if(view.editing){switchPane(tab);return;}
        setPage(tab);
        view.editing=true;timer();request("surface",nullptr,tab);
    }
    void openGroup(int action){
        auto dest=policyDestination(view,action);
        revealGroup=std::move(dest.group);
        edit(dest.tab);
    }
    void inlineMessage(){
        if(events.empty()||quitting)return;
        auto s=std::move(events.front());events.pop_front();
        if(view.background){
            if(s==L"sync:ok"||s==L"sync:dirty"){view.needsApply=s==L"sync:dirty";finishSources(false);}
            else if(s==L"sync:retry"||s==L"error")finishSources(true);
            return;
        }
        if(s==L"theme:dark"||s==L"theme:light"){
            darkTitle=s==L"theme:dark";
            applyTitleTheme();
            return;
        }
        if(inlineReady&&view.page==11){
            if(s==L"core-install"){activate(Update);return;}
            if(s==L"core-rollback"){activate(Roll);return;}
            if(s==L"core-bundled"){activate(Bundled);return;}
            if(s==L"preview-restore"){
                if(!view.busy&&confirm(L"核验上一版本，并把桌面「infin 试用版」快捷方式切回上一版本？\n当前应用和连接会保留。建议先导出配置备份。"))
                    request("preview-restore");
                else surface.script(L"window.infinRecovered?.(0)");
                return;
            }
        }
        if(s==L"error"){failPane();return;}
        if(inlineReady&&(s==L"web:state"||s==L"web:enable"||s==L"web:disable")){
            const auto exe=instance::imagePath(GetCurrentProcess());
            if(s!=L"web:state"&&view.page==2){
                const bool enable=s==L"web:enable";
                if(confirm(enable?L"允许网页通过 infin:// 打开此版本？仅关联当前 Windows 用户。读取和应用配置仍需确认。":
                                  L"关闭当前版本的网页唤起？已导入的配置不受影响。")&&!webimport::toggle(exe,enable))
                    info(L"无法更改网页唤起，请检查当前用户的协议关联。");
            }
            surface.message(L"web:state:"+webimport::status(exe));
            return;
        }
        if(s==L"quit"){quit();return;}
        if(s==L"allow:quit"){quit(true);return;}
        if(s==L"allow:update"&&deferred>=0){
            int id=deferred;
            resumePage=view.page;
            clearPane();setPage(0);request(id==Roll?"rollback":id==Bundled?"bundled":"update");return;
        }
        if(s==L"stay"){deferred=-1;return;}
        if(s==L"network:system"||s==L"network:tun"||s==L"network:local"||s==L"network:off"||
           s==L"network:unknown"||s==L"network:busy"||s==L"network:cancel"){
            trayNetwork=s.substr(8);
            return;
        }
        if(s==L"running:1"||s==L"running:0"){
            bool live=s.back()=='1';
            if(live!=view.live){view.live=live;tip();}
            return;
        }
        for(int tab=0;tab<=11;tab++){
            auto n=std::to_wstring(tab);
            if(s==L"tab:"+n){
                bool first=!inlineReady;
                inlineReady=true;KillTimer(hwnd,2);
                setPage(tab);
                if(tab==3&&!revealGroup.empty()){
                    surface.script(policyRevealScript(std::exchange(revealGroup,wstring{})));
                }else revealGroup.clear();
                if(first){
                    visibility(IsWindowVisible(hwnd)&&!IsIconic(hwnd));
                    int next=std::exchange(wanted,-1);
                    if(next>=0&&next!=tab)switchPane(next);
                }
                deliverImport();
                return;
            }
            if(s==L"native:"+n&&(tab==0||tab==1||tab==4||tab==8)){
                clearPane();view.needsApply=false;SetFocus(hwnd);showPage(tab,true);return;
            }
        }
    }
    bool permission(Json& cmd,bool running,bool system){
        wstring message=running?L"将重启代理，已有连接会中断。":L"将使用保存的配置启动代理。";
        if(system)message+=L"\n会修改 Windows 系统代理设置。";
        if(view.tun)message+=L"\nTUN 会修改系统路由，可能需要管理员权限。";
        if((running||system||view.tun)&&!confirm(message+L"\n\n是否继续？"))return false;
        cmd["allowTun"]=view.tun;
        cmd["allowSystemProxy"]=system;
        return true;
    }
    void activate(int id){
        if(id<0||quitting)return;
        if(id==Quit){quit();return;}
        if(id==Hide){hide();return;}
        if(id==Import)id=2;
        if(id==Edit){
            if(inlineReady){surface.script(L"window.infinProfiles?.()");return;}
            id=3;
        }
        if(id==Select)id=1;
        if(id==Backup)id=10;
        if(id==Net)id=7;
        if(view.editing){
            if(id<=11)switchPane(id);
            else if(id==Run&&inlineReady)surface.script(view.live?L"window.infinTray?.('stop')":L"window.infinTray?.('start')");
            else if(id==Refresh&&inlineReady)surface.script(L"window.infinSwitch?.("+std::to_wstring(view.page)+L")");
            if(!inlineReady||(id!=Roll&&id!=Update&&id!=Bundled))return;
        }
        if(view.busy){if(id<=11)wanted=id;return;}
        if(id==CollapseRow||id>=ConnectionRow){
            if(view.page!=4)return;
            auto key=id==CollapseRow?string{}:view.rowId(id-ConnectionRow);
            view.expanded=key==view.expanded?string{}:std::move(key);
            invalidate();return;
        }
        if(id==StopTests){cancelMeasurement();return;}
        if(id==StopQueue){if(view.test.more())view.test.cancelled=true;invalidate();return;}
        if(id==ScopeNodes||id==BatchOptions){
            if(view.page==1&&!view.test.active()){if(id==ScopeNodes)scopeMenu();else batchMenu();}
            return;
        }
        if(id==SortNodes){
            view.byDelay=!view.byDelay;view.filterNodes();view.scroll=0;pressed=focus=-1;invalidate();return;
        }
        if(view.test.active()){
            if(id>=Pick||id==TestAll||id==view.page)return;
            cancelMeasurement();
        }
        if(id==Run&&view.live){request("stop");return;}
        if(id==Refresh){request("refresh");return;}
        if(id==Run){
            if(!view.ready){edit(2);return;}
            Json cmd={{"action","start"}};
            if(permission(cmd,false,view.system))request("action",cmd);
        }else if(id==0||id==1||id==4||id==8){
            showPage(id);
        }else if(id==FinalRoute||id==ProxyRoute)openGroup(id);
        else if(id>=0&&id<=11)edit(id);
        else if(id==Manage)edit(view.page==0?2:view.page);
        else if(id==SmartReset){
            if(!view.resettable()||view.smartGroup.empty()){openGroup(id);return;}
            const auto currentGroup=view.smartGroup;
            const auto activePID=view.pid;
            if(!confirm(L"解除「"+currentGroup+L"」全部临时固定和避开设置，恢复自动选路？"))return;
            if(!view.resettable()||view.pid!=activePID||view.smartGroup!=currentGroup)return;
            request("action",{{"group",utf(currentGroup)},{"action","reset"},{"expectedPID",activePID}});
        }
        else if(id==Proxy){
            if(!view.ready){edit(7);return;}
            Json cmd={{"action","system"},{"enable",!view.system}};
            if(view.live&&!permission(cmd,true,!view.system))return;
            if(!view.live){
                if(!view.system&&!confirm(L"开启后，下次启动会将系统代理指向 infin。是否保存设置？"))return;
                cmd["allowSystemProxy"]=!view.system;
            }
            request("action",cmd);
        }else if(id>=Mode+200&&id<Mode+203){
            int newMode=id-Mode-200;
            if(newMode==view.mode)return;
            if(!view.ready&&view.nodes.empty()&&newMode!=2){edit(2);return;}
            Json cmd={{"action","mode"},{"mode",newMode}};
            if(!view.live||permission(cmd,true,view.system))request("action",cmd);
        }else if(id==TestAll){
            startMeasurement(-1,"delay");
        }else if(id>=Upload&&id-Upload<int(view.nodes.size())){
            startMeasurement(id-Upload,"upload");
        }else if(id>=Udp&&id-Udp<int(view.nodes.size())){
            startMeasurement(id-Udp,"udp");
        }else if(id>=Download&&id-Download<int(view.nodes.size())){
            startMeasurement(id-Download,"bandwidth");
        }else if(id>=Test&&id-Test<int(view.nodes.size())){
            startMeasurement(id-Test,"delay");
        }else if(id>=Pick&&id-Pick<int(view.nodes.size())){
            const auto node=view.nodes[id-Pick],group=view.smartGroup;
            if(!view.canPick(node)){
                openGroup(id);return;
            }
            const auto activePID=view.pid;
            if(view.smart){
                if(!confirm(L"在 "+view.policy()+L" 中临时固定 "+node+L"，直到恢复自动或停止内核？"))return;
                if(!view.resettable()||view.smartGroup!=group||view.pid!=activePID||!view.smartMembers.contains(node))return;
            }
            request("action",{{"action","select"},{"group",utf(group)},{"node",utf(node)},{"expectedPID",activePID}});
        }else if(id==Roll||id==Update||id==Bundled){
            wstring note=id==Bundled?L"切换到随附内核并关闭启动时检查标准内核更新？":id==Roll?L"回退至上一个已保存的受管内核版本？":L"从 GitHub 下载并校验受支持的 sing-box 1.14.x 稳定版？";
            if(id!=Bundled)note+=L"\n官方内核不含 infin 增强功能。";
            note+=L"\n切换会停止代理、配对接入和调试会话，已有连接会断开。";
            if(!confirm(note))return;
            if(view.editing){deferred=id;surface.script(L"window.infinLeave?.('update')");}
            else request(id==Roll?"rollback":id==Bundled?"bundled":"update");
        }
    }
    void menu(){
        HMENU popup=CreatePopupMenu();
        DWORD n=0;
        bool autoOn=RegGetValueW(HKEY_CURRENT_USER,runKey,L"InfinDesktop",RRF_RT_REG_SZ,nullptr,nullptr,&n)==ERROR_SUCCESS;
        auto entry=[&](int id,const wchar_t* str,bool checked=false,bool enabled=true){
            AppendMenuW(popup,MF_STRING|(checked?MF_CHECKED:0)|(enabled?0:MF_GRAYED),id,str);
        };
        auto sep=[&](){AppendMenuW(popup,MF_SEPARATOR,0,nullptr);};
        entry(500,(L"打开 "+instance::name).c_str());SetMenuDefaultItem(popup,500,FALSE);
        const auto access=trayNetwork;
        if(inlineReady){
            bool switching=access==L"cancel"||access==L"busy";
            bool available=!view.busy&&!switching&&access!=L"unknown";
            entry(TraySystem,L"系统代理",access==L"system",available);
            entry(TrayTun,L"TUN 模式",access==L"tun",available);
            if(access==L"local")entry(Run,L"关闭本机端口",false,available);
            if(switching)entry(TrayCancel,access==L"cancel"?L"取消启动":L"正在切换…",false,access==L"cancel");
        }else entry(Run,view.live?L"停止代理":L"启动代理",false,!view.busy&&(view.live||view.ready));
        entry(Edit,L"策略配置",false,!view.busy);sep();
        entry(Bundled,L"使用随附内核…",setting(L"NativeBundled"),!view.busy);
        entry(Update,L"安装或更新受管内核…",false,!view.busy);
        entry(Roll,L"回退至上一个受管内核…",false,!view.busy);
        entry(AutoUpdate,L"启动时检查并更新内核",setting(L"NativeUpdates"));
        entry(DoH,L"模拟地址使用订阅 DoH",setting(L"NativeDoh"));
        entry(AutoLaunch,L"登录 Windows 后启动托盘",autoOn);
        HMENU options=CreatePopupMenu();
        const wchar_t* categories[]={L"网络切换",L"断网、访问受限与恢复",L"代理波动、故障与恢复"};
        for(int i=0;i<3;++i)AppendMenuW(options,MF_STRING|(setting(muteKeys[i])?0:MF_CHECKED),520+i,categories[i]);
        AppendMenuW(options,MF_SEPARATOR,0,nullptr);
        AppendMenuW(options,MF_STRING|MF_GRAYED,0,L"最近记录 · 仅保留本次运行的 10 条");
        if(linkLog.empty())AppendMenuW(options,MF_STRING|MF_GRAYED,0,L"暂无网络事件");
        for(auto& line:linkLog)AppendMenuW(options,MF_STRING|MF_DISABLED,0,line.c_str());
        AppendMenuW(popup,MF_POPUP,reinterpret_cast<UINT_PTR>(options),L"网络通知");
        sep();entry(Quit,L"停止并退出");
        POINT point;GetCursorPos(&point);SetForegroundWindow(hwnd);
        int id=TrackPopupMenu(popup,TPM_RETURNCMD|TPM_RIGHTBUTTON|TPM_NONOTIFY,point.x,point.y,0,hwnd,nullptr);
        DestroyMenu(popup);PostMessageW(hwnd,WM_NULL,0,0);
        if(!id)return;
        if(id==500){raise();return;}
        if(id==TraySystem||id==TrayTun||id==TrayCancel){
            if(!inlineReady||trayNetwork!=access)return;
            ShowWindow(hwnd,SW_RESTORE);SetForegroundWindow(hwnd);
            surface.script(id==TraySystem?L"window.infinTray?.('st-system')":
                           id==TrayTun?L"window.infinTray?.('st-tun')":L"window.infinTray?.('st-cancel')");
            return;
        }
        if(id>=520&&id<=522){
            auto key=muteKeys[id-520];
            if(!setOpt(key,!setting(key)))info(L"无法保存通知设置。");
            return;
        }
        if(id==AutoLaunch){
            wstring path=L"\""+root+L"\\infin.exe\" --silent";
            auto status=autoOn?RegDeleteKeyValueW(HKEY_CURRENT_USER,runKey,L"InfinDesktop"):
                RegSetKeyValueW(HKEY_CURRENT_USER,runKey,L"InfinDesktop",REG_SZ,path.c_str(),DWORD((path.size()+1)*sizeof(wchar_t)));
            if(status!=ERROR_SUCCESS)info(L"无法修改登录启动项。");
        }else if(id==AutoUpdate||id==DoH){
            auto key=id==DoH?L"NativeDoh":L"NativeUpdates";
            bool old=setting(key);
            if(!old&&!confirm(id==DoH?L"遇到模拟地址时，将向 Cloudflare 发送订阅与规则集的域名。下次启动服务时启用？":
                                            L"下次启动应用时将访问 GitHub，检查并安装受支持的内核稳定版。是否开启？"))return;
            if(!setOpt(key,!old)||(id==AutoUpdate&&!old&&!setOpt(L"NativeBundled",false)))info(L"无法保存设置。");
        }else{if(id==Edit||id==Roll||id==Update||id==Bundled||(id==Run&&view.editing)){ShowWindow(hwnd,SW_RESTORE);SetForegroundWindow(hwnd);}activate(id);}
    }
    void reply(Reply& r){
        if(quitting)return;
        if(r.kind=="health"){
            if(r.result.is_object()){
                auto status=r.result.value("link","");
                notifyLink(links.proxy(status,GetTickCount64(),r.result.value("pid",0),r.result.value("generation",0LL)));
            }
            return;
        }
        if(r.kind=="preview-restore"){
            view.busy=false;
            if(view.editing)surface.script(r.problem.empty()?L"window.infinRecovered?.(1)":L"window.infinRecovered?.(-1)");
            return;
        }
        if(r.kind=="startup"&&r.address.empty()&&view.editing){failPane(r.problem.empty()?L"本机服务暂不可用，请重试。":r.problem);return;}
        if(r.kind=="sync"){backgroundSource(r.address);return;}
        if(r.kind=="surface"){
            if(!r.problem.empty()){failPane(r.problem);return;}
            attach(r.address,r.page);return;
        }
        if(r.kind=="poll"){
            pending=false;
            if(view.editing||view.busy||view.test.active()||r.page!=view.page)return;
        }
        bool wasLive=view.live;
        auto priorKey=[&](int id){return id>=ConnectionRow?view.rowId(id-ConnectionRow):string{};};
        const auto pressedKey=priorKey(pressed),focusedKey=priorKey(focus);
        try{
            view.update(r);
            if(r.summary.is_object()){
                if(r.summary.value("crashed",false))notifyLink(links.proxy("crash",GetTickCount64()));
                refreshAt=r.summary.value("refreshAt",0ll);armSources();
                if(!view.live)view.needsApply=false;
            }
        }catch(...){
            r.problem=L"加载数据失败，请刷新重试。";
            if(r.measurement())view.test={};else view.busy=false;
        }
        // Connections can move between mouse down and up as the core polls.
        if(pressedKey!=priorKey(pressed))pressed=-1;
        if(focusedKey!=priorKey(focus))focus=-1;
        if(r.measurement()){
            if(view.test.active())nextMeasurement();
            // A failed node is flagged in its own row. Keep other rows in
            // place instead of moving them down for each live test failure.
            if(view.page!=1||(r.summary.is_object()&&r.kind!="probe"))r.problem.clear();
        }
        if(r.kind!="poll"||!r.problem.empty()||pollFailed)view.notice=r.problem;
        pollFailed=r.kind=="poll"&&!r.problem.empty();
        if(testing){
            int code=r.problem.empty()&&view.available?0:2;
            if(!code){
                HDC dc=GetDC(hwnd);paint(dc);ReleaseDC(hwnd,dc);
                if(hits.size()<10)code=3;
            }
            SetWindowLongPtrW(hwnd,GWLP_USERDATA,code);
            quit(true);return;
        }
        if(r.kind!="poll"||wasLive!=view.live)tip();
        if(!r.address.empty()||resumePage>=0){
            int tab=std::exchange(resumePage,-1);
            if(wanted>=0)tab=std::exchange(wanted,-1);
            if(!r.address.empty()){attach(r.address,tab<0?0:tab);return;}
            if(tab>=0&&r.summary.is_object()){if(!r.problem.empty())info(r.problem);edit(tab);return;}
        }
        if(!view.busy&&wanted>=0)activate(std::exchange(wanted,-1));
        if(!IsWindowVisible(hwnd)){
            if(!r.problem.empty()){
                tray.uFlags=NIF_INFO;wcscpy_s(tray.szInfoTitle,L"infin");wcsncpy_s(tray.szInfo,r.problem.c_str(),_TRUNCATE);
                Shell_NotifyIconW(NIM_MODIFY,&tray);tray.uFlags=NIF_ICON|NIF_MESSAGE|NIF_TIP;
            }
            if(r.kind!="poll")park();
        }
        timer();invalidate();
    }
};
static Application app;
LRESULT CALLBACK windowProc(HWND w,UINT m,WPARAM wp,LPARAM lp){
    if(m==trayCreated){app.addTray();return 0;}
    switch(m){
    case WM_CREATE:
        if(instance::current&&!app.testing)SetPropW(w,instance::marker,reinterpret_cast<HANDLE>(instance::current));
        app.hwnd=w;app.dpi=GetDpiForWindow(w)/96.f;return 0;
    case WM_COMMAND:
        if(app.searchBox&&(HWND)lp==app.searchBox&&HIWORD(wp)==EN_CHANGE){
            wchar_t term[130]{};GetWindowTextW(app.searchBox,term,130);
            app.view.search=term;app.view.scroll=0;app.focus=app.pressed=-1;
            app.view.filterNodes();app.invalidate();return 0;
        }
        break;
    case WM_THEMECHANGED:
    case WM_SETTINGCHANGE:
    case WM_DWMCOMPOSITIONCHANGED:
        if(app.hwnd==w)app.applyTitleTheme();
        break;
    case WM_RESULT:if(auto r=app.worker.take())app.reply(*r);return 0;
    case WM_INLINE:app.inlineMessage();return 0;
    case WM_SHOWWINDOW:app.visibility(wp!=0&&!IsIconic(w));break;
    case WM_MOVE:app.resizePane();break;
    case WM_ERASEBKGND:return 1;
    case WM_PAINT:{PAINTSTRUCT ps;auto dc=BeginPaint(w,&ps);app.paint(dc);EndPaint(w,&ps);return 0;}
    case WM_PRINTCLIENT:app.paint((HDC)wp);return 0;
    case WM_DPICHANGED:{
        app.dpi=HIWORD(wp)/96.f;
        const auto p=(RECT*)lp;SetWindowPos(w,nullptr,p->left,p->top,p->right-p->left,p->bottom-p->top,SWP_NOZORDER|SWP_NOACTIVATE);
        app.resizePane();app.layoutSearch();app.invalidate();return 0;}
    case WM_GETMINMAXINFO:{
        int dpi=GetDpiForWindow(w);if(!dpi)dpi=96;
        RECT box={0,0,MulDiv(900,dpi,96),MulDiv(600,dpi,96)};
        AdjustWindowRectExForDpi(&box,WS_OVERLAPPEDWINDOW,FALSE,0,dpi);
        auto p=(MINMAXINFO*)lp;
        MONITORINFO mi={sizeof(mi)};
        if(GetMonitorInfoW(MonitorFromWindow(w,MONITOR_DEFAULTTONEAREST),&mi))
            p->ptMinTrackSize={std::min(box.right-box.left,mi.rcWork.right-mi.rcWork.left),std::min(box.bottom-box.top,mi.rcWork.bottom-mi.rcWork.top)};
        return 0;}
    case WM_SIZE:
        if(wp==SIZE_MINIMIZED){app.visibility(false);app.park();}
        else{app.resizePane();app.visibility(IsWindowVisible(w));app.timer();}
        app.invalidate();return 0;
    case WM_PATH_CHANGED:
        app.pathDirty=true;app.checkPath();
        if(!app.testing&&!app.quitting)SetTimer(w,7,400,nullptr);
        return 0;
    case WM_TIMECHANGE:app.armSources();break;
    case WM_POWERBROADCAST:
        if(wp==PBT_APMRESUMEAUTOMATIC||wp==PBT_APMRESUMESUSPEND){app.armSources();app.pathDirty=true;app.checkPath();SetTimer(w,7,1300,nullptr);}break;
    case WM_TIMER:
        if(wp==8){KillTimer(w,8);app.banner={};app.invalidate();return 0;}
        if(wp==7){app.checkLink();return 0;}
        if(wp==5){app.checkSources();return 0;}
        if(wp==6&&app.view.background){app.finishSources(true);return 0;}
        if(wp==4){
            KillTimer(w,4);
            if(app.view.page!=1||app.view.editing||app.quitting||!IsWindowVisible(w)||IsIconic(w))return 0;
            if(app.view.test.active()||app.view.busy||app.pending)app.checkPath();
            else if(app.pathDirty){app.pathDirty=false;app.request("refresh");}
            return 0;
        }
        if(wp==1&&!app.pending&&!app.view.busy&&!app.view.test.active()&&!app.view.editing&&app.view.live&&IsWindowVisible(w)&&!IsIconic(w))app.request("poll");
        if(wp==3&&app.view.test.active())app.invalidate();
        if(wp==2&&app.view.editing&&!app.inlineReady)app.failPane();
        return 0;
    case WM_MOUSEMOVE:{
        int id=app.hit(GET_X_LPARAM(lp),GET_Y_LPARAM(lp));
        if(id!=app.hover){app.hover=id;app.invalidate();}
        TRACKMOUSEEVENT track={sizeof(track),TME_LEAVE,w,0};TrackMouseEvent(&track);
        return 0;}
    case WM_MOUSELEAVE:app.hover=-1;app.invalidate();return 0;
    case WM_SETCURSOR:if(LOWORD(lp)==HTCLIENT){
        SetCursor(LoadCursorW(nullptr,app.hover>=0?IDC_HAND:IDC_ARROW));return TRUE;}break;
    case WM_LBUTTONDOWN:SetFocus(w);app.focus=-1;app.pressed=app.hit(GET_X_LPARAM(lp),GET_Y_LPARAM(lp));SetCapture(w);return 0;
    case WM_LBUTTONUP:{
        int id=app.hit(GET_X_LPARAM(lp),GET_Y_LPARAM(lp)),pressed=app.pressed;
        app.pressed=-1;ReleaseCapture();if(pressed==id)app.activate(id);return 0;}
    case WM_MOUSEWHEEL:
        if(app.view.page){app.view.scroll=std::clamp(app.view.scroll-3*GET_WHEEL_DELTA_WPARAM(wp)/120,0,app.view.maxScroll);app.invalidate();}
        return 0;
    case WM_KEYDOWN:
        if(wp==VK_TAB&&app.inlineReady&&GetKeyState(VK_SHIFT)>=0&&(app.focus==11||app.focus<0))app.surface.focus();
        else if(wp==VK_TAB)app.selectFocus(GetKeyState(VK_SHIFT)<0?-1:1);
        else if(wp==VK_RETURN||wp==VK_SPACE)app.activate(app.focus);
        else if(wp==VK_F5)app.activate(Refresh);
        else if(wp==VK_ESCAPE){
            if(app.view.page==4&&!app.view.expanded.empty())app.activate(CollapseRow);
            else if(app.view.page)app.activate(0);else app.hide();
        }
        else if(wp==VK_UP||wp==VK_DOWN||wp==VK_NEXT||wp==VK_PRIOR){
            int step=(wp==VK_NEXT||wp==VK_PRIOR)?6:1;
            app.view.scroll=std::clamp(app.view.scroll+(wp==VK_UP||wp==VK_PRIOR?-step:step),0,app.view.maxScroll);app.invalidate();
        }else if(GetKeyState(VK_CONTROL)<0){
            if(wp=='F'&&app.view.page==1&&app.searchBox&&IsWindowVisible(app.searchBox)){SetFocus(app.searchBox);SendMessageW(app.searchBox,EM_SETSEL,0,-1);}
            else if(wp=='Q')app.quit();else if(wp=='O')app.activate(Import);
            else if(wp>='1'&&wp<='5')app.activate(int(wp-'1'));
        }
        return 0;
    case WM_COPYDATA:{
        if(app.quitting||app.testing||!app.importURI.empty())return 0;
        auto uri=webimport::receive(reinterpret_cast<const COPYDATASTRUCT*>(lp));
        if(uri.empty())return 0;
        app.importURI=std::move(uri);
        PostMessageW(w,WM_REOPEN,0,0);
        return 1;
    }
    case WM_REOPEN:if(!app.quitting){app.raise();app.deliverImport();}return 0;
    case WM_TRAY:
        if(lp==WM_LBUTTONUP||lp==NIN_BALLOONUSERCLICK)app.raise();
        if(lp==WM_RBUTTONUP)app.menu();return 0;
    case WM_CLOSE:app.hide();return 0;
    case WM_QUERYENDSESSION:return TRUE;
    case WM_ENDSESSION:if(wp)app.quit(true);return 0;
    case WM_DESTROY:RemovePropW(w,instance::marker);PostQuitMessage((int)GetWindowLongPtrW(w,GWLP_USERDATA));return 0;
    }
    return DefWindowProcW(w,m,wp,lp);
}
int WINAPI wWinMain(HINSTANCE h,HINSTANCE,LPWSTR args,int show){
    struct Apartment {
        HRESULT status=CoInitializeEx(nullptr,COINIT_APARTMENTTHREADED);
        ~Apartment(){if(SUCCEEDED(status))CoUninitialize();}
    } apartment;
    SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32|LOAD_LIBRARY_SEARCH_APPLICATION_DIR);
    SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);
    const bool silent=wcscmp(args,L"--silent")==0;
    app.testing=wcscmp(args,L"--self-test")==0;
    Handle single;
    if(!webimport::argument(app.importURI)){
        MessageBoxW(nullptr,L"网页导入链接无效，请联系配置提供者。",L"infin",MB_OK|MB_ICONWARNING);
        return 2;
    }
    if(!instance::acquire(single,silent,app.testing,app.importURI))return app.testing?4:0;
    GdiplusStartupInput gd;ULONG_PTR gdToken;
    if(GdiplusStartup(&gdToken,&gd,nullptr)!=Ok)return 5;
    WNDCLASSW wc={};wc.hInstance=h;wc.lpfnWndProc=windowProc;wc.lpszClassName=cls;
    wc.style=CS_HREDRAW|CS_VREDRAW;
    wc.hCursor=LoadCursorW(nullptr,IDC_ARROW);
    wc.hIcon=LoadIconW(h,MAKEINTRESOURCEW(101));
    app.logo=(HICON)LoadImageW(h,MAKEINTRESOURCEW(101),IMAGE_ICON,64,64,0);
    RegisterClassW(&wc);
    UINT dpi=GetDpiForSystem();
    RECT desktop={};SystemParametersInfoW(SPI_GETWORKAREA,0,&desktop,0);
    int sw=desktop.right-desktop.left,sh=desktop.bottom-desktop.top;
    RECT box={0,0,MulDiv(1100,dpi,96),MulDiv(710,dpi,96)};
    AdjustWindowRectExForDpi(&box,WS_OVERLAPPEDWINDOW,FALSE,0,dpi);
    int width=std::min(sw, int(box.right-box.left)),height=std::min(sh,int(box.bottom-box.top));
    HWND w=CreateWindowExW(0,cls,L"infin · 概览",WS_OVERLAPPEDWINDOW|WS_CLIPCHILDREN,desktop.left+(sw-width)/2,desktop.top+(sh-height)/2,width,height,nullptr,nullptr,h,nullptr);
    if(!w)return 6;
    // Use the Windows preference until WebView reports the saved app theme.
    DWORD light=1,size=sizeof(light);
    if(RegGetValueW(HKEY_CURRENT_USER,L"Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize",
                    L"AppsUseLightTheme",RRF_RT_REG_DWORD,nullptr,&light,&size)==ERROR_SUCCESS)
        app.darkTitle=!light;
    app.applyTitleTheme();
    HANDLE routeHandle=nullptr,addressHandle=nullptr;
    NotifyRouteChange2(AF_UNSPEC,routeChanged,w,FALSE,&routeHandle);
    NotifyUnicastIpAddressChange(AF_UNSPEC,addressChanged,w,FALSE,&addressHandle);
    HANDLE hintHandle=app.testing?nullptr:linknotice::subscribe(hintChanged,w);
    app.addTray();app.checkLink();app.worker.start(w);
    if(!silent||!app.onTray||app.testing){
        if(!app.testing){app.view.editing=true;ShowWindow(w,show);UpdateWindow(w);}
        app.request(app.testing?"refresh":"startup");
    }else{
        wchar_t local[32768]={};
        if(GetEnvironmentVariableW(L"LOCALAPPDATA",local,32768)&&exists(wstring(local)+L"\\infin\\native\\state.bin"))
            app.request("startup");
        else {app.view.busy=false;app.waitingForWindow=true;}
    }
    MSG msg;
    while(GetMessageW(&msg,nullptr,0,0)>0){
        if(msg.message==WM_KEYDOWN&&msg.hwnd&&msg.hwnd==app.searchBox){
            if(msg.wParam==VK_ESCAPE||msg.wParam==VK_RETURN||msg.wParam==VK_TAB){
                if(msg.wParam==VK_ESCAPE)SetWindowTextW(app.searchBox,L"");
                SetFocus(w);continue;
            }
            if(GetKeyState(VK_CONTROL)<0&&(msg.wParam=='Q'||msg.wParam=='F'||msg.wParam=='O'||(msg.wParam>='1'&&msg.wParam<='5'))){
                SetFocus(w);SendMessageW(w,WM_KEYDOWN,msg.wParam,msg.lParam);continue;
            }
        }
        TranslateMessage(&msg);DispatchMessageW(&msg);
    }
    if(hintHandle)CancelMibChangeNotify2(hintHandle);
    if(routeHandle)CancelMibChangeNotify2(routeHandle);
    if(addressHandle)CancelMibChangeNotify2(addressHandle);
    if(app.searchFont)DeleteObject(app.searchFont);
    if(app.logo)DestroyIcon(app.logo);
    GdiplusShutdown(gdToken);
    return (int)msg.wParam;
}
