import solid from "@solidjs/vite-plugin";
import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    projects: [
      {
        // Views render to a string here, which leaves out event handlers.
        plugins: [solid({ ssr: true })],
        test: {
          name: "server",
          environment: "node",
          include: ["src/**/*.test.ts", "src/**/*.test.tsx"],
          exclude: ["src/**/*.dom.test.tsx"],
        },
      },
      {
        // Tests that click on a view need the browser build and a DOM.
        plugins: [solid()],
        test: {
          name: "dom",
          environment: "jsdom",
          include: ["src/**/*.dom.test.tsx"],
        },
      },
    ],
  },
});
