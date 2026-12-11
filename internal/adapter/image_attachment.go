package adapter

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

// ImageAttachmentData holds a validated, decoded image attachment ready for
// upstream multimodal harness protocols (ACP ImageBlock, OMP images[], or
// Codex localImage materialization).
type ImageAttachmentData struct {
	Raw      []byte
	Base64   string
	MimeType string
}

// DetectSupportedImageMime inspects binary magic bytes and returns a canonical
// vision-compatible MIME type ("image/png", "image/jpeg", "image/webp", or "image/gif").
func DetectSupportedImageMime(raw []byte) (string, bool) {
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png", true
	}
	if len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF {
		return "image/jpeg", true
	}
	if len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	if len(raw) >= 6 && (bytes.Equal(raw[:6], []byte("GIF87a")) || bytes.Equal(raw[:6], []byte("GIF89a"))) {
		return "image/gif", true
	}
	return "", false
}

// ImageMimeTypeForPath maps supported image filename extensions to canonical MIME types.
func ImageMimeTypeForPath(path string) (string, bool) {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	default:
		return "", false
	}
}

// CanonicalImageExtForMime returns the canonical file extension for a supported image MIME type.
func CanonicalImageExtForMime(mimeType string) string {
	switch normalizeSupportedImageMime(mimeType) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".png"
	}
}

func normalizeSupportedImageMime(raw string) string {
	m := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	switch m {
	case "image/png":
		return "image/png"
	case "image/jpeg", "image/jpg":
		return "image/jpeg"
	case "image/webp":
		return "image/webp"
	case "image/gif":
		return "image/gif"
	default:
		return ""
	}
}

func stripBase64Whitespace(s string) string {
	if !strings.ContainsAny(s, " \t\r\n") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func decodeBase64Payload(rawB64 string) ([]byte, bool) {
	clean := stripBase64Whitespace(strings.TrimSpace(rawB64))
	if clean == "" {
		return nil, false
	}
	if decoded, err := base64.StdEncoding.DecodeString(clean); err == nil && len(decoded) > 0 {
		return decoded, true
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(clean); err == nil && len(decoded) > 0 {
		return decoded, true
	}
	return nil, false
}

// DecodeImageAttachment resolves a ContextAttachment representing an image into
// decoded bytes, canonical standard base64 (with NO data URI prefix or line breaks),
// and a verified vision-compatible MIME type.
//
// Supported inputs:
//  1. Inline Data URI in att.Content ("data:image/jpeg;base64,...")
//  2. Inline raw standard base64 in att.Content
//  3. On-disk file path in att.Path (relative to cwd or absolute)
//
// Inline att.Content always takes precedence over local disk so uploaded remote
// images never collide with identically named local files. Invalid/non-base64
// inline text is rejected rather than double-encoded into corrupt image bytes.
func DecodeImageAttachment(cwd string, att protocol.ContextAttachment) (ImageAttachmentData, bool) {
	switch strings.ToLower(strings.TrimSpace(att.Kind)) {
	case "", "file", "image":
	default:
		return ImageAttachmentData{}, false
	}

	pathMime, pathIsImg := ImageMimeTypeForPath(att.Path)
	trimmedContent := strings.TrimSpace(att.Content)

	if trimmedContent != "" {
		var (
			dataURIMime string
			b64Part     string
			hasDataURI  bool
		)
		if len(trimmedContent) >= 5 && strings.EqualFold(trimmedContent[:5], "data:") {
			if header, payload, ok := strings.Cut(trimmedContent, ";base64,"); ok {
				hasDataURI = true
				dataURIMime = normalizeSupportedImageMime(header[5:])
				b64Part = payload
				// If it is a data URI for a non-image MIME (e.g. application/pdf), do not treat as image.
				rawMime := strings.ToLower(strings.TrimSpace(strings.Split(header[5:], ";")[0]))
				if rawMime != "" && !strings.HasPrefix(rawMime, "image/") {
					return ImageAttachmentData{}, false
				}
			}
		}

		isCandidate := strings.EqualFold(strings.TrimSpace(att.Kind), "image") || pathIsImg || hasDataURI
		if !isCandidate {
			return ImageAttachmentData{}, false
		}

		if !hasDataURI {
			b64Part = trimmedContent
		}
		raw, ok := decodeBase64Payload(b64Part)
		if !ok {
			return ImageAttachmentData{}, false
		}

		// Prefer true MIME detected from decoded magic bytes over untrusted extensions/headers.
		mimeType, detected := DetectSupportedImageMime(raw)
		if !detected {
			if dataURIMime != "" {
				mimeType = dataURIMime
			} else if pathMime != "" {
				mimeType = pathMime
			} else if strings.EqualFold(strings.TrimSpace(att.Kind), "image") {
				mimeType = "image/png"
			} else {
				return ImageAttachmentData{}, false
			}
		}

		return ImageAttachmentData{
			Raw:      raw,
			Base64:   base64.StdEncoding.EncodeToString(raw),
			MimeType: mimeType,
		}, true
	}

	if !pathIsImg && !strings.EqualFold(strings.TrimSpace(att.Kind), "image") {
		return ImageAttachmentData{}, false
	}
	trimmedPath := strings.TrimSpace(att.Path)
	if trimmedPath == "" {
		return ImageAttachmentData{}, false
	}
	target := trimmedPath
	if !filepath.IsAbs(target) && strings.TrimSpace(cwd) != "" {
		target = filepath.Join(cwd, target)
	}
	raw, err := os.ReadFile(target)
	if err != nil || len(raw) == 0 {
		return ImageAttachmentData{}, false
	}
	mimeType, detected := DetectSupportedImageMime(raw)
	if !detected {
		if pathMime != "" {
			mimeType = pathMime
		} else {
			return ImageAttachmentData{}, false
		}
	}
	return ImageAttachmentData{
		Raw:      raw,
		Base64:   base64.StdEncoding.EncodeToString(raw),
		MimeType: mimeType,
	}, true
}
