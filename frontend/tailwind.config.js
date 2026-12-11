/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        app: {
          bg: '#1F1F1F',
          chrome: '#181818',
          sidebar: '#181818',
          surface: '#252526',
          hover: '#2A2D2E',
          selected: '#04395E',
          input: '#141416',
          border: '#2B2B2E',
          'border-strong': '#3E3E42',
          accent: '#0E639C',
          'accent-hover': '#3794FF',
          text: '#F0F0F2',
          muted: '#A6ACB5',
          dim: '#787D87',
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
