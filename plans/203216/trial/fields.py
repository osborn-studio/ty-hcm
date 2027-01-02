"""资料权限：每家公司指定 HR 负责人，再由负责人保存谁能看、谁能改。没做这一步，名单里一个人也看不到。"""
from context import request_key
from people import OFFICE


def stewards(ctx):
    """系统管理员指定三位人事当负责人。管理员不能指定自己。已经指定过的不重办。"""
    admin, names = ctx.first(), {name for _, name, _ in OFFICE}
    now = admin.post("enterprise-personnel-fields/stewards/read", {"companyKey": ctx.company})
    if now["memberIds"]:
        return now["memberIds"]
    members = [row["memberId"] for row in now["candidates"] if row["name"] in names]
    body = {"companyKey": ctx.company, "memberIds": members, "updateMask": "memberIds", "reason": "虚构试用：指定 HR 负责人", "requestKey": request_key()}
    return admin.post("enterprise-personnel-fields/stewards/set", body)["memberIds"]


def matrix(ctx):
    """采用需求里的初始设置，不增不减。负责人先预览影响，再按同一份内容保存。已经保存过的不重办。"""
    steward = ctx.login(OFFICE[1][0], again=True)
    scope = {"companyKey": ctx.company}
    now = steward.post("enterprise-personnel-fields/read", scope)
    if now["companyVersion"]:
        return now["companyVersion"]
    body = {"scope": scope, "data": now["data"], "mode": "INDEPENDENT", "updateMask": "data,mode"}
    proof = steward.post("enterprise-personnel-fields/preview", body)["proof"]
    saved = steward.post("enterprise-personnel-fields/save", {**body, "proof": proof, "reason": "虚构试用：采用初始设置", "requestKey": request_key()})
    return saved["companyVersion"]


def visibility(ctx):
    """先指定负责人，再保存公司设置。门店默认沿用公司设置。"""
    ctx.once("stewards", lambda: stewards(ctx))
    ctx.once("matrix", lambda: matrix(ctx))
