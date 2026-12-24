import { build } from "esbuild";
import { execFileSync } from "node:child_process";
import { writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

// Use the project's own compiler on Windows too, where npx is a .cmd script.
const compiler = new URL("bin/tsc", import.meta.resolve("typescript/package.json"));
execFileSync(process.execPath, [fileURLToPath(compiler), "--noEmit"], { stdio: "inherit" });
// Use the same version detection in the plugin and in the profile's !!js
// provider header. This expression is evaluated by Cordis on the employee PC.
const header = await build({
  stdin: { contents: 'export { dshHost } from "./src/host-info.ts"', resolveDir: process.cwd() },
  bundle: true, write: false, format: "iife", globalName: "hostInfo",
  platform: "node", target: "node20", minify: true,
});
await writeFile("../server/internal/api/connectpkg/host.js",
  "(()=>{" + header.outputFiles[0].text.trim() + "return hostInfo.dshHost()})()\n");
await build({
  entryPoints: ["src/index.ts"],
  bundle: true,
  format: "esm",
  platform: "node",
  target: "node20",
  charset: "utf8",
  outfile: "../server/internal/api/connectpkg/index.js",
  banner: { js: "// 由 dsh-plugin/ 生成，勿手改。\n" },
});
await build({
  entryPoints: ["src/client.ts"],
  bundle: true,
  format: "cjs",
  platform: "browser",
  target: "es2022",
  charset: "utf8",
  external: ["react"],
  outfile: "../server/internal/api/connectpkg/client.js",
  banner: { js: '// 由 dsh-plugin/ 生成，勿手改。\nwindow.__ModuleLoader__.load({ id: "__DSH_EE_PACKAGE__", factory: (require) => {\nvar module = { exports: {} }; var exports = module.exports;' },
  footer: { js: "return module.exports; } });" },
});
