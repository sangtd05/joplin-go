package contentutil

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var safeInlineMimeTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/jpg": true, "image/gif": true, "image/webp": true,
	"image/bmp": true, "image/x-icon": true, "image/vnd.microsoft.icon": true, "image/avif": true,
	"image/heic": true, "image/heif": true, "image/svg+xml": true, "audio/mpeg": true, "audio/mp4": true,
	"audio/ogg": true, "audio/wav": true, "audio/webm": true, "audio/flac": true, "video/mp4": true,
	"video/webm": true, "video/ogg": true, "application/pdf": true,
}

var safeFilenameRegexp = regexp.MustCompile(`[^A-Za-z0-9._\- ]`)

func SafeHeaders(rawMime, filename string) map[string]string {
	m := strings.ToLower(strings.TrimSpace(strings.Split(rawMime, ";")[0]))
	isSafe := safeInlineMimeTypes[m]
	outMime := "application/octet-stream"
	disposition := "attachment"
	if isSafe {
		outMime = m
		disposition = "inline"
	}
	base := filename
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	base = safeFilenameRegexp.ReplaceAllString(base, "_")
	encoded := url.QueryEscape(base)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	return map[string]string{
		"mime":                  outMime,
		"contentDisposition":    fmt.Sprintf(`%s; filename*=UTF-8''%s; filename="%s"`, disposition, encoded, encoded),
		"contentSecurityPolicy": "default-src 'none'; img-src 'self' data:; media-src 'self' data:; style-src 'unsafe-inline'; sandbox",
		"xContentTypeOptions":   "nosniff",
	}
}
