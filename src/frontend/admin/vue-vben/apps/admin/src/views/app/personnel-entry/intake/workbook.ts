// 新员工和在职名单共用工作簿传输，不处理原文件名或保存资料。
const chunkSize = 40 * 1024; // 非末块的固定字节数
const signature = [80, 75, 3, 4]; // XLSX 文件头

// 客户端只查容器，模板、工作表和总行数由后端验证。
async function checked(file: File) {
  if (file.size > 20 * 1024 * 1024)
    throw Object.assign(new Error('PER_FILE_SIZE'), { code: 413 });
  const data = new Uint8Array(await file.arrayBuffer());
  if (!/\.xlsx$/i.test(file.name) || !signature.every((b, i) => data[i] === b))
    throw Object.assign(new Error('PER_WORKBOOK'), { code: 400 });
  return data;
}

// 文件和单块均按原始字节计算摘要。
async function digest(data: Uint8Array) {
  const bytes = await crypto.subtle.digest('SHA-256', new Uint8Array(data));
  return [...new Uint8Array(bytes)]
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('');
}

// 分段转成二进制字符串，再一次编码，以免中间出现补齐字符。
export async function workbook(file: File) {
  const data = await checked(file);
  const parts: string[] = [];
  for (let i = 0; i < data.length; i += chunkSize)
    parts.push(String.fromCodePoint(...data.subarray(i, i + chunkSize)));
  return btoa(parts.join(''));
}

// 新员工按整本声明后逐块传输，回执确认后才前移。
export async function uploadSource(file: File) {
  const bytes = await checked(file);
  const header = { digest: await digest(bytes), size: String(bytes.length) };
  return { header, file, send: chunks(bytes) };
}

interface Block {
  ordinal: number; // 块号
  content: string; // 块数据
  digest: string; // 块摘要
}

// 当前块只有一次编码，不跨文件保留。
async function block(bytes: Uint8Array, ordinal: number): Promise<Block> {
  const data = bytes.subarray((ordinal - 1) * chunkSize, ordinal * chunkSize);
  return {
    ordinal,
    digest: await digest(data),
    content: btoa(String.fromCodePoint(...data)),
  };
}

// 向接收端逐块发送摘要及序号。
function chunks(bytes: Uint8Array) {
  let ordinal = 0; // 零表示尚未声明
  return async (
    begin: () => Promise<void>,
    part: (body: Block) => Promise<void>,
  ) => {
    if (!ordinal) {
      await begin();
      ordinal++;
    }
    // 保留尚未收到回执的序号。
    while (ordinal <= Math.ceil(bytes.length / chunkSize)) {
      await part(await block(bytes, ordinal));
      ordinal++;
    }
  };
}

// 仅下载后端返回的模板或专用脱敏问题清单。
export function downloadReport(reply: { content?: string }, title: string) {
  const { content } = reply;
  if (!content) throw Object.assign(new Error('PER_WORKBOOK'), { code: 400 });
  const bytes = Uint8Array.from(atob(content), (c) => c.codePointAt(0) ?? 0);
  if (!signature.every((b, i) => bytes[i] === b))
    throw Object.assign(new Error('PER_WORKBOOK'), { code: 400 });
  const anchor = document.createElement('a');
  anchor.href = URL.createObjectURL(
    new Blob([bytes], {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    }),
  );
  anchor.download = `${title}.xlsx`;
  try {
    anchor.click();
  } finally {
    URL.revokeObjectURL(anchor.href);
  }
}
