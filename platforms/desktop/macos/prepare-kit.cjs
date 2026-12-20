#!/usr/bin/env node
// SPDX-License-Identifier: GPL-3.0-or-later
// Stage a self-contained macOS source kit. The final app is built on macOS.
'use strict'
const fs = require('node:fs')
const path = require('node:path')
const crypto = require('node:crypto')
const {execFileSync} = require('node:child_process')
const {Readable} = require('node:stream')
const {pipeline} = require('node:stream/promises')
const {createGzip} = require('node:zlib')
const {parseArgs} = require('node:util')
const repo = path.resolve(__dirname, '../../..')
const join = path.join
const archs = {arm64: 'arm64', x86_64: 'amd64'}
const coreVersion = '1.14.9'
const tags = 'with_infin,with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_tailscale,with_ocm,with_purego,badlinkname,tfogo_checklinkname0'
const text = file => fs.readFileSync(file, 'utf8').replace(/\r\n/g, '\n')
const digest = data => crypto.createHash('sha256').update(data).digest('hex')
const sha = file => digest(fs.readFileSync(file))
const must = (ok, message) => { if (!ok) throw Error(message) }
const below = (dir, file) => {
  const rel = path.relative(dir, file)
  return !path.isAbsolute(rel) && rel !== '..' && !rel.startsWith('..' + path.sep)
}
const kitNames = ['build.sh', 'Build.command', 'CheckHost.sh', 'Menu.swift',
  'DesktopSupport.swift', 'DesktopSupportTests.swift', 'TunService.c', 'ServicePackages.sh', 'README.md']
const notices = ['Go-LICENSE.txt','Go-additional-LICENSES.txt','GPLv3.txt','js-yaml-LICENSE.txt',
  'jsQR-LICENSE.txt','Lucide-LICENSE.txt','Manrope-LICENSE.txt','qrcode-LICENSE.txt','x-net-LICENSE.txt','x-sys-LICENSE.txt']
const executable = file => ['Build.command', 'build.sh'].includes(file) || file.startsWith('payload/')
const required = [...kitNames, 'LICENSE', 'infin.icns', 'VERSION', 'LICENSE-sing-box.txt',
  ...notices.map(n => 'notices/' + n),
  ...Object.keys(archs).flatMap(arch => ['infin-console', 'sing-box'].map(bin => 'payload/' + arch + '/' + bin))]

function inspectMach(file, arch) {
  must(Object.hasOwn(archs, arch), 'Bad target architecture')
  const fd = fs.openSync(file, 'r')
  const h = Buffer.alloc(32), size = fs.fstatSync(fd).size
  let commands
  try {
    must(fs.readSync(fd, h, 0, h.length, 0) === 32, 'Empty binary')
    const length = h.readUInt32LE(20)
    must(length > 0 && length <= Math.min(size - 32, 1 << 20), 'Invalid Mach-O command span')
    commands = Buffer.alloc(length)
    must(fs.readSync(fd, commands, 0, length, 32) === length, 'Short Mach-O commands')
  }
  finally { fs.closeSync(fd) }
  const cpu = arch === 'arm64' ? 0x0100000c : 0x01000007
  must(h.readUInt32LE(0) === 0xfeedfacf && h.readUInt32LE(4) === cpu &&
       h.readUInt32LE(8) === (arch === 'arm64' ? 0 : 3) && h.readUInt32LE(12) === 2 &&
       h.readUInt32LE(16) > 0 && h.readUInt32LE(16) <= 1024, 'Invalid Mach-O for ' + arch)
  const read = i => commands.readUInt32LE(i)
  let cursor = 0, hasText = false, loader = false, entry = false, minimum = 0
  const libs = []
  for (let i = 0; i < h.readUInt32LE(16); i++) {
    must(cursor + 8 <= commands.length, 'Short Mach-O entry')
    const cmd = read(cursor), n = read(cursor + 4)
    must(n >= 8 && !(n % 8) && cursor + n <= commands.length, 'Invalid Mach-O entry')
    if (cmd === 0x19) {
      must(n >= 72, 'Truncated Mach-O segment')
      const offset = commands.readBigUInt64LE(cursor + 40), length = commands.readBigUInt64LE(cursor + 48)
      must(offset + length <= BigInt(size), 'Segment exceeds Mach-O size')
      if (commands.toString('ascii', cursor + 8, cursor + 15) === '__TEXT\0')
        hasText = length > 0n && (read(cursor + 60) & 4) !== 0
    } else if (cmd === 0x32) {
      must(n >= 24 && read(cursor + 8) === 1, 'Expected a macOS target')
      minimum = read(cursor + 12)
    } else if (cmd === 0x24) {
      must(n >= 16, 'Missing deployment version')
      minimum = read(cursor + 8)
    } else if (cmd === 0xe || cmd === 0xc || cmd === 0x80000018) {
      const start = cursor + read(cursor + 8), end = commands.indexOf(0, start)
      must(start >= cursor + 12 && end > start && end < cursor + n, 'Invalid loader path')
      const path = commands.toString('utf8', start, end)
      if (cmd === 0xe) loader = path === '/usr/lib/dyld'
      else {
        must(!path.includes('..') && (path.startsWith('/usr/lib/') || path.startsWith('/System/Library/')), 'Unexpected library')
        libs.push(path)
      }
    } else if (cmd === 0x80000028 || cmd === 5) entry = true
    else if (cmd === 0x1d) must(n === 16 && read(cursor + 8) + read(cursor + 12) <= size, 'Invalid signature bounds')
    cursor += n
  }
  must(cursor === commands.length && hasText && loader && entry && libs.includes('/usr/lib/libSystem.B.dylib'),
       'Missing executable section, entry point or system loader')
  must(minimum > 0 && minimum <= 0x0d0000, 'Incompatible macOS deployment target')
  return {minimum, libraries: libs}
}

function verify(kit) {
  must(fs.lstatSync(kit).isDirectory() && fs.lstatSync(join(kit,'SHA256SUMS.txt')).isFile(), 'Invalid kit path')
  const lines = text(join(kit, 'SHA256SUMS.txt')).trimEnd().split('\n')
  const names = new Set()
  for (const line of lines) {
    const match = /^([a-f0-9]{64})  ([A-Za-z0-9_-][A-Za-z0-9_.\/-]*)$/.exec(line)
    must(match && !match[2].includes('..'), 'Invalid manifest entry')
    const name = match[2]
    must(!names.has(name) && required.includes(name),
      'Unexpected manifest file ' + name)
    names.add(name)
    const f = join(kit, name)
    must(fs.lstatSync(f).isFile() && below(fs.realpathSync(kit), fs.realpathSync(f)) && sha(f) === match[1],
      'Checksum mismatch ' + name)
  }
  for (const name of required) must(names.has(name), 'Missing ' + name)
  function checkDirectory(folder, prefix = '') {
    for (const item of fs.readdirSync(folder, {withFileTypes: true})) {
      const name = prefix + item.name
      if (item.isDirectory() && ['payload', 'payload/arm64', 'payload/x86_64', 'notices'].includes(name))
        checkDirectory(join(folder,item.name), name + '/')
      else must(item.isFile() && (names.has(name) || name === 'SHA256SUMS.txt'), 'Unlisted file ' + name)
    }
  }
  checkDirectory(kit)
  for (const arch in archs) for (const bin of ['infin-console', 'sing-box'])
    inspectMach(join(kit, 'payload', arch, bin), arch)
  const icon = fs.readFileSync(join(kit, 'infin.icns'))
  must(icon.toString('ascii', 0, 4) === 'icns' && icon.readUInt32BE(4) === icon.length, 'Invalid icon')
  const version = /^(\d{1,2})\.(\d{1,2})\.(\d{1,2})\n([1-9]\d*)\n$/.exec(text(join(kit, 'VERSION')))
  must(version && Number(version[4]) === version[1]*10000 + version[2]*100 + Number(version[3]), 'Invalid version')
  return [...names, 'SHA256SUMS.txt'].sort()
}

// A previously checked kit may still contain old scripts and licenses. Only
// repack the exact release layout and resources from the current checkout.
function checkReleaseFiles(kit) {
  const version = text(join(repo, 'host/versions.go')).match(/^const appVersion = "(\d+\.\d+\.\d+)"$/m)?.[1]
  must(version && path.basename(kit) === 'infin-' + version + '-macos-local' &&
    text(join(kit, 'VERSION')).split('\n')[0] === version, 'Wrong kit release')
  for (const name of kitNames)
    must(sha(join(kit, name)) === digest(text(join(__dirname, name))), 'Stale kit resource ' + name)
  must(sha(join(kit, 'LICENSE')) === digest(text(join(repo, 'LICENSE'))), 'Stale project license')
  must(sha(join(kit, 'infin.icns')) === sha(join(repo, 'assets/icons/infin.icns')), 'Stale icon')
  const sums = text(join(repo, 'third-party/SHA256SUMS.txt')).split('\n')
  for (const name of [...notices, 'sing-box-LICENSE.txt']) {
    const origin = join(repo, 'third-party', name)
    const file = name === 'sing-box-LICENSE.txt' ? join(kit, 'LICENSE-sing-box.txt') : join(kit, 'notices', name)
    must(sums.includes(sha(origin) + '  ' + name) &&
      sha(file) === (name === 'sing-box-LICENSE.txt' ? digest(text(origin)) : sha(origin)),
      'Stale kit notice ' + name)
  }
}

// Stream regular files only, with explicit Unix modes even on Windows.
async function archive(kit, names, output) {
  async function* chunks() {
    for (const name of names) {
      const file = join(kit, name), length = fs.statSync(file).size
      const entry = path.basename(kit) + '/' + name
      must(Buffer.byteLength(entry) < 100 && length < 2 ** 33, 'Entry too long')
      const header = Buffer.alloc(512)
      const field = (offset, n, width=8) => header.write(n.toString(8).padStart(width - 1, '0') + '\0', offset)
      header.write(entry)
      field(100, executable(name) ? 0o755 : 0o644)
      field(108, 0); field(116, 0); field(124, length, 12); field(136, 0, 12)
      header.fill(32, 148, 156)
      header.write('0', 156); header.write('ustar\0' + '00', 257)
      field(148, header.reduce((a, b) => a + b, 0), 7)
      yield header
      yield* fs.createReadStream(file)
      if (length % 512) yield Buffer.alloc(512 - length % 512)
    }
    yield Buffer.alloc(1024)
  }
  await pipeline(Readable.from(chunks()), createGzip({level: 6}), fs.createWriteStream(output, {flags: 'wx'}))
}

async function main() {
  const {values: opts} = parseArgs({options: {
    source: {type: 'string'}, output: {type: 'string'}, 'go-bin': {type: 'string'},
    version: {type: 'string'}, offline: {type: 'boolean'}, 'no-archive': {type: 'boolean'},
    verify: {type: 'string'}, archive: {type: 'string'}, help: {type: 'boolean'}
  }})
  if (opts.help) {
    console.log('node prepare-kit.cjs --source <sing-box-1.14.9> --output <new directory> [--go-bin <dir>] [--version <expected>] [--offline] [--no-archive]\nnode prepare-kit.cjs --verify <extracted kit> [--archive <new tar.gz outside kit>]')
    return
  }
  if (opts.verify) {
    const kit = path.resolve(opts.verify)
    const names = verify(kit)
    if (opts.archive) {
      const out = path.resolve(opts.archive)
      must(!below(fs.realpathSync(kit), fs.realpathSync(path.dirname(out))), 'Write the archive outside the kit')
      checkReleaseFiles(kit)
      await archive(kit, names, out)
    }
    console.log('Kit verified, files including manifest:', names.length)
    return
  }
  must(!opts.archive, 'Use --archive only with --verify')
  must(opts.source && opts.output, 'Specify --source and --output, or run --help')
  const source = fs.realpathSync(opts.source)
  const target = path.resolve(opts.output)
  must(!fs.existsSync(target), 'Choose a new output directory')
  const out = join(fs.realpathSync(path.dirname(target)), path.basename(target))
  must(!below(repo, out) && !below(source, out), 'The output must be outside both source trees')
  must(digest(text(join(source, 'go.mod'))) === 'a8183e1cd4bdb3e141750f1c0ea51984301e53b2c260310a5ffe1c74a20c16f9' &&
       digest(text(join(source, 'go.sum'))) === '71c6c586c6de5bafcaf025b1b4e3d2088b379a8828355ff03f7501b6645b28f0',
       'Expected the unmodified sing-box 1.14.9 dependency files')
  const version = text(join(repo, 'host/versions.go')).match(/^const appVersion = "(\d+\.\d+\.\d+)"$/m)?.[1]
  must(version && (!opts.version || opts.version === version), 'Unexpected host version')
  const parts = version.split('.').map(Number)
  must(parts.every(n => n >= 0 && n < 100), 'Version component outside build numbering range')
  const build = parts[0] * 10000 + parts[1] * 100 + parts[2]
  const env = {...process.env, CGO_ENABLED: '0', GOTOOLCHAIN: 'local', GOWORK: 'off', GOFLAGS: '',
    GOMAXPROCS: '2', GOMEMLIMIT: '460MiB', GOAMD64: 'v1', GOARM64: 'v8.0'}
  if (opts.offline) env.GOPROXY = 'off'
  if (opts['go-bin']) {
    const k = Object.keys(env).find(s => s.toLowerCase() === 'path') || 'PATH'
    env[k] = fs.realpathSync(opts['go-bin']) + path.delimiter + env[k]
  }
  const run = (cmd, args, cwd, extra={}, capture=false) => execFileSync(cmd, args,
    {cwd, env: {...env, ...extra}, windowsHide: true, encoding: 'utf8', stdio: capture ? 'pipe' : 'inherit'})
  const tool = run('go', ['version'], repo, {}, true).trim()
  fs.mkdirSync(out)
  const stage = join(out, 'work'), ui = join(stage, 'ui'), host = join(stage, 'host')
  const overlay = join(stage, 'overlay')
  const kit = join(out, 'infin-' + version + '-macos-local')
  for (const f of [ui, host, kit]) fs.mkdirSync(f, {recursive: true})
  const files = []
  function add(name, data) {
    const file = join(kit, name)
    fs.mkdirSync(path.dirname(file), {recursive: true})
    fs.writeFileSync(file, data, {flag: 'wx', mode: executable(name) ? 0o755 : 0o644})
    files.push(name)
  }
  for (const name of kitNames) add(name, text(join(__dirname, name)))
  add('VERSION', version + '\n' + build + '\n')
  add('LICENSE', text(join(repo, 'LICENSE')))
  add('infin.icns', fs.readFileSync(join(repo, 'assets/icons/infin.icns')))
  add('LICENSE-sing-box.txt', text(join(source, 'LICENSE')))
  const checksums = text(join(repo, 'third-party/SHA256SUMS.txt')).split('\n')
  for (const f of notices) {
    const data = fs.readFileSync(join(repo, 'third-party', f))
    must(checksums.includes(digest(data) + '  ' + f), 'License checksum ' + f)
    add('notices/' + f, data)
  }
  fs.copyFileSync(join(repo, 'build.cjs'), join(ui, 'build.cjs'))
  for (const dir of ['assets', 'src']) fs.cpSync(join(repo, dir), join(ui, dir), {
    recursive: true, filter: f => {
      const st = fs.lstatSync(f)
      return st.isDirectory() || (st.isFile() && /\.(js|cjs|css|json|html|svg|png|icns|ico|woff2|txt)$/.test(f))
    }
  })
  run(process.execPath, [join(ui, 'build.cjs')], ui)
  fs.copyFileSync(join(ui, 'infin.html'), join(host, 'infin.html'))
  for (const f of fs.readdirSync(join(repo, 'host'))) {
    if ((f.endsWith('.go') && !f.endsWith('_test.go')) || ['go.mod','go.sum','asn.bin','country.bin'].includes(f))
      fs.copyFileSync(join(repo, 'host', f), join(host, f))
  }
  const meshPackage = join('internal', 'meshwire')
  fs.mkdirSync(join(host, meshPackage), {recursive: true})
  for (const f of ['auth.go', 'link.go', 'relay.go'])
    fs.copyFileSync(join(repo, 'host', meshPackage, f), join(host, meshPackage, f))
  for (const dir of ['cmd/mactun', 'internal/mactun'])
    fs.cpSync(join(repo,'host',dir),join(host,dir),{recursive:true,filter:f=>fs.statSync(f).isDirectory()||f.endsWith('.go')})
  fs.writeFileSync(join(host,'kit_adapter_darwin.go'), `package main
import _ "embed"
//go:embed adapter.bin
var kitAdapter []byte
func init() { macAdapterImage = kitAdapter }
`)
  run(process.execPath, [join(repo, 'core-extensions/prepare.cjs'), source, overlay], repo)
  for (const [arch, goarch] of Object.entries(archs)) {
    const go = {GOOS: 'darwin', GOARCH: goarch}
    // Keep an architecture-specific, immutable image inside the console.
    const adapter = join(host,'adapter.bin')
    run('go',['build','-trimpath','-mod=readonly','-buildvcs=false','-ldflags','-s -w -buildid=','-o',adapter,'./cmd/mactun'],host,go)
    inspectMach(adapter,arch)
    const rel = 'payload/' + arch + '/'
    fs.mkdirSync(join(kit, rel), {recursive: true})
    for (const bin of ['infin-console', 'sing-box']) {
      const file = join(kit, rel, bin)
      console.log('Building', version, arch, bin)
      const args = ['build', '-trimpath', '-mod=readonly', '-buildvcs=false', '-o', file]
      if (bin === 'sing-box') {
        args.push('-overlay', join(overlay, 'overlay.json'), '-tags', tags, '-ldflags',
          '-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=' + coreVersion + ' -checklinkname=0', './cmd/sing-box')
      } else args.push('-ldflags', '-s -w -buildid=', '.')
      run('go', args, bin === 'sing-box' ? source : host, go)
      inspectMach(file, arch)
      const metadata = run('go', ['version', '-m', file], repo, {}, true)
      must(['GOOS=darwin', 'GOARCH=' + goarch, 'CGO_ENABLED=0'].every(key => metadata.includes(key)), 'Unexpected Go target')
      if (bin === 'sing-box') must(metadata.includes('with_infin') && metadata.includes('with_clash_api'), 'Expected enhanced core')
      files.push(rel + bin)
    }
  }
  const lines = files.sort().map(name => sha(join(kit, name)) + '  ' + name)
  fs.writeFileSync(join(kit, 'SHA256SUMS.txt'), lines.join('\n') + '\n', {flag: 'wx'})
  const names = verify(kit)
  fs.writeFileSync(join(out, 'build-info.json'), JSON.stringify({
    version, build, tool, coreVersion, tags, archs, offline: !!opts.offline, guiBuilt: false
  }, null, 2) + '\n')
  if (!opts['no-archive']) {
    const dest = kit + '.tar.gz'
    await archive(kit, names, dest)
    fs.writeFileSync(join(out, 'SHA256SUMS.txt'), sha(dest) + '  ' + path.basename(dest) + '\n')
  }
  console.log('Prepared', path.basename(kit), 'for local compilation on macOS. No .app has been built.')
}
if (require.main === module) main().catch(error => { console.error(error.message); process.exitCode=1 })
module.exports = {inspectMach, verify}
