"""异动和离职：调薪、调店、离职各一张，都送到审批那一步，让审批人和接收店的店长有单可办。"""
import datetime

from client import request_key
from desk import act, desk
from people import position_code
from rules import GROUP, MAKER

# 生效日离开始那天几天。留得远一些，试用的人过几天再批也还没有过期。
AHEAD = {"pay": 14, "store": 21, "exit": 28}


def job(ctx, name):
    """这位员工当前的工作号和版本，从经办的员工详情里取。"""
    maker, query = ctx.login(MAKER), {"day": ctx.day(0), "page": 1, "size": 100}
    page = maker.post("enterprise-personnel-daily/list", query)
    key = next(row["key"] for row in page["items"] if row["fields"]["name"] == name)
    line = maker.post("enterprise-personnel-daily/detail", {**query, "snapshot": page["snapshot"], "key": key})["items"][0]
    return {"employmentNo": line["employmentNo"], "expectedVersion": line["employmentVersion"]}


def send(ctx, mark, name, path, body):
    """经办建单，再送审。两步分开记，请求号不变，断在中间再跑也不会多建一张。已经送审的不再送。"""
    case = ctx.once(f"draft-{mark}", lambda: ctx.login(MAKER).post(path, {"requestId": request_key(), **job(ctx, name), **body})["caseId"])

    def submit():
        """工作台里还是草稿才送。"""
        row = desk(ctx, MAKER, "mine", case)
        return act(ctx, MAKER, row, "SUBMIT")["state"] if row["state"] == "DRAFT" else row["state"]
    ctx.once(f"sent-{mark}", submit)


def moves(ctx):
    """员工一调薪，员工二从一店调去二店，员工八离职。三个人各有一张，互不影响。"""
    one, two = ctx.state["stores"][:2]
    first, here, there = datetime.date.fromisoformat(ctx.start_day("moves")), one["code"].lower(), two["code"].lower()
    day = {kind: (first + datetime.timedelta(days=ahead)).isoformat() for kind, ahead in AHEAD.items()}
    target = {"company": ctx.company, "objectId": there, "departmentId": str(two["id"]), "position": position_code("clerk", two["code"]),
              "relation": "FULL_TIME", "payGroup": GROUP, "occupy": True, "transferType": "INTERNAL"}
    create, leave = "enterprise-personnel/moves/create", "enterprise-personnel/exits/issue"
    send(ctx, "pay", "模拟员工一", create, {
        "objectId": here, "kind": "PAY", "effectiveOn": day["pay"], "amount": "5350.00", "reason": "虚构试用：调薪"})
    send(ctx, "store", "模拟员工二", create, {
        "objectId": here, "kind": "TRANSFER", "effectiveOn": day["store"], "target": target, "reason": "虚构试用：调去二店"})
    send(ctx, "exit", "模拟员工八", leave, {
        "objectId": there, "lastDay": day["exit"], "reason": "PERSONAL", "explanation": "虚构试用：个人原因离职"})
