import { useState } from 'react'

type PasswordFieldProps = {
  label: string
  value: string
  onChange: (value: string) => void
  autoComplete: string
  minLength?: number
  maxLength?: number
}

export function PasswordField({ label, value, onChange, autoComplete, minLength, maxLength }: PasswordFieldProps) {
  const [visible, setVisible] = useState(false)

  return <div>
    <label className="block mb-1" htmlFor={autoComplete}>{label}</label>
    <div className="flex items-center gap-2">
      <input
        id={autoComplete}
        className="min-w-0 flex-1 rounded border p-2 text-gray-900"
        type={visible ? 'text' : 'password'}
        autoComplete={autoComplete}
        minLength={minLength}
        maxLength={maxLength}
        required
        value={value}
        onChange={event => onChange(event.target.value)}
      />
      <button type="button" className="rounded border px-3 py-2" aria-label={`${visible ? 'Hide' : 'Show'} ${label.toLowerCase()}`} aria-pressed={visible} onClick={() => setVisible(!visible)}>
        {visible ? 'Hide' : 'Show'}
      </button>
    </div>
  </div>
}
