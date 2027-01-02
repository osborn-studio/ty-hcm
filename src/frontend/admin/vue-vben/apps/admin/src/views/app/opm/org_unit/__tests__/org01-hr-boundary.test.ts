import type { Row } from '../../../directory/model';

// HR 的受限、确空、未配置和读取失败使用独立样本，互不代替。
import type { OrgSnapshot, OrgTree } from '#/api/composables/enterprise-org';

import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import { directoryEmptyMessage } from '../../../directory/data';
import { messages } from '../../../directory/locales';
import { historyCell } from '../history';
import IntentDrawer from '../intent-drawer.vue';
import OrgPanel from '../org-panel.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh-CN' } }),
}));
vi.mock('../intent-drawer.vue', () => ({ default: { template: '<div />' } }));

const row: Row = {
  id: 32,
  name: '南店',
  code: 'S01',
  status: 'ON',
  leaderId: 0,
  leaderName: '',
  history: { kind: 'STORE', pathName: '集团 / 南店' } as OrgSnapshot,
};

// 组织浏览组件使用同一快照，不增加目录或人员补查。
function panel(leaders: boolean, current = row) {
  return mount(OrgPanel, {
    props: {
      all: [current],
      filtered: false,
      leaders,
      limited: true,
      review: false,
      rows: [current],
      tree: {
        managed: true,
        limited: true,
        leadersVisible: leaders,
      } as unknown as OrgTree,
    },
    global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } },
  });
}

describe('01-05 HR 查询与字段边界', () => {
  it('明确拒绝、成功无匹配和无法判断对象权限各有准确文案', () => {
    expect(messages['zh-CN'].denied).toBe('当前未获此项查看权限');
    expect(directoryEmptyMessage(true, false)).toBe('emptyScoped');
    expect(messages['zh-CN'].emptyScoped).toBe('当前可见范围没有匹配资料');
    expect(directoryEmptyMessage(false, true)).toBe('scopeOnly');
    expect(messages['zh-CN'].scopeOnly).toBe('仅显示已授权范围');
  });

  it('受限门店缺品牌不可误报不适用，明确不用品牌的集团仍可报不适用', () => {
    const t = (key: string) => key;
    expect(
      historyCell({ history: { kind: 'STORE' } }, 'orgBrand', t, {
        limited: true,
      }),
    ).toBe('orgHidden');
    expect(
      historyCell({ history: { kind: 'GROUP' } }, 'orgBrand', t, {
        limited: true,
      }),
    ).toBe('orgNotApplicable');
    expect(historyCell({ history: { kind: 'STORE' } }, 'orgBrand', t)).toBe(
      'orgUnverified',
    );
  });

  it.each(['DEPARTMENT', 'STALL'] as const)(
    '受限%s可携带父品牌，裁剪后显示范围不可见而不是不适用',
    (kind) => {
      const t = (key: string) => key;
      expect(
        historyCell({ history: { kind } }, 'orgBrand', t, { limited: true }),
      ).toBe('orgHidden');
      expect(
        historyCell(
          { brandName: '云松品牌', history: { brand: 'pine', kind } },
          'orgBrand',
          t,
          { limited: true },
        ),
      ).toBe('云松品牌');
    },
  );

  it('负责人字段隐藏与明确为空分开，受限页固定显示管理员说明', () => {
    const hidden = panel(false, { ...row, leaderId: 18, leaderName: '旧姓名' });
    expect(hidden.text()).not.toContain('orgOwner');
    expect(hidden.text()).not.toContain('旧姓名');
    expect(hidden.text()).toContain('limitedAdminHelp');
    hidden.unmount();
    const empty = panel(true);
    expect(empty.text()).toContain('orgOwner');
    expect(empty.text()).toContain('未配置');
    expect(empty.find('[data-testid="owner-retry"]').exists()).toBe(false);
    empty.unmount();
  });

  it('有负责人标识但姓名不可核时可键盘重试，不使用当前目录补名', async () => {
    const view = panel(true, { ...row, leaderId: 18, leaderName: '' });
    expect(view.text()).toContain('暂时无法读取');
    const retry = view.get('[data-testid="owner-retry"]');
    expect(retry.text()).toContain('retryOwner');
    await retry.trigger('keydown', { key: 'Enter' });
    await retry.trigger('click');
    expect(view.emitted('reload')).toHaveLength(1);
    view.unmount();
  });
});

// 同一页面改为窄范围时不得复用旧名称和品牌。
it.each(['DEPARTMENT', 'STALL'] as const)(
  '历史 %s 改为受限投影后清除品牌和姓名',
  async (kind) => {
    const old = {
      ...row,
      leaderId: 18,
      leaderName: '旧姓名',
      brandName: '旧品牌',
      history: {
        kind,
        brand: 'old',
        from: '2026-01-01',
        until: '2026-02-01',
      } as OrgSnapshot,
    };
    const view = panel(true, old);
    expect(view.text()).toContain('旧姓名');
    expect(view.text()).toContain('旧品牌');
    const next = { ...row, history: { kind } as OrgSnapshot };
    await view.setProps({ leaders: false, all: [next], rows: [next] });
    expect(view.text()).not.toMatch(/旧姓名|旧品牌|orgNotApplicable/u);
    expect(view.text()).toContain('orgHidden');
    expect(view.find('[data-testid="owner-retry"]').exists()).toBe(false);
    view.unmount();
  },
);

// 每个入口都记住是谁打开的，关掉后焦点回到那个按钮。
it.each(['org-rename', 'org-add', 'org-leader'])(
  '从 %s 打开的侧栏关掉后回到原按钮',
  async (id) => {
    const view = mount(OrgPanel, {
      attachTo: document.body,
      props: {
        all: [row],
        filtered: false,
        leaders: true,
        limited: false,
        review: true,
        rows: [row],
        tree: { leadersVisible: true, managed: true } as unknown as OrgTree,
      },
      global: { stubs: { RouterLink: true } },
    });
    const button = view.get<HTMLElement>(`[data-testid="${id}"]`);
    button.element.focus();
    await button.trigger('click');
    button.element.blur();
    view.getComponent(IntentDrawer).vm.$emit('close');
    await flushPromises();
    expect(document.activeElement).toBe(button.element);
    view.unmount();
  },
);
