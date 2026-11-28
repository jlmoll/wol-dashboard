import { request } from 'node:http'

export function sendLocalShutdown(socketPath: string, mode: 'immediate' | 'idle') {
  return new Promise<unknown>((resolve, reject) => {
    const body = JSON.stringify({ mode })
    const connection = request({
      socketPath,
      path: '/shutdown',
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body) },
      signal: AbortSignal.timeout(5000),
    }, async (response) => {
      try {
        if (response.statusCode !== 202) throw new Error('Orden rechazada')
        let data = ''
        for await (const chunk of response) data += chunk.toString()
        resolve(JSON.parse(data))
      } catch (error) { reject(error) }
    })
    connection.once('error', reject)
    connection.end(body)
  })
}
