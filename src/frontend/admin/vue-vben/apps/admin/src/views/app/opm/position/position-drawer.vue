<script lang="ts" setup>
// 改自 Holo 13292f8c 的 opm/position/position-drawer.vue，沿用所属组织与编制人数。
import type { DirectoryOptions, Row } from '#/views/app/directory/model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Form, InputNumber, TreeSelect } from 'ant-design-vue';

import DirectoryFields from '../org_unit/directory-fields.vue';
import { messages } from '../org_unit/locales';
import { orgTree } from '../org_unit/options';
import { placementRules, positionTypes } from './options';

const props = defineProps<{
  /** 候选与组织页同源。 */
  options: DirectoryOptions;
}>();
// 仅绑定当前编辑草稿，不维护独立的组织目录。
const model = defineModel<Row>({ required: true });
const { t } = useI18n({ messages, useScope: 'local' });

// 按组织层级选取岗位归属。
const organizations = computed(() => orgTree(props.options.org));
const placement = computed(() =>
  placementRules(model.value.id, organizations.value.length),
);
// 区分空候选与尚未选择组织。
const hint = computed(() =>
  placement.value.disabled ? t('empty') : t('select', { field: t('orgUnit') }),
);
</script>

<template>
  <DirectoryFields v-model="model" resource="position" :types="positionTypes">
    <!-- 岗位必须属于一个组织 -->
    <Form.Item
      class="sm:col-span-2"
      :label="t('orgUnit')"
      name="orgUnitId"
      :rules="[
        {
          required: placement.required,
          message: t('select', { field: t('orgUnit') }),
        },
      ]"
    >
      <!-- 复用组织树的检索名称与层级 -->
      <div data-testid="field-orgUnitId">
        <TreeSelect
          v-model:value="model.orgUnitId"
          :tree-data="organizations"
          :disabled="placement.disabled"
          :placeholder="hint"
          show-search
          tree-default-expand-all
          tree-node-filter-prop="title"
        />
      </div>
    </Form.Item>
    <!-- 编制为非负整数，允许明确录入零 -->
    <Form.Item
      :label="t('headcount')"
      name="headcount"
      :rules="[
        { required: true, message: t('required', { field: t('headcount') }) },
      ]"
    >
      <!-- 编制人数与服务端字段上限一致 -->
      <div data-testid="field-headcount">
        <InputNumber
          v-model:value="model.headcount"
          class="w-full"
          :min="0"
          :max="4_294_967_295"
          :precision="0"
        />
      </div>
    </Form.Item>
  </DirectoryFields>
</template>
