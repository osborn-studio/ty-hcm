// 本人只读、保存、确认、冲突与查证使用虚构单据。
import { ref } from 'vue';

import { expect, it, vi } from 'vitest';

import { useMyEntry } from '../workflow';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
const self = vi.hoisted(() => ({
  ListMyEntries: vi.fn(),
  ReadMyEntryStatus: vi.fn(),
  ReadMyEntry: vi.fn(),
  SaveMyEntry: vi.fn(),
  DeclareMyEntry: vi.fn(),
  AnswerMyEntry: vi.fn(),
  UploadMyEntryPhoto: vi.fn(),
}));
// 保留公共幂等、掩码和失权清场实现。
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  ...(await import('../../../../stores/personnel')),
  usePersonnel: () => ({ self }),
  personnelPaging: () => ({ page: 1, pageSize: 20 }),
}));

const current = {
  caseId: '9007199254740997',
  revision: '03',
  version: '0002',
  epoch: '08',
  mode: 'SELF',
  stage: 'FILL',
  actions: ['SAVE', 'SUBMIT'],
  allowed: ['name'],
  values: { name: '合成人员', phone: '000' },
};

// 按本人列表回读，不通过路由直接打开输入的单号。
async function open(view: object = current) {
  vi.clearAllMocks();
  self.ListMyEntries.mockResolvedValue({
    items: [{ caseId: current.caseId }],
    total: '1',
  });
  self.ReadMyEntryStatus.mockResolvedValue({
    caseId: current.caseId,
    accessState: 'ACTIVE',
  });
  self.ReadMyEntry.mockResolvedValue(view);
  const page = useMyEntry();
  await page.load();
  return page;
}

it('不在本人列表的地址和服务端拒绝统一清空，不泄露存在与否', async () => {
  const page = await open();
  await page.load('12345');
  expect(self.ReadMyEntry).toHaveBeenCalledTimes(1);
  expect(page.view.value).toBeUndefined();
  const message = page.failure.value;
  self.ReadMyEntry.mockRejectedValueOnce({ code: 404 });
  await page.load(current.caseId);
  expect(page.failure.value).toBe(message);
  expect(message).toBeTruthy();
});

// 保存过的内容以再次打开的响应为准。
it('未保存离开先提示，保存只送开放字段，切代录只读，切回后能续填', async () => {
  const page = await open();
  page.change('name', '新姓名');
  page.change('phone', '999');
  expect(page.dirty.value).toBe(true);
  self.SaveMyEntry.mockResolvedValue({ version: '03' });
  const saved = {
    ...current,
    version: '03',
    values: { name: '新姓名', phone: '000' },
  };
  self.ReadMyEntry.mockResolvedValue({
    ...saved,
    mode: 'PROXY',
    actions: [],
    allowed: [],
  });
  await page.save();
  expect(self.SaveMyEntry).toHaveBeenCalledWith(
    expect.objectContaining({
      mask: ['name'],
      values: { name: '新姓名' },
      version: '0002',
    }),
  );
  expect(page.dirty.value).toBe(false);
  page.change('name', '不能写入');
  expect(page.data.value.values.name).toBe('新姓名');
  self.ReadMyEntry.mockResolvedValue(saved);
  await page.load();
  expect(page.data.value.values.name).toBe('新姓名');
});

it('声明及逐项确认缺一不可，按文本原样提交版本', async () => {
  const confirm = { 'bank.number': '9007199254740995', arrangement: '001' };
  const page = await open({
    ...current,
    confirm,
    actions: ['SUPPLEMENT'],
    allowed: [],
    stage: 'SUPPLEMENT',
  });
  await page.declare();
  expect(self.DeclareMyEntry).not.toHaveBeenCalled();
  page.truth.value = true;
  page.checked.value = ['bank.number'];
  await page.declare();
  expect(self.DeclareMyEntry).not.toHaveBeenCalled();
  page.checked.value.push('arrangement');
  self.DeclareMyEntry.mockResolvedValue({ version: '03' });
  await page.declare();
  expect(self.DeclareMyEntry).toHaveBeenCalledWith(
    expect.objectContaining({ truth: true, confirm, epoch: '08' }),
  );
});

// 查证前禁止转为提交动作或重复保存。
it('保存中断保留草稿，只回查原单，版本冲突先看最新内容', async () => {
  const page = await open();
  page.change('name', '待核实');
  self.SaveMyEntry.mockRejectedValueOnce(new Error('网络中断'));
  await page.save();
  expect(page.dirty.value).toBe(true);
  expect(page.pending.value).toBe(true);
  await page.save();
  expect(self.SaveMyEntry).toHaveBeenCalledTimes(1);
  self.ReadMyEntry.mockResolvedValue({
    ...current,
    version: '04',
    values: { name: '另一个值' },
  });
  await page.lookup();
  expect(page.conflict.value).toEqual([
    { key: 'name', before: '另一个值', after: '待核实' },
  ]);
  expect(page.data.value.values.name).toBe('待核实');
});

it('已知失败原号重试，409 不能直接重办', async () => {
  const page = await open();
  page.change('name', '合成乙');
  self.SaveMyEntry.mockRejectedValueOnce({ code: 429 }).mockRejectedValueOnce({
    code: 409,
  });
  self.ReadMyEntry.mockResolvedValue({
    ...current,
    version: '04',
    values: { name: '新值' },
  });
  await page.save();
  await page.save();
  const calls = self.SaveMyEntry.mock.calls;
  expect(calls[0]?.[0].requestId).toBe(calls[1]?.[0].requestId);
  expect(page.conflict.value[0]?.before).toBe('新值');
  await page.save();
  expect(calls).toHaveLength(2);
});

it('代录有误须写明项目和原因，确认无误不传异议内容', async () => {
  const page = await open({
    ...current,
    actions: ['CONFIRM', 'DISPUTE'],
    allowed: [],
    mode: 'PROXY',
  });
  self.AnswerMyEntry.mockResolvedValue({ version: '03' });
  await page.answer(['phone'], ' ');
  expect(self.AnswerMyEntry).not.toHaveBeenCalled();
  await page.answer(['phone'], '手机号不对');
  expect(self.AnswerMyEntry).toHaveBeenCalledWith(
    expect.objectContaining({
      action: 'DISPUTE',
      fields: ['phone'],
      reason: '手机号不对',
    }),
  );
  await page.answer();
  expect(self.AnswerMyEntry.mock.lastCall?.[0]).not.toHaveProperty('reason');
  expect(self.AnswerMyEntry.mock.lastCall?.[0].action).toBe('CONFIRM');
});

// 归单后回读下一份材料使用的单据版本，未保存文字保留。
it('两面依次上传，回读版本后继续使用相同字段草稿', async () => {
  const form = {
    ...current,
    values: { name: '测试甲', 'identity.kind': 'CN_ID' },
    allowed: ['name', 'identity.photo'],
  };
  const page = await open(form);
  page.change('name', '未存内容');
  self.UploadMyEntryPhoto.mockResolvedValue({
    assetId: '01',
    assetEdition: '02',
  });
  self.ReadMyEntry.mockResolvedValue({ ...form, version: '03' });
  const part = {
    phase: 'ATTACH' as const,
    requestId: crypto.randomUUID(),
    size: '2',
    extension: 'jpg',
    digest: '合成摘要',
  };
  await page.upload('ID_FRONT', part);
  expect(page.data.value.uploaded).toContain('ID_FRONT');
  await page.upload('ID_BACK', { ...part, requestId: crypto.randomUUID() });
  expect(self.UploadMyEntryPhoto.mock.lastCall?.[0]).toMatchObject({
    category: 'ID_BACK',
    version: '03',
    sequence: 1,
  });
  expect(page.data.value.values.name).toBe('未存内容');
});

it('清场后已打开的草稿内容和声明一并撤下', async () => {
  const page = await open();
  page.change('name', '未存内容');
  page.truth.value = true;
  page.clear();
  expect(page.view.value).toBeUndefined();
  expect(page.data.value.values).toEqual({});
  expect(page.truth.value).toBe(false);
});

// 只读查询识别到原操作已经落库后，下一次新操作应能独立办理。
it('回查确认原草稿已保存后才允许下一次更改', async () => {
  const page = await open();
  page.change('name', '第一份');
  self.SaveMyEntry.mockRejectedValueOnce(new Error('无回执'));
  await page.save();
  self.ReadMyEntry.mockResolvedValue({
    ...current,
    version: '03',
    values: { name: '第一份' },
  });
  await page.lookup();
  expect(page.dirty.value).toBe(false);
  page.change('name', '第二份');
  self.SaveMyEntry.mockResolvedValue({ version: '04' });
  await page.save();
  expect(self.SaveMyEntry).toHaveBeenCalledTimes(2);
});

// 切换页面或清场后，即使原读取随后成功也不可重新挂载旧单据。
it('清场后丢弃迟到的原单和草稿', async () => {
  const page = await open();
  let resolve: (row: object) => void = () => {};
  self.ReadMyEntry.mockImplementationOnce(
    () =>
      new Promise((done) => {
        resolve = done;
      }),
  );
  const reading = page.load();
  await vi.waitFor(() => expect(self.ReadMyEntry).toHaveBeenCalledTimes(2));
  page.clear();
  resolve(current);
  await reading;
  expect(page.view.value).toBeUndefined();
  expect(page.data.value.values).toEqual({});
});

// 换新版本后旧传输不能混用新目标。
it('分块期间原单被更新，旧分块不能带着新版本继续传', async () => {
  const form = { ...current, allowed: ['bank.photo'] };
  const page = await open(form);
  const part = {
    requestId: crypto.randomUUID(),
    size: '2',
    extension: 'png',
    digest: '虚构摘要',
  };
  self.UploadMyEntryPhoto.mockResolvedValue({ uploadId: '1' });
  await page.upload('BANK_CARD', { ...part, phase: 'BEGIN' });
  self.ReadMyEntry.mockResolvedValue({ ...form, version: '04' });
  await page.load();
  await expect(
    page.upload('BANK_CARD', { ...part, phase: 'PART' }),
  ).rejects.toBeDefined();
  expect(self.UploadMyEntryPhoto).toHaveBeenCalledTimes(1);
});

// 真实传输会先广播清场，再抛出当前请求的拒绝原因。
it('服务端拒绝并同步清场时，提示仍与非本人单据一致', async () => {
  const page = await open();
  await page.load('其他单据');
  const denied = page.failure.value;
  self.ReadMyEntry.mockImplementationOnce(async () => {
    page.clear();
    throw Object.assign(new Error('拒绝'), { code: 403 });
  });
  await page.load();
  expect(page.failure.value).toBe(denied);
});

// 代录切换会撤销原字段的修改权，不能再沿用发生冲突的输入。
it('409回读已经转为代录时，撤下原输入和冲突选择', async () => {
  const page = await open();
  page.change('name', '待提交');
  self.SaveMyEntry.mockRejectedValueOnce({ code: 409 });
  self.ReadMyEntry.mockResolvedValue({
    ...current,
    mode: 'PROXY',
    actions: [],
    allowed: [],
    version: '99',
  });
  await page.save();
  expect(page.data.value.values.name).toBe(current.values.name);
  expect(page.conflict.value).toEqual([]);
  expect(page.dirty.value).toBe(false);
});
// 本人接口只允许看已归单且仍可取的原件。
it('回读本人合件、登记表和识别提示，只在展示后按原版本回执', async () => {
  const file = {
    category: 'ID_BOTH',
    sequence: 1,
    edition: '008',
    status: 'SUBMITTED',
    assetId: '9007199254740999',
  };
  const page = await open({
    ...current,
    materials: [file, { ...file, category: 'ENTRY_FORM', assetId: '90' }],
    hints: { name: '不一致', 'identity.expiry': '不可用' },
    values: { name: '虚构', 'identity.kind': 'CN_ID' },
  });
  expect(page.both.value).toBe(true);
  expect(page.data.value.uploaded).toEqual(['ID_BOTH', 'REGISTRATION']);
  expect(page.data.value.hints?.name).toBe('myEntry.differs');
  expect(page.data.value.hints?.['identity.expiry']).toBeUndefined();
  expect(page.data.value.recognized).toBeUndefined();
  expect(page.ready.value).toBe(false);
  page.truth.value = true;
  expect(page.ready.value).toBe(true);
  const source = page.sources.value?.ID_BOTH;
  if (!source) throw new Error('未提供本人原件');
  self.UploadMyEntryPhoto.mockResolvedValueOnce({
    content: 'AQID',
    readKey: '虚构查看',
  });
  await source.read();
  const target = {
    caseId: current.caseId,
    revision: '03',
    version: '0002',
    epoch: '08',
    assetId: file.assetId,
    edition: '008',
  };
  expect(self.UploadMyEntryPhoto).toHaveBeenCalledWith({
    ...target,
    phase: 'VIEW',
  });
  await source.shown('虚构查看');
  expect(self.UploadMyEntryPhoto).toHaveBeenCalledWith({
    ...target,
    phase: 'SHOWN',
    readKey: '虚构查看',
  });
  page.clear();
  expect(page.sources.value).toBeUndefined();
  await expect(source.read()).rejects.toBeDefined();
  expect(self.UploadMyEntryPhoto).toHaveBeenCalledTimes(2);
});

it('无在用原件不提供查看，识别全不可用不留标题', async () => {
  const page = await open({
    ...current,
    hints: { name: '不可用' },
    materials: [{ category: 'ID_BACK', status: 'SUBMITTED' }],
  });
  expect(page.sources.value).toBeUndefined();
  expect(page.data.value.hints).toBeUndefined();
});

it.each([
  ['REGISTRATION', 'ENTRY_FORM'],
  ['MATERIALS', 'OTHER'],
])('选交 %s 按真实材料类别归单', async (category, code) => {
  const page = await open({
    ...current,
    allowed: ['registration', 'materials'],
  });
  self.UploadMyEntryPhoto.mockResolvedValue({ uploadId: '1' });
  await page.upload(category, {
    requestId: crypto.randomUUID(),
    size: '2',
    extension: 'pdf',
    phase: 'BEGIN',
    digest: '虚构摘要',
  });
  expect(self.UploadMyEntryPhoto.mock.lastCall?.[0]).toMatchObject({
    category: code,
    sequence: 1,
  });
});

it('只显示代录时间和异议处理结果，不显示经办原因', async () => {
  const page = await open({
    ...current,
    mode: 'PROXY',
    proxyAt: '2026-12-27T08:30:00+08:00',
    answerState: 'CORRECTED',
    proxyReason: '非本人可见',
  });
  expect(page.answerInfo.value).toEqual({
    time: '2026-12-27 08:30',
    status: 'myEntry.answerCORRECTED',
  });
});

// 拒绝单份材料与拒绝本人访问原单是不同结果。
const rejectedPart = {
  phase: 'BEGIN' as const,
  requestId: crypto.randomUUID(),
  size: '2',
  extension: 'png',
  digest: '合成摘要',
};
it.each([403, 404])(
  '本人上传返回 %i 后回读仍获权的原单，保留已填文字',
  async (code) => {
    const page = await open({ ...current, allowed: ['name', 'bank.photo'] });
    page.change('name', '尚未保存');
    self.UploadMyEntryPhoto.mockRejectedValueOnce({ code });
    await expect(page.upload('BANK_CARD', rejectedPart)).rejects.toMatchObject({
      code,
    });
    expect(self.ReadMyEntry).toHaveBeenCalledTimes(2);
    expect(page.values.value.name).toBe('尚未保存');
    expect(page.failure.value).toBe('myEntry.uploadDenied');
  },
);
it('上传拒绝后回读证实失权才清空', async () => {
  const page = await open({ ...current, allowed: ['name', 'bank.photo'] });
  page.change('name', '尚未保存');
  self.UploadMyEntryPhoto.mockRejectedValueOnce({ code: 403 });
  self.ReadMyEntry.mockRejectedValueOnce({ code: 404 });
  await expect(page.upload('BANK_CARD', rejectedPart)).rejects.toBeDefined();
  expect(page.view.value).toBeUndefined();
  expect(page.values.value).toEqual({});
  expect(page.failure.value).toBe('myEntry.denied');
});

it('上传拒绝后回读发现本单取消，不能保留原草稿', async () => {
  const form = { ...current, allowed: ['name', 'bank.photo'] };
  const page = await open(form);
  page.change('name', '尚未保存');
  self.UploadMyEntryPhoto.mockRejectedValueOnce({ code: 403 });
  self.ReadMyEntry.mockResolvedValueOnce({
    ...form,
    stage: 'CANCELLED',
    actions: [],
  });
  await expect(page.upload('BANK_CARD', rejectedPart)).rejects.toBeDefined();
  expect(page.values.value).toEqual({});
  expect(page.view.value).toBeUndefined();
});

// 显示“重新拍”立即允许继续交下一份，回读完成前不能提前切换行。
it('材料归单后先回读新版本，再显示已上传供本人继续操作', async () => {
  const form = { ...current, allowed: ['bank.photo'] };
  const page = await open(form);
  self.UploadMyEntryPhoto.mockResolvedValueOnce({ assetId: '01' });
  let premature = false;
  self.ReadMyEntry.mockImplementationOnce(async () => {
    premature = Boolean(page.data.value.uploaded?.includes('BANK_CARD'));
    return { ...form, version: '03' };
  });
  await page.upload('BANK_CARD', { ...rejectedPart, phase: 'ATTACH' });
  expect(premature).toBe(false);
  expect(page.view.value?.version).toBe('03');
  expect(page.data.value.uploaded).toContain('BANK_CARD');
  expect(page.blocked.value).toBe(false);
});

// 模拟上传完成而后台尚未写回提示的时间窗。
const waiting = {
  ...current,
  materials: [
    {
      category: 'ID_BACK',
      sequence: 1,
      edition: '1',
      assetId: '1',
      status: 'SUBMITTED',
    },
  ],
  hints: { 'identity.expiry': '不可用' },
};

// 只用本人投影，不能把过期提示误写为原值不一致。
it('本人有效期不一致时提醒核对入职日是否过期', async () => {
  const page = await open({
    ...waiting,
    hints: { 'identity.expiry': '不一致' },
  });
  expect(page.data.value.hints?.ID_BACK).toContain('myEntry.checkExpiry');
});

// 仅在当前页模拟一次后台回写，结束即取消定时器。
async function reading(update: object) {
  const page = await open(waiting);
  page.change('name', '本人新录入');
  page.truth.value = true;
  self.ReadMyEntry.mockResolvedValueOnce(update);
  vi.useFakeTimers();
  const stop = page.followHints(ref(true));
  try {
    await vi.advanceTimersByTimeAsync(5000);
    return page;
  } finally {
    stop();
    vi.useRealTimers();
  }
}

it('识别完成不用刷新页面，不覆盖本人输入和已勾选声明', async () => {
  const page = await reading({
    ...waiting,
    hints: { 'identity.expiry': '一致' },
  });
  expect(page.data.value.hints?.ID_BACK).toContain('myEntry.matches');
  expect(page.values.value.name).toBe('本人新录入');
  expect(page.truth.value).toBe(true);
  expect(self.SaveMyEntry).not.toHaveBeenCalled();
});

it('新版本读数不拼入旧材料', async () => {
  const page = await reading({
    ...waiting,
    version: '0003',
    hints: { 'identity.expiry': '一致' },
  });
  expect(self.ReadMyEntry).toHaveBeenCalledTimes(2);
  expect(page.data.value.hints).toBeUndefined();
});

// 页面退出后不再访问员工材料。反复不可用也不能无限查询或禁用操作。
it('识别不可用时限次查询，离开表单立即停止', async () => {
  const page = await open(waiting);
  const active = ref(true);
  vi.useFakeTimers();
  const stop = page.followHints(active);
  try {
    active.value = false;
    await vi.advanceTimersByTimeAsync(5000);
    expect(self.ReadMyEntry).toHaveBeenCalledTimes(1);
    active.value = true;
    await vi.advanceTimersByTimeAsync(130_000);
    expect(page.blocked.value).toBe(false);
    expect(self.ReadMyEntry).toHaveBeenCalledTimes(25);
  } finally {
    stop();
    vi.useRealTimers();
  }
});

// 本人持有两张单，重试要重新检查原选择仍获权，不能默认退到第一张。
it('返聘单读取失败后只重试所选单，撤权后不读取其他单', async () => {
  const page = await open();
  const next = { ...current, caseId: '00002' };
  self.ListMyEntries.mockResolvedValue({ items: [current, next] });
  self.ReadMyEntryStatus.mockResolvedValue({
    caseId: next.caseId,
    accessState: 'ACTIVE',
  });
  self.ReadMyEntry.mockRejectedValueOnce({ code: 503 }).mockResolvedValue(next);
  await page.load(next.caseId);
  expect(page.view.value).toBeUndefined();
  await page.retry();
  expect(page.view.value?.caseId).toBe(next.caseId);
  self.ListMyEntries.mockResolvedValue({ items: [current] });
  await page.retry();
  expect(page.view.value).toBeUndefined();
  expect(self.ReadMyEntry).toHaveBeenCalledTimes(3);
});
