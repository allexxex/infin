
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
        const hw=devices.option(form.Value,'mac','静态租约 MAC（可选）')
        hw.datatype='macaddr'
        const lease=devices.option(form.Value,'lease','租期（秒）')
        lease.datatype='range(600,604800)';lease.placeholder='43200'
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
                if(action==='dhcp-apply'||action==='dhcp-restore'){
                    const detail=action==='dhcp-apply'?'仅为已启用且填写 MAC 的设备增加静态租约。会重新加载现有 DHCP 服务，默认网关保持不变。':'按已保存的快照恢复原 DHCP 配置，并重新加载服务。'
                    if(!window.confirm(detail+' 确认继续吗？')){result.textContent='已取消。';return}
                }
                if(action==='upload'){
                    const source=file.files[0]
                    if(!source||!source.size||source.size>2097152)throw new Error('请选择 2 MiB 以内的 JSON。')
                    const text=await source.text()
                    const data=JSON.parse(text)
                    const cfg=data.format==='infin-runtime-v1'?data.config:data
                    if(!cfg||!Array.isArray(cfg.outbounds))throw new Error('请选择 sing-box JSON 或 infin 运行方案。')
                    const plans=data.plans||[],targets=new Set(),budgets=new Set()
                    const allowed=['www.gstatic.com','www.google.com','connectivitycheck.gstatic.com','cp.cloudflare.com'].map(host=>'https://'+host+'/generate_204')
                    for(const plan of plans){
                        if(!Object.hasOwn(plan,'smartProbe'))continue
                        const base=plan.smartProbe
                        for(const settings of [base,...Object.values(base?.nodes||{})]){
                            const url=settings?.url??base?.url??allowed[0]
                            const ms=settings?.timeoutMS??base?.timeoutMS
                            if(!allowed.includes(url))throw new Error('Smart 测速地址不在允许列表中。')
                            if(ms!==undefined&&(!Number.isInteger(ms)||ms<100||ms>10000))throw new Error('Smart 测速时限应为 100 至 10000 毫秒。')
                            targets.add(url)
                            budgets.add(ms)
                        }
                    }
                    const active=(data.probe===true&&plans.length)||plans.some(p=>p.evaluateBeforeUse||p.scheduled||p.onDemand||p.type==='urltest')||cfg.outbounds.some(p=>p.type==='urltest')
                    let detail=active?'启动后首次、按需或定时测试会通过节点发送请求，消耗少量流量。':''
                    if(targets.size){
                        const sorted=[...budgets].filter(ms=>ms!==undefined).sort((a,b)=>a-b)
                        const limit=sorted.length>5?sorted[0]+' 至 '+sorted.at(-1)+' 毫秒':sorted.map(ms=>ms+' 毫秒').join('、')
                        detail+='\nSmart 测速地址\n'+[...targets].join('\n')+'\n超时为 '+[limit,budgets.has(undefined)?'默认自动 5 秒、手动 6 秒':''].filter(Boolean).join('、')+'。节点设置优先，其他组使用原有测速设置。'
                    }else if(active)detail+='Smart 默认访问 www.gstatic.com。'
                    if(detail&&!window.confirm(detail+'\n确认导入并使用这些设置吗？')){
                        result.textContent='已取消导入，保留原配置。'
                        return
                    }
                    await fs.write('/etc/infin-router/pending.json',text,384)
                }
                const response=await fs.exec('/usr/bin/infin-router',[action])
                if(response.code&&action!=='status')throw new Error(response.stderr||'操作未完成，请核对配置。')
                result.textContent=response.stdout||'操作已提交，请刷新状态。'
                if(action==='upload')file.value=''
                if(action==='restart'||action==='stop'){
                    panel.replaceChildren()
                    current=null
                    status.textContent=''
                }
            }catch(e){result.textContent=e.message||'操作失败'}
        }
        function btn(title,command){
            const b=E('button',{class:'btn cbi-button cbi-button-action',type:'button'},title)
            b.addEventListener('click',async()=>{b.disabled=true;try{await run(command)}finally{b.disabled=false}})
            return b
        }
        const smart=E('div',{'class':'cbi-section'})
        const status=E('p',{'role':'status'})
        const panel=E('div')
        const title=E('h3',{},'Smart · 当前会话')
        const reload=E('button',{type:'button',class:'btn cbi-button'},'查看 Smart 选路')
        const control=(label,fn)=>{
            const b=E('button',{type:'button',class:'btn cbi-button'},label)
            b.addEventListener('click',fn)
            return b
        }
        const select=()=>E('select',{'class':'cbi-input-select'})
        const duration=select()
        for(const [s,label] of [[900,'15 分钟'],[3600,'1 小时'],[0,'直到服务停止']])
            duration.add(new Option(label,String(s)))
        let current=null, busy=false
        smart.append(title,E('p',{},'查看后会在管理页显示近期访问的站点和选择原因。请仅在受信任的设备上操作。'),reload,status,panel)
        function draw(state){
            current=state
            panel.replaceChildren()
            const groups=select()
            state.groups.forEach((s,i)=>groups.add(new Option(s,String(i))))
            groups.value=String(state.group)
            groups.addEventListener('change',()=>command('status',Number(groups.value)))
            const summary=E('p')
            const gate={waiting:'待使用',ready:'已通过',checking:'测试中',retry:'未通过，稍后重试',disabled:'关闭'}
            summary.textContent='固定出口 · '+(state.pinned||'自动')+'　首次测速 · '+(gate[state.initialCheck]||'未知')
            panel.append(E('p',{},['策略组 ',groups,'　控制时长 ',duration]),summary,
                E('p',{},'仅影响新连接。固定时只用该节点，避开的节点仅在其余出口失败时尝试。手动测速通过该节点访问已确认的地址，结果用于测速设置相同的组。'),
                control('恢复自动并清除临时设置',()=>command('reset',state.group)),
                control('刷新选路',()=>command('status',state.group,state.members[0].index)))
            for(const member of state.members){
                const row=E('div',{'class':'cbi-value'})
                const label=E('span',{'class':'cbi-value-title'})
                const ms=member.tcp?.ms||0
                label.textContent=member.name+(member.pin?' · 已固定':'')+(member.avoid?' · 已避开':'')+(ms?' · '+ms+' ms':' · 无样本')
                const act=action=>command(action,state.group,member.index)
                row.append(label,E('div',{'class':'cbi-value-field'},[
                    control('测速',()=>{
                        if(window.confirm('通过该节点访问 '+(member.probeURL||'https://www.gstatic.com/generate_204')+'，时限 '+(member.probeTimeoutMS||6000)+' 毫秒。确认测速吗？'))act('test')
                    }),control('临时固定',()=>act('pin')),
                    control(member.avoid?'取消避开':'临时避开',()=>act(member.avoid?'unavoid':'avoid'))
                ]))
                panel.append(row)
            }
            const start=state.members[0].index
            if(start>0)panel.append(control('上一页',()=>command('status',state.group,start-1)))
            if(start+state.members.length<state.total)panel.append(control('下一页',()=>command('status',state.group,start+state.members.length)))
            panel.append(E('h4',{},'最近选路 · 最多 16 条'))
            if(!state.decisions.length)panel.append(E('p',{},'暂无记录，访问网站后请刷新。'))
            for(const d of state.decisions){
                const item=E('p')
                item.textContent=new Date(d.at).toLocaleTimeString()+'　'+d.site+' · '+d.network.toUpperCase()+'　'+
                    (d.from||'自动')+' → '+d.to+'　'+d.reason+(d.ms>0?' · '+d.ms+' ms':'')
                panel.append(item)
            }
        }
        async function command(action,group=0,node=0){
            if(busy)return
            busy=true
            status.textContent='正在读取 Smart…'
            const seconds=(action==='pin'||action==='avoid')?Number(duration.value):0
            const args=['smart',action,String(group),String(node),String(seconds)]
            if(action!=='status')args.push(current.generation)
            try{
                const r=await fs.exec('/usr/bin/infin-router',args)
                if(r.code)throw new Error(r.stderr||'请确认已启动 Smart 策略。')
                const state=JSON.parse(r.stdout)
                draw(state)
                status.textContent=state.notice||'已刷新'
            }catch(e){
                panel.replaceChildren()
                current=null
                status.textContent='请确认已启动同版本的 Smart 策略并刷新。'+(e.message||'')
            }finally{busy=false}
        }
        reload.addEventListener('click',()=>command('status'))
        const updates=E('p',{'role':'status'},'从 GitHub 检查 OpenWrt 版。安装会短时停止服务，保留已保存的配置。')
        const auto=E('input',{type:'checkbox'})
        const stamp='infin.router.lastCheck', disabled='infin.router.disableChecks'
        const install=E('button',{type:'button',class:'btn cbi-button cbi-button-positive'},'一键更新')
        const check=E('button',{type:'button',class:'btn cbi-button cbi-button-action'},'检查更新')
        install.disabled=true
        async function update(apply) {
            if(apply&&(install.disabled||!window.confirm('请先保存并应用配置。更新会短暂中断代理，继续吗？')))return
            check.disabled=install.disabled=true
            updates.textContent=apply?'正在下载、校验并安装…':'正在检查 GitHub…'
            try {
                const r=await fs.exec('/usr/bin/infin-router',[apply?'update-install':'update-check'])
                if(r.code)throw new Error(r.stderr||'检查或安装失败，请检查网络及可用空间。')
                updates.textContent=r.stdout
                install.disabled=apply||!/^可更新到 v[0-9]+\.[0-9]+\.[0-9]+/.test(r.stdout)
                if(window.localStorage)window.localStorage.setItem(stamp,JSON.stringify([Date.now(),r.stdout,!install.disabled]))
            }catch(e){updates.textContent=e.message}
            finally {check.disabled=false}
        }
        install.addEventListener('click',()=>update(true))
        check.addEventListener('click',()=>update(false))
        try{
            if(window.localStorage){
                auto.checked=window.localStorage.getItem(disabled)!=='1'
                auto.addEventListener('change',()=>window.localStorage.setItem(disabled,auto.checked?'0':'1'))
                const [when,text,ready]=JSON.parse(window.localStorage.getItem(stamp)||'[0]')
                const elapsed=Date.now()-when
                if(auto.checked&&(elapsed<0||elapsed>=86400000))void update(false)
                else if(text){updates.textContent=text;install.disabled=!ready}
            }
        }catch(e){auto.disabled=true}
        return map.render().then(node=>E('div',{},[node,
            E('div',{class:'cbi-section'},[
                E('h3',{},'导入与运行'),
                E('p',{},'支持 sing-box JSON 或 infin 运行方案。Smart、故障转移和轮询需要同版本的 infin-router-core。在工作台设置 Smart 权重、首次和定时测试后，导出运行方案并在这里导入。'),
                E('p',{},'导入会替换保存的配置。原入站和日志设置将被替换，远程规则集不可用。凭据存放在路由器上，请仅从可信的 HTTPS 管理页操作。'),
                E('div',{},[file,btn('校验并导入','upload')]),
                E('p',{},[btn('检查配置','check'),btn('启动或重启','restart'),btn('停止','stop'),btn('刷新状态','status')]),result
            ]),E('div',{class:'cbi-section'},[
                E('h3',{},'静态 DHCP 租约'),
                E('p',{},'保存设备策略后先预览。本功能只管理当前 LAN 已启用的 dnsmasq，不新建 DHCP 服务。若要更换租约，先撤销上次应用。'),
                btn('预览租约','dhcp-plan'),btn('应用租约','dhcp-apply'),btn('撤销租约','dhcp-restore')
            ]),smart,E('div',{class:'cbi-section'},[E('h3',{},'应用更新'),updates,check,install,E('label',{},[auto,' 打开管理页时每日检查'])])
        ]))
    }
})

