import type { EntryComboItem, EntryModel, SideGroup } from './helpers';

import type {
  screeningservicev1_SaveResultItem,
  screeningservicev1_TestResult,
} from '#/api/generated/admin/service/v1';

import type { MaybeRefOrGetter } from 'vue';
import { computed, ref, toValue, watch } from 'vue';

import {
  useGetDoctorAllResults,
  useGetSubjectTestItems,
} from '#/api/composables/doctor';

import {
  groupItemsBySide,
  hasEntryInput,
  modelFromResult,
  modelToSaveItem,
  validateEntryItem,
} from './helpers';

// 收集结果：error 与 items 互斥（error 由调用页决定如何提示）
export interface CollectResult {
  error?: string;
  items?: screeningservicev1_SaveResultItem[];
}

// 行编辑模型兜底（模型未就绪的瞬时渲染不触达 undefined）
const EMPTY_MODEL: EntryModel = { isMissing: false, missingNote: '' };

/**
 * 医生端录入页共享逻辑（计划 203834 任务 0014）
 *
 * 封装「取本场次条目定义 → 回填已录结果 → 逐条校验 → 组装提交载荷」全链，
 * 供耳镜页与言语页共用（GLOBAL 代码复用红线：相同逻辑出现 2 次以上必须抽取）。
 *
 * 关键约束：itemId 与 comboId 一律取服务端下发值，页面不得自造——
 * 两页历史缺陷同源于此（硬编码表单 + itemId/comboId 恒 0，保存必被 400 拒收）。
 */
export function useSubjectTestEntry(
  subjectId: MaybeRefOrGetter<number>,
  typeCode: string,
) {
  const sid = computed(() => toValue(subjectId));

  // 本场次可录条目 + 权威 comboId（服务端解析「受试记录→活动场次→绑定组合」）
  const { data: itemsData, isFetching: itemsLoading } = useGetSubjectTestItems(
    computed(() => ({ subjectId: sid.value, typeCode })),
  );
  const comboId = computed(() => itemsData.value?.comboId ?? 0);

  // COMPUTED 条目由系统计算，后端拒收人工写，故不进录入模型
  const entryItems = computed<EntryComboItem[]>(() =>
    (itemsData.value?.items ?? []).filter(
      (it) => it.item?.entryMode !== 'COMPUTED',
    ),
  );

  // 已录结果（复检/修正时回填，避免医生重复录入）
  // 解构 refetch 供调用页保存后刷新本场次结果（驱动下方 watch 重建录入模型）
  const { data: allResults, refetch: refetchResults } = useGetDoctorAllResults(
    { subjectId: sid.value },
  );

  // 行内录入模型（itemId → 模型）；整体替换而非逐键增删，保证结构与模型原子对齐
  const models = ref<Record<number, EntryModel>>({});

  // 结构或已录结果变化后重建模型（两者取齐再提交，杜绝有结构无模型的中间态渲染）
  watch([entryItems, allResults], () => rebuildModels(), { immediate: true });

  // 重建录入模型：已录结果按条目索引后逐条预填
  function rebuildModels() {
    const results = new Map<number, screeningservicev1_TestResult>();
    for (const row of allResults.value?.testResults ?? []) {
      results.set(row.itemId ?? 0, row);
    }
    const next: Record<number, EntryModel> = {};
    for (const def of entryItems.value) {
      const id = def.item?.id ?? 0;
      if (id) next[id] = modelFromResult(results.get(id));
    }
    models.value = next;
  }

  // 行编辑模型安全访问
  function model(def: EntryComboItem): EntryModel {
    return models.value[def.item?.id ?? 0] ?? EMPTY_MODEL;
  }

  // 按侧别分组（保持服务端 sort_order 序；无侧别条目归入 NONE）
  const sideGroups = computed<SideGroup[]>(() =>
    groupItemsBySide(entryItems.value),
  );

  // 空态文案：区分「场次未绑组合」与「组合无本类型条目」，两者处置方式不同
  const emptyItemsText = computed(() => {
    if (comboId.value === 0) {
      return '本场次尚未绑定测试组合，请先在活动配置中完成绑定后再录入。';
    }
    return '本场次测试组合未包含本类检测条目，无需在此录入。';
  });

  // 收集待提交条目：逐条前端校验，仅提交实际填写的条目
  function collectSaveItems(): CollectResult {
    if (!comboId.value) {
      return { error: '本场次未绑定测试组合，无法保存' };
    }
    const items: screeningservicev1_SaveResultItem[] = [];
    for (const def of entryItems.value) {
      const m = model(def);
      // 前端校验矩阵（镜像服务端口径，后端仍会兜底）
      const err = validateEntryItem(def, m);
      if (err) return { error: err };
      if (hasEntryInput(m)) items.push(modelToSaveItem(def.item?.id ?? 0, m));
    }
    if (items.length === 0) {
      return { error: '请至少录入一项检查结果' };
    }
    return { items };
  }

  return {
    collectSaveItems,
    comboId,
    emptyItemsText,
    entryItems,
    itemsLoading,
    model,
    refetch: refetchResults,
    sideGroups,
  };
}
