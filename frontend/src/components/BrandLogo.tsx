import { useId } from 'react'

export function BrandLogo({ size = 30, className = '' }: { size?: number; className?: string }) {
  const uid = useId().replace(/:/g, '')
  const bgId = `sp-bg-${uid}`
  const sheenId = `sp-sheen-${uid}`
  const rimId = `sp-rim-${uid}`
  const frameId = `sp-frame-${uid}`
  const trId = `sp-tr-${uid}`
  const blId = `sp-bl-${uid}`

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 64 64"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      className={className}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={bgId} x1="6" y1="4" x2="58" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#3B82F6" />
          <stop offset="50%" stopColor="#1A73E8" />
          <stop offset="100%" stopColor="#0A3A8A" />
        </linearGradient>
        <radialGradient id={sheenId} cx="16" cy="12" r="42" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#7DD3FC" stopOpacity="0.48" />
          <stop offset="48%" stopColor="#38BDF8" stopOpacity="0.14" />
          <stop offset="100%" stopColor="#0B3D91" stopOpacity="0" />
        </radialGradient>
        <linearGradient id={rimId} x1="6" y1="4" x2="58" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#FFFFFF" stopOpacity="0.38" />
          <stop offset="55%" stopColor="#FFFFFF" stopOpacity="0.12" />
          <stop offset="100%" stopColor="#FFFFFF" stopOpacity="0.04" />
        </linearGradient>
        <linearGradient id={frameId} x1="12" y1="12" x2="52" y2="52" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#FFFFFF" stopOpacity="0.34" />
          <stop offset="100%" stopColor="#FFFFFF" stopOpacity="0.08" />
        </linearGradient>
        <linearGradient id={trId} x1="32" y1="10" x2="54" y2="32" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#E0F2FE" />
          <stop offset="100%" stopColor="#BAE6FD" />
        </linearGradient>
        <linearGradient id={blId} x1="10" y1="32" x2="32" y2="54" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#DBEAFE" />
          <stop offset="100%" stopColor="#93C5FD" />
        </linearGradient>
      </defs>

      {/* Squircle Control Emblem */}
      <rect x="2" y="2" width="60" height="60" rx="16" fill={`url(#${bgId})`} />
      <rect x="2" y="2" width="60" height="60" rx="16" fill={`url(#${sheenId})`} />
      <rect x="2.75" y="2.75" width="58.5" height="58.5" rx="15.25" stroke={`url(#${rimId})`} strokeWidth="1.5" />

      {/* Subtle Modular Control Panel Frame */}
      <rect
        x="12.5"
        y="12.5"
        width="39"
        height="39"
        rx="10"
        fill="#FFFFFF"
        fillOpacity="0.08"
        stroke={`url(#${frameId})`}
        strokeWidth="1.4"
      />

      {/* Faceted 4-Point Polaris Star */}
      <path
        d="M32 10C34.2 21.8 42.2 29.8 54 32C42.2 34.2 34.2 42.2 32 54C29.8 42.2 21.8 34.2 10 32C21.8 29.8 29.8 21.8 32 10Z"
        fill="#FFFFFF"
      />
      <path d="M32 32V10C34.2 21.8 42.2 29.8 54 32H32Z" fill={`url(#${trId})`} />
      <path d="M32 32H10C21.8 34.2 29.8 42.2 32 54V32Z" fill={`url(#${blId})`} />
      <path d="M32 32H54C42.2 34.2 34.2 42.2 32 54V32Z" fill="#F0F9FF" />
      <path d="M32 32V10C29.8 21.8 21.8 29.8 10 32H32Z" fill="#FFFFFF" />

      {/* Live Status Beacon */}
      <circle cx="46.5" cy="17.5" r="5" fill="#34D399" fillOpacity="0.24" />
      <circle cx="46.5" cy="17.5" r="2.8" fill="#34D399" />
    </svg>
  )
}
