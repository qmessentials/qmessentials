import { createFileRoute, Outlet } from '@tanstack/react-router'
import { requirePermission } from '@/lib/permissions'

export const Route = createFileRoute('/monitoring/subscriptions')({
  beforeLoad: ({ context }) => requirePermission(context.queryClient, 'manageSubscriptions'),
  component: () => <Outlet />,
})
