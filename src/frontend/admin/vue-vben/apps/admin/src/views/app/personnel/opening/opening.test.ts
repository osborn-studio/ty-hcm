// 图35启用名单按人办理，不在页面另判资料权限或推断同一人。
import type { Person } from './opening';

import { computed } from 'vue';

import { expect, it, vi } from 'vitest';

import { openingBatch, returnedQuery, returnedRows } from './opening';

const scope = { objectId: '001', templateKey: '已核模板' };
const content = '合成工作簿';
const checked = {
  state: 'ELIGIBLE',
  snapshot: '原快照',
  total: 2,
  eligible: 1,
  invalid: 1,
  eligibleRows: [4],
};

// 同一人两家公司信息冲突，只有第三行以外的另一人可提交。
it('多公司共同资料不一致，整个人都不能送核，其余人按首行各提交一次', async () => {
  const api = endpoint({
    ...checked,
    issues: [
      { row: 2, problem: '共用资料不一致' },
      { row: 3, problem: '共用资料不一致' },
    ],
  });
  const group = openingBatch(api, scope, content);
  await group.preview();
  await Promise.all([group.submit(), group.submit()]);
  expect(api.SubmitOpening).toHaveBeenCalledTimes(1);
  expect(api.SubmitOpening).toHaveBeenCalledWith({
    ...api.PreviewOpening.mock.calls[0]?.[0],
    snapshot: '原快照',
    firstRow: 4,
  });
  expect(group.state.sent).toBe(1);
});

// 后端禁止提交人和本人核对，前端不拼接名单、不发核对指令。
it('本人不能经办的整组预检不通过，自己提交的名单只读退回原因，不提供核对动作', async () => {
  const api = endpoint({
    state: 'INVALID',
    total: 1,
    invalid: 1,
    issues: [{ row: 2, problem: '换另一位经办人' }],
  });
  const group = openingBatch(api, scope, content);
  await group.preview();
  await group.submit();
  expect(api.SubmitOpening).not.toHaveBeenCalled();
  expect(api.ReviewOpening).not.toHaveBeenCalled();
  expect(returnedQuery('001', { page: 1, size: 20 })).toEqual({
    objectId: '001',
    returned: true,
    page: 1,
    size: 20,
  });
});

// 补缺项只能用原表和后端预检，不允许携带填写值、覆盖选项或资料修改指令。
it('已有工资和卡号不可覆盖，补缺只原样回传预检正文、版本和合格首行', async () => {
  const api = endpoint({
    ...checked,
    issues: [{ row: 3, problem: '已有资料不能覆盖' }],
  });
  const batch = openingBatch(api, scope, content);
  await batch.preview();
  await batch.submit();
  expect(api.SubmitOpening.mock.calls[0]?.[0]).toEqual({
    ...scope,
    content,
    requestId: expect.any(String),
    snapshot: '原快照',
    firstRow: 4,
  });
  expect(api.ReviewOpening).not.toHaveBeenCalled();
});

// 预检不接受无快照、重复行、矛盾人数。
it('快照或人组首行不全时不提交', async () => {
  for (const reply of [
    { ...checked, snapshot: '' },
    { ...checked, eligibleRows: [4, 4] },
    { ...checked, eligibleRows: [1] },
  ]) {
    const api = endpoint(reply);
    const batch = openingBatch(api, scope, content);
    await expect(batch.preview()).rejects.toMatchObject({ code: 409 });
    expect(api.SubmitOpening).not.toHaveBeenCalled();
  }
});

// 名单整本发送，网络太慢时服务端会断开。工作簿留在页面上，不用重新选。
it('网络太慢没传完时留着工作簿，用原号原内容再检查一次', async () => {
  const api = endpoint(checked);
  api.PreviewOpening.mockRejectedValueOnce({ code: 408 });
  const batch = openingBatch(api, scope, content);
  await expect(batch.preview()).rejects.toMatchObject({ code: 408 });
  expect(batch.state).toMatchObject({ conflict: false, unknown: false });
  await batch.preview();
  const [first, second] = api.PreviewOpening.mock.calls;
  expect(second).toEqual(first);
  expect(second?.[0]).toMatchObject({ content });
  expect(batch.state.count).toBe(1);
});

// 固定的合成回执。
const receipt = {
  state: 'PENDING',
  groupId: '9007199254740993',
  snapshot: '整组版本',
};

// 已入队人员不得重复提交。未知回执只能用原请求号、原行查证。
const threePeople = {
  ...checked,
  total: 3,
  invalid: 0,
  eligible: 3,
  eligibleRows: [2, 4, 6],
};
it('第二个人超时，保留第一人进度，原样回查成功后才可继续', async () => {
  const api = endpoint(threePeople);
  const batch = openingBatch(api, scope, content);
  api.SubmitOpening.mockResolvedValueOnce(receipt).mockRejectedValueOnce({
    code: 503,
  });
  await batch.preview();
  await expect(batch.submit()).rejects.toMatchObject({ code: 503 });
  expect(batch.state.sent).toBe(1);
  expect(batch.state.unknown).toBe(true);
  await batch.submit();
  expect(api.SubmitOpening.mock.calls[2]).toEqual(
    api.SubmitOpening.mock.calls[1],
  );
  expect(batch.state.sent).toBe(2);
  await batch.submit();
  expect(api.SubmitOpening.mock.calls.map(([q]) => q.firstRow)).toEqual([
    2, 4, 4, 6,
  ]);
});

// 退回不能重看已终止用途的卡证。
it('经办退回页独立翻页版本，跨公司工号前零不丢，重交换请求号', async () => {
  expect(returnedQuery('001', { page: 2, size: 20 }, '0002', '批次')).toEqual({
    objectId: '001',
    returned: true,
    page: 2,
    size: 20,
    version: '0002',
    batchKey: '批次',
  });
  checkReturned();
  const api = endpoint(checked);
  await openingBatch(api, scope, content).preview();
  await openingBatch(api, scope, content).preview();
  expect(api.PreviewOpening).toHaveBeenCalledTimes(2);
  expect(api.PreviewOpening.mock.calls[0]?.[0].requestId).not.toBe(
    api.PreviewOpening.mock.calls[1]?.[0].requestId,
  );
});
// 验证两家公司整组退回时的信息边界。
function checkReturned() {
  const person: Person = {
    returnReason: '补正',
    rows: [
      { fields: { companyName: '甲', staffNo: '001', 'bank.number': '00001' } },
      { fields: { companyName: '乙', staffNo: '005' } },
    ],
  };
  expect(returnedRows(person)).toEqual([
    { companyName: '甲', staffNo: '001' },
    { companyName: '乙', staffNo: '005' },
  ]);
}

// 模拟受理和预检回包。
function endpoint(reply: object) {
  return {
    PreviewOpening: vi.fn().mockResolvedValue(reply),
    SubmitOpening: vi.fn().mockResolvedValue(receipt),
    ReviewOpening: vi.fn(),
  };
}

// 模板在预检返回之前已渲染，人数变化必须使按钮立即出现。
it('异步预检后可送人数更新，409 必须重新展示版本后才可继续', async () => {
  const api = endpoint(checked);
  const batch = openingBatch(api, scope, content);
  const available = computed(() => batch.remaining);
  expect(available.value).toBe(0);
  await batch.preview();
  expect(available.value).toBe(1);
  api.SubmitOpening.mockRejectedValueOnce({ code: 409 });
  await expect(batch.submit()).rejects.toMatchObject({ code: 409 });
  await batch.submit();
  expect(api.SubmitOpening).toHaveBeenCalledTimes(1);
  api.PreviewOpening.mockResolvedValue({ ...checked, snapshot: '重读版' });
  await batch.preview();
  await batch.submit();
  expect(api.SubmitOpening.mock.calls[1]?.[0].snapshot).toBe('重读版');
  expect(available.value).toBe(0);
});
