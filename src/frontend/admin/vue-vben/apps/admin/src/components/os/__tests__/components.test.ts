import { nextTick } from 'vue';

// 公共组件只验行为和读屏能读到的内容，样式由截图对照。
import { mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import OsChange from '../os-change.vue';
import OsList from '../os-list.vue';
import OsRow from '../os-row.vue';
import OsState from '../os-state.vue';
import OsStatus from '../os-status.vue';
import OsSteps from '../os-steps.vue';
import OsToaster from '../os-toaster.vue';
import { closeToast, showToast } from '../toast';

// 词条键原样返回，带参数时把参数接在后面。
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));

describe('状态', () => {
  it('图形、文字和颜色一起出现，图形不重复读出', () => {
    const view = mount(OsStatus, {
      props: { kind: 'bad' },
      slots: { default: '已逾期 3 天' },
    });
    expect(view.text()).toBe('已逾期 3 天');
    expect(view.classes()).toContain('os-status-bad');
    expect(view.get('svg').attributes('aria-hidden')).toBe('true');
  });
});

describe('清单', () => {
  it('用列表标签，读屏能读出有几项', () => {
    const view = mount(
      {
        components: { OsList, OsRow },
        template: `<OsList label="等你批准">
          <OsRow><template #default>第一件</template><template #meta>说明</template></OsRow>
          <OsRow><template #default>第二件</template><template #action><button>看并处理</button></template></OsRow>
        </OsList>`,
      },
      { attachTo: document.body },
    );
    expect(view.get('ul').attributes('aria-label')).toBe('等你批准');
    expect(view.findAll('ul > li')).toHaveLength(2);
    expect(view.findAll('li')[1]?.get('button').text()).toBe('看并处理');
    view.unmount();
  });
});

describe('步骤条', () => {
  const steps = [
    { key: 'issue', title: '发起', note: '1 月 3 日', state: 'done' },
    { key: 'fill', title: '本人补资料', note: '4/6', state: 'now' },
    { key: 'check', title: '核对材料', state: 'wait' },
  ] as const;

  it('标出当前一步，读屏能读到完成和当前', () => {
    const view = mount(OsSteps, { props: { label: '入职进度', steps } });
    expect(view.get('ol').attributes('aria-label')).toBe('入职进度');
    const now = view
      .findAll('li')
      .filter((li) => li.attributes('aria-current'));
    expect(now).toHaveLength(1);
    expect(now[0]?.attributes('aria-current')).toBe('step');
    expect(now[0]?.text()).toContain('本人补资料');
    expect(view.findAll('li')[0]?.text()).toContain('os.steps.done');
  });

  it('手机上先只看当前一步，点开才看全部', async () => {
    const view = mount(OsSteps, { props: { label: '入职进度', steps } });
    const toggle = view.get('button');
    expect(toggle.text()).toContain('本人补资料');
    expect(toggle.attributes('aria-expanded')).toBe('false');
    await toggle.trigger('click');
    expect(toggle.attributes('aria-expanded')).toBe('true');
    expect(view.classes()).toContain('os-steps-open');
  });

  it('全部办完时不再有当前一步，手机上写最后一步', () => {
    const done = steps.map((step) => ({ ...step, state: 'done' as const }));
    const view = mount(OsSteps, { props: { label: '入职进度', steps: done } });
    expect(view.find('[aria-current]').exists()).toBe(false);
    expect(view.get('button').text()).toContain('核对材料');
  });
});

describe('变化表', () => {
  it('左边现在、右边之后，最后一行写什么不变', () => {
    const view = mount(OsChange, {
      props: {
        keep: '排班和工资不变',
        rows: [{ label: '门店', before: '一店', after: '二店' }],
      },
    });
    expect(view.findAll('thead th').map((th) => th.text())).toEqual([
      'os.change.item',
      'os.change.before',
      'os.change.after',
    ]);
    expect(view.get('tbody th').text()).toBe('门店');
    expect(view.findAll('tbody td').map((td) => td.text())).toEqual([
      '一店',
      '二店',
    ]);
    expect(view.get('tfoot').text()).toBe('排班和工资不变');
  });

  it('没有值写没有记录，不留空也不写 0', () => {
    const view = mount(OsChange, {
      props: { rows: [{ label: '门店', after: '二店' }] },
    });
    expect(view.get('tbody td').text()).toBe('os.none');
    expect(view.find('tfoot').exists()).toBe(false);
  });
});

describe('操作提示', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    closeToast();
    vi.useRealTimers();
  });

  it('停 10 秒，鼠标或焦点停在上面时不消失', async () => {
    const view = mount(OsToaster);
    showToast('已提醒本人');
    await nextTick();
    expect(view.get('[aria-live=polite]').text()).toContain('已提醒本人');
    vi.advanceTimersByTime(9000);
    await view.get('.os-toast').trigger('mouseenter');
    vi.advanceTimersByTime(20_000);
    await nextTick();
    expect(view.find('.os-toast').exists()).toBe(true);
    await view.get('.os-toast').trigger('mouseleave');
    vi.advanceTimersByTime(10_000);
    await nextTick();
    expect(view.find('.os-toast').exists()).toBe(false);
  });

  it('只有给了撤回办法才出现撤回，点一次就收起', async () => {
    const view = mount(OsToaster);
    showToast('已保存');
    await nextTick();
    expect(view.findAll('button')).toHaveLength(1);
    const undo = vi.fn();
    showToast('已批准', { undo });
    await nextTick();
    await view.get('[data-testid=toast-undo]').trigger('click');
    expect(undo).toHaveBeenCalledTimes(1);
    expect(view.find('.os-toast').exists()).toBe(false);
  });

  it('播报区一直在，并且不占用页面自己的状态播报', () => {
    const view = mount(OsToaster);
    expect(view.find('[aria-live=polite]').exists()).toBe(true);
    expect(view.find('[role=status]').exists()).toBe(false);
  });
});

describe('空、读取中、失败和没有权限', () => {
  it('读取超过 5 秒说明比平时慢', async () => {
    vi.useFakeTimers();
    const view = mount(OsState, { props: { kind: 'loading' } });
    expect(view.attributes('aria-busy')).toBe('true');
    expect(view.text()).toBe('os.state.loading');
    vi.advanceTimersByTime(5000);
    await nextTick();
    expect(view.text()).toBe('os.state.slow');
    view.unmount();
    vi.useRealTimers();
  });

  it('失败说清没读到什么，并能重试', async () => {
    const view = mount(OsState, {
      props: { kind: 'failed', title: '员工名单' },
    });
    expect(view.attributes('role')).toBe('alert');
    expect(view.text()).toContain('os.state.failed:员工名单');
    await view.get('button').trigger('click');
    expect(view.emitted('retry')).toHaveLength(1);
  });

  it('没有权限写明找谁，空白写现在的情况', () => {
    const denied = mount(OsState, { props: { kind: 'denied' } });
    expect(denied.text()).toContain('os.state.denied');
    expect(denied.find('button').exists()).toBe(false);
    const empty = mount(OsState, {
      props: { kind: 'empty', title: '现在没有要处理的事' },
    });
    expect(empty.text()).toBe('现在没有要处理的事');
  });
});
