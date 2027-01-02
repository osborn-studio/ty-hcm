"""工作台上的共用两步：找到自己名下的单，先预览再办理。"""
from client import fresh_key

APPROVAL = "enterprise-personnel/approvals"


def desk(ctx, who, tab, case):
    """某人工作台某一栏里的这张单，没有就是空。"""
    rows = ctx.login(who).post(f"{APPROVAL}/desk", {"tab": tab})["items"]
    return next((row for row in rows if row["caseId"] == case), None)


def act(ctx, who, row, action):
    """先预览，再按预览给的依据办理。"""
    body = {"action": action, "caseId": row["caseId"], "revisionNo": str(row.get("revision") or row["revisionNo"]), "expectedVersion": row["version"]}
    if row.get("generation"):
        body["generation"] = row["generation"]
    if action == "DISPATCH":
        body["executionVersion"] = row["executionVersion"]
    proof = ctx.login(who).post(f"{APPROVAL}/preview", body)["proof"]
    return ctx.login(who).post(f"{APPROVAL}/change", {**body, "proof": proof, "requestId": fresh_key()})
