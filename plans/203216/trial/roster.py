"""在职名单：下载正式模板，填上虚构员工，经办提交，审批逐人核对。"""
import base64
import io
import zipfile
from xml.sax.saxutils import escape

from client import request_key
from people import EMPLOYEES, card, identity, phone, position_code
from context import Refused, Stopped
from rules import CHECKER, GROUP, MAKER

# 模板里唯一的工作表，和它的结尾标记。新行插在标记前面。
SHEET, END = "xl/worksheets/sheet1.xml", "</sheetData>"


def column(index):
    """第几列的字母，从一开始。名单只有二十列，用不到双字母。"""
    return chr(ord("A") + index - 1)


def fill(raw, rows):
    """在正式模板后面接上数据行。全部按文字写，前导零不会丢。其余部分原样保留。"""
    source, out = zipfile.ZipFile(io.BytesIO(raw)), io.BytesIO()
    lines = "".join(f'<row r="{line}">' + "".join(
        f'<c r="{column(index)}{line}" t="inlineStr"><is><t xml:space="preserve">{escape(value)}</t></is></c>'
        for index, value in enumerate(row, 1)) + "</row>" for line, row in enumerate(rows, 2))
    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as target:
        for name in source.namelist():
            body = source.read(name)
            if name == SHEET:
                body = body.decode().replace(END, lines + END).encode()
            # 时间写死，同一份内容每次打包都一样，重做时服务端才认得出是同一份。
            target.writestr(zipfile.ZipInfo(name, (2026, 1, 1, 0, 0, 0)), body, zipfile.ZIP_DEFLATED)
    return out.getvalue()


def line(ctx, store, index, person):
    """名单里的一行。都按全职、正式、占编制填。"""
    name, _, prefix, salary, hired, _ = person
    unit = str(store["id"])
    return [name, phone(index), "其他", identity(index), f"{index:04d}", ctx.company, unit, unit, position_code(prefix, store["code"]),
            "全职", GROUP, salary, "虚构银行", card(index), hired, "正式", "", "是", "是", ""]


def preview(ctx, store, index, person):
    """经办下载正式模板，填一个人，先预检。有问题就停下，不提交。"""
    maker, body = ctx.login(MAKER), {"objectId": store["code"].lower(), "templateKey": "template-opening", "requestId": request_key()}
    raw = base64.b64decode(maker.post("enterprise-personnel-opening/template", body)["content"])
    body["content"] = base64.b64encode(fill(raw, [line(ctx, store, index, person)])).decode()
    seen = maker.post("enterprise-personnel-opening/preview", body)
    if seen.get("invalid") or not seen["eligibleRows"]:
        raise Stopped("在职名单没有通过预检。", str(seen.get("issues")))
    return {**body, "snapshot": seen["snapshot"], "firstRow": seen["eligibleRows"][0]}


def submit(ctx, name, body):
    """按预检时的同一份内容提交。被拒绝就丢掉这次预检，下次重新预检。"""
    try:
        sent = ctx.login(MAKER).post("enterprise-personnel-opening/submit", body)
    except Refused:
        del ctx.state["done"][f"{name}-seen"]
        ctx.save()
        raise
    return {"groupId": sent["groupId"], "snapshot": sent["snapshot"]}


def enroll(ctx, store, index, person):
    """一个人三步：预检、提交、由审批人核对。每步单独记下，断在哪一步就从哪一步接着办。"""
    name = f"roster-{index}"
    if f"{name}-passed" in ctx.state["done"]:
        return
    body = ctx.once(f"{name}-seen", lambda: preview(ctx, store, index, person))
    sent = ctx.once(f"{name}-sent", lambda: submit(ctx, name, body))
    ctx.once(f"{name}-passed", lambda: bool(ctx.login(CHECKER).post("enterprise-personnel-opening/review", {
        "objectId": store["code"].lower(), "requestId": request_key(), "decision": "PASS", **sent})))
    # 预检内容里有证件号和卡号，办完就不再留。
    ctx.state["done"][f"{name}-seen"] = True
    ctx.save()


def employees(ctx):
    """十名在职员工，逐人办理。"""
    stores = {store["code"]: store for store in ctx.state["stores"]}
    for index, person in enumerate(EMPLOYEES, 1):
        enroll(ctx, stores[person[1]], index, person)
