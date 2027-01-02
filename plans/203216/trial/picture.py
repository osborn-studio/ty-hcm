"""造一张没有任何真实内容的图片，用来当虚构证件照和银行卡照。只用标准库。"""
import struct
import zlib


def chunk(kind, body):
    """PNG 的一段：长度、类型、内容、校验。"""
    return struct.pack(">I", len(body)) + kind + body + struct.pack(">I", zlib.crc32(kind + body))


def picture(seed, width=640, height=400):
    """灰底加两条色带。色带颜色随序号变，能看出是不同的图。"""
    color = bytes(((seed * 53) % 200 + 40, (seed * 97) % 200 + 40, (seed * 151) % 200 + 40))
    plain, band = bytes((230, 230, 230)) * width, color * width
    rows = b"".join(b"\x00" + (band if 60 <= line < 120 or 280 <= line < 340 else plain) for line in range(height))
    head = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", head) + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b"")
