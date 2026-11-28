export default defineEventHandler(async (event) => {
  setHeader(event, 'Cache-Control', 'no-store')
  const { homeLlmBaseUrl } = useRuntimeConfig(event)
  const [pc, queue] = await Promise.all([
    pulsoControl<{ online: boolean | null; linked: boolean; activity: string }>('/presence')
      .catch(() => ({ online: null, linked: false, activity: '' })),
    homeLlmBaseUrl
      ? $fetch<{ running: boolean }>(new URL('/queue/status', homeLlmBaseUrl).toString(),
        { retry: 0, timeout: 1500, redirect: 'error' }).catch(() => null)
      : null,
  ])
  return { ...pc, activity: pc.online ? pc.activity || (queue?.running ? 'Procesando una consulta · Home LLM' : '') : '' }
})
