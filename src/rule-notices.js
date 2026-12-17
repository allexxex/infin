// Local, authenticated events. Never add the profile's text to the app log,
// the OS notification centre or durable browser storage.
let ruleNoticeKey='',ruleNoticeSeen=0,ruleNoticeVersion=0,ruleNoticePending=false
const noticeKey=()=>!(vaultBlob&&!lockKey)&&stat.running&&stat.ruleNotices?stat.pid+'/'+stat.generation:''
function showRuleNotices(){
 const form=openDialog('命中提醒',
   '<p class="w-note">文字来自规则配置，仅供参考。此处显示当前内核最近 32 条提醒。规则热更新、重启或清空后列表会重置。</p>'+
   '<div class="w-actions"><button type="button" class="work-btn" data-notice-refresh>刷新</button>'+
   '<button type="button" class="work-btn" data-notice-clear>清空提醒</button></div><div id="w-notice-list" aria-live="polite"></div>')
 form.querySelector('[data-notice-refresh]').onclick=()=>readRuleNotices(true)
 form.querySelector('[data-notice-clear]').onclick=()=>readRuleNotices(true,true)
 readRuleNotices(true)
}
async function readRuleNotices(manual=false,clear=false){
 const key=noticeKey()
 const list=$('#w-notice-list')
 const write=text=>{if(list?.isConnected&&list.rendered!==text)list.innerHTML=list.rendered=text}
 if(key!==ruleNoticeKey){ruleNoticeKey=key;ruleNoticeSeen=0;ruleNoticePending=false;ruleNoticeVersion++}
 if(!key){
  write(note(vaultBlob&&!lockKey?'请先解锁本机配置。':!stat.running?'启动增强内核后，在规则编辑器里填写「命中提醒」即可。':'当前配置未启用提醒。可在路由规则编辑器中设置。'))
  return
 }
 if(!manual&&(ruleNoticePending||document.visibilityState==='hidden'))return
 const version=++ruleNoticeVersion
 ruleNoticePending=true
 try{
  const page=await api('rule-notices',undefined,clear?'DELETE':'GET')
  if(version!==ruleNoticeVersion||key!==noticeKey()||key!==page.pid+'/'+page.generation)return
  const rows=page.rows||[],first=rows[0]
  const fresh=rows.filter(row=>row.id>ruleNoticeSeen)
  if(fresh.length){
   ruleNoticeSeen=first.id
   if(!manual&&!list&&!document.querySelector('dialog[open]')&&Date.now()-first.at<12000&&Date.now()>=first.at){
    notifyUI('规则提醒 · '+first.text+(fresh.length>1?' （共 '+fresh.length+' 条）':''))
   }
  }
  write(rows.map(r=>'<div class="w-notice-row"><div><strong>'+esc(r.text)+'</strong><small>'+
   esc(r.rule?'规则 '+r.rule:'默认出口')+(r.dns?' · DNS':'')+'</small></div><time>'+esc(new Date(r.at).toLocaleTimeString('zh-CN'))+'</time></div>').join('')||note('暂无命中提醒。'))
 }catch(e){
  if(version===ruleNoticeVersion&&key===noticeKey()&&list?.isConnected)write(note(esc(problem(e))))
 }finally{if(version===ruleNoticeVersion)ruleNoticePending=false}
}
