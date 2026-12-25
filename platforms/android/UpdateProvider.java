package app.infin.workspace;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.*;
import android.content.pm.*;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import android.provider.Settings;
import android.widget.Toast;
import java.io.*;
import java.security.MessageDigest;
import java.util.concurrent.*;

// A single, read-only, explicitly granted URI. No arbitrary cache paths.
public final class UpdateProvider extends ContentProvider {
    static final Uri URI=Uri.parse("content://app.infin.workspace.update/update.apk");
    static final String TYPE="application/vnd.android.package-archive";
    static File apk(Context c){return new File(c.getCacheDir(),"release/update.apk");}
    public boolean onCreate(){return true;}
    public String getType(Uri u){return URI.equals(u)?TYPE:null;}
    public ParcelFileDescriptor openFile(Uri u,String mode)throws FileNotFoundException{
        if(!URI.equals(u)||!"r".equals(mode))throw new FileNotFoundException();
        return ParcelFileDescriptor.open(apk(getContext()),ParcelFileDescriptor.MODE_READ_ONLY);
    }
    public Cursor query(Uri u,String[] columns,String where,String[] args,String order){
        if(!URI.equals(u))return null;
        if(columns==null)columns=new String[]{OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE};
        MatrixCursor c=new MatrixCursor(columns);
        MatrixCursor.RowBuilder row=c.newRow();
        for(String name:columns){
            if(OpenableColumns.DISPLAY_NAME.equals(name))row.add("infin.apk");
            else if(OpenableColumns.SIZE.equals(name))row.add(apk(getContext()).length());
            else row.add(null);
        }
        return c;
    }
    public int delete(Uri u,String w,String[] a){throw new UnsupportedOperationException();}
    public int update(Uri u,ContentValues v,String w,String[] a){throw new UnsupportedOperationException();}
    public Uri insert(Uri u,ContentValues v){throw new UnsupportedOperationException();}
}

final class AndroidUpdates {
    private static final String PIN="724793ba076dd3f45b25326a775269e040afc2370c991ad7d3983428db85def0";
    private static final long DAY=86400000L;
    private final Activity ui;
    private final SharedPreferences prefs;
    private final ExecutorService tasks=Executors.newSingleThreadExecutor();
    private final Handler main=new Handler(Looper.getMainLooper());
    private final Runnable tick=this::checkDaily;
    private volatile Process child;
    private volatile boolean busy,closed,cancelled;
    private volatile String version="",status="";
    private boolean visible,permissionRequested;
    private volatile File pending;
    private volatile String current="";
    AndroidUpdates(Activity a){
        ui=a;
        prefs=a.getSharedPreferences("application_updates",Context.MODE_PRIVATE);
        try {current=a.getPackageManager().getPackageInfo(a.getPackageName(),0).versionName;}
        catch(Exception ignored){}
        if(current.equals(prefs.getString("from","")))version=prefs.getString("available","");
        if(!version.isEmpty())status="发现新版本 "+version;
    }
    void resume(){
        visible=true;
        if(permissionRequested){
            permissionRequested=false;
            if(ui.getPackageManager().canRequestPackageInstalls())install();
            else toast("未获得安装权限，旧版和配置保持不变。");
        }
        main.removeCallbacks(tick);
        main.postDelayed(tick,12000);
    }
    void pause(){visible=false;main.removeCallbacks(tick);}
    void close(){closed=true;pause();tasks.shutdownNow();Process p=child;if(p!=null)p.destroy();}
    private void checkDaily(){
        if(!visible||closed)return;
        long delta=System.currentTimeMillis()-prefs.getLong("last",0);
        if(automatic()&&!busy&&(delta<0||delta>=DAY))run("",true);
        main.postDelayed(tick,3600000);
    }
    private boolean automatic(){return prefs.getBoolean("automatic",true);}
    String label(){return busy?status:!version.isEmpty()?"新版 "+version:"v"+current;}
    private void toast(String msg){if(visible&&!closed)Toast.makeText(ui,msg,Toast.LENGTH_LONG).show();}
    void show(){
        if(!visible||closed)return;
        if(busy){
            new AlertDialog.Builder(ui).setTitle(status).setNegativeButton("继续",null)
                .setPositiveButton("取消操作",(d,w)->{
                    cancelled=true;
                    Process p=child;
                    if(p!=null)p.destroy();
                }).show();
            return;
        }
        AlertDialog.Builder b=new AlertDialog.Builder(ui).setTitle("infin · v"+current)
            .setMessage((version.isEmpty()?status:"可更新到 v"+version)+"\n从 GitHub 检查 Android 正式版。安装将断开连接，请先保存临时会话并备份。")
            .setNegativeButton("关闭",null)
            .setNeutralButton(automatic()?"关闭每日检查":"开启每日检查",(d,w)->{
                prefs.edit().putBoolean("automatic",!automatic()).apply();
                toast(automatic()?"已开启每日检查":"已关闭每日检查");
            });
        if(version.isEmpty())b.setPositiveButton("检查更新",(d,w)->run("",false));
        else b.setPositiveButton("下载并更新",(d,w)->run(version,false));
        b.show();
    }
    private static String pin(PackageInfo info)throws Exception{
        if(info==null||info.signingInfo==null||info.signingInfo.hasMultipleSigners())return "";
        Signature[] s=info.signingInfo.getApkContentsSigners();
        if(s==null||s.length!=1)return "";
        StringBuilder out=new StringBuilder();
        for(byte v:MessageDigest.getInstance("SHA-256").digest(s[0].toByteArray()))
            out.append(String.format(java.util.Locale.ROOT,"%02x",v&255));
        return out.toString();
    }
    private boolean compatible(File file,String expected)throws Exception{
        PackageManager pm=ui.getPackageManager();
        PackageInfo local=pm.getPackageInfo(ui.getPackageName(),PackageManager.GET_SIGNING_CERTIFICATES);
        PackageInfo apk=pm.getPackageArchiveInfo(file.getAbsolutePath(),PackageManager.GET_SIGNING_CERTIFICATES);
        return apk!=null && local.packageName.equals(apk.packageName) && expected.equals(apk.versionName)
            && apk.getLongVersionCode()>local.getLongVersionCode() && PIN.equals(pin(apk)) && PIN.equals(pin(local));
    }
    private void run(String expected,boolean silent){
        if(closed||busy)return;
        boolean fetch=!expected.isEmpty();
        cancelled=false;
        busy=true;
        status=fetch?"正在下载并校验…":"正在检查…";
        if(!silent)toast(status);
        tasks.execute(()->{
            File apk=UpdateProvider.apk(ui);
            File dir=apk.getParentFile();
            String result=null;
            boolean mismatch=false;
            try{
                if(!dir.isDirectory()&&!dir.mkdir())throw new IOException();
                File bin=new File(ui.getApplicationInfo().nativeLibraryDir,"libinfin.so");
                ProcessBuilder pb=new ProcessBuilder(bin.getPath(),"--app-release").directory(dir);
                pb.environment().put("GODEBUG","netdns=cgo");
                if(fetch){
                    pending=null;
                    ui.revokeUriPermission(UpdateProvider.URI,Intent.FLAG_GRANT_READ_URI_PERMISSION);
                    if(apk.exists()&&!apk.delete())throw new IOException();
                    pb.command().add(expected);
                }
                if(closed)return;
                child=pb.start();
                if(closed||cancelled||!child.waitFor(fetch?14410:50,TimeUnit.SECONDS))throw new IOException();
                try(BufferedReader r=new BufferedReader(new InputStreamReader(child.getInputStream()))){
                    String v=r.readLine();
                    if(child.exitValue()!=0||v!=null&&!v.matches("[0-9]+[.][0-9]+[.][0-9]+"))throw new IOException();
                    if(fetch&&(!expected.equals(v)||!compatible(apk,v)))mismatch=true;
                    else result=v==null?"":v;
                }
            }catch(Exception ignored){}
            finally{if(child!=null)child.destroy();child=null;}
            final String value=result;
            final boolean badSigner=mismatch;
            if(fetch&&result==null)apk.delete();
            main.post(()->{
                if(closed)return;
                busy=false;
                if(cancelled){
                    if(fetch)apk.delete();
                    status="已取消";
                    toast(status);
                    return;
                }
                if(value==null){
                    if(fetch){version="";prefs.edit().remove("available").apply();}
                    status=badSigner?"包名、证书或版本不兼容，已取消安装。请保留旧版并备份。":"GitHub 检查或校验失败，请稍后重试。";
                    if(!silent)toast(status);
                    return;
                }
                version=value;
                prefs.edit().putLong("last",System.currentTimeMillis()).putString("from",current).putString("available",value).apply();
                status=value.isEmpty()?"已是最新版本":"发现新版本 "+value;
                if(fetch){pending=apk;if(visible)install();}
                else if(!silent)show();
                else if(!value.isEmpty())toast(status+"，可在概览更新。");
            });
        });
    }
    private void install(){
        if(pending==null||!pending.isFile()||!visible||closed)return;
        try{
            if(!ui.getPackageManager().canRequestPackageInstalls()){
                permissionRequested=true;
                ui.startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:"+ui.getPackageName())));
                return;
            }
            Intent i=new Intent(Intent.ACTION_VIEW).setDataAndType(UpdateProvider.URI,UpdateProvider.TYPE)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            ui.startActivity(i);
            pending=null;
        }catch(RuntimeException ex){permissionRequested=false;toast("无法打开系统安装器，请检查安装权限。");}
    }
}
