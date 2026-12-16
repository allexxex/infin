if(InfinConsole.active){InfinConsole.init()}else{
opts[4]=opts[5]=true
if(new URLSearchParams(location.search).get('theme')==='dark')document.body.classList.add('dark')
function resolveDevice(){
 if(activeFamily!=='auto')return activeFamily
 const touch=matchMedia('(pointer:coarse)').matches
 if(innerWidth<=700||(touch&&innerWidth<=940&&innerHeight<=480))return 'phone'
 return innerWidth<=1150||(touch&&innerWidth<=1366)?'tablet':'desktop'
}
function scalePreview(){
 const minWidth=({desktop:1100,tablet:768})[device()]
 $('#app').style.zoom=minWidth&&innerWidth<minWidth?innerWidth/minWidth:''
}
function mountDevice(){
 const hash=location.hash.slice(1)
 activeFamily=family(hash)?hash:document.body.dataset.start||'auto'
 document.body.dataset.device=resolveDevice()
 document.title='infin · '+family(device())[1]+'预览'
 $('#overlay').replaceChildren()
 $('#toast').classList.remove('show')
 scalePreview();cur=0;render();window.scrollTo(0,0)
}
window.addEventListener('hashchange',mountDevice)
window.addEventListener('resize',()=>{
 if(resolveDevice()!==device())mountDevice()
 else {scalePreview();requestAnimationFrame(plot)}
})
setInterval(()=>{if(on)elapsed++;tick();const clock=$('.tv-system strong');if(clock)clock.textContent=new Date().toTimeString().slice(0,5)},1000)
mountDevice()

}
