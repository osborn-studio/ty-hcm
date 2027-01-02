<script setup lang="ts">
import type { DailyRow } from '../roster-daily';

// 备注编辑独立于资料区，失败保留输入，清空和冲突需另行确认。
import type { PersonnelGroups } from '#/api';

import { computed, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  usePersonnel,
} from '#/api';
import { OsCard, OsNotice } from '#/components/os';

import { PersonnelCompare } from '../shared';
import { noteEditor, noteResult } from './note';

type Save = Parameters<PersonnelGroups['roster']['SavePersonnelNote']>[0];
const props = defineProps<{
  daily?: Save['daily']; // 服务端核准的保存定位
  read: () => Promise<DailyRow>; // 原公司最新资料
  row: DailyRow; // 本公司当前版本
}>();
const emit = defineEmits<{ refresh: [] }>();
const { roster } = usePersonnel();
const t = (key: string) => $t(`personnelDetail.${key}`); // 备注词典
const editing = ref(false); // 编辑模式
const busy = ref(false); // 保存与回查共用锁
const stale = ref(false); // 原名册也已变动时提示重新选择
const conflict = ref(false); // 最新版本未读到，禁止重发旧版本
const unknown = ref(false); // 请求是否失去响应
const editor = noteEditor(props.row); // 草稿
const saved = ref(props.row.note ?? ''); // 当前可读备注
const sent = shallowRef<ReturnType<typeof editor.request>>(); // 原请求内容
const disabled = computed(
  () => busy.value || editor.length > 500 || editor.draft === saved.value,
);
const command = personnelCommand<Save, { version?: string }>(
  (input) => roster.SavePersonnelNote(input),
  async () =>
    sent.value ? noteResult(sent.value, await props.read()) : { done: false },
);

// 取消仅撤下备注草稿。
function cancel() {
  editor.cancel();
  editing.value = false;
}

// 冲突必须先回读当前内容，不能拿旧版本再次提交。
async function compare() {
  conflict.value = true;
  busy.value = true;
  try {
    const current = await props.read();
    if (current.noteVersion === undefined)
      throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
    editor.conflict(current);
    conflict.value = false;
    saved.value = current.note ?? '';
  } catch (error) {
    if (personnelFailure(error) === 409) return markStale();
    const message = personnelMessage(error);
    if (message) notification.error({ message });
  } finally {
    busy.value = false;
  }
}

// 名单变化时保留草稿，禁止在旧快照上再次改写。
function markStale() {
  stale.value = true;
}

// 清空与正文二选一，仅传日名册授权定位。
function input(daily: Save['daily'], confirm: boolean): Save {
  if (!unknown.value) sent.value = editor.request(confirm);
  const patch = sent.value;
  if (!patch) throw new Error('PER_INVALID');
  const { expectedVersion, updateMask, note, clear } = patch;
  const content = clear ? { clear, confirm: patch.confirm } : { note };
  return { daily, expectedVersion, updateMask, ...content };
}

// 请求超时只允许查结果，冲突由用户选择接下来的版本。
async function failure(error: unknown) {
  const code = personnelFailure(error);
  if (code === 409) return compare();
  unknown.value = unknown.value || code === 'network' || code === 503;
  const message = personnelMessage(error);
  if (message) notification.error({ message });
}

// 保存成功后确认新版本，再关闭编辑。
async function save(confirm = false) {
  if (busy.value || !props.daily) return;
  if (conflict.value) return compare();
  busy.value = true;
  try {
    const reply = await command(input(props.daily, confirm));
    saved.value = editor.draft;
    editor.conflict({ note: saved.value, noteVersion: reply.version });
    unknown.value = false;
    cancel();
    notification.success({ message: t('saved') });
  } catch (error) {
    await failure(error);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <OsCard :title="t('note')">
    <template #extra>
      <a-button v-if="!editing && daily" type="link" @click="editing = true">
        {{ t('edit') }}
      </a-button>
    </template>
    <p v-if="!editing" class="note-text" :class="{ 'roster-hint': !saved }">
      {{ saved || t('emptyNote') }}
    </p>
    <!-- 最新内容与本次填写并列呈现，按用户选择决定是否重新保存。 -->
    <template v-else-if="editor.comparison">
      <PersonnelCompare
        conflict
        :rows="[{ label: t('note'), ...editor.comparison }]"
      />
      <div class="note-actions">
        <a-button @click="cancel">{{ t('latest') }}</a-button>
        <a-button type="primary" @click="editor.keepDraft()">
          {{ t('keep') }}
        </a-button>
      </div>
    </template>
    <template v-else>
      <OsNotice v-if="stale" class="mb-3" kind="bad">
        {{ t('changed') }}
      </OsNotice>
      <a-textarea
        v-model:value="editor.draft"
        :aria-label="t('note')"
        :rows="4"
        :disabled="busy || unknown || conflict"
      />
      <!-- 超过字数时写明原因，不只变颜色。 -->
      <div class="note-actions">
        <span class="note-count" :class="{ 'note-over': editor.length > 500 }">
          {{ editor.length }} / 500
          {{ editor.length > 500 ? t('limit') : '' }}
        </span>
        <a-button v-if="stale" @click="emit('refresh')">
          {{ $t('personnel.search') }}
        </a-button>
        <a-button
          v-else-if="unknown || conflict"
          :loading="busy"
          @click="save()"
        >
          {{ t('check') }}
        </a-button>
        <template v-else>
          <a-button :disabled="busy" @click="cancel">
            {{ t('cancel') }}
          </a-button>
          <a-popconfirm
            v-if="!editor.draft"
            :title="t('clear')"
            :ok-text="t('confirm')"
            :cancel-text="t('cancel')"
            @confirm="save(true)"
          >
            <a-button :disabled="disabled">{{ t('save') }}</a-button>
          </a-popconfirm>
          <a-button v-else type="primary" :disabled="disabled" @click="save()">
            {{ t('save') }}
          </a-button>
        </template>
      </div>
    </template>
  </OsCard>
</template>

<style scoped>
.note-text {
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.note-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
  justify-content: flex-end;
  margin-top: var(--os-s3);
}

.note-count {
  margin-right: auto;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.note-over {
  color: var(--os-bad);
}
</style>
