"""只在隔离容器内用既有合成样本测试真实 Unix 管道和独立进程。"""
from contextlib import contextmanager
import os
from pathlib import Path
import shutil
import signal
import socket
import subprocess
import sys
import time
import unittest

# 模型的异常副本只在空白试验挂载内创建，套接字使用独立目录。
ROOT = Path("/run/per-ocr")
SOCKET = ROOT / "reader.sock"
FILES = ("det.onnx", "det.yml", "rec.onnx", "rec.yml")
MODELS = Path("/models")
REFERENCE = Path("/reference")


def copy_models(case):
    """故障试验只在单独挂载的空白内存盘操作，原始模型和字典始终只读。"""
    case.assertTrue(MODELS.is_mount())
    case.assertFalse(any(MODELS.iterdir()), "必须挂载空白试验目录")
    for name in FILES:
        path = MODELS / name
        shutil.copyfile(REFERENCE / name, path)
        case.addCleanup(path.unlink, missing_ok=True)


@contextmanager
def model_fault(name, missing):
    """暂时移走一件试验副本或改动等长内容，检查完毕即还原。"""
    path = MODELS / name
    if missing:
        path.unlink()
    else:
        # 名称、权限和大小都不变，只有内容不同。
        with path.open("r+b") as stream:
            byte = stream.read(1)[0]
            stream.seek(0)
            stream.write(bytes([byte ^ 1]))
    try:
        yield
    finally:
        shutil.copyfile(REFERENCE / name, path)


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
        # 启动后再破坏副本，独立验证子进程没有沿用启动时的结论。
        if os.getenv("EXPECT_UNAVAILABLE"):
            copy_models(self)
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
        """启动后缺失或改动任一文件均不得返回读数，恢复后原进程仍然可用。"""
        if os.getenv("EXPECT_UNAVAILABLE"):
            for name in FILES:
                for missing in (True, False):
                    with self.subTest(name=name, missing=missing), model_fault(name, missing):
                        self.assertFalse(bool(request(self.sample())), "文件异常时返回了读数")
        # 合成图只在内存中比对，不输出识别结果。
        response = request(self.sample())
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
