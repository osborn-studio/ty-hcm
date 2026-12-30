// 0009 合成原件仅在内存中绘制，无人像、印章和真实银行。
import type { Page } from '@playwright/test';

import { Buffer } from 'node:buffer';

import { documentNumber } from './applicant';

// 虚构卡号带前导零，按十进制校验位计算，避免误判为照片不清。
function card(index: number) {
  const body = `0000123456789${String(30 + index)}`;
  let sum = 0;
  for (const [position, digit] of [...body].entries()) {
    const value = Number(digit) * (position % 2 ? 1 : 2);
    sum += value > 9 ? value - 9 : value;
  }
  return body + String((10 - (sum % 10)) % 10);
}

// 同一场景只改指定因素。没有识别时仍使用内容一致的材料。
export function sample(index: number) {
  const printedName = index === 6 ? '林样甲' : undefined;
  return {
    bank: '合成银行', // 合成开户行
    corner: index === 5, // 卡片缺角
    glare: index === 2, // 卡号反光
    holder: index === 7 ? '' : printedName, // 初次上传的卡面姓名
    id: documentNumber(String(210 + index)), // 虚构证号
    name: `林样${'甲乙丙丁戊己庚辛壬'[index]}`, // 专号姓名
    number: card(index), // 员工填写
    phone: `1390000010${index}`, // 虚构电话
    printed: card(index === 1 ? 9 : index), // 卡面印字
    until: index === 3 ? '2020.12.31' : '2099.12.31', // 虚构有效期至
  };
}

type Sample = ReturnType<typeof sample>;

// 仅绘制测试字段和醒目标识。
function lines(s: Sample, slot: string): [number, number, string][] {
  if (slot === 'ID_FRONT')
    return [
      [45, 82, '合成身份证 · 人像面'],
      [60, 248, '姓名'],
      [320, 248, s.name],
      [60, 480, '证件号码'],
      [320, 480, s.id],
    ];
  if (slot === 'ID_BACK')
    return [
      [45, 82, '合成证件 · 有效期面'],
      [60, 248, '虚构测试单位'],
      [60, 480, '有效期至'],
      [490, 480, s.until],
    ];
  return cardLines(s, slot === 'BANK_CARD' ? s.holder : s.name);
}

// 卡号与持卡人分行，反光只覆盖卡号。
function cardLines(s: Sample, holder = s.name): [number, number, string][] {
  if (!holder)
    return [
      [45, 82, s.bank],
      [60, 248, '本卡未印姓名'],
      [60, 480, '卡号'],
      [265, 480, s.printed],
    ];
  return [
    [45, 82, s.bank],
    [60, 248, '持卡人'],
    [320, 248, holder],
    [60, 480, '卡号'],
    [265, 480, s.printed],
  ];
}

// 浏览器绘制只接收合成文字和反光开关，不依赖外部字体资源。
function draw({
  bright,
  corner,
  rows,
}: {
  bright: boolean;
  corner: boolean;
  rows: ReturnType<typeof lines>;
}) {
  const canvas = document.createElement('canvas');
  canvas.width = 1200;
  canvas.height = 680;
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error('无法绘制合成图');
  ctx.fillStyle = '#e5f0f6';
  ctx.fillRect(0, 0, 1200, 680);
  ctx.fillStyle = '#172b40';
  ctx.font = '54px "PingFang SC", Arial';
  for (const [x, y, value] of rows) {
    if (value.length === 18) ctx.font = '66px Arial';
    ctx.fillText(value, x, y);
  }
  ctx.fillStyle = '#9d3145';
  ctx.fillText('合成样本 · 无效', 60, 630);
  ctx.fillStyle = 'white';
  if (bright) ctx.fillRect(460, 350, 240, 230);
  if (corner) {
    ctx.fillStyle = 'black';
    ctx.fillRect(0, 0, 65, 65);
  }
  return canvas.toDataURL().split(',')[1] ?? '';
}

// 在隔离浏览器内画合成图，只把二进制交给本次文件选择。
export async function syntheticOriginal(page: Page, s: Sample, slot: string) {
  const content = await page.evaluate(draw, {
    bright: slot === 'BANK_CARD' && s.glare,
    corner: slot === 'BANK_CARD' && s.corner,
    rows: lines(s, slot),
  });
  return Buffer.from(content, 'base64');
}
