import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
	base: "/admin/",
	plugins: [tailwindcss(), react()],
	build: {
		outDir: "../internal/admin/ui/dist",
		emptyOutDir: true,
	},
	server: {
		proxy: {
			"/admin/v1": "http://localhost:8080",
		},
	},
});
