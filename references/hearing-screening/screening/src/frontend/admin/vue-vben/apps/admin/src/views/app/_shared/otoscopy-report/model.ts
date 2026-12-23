import type {
  screeningservicev1_GetOtoscopyImagesResponse,
  screeningservicev1_OtoscopyImage,
  screeningservicev1_OtoscopyReport,
} from '#/api';

/** 耳镜图片按规范侧别分组后的展示模型。 */
export interface OtoscopyImageGroups {
  left: screeningservicev1_OtoscopyImage[];
  right: screeningservicev1_OtoscopyImage[];
  unknown: screeningservicev1_OtoscopyImage[];
}

/** 清理可选医疗文本，空白值不进入展示层。 */
export function otoscopyText(value?: string): string {
  return value?.trim() ?? '';
}

/** 选择图片的拍摄时间，兼容旧接口仅有 Action 时间。 */
export function otoscopyImageTime(
  image: screeningservicev1_OtoscopyImage,
): string {
  return otoscopyText(image.capturedAt) || otoscopyText(image.actionTime);
}

/** 按左右耳及未标侧别分组，并保持各组原始顺序。 */
export function groupOtoscopyImages(
  images?: screeningservicev1_OtoscopyImage[],
): OtoscopyImageGroups {
  const groups: OtoscopyImageGroups = { left: [], right: [], unknown: [] };
  for (const image of images ?? []) {
    if (!otoscopyText(image.dataUri)) continue;
    const side = otoscopyText(image.side).toLowerCase();
    if (side === 'left') groups.left.push(image);
    else if (side === 'right') groups.right.push(image);
    else groups.unknown.push(image);
  }
  return groups;
}

/** 判断报告是否包含可展示的评语或图片。 */
export function hasOtoscopyContent(
  report: screeningservicev1_OtoscopyReport,
): boolean {
  if (otoscopyText(report.reportComment)) return true;
  const groups = groupOtoscopyImages(report.images);
  return groups.left.length + groups.right.length + groups.unknown.length > 0;
}

/** 新接口优先，旧 images 数组兼容为一份报告。 */
export function normalizeOtoscopyReports(
  source?: Partial<screeningservicev1_GetOtoscopyImagesResponse>,
): screeningservicev1_OtoscopyReport[] {
  const reports = (source?.reports ?? []).filter((report) =>
    hasOtoscopyContent(report),
  );
  if (reports.length > 0) return reports;
  const images = (source?.images ?? []).filter((image) =>
    Boolean(otoscopyText(image.dataUri)),
  );
  if (images.length === 0) return [];
  return [
    {
      deviceFileId: images[0]?.deviceFileId,
      images,
    },
  ];
}
