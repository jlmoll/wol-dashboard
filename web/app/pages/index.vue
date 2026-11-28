<script setup lang="ts">
type Device = { id: number; name: string; mac: string }
type Found = { ip: string; mac: string; vendor: string }
type Mode = 'idle' | 'immediate'
type Status = 'unknown' | 'online' | 'offline' | 'starting'
const devices = ref<Device[]>([])
const states = ref<Record<number, Status>>({})
const discovered = ref<Found[]>([])
const loading = ref(true)
const scanning = ref(false)
const workerOnline = ref<boolean | null>(null)
const checkingPc = ref(true)
const powerEffect = ref<'shutdown' | 'timer' | null>(null)
const soundEnabled = ref(false)
const showDiscovery = ref(false)
const adding = ref(false)
const saving = ref(false)
const notice = ref('')
const error = ref('')
const form = reactive({ name: '', mac: '' })
const power = ref<{ device: Device; mode: Mode } | null>(null)
const powerDialog = ref<HTMLDialogElement>()
const token = ref('')
const sending = ref(false)
const powerError = ref('')
const remembered = ref(false)
const checkingSession = ref(false)
const powerHeaders = { 'x-pulso-request': '1' }
const remoteMac = useRuntimeConfig().public.remotePcMac
const normalize = (value: string) => value.replaceAll('-', ':').toLowerCase()
const remote = computed(() => devices.value.find(device => remoteMac && normalize(device.mac) === normalize(remoteMac)))
const others = computed(() => devices.value.filter(device => device.id !== remote.value?.id))
const statusLabels = { unknown: 'Sin comprobar', online: 'En línea', offline: 'Sin respuesta', starting: 'Arrancando' }
const remoteStatus = computed<Status>(() => {
    if (!remote.value) return 'unknown'
    const network = states.value[remote.value.id]
    if (workerOnline.value === true || network === 'online') return 'online'
    if (network === 'starting') return 'starting'
    return network === 'offline' && workerOnline.value === false ? 'offline' : 'unknown'
})
const remoteStatusLabel = computed(() => {
    if (remoteStatus.value === 'offline') return 'Sin señal'
    if (remoteStatus.value === 'unknown' && checkingPc.value) return 'Comprobando'
    return statusLabels[remoteStatus.value]
})
const stateWord = computed(() => ({
    online: 'Encendido',
    offline: 'Apagado',
    starting: 'Arrancando',
    unknown: 'Sin confirmar',
})[remoteStatus.value])
const pause = (ms: number) => new Promise(resolve => setTimeout(resolve, ms))
let active = true
let currentScan: Promise<Found[]> | undefined
let lastScanAt = 0
let nextPresenceCheck: ReturnType<typeof setTimeout> | undefined
let clearEffect: ReturnType<typeof setTimeout> | undefined
let audio: AudioContext | undefined
useHead({ title: 'Pulso · Control remoto', meta: [{ name: 'theme-color', content: '#101315' }] })

function message(cause: unknown, fallback: string) {
    const data = (cause as { data?: { error?: string; statusMessage?: string } } | null)?.data
    return data?.error ?? data?.statusMessage ?? fallback
}

const tones = {
    enable: [392, 588, 784],
    boot: [174, 261, 392, 587],
    timer: [440, 440, 660],
    shutdown: [587, 392, 196, 98],
}

function prepareSound() {
    if (!soundEnabled.value || typeof AudioContext === 'undefined') return
    try {
        audio ??= new AudioContext()
        if (audio.state === 'suspended') void audio.resume().catch(() => {})
    } catch { /* Sound is optional. */ }
}

function playSound(effect: keyof typeof tones) {
    if (!soundEnabled.value || !audio) return
    const context = audio
    for (const [index, frequency] of tones[effect].entries()) {
        const start = context.currentTime + index * .075
        const oscillator = context.createOscillator()
        const volume = context.createGain()
        oscillator.type = effect === 'shutdown' ? 'triangle' : 'sine'
        oscillator.frequency.setValueAtTime(frequency, start)
        volume.gain.setValueAtTime(.001, start)
        volume.gain.exponentialRampToValueAtTime(.07, start + .025)
        volume.gain.exponentialRampToValueAtTime(.001, start + .19)
        oscillator.connect(volume).connect(context.destination)
        oscillator.start(start)
        oscillator.stop(start + .2)
    }
}

function toggleSound() {
    soundEnabled.value = !soundEnabled.value
    try { localStorage.setItem('pulso-sound', soundEnabled.value ? 'on' : 'off') } catch { /* Private storage may be unavailable. */ }
    prepareSound()
    playSound('enable')
}

async function load() {
    loading.value = true
    try { devices.value = await $fetch<Device[]>('/api/devices') }
    catch { error.value = 'No se pudo cargar la lista de equipos.' }
    finally { loading.value = false }
}

function scan() {
    if (!currentScan) {
        lastScanAt = Date.now()
        currentScan = $fetch<Found[]>('/api/discover', { timeout: 12000, retry: 0 }).then(found => {
            const seen = new Set(found.map(item => normalize(item.mac)))
            for (const device of devices.value) {
                const online = seen.has(normalize(device.mac))
                if (online || states.value[device.id] !== 'starting') {
                    states.value[device.id] = online ? 'online' : 'offline'
                }
            }
            return found
        }).catch(cause => {
            const id = remote.value?.id
            if (id !== undefined && states.value[id] !== 'starting') states.value[id] = 'unknown'
            throw cause
        }).finally(() => { currentScan = undefined })
    }
    return currentScan
}

async function inspect(discovery = false) {
    if (scanning.value) return
    scanning.value = true
    error.value = ''
    try {
        const found = await scan()
        if (discovery) {
            discovered.value = found
            showDiscovery.value = true
        }
    } catch { error.value = 'No se pudo comprobar la red local.' }
    finally { scanning.value = false }
}

async function refreshPresence() {
    const id = remote.value?.id
    if (id !== undefined) {
        const previous = workerOnline.value
        try {
            workerOnline.value = (await $fetch<{ online: boolean | null }>('/api/presence', { timeout: 3500, retry: 0 })).online
        } catch { workerOnline.value = null }
        if (workerOnline.value !== true && (previous === true || Date.now() - lastScanAt >= 20000)) {
            if (previous === true && states.value[id] === 'online') {
                states.value[id] = 'unknown'
                checkingPc.value = true
            }
            await scan().catch(() => {})
        }
    }
    checkingPc.value = false
    if (active) nextPresenceCheck = setTimeout(refreshPresence, 5000)
}

function showWake(device: Device) {
    const isRemote = device.id === remote.value?.id
    const status = isRemote ? remoteStatus.value : states.value[device.id] ?? 'unknown'
    if (isRemote && checkingPc.value && status === 'unknown') return false
    return status !== 'online' && !(status === 'unknown' && scanning.value)
}

async function wake(device: Device) {
    if (!showWake(device) || states.value[device.id] === 'starting') return
    prepareSound()
    playSound('boot')
    const previous = states.value[device.id] ?? 'unknown'
    states.value[device.id] = 'starting'
    error.value = ''
    notice.value = ''
    try { await $fetch('/api/devices/' + device.id + '/wake', { method: 'POST', retry: 0 }) }
    catch (cause) {
        states.value[device.id] = previous
        error.value = message(cause, 'No se pudo enviar Wake-on-LAN.')
        return
    }

    notice.value = 'Wake-on-LAN enviado a ' + device.name + '.'
    for (let attempt = 0; active && attempt < 15; attempt++) {
        await pause(5000)
        if (!active) return
        if (device.id === remote.value?.id && workerOnline.value === true) {
            states.value[device.id] = 'online'
            notice.value = device.name + ' ya responde en la red.'
            return
        }
        try {
            const found = await scan()
            if (found.some(item => normalize(item.mac) === normalize(device.mac))) {
                notice.value = device.name + ' ya responde en la red.'
                return
            }
        } catch { /* Keep waiting while the PC boots. */ }
    }
    states.value[device.id] = 'unknown'
    notice.value = 'Se envió Wake-on-LAN, pero no se pudo confirmar que ' + device.name + ' arrancara.'
}

async function add() {
    if (saving.value) return
    saving.value = true
    error.value = ''
    try {
        await $fetch('/api/devices', { method: 'POST', body: form })
        Object.assign(form, { name: '', mac: '' })
        adding.value = false
        await load()
    } catch (cause) { error.value = message(cause, 'No se pudo guardar el equipo.') }
    finally { saving.value = false }
}

async function remove(device: Device) {
    if (!confirm('¿Quitar ' + device.name + ' de Pulso?')) return
    error.value = ''
    try { await $fetch('/api/devices/' + device.id, { method: 'DELETE' }); await load() }
    catch (cause) { error.value = message(cause, 'No se pudo quitar el equipo.') }
}

function useFound(item: Found) {
    form.mac = item.mac
    adding.value = true
}

async function refreshPowerSession() {
    checkingSession.value = true
    try { remembered.value = (await $fetch<{ remembered: boolean }>('/api/power/session')).remembered }
    catch { remembered.value = false }
    finally { checkingSession.value = false }
}

async function forgetPowerToken() {
    checkingSession.value = true
    powerError.value = ''
    try {
        await $fetch('/api/power/session', { method: 'DELETE', headers: powerHeaders })
        remembered.value = false
    } catch (cause) { powerError.value = message(cause, 'No se pudo olvidar el token.') }
    finally { checkingSession.value = false }
}

async function openPower(device: Device, mode: Mode) {
    if (workerOnline.value !== true) return
    power.value = { device, mode }
    token.value = ''
    powerError.value = ''
    void refreshPowerSession()
    await nextTick()
    powerDialog.value?.showModal()
}

function closePower() {
    if (sending.value) return
    powerDialog.value?.close()
}

function clearPower() {
    power.value = null
    token.value = ''
    powerError.value = ''
}

async function sendPower() {
    if (!power.value || sending.value || checkingSession.value || (!remembered.value && !token.value.trim())) return
    prepareSound()
    const { device, mode } = power.value
    sending.value = true
    powerError.value = ''
    try {
        const order = await $fetch<{ mode: string; delay_ms: number; remembered: boolean }>('/api/power', {
            method: 'POST', retry: 0,
            headers: remembered.value ? powerHeaders : { ...powerHeaders, Authorization: 'Bearer ' + token.value.trim() },
            body: { mac: device.mac, mode },
        })
        remembered.value = order.remembered
        notice.value = order.mode === 'immediate'
            ? 'Orden de apagado aceptada para ' + device.name + '.'
            : order.mode === 'idle'
                ? 'Temporizador aceptado para ' + device.name + ' · ' + Math.round(order.delay_ms / 60000) + ' min.'
                : 'Ya hay una orden de apagado pendiente para ' + device.name + '.'
        if (order.mode === 'immediate' || order.mode === 'idle') {
            clearTimeout(clearEffect)
            powerEffect.value = order.mode === 'immediate' ? 'shutdown' : 'timer'
            playSound(powerEffect.value)
            clearEffect = setTimeout(() => { powerEffect.value = null }, 2200)
        }
        powerDialog.value?.close()
    } catch (cause) {
        if ((cause as { statusCode?: number }).statusCode === 401) remembered.value = false
        powerError.value = message(cause, 'No se pudo enviar la orden de apagado.')
    }
    finally { token.value = ''; sending.value = false }
}

onMounted(async () => {
    try { soundEnabled.value = localStorage.getItem('pulso-sound') === 'on' } catch { /* Private storage may be unavailable. */ }
    await load()
    if (!active) return
    if (devices.value.length) void inspect()
    void refreshPresence()
})
onUnmounted(() => {
    active = false
    clearTimeout(nextPresenceCheck)
    clearTimeout(clearEffect)
    if (audio) void audio.close().catch(() => {})
})
</script>

<template>
    <main class="shell">
        <header class="masthead">
            <a class="brand" href="/" aria-label="Pulso, inicio"><span class="brand-mark" aria-hidden="true"><i /><i /><i /></span>Pulso<span class="brand-point">.</span></a>
            <div class="mast-tools">
                <button class="quiet scan" :disabled="scanning" @click="inspect()"><span class="refresh" :class="{ spinning: scanning }" aria-hidden="true">↻</span>{{ scanning ? 'Comprobando' : 'Comprobar red' }}</button>
                <button class="quiet sound" :aria-pressed="soundEnabled" :title="soundEnabled ? 'Silenciar efectos' : 'Activar efectos de sonido'" aria-label="Efectos de sonido" @click="toggleSound"><span aria-hidden="true">◖<i />))</span></button>
            </div>
        </header>

        <p v-if="error" class="banner error" role="alert">{{ error }}</p>
        <p v-if="notice" class="banner" role="status">{{ notice }}</p>
        <p v-if="loading && !devices.length" class="banner" role="status">Cargando equipos…</p>

        <section v-if="remote" class="console" aria-label="Control remoto principal">
            <div class="machine" :data-status="remoteStatus" :data-effect="powerEffect">
                <div class="machine-bar">
                    <span class="status" :class="remoteStatus" role="status"><i />{{ remoteStatusLabel }}</span>
                    <span class="machine-mac">{{ remote.mac }}</span>
                </div>
                <div class="machine-copy">
                    <h1>{{ remote.name }}</h1>
                    <p :key="remoteStatus" class="state-word">{{ stateWord }}</p>
                </div>
                <div class="art" aria-hidden="true">
                    <span class="orbit outer" /><span class="orbit inner" /><span class="orbit cross" />
                    <span class="energy-field" /><span class="power-wave" /><span class="power-flash" />
                    <div class="tower">
                        <span class="tower-top" /><span class="tower-side" />
                        <span class="tower-face"><i class="indicator" /><b class="fan" /><b class="fan" /><b class="fan" /><i class="vent" /></span>
                    </div>
                </div>
            </div>

            <div class="controls">
                <button v-if="showWake(remote)" class="command command-wake" :disabled="remoteStatus === 'starting'" @click="wake(remote)">
                    <span class="command-icon" aria-hidden="true">⏻</span>
                    <span><strong>{{ remoteStatus === 'starting' ? 'Arrancando…' : 'Encender' }}</strong><small>Wake-on-LAN</small></span>
                    <span class="arrow" aria-hidden="true">↗</span>
                </button>
                <button v-if="remoteStatus === 'online'" class="command command-timer" :disabled="!workerOnline" @click="openPower(remote, 'idle')">
                    <span class="command-icon clock" aria-hidden="true" />
                    <span><strong>Programar apagado</strong><small>Tras 10 min de inactividad</small></span>
                    <span class="arrow" aria-hidden="true">›</span>
                </button>
                <button v-if="remoteStatus === 'online'" class="command command-stop" :disabled="!workerOnline" @click="openPower(remote, 'immediate')">
                    <span class="command-icon stop" aria-hidden="true" />
                    <span><strong>Apagar ahora</strong><small>{{ workerOnline ? 'Requiere confirmación' : 'Daemon sin conexión' }}</small></span>
                    <span class="arrow" aria-hidden="true">›</span>
                </button>
            </div>
        </section>

        <section class="inventory" aria-labelledby="inventory-title">
            <div class="section-header">
                <h2 id="inventory-title">{{ remote ? 'Otros equipos' : 'Equipos' }}</h2>
                <div class="tools">
                    <button class="quiet" :disabled="scanning" @click="inspect(true)">Descubrir</button>
                    <button class="outline" :aria-expanded="adding" @click="adding = !adding">{{ adding ? 'Cerrar' : '+ Añadir' }}</button>
                </div>
            </div>
            <form v-if="adding" class="add-form" @submit.prevent="add">
                <label>Nombre<input v-model="form.name" placeholder="Mi equipo" required></label>
                <label>Dirección MAC<input v-model="form.mac" placeholder="AA:BB:CC:DD:EE:FF" pattern="^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$" required></label>
                <button class="outline" :disabled="saving">{{ saving ? 'Guardando…' : 'Guardar equipo' }}</button>
            </form>
            <div v-if="showDiscovery" class="discovery">
                <div class="section-header"><h3>Equipos encontrados</h3><button class="quiet" @click="showDiscovery = false">Cerrar</button></div>
                <p v-if="!discovered.length" class="empty">Ningún equipo ha respondido en la red local.</p>
                <div v-for="item in discovered" :key="item.mac" class="row">
                    <div><strong>{{ item.ip }}</strong><small>{{ item.mac }}<template v-if="item.vendor"> · {{ item.vendor }}</template></small></div>
                    <button class="outline" @click="useFound(item)">Usar MAC</button>
                </div>
            </div>
            <div v-for="device in others" :key="device.id" class="row device">
                <div><strong>{{ device.name }}</strong><small>{{ device.mac }} · {{ statusLabels[states[device.id] ?? 'unknown'] }}</small></div>
                <div class="tools">
                    <button v-if="showWake(device)" class="outline" :disabled="states[device.id] === 'starting'" @click="wake(device)">{{ states[device.id] === 'starting' ? 'Arrancando…' : 'Encender' }}</button>
                    <button class="quiet remove" :aria-label="'Quitar ' + device.name" @click="remove(device)">×</button>
                </div>
            </div>
            <p v-if="!loading && !others.length" class="empty">{{ remote ? 'Puedes añadir otros equipos para encenderlos por Wake-on-LAN.' : 'Añade un equipo por su MAC o búscalo en la red local.' }}</p>
            <details v-if="remote" class="management">
                <summary>Gestionar {{ remote.name }}</summary>
                <button class="quiet" @click="remove(remote)">Quitar de Pulso</button>
            </details>
        </section>

        <dialog ref="powerDialog" class="power-sheet" aria-labelledby="power-title" @close="clearPower" @cancel="sending && $event.preventDefault()">
            <form v-if="power" class="sheet" @submit.prevent="sendPower">
                <div class="sheet-handle" aria-hidden="true" />
                <h2 id="power-title" tabindex="-1" autofocus>{{ power.mode === 'immediate' ? 'Apagar ahora' : 'Programar apagado' }}</h2>
                <p>{{ power.device.name }} · {{ power.mode === 'immediate' ? 'Windows recibirá la orden en cuanto el daemon la recoja.' : 'Windows esperará 10 minutos de inactividad y a que termine la cola.' }}</p>
                <p v-if="checkingSession" role="status">Comprobando el token guardado…</p>
                <div v-else-if="remembered" class="remembered">
                    <span>✓ Token recordado</span>
                    <button type="button" class="quiet" :disabled="sending" @click="forgetPowerToken">Olvidar</button>
                </div>
                <label v-else>Token de apagado<input v-model="token" type="password" autocomplete="off" autocapitalize="off" spellcheck="false" required></label>
                <p v-if="powerError" class="inline-error" role="alert">{{ powerError }}</p>
                <div class="sheet-actions">
                    <button type="button" class="outline" :disabled="sending" @click="closePower">Cancelar</button>
                    <button class="confirm" :class="{ destructive: power.mode === 'immediate' }" :disabled="sending || checkingSession || (!remembered && !token.trim())">{{ sending ? 'Enviando…' : power.mode === 'immediate' ? 'Confirmar apagado' : 'Activar temporizador' }}</button>
                </div>
            </form>
        </dialog>
    </main>
</template>

<style>
@font-face { font-family: Oxanium; src:url('/fonts/Oxanium.ttf') format('truetype'); font-weight:200 800; font-display:swap; }
@font-face { font-family:'Space Grotesk'; src:url('/fonts/SpaceGrotesk.ttf') format('truetype'); font-weight:300 700; font-display:swap; }
:root{color-scheme:dark;--base:#101315;--panel:#181c1f;--stroke:#353d3d;--muted:#aab5b0;--ink:#f1f5eb;--lime:#dbfc78;--red:#ffb5b4;font-family:"Space Grotesk","Segoe UI",system-ui,sans-serif;background:var(--base);color:var(--ink)}
*,*::before,*::after{box-sizing:border-box}
body{margin:0;min-width:290px;background:radial-gradient(ellipse at 90% -10%,#293421 0%,transparent 42%),var(--base)}
button,input{font:inherit}
button{cursor:pointer;min-height:44px}
button:disabled{cursor:default;opacity:.56}
:focus-visible{outline:2px solid var(--lime);outline-offset:4px}
.shell{width:min(100%,74rem);margin:auto;padding:0 16px 56px}
.masthead{display:flex;justify-content:space-between;align-items:center;gap:12px;min-height:76px}
.brand{font-size:1.72rem;line-height:1;font-weight:850;letter-spacing:-.085em;text-decoration:none;display:flex;align-items:center;color:var(--ink)}
.brand-point{color:var(--lime)}
.brand-mark{width:35px;height:35px;display:flex;align-items:center;justify-content:center;gap:3px;margin-right:10px;background:var(--lime);border-radius:10px;transform:rotate(-7deg)}
.brand-mark i{display:block;width:3px;height:11px;background:#273218;border-radius:2px}
.brand-mark i:nth-child(2){height:19px}.brand-mark i:nth-child(3){height:7px}
.quiet,.outline{border:1px solid transparent;border-radius:10px;background:transparent;color:var(--muted);padding:0 10px;font-size:.83rem;font-weight:650;white-space:nowrap}
.outline{border-color:var(--stroke);color:var(--ink)}
.quiet:hover,.outline:hover{color:var(--ink);background:#242b2b}
.scan{padding:0 0 0 8px}.refresh{font-size:1.28rem;vertical-align:-.1em;margin-right:5px}
.console{display:grid;gap:8px}
.machine{isolation:isolate;container-type:inline-size;position:relative;min-height:328px;overflow:hidden;border:1px solid #414e38;border-radius:25px;padding:16px 16px 23px;display:flex;flex-direction:column;justify-content:space-between;background:radial-gradient(ellipse at 77% 52%,#374a27 0%,#202b20 43%,#171d18 78%);box-shadow:inset 0 1px 0 #ffffff12}
.machine::before{content:"";position:absolute;z-index:-2;inset:0;background:linear-gradient(#c5e78d12 1px,transparent 1px),linear-gradient(90deg,#c5e78d12 1px,transparent 1px);background-size:25px 25px;mask-image:linear-gradient(145deg,transparent 4%,black 76%)}
.machine::after{content:"";position:absolute;inset:0;z-index:-1;background:linear-gradient(0deg,#111812e8,transparent 45%)}
.machine-bar{display:flex;gap:10px;align-items:center;justify-content:space-between}
.status,.machine-mac{color:#c4cec0;font-size:.70rem;font-weight:650;white-space:nowrap}
.status{background:#151c16bc;border:1px solid #71806266;border-radius:999px;padding:7px 10px;display:inline-flex;align-items:center;gap:7px}
.status i{width:7px;height:7px;background:currentColor;border-radius:50%}.status.online{color:var(--lime)}.status.starting{color:#ffe19b}.status.offline{color:#c6c4ba}
.machine-mac{font-family:ui-monospace,monospace;letter-spacing:.02em}
.machine-copy{z-index:2;max-width:100%;text-shadow:0 2px 14px #11180c}
.machine-copy h1{margin:0;font-size:clamp(2rem,12cqi,5.45rem);line-height:.96;letter-spacing:-.072em;overflow-wrap:anywhere}
.machine-copy p{margin:10px 0 0;color:#c4d2bb;font-size:.93rem}
.art{position:absolute;inset:37px 0 29px;pointer-events:none;z-index:-1}
.orbit{position:absolute;left:62%;top:49%;width:205px;aspect-ratio:1;border:1px solid #bde77942;border-radius:50%;transform:translate(-50%,-50%)}
.orbit.inner{width:155px;border-style:dashed}.orbit.cross{width:257px;border-color:#bde77922;box-shadow:0 0 40px #b4fb6010 inset}
.machine[data-status="starting"] .orbit.inner{animation:radar 2s ease-out infinite}
@keyframes radar{0%{opacity:.95;scale:.8;transform-origin:0 0}100%{opacity:0;scale:1.43;transform-origin:0 0}}
.tower{position:absolute;left:62%;top:46%;width:75px;height:140px;transform:translate(-50%,-50%) rotate(-9deg);filter:drop-shadow(12px 14px 11px #121b10bd)}
.tower-face,.tower-side,.tower-top{position:absolute;display:block;border:1px solid #839563}
.tower-face{inset:0;border-radius:8px 4px 4px 8px;background:linear-gradient(95deg,#33432b,#222d20);display:grid;justify-items:center;align-content:center;gap:6px;box-shadow:inset 4px 0 #d3ff6e18,inset 0 0 12px #b5f97517}
.tower-top{left:6px;top:-12px;width:73px;height:22px;transform:skewX(-39deg);background:#526540;border-radius:6px}
.tower-side{left:71px;top:1px;width:21px;height:134px;transform:skewY(-36deg);transform-origin:top left;background:repeating-linear-gradient(0deg,#293921 0 3px,#3e5034 3px 4px);border-radius:4px}
.fan{display:block;width:29px;aspect-ratio:1;border-radius:50%;border:2px solid #abc86c;background:radial-gradient(circle,#deff88 0 10%,#263723 12% 28%,transparent 31%),conic-gradient(from 40deg,#263422 0 13%,#718b4a 13% 21%,#243721 21% 46%,#718b4a 46% 55%,#233421 55% 79%,#718b4a 79% 88%,#263422 88%);box-shadow:0 0 8px #d6fb7952}
.indicator{width:5px;height:5px;border-radius:50%;background:#a1b26d;justify-self:end;margin-right:12px}
.machine[data-status="online"] .indicator,.machine[data-status="starting"] .indicator{background:#dfff81;box-shadow:0 0 8px 2px #dfff81}
.vent{width:23px;height:3px;border-radius:4px;background:#84946580;margin-top:1px}
.controls{display:grid;gap:8px}
.command{width:100%;min-height:69px;display:grid;grid-template-columns:35px minmax(0,1fr) 23px;align-items:center;gap:12px;text-align:left;padding:10px 14px;border-radius:17px;border:1px solid var(--stroke);color:var(--ink);background:var(--panel);transition:transform .18s,background .18s}
.command:not(:disabled):active{transform:scale(.98)}
.command strong,.command small{display:block}.command strong{font-size:1.03rem;font-weight:780;letter-spacing:-.02em}.command small{margin-top:3px;font-size:.76rem;color:var(--muted)}
.command-wake{background:linear-gradient(112deg,#e8ff9c,var(--lime) 62%,#c6ed64);color:#1b2810;border-color:#e8ffad;box-shadow:inset 0 1px 0 #ffffff8c,0 5px 22px #bdf35319}.command-wake small{color:#435729}.command-wake:hover{background:#edffa9}
.command-timer:hover{background:#252e27}.command-stop:hover{background:#322325}
.command-stop strong,.command-stop .arrow{color:var(--red)}
.command-icon{width:32px;height:32px;display:grid;place-items:center;border-radius:8px;background:#0002;font-size:1.34rem;position:relative}
.clock::before{content:"";width:17px;height:17px;border:1.75px solid #d9e6d4;border-radius:50%}
.clock::after{content:"";position:absolute;width:5px;height:6px;left:15px;top:10px;border-left:1.5px solid #d9e6d4;border-bottom:1.5px solid #d9e6d4}
.stop::before{content:"";width:13px;height:13px;border:2px solid var(--red);border-radius:3px}
.arrow{text-align:center;font-size:1.35rem}
.inventory{margin-top:30px}.section-header{display:flex;align-items:center;justify-content:space-between;gap:7px;flex-wrap:wrap}
h2,h3{margin:0;letter-spacing:-.055em}.inventory h2{font-size:1.37rem}.inventory h3{font-size:1rem}
.tools{display:flex;gap:4px;align-items:center}
.empty{color:var(--muted);font-size:.86rem;margin:9px 0 0;padding:14px 0;border-top:1px solid var(--stroke)}
.add-form,.discovery{margin-top:10px;padding:14px;border:1px solid var(--stroke);border-radius:14px;background:var(--panel)}
.add-form{display:grid;gap:10px}
.row{display:flex;justify-content:space-between;align-items:center;gap:10px;padding:11px 0;border-top:1px solid var(--stroke)}
.device{margin-top:8px}.row strong,.row small{display:block;overflow-wrap:anywhere}.row small{margin-top:4px;color:var(--muted);font-size:.72rem}
.remove{font-size:1.4rem;min-width:44px}
.management{color:var(--muted);font-size:.8rem;margin-top:13px}
.management summary{display:list-item;cursor:pointer;width:fit-content;padding:9px 0}
.management button{margin-top:4px;color:var(--red)}
label{display:grid;gap:7px;font-size:.83rem;font-weight:650}
input{width:100%;min-height:47px;padding:10px 12px;border:1px solid #49574a;border-radius:10px;color:var(--ink);background:#101612;font-size:1rem}
.banner{margin:0 0 12px;padding:11px 14px;border:1px solid #45573c;border-radius:11px;background:#222d20;color:#e0f1cf;font-size:.88rem}
.error,.inline-error{color:var(--red)}.error{border-color:#784849;background:#352327}
.power-sheet{position:fixed;inset:auto 0 0;width:min(100%,460px);max-width:none;max-height:calc(100dvh - 12px);overflow:auto;margin:0 auto;padding:0;border:1px solid #576356;border-radius:25px 25px 0 0;background:#1c231e;color:var(--ink);box-shadow:0 -12px 95px #0009}
.power-sheet::backdrop{background:#090b0bd1;backdrop-filter:blur(5px)}
.sheet{padding:12px 18px max(22px,env(safe-area-inset-bottom));display:grid;gap:14px}
.sheet-handle{width:36px;height:4px;border-radius:20px;margin:0 auto 3px;background:#788477}
.sheet h2{font-size:1.75rem}.sheet h2:focus{outline:none}.sheet p{margin:0;color:var(--muted);font-size:.88rem;line-height:1.45}.sheet p.inline-error{color:var(--red)}
.sheet-actions{display:grid;grid-template-columns:auto 1fr;gap:8px}
.confirm{background:var(--lime);color:#202717;border:0;border-radius:10px;padding:8px 12px;font-weight:750;font-size:.88rem}
.confirm.destructive{background:#ffb5b4;color:#361919}
@media(min-width:540px){
  .shell{padding-inline:24px}.masthead{min-height:88px}.machine{min-height:365px;padding:23px}.orbit{width:242px}.orbit.inner{width:186px}.orbit.cross{width:300px}
  .tower{transform:translate(-50%,-50%) rotate(-9deg) scale(1.18)}
  .power-sheet{inset:0;margin:auto;border-radius:24px}.sheet{padding:22px}.sheet-handle{display:none}
  .add-form{grid-template-columns:1fr 1fr auto;align-items:end}
}
@media(min-width:820px){
  .shell{padding-inline:32px}.masthead{min-height:100px}.console{grid-template-columns:minmax(0,1.6fr) minmax(0,.95fr);gap:12px}.machine{min-height:400px;padding:24px 28px}
  .controls{grid-auto-rows:1fr;gap:12px}.controls:has(.command-wake){grid-template-rows:1.25fr 1fr 1fr}.command{padding:16px 20px;grid-template-columns:41px minmax(0,1fr) 20px;gap:12px}.command strong{font-size:1.23rem}.command small{font-size:.83rem}
  .command-icon{width:36px;height:36px}.clock::after{left:17px;top:12px}.inventory{margin-top:38px}
  .art{inset:24px 0 62px}.orbit{left:72%;width:250px}.orbit.inner{width:188px}.orbit.cross{width:312px}.tower{left:72%;transform:translate(-50%,-50%) rotate(-9deg) scale(1.31)}
}
/* Las capas del efecto comparten centro con la torre y no alteran el layout. */
.art { --core-x: 62%; }
.energy-field, .power-wave, .power-flash {
  position: absolute;
  opacity: 0;
  pointer-events: none;
}
.energy-field {
  width: 235px;
  aspect-ratio: 1;
  top: 48%; left: var(--core-x);
  translate: -50% -50%;
  background: conic-gradient(from 0deg, transparent 63%, #dafd7824 90%, #eaff9c8a);
  mask-image: radial-gradient(circle, #000 25%, transparent 71%);
  border-radius: 50%;
}
.power-wave {
  width: 225px;
  aspect-ratio: 1;
  top: 48%; left: var(--core-x);
  translate: -50% -50%;
  border: 1px solid #e9ffa2;
  border-radius: 50%;
  box-shadow: 0 0 17px #dfff83, inset 0 0 18px #dfff83;
}
.power-flash {
  inset: -45px 0;
  background: linear-gradient(0deg, transparent 37%, #d9ff8d08 48%, #eeffb641 50%, #d9ff8d08 52%, transparent 63%);
}
.machine[data-status="starting"] .energy-field { animation: charge-radar 1.9s linear infinite; }
.machine[data-status="starting"] .power-wave { animation: ignition-wave 1.9s ease-out infinite; }
.machine[data-status="starting"] .fan { animation: spin-up .35s linear infinite; }
.machine[data-status="starting"] .power-flash { animation: startup-sweep 1.8s ease-in-out infinite; }
.machine[data-effect="shutdown"] .power-wave {
  border-color: #ffaba7;
  box-shadow: 0 0 27px #ff9e93, inset 0 0 22px #ffb1a4;
  animation: shutdown-wave 1.55s cubic-bezier(.2,.8,.3,1) both;
}
.machine[data-effect="shutdown"] .tower { animation: power-down 1.8s ease-in-out both; }
.machine[data-effect="shutdown"] .power-flash { animation: terminal-flash 1.35s ease-out both; }
.machine[data-effect="timer"] .power-wave {
  border-color: #ffd58a;
  box-shadow: 0 0 20px #ffd58a, inset 0 0 18px #ffd58a;
  animation: ignition-wave 1s ease-out 2;
}
@keyframes charge-radar { from { opacity: .85; rotate: 0deg; } to { opacity: .85; rotate: 360deg; } }
@keyframes ignition-wave { 0% { opacity: .85; scale: .28; } 74%,100% { opacity: 0; scale: 1.37; } }
@keyframes spin-up { to { rotate: 360deg; } }
@keyframes startup-sweep { 0% { opacity:0; translate:0 -65%; } 25% { opacity:1; } 80%,100% { opacity:0; translate:0 65%; } }
@keyframes shutdown-wave { 0% { opacity:0; scale:1.5; } 25% { opacity:1; } 72%,100% { opacity:0; scale:.12; } }
@keyframes power-down { 0%,100% { opacity:1; } 26% { filter:brightness(1.6) hue-rotate(305deg); } 56%,74% { opacity:.24; filter:brightness(.55) saturate(.2); } }
@keyframes terminal-flash { 0% { opacity:0; scale:1 1; } 38% { opacity:.8; scale:1 .075; } 65%,100% { opacity:0; scale:.05 .015; } }
@media(min-width:820px) {
  .art { --core-x: 72%; }
  .controls:not(:has(.command-timer)) { grid-template-rows:none; grid-auto-rows:auto; align-content:center; }
}
.mast-tools { display:flex; align-items:center; gap:5px; }
.sound { min-width:44px; padding:0 5px; text-align:center; font-family:ui-monospace,monospace; }
.sound span { position:relative; display:inline-block; font-size:.91rem; }
.sound i { position:absolute; top:50%; left:0; width:100%; border-top:1px solid currentColor; rotate:-42deg; }
.sound[aria-pressed="true"] { background:#d0f57317; color:var(--lime); }
.sound[aria-pressed="true"] i { display:none; }
.refresh { display:inline-block; }
.refresh.spinning { animation:spin-up 1s linear infinite; }
.masthead { animation:arrival .6s ease-out both; }
.machine { animation:machine-entry .85s cubic-bezier(.16,1,.3,1) both; }
.machine::before { animation:grid-entry 1.15s .15s ease-out both; }
.machine-copy { animation:arrival .72s .18s cubic-bezier(.16,1,.3,1) both; }
.tower-face { animation:boot-glass 1.4s .2s both; }
.command { animation:arrival .68s cubic-bezier(.16,1,.3,1) both; }
.command:nth-child(1) { animation-delay:.22s; }
.command:nth-child(2) { animation-delay:.31s; }
.command:nth-child(3) { animation-delay:.40s; }
.command .arrow { transition:translate .2s ease; }
.command:not(:disabled):hover .arrow { translate:3px 0; }
.inventory { animation:arrival .65s .39s ease-out both; }
.banner,.discovery,.add-form { animation:arrival .34s ease-out both; }
.status.online i { animation:signal 2.6s ease-out infinite; }
.power-sheet[open] { animation:sheet-entry .42s cubic-bezier(.16,1,.3,1) both; }
.power-sheet[open]::backdrop { animation:appear .3s ease-out both; }
.sheet-actions button { transition:background .2s,translate .2s; }
.sheet-actions button:not(:disabled):active { translate:0 2px; }
@keyframes arrival { from { opacity:0;translate:0 14px } to { opacity:1;translate:0 0 } }
@keyframes machine-entry { from { opacity:0;clip-path:inset(6% 3% 12% 3% round 25px);translate:0 17px } to { opacity:1;clip-path:inset(0 round 25px);translate:0 0 } }
@keyframes grid-entry { from { opacity:0;scale:1.12 } to { opacity:1;scale:1 } }
@keyframes boot-glass { 0% { filter:brightness(.68) } 48% { filter:brightness(1.3) } 100% { filter:brightness(1) } }
@keyframes sheet-entry { from { opacity:0;translate:0 45px } to { opacity:1;translate:0 0 } }
@keyframes appear { from { opacity:0 } to { opacity:1 } }
@keyframes signal { 0%,50% { box-shadow:0 0 0 0 #dfff8255 } 85%,100% { box-shadow:0 0 0 6px #dfff8200 } }
.brand,.machine-copy h1,.state-word,.sheet h2 { font-family:Oxanium,"Space Grotesk",system-ui,sans-serif; }
.brand { letter-spacing:-.065em; }
.machine-copy h1 { letter-spacing:-.055em; font-size:clamp(1.9rem,11.7cqi,5.25rem); }
.machine-copy .state-word {
  margin:10px 0 0;
  color:#c4cdc3;
  font-size:clamp(1rem,6.6cqi,2.9rem);
  line-height:1.14;
  text-transform:uppercase;
  font-weight:790;
  letter-spacing:.04em;
}
.state-word { animation:state-reveal .66s cubic-bezier(.16,1,.3,1) both; }
.machine[data-status="online"] {
  border-color:#82994b;
  background:radial-gradient(ellipse at 70% 44%,#52652c 1%,#26371f 40%,#171e18 78%);
  box-shadow:inset 0 1px 0 #d9ff8552,0 15px 44px #a7f36713;
}
.machine[data-status="online"] .state-word { color:var(--lime); text-shadow:0 0 27px #d8ff717a; }
.machine[data-status="online"]:not([data-effect]) .tower { animation:chassis-hover 4.3s ease-in-out infinite; }
.machine[data-status="online"] .orbit.outer {
  border-color:#d9fc7e75;
  box-shadow:0 0 28px #dcff781f,inset 0 0 20px #dcff781f;
}
.machine[data-status="online"] .art::after {
  content:"";
  position:absolute;
  top:81%;
  left:var(--core-x);
  width:124px;
  height:20px;
  translate:-50% 0;
  border-radius:50%;
  background:#d9ff7b88;
  filter:blur(16px);
  animation:halo-breathe 4.3s ease-in-out infinite;
}
@keyframes state-reveal {
  from { opacity:0;filter:blur(7px);translate:0 9px; }
  to { opacity:1;filter:blur(0);translate:0 0; }
}
@keyframes chassis-hover { 0%,100% { translate:0 0; } 50% { translate:0 -7px; } }
@keyframes halo-breathe { 0%,100% { opacity:.52;scale:1 1; } 50% { opacity:.84;scale:1.18 1.25; } }
.machine[data-status="online"] .fan { animation:spin-up 1.05s linear infinite; }
.machine[data-status="online"] .fan:nth-of-type(2) { animation-duration:1.23s; animation-direction:reverse; }
.machine[data-status="online"] .fan:nth-of-type(3) { animation-duration:.91s; }
.machine[data-status="offline"] {
  border-color:#3e4144;
  background:radial-gradient(ellipse at 77% 52%,#272e34,#1d2226 47%,#171a1d 78%);
}
.machine[data-status="offline"] .art { filter:grayscale(.95) brightness(.62); }
.machine[data-status="offline"] .indicator { background:#363d40; box-shadow:none; }
.machine[data-status="offline"] .state-word { color:#ffbb9a; text-shadow:0 0 27px #f38b5d3d; }
.machine[data-status="offline"] .orbit.outer { border-color:#a2907847; }
.machine[data-status="starting"] .state-word { color:#ffe198; }
.remembered { display:flex;align-items:center;justify-content:space-between;gap:10px;color:#e3f6ce;font-size:.89rem; }
@media(prefers-reduced-motion:reduce){*,*::before,*::after{transition:none!important;animation:none!important}}
</style>
