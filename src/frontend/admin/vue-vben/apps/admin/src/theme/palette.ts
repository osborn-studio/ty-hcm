// 组件库要在生成样式时拿到具体颜色，不能引用样式变量，所以在这里按统一变量各列一份。
// 与 tokens.css 是否一致由测试逐项核对，改颜色时两处一起改。

/** 组件库用到的颜色名。 */
export interface Palette {
  /** 主按钮、选中和当前。 */
  action: string;
  actionHover: string;
  onAction: string;
  /** 页面底、面板、次要底、悬停、选中。 */
  bg: string;
  surface: string;
  sunken: string;
  hover: string;
  selected: string;
  /** 正文、说明、占位。 */
  ink: string;
  ink2: string;
  ink3: string;
  /** 行间线和控件边框。 */
  line: string;
  lineControl: string;
  /** 出错、留意、完成和各自的浅底。 */
  bad: string;
  badSoft: string;
  warn: string;
  warnSoft: string;
  good: string;
  goodSoft: string;
  /** 提示条底、遮罩、阴影。 */
  toast: string;
  scrim: string;
  shadow: string;
}

export const lightPalette: Palette = {
  action: '#1b4fd8',
  actionHover: '#153faf',
  onAction: '#ffffff',
  bg: '#f3f5f8',
  surface: '#ffffff',
  sunken: '#f7f8fa',
  hover: '#eaedf2',
  selected: '#eef3fe',
  ink: '#14181f',
  ink2: '#4a5361',
  ink3: '#5a6373',
  // 行间线浅，控件边框要能看清。
  line: '#d5dae1',
  lineControl: '#6b7482',
  bad: '#a6280f',
  badSoft: '#fdf0ed',
  warn: '#7a4a00',
  warnSoft: '#fff6e5',
  good: '#4a5361',
  goodSoft: '#eaedf2',
  toast: '#14181f',
  scrim: 'rgba(13, 22, 18, 0.46)',
  shadow: '0 12px 40px rgba(13, 22, 18, 0.2)',
};

export const darkPalette: Palette = {
  action: '#8fb0ff',
  actionHover: '#b3c9ff',
  onAction: '#0f1726',
  bg: '#0f1217',
  surface: '#181c23',
  sunken: '#1f242d',
  hover: '#282e39',
  selected: '#1e2b4d',
  ink: '#eef1f5',
  ink2: '#bcc4d0',
  ink3: '#a3acba',
  // 深底上控件边框用更亮的灰。
  line: '#343b47',
  lineControl: '#8a94a4',
  bad: '#ff9f8a',
  badSoft: '#3a1f19',
  warn: '#f0be6a',
  warnSoft: '#352812',
  good: '#bcc4d0',
  goodSoft: '#282e39',
  toast: '#eef1f5',
  scrim: 'rgba(0, 0, 0, 0.62)',
  shadow: '0 12px 40px rgba(0, 0, 0, 0.6)',
};
