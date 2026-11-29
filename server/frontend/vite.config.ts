import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react()],
  build: { outDir: '../assets/dist', emptyOutDir: true },
  server: { proxy: { '/api': { target: 'https://127.0.0.1:8443', secure: false } } },
})
