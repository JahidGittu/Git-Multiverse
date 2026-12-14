import { useId } from 'react';

interface BrandMarkProps {
  className?: string;
  size?: number;
}

/**
 * GitMultiverse official brand mark (G-Portal + Organic Curved Git-M):
 * GitHub-inspired dark obsidian circle + subtle silver 'G' portal ring +
 * smooth white Git-branch graph + luminous GitHub-blue parallel universe drop.
 * Matches cmd/GitMultiverse/icon.ico and assets/brand/logo.svg identically.
 */
export default function BrandMark({ className = 'w-5 h-5 shrink-0', size }: BrandMarkProps) {
  const uid = useId().replace(/:/g, '');
  const bgId = `gm-bg-${uid}`;
  const sheenId = `gm-sheen-${uid}`;
  const rimId = `gm-rim-${uid}`;
  const blueId = `gm-blue-${uid}`;
  const whiteCutId = `gm-wcut-${uid}`;
  const blueCutId = `gm-bcut-${uid}`;

  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 512 512"
      fill="none"
      width={size}
      height={size}
      className={className}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={bgId} x1="256" y1="20" x2="256" y2="492" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#1E242D" />
          <stop offset="100%" stopColor="#0D1117" />
        </linearGradient>
        <radialGradient id={sheenId} cx="50%" cy="15%" r="62%">
          <stop offset="0%" stopColor="#FFFFFF" stopOpacity="0.06" />
          <stop offset="100%" stopColor="#FFFFFF" stopOpacity="0" />
        </radialGradient>
        <linearGradient id={rimId} x1="256" y1="20" x2="256" y2="492" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#E6EDF3" stopOpacity="0.34" />
          <stop offset="55%" stopColor="#8B949E" stopOpacity="0.18" />
          <stop offset="100%" stopColor="#8B949E" stopOpacity="0.12" />
        </linearGradient>
        <linearGradient id={blueId} x1="338" y1="268" x2="338" y2="372" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#7CC2FF" />
          <stop offset="100%" stopColor="#388BFD" />
        </linearGradient>
        <mask id={whiteCutId}>
          <rect width="512" height="512" fill="white" />
          <circle cx="174" cy="179" r="13" fill="black" />
          <circle cx="338" cy="179" r="13" fill="black" />
        </mask>
        <mask id={blueCutId}>
          <rect width="512" height="512" fill="white" />
          <path
            d="M174 210Q174 271.5 256 271.5Q338 271.5 338 210V179"
            stroke="black"
            strokeWidth="67"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </mask>
      </defs>

      <circle cx="256" cy="256" r="236" fill={`url(#${bgId})`} />
      <circle cx="256" cy="256" r="236" fill={`url(#${sheenId})`} />
      <circle cx="256" cy="256" r="233" stroke={`url(#${rimId})`} strokeWidth="6" />

      <path
        d="M397 275.5H442A187 187 0 1 1 390.5 126"
        stroke="#C2D6F0"
        strokeOpacity="0.64"
        strokeWidth="22.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />

      <g mask={`url(#${whiteCutId})`}>
        <path
          d="M174 179V340.5M174 210Q174 271.5 256 271.5Q338 271.5 338 210V179"
          stroke="#F7FAFF"
          strokeWidth="37"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
        <circle cx="174" cy="179" r="31.2" fill="#F7FAFF" />
        <circle cx="338" cy="179" r="31.2" fill="#F7FAFF" />
        <circle cx="174" cy="340.5" r="29.6" fill="#F7FAFF" />
      </g>

      <g mask={`url(#${blueCutId})`}>
        <path
          d="M338 271.5V340.5"
          stroke={`url(#${blueId})`}
          strokeWidth="37"
          strokeLinecap="round"
        />
        <circle cx="338" cy="340.5" r="29.6" fill={`url(#${blueId})`} />
      </g>
    </svg>
  );
}
