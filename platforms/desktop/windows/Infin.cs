using System;
using System.IO;
using System.Drawing;
using System.Diagnostics;
using System.Text;
using System.Windows.Forms;
using Microsoft.Win32;
using System.Threading;
using System.Threading.Tasks;

namespace InfinDesktop {
 sealed class Tray : ApplicationContext {
   static readonly string Root=AppDomain.CurrentDomain.BaseDirectory;
   static readonly string ConsolePath=Path.Combine(Root,"infin-console.exe");
   static readonly string RunKey=@"Software\Microsoft\Windows\CurrentVersion\Run";
   static readonly string Pref=@"HKEY_CURRENT_USER\Software\InfinDesktop";
   readonly NotifyIcon icon=new NotifyIcon();
   readonly Control dispatch=new Control();
   readonly MenuItem state=new MenuItem("控制台启动中…");
   Process child;
   bool ending;
   bool ready;
   static bool Get(string key){return Convert.ToString(Registry.GetValue(Pref,key,"0"))=="1";}
   static void Set(string key,bool v){Registry.SetValue(Pref,key,v?"1":"0");}
   static bool Managed(){return File.Exists(Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData),@"infin\cores\current.json"));}
   static string Mode(){
    if(Get("Updates"))return "--auto-update";
    if(Managed())return "--managed-core";
    if(File.Exists(Path.Combine(Root,"sing-box.exe")))return "--core .\\sing-box.exe";
    return "";
   }
   static Process ProcessFor(string mode){
    var info=new ProcessStartInfo(ConsolePath,"--desktop --port 18652 "+mode);
    info.WorkingDirectory=Root;
    info.UseShellExecute=false;
    info.CreateNoWindow=true;
    info.RedirectStandardOutput=true;
    info.RedirectStandardError=true;
    info.RedirectStandardInput=true;
    info.StandardOutputEncoding=new UTF8Encoding(false);
    info.StandardErrorEncoding=new UTF8Encoding(false);
    return new Process(){StartInfo=info};
   }
   static bool Confirm(string text){
    return MessageBox.Show(text,"infin",MessageBoxButtons.YesNo,MessageBoxIcon.Question)==DialogResult.Yes;
   }
   static void Error(string text){MessageBox.Show(text,"infin",MessageBoxButtons.OK,MessageBoxIcon.Warning);}
   void Command(string cmd){
    try{if(child!=null&&!child.HasExited){child.StandardInput.WriteLine(cmd);child.StandardInput.Flush();}}catch(IOException){}
   }
   void CloseChild(){
    if(child==null)return;
    var old=child;
    Command("exit");
    child=null;ready=false;
    if(!old.HasExited){old.StandardInput.Close();old.WaitForExit(6500);}
    old.Dispose();
   }
   void Launch(string mode,bool open){
    if(child!=null&&!child.HasExited&&!Confirm("切换内核将停止当前代理并断开连接。已保存配置吗？"))return;
    CloseChild();
    state.Text="控制台启动中…";
    try {
     var job=ProcessFor(mode+(Get("DoH")?" --subscription-doh":""));
     string failure="";
     job.OutputDataReceived+=(s,e)=>{
      if(e.Data=="infin-ready"&&!ending){
       dispatch.BeginInvoke((Action)(()=>{if(job!=child)return;ready=true;state.Text="控制台已就绪 · 18652";if(open)Command("open");}));
      }
     };
     job.ErrorDataReceived+=(s,e)=>{if(!String.IsNullOrEmpty(e.Data))failure=e.Data;};
     job.EnableRaisingEvents=true;
     job.Exited+=(s,e)=>{if(!ending)dispatch.BeginInvoke((Action)(()=>{if(job!=child)return;ready=false;state.Text="控制台已停止";if(job.ExitCode!=0)Error(failure.Length==0?"请检查本机 18652 端口是否空闲及内核是否可用。":failure);}));};
     child=job;job.Start();job.BeginOutputReadLine();job.BeginErrorReadLine();
    }catch(Exception){child=null;state.Text="无法启动控制台";Error("请检查同目录中的 infin-console.exe 是否存在。");}
   }
   void Open(){if(ready)Command("open");else if(child==null||child.HasExited)Launch(Mode(),true);else icon.ShowBalloonTip(2000,"infin","正在准备控制台，请稍候。",ToolTipIcon.Info);}
   void Quit(){if(ending)return;ending=true;icon.Visible=false;CloseChild();icon.Dispose();dispatch.Dispose();ExitThread();}
   Tray(bool silent){
    var handle=dispatch.Handle;
    state.Enabled=false;
    var startup=new MenuItem("登录 Windows 后启动托盘");
    using(var key=Registry.CurrentUser.OpenSubKey(RunKey)){startup.Checked=key!=null&&key.GetValue("InfinDesktop")!=null;}
    startup.Click+=(s,e)=>{
     try{using(var key=Registry.CurrentUser.CreateSubKey(RunKey)){
      if(startup.Checked)key.DeleteValue("InfinDesktop",false);
      else key.SetValue("InfinDesktop","\""+Application.ExecutablePath+"\" --silent");
      startup.Checked=!startup.Checked;
     }}catch(Exception){Error("无法修改当前用户的启动项。");}
    };
    var updates=new MenuItem("下次启动时检查并更新内核"){Checked=Get("Updates")};
    updates.Click+=(s,e)=>{if(!updates.Checked&&!Confirm("每次启动时将连接 GitHub，核验并安装受支持的 sing-box 稳定版。是否启用？"))return;Set("Updates",!updates.Checked);updates.Checked=!updates.Checked;};
    var doh=new MenuItem("模拟地址时使用 Cloudflare DNS"){Checked=Get("DoH")};
    doh.Click+=(s,e)=>{if(!doh.Checked&&!Confirm("解析到模拟地址时会向 Cloudflare 发送订阅和规则集域名。下次启动控制台时生效。是否启用？"))return;Set("DoH",!doh.Checked);doh.Checked=!doh.Checked;};
    var menu=new ContextMenu(new MenuItem[]{
     state,new MenuItem("打开工作台",(s,e)=>Open()),
     new MenuItem("停止本机代理",(s,e)=>Command("stop")),new MenuItem("-"),
     new MenuItem("安装或更新受管内核…",(s,e)=>{if(Confirm("从 GitHub 下载并校验官方 sing-box 1.14.x 到当前用户目录？"))Launch("--auto-update",true);}),
     new MenuItem("回退到上一版内核",(s,e)=>Launch("--rollback-core",true)),
     updates,doh,startup,new MenuItem("-"),new MenuItem("停止并退出",(s,e)=>Quit())});
    icon.Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath);
    icon.Text="infin";icon.ContextMenu=menu;icon.DoubleClick+=(s,e)=>Open();icon.Visible=true;
    SystemEvents.SessionEnding+=(s,e)=>Quit();
    Launch(Mode(),!silent);
   }
   [STAThread] static int Main(string[] args){
    if(args.Length>0&&args[0]=="--self-test"){
     using(var p=ProcessFor("")){
      p.Start();
      string line;
      while((line=p.StandardOutput.ReadLine())!=null&&line!="infin-ready"){}
      if(line==null)return 2;
      p.StandardInput.WriteLine("stop");p.StandardInput.WriteLine("exit");p.StandardInput.Close();
      return p.WaitForExit(8500)?p.ExitCode:3;
     }
    }
    bool owned;
    using(var once=new Mutex(true,@"Local\infin.desktop.v1",out owned)){
     if(!owned){Error("infin 已在运行，请双击系统托盘图标。");return 0;}
     Application.EnableVisualStyles();
     Application.Run(new Tray(args.Length>0&&args[0]=="--silent"));return 0;
    }
   }
 }
}
