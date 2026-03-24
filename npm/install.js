#!/usr/bin/env node

const { execSync } = require("child_process");
const fs = require("fs");
const https = require("https");
const path = require("path");
const os = require("os");

const VERSION = require("./package.json").version;
const REPO = "logpane/lpx";

function getPlatformSuffix() {
  const platform = os.platform();
  const arch = os.arch();

  if (platform === "linux" && arch === "x64") return "linux-amd64";
  if (platform === "darwin" && arch === "arm64") return "darwin-arm64";
  if (platform === "win32" && arch === "x64") return "windows-amd64";

  throw new Error(
    `Unsupported platform: ${platform}-${arch}. ` +
      `Download manually from https://github.com/${REPO}/releases`
  );
}

function download(url, dest) {
  return new Promise((resolve, reject) => {
    const follow = (url) => {
      https
        .get(url, (res) => {
          if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
            follow(res.headers.location);
            return;
          }
          if (res.statusCode !== 200) {
            reject(new Error(`Download failed: HTTP ${res.statusCode} from ${url}`));
            return;
          }
          const file = fs.createWriteStream(dest);
          res.pipe(file);
          file.on("finish", () => {
            file.close(resolve);
          });
        })
        .on("error", reject);
    };
    follow(url);
  });
}

async function main() {
  const suffix = getPlatformSuffix();
  const ext = os.platform() === "win32" ? ".exe" : "";
  const binaryName = `lpx-${suffix}${ext}`;
  const url = `https://github.com/${REPO}/releases/download/v${VERSION}/${binaryName}`;
  const binDir = path.join(__dirname, "bin");
  const dest = path.join(binDir, `lpx${ext}`);

  if (fs.existsSync(dest)) {
    return;
  }

  fs.mkdirSync(binDir, { recursive: true });

  console.log(`[lpx] Downloading ${binaryName} v${VERSION}...`);

  try {
    await download(url, dest);
    fs.chmodSync(dest, 0o755);
    console.log("[lpx] Installed successfully.");
  } catch (err) {
    console.error(`[lpx] Failed to download binary: ${err.message}`);
    console.error(`[lpx] Download manually from: https://github.com/${REPO}/releases`);
    process.exit(1);
  }
}

main();
