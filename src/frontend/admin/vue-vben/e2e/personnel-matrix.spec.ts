// 图 42～44 审批与执行在不同浏览器会话，用实际日期核对工作变更。
import type { Change } from './personnel/moves';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';
import {
  approve,
  filterHandled,
  nextDay,
  pending,
} from './personnel/lifecycle';
import {
  actionOn,
  checkDetail,
  checkRelation,
  detail,
  draft,
  execute,
  returnRequest,
  stopChange,
  submitChange,
} from './personnel/moves';

desktop();
test.skip(process.env.PER_MOVE_MATRIX !== '1', '需要扩展异动样本');

// 一人一单避免在办记录改变其他类型的资格。
const rows: Change[] = [
  { kind: '转正', person: '转正', proof: '正式' },
  { kind: '晋升', person: '晋升', proof: '合成领班' },
  { kind: '调店或调岗', person: '调岗', proof: '合成领班' },
  { kind: '调店或调岗', person: '调店', proof: '接收岗位', receive: true },
  { kind: '变更用工类型', person: '用工', proof: '合成兼职组' },
  { kind: '临时支援', person: '支援', proof: '接收岗位', receive: true },
  { kind: '增加兼岗', person: '兼岗', proof: '合成领班' },
  { kind: '调店或调岗', person: '跨司', proof: '合成店员乙' },
  { kind: '调薪', person: '撤回', proof: '6300.00' },
  { kind: '调薪', person: '取消', proof: '6300.00' },
];
const endings: Change[] = [
  { kind: '支援提前结束', person: '支援', proof: '接收岗位' },
  { kind: '结束兼岗', person: '兼岗', proof: '合成领班' },
];

// 登记一类发起、接收、审批用例。
function register(row: Change) {
  const name = `合成${row.person}员`;
  const scenario = `${row.person}-${row.kind}`;
  test(`扩展送审-${scenario}`, async ({ page }) => {
    await draft(page, row);
    await submitChange(page, row);
  });
  if (row.person === '撤回') return;
  if (row.person === '转正') resubmit(row);
  if (row.receive) receive(name, scenario);
  test(`扩展终审-${scenario}`, async ({ page }) => {
    await pending(page, name);
    if (row.person === '转正')
      await expect(
        page.getByText('已核实试用期考评结果并与员工确认').first(),
      ).toBeVisible();
    await approve(page, name, `25-${scenario}`);
  });
}

// 必须先完成所有单据的首次提交与独立审批，再推进至次日。
function effect(row: Change) {
  const scenario = `${row.person}-${row.kind}`;
  test(`扩展执行-${scenario}`, async ({ page }) => {
    await nextDay();
    await execute(page, row);
  });
  test(`扩展回读-${scenario}`, async ({ page }) => {
    await checkDetail(page, row);
  });
}

// 退回后只核对修改同一稿，终审放在重送完成以后。
function resubmit(row: Change) {
  test('扩展退回转正', async ({ page }) => {
    await pending(page, '合成转正员');
    await returnRequest(page, '转正');
  });
  test('扩展重送转正', async ({ page }) => {
    await login(page);
    await openPage(page, 'personnel/move');
    await actionOn(page, row, '修改');
    const reason = page.locator('textarea:visible').last();
    await expect(reason).toHaveValue('经双方核实办理转正');
    await reason.fill('已核实试用期考评结果并与员工确认');
    await submitChange(page, row);
  });
}

// 先送审所有次日生效单，再由两人取消独立样本。
for (const row of rows) register(row);
for (const action of ['撤回', '提出取消', '确认取消']) {
  test(`扩展原单-${action}`, async ({ page }) => {
    const row = rows.find(
      (r) => r.person === (action === '撤回' ? '撤回' : '取消'),
    );
    if (!row) throw new Error('未选中本单');
    await stopChange(page, row, action);
  });
}

// 取消后失去执行入口，经办人另行核对原单的最终进度和员工待遇。
for (const [person, status] of [
  ['取消', '已取消'],
  ['撤回', '待提交'],
] as const) {
  test(`扩展检查-${person}`, async ({ page }) => {
    await login(page);
    await openPage(page, 'personnel/move');
    const source = page
      .locator('tr[rowid]')
      .filter({ hasText: `合成${person}员` })
      .first();
    await expect(source).toContainText(status);
    await shot(page, `41-检查${person}`);
    await detail(page, person);
    await expect(page.getByRole('dialog').last()).toContainText(
      '6,300.00 元/月',
    );
  });
}

// 支援和兼岗执行后才有可选择的结束记录。
for (const row of rows.filter((r) => !['取消', '撤回'].includes(r.person)))
  effect(row);
for (const row of endings) {
  register(row);
  effect(row);
}

// 接收店确认只处理本人待办，随后重新登录独立审批人。
function receive(name: string, scenario: string) {
  test(`扩展接收-${scenario}`, async ({ page }) => {
    await pending(page, name, 'reviewer_receiver');
    await button(page, '确认接收').click();
    const result = page.waitForResponse((r) =>
      r.url().endsWith('/approvals/change'),
    );
    await page.locator('.ant-popover:visible .ant-btn-primary').click();
    const receipt = await result;
    expect(receipt.status()).toBe(200);
    await expect(button(page, '确认接收')).toHaveCount(0);
  });
}

// 提前结束沿用异动工作流，筛选时只显示结束单。
test('已办事项筛选-支援提前结束', async ({ page }) => {
  await filterHandled(page, '支援提前结束', 'END_SUPPORT');
});

// 在新会话分别查变更生效日和前一日，避免命中上一页快照。
for (const previous of [false, true]) {
  test(`扩展用工按日核对-${previous ? '生效前' : '生效日'}`, async ({
    page,
  }) => {
    await checkRelation(page, previous);
  });
}
