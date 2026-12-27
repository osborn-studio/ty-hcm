"""仅供 Linux 私有 Unix 套接字使用，每次读取由一个有硬时限的子进程完成。"""
import os
from pathlib import Path
import resource
import select
import signal
import socket

from model_files import verify_models

ADDRESS = Path("/run/per-ocr/reader.sock")
LIMIT = 20 << 20


def isolated():
    """启动和处理前核实没有已启用的外部网卡，不允许依赖代理或网络服务。"""
    interfaces = list(Path("/sys/class/net").glob("*/flags"))
    return bool(interfaces) and all(
        path.parent.name == "lo" or not int(path.read_text(), 16) & 1
        for path in interfaces
    )


def receive(conn):
    """只读一项固定用途的有界帧，不能把参数解释成文件名。"""
    header = conn.recv(5, socket.MSG_WAITALL)
    size = int.from_bytes(header[1:], "big")
    if len(header) != 5 or header[0] not in b"NITDCBH" or not 0 < size <= LIMIT:
        raise ValueError
    data = bytearray(size)
    if conn.recv_into(data, size, socket.MSG_WAITALL) != size:
        raise ValueError
    return chr(header[0]), data


def identify(conn):
    """在子进程才接触原图，任何依赖错误均以无读数关闭连接。"""
    field, data = receive(conn)
    try:
        # 原生解码器只在禁网和资源上限已落实的子进程加载。
        from recognize import read
        value = read(field, data)
        conn.sendall(b"=" + value.encode() if value else b"?")
    finally:
        data[:] = bytes(len(data))


def process(conn):
    """每次识别有独立进程空间，退出回收运行库、原图和不可变字符串。"""
    try:
        signal.signal(signal.SIGTERM, signal.SIG_DFL)
        signal.alarm(7)
        resource.setrlimit(resource.RLIMIT_AS, (2 << 30, 2 << 30))
        resource.setrlimit(resource.RLIMIT_CPU, (6, 6))
        resource.setrlimit(resource.RLIMIT_FSIZE, (0, 0))
        if isolated():
            identify(conn)
    finally:
        # 包括原生程序异常或不可用时，不向调用者输出异常详情。
        os._exit(0)


def wait_child(listener, child):
    """回收子进程后再发出本次连接的结束标记，忙时直接关闭后来连接。"""
    pidfd = os.pidfd_open(child)
    try:
        while True:
            ready, _, _ = select.select([pidfd, listener], [], [])
            if pidfd in ready:
                break
            busy, _ = listener.accept()
            busy.close()
    finally:
        os.close(pidfd)
        # 守护进程被停用时也要收回在途子进程。
        if not os.waitpid(child, os.WNOHANG)[0]:
            os.kill(child, signal.SIGKILL)
            os.waitpid(child, 0)


def serve(listener):
    """父进程只管理连接，不读取或保存图片。"""
    while True:
        conn, _ = listener.accept()
        with conn:
            child = os.fork()
            if child == 0:
                listener.close()
                process(conn)
            wait_child(listener, child)


def configure():
    """在第三方库加载之前关闭日志、转储和缓存并限制解码。"""
    os.umask(0o077)
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
    sink = os.open(os.devnull, os.O_WRONLY)
    os.dup2(sink, 1)
    os.dup2(sink, 2)
    os.close(sink)
    os.environ.update(OPENBLAS_NUM_THREADS="1", OMP_NUM_THREADS="1",
                      OPENCV_IO_MAX_IMAGE_PIXELS="12000000",
                      OPENCV_IO_MAX_IMAGE_WIDTH="8192", OPENCV_IO_MAX_IMAGE_HEIGHT="8192",
                      OPENCV_OPENCL_RUNTIME="disabled", HOME="/nonexistent")
    if os.geteuid() == 0 or ADDRESS.parent.stat().st_mode & 0o077 or not isolated():
        raise SystemExit(1)


def stop(signum, frame):
    """退出时删除自己的套接字。"""
    raise SystemExit(0)


def main():
    """启动失败时保持关闭，绝不改用远端地址或抢占其他进程的套接字。"""
    configure()
    # 先核验全部模型及配置，失败时不创建套接字，也不泄露文件信息。
    try:
        verify_models()
    except (OSError, ValueError):
        raise SystemExit(1) from None
    signal.signal(signal.SIGTERM, stop)
    with socket.socket(socket.AF_UNIX) as listener:
        listener.bind(str(ADDRESS))
        try:
            listener.listen(1)
            serve(listener)
        finally:
            ADDRESS.unlink(missing_ok=True)


if __name__ == "__main__":
    main()
