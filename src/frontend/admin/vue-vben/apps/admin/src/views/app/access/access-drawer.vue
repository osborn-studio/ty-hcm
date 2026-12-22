<script setup lang="ts">
// 权限详情独立回读当前账号，不使用用户资料草稿或其他账号的已缓存数据。
import type { Row } from '../directory/model';

import type { AccessPanel } from '#/api/composables/enterprise-access';

import { onBeforeUnmount, ref, shallowRef, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button, Drawer, message, Spin } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';

import { zoneLabel } from '../presentation';
import AccessOrigin from './access-origin.vue';
import { validPanel } from './direct';
import DirectEditor from './direct-editor.vue';
import { messages } from './messages';
import Simulation from './simulation.vue';

const props = defineProps<{ actor: number; row: Row }>();
const emit = defineEmits<{ close: [] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const panel = shallowRef<AccessPanel>();
const busy = ref(false);
const loading = ref(false);
const error = ref('');
let version = 0;

// 清除过期、失权或其他用户的快照和所有关联内容。
function clear(issue = '') {
  version++;
  panel.value = undefined;
  loading.value = false;
  busy.value = false;
  error.value = issue;
}

// 与新授权、模拟及历史同一来源，目标不符时禁止展示和继续办理。
async function read() {
  clear();
  const current = version;
  const userId = props.row.id;
  if (!userId) return clear('denied');
  loading.value = true;
  try {
    const value = await enterpriseAccess.ReadAccess({ userId });
    if (current !== version) return;
    if (!validPanel(value, userId)) return clear('stale');
    panel.value = value;
  } catch (error_) {
    if (current !== version) return;
    const code = Number((error_ as { code?: number })?.code);
    clear([401, 403].includes(code) ? 'denied' : 'failed');
  } finally {
    if (current === version) loading.value = false;
  }
}
// 保存成功后销毁旧预览及模拟结果，重新核对授权。
function saved() {
  message.success(t('done'));
  void read();
}
watch(() => props.row.id, read, { immediate: true });
onBeforeUnmount(() => clear());
</script>
<template>
  <Drawer
    :open="true"
    :width="720"
    :closable="!busy"
    :keyboard="!busy"
    :mask-closable="!busy"
    :title="t('access')"
    @close="emit('close')"
  >
    <div class="space-y-5" data-testid="access-drawer">
      <div class="flex items-center justify-between gap-2">
        <h2 class="font-semibold">
          {{ row.realname || row.username }}
        </h2>
        <Button
          data-testid="access-refresh"
          :disabled="busy || loading"
          @click="read"
        >
          {{ t('refresh') }}
        </Button>
      </div>
      <Spin v-if="loading" />
      <Alert v-if="error" type="warning" show-icon :message="t(error)" />
      <template v-if="panel">
        <section data-testid="access-current">
          <h3 class="font-semibold">
            {{ t('authority') }} · {{ t('currentBook') }} ·
            {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
          </h3>
          <p v-if="!panel.current?.length" class="text-muted-foreground">
            {{ t('noRows') }}
          </p>
          <AccessOrigin
            v-for="(entry, index) in panel.current"
            :key="index"
            :origin="entry"
            :panel="panel"
          />
        </section>
        <DirectEditor
          :panel="panel"
          :writable="actor > 0 && row.id !== actor"
          @pending="busy = $event"
          @saved="saved"
          @denied="clear('denied')"
        />
        <Simulation :panel="panel" @denied="clear('denied')" />
      </template>
    </div>
  </Drawer>
</template>
