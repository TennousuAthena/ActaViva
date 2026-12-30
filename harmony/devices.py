"""Split an API 26 application into device-specific entry HAPs in staging.

Phones reject an executableBinaryPaths declaration during installation, even
when the app never invokes it (CheckHapBinInstallCondition, 9568449). Keep
'entry' on PC so the application and its files survive in-place upgrades.
"""
import json
from pathlib import Path
import shutil
import sys


def update(path, edit):
    doc = json.loads(path.read_text())
    edit(doc)
    path.write_text(json.dumps(doc, indent=2) + '\n')


def mobile(doc):
    module = doc['module']
    module['name'] = 'handheld'
    module['deviceTypes'] = ['phone', 'tablet']
    del module['executableBinaryPaths']
    module['requestPermissions'] = [p for p in module['requestPermissions']
                                    if p['name'] != 'ohos.permission.INHERIT_PARENT_PERMISSION']
    ability = module['abilities'][0]
    for key in ('minWindowWidth', 'minWindowHeight', 'metadata'):
        del ability[key]
    ability['orientation'] = 'auto_rotation'
    ability['backgroundModes'] = ['audioRecording']
    module['requestPermissions'].append({'name': 'ohos.permission.KEEP_BACKGROUND_RUNNING'})


def dependencies(doc):
    doc['name'] = 'handheld'
    doc['dependencies']['libactaviva_session.so'] = 'file:./src/main/cpp/types/libactaviva_session'


def project(doc):
    doc['modules'].append(dict(doc['modules'][0], name='handheld', srcPath='./handheld'))


root = Path(sys.argv[1])
entry = root / 'entry'
handheld = root / 'handheld'
handheld.mkdir(exist_ok=True)
for name in ('build-profile.json5', 'oh-package.json5', 'hvigorfile.ts'):
    shutil.copyfile(entry / name, handheld / name)
for name in ('src', 'libs'):
    dest = handheld / name
    if dest.exists():
        shutil.rmtree(dest)
    shutil.copytree(entry / name, dest, ignore=shutil.ignore_patterns('library.bin'))

update(handheld / 'src/main/module.json5', mobile)
update(root / 'build-profile.json5', project)
# Both modules enter pages/Index. Keep only the platform's page and native
# dependency in each HAP, so loading the PC never initializes the Go runtime.
phone = handheld / 'src/main/ets'
(phone / 'pages/Mobile.ets').replace(phone / 'pages/Index.ets')
update(handheld / 'oh-package.json5', dependencies)
for path in ('src/main/ets/pages/Mobile.ets', 'src/main/ets/Session.ets', 'src/main/ets/RecordingTask.ets',
             'libs/arm64-v8a/libactaviva_core.so', 'libs/arm64-v8a/libactaviva_session.so'):
    (entry / path).unlink()
