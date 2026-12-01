import { createFileRoute, Outlet } from '@tanstack/react-router'
import { requirePermission } from '@/lib/permissions'

export const Route = createFileRoute('/testing/samples')({
  beforeLoad: ({ context }) => requirePermission(context.queryClient, 'viewSamples'),
  component: () => <Outlet />,
})
