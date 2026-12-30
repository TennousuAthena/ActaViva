"""UI tests against the disposable AVD created by run.sh. No device discovery."""
from collections import Counter
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import threading
import io
import json
import os
import pathlib
import re
import subprocess
import sys
import struct
import time
import wave
import xml.etree.ElementTree as ET

mode, work, output = sys.argv[1:]
app = 'moe.kiwi.actaviva.simulation'
command = ['adb', '-P', '5139', '-s', 'emulator-5576']


def adb(*args, data=None):
    for _ in range(5):
        r = subprocess.run([*command, *args], input=data, capture_output=True, timeout=25)
        if r.returncode == 0: return r.stdout
        if b"not found" not in r.stderr and b"offline" not in r.stderr: break
        time.sleep(.8)
    if args[-1] == 'files/state': return b'{}'
    raise AssertionError((args, r.stdout[:120], r.stderr[:160]))


def shell(*args):
    return adb('shell', *args).decode().strip()


def msg(text):
    print(mode, text, flush=True)


def file(name, text):
    assert re.fullmatch('[a-zA-Z-]+', text) and name in ('command','lang')
    shell('run-as', app, 'sh', '-c', "'echo " + text + " > files/input && mv files/input files/" + name + "'")


def state():
    try:
        return json.loads(shell('run-as', app, 'cat', 'files/state'))
    except (ValueError, subprocess.CalledProcessError):
        return {}


def wait(**checks):
    for _ in range(75):
        actual = state()
        if actual.get('error'):
            raise AssertionError(actual)
        if all(actual.get(key) == val for key, val in checks.items()):
            return actual
        time.sleep(.2)
    raise AssertionError((checks, actual))


def capture(name):
    time.sleep(.7)
    png = adb('exec-out', 'screencap', '-p')
    assert png.startswith(b'\x89PNG')
    path = pathlib.Path(output) / (mode + '-' + name + '.png')
    path.write_bytes(png)
    width, height = struct.unpack('>II', png[16:24])
    if name != 'failure':
        assert (width > height) == name.endswith('-landscape'), (name, width, height)
    msg(name)


def tap(label, action=False):
    for _ in range(3):
        dump = shell('uiautomator', 'dump', '/data/local/tmp/window.xml')
        if 'ERROR' in dump:
            continue
        nodes = list(ET.fromstring(shell('cat', '/data/local/tmp/window.xml')).iter('node'))
        if action:
            nodes = [n for n in nodes if n.get('content-desc') == label]
        for node in nodes:
            if label in (node.get('text'), node.get('content-desc')):
                x, y, xx, yy = map(int, re.findall('[0-9]+', node.get('bounds')))
                msg(('tap', label, x, y, xx, yy))
                shell('input', 'tap', str((x + xx) // 2), str((y + yy) // 2))
                time.sleep(.5)
                return
    raise AssertionError(('button unavailable', label))


def stop():
    shell('am', 'force-stop', app)
    shell('run-as', app, 'rm', '-f', 'files/state')


def launch(lang='zh-Hans-CN'):
    shell('run-as', app, 'mkdir', '-p', 'files', 'no_backup')
    file('lang', lang)
    result = shell('am', 'start', '-W', '-n', app + '/moe.kiwi.actaviva.MainActivity')
    assert 'Error:' not in result, result


def rotate(landscape):
    turn = int(landscape == (mode == 'phone'))
    # Pixel Tablet applies posture-specific auto-rotate settings after boot.
    # Set the virtual accelerometer too, so a posture update keeps the same orientation.
    for _ in range(6):
        adb('emu', 'sensor', 'set', 'acceleration', '9.81:0:0' if turn else '0:9.81:0')
        shell('wm', 'user-rotation', 'lock', str(turn))
        time.sleep(1.5)
        width, height = struct.unpack('>II', adb('exec-out', 'screencap', '-p')[16:24])
        if (width > height) == landscape:
            return
    raise AssertionError((width, height, landscape))


def connected(enabled):
    # Disposable emulator only. Keep the adb reverse transport intact.
    shell('cmd', 'connectivity', 'airplane-mode', 'disable' if enabled else 'enable')
    for route in ('wifi', 'data'):
        shell('svc', route, 'enable' if enabled else 'disable')


def verify():
    assert shell('getprop', 'ro.kernel.qemu') == '1'
    msg(shell('wm', 'size') + ' / ' + shell('wm', 'density'))
    shell('pm', 'grant', app, 'android.permission.POST_NOTIFICATIONS')
    # Only rotate the foreground app. A fresh Pixel Tablet can keep the lock
    # screen in landscape for a few seconds after sys.boot_completed.
    shell('input', 'keyevent', 'KEYCODE_WAKEUP')
    shell('wm', 'dismiss-keyguard')
    launch()
    wait(guide=True, count=0, online=True)
    connected(False)
    try: wait(online=False)
    finally: connected(True)
    wait(online=True)
    msg('PASS network change callbacks')
    shell('wm', 'dismiss-keyguard')
    rotate(False)
    capture('guide')
    tap('暂不导入')
    wait(guide=False)
    capture('empty')
    file('command', 'keys')
    for _ in range(60):
        if shell('run-as', app, 'cat', 'files/saved', '2>/dev/null', '||', 'true') == 'encrypted':
            break
        time.sleep(.2)
    else:
        raise AssertionError('key not saved')
    stop()
    launch()
    wait(guide=False, count=0, key=True)
    time.sleep(1.2)
    for path in ['no_backup/library/settings.json', 'no_backup/credentials']:
        data = adb('exec-out', 'run-as', app, 'cat', path)
        assert data and b'synthetic-storage-probe' not in data
    msg('PASS Android Keystore, no plaintext, relaunch')
    tap('录音', action=True)
    wait(phase='Running')
    time.sleep(1.2)
    capture('recording')
    tap('暂停')
    paused = wait(phase='Paused')
    file('command', 'unmute')
    time.sleep(.8)
    assert wait(phase='Paused')['samples'] == paused['samples']
    tap('继续')
    wait(phase='Running')
    shell('input', 'keyevent', 'KEYCODE_HOME')
    time.sleep(1)
    before = wait(phase='Running')['samples']
    time.sleep(1)
    assert wait(phase='Running')['samples'] > before
    assert 'isForeground=true' in shell('dumpsys', 'activity', 'services', app)
    probe = 'moe.kiwi.actaviva.load'
    shell('am', 'start', '-W', '-n', probe + '/.PlaybackProbe')
    time.sleep(1)
    assert shell('run-as', probe, 'cat', 'files/playing') == 'yes'
    before = wait(phase='Running')['samples']
    time.sleep(.8)
    assert wait(phase='Running')['samples'] > before
    shell('am', 'force-stop', probe)
    msg('PASS other app playing a muted track with permanent audio focus')
    file('command', 'mute')
    frozen = wait(phase='Interrupted')['samples']
    launch()
    capture('interrupted')
    assert wait(phase='Interrupted')['samples'] == frozen
    file('command', 'unmute')
    wait(phase='Running')
    tap('返回')
    capture('mini')
    tap('停止')
    result = wait(count=1, phase='Idle', detail=True, gaps=1)
    assert result['duration'] > frozen/16000
    capture('gaps')
    msg('PASS pause, background foreground-service, transient interruption, resume, save')
    tap('播放')
    wait(playing=True)
    time.sleep(.7)
    assert state()['position'] > .25
    tap('暂停')
    wait(playing=False)
    tap('返回')
    wait(detail=False)
    tap('录音', action=True)
    wait(phase='Running')
    time.sleep(1.5)
    file('command', 'mute')
    lost = wait(phase='Interrupted')['samples']
    stop()
    launch()
    wait(count=2, key=True, guide=False)
    stop()
    launch()
    wait(count=2, key=True)
    capture('recovered')
    paths = shell('run-as', app, 'find', 'no_backup/library', '-name', 'audio.wav').splitlines()
    assert len(paths) == 2
    sizes = []
    for path in paths:
        audio = adb('exec-out', 'run-as', app, 'cat', path)
        with wave.open(io.BytesIO(audio)) as f:
            assert (f.getframerate(),f.getsampwidth(),f.getnchannels()) == (16000,2,1)
            sizes.append(f.getnframes())
        gap = json.loads(shell('run-as', app, 'cat', str(pathlib.Path(path).with_name('interruptions.json'))))
        assert len(gap) == 1 and gap[0]['frame'] in (frozen,lost)
        if gap[0]['frame'] == frozen:
            assert gap[0]['resumed'] > gap[0]['interrupted']
    assert sorted(sizes) == sorted([lost, round(result['duration']*16000)])
    msg('PASS muted media playback, kill and recovery, exact PCM frames ' + str(sizes))
    tap('录音', action=True)
    wait(phase='Running')
    time.sleep(1.8)
    writing = wait(phase='Running')['samples']
    stop()
    launch()
    wait(count=3, key=True, guide=False)
    new = set(shell('run-as', app, 'find', 'no_backup/library', '-name', 'audio.wav').splitlines()) - set(paths)
    assert len(new) == 1
    with wave.open(io.BytesIO(adb('exec-out', 'run-as', app, 'cat', new.pop()))) as f:
        assert f.getnframes() >= writing > 0
        msg('PASS force-stop during writes, observed %d frames, recovered %d' % (writing, f.getnframes()))
    stop()
    shell('pm', 'clear', app)
    shell('settings', 'put', 'system', 'font_scale', '2.0')
    try:
        launch()
        wait(guide=True, count=0)
        assert any(n.get('text') == '导入示例录音？' for n in nodes()), 'missing guide title'
        capture('guide-large')
    finally:
        shell('settings', 'put', 'system', 'font_scale', '1.0')
        time.sleep(.5)
    tap('导入示例')
    sample = wait(guide=False, count=1, detail=True)
    capture('guide-sample')
    assert any(n.get('text') == '示例录音无声' for n in nodes()), 'missing silent sample notice'
    assert not sample.get('archive') and not shell('run-as', app, 'find', 'no_backup/library/recordings', '-name', 'audio.m4a')
    assert len(shell('run-as', app, 'find', 'no_backup/library/recordings', '-name', 'audio.wav').splitlines()) == 1
    tap('更多')
    assert not any(n.get('text') == '重新转写' for n in nodes()), 'silent sample must not offer retranscribe'
    shell('input', 'keyevent', 'KEYCODE_BACK')
    msg('PASS first-run import sample path, 2.0x guide and silent sample guards')
    stop()
    shell('pm', 'clear', app)
    shell('run-as', app, 'mkdir', '-p', 'no_backup')
    adb('shell', '-T', 'run-as', app, 'tar', '-C', 'no_backup', '-xf', '-', data=(pathlib.Path(work)/'library.tar').read_bytes())
    launch()
    wait(count=7, guide=False)
    capture('home-portrait')
    tap('筛选录音')
    capture('filter')
    tap('会议')
    capture('filtered')
    tap('会议')
    tap('筛选录音')
    tap('项目')
    capture('folder')
    tap('项目')
    tap('搜索录音')
    shell('input', 'text', 'studio')
    shell('input', 'keyevent', 'KEYCODE_ENTER')
    wait(rows=1)
    capture('search')
    tap('清除')
    wait(rows=7)
    tap('图书馆周末开放讨论')
    wait(detail=True)
    capture('notes')
    tap('更多')
    capture('menu')
    shell('input', 'keyevent', 'KEYCODE_BACK')
    tap('原文')
    capture('transcript')
    tap('思维导图')
    capture('outline')
    tap('00:14')
    assert abs(state()['position']-14) < .1
    capture('jump')
    tap('返回')
    rotate(True)
    capture('home-landscape')
    tap('图书馆周末开放讨论')
    wait(detail=True)
    capture('detail-landscape')
    tap('返回')
    rotate(False)
    shell('cmd', 'uimode', 'night', 'yes')
    time.sleep(1)
    capture('home-dark')
    tap('图书馆周末开放讨论')
    capture('detail-dark')
    stop()
    shell('cmd', 'uimode', 'night', 'no')
    for language, tag in [('en-US','english'),('zh-Hant-TW','traditional'),('zh-Hans-CN','large')]:
        if tag == 'large': shell('settings', 'put', 'system', 'font_scale', '2.0')
        launch(language)
        wait(count=7, guide=False)
        capture('home-' + tag)
        stop()
    msg('PASS library, filters, search, map seek, languages, rotation, appearance, accessibility')



def nodes():
    for _ in range(4):
        if 'ERROR' not in shell('uiautomator', 'dump', '/data/local/tmp/window.xml'):
            return list(ET.fromstring(shell('cat', '/data/local/tmp/window.xml')).iter('node'))
    raise AssertionError('no UI tree')


def click(node, long=False, frac=.5):
    x, y, xx, yy = map(int, re.findall(r'\d+', node.get('bounds')))
    p = (str(int(x + frac * (xx - x))), str((y + yy) // 2))
    if long:
        shell('input', 'swipe', *p, *p, '800')
    else:
        shell('input', 'tap', *p)
    time.sleep(.5)


def scroll():
    w, h = map(int, re.findall(r'\d+', shell('wm', 'size'))[-2:])
    shell('input', 'swipe', str(w // 2), str(int(h * .75)), str(w // 2), str(int(h * .35)), '380')
    time.sleep(.55)


def choose(label, long=False, frac=.5):
    for _ in range(5):
        ui = nodes()
        for n in ui:
            if label in (n.get('text'), n.get('content-desc')):
                msg(('choose', label))
                click(n, long, frac)
                return
        scroll()
    raise AssertionError((label, [n.get('text') for n in ui if n.get('text')]))


def fill(text, index=0):
    fields = [n for n in nodes() if n.get('class') == 'android.widget.EditText']
    click(fields[index])
    if fields[index].get('text'):
        shell('input', 'keyevent', 'KEYCODE_MOVE_END', *(['KEYCODE_DEL'] * 80))
    shell('input', 'text', text)
    time.sleep(.4)
    if 'mInputShown=true' in shell('dumpsys', 'input_method'):
        shell('input', 'keyevent', 'KEYCODE_BACK')
    time.sleep(.5)


def operations():
    shell('settings', 'put', 'system', 'font_scale', '1.0')
    launch()
    wait(count=7)
    tap('图书馆周末开放讨论')
    tap('更多'); tap('改名'); fill('Weekend'); tap('保存')
    wait(newest='Weekend')
    tap('更多'); tap('移到'); tap('移出文件夹')
    wait(folder='')
    tap('更多'); tap('移到'); tap('项目')
    wait(folder='项目')
    tap('更多'); tap('移到'); fill('Reports'); tap('移动')
    wait(folder='Reports')
    tap('更多'); tap('更改类型'); choose('访谈')
    wait(kind='interview')
    tap('纪要')
    tap('周六开放至晚上九点，自习区增加十二个座位。试行两周后收集读者反馈。')
    fill('Revision'); tap('保存'); wait(summary='Revision')
    tap('原文'); tap('嘉慧'); fill('Speaker'); tap('保存'); wait(talker='Speaker')
    choose('今天先确认周末开放的时间，再讨论自习区的座位。', long=True)
    capture('edit'); fill('Corrected'); tap('保存'); wait(firstLine='Corrected')
    tap('更多'); tap('撤销上次修改'); wait(firstLine='今天先确认周末开放的时间，再讨论自习区的座位。')
    stop(); launch(); wait(newest='Weekend', folder='Reports', kind='interview')
    tap('Weekend'); wait(summary='Revision', talker='Speaker')
    tap('更多'); tap('删除'); tap('删除'); wait(count=6)
    stop(); launch(); assert wait(count=6)['newest'] != 'Weekend'
    msg('PASS rename, move, create folder, type, edit notes/speaker/line, undo and delete persisted')
    import_document()
    stop()


def import_document():
    # A private AVD download. The Android document picker grants access to this
    # file only. A stereo source also checks the app's decoder and resampler.
    import math
    stream = io.BytesIO()
    with wave.open(stream, 'wb') as sound:
        sound.setparams((2, 2, 44100, 0, 'NONE', 'not compressed'))
        sound.writeframes(b''.join(struct.pack('<hh', int(8000 * math.sin(i * .1)), 0) for i in range(88200)))
    path = '/sdcard/Download/WeekendTest.wav'
    adb('shell', '-T', 'sh', '-c', "'cat > " + path + "'", data=stream.getvalue())
    shell('am', 'broadcast', '-a', 'android.intent.action.MEDIA_SCANNER_SCAN_FILE', '-d', 'file://' + path)
    time.sleep(1)
    def pick(filename='WeekendTest.wav'):
        tap('导入录音')
        ui = nodes()
        if not any(n.get('text') == filename for n in ui):
            if not any(n.get('text') == 'Downloads' for n in ui):
                tap('Show roots')
            tap('Downloads')
        tap(filename)
    pick()
    wait(count=7, newest='WeekendTest', status='ready')
    tap('WeekendTest')
    result = wait(detail=True)
    assert abs(result['duration'] - 2) < .01, result
    tap('返回')
    pick()
    tap('确定')
    wait(count=7, newest='WeekendTest')
    assert not shell('run-as', app, 'find', 'no_backup/library', '-name', 'incoming.*')
    msg('PASS system document picker, stereo 44.1 kHz conversion, duplicate rejection')
    if os.environ.get('ACTAVIVA_TINY_PACKS'):
        for count, title, ext in [(8,'Spring','m4a'), (9,'Summer','mp3')]:
            filename = title + '.' + ext
            path = '/sdcard/Download/' + filename
            data = pathlib.Path('build/mobile/droid/fixtures', filename).read_bytes()
            adb('shell', '-T', 'sh', '-c', "'cat > " + path + "'", data=data)
            shell('am', 'broadcast', '-a', 'android.intent.action.MEDIA_SCANNER_SCAN_FILE', '-d', 'file://' + path)
            time.sleep(1); pick(filename); wait(count=count, newest=title, status='ready')
            tap(title); result = wait(detail=True); assert 5 < result['duration'] < 8, result
            tap('返回')
        capture('imported'); msg('PASS SAF M4A and MP3')


class Fake(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    calls = Counter()
    packs = Counter()
    minutes = []
    long = False
    hold = threading.Event()
    received = threading.Event()
    def reply(self, data, status=200):
        body = json.dumps(data).encode()
        self.send_response(status)
        self.send_header('Content-type', 'application/json')
        self.send_header('Content-length', str(len(body)))
        self.end_headers()
        try: self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError): pass

    def do_GET(self):
        if self.path.startswith('/packs/'):
            name = self.path.split('/')[-1]
            assert name in ('silero_vad.onnx.gz','tinylid.bin.gz','en-ru-uk.tzf.gz','zh.tzf.gz','ja.tzf.gz')
            self.packs[name] += 1
            file = pathlib.Path(os.environ['ACTAVIVA_TINY_PACKS']) / name
            self.send_response(200); self.send_header('Content-length', str(file.stat().st_size)); self.end_headers()
            with file.open('rb') as f:
                while data := f.read(65536):
                    try: self.wfile.write(data)
                    except (BrokenPipeError, ConnectionResetError): return
            return
        assert self.path == '/v1/models'
        self.calls['list'] += 1
        self.reply({'data': [{'id': 'whisper-1'}, {'id': 'fixture'}]})

    def do_POST(self):
        if not self.long or self.path.endswith("completions"): msg('fixture POST ' + self.path)
        if self.long: time.sleep(.075)
        if self.headers.get('Transfer-Encoding', '') == 'chunked':
            body = b''
            while True:
                n = int(self.rfile.readline().strip(), 16)
                body += self.rfile.read(n)
                self.rfile.read(2)
                if not n: break
        else: body = self.rfile.read(int(self.headers['Content-Length']))
        if self.path == '/v1/audio/transcriptions':
            self.calls['transcribe'] += 1
            assert b'RIFF' in body
            if self.long:
                offset = body.index(b'RIFF') + 44
                minute = struct.unpack_from('<h', body, offset)[0] - 8000
                self.minutes.append(minute)
                if len(self.minutes) in (1, 3):
                    self.hold.set(); self.received.set()
                if len(self.minutes) == 2:
                    self.reply({}, 401); return
            if self.hold.is_set():
                self.received.set()
                while self.hold.is_set(): time.sleep(.05)
            self.reply({'text':'明天开放。', 'segments':[{'start':1.0, 'end':1.9, 'text':'明天开放。'}]})
            return
        assert self.path == '/v1/chat/completions'
        if b'Library catalog (newest first)' in body:
            self.calls['recall'] += 1
            text = json.dumps({'recordings':[{'id':'R1', 'why':'开放'}], 'keywords':['开放']})
        elif b'from their own recordings' in body:
            self.calls['library'] += 1
            text = '明天开放 [R1 L1]'
        elif b'think with one of their recordings' in body:
            self.calls['insight'] += 1
            text = '**开放时间** [L1]'
        elif b'Use only this recording' in body:
            self.calls['ask'] += 1
            text = '明天开放 [L1]'
        else:
            self.calls['notes'] += 1
            text = json.dumps({'kind':'meeting', 'summary':'图书馆明天开放。', 'topics':[{'title':'开放时间', 'points':[{'text':'明天开放。', 'evidence':['L1']}]}],
                               'todos':[{'owner':'我', 'text':'更新开放时间', 'evidence':['L1']}]})
        self.reply({'choices':[{'message':{'role':'assistant', 'content':text}, 'finish_reason':'stop'}]})


def models():
    tap('设置'); capture('settings')
    tap('识别语言'); choose('日语'); wait(language='Japanese')
    tap('识别语言'); choose('自动检测'); wait(language='auto')
    for audio in (True, False):
        tap('选择服务' if audio else '添加大模型')
        if audio: capture('providers')
        choose('自定义')
        fill('http://127.0.0.1:18443/v1', 0 if audio else 1)
        choose('选择模型'); capture('models-asr' if audio else 'models-chat')
        tap('whisper-1' if audio else 'fixture')
        choose('保存')
        capture('consent-audio' if audio else 'consent-text')
        if audio:
            tap('取消'); wait(asr='TinyASR'); choose('保存')
        tap('同意')
        wait(asr='whisper-1') if audio else wait(llm='fixture')
    capture('configured')
    assert Fake.calls == {'list':2}, Fake.calls
    choose('词表'); capture('vocabulary'); tap('添加词条'); fill('Weekend'); tap('保存')
    tap('更多'); tap('删除'); tap('删除'); tap('撤销'); assert any(n.get('text')=='Weekend' for n in nodes()); tap('返回')
    choose('类型和标签'); capture('categories'); tap('返回')
    choose('通用'); capture('general'); tap('返回')
    choose('关于'); capture('about'); tap('隐私政策'); capture('privacy'); tap('关闭'); tap('返回'); tap('返回')


def take():
    tap('录音', action=True)
    wait(phase='Running')
    time.sleep(2.3)
    tap('停止')


def service():
    shell('pm', 'clear', app)
    shell('pm', 'grant', app, 'android.permission.POST_NOTIFICATIONS')
    launch(); wait(guide=True, count=0); tap('暂不导入'); wait(guide=False, online=True)
    models()
    take()
    wait(phase='Idle', count=1, status='ready', todos=1, summary='图书馆明天开放。', firstLine='明天开放。')
    wait(archive=True)
    assert not shell('run-as', app, 'find','no_backup/library','-name','audio.wav')
    capture('processed')
    tap('更多'); tap('问答'); fill('When'); tap('发送')
    wait(answer='明天开放 [[cite:L1]]')
    capture('ask')
    # The citation is the trailing link inside the answer text.
    matches = [n for n in nodes() if '00:01' in n.get('text', '')]
    click(matches[-1], frac=.82)
    for _ in range(30):
        if abs(state().get('position', 0) - 1) < .2: break
        time.sleep(.15)
    else: raise AssertionError('citation did not locate first line')
    capture('citation'); tap('返回'); tap('问答'); fill('When'); tap('发送')
    wait(answer='明天开放 [[cite:R1:L1]]'); capture('ask-library')
    click(next(n for n in nodes() if '00:01' in n.get('text','')), frac=.83)
    wait(detail=True)
    for _ in range(30):
        if abs(state()['position'] - 1)<.2: break
        time.sleep(.15)
    else: raise AssertionError('library citation did not locate audio')
    tap('更多'); tap('洞察'); tap('点评'); capture('insight-prompt'); tap('生成'); wait(insights=1); capture('insight')
    tap('删除'); tap('删除'); wait(insights=0); tap('返回'); tap('返回'); tap('待办')
    tap('负责人'); tap('全部'); capture('todos')
    click(next(n for n in nodes() if n.get('checkable') == 'true' and n.get('checked') == 'false'))
    wait(done=1); tap('状态'); tap('已完成'); capture('done')
    tap('声纹'); tap('录入声纹')
    def width(node):
        x, _, end, _ = map(int, re.findall(r'\d+', node.get('bounds')))
        return end - x
    click(max((n for n in nodes() if n.get('text') == '录音'), key=width))
    tap(state()['newest']); fill('Speaker'); tap('录入声纹'); capture('voice-consent')
    tap('已取得同意'); capture('voices'); tap('删除'); tap('删除'); tap('撤销')
    assert any(n.get('text') == 'Speaker' for n in nodes())
    tap('录音'); msg('PASS consent, automatic notes, citation, to-do, voice consent/delete/undo')
    assert Fake.calls == {'list':2, 'transcribe':1, 'notes':1, 'ask':1,'recall':1,'library':1,'insight':1}, Fake.calls
    Fake.hold.set()
    take()
    assert Fake.received.wait(18), Fake.calls
    stop(); Fake.hold.clear()
    launch(); result = wait(count=2, status='failed')
    assert '上次发送未确认' in result['problem'] and Fake.calls['transcribe'] == 2, (result, Fake.calls)
    capture('unconfirmed'); tap(result['newest']); tap('重试'); tap('确定')
    wait(count=2, status='ready', summary='图书馆明天开放。')
    time.sleep(1)
    assert Fake.calls == {'list':2, 'transcribe':3, 'notes':2, 'ask':1,'recall':1,'library':1,'insight':1}, Fake.calls
    msg('PASS killed during POST, no auto resend, explicit retry once: ' + str(Fake.calls))
    tap('返回')
    connected(False)
    try:
        wait(online=False)
        take(); wait(count=3, phase='Idle', status='queued', online=False)
        capture('offline')
        stop(); launch(); wait(count=3, online=False, status='queued')
        assert Fake.calls['transcribe'] == 3, Fake.calls
        shell('input', 'keyevent', 'KEYCODE_HOME')
    finally:
        connected(True)
    wait(count=3, online=True, status='ready')
    assert Fake.calls == {'list':2, 'transcribe':4, 'notes':3, 'ask':1,'recall':1,'library':1,'insight':1}, Fake.calls
    msg('PASS offline through restart, background reconnect: ' + str(Fake.calls))
    stop()


def high_water():
    pid = shell('pidof', app)
    status = shell('run-as', app, 'cat', '/proc/' + pid + '/status')
    return int(re.search(r'VmHWM:\s+(\d+)', status)[1])


def long_transfer():
    launch(); wait(count=3, online=True)
    before = high_water()
    Fake.long = True; Fake.received.clear()
    file('command', 'long')
    for first in (True, False):
        assert Fake.received.wait(60), (Fake.minutes, state())
        Fake.received.clear()
        result = wait(detail=True, duration=7200, urgent=not first)
        job = str(result['job'])
        action = ['timeout'] if first else ['stop', '-s', '12']
        msg(' '.join(action) + ' job ' + job + ' urgent=' + str(result['urgent']) + ': ' + shell('cmd', 'jobscheduler', *action, app, job))
        for _ in range(50):
            if state().get('problem'): break
            time.sleep(.15)
        assert state().get('problem'), state()
        Fake.hold.clear()
        result = wait(status='queued')
        assert len(Fake.minutes) == (1 if first else 3), Fake.minutes
        msg('PASS ' + result['problem'])
        capture('job-timeout' if first else 'job-stop')
        msg(shell('cmd', 'jobscheduler', 'run', '-f', app, job))
        if first:
            wait(status='failed'); tap('重试'); tap('确定')
    for _ in range(1300):
        if state().get('status') in ('failed', 'ready'): break
        time.sleep(.45)
    assert Fake.minutes == [0, 1] + list(range(1, 120)), (Fake.minutes, state())
    msg(str(Fake.calls))
    wait(status='ready', duration=7200, archive=True)
    assert Fake.calls['notes']==6, Fake.calls
    archives = shell('run-as', app, 'find', 'no_backup/library/recordings', '-name', 'audio.m4a').splitlines()
    assert len(archives)==4 and not shell('run-as', app, 'find', 'no_backup/library/recordings', '-name', 'audio.wav'), archives
    msg('PASS verified M4A bytes ' + str(max(int(shell('run-as',app,'stat','-c','%s',path)) for path in archives)))
    msg(f'PASS 7200s 120 unique segments, one rejected 401 retried on request. VmHWM {before}->{high_water()} KiB. ' + str(Fake.calls))
    Fake.long = False
    stop()


def small_speech():
    shell('pm', 'clear', app); shell('pm', 'grant', app, 'android.permission.POST_NOTIFICATIONS')
    launch(); wait(count=0, guide=True); tap('暂不导入'); wait(guide=False, asr='TinyASR', tinyReady=False)
    sent = Fake.calls.copy()
    def install(label):
        for _ in range(9):
            ui = nodes()
            row = next((n for n in ui if n.get('text','').startswith(label)), None)
            if row is not None:
                bounds = lambda n: list(map(int,re.findall('[0-9]+',n.get('bounds'))))
                buttons = [n for n in ui if n.get('text')=='下载']
                if buttons:
                    click(min(buttons,key=lambda n:abs(bounds(n)[1]-bounds(row)[1])))
                    break
            scroll()
        else: raise AssertionError(label)
        ui = nodes()
        if any(n.get('text')=='使用流量下载？' for n in ui): tap('下载')
        file = {'中文':'zh','英文':'en-ru-uk','日语':'ja'}[label] + '.tzf.gz'
        for _ in range(100):
            if shell('run-as', app, 'find', 'no_backup/library/models', '-name', file): break
            time.sleep(.2)
        else: raise AssertionError((label, Fake.packs))
        time.sleep(.5)
    def pcm(label):
        with wave.open('build/mobile/droid/fixtures/' + label + '.wav') as f:
            assert (f.getframerate(),f.getsampwidth(),f.getnchannels()) == (16000,2,1)
            return f.readframes(f.getnframes())
    def trim_tail(raw):
        # Trim trailing silence after the last voiced 10 ms frame (RMS > 0.004), rounded up
        # to a 100 ms (1600-sample / 3200-byte) meter boundary so Recorder publishes the final frame count
        # while keeping trailing silence well below 450 ms.
        step = 320 # 160 samples * 2 bytes
        end = len(raw) - (len(raw) % step)
        while end > step:
            chunk = struct.unpack_from('<160h', raw, end - step)
            rms = (sum(x * x for x in chunk) / 160) ** .5 / 32768
            if rms > .004:
                break
            end -= step
        block = 3200 # 1600 samples = 100 ms
        aligned = min(len(raw) - (len(raw) % 2), ((end + block - 1) // block) * block)
        return raw[:aligned]
    def norm(text):
        return ''.join(ch for ch in text if ch.isalnum())
    def prepare(raw): adb('shell','-T','run-as',app,'sh','-c',"'cat > files/speech'", data=raw)
    def timed(label, number, raw, word):
        prepare(raw); start = time.monotonic(); file('command','speech')
        # The list and the open detail use independent core requests. Wait for
        # both to commit the final state before asserting the exact transcript.
        result = wait(detail=True, count=number, status='ready', detailStatus='ready', online=False)
        msg('offline %s %.2fs audio in %.2fs incl. save and UI refresh, VmHWM %d KiB %s' % (label,len(raw)/32000,time.monotonic()-start,high_water(),result['transcript']))
        assert word in result['transcript'], result
        return result
    try:
        tap('设置'); tap('语言包'); capture('packs-empty'); assert not Fake.packs
        install('中文'); wait(tinyReady=True); capture('packs-downloaded')
        shell('settings', 'put', 'system', 'font_scale', '2.0')
        try:
            time.sleep(.6); capture('packs-large')
        finally:
            shell('settings', 'put', 'system', 'font_scale', '1.0'); time.sleep(.6)
        tap('返回'); tap('返回')
        connected(False); wait(online=False)
        mixed = pcm('zh') + bytes(32000) + pcm('en')
        partial = timed('partial', 1, mixed, '图书馆')
        assert '英文' in partial['partial'] and not partial['archive'], partial
        tap('原文'); capture('partial')
        ui = nodes()
        assert any(n.get('text') == '下载语言包' for n in ui) and any(n.get('text') == '重新转写' for n in ui), [n.get('text') for n in ui if n.get('text')]
        shell('settings', 'put', 'system', 'font_scale', '2.0')
        try:
            time.sleep(.6); capture('partial-large')
        finally:
            shell('settings', 'put', 'system', 'font_scale', '1.0'); time.sleep(.6)
        connected(True); wait(online=True)
        tap('下载语言包'); install('英文'); install('日语'); tap('返回')
        connected(False); wait(online=False, tinyReady=True)
        tap('重新转写'); tap('确定')
        for _ in range(100):
            result = state()
            if result.get('status') == 'ready' and 'library' in result.get('transcript','').lower(): break
            time.sleep(.2)
        assert result['partial']=='' and 'library' in result['transcript'].lower(),result
        wait(archive=True, detailStatus='ready')
        tap('原文'); capture('partial-filled'); tap('返回')
        for i, (language, keyword) in enumerate([('zh','图书馆'), ('en','library'), ('ja','図書館')]):
            timed(language, i+2, pcm(language),keyword); tap('原文'); capture('offline-'+language); tap('返回')
        prepare(pcm('zh')); tap('录音', action=True); wait(phase='Running')
        for _ in range(90):
            if '图书馆' in state().get('caption',''):break
            time.sleep(.2)
        assert '图书馆' in state()['caption'], state()
        capture('captions'); tap('停止'); wait(detail=True,count=5,status='ready',detailStatus='ready',online=False)
        # Case 1: Stop mid-sentence (before any 450 ms pause). Compare flushed caption against post-recording transcript.
        tap('返回')
        prepare(pcm('zh')); tap('录音', action=True); wait(phase='Running')
        for _ in range(70):
            if state().get('samples', 0) >= 48000: break
            time.sleep(.1)
        assert state().get('samples', 0) >= 48000 and not state().get('caption', ''), state()
        tap('停止')
        flushed = wait(detail=True, phase='Idle', count=6, status='ready', detailStatus='ready', online=False)
        saved_mid = round(flushed['duration'] * 16000)
        cap_mid, tx_mid = flushed.get('caption', ''), flushed.get('transcript', '')
        msg(f'flush-mid saved_samples={saved_mid} ({flushed["duration"]:.3f}s) caption={cap_mid!r} transcript={tx_mid!r}')
        assert norm(cap_mid) and norm(tx_mid) and norm(cap_mid) == norm(tx_mid), (saved_mid, cap_mid, tx_mid)
        msg('PASS stop mid-sentence flush matches post-recording transcript end')
        # Case 2: Stop immediately after full sentence (< 450 ms trailing silence; simulator holds at exact trimmed EOF).
        tap('返回')
        trimmed = trim_tail(pcm('zh'))
        target_frames = len(trimmed) // 2
        prepare(trimmed); file('command', 'hold'); time.sleep(.25)
        try:
            tap('录音', action=True); wait(phase='Running')
            for _ in range(120):
                if state().get('samples', 0) >= target_frames: break
                time.sleep(.1)
            assert state().get('samples', 0) >= target_frames and not state().get('caption', ''), (target_frames, state())
            tap('停止')
            full = wait(detail=True, phase='Idle', count=7, status='ready', detailStatus='ready', online=False)
        finally:
            file('command', 'unhold'); time.sleep(.25)
        saved_full = round(full['duration'] * 16000)
        cap_full, tx_full = full.get('caption', ''), full.get('transcript', '')
        msg(f'flush-full target_frames={target_frames} saved_samples={saved_full} ({full["duration"]:.3f}s) caption={cap_full!r} transcript={tx_full!r}')
        capture('flush-full')
        assert '归还所有的图书' in norm(cap_full), (saved_full, cap_full, tx_full)
        assert norm(cap_full) == norm(tx_full), (saved_full, cap_full, tx_full)
        msg('PASS stop full-sentence flush keeps complete tail and matches post-recording transcript')
        # Silent sample imported while TinyASR is ready must neither offer retranscribe nor archive to M4A.
        tap('返回'); tap('设置'); choose('新手引导')
        wait(guide=True)
        assert any(n.get('text') == '导入示例录音？' for n in nodes()), 'missing guide title from settings'
        tap('导入示例')
        sample = wait(guide=False, count=8, detail=True, detailStatus='ready')
        assert any(n.get('text') == '示例录音无声' for n in nodes()), 'missing silent sample notice'
        tap('更多')
        assert not any(n.get('text') == '重新转写' for n in nodes()), 'silent sample offered retranscribe with TinyASR ready'
        shell('input', 'keyevent', 'KEYCODE_BACK')
        time.sleep(1.5)
        assert not state().get('archive'), state()
        assert Fake.calls == sent
        tap('返回'); tap('设置'); tap('语言包')
        click(next(n for n in nodes() if n.get('text')=='删除')); tap('删除')
        assert not shell('run-as',app,'find','no_backup/library/models','-name','zh.tzf.gz')
        msg('PASS offline transcription, repair, stop-flush captions and silent sample guards, no model POST, pack GET ' + str(Fake.packs))
    finally:
        shell('settings', 'put', 'system', 'font_scale', '1.0')
        stop(); connected(True)


def remote_tests():
    with ThreadingHTTPServer(('127.0.0.1', 0), Fake) as http:
        threading.Thread(target=http.serve_forever, daemon=True).start()
        adb('reverse', 'tcp:18443', 'tcp:' + str(http.server_port))
        try:
            if os.environ.get('ACTAVIVA_ANDROID_ONLY') == 'speech':
                assert shell('getprop', 'ro.kernel.qemu') == '1'
                shell('pm', 'grant', app, 'android.permission.POST_NOTIFICATIONS')
                shell('input', 'keyevent', 'KEYCODE_WAKEUP')
                shell('wm', 'dismiss-keyguard')
                launch()
                wait(guide=True, count=0)
                rotate(False)
                small_speech()
            else:
                service()
                long_transfer()
                if os.environ.get("ACTAVIVA_TINY_PACKS"): small_speech()
        finally:
            Fake.hold.clear()
            http.shutdown()
            adb('reverse', '--remove', 'tcp:18443')


try:
    if os.environ.get('ACTAVIVA_ANDROID_ONLY') == 'speech':
        remote_tests()
    else:
        verify()
        operations()
        remote_tests()
except Exception:
    capture('failure')
    print(state(), flush=True)
    print(shell('logcat', '-b', 'crash', '-d', '-t', '30')[-2200:], flush=True)
    raise
