'use strict';
// Generate static leases for explicitly enabled devices only. Output is
// declarative UCI, consisting exclusively of validated addresses and numbers.
import { cursor } from 'uci';
let db=cursor();
function require(ok,message) {
    if(!ok) { warn(message+'\n'); exit(1); }
}
function ipv4(addr) {
    let numbers=split(addr,'.');
    require(length(numbers)==4,'Invalid IPv4 address');
    let value=0;
    for(let x in numbers) {
        require(match(x,/^(0|[1-9][0-9]{0,2})$/)&&int(x)<=255,'Invalid IPv4 octet');
        value=value*256+int(x);
    }
    return value;
}
let local=ARGV[0],prefix=int(ARGV[1]);
require(match(local,/^(10\.|172\.(1[6-9]|2[0-9]|3[01])\.|192\.168\.)/)&&prefix>=8&&prefix<=30,'Private IPv4 LAN required');
let own=ipv4(local),size=1<<(32-prefix),low=own-(own%size);
let addresses={},macs={},count=0,enabled=false;
db.foreach('dhcp','dhcp',function(s) {
    if (s.interface=='lan'&&s.ignore!='1'&&s.dhcpv4!='disabled'&&s.dhcpv4!='relay') enabled=true;
});
require(enabled,'The existing DHCP service on lan must already be enabled');
db.foreach('dhcp','host',function(s) {
    if (s.ip) addresses[s.ip]=true;
    if (s.mac) for(let v in (type(s.mac)=='array'?s.mac:split(s.mac,' '))) macs[lc(v)]=true;
});
db.foreach('infin','device',function(dev) {
    if(dev.enabled=='0'||!dev.mac) return;
    let mac=lc(dev.mac),ip=dev.address||'';
    require(match(mac,/^[a-f0-9][02468ace](:[a-f0-9]{2}){5}$/)&&mac!='00:00:00:00:00:00','Use a unicast device MAC address');
    let addr=ipv4(ip);
    require(addr>low&&addr<low+size-1&&addr!=own,'Do not assign the router, broadcast, or another subnet');
    require(!addresses[ip]&&!macs[mac],'Existing or duplicate DHCP address or device');
    let lease=dev.lease||'43200';
    require(match(lease,/^[1-9][0-9]{2,5}$/)&&int(lease)>=600&&int(lease)<=604800,'Lease duration must be 600..604800 seconds');
    addresses[ip]=true; macs[mac]=true; count++;
    require(count<=128,'Too many reservations');
    printf("\nconfig host\n\toption mac '%s'\n\toption ip '%s'\n\toption leasetime '%ss'\n",mac,ip,lease);
});
require(count>0,'Provide the MAC and IPv4 of at least one enabled device and save changes first');
