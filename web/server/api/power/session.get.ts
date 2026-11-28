export default defineEventHandler(async (event) => {
  setHeader(event, 'Cache-Control', 'no-store')
  return { remembered: Boolean(await readPowerSession(event)) }
})
