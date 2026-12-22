package main

import (
	"encoding/base64"
	"strings"
)

func arSignatureUploadDataURL(pngDataURL string) (string, error) {
	s := pngDataURL
	if i := strings.Index(s, ","); i >= 0 && strings.HasPrefix(s, "data:") {
		s = s[i+1:]
	}
	png, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	url, _, _, err := uploadSignaturePNGBytes(png)
	return url, err
}
