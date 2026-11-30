import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  server: {
    host: "0.0.0.0",
    proxy: {
      "/admin/v1": {
        target: "http://api:8080",
        changeOrigin: true,
      },
    },
  },
});
