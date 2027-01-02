<script setup lang="ts">
// 「AI 工具」页：怎么开始、本人登录过的电脑、撤销。
import type {
  hcmservicev1_AgentTokenList as TokenList,
  hcmservicev1_AgentTokenRemoval as TokenRemoval,
} from '#/api/generated/hcm/admin/service/v1';
import type { AgentNotice } from '#/stores/agent/notice';

import { onMounted, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { Button as AButton } from 'ant-design-vue';

import { OsCard, OsList, OsNotice, OsPage, OsState } from '#/components/os';
// 读取和撤销会同时更新头像菜单里的入口。
import { agentNotice } from '#/stores/agent/notice';
import { loadTools, removeTool } from '#/stores/agent/tools';
import FeishuNotice from '#/views/_core/authentication/feishu-notice.vue';

import DeviceRow from './device-row.vue';
import RevokeDialog from './revoke-dialog.vue';

defineOptions({ name: 'AgentTools' });
const COMMAND = 'oshrm login'; // 在自己电脑上运行的命令

const list = shallowRef<TokenList>(); // 本人登录过的电脑
const failure = ref<AgentNotice>(); // 没有读到的说明
const dialog = ref<InstanceType<typeof RevokeDialog>>();

/** 读取清单。没有读到时说明，不显示成没有。 */
async function load() {
  failure.value = undefined;
  list.value = undefined;
  try {
    list.value = await loadTools();
  } catch (error) {
    failure.value = agentNotice(error);
    console.warn('[AI 工具] 没有读到清单', failure.value.reason);
  }
}

/** 撤销，并换成服务器返回的新清单。 */
async function remove(input: Omit<TokenRemoval, 'reason'>) {
  list.value = await removeTool(input);
}

onMounted(load);
</script>

<template>
  <OsPage :description="$t('agent.tools.text')" :title="$t('agent.title')">
    <!-- 内容会离开本系统，要先说清楚。两句各占一行，英文不用另外补空格。 -->
    <OsNotice>
      <p class="tools-line">{{ $t('agent.outside') }}</p>
      <p class="tools-line">{{ $t('agent.readOnly') }}</p>
    </OsNotice>

    <!-- 关闭时不写怎么开始，只说明还能做什么。 -->
    <OsNotice v-if="list && !list.enabled" kind="warn">
      <p class="tools-line tools-strong">{{ $t('agent.tools.closed') }}</p>
      <p class="tools-line">{{ $t('agent.tools.closedText') }}</p>
    </OsNotice>
    <OsCard v-else-if="list" :title="$t('agent.tools.start')">
      <!-- 三步都在本人电脑上完成。 -->
      <ol class="tools-steps">
        <li>
          {{ $t('agent.tools.step1') }}
          <code class="tools-command">{{ COMMAND }}</code>
        </li>
        <li>{{ $t('agent.tools.step2') }}</li>
        <li>{{ $t('agent.tools.step3') }}</li>
      </ol>
      <!-- 安装方式由系统管理员告知，这里不写网址。 -->
      <p class="tools-line tools-hint">{{ $t('agent.tools.install') }}</p>
    </OsCard>

    <!-- 登录过的电脑，一条一块，手机上也能看全。 -->
    <OsCard :title="$t('agent.tools.devices')">
      <div v-if="failure" class="tools-failure">
        <FeishuNotice :notice="failure" />
        <AButton @click="load">{{ $t('agent.revoke.reload') }}</AButton>
      </div>
      <OsState v-else-if="!list" kind="loading" />
      <OsState
        v-else-if="!list.items?.length"
        kind="empty"
        :title="$t('agent.tools.empty')"
      />
      <!-- 已到期和已撤销的也列出，便于核对。 -->
      <OsList v-else :label="$t('agent.tools.devices')">
        <DeviceRow
          v-for="item in list.items"
          :key="item.id"
          :item="item"
          @revoke="dialog?.ask(item)"
        />
      </OsList>
    </OsCard>
    <RevokeDialog ref="dialog" :remove="remove" @reload="load" />
  </OsPage>
</template>
<style scoped>
.tools-line {
  margin: 0;
}

.tools-strong {
  font-weight: var(--os-w-bold);
}

/* 步骤带编号，照着一步一步做。 */
.tools-steps {
  display: grid;
  gap: var(--os-s2);
  padding-left: 20px;
  margin: 0;
  list-style: decimal;
}

/* 命令点一下就全选，方便复制。 */
.tools-command {
  display: inline-block;
  padding: var(--os-s1) var(--os-s2);
  user-select: all;
  background: var(--os-sunken);
  border-radius: var(--os-r-sm);
}

.tools-hint {
  margin-top: var(--os-s3);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 说明条占满宽度，按钮保持原宽。 */
.tools-failure {
  display: grid;
  gap: var(--os-s3);
  justify-items: start;
}

.tools-failure > :first-child {
  width: 100%;
}
</style>
