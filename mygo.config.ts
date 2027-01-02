import { defineConfig } from "mygo-cli";
import { join } from "node:path";

// The release build reads the key outside the repository. CI can supply
// MYGO_UPDATER_PRIVATE_KEY instead. Local development needs no signing key.
const signLocally = process.env.npm_lifecycle_event === "build:update" && !process.env.MYGO_UPDATER_PRIVATE_KEY;
if (signLocally && !process.env.APPDATA) throw new Error("请配置 MyGo 更新签名密钥");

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
  updates: {
    github: "milesmou/winkit",
    publicKey: "AmeeDwaWreBjzoYYvLZfE85hduCB6DsR6KyGACSDdqo=",
    privateKey: signLocally ? join(process.env.APPDATA!, "mygo", "update-keys", "winkit", "mygo-update.key") : undefined,
  },
  windows: {
    displayName: "WinKit",
    installDirName: "WinKit",
    installerInclude: "installer.nsh",
  },
});
