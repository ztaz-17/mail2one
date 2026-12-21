import type { ReactNode } from 'react'

// Иконки интерфейса: тонкие штрихи, размер задаётся, цвет берётся из currentColor.
// Отдельный набор, чтобы не тянуть внешнюю библиотеку и не нарушать политику лицензий.

export type IconName =
  | 'mail'
  | 'mail-open'
  | 'reply'
  | 'compose'
  | 'inbox'
  | 'circle'
  | 'star'
  | 'send'
  | 'file'
  | 'trash'
  | 'alert'
  | 'folder'
  | 'search'
  | 'sun'
  | 'moon'
  | 'monitor'
  | 'menu'
  | 'paperclip'
  | 'chevron-right'
  | 'chevron-down'
  | 'chevron-up'
  | 'refresh'
  | 'settings'
  | 'journal'
  | 'logout'
  | 'download'
  | 'edit'
  | 'x'
  | 'filter'
  | 'tag'
  | 'check'
  | 'calendar'
  | 'help'
  | 'code'
  | 'text'
  | 'headers'
  | 'cloud'

interface IconProps {
  name: IconName
  size?: number
  className?: string
  /** Заливка для звезды: выбранное состояние. */
  filled?: boolean
}

const SHAPES: Record<IconName, ReactNode> = {
  mail: (
    <>
      <rect x="3" y="5" width="18" height="14" rx="2.5" />
      <path d="m3.6 6.7 8.4 6 8.4-6" />
    </>
  ),
  'mail-open': (
    <>
      <path d="M3 20V8.5L12 3l9 5.5V20" />
      <path d="m3 8.5 9 6 9-6" />
      <path d="M5 20h14" />
    </>
  ),
  reply: (
    <>
      <path d="m10 8-6 4 6 4" />
      <path d="M4 12h8a7 7 0 0 1 7 7" />
    </>
  ),
  compose: (
    <>
      <path d="M4 20h16" />
      <path d="M14.5 4.5 19 9l-8.2 8.2H6.5v-4.3L14.5 4.5Z" />
      <path d="m13 6 4 4" />
    </>
  ),
  inbox: (
    <>
      <path d="M4 13 6.5 5h11L20 13v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-5Z" />
      <path d="M4 13h4l1.5 2.5h5L16 13h4" />
    </>
  ),
  circle: <circle cx="12" cy="12" r="7.5" />,
  star: (
    <polygon
      points="12 3.2 14.9 9.1 21.4 10.1 16.7 14.7 17.8 21.1 12 18.1 6.2 21.1 7.3 14.7 2.6 10.1 9.1 9.1"
      fill="none"
    />
  ),
  send: (
    <>
      <path d="M21 3 10.5 13.5" />
      <path d="M21 3 14.5 21 10.5 13.5 3 9.5 21 3Z" />
    </>
  ),
  file: (
    <>
      <path d="M6 3h7l5 5v13H6z" />
      <path d="M13 3v5h5" />
    </>
  ),
  trash: (
    <>
      <path d="M4 7h16" />
      <path d="M9 7V4h6v3" />
      <path d="M6.5 7 7.5 21h9l1-14" />
      <path d="M10 11v6M14 11v6" />
    </>
  ),
  alert: (
    <>
      <path d="M12 3.5 21 20H3L12 3.5Z" />
      <path d="M12 9.5v5" />
      <path d="M12 17.5h.01" />
    </>
  ),
  help: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M9.6 9.2a2.5 2.5 0 1 1 3.6 2.3c-.8.4-1.2 1-1.2 1.8" />
      <path d="M12 16.8h.01" />
    </>
  ),
  code: (
    <>
      <path d="m8 7-5 5 5 5" />
      <path d="m16 7 5 5-5 5" />
      <path d="m13.5 4-3 16" />
    </>
  ),
  text: (
    <>
      <path d="M5 6h14" />
      <path d="M5 11h14" />
      <path d="M5 16h9" />
    </>
  ),
  headers: (
    <>
      <circle cx="4" cy="6" r="1" />
      <circle cx="4" cy="12" r="1" />
      <circle cx="4" cy="18" r="1" />
      <path d="M8 6h12" />
      <path d="M8 12h12" />
      <path d="M8 18h12" />
    </>
  ),
  folder: (
    <>
      <path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z" />
    </>
  ),
  search: (
    <>
      <circle cx="11" cy="11" r="6.5" />
      <path d="m16 16 4.5 4.5" />
    </>
  ),
  sun: (
    <>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.2 5.2l1.4 1.4M17.4 17.4l1.4 1.4M18.8 5.2l-1.4 1.4M6.6 17.4l-1.4 1.4" />
    </>
  ),
  moon: <path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5Z" />,
  monitor: (
    <>
      <rect x="3" y="4" width="18" height="12" rx="2" />
      <path d="M9 20h6M12 16v4" />
    </>
  ),
  menu: <path d="M4 7h16M4 12h16M4 17h16" />,
  paperclip: <path d="m9 12.5 5.7-5.7a3 3 0 0 1 4.2 4.2l-7 7a5 5 0 0 1-7.1-7.1l6.4-6.4" />,
  'chevron-right': <path d="m9 5 7 7-7 7" />,
  'chevron-down': <path d="m5 9 7 7 7-7" />,
  'chevron-up': <path d="m5 15 7-7 7 7" />,
  refresh: (
    <>
      <path d="M20 12a8 8 0 1 1-2.3-5.6" />
      <path d="M20 4v5h-5" />
    </>
  ),
  settings: (
    <>
      <path d="M4 7h9M17 7h3M4 17h3M11 17h9" />
      <circle cx="15" cy="7" r="2.3" />
      <circle cx="8" cy="17" r="2.3" />
    </>
  ),
  journal: (
    <>
      <path d="M5 4h14v16H5z" />
      <path d="M9 8h6M9 12h6M9 16h3" />
    </>
  ),
  logout: (
    <>
      <path d="M10 5H6a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h4" />
      <path d="M15 8l4 4-4 4" />
      <path d="M19 12H9" />
    </>
  ),
  edit: (
    <>
      <path d="M4 20h4L18.5 9.5a2.1 2.1 0 0 0-3-3L5 17v3Z" />
      <path d="m13.5 7.5 3 3" />
    </>
  ),
  download: (
    <>
      <path d="M12 4v10" />
      <path d="m8 10 4 4 4-4" />
      <path d="M5 19h14" />
    </>
  ),
  x: <path d="m6 6 12 12M18 6 6 18" />,
  filter: <path d="M4 5h16l-6 7v6l-4 2v-8L4 5Z" />,
  check: <path d="m5 12.5 4.5 4.5L19 7" />,
  calendar: (
    <>
      <rect x="3" y="5" width="18" height="16" rx="2" />
      <path d="M8 3v4M16 3v4M3 10h18" />
    </>
  ),
  tag: (
    <>
      <path d="M3 12V4h8l9 9-8 8-9-9Z" />
      <circle cx="7.5" cy="8.5" r="1.2" />
    </>
  ),
  cloud: (
    <>
      <path d="M7 18h10a4 4 0 0 0 .7-7.94A6 6 0 0 0 6.2 9.3 4.5 4.5 0 0 0 7 18Z" />
    </>
  )
}

export function Icon({ name, size = 18, className, filled = false }: IconProps) {
  return (
    <svg
      className={className}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.7}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {name === 'star' && filled ? (
        <polygon
          points="12 3.2 14.9 9.1 21.4 10.1 16.7 14.7 17.8 21.1 12 18.1 6.2 21.1 7.3 14.7 2.6 10.1 9.1 9.1"
          fill="currentColor"
        />
      ) : (
        SHAPES[name]
      )}
    </svg>
  )
}
