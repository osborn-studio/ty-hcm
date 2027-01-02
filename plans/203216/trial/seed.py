"""造数总入口。由 data.sh 核对过站点以后调用，设置都从环境变量来，不在命令行里出现。

屏幕上只有做到哪一步和用时。编号、口令和出错的详细内容只写进 600 的文件。
"""
import json
import os
import sys
import time
import traceback

import entries
import fields
import files
import grants
import moves
import people
import roster
import rules
import setup
from context import Context, Pause, Refused, Stopped

# 时间到了先停下时的退出码。再执行一次同一条命令就接着办。
AGAIN = 75


def stores(ctx):
    """两家门店各录一套规则，再录两家店共用的工资组合。"""
    for store in ctx.state["stores"]:
        rules.store_rules(ctx, store)
    rules.pay_rule(ctx)


def accounts(ctx):
    """给试用的人看的账号清单。只写进 600 的文件。"""
    rows = [(*ctx.one[:2], "系统管理员"), (*people.SECOND[:2], "系统管理员")]
    rows += [(*row[:2], title) for row, title in zip(people.OFFICE, ("HR 经办", "HR 审批", "HR 审批（替补）"))]
    rows += [(row[5], row[0], f"{row[1]} {'店长' if row[2] == 'lead' else '普通员工'}") for row in people.EMPLOYEES if row[5]]
    rows += [(row[2], row[0], f"{row[1]} 新入职") for row in people.NEWCOMERS]
    lines = ["账号\t姓名\t身份\t口令", *("\t".join((*row, ctx.password(row[0]))) for row in rows)]
    files.write_private(os.path.join(ctx.folder, "accounts.txt"), "\n".join(lines) + "\n")


# 两条命令各做哪些步骤。次序不能换，后一步用到前一步建好的内容。
STAGES = {
    "prepare": (("放好业务资料文件", setup.prepare), ("生成密钥，登记校验值", rules.keys_ready)),
    "seed": (("门店和岗位", setup.directory), ("组织历史", setup.history), ("第二位管理员", setup.administrators),
             ("三位人事的账号", setup.personnel_staff), ("角色上限", grants.roles), ("人事授权", grants.personnel_grants),
             ("管理员核对姓名用的授权", grants.manager_grants), ("公司规则", rules.company_rules), ("门店规则", stores),
             ("资料权限", fields.visibility), ("十名在职员工", roster.employees), ("员工账号", setup.roster_staff),
             ("店长授权", grants.leader_grants), ("调动和支援的审批规则", rules.move_rules), ("核对规则备齐", rules.ready),
             ("六张入职单", entries.entries), ("调薪、调店、离职各一张", moves.moves), ("账号清单", accounts)),
}


def site():
    """读 data.sh 交过来的设置。不是试用站就不动。"""
    env = os.environ
    if env.get("TRIAL_STAGE") != "trial":
        raise Stopped("这里不是试用站，不能放虚构资料。")
    return {"baseUrl": env["TRIAL_URL"], "loginKey": env["TRIAL_LOGIN_KEY"], "openingFile": env["TRIAL_OPENING"], "receiptFile": env["TRIAL_RECEIPT"],
            "adminPasswordFile": env["TRIAL_ADMIN_PASSWORD"], "stateDir": env["TRIAL_STATE"], "configDir": env["TRIAL_CONFIG"],
            "keysFile": os.path.join(env["TRIAL_KEYS"], "personnel-keys.json"), "ruleFile": os.path.join(env["TRIAL_CONFIG"], "trial-rule.json"),
            "ruleCommand": [env["TRIAL_TOOL"], "rule"], "limit": int(env["TRIAL_LIMIT"])}


def note(text):
    """出错的详细内容。写不进去也不把它打到屏幕上。"""
    folder = os.environ.get("TRIAL_STATE", "")
    if os.path.isdir(folder):
        files.write_private(os.path.join(folder, "last-error.txt"), text + "\n")


def run(ctx, stages):
    """逐步办理，报告做到哪一步。返回退出码。"""
    for index, (title, work) in enumerate(stages, 1):
        place, began = f"第 {index}/{len(stages)} 步 {title}", time.monotonic()
        try:
            work(ctx)
        except Pause:
            print(f"{place}：先停在这里，前面办好的都保留。再执行一次同一条命令接着办。", flush=True)
            return AGAIN
        except (Refused, Stopped) as failed:
            note("\n".join((place, str(failed), getattr(failed, "detail", ""), json.dumps(getattr(failed, "body", {}), ensure_ascii=False))))
            print(f"{place}：没有办成。{failed}", flush=True)
            return 1
        print(f"{place}：完成，用时 {time.monotonic() - began:.0f} 秒", flush=True)
    return 0


def main(mode):
    """没料到的错误也只报类别，详细内容进文件。"""
    os.umask(0o077)
    try:
        ctx = Context(site())
        ctx.listen()
        if ctx.state.get("finished"):
            print("这个站点的虚构资料已经放好，这次没有改动。", flush=True)
            return 0
        code = run(ctx, STAGES[mode])
        if mode == "seed" and code == 0:
            ctx.state["finished"] = True
            ctx.save()
        return code
    except Stopped as failed:
        note(f"{failed}\n{failed.detail}")
        print(f"没有开始：{failed}", flush=True)
    except Exception as failed:  # 最外层兜底，避免把内容带到屏幕上。
        note(traceback.format_exc())
        print(f"程序出错（{type(failed).__name__}），已停下。", flush=True)
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
