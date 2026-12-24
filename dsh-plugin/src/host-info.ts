// Also bundled as a Cordis !!js expression for the enterprise model provider.
// Keep this module independent of the account, network and update services.
export type DesktopTarget = "mac-arm64" | "mac-x64" | "win-x64";
type Values = Record<string, string | undefined>;

export function detectDesktopTarget(platform: string = process.platform, arch: string = process.arch): DesktopTarget | null {
  if (platform === "darwin" && arch === "arm64") return "mac-arm64";
  if (platform === "darwin" && arch === "x64") return "mac-x64";
  if (platform === "win32" && arch === "x64") return "win-x64";
  return null;
}

function version(value: unknown): string | null {
  if (typeof value !== "string") return null;
  const v = value.trim();
  return /^v?\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$/.test(v) ? v : null;
}

export function detectDesktopVersion(
  versions: Values = process.versions,
  env: Values = process.env,
  entry = process.argv[1] ?? "",
): string | null {
  const explicit = version(env.DSH_DESKTOP_VERSION);
  if (explicit) return explicit;
  // rc.3 launches a separate Node host. Only that entry point may use the
  // primary runtime descriptor. A CLI spawned from Desktop inherits the env.
  const desktop = /[\\/]dsh-desktop-host[\\/]lib[\\/]index\.js$/.test(entry);
  if (desktop && env.DSH_PRIMARY_RUNTIME) {
    try {
      const path = process.getBuiltinModule("node:path");
      const fs = process.getBuiltinModule("node:fs");
      const dir = env.DSH_PRIMARY_RUNTIME;
      if (path.isAbsolute(dir)) {
        const raw = fs.readFileSync(path.join(dir, "runtime.json"), "utf8");
        const build = version(JSON.parse(raw).desktopVersion);
        if (build) return build;
      }
    } catch {
      // Incomplete or older installations can still report their explicit version.
    }
  }
  return desktop || versions.electron ? version(env.DSH_VERSION) : null;
}

export function dshHost(
  versions: Values = process.versions,
  platform: string = process.platform,
  arch: string = process.arch,
  env: Values = process.env,
  entry = process.argv[1] ?? "",
): string {
  const ver = detectDesktopVersion(versions, env, entry) ?? version(versions.electron);
  if (!ver) return "cli";
  const target = detectDesktopTarget(platform, arch);
  return target ? `desktop/${ver}/${target}` : `desktop/${ver}`;
}
