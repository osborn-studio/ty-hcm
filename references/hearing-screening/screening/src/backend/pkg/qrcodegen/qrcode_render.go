package qrcodegen

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	"github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// footerFontData 内置中文字体（思源黑体，OFL 许可），用于门店名称落款绘制
//
//go:embed fonts/SourceHanSansCN-Regular.otf
var footerFontData []byte

// 成品图规格：二维码区 ≥1000×1000（STO-R21，满足 A4 打印清晰）+ 底部落款区
const (
	qrSize         = 1000 // 二维码区域边长（像素）
	footerHeight   = 96   // 底部落款区高度（像素）
	footerFontSize = 48   // 落款字号
	footerBaseline = 32   // 落款基线距画布底部距离
)

// RenderQrPng 渲染带落款的二维码成品 PNG（content 为二维码内容，footer 为门店名称落款）
func RenderQrPng(content, footer string) ([]byte, error) {
	// 生成二维码图像
	qrImg, err := renderQrImage(content)
	if err != nil {
		return nil, err
	}
	// 合成白底画布：上部二维码 + 底部落款
	canvas := image.NewRGBA(image.Rect(0, 0, qrSize, qrSize+footerHeight))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(0, 0, qrSize, qrSize), qrImg, image.Point{}, draw.Over)
	// 绘制落款文字
	if err = drawFooter(canvas, footer); err != nil {
		return nil, err
	}
	return encodePng(canvas)
}

// renderQrImage 生成 qrSize 尺寸的二维码图像（中等纠错级别）
func renderQrImage(content string) (image.Image, error) {
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return nil, fmt.Errorf("生成二维码失败: %w", err)
	}
	return qr.Image(qrSize), nil
}

// drawFooter 在画布底部水平居中绘制落款文字（内置中文字体）
func drawFooter(canvas *image.RGBA, footer string) error {
	face, err := newFooterFace()
	if err != nil {
		return err
	}
	drawer := &font.Drawer{Dst: canvas, Src: image.NewUniform(color.Black), Face: face}
	// 水平居中：画布宽减去文字宽后取半
	width := drawer.MeasureString(footer)
	drawer.Dot = fixed.P((qrSize-width.Ceil())/2, qrSize+footerHeight-footerBaseline)
	drawer.DrawString(footer)
	return nil
}

// newFooterFace 解析内置字体并创建指定字号的字面
func newFooterFace() (font.Face, error) {
	ft, err := opentype.Parse(footerFontData)
	if err != nil {
		return nil, fmt.Errorf("解析内置字体失败: %w", err)
	}
	return opentype.NewFace(ft, &opentype.FaceOptions{Size: footerFontSize, DPI: 72})
}

// encodePng 将图像编码为 PNG 字节
func encodePng(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	// 编码失败属系统级异常，由调用方记录日志
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("编码PNG失败: %w", err)
	}
	return buf.Bytes(), nil
}
