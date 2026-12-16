
const downSeries=[2,3,3,4,6,5,7,14,13,12,12,13,10,8,6,7,8,7,5,4,4,3,6,7,7,6,8,12,13,10,16,18,16,14,15,12,15,10,9,6,4,4,5,4,4,6,10,8,7,9,11,9,14,18,17,12,11,9,12,13,12.48]
function samples(){
 const count=range?121:61
 return Array.from({length:count},(_,j)=>{
  if(!on)return [0,0]
  if(j===count-1)return [12.48,1.26]
  const v=range?9+Math.sin(j*.32)*4+Math.sin(j*1.76)*2.3+2*Math.cos(j*.17):downSeries[j]+Math.sin(j*11)*.65
  return [v,2+1.2*Math.sin(j*.43)+.47*Math.cos(1.25*j)+v*.045]
 })
}
function trafficPanel(){
 const values=samples().at(-1)
 const span=`<div class="period">${['1 分钟','5 分钟'].map((t,n)=>btn('range='+n+';render()',t,n===range?'on':'')).join('')}</div>`
 return `<section class="traffic">${heading('实时流量',span)}
 <div class="nums">${['下载','上传'].map((name,j)=>`<div class="measure"><small>${i(j?'arrow-up':'arrow-down',14)}${name}</small><div><strong>${values[j].toFixed(2)}</strong> <em>MB/s</em></div></div>`).join('')}
 <div class="totals"><div>累计下载 <b>7.62 GB</b></div><div>累计上传 <b>810 MB</b></div></div></div>
 <div class="plot"><canvas id="chart" aria-label="模拟网络流量，下载为蓝色，上传为绿色"></canvas>${[20,15,10,5,0].map((n,j)=>`<label style="top:${j*25}%">${n}</label>`).join('')}<div id="tracking"></div><output id="sample" hidden></output></div>
 <div class="ticks">${(range?['5 分钟前','4 分钟','3 分钟','2 分钟','1 分钟']:['60 秒前','48 秒','36 秒','24 秒','12 秒']).map(t=>`<span>${t}</span>`).join('')}<span>现在</span></div></section>`
}
function plot(){
 const c=$('#chart'); if(!c)return
 const w=c.clientWidth,h=c.clientHeight
 if(!w||!h)return
 const g=c.getContext('2d'),a=samples(),dark=isNight()
 c.width=w*2;c.height=h*2;g.scale(2,2)
 g.strokeStyle=dark?'#303747':'#e5e9f0';g.lineWidth=1;g.setLineDash([4,3])
 for(let j=0;j<=4;j++){g.beginPath();g.moveTo(0,h*j/4);g.lineTo(w,h*j/4);g.stroke()}
 g.setLineDash([])
 const step=w/(a.length-1)
 if(on)(dark?['#709aff','#32d0b6']:['#3266ed','#0aa98b']).forEach((color,j)=>{
  g.beginPath();g.strokeStyle=color;g.lineWidth=1.8;g.lineCap='round';g.lineJoin='round'
  const y=k=>h*(1-a[k][j]/20)
  g.moveTo(0,y(0))
  for(let k=1;k<a.length;k++){
    g.bezierCurveTo(step*(k-.60),y(k-1),step*(k-.4),y(k),step*k,y(k))
  }
  g.stroke()
  const f=g.createLinearGradient(0,0,0,h)
  f.addColorStop(0,color+'3b');f.addColorStop(1,color+'09')
  g.lineTo(w,h);g.lineTo(0,h);g.fillStyle=f;g.fill()
  g.fillStyle=color;g.beginPath();g.arc(w-2.5,y(a.length-1),2.5,0,2*Math.PI);g.fill()
 })
 const label=$('#sample'),cursor=$('#tracking')
 c.onpointermove=e=>{
  const rect=c.getBoundingClientRect(),pos=Math.min(1,Math.max(0,(e.clientX-rect.left)/rect.width))
  const idx=Math.round(pos*(a.length-1)),ago=Math.round((1-pos)*(range?300:60))
  label.hidden=false;cursor.style.left=(100*pos)+'%';cursor.style.display='block'
  label.style.left=Math.max(0,Math.min(w-136,pos*w+(pos>.55?-143:9)))+'px'
  label.innerHTML=`${ago?ago+' 秒前':'现在'}<br>下载 ${a[idx][0].toFixed(2)} MB/s<br>上传 ${a[idx][1].toFixed(2)} MB/s`
 }
 c.onpointerleave=c.onpointercancel=()=>{label.hidden=true;cursor.style.display='none'}
}

