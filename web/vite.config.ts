import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Один Vite-проект, три страницы:
//   index.html → сайт (randamu.crssr.ru)
//   admin.html → миниапп админки (admin.randamu.crssr.ru)
//   app.html   → миниапп пользователя (app.randamu.crssr.ru)
// Все три отдаются Go-бинарником из internal/webui/dist.
export default defineConfig({
	base: "/",
	plugins: [tailwindcss(), react()],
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
				admin: "admin.html",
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
