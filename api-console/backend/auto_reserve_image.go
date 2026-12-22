package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// 自动预约签字图片：接受常见图片（PNG / JPEG / GIF，其它格式如 WebP / HEIC / BMP / TIFF 交给 macOS 自带的 sips 转换），
// 统一保存为 auto-reserve/signature.png，后续签字上传仍按 PNG 进行。

func arIsPNG(b []byte) bool {
	return len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
}

// arImageToPNG 把上传的图片转成 PNG 字节。
func arImageToPNG(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, fmt.Errorf("图片为空")
	}
	if arIsPNG(b) {
		// 仍解码一次，确认是有效 PNG
		if _, _, err := image.Decode(bytes.NewReader(b)); err == nil {
			return b, nil
		}
	}
	if im, _, err := image.Decode(bytes.NewReader(b)); err == nil {
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			return nil, fmt.Errorf("转换 PNG 失败：%w", err)
		}
		return buf.Bytes(), nil
	}
	// 标准库不支持的格式（WebP、HEIC、BMP、TIFF 等）：用 sips 转
	if _, err := os.Stat("/usr/bin/sips"); err == nil {
		dir, err := os.MkdirTemp("", "ar-sig-*")
		if err == nil {
			defer os.RemoveAll(dir)
			in := filepath.Join(dir, "in")
			out := filepath.Join(dir, "out.png")
			if os.WriteFile(in, b, 0o600) == nil {
				if err := exec.Command("/usr/bin/sips", "-s", "format", "png", in, "--out", out).Run(); err == nil {
					if pb, err := os.ReadFile(out); err == nil && arIsPNG(pb) {
						return pb, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("无法识别图片，请上传 PNG、JPG/JPEG 等常见图片")
}
