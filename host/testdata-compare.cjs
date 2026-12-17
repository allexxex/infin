// Called by the Go loopback integration test. Both sides use the actual
// desktop parser, planner and evidence comparison, without UI stubs.
const {readFileSync}=require('node:fs'),{join}=require('node:path')
const {runInNewContext}=require('node:vm')
const filenames=['policy','desktop','codec','proxy-profile','groups','surge-rules','profile-import','resource-sync','strategy-config','route-trace','flow-view','workspace']
const text=filenames.map(f=>readFileSync(join(__dirname,'../src',f+'.js'),'utf8')).join('\n')
const sample=JSON.parse(readFileSync(0,'utf8'))
const program=text.replace('return {active,init}','')+`
model=blank()
model.policy.port=sample.port
const next=importModel(completeProfile(sample.text))
const {config,plans}=importRuntime(next)
const prediction=traceRoute(config,plans,next,sample.q)
const comparison=sample.row?routeCompare(prediction,sample.row):null
return {config,plans,prediction,comparison}
`
const out=runInNewContext('(()=>{'+program+'})()',{sample,URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,location:{search:'?console'}})
process.stdout.write(JSON.stringify(out))
