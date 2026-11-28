export default defineEventHandler(async (event) => {
  requirePulsoRequest(event)
  setHeader(event, 'Cache-Control', 'no-store')
  const pairing = await pulsoControl<{ code: string }>('/pair', 'POST')
  setResponseStatus(event, 201)
  return pairing
})
