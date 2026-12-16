
// Optional raster export for the application. Run node build.cjs first.
const { chromium } = require('playwright-core')
const fs=require('node:fs')
const path=require('node:path')
const assert=require('node:assert/strict')
const {atSize,mark,styles,defaultDesign}=require('./identity.cjs')
const design=process.argv[2]||defaultDesign
assert.ok(styles.includes(design))
const dir=path.join(__dirname,'../assets',design===defaultDesign?'':design,'icons')
const save=(name,data)=>fs.writeFileSync(path.join(dir,name),data)
const frames=new Map(), darkFrames=new Map()
fs.mkdirSync(dir,{recursive:true})
function ico(sizes,frames){
 const head=Buffer.alloc(6+16*sizes.length)
 head.writeUInt16LE(1,2);head.writeUInt16LE(sizes.length,4)
 let offset=head.length
 for(const [j,n] of sizes.entries()){
  const p=6+16*j
  head[p]=head[p+1]=n===256?0:n
  head.writeUInt16LE(1,p+4);head.writeUInt16LE(32,p+6)
  head.writeUInt32LE(frames.get(n).length,p+8);head.writeUInt32LE(offset,p+12)
  offset+=frames.get(n).length
 }
 return Buffer.concat([head,...sizes.map(n=>frames.get(n))])
}
function chunk(code,...data){
 const header=Buffer.alloc(8)
 header.write(code);header.writeUInt32BE(8+data.reduce((n,d)=>n+d.length,0),4)
 return Buffer.concat([header,...data])
}
async function exportIcons(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
  const page=await browser.newPage({offline:true,deviceScaleFactor:1})
  async function render(svg,w,h){
   await page.setViewportSize({width:w,height:h})
   await page.setContent('<style>html,body{margin:0}svg{display:block;width:100%;height:100%}</style>'+svg)
   const png=await page.screenshot({omitBackground:true,animations:'disabled'})
   assert.equal(png.readUInt32BE(16),w);assert.equal(png.readUInt32BE(20),h)
   return png
  }
  for (const size of [16,20,24,32,40,48,64,96,128,180,192,256,512,1024]){
   const data=await render(atSize(size,false,design),size,size)
   frames.set(size,data)
   save(`infin-${size}.png`,data)
   darkFrames.set(size,await render(atSize(size,true,design),size,size))
   save(`infin-dark-${size}.png`,darkFrames.get(size))
  }
  save('infin-mark.png',await render(mark("mark",false,design),1200,720))
  const mac={icp4:16,icp5:32,icp6:64,ic07:128,ic08:256,ic09:512,ic10:1024,ic11:32,ic12:64,ic13:256,ic14:512}
  for(const [name,sizes] of [['infin',frames],['infin-dark',darkFrames]]){
   save(name+'.ico',ico([16,20,24,32,40,48,64,96,128,256],sizes))
   save(name+'.icns',chunk('icns',...Object.entries(mac).map(([id,n])=>chunk(id,sizes.get(n)))))
  }
  console.log(design,'PNG, ICO, ICNS generated')
 }finally{await browser.close()}
}
exportIcons().catch(e=>{console.error(e);process.exitCode=1})

