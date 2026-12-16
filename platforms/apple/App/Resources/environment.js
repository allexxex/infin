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

