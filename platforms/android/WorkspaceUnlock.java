package app.infin.workspace;

import android.content.Context;
import android.content.SharedPreferences;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import java.security.KeyStore;
import java.util.Arrays;
import java.util.Base64;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

// The WebView's encrypted infin-v1 workspace and portable backups stay unchanged.
// Only wrap the current workspace's derived key, never the user's password.
final class WorkspaceUnlock {
    private static final String PROVIDER="AndroidKeyStore";
    private static final String ALIAS="infin.workspace.unlock.v1";
    private static final String ENTRY="wrapped";
    private static SharedPreferences prefs(Context c){
        return c.getSharedPreferences(ALIAS,Context.MODE_PRIVATE);
    }
    private static KeyStore store() throws Exception {
        KeyStore ks=KeyStore.getInstance(PROVIDER);
        ks.load(null);
        return ks;
    }
    private static byte[] decode(String text,int length){
        if(text==null || text.length()!=((length+2)/3)*4)throw new IllegalArgumentException();
        byte[] bytes=Base64.getDecoder().decode(text);
        if(bytes.length!=length)throw new IllegalArgumentException();
        return bytes;
    }
    static synchronized boolean remember(Context c,String salt,String encoded){
        byte[] raw=null;
        try{
            byte[] aad=decode(salt,16);
            raw=decode(encoded,32);
            KeyGenerator generator=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,PROVIDER);
            generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                    KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setKeySize(256).build());
            Cipher cipher=Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(Cipher.ENCRYPT_MODE,generator.generateKey());
            cipher.updateAAD(aad);
            byte[] iv=cipher.getIV(),ct=cipher.doFinal(raw);
            if(iv.length!=12 || ct.length!=48)throw new IllegalStateException();
            byte[] record=Arrays.copyOf(iv,60);
            System.arraycopy(ct,0,record,12,ct.length);
            if(prefs(c).edit().putString(ENTRY,Base64.getEncoder().encodeToString(record)).commit())return true;
        }catch(Exception ignored){
            // Never log credentials or fall back to plaintext storage.
        }finally{if(raw!=null)Arrays.fill(raw,(byte)0);}
        forget(c);
        return false;
    }
    // Null means opt-out. An unreadable record falls back to password entry.
    static synchronized String load(Context c,String salt){
        byte[] raw=null;
        try{
            String saved=prefs(c).getString(ENTRY,null);
            if(saved==null)return null;
            byte[] record=decode(saved,60);
            SecretKey key=(SecretKey)store().getKey(ALIAS,null);
            Cipher cipher=Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(Cipher.DECRYPT_MODE,key,new GCMParameterSpec(128,record,0,12));
            cipher.updateAAD(decode(salt,16));
            raw=cipher.doFinal(record,12,48);
            return raw.length==32?Base64.getEncoder().encodeToString(raw):"";
        }catch(Exception ignored){return "";}
        finally{if(raw!=null)Arrays.fill(raw,(byte)0);}
    }
    static synchronized boolean forget(Context c){
        boolean removed=false;
        try{
            SharedPreferences p=prefs(c);
            if(!p.contains(ENTRY))return true;
            removed=p.edit().remove(ENTRY).commit();
        }catch(RuntimeException ignored){}
        try{
            KeyStore ks=store();
            ks.deleteEntry(ALIAS);
            return true;
        }catch(Exception ignored){return removed;}
    }
}
