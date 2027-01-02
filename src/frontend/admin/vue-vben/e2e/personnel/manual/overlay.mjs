// 人工环境独占编译映射。匹配失败时停止，避免版本变化后用错时钟或授权。
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import process from 'node:process';
import { fileURLToPath } from 'node:url';

const [backend, root] = process.argv.slice(2);
const base = join(backend, 'app/admin/service');
const folder = fileURLToPath(new URL('.', import.meta.url));
const path = join(root, 'overlay.json');
const { Replace } = JSON.parse(readFileSync(path, 'utf8'));

// 只改私有目录中的编译副本，不改变仓库服务及其他试走的时间。
function overlay(file, needle, replacement) {
  const original = join(base, file);
  const parts = readFileSync(original, 'utf8').split(needle);
  if (parts.length !== 2) throw new Error(`请复核人工环境映射 ${file}`);
  const copy = join(root, file.split('/').pop());
  writeFileSync(copy, parts.join(replacement));
  Replace[original] = copy;
}

// 夹具的直授在生成批准依据前统一按一年申请，仍走平台预览和确认。
Replace[join(base, 'internal/server/manual_seed_test.go')] = join(
  folder,
  'seed_test.go',
);
// 补充样本只随人工环境编译，不进入自动用例。
Replace[join(base, 'internal/server/manual_samples_test.go')] = join(
  folder,
  'samples_test.go',
);
overlay(
  'internal/server/per_grant_proof_test.go',
  'func directApproval(t *testing.T, f *fixture, q object) object {',
  'func directApproval(t *testing.T, f *fixture, q object) object {\n manualGrant(t,q)',
);
overlay(
  'internal/server/per_grant_bootstrap_test.go',
  'from.Add(72 * time.Hour)',
  'from.AddDate(1, 0, 1)',
);

// 正式服务使用同一业务偏移计算锁内时刻和定时任务扫描上限。
Replace[join(base, 'cmd/server/manual_clock.go')] = join(folder, 'clock.go');
overlay(
  'cmd/server/main.go',
  'stop := startServeJobs(db.Client)',
  'manualClock(db.Client)\n stop := startServeJobs(db.Client)',
);
overlay(
  'cmd/server/personnel_export_cleanup.go',
  'db, time.Now())',
  'db, manualTime(time.Now()))',
);
writeFileSync(path, JSON.stringify({ Replace }));
