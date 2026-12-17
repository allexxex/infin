// Build with the desktop compiler flags, json.hpp, and -lgdiplus -lgdi32 -luser32.
// Draw into a private bitmap. No window, service, settings, or live profile.
#include "../PolicyNavigation.hpp"
#include <cassert>
#include <cstdio>

int main(){
    GdiplusStartupInput input;
    ULONG_PTR gd;
    if(GdiplusStartup(&gd,&input,nullptr)!=Ok)return 2;
    HDC dc=CreateCompatibleDC(nullptr);
    BITMAPINFO bitmap{};
    bitmap.bmiHeader={sizeof(BITMAPINFOHEADER),1100,-710,1,32,BI_RGB};
    void* pixels=nullptr;
    auto image=CreateDIBSection(dc,&bitmap,DIB_RGB_COLORS,&pixels,nullptr,0);
    if(!image||!dc)return 3;
    auto previous=SelectObject(dc,image);
    View view;
    view.busy=false;view.live=true;view.ready=true;view.available=true;
    view.nodes={L"one",L"two",L"three"};view.filterNodes();
    view.strategy="smart";view.smart=true;view.smartActive=true;
    view.smartGroup=view.policyGroup=L"Main";
    view.smartMembers={L"one",L"two"};view.picked=L"one";
    view.finalKind="smart";view.finalTag=L"Reserve";view.finalChoice=L"three";
    view.scope=L"ByNetwork"; // retained filter must never override the overview
    Json cases=Json::array();
    auto hit=[&](int x,int y,int width=1100,int height=710) {
        vector<Hit> hits;
        { Canvas canvas(dc,width,height,1,hits,-1,-1);drawPanel(canvas,view,nullptr); }
        for(auto& item:hits)if(item.contains(x,y))return item.id;
        return -1;
    };
    auto click=[&](int id,int wantId,int wantTab,const wstring& want){
        assert(id==wantId);
        const auto to=policyDestination(view,id);
        assert(to.tab==wantTab&&to.group==want);
        if(!want.empty())cases.push_back(Json{{"name",utf(want)},{"script",utf(policyRevealScript(to.group))}});
    };
    for(const auto& [w,h]:{std::pair{1100,710},std::pair{900,600}}){
        const int delta=(std::clamp((h-82-38)/2,202,278)-108)/3;
        click(hit(w-120,182+delta/2,w,h),FinalRoute,3,L"Reserve");
        click(hit(w-120,182+delta+delta/2,w,h),ProxyRoute,3,L"Main");
    }
    assert(view.proxyChoice()==L"Main → one"&&view.finalPath()==L"Reserve → three");
    view.finalTag=L"ByNetwork";view.finalKind="subnet";
    click(hit(960,207),FinalRoute,3,L"ByNetwork");
    view.finalTag=L"Manual";view.finalKind="selector";
    click(hit(960,207),FinalRoute,3,L"Manual");
    for(auto name:{L"DIRECT",L"REJECT",L"one"}){
        view.finalTag=name;view.finalKind="node";
        click(hit(960,207),FinalRoute,5,L"");
    }
    view.page=1;
    assert(view.otherScope()&&!view.canPick(L"one")&&!view.resettable());
    click(hit(340,225),Pick,3,L"ByNetwork");
    view.scope=L"Reserve";
    click(hit(340,225),Pick,3,L"Reserve");
    view.scope=L"Main";
    assert(view.canPick(L"one")&&view.canPick(L"two")&&!view.canPick(L"three")&&view.resettable());
    view.mode=2;assert(!view.canPick(L"one")&&!view.resettable());
    view.mode=0;view.stalePolicy=true;assert(!view.canPick(L"one")&&!view.resettable());
    view.stalePolicy=false;view.live=false;assert(!view.canPick(L"one"));
    view.live=true;view.smart=view.smartActive=false;view.smartGroup.clear();view.scope.clear();
    view.strategy="subnet";view.policyGroup=L"ByNetwork";view.networkChoice=L"two";
    assert(!view.canPick(L"one")&&view.proxyChoice()==L"ByNetwork → two");
    click(hit(340,198),Pick,3,L"ByNetwork");
    view.strategy.clear();view.policyGroup.clear();view.manualGroup=L"Manual";
    assert(!view.canPick(L"one")&&!view.canPick(L"three"));
    click(hit(340,198),Pick,3,L"Manual");
    view.page=0;
    click(hit(960,253),ProxyRoute,3,L"Manual");
    view.manualGroup.clear();
    assert(view.canPick(L"two"));
    click(hit(960,253),ProxyRoute,3,L"PROXY");
    view.finalKind="smart";view.finalTag=L"\"'\\\u2028组🚀";
    click(hit(960,207),FinalRoute,3,view.finalTag);
    SelectObject(dc,previous);DeleteObject(image);DeleteDC(dc);
    GdiplusShutdown(gd);
    puts(cases.dump(-1,' ',true).c_str());
}
