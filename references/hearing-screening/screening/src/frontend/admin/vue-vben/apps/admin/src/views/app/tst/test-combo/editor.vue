<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import {
  dataTypeToName,
  fetchListTestItems,
  fetchListTestTypes,
  fetchTestCombo,
  PaginationQuery,
  sideToName,
  useReplaceComboItems,
} from '#/api';

import { bizErrMsg } from '../utils';

const route = useRoute();
const router = useRouter();
const { mutateAsync: replaceItems } = useReplaceComboItems();

// 组合 ID（路由参数）
const comboId = Number(route.params.id);

// 组合元信息
const combo = ref<Record<string, any>>({});
const loading = ref(false);
const saving = ref(false);

// 候选条目（按类型分组）
type CandItem = {
  dataType: string;
  id: number;
  isEnabled: boolean;
  name: string;
  side: string;
};
const groups = ref<{ items: CandItem[]; typeName: string }[]>([]);

// 已选条目（有序）
type SelItem = { dataType: string; id: number; name: string; typeName: string };
const selected = ref<SelItem[]>([]);
// 进入时已挂载的条目 ID（停用条目保留放行判定）
const originallyMounted = ref<Set<number>>(new Set());

// 已选 ID 集合
const selectedIds = computed(() => new Set(selected.value.map((s) => s.id)));
// 只读态（LOCKED/预置，防御性；列表已隐藏入口）
const readonly = computed(
  () => combo.value.status === 'LOCKED' || combo.value.isPreset === true,
);

// 类型 ID → 名称
const typeNameById = ref<Record<number, string>>({});

// 加载组合详情 + 候选条目
async function load() {
  loading.value = true;
  try {
    // 类型名映射
    const types = await fetchListTestTypes(new PaginationQuery({}));
    const nameMap: Record<number, string> = {};
    (types.items ?? []).forEach((t: any) => (nameMap[t.id] = t.name));
    typeNameById.value = nameMap;

    // 组合详情（含已挂载条目，按 sortOrder 升序）
    const detail: any = await fetchTestCombo({ id: comboId });
    combo.value = detail?.data ?? {};
    selected.value = (detail?.items ?? []).map((m: any) => ({
      id: m.testItemId,
      name: m.item?.name ?? '',
      typeName: m.testTypeName ?? nameMap[m.item?.testTypeId] ?? '',
      dataType: m.item?.dataType ?? '',
    }));
    originallyMounted.value = new Set(selected.value.map((s) => s.id));

    // 全部条目 → 按类型分组
    const all = await fetchListTestItems(
      new PaginationQuery({ paging: { page: 1, pageSize: 1000 } }),
    );
    const byType: Record<string, CandItem[]> = {};
    (all.items ?? []).forEach((it: any) => {
      const tn = nameMap[it.testTypeId] ?? '未分组';
      (byType[tn] ??= []).push({
        id: it.id,
        name: it.name,
        side: it.side,
        dataType: it.dataType,
        isEnabled: it.isEnabled !== false,
      });
    });
    groups.value = Object.keys(byType).map((tn) => ({
      typeName: tn,
      items: byType[tn]!,
    }));
  } finally {
    loading.value = false;
  }
}

// 勾选切换（新增停用条目拦截：停用且非存量挂载则不可勾）
function toggle(item: CandItem) {
  if (readonly.value) return;
  if (selectedIds.value.has(item.id)) {
    selected.value = selected.value.filter((s) => s.id !== item.id);
    return;
  }
  if (!item.isEnabled && !originallyMounted.value.has(item.id)) {
    notification.warning({ message: `停用条目不可勾选: ${item.name}` });
    return;
  }
  selected.value = [
    ...selected.value,
    {
      id: item.id,
      name: item.name,
      typeName: typeNameById.value[0] ?? '',
      dataType: item.dataType,
    },
  ];
  // 补齐 typeName（从分组反查）
  const g = groups.value.find((x) => x.items.some((i) => i.id === item.id));
  const last = selected.value[selected.value.length - 1];
  if (g && last) last.typeName = g.typeName;
}

// 分组可选条目（停用且非存量挂载的不可勾）
function groupSelectable(g: { items: CandItem[]; typeName: string }): CandItem[] {
  return g.items.filter((it) => it.isEnabled || originallyMounted.value.has(it.id));
}
// 分组是否全选（存在可选条目且均已选）
function isGroupAllChecked(g: { items: CandItem[]; typeName: string }): boolean {
  const selectable = groupSelectable(g);
  return selectable.length > 0 && selectable.every((it) => selectedIds.value.has(it.id));
}
// 分组是否半选（部分已选且非全选）
function isGroupIndeterminate(g: { items: CandItem[]; typeName: string }): boolean {
  const selectable = groupSelectable(g);
  const checked = selectable.filter((it) => selectedIds.value.has(it.id)).length;
  return checked > 0 && checked < selectable.length;
}
// 一键勾选/取消该测试类型下全部可选条目
function toggleGroup(g: { items: CandItem[]; typeName: string }) {
  if (readonly.value) return;
  const selectable = groupSelectable(g);
  if (selectable.length === 0) return;
  // 已全选则清空该组；否则补齐未选条目（保留原有顺序，追加在后）
  if (selectable.every((it) => selectedIds.value.has(it.id))) {
    const ids = new Set(selectable.map((it) => it.id));
    selected.value = selected.value.filter((s) => !ids.has(s.id));
    return;
  }
  const exist = selectedIds.value;
  const additions = selectable
    .filter((it) => !exist.has(it.id))
    .map((it) => ({
      id: it.id,
      name: it.name,
      typeName: g.typeName,
      dataType: it.dataType,
    }));
  selected.value = [...selected.value, ...additions];
}

// 上/下移
function move(index: number, dir: -1 | 1) {
  const target = index + dir;
  if (target < 0 || target >= selected.value.length) return;
  const arr = [...selected.value];
  const tmp = arr[index]!;
  arr[index] = arr[target]!;
  arr[target] = tmp;
  selected.value = arr;
}
// 移除
function removeAt(index: number) {
  selected.value = selected.value.filter((_, i) => i !== index);
}

// 保存（全量替换 + 乐观锁）
async function save() {
  if (selected.value.length === 0 || selected.value.length > 200) {
    notification.error({ message: '组合条目须为 1~200 个' });
    return;
  }
  saving.value = true;
  try {
    // 顺序即执行顺序，sortOrder 递增
    const items = selected.value.map((s, i) => ({
      testItemId: s.id,
      sortOrder: (i + 1) * 10,
    }));
    await replaceItems({
      comboId,
      items,
      lockVersion: combo.value.lockVersion ?? 0,
    });
    notification.success({ message: $t('ui.notification.update_success') });
    // 重载以刷新 lockVersion / structVersion
    await load();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.update_failed')),
    });
  } finally {
    saving.value = false;
  }
}

function goBack() {
  router.push('/tst/test-combos');
}

onMounted(load);
</script>

<template>
  <Page auto-content-height>
    <a-spin :spinning="loading">
      <!-- 顶部：组合信息 + 操作 -->
      <div class="mb-3 flex items-center justify-between">
        <div class="flex items-center gap-3">
          <a-button @click="goBack">{{ $t('ui.button.back') }}</a-button>
          <span class="text-base font-medium">{{ combo.name }}</span>
          <a-tag>结构版本 v{{ combo.structVersion }}</a-tag>
          <a-tag v-if="readonly" color="#FA8C16">只读</a-tag>
        </div>
        <a-button
          type="primary"
          :loading="saving"
          :disabled="readonly"
          @click="save"
        >
          {{ $t('ui.button.save') }}
        </a-button>
      </div>

      <div class="flex gap-4" style="min-height: 460px">
        <!-- 左：候选条目（按类型分组勾选） -->
        <a-card
          class="flex-1"
          size="small"
          title="测试库条目（按类型分组勾选）"
        >
          <div v-for="g in groups" :key="g.typeName" class="mb-3">
            <div class="mb-1 flex items-center gap-2 text-sm font-medium text-gray-600">
              <a-checkbox
                :checked="isGroupAllChecked(g)"
                :indeterminate="isGroupIndeterminate(g)"
                :disabled="readonly || groupSelectable(g).length === 0"
                @change="toggleGroup(g)"
              />
              <span>{{ g.typeName }}</span>
            </div>
            <div
              v-for="it in g.items"
              :key="it.id"
              class="flex items-center gap-2 py-0.5"
            >
              <a-checkbox
                :checked="selectedIds.has(it.id)"
                :disabled="
                  readonly || (!it.isEnabled && !originallyMounted.has(it.id))
                "
                @change="toggle(it)"
              />
              <span :class="{ 'text-gray-400': !it.isEnabled }">
                {{ it.name }}
              </span>
              <a-tag>{{ sideToName(it.side) }}</a-tag>
              <a-tag>{{ dataTypeToName(it.dataType) }}</a-tag>
              <a-tag v-if="!it.isEnabled" color="#C9CDD4">停用</a-tag>
            </div>
          </div>
        </a-card>

        <!-- 右：已选条目（有序，上/下移/移除） -->
        <a-card
          class="flex-1"
          size="small"
          :title="`已选条目（${selected.length}）— 顺序即医生录入顺序`"
        >
          <div
            v-for="(s, i) in selected"
            :key="s.id"
            class="mb-1 flex items-center gap-2 rounded border border-solid border-gray-100 px-2 py-1"
          >
            <span class="w-6 text-gray-400">{{ i + 1 }}</span>
            <span class="flex-1">{{ s.name }}</span>
            <a-tag>{{ s.typeName }}</a-tag>
            <a-button
              type="link"
              size="small"
              :disabled="readonly || i === 0"
              @click="move(i, -1)"
            >
              ↑
            </a-button>
            <a-button
              type="link"
              size="small"
              :disabled="readonly || i === selected.length - 1"
              @click="move(i, 1)"
            >
              ↓
            </a-button>
            <a-button
              danger
              type="link"
              size="small"
              :disabled="readonly"
              @click="removeAt(i)"
            >
              {{ $t('ui.button.delete', { moduleName: '' }) }}
            </a-button>
          </div>
          <div
            v-if="selected.length === 0"
            class="py-8 text-center text-gray-400"
          >
            请从左侧勾选条目
          </div>
        </a-card>
      </div>
    </a-spin>
  </Page>
</template>
