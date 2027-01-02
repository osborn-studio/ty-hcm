// 交上去之前先把手机给的文件整理好：苹果照片换成 JPG，没有扩展名的按内容补上。
const longest = 4096; // 手机画布放得下的最长边
const quality = 0.92; // 证件上的小字仍看得清

// 苹果照片开头的格式标记。
const brands = new Set([
  'heic',
  'heif',
  'heim',
  'heis',
  'heix',
  'hevc',
  'mif1',
  'msf1',
]);

// 文件开头的几个字节，用来认出没有扩展名的文件。
const heads = [
  { bytes: [255, 216, 255], extension: 'jpg', type: 'image/jpeg' },
  { bytes: [137, 80, 78, 71], extension: 'png', type: 'image/png' },
  { bytes: [37, 80, 68, 70], extension: 'pdf', type: 'application/pdf' },
];

/** 这台手机打不开的照片。 */
export class UnreadablePhoto extends Error {}

/** 名称、类型和内容任意一处写着是苹果照片就算。 */
function isApple(file: File, head: Uint8Array) {
  const mark = String.fromCodePoint(...head.slice(4));
  return (
    /\.hei[cf]$/i.test(file.name) ||
    /^image\/hei[cf]/i.test(file.type) ||
    (mark.startsWith('ftyp') && brands.has(mark.slice(4)))
  );
}

/** 用系统自己的能力打开照片，再画到画布上。 */
async function draw(url: string) {
  const image = new Image();
  image.src = url;
  await image.decode();
  const { naturalHeight: height, naturalWidth: width } = image;
  const scale = Math.min(1, longest / Math.max(width, height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(width * scale);
  canvas.height = Math.round(height * scale);
  const pen = canvas.getContext('2d');
  pen?.drawImage(image, 0, 0, canvas.width, canvas.height);
  return new Promise<Blob | null>((resolve) => {
    canvas.toBlob(resolve, 'image/jpeg', quality);
  });
}

/** 换成 JPG。打不开时由页面说明原因，不带出文件名。 */
async function convert(file: File) {
  const url = URL.createObjectURL(file);
  try {
    const blob = await draw(url);
    if (!blob) throw new UnreadablePhoto();
    return new File([blob], 'photo.jpg', { type: 'image/jpeg' });
  } catch {
    throw new UnreadablePhoto();
  } finally {
    URL.revokeObjectURL(url);
  }
}

/** 整理一份文件。已经合适的原样返回，真正的检查仍在上传时做。 */
export async function readyPhoto(file: File) {
  const head = new Uint8Array(await file.slice(0, 12).arrayBuffer());
  if (isApple(file, head)) return convert(file);
  // 安卓相册给的名字可能只有一串编号。
  if (/\.\w{2,5}$/.test(file.name)) return file;
  const found = heads.find(({ bytes }) =>
    bytes.every((value, index) => head[index] === value),
  );
  if (!found) return file;
  return new File([file], `photo.${found.extension}`, { type: found.type });
}
