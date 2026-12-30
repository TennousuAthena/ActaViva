"""Write a `go build -overlay` that lets HarmonyOS load a Go library.

Go keeps g in initial-exec TLS on arm64 Linux, which musl refuses in a library
loaded after the program started. The overlay asks the loader for the slot
(TLSDESC) instead. musl also starts a library without argc and argv, so the
runtime gets empty ones. See golang.org/issue/71953; drop this once Go does it.

Every replaced block must match the installed Go exactly, or this stops.
Usage: overlay.py <GOROOT> <output directory>
"""
import json
import pathlib
import sys

go, out = pathlib.Path(sys.argv[1]) / "src/runtime", pathlib.Path(sys.argv[2])
here = pathlib.Path(__file__).resolve().parent
out.mkdir(parents=True, exist_ok=True)


def replace(text, old, new, name):
    if text.count(old) != 1:
        sys.exit(f"{name}: this Go version changed its thread setup. Check the HarmonyOS overlay before building.")
    return text.replace(old, new)


access = """	MRS_TPIDR_R0
#ifdef TLS_darwin
	// Darwin sometimes returns unaligned pointers
	AND	$0xfffffffffffffff8, R0
#endif
	MOVD	runtime·tls_g(SB), R27
"""
dynamic = """	MOVD	_cgo_tlsdesc_g(SB), R0
	BL	(R0)
	WORD	$0xd53bd05b // MRS TPIDR_EL0, R27
"""
tls = (go / "tls_arm64.s").read_text()
for use in ("	MOVD	(R0)(R27), g\n", "	MOVD	g, (R0)(R27)\n"):
    tls = replace(tls, access + use, dynamic + use, "tls_arm64.s")
start = replace((go / "asm_arm64.s").read_text(),
                "	MOVD	R0, _rt0_arm64_lib_argc<>(SB)\n	MOVD	R1, _rt0_arm64_lib_argv<>(SB)\n",
                "	MOVD	ZR, _rt0_arm64_lib_argc<>(SB)\n	MOVD	$ohos_no_args<>(SB), R1\n	MOVD	R1, _rt0_arm64_lib_argv<>(SB)\n",
                "asm_arm64.s")
# argv, envp and auxv, all empty: sysargs then reads /proc/self/auxv.
start += "\nGLOBL ohos_no_args<>(SB), NOPTR|RODATA, $64\n"
(out / "tls_arm64.s").write_text(tls)
(out / "asm_arm64.s").write_text(start)
files = {
    go / "tls_arm64.s": out / "tls_arm64.s",
    go / "asm_arm64.s": out / "asm_arm64.s",
    go / "cgo/ohos_tls.go": here / "tls.go.txt",
    go / "cgo/gcc_ohos_tls_arm64.S": here / "tls_arm64.S",
}
(out / "overlay.json").write_text(json.dumps({"Replace": {str(k): str(v) for k, v in files.items()}}, indent=1))
print(out / "overlay.json")
