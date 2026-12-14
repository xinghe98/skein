package office

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// MaxStageFileBytes caps uploaded/staged attachment size at 25 MiB.
	MaxStageFileBytes = 25 << 20
	// InboxRelDir is the workspace-relative directory holding staged office/binary uploads.
	InboxRelDir = ".skein/inbox"
)

var (
	// ErrAttachmentTooLarge is returned when a staged upload exceeds MaxStageFileBytes.
	ErrAttachmentTooLarge = errors.New("attachment exceeds 25 MiB staging limit")
)

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SanitizeFileName converts an arbitrary client filename into a safe single-segment
// cross-platform filename while preserving CJK characters and internal spaces.
func SanitizeFileName(name string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	base := path.Base(norm)
	if base == "" || base == "." || base == "/" || base == ".." {
		return "attachment.bin"
	}

	var b strings.Builder
	for _, r := range base {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}

	cleaned := strings.TrimSpace(b.String())
	cleaned = strings.TrimLeft(cleaned, ".")
	cleaned = strings.TrimRight(cleaned, ". ")
	if cleaned == "" {
		return "attachment.bin"
	}

	// Guard against Windows reserved device basenames (e.g. CON.txt, NUL).
	ext := path.Ext(cleaned)
	stem := strings.TrimSuffix(cleaned, ext)
	if windowsReservedNames[strings.ToUpper(stem)] {
		cleaned = "_" + cleaned
	}

	// Cap total filename length to 120 runes while keeping the file extension intact.
	const maxRunes = 120
	if utf8.RuneCountInString(cleaned) > maxRunes {
		extRunes := utf8.RuneCountInString(ext)
		if extRunes > 0 && extRunes < 24 {
			stemTrim, _ := truncateRunes(stem, maxRunes-extRunes)
			cleaned = strings.TrimSpace(stemTrim) + ext
		} else {
			cleaned, _ = truncateRunes(cleaned, maxRunes)
		}
	}
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "attachment.bin"
	}
	return cleaned
}

// StageUploadedFile writes raw bytes into <workspaceRoot>/.skein/inbox/<YYYYMMDD-HHMMSS>_<name>,
// enforcing the 25 MiB size limit and returning structured metadata + compact summary.
func StageUploadedFile(workspaceRoot, fileName, mimeType string, raw []byte) (protocol.WorkspaceStageAttachmentResult, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return protocol.WorkspaceStageAttachmentResult{}, fmt.Errorf("%w: empty workspace root", ErrInvalidWorkspacePath)
	}
	if int64(len(raw)) > MaxStageFileBytes {
		return protocol.WorkspaceStageAttachmentResult{}, fmt.Errorf("%w (%d bytes)", ErrAttachmentTooLarge, len(raw))
	}

	cleanName := SanitizeFileName(fileName)
	if path.Ext(cleanName) == "" {
		if inferredExt := extForMimeType(mimeType); inferredExt != "" {
			cleanName += inferredExt
		}
	}

	inboxAbs, _, err := ResolveWorkspacePath(workspaceRoot, InboxRelDir)
	if err != nil {
		return protocol.WorkspaceStageAttachmentResult{}, err
	}
	if err := os.MkdirAll(inboxAbs, 0o755); err != nil {
		return protocol.WorkspaceStageAttachmentResult{}, fmt.Errorf("create staging inbox: %w", err)
	}

	stamp := time.Now().UTC().Format("20060102-150405")
	relCandidate := path.Join(InboxRelDir, stamp+"_"+cleanName)
	var (
		targetAbs string
		targetRel string
	)
	for suffix := 0; suffix < 1000; suffix++ {
		cand := relCandidate
		if suffix > 0 {
			ext := path.Ext(cleanName)
			stem := strings.TrimSuffix(cleanName, ext)
			cand = path.Join(InboxRelDir, fmt.Sprintf("%s_%s_%d%s", stamp, stem, suffix, ext))
		}
		absPath, relSlash, resolveErr := ResolveWorkspacePath(workspaceRoot, cand)
		if resolveErr != nil {
			return protocol.WorkspaceStageAttachmentResult{}, resolveErr
		}
		if _, statErr := os.Stat(absPath); errors.Is(statErr, os.ErrNotExist) {
			targetAbs = absPath
			targetRel = relSlash
			break
		}
	}
	if targetAbs == "" {
		return protocol.WorkspaceStageAttachmentResult{}, fmt.Errorf("unable to allocate unique staged file name for %q", cleanName)
	}

	if err := writeFileAtomic(targetAbs, raw, 0o644); err != nil {
		return protocol.WorkspaceStageAttachmentResult{}, fmt.Errorf("stage file %q: %w", targetRel, err)
	}

	resolvedMime := strings.TrimSpace(mimeType)
	if resolvedMime == "" || resolvedMime == "application/octet-stream" {
		resolvedMime = protocol.DetectMimeTypeByPath(cleanName)
	}
	category := protocol.ClassifyArtifactCategory(cleanName)
	summary := summarizeOfficeFile(targetAbs, targetRel, resolvedMime, int64(len(raw)))

	return protocol.WorkspaceStageAttachmentResult{
		Path:         targetAbs,
		RelativePath: targetRel,
		SizeBytes:    int64(len(raw)),
		MimeType:     resolvedMime,
		Category:     category,
		Summary:      summary,
	}, nil
}

// StageTurnAttachments prepares turn attachments before forwarding them to an agent harness:
//   - Multimodal vision images (image/png|jpeg|webp|gif) and non-file attachments are passed through untouched.
//   - Non-image data:<mime>;base64,... file uploads (e.g. mobile .xlsx/.docx/.pdf) are decoded,
//     written into .skein/inbox/, and rewritten with their workspace-relative Path and a compact
//     metadata summary (never leaving multi-MB base64 blobs in Content).
//   - Existing binary office files referenced on disk with empty Content receive a compact metadata
//     summary (sheet/header/page/slide counts + size) so harnesses know the exact path and structure.
func StageTurnAttachments(workspaceRoot string, atts []protocol.ContextAttachment) []protocol.ContextAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]protocol.ContextAttachment, len(atts))
	for i, att := range atts {
		out[i] = stageSingleTurnAttachment(workspaceRoot, att)
	}
	return out
}

func stageSingleTurnAttachment(workspaceRoot string, att protocol.ContextAttachment) protocol.ContextAttachment {
	if att.Kind != protocol.ContextAttachmentFile {
		return att
	}

	// Case 1: Inline data:<mime>;base64,... payload.
	if mimeType, b64Payload, isDataURI := parseBase64DataURI(att.Content); isDataURI {
		if isNativeVisionImageMime(mimeType) {
			return att
		}
		decoded, err := decodeBase64Flexible(b64Payload)
		if err != nil {
			att.Content = fmt.Sprintf("[Binary attachment %q could not be decoded (%s); raw base64 omitted]", SanitizeFileName(att.Path), mimeType)
			return att
		}
		fileName := strings.TrimSpace(att.Path)
		if fileName == "" {
			fileName = "upload" + extForMimeType(mimeType)
		}
		res, err := StageUploadedFile(workspaceRoot, fileName, mimeType, decoded)
		if err != nil {
			att.Content = fmt.Sprintf("[Attachment %q (%s, %s) could not be staged: %v; raw base64 omitted]",
				SanitizeFileName(fileName), mimeType, formatByteSize(int64(len(decoded))), err)
			return att
		}
		att.Path = res.RelativePath
		att.Content = formatStagedMetadataSummary(res.RelativePath, res.MimeType, res.SizeBytes, res.Summary)
		return att
	}

	// Case 2: Existing binary office file on disk with empty Content.
	if strings.TrimSpace(att.Content) == "" && strings.TrimSpace(att.Path) != "" && strings.TrimSpace(workspaceRoot) != "" {
		absPath, relSlash, err := ResolveWorkspacePath(workspaceRoot, att.Path)
		if err != nil || relSlash == "" {
			return att
		}
		if !isBinaryOfficeAttachmentExt(relSlash) {
			return att
		}
		info, err := os.Stat(absPath)
		if err != nil || !info.Mode().IsRegular() {
			return att
		}
		mimeType := protocol.DetectMimeTypeByPath(relSlash)
		summary := summarizeOfficeFile(absPath, relSlash, mimeType, info.Size())
		att.Content = formatStagedMetadataSummary(relSlash, mimeType, info.Size(), summary)
		return att
	}

	return att
}

// StagePersistedTurnImages extracts inline vision image attachments (both
// data:image/*;base64,... URIs and raw base64 image uploads) so persisted turn
// events reference a readable workspace-relative file path with empty Content
// instead of storing raw base64 blobs in SQLite.
//
// If an image attachment's Path already resolves to an existing regular file
// inside workspaceRoot, it is normalized to its workspace-relative path without
// duplicating the file into .skein/inbox/. Otherwise, decoded image bytes are
// staged into .skein/inbox/<stamp>_<sanitizedName>. Non-image attachments are
// returned untouched.
func StagePersistedTurnImages(workspaceRoot string, atts []protocol.ContextAttachment) []protocol.ContextAttachment {
	if len(atts) == 0 {
		return nil
	}
	root := strings.TrimSpace(workspaceRoot)
	out := make([]protocol.ContextAttachment, len(atts))
	copy(out, atts)

	for i, att := range atts {
		kind := strings.ToLower(strings.TrimSpace(att.Kind))
		if kind != "" && kind != protocol.ContextAttachmentFile && kind != "image" {
			continue
		}
		if strings.TrimSpace(att.Content) == "" {
			continue
		}

		var (
			decoded       []byte
			mimeType      string
			isInlineImage bool
		)

		// Case A: data:<mime>;base64,<b64> inline vision image.
		if uriMime, b64Payload, isDataURI := parseBase64DataURI(att.Content); isDataURI {
			if !isNativeVisionImageMime(uriMime) {
				continue
			}
			isInlineImage = true
			mimeType = uriMime
			if rawBytes, err := decodeBase64Flexible(b64Payload); err == nil && len(rawBytes) > 0 {
				decoded = rawBytes
			}
		} else if protocol.IsPreviewableImageExt(att.Path) || kind == "image" {
			// Case B: Raw base64 image payload without a data: prefix (e.g. mobile camera/gallery uploads).
			if rawBytes, err := decodeBase64Flexible(att.Content); err == nil && len(rawBytes) > 0 {
				if detectedMime, ok := detectImageMagicMime(rawBytes); ok {
					decoded = rawBytes
					mimeType = detectedMime
					isInlineImage = true
				}
			}
		}

		if !isInlineImage {
			continue
		}

		// Never leak inline image base64 into persisted events, even if decoding or staging fails.
		out[i].Content = ""
		if len(decoded) == 0 || root == "" {
			continue
		}

		// Reuse existing regular workspace file without duplicating into .skein/inbox/.
		if strings.TrimSpace(att.Path) != "" {
			if absPath, relSlash, err := ResolveWorkspacePath(root, att.Path); err == nil && relSlash != "" {
				if info, statErr := os.Stat(absPath); statErr == nil && info.Mode().IsRegular() {
					out[i].Path = relSlash
					continue
				}
			}
		}

		fileName := strings.TrimSpace(att.Path)
		if fileName == "" {
			fileName = "image" + extForMimeType(mimeType)
		}
		if res, err := StageUploadedFile(root, fileName, mimeType, decoded); err == nil {
			out[i].Path = res.RelativePath
		}
	}

	return out
}

func detectImageMagicMime(data []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}):
		return "image/png", true
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg", true
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif", true
	case len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp", true
	default:
		return "", false
	}
}

func parseBase64DataURI(raw string) (mimeType, b64 string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < len("data:;base64,") || !strings.EqualFold(trimmed[:5], "data:") {
		return "", "", false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma < 0 {
		return "", "", false
	}
	meta := trimmed[5:comma]
	parts := strings.Split(meta, ";")
	hasBase64 := false
	for _, p := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			hasBase64 = true
			break
		}
	}
	if !hasBase64 {
		return "", "", false
	}
	mimeType = strings.ToLower(strings.TrimSpace(parts[0]))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return mimeType, strings.TrimSpace(trimmed[comma+1:]), true
}

func decodeBase64Flexible(s string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if data, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
		return data, nil
	}
	return base64.RawStdEncoding.DecodeString(cleaned)
}

func isNativeVisionImageMime(mimeType string) bool {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func isBinaryOfficeAttachmentExt(filePath string) bool {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(filePath, `\`, "/")))
	switch ext {
	case ".xlsx", ".xls", ".xlsm", ".xlsb", ".ods",
		".docx", ".doc", ".docm", ".odt", ".rtf",
		".pptx", ".ppt", ".pptm", ".odp",
		".pdf":
		return true
	default:
		return false
	}
}

func extForMimeType(mimeType string) string {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch base {
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return ".xlsx"
	case "application/vnd.ms-excel":
		return ".xls"
	case "text/csv":
		return ".csv"
	case "text/tab-separated-values":
		return ".tsv"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return ".docx"
	case "application/msword":
		return ".doc"
	case "application/vnd.openxmlformats-officedocument.presentationml.presentation":
		return ".pptx"
	case "application/vnd.ms-powerpoint":
		return ".ppt"
	case "application/pdf":
		return ".pdf"
	case "text/markdown":
		return ".md"
	case "text/plain":
		return ".txt"
	case "application/json":
		return ".json"
	case "application/zip":
		return ".zip"
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ""
	}
}

func summarizeOfficeFile(absPath, relPath, mimeType string, sizeBytes int64) string {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(relPath, `\`, "/")))
	switch ext {
	case ".xlsx", ".xlsm":
		if s := SummarizeXLSX(absPath); s != "" {
			return s
		}
	case ".csv":
		if s := SummarizeCSV(absPath, ','); s != "" {
			return s
		}
	case ".tsv":
		if s := SummarizeCSV(absPath, '\t'); s != "" {
			return s
		}
	case ".docx":
		if s := SummarizeDOCX(absPath); s != "" {
			return s
		}
	case ".pptx":
		if slides := countPPTXSlides(absPath); slides > 0 {
			return fmt.Sprintf("PPTX presentation (%d slides, %s)", slides, formatByteSize(sizeBytes))
		}
	case ".pdf":
		if pages := estimatePDFPages(absPath); pages > 0 {
			return fmt.Sprintf("PDF document (~%d pages, %s)", pages, formatByteSize(sizeBytes))
		}
		return fmt.Sprintf("PDF document (%s)", formatByteSize(sizeBytes))
	}
	cat := protocol.ClassifyArtifactCategory(relPath)
	return fmt.Sprintf("%s file (%s, %s)", cat, mimeType, formatByteSize(sizeBytes))
}

func formatStagedMetadataSummary(relPath, mimeType string, sizeBytes int64, summary string) string {
	if summary == "" {
		return fmt.Sprintf("[Office file staged at %s (%s, %s)]", relPath, mimeType, formatByteSize(sizeBytes))
	}
	return fmt.Sprintf("[Office file at %s (%s) — %s]", relPath, formatByteSize(sizeBytes), summary)
}

func countPPTXSlides(absPath string) int {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return 0
	}
	defer zr.Close()
	count := 0
	for _, f := range zr.File {
		low := strings.ToLower(strings.ReplaceAll(f.Name, `\`, "/"))
		if strings.HasPrefix(low, "ppt/slides/slide") && strings.HasSuffix(low, ".xml") {
			count++
		}
	}
	return count
}

func estimatePDFPages(absPath string) int {
	f, err := os.Open(absPath)
	if err != nil {
		return 0
	}
	defer f.Close()
	const maxScan = 8 << 20
	buf, err := io.ReadAll(io.LimitReader(f, maxScan))
	if err != nil || len(buf) == 0 {
		return 0
	}
	// Heuristic: count "/Type /Page" (with optional whitespace) while excluding "/Type /Pages".
	count := 0
	idx := 0
	needle := []byte("/Type")
	for idx < len(buf) {
		pos := bytes.Index(buf[idx:], needle)
		if pos < 0 {
			break
		}
		p := idx + pos + len(needle)
		for p < len(buf) && (buf[p] == ' ' || buf[p] == '\t' || buf[p] == '\r' || buf[p] == '\n') {
			p++
		}
		if bytes.HasPrefix(buf[p:], []byte("/Page")) {
			after := p + len("/Page")
			if after >= len(buf) || !isPDFNameChar(buf[after]) {
				count++
			}
		}
		idx = p
	}
	return count
}

func isPDFNameChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func formatByteSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024.0)
	default:
		return fmt.Sprintf("%.2f MiB", float64(n)/(1024.0*1024.0))
	}
}

func writeFileAtomic(targetPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".skein-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return err
	}
	success = true
	return nil
}
