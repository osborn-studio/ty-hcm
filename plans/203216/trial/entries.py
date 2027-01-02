"""入职单：发起、激活账号、本人填写、核验、送审、审批、到岗。每张单停在 people 里写好的那一步。"""
import base64
import hashlib

from client import encrypt, fresh_key, request_key
from desk import act, desk
from people import EMPLOYEES, NEWCOMERS, card, identity, phone, position_code
from picture import picture
from rules import CHECKER, GROUP, MAKER

VERIFY, ARRIVAL = "enterprise-personnel-verify", "enterprise-personnel-arrival"

# 办理的先后顺序。停在哪一步，就办完它和它前面的。“退回补交”是核验时的另一种结果，只办到填写。
STEPS = ("issued", "filled", "verified", "submitted", "approved", "arrived")


class Entry:
    """一张入职单。"""

    def __init__(self, ctx, index, person):
        """编号接在在职员工后面，证件、卡号和手机号不会重复。"""
        self.ctx, self.index = ctx, len(EMPLOYEES) + 90 + index
        self.name, self.store, self.login, self.stop = person

    @property
    def case(self):
        """发起后才有单号。"""
        return self.ctx.state["done"][f"issue-{self.login}"]

    def issued(self):
        """经办发起，今天入职，上级用系统带出的店长。再由管理员当面核实，发激活凭据，本人设口令。"""
        ctx, maker, store = self.ctx, self.ctx.login(MAKER), next(s for s in self.ctx.state["stores"] if s["code"] == self.store)
        post, day = position_code("clerk", self.store), ctx.start_day(self.login)
        scope = {"company": ctx.company, "store": str(store["id"])}
        query = {**scope, "day": day, "employment": "FULL_TIME", "page": 1, "pageSize": 20}
        chosen = next(p for p in maker.post("enterprise-personnel/drafts/posts", query)["items"] if p["position"] == post)
        terms = {**scope, "position": post, "start": day, "employment": "FULL_TIME", "noProbation": True, "supervisor": chosen["supervisor"],
                 "seat": "COUNT", "payGroup": GROUP, "amount": "5000.00"}
        ctx.once(f"issue-{self.login}", lambda: maker.post("enterprise-personnel/drafts/issue", {
            "login": self.login, "name": self.name, "mode": "SELF", "terms": terms, "requestId": request_key(), "confirmed": True})["caseId"])
        self.activate()

    def activate(self):
        """激活凭据只用一次，不保存、不打印。断在中间就重新发一张。已经激活过就跳过。"""
        admin = self.ctx.first()
        rows = admin.get(f"users?page=1&pageSize=20&keyword={self.login}")["items"]
        user = next(row for row in rows if row["username"] == self.login)
        if user["status"] != "PENDING":
            return
        ticket = admin.post("enterprise-personnel-activation/issue", {"userId": user["id"], "requestId": fresh_key()})
        guest = self.ctx.guest(self.login)
        guest.post("personnel-activation/consume", {"issueNo": ticket["issueNo"], "token": ticket["token"], "requestId": fresh_key(),
                                                    "password": encrypt(guest.password, guest.key)})

    @property
    def me(self):
        """新人本人的专用会话，只能办自己的入职，不能选账套。"""
        if self.login not in self.ctx.sessions:
            self.ctx.sessions[self.login] = self.ctx.guest(self.login).login()
        return self.ctx.sessions[self.login]

    def view(self):
        """本人页面现在的内容。"""
        return self.me.post("my-entry/read", {"caseId": self.case})

    def target(self):
        """本人页面当前的版本。每次保存前都重新读。"""
        view = self.view()
        return {**{key: view[key] for key in ("caseId", "revision", "version", "epoch")}, "requestId": fresh_key()}

    def filled(self):
        """本人填资料、传两张假照片、声明属实。已经提交过的不重办，填过的和传过的照片跳过。"""
        me, view = self.me, self.view()
        if view["stage"] not in ("FILL", "SUPPLEMENT"):
            return view["stage"]
        values = {"name": self.name, "phone": phone(self.index), "identity.kind": "OTHER", "identity.number": identity(self.index),
                  "bank.name": "虚构银行", "bank.number": card(self.index)}
        empty = {key: value for key, value in values.items() if not view["values"].get(key)}
        if empty:
            me.post("my-entry/save", {**self.target(), "values": empty, "mask": sorted(empty)})
        have = {row["category"] for row in view["materials"]}
        for order, kind in enumerate(("ID_INFO", "BANK_CARD")):
            if kind not in have:
                self.photo(me, kind, picture(self.index * 2 + order))
        return me.post("my-entry/declare", {**self.target(), "truth": True})["stage"]

    def photo(self, me, kind, raw):
        """声明、传内容、归单，三步用同一个请求号。"""
        mark = hashlib.sha256(raw).hexdigest()
        body = {**self.target(), "category": kind, "sequence": 1, "edition": "1", "extension": "png", "size": str(len(raw)), "digest": mark}
        me.post("my-entry/photo", {**body, "phase": "BEGIN"})
        me.post("my-entry/photo", {**body, "phase": "PART", "ordinal": 1, "partDigest": mark, "content": base64.b64encode(raw).decode()})
        me.post("my-entry/photo", {**body, "phase": "ATTACH"})

    def page(self):
        """经办的核验页。"""
        return self.ctx.login(MAKER).post(f"{VERIFY}/read", {"caseId": self.case, "purpose": "VERIFY"})

    def evidence(self, page, item):
        """核验每一项要带的依据：手机号写明电话核实，其余先看完对应的照片。"""
        if item == "phone":
            return {"explanation": "虚构试用：已电话核实本人"}
        bank, maker = item.startswith("bank."), self.ctx.login(MAKER)
        file = next(row for row in page["originals"] if (row["category"] == "BANK_CARD") == bank)
        ref = {"caseId": self.case, "assetId": file["assetId"], "edition": file["edition"]}
        seen = maker.post(f"{VERIFY}/material/view", ref)["readKey"]
        maker.post(f"{VERIFY}/material/shown", {**ref, "readKey": seen})
        # 照片上没有持卡人姓名，要写明已向本人核实。证件有没有过期要明确选。
        extra = {"bank.holder": {"ownerConfirmed": True, "explanation": "虚构试用：已向本人核实"}, "identity.expiry": {"expired": False}}
        return {"readKey": seen, **extra.get(item, {})}

    def verified(self):
        """经办逐项核验。每核一项都重新读一次，已经核过的不重复核。"""
        maker = self.ctx.login(MAKER)
        while True:
            page = self.page()
            row = next((item for item in page["items"] if item["state"] != "PASSED"), None)
            if row is None:
                return len(page["items"])
            body = {"target": page["target"], "requestId": fresh_key(), "item": row["item"], "generation": row["generation"], "pass": True, "verified": True}
            maker.post(f"{VERIFY}/item/verify", {**body, **self.evidence(page, row["item"])})

    def returned(self):
        """银行卡照片退回，请本人重新上传。已经退回的不再退。"""
        if self.view()["stage"] == "VERIFY":
            page = self.page()
            row = next(item for item in page["items"] if item["item"] == "bank.photo")
            back = {"item": row["item"], "generation": row["generation"], "explanation": "虚构试用：照片看不清，请重新上传",
                    "readKey": self.evidence(page, row["item"])["readKey"]}
            self.ctx.login(MAKER).post(f"{VERIFY}/item/verify", {"target": page["target"], "requestId": fresh_key(), "returns": [back]})
        return self.view()["stage"]

    def submitted(self):
        """经办提交审批。已经送审的不重复送。"""
        row = desk(self.ctx, MAKER, "mine", self.case)
        return act(self.ctx, MAKER, row, "SUBMIT")["state"] if row["state"] == "DRAFT" else row["state"]

    def approved(self):
        """审批人自己看过证件原件才能同意。已经同意的不再办。"""
        row = desk(self.ctx, CHECKER, "pending", self.case)
        if row:
            self.originals()
            act(self.ctx, CHECKER, row, "APPROVE")
        return desk(self.ctx, CHECKER, "handled", self.case)["state"]

    def originals(self):
        """审批人逐张看证件和银行卡原件。"""
        checker = self.ctx.login(CHECKER)
        for file in checker.post(f"{VERIFY}/read", {"caseId": self.case, "purpose": "APPROVAL"})["originals"]:
            ref = {"caseId": self.case, "assetId": file["assetId"], "edition": file["edition"]}
            seen = checker.post(f"{VERIFY}/original/view", ref)["readKey"]
            checker.post(f"{VERIFY}/original/shown", {**ref, "readKey": seen})

    def arrived(self):
        """一店店长登记到店、对照证件查验本人，再确认到岗。办成后新人进花名册。每一步先看办过没有。"""
        ctx, who = self.ctx, next(row[5] for row in EMPLOYEES if row[1] == self.store and row[2] == "lead")
        if desk(ctx, MAKER, "mine", self.case)["execution"] != "READY":
            return True
        leader, read = ctx.login(who), lambda: ctx.login(who).post(f"{ARRIVAL}/detail", {"caseId": self.case})
        detail = read()
        if detail["state"] == "NONE":
            leader.post(f"{ARRIVAL}/report", {"caseId": self.case, "expectedVersion": detail["version"], "actualDay": ctx.start_day(self.login),
                                              "sourceRef": "虚构到店登记", "requestId": fresh_key()})
            detail = read()
        if detail["state"] == "REPORTED":
            leader.post(f"{ARRIVAL}/inspect", {"caseId": self.case, "arrivalId": detail["facts"][-1]["id"], "expectedVersion": detail["version"],
                                               "personSeen": True, "originalSeen": True, "match": True, "requestId": fresh_key()})
        return bool(act(ctx, who, desk(ctx, who, "all", self.case), "DISPATCH"))


def entries(ctx):
    """六张入职单，分别停在六个不同的步骤。"""
    for index, person in enumerate(NEWCOMERS, 1):
        entry = Entry(ctx, index, person)
        last = "filled" if entry.stop == "returned" else entry.stop
        for step in STEPS[:STEPS.index(last) + 1] + (("returned",) if entry.stop == "returned" else ()):
            ctx.once(f"{step}-{entry.login}", getattr(entry, step))
