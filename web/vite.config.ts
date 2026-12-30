import { quickCreate } from "./scripts/route53.mjs";
import { defineConfig } from "vite";
import { resolve } from "node:path";
import { checkShellGraph, sourceGraph } from "./scripts/shell-graph.mjs";
import { entries, packages, writePackages } from "./scripts/workspaces.mjs";

export default defineConfig(async ({ command }) => {
  const { index, assets } =
    command === "build" ? await packages() : { index: {}, assets: {} };
  return {
    define: {
      __ROUTE53_CREATE__: JSON.stringify(
        await quickCreate(process.env.CLUSTERDESK_ROUTE53_TEMPLATE_URL),
      ),
      __WORKSPACES__: JSON.stringify(index),
    },
    // Write exact library bytes after the shell CSS pipeline. A second minification breaks SRI.
    plugins: [
      {
        name: "cluster-desk-workspaces",
        generateBundle() {
          checkShellGraph(
            sourceGraph(this, resolve("src")),
            Object.values(entries).map(([file]) => file + ".tsx"),
          );
        },
        async writeBundle(options) {
          await writePackages(options.dir!, assets);
        },
      },
    ],
    build: {
      rolldownOptions: {
        output: {
          codeSplitting: {
            groups: [
              // Keep the standalone console independent of the React application.
              {
                name: "appearance-runtime",
                test: /src\/(?:preference-key|appearance-runtime)\.ts$|vite\/preload-helper/,
                priority: 20,
              },
              { name: "app", test: /src\/main\.tsx$/, priority: 10 },
              {
                name: "navigation",
                test: /src\/(?:vm-route|resource-route|group-route|certificate-navigation|dns-navigation|diagnostics-navigation|load-balancer-route|storage-navigation)\.ts$/,
              },
            ],
          },
        },
        input: { app: "index.html", console: "console.html" },
      },
    },
  };
});
