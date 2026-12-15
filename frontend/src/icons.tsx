import type { ReactNode } from 'react'

type IconProps = {
  name:
    | 'wallet'
    | 'dashboard'
    | 'accounts'
    | 'activity'
    | 'settings'
    | 'plus'
    | 'arrow-up'
    | 'arrow-down'
    | 'transfer'
    | 'logout'
    | 'chevron'
    | 'close'
    | 'check'
    | 'google'
    | 'menu'
}

export function Icon({ name }: IconProps) {
  const paths: Record<IconProps['name'], ReactNode> = {
    wallet: <path d="M4 7.5h15a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-11a2 2 0 0 1 2-2h12" />,
    dashboard: <><rect x="3" y="3" width="7" height="7" rx="2" /><rect x="14" y="3" width="7" height="7" rx="2" /><rect x="3" y="14" width="7" height="7" rx="2" /><rect x="14" y="14" width="7" height="7" rx="2" /></>,
    accounts: <><rect x="3" y="5" width="18" height="14" rx="3" /><path d="M3 10h18M7 15h3" /></>,
    activity: <path d="M3 12h4l2.5-7 5 14 2.5-7H21" />,
    settings: <><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.88l.06.06-2.83 2.83-.06-.06a1.7 1.7 0 0 0-1.88-.34 1.7 1.7 0 0 0-1.03 1.56V21h-4v-.08A1.7 1.7 0 0 0 9 19.36a1.7 1.7 0 0 0-1.88.34l-.06.06-2.83-2.83.06-.06A1.7 1.7 0 0 0 4.63 15a1.7 1.7 0 0 0-1.56-1.03H3v-4h.08A1.7 1.7 0 0 0 4.64 9a1.7 1.7 0 0 0-.34-1.88l-.06-.06 2.83-2.83.06.06A1.7 1.7 0 0 0 9 4.63a1.7 1.7 0 0 0 1.03-1.56V3h4v.08A1.7 1.7 0 0 0 15 4.64a1.7 1.7 0 0 0 1.88-.34l.06-.06 2.83 2.83-.06.06A1.7 1.7 0 0 0 19.37 9a1.7 1.7 0 0 0 1.56 1.03H21v4h-.08A1.7 1.7 0 0 0 19.4 15Z" /></>,
    plus: <path d="M12 5v14M5 12h14" />,
    'arrow-up': <path d="M12 19V5m0 0-6 6m6-6 6 6" />,
    'arrow-down': <path d="M12 5v14m0 0 6-6m-6 6-6-6" />,
    transfer: <><path d="M5 8h14m0 0-4-4m4 4-4 4" /><path d="M19 16H5m0 0 4 4m-4-4 4-4" /></>,
    logout: <><path d="M10 5H5v14h5M14 8l4 4-4 4M18 12H9" /></>,
    chevron: <path d="m9 18 6-6-6-6" />,
    close: <path d="m6 6 12 12M18 6 6 18" />,
    check: <path d="m5 12 4 4L19 6" />,
    google: <><path d="M21 12.2c0-.7-.1-1.4-.2-2H12v3.8h5.1a4.4 4.4 0 0 1-1.9 2.9v2.4h3.1c1.8-1.7 2.7-4.1 2.7-7.1Z" /><path d="M12 21c2.6 0 4.8-.9 6.4-2.3l-3.1-2.4c-.9.6-2 1-3.3 1a5.8 5.8 0 0 1-5.5-4H3.3v2.5A9 9 0 0 0 12 21Z" /><path d="M6.5 13.3a5.4 5.4 0 0 1 0-3.5V7.3H3.3a9 9 0 0 0 0 8.5l3.2-2.5Z" /><path d="M12 5.7c1.4 0 2.7.5 3.7 1.5l2.8-2.8A8.7 8.7 0 0 0 12 3a9 9 0 0 0-8.7 4.3l3.2 2.5A5.8 5.8 0 0 1 12 5.7Z" /></>,
    menu: <path d="M4 7h16M4 12h16M4 17h16" />,
  }

  return (
    <svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      {paths[name]}
    </svg>
  )
}
