import { execSync } from "node:child_process";
import { defineConfig } from "mygo-cli";

// Signed with this Mac's Apple Development identity when it has one:
// macOS keeps the microphone and system-audio permissions by the signature,
// and an ad hoc one changes with every build. MACOS_SIGNING_IDENTITY picks
// another; without either it's ad hoc.
function signingIdentity(): string | undefined {
  if (process.env.MACOS_SIGNING_IDENTITY) return process.env.MACOS_SIGNING_IDENTITY;
  try {
    const ids = execSync("security find-identity -v -p codesigning", { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] });
    return /"Apple Development: /.test(ids) ? "Apple Development" : undefined;
  } catch {
    return undefined;
  }
}

export default defineConfig({
  name: "ActaViva",
  slug: "actaviva",
  identifier: "moe.kiwi.actaviva",
  version: "0.8.4",
  main: "./cmd/actaviva",
  updates: {
    github: "TennousuAthena/ActaViva",
    publicKey: "wjQSKFGOst8BhooldcTnQVNvyWX+Pov1/G2ou+JN46c=",
    deltas: 0,
  },
  copyright: "© 2026",
  // `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
  // buildCommand and embeds frontendDist into the app.
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
  resourcesExclude: ["icon.svg", "AppIcon.icon"],
  // actaviva://r/<id>?t=<seconds> opens a recording at a second: exported
  // Markdown links there. jide:// is the same, for Markdown exported while
  // the English name was Jide.
  urlSchemes: ["actaviva", "jide"],
  // The icon as an Icon Composer document, which macOS draws in its own
  // shape and in the appearance the user picked; elsewhere, resources/icon.png.
  // The languages are those of internal/i18n; what macOS says
  // of the app in each is in resources/darwin/<language>.lproj.
  macos: {
    signingIdentity: signingIdentity(), icon: "resources/AppIcon.icon",
    infoPlist: { CFBundleDevelopmentRegion: "en", CFBundleLocalizations: ["zh-Hans", "zh-Hant", "en"] },
  },
  windows: { installerInclude: "scripts/installer.nsh" },
  // WebKitGTK uses GStreamer for M4A playback. The MP4 demuxer is in
  // plugins-good, the AAC decoder in libav. FFmpeg's CLI stays optional.
  linux: {
    command: "actaviva",
    depends: {
      deb: ["gstreamer1.0-plugins-base", "gstreamer1.0-plugins-good", "gstreamer1.0-libav", "gstreamer1.0-pulseaudio | gstreamer1.0-alsa | gstreamer1.0-pipewire"],
      rpm: ["gstreamer1-plugins-base", "gstreamer1-plugins-good", "gstreamer1-plugin-libav"],
      arch: ["gst-plugins-base", "gst-plugins-good", "gst-libav"],
    },
  },
  // "Open With" and the Dock icon take recordings and videos to import.
  fileAssociations: [
    { ext: ["m4a", "mp3", "wav", "aac", "flac", "ogg", "opus", "amr", "caf", "aiff"], name: "录音", role: "Viewer", platforms: ["darwin"] },
    { ext: ["mp4", "mov", "m4v", "mkv", "webm"], name: "视频", role: "Viewer", platforms: ["darwin"] },
  ],
});
