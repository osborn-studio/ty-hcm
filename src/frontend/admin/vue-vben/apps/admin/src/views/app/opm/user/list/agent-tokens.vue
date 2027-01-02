<script setup lang="ts">
// 用户管理里的 AI 工具登录：看有几台、最后什么时候用过，填原因后撤销。
import type { hcmservicev1_AgentTokenList as TokenList } from '#/api/generated/hcm/admin/service/v1';
import type { AgentNotice } from '#/stores/agent/notice';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { Button as AButton } from 'ant-design-vue';

// 和本人的「AI 工具」页用同一套行和确认框。
import { agentAdmin } from '#/api/composables/agent';
import { OsList } from '#/components/os';
import { agentNotice } from '#/stores/agent/notice';
import FeishuNotice from '#/views/_core/authentication/feishu-notice.vue';
import DeviceRow from '#/views/app/agent/device-row.vue';
import { lastUsed } from '#/views/app/agent/presentation';
import RevokeDialog from '#/views/app/agent/revoke-dialog.vue';

const props = defineProps<{ userId: number }>(); // 当前编辑的账号
const list = shallowRef<TokenList>(); // 这个账号登录过的电脑
const failure = ref<AgentNotice>(); // 没有读到的说明
const dialog = ref<InstanceType<typeof RevokeDialog>>();

const items = computed(() => list.value?.items ?? []);
// 没有用户管理权限，或这项功能没有用过时，整块不显示。
const hidden = computed(() => {
  const unused = list.value && !list.value.enabled && items.value.length === 0;
  return failure.value?.status === 403 || unused;
});
const count = computed(
  () => items.value.filter(({ status }) => status === 'ACTIVE').length,
);
const used = computed(() => lastUsed(items.value));

/** 读取这个账号的清单。 */
async function load() {
  failure.value = undefined;
  list.value = undefined;
  try {
    list.value = await agentAdmin.ListUserAgentTokens({ userId: props.userId });
  } catch (error) {
    failure.value = agentNotice(error);
    console.warn('[AI 工具] 没有读到这个账号的登录', failure.value.reason);
  }
}

/** 带上账号和原因撤销，并换成服务器返回的新清单。 */
async function remove(input: {
  id: string | undefined;
  reason?: string;
  requestKey: string;
}) {
  const { id, reason, requestKey } = input;
  list.value = await agentAdmin.RevokeUserAgentToken({
    id,
    reason,
    requestKey,
    userId: props.userId,
  });
}

// 打开抽屉就读，不用再点一下。
onMounted(load);
</script>

<template>
  <section v-if="!hidden" class="tokens">
    <div class="tokens-head">
      <h3>{{ $t('agent.admin.title') }}</h3>
      <!-- 没有读到时不猜有几台。 -->
      <template v-if="list">
        <span v-if="items.length === 0" class="tokens-hint">
          {{ $t('agent.admin.empty') }}
        </span>
        <template v-else>
          <!-- 先给总数，再列每一台。 -->
          <span>{{ $t('agent.admin.count', { count }) }}</span>
          <span class="tokens-hint">
            {{
              used
                ? $t('agent.admin.lastUsed', { time: used })
                : $t('agent.admin.neverUsed')
            }}
          </span>
        </template>
      </template>
      <span v-else-if="!failure" role="status" class="tokens-hint">
        {{ $t('agent.admin.loading') }}
      </span>
    </div>
    <!-- 读取失败不影响编辑账号。 -->
    <template v-if="failure">
      <FeishuNotice :notice="failure" />
      <AButton class="tokens-again" @click="load">
        {{ $t('agent.admin.reload') }}
      </AButton>
    </template>
    <OsList v-if="items.length > 0" :label="$t('agent.admin.title')">
      <DeviceRow
        v-for="item in items"
        :key="item.id"
        :item="item"
        @revoke="dialog?.ask(item)"
      />
    </OsList>
    <!-- 管理员撤销必须填原因。 -->
    <RevokeDialog ref="dialog" with-reason :remove="remove" @reload="load" />
  </section>
</template>
<style scoped>
/* 和抽屉里的其他几段隔开。 */
.tokens {
  display: grid;
  gap: var(--os-s2);
  margin-bottom: var(--os-s4);
}

/* 标题、台数和最后使用放在一行，放不下时换行。 */
.tokens-head {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s3);
  align-items: baseline;
  font-size: var(--os-t-sm);

  & > h3 {
    margin: 0;
    font-size: var(--os-t-md);
    font-weight: var(--os-w-bold);
  }
}

.tokens-hint {
  color: var(--os-ink-2);
}

.tokens-again {
  justify-self: start;
}
</style>
