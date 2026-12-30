// 图 17 只提交本次获权输入，原件必须确实查看再登记。
import { expect, it, vi } from 'vitest';

import {
  materialSources,
  proxyChange,
  proxyDirty,
  uploadRequest,
  witnessRequest,
} from './proxy';

const target = {
  caseId: '0002',
  revisionId: '8888888888888888888',
  version: '5',
  fillEpoch: '2',
};
const original = {
  category: 'ID_BOTH',
  sequence: 1,
  edition: '90071992547409999',
  assetId: '0007',
};

// 只读确认与本人填写内容独立提交，不将卡号等串到说明或回执。
it('代录保存只发送改过且可改的值，提交时附已确认依据', () => {
  const detail = {
    target,
    values: { name: '小乔', phone: '0001' },
    checked: { arrangement: '007' },
  };
  const data = {
    allowed: ['name', 'phone'],
    values: { name: '小乔', phone: '0002', 'bank.number': '0003' },
  };
  expect(proxyChange(detail, data, false)).toEqual({
    target,
    submit: false,
    updateMask: ['phone'],
    values: { phone: '0002' },
  });
  expect(proxyChange(detail, data, true, '现场核对')).toEqual({
    target,
    submit: true,
    updateMask: ['phone'],
    values: { phone: '0002' },
    checked: detail.checked,
    correctionReason: '现场核对',
  });
});

// 跨越安全整数上限的材料版本也不得舍入。
it('重传绑定原槽位，分块不重置请求号和照片版本', () => {
  const part = {
    ordinal: 2,
    requestId: crypto.randomUUID(),
    phase: 'PART' as const,
    size: '18',
    extension: 'jpg',
    content: 'AA==',
    digest: '摘要',
  };
  expect(
    uploadRequest({ target, originals: [original] }, 'ID_BOTH', part),
  ).toEqual({
    ...part,
    target,
    category: 'ID_BOTH',
    sequence: 1,
    edition: '90071992547410000',
  });
});

// 下载后尚未展示不能产生核对凭据。
it('只把完整展示并成功回执的材料计入核对', async () => {
  const read = vi.fn().mockResolvedValue({ readKey: '查看' });
  const shown = vi
    .fn()
    .mockRejectedValueOnce(new Error('失败'))
    .mockResolvedValueOnce({});
  const keys = {};
  const source = materialSources(
    { target, originals: [original] },
    { read, shown },
    keys,
  ).ID_BOTH;
  if (!source) throw new Error('缺少展示入口');
  await source.read();
  expect(keys).toEqual({});
  await expect(source.shown('查看')).rejects.toThrow();
  expect(keys).toEqual({});
  await source.shown('查看');
  expect(keys).toEqual({ ID_BOTH: '查看' });
  expect(shown).toHaveBeenCalledWith({
    caseId: target.caseId,
    assetId: '0007',
    edition: original.edition,
    readKey: '查看',
  });
});

// 本人认可过的异议必须逐项签送，电话不能附照片凭据。
it('当面核对要求登录原因、逐项确认、正确代次和不同证件的展示凭据', () => {
  const items = ['phone', 'identity.number', 'bank.number'].map((item) => ({
    item,
    generation: 2,
  }));
  const detail = { target, items, dispute: 'ACCEPT', disputed: ['phone'] };
  const keys = { ID_BOTH: '证件', BANK_CARD: '卡' };
  const fields = items.map((item) => item.item);
  expect(() => witnessRequest(detail, keys, fields, ' ')).toThrow();
  expect(() =>
    witnessRequest(detail, keys, ['phone'], '现场无法登录'),
  ).toThrow();
  expect(() => witnessRequest(detail, {}, fields, '现场无法登录')).toThrow();
  expect(() =>
    witnessRequest(
      { ...detail, dispute: 'CHECK' },
      keys,
      fields,
      '现场无法登录',
    ),
  ).toThrow();
  expect(witnessRequest(detail, keys, fields, '现场无法登录')).toEqual({
    target,
    loginReason: '现场无法登录',
    acknowledged: { phone: 2 },
    items: {
      phone: { generation: 2 },
      'identity.number': { generation: 2, readKey: '证件' },
      'bank.number': { generation: 2, readKey: '卡' },
    },
  });
});

// 补交、照片回读和并发变更均只保留本次仍开放的填写。
it('最新返回已收回银行卡权限时丢弃旧卡号，保留本次修改的姓名和新电话', async () => {
  const { mergeProxy } = await import('./proxy');
  const originalValues = { name: '小乔', phone: '0001', 'bank.number': '0003' };
  const mine = { ...originalValues, name: '小桥', 'bank.number': '0004' };
  const latest = { name: '小荞', phone: '0002' };
  expect(mergeProxy(originalValues, mine, latest, ['name', 'phone'])).toEqual({
    name: '小桥',
    phone: '0002',
  });
});

// 原件按类别明确区分，持卡人与证件有效期不能复用证件正面的回执。
it('身份证分两张时有效期使用国徽面，照片不齐不允许登记见证', () => {
  const items = ['identity.photo', 'identity.expiry', 'bank.holder'].map(
    (item) => ({ item, generation: 1 }),
  );
  const detail = { target, items };
  const fields = items.map((item) => item.item);
  const missing = { ID_FRONT: '人像面', BANK_CARD: '银行卡' };
  expect(() => witnessRequest(detail, missing, fields, '无法登录')).toThrow();
  const result = witnessRequest(
    detail,
    { ...missing, ID_BACK: '国徽面' },
    fields,
    '无法登录',
  );
  expect(result.items['identity.expiry']?.readKey).toBe('国徽面');
  expect(result.items['identity.photo']?.readKey).toBe('人像面');
  expect(result.items['bank.holder']?.readKey).toBe('银行卡');
});

// 无权或未展示的文件不能被用来证明已当面核查。
it('本轮原件不包含的历史展示凭据不能继续使用', () => {
  const items = [{ item: 'identity.number', generation: 2 }];
  const detail = {
    target,
    items,
    originals: [
      { ...original, category: 'ID_FRONT' },
      { ...original, category: 'ID_BACK' },
    ],
  };
  const old = { ID_BOTH: '其他轮次' };
  expect(() =>
    witnessRequest(detail, old, ['identity.number'], '无法登录'),
  ).toThrow();
});

// 去改工资、改回本人和关闭前都按本次可改内容判断。
it('仅有未保存的可写资料时提醒先保存，清空值也是修改', () => {
  const data = { allowed: ['phone'], values: { name: '小乔', phone: '0001' } };
  expect(proxyDirty({ values: { phone: '0001' } }, data)).toBe(false);
  data.values.phone = '';
  expect(proxyDirty({ values: { phone: '0001' } }, data)).toBe(true);
  expect(proxyDirty({ values: { phone: '' } }, data)).toBe(false);
});

// 服务端区分原件和表单键，登记表与其他材料另有上传类别。
it('未填可写项照常显示，附件必须同时获准上传相应类别', async () => {
  const { proxyAllowed, materialCategory, materialSlot } = await import(
    './permissions'
  );
  const editable = [
    'phone',
    'registration',
    'identity.photo',
    'materials',
    'bank.photo',
  ];
  const categories = [
    'ID_FRONT',
    'ID_BACK',
    'ID_BOTH',
    'ID_INFO',
    'ENTRY_FORM',
    'BANK_CARD',
  ];
  expect(proxyAllowed({ editable, categories })).toEqual([
    'phone',
    'registration',
    'identity.photo',
    'bank.photo',
  ]);
  expect(proxyAllowed({ editable })).toEqual(['phone']);
  expect(proxyAllowed({})).toEqual([]);
  expect(materialCategory('REGISTRATION', categories)).toBe('ENTRY_FORM');
  expect(materialSlot('OTHER')).toBe('MATERIALS');
  expect(() => materialCategory('MATERIALS', categories)).toThrow();
});

// 机器结论仅展示获准的四个结果，不传原始识别文字。
it('代录比对逐项翻译，未识别的内部提示不显示', async () => {
  const { proxyHints } = await import('./permissions');
  const hints = {
    name: '一致',
    'identity.expiry': '不一致',
    'bank.holder': '看不清',
    'bank.name': '不可用',
    phone: '其他',
  };
  expect(proxyHints(hints)).toEqual({
    name: 'SAME',
    'identity.expiry': 'DIFFERENCE',
    'bank.holder': 'BLURRED',
    'bank.name': 'MANUAL',
  });
});

// 原件类别归到共用材料的展示栏，不改变实际取件依据。
it('登记表在共用登记表栏显示，按原件定位加载', () => {
  const read = vi.fn();
  const shown = vi.fn();
  const slots = materialSources(
    { target, originals: [{ ...original, category: 'ENTRY_FORM' }] },
    { read, shown },
    {},
  );
  expect(slots.REGISTRATION).toBeDefined();
  expect(slots.ENTRY_FORM).toBeUndefined();
});

// 代录与本人共用未印名结论。
it('代录保留未印姓名的持卡人结论', async () => {
  const { proxyHints } = await import('./permissions');
  expect(proxyHints({ 'bank.holder': '卡上没有姓名' })).toEqual({
    'bank.holder': 'UNNAMED',
  });
});
