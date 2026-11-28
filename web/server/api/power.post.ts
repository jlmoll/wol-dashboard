export default defineEventHandler(async (event) => {
  requirePowerRequest(event)
  const config = useRuntimeConfig(event)
  if (!config.homeLlmBaseUrl || !config.public.remotePcMac) {
    throw createError({ statusCode: 503, statusMessage: 'Control remoto sin configurar' })
  }

  const supplied = getHeader(event, 'authorization')
  const authorization = supplied ?? await readPowerSession(event)
  if (!authorization || !/^Bearer [^\s]{1,512}$/.test(authorization)) {
    throw createError({ statusCode: 401, statusMessage: 'Introduce el token de apagado' })
  }

  const body = await readBody<{ mac?: string; mode?: string }>(event)
  const normalize = (mac: string) => mac.replaceAll('-', ':').toLowerCase()
  if (typeof body?.mac !== 'string' || normalize(body.mac) !== normalize(config.public.remotePcMac)) {
    throw createError({ statusCode: 404, statusMessage: 'Equipo sin apagado remoto' })
  }
  if (body.mode !== 'immediate' && body.mode !== 'idle') {
    throw createError({ statusCode: 400, statusMessage: 'Modo de apagado inválido' })
  }

  let order: Record<string, unknown>
  try {
    order = await $fetch<Record<string, unknown>>(new URL('/shutdown', config.homeLlmBaseUrl).toString(), {
      method: 'POST',
      headers: { authorization },
      body: { mode: body.mode },
      redirect: 'error',
      retry: 0,
      timeout: 5000,
    })
  } catch (error) {
    const status = (error as { response?: { status?: number } }).response?.status
    if (status === 401) {
      if (!supplied) await forgetPowerSession(event)
      throw createError({ statusCode: 401, statusMessage: 'Token de apagado incorrecto o caducado' })
    }
    throw createError({ statusCode: 502, statusMessage: 'La Raspberry no aceptó la orden de apagado' })
  }

  let remembered = !supplied
  if (supplied) {
    try {
      await forgetPowerSession(event)
      await rememberPowerSession(event, authorization)
      remembered = true
    } catch {
      // La orden ya fue aceptada. Se devuelve el resultado aunque falle el guardado.
    }
  }
  setResponseStatus(event, 202)
  return { ...order, remembered }
})
