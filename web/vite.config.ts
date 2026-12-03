import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

const localDaemon = 'http://127.0.0.1:9499'
const controlProxy = {
  '/api': localDaemon,
  '/ws': { target: localDaemon, ws: true },
}

export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5179,
    proxy: controlProxy,
  },
  preview: {
    host: '127.0.0.1',
    port: 4179,
    proxy: controlProxy,
  },
  optimizeDeps: {
    include: ['react', 'react-dom'],
  },
})
