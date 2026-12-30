"""Loopback-only chat fixture for the disposable simulator UI tests."""
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import sys
import time


class Chat(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if not self.path.endswith('/models') or self.headers.get('Authorization') != 'Bearer synthetic-test-catalog':
            self.send_error(400)
            return
        if self.path == '/v1/denied/models':
            self.send_error(401)
            return
        choices = [] if self.path == '/v1/empty/models' else [{'id': 'demo-new'}, {'id': 'demo-other'}]
        body = json.dumps({'data': choices}).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        system = request['messages'][0]['content']
        if request['model'].endswith('401'):
            self.send_error(401)
            return
        if 'Library catalog' in system:
            reply = json.dumps({'recordings': [{'id': 'R1', 'why': 'Launch'}], 'keywords': ['官网']})
        elif 'You help the user think' in system:
            reply = '## 上线前的检查\n- **留出一天检查** [L4]\n- 先核对首页在手机上的加载速度。\n### 还需要确认\n1. 明确确认短信的负责人。'
        elif 'Use only this recording' in system:
            reply = '下周五上线，周四检查。[L4]'
        elif '## R1' in system:
            if 'Slow' in request['messages'][-1]['content']:
                time.sleep(7)
                reply = '延迟回答已完成。[R1 L4]'
            else:
                reply = '## 官网发布计划\n- **下周五上线** [R1 L4]\n- 周四留出一天检查。\n### 上线前\n1. 检查 `首页` 的新文案。'
        else:
            reply = 'OK'
        body = json.dumps({'choices': [{'message': {'role': 'assistant', 'content': reply}, 'finish_reason': 'stop'}]}).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)


with ThreadingHTTPServer(('127.0.0.1', 0), Chat) as server:
    Path(sys.argv[1]).write_text(str(server.server_port))
    server.serve_forever()
