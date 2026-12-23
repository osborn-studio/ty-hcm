package service

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"

	kratosLog "github.com/go-kratos/kratos/v2/log"
	"github.com/go-pdf/fpdf"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/assets"
)

// 渲染常量(RPT-R43:A4 纵向,页眉页脚,中文内嵌字体)
const (
	rptFontFamily   = "NotoSansSC" // 内嵌中文字体族名
	rptPageMargin   = 12.0         // 页边距(mm)
	rptContentWidth = 186.0        // A4 宽 210 - 双侧边距
	rptLineHeight   = 6.5          // 常规行高(mm)

	rptOtoscopyColumnGap      = 6.0  // 耳镜左右列间距(mm)
	rptOtoscopyImageMaxHeight = 62.0 // 单张耳镜图最大高度(mm)
	rptOtoscopyTextLineHeight = 5.0  // 耳镜图注行高(mm)
	rptOtoscopyRowGap         = 3.0  // 耳镜图文行间距(mm)
)

// ReportSummaryData 报告汇总数据(三部分,PRD §5.3 内容规范)。
// 装配器与渲染器共用同一结构(RPT-R33 一份装配两个出口)。
// D-09:筛查结论章节已移出报告出口(判定与报告记录结论落列保留,见 rpt_verdict.go)。
type ReportSummaryData struct {
	Header  ReportHeaderData  // 报告抬头
	Subject ReportSubjectData // 一、受试信息
	Survey  *ReportSurveyData // 二、问卷信息(nil=暂无数据)
	Test    *ReportTestData   // 三、XML 数据详情(nil=暂无数据)
	PTA     *ReportPTAData    // 左右耳纯音平均听阈(nil=未测,渲染于受试信息后)
}

// ReportPTAData 左右耳纯音平均听阈(PTA,500/1000/2000/4000 Hz 四频均值)。
type ReportPTAData struct {
	RightPTA string // 右耳 PTA 展示值(dB HL,空串=未测)
	LeftPTA  string // 左耳 PTA 展示值(dB HL,空串=未测)
}

// ReportHeaderData 报告抬头数据(展示串由装配器格式化,渲染器不做业务加工)。
type ReportHeaderData struct {
	ActivityName string // 活动名称
	SessionRange string // 场次日期区间展示串
	PlaceName    string // 活动地点
	SubjectNo    string // 受试者编号(HS 号,页眉复用)
	Version      string // 报告版本展示串(如 v1)
	GeneratedAt  string // 生成时间展示串(北京时间,页脚复用)
}

// ReportSubjectData 受试信息章节(五个可选字段空串表示不展示)。
type ReportSubjectData struct {
	SubjectNo      string // 受试者编号
	Name           string // 姓名
	Age            string // 年龄
	Gender         string // 性别
	Phone          string // 联系方式
	AcceptFollowUp string // 是否接受回访
	ScreenedAt     string // 筛查时间(完成检测时刻)
}

// ReportSubjectRow 受试信息章节的一条可展示字段。
type ReportSubjectRow struct {
	Label string // 字段标签
	Value string // 展示值
}

// ReportQAItem 问卷单题(题干快照 + 作答展示串 + 选项文案)。
type ReportQAItem struct {
	Title string // 题干
	Value string // 作答内容(选项值锚点,保留)
	Label string // 选项文案(单选/多选/复合;空=无选项概念或未匹配,前端回退 Value)
}

// qaDisplayText 问卷作答展示串(选项文案 Label 优先,空则回退 Value:TEXT/未匹配场景)。
func qaDisplayText(qa ReportQAItem) string {
	if qa.Label != "" {
		return qa.Label
	}
	return qa.Value
}

// ReportSurveyData 问卷信息章节。
type ReportSurveyData struct {
	Items      []ReportQAItem // 逐题问答
	TotalScore string         // 总分
	LevelName  string         // 等级
	Advice     string         // 建议
}

// ReportXmlTable XML 明细表格(与设备格式解耦的通用模型:标题+表头+行)。
type ReportXmlTable struct {
	Title   string     // 表标题(如 右耳 · 气导 / 鼓室图参数 / DP-Gram)
	Headers []string   // 表头
	Rows    [][]string // 数据行(单元格已格式化为字符串,空值置"-")
}

// ReportXmlAction 单个测量 Action 的解析明细。
type ReportXmlAction struct {
	CategoryName string                 // 测量类别中文名
	DataType     string                 // 数据类型
	ActionTime   string                 // 测量时间(设备原文)
	Note         string                 // 无结构化明细/解析不可读时的兜底说明
	Tables       []ReportXmlTable       // 强类型明细表(兜底场景为空)
	Audiogram    *screeningV1.Audiogram // 纯音听力图(nil=非纯音或无有效点)
}

// ReportXmlFile XML 文件分节(节标题元信息 + 节内测量 Action)。
type ReportXmlFile struct {
	FileID     uint32                      // 设备文件 ID(详情视图跳转用,PDF 渲染不消费)
	FileName   string                      // 文件名
	DeviceName string                      // 设备名
	MeasuredAt string                      // 测量时间展示串
	Otoscopy   *screeningV1.OtoscopyReport // 耳镜文件级评语与图文组
	Actions    []ReportXmlAction           // 节内非耳镜测量 Action 明细
}

// ReportTestData 三、XML 数据详情章节(D-09:替代原"检测结果分组+设备文件清单")。
type ReportTestData struct {
	Files []ReportXmlFile // 关联设备文件逐个成节
}

// ReportRenderer 报告 PDF 渲染器接口(设计文档 §4.1;worker 统一经本接口渲染,便于测试替身)。
type ReportRenderer interface {
	// Render 将汇总数据渲染为 PDF 字节流
	Render(data *ReportSummaryData) ([]byte, error)
}

// pdfReportRenderer 纯 Go fpdf 实现(RD-04:无外部渲染进程,中文 TTF 内嵌,表格式报告)。
type pdfReportRenderer struct{}

// NewReportRenderer 构造默认 PDF 渲染器。
func NewReportRenderer() ReportRenderer {
	return &pdfReportRenderer{}
}

// Render 渲染报告 PDF:抬头 → 受试信息 → 问卷 → XML 数据详情(空章节渲染"暂无数据")。
func (r *pdfReportRenderer) Render(data *ReportSummaryData) ([]byte, error) {
	// 入参防御:空数据直接拒绝
	if data == nil {
		return nil, adminV1.ErrorInternalServerError("report summary data is nil")
	}
	// 建文档并逐章节渲染(D-09:不含筛查结论章节)
	pdf := r.newDocument(&data.Header)
	r.renderTitle(pdf, &data.Header)
	r.renderSubject(pdf, &data.Subject)
	r.renderPTA(pdf, data.PTA)
	r.renderSurvey(pdf, data.Survey)
	r.renderTest(pdf, data.Test)
	// 序列化为字节流
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, adminV1.ErrorInternalServerError("render report pdf failed: %s", err.Error())
	}
	return buf.Bytes(), nil
}

// newDocument 创建 A4 纵向文档:注册内嵌中文字体、页眉页脚、自动分页。
func (r *pdfReportRenderer) newDocument(h *ReportHeaderData) *fpdf.Fpdf {
	pdf := fpdf.New("P", "mm", "A4", "")
	// 注册内嵌中文字体(单一常规字形,标题以字号区分层级)
	pdf.AddUTF8FontFromBytes(rptFontFamily, "", assets.NotoSansSCFont)
	pdf.SetMargins(rptPageMargin, rptPageMargin+6, rptPageMargin)
	pdf.SetAutoPageBreak(true, 16)
	r.setupPageDecoration(pdf, h)
	pdf.AddPage()
	return pdf
}

// setupPageDecoration 页眉(编号+版本)与页脚(生成时间+页码)(RPT-R43)。
func (r *pdfReportRenderer) setupPageDecoration(pdf *fpdf.Fpdf, h *ReportHeaderData) {
	// 页眉:右侧灰字"编号 · 版本"
	pdf.SetHeaderFuncMode(func() {
		pdf.SetFont(rptFontFamily, "", 8)
		pdf.SetTextColor(100, 100, 100)
		pdf.CellFormat(0, 6, h.SubjectNo+" · "+h.Version, "", 1, "R", false, 0, "")
	}, true)
	// 页脚:左生成时间,右页码
	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont(rptFontFamily, "", 8)
		pdf.SetTextColor(100, 100, 100)
		pdf.CellFormat(rptContentWidth/2, 6, "生成时间 "+h.GeneratedAt, "", 0, "L", false, 0, "")
		pdf.CellFormat(rptContentWidth/2, 6, fmt.Sprintf("第 %d 页", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
}

// renderTitle 渲染报告主标题与抬头信息块。
func (r *pdfReportRenderer) renderTitle(pdf *fpdf.Fpdf, h *ReportHeaderData) {
	// 主标题居中
	pdf.SetFont(rptFontFamily, "", 17)
	pdf.SetTextColor(0, 0, 0)
	pdf.CellFormat(rptContentWidth, 10, "听力筛查检测报告", "", 1, "C", false, 0, "")
	pdf.Ln(1)
	// 抬头四要素两行展示
	pdf.SetFont(rptFontFamily, "", 9.5)
	pdf.SetTextColor(50, 50, 50)
	pdf.CellFormat(rptContentWidth, 5.5, "活动:"+h.ActivityName+"("+h.SessionRange+")", "", 1, "C", false, 0, "")
	pdf.CellFormat(rptContentWidth, 5.5, "地点:"+h.PlaceName+"    编号:"+h.SubjectNo+"    版本:"+h.Version, "", 1, "C", false, 0, "")
	pdf.Ln(2)
}

// sectionTitle 渲染章节标题条(灰底)。
func (r *pdfReportRenderer) sectionTitle(pdf *fpdf.Fpdf, title string) {
	pdf.Ln(2)
	pdf.SetFont(rptFontFamily, "", 11.5)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(235, 238, 242)
	pdf.CellFormat(rptContentWidth, 8, "  "+title, "", 1, "L", true, 0, "")
	pdf.Ln(1.5)
}

// emptyHint 渲染章节空态"暂无数据"(PRD §5.3:章节保留不报错)。
func (r *pdfReportRenderer) emptyHint(pdf *fpdf.Fpdf) {
	pdf.SetFont(rptFontFamily, "", 9.5)
	pdf.SetTextColor(120, 120, 120)
	pdf.CellFormat(rptContentWidth, rptLineHeight, "暂无数据", "", 1, "L", false, 0, "")
}

// kvRow 渲染"标签:值"两列行(受试信息/问卷汇总复用)。
func (r *pdfReportRenderer) kvRow(pdf *fpdf.Fpdf, label, value string) {
	pdf.SetFont(rptFontFamily, "", 9.5)
	// 标签列黑字定宽(与正文同黑,以定宽位置区分层级)
	pdf.SetTextColor(0, 0, 0)
	pdf.CellFormat(38, rptLineHeight, label, "", 0, "L", false, 0, "")
	// 值列黑字自动换行
	pdf.SetTextColor(0, 0, 0)
	pdf.MultiCell(rptContentWidth-38, rptLineHeight, value, "", "L", false)
}

// subjectDisplayRows 构造受试信息展示行(固定行始终保留)。
func subjectDisplayRows(s *ReportSubjectData) []ReportSubjectRow {
	rows := []ReportSubjectRow{{Label: "受试者编号", Value: s.SubjectNo}}
	optionalRows := []ReportSubjectRow{
		{Label: "姓名", Value: s.Name},
		{Label: "年龄", Value: s.Age},
		{Label: "性别", Value: s.Gender},
		{Label: "联系方式", Value: s.Phone},
		{Label: "是否接受回访", Value: s.AcceptFollowUp},
	}
	for _, row := range optionalRows {
		if strings.TrimSpace(row.Value) != "" {
			rows = append(rows, row)
		}
	}
	return append(rows, ReportSubjectRow{Label: "筛查时间", Value: s.ScreenedAt})
}

// renderSubject 渲染"一、受试信息"章节(仅输出有效字段行,RPT-R37)。
func (r *pdfReportRenderer) renderSubject(pdf *fpdf.Fpdf, s *ReportSubjectData) {
	r.sectionTitle(pdf, "一、受试信息")
	// 先过滤可选字段，再逐行渲染，避免空标签和占位符进入 PDF。
	for _, row := range subjectDisplayRows(s) {
		r.kvRow(pdf, row.Label, row.Value)
	}
}

// renderPTA 渲染左右耳纯音平均听阈(PTA)键值行(nil 或双耳均未测时跳过)。
// PTA 为客观数值(非判定结论),附录于受试信息后,供快速读出双耳听阈均值。
func (r *pdfReportRenderer) renderPTA(pdf *fpdf.Fpdf, p *ReportPTAData) {
	if p == nil || (p.RightPTA == "" && p.LeftPTA == "") {
		return
	}
	r.kvRow(pdf, "右耳PTA", ptaPTADisplay(p.RightPTA))
	r.kvRow(pdf, "左耳PTA", ptaPTADisplay(p.LeftPTA))
}

// ptaPTADisplay 格式化单耳 PTA 展示串(空串=未测)。
func ptaPTADisplay(value string) string {
	if value == "" {
		return "未测"
	}
	return value + " dB HL"
}

// renderSurvey 渲染"二、问卷信息"章节(答卷快照逐题 + 总分/等级/建议)。
func (r *pdfReportRenderer) renderSurvey(pdf *fpdf.Fpdf, s *ReportSurveyData) {
	r.sectionTitle(pdf, "二、问卷信息")
	// 空态:未填问卷
	if s == nil || len(s.Items) == 0 {
		r.emptyHint(pdf)
		return
	}
	// 逐题:题干与作答同黑,作答以缩进区分
	for i, qa := range s.Items {
		pdf.SetFont(rptFontFamily, "", 9.5)
		pdf.SetTextColor(0, 0, 0)
		pdf.MultiCell(rptContentWidth, rptLineHeight, fmt.Sprintf("%d. %s", i+1, qa.Title), "", "L", false)
		pdf.SetTextColor(0, 0, 0)
		pdf.MultiCell(rptContentWidth, rptLineHeight, "    "+qaDisplayText(qa), "", "L", false)
	}
	// 计分汇总三行
	pdf.Ln(1)
	r.kvRow(pdf, "总分", s.TotalScore)
	r.kvRow(pdf, "等级", s.LevelName)
	r.kvRow(pdf, "建议", s.Advice)
}

// tableRow 渲染等宽边框表格行(检测结果/设备文件清单复用)。
func (r *pdfReportRenderer) tableRow(pdf *fpdf.Fpdf, widths []float64, cells []string, head bool) {
	pdf.SetFont(rptFontFamily, "", 9)
	// 表头灰底,数据行白底
	if head {
		pdf.SetFillColor(243, 244, 246)
		pdf.SetTextColor(55, 55, 55)
	} else {
		pdf.SetTextColor(0, 0, 0)
	}
	// 逐列输出,末列换行
	for i, c := range cells {
		align, br := "L", 0
		if i == len(cells)-1 {
			br = 1
		}
		pdf.CellFormat(widths[i], rptLineHeight, c, "1", br, align, head, 0, "")
	}
}

// renderTest 渲染"三、XML 数据详情"章节(D-09:按关联设备文件逐节呈现解析明细)。
func (r *pdfReportRenderer) renderTest(pdf *fpdf.Fpdf, t *ReportTestData) {
	r.sectionTitle(pdf, "三、XML 数据详情")
	// 空态:无关联文件或全部文件无解析结果
	if t == nil || len(t.Files) == 0 {
		r.emptyHint(pdf)
		return
	}
	// 逐文件成节
	for _, file := range t.Files {
		r.renderXmlFile(pdf, file)
	}
}

// renderXmlFile 渲染单个设备文件分节(节标题 + 节内 Action)。
func (r *pdfReportRenderer) renderXmlFile(pdf *fpdf.Fpdf, file ReportXmlFile) {
	// 节标题:文件名 ｜ 设备 ｜ 测量时间
	pdf.SetFont(rptFontFamily, "", 10)
	pdf.SetTextColor(0, 0, 0)
	pdf.MultiCell(rptContentWidth, 7, file.FileName+" ｜ "+file.DeviceName+" ｜ "+file.MeasuredAt, "", "L", false)
	r.renderOtoscopyReport(pdf, file.Otoscopy)
	// 逐测量 Action
	for _, action := range file.Actions {
		r.renderXmlAction(pdf, action)
	}
	pdf.Ln(1.5)
}

// pdfOtoscopyImage 是已校验并注册到 PDF 的耳镜图片。
type pdfOtoscopyImage struct {
	source  *screeningV1.OtoscopyImage // source 保留侧别与业务元数据。
	alias   string                     // alias 是 PDF 内图片注册名。
	options fpdf.ImageOptions          // options 是图片格式选项。
	width   float64                    // width 是保持比例后的展示宽度。
	height  float64                    // height 是保持比例后的展示高度。
	meta    string                     // meta 是拍摄时间展示串。
	comment string                     // comment 是可选图注。
}

// decodedOtoscopyImage 是完整解码并校验后的图片数据。
type decodedOtoscopyImage struct {
	data      []byte // data 是图片二进制。
	imageType string // imageType 是 JPG 或 PNG。
	width     int    // width 是像素宽度。
	height    int    // height 是像素高度。
}

// renderOtoscopyReport 渲染报告评语、左右耳双列和未标侧别区域。
func (r *pdfReportRenderer) renderOtoscopyReport(
	pdf *fpdf.Fpdf,
	report *screeningV1.OtoscopyReport,
) {
	if report == nil {
		return
	}
	r.renderOtoscopyComment(pdf, report.GetReportComment())
	images := prepareOtoscopyPDFImages(pdf, report)
	if len(images) == 0 {
		return
	}
	r.renderOtoscopyTitle(pdf)
	left, right, unknown := splitOtoscopyPDFImages(images)
	r.renderOtoscopyBilateral(pdf, left, right)
	r.renderOtoscopyUnknown(pdf, unknown)
}

// renderOtoscopyComment 渲染非空文件级报告评语块。
func (r *pdfReportRenderer) renderOtoscopyComment(pdf *fpdf.Fpdf, comment string) {
	if strings.TrimSpace(comment) == "" {
		return
	}
	pdf.SetFont(rptFontFamily, "", 9)
	pdf.SetTextColor(25, 25, 25)
	pdf.SetFillColor(248, 248, 248)
	pdf.MultiCell(rptContentWidth, 5.5, "报告评语：\n"+comment, "1", "L", true)
	pdf.Ln(1.5)
}

// renderOtoscopyTitle 渲染视频耳镜图像子标题。
func (r *pdfReportRenderer) renderOtoscopyTitle(pdf *fpdf.Fpdf) {
	ensurePDFPageSpace(pdf, 9)
	pdf.SetFont(rptFontFamily, "", 9.5)
	pdf.SetFillColor(31, 38, 135)
	pdf.SetTextColor(255, 255, 255)
	pdf.CellFormat(rptContentWidth, 7, "视频耳镜图像", "", 1, "C", true, 0, "")
	pdf.SetTextColor(0, 0, 0)
}

// prepareOtoscopyPDFImages 校验并注册所有可用图片。
func prepareOtoscopyPDFImages(
	pdf *fpdf.Fpdf,
	report *screeningV1.OtoscopyReport,
) []*pdfOtoscopyImage {
	prepared := make([]*pdfOtoscopyImage, 0, len(report.Images))
	for index, source := range report.Images {
		image, err := prepareOtoscopyPDFImage(pdf, report.DeviceFileId, index, source)
		if err != nil {
			kratosLog.Warnf(
				"耳镜 PDF 图片跳过: fileId=%d imageIndex=%d reason=%s",
				report.DeviceFileId, index+1, err.Error(),
			)
			continue
		}
		prepared = append(prepared, image)
	}
	return prepared
}

// prepareOtoscopyPDFImage 完整解码、注册并计算等比展示尺寸。
func prepareOtoscopyPDFImage(
	pdf *fpdf.Fpdf,
	fileID uint32,
	index int,
	source *screeningV1.OtoscopyImage,
) (*pdfOtoscopyImage, error) {
	if source == nil {
		return nil, fmt.Errorf("图片为空")
	}
	decoded, err := decodeOtoscopyPDFImage(source.DataUri)
	if err != nil {
		return nil, err
	}
	alias := fmt.Sprintf("otoscopy-%d-%d", fileID, index)
	options := fpdf.ImageOptions{ImageType: decoded.imageType, ReadDpi: false}
	if pdf.RegisterImageOptionsReader(alias, options, bytes.NewReader(decoded.data)) == nil {
		return nil, fmt.Errorf("图片注册失败")
	}
	width, height := scaleOtoscopyPDFImage(decoded.width, decoded.height)
	return newPDFOtoscopyImage(source, alias, options, width, height), nil
}

// newPDFOtoscopyImage 组装已注册图片的展示元数据。
func newPDFOtoscopyImage(
	source *screeningV1.OtoscopyImage,
	alias string,
	options fpdf.ImageOptions,
	width, height float64,
) *pdfOtoscopyImage {
	meta := source.GetCapturedAt()
	if strings.TrimSpace(meta) == "" {
		meta = source.ActionTime
	}
	return &pdfOtoscopyImage{
		source: source, alias: alias, options: options, width: width, height: height,
		meta: strings.TrimSpace(meta), comment: strings.TrimSpace(source.GetComment()),
	}
}

// decodeOtoscopyPDFImage 解码 data URI 并完整验证 JPEG/PNG。
func decodeOtoscopyPDFImage(dataURI string) (*decodedOtoscopyImage, error) {
	payload, err := stripImageDataURIPrefix(dataURI)
	if err != nil {
		return nil, err
	}
	data, err := decodeImageBase64(payload)
	if err != nil {
		return nil, err
	}
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return decodeOtoscopyJPEG(data)
	case "image/png":
		return decodeOtoscopyPNG(data)
	default:
		return nil, fmt.Errorf("PDF 不支持该图片格式")
	}
}

// decodeOtoscopyJPEG 完整解码 JPEG 并读取像素尺寸。
func decodeOtoscopyJPEG(data []byte) (*decodedOtoscopyImage, error) {
	image, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("JPEG 解码失败: %w", err)
	}
	bounds := image.Bounds()
	return &decodedOtoscopyImage{
		data: data, imageType: "JPG", width: bounds.Dx(), height: bounds.Dy(),
	}, nil
}

// decodeOtoscopyPNG 完整解码 PNG 并读取像素尺寸。
func decodeOtoscopyPNG(data []byte) (*decodedOtoscopyImage, error) {
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("PNG 解码失败: %w", err)
	}
	bounds := image.Bounds()
	return &decodedOtoscopyImage{
		data: data, imageType: "PNG", width: bounds.Dx(), height: bounds.Dy(),
	}, nil
}

// scaleOtoscopyPDFImage 按列宽和最大高度等比缩放。
func scaleOtoscopyPDFImage(pixelWidth, pixelHeight int) (float64, float64) {
	if pixelWidth <= 0 || pixelHeight <= 0 {
		return 0, 0
	}
	maxWidth := otoscopyColumnWidth()
	scale := min(maxWidth/float64(pixelWidth), rptOtoscopyImageMaxHeight/float64(pixelHeight))
	return float64(pixelWidth) * scale, float64(pixelHeight) * scale
}

// splitOtoscopyPDFImages 按权威侧别分组并保持各组原序。
func splitOtoscopyPDFImages(
	images []*pdfOtoscopyImage,
) (left, right, unknown []*pdfOtoscopyImage) {
	for _, image := range images {
		switch strings.ToLower(image.source.Side) {
		case "left":
			left = append(left, image)
		case "right":
			right = append(right, image)
		default:
			unknown = append(unknown, image)
		}
	}
	return left, right, unknown
}

// renderOtoscopyBilateral 按索引将左、右耳图片组成双列行。
func (r *pdfReportRenderer) renderOtoscopyBilateral(
	pdf *fpdf.Fpdf,
	left, right []*pdfOtoscopyImage,
) {
	rows := max(len(left), len(right))
	for index := 0; index < rows; index++ {
		leftImage, rightImage := otoscopyImageAt(left, index), otoscopyImageAt(right, index)
		rowHeight := max(otoscopyGroupHeight(pdf, leftImage), otoscopyGroupHeight(pdf, rightImage))
		addedPage := ensurePDFPageSpace(pdf, rowHeight+otoscopySideHeaderHeight())
		if index == 0 || addedPage {
			renderOtoscopySideHeaders(pdf)
		}
		renderOtoscopyImageRow(pdf, leftImage, rightImage, rowHeight)
	}
}

// renderOtoscopyUnknown 在双耳区域后单独渲染未标侧别图片。
func (r *pdfReportRenderer) renderOtoscopyUnknown(
	pdf *fpdf.Fpdf,
	images []*pdfOtoscopyImage,
) {
	for index := 0; index < len(images); index += 2 {
		first, second := images[index], otoscopyImageAt(images, index+1)
		rowHeight := max(otoscopyGroupHeight(pdf, first), otoscopyGroupHeight(pdf, second))
		addedPage := ensurePDFPageSpace(pdf, rowHeight+otoscopySideHeaderHeight())
		if index == 0 || addedPage {
			renderOtoscopyUnknownHeader(pdf)
		}
		renderOtoscopyImageRow(pdf, first, second, rowHeight)
	}
}

// renderOtoscopySideHeaders 渲染左右耳双列表头。
func renderOtoscopySideHeaders(pdf *fpdf.Fpdf) {
	width := otoscopyColumnWidth()
	pdf.SetFont(rptFontFamily, "", 9)
	pdf.SetFillColor(218, 228, 242)
	pdf.SetTextColor(20, 20, 20)
	pdf.CellFormat(width, 6, "左耳", "", 0, "C", true, 0, "")
	pdf.CellFormat(rptOtoscopyColumnGap, 6, "", "", 0, "C", false, 0, "")
	pdf.CellFormat(width, 6, "右耳", "", 1, "C", true, 0, "")
	pdf.Ln(1)
}

// renderOtoscopyUnknownHeader 渲染未标侧别独立区域标题。
func renderOtoscopyUnknownHeader(pdf *fpdf.Fpdf) {
	pdf.SetFont(rptFontFamily, "", 9)
	pdf.SetFillColor(238, 238, 238)
	pdf.SetTextColor(50, 50, 50)
	pdf.CellFormat(rptContentWidth, 6, "未标侧别", "", 1, "C", true, 0, "")
	pdf.Ln(1)
}

// renderOtoscopyImageRow 在固定起点渲染一行两个不可拆图文组。
func renderOtoscopyImageRow(
	pdf *fpdf.Fpdf,
	left, right *pdfOtoscopyImage,
	rowHeight float64,
) {
	startY := pdf.GetY()
	renderOtoscopyImageGroup(pdf, rptPageMargin, startY, left)
	renderOtoscopyImageGroup(pdf, rptPageMargin+otoscopyColumnWidth()+rptOtoscopyColumnGap, startY, right)
	pdf.SetXY(rptPageMargin, startY+rowHeight+rptOtoscopyRowGap)
}

// renderOtoscopyImageGroup 渲染拍摄时间、等比图片和可选图注。
func renderOtoscopyImageGroup(
	pdf *fpdf.Fpdf,
	x, y float64,
	image *pdfOtoscopyImage,
) {
	if image == nil {
		return
	}
	y = renderOtoscopyImageMeta(pdf, x, y, image.meta)
	imageX := x + (otoscopyColumnWidth()-image.width)/2
	pdf.ImageOptions(image.alias, imageX, y, image.width, image.height, false, image.options, 0, "")
	y += image.height + 1
	y = renderOtoscopyImageComment(pdf, x, y, image.comment)
	pdf.SetDrawColor(185, 185, 185)
	pdf.Line(x, y, x+otoscopyColumnWidth(), y)
}

// renderOtoscopyImageMeta 渲染图片拍摄时间。
func renderOtoscopyImageMeta(pdf *fpdf.Fpdf, x, y float64, meta string) float64 {
	if meta == "" {
		return y
	}
	pdf.SetFont(rptFontFamily, "", 8)
	pdf.SetTextColor(85, 85, 85)
	height := pdfTextHeight(pdf, meta, otoscopyColumnWidth(), 4.5)
	pdf.SetXY(x, y)
	pdf.MultiCell(otoscopyColumnWidth(), 4.5, meta, "", "L", false)
	return y + height + 1
}

// renderOtoscopyImageComment 渲染非空单图注释。
func renderOtoscopyImageComment(pdf *fpdf.Fpdf, x, y float64, comment string) float64 {
	if comment == "" {
		return y
	}
	pdf.SetFont(rptFontFamily, "", 9)
	pdf.SetTextColor(0, 0, 0)
	height := pdfTextHeight(pdf, comment, otoscopyColumnWidth(), rptOtoscopyTextLineHeight)
	pdf.SetXY(x, y)
	pdf.MultiCell(otoscopyColumnWidth(), rptOtoscopyTextLineHeight, comment, "", "L", false)
	return y + height
}

// otoscopyGroupHeight 计算图片与其元数据、图注的不可拆总高度。
func otoscopyGroupHeight(pdf *fpdf.Fpdf, image *pdfOtoscopyImage) float64 {
	if image == nil {
		return 0
	}
	height := image.height + 2
	pdf.SetFont(rptFontFamily, "", 8)
	height += pdfTextHeight(pdf, image.meta, otoscopyColumnWidth(), 4.5)
	pdf.SetFont(rptFontFamily, "", 9)
	height += pdfTextHeight(pdf, image.comment, otoscopyColumnWidth(), rptOtoscopyTextLineHeight)
	return height
}

// pdfTextHeight 计算 MultiCell 文本高度。
func pdfTextHeight(pdf *fpdf.Fpdf, text string, width, lineHeight float64) float64 {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	return float64(len(pdf.SplitText(text, width))) * lineHeight
}

// ensurePDFPageSpace 在图文组放不下时先换页。
func ensurePDFPageSpace(pdf *fpdf.Fpdf, required float64) bool {
	_, pageHeight := pdf.GetPageSize()
	_, bottomMargin := pdf.GetAutoPageBreak()
	if pdf.GetY()+required <= pageHeight-bottomMargin {
		return false
	}
	pdf.AddPage()
	return true
}

// otoscopyImageAt 安全读取指定索引图片。
func otoscopyImageAt(images []*pdfOtoscopyImage, index int) *pdfOtoscopyImage {
	if index < 0 || index >= len(images) {
		return nil
	}
	return images[index]
}

// otoscopyColumnWidth 返回左右耳单列宽度。
func otoscopyColumnWidth() float64 {
	return (rptContentWidth - rptOtoscopyColumnGap) / 2
}

// otoscopySideHeaderHeight 返回表头及间距高度。
func otoscopySideHeaderHeight() float64 {
	return 7
}

// renderXmlAction 渲染单个测量 Action(元信息 + 兜底说明 + 明细表)。
func (r *pdfReportRenderer) renderXmlAction(pdf *fpdf.Fpdf, action ReportXmlAction) {
	// 听力图与 Action 头作为一个不可拆起始块预留空间。
	if action.Audiogram != nil {
		ensurePDFPageSpace(pdf, audiogramBlockHeight(action.Audiogram)+6)
	}
	// Action 头:类别 · 数据类型 · 测量时间
	pdf.SetFont(rptFontFamily, "", 9)
	pdf.SetTextColor(90, 90, 90)
	pdf.MultiCell(rptContentWidth, 5.5, action.CategoryName+" · "+action.DataType+" · "+action.ActionTime, "", "L", false)
	// 兜底说明(无结构化明细/解析不可读)
	if action.Note != "" {
		pdf.SetTextColor(120, 120, 120)
		pdf.MultiCell(rptContentWidth, 5.5, action.Note, "", "L", false)
	}
	// 纯音图优先于数值表，供临床快速识别双耳听阈、掩蔽和无应答。
	r.renderAudiogram(pdf, action.Audiogram)
	// 逐张明细表
	for _, table := range action.Tables {
		r.renderModelTable(pdf, table)
	}
	pdf.Ln(1)
}

// renderModelTable 渲染通用表格模型(列宽等分,超宽单元格截断防溢出)。
func (r *pdfReportRenderer) renderModelTable(pdf *fpdf.Fpdf, table ReportXmlTable) {
	// 无表头的表不可渲染(列宽无从计算)
	if len(table.Headers) == 0 {
		return
	}
	// 表标题
	pdf.SetFont(rptFontFamily, "", 9.5)
	pdf.SetTextColor(0, 0, 0)
	pdf.MultiCell(rptContentWidth, 6, table.Title, "", "L", false)
	widths := equalWidths(len(table.Headers))
	r.tableRow(pdf, widths, fitCells(table.Headers, widths), true)
	// 数据行:列数不齐的行按表头列数补齐/截断
	for _, row := range table.Rows {
		r.tableRow(pdf, widths, fitCells(alignRow(row, len(table.Headers)), widths), false)
	}
	pdf.Ln(1.5)
}

// equalWidths 按列数等分内容宽度。
func equalWidths(cols int) []float64 {
	width := rptContentWidth / float64(cols)
	widths := make([]float64, cols)
	for i := range widths {
		widths[i] = width
	}
	return widths
}

// alignRow 行单元格数对齐表头列数(缺列补空,多列截断)。
func alignRow(row []string, cols int) []string {
	if len(row) == cols {
		return row
	}
	aligned := make([]string, cols)
	copy(aligned, row)
	return aligned
}

// fitCells 逐列按列宽截断超长文本(防越界溢出页面)。
func fitCells(cells []string, widths []float64) []string {
	fitted := make([]string, len(cells))
	for i, cell := range cells {
		fitted[i] = truncateCell(cell, widths[i])
	}
	return fitted
}

// truncateCell 按列宽估算可容纳字符数并截断(中文按双宽估算,保守留 1mm 边距)。
func truncateCell(cell string, width float64) string {
	// 每字符约 1.9mm(9 号字),中文字符占两倍宽度
	maxUnits := int((width - 1) / 1.9)
	runes := []rune(cell)
	used, cut := 0, len(runes)
	for i, ch := range runes {
		if ch > 127 {
			used += 2
		} else {
			used++
		}
		// 超出可容纳宽度:此处截断
		if used > maxUnits {
			cut = i
			break
		}
	}
	if cut == len(runes) {
		return cell
	}
	// 截断后留一位放省略号
	if cut > 0 {
		cut--
	}
	return string(runes[:cut]) + "…"
}
