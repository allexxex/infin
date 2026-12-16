// Offline checks for the shared desktop/Android workspace. Run with node --test src/smart.test.cjs.
const test=require('node:test')
const assert=require('node:assert/strict')
require('./groups.js')
const {priority,plan,build}=globalThis.InfinGroups
const tags=['Premium JP','Backup HK']
const group={tag:'Media',type:'smart',interval:180,tolerance:50,outbounds:tags}

test('Smart weight rules preserve case, order and RE2 expressions',()=>{
  for(const raw of ['Premium:0.9;Backup:1.3','(?i)^jp:.8;^HK:[0-9]+$:1.1','(?i:foo|bar):2','[[:alpha:]]:1','\\p{Han}:1.6','^x{2,4}$:1']){
    assert.equal(priority(' '+raw+' '),raw)
    const custom={...group,priority:raw}
    assert.equal(plan([custom],tags)[0].priority,raw)
    const json=build([custom],tags)[0]
    assert.equal(json.type,'selector')
    assert(!Object.hasOwn(json,'priority'))
  }
  assert(!Object.hasOwn(plan([group],tags)[0],'priority'))
  assert.equal(priority('  '),'')
  assert.doesNotThrow(()=>priority(Array(32).fill('a:1').join(';')))
  assert.doesNotThrow(()=>priority('节'.repeat(1364)+'ab:1'))
})
test('Smart weight checks reject malformed, out-of-range and misplaced rules',()=>{
  for(const bad of [null,3,'a','a:0','a:1e-3','a:-2','a:Infinity','a:NaN','a:2:',' :1','a:2;','a:2;;b:1','[a:1','(?=jp):1','(jp)\\1:1',Array(33).fill('a:1').join(';'),'节'.repeat(1365)+':1']){
    assert.throws(()=>plan([{...group,priority:bad}],tags),/权重/)
  }
  for(const type of ['selector','fallback','load-balance','urltest']){
    assert.throws(()=>plan([{...group,type,default:tags[0],priority:'x:1'}],tags),/Smart/)
  }
})

test('Initial Smart evaluation is explicit and confined to runtime plans',()=>{
  assert(!Object.hasOwn(plan([group],tags)[0],'evaluateBeforeUse'))
  const evaluate={...group,evaluateBeforeUse:true}
  assert.equal(plan([evaluate],tags)[0].evaluateBeforeUse,true)
  assert(!Object.hasOwn(build([evaluate],tags)[0],'evaluateBeforeUse'))
  for(const invalid of ['false',1,null,{}])assert.throws(()=>plan([{...group,evaluateBeforeUse:invalid}],tags),/首次测速/)
  for(const type of ['fallback','load-balance','urltest','selector'])assert.throws(()=>plan([{...evaluate,type,default:tags[0]}],tags),/Smart/)
})
