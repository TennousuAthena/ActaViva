// Resources for the Android build. Run from the repository root via scripts/mobile.sh.
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";

const out = "build/mobile/android-res";
for (const folder of ["font", "drawable", "mipmap-nodpi", "raw", "xml"]) mkdirSync(out + "/" + folder, {recursive: true});
copyFileSync("resources/icon.png", out + "/mipmap-nodpi/actaviva.png");
copyFileSync("resources/licenses.txt", out + "/raw/licenses.txt");
copyFileSync("LICENSE", out + "/raw/license.txt");
for (const [suffix, code] of [["", "en"], [".zh-CN", "zh"], [".zh-TW", "tw"]])
  copyFileSync("docs/privacy" + suffix + ".md", out + "/raw/privacy_" + code + ".txt");
writeFileSync(out + "/xml/locales.xml", '<locale-config xmlns:android="http://schemas.android.com/apk/res/android"><locale android:name="en"/><locale android:name="zh-Hans"/><locale android:name="zh-Hant"/></locale-config>');
for (const [source, target] of [
  ["geist-sans/Geist-Regular", "geist"], ["geist-sans/Geist-SemiBold", "geist_semibold"],
  ["geist-mono/GeistMono-Regular", "geist_mono"],
]) copyFileSync("node_modules/geist/dist/fonts/" + source + ".ttf", out + "/font/" + target + ".ttf");

for (const name of ["Playlist", "Checklist", "ChatRoundDots", "Soundwave", "Microphone", "Pause", "Play", "Stop", "ArrowLeft", "Filter", "Search", "More", "Backward15Seconds", "Forward15Seconds", "X", "User", "Add"]) {
  const source = readFileSync("node_modules/reicon-preact/icons/" + name + ".js", "utf8");
  const weight = ["Pause", "Play", "Stop", "Microphone"].includes(name) ? "F" : "O";
  const group = source.match(new RegExp(weight + ": \x60([^\x60]+)\x60"))![1]!;
  const paint = group.includes("stroke=")
    ? 'android:strokeColor="#FF000000" android:strokeWidth="1.5" android:strokeLineJoin="round" android:strokeLineCap="round"'
    : 'android:fillColor="#FF000000"';
  const paths = [...group.matchAll(/<path [^>]*?d="([^"]+)"[^>]*>/g)].map(([element, d]) =>
    '<path ' + paint + ' android:fillType="' + (element.includes("evenodd") ? "evenOdd" : "nonZero") + '" android:pathData="' + d + '"/>');
  if (!paths.length || group.includes("<circle") || group.includes("<line")) throw Error(name);
  writeFileSync(out + "/drawable/ic_" + name.toLowerCase() + ".xml",
    '<vector xmlns:android="http://schemas.android.com/apk/res/android" android:width="24dp" android:height="24dp" android:viewportWidth="24" android:viewportHeight="24">' + paths.join("") + '</vector>');
}
