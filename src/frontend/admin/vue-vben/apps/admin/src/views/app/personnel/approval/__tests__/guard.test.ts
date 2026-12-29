// 最新服务端授权和查询结果优先于列表快照，核对时不重复写入。
import { expect, it, vi } from 'vitest';

import { personnelCommand } from '../../../../../api/composables/personnel-command';
import { currentTicket, revisionKeys } from '../comparison';
import { deskPage, entryPhotos } from '../desk';
import { registration } from '../registry';
import { cardResult } from '../reviews';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 已回读新一代却没有动作时不得沿用旧审批权。
it('审批资格被撤销或任务换代时清空旧动作', () => {
  expect(
    currentTicket({ actions: ['APPROVE'] }, { generation: 7 }).actions,
  ).toEqual([]);
  expect(revisionKeys({ changedFields: ['exitReason'] })).toEqual([
    'exitReason',
  ]);
});

// 接收人不应看到原店信息及经办人列。
it('接收步骤不展示原门店、内容、发起人和工资', async () => {
  const reply = await deskPage().read(async () => ({
    total: '1',
    items: [
      {
        business: 'PER',
        requiredAction: '确认接收',
        employeeName: '合成甲',
        staffNo: '0002',
        positionName: '岗位',
        effectiveOn: '2027-01-01',
        content: '调薪',
        submitter: '合成乙',
        storeName: '甲店',
        opinion: '通过',
      },
    ],
  }));
  expect(reply.items[0]).toMatchObject({
    employeeName: '合成甲',
    staffNo: '0002',
    positionName: '岗位',
    effectiveOn: '2027-01-01',
  });
  expect(JSON.stringify(reply)).not.toMatch(/调薪|合成乙|甲店|通过/);
});

// 单侧证件不能当作双面或合照。
it('缺少国徽面时人像面回执不能独自通过', async () => {
  const photos = entryPhotos(
    [{ category: 'ID_FRONT', edition: '1', assetId: '03' }],
    vi.fn(),
  );
  await photos.files[0]?.shown('read');
  expect(photos.ready()).toBe(false);
});

// 后台核卡已办回执的状态是 PASSED，普通审批状态不能代替。
it('核卡回查要求本人同一申请和代次', () => {
  const target = { reviewId: '001', generation: 2 };
  expect(cardResult({ ...target, state: 'PASSED' }, target, 'CONFIRM')).toBe(
    true,
  );
  expect(cardResult({ ...target, state: 'APPROVED' }, target, 'CONFIRM')).toBe(
    false,
  );
  expect(
    cardResult(
      { ...target, state: 'PASSED', generation: 3 },
      target,
      'CONFIRM',
    ),
  ).toBe(false);
  expect(registration({ kind: 'CARD' })?.title).toBe('银行卡核对');
});

// 复用实际提交封装验证同一请求重试、结果未明和状态确认。
it('已知失败沿用请求号，超时后只查不写', async () => {
  const write = vi
    .fn()
    .mockRejectedValueOnce({ code: 429 })
    .mockRejectedValueOnce({ code: 503 });
  const read = vi
    .fn()
    .mockResolvedValueOnce({ done: false })
    .mockResolvedValueOnce({ done: true, value: true });
  const run = personnelCommand(write, read);
  const choice = { action: 'APPROVE' };
  await expect(run(choice)).rejects.toMatchObject({ code: 429 });
  await expect(run(choice)).rejects.toMatchObject({ code: 503 });
  await expect(run(choice)).rejects.toMatchObject({ code: 503 });
  expect(await run(choice)).toBe(true);
  expect(write).toHaveBeenCalledTimes(2);
  const id = write.mock.calls[0]?.[0].requestId;
  expect(write.mock.calls[1]?.[0].requestId).toBe(id);
  expect(read.mock.calls).toEqual([[id], [id]]);
});
