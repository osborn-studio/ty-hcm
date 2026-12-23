<!--
  医生端纯音测听录入页（计划 574680）
  动态表格：行=左耳/右耳，列=本场次 PURE_TONE 测试组合下发的条目（按 code 去侧别后缀归并）
    - 阈值列(PT_xxx, DEVICE/NUMBER)只读回填设备 XML 数据
    - 最后一列为纯音测听备注(PT_NOTE, MANUAL/TEXT)，单元格内直接录入
    - 「确认并提交数据」保存后留在当前页并重新拉取回填

  改造缘由：原页面为只读硬编码频率表，列写死 500/1000/.../8000，不消费 tst 测试组合配置，
  且无法录入备注。现改为按组合下发的条目动态生成列（频率项只读 + 备注项可编辑）。
-->
<script setup lang="ts">
import type { EntryComboItem, EntryModel } from '../../_shared/test-entry/helpers';
import type { hearingtestservicev1_TestItem } from '#/api';

// 行编辑模型兜底（单元格条目缺失时，v-model 不触达 undefined）
const EMPTY_MODEL: EntryModel = { isMissing: false, missingNote: '' };

import { computed, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Icon } from '@iconify/vue';
import { message } from 'ant-design-vue';

import { useGetDoctorSubject, useSaveDoctorTestResults } from '#/api';

import DoctorSubjectCard from '../components/DoctorSubjectCard.vue';
import { useSubjectTestEntry } from '../../_shared/test-entry/use-subject-entry';

// 纯音测听类型编码（TST 目录内置类型，服务端据此过滤本场次条目）
const PURE_TONE_TYPE_CODE = 'PURE_TONE';

// 侧别行展示文案（行键 side → 中文；保持「左耳」在上「右耳」在下）
const SIDE_TITLES: Record<string, string> = {
  LEFT: '左耳',
  RIGHT: '右耳',
};
// 行渲染顺序（左耳优先，与原页面视觉一致）
const SIDE_ORDER = ['LEFT', 'RIGHT'];

// 侧别前缀（展开后 name 形如「右耳500Hz阈值」，去掉前缀即得列标题）
const SIDE_PREFIXES = ['右耳', '左耳'];

const route = useRoute();
const router = useRouter();

// 受试者 ID
const subjectId = computed(() => Number(route.params.subjectId));
const { data: subject, isPending: subjectLoading } = useGetDoctorSubject({
  id: subjectId.value,
});

// 受试者不存在
const subjectNotFound = computed(() => {
  return !subjectLoading.value && subjectId.value > 0 && !subject.value;
});

// 条目定义/回填/校验/组装全链走共享组合式（与言语页/耳镜页同源）
const {
  collectSaveItems,
  comboId,
  emptyItemsText,
  entryItems,
  itemsLoading,
  model,
  refetch: refetchEntry,
  sideGroups,
} = useSubjectTestEntry(subjectId, PURE_TONE_TYPE_CODE);

// —— 表格元数据构建：行=侧别，列=动态条目 ——

// 列归并键：code 去掉末尾侧别后缀（PT_500_R → PT_500；PT_NOTE_R → PT_NOTE）
function columnKey(item?: hearingtestservicev1_TestItem): string {
  return (item?.code ?? '').replace(/_[RL]$/, '');
}

// 列标题：name 去掉侧别前缀（右耳500Hz阈值 → 500Hz阈值）
function columnTitle(item?: hearingtestservicev1_TestItem): string {
  let name = item?.name ?? '';
  for (const prefix of SIDE_PREFIXES) {
    if (name.startsWith(prefix)) {
      name = name.slice(prefix.length);
      break;
    }
  }
  return name;
}

// 动态列定义（各条目列；保持服务端 sort_order 序，TEXT 备注列自然落在最后）
interface DynColumn {
  dataIndex: string;
  isAvg?: boolean;
  isText: boolean;
  key: string;
  title: string;
  width?: number;
}

// 平均值列固定 key（与任何条目 code 去后缀后的列键区分）
const AVG_COL_KEY = 'avg';

const dynamicColumns = computed<DynColumn[]>(() => {
  const cols: DynColumn[] = [];
  const seen = new Set<string>();
  for (const def of entryItems.value) {
    const key = columnKey(def.item);
    if (seen.has(key)) continue;
    seen.add(key);
    cols.push({
      title: columnTitle(def.item),
      dataIndex: key,
      key,
      isText: def.item?.dataType === 'TEXT',
    });
  }
  return cols;
});

// 完整列定义（侧别列 + NUMBER 频率列 + 平均值列 + TEXT 备注列）
// 平均值固定插在所有非 TEXT 列之后、第一个 TEXT 列之前；无 TEXT 列则置于末尾
const columns = computed<DynColumn[]>(() => {
  const cols: DynColumn[] = [
    { title: '侧别', dataIndex: 'ear', key: 'ear', width: 100, isText: false },
  ];
  const numberCols: DynColumn[] = [];
  const textCols: DynColumn[] = [];
  for (const col of dynamicColumns.value) {
    (col.isText ? textCols : numberCols).push(col);
  }
  // 平均值列插在频率列与备注列之间
  numberCols.push({
    title: '平均值',
    dataIndex: AVG_COL_KEY,
    key: AVG_COL_KEY,
    isAvg: true,
    isText: false,
  });
  return [...cols, ...numberCols, ...textCols];
});

// 行键 → 该侧下条目映射（列归并键 → 条目 def），用于单元格取值/绑定
const sideItemMap = computed<Record<string, Record<string, EntryComboItem>>>(
  () => {
    const map: Record<string, Record<string, EntryComboItem>> = {};
    for (const group of sideGroups.value) {
      const byCol: Record<string, EntryComboItem> = {};
      for (const def of group.items) {
        byCol[columnKey(def.item)] = def;
      }
      map[group.side] = byCol;
    }
    return map;
  },
);

// 表格行数据（侧别行；TEXT 列单元格由模板直接渲染 textarea，不进 dataSource）
const tableData = computed(() => {
  return SIDE_ORDER.filter((side) => sideItemMap.value[side]).map((side) => ({
    ear: SIDE_TITLES[side] ?? side,
    key: side,
    side,
  }));
});

// 取某行某列对应的条目 def（用于单元格取值/绑定录入模型）
function cellDef(rowSide: string, colKey: string): EntryComboItem | undefined {
  return sideItemMap.value[rowSide]?.[colKey];
}

// 取某行某列的录入模型（条目缺失时返回空模型兜底，保证 v-model 安全绑定）
function cellModel(rowSide: string, colKey: string): EntryModel {
  const def = cellDef(rowSide, colKey);
  return def ? model(def) : EMPTY_MODEL;
}

// 阈值单元格只读展示值（NUMBER 条目取 valueNum）
function numberCellText(def?: EntryComboItem): string {
  if (!def) return '—';
  const v = model(def).valueNum;
  return v !== undefined && v !== null ? String(v) : '—';
}

// 判断阈值是否异常（>25dB，沿用原页面阈值标橙逻辑）
function isAbnormal(def?: EntryComboItem): boolean {
  if (!def) return false;
  const v = model(def).valueNum;
  return v !== undefined && v !== null && v > 25;
}

// 该行平均值：基于各频率 NUMBER 阈值列已填值求平均（无值记 '—'）
function avgCellText(rowSide: string): string {
  const byCol = sideItemMap.value[rowSide];
  if (!byCol) return '—';
  const values: number[] = [];
  for (const col of dynamicColumns.value) {
    // 仅参与 NUMBER 频率列（排除 TEXT 备注列与平均列自身）
    if (col.isText) continue;
    const def = byCol[col.key];
    const v = def ? model(def).valueNum : undefined;
    if (v !== undefined && v !== null) values.push(v);
  }
  if (values.length === 0) return '—';
  return (values.reduce((sum, v) => sum + v, 0) / values.length).toFixed(1);
}

// —— 保存 ——

const { mutateAsync: saveTestResults } = useSaveDoctorTestResults();
const saving = ref(false);

async function handleSave() {
  // 校验与载荷组装走共享组合式（含未绑组合/未录内容的拦截）
  const { error, items } = collectSaveItems();
  if (error || !items) {
    message.warning(error);
    return;
  }
  saving.value = true;
  try {
    await saveTestResults({
      subjectId: subjectId.value,
      comboId: comboId.value,
      lockVersion: subject.value?.lockVersion ?? 0,
      items,
    });
    message.success('保存成功');
    // 留在当前页并重新拉取本场次结果，触发录入模型回填（不跳转）
    await refetchEntry();
  } catch (error_: any) {
    // 展示后端业务文案（乐观锁冲突/换绑等需要医生看到具体原因）
    message.error(error_?.message || '保存失败，请重试');
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <div class="doctor-audiometry p-6">
    <!-- 顶部导航 -->
    <div class="mb-6 flex items-center justify-between">
      <a-button type="text" @click="router.back()">
        <Icon icon="mdi:arrow-left" class="mr-2" />
        返回
      </a-button>
      <h2 class="text-xl font-bold">听阈检测</h2>
      <div></div>
    </div>

    <!-- 受试者信息卡片 -->
    <DoctorSubjectCard
      :loading="subjectLoading"
      :not-found="subjectNotFound"
      :subject="subject"
    />

    <!-- 检测数据录入区：条目列来自本场次 PURE_TONE 测试组合，非页面硬编码 -->
    <a-card title="听阈检测结果" class="mb-6">
      <!-- 加载状态 -->
      <a-spin
        v-if="itemsLoading"
        tip="正在加载检测条目..."
        class="my-8 block"
      />

      <!-- 空态 -->
      <a-empty v-else-if="entryItems.length === 0" :description="emptyItemsText">
        <template #image>
          <Icon icon="mdi:database-off" class="text-6xl text-gray-300" />
        </template>
      </a-empty>

      <!-- 动态表格：行=左耳/右耳，列=动态条目（阈值只读 + 备注可编辑） -->
      <a-table
        v-else
        :columns="columns"
        :data-source="tableData"
        :pagination="false"
        row-key="key"
        bordered
      >
        <template #bodyCell="{ column, record }">
          <!-- 侧别列（左耳蓝/右耳红，沿用原页面视觉） -->
          <template v-if="column.dataIndex === 'ear'">
            <span
              :class="
                record.ear === '左耳'
                  ? 'font-semibold text-blue-600'
                  : 'font-semibold text-red-600'
              "
            >
              {{ record.ear }}
            </span>
          </template>
          <!-- 平均值列：该行各频率阈值求平均（只读） -->
          <template v-else-if="column.isAvg">
            <span class="font-semibold">{{ avgCellText(record.side) }}</span>
          </template>
          <!-- 备注列（TEXT 条目）：单元格内直接录入 -->
          <template v-else-if="column.isText">
            <a-textarea
              v-model:value="cellModel(record.side, column.key).valueStr"
              :maxlength="cellDef(record.side, column.key)?.item?.textMaxLen ?? 200"
              :rows="2"
              allow-clear
              placeholder="请输入"
            />
          </template>
          <!-- 阈值列（NUMBER 条目）：只读展示设备回填值 -->
          <template v-else>
            <span
              :class="{
                'font-semibold text-orange-500': isAbnormal(
                  cellDef(record.side, column.key),
                ),
              }"
            >
              {{ numberCellText(cellDef(record.side, column.key)) }}
            </span>
          </template>
        </template>
      </a-table>
    </a-card>

    <!-- 操作按钮 -->
    <div class="flex justify-end gap-4">
      <a-button @click="router.back()">取消</a-button>
      <a-button
        type="primary"
        :loading="saving"
        :disabled="entryItems.length === 0"
        @click="handleSave"
      >
        确认并提交数据
      </a-button>
    </div>
  </div>
</template>

<style scoped>
.doctor-audiometry {
  min-height: calc(100vh - 64px);
}

/* 修复按钮内 Icon 组件垂直排列问题 */
.ant-btn .iconify {
  display: inline-block !important;
  vertical-align: middle;
}
</style>
