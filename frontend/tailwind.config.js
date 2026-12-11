/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        app: {
          bg: '#0B0D12',
          sidebar: '#0E1117',
          surface: '#131722',
          hover: '#181E2C',
          input: '#0A0C10',
          border: '#1E2433',
          'border-strong': '#2B3347',
          accent: '#6366F1',
          'accent-hover': '#818CF8',
          text: '#ECEFF4',
          muted: '#8F9AA8',
          dim: '#5E6877',
        },
      },
      fontFamily: {
        sans: ['"Segoe UI Variable Text"', '"Segoe UI"', '-apple-system', 'BlinkMacSystemFont', 'Inter', 'sans-serif'],
        mono: ['"Cascadia Code"', '"SF Mono"', '"JetBrains Mono"', 'Consolas', 'monospace'],
      },
    },
  },
  plugins: [],
};
