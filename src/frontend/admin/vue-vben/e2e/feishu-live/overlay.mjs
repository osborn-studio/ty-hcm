// 生成两份编译映射：造数程序和联调用的后端。只写自己的目录，不改仓库里的正式代码。
import { mkdirSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import process from 'node:process';
import { fileURLToPath } from 'node:url';

const [backend, root, feishuPort, seedDb] = process.argv.slice(2);
const service = join(backend, 'app/admin/service');
const tests = join(service, 'internal/server');
const here = fileURLToPath(new URL('.', import.meta.url));
const personnel = join(here, '../personnel');
const copies = join(root, 'overlay');
mkdirSync(copies, { recursive: true });

// 端口和库名会写进代码副本，格式不对就停。
if (!/^[1-9]\d{3,4}$/.test(feishuPort) || !/^hrm_feishu_[a-z]+$/.test(seedDb))
  throw new Error('模拟飞书端口或造数库名不对');

/** 换掉副本里的内容。次数与预期不同说明代码已经变了，要人重新核对。 */
function rewrite(file, pattern, replacement, times) {
  const source = readFileSync(file, 'utf8');
  const found = source.match(pattern)?.length ?? 0;
  if (found !== times)
    throw new Error(`请重新核对编译映射 ${basename(file)}，找到 ${found} 处`);
  const copy = join(copies, basename(file));
  writeFileSync(copy, source.replaceAll(pattern, replacement));
  return copy;
}

/** 写出 go build 读取的映射文件。 */
function save(name, Replace) {
  writeFileSync(join(root, name), JSON.stringify({ Replace }));
}

// 后端：只把两条外呼地址换到本机，原主机名留在路径里供模拟飞书核对。授权页仍是官方地址。
const client = join(service, 'internal/feishu/client.go');
save('server-overlay.json', {
  [client]: rewrite(
    client,
    /(?<=(?:tokenAddress|personAddress)\s+= ")https:\/\//g,
    `http://127.0.0.1:${feishuPort}/`,
    2,
  ),
});

// 造数：测试夹具把库名写死为共用测试库，这里换成联调自己的库。
const seed = {};
for (const [file, times] of [
  [join(service, 'internal/localdb/local.go'), 2],
  [join(tests, 'per_docket_guard_0014_test.go'), 2],
  [join(tests, 'per_pool_0015_test.go'), 1],
])
  seed[file] = rewrite(file, /plat_test/g, seedDb, times);

// 人事页面夹具、预览补充样本和本目录的造数入口一起编译。
for (const name of readdirSync(personnel))
  if (name.endsWith('_test.go'))
    seed[join(tests, `feishu_live_${name}`)] = join(personnel, name);
// 人事夹具让登录时刻跟着业务日走，要在登录包里补一个只供验收用的入口。
seed[join(service, 'internal/identity/login_clock_browser.go')] = join(
  personnel,
  'login_clock.go',
);
seed[join(tests, 'feishu_live_samples_test.go')] = join(
  personnel,
  'manual/samples_test.go',
);
// 预览的造数入口只认 plat_test，换成本目录的造数库。
seed[join(tests, 'feishu_live_manual_test.go')] = rewrite(
  join(personnel, 'manual/seed_test.go'),
  /"plat_test"/g,
  `"${seedDb}"`,
  1,
);
seed[join(tests, 'feishu_live_seed_test.go')] = join(here, 'seed_test.go');
save('seed-overlay.json', seed);
