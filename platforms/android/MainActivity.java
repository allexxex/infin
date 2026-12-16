package app.infin.workspace;

import android.app.*;
import android.content.*;
import android.content.res.Configuration;
import android.graphics.Color;
import android.net.Uri;
import android.net.VpnService;
import android.content.pm.PackageManager;
import org.json.JSONObject;
import android.os.*;
import android.util.Base64;
import android.view.*;
import android.webkit.*;
import android.widget.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.concurrent.*;

public final class MainActivity extends Activity {
    private static final int OPEN = 71, SAVE = 72, VPN = 73, NOTIFY = 74;
    private TunnelService.Endpoint requested;
    private static final String ORIGIN = "https://appassets.androidplatform.net/workspace";
    private final ExecutorService tasks = new ThreadPoolExecutor(1, 1, 0, TimeUnit.SECONDS,
            new ArrayBlockingQueue<Runnable>(32), new ThreadPoolExecutor.AbortPolicy());
    private WebView page;
    private ValueCallback<Uri[]> chooser;
    private byte[] file;
    private volatile boolean closed;
    private java.lang.Process backend;
    private BufferedWriter writer;
    private BufferedReader reader;
    private String entry;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        boolean tv = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_TYPE_MASK)
                == Configuration.UI_MODE_TYPE_TELEVISION;
        entry = ORIGIN + (tv ? "?tv=1" : "");
        try {
            configurePage();
        } catch (RuntimeException error) {
            TextView t = new TextView(this);
            t.setText("请先安装或更新 Android System WebView，再打开 infin。");
            t.setPadding(40,80,40,40);
            setContentView(t);
        }
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(0,this::navigateBack);
        }
    }

    @SuppressWarnings("deprecation")
    private void configurePage() {
        WebView.setWebContentsDebuggingEnabled(false);
        page = new WebView(this);
        page.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        page.setBackgroundColor(Color.WHITE);
        WebSettings s = page.getSettings();
        s.setAllowContentAccess(false);
        s.setAllowFileAccess(false);
        s.setAllowFileAccessFromFileURLs(false);
        s.setAllowUniversalAccessFromFileURLs(false);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        s.setJavaScriptCanOpenWindowsAutomatically(false);
        s.setSupportMultipleWindows(false);
        s.setCacheMode(WebSettings.LOAD_NO_CACHE);
        s.setDomStorageEnabled(true);
        s.setJavaScriptEnabled(true);
        CookieManager.getInstance().setAcceptCookie(false);
        CookieManager.getInstance().setAcceptThirdPartyCookies(page,false);
        page.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return true;
            }
            @Override public WebResourceResponse shouldInterceptRequest(WebView v,WebResourceRequest r) {
                if (r.isForMainFrame() && "GET".equals(r.getMethod()) && entry.equals(r.getUrl().toString())) {
                    try {
                        return new WebResourceResponse("text/html","UTF-8",200,"OK",
                            Collections.singletonMap("Cache-Control","no-store"), getAssets().open("workspace.html"));
                    } catch(IOException ignored) {}
                }
                return new WebResourceResponse("text/plain","UTF-8",403,"Blocked",null,null);
            }
        });
        page.setWebChromeClient(new WebChromeClient(){
            @Override public boolean onShowFileChooser(WebView v,ValueCallback<Uri[]> cb,FileChooserParams opts) {
                if (chooser!=null) { cb.onReceiveValue(null); return true; }
                chooser=cb;
                Intent open = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("*/*").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
                try { startActivityForResult(open,OPEN); }
                catch(ActivityNotFoundException e) { chooser=null; cb.onReceiveValue(null); toast("没有系统文件选择器，请粘贴文本。"); }
                return true;
            }
        });
        page.addJavascriptInterface(new Bridge(),"NativeInfin");
        FrameLayout container = new FrameLayout(this);
        container.addView(page);
        if(Build.VERSION.SDK_INT>=30) {
            getWindow().setDecorFitsSystemWindows(false);
            container.setOnApplyWindowInsetsListener((view,ins)->{
                android.graphics.Insets in=ins.getInsets(WindowInsets.Type.systemBars()|WindowInsets.Type.displayCutout()|WindowInsets.Type.ime());
                view.setPadding(in.left,in.top,in.right,in.bottom);
                return ins;
            });
        }
        setContentView(container);
        page.loadUrl(entry);
        page.requestFocus();
    }

    private void navigateBack() {
        if(page==null){finish();return;}
        page.evaluateJavascript("typeof infinBack==='function' && infinBack()",answer->{
            if (!"true".equals(answer) && !closed) {
                new AlertDialog.Builder(this).setTitle("退出 infin？")
                    .setMessage("退出会停止本应用启动的内核。未加密保存的内容会丢失。")
                    .setPositiveButton("停止并退出",(d,i)->finish()).setNegativeButton("取消",null).show();
            }
        });
    }
    @Override public void onBackPressed(){navigateBack();}
    @Override protected void onPause(){if(page!=null)page.onPause();super.onPause();}
    @Override protected void onResume(){super.onResume();if(page!=null)page.onResume();}
    private void toast(String text) {
        runOnUiThread(()->{if(!closed)Toast.makeText(this,text,Toast.LENGTH_LONG).show();});
    }
    private static boolean document(Uri uri) {
        return uri!=null && ContentResolver.SCHEME_CONTENT.equals(uri.getScheme())
                && uri.getAuthority()!=null && !uri.getAuthority().isEmpty();
    }
    private void chooseVPN() {
        if(closed)return;
        if(TunnelService.state()!=0){TunnelService.stopCurrent(this);return;}
        if(requested!=null)return;
        TunnelService.Endpoint ep=TunnelService.endpoint;
        if(ep==null){toast("请先启动内核");return;}
        new AlertDialog.Builder(this).setTitle("开启 Android VPN？")
            .setMessage("将其他应用的 IPv4、IPv6 流量交给当前内核处理，包括 DNS 请求。infin 自身除外。系统可能会断开正在运行的另一条 VPN。请先确认节点与分流规则可信。")
            .setNegativeButton("取消",null).setPositiveButton("继续授权",(d,i)->{
                if(ep!=TunnelService.endpoint||closed)return;
                requested=ep;
                try {
                    Intent consent=VpnService.prepare(this);
                    if(consent!=null)startActivityForResult(consent,VPN);
                    else vpnPrepared();
                }catch(RuntimeException ex){requested=null;toast("系统未提供 VPN 授权，请使用本机代理。");}
            }).show();
    }
    private void vpnPrepared() {
        if(requested==null||closed)return;
        if(Build.VERSION.SDK_INT>=33 && checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS},NOTIFY);
        } else startApproved();
    }
    private void startApproved(){
        if(!closed)TunnelService.startFromForeground(this,requested);
        requested=null;
    }
    @Override public void onRequestPermissionsResult(int code,String[] permissions,int[] results) {
        super.onRequestPermissionsResult(code,permissions,results);
        if(code==NOTIFY)startApproved();
    }
    @Override protected void onActivityResult(int code,int result,Intent data) {
        super.onActivityResult(code,result,data);
        if(code==VPN) {
            if(result==RESULT_OK)vpnPrepared();
            else {requested=null;toast("未授权，保持本机代理模式。");}
            return;
        }
        Uri uri = result==RESULT_OK && data!=null ? data.getData() : null;
        if(code==OPEN && chooser!=null) {
            ValueCallback<Uri[]> pending=chooser;
            chooser=null;
            pending.onReceiveValue(document(uri)?new Uri[]{uri}:null);
        }
        if(code==SAVE && file!=null) {
            byte[] buf=file; file=null;
            if(!document(uri))return;
            new Thread(()->{
                try(OutputStream out=getContentResolver().openOutputStream(uri,"wt")) {
                    if(out==null)throw new IOException();
                    out.write(buf); out.flush();
                } catch(Exception e) { toast("保存失败，请重新选择可写位置。"); return; }
                toast("已保存文件");
            },"infin-save").start();
        }
    }
    private void launch() throws IOException {
        File exe = new File(getApplicationInfo().nativeLibraryDir,"libinfin.so");
        File dir = new File(getCacheDir(),"core");
        if(!dir.isDirectory() && !dir.mkdir())throw new IOException();
        ProcessBuilder pb=new ProcessBuilder(exe.getAbsolutePath()).directory(dir);
        pb.environment().put("TMPDIR",dir.getAbsolutePath());
        pb.environment().put("HOME",dir.getAbsolutePath());
        pb.environment().put("GODEBUG","netdns=cgo");
        java.lang.Process child=pb.start();
        backend=child;
        new Thread(()->{
            try(InputStream errors=child.getErrorStream()) {
                byte[] b=new byte[4096];while(errors.read(b)!=-1){}
            }catch(IOException ignored){}
        },"infin-errors").start();
        writer=new BufferedWriter(new OutputStreamWriter(child.getOutputStream(),StandardCharsets.UTF_8));
        reader=new BufferedReader(new InputStreamReader(child.getInputStream(),StandardCharsets.UTF_8));
    }
    private void stopChild() {
        java.lang.Process child=backend;
        backend=null;
        if(child==null)return;
        if(TunnelService.endpoint!=null && TunnelService.endpoint.owner==child){
            TunnelService.endpoint=null;
            TunnelService.stopCurrent(this);
        }
        try { writer.close(); } catch(IOException ignored){}
        try {
            if(!child.waitFor(6,TimeUnit.SECONDS))child.destroyForcibly();
        } catch(InterruptedException ignored){child.destroy();}
        try{reader.close();}catch(IOException ignored){}
    }
    private void answer(int id,String json) {
        if(closed)return;
        String payload=Base64.encodeToString(json.getBytes(StandardCharsets.UTF_8),Base64.NO_WRAP);
        runOnUiThread(()->{
            if(!closed && page!=null)page.evaluateJavascript("infinReply("+id+",'"+payload+"')",null);
        });
    }
    private final class Bridge {
        @JavascriptInterface public int vpnState(){return TunnelService.state();}
        @JavascriptInterface public void toggleVPN(){runOnUiThread(MainActivity.this::chooseVPN);}
        @JavascriptInterface public void request(int id,String msg) {
            if(closed || id<1 || msg==null || msg.indexOf('\n')!=-1 || msg.indexOf('\r')!=-1
                    || msg.getBytes(StandardCharsets.UTF_8).length>9*1024*1024) {
                answer(id,"{\"ok\":false,\"error\":\"请求无效或过大\"}");return;
            }
            try{
                tasks.execute(()->{
                    if(closed)return;
                    try {
                        if(backend==null)launch();
                        JSONObject req=new JSONObject(msg);
                        String action=req.getString("path");
                        if(("start".equals(action)||"stop".equals(action)) && TunnelService.state()!=0){
                            answer(id,"{\"ok\":false,\"error\":\"请先断开 Android VPN，再停止或重新应用配置。\"}");return;
                        }
                        String wire=msg;
                        TunnelService.Endpoint candidate=null;
                        if("start".equals(action)) {
                            candidate=new TunnelService.Endpoint(backend);
                            req.put("vpn",new JSONObject().put("port",candidate.port).put("key",candidate.password));
                            wire=req.toString();
                        }
                        writer.write(wire);writer.newLine();writer.flush();
                        String json=reader.readLine();
                        if(json==null)throw new IOException();
                        if("start".equals(action)||"status".equals(action)||"stop".equals(action)){
                            JSONObject result=new JSONObject(json);
                            if(result.optBoolean("ok")){
                                if(result.optBoolean("running")) {
                                    if(candidate!=null)TunnelService.endpoint=candidate;
                                } else if(TunnelService.endpoint!=null && TunnelService.endpoint.owner==backend){
                                    TunnelService.endpoint=null;
                                    TunnelService.stopCurrent(MainActivity.this);
                                }
                            }
                        }
                        answer(id,json);
                    } catch(Exception problem) {
                        stopChild();
                        answer(id,"{\"ok\":false,\"error\":\"无法启动 Android 本机服务，请检查设备兼容性。\"}");
                    }
                });
            }catch(RejectedExecutionException full){answer(id,"{\"ok\":false,\"error\":\"内核正忙\"}");}
        }
        @JavascriptInterface public void save(String name,String text) {
            if(closed||text==null||text.length()>12*1024*1024||
                !("infin-config.json".equals(name)||"infin-backup.json".equals(name)||"infin-runtime.json".equals(name))){toast("不支持的文件或文件过大");return;}
            runOnUiThread(()->{
                if(closed||file!=null)return;
                file=text.getBytes(StandardCharsets.UTF_8);
                Intent i=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("application/json").putExtra(Intent.EXTRA_TITLE,name);
                try {startActivityForResult(i,SAVE);}
                catch(ActivityNotFoundException e){file=null;toast("设备上未提供系统文件选择器。");}
            });
        }
        @JavascriptInterface public void share(String text) {
            if(closed||text==null||text.isEmpty()||text.length()>65536){toast("请改用文件导出。");return;}
            runOnUiThread(()->{
                if(closed)return;
                new AlertDialog.Builder(MainActivity.this).setTitle("分享节点凭据？")
                    .setMessage("分享内容包括连接密钥，请只选择信任的接收方。")
                    .setNegativeButton("取消",null).setPositiveButton("选择应用",(d,b)->{
                        Intent i=new Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT,text);
                        try{startActivity(Intent.createChooser(i,"分享节点"));}
                        catch(ActivityNotFoundException ignored){toast("未找到接收应用。");}
                    }).show();
            });
        }
    }
    @Override protected void onDestroy(){
        closed=true;
        requested=null;
        TunnelService.stopCurrent(this);
        if(chooser!=null)chooser.onReceiveValue(null);
        if(page!=null){page.removeJavascriptInterface("NativeInfin");page.destroy();page=null;}
        tasks.shutdown();
        new Thread(()->{
            try{tasks.awaitTermination(55,TimeUnit.SECONDS);}catch(InterruptedException ignored){}
            stopChild();
        },"infin-stop").start();
        super.onDestroy();
    }
}
