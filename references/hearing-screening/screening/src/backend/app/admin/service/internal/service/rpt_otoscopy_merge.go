package service

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 耳镜 PDF 合并（计划 203834 任务 0008）。
// 报告生成时取该受试记录**最新一份**耳镜 PDF 整页追加到报告末尾。
//
// 全流程 best-effort：函数签名不返回 error，任何异常一律返回原始报告字节，
// 保证「耳镜有问题」永远不会导致「报告生成失败」。
// 降级矩阵（对应任务文档）：
//   - 无耳镜记录        → 静默跳过（log.Info，非异常）
//   - MinIO 读取失败    → log.Error + 降级
//   - 耳镜 PDF 损坏     → log.Error + 降级（pdfcpu 会 panic，由 recover 兜住）
//   - 合并后超体积上限  → log.Error + 降级（不让报告整体失败）
//
// ⚠️ owner 决策：上传晚于报告生成时，该版本报告不含耳镜，需在 RPT 页手动重新生成（无自动补偿）。

// summaryHasOtoscopyImages 判断报告正文是否已内联渲染设备 XML 解析出的耳镜图片。
// 任一设备文件节含至少一张耳镜图即视为已内联,此时不再追加医生上传的耳镜 PDF。
func summaryHasOtoscopyImages(data *ReportSummaryData) bool {
	if data == nil || data.Test == nil {
		return false
	}
	for _, file := range data.Test.Files {
		if file.Otoscopy != nil && len(file.Otoscopy.GetImages()) > 0 {
			return true
		}
	}
	return false
}

// mergeOtoscopy 把最新一份耳镜 PDF 追加到报告末尾；任何异常返回原 base。
func (s *RptReportService) mergeOtoscopy(ctx context.Context, base []byte, subjectID uint32) []byte {
	// 取最新一份存档（无记录返回 nil,nil）
	record, err := s.otoscopyRepo.GetLatestBySubjectID(ctx, subjectID)
	if err != nil {
		s.log.Errorf("查询耳镜报告失败 subjectId=%d(降级为不合并): %v", subjectID, err)
		return base
	}
	if record == nil {
		// 未上传耳镜是常态，不是异常
		s.log.Infof("受试记录无耳镜报告存档 subjectId=%d，跳过合并", subjectID)
		return base
	}
	otoscopy, ok := s.fetchOtoscopyBytes(ctx, record)
	if !ok {
		return base
	}
	return s.appendOtoscopyPages(base, otoscopy, record)
}

// fetchOtoscopyBytes 从对象存储取回耳镜 PDF 字节（含三方调用前后日志）；失败返回 ok=false。
func (s *RptReportService) fetchOtoscopyBytes(ctx context.Context, record *ent.RptOtoscopyReport) ([]byte, bool) {
	ref := ossObjectRef{Bucket: record.Bucket, Key: record.ObjectKey}
	s.log.Infof("【检测报告管理】调用远程接口-MinIO读取, 请求=bucket:%s key:%s", ref.Bucket, ref.Key)
	data, err := fetchOSSObject(ctx, s.mc, ref)
	if err != nil {
		s.log.Errorf("【检测报告管理】调用远程接口-MinIO读取, 响应=失败 key=%s(降级为不合并): %v", ref.Key, err)
		return nil, false
	}
	s.log.Infof("【检测报告管理】调用远程接口-MinIO读取, 响应=ok size=%d", len(data))
	return data, true
}

// appendOtoscopyPages 执行合并并做体积闸门；失败或超限返回原 base。
func (s *RptReportService) appendOtoscopyPages(base, otoscopy []byte, record *ent.RptOtoscopyReport) []byte {
	merged, err := mergePDFBytes(base, otoscopy)
	if err != nil {
		s.log.Errorf("耳镜报告合并失败 key=%s(降级为不合并): %v", record.ObjectKey, err)
		return base
	}
	// 体积闸门：合并后超上限则回退原报告，宁可少耳镜也不让报告失败（R-06）
	if len(merged) > rptReportMaxSize {
		s.log.Errorf("合并耳镜后体积 %d 超过上限 %d，降级为不含耳镜的报告 key=%s",
			len(merged), rptReportMaxSize, record.ObjectKey)
		return base
	}
	s.log.Infof("耳镜报告已合并 key=%s 合并后体积=%d", record.ObjectKey, len(merged))
	return merged
}

// mergePDFBytes 用 pdfcpu 顺序合并两份 PDF（base 在前，extra 追加在后）。
// ⚠️ 两处 pdfcpu 硬约束（0007 实测）：
//  1. 配置绝不能传 nil（会 nil pointer panic），统一走 pdfConfig()；
//  2. 对结构损坏的 PDF 是 panic 而非返回 error，必须 recover 转成 error 返回。
func mergePDFBytes(base, extra []byte) (out []byte, err error) {
	// panic 转 error，交由调用方按 best-effort 降级
	defer func() {
		if r := recover(); r != nil {
			out = nil
			err = errPDFMergePanic(r)
		}
	}()
	var buf bytes.Buffer
	readers := []io.ReadSeeker{bytes.NewReader(base), bytes.NewReader(extra)}
	// dividerPage=false：直接拼接，不插分隔页（owner 原话「合并拼接进最终报告里」）
	if err = api.MergeRaw(readers, &buf, false, pdfConfig()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// errPDFMergePanic 把 pdfcpu 抛出的 panic 值包装为普通 error。
func errPDFMergePanic(r any) error {
	return fmt.Errorf("pdfcpu 合并 panic: %v", r)
}
