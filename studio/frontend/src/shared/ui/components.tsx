import * as DialogPrimitive from '@radix-ui/react-dialog'
import * as TabsPrimitive from '@radix-ui/react-tabs'
import * as TooltipPrimitive from '@radix-ui/react-tooltip'
import { forwardRef, useId, useRef, type ButtonHTMLAttributes, type HTMLAttributes, type InputHTMLAttributes, type ReactElement, type ReactNode, type SelectHTMLAttributes } from 'react'

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger'
  size?: 'sm' | 'md'
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button({ variant = 'primary', size = 'md', className = '', ...props }, ref) {
  return <button ref={ref} className={`button button--${variant} button--${size} ${className}`.trim()} {...props} />
})

type BadgeProps = HTMLAttributes<HTMLSpanElement> & {
  tone?: 'neutral' | 'accent' | 'success' | 'warning' | 'error'
  dot?: boolean
}

export function Badge({ tone = 'neutral', dot = false, className = '', children, ...props }: BadgeProps) {
  return <span className={`badge badge--${tone} ${className}`.trim()} {...props}>{dot && <span className="badge__dot" aria-hidden="true" />}{children}</span>
}

export function Surface({ className = '', ...props }: HTMLAttributes<HTMLElement>) {
  return <section className={`surface ${className}`.trim()} {...props} />
}

export function Card({ className = '', ...props }: HTMLAttributes<HTMLElement>) {
  return <section className={`card ${className}`.trim()} {...props} />
}

export type TabItem = { value: string; label: ReactNode; content: ReactNode; disabled?: boolean }

type TabsProps = {
  tabs: readonly TabItem[]
  ariaLabel: string
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  className?: string
}

export function Tabs({ tabs, ariaLabel, value, defaultValue, onValueChange, className = '' }: TabsProps) {
  return (
    <TabsPrimitive.Root value={value} defaultValue={defaultValue ?? tabs[0]?.value} onValueChange={onValueChange} className={`tabs ${className}`.trim()}>
      <TabsPrimitive.List className="tabs-list" aria-label={ariaLabel}>
        {tabs.map((tab) => <TabsPrimitive.Trigger key={tab.value} className="tabs-trigger" value={tab.value} disabled={tab.disabled}>{tab.label}</TabsPrimitive.Trigger>)}
      </TabsPrimitive.List>
      {tabs.map((tab) => <TabsPrimitive.Content key={tab.value} className="tabs-content" value={tab.value}>{tab.content}</TabsPrimitive.Content>)}
    </TabsPrimitive.Root>
  )
}

type DialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  onOpenAutoFocus?: (event: Event) => void
  title: ReactNode
  description?: ReactNode
  children: ReactNode
  trigger?: ReactElement
  closeLabel?: string
  className?: string
}

export function Dialog({ open, onOpenChange, onOpenAutoFocus, title, description, children, trigger, closeLabel = 'Close', className = '' }: DialogProps) {
  const generatedId = useId()
  const restoreFocusRef = useRef<HTMLElement | null>(null)

  return <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
    {trigger && <DialogPrimitive.Trigger asChild>{trigger}</DialogPrimitive.Trigger>}
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className="dialog-overlay" />
      <DialogPrimitive.Content
        className={`dialog-content ${className}`.trim()}
        onOpenAutoFocus={(event) => {
          const activeElement = document.activeElement
          restoreFocusRef.current = activeElement instanceof HTMLElement && activeElement !== document.body ? activeElement : null
          onOpenAutoFocus?.(event)
        }}
        onCloseAutoFocus={(event) => {
          if (!restoreFocusRef.current?.isConnected) return
          event.preventDefault()
          restoreFocusRef.current.focus()
        }}
      >
        <div className="dialog-header"><DialogPrimitive.Title className="dialog-title">{title}</DialogPrimitive.Title>
          <DialogPrimitive.Close asChild><button type="button" className="dialog-close" aria-label={closeLabel}>×</button></DialogPrimitive.Close>
        </div>
        {description && <DialogPrimitive.Description id={`${generatedId}-description`} className="dialog-description">{description}</DialogPrimitive.Description>}
        {children}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  </DialogPrimitive.Root>
}

type TooltipProps = {
  content: ReactNode
  children: ReactElement
  side?: TooltipPrimitive.TooltipContentProps['side']
  disabled?: boolean
}

export function Tooltip({ content, children, side = 'top', disabled = false }: TooltipProps) {
  if (disabled) return children
  return <TooltipPrimitive.Provider>
    <TooltipPrimitive.Root><TooltipPrimitive.Trigger asChild>{children}</TooltipPrimitive.Trigger><TooltipPrimitive.Portal>
      <TooltipPrimitive.Content className="tooltip-content" side={side} sideOffset={6}>{content}<TooltipPrimitive.Arrow className="tooltip-arrow" /></TooltipPrimitive.Content>
    </TooltipPrimitive.Portal></TooltipPrimitive.Root>
  </TooltipPrimitive.Provider>
}

type EmptyStateProps = HTMLAttributes<HTMLElement> & {
  title: ReactNode
  description?: ReactNode
  action?: ReactNode
}

export function EmptyState({ title, description, action, className = '', ...props }: EmptyStateProps) {
  return <section className={`empty-state ${className}`.trim()} {...props}><h2>{title}</h2>{description && <p>{description}</p>}{action}</section>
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

type SelectFieldProps = SelectHTMLAttributes<HTMLSelectElement> & { label: string; helperText?: string; error?: string }

export function SelectField({ id, label, helperText, error, children, ...selectProps }: SelectFieldProps) {
  const generatedId = useId()
  const selectId = id ?? `select-${generatedId}`
  const message = error ?? helperText
  const messageId = message ? `${selectId}-message` : undefined
  const describedBy = Array.from(new Set(
    [selectProps['aria-describedby'], messageId].flatMap((ids) => ids?.split(/\s+/).filter(Boolean) ?? []),
  )).join(' ') || undefined

  return (
    <div className="field">
      <label htmlFor={selectId}>{label}</label>
      <select {...selectProps} id={selectId} aria-invalid={error ? true : selectProps['aria-invalid']} aria-describedby={describedBy}>{children}</select>
      {message && <p id={messageId} className={`field-message${error ? ' field-message--error' : ''}`} role={error ? 'alert' : undefined}>{message}</p>}
    </div>
  )
}