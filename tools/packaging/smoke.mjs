// Exercise the installed binary with an empty, disposable data directory.
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, rm } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'

const binary = process.argv[2]
assert(binary, 'Pass the path to the installed Arc executable.')

const listener = createServer()
await new Promise((ready, reject) => {
  listener.once('error', reject)
  listener.listen(0, '127.0.0.1', ready)
})
const address = `127.0.0.1:${listener.address().port}`
listener.close()
await once(listener, 'close')

const data = await mkdtemp(resolve(tmpdir(), 'arc installer smoke '))
const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.toUpperCase().startsWith('AMS_')))
env.AMS_LISTEN = address
const server = spawn(resolve(binary), ['-data', data, '-config', 'none', '-stop-on-stdin-close'], {
  cwd: data,
  env,
  stdio: ['pipe', 'inherit', 'inherit'],
})
let failure
server.on('error', error => { failure = error })
const closed = new Promise(done => server.once('close', (...status) => done(status)))

async function request(path) {
  return fetch(`http://${address}${path}`, { signal: AbortSignal.timeout(2_000) })
}

try {
  const deadline = Date.now() + 30_000
  let health
  do {
    if (failure) throw failure
    assert.equal(server.exitCode, null, 'Arc exited during startup. See the server log above.')
    health = await request('/api/health').catch(() => null)
    if (health?.ok) break
    await delay(250)
  } while (Date.now() < deadline)

  assert(health?.ok, 'Arc did not become healthy.')
  const status = await health.json()
  assert.equal(status.name, 'Arc Media Server')
  assert.equal(status.status, 'ok')
  if (process.env.ARC_VERSION) assert.equal(status.version, process.env.ARC_VERSION)

  const home = await request('/')
  assert(home.ok, 'The embedded web app did not load.')
  const html = await home.text()
  const script = html.match(/<script\b[^>]*\bsrc="(\/assets\/[^"]+\.js)"/)?.[1]
  assert(script, 'The page did not reference a production JavaScript asset.')
  const asset = await request(script)
  assert(asset.ok, 'The embedded JavaScript asset did not load.')
  assert.match(asset.headers.get('content-type') ?? '', /javascript/)
  await asset.arrayBuffer()
  console.log('Installed Arc returned a healthy status and served its embedded web app.')

  server.stdin.end()
  const timeout = setTimeout(() => server.kill(), 20_000)
  try {
    assert.deepEqual(await closed, [0, null], 'Arc did not exit cleanly after the launcher closed its pipe.')
    console.log('Installed Arc shut down cleanly when the launcher closed its input pipe.')
  } finally {
    clearTimeout(timeout)
  }
} finally {
  if (server.exitCode === null) server.kill()
  try {
    await closed
  } finally {
    await rm(data, { recursive: true, force: true })
  }
}
