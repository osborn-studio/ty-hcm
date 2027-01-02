// 审批面板测试共用：中文词条、接口替身和几个只留原生行为的表单控件。
import { vi } from 'vitest';

import os from '../../../../../locales/langs/zh-CN/os.json';
import osEntry from '../../../../../locales/langs/zh-CN/osEntry.json';
import personnel from '../../../../../locales/langs/zh-CN/personnel.json';
import personnelDesk from '../../../../../locales/langs/zh-CN/personnelDesk.json';
import personnelDetail from '../../../../../locales/langs/zh-CN/personnelDetail.json';

const words = { os, osEntry, personnel, personnelDesk, personnelDetail };

/** 按点分路径取中文，找不到时返回键名，便于发现漏加的词条。 */
export function $t(key: string, values: Record<string, unknown> = {}) {
  let found: unknown = words;
  for (const part of key.split('.'))
    found = (found as Record<string, unknown> | undefined)?.[part];
  if (typeof found !== 'string') return key;
  return found.replaceAll(/\{(\w+)\}/g, (_, name) => String(values[name]));
}

/** 每个用例自己填返回值，默认都不返回资料。 */
export const calls = {
  approval: {
    ReadPersonnelPageCompare: vi.fn(),
    GetNameTask: vi.fn(),
  },
  entry: { ListOldStaff: vi.fn() },
  move: { ReadPersonnelMovePay: vi.fn() },
  roster: {
    DetailOpening: vi.fn(),
    InspectPersonnelRecordPair: vi.fn(),
    ListCardReviews: vi.fn(),
    ListOpening: vi.fn(),
    ReadCardPhoto: vi.fn(),
  },
  verify: { ReadEntryVerification: vi.fn() },
};

/** 接口入口替身，标签翻译和命令封装仍用原来的实现。 */
export async function api() {
  const { personnelFailure } = await import(
    '../../../../../api/composables/personnel'
  );
  const { personnelCommand } = await import(
    '../../../../../api/composables/personnel-command'
  );
  const { personnelPaging } = await import(
    '../../../../../api/composables/personnel-groups'
  );
  const { personnelLabel } = await import(
    '../../../../../api/composables/personnel-labels'
  );
  return {
    personnelCommand,
    personnelFailure,
    personnelLabel,
    personnelPaging,
    personnelMessage: () => '没有读取成功',
    usePersonnel: () => calls,
  };
}

/** 共用视图用真组件，原件和退回原因框只留外壳。 */
export async function shared() {
  const { default: PersonnelCompare } = await import(
    '../../shared/personnel-compare.vue'
  );
  const { default: PersonnelHandover } = await import(
    '../../shared/personnel-handover.vue'
  );
  const { default: PersonnelHistory } = await import(
    '../../shared/personnel-history.vue'
  );
  const { default: PersonnelState } = await import(
    '../../shared/personnel-state.vue'
  );
  const { default: PersonnelSteps } = await import(
    '../../shared/personnel-steps.vue'
  );
  const { default: PersonnelTag } = await import(
    '../../shared/personnel-tag.vue'
  );
  return {
    PersonnelCompare,
    PersonnelHandover,
    PersonnelHistory,
    PersonnelState,
    PersonnelSteps,
    PersonnelTag,
    PersonnelPhoto: {
      props: ['label', 'read', 'shown'],
      template: '<figure @click="read()">{{ label }}</figure>',
    },
    // 打开后显示标题和影响，核对退回一定先写原因。
    PersonnelReason: {
      props: ['consequence', 'label', 'save', 'title'],
      data: () => ({ shown: false }),
      methods: {
        open() {
          Reflect.set(this, 'shown', true);
        },
      },
      template:
        '<div v-if="shown" role="dialog">{{ title }}{{ label }}{{ consequence }}</div>',
    },
  };
}

/** 全局控件替身。气泡确认直接显示问句，方便核对文字。 */
export const global = {
  components: {
    'a-button': {
      props: ['danger', 'disabled', 'loading', 'type'],
      template:
        '<button :class="{ danger: danger !== undefined, main: type === \'primary\' }" :disabled="disabled"><slot /></button>',
    },
    'a-checkbox': {
      props: ['checked'],
      template:
        '<label><input type="checkbox" :checked="checked" @change="$emit(\'update:checked\', $event.target.checked)" /><slot /></label>',
    },
    'a-input': { template: '<input />' },
    'a-pagination': { template: '<nav />' },
    'a-popconfirm': {
      props: ['title'],
      template: '<span class="confirm" :data-title="title"><slot /></span>',
    },
    'a-radio-group': {
      props: ['options', 'value'],
      emits: ['change', 'update:value'],
      template:
        '<div><label v-for="item in options" :key="item.value"><input type="radio" :value="item.value" @change="$emit(\'change\', $event); $emit(\'update:value\', item.value)" />{{ item.label }}</label></div>',
    },
    'a-select': { props: ['options'], template: '<select />' },
    'a-textarea': {
      props: ['value'],
      template:
        '<textarea :value="value" @input="$emit(\'update:value\', $event.target.value)" />',
    },
  },
};

/** 两段文字在页面上的先后，前一段在前时为真。 */
export function before(text: string, first: string, second: string) {
  const [a, b] = [text.indexOf(first), text.indexOf(second)];
  return a !== -1 && b !== -1 && a < b;
}
