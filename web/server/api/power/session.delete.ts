export default defineEventHandler(async (event) => {
  requirePowerRequest(event)
  await forgetPowerSession(event)
  return { remembered: false }
})
