// 组织、岗位、用户三页的新词条放在全局语言文件，各页自带的词条仍走原来的取法。
import { useI18n } from '@vben/locales';

/** 词条里要填的数字或名字。 */
export type WordValues = Record<string, number | string>;

/** 取 osOrg 下的一条文字，语言切换后随页面更新。 */
export function useWords() {
  const { t } = useI18n({ messages: {}, useScope: 'global' });
  return (key: string, values: WordValues = {}) => t(`osOrg.${key}`, values);
}
