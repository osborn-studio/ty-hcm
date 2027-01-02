// 浏览器测试结果记录器。每条用例写一行到 CHECK_TSV，列为 文件、用例、结果、毫秒、行号、原因。
// 仍按仓库 round-reporter 的规则判定本阶段：有失败、跳过、没跑到或一条都没命中都算没过。
import { appendFileSync } from 'node:fs';

const out = process.env.CHECK_TSV;
// 去掉颜色和换行，只留能看出卡在哪一步的几行。登录口令已由测试自己遮掉。
const plain = (text) => String(text ?? '').replaceAll(/\u001B\[\d+m/g, '');
function reason(error) {
  if (!error) return '';
  const keep = plain(error.message).split('\n').map((l) => l.trim()).filter((l) => /^(?:\w*Error|Locator|Expected|Received|waiting for|- waiting for|- element is not|- <)/.test(l));
  const mark = plain(error.snippet).split('\n').find((l) => l.startsWith('>'));
  return [...keep.slice(0, 5), mark?.replace(/^>\s*\d+\s*\|\s*/, '代码 ')].filter(Boolean).join(' ¦ ').replaceAll(/\s+/g, ' ').slice(0, 600);
}
export default class {
  bad = false; // 有没过或没跑到的
  total = 0; // 已经写出的条数
  onTestEnd(test, result) {
    this.total++;
    // 条件跳过带 skip 标注。同一串前一条没过，后面的没有标注，记成没跑到。
    const skipped = test.annotations.some((a) => a.type === 'skip' || a.type === 'fixme');
    const state = { failed: '失败', interrupted: '没跑到', passed: '通过', skipped: skipped ? '跳过' : '没跑到', timedOut: '失败' }[result.status];
    if (state !== '通过') this.bad = true;
    const at = result.error?.location ?? test.location;
    const line = [test.location.file.split('/').pop(), test.titlePath().slice(3).join(' › '), state, result.duration, `${at.file.split('/').pop()}:${at.line}`, state === '失败' ? reason(result.error) : ''].join('\t');
    if (out) appendFileSync(out, `${line}\n`);
    console.log(`${state} ${test.title} ${result.duration}ms ${state === '失败' ? `${at.file.split('/').pop()}:${at.line}` : ''}`);
  }
  onEnd(result) {
    if (!this.total || this.bad || result.status !== 'passed') return { status: 'failed' };
  }
  onError(error) { console.log(`加载错误 ${plain(error.message).split('\n')[0]}`); }
}
