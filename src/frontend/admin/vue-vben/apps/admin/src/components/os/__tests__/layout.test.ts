// 各页共用的版面组件。验标题层级、读屏名称和没有值时的写法。
import { nextTick } from 'vue';

import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import { dayText } from '../day';
import OsCard from '../os-card.vue';
import OsFacts from '../os-facts.vue';
import OsNotice from '../os-notice.vue';
import OsPage from '../os-page.vue';
import OsSegment from '../os-segment.vue';
import OsSlab from '../os-slab.vue';
import OsTimeline from '../os-timeline.vue';

// 语言可切换，词条键原样返回。
const lang = vi.hoisted(() => ({ value: 'zh-CN' }));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
  i18n: { global: { locale: lang } },
}));

it('页头只有一个一级标题，返回链接写去哪里', () => {
  const view = mount(OsPage, {
    props: { title: '员工', description: '共 6 人', back: '花名册' },
    slots: { default: '<p>内容</p>', actions: '<button>发起入职</button>' },
  });
  expect(view.findAll('h1').map((h) => h.text())).toEqual(['员工']);
  expect(view.get('.os-page-back').text()).toBe('花名册');
  expect(view.find('aside').exists()).toBe(false);
});

it('点返回时通知页面，由页面决定怎么回去', async () => {
  const view = mount(OsPage, { props: { title: '员工', back: '花名册' } });
  await view.get('.os-page-back').trigger('click');
  expect(view.emitted('back')).toHaveLength(1);
});

it('卡片用二级标题命名自己的区域', () => {
  const view = mount(OsCard, { props: { title: '入职资料', count: '4/6' } });
  const title = view.get('h2');
  expect(title.text()).toBe('入职资料');
  expect(view.get('section').attributes('aria-labelledby')).toBe(
    title.attributes('id'),
  );
  expect(view.text()).toContain('4/6');
});

it('资料栏分清没有记录和没有权限', () => {
  const view = mount(OsFacts, {
    props: {
      rows: [
        { key: 'store', label: '门店', value: '一店' },
        { key: 'boss', label: '上级' },
        { key: 'bank', label: '银行卡', denied: true, value: '泄露' },
      ],
    },
  });
  expect(view.findAll('dt').map((dt) => dt.text())).toEqual([
    '门店',
    '上级',
    '银行卡',
  ]);
  // 没权限时即使传了值也不写出来。
  expect(view.findAll('dd').map((dd) => dd.text())).toEqual([
    '一店',
    'os.none',
    'os.state.denied',
  ]);
});

it('数字 0 是有效值，不当成没有记录', () => {
  const view = mount(OsFacts, {
    props: { rows: [{ key: 'n', label: '待办', value: 0 }] },
  });
  expect(view.get('dd').text()).toBe('0');
});

it('分段按钮标出当前项，点了才换', async () => {
  const view = mount(OsSegment, {
    props: {
      label: '员工状态',
      modelValue: 'all',
      options: [
        { label: '全部', value: 'all' },
        { label: '在职', value: 'active', count: 8 },
      ],
    },
  });
  expect(view.get('[role=group]').attributes('aria-label')).toBe('员工状态');
  const [all, active] = view.findAll('button');
  expect(all?.attributes('aria-pressed')).toBe('true');
  expect(active?.text()).toBe('在职 8');
  await active?.trigger('click');
  expect(view.emitted('update:modelValue')).toEqual([['active']]);
});

it('提醒条图形加文字，出错时立即播报', () => {
  const bad = mount(OsNotice, {
    props: { kind: 'bad' },
    slots: { default: '没有保存成功' },
  });
  expect(bad.attributes('role')).toBe('alert');
  expect(mount(OsNotice).attributes('role')).toBeUndefined();
});

it('时间线按给定顺序列出', () => {
  const view = mount(OsTimeline, {
    props: {
      label: '变动记录',
      rows: [
        { key: 1, time: '2025-01-21', text: '入职' },
        { key: 2, time: '2026-02-01', text: '调店', note: '一店到二店' },
      ],
    },
  });
  expect(view.get('ol').attributes('aria-label')).toBe('变动记录');
  expect(view.findAll('li')).toHaveLength(2);
  expect(view.findAll('li')[1]?.text()).toContain('一店到二店');
});

it('蓝块写清先做哪件、为什么', () => {
  const view = mount(OsSlab, {
    props: { eyebrow: '先做这件', title: '核对材料', reason: '后天到岗' },
    slots: { default: '<button>去核对</button>' },
  });
  expect(view.get('h2').text()).toBe('核对材料');
  expect(view.text()).toContain('后天到岗');
});

it('日期今年省年份，两天内写今天昨天明天，跨年写全', () => {
  lang.value = 'zh-CN';
  expect(dayText('2027-01-05', '2027-01-05')).toBe('os.day.today');
  expect(dayText('2027-01-04', '2027-01-05')).toBe('os.day.yesterday');
  expect(dayText('2027-01-06', '2027-01-05')).toBe('os.day.tomorrow');
  expect(dayText('2027-03-09', '2027-01-05')).toBe('3 月 9 日');
  expect(dayText('2026-12-31', '2027-01-05')).toBe('2026-12-31');
  // 跨年的昨天仍写昨天，月末也不算错。
  expect(dayText('2026-12-31', '2027-01-01')).toBe('os.day.yesterday');
  expect(dayText('', '2027-01-05')).toBe('');
  expect(dayText('不是日期', '2027-01-05')).toBe('不是日期');
});

it('英文日期用英文写法', () => {
  lang.value = 'en-US';
  expect(dayText('2027-01-05', '2027-01-05')).toBe('os.day.today');
  expect(dayText('2027-03-09', '2027-01-05')).toBe('9 Mar');
});

// 清单换成整页填写时原按钮被藏起来，焦点不能丢。
it('带返回的整页打开后焦点到标题，返回后回到原按钮', async () => {
  const from = document.createElement('button');
  document.body.append(from);
  from.focus();
  const view = mount(OsPage, {
    attachTo: document.body,
    props: { back: '离职清单', title: '办理离职' },
  });
  expect(document.activeElement).toBe(view.get('h1').element);
  view.unmount();
  await nextTick();
  expect(document.activeElement).toBe(from);
  from.remove();
});

it('没有返回的页面不抢焦点', () => {
  const from = document.createElement('button');
  document.body.append(from);
  from.focus();
  const view = mount(OsPage, {
    attachTo: document.body,
    props: { title: '员工' },
  });
  expect(document.activeElement).toBe(from);
  view.unmount();
  from.remove();
});
