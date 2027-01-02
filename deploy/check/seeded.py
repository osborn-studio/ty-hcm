"""核对试用站的虚构资料真的能用：经办 HR 看得到全部入职单，普通员工只看得到自己。只在临时机器上用。

设置从环境变量来：SEED_DIR 造数程序的位置，SEED_URL 网页容器，SEED_KEY 登录传输密钥，SEED_LIST 账号清单，SEED_BOOK 账套。
屏幕上只有数量和状态码，不打印姓名、口令和号码。
"""

import datetime
import os
import sys

sys.path.insert(0, os.environ["SEED_DIR"])

from client import Session  # noqa: E402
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


def main():
    """先看经办，再看普通员工。员工查名单和入职单都要被拒绝。"""
    saved, day = passwords(), datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=8))).date().isoformat()
    people, mine = "enterprise-personnel/roster/list", {"day": day}
    clerk, staff = enter(saved, "trial_hr_c"), enter(saved, "trial_staff_1")
    found = clerk.post("enterprise-personnel/entries/list", {"page": 1, "pageSize": 50})
    same("经办看到的入职单", len(NEWCOMERS), int(found["total"]))
    print(f"== 经办看到的员工：{clerk.post(people, mine).get('total')}")
    # 普通员工只有“我的资料”，而且是本人那一份。
    me = staff.get("hcm/my-profile")
    name = next(row[0] for row in EMPLOYEES if row[5] == "trial_staff_1")
    same("员工看到的是本人", True, bool(me.get("linked")) and me.get("name") == name)
    for title, path, body in (("员工查入职单", "enterprise-personnel/entries/list", {}), ("员工查名单", people, mine)):
        same(title, 403, staff.status("POST", path, body))


main()
