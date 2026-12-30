import type { ReactNode } from 'react'

/**
 * Inline 16px icons with no dependencies. They inherit the text color and are
 * always decorative: the surrounding label carries the accessible name.
 */
function IconBase({ children }: { children: ReactNode }) {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {children}
    </svg>
  )
}

export function IconOverview() {
  return (
    <IconBase>
      <rect x="2" y="2" width="5" height="5" rx="1.2" />
      <rect x="9" y="2" width="5" height="5" rx="1.2" />
      <rect x="2" y="9" width="5" height="5" rx="1.2" />
      <rect x="9" y="9" width="5" height="5" rx="1.2" />
    </IconBase>
  )
}

export function IconTasks() {
  return (
    <IconBase>
      <rect x="2" y="2" width="3.2" height="12" rx="1" />
      <rect x="6.4" y="2" width="3.2" height="8" rx="1" />
      <rect x="10.8" y="2" width="3.2" height="10" rx="1" />
    </IconBase>
  )
}

export function IconEvents() {
  return (
    <IconBase>
      <path d="M1.5 8h3l2-4.5 3 9 2-4.5h3" />
    </IconBase>
  )
}

export function IconChat() {
  return (
    <IconBase>
      <path d="M2 3.25a1.75 1.75 0 0 1 1.75-1.75h8.5A1.75 1.75 0 0 1 14 3.25v5.5a1.75 1.75 0 0 1-1.75 1.75H7l-3.5 3v-3H3.75A1.75 1.75 0 0 1 2 8.75v-5.5Z" />
      <path d="M5 5.5h6M5 7.75h4" />
    </IconBase>
  )
}

export function IconProviders() {
  return (
    <IconBase>
      <path d="M5.5 1.5v3M10.5 1.5v3" />
      <path d="M4 4.5h8v2.75a4 4 0 0 1-8 0V4.5Z" />
      <path d="M8 11.25v3.25" />
    </IconBase>
  )
}

export function IconCapabilities() {
  return (
    <IconBase>
      <path d="M6 1.5 7.1 4.4 10 5.5 7.1 6.6 6 9.5 4.9 6.6 2 5.5 4.9 4.4 6 1.5Z" />
      <path d="M12 9l.65 1.85L14.5 11.5l-1.85.65L12 14l-.65-1.85L9.5 11.5l1.85-.65L12 9Z" />
    </IconBase>
  )
}

export function IconSettings() {
  return (
    <IconBase>
      <circle cx="8" cy="8" r="2.1" />
      <path d="M6.78 1.72 9.22 1.72 8.9 3.59 10.48 4.25 11.58 2.69 13.31 4.42 11.75 5.52 12.41 7.1 14.28 6.78 14.28 9.22 12.41 8.9 11.75 10.48 13.31 11.58 11.58 13.31 10.48 11.75 8.9 12.41 9.22 14.28 6.78 14.28 7.1 12.41 5.52 11.75 4.42 13.31 2.69 11.58 4.25 10.48 3.59 8.9 1.72 9.22 1.72 6.78 3.59 7.1 4.25 5.52 2.69 4.42 4.42 2.69 5.52 4.25 7.1 3.59 6.78 1.72Z" />
    </IconBase>
  )
}

export function IconClose() {
  return (
    <IconBase>
      <path d="M4 4l8 8M12 4l-8 8" />
    </IconBase>
  )
}

export function IconSidebarCollapse() {
  return (
    <IconBase>
      <rect x="1.75" y="2.25" width="12.5" height="11.5" rx="1.5" />
      <path d="M5.5 2.5v11M9.5 6l-2 2 2 2" />
    </IconBase>
  )
}

export function IconSidebarExpand() {
  return (
    <IconBase>
      <rect x="1.75" y="2.25" width="12.5" height="11.5" rx="1.5" />
      <path d="M5.5 2.5v11M8 6l2 2-2 2" />
    </IconBase>
  )
}
