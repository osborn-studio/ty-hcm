"""角色上限和每个人的授权范围。新授权都要另一位管理员核准才生效。"""
from client import fresh_key
from context import Stopped, change, expect, request_key
from people import EMPLOYEES, OFFICE, SECOND, STORES
from setup import manage, plan

# 人事经办：准备规则、发起和执行各类单据，不能审批自己发起的单据。
MAKER = tuple("""config_load match pending roster entry arrange upload download withdraw verify proxyFill handle
 phone_edit identity_edit card_edit note execute arrival inspect arrivalView inPerson recover terminate takeover
 regularize promote pay_change relation_change term_withdraw term_recover term_execute term_cancel term_cancel_confirm
 term_terminate term_takeover transfer transfer_withdraw transfer_recover transfer_execute transfer_cancel
 transfer_cancel_confirm transfer_terminate transfer_takeover secondment secondment_withdraw secondment_recover
 secondment_execute secondment_cancel secondment_cancel_confirm secondment_terminate secondment_takeover
 exit exit_withdraw exit_recover exit_execute exit_cancel exit_cancel_confirm exit_terminate exit_takeover confirm_exit
 reschedule_exit cancel_exit restore_exit exit_replace resolve resolution_withdraw resolution_recover resolution_execute
 enroll_submit import import_download export export_download""".split())

# 人事审批：核对规则和名单、审批各类单据，不能发起。
CHECKER = tuple("""config_confirm match pending roster approvalView approve return exception_return checkName card_check
 enroll_check history_approve term_approve term_return term_exception_return pay_approve transfer_approve transfer_return
 transfer_exception_return secondment_approve secondment_return secondment_exception_return exit_approve exit_return
 exit_exception_return restore_exit_approve verify_exit_replacement resolution_approve resolution_return
 resolution_exception_return""".split())

# 店长：只看本店，确认调入。看不到手机号、证件、银行卡和工资。
LEADER = ("storeView", "roster", "transfer_receive", "secondment_receive")

# 到岗确认：对照证件查验本人，办成入职。“执行生效”必须给，只给另外三项时一张待到岗的单也看不到。
ARRIVAL = ("arrivalView", "inspect", "arrival", "execute")

# 各家店长能办的事。一店店长兼到岗确认，二店店长不兼，二店的到岗由经办办。
LEADERS = {STORES[0][0]: LEADER + ARRIVAL, STORES[1][0]: LEADER}

# 授权能看到的最早业务日期，要早于所有虚构员工的入职日。
FIRST_DAY = "2020-01-01"


def template(ctx, role, actions):
    """设置一个角色最多能做什么。上限只是封顶，不等于给了任何人。"""
    admin = ctx.first()
    now = admin.get(f"enterprise-roles/template?roleId={role}")
    book = now["catalogs"][0]
    stores = [store["code"].lower() for store in ctx.state["stores"]]
    rules = [{"bookId": book["bookId"], "sourceVersion": book["sourceVersion"], "itemId": f"per.{action}",
              "objectIds": stores, "until": ctx.grant_end()[1]} for action in actions]
    body = {"roleId": role, "expectedVersion": now["role"]["version"], "revision": now["revision"], "action": "EDIT",
            "rules": rules, "reason": "虚构试用：设置角色上限", "requestKey": fresh_key()}
    body["guardVersion"] = admin.post("enterprise-roles/template/preview", body)["guardVersion"]
    admin.post("enterprise-roles/template/apply", body)
    return True


def role_change(ctx, body):
    """角色变更也要先预览，再带着预览时的版本确认。"""
    admin = ctx.first()
    body = {**body, "reason": "虚构试用：审批和经办分开", "requestKey": request_key()}
    body["guardVersion"] = admin.post("enterprise-roles/preview", body)["guardVersion"]
    return admin.post("enterprise-roles/apply", body)["id"]


def enable_role(ctx, number):
    """新建的角色先是草稿，设好上限后启用，才能分配给人。"""
    row = ctx.first().get(f"enterprise-roles/template?roleId={number}")["role"]
    if row["state"] == "ENABLED":
        return number
    return role_change(ctx, {"id": number, "action": "ENABLE", "expectedVersion": row["version"]})


def roles(ctx):
    """三个角色各设上限：人事专员、人事审批、管理层（店长用）。"""
    rows = {row["code"]: row["id"] for row in ctx.first().get("hcm/roles")["items"]}
    # 四个预设角色没有单独的人事审批，新建一个，和人事经办分开。
    checker = rows.get("hr_checker") or ctx.once("role-checker", lambda: role_change(ctx, {
        "name": "人事审批", "code": "hr_checker", "description": "核对规则和名单，审批各类单据", "action": "CREATE"}))
    ctx.state["roles"] = {"maker": rows["hcm:hr"], "checker": checker, "leader": rows["hcm:management"]}
    for name, actions in (("maker", MAKER), ("checker", CHECKER), ("leader", LEADER + ARRIVAL)):
        ctx.once(f"template-{name}", lambda name=name, actions=actions: template(ctx, ctx.state["roles"][name], actions))
    ctx.once("role-enable", lambda: enable_role(ctx, checker))


def allocate(ctx, user, role, scope, pair=None):
    """给一个人分配一个角色的动作和门店。scope 是（动作，门店编码）。上次停在待核的，直接接着核准。已经核准的不重办。

    pair 是提交人和核准人，不写就是首位和第二位管理员。核准人不能是提交人，也不能是受让人。
    """
    number, pair = ctx.state["roles"][role], pair or (ctx.one[0], SECOND[0])
    if ctx.login(pair[0]).get(f"hcm/allocations?roleId={number}&userId={user}")["assigned"]:
        return True
    if not held(ctx.login(pair[1]), user, number):
        submit(ctx, pair[0], (user, number), scope)
    return release(ctx.login(pair[1]), user, number)


def submit(ctx, sender, target, scope):
    """一位管理员提交。target 是（账号，角色）。新授权必须先待核，直接生效就说明站点没装好。"""
    (user, number), (actions, stores), (last, until) = target, scope, ctx.grant_end()
    admin = ctx.login(sender)
    now = admin.get(f"hcm/allocations?roleId={number}&userId={user}")
    choices = [{"itemId": f"per.{action}", "objectIds": [code.lower() for code in stores], "dateFrom": FIRST_DAY, "dateTo": last}
               for action in actions]
    body = {"action": "ASSIGN", "roleId": number, "userId": user, "guardVersion": now["guardVersion"], "sourceVersion": now["sourceVersion"],
            "requestKey": request_key(), "reason": "虚构试用：分配范围", "from": "", "until": until, "choices": choices}
    if expect("GRANT_HELD", lambda: change(admin, "allocations", body)) is not None:
        raise Stopped("新授权没有待核就生效了。这个站点的结构没有装好，先不要继续。")


def held(admin, user, number):
    """核准人看到的、这个人这个角色的待核授权。"""
    rows = admin.get("enterprise-access/holds")["items"]
    return [row for row in rows if row["userId"] == user and (row.get("scope") or {}).get("roleId") == number]


def release(admin, user, number):
    """另一位管理员核准。有员工档案的按在职工作给，离职时一起收回。没有档案的单独说明依据。"""
    row = held(admin, user, number)[0]
    jobs = [job["id"] for job in row.get("jobs") or []]
    basis = {"jobs": jobs} if jobs else {"independent": True}
    body = {"id": row["id"], "userId": user, "proof": "trial-approved", **basis}
    return admin.post("enterprise-access/holds/approve", body)["grantId"]


def personnel_grants(ctx):
    """经办一人，审批两人。两位审批互为替补。"""
    every = [store["code"] for store in ctx.state["stores"]]
    for (name, _, _), role, actions in zip(OFFICE, ("maker", "checker", "checker"), (MAKER, CHECKER, CHECKER)):
        user = ctx.state["users"][name]
        ctx.once(f"grant-{name}", lambda user=user, role=role, actions=actions: allocate(ctx, user, role, (actions, every)))


def leader_grants(ctx):
    """店长只管自己那家店。依据是花名册里的在职工作，离职时一起收回。"""
    for _, store, prefix, _, _, name in EMPLOYEES:
        if prefix == "lead":
            user = ctx.state["users"][name]
            ctx.once(f"grant-{name}", lambda user=user, store=store: allocate(ctx, user, "leader", (LEADERS[store], [store])))


def manager_grants(ctx):
    """两位管理员要看得到员工姓名，才能核对账号是谁的。

    两人只能互相提交，核准要第三位管理员。审批戊临时担任，办完就撤下。
    """
    (one, _, _), (two, _, _), (third, _, key) = ctx.one, SECOND, OFFICE[2]
    user, every = ctx.state["users"][third], [store["code"] for store in ctx.state["stores"]]
    if "third-left" in ctx.state["done"]:
        return
    if all(row["userId"] != user for row in ctx.state["managers"]):
        ctx.state["managers"].append({"userId": user, "personKey": key})
        ctx.config(plan(ctx))
    ctx.once("third-admin", lambda: manage(ctx, user, "ADD", "临时核准管理员的花名册范围"))
    ctx.login(third, again=True)
    for sender, target in ((two, one), (one, two)):
        ctx.once(f"grant-{target}", lambda sender=sender, target=target: allocate(
            ctx, ctx.state["users"][target], "leader", (("storeView",), every), (sender, third)))
    ctx.once("third-left", lambda: manage(ctx, user, "REMOVE", "临时核准已办完"))
    # 目录里也去掉这个人，名单和实际资格保持一致。
    ctx.state["managers"] = [row for row in ctx.state["managers"] if row["userId"] != user]
    ctx.save()
    ctx.config(plan(ctx))
    ctx.sessions.clear()
