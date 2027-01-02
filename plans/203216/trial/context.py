"""一次造数的公共部分：读站点设置，记住已建好的编号，保管虚构账号的口令，到时间就停在安全的位置。"""
import datetime
import fcntl
import json
import os
import secrets
import signal
import time

import files
from client import NUMBERS, Refused, Session, Stopped, request_key

# 试用站只用这一个时区。用固定时差算，不依赖服务器上的时区资料。
ZONES = {"Asia/Shanghai": datetime.timezone(datetime.timedelta(hours=8))}


class Pause(Exception):
    """时间到了，或有人要求停下。已办好的都记着，再执行一次接着办。"""


class Context:
    """站点设置、已办好的编号和各人的登录。中途停下后重跑，从编号文件接着办。"""

    def __init__(self, site):
        self.site, self.folder = site, site["stateDir"]
        self.alone = self.only_one()
        self.opening, self.receipt = self.read("openingFile", "开通申请"), self.read("receiptFile", "开通结果")
        if self.receipt.get("state") != "ACTIVE" or self.opening.get("timeZone") not in ZONES:
            raise Stopped("企业还没有开通成功，或时区不是 Asia/Shanghai。")
        self.zone, self.sessions, self.state = ZONES[self.opening["timeZone"]], {}, self.load()
        NUMBERS.seed = self.state["seed"]
        self.deadline, self.halted = time.monotonic() + site["limit"], False

    def only_one(self):
        """同一时间只许一个造数在跑。上次的还没停下时不再开一个。文件开着不关，程序结束时自动放开。"""
        handle = open(os.path.join(self.folder, "running"), "w", encoding="utf-8")
        try:
            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            handle.close()
            raise Stopped("上一次造数还在跑，等它停下再执行。") from None
        return handle

    def read(self, name, title):
        """读部署那一步留下的文件。缺了只说缺哪一份。"""
        try:
            with open(self.site[name], encoding="utf-8") as src:
                return json.load(src)
        except (OSError, ValueError) as failed:
            raise Stopped(f"读不了{title}文件，先做完开通企业这一步。", repr(failed)) from None

    def load(self):
        """编号文件不存在，就是第一次跑。换过企业的旧编号不能接着用。"""
        path, r = os.path.join(self.folder, "state.json"), self.receipt
        if os.path.exists(path):
            with open(path, encoding="utf-8") as src:
                state = json.load(src)
            if (state["tenant"], str(state["book"])) != (r["tenantId"], str(r["initialBookId"])):
                raise Stopped("编号文件是另一家企业的。要重来就先按说明清空。")
            return state
        return {"seed": secrets.token_hex(16), "tenant": r["tenantId"], "book": r["initialBookId"], "root": r["rootOrgId"], "version": "trial-1",
                "stores": [], "managers": [{"userId": r["adminUserId"], "personKey": self.opening["personKey"]}],
                "users": {self.opening["username"]: r["adminUserId"]}, "done": {}}

    def save(self):
        """编号文件也按 600 保存。"""
        files.write_private(os.path.join(self.folder, "state.json"), self.state)

    def listen(self):
        """收到中断时不马上退出，把手上这一件办完再停，免得办了却没记下来。"""
        def ask(*_):
            """只记下来，由 once 在两件事之间停。"""
            self.halted = True
        for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
            signal.signal(number, ask)

    def once(self, name, work):
        """同一件事只办一次，结果记下来。已经办过就直接用原结果。"""
        if name in self.state["done"]:
            return self.state["done"][name]
        if self.halted or time.monotonic() > self.deadline:
            raise Pause()
        NUMBERS.begin(name)
        try:
            value = work()
        finally:
            NUMBERS.end()
        self.state["done"][name] = value
        self.save()
        return value

    def today(self):
        """企业当地的今天。"""
        return datetime.datetime.now(self.zone).date()

    def day(self, offset):
        """从今天起算的日期，负数是过去。"""
        return (self.today() + datetime.timedelta(days=offset)).isoformat()

    def start_day(self, name):
        """某件事第一次开始办的那天，记下来不再变。跨过零点接着办时，内容仍和上次提交的一样，不会被当成另一份。"""
        return self.once(f"day-{name}", lambda: self.day(0))

    def next_month(self):
        """规则起始那天的下个月一号。锁定期按自然月登记。"""
        first = datetime.date.fromisoformat(self.start_day("rules"))
        return ((first.replace(day=1) + datetime.timedelta(days=32)).replace(day=1)).isoformat()

    def lock_time(self):
        """本月的资料到下月五号零时才锁，试用期间不会挡住办理。"""
        day = datetime.date.fromisoformat(self.next_month()).replace(day=5)
        return datetime.datetime.combine(day, datetime.time(), self.zone).isoformat()

    def opened(self):
        """账套从申请里的起点算起。起点晚于今天零时，当天生效的规则会被拒绝。"""
        start = datetime.datetime.strptime(self.opening["from"][:19], "%Y-%m-%dT%H:%M:%S").replace(tzinfo=datetime.timezone.utc)
        return start <= datetime.datetime.combine(self.today(), datetime.time(), self.zone)

    def grant_end(self):
        """授权最后一天和截止时刻。比首位管理员自己的期限早一天，不会超过。"""
        last = datetime.date.fromisoformat(self.opening["until"][:10]) - datetime.timedelta(days=1)
        edge = datetime.datetime.combine(last + datetime.timedelta(days=1), datetime.time(), self.zone)
        return last.isoformat(), edge.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

    @property
    def company(self):
        """公司键要等于企业根组织的编码，页面才查得到公司名称。"""
        return self.opening["customerKey"]

    @property
    def one(self):
        """首位管理员：账号、姓名、人员键。以开通申请里写的为准。"""
        return self.opening["username"], self.opening["adminName"], self.opening["personKey"]

    def password(self, name):
        """首位管理员用开通时的口令。其余账号第一次用到时随机生成，只写进 600 的口令文件。"""
        if name == self.opening["username"]:
            try:
                with open(self.site["adminPasswordFile"], encoding="utf-8") as src:
                    return src.read().strip()
            except OSError as failed:
                raise Stopped("读不了首位管理员的口令文件。", repr(failed)) from None
        path, saved = os.path.join(self.folder, "passwords.json"), {}
        if os.path.exists(path):
            with open(path, encoding="utf-8") as src:
                saved = json.load(src)
        if name not in saved:
            saved[name] = secrets.token_urlsafe(15)
            files.write_private(path, saved)
        return saved[name]

    def guest(self, name):
        """还没登录的会话，新人激活账号时用。"""
        return Session(self.site["baseUrl"], self.site["loginKey"], name, self.password(name))

    def login(self, name, again=False):
        """取某人的登录。身份或授权变过以后要重新登录。"""
        if again or name not in self.sessions:
            self.sessions[name] = self.guest(name).login(str(self.state["book"]))
        return self.sessions[name]

    def first(self, again=False):
        """第一位系统管理员。"""
        return self.login(self.opening["username"], again)

    def config(self, plan):
        """按现有编号重写业务资料文件。"""
        files.write_config(self.site["configDir"], self.state, plan)


def change(session, kind, body):
    """两步办理：先预览拿凭证，再按原内容确认。"""
    ticket = session.post(f"hcm/{kind}/preview", body)["ticket"]
    sent = {key: body[key] for key in ("requestKey", "action", "id", "userId", "roleId") if key in body}
    return session.post(f"hcm/{kind}/change", {**sent, "ticket": ticket})


def expect(reason, work):
    """只放过一种预料中的拒绝，其他拒绝照常停下。"""
    try:
        return work()
    except Refused as refused:
        if refused.body.get("reason") != reason:
            raise
        return None


__all__ = ["Context", "Pause", "Refused", "Stopped", "change", "expect", "request_key"]
