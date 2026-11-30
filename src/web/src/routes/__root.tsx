import { createRootRouteWithContext, Outlet } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import Navbar from '../components/Navbar'

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  errorComponent: ({ error }) => <p role="alert" className="p-8">{error.message}</p>,
  component: () => (
    <div className="min-h-screen bg-gray-100 dark:bg-gray-900">
      <Navbar />
      <main className="pt-20">
        <Outlet />
      </main>
    </div>
  ),
})
