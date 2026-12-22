<script setup lang="ts">
// 这里只接受后端预先核准的组合，不允许自行指定首管、树根或期限。
import type { BookForm } from './book-session';
import type { useBooks } from './use-books';

import { computed, reactive, ref } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button, Form, Input, Select } from 'ant-design-vue';

import { bookMessages } from './messages';

const props = defineProps<{
  session: ReturnType<typeof useBooks>['session'];
}>(); // 当前操作和候选
const { t } = useI18n({ messages: bookMessages, useScope: 'local' });
const form = reactive<BookForm>({ approvalId: '', code: '', name: '' });
const expanded = ref(false);
const invalid = ref(false);

// 用核准组合和开始时间区分同名安排。
const choices = computed(() =>
  props.session.openings.map((row) => ({
    label: `${row.orgName} · ${row.adminName} · ${t(row.purpose === 'SUMMARY' ? 'summary' : 'primary')} · ${row.from}`,
    value: row.approvalId,
  })),
);
const selected = computed(() =>
  props.session.openings.find((row) => row.approvalId === form.approvalId),
);

// 放弃申请后清空输入，不能沿用上次的请求号。
function close() {
  props.session.cancel();
  expanded.value = false;
  invalid.value = false;
  form.code = '';
  form.name = '';
  form.approvalId = '';
}

// 二次确认前允许用户返回编辑。
function back() {
  props.session.cancel();
}
</script>
<template>
  <div class="mt-6 border-t pt-5">
    <!-- 用户主动选择后才展开申请。 -->
    <Button
      v-if="!expanded"
      type="primary"
      data-testid="book-open"
      :disabled="session.busy"
      @click="expanded = true"
    >
      {{ t('open') }}
    </Button>
    <template v-else>
      <h3 class="mb-4 text-base font-semibold">
        {{ t(session.review ? 'review' : 'open') }}
      </h3>
      <!-- 核准组合决定范围，客户仅填写该账套的名称和编码。 -->
      <Form
        v-if="!session.review"
        :model="form"
        layout="vertical"
        :disabled="session.busy"
      >
        <Form.Item :label="t('approval')" name="approvalId" required>
          <!-- 仅允许选择核准记录。 -->
          <div data-testid="field-bookApproval">
            <Select
              v-model:value="form.approvalId"
              :options="choices"
              :placeholder="t('chooseApproval')"
              show-search
              option-filter-prop="label"
            />
          </div>
        </Form.Item>
        <!-- 账套资料不重复填写企业和组织资料。 -->
        <div class="grid gap-x-4 sm:grid-cols-2">
          <Form.Item
            :label="t('code')"
            name="code"
            required
            :extra="t('codeHint')"
          >
            <Input
              v-model:value="form.code"
              data-testid="book-code"
              :maxlength="64"
            />
          </Form.Item>
          <!-- 名称允许中文和其他 Unicode 文字。 -->
          <Form.Item
            :label="t('name')"
            name="name"
            required
            :extra="t('nameHint')"
          >
            <Input v-model:value="form.name" data-testid="book-name" />
          </Form.Item>
        </div>
      </Form>
      <p v-else class="mb-4 font-medium" data-testid="book-review">
        {{ session.review.name }} · {{ session.review.code }}
      </p>
      <!-- 核对组织、首管、首管核准期限和账套范围。 -->
      <dl
        v-if="selected"
        class="bg-muted/50 mb-4 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 rounded-lg p-4 text-sm"
        data-testid="book-terms"
      >
        <dt class="text-muted-foreground">{{ t('org') }}</dt>
        <dd>
          {{ selected.orgName }} ·
          {{ t(selected.includeChildren ? 'children' : 'standalone') }}
        </dd>
        <!-- 保留核准时的时区和首管期限。 -->
        <dt class="text-muted-foreground">{{ t('adminName') }}</dt>
        <dd>{{ selected.adminName }}</dd>
        <dt class="text-muted-foreground">{{ t('period') }}</dt>
        <dd class="break-all">{{ selected.from }} – {{ selected.until }}</dd>
        <dt class="text-muted-foreground">{{ t('purpose') }}</dt>
        <dd>{{ t(selected.purpose === 'SUMMARY' ? 'summary' : 'primary') }}</dd>
        <dt class="text-muted-foreground">{{ t('business') }}</dt>
        <dd>{{ t('humanResources') }}</dd>
      </dl>
      <!-- 确认后禁止自动继承原账套权限。 -->
      <Alert
        v-if="session.review"
        class="mb-3"
        :message="t('warning')"
        show-icon
        type="warning"
      />
      <!-- 表单无效时不发送请求。 -->
      <Alert
        v-if="invalid"
        class="mb-3"
        data-testid="book-invalid"
        :message="t('invalid')"
        show-icon
        type="error"
      />
      <!-- 已发送的请求不可在本页中途撤销。 -->
      <div class="flex justify-end gap-2">
        <Button
          data-testid="book-close"
          :disabled="session.busy"
          @click="close"
        >
          {{ t('cancel') }}
        </Button>
        <!-- 原始输入经检查后才展示二次确认。 -->
        <Button
          v-if="!session.review"
          type="primary"
          data-testid="book-prepare"
          @click="invalid = !session.prepare(form)"
        >
          {{ t('next') }}
        </Button>
        <!-- 用户确认后才会发送一次开账指令。 -->
        <template v-else>
          <Button
            data-testid="book-back"
            :disabled="session.busy"
            @click="back"
          >
            {{ t('back') }}
          </Button>
          <!-- 沿用原请求号提交。 -->
          <Button
            type="primary"
            data-testid="book-confirm"
            :loading="session.busy"
            @click="session.confirm()"
          >
            {{ t('confirm') }}
          </Button>
        </template>
      </div>
    </template>
  </div>
</template>
