<script setup lang="ts">
// 沿用 Holo 13292f8c opm/user/list/user-drawer 的账号字段及三类可搜索多选。
// 当前登录上下文提供候选，抽屉不接受外部企业编号。
import type { DirectoryOptions, Row } from '#/views/app/directory/model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Form, Input, Select, TreeSelect } from 'ant-design-vue';

import { OsNotice } from '#/components/os';
// 组织树与组织页使用同一候选结构。
import { orgTree } from '#/views/app/opm/org_unit/options';

import AgentTokens from './agent-tokens.vue';
import FeishuLink from './feishu-link.vue';
import { messages } from './messages';
import MyEntryIssue from './my-entry-issue.vue';
import PasswordReset from './password-reset.vue';
import {
  assignedOutsideOrg,
  automaticPrimary,
  bookPositions,
  hiddenIds,
  linkOptions,
  selectPositions,
  validLogin,
  validNotes,
  validPassword,
  validPrimary,
} from './user-fields';

const props = defineProps<{
  books?: boolean; // 选账模式维护账号主岗、兼岗与备注
  freshIdentity?: boolean; // 新身份使用单独的通用角色选择
  managedRoles?: number[]; // 当前账套的业务分配只在业务范围中办理
  options: DirectoryOptions; // 本次授权候选
  roleReadonly?: boolean; // 无双向维护资格时保留已选角色
  scoped?: boolean; // 只看得到本人获准的组织，系统管理员不受限
  self?: boolean; // 正在编辑的就是当前登录人
  statusHint?: string; // 工作台通过业务操作办理状态变更
}>();
// 候选不可见时保持原有关系，禁止自动清空。
const model = defineModel<Row>({ required: true });
const { t } = useI18n({ useScope: 'local', messages });
const organizations = computed(() => orgTree(props.options.org));
// 别人的联系方式服务端不给，也不能改。新建时照常填写。
const contactVisible = computed(
  () => !props.scoped || props.self || !model.value.id,
);
// 看不到的归属不放进控件，改动时原样带回去。
const hiddenOrgs = computed(() =>
  hiddenIds(props.options.org, model.value.orgUnitIds),
);
const orgSelection = computed({
  get: () =>
    model.value.orgUnitIds?.filter((id) => !hiddenOrgs.value.includes(id)),
  set: (ids: number[] = []) => {
    model.value.orgUnitIds = [...ids, ...hiddenOrgs.value];
  },
});
const hiddenPositions = computed(() =>
  hiddenIds(props.options.position, model.value.positionIds),
);
const primaryHidden = computed(() =>
  hiddenPositions.value.includes(model.value.primaryPositionId ?? 0),
);
// 不选组织的账号建完以后，建的人自己也看不到。
const orgRules = computed(() =>
  props.scoped && !model.value.id
    ? [{ required: true, type: 'array' as const, message: t('orgRequired') }]
    : [],
);
// 通用选择器只编辑未由账套管理的角色，原有业务投影保持不变。
const managed = computed(() => new Set(props.books ? props.managedRoles : []));
const roleSelection = computed({
  get: () => model.value.roleIds?.filter((id) => !managed.value.has(id)),
  set: (ids: number[]) => {
    const keep =
      model.value.roleIds?.filter((id) => managed.value.has(id)) ?? [];
    model.value.roleIds = [...ids, ...keep];
  },
});
const roles = computed(() =>
  linkOptions(props.options.role, roleSelection.value).filter(
    ({ value }) => !managed.value.has(value),
  ),
);
// 只有获准、启用且属于所选组织的岗位可作为新增候选或主岗。
const book = computed(() => bookPositions(props.options.position, model.value));
const positions = computed(() =>
  props.books
    ? book.value.options
    : linkOptions(
        props.options.position,
        model.value.positionIds,
        model.value.orgUnitIds ?? [],
      ),
);

// 组织切换暂时隐藏不匹配项，保留原关系直到经办人明确移除。
const positionSelection = computed({
  get: () =>
    props.books ? book.value.current : (model.value.positionIds ?? []),
  set: (ids: number[]) => {
    if (props.books)
      model.value = selectPositions(model.value, [
        ...ids,
        ...book.value.retained,
      ]);
    else model.value.positionIds = ids;
  },
});

// 仅移除列出的失配岗，不改不可见关系。
function clearOutside() {
  const keep =
    model.value.positionIds?.filter((id) => !book.value.rejected.has(id)) ?? [];
  model.value = selectPositions(model.value, keep);
}

// 选择岗位时强制指定唯一主岗，取消所有岗位后无需提供主岗。
function checkPrimary() {
  if (
    !validPrimary(model.value) &&
    !automaticPrimary(model.value, hiddenPositions.value)
  )
    return Promise.reject(new Error(t('choosePrimary')));
  return Promise.resolve();
}

// 与服务端用户说明字段保持相同的存储上限。
function checkNotes() {
  if (!validNotes(model.value.description))
    return Promise.reject(new Error(t('notesLength')));
  return Promise.resolve();
}

// 无组织时不展示无关的岗位。
const positionHint = computed(() => {
  if (!model.value.orgUnitIds?.length) return t('firstOrg');
  return positions.value.length > 0 ? t('pick') : t('empty');
});

// 表单统一使用服务端启停枚举。
const statuses = computed(() => [
  { value: 'NORMAL', label: t('normal') },
  { value: 'DISABLED', label: t('disabled') },
]);
const required = computed(() => ({
  required: true,
  whitespace: true,
  message: t('required'),
}));
// 岗位与角色按显示名称和编码搜索。
const multi = computed(() => ({
  mode: 'multiple' as const,
  allowClear: true,
  showSearch: true,
  optionFilterProp: 'label',
  placeholder: t('pick'),
}));

// 表单错误只展示提示，不拼接任何凭据信息。
function checkLogin() {
  if (!validLogin(model.value.username ?? ''))
    return Promise.reject(new Error(t('invalidLogin')));
  return Promise.resolve();
}

// 初始口令仅在开户时校验。
function checkPassword() {
  if (!validPassword(model.value.password ?? ''))
    return Promise.reject(new Error(t('passwordHint')));
  return Promise.resolve();
}

// 变更组织时保留原有岗位并提示归属问题，需经用户选择后才可删除。
function checkPositions() {
  const draft = model.value;
  if (props.books && book.value.outside.length > 0)
    return Promise.reject(new Error(t('mismatch')));
  if (
    assignedOutsideOrg(
      props.options.position,
      draft.positionIds,
      draft.orgUnitIds,
    )
  )
    return Promise.reject(new Error(t('outside')));
  return Promise.resolve();
}
</script>

<!-- 基本资料与关联关系分区编辑。 -->
<template>
  <!-- 既有账号在当前获权的用户编辑区办理激活。 -->
  <MyEntryIssue v-if="books && model.id" :key="model.id" :user-id="model.id" />
  <PasswordReset
    v-if="books && model.id"
    :key="model.id"
    :status="model.status"
    :user-id="model.id"
  />
  <!-- 换一个账号就重新读取，不沿用上一个人的状态。 -->
  <FeishuLink v-if="model.id" :key="model.id" :user-id="model.id" />
  <AgentTokens v-if="model.id" :key="model.id" :user-id="model.id" />
  <h3 class="account-section">{{ t('profile') }}</h3>
  <div class="grid grid-cols-1 gap-x-4 sm:grid-cols-2">
    <!-- 登录名仅可在开户时设置。 -->
    <Form.Item
      :label="t('username')"
      name="username"
      :rules="[required, { validator: checkLogin }]"
    >
      <div data-testid="field-username">
        <Input
          v-model:value="model.username"
          :disabled="Boolean(model.id)"
          autocomplete="off"
        />
      </div>
    </Form.Item>
    <!-- 姓名可以独立变更。 -->
    <Form.Item
      :label="t('realname')"
      name="realname"
      :rules="[
        required,
        { pattern: /^\S(?:.*\S)?$/u, message: t('invalidName') },
      ]"
    >
      <div data-testid="field-realname">
        <Input v-model:value="model.realname" :maxlength="64" />
      </div>
    </Form.Item>
    <!-- 编辑不回显初始密码。 -->
    <Form.Item
      v-if="!model.id"
      :label="t('password')"
      name="password"
      :rules="[required, { validator: checkPassword }]"
    >
      <div data-testid="field-password">
        <Input.Password
          v-model:value="model.password"
          autocomplete="new-password"
          :placeholder="t('passwordHint')"
        />
      </div>
    </Form.Item>
    <!-- 禁止在此停用受保护身份。 -->
    <Form.Item
      :label="t('status')"
      name="status"
      :rules="[required]"
      :extra="statusHint"
    >
      <div data-testid="field-status">
        <Select
          v-model:value="model.status"
          :disabled="model.protected || Boolean(statusHint)"
          :options="statuses"
        />
      </div>
    </Form.Item>
    <!-- 联系方式允许留空。别人的不显示，也不用星号代替。 -->
    <Form.Item v-if="contactVisible" :label="t('phone')" name="phone">
      <div data-testid="field-phone">
        <Input v-model:value="model.phone" type="tel" :maxlength="255" />
      </div>
    </Form.Item>
    <Form.Item
      v-if="contactVisible"
      :label="t('email')"
      name="email"
      :rules="[{ type: 'email', message: t('invalidEmail') }]"
    >
      <div data-testid="field-email">
        <Input v-model:value="model.email" :maxlength="320" />
      </div>
    </Form.Item>
  </div>
  <p v-if="!contactVisible" class="account-note" data-testid="contact-hidden">
    {{ t('contactHidden') }}
  </p>
  <Form.Item
    v-if="books"
    :label="t('notes')"
    name="description"
    :rules="[{ validator: checkNotes }]"
  >
    <div data-testid="field-description">
      <Input.TextArea
        v-model:value="model.description"
        :maxlength="1023"
        :rows="2"
      />
    </div>
  </Form.Item>
  <!-- 组织树保留上下级，父子节点可以单独勾选。 -->
  <h3 class="account-section account-next">{{ t('relations') }}</h3>
  <p v-if="books" class="account-note">
    {{ t('accountOnly') }}
  </p>
  <Form.Item :label="t('organizations')" name="orgUnitIds" :rules="orgRules">
    <div data-testid="field-orgUnitIds">
      <!-- 搜索树节点时匹配名称和编码。 -->
      <TreeSelect
        v-model:value="orgSelection"
        :tree-data="organizations"
        :show-checked-strategy="TreeSelect.SHOW_ALL"
        :disabled="organizations.length === 0"
        :placeholder="organizations.length > 0 ? t('pick') : t('empty')"
        tree-node-filter-prop="title"
        multiple
        allow-clear
        show-search
        tree-default-expand-all
      />
    </div>
    <p
      v-if="hiddenOrgs.length > 0"
      class="account-note account-hidden"
      data-testid="hidden-orgs"
    >
      {{ t('hiddenOrgs', { n: hiddenOrgs.length }) }}
    </p>
  </Form.Item>
  <!-- 岗位仅从已选组织中提供。 -->
  <Form.Item
    :label="t('positions')"
    name="positionIds"
    :rules="[{ validator: checkPositions }]"
  >
    <div data-testid="field-positionIds">
      <Select
        v-model:value="positionSelection"
        v-bind="multi"
        :options="positions"
        :disabled="positions.length === 0"
        :placeholder="positionHint"
      />
    </div>
    <p
      v-if="hiddenPositions.length > 0"
      class="account-note account-hidden"
      data-testid="hidden-positions"
    >
      {{ t('hiddenPositions', { n: hiddenPositions.length }) }}
    </p>
  </Form.Item>
  <template v-if="books">
    <!-- 换了组织后原岗位对不上，列出来由经办人决定是否移除。 -->
    <OsNotice
      v-if="book.outside.length > 0"
      class="account-outside"
      kind="warn"
    >
      <p>{{ t('mismatch') }}</p>
      <p>{{ book.outside.join('、') }}</p>
      <template #action>
        <Button
          size="small"
          data-testid="clear-outside-positions"
          @click="clearOutside"
        >
          {{ t('clearOutside') }}
        </Button>
      </template>
    </OsNotice>
    <Form.Item
      :label="t('primary')"
      name="primaryPositionId"
      :required="book.primary.length > 0"
      :rules="[{ validator: checkPrimary }]"
    >
      <div data-testid="field-primaryPositionId">
        <Select
          :value="
            book.current.includes(model.primaryPositionId ?? 0)
              ? model.primaryPositionId
              : undefined
          "
          :options="book.primary"
          :disabled="book.primary.length === 0 || (scoped && primaryHidden)"
          :placeholder="t('choosePrimary')"
          @update:value="(value) => (model.primaryPositionId = Number(value))"
        />
      </div>
      <p
        v-if="primaryHidden"
        class="account-note account-hidden"
        data-testid="hidden-primary"
      >
        {{ t('hiddenPrimary') }}{{ scoped ? ` ${t('primaryAdmin')}` : '' }}
      </p>
      <p
        v-if="model.primaryPositionId && book.secondary.length > 0"
        data-testid="secondary-positions"
        class="account-note account-secondary"
      >
        {{ t('secondary') }} · {{ book.secondary.join('、') }}
      </p>
    </Form.Item>
  </template>
  <!-- 角色从当前授权候选中选取，不按角色名称限定数量。 -->
  <Form.Item
    v-if="!freshIdentity"
    :label="t(books ? 'generalRoles' : 'roles')"
    name="roleIds"
    :extra="model.protected ? t('protectedNote') : undefined"
  >
    <!-- 受保护身份保留原有关联。 -->
    <div data-testid="field-roleIds">
      <Select
        v-model:value="roleSelection"
        v-bind="multi"
        :disabled="model.protected || roleReadonly || roles.length === 0"
        :options="roles"
        :placeholder="roles.length > 0 ? t('pick') : t('empty')"
      />
    </div>
  </Form.Item>
</template>
<style scoped>
.account-section {
  margin: 0 0 var(--os-s3);
  font-weight: var(--os-w-bold);
}

/* 关联关系另起一段。 */
.account-next {
  padding-top: var(--os-s4);
  border-top: var(--os-bw) solid var(--os-line);
}

.account-note {
  margin: 0 0 var(--os-s4);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.account-hidden,
.account-secondary {
  margin: var(--os-s2) 0 0;
}

.account-outside {
  margin-bottom: var(--os-s4);

  & p {
    margin: 0;
  }
}
</style>
