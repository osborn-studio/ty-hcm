// 只使用生成的合成图片和单页文档检验格式与正文。
package per

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

// TestPERDraftFormatImages 不能仅凭文件后缀、头部或类型声明接收原件。
func TestPERDraftFormatImages(t *testing.T) {
	var pngData, jpegData bytes.Buffer
	sample := image.NewRGBA(image.Rect(0, 0, 2, 3))
	if err := png.Encode(&pngData, sample); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegData, sample, nil); err != nil {
		t.Fatal(err)
	}
	// 合法扩展名不区分大小写。
	for _, name := range []string{"合成.PNG", "样本.jpg", "样本.jpeg"} {
		raw := jpegData.Bytes()
		if name == "合成.PNG" {
			raw = pngData.Bytes()
		}
		if _, err := CheckMaterial(name, raw); err != nil {
			t.Fatal(name, err)
		}
	}
	invalidMaterialImages(t, &pngData, &jpegData)
}

// invalidMaterialImages 验证与实际图片格式不一致的文件拒绝路径。
func invalidMaterialImages(t *testing.T, pngData, jpegData *bytes.Buffer) {
	t.Helper()
	// 只换扩展名、截断正文、任意路径、伪 PDF、超限均不应通过。
	for name, raw := range map[string][]byte{"x.jpg": pngData.Bytes(), "a.PNG": pngData.Bytes()[:24], "x.pdf": []byte("%PDF-1.7\n%%EOF"), "../x.png": pngData.Bytes(), "x.gif": jpegData.Bytes(), "big.png": make([]byte, 20<<20+1)} {
		if _, err := CheckMaterial(name, raw); err == nil {
			t.Error(name)
		}
	}
}

// syntheticPDF 一页空白材料，交叉索引按真实字节位置生成。
func syntheticPDF() []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := []int{}
	for i, body := range []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /Resources << >> /MediaBox [0 0 200 200] >>"} {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	// 目录指向首个对象，交叉索引指向三个实际对象。
	start := b.Len()
	b.WriteString("xref\n0 4\n0000000000 65535 f \n")
	for _, n := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", start)
	return b.Bytes()
}

// TestPERDraftFormatPDF 有效 PDF 需能读到页面，替换页树、内容截断及伪装后缀都须拒绝。
func TestPERDraftFormatPDF(t *testing.T) {
	raw := syntheticPDF()
	if _, err := CheckMaterial("原件.pdf", raw); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckMaterial("原件.png", raw); err == nil {
		t.Fatal("文件格式与扩展名不一致")
	}
	for _, bad := range [][]byte{raw[:len(raw)-7], bytes.Replace(raw, []byte("/Pages 2"), []byte("/Pages 9"), 1), append(raw, 1)} {
		if _, err := CheckMaterial("原件.pdf", bad); err == nil {
			t.Fatal("损坏文件通过")
		}
	}
}
