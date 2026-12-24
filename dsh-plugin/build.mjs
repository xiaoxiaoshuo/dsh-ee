// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee v0.4.3-preview.

import { build } from "esbuild";
import { execFileSync } from "node:child_process";
import { readFile, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

// Generated enterprise packages ship these scripts outside the source tree.
const notices = await Promise.all(["../LICENSE", "../NOTICE", "THIRD_PARTY_NOTICES.txt"]
  .map(name => readFile(new URL(name, import.meta.url), "utf8")));
const banner = ["由 dsh-plugin/ 生成，勿手改。", "Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee v0.4.3-preview.", ...notices]
  .join("\n").replaceAll("\r\n", "\n").split("\n").map(line => line ? "// " + line : "//").join("\n");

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
  banner: { js: banner },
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
  banner: { js: banner + '\nwindow.__ModuleLoader__.load({ id: "__DSH_EE_PACKAGE__", factory: (require) => {\nvar module = { exports: {} }; var exports = module.exports;' },
  footer: { js: "return module.exports; } });" },
});
