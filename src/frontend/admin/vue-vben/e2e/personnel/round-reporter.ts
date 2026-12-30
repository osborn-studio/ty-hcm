// 记录执行过的测试标题、结果与断言位置，不记录请求、表单、附件或失败页面快照。
import type {
  FullResult,
  Reporter,
  TestCase,
  TestResult,
} from '@playwright/test/reporter';

import { appendFileSync } from 'node:fs';
import { join } from 'node:path';
import process from 'node:process';

export default class RoundReporter implements Reporter {
  private incomplete = false; // 跳过、重试或失败
  private total = 0; // 已执行的标题
  // 不将跳过、无命中或未完成计为通过。
  async onEnd(result: FullResult) {
    if (!this.total || this.incomplete || result.status !== 'passed')
      return { status: 'failed' as const };
  }
  // 仅保存文件名与位置，错误文本可能含表单原值。
  onTestEnd(test: TestCase, result: TestResult) {
    this.total++;
    if (result.status !== 'passed' || result.retry !== 0)
      this.incomplete = true;
    const line = result.error?.location?.line ?? test.location.line;
    const record = [
      result.status,
      test.title,
      test.location.file.split('/').pop(),
      line,
      result.duration,
      ...test.annotations
        .map((x) => x.description)
        .filter((s) => /^(?:ELIGIBLE|INVALID)\/\d+\/\d+$/.test(s ?? '')),
    ].join('\t');
    const root = process.env.PER_RUN;
    if (!root || !/^\/tmp\/per0018\.\w+$/.test(root))
      throw new Error('缺隔离目录');
    appendFileSync(join(root, 'steps.tsv'), `${record}\n`, {
      mode: 0o600,
    });
    process.stdout.write(`${record}\n`);
  }
}
