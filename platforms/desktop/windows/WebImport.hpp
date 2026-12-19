#pragma once
#include <windows.h>
#include <shellapi.h>
#include <shlobj.h>
#include <string>
#include <string_view>

namespace webimport {
using std::wstring;
using std::wstring_view;
constexpr ULONG_PTR id=0x494e4631;
constexpr size_t limit=8192;

// Accept one opaque URI as data only. The workspace validates the decoded
// HTTPS destination and obtains permission before it requests any bytes.
inline bool valid(wstring_view uri){
    if(uri.size()>limit||(!uri.starts_with(L"infin://import?")&&!uri.starts_with(L"infin://import/?")))return false;
    for(wchar_t c:uri)if(c<=32||c>=127||c==L'"'||c==L'\\'||c==L'#')return false;
    return true;
}
inline bool argument(wstring& uri){
    int count=0;
    auto args=CommandLineToArgvW(GetCommandLineW(),&count);
    if(!args)return false;
    bool ok=true;
    if(count>1&&wstring_view(args[1])==L"--web-import"){
        ok=count==3&&valid(args[2]);
        if(ok)uri=args[2];
    }
    LocalFree(args);
    return ok;
}
inline bool send(HWND target,const wstring& uri){
    COPYDATASTRUCT packet{id,DWORD(uri.size()*sizeof(wchar_t)),const_cast<wchar_t*>(uri.data())};
    DWORD_PTR result=0;
    return SendMessageTimeoutW(target,WM_COPYDATA,0,reinterpret_cast<LPARAM>(&packet),
        SMTO_ABORTIFHUNG|SMTO_BLOCK,2000,&result)&&result==1;
}
inline wstring receive(const COPYDATASTRUCT* packet){
    if(!packet||packet->dwData!=id||!packet->lpData||!packet->cbData||
       packet->cbData>limit*sizeof(wchar_t)||packet->cbData%sizeof(wchar_t))return {};
    wstring uri(static_cast<const wchar_t*>(packet->lpData),packet->cbData/sizeof(wchar_t));
    return valid(uri)?uri:wstring{};
}

constexpr wchar_t key[]=L"Software\\Classes\\infin";
constexpr wchar_t commandKey[]=L"Software\\Classes\\infin\\shell\\open\\command";
constexpr wchar_t title[]=L"URL:infin";
inline wstring read(const wchar_t* path,const wchar_t* name=nullptr){
    DWORD bytes=0;
    if(RegGetValueW(HKEY_CURRENT_USER,path,name,RRF_RT_REG_SZ,nullptr,nullptr,&bytes)!=ERROR_SUCCESS||
       !bytes||bytes>65536)return {};
    wstring value(bytes/sizeof(wchar_t),0);
    if(RegGetValueW(HKEY_CURRENT_USER,path,name,RRF_RT_REG_SZ,nullptr,value.data(),&bytes)!=ERROR_SUCCESS)return {};
    value.resize(wcslen(value.c_str()));
    return value;
}
inline bool put(const wchar_t* path,const wchar_t* name,const wstring& value){
    return RegSetKeyValueW(HKEY_CURRENT_USER,path,name,REG_SZ,value.c_str(),
        DWORD((value.size()+1)*sizeof(wchar_t)))==ERROR_SUCCESS;
}
inline wstring command(const wstring& exe){
    return L"\""+exe+L"\" --web-import \"%1\"";
}
inline wstring status(const wstring& exe){
    auto existing=read(commandKey);
    if(existing.empty())return L"off";
    if(read(key)!=title)return L"foreign";
    if(existing!=command(exe))return L"other";
    return L"on";
}
inline bool toggle(const wstring& exe,bool enable){
    if(exe.empty())return false;
    const auto before=status(exe);
    if(before==L"foreign")return false;
    if(enable){
        if(!put(key,nullptr,title)||!put(key,L"URL Protocol",L"")||
           !put(commandKey,nullptr,command(exe)))return false;
    }else{
        if(before!=L"on")return false;
        if(RegDeleteKeyValueW(HKEY_CURRENT_USER,commandKey,nullptr)!=ERROR_SUCCESS)return false;
        RegDeleteKeyValueW(HKEY_CURRENT_USER,key,L"URL Protocol");
        RegDeleteKeyValueW(HKEY_CURRENT_USER,key,nullptr);
    }
    SHChangeNotify(SHCNE_ASSOCCHANGED,SHCNF_IDLIST,nullptr,nullptr);
    return status(exe)==(enable?L"on":L"off");
}
}
