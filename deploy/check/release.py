"""把三个镜像和部署文件写成一份清单 release.txt，供 load-images.sh 在服务器上核对。

用法：python3 -I release.py <成品目录> <未压缩的镜像包>
版本等信息从环境变量读取，不含任何口令。只用标准库。
"""
import hashlib
import json
import os
import sys
import tarfile
import time

# 三个镜像的用途，名称都是 hrm-用途:版本前 12 位。
ROLES = ("app", "web", "db")


def digest_of(path):
    """分块计算文件的 SHA-256，避免把整个镜像包读进内存。"""
    sha = hashlib.sha256()
    with open(path, "rb") as source:
        # 每次读 1 MB，读到结尾为止。
        while chunk := source.read(1 << 20):
            sha.update(chunk)
    return sha.hexdigest()


def read_json(archive, name):
    """读出镜像包里的一份 JSON，没有这份文件时返回空。"""
    try:
        return json.load(archive.extractfile(name))
    except KeyError:
        return None


def image_ids(archive, tag):
    """同一个镜像的两种编号：老的存储方式用设置文件的摘要，新的用镜像清单的摘要。"""
    found = []
    # manifest.json 里是设置文件，老的存储方式拿它当编号。
    for row in read_json(archive, "manifest.json") or []:
        if tag in (row.get("RepoTags") or []):
            found.append("sha256:" + os.path.basename(row["Config"]).removesuffix(".json"))
    # index.json 里是镜像清单，新的存储方式拿它当编号。
    for row in (read_json(archive, "index.json") or {}).get("manifests", []):
        if (row.get("annotations") or {}).get("io.containerd.image.name", "").endswith("/" + tag):
            found.append(row["digest"])
    return found


def image_lines(package, short):
    """逐个写出镜像的名称和编号，缺一个就停。"""
    lines = []
    with tarfile.open(package) as archive:
        for role in ROLES:
            tag = f"hrm-{role}:{short}"
            ids = image_ids(archive, tag)
            # 找不到编号说明打包漏了镜像，不能写出残缺的清单。
            if not ids:
                sys.exit(f"镜像包里没有 {tag}")
            lines += [f"{role}_name={tag}", f"{role}_ids={' '.join(ids)}"]
    return lines


def main():
    """写出清单。名称和值一行一项，没有引号和空格以外的特殊字符。"""
    folder, package = sys.argv[1:3]
    env = os.environ
    revision = env["GIT_SHA"]
    lines = [
        "format=1",
        f"created_at={time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())}",
        f"revision={revision}",
        # 源代码目录的编号，用来在本机确认这是哪一版代码。
        f"source_tree={env['SOURCE_TREE']}",
        f"schema_tree={env['SCHEMA_TREE']}",
        f"feishu_sdk={'yes' if env.get('FEISHU_SDK_URL') else 'no'}",
    ]
    lines += image_lines(package, revision[:12])
    # 压缩包和解开后的大小，下载前用来算磁盘够不够。
    lines.append(f"archive_bytes={os.path.getsize(os.path.join(folder, 'hrm-images.tar.zst'))}")
    lines.append(f"unpacked_bytes={os.path.getsize(package)}")
    # 压缩包和部署文件的校验值，导入前核对。
    lines.append(f"images_sha256={digest_of(os.path.join(folder, 'hrm-images.tar.zst'))}")
    lines.append(f"deploy_sha256={digest_of(os.path.join(folder, 'hrm-deploy.tar.gz'))}")
    with open(os.path.join(folder, "release.txt"), "w", encoding="utf-8") as out:
        out.write("\n".join(lines) + "\n")


main()
