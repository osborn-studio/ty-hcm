"""按企业、账套、组织和账号编号生成虚构版业务资料文件。编号变了就再跑一次，密钥文件只生成一次。"""
import base64
import json
import os
import secrets
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))

# 密钥用途。少一项，用到它的那类资料就存不进去。
KEY_ITEMS = ("TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING", "PROFILE", "OFFER",
             "EXEMPT_REASON", "SALARY", "DECISION_REASON", "REPORT", "NOTE", "FIELD_REASON", "PAY")

# 暂时用不到、但部署配置里登记了的文件。内容为空数组，表示没有资料，不会被当成文件丢失。
EMPTY_FILES = ("grant-basis.json", "role-templates.json", "book-approvals.json", "flow-sources.json", "access-cases.json")


def write_private(path, value):
    """先写同目录的临时文件再替换。权限 600，归目录的属主，服务不会读到写了一半的内容。文字原样写，其余按 JSON 写。"""
    folder = os.path.dirname(path)
    owner = os.stat(folder)
    handle, draft = tempfile.mkstemp(dir=folder)
    try:
        with os.fdopen(handle, "w", encoding="utf-8") as out:
            out.write(value if isinstance(value, str) else json.dumps(value, ensure_ascii=False, indent=1))
        os.chmod(draft, 0o600)
        os.chown(draft, owner.st_uid, owner.st_gid)
        os.replace(draft, path)
    except BaseException:
        os.unlink(draft)
        raise


def load_actions():
    """人事动作表：动作名、中文名和服务端要求的状态、流程、节点、字段。"""
    with open(os.path.join(HERE, "actions.json"), encoding="utf-8") as src:
        return json.load(src)


def scope_catalog(ids, labels):
    """权限目录。每个动作一项，对象是全部门店。没有门店时先给空目录。"""
    stores = [{"id": s["code"].lower(), "name": s["name"], "kind": "STORE", "key": str(s["id"]), "group": ""}
              for s in ids["stores"]]
    items = []
    for action, row in load_actions().items():
        profile = {key: row[key] for key in ("fields", "states", "flow", "node") if row.get(key)}
        items.append({"id": f"per.{action}", "name": row["name"], "resource": "personnel", "action": action,
                      "profile": profile, "objects": stores})
    return [{"tenantId": ids["tenant"], "bookId": str(ids["book"]), "version": ids["version"],
             "payGroups": labels["payGroups"], "worksites": labels["worksites"],
             "managers": ids["managers"], "items": items if stores else []}]


def verified_people(ids, people):
    """已核实人员。只列还没有员工档案、但要先开账号办事的人。"""
    return [{"tenantId": ids["tenant"], "bookId": str(ids["book"]), "personKey": key, "name": name,
             "evidenceRef": f"trial-proof-{key}"[:64]} for key, name in people]


def org_approvals(ids, plan):
    """组织资料核准。没有门店时给空数组，否则目录不让建组织。有了门店再交完整清册和一项核准变更。"""
    if not ids["stores"]:
        return []
    baseline = [{"id": ids["root"], "code": plan["rootCode"], "kind": "SINGLE"}]
    baseline += [{"id": s["id"], "code": s["code"], "kind": "STORE"} for s in ids["stores"]]
    change = {"approvalId": "trial-org-1", "action": "CREATE", "parentId": ids["root"], "kind": "DEPARTMENT",
              "name": plan["newName"], "code": plan["newCode"], "effectiveOn": plan["today"], "reason": "虚构试用：接入组织历史"}
    permit = {"applicant": plan["applicant"], "approver": plan["approver"], "evidence": "虚构组织核准单", "change": change}
    return [{"tenantId": ids["tenant"], "bookId": str(ids["book"]), "rootId": ids["root"], "baselineOn": plan["baselineOn"],
             "baseline": baseline, "reviewer": plan["approver"], "evidence": "虚构组织清册", "approvals": [permit],
             "factReaders": [], "facts": {}}]


def personnel_keys(tenant):
    """资料加密密钥。匹配密钥全企业一把，密封密钥每个用途一把。校验值留零，由 init-key 补。"""
    match, zero = base64.b64encode(secrets.token_bytes(32)).decode(), base64.b64encode(bytes(32)).decode()
    return [{"Item": item, "Tenant": tenant, "Version": 1, "SealKey": base64.b64encode(secrets.token_bytes(32)).decode(),
             "MatchKey": match, "SealCheck": zero, "MatchCheck": zero} for item in KEY_ITEMS]


def write_keys(path, tenant):
    """密钥文件已经有了就不动。换掉它，以前存的资料就再也打不开。"""
    if os.path.exists(path):
        return False
    write_private(path, personnel_keys(tenant))
    return True


def write_config(folder, ids, plan):
    """写全部业务资料文件。重复执行只按最新编号替换内容。"""
    rows = {"scope-catalog.json": scope_catalog(ids, plan["labels"]), "verified-people.json": verified_people(ids, plan["people"]),
            "org-approvals.json": org_approvals(ids, plan["org"]), **{name: [] for name in EMPTY_FILES}}
    for name, value in rows.items():
        write_private(os.path.join(folder, name), value)
