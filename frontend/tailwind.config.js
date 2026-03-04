/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        brand: {
          bg: '#0F172A',
          sidebar: '#111827',
          card: '#1F2937',
          'card-hover': '#283548',
          accent: '#6366F1',
          'accent-hover': '#818CF8',
          success: '#10B981',
          error: '#EF4444',
          warning: '#F59E0B',
          info: '#3B82F6',
          'text-primary': '#F9FAFB',
          'text-secondary': '#9CA3AF',
          border: '#374151',
        },
      },
      fontFamily: {
        sans: ['"Segoe UI Variable"', '"Segoe UI"', 'system-ui', 'sans-serif'],
      },
    },
  },
  plugins: [],
};
