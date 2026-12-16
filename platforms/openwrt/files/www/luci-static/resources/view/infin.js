
'use strict';
'require view';
'require form';
'require fs';

return view.extend({
    render: function(){
        const map=new form.Map('infin','infin · 路由器代理',
            '使用外部 sing-box 内核。只处理显式使用代理的应用，不修改网关、DNS 或防火墙。请先导入配置，保存并应用选项后再检查和启动。')
        const base=map.section(form.NamedSection,'main','main','监听设置')
        const port=base.option(form.Value,'port','HTTP / SOCKS 端口')
        port.datatype='range(1024,65535)'
        port.rmempty=false
        const lan=base.option(form.Flag,'lan','允许指定的局域网设备',
            '默认只监听 127.0.0.1。开启后只监听 LAN 的私有 IPv4，账户名为 infin，必须设置密码并添加设备。仅限可信网络。')
        lan.rmempty=false
        const pass=base.option(form.Value,'password','局域网密码','12 至 128 字节。建议使用独立的随机 ASCII 密码。')
        pass.password=true
        pass.depends('lan','1')
        pass.datatype='minlength(12)'
        pass.rmempty=false
        const devices=map.section(form.TableSection,'device','设备策略','请固定设备的 IPv4 地址。未列入的设备将被拒绝。')
        devices.addremove=true
        devices.anonymous=true
        const enable=devices.option(form.Flag,'enabled','启用')
        enable.default='1'
        enable.rmempty=false
        const addr=devices.option(form.Value,'address','设备 IPv4')
        addr.datatype='ip4addr("nomask")'
        addr.rmempty=false
        const target=devices.option(form.Value,'target','出站策略或节点标签')
        target.value('@rules','沿用导入的规则')
        target.value('PROXY','代理 · PROXY')
        target.value('DIRECT','直连 · DIRECT')
        target.value('REJECT','拒绝')
        target.default='@rules'
        target.rmempty=false
        const result=E('p',{'role':'status'})
        const file=E('input',{type:'file',accept:'.json,application/json'})
        async function run(action){
            result.textContent='正在处理…'
            try{
                if(action==='upload'){
                    const source=file.files[0]
                    if(!source||!source.size||source.size>2097152)throw new Error('请选择 2 MiB 以内的 JSON。')
                    const text=await source.text()
                    const data=JSON.parse(text)
                    const cfg=data.format==='infin-runtime-v1'?data.config:data
                    if(!cfg||!Array.isArray(cfg.outbounds))throw new Error('请选择 sing-box JSON 或 infin 运行方案。')
                    if(data.probe===true && data.plans?.length &&
                       !window.confirm('此方案启用了定时测试。启动后会通过组内节点访问 www.gstatic.com，产生少量流量。继续导入吗？')){
                        result.textContent='已取消导入，保留原配置。'
                        return
                    }
                    await fs.write('/etc/infin-router/pending.json',text,384)
                }
                const response=await fs.exec('/usr/bin/infin-router',[action])
                if(response.code&&action!=='status')throw new Error(response.stderr||'操作未完成，请核对配置。')
                result.textContent=response.stdout||'操作已提交，请刷新状态。'
                if(action==='upload')file.value=''
            }catch(e){result.textContent=e.message||'操作失败'}
        }
        function btn(title,command){
            const b=E('button',{class:'btn cbi-button cbi-button-action',type:'button'},title)
            b.addEventListener('click',async()=>{b.disabled=true;try{await run(command)}finally{b.disabled=false}})
            return b
        }
        return map.render().then(node=>E('div',{},[node,
            E('div',{class:'cbi-section'},[
                E('h3',{},'导入与运行'),
                E('p',{},'支持 sing-box JSON 或 infin 运行方案。Smart、故障转移和轮询需要同版本的 infin-router-core。在工作台设置 Smart 权重和定时测试后，导出运行方案并在这里导入。'),
                E('p',{},'导入会替换保存的配置。原入站和日志设置将被替换，远程规则集不可用。凭据存放在路由器上，请仅从可信的 HTTPS 管理页操作。'),
                E('div',{},[file,btn('校验并导入','upload')]),
                E('p',{},[btn('检查配置','check'),btn('启动或重启','restart'),btn('停止','stop'),btn('刷新状态','status')]),result
            ])
        ]))
    }
})

