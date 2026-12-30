"""Verify both device APKs without installing them or contacting any device."""
import os
from pathlib import Path
import re
import subprocess
import tempfile
import zipfile

sdk = Path(os.environ['ANDROID_HOME']) / 'build-tools/36.0.0'
llvm = next(Path(os.environ['ANDROID_NDK_HOME']).glob('toolchains/llvm/prebuilt/*/bin'))
base = Path('build/mobile/gradle/app/outputs/apk')
methods = ('Open', 'Close', 'Call', 'Cancel', 'Answer', 'Advance')
exports = {
    'libtinyasr.so': {'tinyasr_version', 'tinyasr_load', 'tinyasr_file_push', 'tinylid_detect', 'actaviva_vad'},
    'libactaviva_core.so': {'ActaViva' + m for m in methods} | {'ActaVivaFree'},
    'libactaviva_session.so': {'Java_moe_kiwi_actaviva_core_Library_native' + m for m in methods} | {'JNI_OnLoad'},
}


def read(tool, *args):
    return subprocess.check_output([tool, *args], text=True)


def check(apk, signed):
    manifest = read(sdk / 'aapt', 'dump', 'xmltree', apk, 'AndroidManifest.xml')
    app = read(sdk / 'aapt', 'dump', 'badging', apk)
    assert app.startswith("package: name='moe.kiwi.actaviva' ") and "sdkVersion:'29'" in app
    assert 'android.permission.INTERNET' in app and 'android.permission.READ_PHONE_STATE' not in app
    assert re.search(r'android:usesCleartextTraffic.*0x0$', manifest, re.M)
    assert 'android.permission.BIND_JOB_SERVICE' in manifest
    for perm in ('RECORD_AUDIO', 'FOREGROUND_SERVICE_MICROPHONE', 'FOREGROUND_SERVICE', 'WAKE_LOCK', 'RUN_USER_INITIATED_JOBS'):
        assert 'android.permission.' + perm + "'" in app
    assert re.search(r'android:allowBackup.*0x0$', manifest, re.M)
    assert re.search(r'android:foregroundServiceType.*0x80$', manifest, re.M)
    read(sdk / 'zipalign', '-c', '-P', '16', '4', apk)
    verify = subprocess.run([sdk / 'apksigner', 'verify', apk], capture_output=True)
    assert verify.returncode == 0 if signed else b'Missing META-INF/MANIFEST.MF' in verify.stderr
    assert not Path('internal/core/sample').exists()
    with zipfile.ZipFile(apk) as z, tempfile.TemporaryDirectory() as d:
        libraries = [name for name in z.namelist() if name.endswith('.so')]
        assert set(exports) <= {Path(name).name for name in libraries}
        assert not any(k.endswith(('.m4a', '.wav', '.pcm', '.tzf.gz', '.onnx.gz', '.bin.gz')) for k in z.namelist())
        for name in z.namelist():
            if name.endswith('.dex'):
                assert b'synthetic-storage-probe' not in z.read(name)
        for name in libraries:
            assert name.startswith('lib/arm64-v8a/')
            path = Path(z.extract(name, d))
            loads = [l for l in read(llvm / 'llvm-readelf', '-lW', path).splitlines() if l.strip().startswith('LOAD')]
            assert loads and all(int(l.split()[-1], 16) >= 16384 for l in loads), name
            if path.name in exports:
                symbols = read(llvm / 'llvm-nm', '-D', '--defined-only', path)
                assert exports[path.name] <= {line.split()[-1] for line in symbols.splitlines()}
        print('PASS', apk.name, 'signed' if signed else 'unsigned', app.splitlines()[0])
        print('PASS permissions, backup disabled, JNI, no fixture audio or test key, 16 KiB ZIP and ELF alignment:', libraries)


check(base / 'debug/app-debug.apk', True)
check(base / 'release/app-release-unsigned.apk', False)
