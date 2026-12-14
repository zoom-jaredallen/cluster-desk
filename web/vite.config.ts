import { defineConfig } from "vite";
import { packages, writePackages } from "./scripts/workspaces.mjs";

export default defineConfig(async ({ command }) => {
  const { index, assets } =
    command === "build" ? await packages() : { index: {}, assets: {} };
  return {
    define: { __WORKSPACES__: JSON.stringify(index) },
    // Write exact library bytes after the shell CSS pipeline. A second minification breaks SRI.
    plugins: [
      {
        name: "cluster-desk-workspaces",
        async writeBundle(options) {
          await writePackages(options.dir!, assets);
        },
      },
    ],
    build: {
      rolldownOptions: {
        input: { app: "index.html", console: "console.html" },
      },
    },
  };
});
