// 复核关键回执及竞争路径，不依赖浏览器环境里的真实员工资料。
import { expect, it, vi } from 'vitest';

import { useOutcome } from '../outcome';
import { nameFields, oldFields } from '../reviews';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel')),
  personnelMessage: () => '核对失败',
}));
vi.mock('ant-design-vue', () => ({
  notification: { success: vi.fn(), error: vi.fn() },
}));

// 竞争失败回到最新内容，不显示成功。
it('409 通知抽屉移除意见并重读，不能进入结果未知状态', async () => {
  const emit = vi.fn();
  const outcome = useOutcome(emit);
  await outcome.run(async () => {
    throw Object.assign(new Error('核对失败'), { code: 409 });
  });
  expect(outcome.unknown.value).toBe(false);
  expect(emit).toHaveBeenCalledWith('conflict');
  expect(emit).not.toHaveBeenCalledWith('done');
});

// 保留原因输入，直到明确受理后才关闭。
it('已知失败在原弹窗中保留输入，未知结果只显示查询', async () => {
  const emit = vi.fn();
  const outcome = useOutcome(emit);
  await expect(
    outcome.run(async () => {
      throw Object.assign(new Error('核对失败'), { code: 400 });
    }, true),
  ).rejects.toMatchObject({ code: 400 });
  expect(outcome.unknown.value).toBe(false);
  await outcome.run(async () => {
    throw Object.assign(new Error('核对失败'), { code: 503 });
  });
  expect(outcome.unknown.value).toBe(true);
  expect(emit).not.toHaveBeenCalledWith('done');
});

// 姓名只用各方独立返回的值。缺失资料不回填另一方的姓名。
it('同名两侧仅列各自资料并清除无权字段', () => {
  const fields = nameFields({
    name: '合成甲',
    staffNo: '001',
    'identity.number': '000123',
    'bank.number': '禁用',
  });
  expect(fields).toEqual({
    employeeName: '合成甲',
    staffNo: '001',
    documentNo: '000123',
  });
  expect(nameFields(undefined)).toEqual({});
});

// 原号核对不回显公司和门店编码。
it('原号使用名称，保留前导零', () => {
  expect(
    oldFields({
      number: '0001',
      company: '01',
      store: '08',
      companyName: '合成公司',
      storeName: '合成店',
    }),
  ).toMatchObject({ staffNo: '0001', company: '合成公司', store: '合成店' });
  expect(oldFields({ company: '01', store: '08' }).company).toBeUndefined();
});
