"""规则只能用服务端命令录，准备人和核对人必须是两个自然人。这里先后用两个人的账号执行。"""
import hashlib
import json
import os
import subprocess

import files
from context import Stopped, request_key
from people import OFFICE, POSITIONS, position_code

# 准备人、核对人的账号。
MAKER, CHECKER = OFFICE[0][0], OFFICE[1][0]
# 七类单据的审批规则键前缀。后面接公司和门店的摘要，这个写法由程序固定。
FORMS = {"entry": "PER-", "term": "PER-TERM-", "exit": "PER-EXIT-", "resolution": "PER-RES-", "history": "PER-HISTORY-",
         "transfer": "PER-MOVE-", "secondment": "PER-AUX-"}
# 两份导入模板的列。服务端按列名和顺序逐一核对。
TAIL = ["试用期结束日期", "没有试用期", "是否占用编制", "不占用的原因"]
ENTRY_COLUMNS = ["入职登记号", "姓名", "登录账号", "公司", "门店", "岗位", "用工类型", "工资组", "工资金额", "入职日期", *TAIL]
OPENING_COLUMNS = ["姓名", "手机号", "证件类型", "证件号码", "原工号", "公司", "部门", "门店", "岗位", "用工类型", "工资组",
                   "工资金额", "开户银行", "银行卡号", "入职日期", "员工状态", *TAIL]
# 唯一的工资组。
GROUP = "month"


class RuleDesk:
    """逐条准备、查看、核对。每条规则只录一次。"""

    def __init__(self, ctx):
        self.ctx, self.book = ctx, ctx.state["book"]
        self.company, self.zone = ctx.company, ctx.opening["timeZone"]
        self.every = [store["id"] for store in ctx.state["stores"]]

    def run(self, operation, username, extra):
        """内容写进 600 的文件，口令走管道。命令失败时只带出它的错误类别。"""
        body = {"operation": operation, "username": username, "bookId": str(self.book), **extra}
        files.write_private(self.ctx.site["ruleFile"], body)
        done = subprocess.run(self.ctx.site["ruleCommand"], input=self.ctx.password(username) + "\n", text=True,
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False, start_new_session=True)
        os.unlink(self.ctx.site["ruleFile"])
        if done.returncode:
            raise Stopped(f"规则命令 {operation} 没有办成。", done.stderr[-2000:])
        return json.loads(done.stdout)

    def spec(self, subtype, units, extra):
        """每条规则都要写明公司、账套、门店、时区和依据。"""
        return {"schemaVersion": 1, "subtype": subtype, "companyKey": self.company, "bookScope": [self.book], "orgScope": units,
                "zone": self.zone, "business": "PER", "basis": "trial-basis", **extra}

    def record(self, kind, key, spec, until=""):
        """准备人提交，核对人查看差异后确认。返回规则编号。全部规则从同一天起。until 是首个不适用的日子，空着就是长期。"""
        draft = {"kind": kind, "key": key, "revision": "1", "from": self.ctx.start_day("rules"), "proof": "trial-proof", "spec": spec}
        if until:
            draft["until"] = until
        return self.ctx.once(f"rule-{key}", lambda: self.publish(draft))

    def publish(self, draft):
        """核对人引用的是刚才看到的冻结值，内容变了就确认不了。上次已经核对过的，没有待核内容，不再核。"""
        sent = self.run("submit", MAKER, {"requestKey": request_key(), "draft": draft})
        seen = self.run("view", CHECKER, {"target": {"policyId": sent["policyId"]}})
        row = seen.get("pending")
        if not row:
            return sent["policyId"]
        # 提示里的编号由核对人逐字引用，不重新计算。
        decision = {key: row[key] for key in ("policyId", "kind", "key", "revision", "version", "digest")}
        self.run("confirm", CHECKER, {"requestKey": request_key(), "decision": decision})
        return sent["policyId"]


def route_key(form, company, store):
    """审批规则键：前缀加上公司和门店的摘要前 48 位。键不对，核对时会被拒绝。"""
    source = json.dumps([company, str(store)], ensure_ascii=False, separators=(",", ":"))
    return FORMS[form] + hashlib.sha256(source.encode()).hexdigest()[:48]


def keys_ready(ctx):
    """生成密钥文件，登记校验值。在后端第一次启动以前办，就不用再重启。密钥文件丢了，已存的证件和工资就打不开。"""
    files.write_keys(ctx.site["keysFile"], ctx.state["tenant"])
    ctx.once("init-key", lambda: RuleDesk(ctx).run("init-key", ctx.one[0], {}) and True)


def company_rules(ctx):
    """全公司一份的规则：两种编号、查重、两份模板、启用日期、锁定期、到期清理。"""
    desk, co = RuleDesk(ctx), ctx.company
    person, staff = f"person-no-{ctx.state['tenant']}", f"staff-no-{co}"
    # 工号固定五位，人员号六位。位数不对，提交时不报错，核对时才拒绝。
    numbers = {"width": 6, "start": 1, "maxEvidence": "trial-none"}
    desk.record("NUMBER", person, desk.spec("PERSON", desk.every, {"seriesKey": person, "prefix": "P", **numbers}))
    desk.record("NUMBER", staff, desk.spec("STAFF", desk.every, {"seriesKey": staff, "prefix": "MN", **numbers, "width": 5}))
    desk.record("MATCH", "match-id", desk.spec("CARD", desk.every, {"type": "ID", "normalization": "V1", "markerVersion": 1}))
    for key, kind, columns in (("template-entry", "ENTRY", ENTRY_COLUMNS), ("template-opening", "HISTORY", OPENING_COLUMNS)):
        mark = hashlib.sha256("|".join(columns).encode()).hexdigest()
        desk.record("TEMPLATE", key, desk.spec(kind, desk.every, {"columns": columns, "checkVersion": 1, "signature": mark}))
    desk.record("APPROVAL", f"go-live-{co}", desk.spec("ENABLE", desk.every, {"employerKey": co, "enabledFrom": ctx.start_day("rules")}))
    desk.record("APPROVAL", "lock-month", desk.spec("LOCK", desk.every, {"businessCode": "PER", "activatedAt": ctx.lock_time()}), ctx.next_month())
    desk.record("APPROVAL", f"upload-sweep-{ctx.state['tenant']}", desk.spec("SWEEP", desk.every, {"enabled": True}))


def store_rules(ctx, store):
    """每家门店一份的规则：岗位、编制、算薪责任，和不需要接收店的五类审批。"""
    desk, co, code = RuleDesk(ctx), ctx.company, store["code"].lower()
    nodes = {row["node"]["id"]: row["revision"] for row in ctx.first().get("enterprise-org/tree")["items"]}
    for prefix, _, _, seats in POSITIONS:
        name = position_code(prefix, store["code"])
        # 没有上级岗位时整项不写。写成空值会被当作格式错误。
        post = {"orgVersionId": int(nodes[store["id"]]), "employerKey": co, "departmentId": store["id"], "positionKey": name,
                "positionId": ctx.state["done"][f"post-{name}"], "locationKey": store["code"], "quotaKey": f"seat-{name}", "rosterRevision": 1}
        if prefix != POSITIONS[0][0]:
            post["reportsTo"] = position_code(POSITIONS[0][0], store["code"])
        desk.record("APPROVAL", f"post-{name}", desk.spec("POST", [store["id"]], post))
        seen = desk.run("view", MAKER, {"target": {"kind": "APPROVAL", "key": f"post-{name}"}})["current"]
        limit = {"postId": int(seen["postId"]), "rosterRevision": 1, "positionKey": name, "quotaKey": f"seat-{name}", "limit": seats}
        desk.record("APPROVAL", f"seat-{name}", desk.spec("CAPACITY", [store["id"]], limit))
    duty = {"group": GROUP, "payor": co, "currency": "CNY", "operator": "trial-operator", "legal": co, "declarant": co, "calendar": "trial-calendar",
            "worksite": store["code"], "status": "REGULAR", "center": f"center-{code}", "ratio": "1.00000000"}
    desk.record("APPROVAL", f"duty-{code}", desk.spec("DUTY", [store["id"]], duty))
    for form in ("entry", "term", "exit", "resolution", "history"):
        route(ctx, form, store, ["approve"])


def pay_rule(ctx):
    """工资组合全公司一份，写明两家门店。一家店一份的话，员工调去另一家店时原工资不适用，调动会被拒绝。"""
    desk = RuleDesk(ctx)
    desk.record("APPROVAL", f"pay-{GROUP}", desk.spec("PAYROLL", desk.every, {
        "group": GROUP, "payor": ctx.company, "unit": "MONTH", "currency": "CNY", "responsibilityVersion": 1}))


def route(ctx, form, store, actions):
    """审批按角色派人：审批给人事审批，接收确认给店长。两位审批互为替补。"""
    desk, holders = RuleDesk(ctx), {"approve": "checker", "receive": "leader"}
    steps = [{"step": index, "qualification": action, "mode": "ROLE", "roleId": ctx.state["roles"][holders[action]]}
             for index, action in enumerate(actions, 1)]
    desk.record("APPROVAL", route_key(form, ctx.company, store["id"]), desk.spec("APPROVAL", [store["id"]], {
        "formKey": form, "objectId": store["code"].lower(), "steps": steps}))


def move_rules(ctx):
    """调动和支援要由接收店的店长先确认，所以放在店长开好账号和授权之后。"""
    for store in ctx.state["stores"]:
        for form in ("transfer", "secondment"):
            route(ctx, form, store, ["receive", "approve"])


def ready(ctx):
    """逐公司核对有没有缺项。"""
    found = RuleDesk(ctx).run("check", CHECKER, {})
    missing = [item["label"] for company in found["companies"] for item in company["missing"]]
    if not found["ready"]:
        raise Stopped("规则还没有备齐：" + "、".join(missing))
