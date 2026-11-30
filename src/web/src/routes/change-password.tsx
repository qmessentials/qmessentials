import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { changePassword } from '@/lib/api'
import { sessionQueries } from '@/lib/auth/queries'
import { PasswordField } from '@/components/PasswordField'

export const Route = createFileRoute('/change-password')({ component: ChangePassword })

function ChangePassword() {
  const client = useQueryClient()
  const navigate = useNavigate()
  const session = useQuery(sessionQueries.current())
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const change = useMutation({
    mutationFn: changePassword,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: sessionQueries.current().queryKey })
      await navigate({ to: '/', replace: true })
    },
  })
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (session.data) change.mutate({ userId: session.data.userId, oldPassword: currentPassword, newPassword })
  }
  return <div className="max-w-md mx-auto px-4 py-12 text-gray-900 dark:text-white">
    <h1 className="text-4xl font-bold mb-4">Change password</h1>
    <p className="mb-6">{session.data?.passwordChangeRequired ? 'Set a new password before using your account.' : 'Enter your current password to set a new one.'}</p>
    {session.isPending && <p>Loading session…</p>}
    {session.isError && <p role="alert">Unable to check your session.</p>}
    {!session.isPending && !session.isError && !session.data && <p>Sign in to continue.</p>}
    {session.data && <form onSubmit={submit} className="space-y-4">
      <PasswordField label="Current password" autoComplete="current-password" value={currentPassword} onChange={setCurrentPassword} />
      <PasswordField label="New password" autoComplete="new-password" minLength={12} maxLength={72} value={newPassword} onChange={setNewPassword} />
      <button className="bg-blue-600 text-white px-4 py-2 rounded" disabled={change.isPending}>Change password</button>
      {change.isError && <p role="alert">{change.error.message}</p>}
    </form>}
  </div>
}
