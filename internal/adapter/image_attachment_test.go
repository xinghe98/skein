package adapter

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDecodeImageAttachment(t *testing.T) {
	// Valid minimal binary signatures.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	jpgBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}
	webpBytes := []byte{'R', 'I', 'F', 'F', 0x10, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' '}
	gifBytes := []byte{'G', 'I', 'F', '8', '9', 'a', 0x01, 0x00, 0x01, 0x00}

	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)
	jpgB64 := base64.StdEncoding.EncodeToString(jpgBytes)
	webpB64 := base64.StdEncoding.EncodeToString(webpBytes)
	gifB64 := base64.StdEncoding.EncodeToString(gifBytes)

	workDir := t.TempDir()
	diskPNG := filepath.Join(workDir, "disk.png")
	if err := os.WriteFile(diskPNG, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("inline_data_uri_strips_prefix_without_double_encoding", func(t *testing.T) {
		img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "screenshot.png",
			Content: "data:image/png;base64," + pngB64,
		})
		if !ok {
			t.Fatal("expected Data URI PNG to decode")
		}
		if img.MimeType != "image/png" {
			t.Fatalf("MimeType = %q, want image/png", img.MimeType)
		}
		if img.Base64 != pngB64 {
			t.Fatalf("Base64 = %q, want %q (must not double-encode Data URI)", img.Base64, pngB64)
		}
		if !bytes.Equal(img.Raw, pngBytes) {
			t.Fatalf("Raw bytes mismatch: got %x, want %x", img.Raw, pngBytes)
		}
	})

	t.Run("inline_raw_base64_with_whitespace_decodes_cleanly", func(t *testing.T) {
		wrapped := jpgB64[:6] + "\n  " + jpgB64[6:] + "\r\n"
		img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "camera.jpg",
			Content: wrapped,
		})
		if !ok {
			t.Fatal("expected raw base64 JPEG to decode")
		}
		if img.MimeType != "image/jpeg" || img.Base64 != jpgB64 {
			t.Fatalf("unexpected decoded JPEG: mime=%q b64=%q", img.MimeType, img.Base64)
		}
	})

	t.Run("magic_bytes_override_mismatched_extension_and_data_uri_header", func(t *testing.T) {
		img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "wrong_ext.jpg",
			Content: "data:image/jpeg;base64," + webpB64,
		})
		if !ok {
			t.Fatal("expected mismatched-extension WebP to decode")
		}
		if img.MimeType != "image/webp" || img.Base64 != webpB64 {
			t.Fatalf("expected magic-byte MIME image/webp, got mime=%q b64=%q", img.MimeType, img.Base64)
		}
		if ext := CanonicalImageExtForMime(img.MimeType); ext != ".webp" {
			t.Fatalf("CanonicalImageExtForMime(%q) = %q, want .webp", img.MimeType, ext)
		}
	})

	t.Run("extensionless_filename_with_data_uri_and_gif_magic", func(t *testing.T) {
		img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "1000012345",
			Content: "data:image/gif;base64," + gifB64,
		})
		if !ok {
			t.Fatal("expected extensionless GIF Data URI to decode")
		}
		if img.MimeType != "image/gif" || img.Base64 != gifB64 {
			t.Fatalf("unexpected decoded GIF: mime=%q b64=%q", img.MimeType, img.Base64)
		}
	})

	t.Run("inline_content_takes_precedence_over_same_named_disk_file", func(t *testing.T) {
		img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "disk.png",
			Content: jpgB64,
		})
		if !ok {
			t.Fatal("expected inline JPEG to take precedence over disk.png")
		}
		if img.MimeType != "image/jpeg" || !bytes.Equal(img.Raw, jpgBytes) {
			t.Fatalf("expected inline JPEG bytes, got mime=%q raw=%x", img.MimeType, img.Raw)
		}
	})

	t.Run("on_disk_relative_image_fallback", func(t *testing.T) {
		img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind: "file",
			Path: "disk.png",
		})
		if !ok {
			t.Fatal("expected on-disk relative PNG to decode")
		}
		if img.MimeType != "image/png" || img.Base64 != pngB64 {
			t.Fatalf("unexpected disk image: mime=%q b64=%q", img.MimeType, img.Base64)
		}
	})

	t.Run("rejects_corrupt_inline_base64_and_non_image_data_uris", func(t *testing.T) {
		// Corrupt base64 text on a .png path must NOT be double-encoded as fake image bytes.
		if img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "broken.png",
			Content: "not-valid-base64!!!",
		}); ok {
			t.Fatalf("expected corrupt inline base64 to be rejected, got %+v", img)
		}

		// Non-image Data URI (PDF) must NOT be treated as an image attachment.
		pdfB64 := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7\n"))
		if img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "spec.pdf",
			Content: "data:application/pdf;base64," + pdfB64,
		}); ok {
			t.Fatalf("expected PDF Data URI to be rejected as image, got %+v", img)
		}

		// Unsupported image format (e.g. raw HEIC without PNG/JPEG/WebP/GIF magic) must be rejected.
		heicFake := base64.StdEncoding.EncodeToString([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c'})
		if img, ok := DecodeImageAttachment(workDir, protocol.ContextAttachment{
			Kind:    "file",
			Path:    "photo.heic",
			Content: "data:image/heic;base64," + heicFake,
		}); ok {
			t.Fatalf("expected raw HEIC to be rejected, got %+v", img)
		}
	})
}
