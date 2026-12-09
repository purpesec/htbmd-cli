#!/usr/bin/env node
/**
 * Stages the main `htbmd` npm package and all 6 scoped platform subpackages
 * (`@purpesec/htbmd-<os>-<arch>`) from compiled Go binaries in `dist/`.
 *
 * Usage:
 *   node npm/scripts/stage-packages.mjs --version 1.0.1 --dist dist --out npm/staged
 *   node npm/scripts/stage-packages.mjs --version 1.0.1 --platform-scope @purpesec --dist dist
 */

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "..", "..");

const TARGETS = [
  { npmOS: "linux", npmCPU: "x64", goos: "linux", goarch: "amd64", ext: "" },
  { npmOS: "linux", npmCPU: "arm64", goos: "linux", goarch: "arm64", ext: "" },
  { npmOS: "win32", npmCPU: "x64", goos: "windows", goarch: "amd64", ext: ".exe" },
  { npmOS: "win32", npmCPU: "arm64", goos: "windows", goarch: "arm64", ext: ".exe" },
  { npmOS: "darwin", npmCPU: "x64", goos: "darwin", goarch: "amd64", ext: "" },
  { npmOS: "darwin", npmCPU: "arm64", goos: "darwin", goarch: "arm64", ext: "" },
];

function parseArgs(argv) {
  const opts = {
    version: "",
    dist: path.join(repoRoot, "dist"),
    out: path.join(repoRoot, "npm", "staged"),
    scope: process.env.NPM_SCOPE || "",
    platformScope: process.env.NPM_PLATFORM_SCOPE || "@purpesec",
    allowPartial: false,
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--version" && argv[i + 1]) {
      opts.version = argv[++i].replace(/^v/, "");
    } else if (arg === "--dist" && argv[i + 1]) {
      opts.dist = path.resolve(argv[++i]);
    } else if (arg === "--out" && argv[i + 1]) {
      opts.out = path.resolve(argv[++i]);
    } else if (arg === "--scope" && argv[i + 1]) {
      opts.scope = argv[++i];
    } else if (arg === "--platform-scope" && argv[i + 1]) {
      opts.platformScope = argv[++i];
    } else if (arg === "--allow-partial") {
      opts.allowPartial = true;
    }
  }
  if (!opts.version) {
    const basePkg = JSON.parse(fs.readFileSync(path.join(repoRoot, "npm", "package.json"), "utf8"));
    opts.version = basePkg.version;
  }
  if (opts.scope && !opts.scope.startsWith("@")) {
    opts.scope = `@${opts.scope}`;
  }
  if (opts.platformScope && !opts.platformScope.startsWith("@")) {
    opts.platformScope = `@${opts.platformScope}`;
  }
  return opts;
}

function findBinary(distDir, target) {
  const binName = `htbmd${target.ext}`;
  const directCandidates = [
    path.join(distDir, `htbmd-${target.npmOS}-${target.npmCPU}${target.ext}`),
    path.join(distDir, `htbmd-${target.goos}-${target.goarch}${target.ext}`),
    path.join(distDir, `htbmd_${target.goos}_${target.goarch}`, binName),
  ];
  for (const cand of directCandidates) {
    if (fs.existsSync(cand) && fs.statSync(cand).isFile()) {
      return cand;
    }
  }

  // GoReleaser v2 directory naming: dist/htbmd_<goos>_<goarch>[_v1|_v8.0]/htbmd[.exe]
  if (fs.existsSync(distDir)) {
    const prefix = `htbmd_${target.goos}_${target.goarch}`;
    for (const entry of fs.readdirSync(distDir, { withFileTypes: true })) {
      if (entry.isDirectory() && entry.name.startsWith(prefix)) {
        const cand = path.join(distDir, entry.name, binName);
        if (fs.existsSync(cand) && fs.statSync(cand).isFile()) {
          return cand;
        }
      }
    }
  }
  return null;
}

function copyIfExists(src, dst) {
  if (fs.existsSync(src)) {
    fs.copyFileSync(src, dst);
  }
}

const opts = parseArgs(process.argv.slice(2));
const basePkg = JSON.parse(fs.readFileSync(path.join(repoRoot, "npm", "package.json"), "utf8"));
const baseName = basePkg.name || "htb2md";
const pkgName = opts.scope ? `${opts.scope}/${baseName}` : baseName;
const subPrefix = opts.platformScope ? `${opts.platformScope}/htbmd` : `${pkgName}`;

fs.rmSync(opts.out, { recursive: true, force: true });
fs.mkdirSync(opts.out, { recursive: true });

const optionalDeps = {};
const stagedDirs = [];
const missing = [];

for (const t of TARGETS) {
  const suffix = `${t.npmOS}-${t.npmCPU}`;
  const subName = `${subPrefix}-${suffix}`;
  optionalDeps[subName] = opts.version;

  const srcBin = findBinary(opts.dist, t);
  if (!srcBin) {
    missing.push(suffix);
    continue;
  }

  const subDir = path.join(opts.out, `htbmd-${suffix}`);
  const binDir = path.join(subDir, "bin");
  fs.mkdirSync(binDir, { recursive: true });

  const dstBin = path.join(binDir, `htbmd${t.ext}`);
  fs.copyFileSync(srcBin, dstBin);
  if (t.ext === "") {
    fs.chmodSync(dstBin, 0o755);
  }
  copyIfExists(path.join(repoRoot, "LICENSE"), path.join(subDir, "LICENSE"));

  const osList = t.npmOS === "linux" ? ["linux", "android"] : [t.npmOS];
  const subPkg = {
    name: subName,
    version: opts.version,
    description: `Prebuilt ${t.npmOS}/${t.npmCPU} binary for ${pkgName}`,
    license: basePkg.license || "MIT",
    repository: basePkg.repository,
    os: osList,
    cpu: [t.npmCPU],
    files: ["bin/", "LICENSE"],
    preferUnplugged: true,
  };
  fs.writeFileSync(path.join(subDir, "package.json"), JSON.stringify(subPkg, null, 2) + "\n");
  stagedDirs.push({ name: subName, dir: subDir, bin: srcBin });
}

if (missing.length > 0 && !opts.allowPartial) {
  console.error(`[stage-packages] Missing compiled binaries in ${opts.dist}: ${missing.join(", ")}`);
  console.error("Build all 6 targets first or pass --allow-partial for local dev testing.");
  process.exit(1);
}

// Stage main launcher package
const mainDir = path.join(opts.out, "htbmd");
fs.mkdirSync(path.join(mainDir, "bin"), { recursive: true });
const launcherDst = path.join(mainDir, "bin", "htbmd.js");
fs.copyFileSync(path.join(repoRoot, "npm", "bin", "htbmd.js"), launcherDst);
fs.chmodSync(launcherDst, 0o755);
copyIfExists(path.join(repoRoot, "README.md"), path.join(mainDir, "README.md"));
copyIfExists(path.join(repoRoot, "LICENSE"), path.join(mainDir, "LICENSE"));

const mainPkg = {
  ...basePkg,
  name: pkgName,
  version: opts.version,
  optionalDependencies: optionalDeps,
};
fs.writeFileSync(path.join(mainDir, "package.json"), JSON.stringify(mainPkg, null, 2) + "\n");

console.log(`[stage-packages] Staged ${pkgName}@${opts.version} into ${opts.out}`);
for (const item of stagedDirs) {
  console.log(`  [+] ${item.name} <- ${path.relative(repoRoot, item.bin)}`);
}
if (missing.length > 0) {
  console.log(`  [!] Skipped (partial mode): ${missing.join(", ")}`);
}
console.log(`  [+] ${pkgName} (main launcher)`);
