import assert from 'node:assert/strict'
import { test } from 'node:test'
import React from 'react'
import { renderToString } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import react from '@vitejs/plugin-react'
import { createServer } from 'vite'

test('home and navigation do not show protected content while session is unknown or unavailable', async () => {
  const vite = await createServer({
    configFile: false,
    plugins: [react()],
    resolve: { alias: { '@': new URL('../src', import.meta.url).pathname } },
    server: { middlewareMode: true, hmr: false },
    appType: 'custom',
    logLevel: 'silent',
  })

  try {
    const { Route } = await vite.ssrLoadModule('/src/routes/index.tsx')
    const { default: Navbar } = await vite.ssrLoadModule('/src/components/Navbar.tsx')
    const Home = Route.options.component
    const client = new QueryClient({ defaultOptions: { queries: { retryOnMount: false } } })
    const routeTree = createRootRoute({ component: Navbar })
    const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: ['/'] }) })
    await router.load()

    const renderHome = () => renderToString(React.createElement(
      QueryClientProvider, { client }, React.createElement(Home),
    ))
    const renderNavbar = () => renderToString(React.createElement(
      QueryClientProvider, { client }, React.createElement(RouterProvider, { router }),
    ))

    const pendingHome = renderHome()
    const pendingNavbar = renderNavbar()
    assert.match(pendingHome, /Loading session/)
    assert.doesNotMatch(pendingHome, /Testing|Monitoring|Administration/)
    assert.doesNotMatch(pendingNavbar, /Sign in/)

    const query = client.getQueryCache().build(client, { queryKey: ['session'], queryFn: async () => null })
    query.setState({ status: 'error', error: new Error('backend offline'), errorUpdatedAt: Date.now(), fetchStatus: 'idle' })
    const failedHome = renderHome()
    const failedNavbar = renderNavbar()
    assert.match(failedHome, /Unable to check your session/)
    assert.doesNotMatch(failedHome, /Testing|Monitoring|Administration/)
    assert.match(failedNavbar, /Session unavailable/)
    assert.doesNotMatch(failedNavbar, /Sign in/)

    client.setQueryData(['session'], null)
    assert.match(renderNavbar(), /Sign in/)
  } finally {
    await vite.close()
  }
})
