"""只在隔离容器内用既有合成样本测试真实 Unix 管道和独立进程。"""
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import time
import unittest

ROOT = Path("/run/per-ocr")
SOCKET = ROOT / "reader.sock"


def connect():
    """不给代理或远端地址任何输入机会。"""
    channel = socket.socket(socket.AF_UNIX)
    channel.settimeout(10)
    channel.connect(str(SOCKET))
    return channel


def request(payload):
    """发送一个姓名字段的样本，异常一律不能带出正文。"""
    with connect() as channel:
        try:
            channel.sendall(b"N" + len(payload).to_bytes(4, "big") + payload)
            return channel.recv(512)
        except ConnectionError:
            return b""


class Offline(unittest.TestCase):
    """父进程不接触正文，单张识别结束后释放子进程。"""

    def setUp(self):
        """测试程序只收集子进程的日志是否为空，不输出捕获内容。"""
        self.proc = subprocess.Popen([sys.executable, "-B", "worker.py"],
                                     stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.addCleanup(self.stop)
        for _ in range(150):
            if SOCKET.exists():
                return
            if self.proc.poll() is not None:
                break
            time.sleep(0.02)
        self.fail("离线进程未启动")

    def stop(self):
        """不允许生成原件、日志、堆栈、诊断或临时文件。"""
        self.proc.terminate()
        logs = self.proc.communicate(timeout=10)
        self.assertFalse(any(logs), "出现未审计输出")
        self.assertFalse(any(ROOT.iterdir()), "工作目录有残留")
        self.assertFalse(any(Path("/tmp").iterdir()), "临时文件残留")

    def sample(self):
        """只取指定的合成图片。"""
        return (Path("/samples") / "clean-front.png").read_bytes()

    def test_sample(self):
        """正常与替换、缺失模型分开启动两类容器。"""
        response = request(self.sample())
        if os.getenv("EXPECT_UNAVAILABLE"):
            self.assertFalse(response)
        else:
            self.assertTrue(response == "=林样甲".encode(), "合成原件核对失败")

    def test_input(self):
        """非图片和超限声明均不能形成有效读数。"""
        self.assertFalse(request(b"invalid"))
        with connect() as channel:
            channel.sendall(b"N" + (21 << 20).to_bytes(4, "big"))
            self.assertFalse(channel.recv(32))

    def child(self):
        """只检查当前测试自身的识别子进程。"""
        parent = self.proc.pid
        children = Path(f"/proc/{parent}/task/{parent}/children")
        for _ in range(100):
            ids = children.read_text().split()
            if ids:
                self.assertEqual(len(ids), 1)
                return int(ids[0])
            time.sleep(0.01)
        self.fail("没有隔离原图的单独进程")

    def test_busy_crash(self):
        """占用执行位时拒绝其他请求，强制中断子进程后守护进程仍在。"""
        with connect() as first:
            child = self.child()
            self.assertFalse(request(self.sample()))
            os.kill(child, signal.SIGKILL)
            self.assertFalse(first.recv(16))
        self.assertIsNone(self.proc.poll())

    def test_deadline(self):
        """不完整输入也必须在硬截止时退出。"""
        with connect() as first:
            self.child()
            self.assertFalse(first.recv(16))
        self.assertIsNone(self.proc.poll())


if __name__ == "__main__":
    unittest.main()
