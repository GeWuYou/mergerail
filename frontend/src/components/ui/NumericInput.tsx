import { useState, type ComponentProps } from 'react'
import { Input } from '@gewuyou/gkit-ui'

export interface NumericInputProps extends Omit<ComponentProps<typeof Input>, 'type' | 'value' | 'onChange'> {
  value: number
  onValueChange: (next: number) => void
}

/**
 * Controlled numeric `<Input>` that preserves an empty draft while the user clears
 * and retypes digits (preventing the `Number('') === 0` "030" snap), and restores
 * the committed numeric value on blur if left blank or non-numeric.
 */
export function NumericInput({ value, onValueChange, onFocus, onBlur, ...rest }: NumericInputProps) {
  const [focused, setFocused] = useState(false)
  const [draft, setDraft] = useState(() => String(value))

  const displayValue = focused ? draft : String(value)

  return (
    <Input
      {...rest}
      type="number"
      value={displayValue}
      onFocus={(e) => {
        setFocused(true)
        setDraft(String(value))
        onFocus?.(e)
      }}
      onChange={(e) => {
        const raw = e.target.value
        setDraft(raw)
        if (raw.trim() === '') return
        const parsed = Number(raw)
        if (Number.isFinite(parsed)) {
          onValueChange(parsed)
        }
      }}
      onBlur={(e) => {
        setFocused(false)
        const raw = draft.trim()
        if (raw !== '') {
          const parsed = Number(raw)
          if (Number.isFinite(parsed)) {
            onValueChange(parsed)
            setDraft(String(parsed))
            onBlur?.(e)
            return
          }
        }
        setDraft(String(value))
        onBlur?.(e)
      }}
    />
  )
}
