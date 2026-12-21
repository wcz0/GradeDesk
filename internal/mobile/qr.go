package mobile

import (
	"encoding/base64"

	qrcode "github.com/skip2/go-qrcode"
)

// QRCodeDataURL 生成指定 URL 的 PNG 二维码 Data URL（可直接绑定至 <img src>）。
func QRCodeDataURL(targetURL string, size int) (string, error) {
	if size <= 0 {
		size = 240
	}
	pngBytes, err := qrcode.Encode(targetURL, qrcode.Medium, size)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}
