"""核对试用站的虚构资料真的能用：经办看得到全部单子，审批人看得到等他办的，普通员工只看得到自己的资料。只在临时机器上用。

设置从环境变量来：SEED_DIR 造数程序的位置，SEED_URL 网页容器，SEED_KEY 登录传输密钥，SEED_LIST 账号清单，SEED_BOOK 账套，
SEED_STATE 造数时记下的单号。
屏幕上只有数量和状态码，不打印姓名、口令和号码。
"""

import datetime
import json
import os
import sys

sys.path.insert(0, os.environ["SEED_DIR"])

from client import Refused, Session  # noqa: E402
from people import EMPLOYEES, NEWCOMERS  # noqa: E402


def passwords():
    """账号清单每行是账号、姓名、身份、口令，第一行是表头。"""
    with open(os.environ["SEED_LIST"], encoding="utf-8") as src:
        rows = [line.rstrip("\n").split("\t") for line in src][1:]
    return {row[0]: row[3] for row in rows}


def enter(saved, name):
    """按网页的方式登录。"""
    return Session(os.environ["SEED_URL"], os.environ["SEED_KEY"], name, saved[name]).login(os.environ["SEED_BOOK"])


def same(title, want, got):
    """两个值不同就停，说明是哪一项。"""
    if want != got:
        sys.exit(f"::error::{title}：应为 {want}，实际 {got}")
    print(f"== {title}：{got}")


def drafts():
    """造数时记下的单号：调薪、调店、离职，和停在审批那一步的入职单。"""
    with open(os.environ["SEED_STATE"], encoding="utf-8") as src:
        done = json.load(src)["done"]
    entry = next(row[2] for row in NEWCOMERS if row[3] == "submitted")
    return {"入职": done[f"issue-{entry}"], "调薪": done["draft-pay"], "调店": done["draft-store"], "离职": done["draft-exit"]}


def rows(who, path, body):
    """这一页里能看到的单子，按单号排。没有权限打开这一页，也就是一张都看不到。其他错误照样报出来。"""
    try:
        return {row["caseId"]: row for row in who.post(f"enterprise-personnel/{path}", body).get("items", [])}
    except Refused as refused:
        if refused.status != 403:
            raise
        return {}


def opened(who, row):
    """拿着单号、修订号和版本直接打开审批页，只要状态码。"""
    return who.status("POST", "enterprise-personnel/approvals/compare",
                      {"caseId": row["caseId"], "revisionNo": str(row["revision"]), "expectedVersion": row["version"]})


def check_approvers(saved, made):
    """两位审批人都要看到入职、调薪、离职三张待办，也打得开。调店先等二店店长确认，这时在店长的待办里。返回看到的单子。"""
    names, found = {case: name for name, case in made.items()}, {}
    three = ("入职", "调薪", "离职")
    for title, login, want in (("审批人", "trial_hr_d", three), ("替补审批人", "trial_hr_e", three), ("二店店长", "trial_lead_s2", ("调店",))):
        who = enter(saved, login)
        seen = rows(who, "approvals/desk", {"tab": "pending"})
        same(f"{title}的待办", sorted(want), sorted(names.get(case, "不认识的单") for case in seen))
        same(f"{title}打开待办", {200}, {opened(who, row) for row in seen.values()})
        found.update(seen)
    return found


def check_staff(saved, found):
    """员工看不到任何人的单子，自己正在调薪、调店的也看不到。知道单号直接打开也不行。"""
    page = {"page": 1, "pageSize": 50}
    for login in ("trial_staff_1", "trial_staff_2", "trial_staff_5"):
        staff, seen = enter(saved, login), {}
        for path, body in (("approvals/desk", {"tab": "all"}), ("entries/list", page), ("moves/list", page), ("exits/list", page)):
            seen.update(rows(staff, path, body))
        same(f"{login} 看到的单子", 0, len(seen))
        same(f"{login} 直接打开 {len(found)} 张单子都被拒绝", True, {opened(staff, row) for row in found.values()} <= {403, 404})


def main():
    """先看经办，再看审批人，最后看普通员工。员工查名单和入职单都要被拒绝。"""
    saved, day = passwords(), datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=8))).date().isoformat()
    people, mine = "enterprise-personnel/roster/list", {"day": day}
    clerk, staff = enter(saved, "trial_hr_c"), enter(saved, "trial_staff_1")
    for title, path, want in (("入职单", "entries", len(NEWCOMERS)), ("异动单", "moves", 2), ("离职单", "exits", 1)):
        same(f"经办看到的{title}", want, int(clerk.post(f"enterprise-personnel/{path}/list", {"page": 1, "pageSize": 50})["total"]))
    print(f"== 经办看到的员工：{clerk.post(people, mine).get('total')}")
    found = check_approvers(saved, drafts())
    # 普通员工只有“我的资料”，而且是本人那一份。
    me = staff.get("hcm/my-profile")
    name = next(row[0] for row in EMPLOYEES if row[5] == "trial_staff_1")
    same("员工看到的是本人", True, bool(me.get("linked")) and me.get("name") == name)
    for title, path, body in (("员工查入职单", "enterprise-personnel/entries/list", {}), ("员工查名单", people, mine)):
        same(title, 403, staff.status("POST", path, body))
    check_staff(saved, found)


main()
