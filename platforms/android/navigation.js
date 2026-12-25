(()=>{
 const tv=new URLSearchParams(location.search).has('tv')
 const root=document.documentElement
 if(tv)root.classList.add('tv-control')
 const menu=()=>document.querySelector('.w-root.open .w-side')
 const nav=()=>document.querySelector('.w-nav.current')
 const modal=()=>{
   const dialogs=document.querySelectorAll('dialog[open]')
   return dialogs[dialogs.length-1]
 }
 const selector='button,input:not([type=hidden]),textarea,select,summary,[tabindex="0"]'
 const visible=e=>e&&!e.matches(':disabled,.w-mask,.w-brand')&&e.getClientRects().length&&getComputedStyle(e).visibility==='visible'
 const controls=scope=>Array.from(scope.querySelectorAll(selector)).filter(visible)
 const focus=e=>{
   if(!e)return
   e.focus({preventScroll:true})
   e.scrollIntoView({block:'nearest',inline:'nearest'})
 }
 const dialogFocus=new WeakMap()
 let remote=tv,frame=0,last={}
 const enable=value=>{remote=value;root.classList.toggle('dpad-control',value)}
 enable(tv)
 document.addEventListener('pointerdown',()=>enable(false),true)
 document.addEventListener('focusin',({target:e})=>{
   const d=e.closest('dialog')
   if(d){if(e!==d)dialogFocus.set(d,e);return}
   last={tab:nav()?.dataset.act,side:!!e.closest('.w-side'),act:e.dataset.act,id:e.id}
 })
 // Restore a logical action after a render, never a row on a different page.
 function restoreFocus(){
   if(!remote)return
   const d=modal(),side=menu(),active=document.activeElement
   if(d){
     if(!d.contains(active)||active===d){
       const previous=dialogFocus.get(d)
       focus(visible(previous)?previous:controls(d)[0])
     }
     return
   }
   if(side){
     if(!side.contains(active))focus(nav())
     return
   }
   if(active!==document.body&&visible(active)&&!active.closest('dialog:not([open])'))return
   const current=nav()
   if(!last.side&&last.tab===current?.dataset.act&&(last.act||last.id)){
     const main=document.querySelector('.w-main')
     if(main){
       const button=last.act==='nodes-next'||last.act==='nodes-prev'
         ?main.querySelector('.node-pick')
         :controls(main).find(e=>last.id?last.id===e.id:last.act===e.dataset.act)
       if(visible(button)){focus(button);return}
     }
   }
   focus(visible(current)?current:document.querySelector('.w-menu'))
 }
 const observer=new MutationObserver(()=>{
   if(remote&&!frame)frame=requestAnimationFrame(()=>{frame=0;restoreFocus()})
 })
 observer.observe(document.body,{subtree:true,childList:true,attributes:true,attributeFilter:['disabled','open']})
 const app=document.querySelector('#app')
 if(app)observer.observe(app,{attributes:true,attributeFilter:['class']})
 // Android keeps this WebView alive across orientation and window changes.
 window.addEventListener('resize',()=>{
   if(menu()&&!visible(document.querySelector('.w-menu')))document.querySelector('.w-mask')?.click()
   if(!remote)return
   restoreFocus()
   const active=document.activeElement
   if(active!==document.body&&visible(active))active.scrollIntoView({block:'nearest',inline:'nearest'})
 })
 window.infinBack=()=>{
   const d=modal()
   if(d){
     if(d.dispatchEvent(new Event('cancel',{cancelable:true}))){
       d.close()
       // The original button may have been re-rendered while the sheet
       // was open. Restore it before the next DPAD event can arrive.
       restoreFocus()
     }
     return true
   }
   if(menu()){document.querySelector('.w-mask')?.click();return true}
   if(nav()?.dataset.act!=='goto:0'){document.querySelector('.w-nav[data-act="goto:0"]')?.click();return true}
   return false
 }
 // Compare the edges on each axis. A short button beside a tall select
 // is on the same row even though their centers are a few pixels apart.
 function next(el,items,vertical,forward,fromSide){
   const r=el.getBoundingClientRect()
   let best=null,score=Infinity
   for(const x of items){
     if(el===x)continue
     const a=x.getBoundingClientRect()
     if(fromSide&&(a.bottom<=0||a.top>=innerHeight))continue
     const along=vertical?(forward?a.top-r.bottom:r.top-a.bottom):(forward?a.left-r.right:r.left-a.right)
     const gap=vertical?Math.max(0,r.left-a.right,a.left-r.right):Math.max(0,r.top-a.bottom,a.top-r.bottom)
     if(along< -1||(!vertical&&!fromSide&&gap>0))continue
     const offset=Math.abs(vertical?a.left+a.right-r.left-r.right:a.top+a.bottom-r.top-r.bottom)/2
     const value=along+(fromSide?gap*3+offset*.25:Math.min(160,gap*.8+offset*.12))
     if(value<score){score=value;best=x}
   }
   return best
 }
 function dialogNext(d,el,forward){
   const items=controls(d.querySelector('.w-body')||d)
   const head=el.closest('.w-title'),foot=el.closest('footer')
   const edge=head&&!forward||foot&&forward
   const target=edge?null:head?items[0]:foot?items[items.length-1]:next(el,items,true,forward,false)
   if(target){focus(target);return}
   const remaining=forward?d.scrollHeight-d.clientHeight-d.scrollTop:d.scrollTop
   if(remaining>1){d.scrollBy(0,(forward?1:-1)*d.clientHeight*.55);return}
   if(!edge)focus(d.querySelector(forward?'footer button:enabled':'.w-title button:enabled'))
 }
 window.addEventListener('keydown',e=>{
   if(e.ctrlKey||e.metaKey||e.altKey||e.shiftKey||e.isComposing)return
   let el=document.activeElement
   if(remote&&e.key==='Enter'&&el?.matches('input[type=checkbox]')){
     e.preventDefault();if(!e.repeat)el.click();return
   }
   if(!['ArrowUp','ArrowDown','ArrowLeft','ArrowRight'].includes(e.key))return
   const vertical=e.key==='ArrowDown'||e.key==='ArrowUp'
   const forward=e.key==='ArrowDown'||e.key==='ArrowRight'
   if(el?.matches('select,input,textarea')&&!remote&&!tv)return
   if(el?.matches('textarea,input:not([type=checkbox]):not([type=file])')){
     const {selectionStart:s,selectionEnd:t,value:v}=el
     if(!vertical&&(s!==t||(forward?t<v.length:s>0)))return
     if(vertical&&el.matches('textarea')&&(forward?v.slice(t).includes('\n'):v.slice(0,s).includes('\n')))return
   }
   // After a touch, the first arrow simply acquires a visible focus.
   const continuing=remote
   enable(true)
   e.preventDefault()
   e.stopPropagation()
   if(el===document.body||!visible(el)){
     // Replacing a tab removes the old focused control. On a slow frame
     // the next direction can precede our observer's animation callback.
     // Restore the current rail entry and finish that same movement once.
     // Never send it into a newly opened dialog or edit field.
     const fromRail=continuing&&last.side&&!modal()&&!menu()
     restoreFocus()
     el=document.activeElement
     if(!fromRail||!visible(el)||!el.closest('.w-side'))return
   }
   const d=modal(),side=el.closest('.w-side')
   if(d&&vertical){dialogNext(d,el,forward);return}
   if(side&&!vertical&&(!forward||menu()))return
   const scope=d?(el.closest('.w-title,.w-body,footer')||d):(side&&vertical?side:document.querySelector('.w-main'))
   if(!scope)return
   // Keep the same node action when moving down a list. A narrow layout
   // wraps those actions below the node label, but they still form one row.
   const row=el.closest('.node-row')
   if(row){
     const buttons=controls(row),slot=buttons.indexOf(el)
     const sibling=forward?row.nextElementSibling:row.previousElementSibling
     const neighbor=vertical?(sibling?.matches('.node-row')&&controls(sibling)[slot]):buttons[slot+(forward?1:-1)]
     if(neighbor){focus(neighbor);return}
   }
   // On compact tablets, keep Down focused on the original page action.
   // The extra editor toolbar remains reachable with Up.
   if(!d&&vertical&&forward&&el.matches('.w-menu')){
     const selector={'goto:2':'[data-act="resources"]','goto:3':'[id^="route-choice-"],.w-sm-fold'}[nav()?.dataset.act]
     const first=selector&&scope.querySelector(selector)
     if(visible(first)){focus(first);return}
   }
   const items=controls(scope)
   const target=next(el,row?items.filter(x=>!row.contains(x)):items,vertical,forward,!!side&&!vertical)
   if(target)focus(target)
   else if(vertical)(side||document.scrollingElement)?.scrollBy(0,(forward?1:-1)*innerHeight*.55)
   else if(!forward&&!d)focus(visible(nav())?nav():document.querySelector('.w-menu'))
 },true)
 restoreFocus()
})()
