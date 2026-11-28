import { createHash, randomBytes } from 'node:crypto'
import { mkdir, readFile, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { H3Event } from 'h3'

const name = 'pulso_power'
const lifetime = 30 * 24 * 60 * 60
const options = { path: '/api/power', httpOnly: true, sameSite: 'strict' as const, secure: process.env.NODE_ENV === 'production' }

function sessionPath(event: H3Event, id = getCookie(event, name)) {
  if (!id || !/^[a-f0-9]{64}$/.test(id)) return
  return join(useRuntimeConfig(event).powerSessionDirectory, createHash('sha256').update(id).digest('hex') + '.json')
}

export function requirePowerRequest(event: H3Event) {
  const site = getHeader(event, 'sec-fetch-site')
  if (getHeader(event, 'x-pulso-request') !== '1' || (site && site !== 'same-origin' && site !== 'none')) {
    throw createError({ statusCode: 403, statusMessage: 'Petición de apagado no válida' })
  }
}

export async function readPowerSession(event: H3Event) {
  const path = sessionPath(event)
  if (!path) return
  try {
    const saved = JSON.parse(await readFile(path, 'utf8')) as { authorization: string; expires: number }
    if (saved.expires > Date.now() && /^Bearer [^\s]{1,512}$/.test(saved.authorization)) return saved.authorization
    await rm(path, { force: true })
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw error
  }
}

export async function forgetPowerSession(event: H3Event) {
  const path = sessionPath(event)
  if (path) await rm(path, { force: true })
  deleteCookie(event, name, options)
}

export async function rememberPowerSession(event: H3Event, authorization: string) {
  const id = randomBytes(32).toString('hex')
  const path = sessionPath(event, id)!
  await mkdir(useRuntimeConfig(event).powerSessionDirectory, { recursive: true, mode: 0o700 })
  await writeFile(path, JSON.stringify({ authorization, expires: Date.now() + lifetime * 1000 }), { flag: 'wx', mode: 0o600 })
  setCookie(event, name, id, { ...options, maxAge: lifetime })
}
