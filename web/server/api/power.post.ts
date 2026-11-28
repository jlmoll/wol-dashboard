export default defineEventHandler(async (event) => {
  const site = getHeader(event, 'sec-fetch-site')
  if (getHeader(event, 'x-pulso-request') !== '1' || (site && site !== 'same-origin' && site !== 'none')) {
    throw createError({ statusCode: 403, statusMessage: 'Petición de apagado no válida' })
  }

  const config = useRuntimeConfig(event)
  if (!config.homeLlmBaseUrl || !config.public.remotePcMac) {
    throw createError({ statusCode: 503, statusMessage: 'Control remoto sin configurar' })
  }

  const body = await readBody<{ mac?: string; mode?: string }>(event)
  const normalize = (mac: string) => mac.replaceAll('-', ':').toLowerCase()
  if (typeof body?.mac !== 'string' || normalize(body.mac) !== normalize(config.public.remotePcMac)) {
    throw createError({ statusCode: 404, statusMessage: 'Equipo sin apagado remoto' })
  }
  if (body.mode !== 'immediate' && body.mode !== 'idle') {
    throw createError({ statusCode: 400, statusMessage: 'Modo de apagado inválido' })
  }

  const token = config.homeLlmShutdownToken
  if (!config.homeLlmShutdownSocket && !/^[^\s]{1,512}$/.test(token)) {
    throw createError({ statusCode: 503, statusMessage: 'Apagado remoto sin configurar en Pulso' })
  }

  try {
    const order = config.homeLlmShutdownSocket
      ? await sendLocalShutdown(config.homeLlmShutdownSocket, body.mode)
      : await $fetch(new URL('/shutdown', config.homeLlmBaseUrl).toString(), {
      method: 'POST',
      headers: { authorization: 'Bearer ' + token },
      body: { mode: body.mode },
      redirect: 'error',
      retry: 0,
      timeout: 5000,
    })
    setResponseStatus(event, 202)
    return order
  } catch (error) {
    const status = (error as { response?: { status?: number } }).response?.status
    if (status === 401) throw createError({ statusCode: 502, statusMessage: 'La credencial de apagado de Pulso ha cambiado' })
    throw createError({ statusCode: 502, statusMessage: 'La Raspberry no aceptó la orden de apagado' })
  }
})
