/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        sb: {
          bg: 'rgb(var(--sb-bg) / <alpha-value>)',
          card: 'rgb(var(--sb-card) / <alpha-value>)',
          hover: 'rgb(var(--sb-hover) / <alpha-value>)',
          active: 'rgb(var(--sb-active) / <alpha-value>)',
          accent: 'rgb(var(--sb-accent) / <alpha-value>)',
          border: 'rgb(var(--sb-border) / <alpha-value>)',
          text: 'rgb(var(--sb-text) / <alpha-value>)',
          muted: 'rgb(var(--sb-muted) / <alpha-value>)',
          dim: 'rgb(var(--sb-dim) / <alpha-value>)',
        },
        app: {
          bg: 'rgb(var(--app-bg) / <alpha-value>)',
          chrome: 'rgb(var(--app-chrome) / <alpha-value>)',
          sidebar: 'rgb(var(--sb-bg) / <alpha-value>)',
          surface: 'rgb(var(--app-surface) / <alpha-value>)',
          hover: 'rgb(var(--app-hover) / <alpha-value>)',
          selected: 'rgb(var(--app-selected) / <alpha-value>)',
          'selected-text': 'rgb(var(--app-selected-text) / <alpha-value>)',
          input: 'rgb(var(--app-input) / <alpha-value>)',
          border: 'rgb(var(--app-border) / <alpha-value>)',
          'border-strong': 'rgb(var(--app-border-strong) / <alpha-value>)',
          accent: 'rgb(var(--app-accent) / <alpha-value>)',
          'accent-hover': 'rgb(var(--app-accent-hover) / <alpha-value>)',
          'accent-soft': 'rgb(var(--app-accent-soft) / <alpha-value>)',
          text: 'rgb(var(--app-text) / <alpha-value>)',
          muted: 'rgb(var(--app-muted) / <alpha-value>)',
          dim: 'rgb(var(--app-dim) / <alpha-value>)',
          ok: 'rgb(var(--app-ok) / <alpha-value>)',
          warn: 'rgb(var(--app-warn) / <alpha-value>)',
          err: 'rgb(var(--app-err) / <alpha-value>)',
        },
      },
      fontFamily: {
        sans: ['Inter', '"Segoe UI Variable Text"', '"Segoe UI"', '-apple-system', 'BlinkMacSystemFont', 'sans-serif'],
        mono: ['"Cascadia Code"', '"JetBrains Mono"', '"SF Mono"', 'Consolas', 'monospace'],
      },
    },
  },
  plugins: [],
};
