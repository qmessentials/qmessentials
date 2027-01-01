import { createFileRoute, Outlet } from '@tanstack/react-router'
import { requirePermission } from '@/lib/permissions'

export const Route = createFileRoute('/products')({
  beforeLoad: ({ context }) => requirePermission(context.queryClient, 'manageProducts'),
  component: () => <Outlet />,
})
