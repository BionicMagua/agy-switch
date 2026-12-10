import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "AGY Switch",
  slug: "agy-switch",
  identifier: "dev.agyswitch.app",
  version: "0.2.0",
  main: ".",
  icon: "assets/icon.png",
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
  windows: {
    displayName: "AGY Switch",
  },
});
