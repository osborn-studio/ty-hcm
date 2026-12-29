// 本人、代录和资料更正均使用相同的分块协议。
import { personnelGuard } from '../../stores/personnel';

const chunkSize = 40 * 1024; // 每个非末块必须恰好 40 KiB
const maximum = 20 * 1024 * 1024; // 每份材料最多 20 MiB
const png = [137, 80, 78, 71, 13, 10, 26, 10]; // 图片格式签名
const signatures = {
  png: { mime: 'image/png', head: png },
  jpg: { mime: 'image/jpeg', head: [255, 216, 255] },
  pdf: { mime: 'application/pdf', head: [37, 80, 68, 70, 45] },
};

// 使用标准接口按原始字节计算摘要。
async function digest(bytes: ArrayBuffer) {
  const hash = await crypto.subtle.digest('SHA-256', bytes);
  return Array.from(new Uint8Array(hash), (b) =>
    b.toString(16).padStart(2, '0'),
  ).join('');
}

// 文件名仅在本地取扩展名，不传递给业务服务。
async function checkFormat(file: File, imagesOnly: boolean) {
  const extension = /\.(png|jpg|jpeg|pdf)$/i
    .exec(file.name)?.[1]
    ?.toLowerCase();
  const format = extension === 'jpeg' ? 'jpg' : extension;
  const rule = signatures[format as keyof typeof signatures];
  const bytes = await file.slice(0, 8).arrayBuffer();
  // 本地检查扩展名、声明类型和文件头，真实内容仍由服务器校验。
  if (
    !rule ||
    (imagesOnly && format === 'pdf') ||
    (file.type && file.type !== rule.mime) ||
    !rule.head.every((v, i) => new Uint8Array(bytes)[i] === v)
  )
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  return extension;
}

// 文件大小和格式通过后才读取完整内容。
async function prepare(file: File, imagesOnly: boolean) {
  if (file.size > maximum)
    throw Object.assign(new Error('PER_FILE_TOO_LARGE'), { code: 413 });
  const extension = await checkFormat(file, imagesOnly);
  return {
    extension,
    size: String(file.size),
    digest: await digest(await file.arrayBuffer()),
    requestId: crypto.randomUUID(),
  };
}

type Header = Awaited<ReturnType<typeof prepare>>;
export type MaterialPart = {
  content?: string; // 仅发送当前块
  ordinal?: number; // 从一开始的序号
  partDigest?: string; // 当前块摘要
  phase: 'ATTACH' | 'BEGIN' | 'PART'; // 协议阶段
} & Header;

// 单块编码不拼接整份材料。
async function part(file: File, ordinal: number) {
  const offset = (ordinal - 1) * chunkSize;
  const bytes = await file.slice(offset, offset + chunkSize).arrayBuffer();
  return {
    ordinal,
    partDigest: await digest(bytes),
    content: btoa(String.fromCodePoint(...new Uint8Array(bytes))),
  };
}

// 仅在当前办理页保留未完成传输，回收后不能再次发送。
class Transfer<R> {
  private check = personnelGuard(); // 上传发起时的授权代次
  private header?: Header; // 原请求号与整件摘要
  private next = 0; // 已收到回执的下一块
  private pending?: Promise<R>; // 并发续传共用一次提交

  // 业务字段由调用方绑定，本层不复制原件。
  constructor(
    private file: File | undefined,
    private send: (part: MaterialPart) => Promise<R>,
    private imagesOnly: boolean,
  ) {}

  // 文件已经释放或授权失效时立即中断。
  private current() {
    this.check();
    if (!this.file) throw new DOMException('上传已取消', 'AbortError');
    return this.file;
  }

  // 归单丢失回执，按协议原号查询归单结果。
  private async run() {
    const file = this.current();
    const header = (this.header ??= await prepare(file, this.imagesOnly));
    if (!this.next) await this.transmit({ ...header, phase: 'BEGIN' });
    while (this.next <= Math.ceil(file.size / chunkSize)) {
      const data = await part(file, this.next);
      await this.transmit({ ...header, ...data, phase: 'PART' });
    }
    const result = await this.transmit({ ...header, phase: 'ATTACH' });
    this.cancel();
    return result;
  }

  // 只在当前块得到成功回执后前移，失败可原样重试。
  private async transmit(input: MaterialPart) {
    this.current();
    const result = await this.send(input);
    this.current();
    this.next++;
    return result;
  }

  // 取消不再发送后续分块。
  cancel() {
    this.file = undefined;
    this.header = undefined;
  }

  // 成功或取消后释放文件；失败保留下一块序号。
  resume() {
    return (this.pending ??= this.run().finally(() => {
      this.pending = undefined;
    }));
  }
}

// 同一实例支持中断续传，换照必须新建实例。
export function materialUpload<R>(
  file: File,
  send: (part: MaterialPart) => Promise<R>,
  imagesOnly = false,
) {
  return new Transfer(file, send, imagesOnly);
}
