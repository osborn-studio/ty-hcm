// 统一变量只有一份。框架变量和组件库主题都要和它一致，浅深两套的对比度逐项重算。
import { defaultConfig } from 'ant-design-vue/es/theme/internal';
import { beforeEach, describe, expect, it } from 'vitest';

import { antdTheme } from '..';
import { savedMode } from '../saved-mode';
import { contrast, readBlock, readCss, toHex } from './colors';

const bridgeCss = readCss('bridge.css');
const tokensCss = readCss('tokens.css');

const light = readBlock(tokensCss, ':root');
const dark = { ...light, ...readBlock(tokensCss, '.dark') };
const sets = [
  { name: '浅色', isDark: false, values: light, block: ':root' },
  {
    name: '深色',
    isDark: true,
    values: dark,
    block: ':root.dark[data-theme]',
  },
];

describe('统一变量', () => {
  it('沿用定稿的主色、底色和状态色', () => {
    expect(light['--os-action']).toBe('#1b4fd8');
    expect(light['--os-bg']).toBe('#f3f5f8');
    expect(light['--os-bad']).toBe('#a6280f');
    expect(dark['--os-action']).toBe('#8fb0ff');
    expect(dark['--os-surface']).toBe('#181c23');
  });

  it('深色把每个颜色都重新给值，不漏用浅色', () => {
    const names = Object.keys(light).filter((name) =>
      light[name]?.startsWith('#'),
    );
    const own = readBlock(tokensCss, '.dark');
    expect(names.filter((name) => !own[name])).toEqual([]);
  });
});

describe.each(sets)('$name对比度', ({ values }) => {
  const grounds = ['bg', 'surface', 'sunken', 'hover', 'selected'];

  it.each(['ink', 'ink-2', 'ink-3'])('%s 在五种底色上不低于 4.5', (ink) => {
    const low = grounds.filter(
      (ground) =>
        contrast(values[`--os-${ink}`], values[`--os-${ground}`]) < 4.5,
    );
    expect(low).toEqual([]);
  });

  it.each(['bad', 'warn', 'good', 'note', 'agent'])(
    '%s 在自己的浅底和白底上不低于 4.5',
    (kind) => {
      const ink = values[`--os-${kind}`];
      expect(contrast(ink, values[`--os-${kind}-soft`])).toBeGreaterThan(4.5);
      expect(contrast(ink, values['--os-surface'])).toBeGreaterThan(4.5);
    },
  );

  it('按钮字、蓝块字、提示字都清楚，控件边框不低于 3', () => {
    const pairs = [
      ['on-action', 'action', 4.5],
      ['on-action', 'action-hover', 4.5],
      ['on-slab', 'slab', 4.5],
      ['on-slab-2', 'slab', 4.5],
      ['on-toast', 'toast', 4.5],
      ['line-control', 'surface', 3],
      ['focus', 'surface', 3],
    ] as const;
    for (const [ink, ground, least] of pairs)
      expect(
        contrast(values[`--os-${ink}`], values[`--os-${ground}`]),
        `${ink} / ${ground}`,
      ).toBeGreaterThanOrEqual(least);
  });
});

describe.each(sets)('$name接到框架', ({ values, block, isDark }) => {
  it('框架变量换算后和统一变量是同一个颜色', () => {
    const bridge = readBlock(bridgeCss, block);
    const expected = {
      '--background': '--os-surface',
      '--background-deep': '--os-bg',
      '--foreground': '--os-ink',
      '--card': '--os-surface',
      '--popover': '--os-surface',
      '--muted-foreground': '--os-ink-2',
      '--primary': '--os-action',
      '--primary-foreground': '--os-on-action',
      '--destructive': '--os-bad',
      '--success': '--os-good',
      '--warning': '--os-warn',
      '--accent': '--os-hover',
      '--border': '--os-line',
      '--input': '--os-line-control',
      '--ring': '--os-focus',
      '--header': '--os-surface',
      '--sidebar': '--os-surface',
    };
    for (const [name, source] of Object.entries(expected))
      expect(toHex(bridge[name]), name).toBe(values[source]);
  });

  it('组件库主题取同一组颜色', () => {
    const { token } = antdTheme(isDark);
    const expected = {
      colorPrimary: '--os-action',
      colorPrimaryHover: '--os-action-hover',
      colorText: '--os-ink',
      colorTextSecondary: '--os-ink-2',
      colorBgContainer: '--os-surface',
      colorBgLayout: '--os-bg',
      colorBorder: '--os-line-control',
      colorBorderSecondary: '--os-line',
      colorError: '--os-bad',
      colorWarning: '--os-warn',
      colorSuccess: '--os-good',
      colorTextLightSolid: '--os-on-action',
      controlItemBgActive: '--os-selected',
    } as const;
    for (const [name, source] of Object.entries(expected))
      expect(token[name as keyof typeof expected], name).toBe(values[source]);
  });

  it('组件库自己再推算一遍以后，颜色也不变', () => {
    const { algorithm, token } = antdTheme(isDark);
    const seed = { ...defaultConfig.token, ...token };
    const [base, fix] = algorithm;
    const map = fix(seed, base(seed));
    expect(map.colorPrimary).toBe(values['--os-action']);
    expect(map.colorError).toBe(values['--os-bad']);
    expect(map.colorWarning).toBe(values['--os-warn']);
    expect(map.colorSuccess).toBe(values['--os-good']);
    expect(map.colorInfo).toBe(values['--os-action']);
  });
});

describe('控件尺寸', () => {
  it('主要控件 44，行内小按钮电脑 36、手机 44', () => {
    expect(antdTheme(false).token.controlHeight).toBe(44);
    expect(antdTheme(false).token.controlHeightSM).toBe(36);
    expect(antdTheme(false, true).token.controlHeightSM).toBe(44);
  });
});

describe('浅深色偏好', () => {
  beforeEach(() => localStorage.clear());

  it('第一次打开用浅色，选过以后沿用本人的选择', () => {
    expect(savedMode('demo')).toBe('light');
    localStorage.setItem(
      'demo-preferences-theme',
      JSON.stringify({ value: 'dark' }),
    );
    expect(savedMode('demo')).toBe('dark');
  });

  it('保存的内容不认识时回到浅色', () => {
    localStorage.setItem(
      'demo-preferences-theme',
      JSON.stringify({ value: 'pink' }),
    );
    expect(savedMode('demo')).toBe('light');
  });
});
