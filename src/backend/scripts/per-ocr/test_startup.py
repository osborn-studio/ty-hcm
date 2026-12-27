"""只在禁网容器的空白内存盘演练启动故障，原始发布文件只读。"""
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

from test_worker import FILES, ROOT, SOCKET, copy_models, model_fault

# 审计事件先于系统调用，即使随即删除套接字也不能漏报绑定企图。
PROBE = """
import os
import sys

def observe(event, args):
    # 约定 42 仅表示准备绑定，错误启动必须在此前终止。
    if event == "socket.bind":
        os._exit(42)

sys.addaudithook(observe)
import worker
worker.main()
"""


class Startup(unittest.TestCase):
    """在仅有标准库的解释器内检验启动行为，排除缺少推理依赖造成的假失败。"""

    def setUp(self):
        """只写入专用空目录，拒绝接触已有部署文件。"""
        self.assertFalse(any(ROOT.iterdir()))
        copy_models(self)
        work = tempfile.TemporaryDirectory(dir=ROOT)
        self.addCleanup(work.cleanup)
        self.app = Path(work.name)
        # 复制启动代码和清单，原件和字典都留在只读挂载。
        for script in Path(__file__).parent.glob("*.py"):
            shutil.copyfile(script, self.app / script.name)
        self.sums = self.app / "SHA256SUMS"
        shutil.copyfile(Path(__file__).with_name("SHA256SUMS"), self.sums)

    def probe(self, expected):
        """禁用站点包和环境搜索路径，检查进程退出码、套接字和日志。"""
        cmd = [sys.executable, "-B", "-S", "-E", "-c", PROBE]
        result = subprocess.run(cmd, cwd=self.app, capture_output=True, timeout=5)
        self.assertFalse(SOCKET.exists(), "提前创建了套接字")
        self.assertFalse(result.stdout or result.stderr, "启动泄露诊断输出")
        self.assertEqual(result.returncode, expected, "启动校验与绑定顺序不符")

    def test_ready(self):
        """完整模型必须可以走到绑定点，父进程不需要 OpenCV 或推理库。"""
        self.probe(42)

    def test_missing(self):
        """分别缺失任一模型或配置时均不能接收请求。"""
        for name in FILES:
            with self.subTest(name=name), model_fault(name, True):
                self.probe(1)

    def test_modified(self):
        """文件名和长度未变也必须核实内容。"""
        for name in FILES:
            with self.subTest(name=name), model_fault(name, False):
                self.probe(1)

    def test_incomplete(self):
        """清单漏列时不能只检查清单上剩余的文件。"""
        lines = self.sums.read_text().splitlines(keepends=True)
        for name in FILES:
            with self.subTest(name=name):
                kept = [line for line in lines if line.split()[1] != "models/" + name]
                self.assertEqual(len(kept), len(lines) - 1)
                self.sums.write_text("".join(kept))
                self.probe(1)

    def test_no_manifest(self):
        """制品都在但缺少发布清单，同样不能提供服务。"""
        self.sums.unlink()
        self.probe(1)

    def test_ambiguous(self):
        """同一项有两个摘要时，不能让后面一行覆盖前面一行。"""
        original = self.sums.read_text()
        self.sums.write_text("0" * 64 + "  models/rec.yml\n" + original)
        self.probe(1)


if __name__ == "__main__":
    unittest.main()
