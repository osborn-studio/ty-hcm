<script lang="ts" setup>
// Holo 的组织、岗位抽屉共用基础字段，权限、版本和保存由目录页统一管理。
import type { Row } from '#/views/app/directory/model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Form, Input, InputNumber, Select } from 'ant-design-vue';

import { messages } from './locales';
import { statusOptions } from './options';

const props = defineProps<{
  /** 仅企业根的编码、类型和状态受保护，名称依旧可编辑。 */
  locked?: boolean;
  /** 区分组织与岗位的字段文案。 */
  resource: 'org' | 'position';
  /** 当前模型的类型清单。 */
  types: { value: string }[];
}>();
// 只修改父抽屉的当前草稿，取消操作不会写回表格。
const model = defineModel<Row>({ required: true });
const { t } = useI18n({ messages, useScope: 'local' });

// 名称与编码不允许只填写空格。
const name = computed(() => t(`${props.resource}Name`));
const code = computed(() => t(`${props.resource}Code`));
const type = computed(() => t(`${props.resource}Type`));

// 枚举文案跟随工作台语言变化，提交时沿用 Holo 的值。
function translated({ value }: { value: string }) {
  return { label: t(`kind.${value}`), value };
}
const typeOptions = computed(() => props.types.map((item) => translated(item)));
const statuses = computed(() => statusOptions.map((item) => translated(item)));

// 必填文本规则与目录后端去空格校验保持一致。
function required(field: string) {
  return [
    { message: t('required', { field }), required: true, whitespace: true },
  ];
}
</script>

<template>
  <div class="grid grid-cols-1 gap-x-4 sm:grid-cols-2">
    <!-- 名称与编码 -->
    <Form.Item :label="name" name="name" :rules="required(name)">
      <div data-testid="field-name">
        <Input v-model:value="model.name" :maxlength="255" allow-clear />
      </div>
    </Form.Item>
    <Form.Item :label="code" name="code" :rules="required(code)">
      <div data-testid="field-code">
        <Input
          v-model:value="model.code"
          :disabled="locked || undefined"
          :maxlength="255"
          :allow-clear="!locked"
        />
      </div>
    </Form.Item>

    <!-- 类型与状态复用同一组协议值 -->
    <Form.Item
      :label="type"
      name="type"
      :rules="[{ required: true, message: t('select', { field: type }) }]"
    >
      <div data-testid="field-type">
        <Select
          v-model:value="model.type"
          :disabled="locked || undefined"
          :options="typeOptions"
          option-filter-prop="label"
          show-search
        />
      </div>
    </Form.Item>
    <!-- 启停操作由服务端校验引用关系 -->
    <Form.Item
      :label="t('status')"
      name="status"
      :rules="[
        { required: true, message: t('select', { field: t('status') }) },
      ]"
    >
      <div data-testid="field-status">
        <Select
          v-model:value="model.status"
          :disabled="locked || undefined"
          :options="statuses"
        />
      </div>
    </Form.Item>

    <!-- 各个抽屉分别提供关联字段和编制或法人属性 -->
    <slot></slot>
    <Form.Item
      :label="t('sortOrder')"
      name="sortOrder"
      :rules="[
        { required: true, message: t('required', { field: t('sortOrder') }) },
      ]"
    >
      <!-- 排序与协议中的无符号整数范围一致 -->
      <div data-testid="field-sortOrder">
        <InputNumber
          v-model:value="model.sortOrder"
          class="w-full"
          :min="0"
          :max="4_294_967_295"
          :precision="0"
        />
      </div>
    </Form.Item>
    <slot name="extra"></slot>
  </div>
  <!-- 描述为可独立清空的可选字段 -->
  <Form.Item :label="t('description')" name="description">
    <div data-testid="field-description">
      <Input.TextArea
        v-model:value="model.description"
        :maxlength="255"
        :rows="2"
        allow-clear
      />
    </div>
  </Form.Item>
</template>
