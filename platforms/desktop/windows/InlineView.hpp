#pragma once
#include <windows.h>
#include <functional>
#include <memory>
#include <string>

// UI-thread only. The parent owns the STA, message loop and navigation rail.
class InlineView {
public:
    using Notify = std::function<void(std::wstring)>;
    InlineView() = default;
    ~InlineView();
    InlineView(const InlineView&) = delete;
    InlineView& operator=(const InlineView&) = delete;
    void open(HWND parent, RECT area, const std::wstring& url, int tab, Notify notify);
    void resize(RECT area);
    void visible(bool on);
    void focus();
    void script(const std::wstring& js);
    bool message(const std::wstring& text);
    void close();
private:
    struct State;
    std::shared_ptr<State> state;
};
