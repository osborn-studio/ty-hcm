<script setup lang="ts">
// 核对是哪台电脑，选能读哪几项、哪个账套、多长时间，再决定。
import type { Choice } from './choice';

import type { hcmservicev1_AgentLoginView as LoginView } from '#/api/generated/hcm/admin/service/v1';

import { computed, onBeforeUnmount, ref } from 'vue';

import { $t } from '@vben/locales';

// 统一用现有的公共组件。
import {
  Button as AButton,
  Checkbox as ACheckbox,
  Radio,
  Select,
} from 'ant-design-vue';

import { OsCard, OsNotice, OsState } from '#/components/os';

// 能选什么、默认选什么，都由这里算。
import {
  allowable,
  changeBook,
  dayChoices,
  firstChoice,
  scopeRows,
  toggleScope,
  usableBooks,
} from './choice';
import Facts from './facts.vue';
// 对方自报的内容先处理成纯文字。
import {
  channelText,
  deviceText,
  leftText,
  scopesText,
  scopeText,
  timeText,
} from './presentation';

const props = defineProps<{
  busy: boolean; // 正在提交
  pending?: 'ALLOW' | 'DENY'; // 已经提交但结果不明，只能原样再试
  request: LoginView; // 服务器返回的登录申请
}>();
defineEmits<{
  another: [];
  decide: [decision: 'ALLOW' | 'DENY', choice: Choice];
}>();

const choice = ref<Choice>(firstChoice(props.request)); // 本人的选择，离开就没有了
const dropped = ref<string[]>([]); // 换账套时取消了哪几项
const now = ref(Date.now());
// 每秒更新一次剩余时间。
const timer = setInterval(() => {
  now.value = Date.now();
}, 1000);
onBeforeUnmount(() => clearInterval(timer));

// 提交中和结果不明时，选项都不能改。
const locked = computed(() => props.busy || Boolean(props.pending));
const books = computed(() =>
  usableBooks(props.request).map(({ bookId, name }) => ({
    label: name,
    value: bookId,
  })),
);
const rows = computed(() => scopeRows(props.request, choice.value.bookId));
const pendingText = computed(() =>
  props.pending === 'ALLOW' ? $t('agent.login.allow') : $t('agent.login.deny'),
);

// 名字和来源由发起的电脑填写，要写明。
const facts = computed(() => {
  const { channel, deviceName, expiresAt, startedAt } = props.request;
  const note = $t('agent.device.selfNamed');
  return [
    { label: $t('agent.device.name'), note, value: deviceText(deviceName) },
    { label: $t('agent.device.channel'), note, value: channelText(channel) },
    { label: $t('agent.device.startedAt'), value: timeText(startedAt) },
    // 以服务器为准，这里只供参考。
    {
      label: $t('agent.device.left'),
      value: leftText(expiresAt, startedAt, now.value),
    },
  ];
});

/** 换账套，并说明取消了哪几项。 */
function pickBook(bookId: unknown) {
  const next = changeBook(props.request, choice.value, String(bookId));
  choice.value = next.choice;
  dropped.value = next.dropped;
}
</script>

<template>
  <!-- 先核对，再选择。换到这一步时焦点落在标题上。 -->
  <OsCard data-focus :title="$t('agent.login.check')">
    <Facts :rows="facts" />
    <OsNotice class="review-warn" kind="warn">
      <p class="review-strong">{{ $t('agent.login.onlyYours') }}</p>
      <p>{{ $t('agent.login.onlyYoursText') }}</p>
    </OsNotice>
  </OsCard>

  <!-- 一项都没有的人只能拒绝。 -->
  <OsState
    v-if="rows.length === 0"
    kind="empty"
    :title="$t('agent.login.nothing')"
  >
    <p>{{ $t('agent.login.nothingNext') }}</p>
  </OsState>
  <template v-else>
    <OsCard :title="$t('agent.login.scopes')">
      <!-- 没有账套权限的人没有这一块。 -->
      <div v-if="books.length > 0" class="review-book">
        <label for="agent-book">{{ $t('agent.login.book') }}</label>
        <!-- 不替本人选账套。 -->
        <Select
          id="agent-book"
          :disabled="locked"
          :options="books"
          :placeholder="$t('agent.login.bookTip')"
          :value="choice.bookId"
          @update:value="pickBook"
        />
        <!-- 说明下面几项为什么点不了。 -->
        <p v-if="!choice.bookId" class="review-hint">
          {{ $t('agent.login.bookFirst') }}
        </p>
      </div>
      <!-- 只列出本人有权限的项，由本人勾。 -->
      <div :aria-label="$t('agent.login.scopes')" role="group">
        <ACheckbox
          v-for="row in rows"
          :key="row.scope"
          class="review-option"
          :checked="choice.scopes.includes(row.scope)"
          :disabled="locked || row.disabled"
          :value="row.scope"
          @update:checked="
            choice = toggleScope(choice, row.scope, Boolean($event))
          "
        >
          {{ scopeText(row.scope) }}
          <!-- 选了账套才知道缺不缺权限。 -->
          <span v-if="row.disabled && choice.bookId" class="review-hint">
            {{ $t('agent.login.missing') }}
          </span>
        </ACheckbox>
      </div>
      <!-- 换账套后取消了什么，读屏也要能听到。 -->
      <p role="status" class="review-dropped">
        <template v-if="dropped.length > 0">
          {{ $t('agent.login.dropped', { items: scopesText(dropped) }) }}
        </template>
      </p>
      <p v-if="choice.scopes.length === 0" class="review-hint">
        {{ $t('agent.login.needScope') }}
      </p>
    </OsCard>

    <!-- 到期后要重新登录。 -->
    <OsCard :title="$t('agent.login.days')">
      <Radio.Group
        :aria-label="$t('agent.login.days')"
        name="agent-days"
        :disabled="locked"
        :value="choice.days"
        @update:value="choice = { ...choice, days: Number($event) }"
      >
        <!-- 每一项都够高，手机上好点。 -->
        <Radio
          v-for="count in dayChoices"
          :key="count"
          class="review-option review-day"
          :value="count"
        >
          {{ $t('agent.login.day', { count }) }}
        </Radio>
      </Radio.Group>
    </OsCard>
  </template>
  <!-- 内容会离开本系统，要先说清楚。 -->
  <OsNotice>
    <p>{{ $t('agent.outside') }}</p>
    <p>{{ $t('agent.readOnly') }}</p>
  </OsNotice>

  <!-- 失败说明紧挨着按钮，手机上不用往回翻。 -->
  <slot></slot>
  <p v-if="pending" class="review-retry">
    {{ $t('agent.login.retry', { action: pendingText }) }}
  </p>
  <!-- 结果不明时只留原来那个按钮。 -->
  <div data-actions class="review-actions">
    <AButton
      type="primary"
      :disabled="busy || pending === 'DENY' || !allowable(choice)"
      :loading="busy && pending !== 'DENY'"
      @click="$emit('decide', 'ALLOW', choice)"
    >
      {{ $t('agent.login.allow') }}
    </AButton>
    <!-- 上次点的是允许时，不能改成拒绝。 -->
    <AButton
      :disabled="busy || pending === 'ALLOW'"
      @click="$emit('decide', 'DENY', choice)"
    >
      {{ $t('agent.login.deny') }}
    </AButton>
    <!-- 回到输入短码，从头开始。 -->
    <AButton type="link" :disabled="locked" @click="$emit('another')">
      {{ $t('agent.login.another') }}
    </AButton>
  </div>
</template>
<style scoped>
.review-warn {
  margin-top: var(--os-s3);

  & p {
    margin: 0;
  }
}

.review-strong {
  font-weight: var(--os-w-bold);
}

/* 账套选择占满一行，和下面的勾选项隔开。 */
.review-book {
  display: grid;
  gap: var(--os-s1);
  margin-bottom: var(--os-s2);
}

/* 勾选项一行一个，整行都点得到。 */
.review-option {
  display: flex;
  align-items: center;
  min-height: var(--os-ctl);
  margin: 0;
  font-size: var(--os-t-md);
}

/* 天数并排放，放不下再换行。 */
.review-day {
  display: inline-flex;
  margin-inline-end: var(--os-s4);
}

.review-hint {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.review-option .review-hint {
  margin-inline-start: var(--os-s2);
}

/* 取消了几项要留意，没有时不占地方。 */
.review-dropped {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-warn);
}

.review-retry {
  margin: 0;
}

/* 滚到按钮时给手机底栏让出位置。 */
.review-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s3);
  scroll-margin-bottom: calc(var(--os-tabbar) + var(--os-s3));

  @media (width <= 760px) {
    flex-direction: column;
  }
}
</style>
