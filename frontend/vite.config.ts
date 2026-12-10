import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    // maplibre-gl alone is ~1.1 MB minified and can't be split further.
    chunkSizeWarningLimit: 1200,
    rolldownOptions: {
      output: {
        // Stable, named vendor chunks: they change only when the dependency
        // does, so a redeploy of the app code leaves them cached in browsers.
        codeSplitting: {
          groups: [
            {
              name: 'react-vendor',
              test: /node_modules[\\/](react|react-dom|react-router|scheduler)[\\/]/,
            },
            {
              name: 'mui-vendor',
              test: /node_modules[\\/](@mui[\\/](material|system|utils|styled-engine|private-theming|types)|@emotion)[\\/]/,
            },
            { name: 'query-vendor', test: /node_modules[\\/]@tanstack[\\/]/ },
            // Only the map page loads it.
            { name: 'maplibre-vendor', test: /node_modules[\\/]maplibre-gl[\\/]/ },
          ],
        },
      },
    },
  },
  // MapLibre starts its worker as an ES module (see MapPage.tsx).
  worker: { format: 'es' },
  server: {
    // During `npm run dev`, forward API calls (and the unit event
    // WebSocket) and the sign-in settings to the Go server. Register
    // http://localhost:5173/callback and /login at the provider for it.
    proxy: {
      '/api': { target: 'http://localhost:8080', ws: true },
      '/ui-config': 'http://localhost:8080',
      '/health': 'http://localhost:8080',
      '/ready': 'http://localhost:8080',
    },
  },
});
