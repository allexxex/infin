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
    private volatile TunnelService.Endpoint requested;
    private static final String ORIGIN = "https://appassets.androidplatform.net/workspace";
    private final ExecutorService tasks = new ThreadPoolExecutor(1, 1, 0, TimeUnit.SECONDS,
            new ArrayBlockingQueue<Runnable>(32), new ThreadPoolExecutor.AbortPolicy());
    private WebView page;
    private ValueCallback<Uri[]> chooser;
    private byte[] file;
    private AndroidUpdates updates;
    private volatile boolean closed;
    private java.lang.Process backend;
    private BufferedWriter writer;
    private BufferedReader reader;
    private String entry;

    // Receive plain text only. Never follow an intent URI, accept an attachment,
    // or place untrusted text in evaluated JavaScript. Consumption is one-shot.
    private final java.util.concurrent.atomic.AtomicReference<String> incoming =
            new java.util.concurrent.atomic.AtomicReference<>();
    private void offerShare(Intent intent) {
        if (intent==null || !(Intent.ACTION_SEND.equals(intent.getAction()) || Intent.ACTION_VIEW.equals(intent.getAction())) ||
                (intent.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY)!=0) return;
        try {
            CharSequence shared;
            if (Intent.ACTION_VIEW.equals(intent.getAction())) {
                String link=intent.getDataString();
                if (link==null || link.length()>8192 ||
                        !(link.startsWith("infin://import?") || link.startsWith("infin://import/?"))) {
                    toast("导入链接无效。"); return;
                }
                for(int i=0;i<link.length();i++){
                    char c=link.charAt(i);
                    if(c<=32 || c>=127 || c=='"' || c=='#' || c=='\\'){
                        toast("导入链接无效。"); return;
                    }
                }
                shared=link;
            } else {
                if (!"text/plain".equalsIgnoreCase(intent.getType()) ||
                        intent.getData()!=null || intent.hasExtra(Intent.EXTRA_STREAM)) {
                    toast("请使用应用内的文件选择器导入附件。"); return;
                }
                shared=intent.getCharSequenceExtra(Intent.EXTRA_TEXT);
            }
            if (shared==null || shared.length()>262144) {
                toast("分享内容为空或过大，请改用文件导入。"); return;
            }
            String value=shared.toString().trim();
            if(value.isEmpty() || value.indexOf('\0')!=-1 || value.getBytes(StandardCharsets.UTF_8).length>262144) {
                toast("无法读取分享内容。超过 256 KiB 请使用文件。");return;
            }
            if (!incoming.compareAndSet(null,value)) {
                toast("请先处理上一次分享。");return;
            }
            if(page!=null&&!closed)page.evaluateJavascript(
                "if(typeof infinReceiveShare==='function')infinReceiveShare()",null);
        } catch(RuntimeException invalid) {
            toast("无法读取这次分享。");
        } finally {
            // Do not reuse the original intent during a subsequent resume.
            setIntent(new Intent(this,MainActivity.class).setAction(Intent.ACTION_MAIN));
        }
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        offerShare(intent);
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        updates=new AndroidUpdates(this);
        if(state==null)offerShare(getIntent());
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        boolean tv = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_TYPE_MASK)
                == Configuration.UI_MODE_TYPE_TELEVISION;
        entry = ORIGIN + (tv ? "?tv=1" : "");
        try {
            networks=getSystemService(android.net.ConnectivityManager.class);
            networks.registerDefaultNetworkCallback(observer);
        }catch(RuntimeException unavailable){networks=null;}
        observePhysical();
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
    @Override protected void onPause(){updates.pause();if(page!=null)page.onPause();super.onPause();}
    @Override protected void onResume(){super.onResume();updates.resume();if(page!=null){page.onResume();page.evaluateJavascript("if(typeof infinResume==='function')infinResume()",null);}}
    private void toast(String text) {
        runOnUiThread(()->{if(!closed)Toast.makeText(this,text,Toast.LENGTH_LONG).show();});
    }
    private static boolean document(Uri uri) {
        return uri!=null && ContentResolver.SCHEME_CONTENT.equals(uri.getScheme())
                && uri.getAuthority()!=null && !uri.getAuthority().isEmpty();
    }
    private void chooseVPN(boolean enable) {
        if(closed)return;
        if(!enable){
            if(TunnelService.state()==2)TunnelService.stopCurrent(this);
            return;
        }
        if(requested!=null||TunnelService.state()!=0)return;
        TunnelService.Endpoint ep=TunnelService.endpoint;
        if(ep==null){toast("请先启动内核");return;}
        requested=ep;
        // Only a user-initiated connect reaches prepare. Never cache Android consent.
        try {
            Intent consent=VpnService.prepare(this);
            if(consent!=null)startActivityForResult(consent,VPN);
            else vpnPrepared();
        }catch(RuntimeException ex){requested=null;toast("系统未提供 VPN 授权，请使用本机代理。");}
    }
    private boolean pendingVPN(){
        return !closed && requested!=null && requested==TunnelService.endpoint && TunnelService.state()==0;
    }
    private void vpnPrepared() {
        if(!pendingVPN()){requested=null;return;}
        SharedPreferences ui=getSharedPreferences("vpn_ui",MODE_PRIVATE);
        ui.edit().putBoolean("introSeen",true).apply();
        if(Build.VERSION.SDK_INT>=33 && !ui.getBoolean("notificationsAsked",false)) {
            ui.edit().putBoolean("notificationsAsked",true).apply();
            if(checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED){
                try {
                    requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS},NOTIFY);
                    return;
                }catch(RuntimeException ignored){ /* Notifications are optional. */ }
            }
        }
        startApproved();
    }
    private void startApproved(){
        if(pendingVPN())TunnelService.startFromForeground(this,requested);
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
    private volatile TunnelService.SocketGuard socketGuard;
    private void launch() throws IOException {
        File exe = new File(getApplicationInfo().nativeLibraryDir,"libinfin.so");
        File dir = new File(getCacheDir(),"core");
        if(!dir.isDirectory() && !dir.mkdir())throw new IOException();
        ProcessBuilder pb=new ProcessBuilder(exe.getAbsolutePath()).directory(dir);
        pb.environment().put("TMPDIR",dir.getAbsolutePath());
        pb.environment().put("HOME",getNoBackupFilesDir().getAbsolutePath());
        pb.environment().put("XDG_CONFIG_HOME",getNoBackupFilesDir().getAbsolutePath());
        pb.environment().put("GODEBUG","netdns=cgo");
        // A translated ARM APK may be running on an x86 Android guest.
        for(String abi:Build.SUPPORTED_ABIS){
            if(!"x86_64".equals(abi) && !"x86".equals(abi))continue;
            pb.environment().put("INFIN_ANDROID_X86","1");
            pb.environment().put("QUIC_GO_DISABLE_GSO","true");
            pb.environment().put("QUIC_GO_DISABLE_ECN","true");
            break;
        }
        TunnelService.SocketGuard guard=new TunnelService.SocketGuard();
        pb.environment().put("INFIN_ANDROID_GUARD","@"+guard.name);
        java.lang.Process child;
        try { child=pb.start(); }
        catch(IOException|RuntimeException failure){guard.close();throw failure;}
        socketGuard=guard;
        backend=child;
        new Thread(()->{
            try(InputStream errors=child.getErrorStream()) {
                byte[] b=new byte[4096];while(errors.read(b)!=-1){}
            }catch(IOException ignored){}
        },"infin-errors").start();
        synchronized(pipe){writer=new BufferedWriter(new OutputStreamWriter(child.getOutputStream(),StandardCharsets.UTF_8));publishNetwork();}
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
        synchronized(pipe){activeProbe="";try { if(writer!=null)writer.close(); } catch(IOException ignored){}}
        try {
            if(!child.waitFor(6,TimeUnit.SECONDS))child.destroyForcibly();
        } catch(InterruptedException ignored){child.destroy();}
        try{if(reader!=null)reader.close();}catch(IOException ignored){}
        if(socketGuard!=null){socketGuard.close();socketGuard=null;}
    }
    private void answer(int id,String json) {
        if(closed)return;
        String payload=Base64.encodeToString(json.getBytes(StandardCharsets.UTF_8),Base64.NO_WRAP);
        runOnUiThread(()->{
            if(!closed && page!=null)page.evaluateJavascript("infinReply("+id+",'"+payload+"')",null);
        });
    }
    private final Object pipe = new Object();
    // The app-scoped default network may change while the Activity is behind
    // another app. Keep a bounded, in-memory snapshot. Never request location,
    // Wi-Fi identity or device identifiers, or pass link details to WebView.
    private android.net.ConnectivityManager networks;
    private android.net.Network tracked;
    private android.net.LinkProperties lastLink;
    private String transport = "";
    private boolean viaTunnel;
    private int vpnOwner=-1;
    private final PhysicalLinks<android.net.Network,android.net.LinkProperties> physical=new PhysicalLinks<>();
    private volatile boolean observingPhysical;

    // Observe only existing networks. Never request a new cellular connection
    // or bind the app process. Only protected core sockets use this selection.
    private void observePhysical(){
        if(networks==null)return;
        try{
            android.net.NetworkRequest req=new android.net.NetworkRequest.Builder()
                .addCapability(android.net.NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .addCapability(android.net.NetworkCapabilities.NET_CAPABILITY_NOT_VPN).build();
            networks.registerNetworkCallback(req,physicalObserver);
            observingPhysical=true;
        }catch(RuntimeException unsupported){/* Default network type remains available. */}
    }
    private boolean ownTunnel(){
        if(!viaTunnel||lastLink==null)return false;
        boolean active=TunnelService.state()!=0;
        boolean exact=false;
        // Android 10 does not expose the VPN owner UID. Match both addresses
        // assigned by our active VpnService. Never fall back on "tun*" alone.
        if(active&&vpnOwner<0){
            boolean v4=false,v6=false;
            for(android.net.LinkAddress p:lastLink.getLinkAddresses()){
                String addr=linkAddress(p.getAddress());
                if(TunnelService.TUN_V4.equals(addr)&&p.getPrefixLength()==32)v4=true;
                if(("fd51:db72:1:0:0:0:0:1".equalsIgnoreCase(addr)||TunnelService.TUN_V6.equalsIgnoreCase(addr))&&p.getPrefixLength()==128)v6=true;
            }
            exact=v4&&v6;
        }
        return PhysicalLinks.owned(active,viaTunnel,vpnOwner,android.os.Process.myUid(),exact);
    }
    private final android.net.ConnectivityManager.NetworkCallback physicalObserver=new android.net.ConnectivityManager.NetworkCallback(){
        private void change(android.net.Network id,android.net.NetworkCapabilities caps,android.net.LinkProperties link,boolean lost){
            synchronized(pipe){
                if(closed)return;
                android.net.LinkProperties before=physical.unique(transport);
                if(lost)physical.lost(id);
                else if(caps!=null){
                    boolean eligible=caps.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_NOT_VPN)&&
                        caps.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_INTERNET)&&
                        !caps.hasTransport(android.net.NetworkCapabilities.TRANSPORT_VPN);
                    physical.transport(id,eligible?transportOf(caps):"other");
                }else if(link!=null)physical.properties(id,link);
                else physical.available(id);
                if(!ownTunnel()||before==physical.unique(transport))return;
                generation++;
                try{publishNetwork();}catch(IOException ignored){}
            }
        }
        @Override public void onAvailable(android.net.Network id){change(id,null,null,false);}
        @Override public void onCapabilitiesChanged(android.net.Network id,android.net.NetworkCapabilities c){change(id,c,null,false);}
        @Override public void onLinkPropertiesChanged(android.net.Network id,android.net.LinkProperties link){change(id,null,link,false);}
        @Override public void onLost(android.net.Network id){change(id,null,null,true);}
    };
    private long generation;
    private static String transportOf(android.net.NetworkCapabilities c){
        if(c.hasTransport(android.net.NetworkCapabilities.TRANSPORT_ETHERNET))return "ethernet";
        if(c.hasTransport(android.net.NetworkCapabilities.TRANSPORT_WIFI))return "wifi";
        if(c.hasTransport(android.net.NetworkCapabilities.TRANSPORT_CELLULAR))return "cellular";
        return "other";
    }
    private void networkEvent(android.net.Network n,android.net.LinkProperties props,
                              android.net.NetworkCapabilities caps,boolean available,boolean lost){
        synchronized(pipe){
            if(closed)return;
            if(available){
                if(n.equals(tracked))return;
                tracked=n;lastLink=null;transport="";viaTunnel=false;vpnOwner=-1;
            }else{
                // A late callback for the previous network cannot switch us back.
                if(!n.equals(tracked))return;
                if(lost){
                    tracked=null;lastLink=null;transport="";viaTunnel=false;vpnOwner=-1;
                }else if(caps!=null){
                    String next=transportOf(caps);
                    boolean tunneled=caps.hasTransport(android.net.NetworkCapabilities.TRANSPORT_VPN);
                    int owner=tunneled&&Build.VERSION.SDK_INT>=30?caps.getOwnerUid():-1;
                    if(next.equals(transport)&&viaTunnel==tunneled&&vpnOwner==owner)return;
                    transport=next;viaTunnel=tunneled;vpnOwner=owner;
                }else{
                    if(props==null||props.equals(lastLink))return;
                    lastLink=props;
                }
            }
            generation++;
            try{publishNetwork();}catch(IOException ignored){}
        }
    }
    private static String linkAddress(java.net.InetAddress ip){
        if(ip==null||ip.isAnyLocalAddress()||ip.isMulticastAddress()||ip.isLoopbackAddress())return null;
        String s=ip.getHostAddress();
        if(s==null)return null;
        int zone=s.indexOf('%');
        return zone<0?s:s.substring(0,zone);
    }
    private String networkFrame(){
        String fallback="{\"networkChange\":"+generation+"}";
        if(tracked==null||transport.isEmpty()||lastLink==null)return fallback;
        try{
            org.json.JSONObject event=new org.json.JSONObject();
            org.json.JSONObject link=new org.json.JSONObject().put("kind",transport);
            android.net.LinkProperties resolved=lastLink;
            if(viaTunnel){
                boolean own=ownTunnel();
                resolved=own?physical.unique(transport):null;
                if(own&&observingPhysical&&resolved==null)return fallback;
            }
            if(resolved!=null){
                String name=resolved.getInterfaceName();
                if(name!=null&&name.matches("[A-Za-z0-9_.:-]{1,32}"))link.put("name",name);
                org.json.JSONArray addresses=new org.json.JSONArray(),gateways=new org.json.JSONArray();
                for(android.net.LinkAddress a:resolved.getLinkAddresses()){
                    String value=linkAddress(a.getAddress());
                    if(value!=null&&addresses.length()<24)addresses.put(value+"/"+a.getPrefixLength());
                }
                for(android.net.RouteInfo r:resolved.getRoutes()){
                    if(!r.isDefaultRoute()||!r.hasGateway())continue;
                    String value=linkAddress(r.getGateway());
                    if(value!=null&&gateways.length()<8)gateways.put(value);
                }
                link.put("addresses",addresses).put("gateways",gateways);
            }
            return event.put("networkChange",generation).put("mobileLink",link).toString();
        }catch(org.json.JSONException|RuntimeException ignored){return fallback;}
    }
    private void publishNetwork()throws IOException{
        TunnelService.SocketGuard guard=socketGuard;
        if(guard!=null){
            android.net.Network candidate=null;
            if(tracked!=null && lastLink!=null && !transport.isEmpty()){
                if(!viaTunnel)candidate=tracked;
                else if(ownTunnel())candidate=physical.uniqueId(transport);
            }
            guard.updateNetwork(candidate);
        }
        if(generation==0||writer==null)return;
        writer.write(networkFrame());
        writer.newLine();writer.flush();
    }
    private final android.net.ConnectivityManager.NetworkCallback observer = new android.net.ConnectivityManager.NetworkCallback(){
        @Override public void onAvailable(android.net.Network n){networkEvent(n,null,null,true,false);}
        @Override public void onCapabilitiesChanged(android.net.Network n,android.net.NetworkCapabilities c){networkEvent(n,null,c,false,false);}
        @Override public void onLinkPropertiesChanged(android.net.Network n,android.net.LinkProperties p){networkEvent(n,p,null,false,false);}
        @Override public void onLost(android.net.Network n){networkEvent(n,null,null,false,true);}
    };

    private String activeProbe = "";
    private final java.util.Set<String> cancelled = new java.util.HashSet<>();

    // Request and reply messages stay one-to-one. This special notification
    // has no response and can pass the single-threaded request queue.
    private boolean cancelTransfer(String key,boolean closing){
        synchronized(pipe){
            if(closing)key=activeProbe;
            if(key==null||!key.matches("[a-zA-Z0-9_-]{1,128}"))return false;
            if(!key.equals(activeProbe)){
                if(cancelled.size()>=32)cancelled.clear();
                cancelled.add(key);return true;
            }
            try{
                if(writer==null)return false;
                writer.write("{\"interrupt\":\""+key+"\"}");
                writer.newLine();writer.flush();return true;
            }catch(IOException ignored){return false;}
        }
    }
    private final class Bridge {
        @JavascriptInterface public void appUpdate(){
            runOnUiThread(()->{if(!closed)updates.show();});
        }
        @JavascriptInterface public String coreArch(){
            // The installed ABI can differ from the device's preferred ABI.
            if(!android.os.Process.is64Bit())return "arm";
            String arch=System.getProperty("os.arch","");
            return "x86_64".equals(arch)||"amd64".equals(arch)?"amd64":"arm64";
        }
        @JavascriptInterface public String appUpdateLabel(){return updates.label();}
        @JavascriptInterface public boolean vpnIntroSeen(){
            return !closed && getSharedPreferences("vpn_ui",MODE_PRIVATE).getBoolean("introSeen",false);
        }
        @JavascriptInterface public boolean rememberWorkspace(String salt,String key){
            return !closed && WorkspaceUnlock.remember(MainActivity.this,salt,key);
        }
        @JavascriptInterface public String loadWorkspaceKey(String salt){
            return closed?null:WorkspaceUnlock.load(MainActivity.this,salt);
        }
        @JavascriptInterface public boolean forgetWorkspaceKey(){
            return !closed && WorkspaceUnlock.forget(MainActivity.this);
        }
        @JavascriptInterface public boolean hasShare(){return !closed&&incoming.get()!=null;}
        @JavascriptInterface public String takeShare(){return closed?null:incoming.getAndSet(null);}
        @JavascriptInterface public boolean cancelProbe(String key){return !closed&&cancelTransfer(key,false);}
        @JavascriptInterface public int vpnState(){return requested!=null?1:TunnelService.state();}
        @JavascriptInterface public String vpnCounters(){return TunnelService.counters();}
        @JavascriptInterface public String vpnPath(){return TunnelService.pathStatus();}
        @JavascriptInterface public void setVPN(boolean enable){runOnUiThread(()->chooseVPN(enable));}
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
                        if(req.has("networkChange")||req.has("mobileLink")||req.has("interrupt")||req.getInt("id")!=id){answer(id,"{\"ok\":false,\"error\":\"无效的请求编号\"}");return;}
                        if(("start".equals(action)||"stop".equals(action)) && (requested!=null||TunnelService.state()!=0)){
                            answer(id,"{\"ok\":false,\"error\":\"请先断开 Android VPN，再停止或重新应用配置。\"}");return;
                        }
                        String wire=msg;
                        TunnelService.Endpoint candidate=null;
                        if("start".equals(action)) {
                            candidate=new TunnelService.Endpoint(backend,socketGuard);
                            req.put("vpn",new JSONObject().put("port",candidate.port).put("key",candidate.password));
                            wire=req.toString();
                        }
                        String key="probe".equals(action)?req.getJSONObject("data").optString("id",""):"";
                        synchronized(pipe){
                            if(closed)return;
                            if(!key.isEmpty()&&cancelled.remove(key)){
                                answer(id,"{\"ok\":false,\"error\":\"测速已停止\"}");return;
                            }
                            activeProbe=key;
                            writer.write(wire);writer.newLine();writer.flush();
                        }
                        String json=reader.readLine();
                        synchronized(pipe){activeProbe="";}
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
                !("infin-config.json".equals(name)||"infin-backup.json".equals(name)||"infin-runtime.json".equals(name)||
                  "infin-debug-ca.pem".equals(name)||"infin-wg.conf".equals(name)||"infin-usage.json".equals(name)||"infin-redacted.har".equals(name))){toast("不支持的文件或文件过大");return;}
            runOnUiThread(()->{
                if(closed||file!=null)return;
                file=text.getBytes(StandardCharsets.UTF_8);
                Intent i=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                     .setType(!name.endsWith(".json")?"application/octet-stream":"application/json").putExtra(Intent.EXTRA_TITLE,name);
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
        updates.close();
        closed=true;
        incoming.set(null);
        cancelTransfer("",true);
        if(networks!=null&&observingPhysical){try{networks.unregisterNetworkCallback(physicalObserver);}catch(RuntimeException ignored){}}
        if(networks!=null){try{networks.unregisterNetworkCallback(observer);}catch(RuntimeException ignored){}}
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
