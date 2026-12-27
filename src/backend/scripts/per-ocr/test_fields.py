"""仅在断网本机环境验证合成识别片段，不记录任何识别原文。"""
import unittest

from recognize import values


class Fields(unittest.TestCase):
    """核实单项提取规则，原图识别另用隔离进程验证。"""

    def test_document(self):
        """不从临时证件、说明或多个候选推断居民身份证。"""
        for title in ("中华人民共和国居民身份证", "居民身份证", "身份证"):
            self.assertEqual(values("T", [(0, 0, title)]), ["居民身份证"])
        for items in ([], [(0, 0, "临时身份证")], [(0, 0, "请携带身份证办理")],
                      [(0, 0, "身份证"), (1, 1, "居民身份证")]):
            self.assertFalse(values("T", items))


    def test_holder(self):
        """清晰无读数不等于未印姓名，和明确的卡面说明、姓名分别处理。"""
        self.assertEqual(values("H", [(0, 0, "本卡未印姓名")]), ["UNPRINTED"])
        self.assertEqual(values("H", [(0, 0, "持卡人：合成人")]), ["合成人"])
        for items in ([], [(0, 0, "虚构银行")], [(0, 0, "持卡人：？")],
                      [(0, 0, "本卡未印姓名"), (0, 1, "持卡人合成人")],
                      [(0, 0, "持卡人合成人"), (0, 1, "持卡人其他人")]):
            self.assertEqual(values("H", items), ["CHECK_PRINT"])


if __name__ == "__main__":
    unittest.main()
