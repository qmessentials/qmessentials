import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isRedirect } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { hasPermission, requireSession, type Permission } from '../src/lib/permissions.ts'

const cases: { permission: Permission; allowed: string[][]; denied: string[][] }[] = [
  { permission: 'manageUsers', allowed: [['Administrator']], denied: [[], ['Technician'], ['Quality Manager']] },
  { permission: 'viewProduct', allowed: [['Technician'], ['Quality Manager']], denied: [[], ['Administrator']] },
  { permission: 'viewSamples', allowed: [['Technician'], ['Quality Manager']], denied: [[], ['Administrator']] },
  { permission: 'submitTestResult', allowed: [['Technician']], denied: [[], ['Administrator'], ['Quality Manager']] },
  { permission: 'manageSubscriptions', allowed: [[], ['Administrator'], ['Technician']], denied: [] },
  { permission: 'viewIntegrity', allowed: [['Quality Manager']], denied: [[], ['Technician'], ['Administrator']] },
  { permission: 'manageProducts', allowed: [['Quality Manager']], denied: [[], ['Technician'], ['Administrator']] },
  { permission: 'voidSamples', allowed: [['Quality Manager']], denied: [[], ['Technician'], ['Administrator']] },
]

for (const { permission, allowed, denied } of cases) {
  test(permission, () => {
    assert.equal(hasPermission(null, permission), false)
    for (const roles of allowed) assert.equal(hasPermission({ roles }, permission), true, `roles: ${roles}`)
    for (const roles of denied) assert.equal(hasPermission({ roles }, permission), false, `roles: ${roles}`)
  })
}

test('session guard waits for a pending check', async () => {
  let resolveSession!: (session: { userId: string; roles: string[] }) => void
  const session = new Promise<{ userId: string; roles: string[] }>(resolve => { resolveSession = resolve })
  const client = { fetchQuery: () => session } as unknown as QueryClient
  let completed = false
  const check = requireSession(client).then(() => { completed = true })

  await Promise.resolve()
  assert.equal(completed, false)
  assert.equal(hasPermission(undefined, 'viewSamples'), false)

  resolveSession({ userId: 'technician', roles: ['Technician'] })
  await check
  assert.equal(completed, true)
})

test('session guard preserves backend failures as errors', async () => {
  const client = { fetchQuery: () => Promise.reject(new Error('Session request failed')) } as unknown as QueryClient
  await assert.rejects(requireSession(client), /Session request failed/)
})

test('session guard redirects a signed-out user to login', async () => {
  const client = { fetchQuery: () => Promise.resolve(null) } as unknown as QueryClient
  await assert.rejects(requireSession(client), error => isRedirect(error))
})

test('initial-password session cannot use protected features', async () => {
  const session = { userId: 'newuser', roles: ['Administrator', 'Technician'], passwordChangeRequired: true }
  for (const { permission } of cases) assert.equal(hasPermission(session, permission), false, permission)
  const client = { fetchQuery: () => Promise.resolve(session) } as unknown as QueryClient
  await assert.rejects(requireSession(client), error => isRedirect(error) && error.options.to === '/change-password')
})
