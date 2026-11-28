export default defineEventHandler(async (event) => {
  const action = getRouterParam(event, 'action')
  if (action !== 'pair' && action !== 'heartbeat' && action !== 'claim') {
    throw createError({ statusCode: 404 })
  }
  const { backendBaseUrl } = useRuntimeConfig(event)
  const authorization = getHeader(event, 'authorization')
  try {
    return await $fetch(new URL('/api/agent/' + action, backendBaseUrl).toString(), {
      method: 'POST', headers: authorization ? { authorization } : undefined,
      body: await readBody(event), timeout: 4000, retry: 0, redirect: 'error',
    })
  } catch (cause) {
    const response = (cause as { response?: { status: number; _data?: { error?: string } } }).response
    throw createError({ statusCode: response?.status ?? 502, message: response?._data?.error ?? 'Pulso no responde' })
  }
})
