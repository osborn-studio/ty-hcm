<script lang="ts" setup>
import { ref, computed } from 'vue';
import { useVbenDrawer } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import {
  fetchListActivityStores, fetchListStores, PaginationQuery,
  useAddActivityStores, useRemoveActivityStore,
} from '#/api';

const activityId = ref(0);
const activityStatus = ref('');
const stores = ref<any[]>([]);                 // 已关联门店
const storeOptions = ref<{ label: string; value: number }[]>([]);  // 可选门店（启用）
const selectedStoreId = ref<number | undefined>();  // 当前选中待添加门店
const loading = ref(false);

const { mutateAsync: addStores } = useAddActivityStores();
const { mutateAsync: removeStore } = useRemoveActivityStore();

// 仅草稿态可移除（ACT-R30）
const canRemove = computed(() => activityStatus.value === 'DRAFT');

// 下拉可选项：排除已关联门店，避免重复添加触发后端唯一性报错
const availableOptions = computed(() => {
  const added = new Set(stores.value.map((s: any) => s.storeId));
  return storeOptions.value.filter((o) => !added.has(o.value));
});

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    const data = drawerApi.getData<{ activityId: number; status: string }>();
    activityId.value = data?.activityId ?? 0;
    activityStatus.value = data?.status ?? '';
    selectedStoreId.value = undefined;
    loadStores();
    loadStoreOptions();
  },
});

async function loadStores() {
  loading.value = true;
  try {
    // 命令式拉取（useListActivityStores 是 useQuery hook，只能在 setup 内用）
    const result = await fetchListActivityStores({ id: activityId.value });
    stores.value = (result as any)?.items ?? [];
  } catch (e) {
    notification.error({ message: (e as any)?.message || '加载失败' });
  } finally {
    loading.value = false;
  }
}

// 拉取可选门店（仅启用）供下拉模糊搜索，失败不阻断已关联列表展示
async function loadStoreOptions() {
  try {
    const result = await fetchListStores(
      new PaginationQuery({
        paging: { page: 1, pageSize: 999 },
        formValues: { status: 'ENABLED' },
      }),
    );
    storeOptions.value = (result as any)?.items?.map((s: any) => ({
      label: `${s.name}（${s.code ?? s.id}）`,
      value: s.id,
    })) ?? [];
  } catch {
    storeOptions.value = [];
  }
}

// 下拉模糊匹配：名称/编码包含输入子串（忽略大小写）
function filterStoreOption(input: string, option: any) {
  return String(option?.label ?? '')
    .toLowerCase()
    .includes((input ?? '').toLowerCase());
}

async function handleAdd() {
  if (!selectedStoreId.value) return;
  try {
    await addStores({ id: activityId.value, storeIds: [selectedStoreId.value] });
    notification.success({ message: '添加成功' });
    selectedStoreId.value = undefined;
    await loadStores();
  } catch (e) {
    notification.error({ message: (e as any)?.message || '添加失败' });
  }
}

async function handleRemove(storeId: number) {
  try {
    await removeStore({ id: activityId.value, storeId });
    notification.success({ message: '移除成功' });
    await loadStores();
  } catch (e) {
    notification.error({ message: (e as any)?.message || '移除失败' });
  }
}
</script>

<template>
  <Drawer title="协办门店管理" class="w-[640px]" :footer="false">
    <div class="mb-4 flex gap-2">
      <a-select
        v-model:value="selectedStoreId"
        :options="availableOptions"
        :filter-option="filterStoreOption"
        show-search
        allow-clear
        placeholder="搜索门店名称 / 编码"
        style="flex:1"
      />
      <a-button type="primary" :disabled="!selectedStoreId" @click="handleAdd">添加</a-button>
    </div>
    <a-table :data-source="stores" :loading="loading" row-key="storeId" size="small" :pagination="false">
      <a-table-column title="门店ID" data-index="storeId" :width="80" />
      <a-table-column title="门店名称" data-index="storeName" />
      <a-table-column title="编码" data-index="storeCode" :width="100" />
      <a-table-column title="状态" data-index="storeStatus" :width="80">
        <template #default="{ text }">
          <a-tag :color="text === 'ENABLED' ? 'green' : 'default'">{{ text === 'ENABLED' ? '启用' : '停用' }}</a-tag>
        </template>
      </a-table-column>
      <a-table-column title="操作" :width="80" v-if="canRemove">
        <template #default="{ record }">
          <a-popconfirm title="确认移除？" @confirm="handleRemove(record.storeId)">
            <a-button danger size="small" type="link">移除</a-button>
          </a-popconfirm>
        </template>
      </a-table-column>
    </a-table>
    <div v-if="!canRemove" class="mt-2 text-gray-400 text-xs">活动发布后协办门店仅可新增，不可移除</div>
  </Drawer>
</template>
