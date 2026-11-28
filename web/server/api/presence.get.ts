export default defineEventHandler(async (event) => {
  const { homeLlmBaseUrl } = useRuntimeConfig(event)
  setHeader(event, 'Cache-Control', 'no-store')
  if (homeLlmBaseUrl) {
    try {
      const presence = await $fetch<{ online: boolean }>(new URL('/worker/presence', homeLlmBaseUrl).toString(), {
        retry: 0,
        timeout: 2500,
        redirect: 'error',
      })
      if (typeof presence.online === 'boolean') return presence
    } catch { /* The browser can still use the LAN scan. */ }
  }
  return { online: null }
})
