import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

// The Go binary (PocketBase) serves the API on :8090 in development.
const backend = process.env.PD_BACKEND ?? 'http://127.0.0.1:8090';

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			// A single-page app: the Go server embeds build/ and falls back to index.html.
			adapter: adapter({ pages: 'build', assets: 'build', fallback: 'index.html', strict: false })
		})
	],
	server: {
		port: 5173,
		proxy: {
			'/api': { target: backend, changeOrigin: true },
			'/_': { target: backend, changeOrigin: true },
			'/webhooks': { target: backend, changeOrigin: true }
		}
	}
});
