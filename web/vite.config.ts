import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// In dev (`npm run dev`, port 5173) API and clip requests go to the Go server.
// In production the Go server serves the built files itself, so no proxy is needed.
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': 'http://localhost:8080',
      '/clips': 'http://localhost:8080',
    },
  },
})
