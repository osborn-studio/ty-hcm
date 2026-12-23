package service

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/go-pdf/fpdf"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
)

const (
	rptAudiogramPanelGap     = 6.0
	rptAudiogramHeaderHeight = 9.0
	rptAudiogramPlotHeight   = 65.0
	rptAudiogramDBMin        = -10.0
	rptAudiogramDBMax        = 120.0
)

var standardAudiogramFrequencies = []float64{
	125, 250, 500, 750, 1000, 1500, 2000, 3000, 4000, 6000, 8000,
}

// audiogramMarker 是国际通用听力图符号的内部表示。
type audiogramMarker string

const (
	audiogramMarkerCircle       audiogramMarker = "circle"
	audiogramMarkerCross        audiogramMarker = "cross"
	audiogramMarkerTriangle     audiogramMarker = "triangle"
	audiogramMarkerSquare       audiogramMarker = "square"
	audiogramMarkerLess         audiogramMarker = "less"
	audiogramMarkerGreater      audiogramMarker = "greater"
	audiogramMarkerLeftBracket  audiogramMarker = "left_bracket"
	audiogramMarkerRightBracket audiogramMarker = "right_bracket"
)

// audiogramSegment 是两个可连续绘制的正常应答点。
type audiogramSegment struct {
	from *screeningV1.AudiogramPoint
	to   *screeningV1.AudiogramPoint
}

// audiogramMarkerFor 返回左右耳、气骨导和掩蔽组合对应的国际通用符号。
func audiogramMarkerFor(side, conduction string, masked bool) audiogramMarker {
	left := strings.EqualFold(side, "left")
	bone := strings.EqualFold(conduction, "bone")
	switch {
	case bone && masked && left:
		return audiogramMarkerRightBracket
	case bone && masked:
		return audiogramMarkerLeftBracket
	case bone && left:
		return audiogramMarkerGreater
	case bone:
		return audiogramMarkerLess
	case masked && left:
		return audiogramMarkerSquare
	case masked:
		return audiogramMarkerTriangle
	case left:
		return audiogramMarkerCross
	default:
		return audiogramMarkerCircle
	}
}

// audiogramFrequencies 返回标准频率与数据中有效非标准频率的有序并集。
func audiogramFrequencies(audiogram *screeningV1.Audiogram) []float64 {
	frequencySet := make(map[float64]struct{}, len(standardAudiogramFrequencies))
	for _, frequency := range standardAudiogramFrequencies {
		frequencySet[frequency] = struct{}{}
	}
	if audiogram != nil {
		for _, curve := range audiogram.Curves {
			if curve == nil {
				continue
			}
			for _, point := range curve.Points {
				if point != nil && point.FreqHz > 0 &&
					!math.IsNaN(point.FreqHz) && !math.IsInf(point.FreqHz, 0) {
					frequencySet[point.FreqHz] = struct{}{}
				}
			}
		}
	}
	frequencies := make([]float64, 0, len(frequencySet))
	for frequency := range frequencySet {
		frequencies = append(frequencies, frequency)
	}
	sort.Float64s(frequencies)
	return frequencies
}

// audiogramSegments 仅连接按频率相邻的正常应答点；无应答点会中断曲线。
func audiogramSegments(points []*screeningV1.AudiogramPoint) []audiogramSegment {
	sorted := append([]*screeningV1.AudiogramPoint(nil), points...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i] == nil {
			return false
		}
		if sorted[j] == nil {
			return true
		}
		return sorted[i].FreqHz < sorted[j].FreqHz
	})
	segments := make([]audiogramSegment, 0, len(sorted))
	var previous *screeningV1.AudiogramPoint
	for _, point := range sorted {
		if !audiogramDrawablePoint(point) || audiogramNoResponse(point) {
			previous = nil
			continue
		}
		if previous != nil {
			segments = append(segments, audiogramSegment{from: previous, to: point})
		}
		previous = point
	}
	return segments
}

// audiogramBlockHeight 预计算完整图块高度，避免双面板跨页拆分。
func audiogramBlockHeight(audiogram *screeningV1.Audiogram) float64 {
	maskRows := max(
		audiogramMaskRowCount(audiogram, "right"),
		audiogramMaskRowCount(audiogram, "left"),
	)
	return 7 + rptAudiogramHeaderHeight + rptAudiogramPlotHeight + 3 + float64(maskRows)*5 + 6
}

// renderAudiogram 渲染右耳红色、左耳蓝色双面板及掩蔽强度区。
func (r *pdfReportRenderer) renderAudiogram(
	pdf *fpdf.Fpdf,
	audiogram *screeningV1.Audiogram,
) {
	if audiogram == nil || len(audiogram.Curves) == 0 {
		return
	}
	height := audiogramBlockHeight(audiogram)
	ensurePDFPageSpace(pdf, height)
	startY := pdf.GetY()
	pdf.SetFont(rptFontFamily, "", 9.5)
	pdf.SetFillColor(31, 38, 135)
	pdf.SetTextColor(255, 255, 255)
	pdf.CellFormat(rptContentWidth, 7, "纯音听力图", "", 1, "C", true, 0, "")
	pdf.SetTextColor(0, 0, 0)

	bodyY := pdf.GetY()
	panelWidth := (rptContentWidth - rptAudiogramPanelGap) / 2
	frequencies := audiogramFrequencies(audiogram)
	renderAudiogramPanel(
		pdf, audiogram, "right", "右耳", 211, 47, 47,
		rptPageMargin, bodyY, panelWidth, frequencies,
	)
	renderAudiogramPanel(
		pdf, audiogram, "left", "左耳", 25, 86, 176,
		rptPageMargin+panelWidth+rptAudiogramPanelGap, bodyY, panelWidth, frequencies,
	)
	pdf.SetXY(rptPageMargin, startY+height)
}

// renderAudiogramPanel 渲染单耳坐标系、曲线、符号和掩蔽行。
func renderAudiogramPanel(
	pdf *fpdf.Fpdf,
	audiogram *screeningV1.Audiogram,
	side, label string,
	red, green, blue int,
	panelX, panelY, panelWidth float64,
	frequencies []float64,
) {
	plotX := panelX + 10
	plotY := panelY + rptAudiogramHeaderHeight
	plotWidth := panelWidth - 12

	pdf.SetFont(rptFontFamily, "", 8)
	pdf.SetTextColor(red, green, blue)
	pdf.SetDrawColor(red, green, blue)
	pdf.SetLineWidth(0.4)
	pdf.Text(panelX+1, panelY+4.2, label)
	renderAudiogramHeaderMarkers(pdf, side, panelX+27, panelY+3.2)

	renderAudiogramGrid(pdf, panelX, plotX, plotY, plotWidth, frequencies)
	for _, curve := range audiogram.Curves {
		if curve == nil || !strings.EqualFold(curve.Side, side) ||
			(!strings.EqualFold(curve.Conduction, "air") &&
				!strings.EqualFold(curve.Conduction, "bone")) {
			continue
		}
		renderAudiogramCurve(pdf, curve, frequencies, plotX, plotY, plotWidth, red, green, blue)
	}
	renderAudiogramMaskRows(
		pdf, audiogram, side, frequencies, panelX, plotX,
		plotY+rptAudiogramPlotHeight+2, plotWidth, red, green, blue,
	)
	pdf.SetFont(rptFontFamily, "", 5.5)
	pdf.SetTextColor(90, 90, 90)
	pdf.Text(panelX+1, panelY+audiogramBlockHeight(audiogram)-10, "↓ 无应答；下方短线为掩蔽强度")
}

// renderAudiogramGrid 绘制频率横轴和 -10~120 dB HL 倒置纵轴。
func renderAudiogramGrid(
	pdf *fpdf.Fpdf,
	panelX, plotX, plotY, plotWidth float64,
	frequencies []float64,
) {
	pdf.SetFont(rptFontFamily, "", 5.5)
	pdf.SetTextColor(80, 80, 80)
	pdf.Text(panelX+0.5, plotY-1.2, "dB HL")
	pdf.SetLineWidth(0.12)
	for db := rptAudiogramDBMin; db <= rptAudiogramDBMax; db += 10 {
		y, _ := audiogramPlotY(db, plotY, rptAudiogramPlotHeight)
		pdf.SetDrawColor(210, 210, 210)
		if db == 0 {
			pdf.SetDrawColor(145, 145, 145)
		}
		pdf.Line(plotX, y, plotX+plotWidth, y)
		pdf.Text(panelX+1, y+1.2, fmt.Sprintf("%.0f", db))
	}
	for _, frequency := range frequencies {
		x, ok := audiogramPlotX(frequency, frequencies, plotX, plotWidth)
		if !ok {
			continue
		}
		pdf.SetDrawColor(225, 225, 225)
		pdf.Line(x, plotY, x, plotY+rptAudiogramPlotHeight)
		label := formatAudiogramNumber(frequency)
		labelWidth := pdf.GetStringWidth(label)
		pdf.Text(x-labelWidth/2, plotY-1.2, label)
	}
	pdf.SetDrawColor(125, 125, 125)
	pdf.Rect(plotX, plotY, plotWidth, rptAudiogramPlotHeight, "D")
}

// renderAudiogramCurve 绘制单条曲线以及每个频点的符号。
func renderAudiogramCurve(
	pdf *fpdf.Fpdf,
	curve *screeningV1.AudiogramCurve,
	frequencies []float64,
	plotX, plotY, plotWidth float64,
	red, green, blue int,
) {
	pdf.SetDrawColor(red, green, blue)
	pdf.SetLineWidth(0.45)
	if strings.EqualFold(curve.Conduction, "bone") {
		pdf.SetDashPattern([]float64{1.2, 1.2}, 0)
	}
	for _, segment := range audiogramSegments(curve.Points) {
		fromX, fromXOK := audiogramPlotX(segment.from.FreqHz, frequencies, plotX, plotWidth)
		toX, toXOK := audiogramPlotX(segment.to.FreqHz, frequencies, plotX, plotWidth)
		fromY, fromYOK := audiogramPlotY(segment.from.ThresholdDbHl, plotY, rptAudiogramPlotHeight)
		toY, toYOK := audiogramPlotY(segment.to.ThresholdDbHl, plotY, rptAudiogramPlotHeight)
		if fromXOK && toXOK && fromYOK && toYOK {
			pdf.Line(fromX, fromY, toX, toY)
		}
	}
	pdf.SetDashPattern([]float64{}, 0)
	for _, point := range curve.Points {
		if !audiogramDrawablePoint(point) {
			continue
		}
		x, xOK := audiogramPlotX(point.FreqHz, frequencies, plotX, plotWidth)
		y, yOK := audiogramPlotY(point.ThresholdDbHl, plotY, rptAudiogramPlotHeight)
		if !xOK || !yOK {
			continue
		}
		renderAudiogramMarker(
			pdf, x, y,
			audiogramMarkerFor(curve.Side, curve.Conduction, point.MaskingDbHl != nil),
		)
		if audiogramNoResponse(point) {
			renderAudiogramNoResponse(pdf, x, y)
		}
	}
}

// renderAudiogramMarker 绘制矢量听力图符号。
func renderAudiogramMarker(pdf *fpdf.Fpdf, x, y float64, marker audiogramMarker) {
	const radius = 1.8
	switch marker {
	case audiogramMarkerCircle:
		pdf.Circle(x, y, radius, "D")
	case audiogramMarkerCross:
		pdf.Line(x-radius, y-radius, x+radius, y+radius)
		pdf.Line(x-radius, y+radius, x+radius, y-radius)
	case audiogramMarkerTriangle:
		pdf.Line(x, y-radius, x-radius, y+radius)
		pdf.Line(x-radius, y+radius, x+radius, y+radius)
		pdf.Line(x+radius, y+radius, x, y-radius)
	case audiogramMarkerSquare:
		pdf.Rect(x-radius, y-radius, radius*2, radius*2, "D")
	case audiogramMarkerLess:
		pdf.Line(x+radius, y-radius, x-radius, y)
		pdf.Line(x-radius, y, x+radius, y+radius)
	case audiogramMarkerGreater:
		pdf.Line(x-radius, y-radius, x+radius, y)
		pdf.Line(x+radius, y, x-radius, y+radius)
	case audiogramMarkerLeftBracket:
		pdf.Line(x+radius, y-radius, x-radius, y-radius)
		pdf.Line(x-radius, y-radius, x-radius, y+radius)
		pdf.Line(x-radius, y+radius, x+radius, y+radius)
	case audiogramMarkerRightBracket:
		pdf.Line(x-radius, y-radius, x+radius, y-radius)
		pdf.Line(x+radius, y-radius, x+radius, y+radius)
		pdf.Line(x+radius, y+radius, x-radius, y+radius)
	}
}

// renderAudiogramNoResponse 在听力符号下方叠加向下箭头。
func renderAudiogramNoResponse(pdf *fpdf.Fpdf, x, y float64) {
	const (
		start = 2.2
		end   = 6.0
		wing  = 1.4
	)
	pdf.Line(x, y+start, x, y+end)
	pdf.Line(x, y+end, x-wing, y+end-wing)
	pdf.Line(x, y+end, x+wing, y+end-wing)
}

// renderAudiogramMaskRows 按气导、骨导分行绘制掩蔽频率位置和值。
func renderAudiogramMaskRows(
	pdf *fpdf.Fpdf,
	audiogram *screeningV1.Audiogram,
	side string,
	frequencies []float64,
	panelX, plotX, startY, plotWidth float64,
	red, green, blue int,
) {
	row := 0
	for _, conduction := range []string{"air", "bone"} {
		points := audiogramMaskedPoints(audiogram, side, conduction)
		if len(points) == 0 {
			continue
		}
		y := startY + float64(row)*5
		pdf.SetFont(rptFontFamily, "", 5.3)
		pdf.SetTextColor(80, 80, 80)
		label := "气导掩蔽"
		if conduction == "bone" {
			label = "骨导掩蔽"
		}
		pdf.Text(panelX+0.5, y+2.1, label)
		pdf.SetTextColor(red, green, blue)
		pdf.SetDrawColor(red, green, blue)
		for _, point := range points {
			maskFrequency := point.FreqHz
			if point.MaskingFreqHz != nil && *point.MaskingFreqHz > 0 {
				maskFrequency = *point.MaskingFreqHz
			}
			x, ok := audiogramPlotX(maskFrequency, frequencies, plotX, plotWidth)
			if !ok {
				continue
			}
			pdf.Line(x-1.6, y+0.4, x+1.6, y+0.4)
			value := formatAudiogramNumber(*point.MaskingDbHl)
			pdf.Text(x-pdf.GetStringWidth(value)/2, y+3.4, value)
		}
		row++
	}
}

// renderAudiogramHeaderMarkers 在面板标题旁展示该耳气导/骨导的无掩蔽符号。
func renderAudiogramHeaderMarkers(pdf *fpdf.Fpdf, side string, x, y float64) {
	renderAudiogramMarker(pdf, x, y, audiogramMarkerFor(side, "air", false))
	renderAudiogramMarker(pdf, x+25, y, audiogramMarkerFor(side, "bone", false))
	pdf.SetFont(rptFontFamily, "", 6)
	pdf.Text(x+3, y+1, "气导")
	pdf.Text(x+28, y+1, "骨导")
}

func audiogramMaskRowCount(audiogram *screeningV1.Audiogram, side string) int {
	rows := 0
	for _, conduction := range []string{"air", "bone"} {
		if len(audiogramMaskedPoints(audiogram, side, conduction)) > 0 {
			rows++
		}
	}
	return rows
}

func audiogramMaskedPoints(
	audiogram *screeningV1.Audiogram,
	side, conduction string,
) []*screeningV1.AudiogramPoint {
	var points []*screeningV1.AudiogramPoint
	if audiogram == nil {
		return points
	}
	for _, curve := range audiogram.Curves {
		if curve == nil || !strings.EqualFold(curve.Side, side) ||
			!strings.EqualFold(curve.Conduction, conduction) {
			continue
		}
		for _, point := range curve.Points {
			if audiogramDrawablePoint(point) && point.MaskingDbHl != nil &&
				!math.IsNaN(*point.MaskingDbHl) && !math.IsInf(*point.MaskingDbHl, 0) {
				points = append(points, point)
			}
		}
	}
	sort.SliceStable(points, func(i, j int) bool {
		return points[i].FreqHz < points[j].FreqHz
	})
	return points
}

func audiogramDrawablePoint(point *screeningV1.AudiogramPoint) bool {
	return point != nil &&
		point.FreqHz > 0 &&
		!math.IsNaN(point.FreqHz) &&
		!math.IsInf(point.FreqHz, 0) &&
		!math.IsNaN(point.ThresholdDbHl) &&
		!math.IsInf(point.ThresholdDbHl, 0) &&
		point.ThresholdDbHl >= rptAudiogramDBMin &&
		point.ThresholdDbHl <= rptAudiogramDBMax
}

func audiogramNoResponse(point *screeningV1.AudiogramPoint) bool {
	return point != nil &&
		point.ResponseStatus == screeningV1.AudiogramResponseStatus_AUDIOGRAM_RESPONSE_STATUS_NO_RESPONSE
}

func audiogramPlotX(
	frequency float64,
	frequencies []float64,
	plotX, plotWidth float64,
) (float64, bool) {
	if len(frequencies) == 0 {
		return 0, false
	}
	for index, candidate := range frequencies {
		if candidate != frequency {
			continue
		}
		if len(frequencies) == 1 {
			return plotX + plotWidth/2, true
		}
		return plotX + float64(index)*plotWidth/float64(len(frequencies)-1), true
	}
	return 0, false
}

func audiogramPlotY(db, plotY, plotHeight float64) (float64, bool) {
	if math.IsNaN(db) || math.IsInf(db, 0) || db < rptAudiogramDBMin || db > rptAudiogramDBMax {
		return 0, false
	}
	return plotY + (db-rptAudiogramDBMin)/(rptAudiogramDBMax-rptAudiogramDBMin)*plotHeight, true
}

func formatAudiogramNumber(value float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.1f", value), "0"), ".")
}
