package app.infin.workspace;

import android.app.*;
import android.content.*;
import android.net.VpnService;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.ConnectivityManager;
import android.os.*;
import android.widget.Toast;
import hev.htproxy.TProxyService;
import java.io.*;
import java.net.*;
import java.nio.charset.StandardCharsets;
import java.util.UUID;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicBoolean;

public final class TunnelService extends VpnService {
    static final String TUN_V4="198.18.0.1", TUN_V6="fd51:db72:1::1";
    static final String STOP="app.infin.workspace.STOP_TUNNEL";
    private static final int NOTICE=706;
    private static final String CHANNEL="infin-vpn";
    private static final ScheduledExecutorService io=Executors.newSingleThreadScheduledExecutor();
    private static volatile TunnelService live;
    private static volatile boolean scheduled;
    static volatile Endpoint endpoint;
    private volatile Endpoint held;
    private volatile boolean ready;
    private final long sessionId=SystemClock.elapsedRealtimeNanos();
    private final AtomicBoolean closed=new AtomicBoolean();
    private ParcelFileDescriptor device;
    private File config;
    private boolean started;
    private ScheduledFuture<?> watchdog;
    private volatile String path="等待出站连接";
    private Network announced;

    // sing-box control.ProtectPath passes one unconnected socket over a
    // private Unix socket. Respond with a byte ONLY on success (EOF = error).
    // The guard spans the console lifetime since VPN can start after the core.
    static final class SocketGuard implements Closeable {
        final String name="infin-"+UUID.randomUUID().toString();
        private final android.net.LocalServerSocket listener;
        private volatile boolean stopped;
        private volatile Network upstream;
        void updateNetwork(Network next){
            if(java.util.Objects.equals(next,upstream))return;
            upstream=next;
            TunnelService s=live;
            if(s!=null && s.ready && s.held!=null && s.held.guard==this){
                io.execute(s::updateUnderlying);
            }
        }
        SocketGuard() throws IOException {
            listener=new android.net.LocalServerSocket(name);
            Thread worker=new Thread(this::run,"infin-vpn-guard");
            worker.setDaemon(true);
            worker.start();
        }
        private void run(){
            while(!stopped){
                try(android.net.LocalSocket client=listener.accept()){
                    if(stopped)return;
                    android.net.Credentials peer=client.getPeerCredentials();
                    if(peer==null || peer.getUid()!=android.os.Process.myUid())continue;
                    client.setSoTimeout(1500);
                    int marker=client.getInputStream().read();
                    FileDescriptor[] fds=client.getAncillaryFileDescriptors();
                    if(fds==null)continue;
                    try{
                        if(marker!=1 || fds.length!=1)continue;
                        TunnelService current=live;
                        if(current!=null && !current.prepareSocket(this,fds[0]))continue;
                        client.getOutputStream().write(1);
                    }finally{
                        for(FileDescriptor fd:fds){
                            try{android.system.Os.close(fd);}catch(android.system.ErrnoException ignored){}
                        }
                    }
                }catch(IOException|RuntimeException ignored){
                    if(!stopped)SystemClock.sleep(10);
                }
            }
        }
        @Override public void close(){
            stopped=true;
            try{listener.close();}catch(IOException ignored){}
        }
    }

    static final class Endpoint {
        final SocketGuard guard;
        final int port;
        final String password=UUID.randomUUID().toString().replace("-","");
        final java.lang.Process owner;
        Endpoint(java.lang.Process proc,SocketGuard guard)throws IOException {
            owner=proc;
            this.guard=guard;
            try(ServerSocket l=new ServerSocket(0,1,InetAddress.getByName("127.0.0.1"))){
                port=l.getLocalPort();
            }
        }
        boolean healthy() {
            if(!owner.isAlive() || this!=endpoint)return false;
            // Check that the authenticated SOCKS listener belongs to our current core.
            try(Socket socket=new Socket(Proxy.NO_PROXY)) {
                socket.connect(new InetSocketAddress("127.0.0.1",port),1200);
                socket.setSoTimeout(1500);
                DataInputStream in=new DataInputStream(socket.getInputStream());
                DataOutputStream out=new DataOutputStream(socket.getOutputStream());
                out.write(new byte[]{5,1,2});out.flush();
                if(in.readUnsignedShort()!=0x0502)return false;
                out.writeByte(1);out.writeByte(5);out.writeBytes("infin");
                out.writeByte(password.length());out.writeBytes(password);out.flush();
                return in.readUnsignedShort()==0x0100;
            } catch(IOException ignored) {return false;}
        }
        String yaml(){
            return "tunnel:\n  name: tun0\n  mtu: 1400\n  ipv4: 198.18.0.1\n  ipv6: 'fd51:db72:1::1'\n"+
                   "socks5:\n  address: 127.0.0.1\n  port: "+port+"\n  udp: 'udp'\n  username: 'infin'\n  password: '"+password+"'\n"+
                   "misc:\n  log-level: error\n";
        }
    }

    private Network currentNetwork(){
        Endpoint ep=held;
        Network n=ep==null || ep.guard==null?null:ep.guard.upstream;
        if(n==null)return null;
        try{
            NetworkCapabilities caps=getSystemService(ConnectivityManager.class).getNetworkCapabilities(n);
            if(caps!=null && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
                    && !caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN))return n;
        }catch(RuntimeException ignored){}
        return null;
    }
    // Serialize network announcements with interface setup and teardown.
    private void updateUnderlying(){
        if(!ready || closed.get() || live!=this)return;
        Network n=currentNetwork();
        if(java.util.Objects.equals(announced,n))return;
        try{
            if(setUnderlyingNetworks(n==null?null:new Network[]{n}))announced=n;
        }catch(RuntimeException ignored){}
    }
    private boolean prepareSocket(SocketGuard guard,FileDescriptor fd)throws IOException{
        if(closed.get() || held==null || held.guard!=guard)return false;
        try(ParcelFileDescriptor socket=ParcelFileDescriptor.dup(fd)){
            if(!protect(socket.getFd())){path="系统拒绝出站保护";return false;}
        }
        Network n=currentNetwork();
        path="已保护 · 系统选路";
        if(n!=null){
            try{
                n.bindSocket(fd);
                path="已保护 · 已绑定底层网络";
            }catch(IOException|RuntimeException unavailable){
                // Keep protection if the network disappears during handover.
                path="已保护 · 底层网络绑定失败，沿用系统选路";
            }
        }
        return true;
    }
    static String pathStatus(){
        TunnelService s=live;
        return s==null || !s.ready || s.closed.get()?"":s.path;
    }
    static int state(){
        TunnelService s=live;
        if(s!=null && s.ready && !s.closed.get())return 2;
        return s!=null || scheduled ? 1:0;
    }
    // HEV reports packets and bytes read from the VPN, then written back.
    // Do not expose endpoint addresses, credentials or per-flow data here.
    static String counters(){
        TunnelService s=live;
        if(s==null || !s.ready || s.closed.get())return "";
        try {
            long[] n=TProxyService.TProxyGetStats();
            if(n==null || n.length!=4 || s!=live || !s.ready || s.closed.get())return "";
            return s.sessionId+","+n[1]+","+n[3];
        } catch(RuntimeException|LinkageError unavailable){return "";}
    }
    static void startFromForeground(Context app,Endpoint expected) {
        if(expected==null || expected!=endpoint || state()!=0)return;
        scheduled=true;
        try { app.startForegroundService(new Intent(app,TunnelService.class)); }
        catch(RuntimeException ex) {scheduled=false;Toast.makeText(app,"系统未允许启动 VPN 服务",Toast.LENGTH_LONG).show();}
    }
    static void stopCurrent(Context app) {
        scheduled=false;
        TunnelService s=live;
        if(s!=null)s.shutdown(null);
        else app.stopService(new Intent(app,TunnelService.class));
    }
    @Override public int onStartCommand(Intent intent,int flags,int startId) {
        if(intent==null || STOP.equals(intent.getAction())){shutdown(null);return START_NOT_STICKY;}
        if(live==this)return START_NOT_STICKY;
        if(!scheduled || endpoint==null || closed.get()){stopSelf();return START_NOT_STICKY;}
        live=this;scheduled=false;held=endpoint;
        try {
            if(prepare(this)!=null){shutdown("VPN 未授权");return START_NOT_STICKY;}
            getSystemService(NotificationManager.class).createNotificationChannel(
                new NotificationChannel(CHANNEL,"infin VPN",NotificationManager.IMPORTANCE_LOW));
            startForeground(NOTICE,notification("正在连接本机内核"));
            io.execute(this::open);
        }catch(RuntimeException denied){shutdown("系统不允许启动 VPN，请检查系统设置。");}
        return START_NOT_STICKY;
    }
    private Notification notification(String message) {
        PendingIntent tap=PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class),PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop=PendingIntent.getService(this,1,new Intent(this,TunnelService.class).setAction(STOP),PendingIntent.FLAG_IMMUTABLE);
        return new Notification.Builder(this,CHANNEL).setContentTitle("infin VPN").setContentText(message)
            .setContentIntent(tap).setOngoing(true).setOnlyAlertOnce(true)
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .addAction(new Notification.Action.Builder(null,"断开 VPN",stop).build()).build();
    }
    private void open() {
        try{
            if(closed.get())return;
            if(!held.healthy())throw new IOException();
            config=File.createTempFile("vpn-",".yml",getCacheDir());
            try(FileOutputStream f=new FileOutputStream(config)){f.write(held.yaml().getBytes(StandardCharsets.UTF_8));}
            if(closed.get())return;
            Builder b=new Builder().setSession("infin").setMtu(1400)
                .addAddress(TUN_V4,32).addAddress(TUN_V6,128)
                .addRoute("0.0.0.0",0).addRoute("::",0)
                .addDnsServer("198.18.0.2").addDnsServer("fd51:db72:1::2")
                .addDisallowedApplication(getPackageName()).setBlocking(false);
            device=b.establish();
            if(device==null || closed.get())throw new IOException();
            started=TProxyService.TProxyStartService(config.getAbsolutePath(),device.getFd());
            if(!started)throw new IOException();
            Thread.sleep(350);
            if(!TProxyService.TProxyIsRunning() || closed.get())throw new IOException();
            config.delete();
            ready=true;
            updateUnderlying();
            watchdog=io.scheduleWithFixedDelay(()->{
                if(closed.get())return;
                if(!TProxyService.TProxyIsRunning()||!held.healthy())shutdown("本机内核或隧道不可用，已断开 VPN。");
            },3,4,TimeUnit.SECONDS);
            getSystemService(NotificationManager.class).notify(NOTICE,notification("正在转发应用流量"));
        }catch(Exception|LinkageError failure){shutdown("VPN 启动失败，已释放网络接口。");}
    }
    private void shutdown(String reason) {
        if(!closed.compareAndSet(false,true))return;
        ready=false;
        io.execute(()->{
            if(watchdog!=null)watchdog.cancel(false);
            try{if(started)TProxyService.TProxyStopService();}catch(LinkageError ignored){}
            if(device!=null)try{device.close();}catch(IOException ignored){}
            if(config!=null)config.delete();
            new Handler(Looper.getMainLooper()).post(()->{
                if(live==this)live=null;
                scheduled=false;
                stopForeground(STOP_FOREGROUND_REMOVE);
                stopSelf();
                if(reason!=null)Toast.makeText(getApplicationContext(),reason,Toast.LENGTH_LONG).show();
            });
        });
    }
    @Override public void onRevoke(){shutdown("VPN 授权已撤销");}
    @Override public void onTaskRemoved(Intent root){shutdown(null);}
    @Override public void onDestroy(){shutdown(null);super.onDestroy();}
}
