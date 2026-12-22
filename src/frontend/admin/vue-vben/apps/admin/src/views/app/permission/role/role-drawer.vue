<script setup lang="ts">
// 复用 Holo 13292f8c permission/role/role-drawer 字段、权限树和数值编号回写。
// 目录页负责取数与提交，本组件只编辑当前草稿。
import type { DirectoryOptions, Row } from '#/views/app/directory/model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

// 每个动作节点使用独立的勾选控件。
import {
  Checkbox,
  Form,
  Input,
  InputNumber,
  Select,
  Tree,
} from 'ant-design-vue';

import { messages } from './messages';
import { permissionTree, togglePermission } from './role-permissions';

const props = defineProps<{
  options: DirectoryOptions;
  permissionsOnly?: boolean;
}>();
// 预设角色的保护状态只从目录接口读取。
const model = defineModel<Row>({ required: true });
const { t } = useI18n({ useScope: 'local', messages });
const tree = computed(() => permissionTree(props.options.permission));
const required = computed(() => ({
  required: true,
  whitespace: true,
  message: t('required'),
}));
const statuses = computed(() => [
  { value: 'ON', label: t('on') },
  { value: 'OFF', label: t('off') },
]);

// 保留本次没有操作的其他分支，禁止直接改写父组件返回的目录记录。
function toggle(id: number) {
  if (model.value.protected) return;
  model.value.permissionIds = togglePermission(
    tree.value,
    model.value.permissionIds ?? [],
    id,
  );
}
</script>

<template>
  <h3 v-if="permissionsOnly" class="mb-4 font-semibold">
    {{ model.name }}
  </h3>
  <div v-else class="grid grid-cols-1 gap-x-4 sm:grid-cols-2">
    <!-- 角色的业务名称和稳定编码。 -->
    <Form.Item
      name="name"
      :label="t('name')"
      :rules="[
        required,
        { pattern: /^\S(?:.*\S)?$/u, message: t('invalidName') },
      ]"
    >
      <div data-testid="field-name">
        <Input v-model:value="model.name" :maxlength="64" />
      </div>
    </Form.Item>
    <!-- 平台和人事的预留编码不能用作企业角色编码。 -->
    <Form.Item
      name="code"
      :label="t('code')"
      :rules="[
        required,
        { pattern: /^(?!platform:|hcm:)[!-~]+$/iu, message: t('invalidCode') },
      ]"
    >
      <div data-testid="field-code">
        <Input v-model:value="model.code" :maxlength="128" />
      </div>
    </Form.Item>
    <!-- 启停与排序分别修改，均保持服务端值类型。 -->
    <Form.Item name="status" :label="t('status')" :rules="[required]">
      <div data-testid="field-status">
        <Select v-model:value="model.status" :options="statuses" />
      </div>
    </Form.Item>
    <!-- 顺序使用服务端的无符号整数范围。 -->
    <Form.Item name="sortOrder" :label="t('sortOrder')">
      <div data-testid="field-sortOrder">
        <InputNumber
          v-model:value="model.sortOrder"
          class="!w-full"
          :precision="0"
          :min="0"
          :max="4294967295"
        />
      </div>
    </Form.Item>
  </div>
  <!-- 角色说明不参与授权。 -->
  <Form.Item
    v-if="!permissionsOnly"
    name="description"
    :label="t('description')"
  >
    <div data-testid="field-description">
      <Input.TextArea
        v-model:value="model.description"
        :placeholder="t('descriptionHint')"
        :rows="2"
        :maxlength="1023"
      />
    </div>
  </Form.Item>
  <!-- 成员数量按当前可见范围展示。 -->
  <section data-testid="field-permissionIds" :aria-label="t('permissions')">
    <div class="mb-1 flex items-center justify-between">
      <h3 class="text-sm font-medium">{{ t('permissions') }}</h3>
      <div v-if="model.memberIds?.length" class="text-muted-foreground text-xs">
        {{ t('affected', { count: model.memberIds.length }) }}
      </div>
    </div>
    <p class="text-muted-foreground mb-3 text-xs">{{ t('hint') }}</p>
    <!-- 各节点独立勾选，受控选项可原样回显仅查看的角色。 -->
    <Tree
      v-if="tree.length > 0"
      :tree-data="tree"
      :selectable="false"
      default-expand-all
      class="rounded-lg border p-3"
    >
      <!-- 节点显示名称，保存时仅使用编号。 -->
      <template #title="{ code, key, title }">
        <Checkbox
          :checked="model.permissionIds?.includes(key)"
          :disabled="model.protected"
          @change="toggle(key)"
        >
          <span :data-testid="`permission-${code}`">{{ title }}</span>
        </Checkbox>
      </template>
    </Tree>
    <p v-else class="text-muted-foreground">{{ t('empty') }}</p>
  </section>
</template>
