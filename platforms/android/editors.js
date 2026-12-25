// Preserve the classic small-screen and remote-control flows. The detailed
// editors use the same model and password vault as the rest of Android.
const androidDetails={2:false,3:false}
function androidEditors(index){
 const files=index===3&&studioProfilesOpen()
 const expanded=files||androidDetails[index]
 const tools=files?'':mini('android-details',expanded?'返回列表':index===2?'订阅源文件':'选路与测速',expanded?'chevron-left':'sliders-horizontal')
 const actions=expanded?'':index===2?mini('sub-web','网页导入','globe'):mini('sp-list','策略配置','file-text')+mini('sg-chain','链式代理','link-2')
 const view=!expanded?androidBody():index===2?studioSubsPage():files?studioProfilesPage():studioGroupPage()
 return '<div class="w-stack">'+(tools?'<div class="w-actions">'+tools+actions+'</div>':'')+
  (expanded?'<div class="studio mobile-editor">'+view+'</div>':view)+'</div>'
}
function androidEditorReady(){
 if(tab===3){
  if(studioProfilesOpen())studioProfilesReady()
  else if(androidDetails[3])studioGroupReady()
 }else if(tab===6)studioDNS()
}
function androidEditorAction(code){
 if(code==='android-details'&&[2,3].includes(tab)){
  if(deskDraft())issue('请先完成当前编辑。')
  androidDetails[tab]=!androidDetails[tab]
  render();window.scrollTo(0,0);return true
 }
 if(tab===3&&studioProfilesOpen()&&(code.startsWith('goto:')||code.startsWith('path-group:'))){
  if(studioProfilesDirty())issue('请先保存配置或返回全部配置后放弃修改。')
  studioProfilesLeave()
 }
 return false
}
