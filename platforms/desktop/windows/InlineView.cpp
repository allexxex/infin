#ifndef NOMINMAX
#define NOMINMAX
#endif
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0A00
#endif
#include "InlineView.hpp"
#include <commdlg.h>
#include <objbase.h>
#include <wrl/client.h>

// Mingw-w64's GUID specializations do not include the WebView2 SDK. LLVM
// accepts MIDL's UUID declarations natively with -fms-extensions.
#if defined(__MINGW32__) && defined(__clang__)
#undef MIDL_INTERFACE
#define MIDL_INTERFACE(id) struct __declspec(uuid(id))
#undef __uuidof
#endif
#include <WebView2.h>
#include <atomic>
#include <map>
#include <string_view>
#include <utility>

namespace {
using Microsoft::WRL::ComPtr;
using std::wstring;
using std::wstring_view;
constexpr wchar_t page[] = L"http://127.0.0.1:18652/?desktop=1";
constexpr wchar_t origin[] = L"http://127.0.0.1:18652/";
constexpr wchar_t startURL[] = L"http://127.0.0.1:18652/?desktop=1#token=";

bool validURL(wstring_view url) {
    if (!url.starts_with(startURL)) return false;
    url.remove_prefix(std::size(startURL)-1);
    return url.size()==64 && url.find_first_not_of(L"0123456789abcdef")==wstring::npos;
}
bool blobURL(wstring_view url) {
    constexpr wstring_view head=L"blob:http://127.0.0.1:18652/";
    if (!url.starts_with(head)) return false;
    url.remove_prefix(head.size());
    return url.size()==36 && url.find_first_not_of(L"0123456789abcdefABCDEF-")==wstring::npos;
}
struct Text {
    LPWSTR data=nullptr;
    ~Text() { CoTaskMemFree(data); }
    wstring_view value() const { return data ? wstring_view(data) : wstring_view(); }
};

// WRL::Callback isn't shipped by LLVM-MinGW. Bind the actual Invoke signature
// from the SDK so every event uses the correct COM calling convention.
template<class Interface, class Signature = decltype(&Interface::Invoke)> class Handler;
template<class Interface, class... A>
class Handler<Interface, HRESULT(STDMETHODCALLTYPE Interface::*)(A...)> final : public Interface {
    std::atomic<ULONG> refs{1};
    std::function<HRESULT(A...)> fn;
public:
    explicit Handler(std::function<HRESULT(A...)> f) : fn(std::move(f)) {}
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void** out) override {
        if (!out) return E_POINTER;
        *out=nullptr;
        if (id!=IID_IUnknown && id!=__uuidof(Interface)) return E_NOINTERFACE;
        *out=static_cast<Interface*>(this);
        AddRef();
        return S_OK;
    }
    ULONG STDMETHODCALLTYPE AddRef() override { return ++refs; }
    ULONG STDMETHODCALLTYPE Release() override {
        auto remaining=--refs;
        if (!remaining) delete this;
        return remaining;
    }
    HRESULT STDMETHODCALLTYPE Invoke(A... args) override {
        try { return fn(args...); } catch (...) { return E_FAIL; }
    }
};
template<class I, class F> ComPtr<I> handler(F fn) {
    ComPtr<I> out;
    out.Attach(new Handler<I>(std::move(fn)));
    return out;
}
template<class T, class From> ComPtr<T> query(From* ptr) {
    ComPtr<T> result;
    if (ptr) ptr->QueryInterface(__uuidof(T), reinterpret_cast<void**>(result.GetAddressOf()));
    return result;
}

using CreateEnvironment = decltype(&CreateCoreWebView2EnvironmentWithOptions);
CreateEnvironment loadRuntime() {
    wchar_t path[32768]{};
    DWORD n=GetModuleFileNameW(nullptr,path,DWORD(std::size(path)));
    if (!n || n>=std::size(path)) return nullptr;
    auto slash=wstring_view(path,n).rfind(L'\\');
    if (slash==wstring::npos) return nullptr;
    auto full=wstring(path,slash+1)+L"app\\WebView2Loader.dll";
    // Keep the single loader module alive while asynchronous callbacks can run.
    HMODULE module=LoadLibraryExW(full.c_str(),nullptr,LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (!module) return nullptr;
    return reinterpret_cast<CreateEnvironment>(GetProcAddress(module,"CreateCoreWebView2EnvironmentWithOptions"));
}
wstring profileFolder() {
    wchar_t base[32768]{};
    DWORD n=GetEnvironmentVariableW(L"LOCALAPPDATA",base,DWORD(std::size(base)));
    if (n<3 || n>=std::size(base) || base[1]!=L':' || base[2]!=L'\\') return {};
    wstring dir(base,n);
    for (auto part : {L"\\infin",L"\\EditorWebView"}) {
        dir+=part;
        if (!CreateDirectoryW(dir.c_str(),nullptr) && GetLastError()!=ERROR_ALREADY_EXISTS) return {};
    }
    return dir;
}

// WebView2 events must return before showing a modal native file picker.
// This STA timer is one-shot and has no top-level window or worker process.
thread_local std::map<UINT_PTR, std::function<void()>> pending;
void CALLBACK onDeferred(HWND,UINT,UINT_PTR id,DWORD) {
    KillTimer(nullptr,id);
    auto job=pending.extract(id);
    if (job) { try { job.mapped()(); } catch (...) {} }
}
bool defer(std::function<void()> job) {
    auto id=SetTimer(nullptr,0,USER_TIMER_MINIMUM,onDeferred);
    if (!id) return false;
    pending.emplace(id,std::move(job));
    return true;
}
bool choosePath(HWND parent, ICoreWebView2DownloadStartingEventArgs* args) {
    Text suggested;
    args->get_ResultFilePath(&suggested.data);
    auto name=suggested.value();
    name.remove_prefix(name.find_last_of(L"\\/")+1);
    const bool har=name==L"infin-redacted.har";
    const bool pem=name==L"infin-debug-ca.pem",wg=name==L"infin-wg.conf";
    const bool strategy=name==L"infin-strategy.conf";
    if (!har&&!pem&&!wg&&!strategy&&name!=L"infin-strategy.json"&&name!=L"infin-backup.json"&&name!=L"infin-runtime.json"&&name!=L"infin-config.json"&&name!=L"infin-usage.json") name=L"infin-export.json";
    wchar_t path[32768]{};
    name.copy(path,name.size());
    OPENFILENAMEW save={};
    save.lStructSize=sizeof(save);
    save.hwndOwner=parent;
    save.lpstrFilter=strategy?L"infin 策略 (*.conf)\0*.conf\0":pem?L"PEM public certificate (*.pem)\0*.pem\0":wg?L"WireGuard (*.conf)\0*.conf\0":har?L"HTTP Archive (*.har)\0*.har\0":L"JSON 文件 (*.json)\0*.json\0";
    save.lpstrFile=path;
    save.nMaxFile=DWORD(std::size(path));
    save.lpstrDefExt=pem?L"pem":(wg||strategy)?L"conf":har?L"har":L"json";
    save.lpstrTitle=har?L"导出脱敏会话":L"导出文件";
    save.Flags=OFN_EXPLORER|OFN_OVERWRITEPROMPT|OFN_PATHMUSTEXIST|OFN_NOCHANGEDIR;
    return GetSaveFileNameW(&save) && SUCCEEDED(args->put_ResultFilePath(path));
}
} // namespace

struct InlineView::State : std::enable_shared_from_this<InlineView::State> {
    HWND owner=nullptr;
    RECT bounds{};
    wstring address;
    Notify notify;
    bool visible=true,active=true,requestFocus=false,loaded=false;
    ComPtr<ICoreWebView2Environment> environment;
    ComPtr<ICoreWebView2Controller> controller;
    ComPtr<ICoreWebView2> web;

    bool isPage(wstring_view location) const { return location==page || location==address; }
    void close() {
        active=false;
        loaded=false;
        if (controller) {
            controller->put_IsVisible(FALSE);
            controller->Close();
        }
        web.Reset();controller.Reset();environment.Reset();
        notify=nullptr;
        SecureZeroMemory(address.data(),address.size()*sizeof(wchar_t));
        address.clear();
    }
    void fail() {
        if (!active) return;
        active=false;
        if (controller) controller->put_IsVisible(FALSE);
        auto callback=notify;
        if (callback) callback(L"error");
    }
    void show() {
        if (!controller || !active) return;
        controller->put_Bounds(bounds);
        controller->NotifyParentWindowPositionChanged();
        controller->put_IsVisible(visible && loaded);
        if (visible && loaded && requestFocus) {
            requestFocus=false;
            controller->MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC);
        }
    }
    bool secureSettings() {
        ComPtr<ICoreWebView2Settings> settings;
        if (FAILED(web->get_Settings(settings.GetAddressOf())) || !settings) return false;
        if (FAILED(settings->put_AreHostObjectsAllowed(FALSE)) ||
            FAILED(settings->put_IsWebMessageEnabled(TRUE)) ||
            FAILED(settings->put_AreDevToolsEnabled(FALSE))) return false;
        settings->put_AreDefaultScriptDialogsEnabled(TRUE);
        settings->put_AreDefaultContextMenusEnabled(FALSE);
        settings->put_IsBuiltInErrorPageEnabled(FALSE);
        settings->put_IsZoomControlEnabled(FALSE);
        settings->put_IsStatusBarEnabled(FALSE);
        if (auto s=query<ICoreWebView2Settings3>(settings.Get())) s->put_AreBrowserAcceleratorKeysEnabled(FALSE);
        auto privacy=query<ICoreWebView2Settings4>(settings.Get());
        if (!privacy || FAILED(privacy->put_IsPasswordAutosaveEnabled(FALSE)) ||
            FAILED(privacy->put_IsGeneralAutofillEnabled(FALSE))) return false;
        if (auto s=query<ICoreWebView2Settings5>(settings.Get())) s->put_IsPinchZoomEnabled(FALSE);
        if (auto s=query<ICoreWebView2Settings6>(settings.Get())) s->put_IsSwipeNavigationEnabled(FALSE);
        if (auto c=query<ICoreWebView2Controller4>(controller.Get())) c->put_AllowExternalDrop(FALSE);
        if (auto c=query<ICoreWebView2Controller2>(controller.Get())) c->put_DefaultBackgroundColor({255,243,246,251});
        return true;
    }

    bool wire() {
        auto weak=weak_from_this();
        EventRegistrationToken token{};
        if (FAILED(web->add_NewWindowRequested(handler<ICoreWebView2NewWindowRequestedEventHandler>(
            [](ICoreWebView2*, ICoreWebView2NewWindowRequestedEventArgs* args) {
                return args->put_Handled(TRUE);
            }).Get(),&token))) return false;
        if (FAILED(web->add_FrameNavigationStarting(handler<ICoreWebView2NavigationStartingEventHandler>(
            [](ICoreWebView2*, ICoreWebView2NavigationStartingEventArgs* args) {
                return args->put_Cancel(TRUE);
            }).Get(),&token))) return false;
        if (FAILED(web->add_NavigationStarting(handler<ICoreWebView2NavigationStartingEventHandler>(
            [weak](ICoreWebView2*, ICoreWebView2NavigationStartingEventArgs* args) -> HRESULT {
                auto self=weak.lock();
                Text uri; BOOL redirected=TRUE;
                if (!self || !self->active || FAILED(args->get_IsRedirected(&redirected)) || redirected ||
                    FAILED(args->get_Uri(&uri.data)) || !self->isPage(uri.value())) return args->put_Cancel(TRUE);
                return S_OK;
            }).Get(),&token))) return false;
        if (auto v18=query<ICoreWebView2_18>(web.Get())) {
            if (FAILED(v18->add_LaunchingExternalUriScheme(handler<ICoreWebView2LaunchingExternalUriSchemeEventHandler>(
                [](ICoreWebView2*, ICoreWebView2LaunchingExternalUriSchemeEventArgs* args) {
                    return args->put_Cancel(TRUE);
                }).Get(),&token))) return false;
        }
        if (FAILED(web->add_PermissionRequested(handler<ICoreWebView2PermissionRequestedEventHandler>(
            [](ICoreWebView2*, ICoreWebView2PermissionRequestedEventArgs* args) {
                if (auto v3=query<ICoreWebView2PermissionRequestedEventArgs3>(args)) v3->put_SavesInProfile(FALSE);
                return args->put_State(COREWEBVIEW2_PERMISSION_STATE_DENY);
            }).Get(),&token))) return false;
        if (FAILED(web->AddWebResourceRequestedFilter(L"*",COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL))) return false;
        if (FAILED(web->add_WebResourceRequested(handler<ICoreWebView2WebResourceRequestedEventHandler>(
            [weak](ICoreWebView2*, ICoreWebView2WebResourceRequestedEventArgs* args) -> HRESULT {
                auto self=weak.lock();
                if (!self || !self->active) return E_ABORT;
                ComPtr<ICoreWebView2WebResourceRequest> request;
                Text uri;
                if (SUCCEEDED(args->get_Request(request.GetAddressOf())) && request &&
                    SUCCEEDED(request->get_Uri(&uri.data)) &&
                    (uri.value().starts_with(origin)||uri.value().starts_with(L"data:")||blobURL(uri.value()))) return S_OK;
                ComPtr<ICoreWebView2WebResourceResponse> response;
                if (FAILED(self->environment->CreateWebResourceResponse(nullptr,403,L"Blocked",L"",response.GetAddressOf()))) return E_ABORT;
                return args->put_Response(response.Get());
            }).Get(),&token))) return false;
        if (FAILED(web->add_WebMessageReceived(handler<ICoreWebView2WebMessageReceivedEventHandler>(
            [weak](ICoreWebView2*, ICoreWebView2WebMessageReceivedEventArgs* args) -> HRESULT {
                auto self=weak.lock();
                Text source,message;
                if (self && self->active && SUCCEEDED(args->get_Source(&source.data)) && self->isPage(source.value()) &&
                    SUCCEEDED(args->TryGetWebMessageAsString(&message.data)) && message.data && wcsnlen(message.data,101)<=100) {
                    auto callback=self->notify;
                    if (callback) callback(message.data);
                }
                return S_OK;
            }).Get(),&token))) return false;
        if (FAILED(web->add_NavigationCompleted(handler<ICoreWebView2NavigationCompletedEventHandler>(
            [weak](ICoreWebView2*, ICoreWebView2NavigationCompletedEventArgs* args) -> HRESULT {
                auto self=weak.lock();
                if (!self || !self->active) return S_OK;
                BOOL success=FALSE;args->get_IsSuccess(&success);
                if (success) {
                    self->loaded=true;
                    self->show();
                } else {
                    COREWEBVIEW2_WEB_ERROR_STATUS err{};
                    if (FAILED(args->get_WebErrorStatus(&err)) || err!=COREWEBVIEW2_WEB_ERROR_STATUS_OPERATION_CANCELED) self->fail();
                }
                return S_OK;
            }).Get(),&token))) return false;
        if (FAILED(web->add_ProcessFailed(handler<ICoreWebView2ProcessFailedEventHandler>(
            [weak](ICoreWebView2*, ICoreWebView2ProcessFailedEventArgs* args) -> HRESULT {
                COREWEBVIEW2_PROCESS_FAILED_KIND kind{};
                if (SUCCEEDED(args->get_ProcessFailedKind(&kind)) &&
                    (kind==COREWEBVIEW2_PROCESS_FAILED_KIND_BROWSER_PROCESS_EXITED ||
                     kind==COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_EXITED)) {
                    if (auto self=weak.lock()) self->fail();
                }
                return S_OK;
            }).Get(),&token))) return false;
        auto downloads=query<ICoreWebView2_4>(web.Get());
        if (!downloads) return false;
        return SUCCEEDED(downloads->add_DownloadStarting(handler<ICoreWebView2DownloadStartingEventHandler>(
            [weak](ICoreWebView2*, ICoreWebView2DownloadStartingEventArgs* args) -> HRESULT {
                args->put_Handled(TRUE);
                ComPtr<ICoreWebView2DownloadOperation> op;
                ComPtr<ICoreWebView2Deferral> wait;
                Text url;
                if (FAILED(args->get_DownloadOperation(op.GetAddressOf())) || !op ||
                    FAILED(op->get_Uri(&url.data)) || !blobURL(url.value()) ||
                    FAILED(args->GetDeferral(wait.GetAddressOf())) || !wait) return args->put_Cancel(TRUE);
                ComPtr<ICoreWebView2DownloadStartingEventArgs> saved(args);
                if (!defer([weak,saved,wait] {
                    auto self=weak.lock();
                    if (!self || !self->active || !self->visible ||
                        !choosePath(self->owner,saved.Get()) || !self->active) saved->put_Cancel(TRUE);
                    wait->Complete();
                })) { args->put_Cancel(TRUE);wait->Complete(); }
                return S_OK;
            }).Get(),&token));
    }

    void initialize(int tab) {
        if (!secureSettings() || !wire()) { fail();return; }
        const auto bootstrap=L"window.infinNativeWindows=true;window.infinInline=true;window.infinInitialTab="+
                             std::to_wstring(tab)+L";";
        auto scriptReady=handler<ICoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler>(
            [weak=weak_from_this()](HRESULT status, LPCWSTR) -> HRESULT {
                auto self=weak.lock();
                if (self && self->active && (FAILED(status)||FAILED(self->web->Navigate(self->address.c_str()))))
                    self->fail();
                return S_OK;
            });
        if (FAILED(web->AddScriptToExecuteOnDocumentCreated(bootstrap.c_str(),scriptReady.Get()))) fail();
    }
    void begin(int tab) {
        if (!IsWindow(owner) || tab< -1 || tab>11 || !validURL(address)) { fail();return; }
        static auto create=loadRuntime();
        wstring profile=profileFolder();
        if (!create || profile.empty()) { fail();return; }
        auto ready=handler<ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler>(
            [weak=weak_from_this(),tab](HRESULT status, ICoreWebView2Environment* env) -> HRESULT {
                auto self=weak.lock();
                if (!self || !self->active) return S_OK;
                if (FAILED(status)||!env) { self->fail();return S_OK; }
                self->environment=env;
                auto done=handler<ICoreWebView2CreateCoreWebView2ControllerCompletedHandler>(
                    [weak,tab](HRESULT hr, ICoreWebView2Controller* ctrl) -> HRESULT {
                        auto self=weak.lock();
                        if (!self || !self->active) {
                            if (ctrl) ctrl->Close();
                            return S_OK;
                        }
                        if (FAILED(hr)||!ctrl) { self->fail();return S_OK; }
                        self->controller=ctrl;
                        ctrl->put_IsVisible(FALSE);
                        ctrl->put_Bounds(self->bounds);
                        if (FAILED(ctrl->get_CoreWebView2(self->web.GetAddressOf()))||!self->web) self->fail();
                        else self->initialize(tab);
                        return S_OK;
                    });
                if (FAILED(env->CreateCoreWebView2Controller(self->owner,done.Get()))) self->fail();
                return S_OK;
            });
        if (FAILED(create(nullptr,profile.c_str(),nullptr,ready.Get()))) fail();
    }
};

InlineView::~InlineView(){close();}
void InlineView::open(HWND owner,RECT bounds,const wstring& address,int tab,Notify notify) {
    close();
    state=std::make_shared<State>();
    state->owner=owner;
    state->bounds=bounds;
    state->visible=tab>=0; // -1 is the non-interactive, single-source refresh.
    state->notify=std::move(notify);
    state->address=address;
    state->begin(tab);
}
void InlineView::resize(RECT area) {
    if (!state) return;
    state->bounds=area;
    state->show();
}
void InlineView::visible(bool on) {
    if (!state) return;
    state->visible=on;
    state->show();
}
void InlineView::focus() {
    if (!state) return;
    state->requestFocus=true;
    state->show();
}
void InlineView::script(const wstring& js) {
    if (state && state->active && state->web) state->web->ExecuteScript(js.c_str(),nullptr);
}
bool InlineView::message(const wstring& text) {
    Text source;
    return state && state->active && state->web &&
        SUCCEEDED(state->web->get_Source(&source.data)) && state->isPage(source.value()) &&
        SUCCEEDED(state->web->PostWebMessageAsString(text.c_str()));
}
void InlineView::close() {
    auto old=std::move(state);
    if (old) old->close();
}
