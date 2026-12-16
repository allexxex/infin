(()=>{
 const tv=new URLSearchParams(location.search).has('tv')
 if(tv)document.documentElement.classList.add('tv-control')
 const menu=()=>document.querySelector('.w-root.open')
 const modal=()=>document.querySelector('dialog[open]')
 const focusable='button:not([disabled]),input:not([disabled]):not([type=hidden]),textarea:not([disabled]),select:not([disabled]),[tabindex="0"]'
 const controls=()=>Array.from((modal()||menu()?.querySelector('.w-side')||document).querySelectorAll(focusable)).filter(e=>e.getClientRects().length&&getComputedStyle(e).visibility==='visible'&&!e.classList.contains('w-mask'))
 const focus=e=>{if(e){e.focus({preventScroll:true});e.scrollIntoView({block:'nearest',inline:'nearest'})}}
 let restore=''
 let remote=tv
 document.addEventListener('focusin',e=>{if(e.target.dataset.act)restore=e.target.dataset.act})
 const restoreFocus=()=>{
   if(!remote||document.activeElement!==document.body)return
   const items=controls()
   focus(items.find(e=>e.dataset.act===restore&&!e.classList.contains('w-brand'))||items.find(e=>e.classList.contains('current'))||items[0])
 }
 const obs=new MutationObserver(()=>requestAnimationFrame(restoreFocus))
 obs.observe(document.body,{subtree:true,childList:true})
 function back(){
   if(modal()){ modal().close();return true }
   if(menu()){ document.querySelector('.w-side + .w-mask')?.click();return true }
   const current=document.querySelector('.w-nav.current')
   if(current?.dataset.act!=='goto:0'){document.querySelector('[data-act="goto:0"]')?.click();return true}
   return false
 }
 window.infinBack=back
 window.addEventListener('keydown',e=>{
   if(!['ArrowUp','ArrowDown','ArrowLeft','ArrowRight'].includes(e.key)||e.ctrlKey||e.metaKey||e.altKey)return
   const el=document.activeElement
   if(el?.matches('textarea, input:not([type=checkbox]):not([type=file])')&&['ArrowLeft','ArrowRight'].includes(e.key))return
   if(el?.matches('select')&&!tv)return
   remote=true
   e.preventDefault()
   e.stopPropagation()
   if(!el||el===document.body){restoreFocus();return}
   const vertical=['ArrowDown','ArrowUp'].includes(e.key)
   const sign=['ArrowDown','ArrowRight'].includes(e.key)?1:-1
   const r=el.getBoundingClientRect()
   let best=null,score=Infinity
   const inSide=el.closest('.w-side')
   for(const x of controls()){
     if(el===x || (inSide&&vertical&&!x.closest('.w-side')))continue
     const a=x.getBoundingClientRect()
     const dx=(a.left+a.right-r.left-r.right)/2,dy=(a.top+a.bottom-r.top-r.bottom)/2
     const along=(vertical?dy:dx)*sign
     if(along<3)continue
     const gap=Math.max(0,vertical?Math.max(r.left-a.right,a.left-r.right):Math.max(r.top-a.bottom,a.top-r.bottom))
     const value=along+Math.abs(vertical?dx:dy)*0.25+gap*4
     if(value<score){score=value;best=x}
   }
   if(best)focus(best)
   else if(vertical) (modal()||inSide||document.scrollingElement)?.scrollBy(0,sign*innerHeight*0.55)
 },true)
 restoreFocus()
})()
