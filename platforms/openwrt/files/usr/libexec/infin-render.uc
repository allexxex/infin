'use strict';
import { readfile } from 'fs';
import { cursor } from 'uci';

let db = cursor();
let cfg;
try { cfg = json(readfile(ARGV[0])); }
catch (e) { warn('Invalid JSON file\n'); exit(1); }
let lan = db.get('infin','main','lan') == '1';
let port = int(db.get('infin','main','port') || '2080');
let pass = db.get('infin','main','password');
function need(ok,msg) {
    if (!ok) { warn(msg + '\n'); exit(1); }
}
function private_ip(addr) {
    if (type(addr) != 'string') return false;
    let v = split(addr,'.');
    if (length(v) != 4) return false;
    for (let s in v)
        if (!match(s,/^(0|[1-9][0-9]{0,2})$/) || int(s)>255) return false;
    return v[0]=='10' || (v[0]=='172' && int(v[1])>=16 && int(v[1])<=31) || (v[0]=='192' && v[1]=='168');
}
function verify(v) {
    if (type(v)=='object') {
        for (let k, child in v) {
            need(!match(k,/(^|_)(path|file)$/) || k=='path' || k=='process_path','External files are disabled');
            need(k!='plugin' && k!='plugin_opts' && k!='set_system_proxy' && k!='external_controller','Unsupported local setting');
            verify(child);
        }
    } else if (type(v)=='array') {
        for (let child in v) verify(child);
    }
}
let plans=[];
let probe=false;
if (type(cfg)=='object' && exists(cfg,'format')) {
    need(cfg.format=='infin-runtime-v1','Unknown runtime profile format');
    for (let k in keys(cfg))
        need(index(['format','config','plans','probe'],k)>=0,'Unsupported runtime field');
    need(!exists(cfg,'probe') || cfg.probe===true || cfg.probe===false,'Invalid probe setting');
    probe=cfg.probe===true;
    need(type(cfg.plans)=='array' && length(cfg.plans)<=48,'Invalid group plan list');
    plans=cfg.plans;
    cfg=cfg.config;
}
need(type(cfg)=='object' && type(cfg.outbounds)=='array' && length(cfg.outbounds),'Missing outbounds');
for (let k in keys(cfg))
    need(index(['inbounds','outbounds','dns','route','log'],k)>=0,'Only exported sing-box profiles supported');
need(port>=1024 && port<=65535,'Port must be 1024..65535');
let inbound={type:'mixed',tag:'infin-in',listen:'127.0.0.1',listen_port:port};
let targets={};
for (let ob in cfg.outbounds) {
    need(index(['direct','shadowsocks','socks','http','snell','anytls','ssh','vless','vmess','trojan','tuic','hysteria2','selector','urltest'],ob.type)>=0,'Unsupported outbound');
    need(type(ob.tag)=='string' && length(ob.tag) && !targets[ob.tag],'Missing or duplicate tag');
    if (ob.type=='ssh') need(ob.host_key && length(ob.host_key),'SSH requires a host key');
    if(ob.type=='snell') need(ob.mode!='unsafe-raw','Unencrypted Snell disabled');
    targets[ob.tag]=ob;
}
let seen={};
for (let p in plans) {
    need(type(p)=='object' && type(p.tag)=='string' && !seen[p.tag],'Missing or duplicate group');
    for (let k in keys(p))
        need(index(['type','tag','outbounds','interval','tolerance','priority','evaluateBeforeUse','onDemand','timeoutMS','strategy','scheduled','noAlert'],k)>=0,'Unsupported group field');
    need(index(['smart','fallback','load-balance','urltest'],p.type)>=0,'Invalid dynamic policy');
    for(let flag in ['onDemand','scheduled','noAlert'])
        need(!exists(p,flag)||p[flag]===true||p[flag]===false,'Invalid policy switch');
    if(exists(p,'strategy')) need(p.type=='load-balance' && index(['persistent','random','round-robin'],p.strategy)>=0,'Invalid load balancing mode');
    if(exists(p,'timeoutMS')) need(type(p.timeoutMS)=='int' && p.timeoutMS>0 && p.timeoutMS<=600000 && p.onDemand===true,'Invalid policy timeout');
    if (exists(p,'evaluateBeforeUse'))
        need(((p.type=='smart'||p.onDemand===true) && p.evaluateBeforeUse===true) || p.evaluateBeforeUse===false,'Invalid Smart evaluation mode');
    if (exists(p,'priority'))
        need(type(p.priority)=='string' && length(p.priority)<=4096 && (p.type=='smart'||!length(p.priority)),'Invalid Smart priority expression');
    need(type(p.interval)=='int' && p.interval>=30 && p.interval<=86400,'Invalid interval');
    need(type(p.tolerance)=='int' && p.tolerance>=0 && p.tolerance<=10000,'Invalid tolerance');
    let ob=targets[p.tag];
    need(ob && ob.type=='selector' && type(ob.outbounds)=='array','Dynamic group must reference a selector');
    need(type(p.outbounds)=='array' && length(p.outbounds)>0 && length(p.outbounds)<=1024 && length(p.outbounds)==length(ob.outbounds),'Member list incomplete');
    let selected={};
    for (let name in p.outbounds) {
        need(type(name)=='string' && index(ob.outbounds,name)>=0 && !selected[name],'Invalid or duplicate group member');
        let node=targets[name];
        need(node && !node.detour && index(['shadowsocks','socks','http','snell','anytls','ssh','vless','vmess','trojan','tuic','hysteria2'],node.type)>=0,'Unsupported dynamic member');
        selected[name]=true;
    }
    for (let name in ob.outbounds) need(selected[name],'Selector members do not match the group');
    seen[p.tag]=true;
}
let route=cfg.route || {};
need(type(route)=='object' && (!route.rules || type(route.rules)=='array'),'Invalid route');
need(!route.rule_set && !route.default_http_client,'Remote/local rule sets require desktop console');
let devices=[], rules=[];
if (lan) {
    need(private_ip(ARGV[1]),'LAN must have a private IPv4 address');
    need(type(pass)=='string' && length(pass)>=12 && length(pass)<=128,'Set a LAN password of 12 to 128 bytes');
    inbound.listen=ARGV[1];
    inbound.users=[{ username:'infin',password:pass }];
    db.foreach('infin','device',function(device) {
        if (device.enabled=='0') return;
        let address=device.address, target=device.target;
        need(private_ip(address) && index(devices,address+'/32')<0,'Specify a unique private IPv4 for each device');
        let source=[address+'/32'];
        push(devices,source[0]);
        if (target=='@rules') return;
        if (target=='REJECT') push(rules,{source_ip_cidr:source,action:'reject'});
        else {
            need(targets[target],'Device target not found in profile');
            push(rules,{source_ip_cidr:source,action:'route',outbound:target});
        }
    });
    need(length(devices),'No devices listed');
    unshift(rules,{source_ip_cidr:devices,invert:true,action:'reject'});
}
for (let rule in (route.rules || [])) push(rules,rule);
route.rules=rules;
cfg.inbounds=[inbound];
cfg.route=route;
cfg.log={level:'warn'};
if (length(plans)) {
    cfg.infin_plans=plans;
    cfg.infin_probe=probe;
}
verify(cfg);
print(length(plans) ? 'dynamic\n' : 'native\n');
printf('%J\n',cfg);

