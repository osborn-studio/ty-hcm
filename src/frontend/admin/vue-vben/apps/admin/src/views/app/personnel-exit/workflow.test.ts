// 图46保存草稿与图47确认送审。
import { expect, it, vi } from 'vitest';

import { draftWorkflow } from './workflow';

// 请求号由公共方法注入，此处检查重试时的请求边界。
vi.mock('../personnel-entry/session', () => ({
  sendOnce: (write: (x: object) => unknown) => (x: object) =>
    write({ ...x, requestId: '同一次' }),
}));

// 只使用合成员工及回执。
const input = {
  employmentNo: '0002',
  expectedVersion: '23',
  objectId: '门店',
  lastDay: '2026-12-03',
  reason: 'OTHER',
  explanation: '合成说明',
  handovers: [],
};
const row = {
  caseId: '111',
  revisionNo: '2',
  revisionId: '222',
  version: '9007199254740993',
};
// 区分建稿、修订、预览和提交四个动作。
function calls() {
  return {
    issue: vi.fn().mockResolvedValue(row),
    save: vi.fn().mockResolvedValue({ ...row, version: '9007199254740994' }),
    preview: vi.fn().mockResolvedValue({ proof: '本次预览' }),
    submit: vi.fn().mockResolvedValue({ state: 'PENDING' }),
  };
}

// 要求每一次预览只携保存后的原定位。
const expectedPreview = {
  caseId: '111',
  revisionNo: '2',
  expectedVersion: row.version,
  action: 'SUBMIT',
};

// 手动保存后再送审，不再创建或修改相同草稿。
it('原稿不变时复用定位，按保存回执预览后送审', async () => {
  const api = calls();
  const flow = draftWorkflow(api);
  await flow.save(input);
  expect(api.submit).not.toHaveBeenCalled();
  await flow.save(input);
  await flow.submit();
  expect(api.issue).toHaveBeenCalledTimes(1);
  expect(api.save).not.toHaveBeenCalled();
  expect(api.preview).toHaveBeenCalledWith(expectedPreview);
  expect(api.submit).toHaveBeenCalledWith({
    ...api.preview.mock.calls[0]?.[0],
    proof: '本次预览',
    requestId: '同一次',
  });
});

// 修订号、工作和工作版本不可混用。
it('继续填写只提交原修订定位，内层带请求号', async () => {
  const api = calls();
  const flow = draftWorkflow(api, row);
  await flow.save(input);
  expect(api.save).toHaveBeenCalledWith({
    caseId: '111',
    revisionNo: '2',
    revisionId: '222',
    expectedVersion: row.version,
    exit: { ...input, requestId: '同一次' },
  });
  expect(api.issue).not.toHaveBeenCalled();
  await flow.submit();
  expect(api.preview.mock.calls[0]?.[0].expectedVersion).toBe(
    '9007199254740994',
  );
});

// 丢失预览凭据不能提交。
it('没有有效预览时不写入，保留已存稿', async () => {
  const api = calls();
  api.preview.mockResolvedValue({});
  const flow = draftWorkflow(api);
  await flow.save(input);
  await expect(flow.submit()).rejects.toMatchObject({ code: 409 });
  expect(api.submit).not.toHaveBeenCalled();
  expect(flow.current()).toMatchObject(row);
});

// 结果未知只查原命令，不再次预览。
it('提交超时重查原回执，已保存的内容不重办', async () => {
  const api = calls();
  api.submit.mockRejectedValueOnce({ code: 503 });
  const flow = draftWorkflow(api);
  await flow.save(input);
  await expect(flow.submit()).rejects.toMatchObject({ code: 503 });
  await flow.lookup();
  expect(api.preview).toHaveBeenCalledTimes(1);
  expect(api.issue).toHaveBeenCalledTimes(1);
  expect(api.submit.mock.calls[0]).toEqual(api.submit.mock.calls[1]);
});
