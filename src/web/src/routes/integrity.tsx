import { createFileRoute } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { apiUrl } from '@/lib/api'
import { requirePermission } from '@/lib/permissions'

interface Failure {
  Kind: string
  Sequence: number
  SerialNumber: string
  Detail: string
}

interface IntegrityEvent {
  id: number
  incidentId: string
  eventType: string
  occurredAt: string
  serialNumber?: string
  chainSequence?: number
  details: string
}

interface IntegrityResponse {
  status: {
    policy: string
    scanning: boolean
    progress: { Checked: number; Total: number }
    lastScan?: string
    failures: Failure[]
    unresolved: Failure[]
    scanError?: string
  }
  events: IntegrityEvent[]
}

export const Route = createFileRoute('/integrity')({
  beforeLoad: ({ context }) => requirePermission(context.queryClient, 'viewIntegrity'),
  component: IntegrityPage,
})

function IntegrityPage() {
  const client = useQueryClient()
  const [reason, setReason] = useState('')
  const [resolutionReason, setResolutionReason] = useState('')
  const query = useQuery({
    queryKey: ['result-integrity'],
    queryFn: async (): Promise<IntegrityResponse> => {
      const response = await fetch(`${apiUrl}/intake/integrity`, { credentials: 'include' })
      if (!response.ok) throw new Error('Could not load result integrity status')
      return response.json()
    },
    refetchInterval: 30_000,
  })
  const startEpoch = useMutation({
    mutationFn: async () => {
      const response = await fetch(`${apiUrl}/intake/integrity/epochs`, {
        method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ reason }),
      })
      if (!response.ok) throw new Error('Could not start a new chain segment')
    },
    onSuccess: () => { setReason(''); client.invalidateQueries({ queryKey: ['result-integrity'] }) },
  })
  const resolve = useMutation({
    mutationFn: async (incidentId: string) => {
      const response = await fetch(`${apiUrl}/intake/integrity/incidents/${incidentId}/resolve`, {
        method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ reason: resolutionReason }),
      })
      if (!response.ok) throw new Error('The chain must verify before this incident can be resolved')
    },
    onSuccess: () => { setResolutionReason(''); client.invalidateQueries({ queryKey: ['result-integrity'] }) },
  })
  const status = query.data?.status
  const latestEvents = query.data?.events.filter((event, index, events) =>
    events.findIndex(candidate => candidate.incidentId === event.incidentId) === index) ?? []
  return <main className="max-w-5xl mx-auto px-4 py-12 space-y-8 text-gray-900 dark:text-white">
    <h1 className="text-4xl font-bold">Result integrity</h1>
    {query.isPending && <p>Loading integrity status…</p>}
    {query.isError && <p role="alert">{query.error.message}</p>}
    {status && <section className="bg-white dark:bg-gray-800 rounded-xl border p-6 space-y-3">
      <h2 className="text-2xl font-semibold">Chain scan</h2>
      <p>Response policy: {status.policy}</p>
      <p>{status.scanning ? `Scanning: ${status.progress.Checked} of ${status.progress.Total} results` :
        `Last scan: ${status.lastScan ? new Date(status.lastScan).toLocaleString() : 'none'}`}</p>
      {status.scanError && <p role="alert">Scan failed: {status.scanError}</p>}
      <p>{status.failures.length === 0 ? 'No breaks found in the last scan.' :
        `${status.failures.length} break(s) found in the last scan.`}</p>
      <p>{status.unresolved.length} unresolved break(s) affect result entry.</p>
      {status.failures.map((failure, index) => <p key={`${failure.Kind}-${failure.Sequence}-${index}`} role="alert">
        {failure.Kind} at sequence {failure.Sequence || 'unknown'}
        {failure.SerialNumber && `, sample ${failure.SerialNumber}`}: {failure.Detail}
      </p>)}
      {status.unresolved.length > 0 && <form className="space-y-3 border-t pt-4" onSubmit={event => {
        event.preventDefault(); startEpoch.mutate()
      }}>
        <h3 className="font-semibold">Start a new chain segment</h3>
        <p>The broken history stays in the audit record. This action acknowledges all currently unresolved breaks.</p>
        <label className="block">Reason
          <textarea className="block w-full border rounded p-2 text-gray-900" required value={reason}
            onChange={event => setReason(event.target.value)} />
        </label>
        <button className="bg-blue-600 text-white rounded px-4 py-2" disabled={startEpoch.isPending}>Start segment</button>
        {startEpoch.isError && <p role="alert">{startEpoch.error.message}</p>}
      </form>}
    </section>}
    {query.data && <section className="bg-white dark:bg-gray-800 rounded-xl border p-6 space-y-3">
      <h2 className="text-2xl font-semibold">Incident history</h2>
      {query.data.events.length === 0 && <p>No incidents recorded.</p>}
      {query.data.events.map(event => <div key={event.id} className="border-t pt-3">
        <p><strong>{event.eventType}</strong> · {new Date(event.occurredAt).toLocaleString()}</p>
        <p>{event.serialNumber && `Sample ${event.serialNumber} · `}
          {event.chainSequence && `Sequence ${event.chainSequence} · `}{event.details}</p>
      </div>)}
      {latestEvents.some(event => event.eventType === 'detected') && <form className="space-y-3 border-t pt-4"
        onSubmit={event => event.preventDefault()}>
        <p>If authentic rows have been restored, scan and resolve their incidents with a reason.</p>
        <label className="block">Resolution reason
          <textarea className="block w-full border rounded p-2 text-gray-900" required value={resolutionReason}
            onChange={event => setResolutionReason(event.target.value)} />
        </label>
        {latestEvents.filter(event => event.eventType === 'detected').map(event =>
          <button key={event.incidentId} type="button" className="border rounded px-3 py-1 mr-2"
            disabled={!resolutionReason.trim() || resolve.isPending}
            onClick={() => resolve.mutate(event.incidentId)}>
            Resolve {event.serialNumber ? `sample ${event.serialNumber}` : `incident ${event.incidentId.slice(0, 8)}`}
          </button>)}
        {resolve.isError && <p role="alert">{resolve.error.message}</p>}
      </form>}
    </section>}
  </main>
}
