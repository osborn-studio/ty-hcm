<script setup lang="ts">
// 新建：本人能发起什么由后端回答，一项都不能发起就不显示按钮。
import type { StartItem } from './start';

import { ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@vben-core/shadcn-ui';

import { personnelApi } from '#/api';
import { OsIcon } from '#/components/os';
import { $t } from '#/locales';
import { onPersonnelClear } from '#/stores/personnel';

import { startItems } from './start';

const props = defineProps<{
  /** 本人能进的页面地址。 */
  allowed: string[];
}>();

const router = useRouter();
const open = ref(false);
const items = ref<StartItem[]>([]);
const failed = ref(false); // 没读到时按钮留着，点开可以重试
let ticket = 0; // 只认最后一次读取

/** 换账套或权限变化后，上次的结果作废。 */
function clear() {
  ticket++;
  open.value = failed.value = false;
  items.value = [];
}
onPersonnelClear(clear);

/** 读取本人的发起资格。旧结果留到新结果回来，按钮不闪。 */
async function load() {
  const id = ++ticket;
  try {
    const reply = await personnelApi.PersonnelCapabilities();
    if (id !== ticket) return;
    const actions = reply.items?.flatMap((item) => item.action ?? []) ?? [];
    items.value = startItems(actions, props.allowed);
    failed.value = false;
  } catch (error) {
    if (id !== ticket) return;
    // 后端明确说没有权限时不算读取失败，按钮直接不显示。
    items.value = [];
    failed.value = Number((error as { code?: number } | null)?.code) !== 403;
  }
}
watch(() => props.allowed, load, { immediate: true });

/** 每次打开都重新读取，刚被收回的权限不会留在菜单里。 */
function toggle(next: boolean) {
  open.value = next;
  if (next) void load();
}

/** 读取失败时再读一次，菜单不收起。 */
function retry(event: Event) {
  event.preventDefault();
  void load();
}
</script>
<template>
  <DropdownMenu
    v-if="failed || items.length > 0"
    :open="open"
    @update:open="toggle"
  >
    <DropdownMenuTrigger
      :aria-label="$t('osShell.start.open')"
      class="shell-start"
      data-testid="shell-start"
    >
      <OsIcon name="plus" small /><span>{{ $t('osShell.start.open') }}</span>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end">
      <DropdownMenuItem v-if="failed" class="shell-item" @select="retry">
        {{ $t('osShell.start.failed') }}
      </DropdownMenuItem>
      <DropdownMenuItem
        v-for="item in items"
        :key="item.key"
        class="shell-item"
        @select="router.push(item.to)"
      >
        {{ $t(`osShell.start.${item.key}`) }}
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
<style scoped>
.shell-start {
  display: flex;
  flex: none;
  gap: 6px;
  align-items: center;
  justify-content: center;
  height: var(--os-ctl-s);
  padding: 0 var(--os-s3);
  color: var(--os-ink);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  @media (width <= 1180px) {
    width: var(--os-ctl);
    height: var(--os-ctl);
    padding: 0;
  }

  &:hover {
    background: var(--os-hover);
  }
}

.shell-start span {
  @media (width <= 1180px) {
    display: none;
  }
}
</style>
