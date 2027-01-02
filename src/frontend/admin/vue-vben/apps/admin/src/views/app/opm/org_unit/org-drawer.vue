<script lang="ts" setup>
// 改自 Holo 13292f8c 的 opm/org_unit/org-drawer.vue，沿用层级、负责人及法人登记字段。
import type { DirectoryOptions, Row } from '#/views/app/directory/model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

// 复用项目现有表单组件。
import { Form, Input, Select, Switch, TreeSelect } from 'ant-design-vue';

import { OsNotice } from '#/components/os';

import DirectoryFields from './directory-fields.vue';
import { messages } from './locales';
import { leaderOptions, orgTree, orgTypes } from './options';

const props = defineProps<{
  /** 核准根只能编辑共同资料，不能改变目录身份。 */
  locked?: boolean;
  /** 组织与用户的已授权候选。 */
  options: DirectoryOptions;
  /** 账套模式下所有非根节点必须选上级。 */
  parentRequired?: boolean;
}>();
// 当前账号可读的关联候选由目录页统一加载。
const model = defineModel<Row>({ required: true });
const { t } = useI18n({ messages, useScope: 'local' });

// 上级不含当前组织、下级或停用分支，负责人按账号状态过滤。
const parents = computed(() => orgTree(props.options.org, model.value.id));
const leaders = computed(() => leaderOptions(props.options.user));
// 旧目录保留顶层选项。下级需选择有效上级，根仅显示身份说明。
const parentHint = computed(() => {
  if (props.locked) return t('root');
  return props.parentRequired ? t('parentRequired') : t('parentHint');
});
</script>

<template>
  <OsNotice v-if="locked" class="org-root" data-testid="org-root-hint">
    {{ t('rootHint') }}
  </OsNotice>
  <DirectoryFields
    v-model="model"
    resource="org"
    :types="orgTypes"
    :locked="locked"
  >
    <!-- 仅旧目录允许清空上级。零值也不能通过下级必填校验。 -->
    <Form.Item
      :label="t('parent')"
      name="parentId"
      :rules="
        parentRequired
          ? [
              {
                type: 'number',
                min: 1,
                required: true,
                message: t('parentRequired'),
              },
            ]
          : []
      "
    >
      <div data-testid="field-parentId">
        <TreeSelect
          :value="model.parentId || undefined"
          :tree-data="parents"
          :placeholder="parentHint"
          :disabled="locked || undefined"
          :allow-clear="!locked && !parentRequired"
          show-search
          tree-default-expand-all
          tree-node-filter-prop="title"
          @update:value="model.parentId = Number($event || 0)"
        />
      </div>
    </Form.Item>
    <!-- 可以按姓名或登录名检索，不可见候选不会补充到列表 -->
    <Form.Item :label="t('leader')" name="leaderId">
      <div data-testid="field-leaderId">
        <Select
          :value="model.leaderId || undefined"
          :options="leaders"
          :disabled="leaders.length === 0 && !model.leaderId"
          :placeholder="leaders.length > 0 ? t('leaderHint') : t('empty')"
          option-filter-prop="label"
          allow-clear
          show-search
          @update:value="model.leaderId = Number($event || 0)"
        />
      </div>
    </Form.Item>
    <!-- 法人属性与组织类型分别记录 -->
    <template #extra>
      <Form.Item :label="t('isLegalEntity')" name="isLegalEntity">
        <div data-testid="field-isLegalEntity">
          <Switch v-model:checked="model.isLegalEntity" />
        </div>
      </Form.Item>
    </template>
  </DirectoryFields>

  <!-- 登记与联系信息均为可选项 -->
  <h3 class="org-section">{{ t('companyInfo') }}</h3>
  <div class="grid grid-cols-1 gap-x-4 sm:grid-cols-2">
    <Form.Item :label="t('registrationNumber')" name="registrationNumber">
      <div data-testid="field-registrationNumber">
        <Input
          v-model:value="model.registrationNumber"
          :maxlength="255"
          allow-clear
        />
      </div>
    </Form.Item>
    <!-- 纳税人识别号与注册登记号分开录入 -->
    <Form.Item :label="t('taxId')" name="taxId">
      <div data-testid="field-taxId">
        <Input v-model:value="model.taxId" :maxlength="255" allow-clear />
      </div>
    </Form.Item>
    <Form.Item :label="t('phone')" name="phone">
      <!-- 联系电话可包含区号和分机 -->
      <div data-testid="field-phone">
        <Input
          v-model:value="model.phone"
          type="tel"
          :maxlength="255"
          allow-clear
        />
      </div>
    </Form.Item>
    <Form.Item
      :label="t('email')"
      name="email"
      :rules="[{ type: 'email', message: t('emailError') }]"
    >
      <!-- 可选邮箱只对已填写的值校验格式 -->
      <div data-testid="field-email">
        <Input
          v-model:value="model.email"
          type="email"
          :maxlength="255"
          allow-clear
        />
      </div>
    </Form.Item>
  </div>
  <!-- 地址单独占一行 -->
  <Form.Item :label="t('address')" name="address">
    <div data-testid="field-address">
      <Input v-model:value="model.address" :maxlength="255" allow-clear />
    </div>
  </Form.Item>
</template>
<style scoped>
.org-root {
  margin-bottom: var(--os-s4);
}

/* 登记和联系方式另起一段。 */
.org-section {
  padding-top: var(--os-s4);
  margin: 0 0 var(--os-s3);
  font-weight: var(--os-w-bold);
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
