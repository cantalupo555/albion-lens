import { defineConfig } from "vite";
import solid from "@solidjs/vite-plugin";
import tailwindcss from "@tailwindcss/vite";

// https://vitejs.dev/config/
const vitePort = Number(process.env.WAILS_VITE_PORT);
const port = Number.isInteger(vitePort) && vitePort >= 1 && vitePort <= 65535 ? vitePort : 9245;

export default defineConfig({
  server: {
    host: "127.0.0.1",
    port,
    strictPort: true,
    // The menu shows the app icon, which is kept outside of this folder.
    fs: { allow: [".", "../build"] },
  },
  plugins: [solid(), tailwindcss()],
});
