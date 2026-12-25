// SPDX-License-Identifier: GPL-3.0-or-later
package app.infin.workspace;

import java.util.HashMap;
import java.util.Map;
import java.util.Objects;

// An excluded VPN app may still receive its own tun interface in its default
// callback. Never use the tunnel's routes, or silently pick the first one of
// two plausible physical links. All calls are serialized by MainActivity.pipe.
final class PhysicalLinks<K,V> {
    private static final class State<V> {
        String type;
        V link;
    }
    private final Map<K,State<V>> networks=new HashMap<>();

    void available(K id){networks.put(id,new State<V>());}
    void lost(K id){networks.remove(id);}
    void transport(K id,String type){
        State<V> s=networks.get(id);
        if(s!=null&&!Objects.equals(s.type,type)){
            if(s.type!=null)s.link=null;
            s.type=type;
        }
    }
    void properties(K id,V link){
        State<V> s=networks.get(id);
        if(s!=null&&!Objects.equals(s.link,link))s.link=link;
    }

    // A blocked, lost or ambiguous snapshot must not inherit an old network
    // simply because that network had a more complete list of addresses.
    V unique(String type){
        K id=uniqueId(type);
        return id==null?null:networks.get(id).link;
    }
    K uniqueId(String type){
        if(!"ethernet".equals(type)&&!"wifi".equals(type)&&!"cellular".equals(type))return null;
        K matched=null;
        for(Map.Entry<K,State<V>> entry:networks.entrySet()){
            State<V> s=entry.getValue();
            if(s.type==null)return null;
            if(!type.equals(s.type))continue;
            if(matched!=null||s.link==null)return null;
            matched=entry.getKey();
        }
        return matched;
    }
    static boolean owned(boolean active,boolean vpn,int owner,int uid,boolean exactAddresses){
        return active&&vpn&&(owner==uid||(owner<0&&exactAddresses));
    }
}
