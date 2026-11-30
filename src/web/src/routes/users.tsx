import { createFileRoute } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { requirePermission } from '@/lib/permissions'
import { sessionQueries } from '@/lib/auth/queries'
import { adminUserKeys, adminUserQueries } from '@/lib/admin/queries.ts'
import { adminUserMutations } from '@/lib/admin/mutations.ts'
import { roles, type User } from '@/lib/admin/types.ts'
import { PasswordField } from '@/components/PasswordField'

export const Route = createFileRoute('/users')({
  beforeLoad: ({ context }) => requirePermission(context.queryClient, 'manageUsers'),
  component: UsersPage,
})

function UsersPage() {
  const client = useQueryClient()
  const users = useQuery(adminUserQueries.all())
  const session = useQuery(sessionQueries.current())
  const [userId, setUserId] = useState('')
  const [password, setPassword] = useState('')
  const [selectedRoles, setSelectedRoles] = useState<string[]>([])
  const [resetUserId, setResetUserId] = useState<string | null>(null)
  const [temporaryPassword, setTemporaryPassword] = useState('')
  const [resetSuccessUserId, setResetSuccessUserId] = useState<string | null>(null)
  const create = useMutation({
    ...adminUserMutations.create(),
    onSuccess: () => { setUserId(''); setPassword(''); setSelectedRoles([]); client.invalidateQueries({queryKey: adminUserKeys.all}) },
  })
  const updateRoles = useMutation({
    ...adminUserMutations.setRoles(),
    onSuccess: () => { client.invalidateQueries({queryKey: adminUserKeys.all}); client.invalidateQueries({queryKey: sessionQueries.current().queryKey}) },
  })
  const updateDisabled = useMutation({
    ...adminUserMutations.setDisabled(),
    onSuccess: () => { client.invalidateQueries({queryKey: adminUserKeys.all}); client.invalidateQueries({queryKey: sessionQueries.current().queryKey}) },
  })
  const resetPassword = useMutation({
    ...adminUserMutations.resetPassword(),
    onSuccess: (_, input) => {
      setResetSuccessUserId(input.userId)
      setResetUserId(null)
      setTemporaryPassword('')
    },
  })
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    create.mutate({userId, password, roles: selectedRoles})
  }
  return <div className="max-w-5xl mx-auto px-4 py-12 space-y-8 text-gray-900 dark:text-white">
    <h1 className="text-4xl font-bold">Users</h1>
    <form onSubmit={submit} className="bg-white dark:bg-gray-800 rounded-xl border p-6 space-y-4">
      <h2 className="text-2xl font-semibold">Create user</h2>
      <div className="flex flex-wrap gap-4">
        <label>User ID <input className="block border rounded p-2 text-gray-900" required minLength={3} maxLength={64} value={userId} onChange={event => setUserId(event.target.value)} /></label>
        <label>One-time initial password <input className="block border rounded p-2 text-gray-900" type="text" required minLength={12} maxLength={72} value={password} onChange={event => setPassword(event.target.value)} /></label>
      </div>
      <fieldset><legend>Roles</legend><div className="flex flex-wrap gap-4">{roles.map(role => <label key={role}><input type="checkbox" checked={selectedRoles.includes(role)} onChange={event => setSelectedRoles(event.target.checked ? [...selectedRoles, role] : selectedRoles.filter(value => value !== role))} /> {role}</label>)}</div></fieldset>
      <button className="bg-blue-600 text-white px-4 py-2 rounded" disabled={create.isPending}>Create user</button>
      {create.isError && <p role="alert">{create.error.message}</p>}
    </form>
    <section className="bg-white dark:bg-gray-800 rounded-xl border p-6 space-y-4">
      <h2 className="text-2xl font-semibold">Accounts</h2>
      {users.isLoading && <p>Loading users…</p>}
      {users.isError && <p role="alert">{users.error.message}</p>}
      {updateRoles.isError && <p role="alert">{updateRoles.error.message}</p>}
      {updateDisabled.isError && <p role="alert">{updateDisabled.error.message}</p>}
      {users.data?.map((account: User) => <div key={account.userId} className="border-t py-4 flex flex-wrap gap-4 items-center justify-between">
        <div><strong>{account.userId}</strong> <span>{account.disabled ? '(disabled)' : '(active)'}</span></div>
        <div className="flex flex-wrap gap-4">{roles.map(role => <label key={role}><input type="checkbox" checked={account.roles.includes(role)} disabled={updateRoles.isPending || updateDisabled.isPending} onChange={event => updateRoles.mutate({userId: account.userId, roles: event.target.checked ? [...account.roles, role] : account.roles.filter(value => value !== role)})} /> {role}</label>)}</div>
        <div className="flex gap-2">
          <button type="button" className="border rounded px-3 py-1" disabled={updateRoles.isPending || updateDisabled.isPending} onClick={() => updateDisabled.mutate({userId: account.userId, disabled: !account.disabled})}>{account.disabled ? 'Enable' : 'Disable'}</button>
          {account.userId !== session.data?.userId && <button type="button" className="border rounded px-3 py-1" disabled={resetPassword.isPending} onClick={() => { setResetUserId(account.userId); setTemporaryPassword(''); setResetSuccessUserId(null); resetPassword.reset() }}>Reset password</button>}
        </div>
        {resetUserId === account.userId && <form className="w-full max-w-md space-y-3" onSubmit={event => { event.preventDefault(); resetPassword.mutate({ userId: account.userId, password: temporaryPassword }) }}>
          <p>Set a one-time password for {account.userId} and copy it before issuing the reset. Their current password and sessions will stop working.</p>
          <PasswordField label="Temporary password" autoComplete="new-password" minLength={12} maxLength={72} value={temporaryPassword} onChange={setTemporaryPassword} />
          <div className="flex gap-2">
            <button className="bg-blue-600 text-white rounded px-3 py-1" disabled={resetPassword.isPending}>Issue reset</button>
            <button type="button" className="border rounded px-3 py-1" disabled={resetPassword.isPending} onClick={() => { setResetUserId(null); setTemporaryPassword('') }}>Cancel</button>
          </div>
          {resetPassword.isError && <p role="alert">{resetPassword.error.message}</p>}
        </form>}
        {resetSuccessUserId === account.userId && <p className="w-full" role="status">Password reset for {account.userId}. Give them the temporary password securely.</p>}
      </div>)}
    </section>
  </div>
}
