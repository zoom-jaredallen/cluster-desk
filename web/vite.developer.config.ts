import { defineConfig } from "vite";

// Keep the preview out of the cluster image and its authentication routes.
export default defineConfig({
  publicDir: false,
  build: {
    outDir: "../cmd/deskapp/preview/dist",
    emptyOutDir: true,
    rolldownOptions: { input: "developer.html" },
  },
});
