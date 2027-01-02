// 清单每一格写什么：合并后的列、现在等谁、代录确认和没有内容时的说法。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import EntryFilters from './entry-filters.vue';
import {
  blockedText,
  columns,
  filler,
  situationText,
  waitingText,
} from './presentation';

const port = vi.hoisted(() => ({ locale: 'zh-CN' })); // 当前界面语言
vi.mock('@vben/preferences', () => ({
  preferences: {
    app: {
      get locale() {
        return port.locale;
      },
    },
  },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, params?: { n?: number }) => `${key}${params?.n ?? ''}`,
}));

// 合并只影响排版，标题和是否出现仍看各自的权限。
it('相近的两项放在一格，只看得见第二项时用它的标题', () => {
  const row = { progress: '待核验', waiting: '经办 HR', situation: '核验资料' };
  const all = columns([
    { ...row, employeeName: '甲', relationName: '全职', owner: '乙' },
  ]);
  expect(all.map((item) => item.field)).toEqual([
    'employeeName',
    'progress',
    'situation',
    'owner',
  ]);
  expect(all.at(-1)).toMatchObject({
    slots: { default: 'filledBy' },
    title: 'personnelEntry.owner',
  });
  const [first] = columns([{ ...row, relationName: '全职' }]);
  expect(first).toMatchObject({
    slots: { default: 'employeeName' },
    title: 'personnelEntry.relationName',
  });
  expect(columns([])).toEqual([]);
});

// 常见电脑屏幕的内容区放得下全部列。
it('全部列加起来不超过 1024 屏幕的内容宽度', () => {
  const widths = columns([
    {
      actions: ['VIEW'],
      effectiveOn: '2027-01-02',
      employeeName: '甲',
      filledBy: '本人',
      positionName: '店员',
      progress: '待核验',
      situation: '核验资料',
    },
  ]).map((item) => item.minWidth);
  expect(widths).toHaveLength(7);
  expect(widths.reduce((sum, width) => sum + width, 0)).toBeLessThan(960);
});

// 英文列名比中文长，列要宽一些，单词才不会断开。
it('英文界面的列宽放大四分之一', () => {
  const rows = [{ effectiveOn: '2027-01-02' }];
  const [chinese] = columns(rows);
  port.locale = 'en-US';
  const [english] = columns(rows);
  port.locale = 'zh-CN';
  expect(english?.minWidth).toBe(Math.round((chinese?.minWidth ?? 0) * 1.25));
});

// 不用一条横线代替说明。
it('办完的单子不写等谁，写没有要办的', () => {
  expect(waitingText('没有')).toBe('');
  expect(waitingText()).toBe('');
  expect(waitingText('经办 HR')).toBe('personnelEntry.waitHr');
  expect(waitingText('另一位 HR')).toBe('osEntry.list.waitOther');
  expect(waitingText('新角色')).toBe('新角色');
  expect(situationText('查看')).toBe('osEntry.list.nothing');
  expect(situationText('')).toBe('osEntry.list.none');
  expect(situationText('核验资料')).toBe('核验资料');
});

// 两种日期受阻都按问题显示，其余进度交给公共状态。
it('改期受阻和实际日期受阻都单独标成问题', () => {
  expect(blockedText('改期受阻')).toBe('personnelEntry.dateFailed');
  expect(blockedText('已报到，实际日期受阻')).not.toBe('');
  expect(blockedText('待到岗')).toBe('');
  expect(blockedText()).toBe('');
});

// 只有本人说有误是问题，没确认只是说明。
it('代录分清谁填的和本人确认到哪一步', () => {
  expect(filler()).toEqual({});
  expect(filler('本人')).toEqual({ name: 'osEntry.list.selfFilled' });
  expect(filler('HR 代录，本人说有误').status?.kind).toBe('bad');
  expect(filler('HR 代录，本人未确认').status?.kind).toBe('note');
  expect(filler('HR 代录，已当面核对').status?.kind).toBe('good');
  expect(filler('HR 代录').status).toBeUndefined();
});

// 收起的条件也要看得出用了几项，重置后按空条件重新查。
it('查询条件提交副本，收起后标出已用项数，重置后清空', async () => {
  const host = document.createElement('div');
  const search = vi.fn();
  const app = createApp(EntryFilters, {
    companies: [{ label: '甲公司', value: '甲' }],
    onSearch: search,
    stores: [],
  });
  app.component('AInput', {
    props: ['value'],
    template:
      '<input :value="value" @input="$emit(`update:value`, $event.target.value)" />',
  });
  app.component('ASelect', {
    props: ['options', 'value'],
    template:
      '<i class="pick" @click="$emit(`update:value`, options[0].value)" />',
  });
  app.component('ARangePicker', { template: '<i />' });
  app.component('AButton', { template: '<button><slot/></button>' });
  app.mount(host);
  const input = host.querySelector('input') as HTMLInputElement;
  input.value = '合成员工';
  input.dispatchEvent(new Event('input'));
  host.querySelector<HTMLElement>('.pick')?.click();
  await nextTick();
  expect(host.textContent).toContain('personnel.filtersUsed1');
  host.querySelector('form')?.dispatchEvent(new Event('submit'));
  const first = search.mock.calls[0]?.[0];
  expect(first).toMatchObject({ companyKey: '甲', keyword: '合成员工' });
  // 最后一个按钮是重置，已经提交过的条件不跟着变。
  [...host.querySelectorAll('button')].at(-1)?.click();
  expect(first.keyword).toBe('合成员工');
  expect(search.mock.calls[1]?.[0]).toMatchObject({ keyword: '' });
  expect(search.mock.calls[1]?.[0].companyKey).toBeUndefined();
  app.unmount();
});
