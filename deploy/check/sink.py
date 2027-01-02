"""收下任意大小的正文，回答收到多少字节。只在临时机器上用，用来单独核对网关的大小限制。"""

import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Sink(BaseHTTPRequestHandler):
    """每个请求都先收完正文再回答，自己不设上限。"""

    def do_GET(self):
        """网关启动后先用它确认连得上。"""
        self.answer("ready")

    def do_POST(self):
        """分块读完正文。网关中途断开时，收到的会比声明的少，这时不回答。"""
        left = int(self.headers.get("Content-Length", 0))
        total = 0
        while left > 0:
            chunk = self.rfile.read(min(left, 1 << 20))
            if not chunk:
                return
            total += len(chunk)
            left -= len(chunk)
        self.answer(str(total))

    def answer(self, text):
        """回答固定是 200 和一小段文字。"""
        body = text.encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        """不写访问记录。"""


ThreadingHTTPServer((sys.argv[1], 8080), Sink).serve_forever()
