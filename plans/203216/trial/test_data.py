"""造数脚本的单元测试。不连服务器，不需要数据库。"""
import contextlib
import io
import json
import os
import re
import stat
import sys
import tempfile
import time
import unittest
import unittest.mock
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.dont_write_bytecode = True

import client
import files
import moves
import people
import picture
import roster
import seed
from context import Context, Pause, Stopped

OPENING = {"customerKey": "trial-corp", "timeZone": "Asia/Shanghai", "username": "trial_admin", "adminName": "示例管理员",
           "personKey": "trial-admin", "from": "2026-12-01T00:00:00Z", "until": "2027-10-29T07:00:00Z"}
RECEIPT = {"tenantId": 1, "rootOrgId": 1, "initialBookId": 1, "adminUserId": 1, "state": "ACTIVE"}


class Case(unittest.TestCase):
    """每条测试各用一个临时目录，结束后删掉。"""

    def setUp(self):
        """放好开通申请和开通结果。"""
        keep = tempfile.TemporaryDirectory()
        self.addCleanup(keep.cleanup)
        self.top = keep.name
        for name in ("state", "config", "keys"):
            os.mkdir(os.path.join(self.top, name), 0o700)
        self.put("opening.json", OPENING)
        self.put("receipt.json", RECEIPT)

    def put(self, name, value):
        """放一份输入文件。"""
        with open(os.path.join(self.top, name), "w", encoding="utf-8") as out:
            json.dump(value, out)

    def context(self, limit=60):
        """一次造数的设置。"""
        ctx = Context({"stateDir": f"{self.top}/state", "openingFile": f"{self.top}/opening.json", "receiptFile": f"{self.top}/receipt.json",
                       "configDir": f"{self.top}/config", "adminPasswordFile": f"{self.top}/none", "limit": limit})
        self.addCleanup(ctx.alone.close)
        return ctx


class Resume(Case):
    """断了重跑。"""

    def test_once(self):
        """办过的不再办，换一个程序接着跑也一样。"""
        calls, ctx = [], self.context()
        self.assertEqual(ctx.once("one", lambda: calls.append(1) or 7), 7)
        ctx.alone.close()
        self.assertEqual(self.context().once("one", lambda: calls.append(1) or 8), 7)
        self.assertEqual(calls, [1])

    def test_same_number(self):
        """一件事断在半路，重做时请求号不变。别的事、里面的第二次各用各的号。"""
        ctx, seen = self.context(), []

        def broken():
            """取两个号以后断掉。"""
            seen.append([client.request_key(), client.request_key()])
            raise Stopped("断了")
        for _ in range(2):
            with self.assertRaises(Stopped):
                ctx.once("one", broken)
        other = ctx.once("two", client.request_key)
        self.assertEqual(seen[0], seen[1])
        self.assertEqual(len({*seen[0], other, client.request_key(), client.fresh_key()}), 5)

    def test_time_limit(self):
        """到时间就停在两件事之间，已经办过的照样取得到。"""
        ctx = self.context()
        ctx.once("one", lambda: 1)
        ctx.deadline = time.monotonic() - 1
        self.assertEqual(ctx.once("one", lambda: 2), 1)
        with self.assertRaises(Pause):
            ctx.once("two", lambda: 2)

    def test_one_at_a_time(self):
        """上一次还在跑时不再开一个。"""
        self.context()
        with self.assertRaisesRegex(Stopped, "还在跑"):
            self.context()

    def test_case_once(self):
        """单已经建好、也送过审，只是没来得及记下时，再跑不多建一张，也不再送审。"""
        ctx, sent = self.context(), []
        rows = [{"caseId": "19", "state": "DRAFT"}]

        def act(_ctx, _who, row, _action):
            """第一次送审办成以后断开。"""
            sent.append(row["caseId"])
            rows[0] = {"caseId": "19", "state": "PENDING"}
            raise Pause()
        ctx.state["done"]["draft-pay"] = "19"
        with unittest.mock.patch.object(moves, "desk", lambda *_: rows[0]), unittest.mock.patch.object(moves, "act", act):
            with self.assertRaises(Pause):
                moves.send(ctx, "pay", "模拟员工一", "path", {})
            moves.send(ctx, "pay", "模拟员工一", "path", {})
        self.assertEqual((sent, ctx.state["done"]["sent-pay"]), (["19"], "PENDING"))

    def test_other_company(self):
        """编号文件是另一家企业的，不能接着用。"""
        ctx = self.context()
        ctx.save()
        ctx.alone.close()
        self.put("receipt.json", {**RECEIPT, "tenantId": 2})
        with self.assertRaisesRegex(Stopped, "另一家企业"):
            self.context()


class Dates(Case):
    """日期和期限。"""

    def test_grant_end(self):
        """授权比首位管理员的期限早一天结束，截止时刻是中国时间零点。"""
        self.assertEqual(self.context().grant_end(), ("2027-10-28", "2027-10-28T16:00:00Z"))

    def test_midnight(self):
        """开始办的那天记下来就不再变。跨过零点再办，提交的内容仍和上次一样。"""
        ctx = self.context()
        ctx.today = lambda: seed.Context.today(ctx).replace(2027, 1, 31)
        first = ctx.start_day("rules"), ctx.next_month(), ctx.lock_time()
        ctx.today = lambda: seed.Context.today(ctx).replace(2027, 2, 1)
        self.assertEqual((ctx.start_day("rules"), ctx.next_month(), ctx.lock_time()), first)
        self.assertEqual(first, ("2027-01-31", "2027-02-01", "2027-02-05T00:00:00+08:00"))
        self.assertEqual(ctx.start_day("other"), "2027-02-01")

    def test_opened(self):
        """起点正好是今天零时可以，晚一秒就不行。"""
        ctx = self.context()
        ctx.today = lambda: seed.Context.today(ctx).replace(2027, 1, 2)
        for start, good in (("2027-01-01T16:00:00Z", True), ("2027-01-01T16:00:01Z", False)):
            ctx.opening["from"] = start
            self.assertEqual(ctx.opened(), good)


class Quiet(Case):
    """屏幕上不能有口令、编号和号码。"""

    def test_refused(self):
        """拒绝只带地址、状态码和原因代号。服务端的文字说明不上屏幕。"""
        text = str(client.Refused("hcm/accounts/1234?keyword=trial_new_a", 409, {"reason": "ROLE_CONFLICT", "message": "TEST00000101"}))
        self.assertEqual(text, "hcm/accounts/* 返回 409 ROLE_CONFLICT")
        self.assertIn("没有原因代号", str(client.Refused("login", 500, {"reason": "0000000000000101 出错"})))

    def test_surprise(self):
        """没料到的错误只报类别，详细内容进 600 的文件。"""
        env = {"TRIAL_STAGE": "trial", "TRIAL_URL": "http://127.0.0.1:9", "TRIAL_LOGIN_KEY": "k" * 16, "TRIAL_OPENING": f"{self.top}/opening.json",
               "TRIAL_RECEIPT": f"{self.top}/receipt.json", "TRIAL_ADMIN_PASSWORD": f"{self.top}/none", "TRIAL_STATE": f"{self.top}/state",
               "TRIAL_CONFIG": f"{self.top}/config", "TRIAL_KEYS": f"{self.top}/keys", "TRIAL_TOOL": "/none", "TRIAL_LIMIT": "60"}

        def boom(ctx):
            """抛出带号码的错误。"""
            self.addCleanup(ctx.alone.close)
            raise ValueError("TEST00000101")
        with unittest.mock.patch.dict(os.environ, env), unittest.mock.patch.dict(seed.STAGES, {"seed": (("试一步", boom),)}), \
                unittest.mock.patch.object(Context, "listen"), contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(seed.main("seed"), 1)
        self.assertNotIn("TEST0", out.getvalue())
        with open(f"{self.top}/state/last-error.txt", encoding="utf-8") as src:
            self.assertIn("TEST00000101", src.read())
        self.assertEqual(stat.S_IMODE(os.stat(f"{self.top}/state/last-error.txt").st_mode), 0o600)

    def test_production(self):
        """不是试用站就不动。"""
        with unittest.mock.patch.dict(os.environ, {"TRIAL_STAGE": "production", "TRIAL_STATE": ""}), contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(seed.main("seed"), 1)
        self.assertIn("不是试用站", out.getvalue())


class Files(Case):
    """生成的文件。"""

    def test_config(self):
        """还没有门店时，目录和组织核准都是空的。有了门店，每个动作都给出全部门店。文件权限都是 600。"""
        ids = {"tenant": 1, "book": 2, "root": 3, "version": "trial-1", "stores": [], "managers": []}
        plan = {"labels": {"payGroups": [], "worksites": []}, "people": [("k", "模拟甲")],
                "org": {"rootCode": "r", "newName": "n", "newCode": "c", "applicant": "a", "approver": "b", "today": "2027-01-02", "baselineOn": "2020-01-01"}}
        files.write_config(f"{self.top}/config", ids, plan)
        with open(f"{self.top}/config/org-approvals.json", encoding="utf-8") as src:
            self.assertEqual(json.load(src), [])
        self.assertEqual(files.scope_catalog(ids, plan["labels"])[0]["items"], [])
        ids["stores"] = [{"id": 5, "code": "S1", "name": "模拟一店"}]
        items = files.scope_catalog(ids, plan["labels"])[0]["items"]
        self.assertEqual(len(items), len(files.load_actions()))
        self.assertTrue(all(item["objects"] == [{"id": "s1", "name": "模拟一店", "kind": "STORE", "key": "5", "group": ""}] for item in items))
        self.assertEqual({stat.S_IMODE(os.stat(f"{self.top}/config/{name}").st_mode) for name in os.listdir(f"{self.top}/config")}, {0o600})

    def test_verify_terms(self):
        """经办核验时要看得到本单安排和工资，只能看不能改。到岗确认人和管理员用的动作里没有工资。"""
        actions = files.load_actions()
        for key in ("company", "store", "department", "position", "supervisor", "date", "relation", "salary", "payGroup", "balance"):
            self.assertEqual(actions["verify"]["fields"].get(key), ["read"], key)
        for name in ("arrivalView", "storeView"):
            self.assertNotIn("salary", actions[name]["fields"])

    def test_keys(self):
        """每个用途一把不同的密钥。文件已经有了就不换。"""
        path = f"{self.top}/keys/k.json"
        self.assertTrue(files.write_keys(path, 1))
        with open(path, encoding="utf-8") as src:
            rows = json.load(src)
        self.assertEqual(len({row["SealKey"] for row in rows}), len(files.KEY_ITEMS))
        self.assertEqual(len({row["MatchKey"] for row in rows}), 1)
        self.assertFalse(files.write_keys(path, 1))

    def test_roster(self):
        """同一份名单每次打包都一样，前导零不丢。"""
        raw = io.BytesIO()
        with zipfile.ZipFile(raw, "w") as book:
            book.writestr(roster.SHEET, "<sheetData></sheetData>")
        one, two = (roster.fill(raw.getvalue(), [["模拟<甲>", "0001"]]) for _ in range(2))
        self.assertEqual(one, two)
        self.assertIn("模拟&lt;甲&gt;</t>", zipfile.ZipFile(io.BytesIO(one)).read(roster.SHEET).decode())
        self.assertIn(">0001</t>", zipfile.ZipFile(io.BytesIO(one)).read(roster.SHEET).decode())

    def test_people(self):
        """姓名一看就是虚构的，号码都不是真的格式，账号不重复。"""
        names = [people.SECOND[1], *(row[1] for row in people.OFFICE), *(row[0] for row in people.EMPLOYEES + people.NEWCOMERS)]
        self.assertTrue(all(name.startswith("模拟") for name in names))
        self.assertEqual(len(names), len(set(names)))
        self.assertIsNone(re.fullmatch(r"\d{17}[\dXx]", people.identity(1)))
        self.assertTrue(people.card(1).startswith("0000") and people.phone(1).startswith("1000000"))
        self.assertTrue(picture.picture(1).startswith(b"\x89PNG") and picture.picture(1) != picture.picture(2))


if __name__ == "__main__":
    unittest.main()
