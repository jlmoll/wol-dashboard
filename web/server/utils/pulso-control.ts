import { request } from 'node:http'

export function pulsoControl<T>(path: string, method = 'GET', value?: unknown) {
  const socketPath = useRuntimeConfig().controlSocket
  if (!socketPath) throw createError({ statusCode: 503, statusMessage: 'Control del PC sin configurar' })
  return new Promise<T>((resolve, reject) => {
    const body = value === undefined ? '' : JSON.stringify(value)
    const connection = request({
      socketPath, path, method,
      headers: { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body) },
      signal: AbortSignal.timeout(4000),
    }, async response => {
      try {
        const chunks = []
        for await (const chunk of response) chunks.push(Buffer.from(chunk))
        const data = JSON.parse(Buffer.concat(chunks).toString())
        if ((response.statusCode ?? 500) >= 400) {
          reject(createError({ statusCode: response.statusCode ?? 500, message: data.error }))
          return
        }
        resolve(data as T)
      } catch { reject(createError({ statusCode: 502, statusMessage: 'El servicio de control no respondió' })) }
    })
    connection.once('error', () => reject(createError({ statusCode: 502, statusMessage: 'El servicio de control no respondió' })))
    connection.end(body)
  })
}

export function requirePulsoRequest(event: import('h3').H3Event) {
  const site = getHeader(event, 'sec-fetch-site')
  if (getHeader(event, 'x-pulso-request') !== '1' || (site && site !== 'same-origin' && site !== 'none')) {
    throw createError({ statusCode: 403, statusMessage: 'Petición de control no válida' })
  }
}
