<script setup lang="ts">
type Device = { id: number; name: string; mac: string }
const devices = ref<Device[]>([]), loading = ref(true), error = ref(''), showForm = ref(false)
const discovered = ref<{ ip: string; mac: string; vendor: string }[]>([]), discovering = ref(false)
const states = ref<Record<number, 'unknown' | 'starting' | 'online' | 'offline'>>({})
const form = reactive({ name: '', mac: '' })
const remotePcMac = useRuntimeConfig().public.remotePcMac
const power = ref<{ device: Device; mode: 'immediate' | 'idle' } | null>(null)
const powerToken = ref('')
const sendingPower = ref(false)
const feedback = ref('')
useHead({ title: 'Pulso · Control remoto' })

function supportsShutdown(mac: string) {
    const normalize = (value: string) => value.replaceAll('-', ':').toLowerCase()
    return !!remotePcMac && normalize(mac) === normalize(remotePcMac)
}

function openPower(device: Device, mode: 'immediate' | 'idle') {
    power.value = { device, mode }
    powerToken.value = ''
    feedback.value = ''
    error.value = ''
}

async function sendPower() {
    if (!power.value || sendingPower.value) return
    const { device, mode } = power.value
    sendingPower.value = true
    error.value = ''
    try {
        await $fetch('/api/power', {
            method: 'POST',
            headers: { Authorization: `Bearer ${powerToken.value.trim()}` },
            body: { mac: device.mac, mode },
        })
        feedback.value = mode === 'immediate'
            ? `Orden de apagado enviada a ${device.name}.`
            : `Apagado programado para ${device.name} tras 10 minutos de inactividad.`
        power.value = null
    } catch (cause: unknown) {
        error.value = (cause as { data?: { statusMessage?: string } }).data?.statusMessage
            ?? 'No se pudo enviar la orden de apagado.'
    } finally {
        powerToken.value = ''
        sendingPower.value = false
    }
}
async function load() { loading.value = true; try { devices.value = await $fetch<Device[]>('/api/devices') } catch { error.value = 'No se pudo conectar con la API.' } finally { loading.value = false } }
async function wake(id: number) {
    states.value[id] = 'starting'
    try {
        await $fetch(`/api/devices/${id}/wake`, { method: 'POST' })
        const device = devices.value.find(item => item.id === id)
        if (!device) return
        for (let attempt = 0; attempt < 30; attempt++) {
            await new Promise(resolve => setTimeout(resolve, 3000))
            const found = await $fetch<{ mac: string }[]>('/api/discover')
            if (found.some(item => item.mac.toLowerCase() === device.mac.toLowerCase())) {
                states.value[id] = 'online'
                return
            }
        }
        states.value[id] = 'offline'
    } catch (cause: any) {
        states.value[id] = 'offline'
        error.value = cause?.data?.error ?? 'No se pudo enviar Wake-on-LAN.'
    }
}
async function add() {
    error.value = ''
    try {
        await $fetch('/api/devices', { method: 'POST', body: form })
        Object.assign(form, { name: '', mac: '' })
        showForm.value = false
        await load()
    } catch (cause: any) {
        console.error('Error guardando dispositivo', cause)
        error.value = cause?.data?.error ?? cause?.statusMessage ?? cause?.message ?? 'No se pudo guardar el dispositivo.'
    }
}
async function remove(id: number) { if (confirm('¿Eliminar este dispositivo?')) { await $fetch(`/api/devices/${id}`, { method: 'DELETE' }); await load() } }
async function discover() { discovering.value = true; error.value = ''; try { discovered.value = await $fetch('/api/discover') } catch (cause: any) { error.value = cause?.data?.error ?? 'No se pudo descubrir la red.' } finally { discovering.value = false } }
function useDiscovered(item: { mac: string }) { form.mac = item.mac; showForm.value = true }
onMounted(load)
</script>
<template>
    <main class="page">
        <header>
            <div>
                <h1>Pulso<span class="brand-dot">.</span></h1>
                <p class="muted">Control remoto de tus equipos</p>
            </div><div class="header-actions"><button class="secondary" :disabled="discovering" @click="discover">{{ discovering ? 'Buscando…' : '⌕ Descubrir' }}</button><button class="primary" @click="showForm = !showForm">＋ Añadir</button></div>
        </header>
        <form v-if="showForm" class="form card" @submit.prevent="add"><input v-model="form.name" placeholder="Nombre"
                required><input v-model="form.mac" placeholder="AA:BB:CC:DD:EE:FF"
                    pattern="^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$"
                title="Formato esperado: AA:BB:CC:DD:EE:FF" required><button class="primary">Guardar</button></form>
        <p v-if="error" class="error" role="alert">{{ error }}</p>
        <p v-if="feedback" class="feedback" role="status">{{ feedback }}</p>
        <form v-if="power" class="form card power-form" @submit.prevent="sendPower">
            <div>
                <h2>{{ power.mode === 'immediate' ? 'Apagar ahora' : 'Apagar tras 10 min de inactividad' }}</h2>
                <p class="muted">{{ power.device.name }}</p>
            </div>
            <label>Token de apagado <input v-model="powerToken" type="password" autocomplete="off" required></label>
            <button class="danger" :disabled="sendingPower">{{ sendingPower ? 'Enviando…' : 'Confirmar apagado' }}</button>
            <button type="button" class="secondary" :disabled="sendingPower" @click="power = null; powerToken = ''">Cancelar</button>
        </form>
        <section v-if="discovered.length" class="discovery card"><h2>Dispositivos encontrados</h2><div v-for="item in discovered" :key="item.mac" class="found"><span><strong>{{ item.ip }}</strong> · {{ item.mac }}<small>{{ item.vendor }}</small></span><button class="secondary" @click="useDiscovered(item)">Usar MAC</button></div></section>
        <section class="grid">
            <article v-for="device in devices" :key="device.id" class="card device">
                <div class="status" :class="states[device.id]"><span />{{ states[device.id] === 'starting' ? 'Iniciando…' : states[device.id] === 'online' ? 'Online' : states[device.id] === 'offline' ? 'No responde' : 'Registrado' }}</div>
                <h2>{{ device.name }}</h2>
                <p class="muted">{{ device.mac }}</p>
                <div class="actions"><button class="wake" @click="wake(device.id)">⚡ Despertar</button><button
                        class="delete" aria-label="Eliminar dispositivo" @click="remove(device.id)">×</button></div>
                <div v-if="supportsShutdown(device.mac)" class="power-actions">
                    <button class="danger" @click="openPower(device, 'immediate')">Apagar ahora</button>
                    <button class="secondary" @click="openPower(device, 'idle')">En 10 min de inactividad</button>
                </div>
            </article>
            <div v-if="!loading && !devices.length" class="empty card">Añade tu primer dispositivo.</div>
        </section>
    </main>
</template>
<style>
:root {
    font-family: system-ui, sans-serif;
    color: #e8edf5;
    background: #0b1020
}

body {
    margin: 0
}

.page {
    max-width: 1100px;
    margin: auto;
    padding: 48px 24px
}

header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 32px
}

.header-actions { display: flex; gap: 10px; }

.brand-dot { color: #6ce8c6; }
.power-actions { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 12px; }
.power-form { align-items: end; }
.power-form h2, .power-form p { margin: 0; }
.power-form label { display: grid; gap: 6px; }
.danger { background: #54283c; color: #ffdbe2; }
.feedback { color: #6ce8c6; }

h1 {
    font-size: clamp(2rem, 5vw, 3.5rem);
    margin: .2rem 0
}

.muted {
    color: #8f9bb1
}

.grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
    gap: 20px
}

.card {
    background: #141b2d;
    border: 1px solid #26314a;
    border-radius: 20px;
    padding: 24px
}

.device {
    min-height: 190px;
    display: flex;
    flex-direction: column
}

.device h2 {
    font-size: 1.5rem;
    margin: 28px 0 8px
}

.status {
    color: #ff8e8e;
    display: flex;
    gap: 8px;
    align-items: center
}

.status.starting { color: #ffd166; }
.status.online { color: #65e6a0; }
.status.offline { color: #ff8e8e; }

.status span {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: currentColor
}

.actions {
    margin-top: auto;
    display: flex;
    gap: 10px
}

button {
    border: 0;
    border-radius: 12px;
    padding: 13px 18px;
    font-weight: 700;
    cursor: pointer
}

button:disabled { opacity: .6; cursor: wait; }
.secondary { background: #26314a; color: #c3cceb; }
.discovery { margin-bottom: 24px; }
.discovery h2 { margin-top: 0; }
.found { display: flex; justify-content: space-between; align-items: center; gap: 16px; padding: 12px 0; border-top: 1px solid #26314a; }
.found small { display: block; color: #8f9bb1; margin-top: 4px; }

.primary {
    background: #7185ff;
    color: white
}

.wake {
    background: #263b67;
    color: #b9c9ff;
    flex: 1
}

.delete {
    background: transparent;
    color: #a6aec0;
    font-size: 1.4rem
}

.form {
    display: flex;
    gap: 12px;
    flex-wrap: wrap;
    margin-bottom: 24px
}

input {
    background: #0e1526;
    border: 1px solid #34405d;
    border-radius: 10px;
    padding: 13px;
    color: white;
    min-width: 160px
}

.error {
    color: #ff8e8e
}

.empty {
    grid-column: 1/-1;
    text-align: center;
    padding: 60px
}
@media (max-width: 560px) {
    header { align-items: flex-start; flex-direction: column; gap: 14px; }
    .grid { grid-template-columns: 1fr; }
}
</style>
