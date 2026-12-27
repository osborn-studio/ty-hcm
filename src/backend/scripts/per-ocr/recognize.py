"""PP-OCRv5 mobile 的本机推理和单项提取，不接收员工填写值。"""
import math
import re

import cv2
import numpy as np
import onnxruntime as ort
import yaml

from model_files import verified


def model(part):
    """原生库限定 CPU 执行，不探测云端引擎。"""
    options = ort.SessionOptions()
    options.intra_op_num_threads = 2
    options.inter_op_num_threads = 1
    options.log_severity_level = 4
    return ort.InferenceSession(verified(part + ".onnx"), sess_options=options,
                                providers=["CPUExecutionProvider"])


def infer(session, pixels):
    """两种模型均按批、通道、行、列顺序输入。"""
    key = session.get_inputs()[0].name
    batch = pixels.transpose(2, 0, 1)[None].astype(np.float32)
    return session.run(None, {key: batch})[0][0]


def decode(reader, letters, crop):
    """按官方字典合并连续字符并跳过 CTC 空白。"""
    h, w = crop.shape[:2]
    width = min(3200, math.ceil(48 * w / h))
    pad = np.zeros((48, max(320, width), 3), np.float32)
    pad[:, :width] = cv2.resize(crop, (width, 48)).astype(np.float32) / 127.5 - 1
    scores = infer(reader, pad)
    ids = scores.argmax(1)
    keep = (ids != 0) & (ids != np.r_[-1, ids[:-1]])
    return "".join(letters[i] for i in ids[keep]).strip()


def upright(image, points):
    """将检测框按阅读方向旋正，过小的块不猜值。"""
    order = points[points[:, 0].argsort()]
    tl, bl = sorted(order[:2], key=lambda p: p[1])
    tr, br = sorted(order[2:], key=lambda p: p[1])
    w, h = round(np.linalg.norm(tr - tl)), round(np.linalg.norm(bl - tl))
    if min(w, h) < 3 or w * h > 12000000:
        return None
    matrix = cv2.getPerspectiveTransform(np.float32([tl, tr, br, bl]),
                                         np.float32([[0, 0], [w-1, 0], [w-1, h-1], [0, h-1]]))
    return cv2.warpPerspective(image, matrix, (w, h), flags=cv2.INTER_CUBIC,
                               borderMode=cv2.BORDER_REPLICATE)


def region(scores, contour, cfg):
    """按检测配置过滤背景并适当扩大文字框。"""
    if cv2.contourArea(contour) < 10:
        return None
    mask = np.zeros(scores.shape, np.uint8)
    cv2.fillPoly(mask, [contour], 1)
    if cv2.mean(scores, mask)[0] < cfg["box_thresh"]:
        return None
    center, (a, b), angle = cv2.minAreaRect(contour)
    if min(a, b) < 3:
        return None
    padding = cfg["unclip_ratio"] * a * b / (a + b)
    return cv2.boxPoints((center, (a + padding, b + padding), angle))


def boxes(image):
    """保持宽高比，限制检测图像和候选数，过多候选时整件人工核对。"""
    h, w = image.shape[:2]
    dw, dh = [max(32, 32 * round(n * 30 / max(w, h))) for n in (w, h)]
    cfg = yaml.safe_load(verified("det.yml"))["PostProcess"]
    resized = cv2.resize(image, (dw, dh)).astype(np.float32) / 255
    scores = infer(model("det"), (resized - [.485, .456, .406]) / [.229, .224, .225])[0]
    mask = (scores > cfg["thresh"]).astype(np.uint8)
    contours, _ = cv2.findContours(mask, cv2.RETR_LIST, cv2.CHAIN_APPROX_SIMPLE)
    if len(contours) > min(cfg["max_candidates"], 96):
        return
    for contour in contours:
        points = region(scores, contour, cfg)
        if points is not None:
            x, y = points.mean(axis=0)
            yield x / dw, y / dh, upright(image, points * np.float32([w/dw, h/dh]))


def lines(image):
    """只给本次匹配保留识别片段，不落盘或打印。"""
    reader = model("rec")
    letters = [""] + yaml.safe_load(verified("rec.yml"))["PostProcess"]["character_dict"] + [" "]
    if len(letters) != reader.get_outputs()[0].shape[-1]:
        raise ValueError
    return [(x, y, decode(reader, letters, crop).replace(" ", ""))
            for x, y, crop in boxes(image) if crop is not None]


def obscured(image):
    """独立检查分辨率、模糊、饱和高光和角部遮挡，宁可交人工也不补猜。"""
    h, w = image.shape[:2]
    if min(h, w) < 280:
        return True
    gray = cv2.cvtColor(image, cv2.COLOR_BGR2GRAY)
    if cv2.Laplacian(gray, cv2.CV_32F).var() < 12 or np.mean(gray >= 252) > 0.03:
        return True
    # 四角背景明显不连续时，局部仍读得出也不能认为原图齐全。
    corners = [np.median(a) for a in (gray[:24, :24], gray[:24, -24:],
                                       gray[-24:, :24], gray[-24:, -24:])]
    return max(corners) - min(corners) > 65


def names(items, label):
    """只认明确标注后同一行的人名，不用填写姓名做提示词。"""
    for x, y, text in items:
        if not text.startswith(label):
            continue
        rest = text.removeprefix(label).lstrip(":：")
        if rest:
            yield rest
            continue
        candidates = [(a, s) for a, b, s in items if a > x and abs(y - b) < 0.085]
        if candidates:
            yield min(candidates)[1]


def holder(items):
    """图像质量合格仍可能漏读。只有明确的卡面声明且无冲突时才提示未印名。"""
    notices = [s for _, _, s in items if s in ("本卡未印姓名", "本卡未印持卡人姓名")]
    labels = [s for _, _, s in items if s.startswith("持卡人")]
    if len(notices) == 1 and not labels:
        return "UNPRINTED"
    if notices or len(labels) != 1:
        return "CHECK_PRINT"
    name = next(names(items, "持卡人"), "")
    if name in ("未印姓名", "姓名", "未印", "无姓名") or not re.fullmatch(r"[一-鿿·]{2,40}", name):
        return "CHECK_PRINT"
    return name


def values(field, items):
    """按受控字段取单项。日期范围取截止日，卡号另由 Go 端核校验位。"""
    if field == "H":
        return [holder(items)]
    if field == "N":
        return [s for s in names(items, "姓名") if re.fullmatch(r"[一-鿿·]{2,40}", s)]
    words = [s for _, _, s in items]
    if field == "D":
        return [re.sub(r"[./]", "-", m.group()) for s in words
                if (m := re.search(r"(?:长期|[0-9]{4}[./-][0-9]{2}[./-][0-9]{2})$", s))]
    if field == "T":
        # 只认完整证名或明确标注的人像面，不能从其他证件的说明文字中截取类型。
        titles = [s for s in words if "身份证" in s]
        if len(titles) != 1 or "临时" in titles[0]:
            return []
        title = titles[0]
        if title in ("中华人民共和国居民身份证", "居民身份证", "身份证") or re.search(r"身份证\W?人像面$", title):
            return ["居民身份证"]
        return []
    pattern = {"I": r"[0-9]{17}[0-9Xx]", "C": r"[0-9]{12,19}", "B": r"[一-鿿]{2,30}银行"}
    return [s for s in words if re.fullmatch(pattern[field], s)]


def read(field, raw):
    """仅处理 PNG 或 JPEG。不能唯一确定的内容提示看不清。"""
    cv2.setNumThreads(1)
    if not raw.startswith((b"\x89PNG\r\n\x1a\n", b"\xff\xd8\xff")):
        raise ValueError
    image = cv2.imdecode(np.frombuffer(raw, np.uint8), cv2.IMREAD_COLOR)
    if image is None:
        raise ValueError
    try:
        if obscured(image):
            return ""
        choices = values(field, lines(image))
        return choices[0] if len(choices) == 1 else ""
    finally:
        image.fill(0)
