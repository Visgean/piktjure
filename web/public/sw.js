// Only an explicit action in Settings starts a private offline cache.
// Every online request goes to the server first, including after an update.
const prefix = 'piktjure-v1-'
const control = prefix + 'control'
const limits = {shell: 12, pages: 96, thumbs: 400, previews: 32}
const sizes = new Map()
let writes = Promise.resolve()
function serialize(action) {
  const result = writes.then(action)
  writes = result.catch(() => {})
  return result
}
async function clear() {
  sizes.clear()
  const names = await caches.keys()
  await Promise.all(names.filter(n => n.startsWith(prefix)).map(n => caches.delete(n)))
}
async function current() {
  const item = await (await caches.open(control)).match('/session')
  if (!item) return
  const state = await item.json()
  if (state.expires > Date.now()) return state
  await clear()
}
async function enable() {
  const response = await fetch('/api/v1/session', {cache:'no-store'})
  const key = response.headers.get('X-Piktjure-Cache')
  const expires = Number(response.headers.get('X-Piktjure-Expires')) * 1000
  if (response.status !== 204 || !key || !(expires > Date.now())) throw Error('Approval required')
  await clear()
  await (await caches.open(control)).put('/session', Response.json({key, expires}))
}
self.addEventListener('install', event => event.waitUntil(self.skipWaiting()))
self.addEventListener('activate', event => event.waitUntil(self.clients.claim()))
self.addEventListener('message', event => {
  const port = event.ports[0]
  if (!port) return
  event.waitUntil(serialize(async () => {
    if (event.data === 'enable') await enable()
    if (event.data === 'clear') await clear()
    port.postMessage({enabled: Boolean(await current())})
  }).catch(() => port.postMessage({error:true})))
})

function target(request, path) {
  if (request.mode === 'navigate' && !path.startsWith('/api/')) return ['shell', '/photos']
  if (path === '/api/v1/display') return ['shell', request.url]
  if (/^\/(main\.js|design\.css|assets\/[^/]+\.(js|css))$/.test(path)) return ['shell', request.url]
  if (/^\/api\/v1\/(timeline|facets|folders|photos(\/\d+)?)$/.test(path)) return ['pages', request.url]
  if (/^\/api\/v1\/photos\/\d+\/thumb$/.test(path)) return ['thumbs', request.url]
  if (/^\/api\/v1\/photos\/\d+\/preview$/.test(path)) return ['previews', request.url]
}
async function store([group, url], response, key) {
  const state = await current()
  if (!state || state.key !== key || state.expires <= Date.now()) return
  const cache = await caches.open(prefix + key + '-' + group)
  await cache.put(url, response)
  // Count writes as an upper bound between scans, including replacements.
  const upper = (sizes.get(group) ?? limits[group]) + 1
  sizes.set(group, upper)
  if (upper <= limits[group]) return
  const entries = await cache.keys()
  sizes.set(group, entries.length)
  // Trim in batches when full so a long scroll stays bounded.
  if (entries.length > limits[group]) {
    const count = entries.length - Math.floor(limits[group] * .9)
    await Promise.all(entries.slice(0, count).map(entry => cache.delete(entry)))
    sizes.set(group, entries.length - count)
  }
}
async function cached([group, url]) {
  const state = await current()
  if (!state) return
  return (await caches.open(prefix + state.key + '-' + group)).match(url)
}
async function serve(event, entry) {
  const request = event.request
  let response
  try {
    response = await fetch(request)
  } catch (error) {
    if (entry && !request.signal.aborted) {
      const match = await serialize(() => cached(entry))
      if (match) return match
      if (request.mode === 'navigate') return new Response('Piktjure is offline. Reconnect and reload to open your library.', {status:503, headers:{'Content-Type':'text/plain'}})
    }
    throw error
  }
  const key = response.headers.get('X-Piktjure-Cache')
  // An initial navigation can lack a Strict cookie. The login document's
  // same-origin session probe decides whether access was actually lost.
  if (response.status === 401) {
    await serialize(clear).catch(() => {})
  } else if (key && (request.mode === 'navigate' || response.status === 204)) {
    await serialize(async () => {
      const state = await current()
      if (!state) return
      if (state.key !== key) return clear()
      const expires = Number(response.headers.get('X-Piktjure-Expires')) * 1000
      if (expires > state.expires) {
        await (await caches.open(control)).put('/session', Response.json({key, expires}))
      }
    }).catch(() => {})
  }
  if (key && entry && response.status === 200 && !response.redirected) {
    const copy = response.clone()
    event.waitUntil(serialize(() => store(entry, copy, key)).catch(() => {}))
  }
  return response
}
self.addEventListener('fetch', event => {
  const request = event.request
  const {origin, pathname} = new URL(request.url)
  if (origin !== self.location.origin) return
  if (request.method === 'POST' && pathname === '/logout') {
    event.waitUntil(serialize(clear))
    return
  }
  if (request.method !== 'GET' || request.headers.has('Range')) return
  const entry = target(request, pathname)
  if (entry || pathname === '/api/v1/session') event.respondWith(serve(event, entry))
})
