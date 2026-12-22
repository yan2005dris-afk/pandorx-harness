import { useId, type ButtonHTMLAttributes, type HTMLAttributes, type InputHTMLAttributes, type SelectHTMLAttributes } from 'react'

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: 'primary' | 'secondary' }

export function Button({ variant = 'primary', className = '', ...props }: ButtonProps) {
  return <button className={`button button--${variant} ${className}`.trim()} {...props} />
}

export function Surface({ className = '', ...props }: HTMLAttributes<HTMLElement>) {
  return <section className={`surface ${className}`.trim()} {...props} />
}

type FieldProps = InputHTMLAttributes<HTMLInputElement> & { label: string; helperText?: string; error?: string }

export function Field({ id, label, helperText, error, ...inputProps }: FieldProps) {
  const generatedId = useId()
  const inputId = id ?? `field-${generatedId}`
  const message = error ?? helperText
  const messageId = message ? `${inputId}-message` : undefined
  const describedBy = Array.from(new Set(
    [inputProps['aria-describedby'], messageId].flatMap((ids) => ids?.split(/\s+/).filter(Boolean) ?? []),
  )).join(' ') || undefined

  return (
    <div className="field">
      <label htmlFor={inputId}>{label}</label>
      <input {...inputProps} id={inputId} aria-invalid={error ? true : inputProps['aria-invalid']} aria-describedby={describedBy} />
      {message && <p id={messageId} className={`field-message${error ? ' field-message--error' : ''}`} role={error ? 'alert' : undefined}>{message}</p>}
    </div>
  )
}

type SelectFieldProps = SelectHTMLAttributes<HTMLSelectElement> & { label: string; helperText?: string }

export function SelectField({ id, label, helperText, children, ...selectProps }: SelectFieldProps) {
  const generatedId = useId()
  const selectId = id ?? `select-${generatedId}`
  const messageId = helperText ? `${selectId}-message` : undefined

  return (
    <div className="field">
      <label htmlFor={selectId}>{label}</label>
      <select {...selectProps} id={selectId} aria-describedby={messageId}>{children}</select>
      {helperText && <p id={messageId} className="field-message">{helperText}</p>}
    </div>
  )
}