
// Each symbol is made from closed outlines. Gradients use a per-instance prefix
// so the logo, device dialog and gateway illustration can coexist in one DOM.
const xmlns='xmlns="http://www.w3.org/2000/svg"'
const defaultDesign='loop'
const styles=['flow','fold','loop']
const figures={
 flow:[
  ['4 53 116 19','1357f9 008ffe/.22 082aa9/.45 08269e/.56 2368ff/.78 21cfff','3897ff 0ed9fb/.2 2357cd/.46 1f51ca/.57 508eff/.81 32f0fa','M3 61C5 16 30-3 62 25L69 37C91 54 98 48 111 11L117 11C115 56 90 75 58 47L51 35C29 18 22 24 9 61L3 61Z'],
  ['20 70 95 0','2441f6 087bfe/.47 04d5ec/.92 16e3eb','3867ff 18bfff/.5 5ffff4','M3 61C19 54 31 54 62 25C83 5 103 5 117 11C101 18 89 18 58 47C37 67 17 67 3 61Z']
 ],
 fold:[
  ['18 20 104 53','465bfc 5348fb/.2 252092/.49 3923a9/.65 6e4bff','9491ff 6b69ff/.26 3935b7/.49 5d3afa/.7 956cff','M14 14Q19 7 31 7H34C42 7 46 10 53 17L81 44C86 49 89 51 94 51L110 48Q104 65 88 65H85Q76 65 67 56L39 29Q32 21 26 21L11 23Z'],
  ['12 56 30 6','2826c8 5462ff/.62 88adff','544bec 7f9fff/.6 9ddfff','M8 57Q2 50 5 37L9 23Q13 7 30 7H34L21 38Q18 46 25 51Z'],
  ['113 16 89 65','2899f5 454efa/.44 3828bc','44cfff 5d88ff/.44 6544ed','M112 15Q118 22 115 35L111 49Q107 65 90 65H86L99 34Q102 26 95 21Z'],
  ['10 55 109 15','833ffc 425eff/.46 06bbea/.95','b673ff 678dff/.42 37dcff/.86 72f8ff','M7 55Q10 50 23 50Q31 50 39 43L71 15Q80 7 90 7H96Q109 7 114 18L96 22Q88 22 81 29L49 57Q40 65 30 65H24Q12 65 7 55Z']
 ]
}
// The two continuous contours reuse the back and face gradients from Fold.
figures.loop=[
 [...figures.fold[0].slice(0,3),'M4 42C4 23 17 7 35 7C59 7 70 50 93 50C105 50 111 37 109 27L116 30C116 49 103 65 85 65C61 65 50 22 27 22C15 22 9 35 11 45Z'],
 [...figures.fold[3].slice(0,3),'M4 42C4 56 13 65 27 65C54 65 76 21 96 21C107 21 111 27 109 42C113 39 116 35 116 30C116 16 107 7 93 7C66 7 44 51 24 51C13 51 9 45 11 30C7 33 4 37 4 42Z']
]
function gradient(id,line,colors){
 const [x1,y1,x2,y2]=line.split(' ')
 const stops=colors.split(' ').map((stop,i,all)=>{
  const [c,offset=i/(all.length-1)]=stop.split('/')
  return `<stop offset="${offset}" stop-color="#${c}"/>`
 })
 return `<linearGradient id="${id}" gradientUnits="userSpaceOnUse" x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}">${stops.join('')}</linearGradient>`
}
function symbol(style,id,night){
 const parts=figures[style]
 const defs=parts.map(([line,day,dark],j)=>gradient(id+j,line,night?dark:day)).join('')
 return (id?`<defs>${defs}</defs>`:'')+parts.map(([,,,d],j)=>`<path d="${d}" fill="${id?'url(#'+id+j+')':'currentColor'}"/>`).join('')
}
function mark(id='inf',night=false,style=defaultDesign){
 return `<svg ${xmlns} viewBox="0 0 120 72" aria-hidden="true" class="infin-mark">${symbol(style,id,night)}</svg>`
}
function tile(size,night=false,style=defaultDesign){
 const plate=night?'192842 0c172e 070c19':'ffffff ffffff/.55 eff3fc'
 const edge=night?'445a7c 192544':'ffffff cbd4e6'
 const scale=style==='loop' ? .8 : size<=24 ? .87 : .815
 const move=`translate(${+(60-60*scale).toFixed(3)} ${+(60-36*scale).toFixed(3)}) scale(${scale})`
 return `<svg ${xmlns} viewBox="0 0 120 120"><defs>${gradient('base','14 0 94 120',plate)}${gradient('rim','0 0 40 120',edge)}</defs><rect x=".4" y=".4" width="119.2" height="119.2" rx="28" fill="url(#base)" stroke="url(#rim)" stroke-width=".8"/><g transform="${move}">${symbol(style,'face',night)}</g></svg>`
}
module.exports={mark,styles,defaultDesign,atSize:tile}

