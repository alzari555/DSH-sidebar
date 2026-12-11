const api = typeof browser !== 'undefined' ? browser : chrome
const WAKE_HOST = 'dsh_wake'
const STORAGE_KEY = 'dshSidebarWebConsult'

// A fresh install from the add-on store has no companion binary yet. Firefox
// reports that as a terse native-messaging error, so translate it into
// instructions the user can act on.
const INSTALL_HINT =
  'El asistente local dsh-wake no está instalado. Compilá el host nativo ' +
  'desde el repositorio y ejecutá dsh-wake --register-native-host.'

function friendlyNativeError(raw) {
  const msg = String(raw || '')
  if (/No such native application|not found|does not exist|cannot find/i.test(msg)) {
    return INSTALL_HINT
  }
  if (/forbidden|not allowed|denied/i.test(msg)) {
    return 'Firefox bloqueó la conexión con dsh-wake. Verificá que el ID de la ' +
      'extensión figure en allowed_extensions del manifiesto del host nativo.'
  }
  return msg || 'dsh_wake no está disponible.'
}

// A store install has no companion binary, so the panel offers the one command
// that registers it. The text is chosen for the platform the browser runs on.
function currentPlatform() {
  const p = typeof navigator !== 'undefined' && navigator.platform
    ? String(navigator.platform).toLowerCase()
    : ''
  if (/win/.test(p)) return 'win'
  if (/mac/.test(p)) return 'mac'
  return 'unix'
}

function registerCommand() {
  const platform = currentPlatform()
  if (platform === 'win') {
    return 'irm https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/setup.ps1 | iex'
  }
  return 'curl -fsSL https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/setup.sh | bash'
}

// Tracks whether the native host answered at least once, so the setup card
// disappears as soon as the user registers it instead of nagging forever.
let hostConfirmed = false
let hostProbe = null
const hostDisconnectHooks = []

// Firefox does not throw when a native host is missing: it hands back a port
// and disconnects almost immediately. So a port that survives the window means
// the host really launched.
function probeHostInstalled(timeoutMs = 1200) {
  if (hostConfirmed) return Promise.resolve(true)
  if (hostProbe) return hostProbe
  hostProbe = new Promise((resolve) => {
    let done = false
    let timer = 0
    const unhook = () => {
      const idx = hostDisconnectHooks.indexOf(hook)
      if (idx !== -1) hostDisconnectHooks.splice(idx, 1)
    }
    const finish = (ok) => {
      if (done) return
      done = true
      clearTimeout(timer)
      hostProbe = null
      unhook()
      if (ok) hostConfirmed = true
      resolve(ok)
    }
    const hook = () => finish(false)
    timer = setTimeout(() => finish(true), timeoutMs)
    hostDisconnectHooks.push(hook)
    try {
      getWakePort()
    } catch {
      finish(false)
    }
  })
  return hostProbe
}

let wakePort = null
const wakeWaiters = []
let webConsultEnabled = true
let lastMeta = { enabled: true, title: '', url: '' }

void api.storage.local.get(STORAGE_KEY).then((res) => {
  if (typeof res?.[STORAGE_KEY] === 'boolean') {
    webConsultEnabled = res[STORAGE_KEY]
    lastMeta.enabled = webConsultEnabled
  }
}).catch(() => {})

function getWakePort() {
  if (wakePort !== null) return wakePort
  const port = api.runtime.connectNative(WAKE_HOST)
  port.onMessage.addListener((msg) => {
    hostConfirmed = true
    const waiter = wakeWaiters.shift()
    if (waiter !== undefined) {
      clearTimeout(waiter.timer)
      waiter.resolve(msg)
    }
  })
  port.onDisconnect.addListener(() => {
    const reason = api.runtime.lastError?.message || 'dsh_wake disconnected'
    wakePort = null
    while (hostDisconnectHooks.length > 0) {
      const hook = hostDisconnectHooks.shift()
      try {
        hook()
      } catch {
        // ignore probe cleanup failures
      }
    }
    while (wakeWaiters.length > 0) {
      const waiter = wakeWaiters.shift()
      clearTimeout(waiter.timer)
      waiter.reject(new Error(friendlyNativeError(reason)))
    }
  })
  wakePort = port
  return port
}

function sendWakeMessage(payload) {
  return new Promise((resolve, reject) => {
    let port
    try {
      port = getWakePort()
    } catch (err) {
      reject(new Error(friendlyNativeError(err instanceof Error ? err.message : String(err))))
      return
    }
    const timer = setTimeout(() => {
      const idx = wakeWaiters.findIndex((w) => w.timer === timer)
      if (idx !== -1) wakeWaiters.splice(idx, 1)
      reject(new Error('Timeout esperando respuesta de dsh_wake'))
    }, 10000)
    wakeWaiters.push({ resolve, reject, timer })
    try {
      port.postMessage(payload)
    } catch (err) {
      const idx = wakeWaiters.findIndex((w) => w.timer === timer)
      if (idx !== -1) wakeWaiters.splice(idx, 1)
      clearTimeout(timer)
      wakePort = null
      reject(err instanceof Error ? err : new Error(String(err)))
    }
  })
}

function isReadableTabUrl(rawUrl) {
  if (!rawUrl || typeof rawUrl !== 'string') return false
  try {
    const u = new URL(rawUrl)
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return false
    if ((u.hostname === '127.0.0.1' || u.hostname === 'localhost') && u.port === '43180') return false
    return true
  } catch {
    return false
  }
}

function extractPageSnapshot() {
  const selection = window.getSelection ? String(window.getSelection()).trim().slice(0, 4000) : ''
  const root = document.querySelector('main, article, [role="main"]') || document.body
  const rawText = root && typeof root.innerText === 'string'
    ? root.innerText
    : (document.body ? String(document.body.textContent || '') : '')
  const text = rawText.replace(/\n{3,}/g, '\n\n').trim().slice(0, 24000)
  return {
    title: String(document.title || '').slice(0, 500),
    url: String(location.href || '').slice(0, 2048),
    selection,
    text,
  }
}

function broadcastMeta() {
  try {
    void Promise.resolve(api.runtime.sendMessage({ type: 'active-page-meta', ...lastMeta })).catch(() => {})
  } catch {
    // No panel listener open
  }
}

async function syncActiveTab() {
  if (!webConsultEnabled) {
    lastMeta = { enabled: false, title: '', url: '' }
    broadcastMeta()
    if (wakePort !== null) {
      await sendWakeMessage({ action: 'page_context', enabled: false }).catch(() => {})
    }
    return lastMeta
  }

  let tabs = []
  try {
    tabs = await api.tabs.query({ active: true, lastFocusedWindow: true })
  } catch {
    tabs = []
  }
  const tab = tabs[0]
  if (!tab || tab.id === undefined || !isReadableTabUrl(tab.url)) {
    lastMeta = { enabled: true, title: '', url: '' }
    broadcastMeta()
    if (wakePort !== null) {
      await sendWakeMessage({ action: 'page_context', enabled: true, title: '', url: '', text: '' }).catch(() => {})
    }
    return lastMeta
  }

  let snap = { title: tab.title || '', url: tab.url || '', selection: '', text: '' }
  try {
    const results = await api.scripting.executeScript({
      target: { tabId: tab.id },
      func: extractPageSnapshot,
    })
    if (Array.isArray(results) && results[0]?.result) {
      snap = results[0].result
    }
  } catch {
    // Restricted or still loading; keep basic tab title & URL
  }

  lastMeta = { enabled: true, title: snap.title || tab.title || '', url: snap.url || tab.url || '' }
  broadcastMeta()

  if (wakePort !== null) {
    await sendWakeMessage({
      action: 'page_context',
      enabled: true,
      title: lastMeta.title,
      url: lastMeta.url,
      selection: snap.selection || '',
      text: snap.text || '',
      updatedAt: Date.now(),
    }).catch(() => {})
  }

  return lastMeta
}

let syncTimer = null
function scheduleSync(delayMs = 150) {
  if (syncTimer !== null) clearTimeout(syncTimer)
  syncTimer = setTimeout(() => {
    syncTimer = null
    void syncActiveTab()
  }, delayMs)
}

api.tabs.onActivated.addListener(() => scheduleSync(120))
api.tabs.onUpdated.addListener((_tabId, changeInfo, tab) => {
  if (!tab?.active) return
  if (changeInfo.status === 'complete' || typeof changeInfo.title === 'string') {
    scheduleSync(180)
  }
})
api.windows.onFocusChanged.addListener((winId) => {
  if (winId !== api.windows.WINDOW_ID_NONE) scheduleSync(150)
})

api.action.onClicked.addListener(() => {
  if (api.sidebarAction?.open) {
    void Promise.resolve(api.sidebarAction.open()).catch(() => {})
  }
})

api.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (!msg || typeof msg !== 'object') return undefined

  if (msg.type === 'dsh-wake') {
    const action = msg.action
    if (action === 'status' && wakePort === null) {
      sendResponse({ ok: true, running: false, state: 'stopped' })
      return false
    }
    void sendWakeMessage({ action })
      .then(async (reply) => {
        if (action === 'start' && reply?.ok) {
          await syncActiveTab()
        }
        sendResponse(reply)
      })
      .catch((err) => {
        sendResponse({ ok: false, error: err instanceof Error ? err.message : String(err) })
      })
    return true
  }

  if (msg.type === 'get-panel-state') {
    void syncActiveTab().then((meta) => sendResponse({ ok: true, ...meta }))
    return true
  }

  if (msg.type === 'set-web-consult') {
    webConsultEnabled = Boolean(msg.enabled)
    void api.storage.local.set({ [STORAGE_KEY]: webConsultEnabled })
      .then(() => syncActiveTab())
      .then((meta) => sendResponse({ ok: true, ...meta }))
    return true
  }

  if (msg.type === 'refresh-active-page') {
    void syncActiveTab().then((meta) => sendResponse({ ok: true, ...meta }))
    return true
  }

  if (msg.type === 'host-status') {
    void probeHostInstalled().then((installed) => {
      sendResponse({
        ok: true,
        installed,
        platform: currentPlatform(),
        command: registerCommand(),
      })
    })
    return true
  }

  return undefined
})
