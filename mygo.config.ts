import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "WinKit",
  slug: "winkit",
  identifier: "com.winkit.app",
  version: "0.1.0",
  publisher: "WinKit",
  devUrl: "http://localhost:5173",
  devCommand: "npm run dev:web",
  buildCommand: "npm run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
  windows: {
    displayName: "WinKit",
    installDirName: "WinKit",
  },
});
