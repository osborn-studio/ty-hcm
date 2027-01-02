// 给出全部组名，人事组来自仓库的分组命令，组织平台组来自 platform.sh。only.txt 存在时只取里面写的组。
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = fileURLToPath(new URL('.', import.meta.url));
const front = join(here, '../../src/frontend/admin/vue-vben');
const lines = (command, args) => execFileSync(command, args, { encoding: 'utf8' }).split('\n').filter(Boolean);
/** 全部组名，先人事后组织平台。 */
export const every = [
  ...lines('node', [join(here, 'list.mjs'), front]).map((l) => l.split('\t')[0]),
  ...lines('bash', [join(here, 'platform.sh'), '--list']),
];
// 重名时后一组会被前一组顶替而没有真跑，直接停下。
const twice = every.filter((n, i) => every.indexOf(n) !== i);
if (twice.length > 0) throw new Error(`组名重复 ${twice.join(' ')}`);
/** 这一轮要跑的组名。写错组名直接停下，不当作跑过。 */
export function wanted() {
  const file = join(here, 'only.txt');
  if (!existsSync(file)) return every;
  const names = readFileSync(file, 'utf8').split(/\s+/).filter(Boolean);
  const wrong = names.filter((n) => !every.includes(n));
  if (names.length === 0 || wrong.length > 0) throw new Error(`没有这些组 ${wrong.join(' ')}`);
  return names;
}
