// JavaScriptCore does not include browser URL or text-codec objects.
// Only data is exchanged with nativeURL. Subscription bytes are never evaluated.
globalThis.URL = class {
  constructor(input) {
    const fields = JSON.parse(nativeURL(input))
    if (!fields || !fields.hostname) throw new Error('address')
    Object.assign(this, fields)
    const pairs = fields.items
    this.searchParams = {
      [Symbol.iterator]() { return pairs[Symbol.iterator]() },
      keys() { return pairs.map(pair=>pair[0])[Symbol.iterator]() },
      has(name) { return pairs.some(pair=>pair[0]===name) },
      get(name) { return pairs.find(pair=>pair[0]===name)?.[1]??null },
      getAll(name) { return pairs.filter(pair=>pair[0]===name).map(pair=>pair[1]) }
    }
  }
}
globalThis.atob = value => {
  const alphabet='ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'
  const text=value.replace(/=+$/,'')
  if (text.length%4===1) throw new Error('invalid length')
  let buffer=0, count=0, result=''
  for (const c of text) {
    const n=alphabet.indexOf(c)
    if(n<0) throw new Error('invalid encoding')
    buffer=(buffer<<6)|n
    count+=6
    if(count>=8){ count-=8; result+=String.fromCharCode((buffer>>count)&255) }
  }
  return result
}
globalThis.TextDecoder = class {
  decode(bytes) {
    let encoded=''
    for(const byte of bytes) encoded+='%'+byte.toString(16).padStart(2,'0')
    return decodeURIComponent(encoded)
  }
}

// JavaScriptCore has neither TextEncoder nor btoa. Input is data only.
globalThis.TextEncoder = class {
  encode(value='') {
    const text=String(value), bytes=[]
    for(const ch of text){
      let n=ch.codePointAt(0)
      if(n>=0xd800&&n<=0xdfff)n=0xfffd
      if(n<0x80)bytes.push(n)
      else if(n<0x800)bytes.push(0xc0|(n>>6),0x80|(n&63))
      else if(n<0x10000)bytes.push(0xe0|(n>>12),0x80|((n>>6)&63),0x80|(n&63))
      else bytes.push(0xf0|(n>>18),0x80|((n>>12)&63),0x80|((n>>6)&63),0x80|(n&63))
    }
    return Uint8Array.from(bytes)
  }
}
globalThis.btoa = value => {
  const chars='ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'
  let out='',bits=0,carry=0
  for(const ch of String(value)){
    const n=ch.codePointAt(0)
    if(n>255)throw new Error('invalid byte')
    carry=(carry<<8)|n
    bits+=8
    while(bits>=6){bits-=6;out+=chars[(carry>>bits)&63]}
  }
  if(bits)out+=chars[(carry<<(6-bits))&63]
  return out+'='.repeat((4-out.length%4)%4)
}
