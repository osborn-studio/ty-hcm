"""前半段：门店、岗位、两位管理员、三位人事。都走网页用的接口。"""
from client import encrypt, fresh_key
from context import Stopped, change, request_key
from people import EMPLOYEES, OFFICE, POSITIONS, SECOND, STORES, position_code

# 接入组织历史时，按核准资料新建的部门：编码、名称。
NEW_UNIT = ("ADMIN", "模拟行政部")


def plan(ctx):
    """业务资料文件里除编号以外的内容。"""
    first, second = ctx.one[2], SECOND[2]
    return {"labels": {"payGroups": [{"id": "month", "name": "虚构月薪组"}],
                       "worksites": [{"id": code, "name": name} for code, name in STORES]},
            "people": [(key, name) for _, name, key in (ctx.one, SECOND, *OFFICE)],
            "org": {"rootCode": ctx.company, "newName": NEW_UNIT[1], "newCode": NEW_UNIT[0], "applicant": first, "approver": second,
                    "today": ctx.state["done"].get("day-org") or ctx.day(0), "baselineOn": "2020-01-01"}}


def prepare(ctx):
    """先放好全部业务资料文件，没有内容的放空清单。后端第一次启动前做，少一份就有页面打不开。"""
    if not ctx.opened():
        raise Stopped("开通申请的起点 from 晚于今天零时，今天录不了规则。清空重来时把起点写早，或明天再执行这条命令。")
    ctx.config(plan(ctx))


def directory(ctx):
    """先建门店和岗位，再接入组织历史。接入以后，组织只能按核准资料变更。"""
    admin = ctx.first()
    for code, name in STORES:
        row = {"name": name, "code": code, "type": "DIVISION", "status": "ON", "parentId": ctx.state["root"]}
        ctx.once(f"org-{code}", lambda row=row: admin.post("org-units", {"data": row, "requestKey": request_key()})["id"])
    ctx.state["stores"] = [{"id": ctx.state["done"][f"org-{code}"], "code": code, "name": name} for code, name in STORES]
    for store in ctx.state["stores"]:
        for prefix, name, kind, seats in POSITIONS:
            row = {"name": name, "code": position_code(prefix, store["code"]), "type": kind, "status": "ON",
                   "orgUnitId": store["id"], "headcount": seats}
            ctx.once(f"post-{row['code']}", lambda row=row: admin.post("positions", {"data": row, "requestKey": request_key()})["id"])
    # 组织变更不能从过去的日子生效。还没接入时用今天，接入以后不再变。
    if "org-history" not in ctx.state["done"]:
        ctx.state["done"]["day-org"] = ctx.day(0)
    ctx.config(plan(ctx))


def history(ctx):
    """接入组织历史。没有它，规则核对不了门店，员工也挂不上组织版本。"""
    admin = ctx.first()

    def publish():
        """先预览影响，再按同一份核准资料生效。部门已经在组织里，就是上次办成了。"""
        now = admin.get("enterprise-org/tree")
        if any(row["node"].get("code") == NEW_UNIT[0] for row in now["items"]):
            return True
        body = {"approvalId": "trial-org-1", "guardVersion": now["guardVersion"], "requestKey": fresh_key()}
        admin.post("enterprise-org/preview", body)
        return admin.post("enterprise-org/apply", body)["id"]

    ctx.once("org-history", publish)


def account(ctx, name, realname):
    """开一个账号，口令现场随机生成。"""
    admin = ctx.first()
    row = {"username": name, "realname": realname, "password": encrypt(ctx.password(name), ctx.site["loginKey"]), "status": "NORMAL"}
    ctx.state["users"][name] = ctx.once(f"user-{name}", lambda: admin.post("users", {"data": row, "requestKey": request_key()})["id"])
    ctx.save()
    return ctx.state["users"][name]


def bind(ctx, user, person):
    """管理员直接登记账号是谁。只用于首管给自己，和首管给第二位管理员。"""
    admin = ctx.first()
    row = admin.get(f"hcm/accounts/{user}")
    if not row.get("personKey"):
        change(admin, "accounts", {"id": user, "action": "BIND", "personKey": person, "expectedVersion": row["version"],
                                   "reason": "虚构试用：登记本人", "requestKey": request_key()})
    return True


def manage(ctx, user, action, why):
    """增设或撤下一位系统管理员。资格期限不超过首管自己的期限。"""
    admin = ctx.first()
    now = admin.get(f"hcm/administrators?userId={user}")
    if action not in now["actions"]:
        return action
    body = {"action": action, "userId": user, "requestKey": request_key(), "reason": f"虚构试用：{why}", "guardVersion": now["guardVersion"]}
    if action == "ADD":
        body.update({"from": "", "until": now["ceilingUntil"]})
    return change(admin, "administrators", body)["action"]


def administrators(ctx):
    """首管先登记自己，再开出第二位管理员。两位都管全部账套。"""
    (first, _, one), (second, name, two) = ctx.one, SECOND
    ctx.once("bind-first", lambda: bind(ctx, ctx.state["users"][first], one))
    admin, user = ctx.first(again=True), account(ctx, second, name)
    ctx.state["managers"] = [ctx.state["managers"][0], {"userId": user, "personKey": two}]
    ctx.config(plan(ctx))
    ctx.once("bind-second", lambda: bind(ctx, user, two))

    ctx.once("second-admin", lambda: manage(ctx, user, "ADD", "第二位系统管理员"))


def link(ctx, user, name, source):
    """把账号和人对上。一位管理员提交，另一位管理员核对。source 是名单 LIST 或花名册 ROSTER。已经对上或已经提交的不重办。"""
    one, two = ctx.first(), ctx.login(SECOND[0])
    account_now, mine = one.get(f"hcm/accounts/{user}"), lambda: [
        row for row in two.get("enterprise-users/links?view=OPEN&page=1&pageSize=50")["items"] if row["userId"] == user]
    if account_now.get("personKey"):
        return True
    if not mine():
        apply(one, (user, account_now["version"]), name, source)
    row = mine()[0]
    two.post("enterprise-users/links/approve", {"id": row["id"], "revision": row["revision"], "acceptNameDifference": False})
    return True


def apply(one, target, name, source):
    """提交一份对应申请。target 是（账号，账号版本）。名单里必须正好找到这一个人。"""
    found = one.post("enterprise-users/links/candidates", {"query": name, "source": source, "page": 1, "pageSize": 20})["items"]
    if len(found) != 1:
        raise Stopped("账号对应员工时，名单里没有正好找到一个人。", f"{name} 找到 {len(found)} 人")
    one.post("enterprise-users/links/submit", {"userId": target[0], "accountVersion": target[1], "ref": found[0]["ref"], "source": source,
                                               "reason": "虚构试用：登记本人", "requestKey": fresh_key()})


def personnel_staff(ctx):
    """三位人事还没有员工档案，从已核实名单登记。"""
    for name, realname, _ in OFFICE:
        user = account(ctx, name, realname)
        ctx.once(f"link-{name}", lambda user=user, realname=realname: link(ctx, user, realname, "LIST"))


def roster_staff(ctx):
    """店长和员工的账号对到花名册里的本人。对上以后，离职会连同账号权限一起处理。"""
    for realname, _, _, _, _, name in EMPLOYEES:
        if name:
            user = account(ctx, name, realname)
            ctx.once(f"link-{name}", lambda user=user, realname=realname: link(ctx, user, realname, "ROSTER"))
