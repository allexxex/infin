// Native view logic without opening a window or changing a profile.
#include "../Panel.hpp"
#include <cstdio>
#define CHECK(...) do { if(!(__VA_ARGS__)){std::fprintf(stderr,"Failed on line %d\n",__LINE__);return 1;} } while(0)
int main(){
    View v;
    Reply r;
    r.kind="refresh";
    r.summary={
        {"nodes",{"A","B","C"}},{"profiles",{"Test"}},{"nodeRev","v1"},{"pid",82},
        {"network","t1"},{"running",true},{"available",true},{"strategy","smart"},
        {"smart",true},{"smartGroup","Main"},{"smartMembers",{"A","B"}},{"smartActive",true},
        {"policyGroup","Main"},{"picked","B"},{"recent","A"},{"last","A"},
        {"nodeScopes",{{"Main",{"A","B"}},{"Work",{"B","C"}},{"Home",{"A","B","C"}}}}
    };
    v.update(r);
    CHECK(v.live&&v.smart&&v.resettable()&&v.picked==L"B"&&v.smartMembers.contains(L"A"));
    CHECK(v.visibleNodes==vector<int>{0,1,2});
    v.delays[L"B"]=L"12 ms";
    v.scope=L"Work";v.filterNodes();
    CHECK(v.otherScope()&&!v.resettable()&&!v.scopedSmart());
    CHECK(v.visibleNodes==vector<int>{1,2});
    v.update(r);
    CHECK(v.delays.at(L"B")==L"12 ms"&&!v.resettable());
    v.scope=L"Main";v.filterNodes();
    CHECK(!v.otherScope()&&v.resettable()&&v.visibleNodes==vector<int>{0,1});
    r.summary["stalePolicy"]=true;
    r.summary["picked"]="";
    r.summary["smartActive"]=false;
    v.update(r);
    CHECK(!v.resettable()&&v.picked.empty()&&!v.overviewSelection().empty());
    r.summary["network"]="t2";v.update(r);
    CHECK(v.delays.empty());
    v.scope.clear();
    r.summary["stalePolicy"]=false;
    r.summary["smart"]=false;
    r.summary["strategy"]="subnet";
    r.summary["policyGroup"]="Home";
    r.summary["networkChoice"]="Work";
    r.summary["networkRule"]=1;
    v.update(r);
    CHECK(v.managed()&&!v.resettable()&&!v.scopedSmart()&&v.networkTarget()==L"Work");
    CHECK(v.overviewSelection().find(L"Home")!=wstring::npos&&v.overviewSelection().find(L"Work")!=wstring::npos);
    r.summary["networkRule"]=-1;r.summary["networkChoice"]="A";v.update(r);
    CHECK(v.networkRule==-1&&v.networkTarget()==L"A"&&v.picked.empty());
    v.delays[L"A"]=L"26 ms";r.summary["nodeRev"]="v2";v.update(r);
    CHECK(v.delays.empty());
    v.delays[L"A"]=L"36 ms";r.summary["running"]=false;r.summary.erase("pid");v.update(r);
    CHECK(v.delays.empty()&&v.networkTarget()==L"未启动"&&!v.resettable());
    r.summary["mode"]=0;r.summary["running"]=true;r.summary["finalTag"]="Other";
    r.summary["finalKind"]="subnet";r.summary["finalChoice"]="B";v.update(r);
    CHECK(v.distinctFinal()&&v.finalPath()==L"Other → B"&&v.overviewSelection().find(L"Other")!=wstring::npos);
    r.summary["stalePolicy"]=true;v.update(r);
    CHECK(v.finalPath().find(L"→")==wstring::npos);
    r.summary["stalePolicy"]=false;r.summary["finalKind"]="smart";r.summary.erase("finalChoice");r.summary["finalRecent"]="A";v.update(r);
    CHECK(v.finalPath().find(L"近期常用 A")!=wstring::npos);
    r.summary["mode"]=2;v.update(r);
    CHECK(!v.distinctFinal()&&v.overviewSelection().find(L"直连")!=wstring::npos);
    std::puts("PASS native summary, group scope, reset, live network and measurement lifetime");
}
