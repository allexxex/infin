#pragma once
#include "Panel.hpp"

struct PolicyDestination {
    int tab;
    wstring group;
};

// Measurement scope belongs to the node page only. A rule's fall-through
// destination can be unrelated to the default PROXY selector.
inline PolicyDestination policyDestination(const View& view,int action){
    if(action==FinalRoute){
        if(!view.distinctFinal()||view.finalKind=="node"||view.finalKind.empty())return {5,{}};
        return {3,view.finalTag};
    }
    if(action!=ProxyRoute&&view.page==1&&!view.scope.empty())return {3,view.scope};
    const auto& current=view.controlledGroup();
    return {3,current.empty()?L"PROXY":current};
}

// Only run after the authenticated top-level editor reported tab 3. Let its
// existing navigation handler protect drafts and resolve cards or pickers.
// JSON quoting also escapes line separators and supplementary characters.
inline wstring policyRevealScript(const wstring& group){
    auto arg=Json(utf(group)).dump(-1,' ',true);
    return L"window.infinRevealGroup?.("+wide(arg)+L")";
}
