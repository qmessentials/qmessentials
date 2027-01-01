import type { SerialCheck } from '@/lib/configuration/types.ts'

export function SerialCheckResult({ check }: { check: SerialCheck | undefined }) {
  if (!check) return null
  if (!check.valid) return <p role="status" className="text-sm text-red-600">{check.error}</p>
  const values = Object.entries(check.metadata ?? {})
  return (
    <p role="status" className="text-sm text-green-700 dark:text-green-400">
      {values.length === 0
        ? 'This serial number can be registered.'
        : `Parses as ${values.map(([name, value]) => `${name}: ${String(value)}`).join(', ')}`}
    </p>
  )
}
