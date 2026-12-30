// ActaViva: the macOS 27.3 linker can misalign the LINKEDIT string pool
// with chained fixups, which dyld rejects when loading a plugin.
fn main() {
    if std::env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("macos") {
        println!("cargo:rustc-link-arg=-Wl,-no_fixup_chains");
    }
}
