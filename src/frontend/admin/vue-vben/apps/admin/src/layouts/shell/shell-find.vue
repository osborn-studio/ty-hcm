<script setup lang="ts">
// 查找只查本系统。这里只问要去哪里找，清单按本人权限去查。
import type { FindItem } from './find';
import type { ShellPage } from './nav';

import { computed, nextTick, ref } from 'vue';
import { useRouter } from 'vue-router';

import { Input, Modal } from 'ant-design-vue';

import { OsIcon } from '#/components/os';
import { $t } from '#/locales';

import { ask, takeAsked } from './asked';
import { findTargets } from './find';
import { pageName } from './use-shell';

const props = defineProps<{
  /** 本人能进的页面。 */
  pages: ShellPage[];
}>();

const router = useRouter();
const open = ref(false);
const trigger = ref<HTMLButtonElement>(); // 关掉后焦点回到这里
const text = ref('');
const input = ref<{ focus: () => void }>(); // 组件类型没有写出这个方法
// 页面按当前语言的名称匹配。
const found = computed(() =>
  findTargets(
    text.value,
    props.pages.map((page) => ({ name: pageName(page), path: page.path })),
  ),
);

/** 打开后直接可以输入，上次的文字不留。 */
async function show() {
  text.value = '';
  open.value = true;
  await nextTick();
  input.value?.focus();
}

/** 每个去处写清要做什么。 */
function label(item: FindItem) {
  return $t(`osShell.find.${item.key}`, {
    name: item.name ?? text.value.trim(),
  });
}

/** 先关掉再跳转，返回时不再弹出来。没去成就把文字收回。 */
async function go(item?: FindItem) {
  if (!item) return;
  open.value = false;
  if (item.ask) ask(item.path, item.ask);
  const failure = await router.push(item.path);
  if (failure) takeAsked(item.path);
}
</script>
<template>
  <button
    ref="trigger"
    :aria-label="$t('osShell.find.open')"
    class="shell-find"
    data-testid="shell-find"
    type="button"
    @click="show"
  >
    <OsIcon name="find" />
    <span>{{ $t('osShell.find.hint') }}</span>
  </button>
  <Modal
    v-model:open="open"
    :after-close="() => trigger?.focus()"
    :footer="null"
    :title="$t('osShell.find.open')"
    destroy-on-close
  >
    <form role="search" @submit.prevent="go(found[0])">
      <Input
        ref="input"
        v-model:value="text"
        :aria-label="$t('osShell.find.label')"
        :maxlength="50"
        :placeholder="$t('osShell.find.label')"
        allow-clear
        data-testid="find-input"
      />
    </form>
    <ul v-if="found.length > 0" class="shell-found">
      <li v-for="item in found" :key="`${item.key}:${item.path}`">
        <button type="button" @click="go(item)">
          {{ label(item) }}<OsIcon name="right" small />
        </button>
      </li>
    </ul>
    <p v-else class="shell-found-none">
      {{ $t(text.trim() ? 'osShell.find.none' : 'osShell.find.start') }}
    </p>
  </Modal>
</template>
<style scoped>
.shell-find {
  display: flex;
  flex: 0 1 250px;
  gap: var(--os-s2);
  align-items: center;
  min-width: 0;
  height: var(--os-ctl-s);
  padding: 0 var(--os-s3);
  margin-left: auto;
  color: var(--os-ink-2);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  @media (width <= 760px) {
    flex: 1;
    height: var(--os-ctl);
    margin: 0;
  }

  /* 平板宽度只留图标，文字给入口让位置。 */
  @media (width >= 761px) and (width <= 1180px) {
    flex: none;
    justify-content: center;
    width: var(--os-ctl);
    height: var(--os-ctl);
    padding: 0;
  }

  &:hover {
    background: var(--os-sunken);
  }
}

.shell-find span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  @media (width >= 761px) and (width <= 1180px) {
    display: none;
  }
}

.shell-found {
  padding: 0;
  margin: var(--os-s3) 0 0;
  list-style: none;
}

.shell-found button {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  justify-content: space-between;
  width: 100%;
  min-height: var(--os-ctl);
  padding: var(--os-s2);
  text-align: left;
  overflow-wrap: anywhere;
  border-radius: var(--os-r-sm);

  &:hover {
    background: var(--os-hover);
  }
}

.shell-found-none {
  margin: var(--os-s4) 0 0;
  color: var(--os-ink-2);
}
</style>
