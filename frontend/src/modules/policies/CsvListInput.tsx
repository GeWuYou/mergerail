import { useCallback, useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { Input } from '@gewuyou/gkit-ui'
import { csvToList } from './policyHelpers'

interface CsvListInputProps {
  id: string
  values: readonly string[]
  disabled?: boolean
  placeholder?: string
  className?: string
  onChangeValues: (next: string[]) => void
}

function stringListsEqual(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((item, idx) => item === b[idx])
}

/**
 * Controlled CSV list input that preserves raw draft text while typing (so trailing commas
 * and spaces are never stripped mid-edit) and parses/commits on blur, Enter, or form submit.
 */
export function CsvListInput({ id, values, disabled, placeholder, className, onChangeValues }: CsvListInputProps) {
  const serialized = values.join(', ')
  const [draft, setDraft] = useState(serialized)
  const [prevSerialized, setPrevSerialized] = useState(serialized)
  const [focused, setFocused] = useState(false)
  const draftRef = useRef(draft)
  const valuesRef = useRef(values)
  const inputRef = useRef<HTMLInputElement | null>(null)
  const onChangeRef = useRef(onChangeValues)

  useEffect(() => {
    draftRef.current = draft
  }, [draft])

  useEffect(() => {
    valuesRef.current = values
  }, [values])

  useEffect(() => {
    onChangeRef.current = onChangeValues
  }, [onChangeValues])

  if (serialized !== prevSerialized) {
    setPrevSerialized(serialized)
    if (!focused) {
      setDraft(serialized)
    }
  }

  const commit = useCallback((raw: string) => {
    const parsed = csvToList(raw)
    const normalized = parsed.join(', ')
    draftRef.current = normalized
    setDraft(normalized)
    setPrevSerialized(normalized)
    if (!stringListsEqual(parsed, valuesRef.current)) {
      onChangeRef.current(parsed)
    }
  }, [])

  useEffect(() => {
    const form = inputRef.current?.form
    if (!form) return
    const handleFormSubmit = () => {
      if (draftRef.current !== valuesRef.current.join(', ')) {
        flushSync(() => {
          commit(draftRef.current)
        })
      }
    }
    form.addEventListener('submit', handleFormSubmit, true)
    return () => form.removeEventListener('submit', handleFormSubmit, true)
  }, [commit])

  return (
    <Input
      ref={inputRef}
      id={id}
      disabled={disabled}
      value={draft}
      placeholder={placeholder}
      className={className}
      onFocus={() => setFocused(true)}
      onChange={(e) => {
        const nextRaw = e.target.value
        draftRef.current = nextRaw
        setDraft(nextRaw)
        const parsed = csvToList(nextRaw)
        if (!stringListsEqual(parsed, valuesRef.current)) {
          valuesRef.current = parsed
          onChangeRef.current(parsed)
        }
      }}
      onBlur={() => {
        setFocused(false)
        commit(draftRef.current)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Enter') {
          commit(draftRef.current)
        }
      }}
    />
  )
}
