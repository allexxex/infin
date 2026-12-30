const fs = require('node:fs')
const path = require('node:path')
const consoleOutput=process.argv[2]==='--console-only'?path.resolve(process.argv[3]):''
process.chdir(__dirname)
const read = file => fs.readFileSync(file,'utf8')
const sources = names => names.map(f=>read('src/'+f)).join('\n;\n')
// Older WKWebView and WebKitGTK builds discard light-dark() colors.
// Resolve the two palettes with the same body class as the theme switch.
function styles(name){
 const light=[],dark=[]
 const css=read('src/'+name+'.css').replace(/light-dark\((#[a-f\d]+),(#[a-f\d]+)\)/gi,(_,day,night)=>{
  const id='--'+name+'-tone-'+light.length
  light.push(id+':'+day);dark.push(id+':'+night)
  return 'var('+id+')'
 })
 return light.length?'body.studio{'+light.join(';')+'}body.studio.dark{'+dark.join(';')+'}\n'+css:css
}
const css = ['infin','adaptive','router','tv','terminal','policy','workspace','groups','desktop','services','studio','studio-profiles','studio-subs','studio-groups','server-view'].map(styles).join('\n').replace('FONT_DATA', fs.readFileSync('assets/manrope.woff2').toString('base64'))

const {mark,styles:designs,atSize,defaultDesign}=require('./src/identity.cjs')
const asIcon=svg=>'data:image/svg+xml,'+encodeURIComponent(svg)
const brand='<link rel="icon" type="image/svg+xml" href="'+asIcon(atSize(16))+'"><link rel="apple-touch-icon" href="'+asIcon(atSize(180))+'">'
if(!consoleOutput)for(const design of designs){
 const folder=design===defaultDesign?'assets':'assets/'+design
 fs.mkdirSync(folder,{recursive:true})
 const exports={'infin.svg':mark('inf',false,design),'infin-dark.svg':mark('night',true,design),
  'infin-app.svg':atSize(512,false,design),'infin-app-dark.svg':atSize(512,true,design),
  'infin-mono.svg':mark(null,false,design),'infin-small.svg':atSize(16,false,design)}
 for(const [filename,data] of Object.entries(exports))fs.writeFileSync(folder+'/'+filename,data+'\n')
}
if(!consoleOutput)fs.writeFileSync('index.html',read('src/gallery.html').replace('<!--LOGO-->',()=>mark()).replace('<!--BRAND-->',()=>brand))
const symbols=Object.fromEntries(designs.map(name=>[name,[mark('infinID',false,name),mark('infinID',true,name),asIcon(atSize(16,false,name)),asIcon(atSize(16,true,name))]]))
const libraries=['js-yaml.min','jsQR','qrcode'].map(f=>read('assets/'+f+'.js')).join('\n;\n')
const consoleScript='const InfinConsole=(()=>{\n'+sources(['desktop.js','module-editor.js','profile-import.js','resource-sync.js','gateway.js','services.js','lab-archive.js','lab.js','strategy-config.js','route-trace.js','playback-view.js','rule-notices.js','flow-view.js','studio.js','studio-network.js','studio-profiles.js','studio-subs.js','studio-web.js','studio-groups.js','studio-update.js','server-view.js','server-client.js','workspace.js'])+'\n})()'
const scripts = libraries+'\n;\n'+sources(['infin.js','devices.js','panels.js','graph.js','terminal.js','router.js','tv.js','policy.js','codec.js','proxy-profile.js','groups.js','surge-rules.js','modules.js','playback.js'])
  .replace("/*LOGO*/''",()=>JSON.stringify(symbols))
  .replace("/*HUB*/''",()=>`brandMark('gateway').replace('<svg ','<svg width="120" height="72" ')`)
  .replace("/*DIALOG*/''",()=>"brandMark('picker')")
const licenses = ['Manrope','Lucide','js-yaml','jsQR','qrcode'].map(k=>read(`assets/${k}-LICENSE.txt`)).join('\n')
const html=read('src/index.html').replace('<!--BRAND-->',()=>brand).replace('/*STYLE*/',()=>css)
  .replace('<div id="app">',()=>read('src/studio-landscape.html')+'<div id="app">')
  .replace('/*ICONS*/{}',()=>read('assets/lucide.json'))
  .replace('/*APP*/',()=>scripts+'\n;\n'+consoleScript+'\n;\n'+read('src/boot.js'))
  .replace('<!--LICENSES-->',()=>`<!--\n${licenses}\n-->`)
new Function(html.split('<script>')[1].split('</script>')[0])
if(consoleOutput){
  fs.writeFileSync(consoleOutput,html.replace('<body>','<body data-start="auto">'))
  return
}
fs.mkdirSync('web',{recursive:true})
for(const d of ['auto','desktop','phone','tablet','tv','router','linux']){
  fs.writeFileSync(d==='auto'?'infin.html':`web/${d}.html`,html.replace('<body>',`<body data-start="${d}">`))
}
console.log('infin · configuration workspace and 6 device previews ready')
