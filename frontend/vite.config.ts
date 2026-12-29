import path from 'node:path'
import { createWorkbenchManualChunks } from '@gewuyou/gkit-ui/vite'
import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  build: {
    manifest: true,
    rollupOptions: {
      output: {
        manualChunks: createWorkbenchManualChunks({
          includeOptionalVendors: ['tanstack', 'router', 'charts', 'three', 'state'],
          extraChunks: [
            { name: 'vendor-gkit-charts', match: [/@gewuyou\/gkit-ui\/dist\/charts\//] },
            { name: 'vendor-gkit-data', match: [/@gewuyou\/gkit-ui\/dist\/components\/data\//] },
            {
              name: 'vendor-gkit-forms',
              match: [
                /@gewuyou\/gkit-ui\/dist\/components\/ui\/(AppCombobox|AppDateRangePicker|AppTimeInput|AppSelect|AppPagination|AppCheckbox|AppSlider|AppCommandPalette|AppTagInput|SettingSwitchList|StickyFormSaveBar|AppInlineEditInput|NumberScrubberInput)/,
              ],
            },
            {
              name: 'vendor-gkit-release',
              match: [/@gewuyou\/gkit-ui\/dist\/components\/ui\/(AppRelease|AppStageProgress|AppCodeBlock)/],
            },
            {
              name: 'vendor-radix-forms',
              match: [/@radix-ui\/react-(select|alert-dialog|tabs|checkbox|slider)/],
            },
            { name: 'vendor-zrender', match: ['zrender'] },
          ],
        }),
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8090',
      '/webhook': 'http://127.0.0.1:8090',
    },
  },
  test: {
    environment: 'happy-dom',
    setupFiles: ['./src/test/setup.ts'],
    css: {
      include: [/tokens\.css$/],
    },
  },
})
