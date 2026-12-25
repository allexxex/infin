// SPDX-License-Identifier: GPL-3.0-or-later
package app.infin.workspace;

final class PhysicalLinksTest {
    static int checks;
    static void eq(Object expected,Object actual){
        if(!java.util.Objects.equals(expected,actual))throw new AssertionError(expected+" / "+actual);
        checks++;
    }
    public static void main(String[] args){
        PhysicalLinks<Integer,String> m=new PhysicalLinks<>();
        eq(null,m.unique("ethernet"));
        m.available(17);
        m.transport(17,"ethernet");
        eq(null,m.unique("ethernet"));
        m.properties(17,"eth0/1");
        eq("eth0/1",m.unique("ethernet"));
        eq(17,m.uniqueId("ethernet"));
        eq(null,m.unique("cellular"));
        m.available(18);
        eq(null,m.unique("ethernet"));
        m.transport(18,"cellular");
        m.properties(18,"rmnet0/2");
        eq("eth0/1",m.unique("ethernet"));
        eq("rmnet0/2",m.unique("cellular"));
        m.available(19);
        m.transport(19,"ethernet");
        eq(null,m.unique("ethernet"));
        m.properties(19,"eth1/3");
        eq(null,m.uniqueId("ethernet"));
        eq(null,m.unique("ethernet"));
        m.lost(17);
        eq(19,m.uniqueId("ethernet"));
        eq("eth1/3",m.unique("ethernet"));
        m.properties(17,"stale");
        m.transport(17,"ethernet");
        eq("eth1/3",m.unique("ethernet"));
        m.properties(19,"eth1/4");
        eq("eth1/4",m.unique("ethernet"));
        m.transport(19,"wifi");
        eq(null,m.uniqueId("ethernet"));
        eq(null,m.uniqueId("wifi"));
        eq(null,m.unique("wifi"));
        eq(null,m.unique("ethernet"));
        m.properties(19,"wlan0");
        eq("wlan0",m.unique("wifi"));
        m.lost(19);
        eq(null,m.unique("wifi"));
        m.available(22);
        m.properties(22,"tun0");
        m.transport(22,"other");
        eq(null,m.unique("other"));
        eq(null,m.unique(""));
        eq(null,m.unique(null));
        eq(true,PhysicalLinks.owned(true,true,55,55,false));
        eq(true,PhysicalLinks.owned(true,true,-1,55,true));
        eq(false,PhysicalLinks.owned(true,true,-1,55,false));
        eq(false,PhysicalLinks.owned(true,true,72,55,true));
        eq(false,PhysicalLinks.owned(false,true,55,55,true));
        eq(false,PhysicalLinks.owned(true,false,55,55,true));
        System.out.println("PASS physical network and VPN ownership: "+checks);
    }
}
