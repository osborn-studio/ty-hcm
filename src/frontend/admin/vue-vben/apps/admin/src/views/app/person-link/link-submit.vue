<script setup lang="ts">
// 提交「对应员工」或「换人」：先找人、写原因，再核对，最后提交给另一位系统管理员。
import {
  computed,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Input } from 'ant-design-vue';

import { OsNotice, OsState } from '#/components/os';

import ReviewDrawer from '../access/review-drawer.vue';
import { accountText, showAlert } from './form';
import LinkCheck from './link-check.vue';
import { LinkDraft } from './link-draft';
import LinkPeople from './link-people.vue';
import { messages } from './messages';

defineOptions({ name: 'LinkSubmit' });
const props = defineProps<{
  reason?: string; // 从用户详情带过来的原因
  userId: number; // 要对应的账号
}>();
const emit = defineEmits<{ close: []; view: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
const draft = reactive(new LinkDraft(props.userId)) as LinkDraft;
const root = ref<HTMLElement>();
const shell = ref<InstanceType<typeof ReviewDrawer>>();
onMounted(() => draft.start(props.reason ?? ''));
onBeforeUnmount(() => draft.clear());

// 补了原因，旧的提示马上收起，点下一步时再重新核对。
watch(
  () => draft.reason,
  () => {
    draft.problem = '';
  },
);
// 缺内容和没有办成的说明都要看得到。
function next() {
  draft.next();
  if (draft.problem) void showAlert(root.value);
}
watch(
  () => draft.issue,
  (issue) => issue && showAlert(root.value),
);
// 换了一步或有了结果，焦点回到顶部。
watch(
  () => [draft.step, draft.state],
  () => shell.value?.top(),
);

// 已经有待核申请时，可以直接去看那一份。没交出去的内容先问。
const pending = computed(() => draft.issue === 'submit.PERSON_LINK_PENDING');
function view() {
  void shell.value?.leave(() => emit('view'));
}
// 账号没读到或有变化，给一个重新读取。
const stale = computed(() =>
  ['accountUnread', 'submit.PERSON_LINK_ACCOUNT'].includes(draft.issue),
);
// 换了账套只是提醒，其余都是没有办成。
const issueKind = computed(() => (draft.issue === 'switched' ? 'warn' : 'bad'));
</script>
<template>
  <ReviewDrawer
    ref="shell"
    name="link"
    :busy="draft.busy"
    :changed="draft.dirty"
    :title="t(draft.account?.bound ? 'change' : 'link')"
    :unknown="draft.unknown"
    @close="emit('close')"
  >
    <div ref="root" class="submit" data-testid="link-submit">
      <OsState v-if="draft.loading && !draft.account" kind="loading" />
      <!-- 已经收到结果。 -->
      <section
        v-else-if="draft.state"
        class="access-block submit"
        data-testid="link-done"
      >
        <template v-if="draft.state === 'OPEN'">
          <h3>{{ t('sent') }}</h3>
          <OsNotice kind="good">{{ t('sentNote') }}</OsNotice>
        </template>
        <!-- 重试时那一份已经处理过，照实写结果。 -->
        <template v-else>
          <h3>{{ t('settled', { state: t(`state.${draft.state}`) }) }}</h3>
          <OsNotice>{{ t('settledNote') }}</OsNotice>
        </template>
      </section>
      <template v-else-if="draft.account">
        <!-- 核对时账号写在核对内容里，这里不重复。 -->
        <p v-if="draft.step === 'fill'" class="submit-who">
          {{ t('who') }}：
          <strong>
            {{ accountText(draft.account.name, draft.account.username) }}
          </strong>
        </p>
        <!-- 停用的账号不能对应，不再往下填。 -->
        <OsNotice
          v-if="!draft.account.normal"
          data-testid="link-stop"
          kind="warn"
        >
          {{ t('stopped') }}
        </OsNotice>
        <LinkCheck v-else-if="draft.step === 'check'" :draft="draft" />
        <!-- 找员工和写原因在同一页，返回修改时都还在。 -->
        <template v-else>
          <LinkPeople :draft="draft" />
          <p v-if="draft.picked" class="submit-who" role="status">
            {{ t('chosen') }}：
            <strong>{{ draft.picked.name }}</strong>
            {{ draft.picked.staffNo }}
          </p>
          <label class="access-field">
            <span>{{ t('linkReason') }}</span>
            <Input.TextArea
              v-model:value="draft.reason"
              data-testid="link-reason"
              :rows="3"
            />
            <span class="access-hint">{{ t('linkReasonHint') }}</span>
          </label>
        </template>
      </template>
      <!-- 缺少内容的说明和提交结果都放在按钮上方。 -->
      <OsNotice
        v-if="draft.problem"
        data-testid="link-problem"
        kind="bad"
        role="alert"
      >
        {{ t(draft.problem) }}
      </OsNotice>
      <OsNotice
        v-if="draft.issue"
        data-testid="link-issue"
        :kind="issueKind"
        role="alert"
      >
        {{ t(draft.issue) }}
        <!-- 有下一步可以做的，直接给按钮。 -->
        <template v-if="pending || stale" #action>
          <Button v-if="pending" data-testid="link-view" @click="view">
            {{ t('look') }}
          </Button>
          <Button
            v-else
            data-testid="link-reread"
            :loading="draft.loading"
            @click="draft.reread()"
          >
            {{ t('reread') }}
          </Button>
        </template>
      </OsNotice>
      <!-- 已经收到结果，只剩关闭和去看清单。 -->
      <footer v-if="draft.state" class="access-actions">
        <Button data-testid="link-close" @click="emit('close')">
          {{ t('close') }}
        </Button>
        <Button data-testid="link-view" type="primary" @click="view">
          {{ t('look') }}
        </Button>
      </footer>
      <footer v-else-if="draft.account?.normal" class="access-actions">
        <template v-if="draft.step === 'check'">
          <!-- 没有收到结果时只能按原申请重试，不能改成另一份。 -->
          <Button
            data-testid="link-back"
            :disabled="draft.busy || draft.unknown"
            @click="draft.step = 'fill'"
          >
            {{ t('back') }}
          </Button>
          <Button
            data-testid="link-send"
            :loading="draft.busy"
            type="primary"
            @click="draft.submit()"
          >
            {{ t(draft.unknown ? 'retryButton' : 'send') }}
          </Button>
        </template>
        <!-- 缺内容时留在这一步说明。 -->
        <Button v-else data-testid="link-next" type="primary" @click="next">
          {{ t('next') }}
        </Button>
      </footer>
    </div>
  </ReviewDrawer>
</template>
<style scoped src="../access/access.css"></style>
<style scoped>
/* 各段之间留开，不用外边距。 */
.submit {
  display: grid;
  gap: var(--os-s4);
}

.submit h3,
.submit .access-actions {
  margin: 0;
}

/* 名字很长时换行，不撑宽。 */
.submit-who {
  margin: 0;
  overflow-wrap: anywhere;
}
</style>
