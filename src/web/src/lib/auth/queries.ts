export type Session = { userId: string; roles: string[]; passwordChangeRequired: boolean }

async function getSession(): Promise<Session | null> {
  const apiUrl = new URL(import.meta.env.VITE_API_URL)
  const response = await fetch(`${apiUrl}/session`, { credentials: 'include' })
  if (response.status === 401) return null
  if (!response.ok) throw new Error('Session request failed')
  return response.json()
}

export const sessionQueries = {
  current: () => ({ queryKey: ['session'] as const, queryFn: getSession }),
}
