<script setup lang="ts">
// 选择目标门店后按公司业务日、用工类型加载该店可用岗位和计薪安排。
import type { Draft, Position } from './intent';
import type { Group } from './rules';

import { computed, onBeforeUnmount, ref, shallowRef, useId, watch } from 'vue';

import { FormItem as AFormItem } from 'ant-design-vue';

import {
  personnelLabel,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { OsNotice } from '#/components/os';

import { dailySession } from '../personnel/roster-daily';
import { directory, eligible, selectionKey } from './directory';
import { t } from './presentation';
import { recover } from './revision';

const uid = useId(); // 把标签和控件连起来
const d = defineModel<Draft>({ required: true }); // 本次办理
let saved = d.value.restored ? { ...d.value } : undefined; // 初次回填只匹配同一目标
const api = usePersonnel(); // 父页负责统一清场
const scopes = shallowRef(directory());
const stores = computed(() => scopes.value.forCompany(d.value.company));
const posts = shallowRef<Position[]>([]);
const groups = shallowRef<Group[]>([]);
const department = ref<string>(); // 先按门店带出全部部门
const transfer = computed(() => d.value.kind === 'TRANSFER');
const changing = computed(() => d.value.kind === 'RELATION');
const employment = computed(() =>
  changing.value ? d.value.relation : d.value.employee.fields?.relation,
);
const error = ref('');
const session = dailySession(); // 失效查询丢弃
const area = dailySession();
const busy = ref(false);
const types = ['FULL_TIME', 'PART_TIME', 'INTERN', 'LABOR']; // 约定的四种用工类型

// 重选公司时清空门店，不沿用旧对象。
function changeCompany(company: string) {
  d.value.company = company;
  d.value.store = undefined;
}

// 按公司日期刷新可选择的门店对象。
async function loadScopes() {
  const valid = area.start();
  scopes.value = directory();
  error.value = '';
  if (!d.value.day) return;
  try {
    const reply = await api.entry.ListEntryPosts({
      day: d.value.day,
      scopesOnly: true,
    });
    if (valid()) applyScopes(reply);
  } catch (error_) {
    if (valid()) error.value = personnelMessage(error_);
  }
}

// 门店对象与授权目录同批核对。
function applyScopes(reply: {
  scopeObjects?: Record<string, string>;
  scopes?: Parameters<typeof directory>[0];
}) {
  const items = reply.scopes?.map((scope) => ({
    ...scope,
    objectId: reply.scopeObjects?.[scope.store ?? ''] ?? scope.objectId,
  }));
  scopes.value = directory(items);
  if (saved?.targetObjectId) {
    const id = saved.targetObjectId;
    d.value.store = stores.value.find((item) => item.objectId === id)?.value;
  }
}

// 选择范围变化后不得保留已失效的编制和工资备选。
function reset() {
  posts.value = [];
  groups.value = [];
  department.value = undefined;
  d.value.post = undefined;
  d.value.group = undefined;
  d.value.occupy = undefined;
  d.value.amount = undefined;
  d.value.exemptReason = undefined;
  d.value.exemptSegments = [];
}

// 分页读取完整的本店岗位，不能只允许选第一页。
async function options(valid: () => boolean) {
  const { company, store, day } = d.value;
  const query = { company, store, day, employment: employment.value };
  const items: Position[] = [];
  for (let page = 1; valid(); page++) {
    const result = await api.entry.ListEntryPosts({
      ...query,
      ...personnelPaging({ page, pageSize: 100 }),
    });
    if (!valid()) return;
    if (page === 1)
      groups.value = (result.groups ?? []).filter((g) => g.name && g.group);
    items.push(...(result.items ?? []));
    if (!result.items?.length || items.length >= (result.total ?? 0)) break;
  }
  if (valid()) posts.value = eligible(items, store);
}

// 目录切换后只回填仍存在的选项。
async function loadPosts() {
  const valid = session.start();
  const { store, company, day } = d.value;
  reset();
  const selection = stores.value.find((x) => x.value === store);
  d.value.targetObjectId = selection?.objectId;
  if (!selection || !day || !company || !employment.value) return;
  busy.value = true;
  error.value = '';
  try {
    await options(valid);
    if (valid()) restoreSelection();
  } catch (error_) {
    if (valid()) error.value = personnelMessage(error_);
  } finally {
    if (valid()) busy.value = false;
  }
}

// 仅在首次读稿后回填。
function restoreSelection() {
  if (!saved) return;
  Object.assign(d.value, recover(saved, posts.value, groups.value));
  department.value = d.value.post?.department;
  saved = undefined;
}

// 部门与岗位受同一次候选约束。
const departments = computed(() =>
  [...new Map(posts.value.map((p) => [p.department, p.departmentName]))].map(
    ([value, label]) => ({ value, label }),
  ),
);
const positions = computed(() =>
  posts.value.filter(
    (p) => !department.value || p.department === department.value,
  ),
);
// 目标门店的业务名称由当前类型决定。
const storeLabel = computed(() => {
  if (d.value.kind === 'SECONDMENT') return 'supportStore';
  if (d.value.kind === 'PART_TIME') return 'partStore';
  return 'store';
});
const labels: Partial<Record<Draft['kind'], string>> = {
  GRADE: 'promotionPost',
  SECONDMENT: 'supportPost',
  PART_TIME: 'partPost',
};
const postLabel = computed(() => labels[d.value.kind] ?? 'position');

// 用候选下标定位原获准对象，不能从名称构造岗位键。
function selectPost(index: number) {
  d.value.post = positions.value[index];
  department.value = d.value.post?.department;
  d.value.occupy = undefined;
  d.value.exemptReason = undefined;
}

watch(() => d.value.day, loadScopes, { immediate: true });
watch([stores, () => d.value.store, employment], loadPosts, {
  immediate: true,
});
onBeforeUnmount(() => {
  area.clear();
  session.clear();
});
</script>

<template>
  <AFormItem
    :html-for="`${uid}-type`"
    v-if="changing"
    required
    :label="t('afterType')"
  >
    <a-select
      :id="`${uid}-type`"
      v-model:value="d.relation"
      :options="
        types
          .filter((x) => x !== d.employee.fields?.relation)
          .map((value) => ({ value, label: personnelLabel('relation', value) }))
      "
    />
  </AFormItem>
  <template v-if="transfer">
    <AFormItem :html-for="`${uid}-company`" required :label="t('company')">
      <a-select
        :id="`${uid}-company`"
        :value="selectionKey(d.company, scopes.companies)"
        :options="scopes.companies"
        @change="changeCompany"
      />
    </AFormItem>
  </template>
  <AFormItem
    :html-for="`${uid}-dept`"
    v-if="transfer || d.kind === 'PART_TIME'"
    required
    :label="t('department')"
  >
    <a-select
      :id="`${uid}-dept`"
      v-model:value="department"
      :options="departments"
      :disabled="!d.store"
      @change="d.post = undefined"
    />
  </AFormItem>
  <!-- 晋升和类型变更沿用当前门店。 -->
  <AFormItem
    :html-for="`${uid}-store`"
    v-if="!changing && d.kind !== 'GRADE'"
    required
    :label="t(storeLabel)"
  >
    <a-select
      :id="`${uid}-store`"
      :value="selectionKey(d.store, stores)"
      @change="(value: string) => (d.store = value)"
      :options="stores"
      show-search
      option-filter-prop="label"
    />
  </AFormItem>
  <AFormItem
    :html-for="`${uid}-post`"
    v-if="!changing"
    required
    :label="t(postLabel)"
  >
    <a-select
      :id="`${uid}-post`"
      :value="d.post?.positionName"
      :loading="busy"
      show-search
      option-filter-prop="label"
      :options="
        positions.map((p, value) => ({
          value,
          label: transfer
            ? p.positionName
            : [p.departmentName, p.positionName].join(' · '),
        }))
      "
      @change="selectPost"
    />
  </AFormItem>
  <AFormItem
    :html-for="`${uid}-group`"
    v-if="changing || transfer"
    required
    :label="t('payGroup')"
  >
    <a-select
      :id="`${uid}-group`"
      :value="d.group?.group"
      :loading="busy"
      :options="groups.map((g) => ({ label: g.name, value: g.group }))"
      @change="
        (id: string) => {
          d.group = groups.find((g) => g.group === id);
          d.amount = undefined;
        }
      "
    />
  </AFormItem>
  <OsNotice v-if="error" kind="bad">
    {{ error }}
    <template #action>
      <a-button @click="loadScopes">{{ t('retry') }}</a-button>
    </template>
  </OsNotice>
</template>
