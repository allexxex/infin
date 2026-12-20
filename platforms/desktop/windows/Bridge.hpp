#pragma once
#define NOMINMAX
#define WIN32_LEAN_AND_MEAN
#ifndef UNICODE
#define UNICODE
#endif
#define _UNICODE
#define _WIN32_WINNT 0x0A00
#include <windows.h>
#include <shellapi.h>
#include <shlobj.h>
#include <cstring>
#include <winhttp.h>
#include <algorithm>
#include <atomic>
#include <condition_variable>
#include <deque>
#include <memory>
#include <mutex>
#include <thread>
#include <future>
#include <vector>
#include <string>
#include <array>
#include <json.hpp>

using Json=nlohmann::json;
using std::wstring;
using std::string;
using std::vector;
inline wstring wide(const string &s) {
    if(s.empty()) return {};
    int n=MultiByteToWideChar(CP_UTF8,0,s.data(),(int)s.size(),nullptr,0);
    wstring r(n,0);
    MultiByteToWideChar(CP_UTF8,0,s.data(),(int)s.size(),r.data(),n);
    return r;
}
inline string utf(const wstring &s) {
    int n=WideCharToMultiByte(CP_UTF8,0,s.data(),(int)s.size(),nullptr,0,nullptr,nullptr);
    string r(n,0);
    if(n) WideCharToMultiByte(CP_UTF8,0,s.data(),(int)s.size(),r.data(),n,nullptr,nullptr);
    return r;
}
inline wstring directory() {
    wchar_t file[32768]={};
    GetModuleFileNameW(nullptr,file,32768);
    wstring s=file;
    return s.substr(0,s.rfind(L'\\'));
}
inline const wstring root=directory();
inline bool exists(const wstring& file){return GetFileAttributesW(file.c_str())!=INVALID_FILE_ATTRIBUTES;}
inline bool setting(const wchar_t* key){
    DWORD v=0,size=sizeof(v);
    return RegGetValueW(HKEY_CURRENT_USER,L"Software\\InfinDesktop",key,RRF_RT_REG_DWORD,nullptr,&v,&size)==ERROR_SUCCESS && v;
}
inline bool setOpt(const wchar_t* key,bool value) {
    DWORD v=value;
    return RegSetKeyValueW(HKEY_CURRENT_USER,L"Software\\InfinDesktop",key,REG_DWORD,&v,sizeof(v))==ERROR_SUCCESS;
}
inline wstring initialMode(bool startup) {
    if(setting(L"NativeBundled"))return L"--core .\\sing-box.exe";
    if(startup&&setting(L"NativeUpdates"))return L"--auto-update";
    wchar_t appData[32768]={};
    if(GetEnvironmentVariableW(L"APPDATA",appData,32768)&&exists(wstring(appData)+L"\\infin\\cores\\current.json"))return L"--managed-core";
    return L"--core .\\sing-box.exe";
}
struct Handle {
    HANDLE h=nullptr;
    Handle()=default;
    Handle(const Handle&)=delete;
    ~Handle(){close();}
    void close(){if(h&&h!=INVALID_HANDLE_VALUE)CloseHandle(h);h=nullptr;}
    bool running()const{return h&&WaitForSingleObject(h,0)==WAIT_TIMEOUT;}
};
// Only the exact handoff shipped with this build may stage a previously
// verified shortcut. Nothing from HTML or from the receipt becomes a command.
inline bool stagePrevious(){
    auto resource=FindResourceW(nullptr,MAKEINTRESOURCEW(103),RT_RCDATA);
    auto data=resource?LoadResource(nullptr,resource):nullptr;
    auto script=data?LockResource(data):nullptr;
    auto length=resource?SizeofResource(nullptr,resource):0;
    if(!script||!length||length>65536)return false;
    auto dir=root.substr(0,root.rfind(L'\\'));
    const wstring helper=dir.substr(0,dir.rfind(L'\\'))+L"\\infin-本地试用\\Use-InfinPreview.ps1";
    Handle guard;
    guard.h=CreateFileW(helper.c_str(),GENERIC_READ,FILE_SHARE_READ,nullptr,OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,nullptr);
    if(guard.h==INVALID_HANDLE_VALUE||GetFileSize(guard.h,nullptr)!=length)return false;
    std::vector<char> bytes(length);
    DWORD size=0;
    if(!ReadFile(guard.h,bytes.data(),length,&size,nullptr)||size!=length||std::memcmp(script,bytes.data(),length))return false;
    PWSTR base=nullptr;
    if(FAILED(SHGetKnownFolderPath(FOLDERID_ProgramFiles,KF_FLAG_DEFAULT,nullptr,&base)))return false;
    const wstring shell=wstring(base)+L"\\PowerShell\\7\\pwsh.exe";
    CoTaskMemFree(base);
    wstring cmd=L"\""+shell+L"\" -NoProfile -NonInteractive -File \""+helper+L"\" -Rollback -NextLaunch -From 0.3.14";
    STARTUPINFOW si{sizeof(si)};
    PROCESS_INFORMATION pi{};
    if(!CreateProcessW(shell.c_str(),cmd.data(),nullptr,nullptr,FALSE,CREATE_NO_WINDOW,nullptr,root.c_str(),&si,&pi))return false;
    CloseHandle(pi.hThread);
    Handle child;
    child.h=pi.hProcess;
    DWORD code=1;
    return WaitForSingleObject(child.h,INFINITE)==WAIT_OBJECT_0 && GetExitCodeProcess(child.h,&code) && code==0;
}
inline bool holdingSession(const Json& state){
    return state.value("running",true)||state.value("lab",false)||state.value("gateway",false)||state.value("mesh",false)||state.value("httpsDebug",false);
}
struct Http {
    HINTERNET h=nullptr;
    void close(){if(h)WinHttpCloseHandle(h);h=nullptr;}
    ~Http(){close();}
};

// Only the local service inherits the stdin/stdout pipes used to bootstrap the session.
struct Child {
    Handle proc,send,receive;
    bool write(const string &s) {
        DWORD size=0;
        return send.h && WriteFile(send.h,s.data(),DWORD(s.size()),&size,nullptr) && size==s.size();
    }
    bool create(const wstring& file,const wstring& args){
        send.close();receive.close();proc.close();
        SECURITY_ATTRIBUTES sa={sizeof(sa),nullptr,TRUE};
        Handle src,dst,err;
        if(!CreatePipe(&src.h,&send.h,&sa,0)||!SetHandleInformation(send.h,HANDLE_FLAG_INHERIT,0))return false;
        if(!CreatePipe(&receive.h,&dst.h,&sa,0)||!SetHandleInformation(receive.h,HANDLE_FLAG_INHERIT,0))return false;
        err.h=CreateFileW(L"NUL",GENERIC_WRITE,FILE_SHARE_READ|FILE_SHARE_WRITE,&sa,OPEN_EXISTING,0,nullptr);
        if(err.h==INVALID_HANDLE_VALUE)return false;
        const wstring exe=root+L"\\app\\"+file;
        wstring cmd=L"\""+exe+L"\" "+args;
        STARTUPINFOW si={};
        si.cb=sizeof(si);si.dwFlags=STARTF_USESTDHANDLES;
        si.hStdInput=src.h;si.hStdOutput=dst.h;si.hStdError=err.h;
        PROCESS_INFORMATION pi={};
        if(!CreateProcessW(exe.c_str(),cmd.data(),nullptr,nullptr,TRUE,CREATE_NO_WINDOW,
                           nullptr,(root+L"\\app").c_str(),&si,&pi))return false;
        CloseHandle(pi.hThread);proc.h=pi.hProcess;
        return true;
    }
    bool line(string& s,ULONGLONG end,const std::atomic<bool>& ending) {
        s.clear();
        while(!ending && GetTickCount64()<end && s.size()<4096) {
            DWORD n=0;
            if(!PeekNamedPipe(receive.h,nullptr,0,nullptr,&n,nullptr))return false;
            if(n==0) {
                if(!proc.running())return false;
                Sleep(8);
                continue;
            }
            char b=0;
            if(!ReadFile(receive.h,&b,1,&n,nullptr)||!n)return false;
            if(b=='\n')return true;
            if(b!='\r')s.push_back(b);
        }
        return false;
    }
    void shutdown() {
        if(proc.running())write("exit\n");
        send.close();
        if(proc.h)WaitForSingleObject(proc.h,8000);
        receive.close();proc.close();
    }
};

struct Service {
    const std::atomic<bool>& ending;
    explicit Service(const std::atomic<bool>& flag):ending(flag){}
    Child host;
    Http session,connection;
    string address;
    wstring headers;
    bool startup=true;
    void close(){
        host.shutdown();connection.close();session.close();
        address.clear();headers.clear();
    }
    ~Service(){close();}
    bool start(wstring mode=L"") {
        if(host.proc.running()&&mode.empty()&&connection.h)return true;
        close();
        if(mode.empty())mode=initialMode(startup);
        startup=false;
        const auto flags=L"--desktop --port 18652 "+mode+(setting(L"NativeDoh")?L" --subscription-doh":L"");
        if(!host.create(L"infin-console.exe",flags))return false;
        const string prefix="infin-window http://127.0.0.1:18652/?desktop=1#token=";
        ULONGLONG deadline=GetTickCount64()+(mode==L"--auto-update"?165000:13000);
        string line;
        while(host.line(line,deadline,ending)){
            if(line=="infin-ready"){
                if(!host.write("window\n"))break;
                continue;
            }
            if(line.rfind(prefix,0)!=0)continue;
            auto token=line.substr(prefix.size());
            if(token.size()!=64 || token.find_first_not_of("0123456789abcdef")!=string::npos)break;
            address=line.substr(13);
            headers=L"Authorization: Bearer "+wide(token)+L"\r\nContent-Type: application/json\r\n";
            session.h=WinHttpOpen(L"infin/desktop",WINHTTP_ACCESS_TYPE_NO_PROXY,nullptr,nullptr,0);
            if(!session.h)break;
            WinHttpSetTimeouts(session.h,1500,2000,5000,50000);
            connection.h=WinHttpConnect(session.h,L"127.0.0.1",18652,0);
            if(connection.h)return true;
            break;
        }
        close();
        return false;
    }
    Json call(const wstring& endpoint,const Json& body=nullptr) {
        if(!host.proc.running()||!connection.h)throw std::runtime_error("disconnected");
        Http req;
        req.h=WinHttpOpenRequest(connection.h,body.is_null()?L"GET":L"POST",(L"/api/"+endpoint).c_str(),
                                 nullptr,WINHTTP_NO_REFERER,WINHTTP_DEFAULT_ACCEPT_TYPES,0);
        DWORD disable=WINHTTP_DISABLE_REDIRECTS|WINHTTP_DISABLE_COOKIES;
        if(!req.h||!WinHttpSetOption(req.h,WINHTTP_OPTION_DISABLE_FEATURE,&disable,sizeof(disable)))throw std::runtime_error("request");
        string in=body.is_null()?"":body.dump(),out;
        if(!WinHttpSendRequest(req.h,headers.c_str(),DWORD(-1),in.empty()?nullptr:in.data(),DWORD(in.size()),DWORD(in.size()),0)
            || !WinHttpReceiveResponse(req.h,nullptr))throw std::runtime_error("connection");
        char buf[16384]; DWORD n=0;
        for(;;) {
            if(!WinHttpReadData(req.h,buf,sizeof(buf),&n))throw std::runtime_error("read");
            if(!n)break;
            if(out.size()+n>(16u<<20))throw std::runtime_error("size");
            out.append(buf,n);
        }
        return Json::parse(out);
    }
};
struct Request {
    string kind;Json data=nullptr;
    int page=0;
};
struct Reply {
    string kind;
    Json summary=nullptr,traffic=nullptr,result=nullptr;
    wstring problem;
    int page=0;
    wstring address;
    bool measurement()const{return kind=="delay"||kind=="bandwidth"||kind=="probe";}
};
constexpr UINT WM_RESULT=WM_APP+1;
struct Worker {
    HWND hwnd=nullptr;
    std::mutex mutex;
    std::condition_variable wake;
    std::deque<Request> jobs;
    std::thread thread;
    std::deque<std::unique_ptr<Reply>> completed;
    std::atomic<bool> ending{false},cancelProbe{false};
    bool request(Request q) {
        std::lock_guard guard(mutex);
        if(ending||(q.kind=="poll"&&!jobs.empty()))return false;
        if(q.kind=="refresh"&&!jobs.empty()&&jobs.back().kind=="refresh")jobs.pop_back();
        jobs.push_back(std::move(q));wake.notify_one();return true;
    }
    void stop(){
        {std::lock_guard guard(mutex);ending=true;jobs.clear();wake.notify_one();}
        if(thread.joinable())thread.join();
    }
    void submit(std::unique_ptr<Reply> reply) {
        std::lock_guard guard(mutex);
        if(ending)return;
        completed.push_back(std::move(reply));
        if(!PostMessageW(hwnd,WM_RESULT,0,0))completed.pop_back();
    }
    std::unique_ptr<Reply> take(){
        std::lock_guard guard(mutex);
        if(completed.empty())return {};
        auto r=std::move(completed.front());completed.pop_front();return r;
    }
    void run(){
        Service server(ending);
        ULONGLONG nextStatus=0, nextHealth=0;
        bool monitoring=false;
        Json lastLogs=nullptr;
        for(;;){
            // No controller is launched for notifications. A running session is
            // queried locally, independently of the selected tab and window state.
            if(!ending && GetTickCount64()>=nextHealth){
                nextHealth=GetTickCount64()+3000;
                bool running=server.host.proc.running();
                if(running||(monitoring&&server.host.proc.h)){
                    auto r=std::make_unique<Reply>();r->kind="health";
                    try{
                        if(running)r->result=server.call(L"desktop/health");
                        else r->result=Json{{"link","service"}};
                    }catch(...){r->result=Json{{"link","unknown"}};}
                    submit(std::move(r));
                }
                monitoring=running;
            }
            Request q;
            {
                std::unique_lock lock(mutex);
                if(server.host.proc.h){
                    auto now=GetTickCount64();
                    if(!wake.wait_for(lock,std::chrono::milliseconds(nextHealth>now?nextHealth-now:0),[&]{return ending||!jobs.empty();}))continue;
                }else{
                    monitoring=false;
                    wake.wait(lock,[&]{return ending||!jobs.empty();});
                }
                if(ending)break;
                q=std::move(jobs.front());jobs.pop_front();
            }
            if(q.kind=="park"){
                try{if(server.host.proc.running()&&!holdingSession(server.call(L"status")))server.close();}catch(...){}
                continue;
            }
            auto reply=std::make_unique<Reply>();
            reply->kind=q.kind;reply->page=q.page;
            try{
                if(q.kind=="preview-restore"){
                    if(!stagePrevious())reply->problem=L"上一版本验证或切换失败";
                    submit(std::move(reply));continue;
                }
                const bool change=q.kind=="update"||q.kind=="rollback"||q.kind=="bundled";
                const auto local=L"--core .\\sing-box.exe";
                wstring setup=q.kind=="update"?L"--auto-update":q.kind=="rollback"?L"--rollback-core":q.kind=="bundled"?local:L"";
                bool started=server.start(setup);
                if(started&&change){
                    Json st=server.call(L"status");
                    if(!st.value("available",false)||st.value("updateInfo","").starts_with("未完成操作")){
                        started=false;
                    }else{
                        const bool chooseLocal=q.kind=="bundled";
                        if(!setOpt(L"NativeBundled",chooseLocal)||(chooseLocal&&!setOpt(L"NativeUpdates",false)))
                            reply->problem=L"本次已切换内核，无法保存下次启动选项。";
                        else reply->problem=chooseLocal?L"已切换到随附内核。":wide(st.value("updateInfo","已切换受管内核。"));
                        lastLogs=nullptr;
                    }
                }
                if(!started&&(change||q.kind=="startup")){
                    started=(change&&server.start(initialMode(false)))||server.start(local);
                    if(started)reply->problem=L"所选内核未通过校验或无法下载。已恢复可用内核，请检查版本。";
                }
                if(!started){
                    reply->problem=L"无法启动本机服务。请检查 18652 端口及 app 目录中的程序。";
                    submit(std::move(reply));continue;
                }
                Json result=nullptr;
                if(q.kind=="surface"||q.kind=="sync"){
                    reply->address=wide(server.address);
                    submit(std::move(reply));continue;
                }
                if(q.kind=="stop")result=server.call(L"stop",Json::object());
                else if(q.kind=="action")result=server.call(L"desktop/action",q.data);
                else if(q.kind=="smart")result=server.call(L"smart",q.data);
                else if(q.kind=="probe"){
                    if(!ending&&!cancelProbe){
                        auto op=std::async(std::launch::async,[&]{return server.call(L"probe",q.data);});
                        bool stopped=false;
                        while(op.wait_for(std::chrono::milliseconds(80))!=std::future_status::ready){
                            if((ending||cancelProbe)&&!stopped){
                                try{stopped=server.call(L"probe/cancel",Json{{"id",q.data.value("id","")}}).value("stopped",false);}catch(...){break;}
                            }
                        }
                        result=op.get();
                    }
                }
                else if(q.kind=="delay"||q.kind=="bandwidth")result=server.call(wide(q.kind),q.data);
                if(result.is_object()&&!result.value("ok",true))
                    reply->problem=wide(result.value("error","未能完成操作"));
                reply->result=std::move(result);
                if(q.kind!="poll"||GetTickCount64()>=nextStatus||q.page==1||q.page==8){
                    nextStatus=GetTickCount64()+7000;
                    reply->summary=server.call(L"desktop/summary");
                    if(!reply->summary.value("ok",false)) {
                        reply->problem=wide(reply->summary.value("error","无法读取已保存的配置"));
                        reply->summary=nullptr;
                    }
                }
                const bool live=reply->summary.is_object()?reply->summary.value("running",false):q.kind=="poll";
                if(q.page==8){
                    if(live||lastLogs.is_null())lastLogs=server.call(L"logs");
                    reply->result=lastLogs;
                }
                if(live&&(q.page==0||q.page==4)){
                    auto t=server.call(L"connections");
                    if(t.contains("connections")||t.contains("downloadTotal")){
                        if(q.page==0){
                            t["count"]=t["connections"].size();
                            t.erase("connections");
                        }
                        reply->traffic=std::move(t);
                    } else if(q.kind=="poll")reply->summary=server.call(L"desktop/summary");
                }
                // Keep the desktop session alive for the initial full-window WebView.
                if((q.kind=="startup"||change)&&reply->summary.is_object())reply->address=wide(server.address);
                // The embedded view owns a lease on this session until it hands control back.
                if(reply->address.empty()&&reply->summary.is_object()&&!holdingSession(reply->summary)){
                    if(q.kind=="stop")lastLogs=server.call(L"logs");
                    server.close();
                }
            }catch(...){reply->problem=L"本机服务暂不可用，请点击刷新重试。";}
            submit(std::move(reply));
        }
    }
    void start(HWND w){hwnd=w;thread=std::thread([this]{run();});}
};
