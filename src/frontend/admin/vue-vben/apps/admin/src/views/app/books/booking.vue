<script setup lang="ts">
// 这里只接受后端预先核准的组合，不允许自行指定首管、树根或期限。
import type { BookForm } from './book-session';
import type { useBooks } from './use-books';

import { computed, nextTick, reactive, ref, watch } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Form, Input, Select } from 'ant-design-vue';

import { OsCard, OsFacts, OsNotice } from '#/components/os';
import MomentText from '#/views/hcm/allocations/moment-text.vue';
import { momentText } from '#/views/hcm/allocations/show';

import { bookMessages } from './messages';

const props = defineProps<{
  session: ReturnType<typeof useBooks>['session'];
}>(); // 当前操作和候选
const { t } = useI18n({ messages: bookMessages, useScope: 'local' });
const form = reactive<BookForm>({ approvalId: '', code: '', name: '' });
const expanded = ref(false);
const invalid = ref(false);
const checking = ref<HTMLElement>(); // 核对区，换步后把焦点带过来

// 用核准组合和开始时间区分同名安排。
const choices = computed(() =>
  props.session.openings.map((row) => ({
    label: `${row.orgName} · ${row.adminName} · ${t(row.purpose === 'SUMMARY' ? 'summary' : 'primary')} · ${momentText(row.from)}`,
    value: row.approvalId,
  })),
);
const selected = computed(() =>
  props.session.openings.find((row) => row.approvalId === form.approvalId),
);

// 核对时先看清这个账套叫什么。
const named = computed(() => [
  { key: 'name', label: t('name'), value: props.session.review?.name },
  { key: 'code', label: t('code'), value: props.session.review?.code },
]);

// 组织、首管、首管期限和账套范围都取核准原值，不改写。
const terms = computed(() => {
  const row = selected.value;
  if (!row) return [];
  const scope = t(row.includeChildren ? 'children' : 'standalone');
  const purpose = t(row.purpose === 'SUMMARY' ? 'summary' : 'primary');
  return [
    { key: 'org', label: t('org'), value: `${row.orgName} · ${scope}` },
    { key: 'adminName', label: t('adminName'), value: row.adminName },
    { key: 'period', label: t('period') },
    { key: 'purpose', label: t('purpose'), value: purpose },
    { key: 'business', label: t('business'), value: t('humanResources') },
  ];
});

// 换到核对页时原按钮已不在，焦点移到核对内容上。
watch(
  () => Boolean(props.session.review),
  async (open) => {
    if (!open) return;
    await nextTick();
    checking.value?.focus();
  },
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
  <OsCard :title="t(session.review ? 'review' : 'open')">
    <!-- 用户主动选择后才展开申请。 -->
    <div v-if="!expanded" class="booking">
      <p>{{ $t('osAccess.books.openHint') }}</p>
      <Button
        type="primary"
        data-testid="book-open"
        :disabled="session.busy"
        @click="expanded = true"
      >
        {{ t('open') }}
      </Button>
    </div>
    <div v-else class="booking">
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
              :value="form.approvalId || undefined"
              :aria-label="t('approval')"
              :options="choices"
              :placeholder="t('chooseApproval')"
              show-search
              option-filter-prop="label"
              @update:value="form.approvalId = String($event ?? '')"
            />
          </div>
        </Form.Item>
        <!-- 账套资料不重复填写企业和组织资料。 -->
        <div class="booking-fields">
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
      <div v-else ref="checking" data-testid="book-review" tabindex="-1">
        <OsFacts :rows="named" />
      </div>
      <!-- 核对组织、首管、首管核准期限和账套范围。 -->
      <OsFacts
        v-if="selected"
        class="booking-terms"
        data-testid="book-terms"
        :rows="terms"
      >
        <template #period>
          <MomentText :value="selected.from" /> –
          <MomentText :value="selected.until" />
        </template>
      </OsFacts>
      <!-- 确认后禁止自动继承原账套权限，也不能在这里撤回。 -->
      <OsNotice v-if="session.review" kind="warn">
        <div>{{ t('warning') }}</div>
        <strong>{{ $t('osAccess.books.final') }}</strong>
      </OsNotice>
      <!-- 表单无效时不发送请求。 -->
      <OsNotice v-if="invalid" data-testid="book-invalid" kind="bad">
        {{ t('invalid') }}
      </OsNotice>
      <!-- 开账没有成功，原因写在确认按钮旁边。 -->
      <OsNotice
        v-if="session.review && session.issue"
        data-testid="book-error"
        kind="bad"
      >
        {{ t(session.issue) }}
      </OsNotice>
      <!-- 已发送的请求不可在本页中途撤销。 -->
      <div class="booking-actions">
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
    </div>
  </OsCard>
</template>
<style scoped>
.booking {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  align-items: flex-start;

  /* 太宽时项目和内容离得远，不好对着看。 */
  max-width: 720px;
}

/* 表单、核对内容和提醒占满一行，按钮靠右。 */
.booking > form,
.booking > div,
.booking-terms {
  width: 100%;
}

.booking > p {
  margin: 0;
  color: var(--os-ink-2);
}

/* 编码和名称并排，手机上各占一行。 */
.booking-fields {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0 var(--os-s4);

  @media (width <= 760px) {
    grid-template-columns: 1fr;
  }
}

.booking-terms {
  padding: var(--os-s3) var(--os-s4);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

.booking-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;

  @media (width <= 760px) {
    flex-direction: column-reverse;
  }
}
</style>
