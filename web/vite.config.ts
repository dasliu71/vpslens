import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
export default defineConfig(({ mode }) => ({
  plugins: [vue()],
  define: { __DEMO__: mode === 'demo' },
  build: { target: 'es2020', outDir: mode === 'demo' ? 'demo-dist' : 'dist' },
}))
