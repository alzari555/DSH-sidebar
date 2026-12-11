const api = typeof browser !== 'undefined' ? browser : chrome
const WAKE_BASE_URL = 'http://127.0.0.1:43180'

const statusDot = document.getElementById('statusDot')
const statusText = document.getElementById('statusText')
const statusPill = document.getElementById('statusPill')
const webToggleBtn = document.getElementById('webToggleBtn')
const webToggleLabel = document.getElementById('webToggleLabel')
const refreshBtn = document.getElementById('refreshBtn')
const autoCloseBtn = document.getElementById('autoCloseBtn')
const autoCloseLabel = document.getElementById('autoCloseLabel')
const powerBtn = document.getElementById('powerBtn')
const wakeView = document.getElementById('wakeView')
const wakeTitle = document.getElementById('wakeTitle')
const wakeDesc = document.getElementById('wakeDesc')
const startBtn = document.getElementById('startBtn')
const wakeHint = document.getElementById('wakeHint')
const wakeError = document.getElementById('wakeError')
const setupCard = document.getElementById('setupCard')
const setupCmd = document.getElementById('setupCmd')
const setupCopyBtn = document.getElementById('setupCopyBtn')
const webuiFrame = document.getElementById('webuiFrame')

let wakeStarting = false
let wakeStartAt = 0
let bridgeToken = ''
let currentState = 'stopped'
let controlView = false
let frameLoadedFor = ''
let webMeta = { enabled: true, title: '', url: '' }
let autoCloseDisabled = false

function fmtCountdown(sec) {
  if (typeof sec !== 'number' || sec < 0) return '--:--'
  const m = Math.floor(sec / 60)
  const s = sec % 60
  return `${m}:${String(s).padStart(2, '0')}`
}

function updateAutoCloseUI(visible) {
  autoCloseBtn.hidden = !visible
  const autoOn = !autoCloseDisabled
  autoCloseBtn.className = `toggle-btn auto ${autoOn ? 'on' : 'off'}`
  autoCloseBtn.setAttribute('aria-pressed', String(autoOn))
  autoCloseLabel.textContent = autoOn ? 'Auto: ON' : 'Auto: OFF'
  autoCloseBtn.title = autoOn
    ? 'Auto-cierre por inactividad activado (clic para desactivar)'
    : 'Auto-cierre desactivado — no se cerrará solo (clic para activar)'
}

function sendBg(msg) {
  return Promise.resolve(api.runtime.sendMessage(msg))
}

async function probeWakeStatus(timeoutMs = 800) {
  const ctrl = new AbortController()
  const timer = setTimeout(() => ctrl.abort(), timeoutMs)
  try {
    const res = await fetch(`${WAKE_BASE_URL}/_wake/api/status`, {
      cache: 'no-store',
      signal: ctrl.signal,
    })
    if (!res.ok) return null
    return await res.json()
  } catch {
    return null
  } finally {
    clearTimeout(timer)
  }
}

function updateWebToggleUI() {
  const on = webMeta.enabled
  webToggleBtn.className = `toggle-btn ${on ? 'on' : 'off'}`
  webToggleBtn.setAttribute('aria-pressed', String(on))
  webToggleLabel.textContent = on ? 'Web: ON' : 'Web: OFF'
  if (on) {
    const pageDesc = webMeta.title || webMeta.url || 'sin página HTTP(S) activa'
    webToggleBtn.title = `Consultando: ${pageDesc} (clic para pausar)`
    wakeHint.textContent = `Consulta de página abierta: Activada`
  } else {
    webToggleBtn.title = 'Consulta de página abierta desactivada (clic para activar)'
    wakeHint.textContent = `Consulta de página abierta: Pausada`
  }
}

async function refreshHostStatus() {
  const st = await sendBg({ type: 'host-status' }).catch(() => null)
  if (!st) return
  setupCmd.textContent = st.command || ''
  setupCard.hidden = Boolean(st.installed)
}

setupCopyBtn.addEventListener('click', async () => {
  const cmd = setupCmd.textContent || ''
  if (!cmd) return
  try {
    await navigator.clipboard.writeText(cmd)
  } catch {
    const range = document.createRange()
    range.selectNodeContents(setupCmd)
    const sel = window.getSelection()
    sel?.removeAllRanges()
    sel?.addRange(range)
    return
  }
  setupCopyBtn.textContent = 'Copiado'
  setupCopyBtn.classList.add('copied')
  setTimeout(() => {
    setupCopyBtn.textContent = 'Copiar comando'
    setupCopyBtn.classList.remove('copied')
  }, 1600)
})

function setError(message) {  if (!message) {
    wakeError.hidden = true
    wakeError.textContent = ''
    return
  }
  wakeError.hidden = false
  wakeError.textContent = message
}

function targetFrameURL() {
  if (controlView) return `${WAKE_BASE_URL}/_wake`
  if (bridgeToken) return `${WAKE_BASE_URL}/_wake/enter?token=${encodeURIComponent(bridgeToken)}`
  return `${WAKE_BASE_URL}/`
}

function renderState(snap) {
  const state = snap?.state || 'stopped'
  currentState = state

  if (state === 'running') {
    wakeStarting = false
    setError('')
    autoCloseDisabled = Boolean(snap?.config?.autoCloseDisabled)
    updateAutoCloseUI(true)
    statusDot.className = 'dot running'
    const timerText = autoCloseDisabled
      ? '∞'
      : fmtCountdown(snap.idleRemainingSeconds)
    statusText.textContent = `⏱ ${timerText}`
    statusPill.title = autoCloseDisabled
      ? `DSH activo (${Number(snap.dshRamMb || 0).toFixed(0)} MB) · Auto-cierre desactivado`
      : `DSH activo (${Number(snap.dshRamMb || 0).toFixed(0)} MB) · Auto-cierre en ${timerText}`
    powerBtn.className = `icon-btn ${controlView ? 'active' : ''}`
    powerBtn.title = controlView ? 'Volver al chat Web UI' : 'Control RAM / Apagar DSH'

    wakeView.hidden = true
    webuiFrame.hidden = false
    const nextUrl = targetFrameURL()
    if (frameLoadedFor !== nextUrl) {
      frameLoadedFor = nextUrl
      webuiFrame.src = nextUrl
    }
    return
  }

  frameLoadedFor = ''
  webuiFrame.hidden = true
  wakeView.hidden = false
  updateAutoCloseUI(false)
  powerBtn.className = 'icon-btn'
  powerBtn.title = 'Iniciar DSH'

  const booting = state === 'starting' || (wakeStarting && state === 'stopped')
  if (booting) {
    statusDot.className = 'dot starting'
    statusText.textContent = 'Iniciando…'
    wakeTitle.textContent = 'Iniciando DeepSeek Harness…'
    wakeDesc.textContent = 'Levantando el motor oficial y tus plugins.'
    startBtn.disabled = true
    startBtn.textContent = 'Iniciando DSH…'
  } else {
    statusDot.className = 'dot stopped'
    statusText.textContent = 'En reposo · 0 MB'
    wakeTitle.textContent = 'DeepSeek Harness en reposo'
    wakeDesc.textContent = '0 MB de RAM en uso. Iniciá el motor a demanda para abrir la Web UI oficial junto a tu página.'
    startBtn.disabled = false
    startBtn.textContent = 'Iniciar DSH'
  }
}

async function poll() {
  const snap = await probeWakeStatus(800)
  if (snap?.state === 'running') {
    if (!bridgeToken) {
      const st = await sendBg({ type: 'dsh-wake', action: 'status' }).catch(() => null)
      if (st?.bridgeToken) bridgeToken = st.bridgeToken
    }
    renderState(snap)
    return
  }

  if (snap?.state === 'stopped' && snap.lastError) {
    wakeStarting = false
    setError(snap.lastError)
  } else if (snap === null && wakeStarting && wakeStartAt > 0 && Date.now() - wakeStartAt > 15000) {
    wakeStarting = false
    setError('No se pudo conectar con dsh-wake (revisá ~/.dsh/dsh-wake.log)')
  }

  renderState(snap)
}

async function handleStart() {
  if (wakeStarting) return
  wakeStarting = true
  wakeStartAt = Date.now()
  controlView = false
  setError('')
  renderState({ state: 'starting' })

  try {
    const reply = await sendBg({ type: 'dsh-wake', action: 'start' })
    if (!reply?.ok) {
      wakeStarting = false
      setError(reply?.error || 'No se pudo iniciar dsh-wake')
      renderState(null)
      void refreshHostStatus()
      return
    }
    if (reply.bridgeToken) bridgeToken = reply.bridgeToken
    await poll()
  } catch (err) {
    wakeStarting = false
    setError(err instanceof Error ? err.message : String(err))
    renderState(null)
    void refreshHostStatus()
  }
}

startBtn.addEventListener('click', () => { void handleStart() })

powerBtn.addEventListener('click', () => {
  if (currentState === 'running') {
    controlView = !controlView
    frameLoadedFor = ''
    void poll()
    return
  }
  void handleStart()
})

webToggleBtn.addEventListener('click', async () => {
  const nextEnabled = !webMeta.enabled
  const meta = await sendBg({ type: 'set-web-consult', enabled: nextEnabled }).catch(() => null)
  if (meta) {
    webMeta = { enabled: Boolean(meta.enabled), title: meta.title || '', url: meta.url || '' }
    updateWebToggleUI()
  }
})

refreshBtn.addEventListener('click', async () => {
  refreshBtn.disabled = true
  const meta = await sendBg({ type: 'refresh-active-page' }).catch(() => null)
  if (meta) {
    webMeta = { enabled: Boolean(meta.enabled), title: meta.title || '', url: meta.url || '' }
    updateWebToggleUI()
  }
  refreshBtn.disabled = false
})

autoCloseBtn.addEventListener('click', async () => {
  if (!bridgeToken) {
    const st = await sendBg({ type: 'dsh-wake', action: 'status' }).catch(() => null)
    if (st?.bridgeToken) bridgeToken = st.bridgeToken
  }
  const nextDisabled = !autoCloseDisabled
  autoCloseBtn.disabled = true
  try {
    const res = await fetch(`${WAKE_BASE_URL}/_wake/api/config`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...(bridgeToken ? { 'X-Wake-Token': bridgeToken } : {}),
      },
      body: JSON.stringify({ autoCloseDisabled: nextDisabled }),
    })
    if (res.ok) {
      const snap = await res.json()
      renderState(snap)
    }
  } finally {
    autoCloseBtn.disabled = false
  }
})

api.runtime.onMessage.addListener((msg) => {
  if (msg?.type === 'active-page-meta') {
    webMeta = { enabled: Boolean(msg.enabled), title: msg.title || '', url: msg.url || '' }
    updateWebToggleUI()
  }
})

void sendBg({ type: 'get-panel-state' }).then((meta) => {
  if (meta) {
    webMeta = { enabled: Boolean(meta.enabled), title: meta.title || '', url: meta.url || '' }
    updateWebToggleUI()
  }
}).catch(() => {})

void poll()
setInterval(() => { void poll() }, 1200)
void refreshHostStatus()
