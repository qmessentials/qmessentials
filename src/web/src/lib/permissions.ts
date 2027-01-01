import type { QueryClient } from '@tanstack/react-query'
import { redirect } from '@tanstack/react-router'
import { sessionQueries } from './auth/queries.ts'

export type Permission =
  | 'manageUsers'
  | 'viewProduct'
  | 'viewSamples'
  | 'submitTestResult'
  | 'manageSubscriptions'
  | 'viewIntegrity'
  | 'voidSamples'
  | 'manageProducts'

export function hasPermission(
  session: { roles: readonly string[]; passwordChangeRequired?: boolean } | null | undefined,
  permission: Permission,
): boolean {
  if (!session || session.passwordChangeRequired) return false

  switch (permission) {
    case 'manageUsers':
      return session.roles.includes('Administrator')
    case 'viewProduct':
      return session.roles.includes('Technician') || session.roles.includes('Quality Manager')
    case 'viewSamples':
      return session.roles.includes('Technician') || session.roles.includes('Quality Manager')
    case 'submitTestResult':
      return session.roles.includes('Technician')
    case 'manageSubscriptions':
      // Subscription management has no assigned role yet.
      return true
    case 'viewIntegrity':
    case 'voidSamples':
    case 'manageProducts':
      return session.roles.includes('Quality Manager')
  }
}

export async function requireSession(queryClient: QueryClient) {
  const session = await queryClient.fetchQuery(sessionQueries.current())
  if (!session) throw redirect({ to: '/login' })
  if (session.passwordChangeRequired) throw redirect({ to: '/change-password' })
  return session
}

export async function requirePermission(queryClient: QueryClient, permission: Permission) {
  const session = await requireSession(queryClient)
  if (!hasPermission(session, permission)) {
    throw new Error('You do not have permission to view this page.')
  }
}
