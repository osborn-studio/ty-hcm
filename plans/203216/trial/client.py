"""试用站造数用的最小客户端。只走网页用的正式接口，不连数据库，不打印口令和令牌。"""
import base64
import hashlib
import json
import re
import secrets
import subprocess
import urllib.error
import urllib.request


# 服务器可能设了系统代理。这里只访问本机的网页容器，口令不能经过代理。
DIRECT = urllib.request.build_opener(urllib.request.ProxyHandler({}))


class Stopped(Exception):
    """办不下去。第一段可以上屏幕，第二段只写进 600 的文件。"""

    def __init__(self, text, detail=""):
        self.detail = detail
        super().__init__(text)


class Refused(Exception):
    """服务端拒绝。屏幕上只有地址、状态码和原因代号，没有编号，也没有请求内容。"""

    def __init__(self, path, status, body):
        self.path, self.status, self.body = path, status, body
        self.reason = str(body.get("reason") or "")
        code = self.reason if re.fullmatch(r"[A-Z0-9_]{1,60}", self.reason) else "没有原因代号"
        super().__init__(f"{re.sub(r'[0-9]+', '*', path.split('?')[0])} 返回 {status} {code}")


def encrypt(text, key):
    """登录口令的传输加密，与网页相同：AES-CBC，向量取密钥前 16 字节。口令只从管道传给 openssl。"""
    raw = key.encode()
    if len(raw) not in (16, 24, 32):
        raise ValueError("口令加密键要 16、24 或 32 个字节")
    cmd = ["openssl", "enc", f"-aes-{len(raw) * 8}-cbc", "-K", raw.hex(), "-iv", raw[:16].hex()]
    done = subprocess.run(cmd, input=text.encode(), stdout=subprocess.PIPE, check=True)
    return base64.b64encode(done.stdout).decode()


class Numbers:
    """请求号。一件事断在半路再做时，用回原来的号，服务端就知道是同一次，不会办两遍。"""

    def __init__(self):
        self.seed, self.stack = "", []

    def begin(self, name):
        """开始办一件有名字的事。里面第几次取号，就是第几个号。"""
        self.stack.append([name, 0])

    def end(self):
        """这件事办完或没办成，都回到外面那件事。"""
        self.stack.pop()

    def fresh(self):
        """一次性的号。先看过当前状态、没办过才办的步骤用它。"""
        return f"trial-{secrets.token_hex(8)}"

    def take(self):
        """在某件事里取固定的号，不在里面就取一次性的号。"""
        if not self.stack:
            return self.fresh()
        self.stack[-1][1] += 1
        name, count = self.stack[-1]
        return "trial-" + hashlib.sha256(f"{self.seed}/{name}/{count}".encode()).hexdigest()[:16]


NUMBERS = Numbers()
request_key, fresh_key = NUMBERS.take, NUMBERS.fresh


class Session:
    """一位登录人的会话。选账和改身份后重新登录即可。"""

    def __init__(self, base, key, username, password):
        self.base, self.key = base.rstrip("/"), key
        self.username, self.password, self.token = username, password, ""

    def login(self, book=""):
        """登录，需要时选定账套。返回自己，便于连着写。"""
        self.token = ""
        body = {"username": self.username, "password": encrypt(self.password, self.key), "grant_type": "password"}
        self.token = self.post("login", body)["access_token"]
        if book:
            self.select(book)
        return self

    def select(self, book):
        """选账套会换新令牌。已经在里面就不再选。普通员工没有账套，也不用选。"""
        now = self.get("books")
        mine = [str(row["id"]) for row in now.get("items", [])]
        if str(book) in mine and str(now.get("selectedId") or "") != str(book):
            self.token = self.post("books/select", {"bookId": str(book)})["access_token"]

    def get(self, path):
        """读取。"""
        return self.send("GET", path, None)

    def post(self, path, body=None):
        """办理。"""
        return self.send("POST", path, body or {})

    def put(self, path, body):
        """保存目录资料。"""
        return self.send("PUT", path, body)

    def status(self, method, path, body=None):
        """只要状态码，核对“不该看到”时用。"""
        try:
            self.send(method, path, body)
            return 200
        except Refused as refused:
            return refused.status

    def send(self, method, path, body):
        """发一次请求。失败转成 Refused，不带请求内容，避免口令和号码进日志。"""
        data = None if body is None else json.dumps(body, ensure_ascii=False).encode()
        req = urllib.request.Request(f"{self.base}/admin/v1/{path}", data=data, method=method)
        req.add_header("Content-Type", "application/json")
        if self.token:
            req.add_header("Authorization", f"Bearer {self.token}")
        try:
            with DIRECT.open(req, timeout=60) as resp:
                raw = resp.read()
        except urllib.error.HTTPError as failed:
            raise Refused(path, failed.code, parse(failed.read())) from None
        except OSError as failed:
            raise Stopped("连不上网页容器，或它没有及时回应。先看后端和网页是不是都健康，再执行一次。", repr(failed)) from None
        return parse(raw)


def parse(raw):
    """回应不是 JSON 时只留长度，不原样带出。"""
    try:
        value = json.loads(raw or b"{}")
    except ValueError:
        return {"message": f"回应不是 JSON，共 {len(raw)} 字节"}
    return value if isinstance(value, dict) else {"items": value}
