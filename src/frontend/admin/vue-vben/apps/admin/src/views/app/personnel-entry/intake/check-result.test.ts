// 检查结果要说清能导入几人、不能导入几人和原因，原来的操作一个不少。
import type { Preview } from './transfer';

import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import CheckResult from './check-result.vue';

vi.mock('@vben/locales', () => import('./__tests__/zh'));

// 虚构名单：两人可以导入，一人缺工资，一人要核实是不是新员工。
const result: Preview = {
  content: 'AA==',
  issues: [{ row: 4, column: 9, problem: '没填工资金额', fix: '补上工资金额' }],
  lines: [
    {
      key: 'a',
      row: 2,
      state: 'ELIGIBLE',
      name: '合成甲',
      start: '2027-01-05',
    },
    { key: 'b', row: 3, state: 'ELIGIBLE', name: '合成乙', shortage: true },
    { key: 'c', row: 4, state: 'INVALID', name: '合成丙' },
    { key: 'd', row: 5, state: 'VERIFY', registration: 'REG-0005' },
  ],
};

// 框架控件换成最简单的标签，确认气泡直接当按钮按。
function mount(value: Preview, listen: object = {}) {
  const host = document.createElement('div');
  const app = createApp(CheckResult, { result: value, ...listen });
  app.component('AButton', { template: '<button><slot/></button>' });
  app.component('APopconfirm', {
    emits: ['confirm'],
    props: ['title', 'okText'],
    template:
      '<div @click="$emit(\'confirm\')">{{title}}{{okText}}<slot/></div>',
  });
  app.mount(host);
  return { app, host };
}

// 三个数字之外，原因逐行写清是哪一行、哪一项、怎么改。
it('写清可以导入几人、不能导入几人和每一行的原因', () => {
  const { app, host } = mount(result);
  const text = host.textContent?.replaceAll(/\s+/g, '') ?? '';
  expect(text).toContain('文件里一共4人');
  expect(text).toContain('可以导入2人');
  expect(text).toContain('不能导入2人');
  const row = host.querySelector('tbody tr')?.textContent ?? '';
  for (const part of [
    '第 4 行',
    '合成丙',
    '工资金额',
    '没填工资金额',
    '补上工资金额',
  ])
    expect(row).toContain(part);
  expect(text).toContain('下载问题清单');
  app.unmount();
});

// 提醒用图形加文字，没有的内容写明，不留空格子。
it('编制不够用状态写出，没有的内容写没有记录', () => {
  const { app, host } = mount(result);
  const ready = [...host.querySelectorAll('table')].at(-1);
  expect(ready?.querySelector('.os-status')?.textContent).toContain('编制不够');
  expect(ready?.textContent).toContain('没有记录');
  expect(ready?.textContent).toContain('没有提醒');
  expect(host.innerHTML).not.toMatch(/text-(?:red|green)-|a-tag/);
  app.unmount();
});

// 逐人核实仍要再确认一次，交回的是这一行的登记号。
it('核实本人仍逐人确认，交回原登记号', () => {
  const verify = vi.fn();
  const { app, host } = mount(result, { onVerify: verify });
  const button = [...host.querySelectorAll('button')].find((item) =>
    item.textContent?.includes('核实本人'),
  );
  button?.click();
  expect(verify).toHaveBeenCalledWith('REG-0005');
  app.unmount();
});

// 读不出名单时没有人数可说，不显示三个 0。
it('读不出名单时不把人数写成 0', () => {
  const { app, host } = mount({ state: 'FAILED', content: 'AA==' });
  expect(host.textContent).not.toContain('0 人');
  expect(host.textContent).toContain('文件里有问题');
  expect(host.textContent).toContain('下载问题清单');
  app.unmount();
});
