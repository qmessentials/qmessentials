import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isRedirect } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { hasPermission, requireSession, type Permission } from '../src/lib/permissions.ts'

const cases: { permission: Permission; allowed: string[][]; denied: string[][] }[] = [
  { permission: 'manageUsers', allowed: [['Administrator']], denied: [[], ['Technician'], ['Quality Manager']] },
  { permission: 'viewProduct', allowed: [['Technician'], ['Quality Manager']], denied: [[], ['Administrator']] },
  { permission: 'viewSamples', allowed: [['Technician']], denied: [[], ['Administrator'], ['Quality Manager']] },
  { permission: 'submitTestResult', allowed: [['Technician']], denied: [[], ['Administrator'], ['Quality Manager']] },
  { permission: 'manageSubscriptions', allowed: [[], ['Administrator'], ['Technician']], denied: [] },
]

for (const { permission, allowed, denied } of cases) {
  test(permission, () => {
    assert.equal(hasPermission(null, permission), false)
    for (const roles of allowed) assert.equal(hasPermission({ roles }, permission), true, `roles: ${roles}`)
    for (const roles of denied) assert.equal(hasPermission({ roles }, permission), false, `roles: ${roles}`)
  })
}
test('initial-password session cannot use protected features', async () => {
  const session = { userId: 'newuser', roles: ['Administrator', 'Technician'], passwordChangeRequired: true }
  for (const { permission } of cases) assert.equal(hasPermission(session, permission), false, permission)
  const client = { fetchQuery: () => Promise.resolve(session) } as unknown as QueryClient
  await assert.rejects(requireSession(client), error => isRedirect(error) && error.options.to === '/change-password')
})
