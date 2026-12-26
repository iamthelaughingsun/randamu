import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Vite собирает чат для сайта и Telegram. Nuxt публикует админку в тот же dist.
export default defineConfig({
	base: "/",
	plugins: [react()],
	resolve: {
		alias: {
			"@": fileURLToPath(new URL("./src", import.meta.url)),
		},
	},
	build: {
		outDir: "../internal/webui/dist",
		// .gitkeep в dist/ должен остаться; старые assets чистит prebuild.
		emptyOutDir: false,
		rollupOptions: {
			input: {
				site: "index.html",
				app: "app.html",
			},
		},
	},
	server: {
		proxy: {
			"/admin/v1": "http://localhost:8080",
			"/app/v1": "http://localhost:8080",
			"/agent/v1": "http://localhost:8080",
		},
	},
});
