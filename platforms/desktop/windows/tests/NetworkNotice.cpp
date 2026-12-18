#define NOMINMAX
#define WIN32_LEAN_AND_MEAN
#define _WIN32_WINNT 0x0A00
#include <windows.h>
#include <winsock2.h>
#include <ws2tcpip.h>
#include <iphlpapi.h>
#include <netioapi.h>
#include <cassert>
#include <cstdio>
#include <string>
using std::string;
using std::wstring;
#include "../NetworkNotice.hpp"
using namespace linknotice;
int main(){
    Monitor m;
    Path wifi{Access::Connected,1,11,71},wired{Access::Connected,2,22,6};
    Path lost{Access::Offline},local{Access::Local,1,11,71},login{Access::Portal,1,11,71};
    auto quiet=[&](Path p,ULONGLONG now){assert(m.observe(p,now).kind==Kind::None);};
    quiet(wifi,0);quiet(lost,500);quiet(wifi,1900);quiet(wifi,3000);
    quiet(wired,3300);
    auto switched=m.observe(wired,4600);
    assert(switched.kind==Kind::Switch && switched.body.find(L"Wi-Fi")!=wstring::npos);
    quiet(wifi,5000);quiet(wifi,6500);quiet(lost,7000);quiet(lost,9499);
    assert(m.observe(lost,9500).title==L"网络不可用");
    quiet(lost,10000);quiet({},11000);quiet(local,11500);quiet(local,19000);
    assert(m.proxy("connect",19100).kind==Kind::None);
    quiet(wifi,20000);
    assert(m.observe(wifi,21500).title==L"网络已恢复");
    quiet(local,23000);
    assert(m.observe(local,30000).warning);
    quiet(wifi,31000);
    assert(m.observe(wifi,33000).kind==Kind::Fault);
    quiet(login,34000);assert(m.observe(login,41000).title==L"网络访问受限");
    quiet(wifi,42000);assert(!m.observe(wifi,44000).warning);
    wifi.gateway++;
    quiet(wifi,45000);assert(m.observe(wifi,46500).kind==Kind::Switch);
    assert(m.proxy("slow",47000).warning);
    assert(m.proxy("silent",48000).kind==Kind::None);
    assert(m.proxy("ok",49000).title==L"代理连接已恢复");
    assert(m.proxy("connect",50000).kind==Kind::None);
    assert(m.proxy("connect",108000).warning);
    assert(m.proxy("stopped",109000).kind==Kind::None);
    assert(m.proxy("ok",110000).kind==Kind::None);
    assert(m.proxy("crash",111000).warning);
    assert(m.proxy("crash",112000).kind==Kind::None);
    assert(m.proxy("service",113000).warning);
    assert(m.proxy("service",114000).kind==Kind::None);
    Monitor flaps;
    flaps.observe(wifi,0);
    for(int i=1;i<=3;i++){
        assert(flaps.observe(lost,3000*i).kind==Kind::None);
        auto report=flaps.observe(wifi,3000*i+1000);
        assert(report.kind==(i==3?Kind::Fault:Kind::None));
    }
    assert(flaps.proxy("silent",12000,42,1).warning);
    assert(flaps.proxy("ok",15000,42,2).kind==Kind::None);
    auto real=snapshot();
    std::printf("PASS transitions, deduplication, warnings, manual stop. OS level=%d, default route=%d\n",int(real.access),int(real.adapter!=0));
}
