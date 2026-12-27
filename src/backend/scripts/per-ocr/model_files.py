"""启动和单次推理共用发布清单，仅依赖 Python 标准库。"""
import hashlib
from pathlib import Path


def expected(name):
    """按固定文件名核对，缺行、重复行或格式错误均拒绝。"""
    manifest = Path(__file__).with_name("SHA256SUMS").read_text(encoding="ascii")
    entries = (line.split() for line in manifest.splitlines())
    # 只接受唯一一行，不能让后面的摘要覆盖原登记。
    digest, = (value for value, path in entries if path == "models/" + name)
    return digest


def verified(name, *, check_only=False):
    """父进程按流核对，子进程只使用本次已核验的原始字节。"""
    digest = expected(name)
    with (Path("/models") / name).open("rb") as source:
        # 启动不缓存模型，避免被替换的大文件占满父进程内存。
        if check_only:
            data = None
            actual = hashlib.file_digest(source, "sha256")
        else:
            data = source.read()
            actual = hashlib.sha256(data)
    if actual.hexdigest() != digest:
        raise ValueError
    return data


def verify_models():
    """按固定的必需文件集合核对，识别字典随 rec.yml 一并校验。"""
    for name in ("det.onnx", "det.yml", "rec.onnx", "rec.yml"):
        verified(name, check_only=True)
