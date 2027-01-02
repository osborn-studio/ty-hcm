// 明暗和语言。本人菜单和更多页用同一份，选择只存在本机。
import { computed } from 'vue';

import { loadLocaleMessages } from '@vben/locales';
import {
  preferences,
  updatePreferences,
  usePreferences,
} from '@vben/preferences';

type Locale = Parameters<typeof loadLocaleMessages>[0];

/** 当前选择和修改办法。 */
export function useDisplay() {
  const { isDark } = usePreferences();
  const mode = computed(() => (isDark.value ? 'dark' : 'light'));
  const locale = computed(() => preferences.app.locale);

  /** 马上生效，下次打开沿用。 */
  function setMode(next: 'dark' | 'light') {
    updatePreferences({ theme: { mode: next } });
  }

  /** 先换设置再取词条，与框架原来的顺序一致。 */
  async function setLocale(next: Locale) {
    updatePreferences({ app: { locale: next } });
    await loadLocaleMessages(next);
  }
  return { locale, mode, setLocale, setMode };
}
