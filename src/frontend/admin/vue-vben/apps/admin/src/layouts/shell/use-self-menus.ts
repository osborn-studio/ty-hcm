// 本人自助的菜单项。每一项看各自的开关，没有开启就不出现。
import type { Component } from 'vue';
import { computed, onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';

import { LockKeyhole, SquareTerminal, UserRoundPen } from '@vben/icons';

import { readFeishuApp } from '#/api/composables/feishu';
import { $t } from '#/locales';
import { PASSWORD_PATH } from '#/router/login-pages';
import { loadTools, toolsVisible } from '#/stores/agent/tools';
import { AGENT_TOOLS_PATH } from '#/stores/agent/visit';

interface SelfMenu {
  handler: () => void; // 点选后做什么
  icon: Component; // 菜单前的图形
  text: string; // 已翻译的名称
}

/** 头像菜单里本人自助的几项，unlink 打开解除飞书绑定的弹窗。 */
export function useSelfMenus(unlink: () => void) {
  const router = useRouter();
  const feishu = ref(false); // 飞书登录是否开启

  // 修改密码总在，另外两项各看各的开关。
  const menus = computed<SelfMenu[]>(() => [
    ...(toolsVisible.value
      ? [
          {
            handler: () => void router.push(AGENT_TOOLS_PATH),
            icon: SquareTerminal,
            text: $t('agent.title'),
          },
        ]
      : []),
    {
      handler: () => void router.push(PASSWORD_PATH),
      icon: LockKeyhole,
      text: $t('password.title'),
    },
    // 本人解除飞书绑定。
    ...(feishu.value
      ? [
          {
            handler: unlink,
            icon: UserRoundPen,
            text: $t('feishu.self.menu'),
          },
        ]
      : []),
  ]);

  /** 查询失败时只是不显示菜单，不影响使用。 */
  async function readFeishu() {
    try {
      feishu.value = Boolean(await readFeishuApp());
    } catch {
      console.warn('[飞书绑定] 没有查到是否开启，头像菜单不显示解绑');
    }
  }
  onMounted(readFeishu);

  /** 查询失败时只是不显示入口，不影响别的菜单。 */
  async function readTools() {
    try {
      await loadTools();
    } catch {
      console.warn('[AI 工具] 没有查到是否开启，头像菜单不显示入口');
    }
  }
  onMounted(readTools);
  return menus;
}
