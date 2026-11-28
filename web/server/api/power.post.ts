export default defineEventHandler(async (event) => {
  requirePulsoRequest(event)
  const body = await readBody(event)
  const order = await pulsoControl('/power', 'POST', body)
  setResponseStatus(event, 202)
  return order
})
