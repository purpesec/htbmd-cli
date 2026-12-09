#!/usr/bin/env node
"use strict";

const { spawnSync } = require("child_process");
const fs = require("fs");
const path = require("path");

const pkg = require("../package.json");

const SUPPORTED = {
  "linux-x64": { suffix: "linux-x64", bin: "htbmd" },
  "linux-arm64": { suffix: "linux-arm64", bin: "htbmd" },
  "android-arm64": { suffix: "linux-arm64", bin: "htbmd" },
  "android-x64": { suffix: "linux-x64", bin: "htbmd" },
  "win32-x64": { suffix: "win32-x64", bin: "htbmd.exe" },
  "win32-arm64": { suffix: "win32-arm64", bin: "htbmd.exe" },
  "darwin-x64": { suffix: "darwin-x64", bin: "htbmd" },
  "darwin-arm64": { suffix: "darwin-arm64", bin: "htbmd" },
};

const key = `${process.platform}-${process.arch}`;
const target = SUPPORTED[key];

if (!target) {
  console.error(
    `[htbmd] Unsupported platform/architecture: ${process.platform}/${process.arch}.\n` +
      `Supported targets: ${Object.keys(SUPPORTED).join(", ")}.\n` +
      `You can still build from source with: go install github.com/purpesec/htbmd-cli/cmd/htbmd@latest`
  );
  process.exit(1);
}

// Resolve exact platform package name from package.json optionalDependencies
// (supports scoped binary packages like "@purpesec/htbmd-win32-x64" while keeping main "htbmd" unscoped).
const optDeps = Object.keys(pkg.optionalDependencies || {});
const platformPkg =
  optDeps.find((dep) => dep.endsWith(`-${target.suffix}`)) ||
  `@purpesec/htbmd-${target.suffix}`;
const binarySubpath = `${platformPkg}/bin/${target.bin}`;

function resolveBinary() {
  // 1. Standard npm Option A optionalDependency installation
  try {
    return require.resolve(binarySubpath);
  } catch (_) {
    // Fall through to local/dev checks
  }

  // 2. Sibling staged package (useful when testing inside npm/staged/)
  const siblingBin = path.resolve(__dirname, "..", "..", `htbmd-${target.suffix}`, "bin", target.bin);
  if (fs.existsSync(siblingBin)) {
    return siblingBin;
  }

  // 3. Local repository dist/ directory (useful for local development)
  const devFile = target.bin.endsWith(".exe")
    ? `htbmd-${target.suffix}.exe`
    : `htbmd-${target.suffix}`;
  const localDistBin = path.resolve(__dirname, "..", "..", "dist", devFile);
  if (fs.existsSync(localDistBin)) {
    return localDistBin;
  }

  return null;
}

const binPath = resolveBinary();
if (!binPath) {
  console.error(
    `[htbmd] Could not locate native binary package "${platformPkg}".\n` +
      `If you installed with --no-optional or --omit=optional, reinstall with:\n` +
      `  npm install -g ${pkg.name}\n`
  );
  process.exit(1);
}

// Ensure executable permission on POSIX systems if stripped by an archive tool
if (process.platform !== "win32") {
  try {
    fs.accessSync(binPath, fs.constants.X_OK);
  } catch (_) {
    try {
      fs.chmodSync(binPath, 0o755);
    } catch (_) {
      // Ignore permission errors on read-only paths
    }
  }
}

const result = spawnSync(binPath, process.argv.slice(2), {
  stdio: "inherit",
  windowsHide: false,
});

if (result.error) {
  console.error(`[htbmd] Failed to launch binary (${binPath}): ${result.error.message}`);
  process.exit(1);
}

if (result.signal) {
  process.kill(process.pid, result.signal);
}

process.exit(result.status === null ? 1 : result.status);
