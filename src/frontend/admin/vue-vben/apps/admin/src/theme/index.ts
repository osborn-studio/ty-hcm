// 组件库主题。颜色、圆角和控件尺寸都取自统一变量。
import { theme } from 'ant-design-vue';

import { darkPalette, lightPalette, type Palette } from './palette';

/** 主色、文字和底色。组件库会自己推算一批颜色，逐个写明才不会偏色。 */
function surfaces(p: Palette) {
  return {
    colorPrimary: p.action,
    colorPrimaryHover: p.actionHover,
    colorPrimaryActive: p.actionHover,
    colorPrimaryBg: p.selected,
    colorPrimaryBgHover: p.selected,
    colorPrimaryBorder: p.lineControl,
    colorPrimaryBorderHover: p.action,
    colorPrimaryText: p.action,
    colorInfo: p.action,
    colorInfoBg: p.selected,
    colorInfoBorder: p.line,
    colorLink: p.action,
    colorLinkHover: p.actionHover,
    colorLinkActive: p.actionHover,
    // 正文、说明、占位各一档，停用的字也要看得清。
    colorText: p.ink,
    colorTextBase: p.ink,
    colorTextHeading: p.ink,
    colorTextSecondary: p.ink2,
    colorTextTertiary: p.ink2,
    colorTextDescription: p.ink2,
    colorTextQuaternary: p.ink3,
    colorTextPlaceholder: p.ink3,
    colorTextDisabled: p.ink3,
    colorTextLightSolid: p.onAction,
    // 底色和遮罩。
    colorBgBase: p.surface,
    colorBgContainer: p.surface,
    colorBgElevated: p.surface,
    colorBgLayout: p.bg,
    colorBgMask: p.scrim,
    colorBgSpotlight: p.toast,
    colorBgContainerDisabled: p.sunken,
  };
}

/** 边框、填充和三种状态色。完成用灰色加对勾，不用绿色。 */
function signals(p: Palette) {
  return {
    colorBorder: p.lineControl,
    colorBorderSecondary: p.line,
    colorSplit: p.line,
    colorFillAlter: p.sunken,
    colorFillSecondary: p.hover,
    controlItemBgHover: p.hover,
    controlItemBgActive: p.selected,
    controlItemBgActiveHover: p.selected,
    controlOutline: p.selected,
    // 出错。
    colorError: p.bad,
    colorErrorHover: p.bad,
    colorErrorActive: p.bad,
    colorErrorText: p.bad,
    colorErrorBg: p.badSoft,
    colorErrorBgHover: p.badSoft,
    colorErrorBorder: p.bad,
    colorErrorBorderHover: p.bad,
    // 快到期、要留意。
    colorWarning: p.warn,
    colorWarningHover: p.warn,
    colorWarningActive: p.warn,
    colorWarningText: p.warn,
    colorWarningBg: p.warnSoft,
    colorWarningBorder: p.warn,
    // 正常、完成。
    colorSuccess: p.good,
    colorSuccessHover: p.good,
    colorSuccessActive: p.good,
    colorSuccessText: p.good,
    colorSuccessBg: p.goodSoft,
    colorSuccessBorder: p.line,
  };
}

/** 组件库主题。手机上的小按钮也放大到 44，方便手指点。 */
export function antdTheme(isDark: boolean, isMobile = false) {
  const palette = isDark ? darkPalette : lightPalette;
  const colors = { ...surfaces(palette), ...signals(palette) };
  const token = {
    ...colors,
    fontFamily: 'var(--os-font)',
    borderRadius: 8,
    borderRadiusLG: 10,
    borderRadiusSM: 4,
    // 主要控件 44，行内小按钮电脑上 36。
    controlHeight: 44,
    controlHeightLG: 44,
    controlHeightSM: isMobile ? 44 : 36,
    boxShadow: palette.shadow,
    boxShadowSecondary: palette.shadow,
  };
  // 组件库会拿主色和状态色再推算一遍，深色下会偏暗，所以最后一步换回原值。
  const base = isDark ? theme.darkAlgorithm : theme.defaultAlgorithm;
  const fix: typeof base = (seed, map) => ({
    ...(map ?? base(seed)),
    ...colors,
  });
  return { algorithm: [base, fix] as [typeof base, typeof base], token };
}
