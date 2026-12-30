# TinyASR desktop runtime

Vendored from [dkaraush/tinyasr](https://github.com/dkaraush/tinyasr/tree/c2e03f26442ab2e4b9e14c3919a85eede2f86d84), commit **c2e03f26442ab2e4b9e14c3919a85eede2f86d84** ([Apache-2.0](rust/LICENSE)). This is a local crate with zero Cargo dependencies. Never substitute the unrelated license of the registry release with the same version number. No model or test audio belongs in this directory.

ActaViva changes the crate to an offline C ABI v10 cdylib, adds a macOS linker workaround in build.rs, selects Units::Char for ja and yue in model.rs and exports Silero frame probabilities from ffi.rs. The separately downloaded [model revision](https://huggingface.co/TelegramMessenger/TinyASR/tree/0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239) is pinned by SHA-256 in [tiny_packs.go](../../internal/core/tiny_packs.go).

MyGo builds and packages the library on desktop. For a host build, install stable Rust with edition 2024 support and run:

    ./node_modules/.bin/mygo native build -target host ./modules/tinyasr

For Linux cross-builds install Zig and cargo-zigbuild and add x86_64-unknown-linux-gnu and aarch64-unknown-linux-gnu with rustup. Windows builds from Unix use x86_64-pc-windows-gnu and aarch64-pc-windows-gnullvm. Native Windows builds use MSVC. Go-only builds can run without the library and omit the lightweight tier.

For HarmonyOS (`aarch64-unknown-linux-ohos`) and iOS (`aarch64-apple-ios`, `aarch64-apple-ios-sim`), run:

    bash modules/tinyasr/build.sh ohos
    bash modules/tinyasr/build.sh ios

HarmonyOS builds `libtinyasr.so`, loads it at runtime via `dlopen` (`tinyasr_ohos.go`), and packages it into the HAP alongside `library.bin` (`harmony/build.sh`). iOS builds static `libtinyasr.a` slices and `TinyASR.xcframework`, linked statically via cgo (`tinyasr_ios.go`) to avoid embedded dynamic framework signing and dyld startup overhead.

Set ACTAVIVA_TINY_FIXTURES to a local synthetic WAV fixture directory and ACTAVIVA_TINY_PACKS to a directory containing the compressed zh, en-ru-uk, ja and yue packs, Silero and TinyLID. Run CGO_ENABLED=0 go test -v -count=1 -run TestTiny ./internal/core. MYGO_NATIVE_TINYASR can point to the host build explicitly. The live test uses a disposable library, checks every hash and makes no network requests.

Minimal cross-platform verification runners live in `modules/tinyasr/verify/`:

    go run ./modules/tinyasr/verify/cmd <packs-dir> <zh.wav> <ja.wav>
    bash modules/tinyasr/verify/ohos/run.sh <hdc-target> <packs-dir> <audio-dir>
    bash modules/tinyasr/verify/ios/run.sh <simulator-udid> <packs-dir> <audio-dir>
