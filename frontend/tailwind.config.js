/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        app: {
          bg: '#11141B',
          sidebar: '#151923',
          surface: '#1C2230',
          hover: '#242B3C',
          input: '#0D1017',
          border: '#2B3347',
          'border-strong': '#3D4863',
          accent: '#6366F1',
          'accent-hover': '#818CF8',
          text: '#F1F4F9',
          muted: '#A1ACBE',
          dim: '#748094',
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
