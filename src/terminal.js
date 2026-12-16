
const cliExamples=[
 {
  name:'查看状态', command:'./infin status --json',
  description:'查看本机 sing-box 的版本、配置文件、进程和服务状态。加上 --json 可让脚本读取结果。',
  label:'常用输出字段', rows:[
   ['core_version','检测到的 sing-box 版本。无法读取时省略该字段。'],
   ['config_readable','配置文件是否可读。检查配置内容请使用 check。'],
   ['core_pids','运行同一个内核程序的进程 ID，可能包含其他配置的实例。'],
   ['state','infin.service 的状态。没有 systemd 时可能显示 unavailable。']
  ]
 },
 {
  name:'检查配置',command:'./infin check --core /usr/bin/sing-box --config ./config.json',
  description:'调用已安装的 sing-box 验证指定的配置文件。执行前请按本机实际位置修改路径。',
  label:'参数',rows:[
   ['--core PATH','指定 sing-box 路径。默认在 PATH 中查找。'],
   ['--config FILE','指定配置文件。默认读取 /etc/sing-box/config.json。'],
   ['--json','将检查结果输出为 JSON，方便脚本判断是否通过。']
  ]
 },
 {
  name:'前台运行',command:'./infin run --core /usr/bin/sing-box --config ./config.json',
  description:'在当前终端启动 sing-box 并显示日志。请先用 check 检查配置，确认端口未被占用。',
  label:'运行说明',rows:[
   ['--core PATH','指定 sing-box 可执行文件，也可设置 INFIN_CORE。'],
   ['--config FILE','指定配置文件，也可设置 INFIN_CONFIG。命令行参数优先。'],
   ['Ctrl + C','停止当前终端中的前台进程。']
  ]
 },
 {
  name:'管理服务',command:'./infin restart --user',
  description:'通过 systemd 控制已有的 infin.service。重启会中断连接，操作前请确认服务范围。',
  label:'服务操作',rows:[
   ['start','按服务单元中的配置启动。'],
   ['stop','停止指定服务。'],
   ['restart','先停止再启动服务。'],
   ['--user','操作当前用户的服务。省略此参数将操作系统级服务。']
  ]
 },
 {
  name:'命令帮助',command:'./infin --help',
  description:'显示当前安装版本支持的命令、参数和使用示例。查看帮助无需安装 sing-box。',
  label:'相关命令',rows:[
   ['help','查看与 --help 相同的帮助内容。'],
   ['version','显示 infin 命令行工具的版本。'],
   ['version --json','以 JSON 输出版本号。']
  ]
 }
]
let sampleCommand=0
async function copyCommand(){
 const target=$('#cli-copy')
 try{
  await navigator.clipboard.writeText(cliExamples[sampleCommand].command)
  notifyUI('已复制命令')
 }catch{
  if(!target || !target.isConnected)return
  const range=document.createRange()
  range.selectNodeContents(target)
  const sel=window.getSelection()
  sel.removeAllRanges();sel.addRange(range)
  notifyUI('已选中命令，请手动复制')
 }
}
function renderTerminalHelp(){
 const {name,command,description,label,rows}=cliExamples[sampleCommand]
 const action=command.split(' ')[1]
 const syntax=command.split(' ').map((word,j)=>j===0?word:`<span class="${word.startsWith('--')?'man-opt':j===1?'man-cmd':'man-path'}">${word}</span>`).join(' ')
 $('#app').innerHTML=`<div class="infin-manual">
  <div class="man-mast"><div class="man-bar">
    <div class="man-brand"><div class="brand">${logo}infin</div><span>命令行参考</span></div>
    <div class="man-tools"><code>v0.1.0</code><button class="device-pill" aria-label="切换设备" onclick="chooseDevice()">${i('square-terminal',16)} Linux 终端 ${i('chevron-down',13)}</button></div>
  </div></div>
  <div class="cli-columns">
   <div class="man-index"><div class="man-caption">命令索引</div>
    <nav aria-label="命令索引">${cliExamples.map(({command,name},j)=>`<button type="button" data-cmd="${j}" ${j===sampleCommand?'aria-current="true"':''}><code>${command.split(' ')[1]}</code><span>${name}</span></button>`).join('')}</nav>
    <div class="man-platform">支持架构<code>x86_64 · ARM64 · ARMv7</code></div>
   </div>
   <div class="man-detail" role="main">
    <h1><code>infin <span>${action}</span></code><span>${name}</span></h1>
    <p>${description}</p>
    <div class="man-shell">
     <div class="man-actions"><span>${i('terminal',17)} Bash</span><button type="button" onclick="copyCommand()">${i('copy',15)} 复制命令</button></div>
     <div class="man-source"><span aria-hidden="true">$</span><code id="cli-copy">${syntax}</code></div>
    </div>
    <h2>${label}</h2>
    <dl>${rows.map(([term,meaning])=>`<div><dt><code>${term}</code></dt><dd>${meaning}</dd></div>`).join('')}</dl>
    <div class="man-note">${i('info',16)}<span>在 Linux 终端中执行命令。工具包位于 packages 目录，检查配置和运行需另装 sing-box。</span></div>
   </div>
  </div>
 </div>`
 const select=(n)=>{
  sampleCommand=n
  renderTerminalHelp()
  $('.infin-manual nav [aria-current]').focus({preventScroll:true})
 }
 const nav=$('.infin-manual nav')
 nav.onclick=e=>{
  const button=e.target.closest('[data-cmd]')
  if(button)select(Number(button.dataset.cmd))
 }
 nav.onkeydown=e=>{
  const j=Number(e.target.dataset.cmd)
  const n=cliExamples.length
  const next={ArrowUp:(j+n-1)%n,ArrowDown:(j+1)%n,Home:0,End:n-1}[e.key]
  if(Number.isInteger(next)){e.preventDefault();select(next)}
 }
}

