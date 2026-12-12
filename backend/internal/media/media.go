package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	MaxThumbDim     = 420
	MaxPreviewDim   = 2048
	MaxThumbWorkers = 4
)

var (
	ErrUnsupportedRotate = errors.New("image format does not support rotation")
	ErrNoFfmpeg          = errors.New("ffmpeg is not available")
)

var imageExts = map[string]bool{
	"jpg": true, "jpeg": true, "png": true, "gif": true,
	"webp": true, "svg": true, "bmp": true, "avif": true,
	"ico": true, "tif": true, "tiff": true, "heic": true,
	"heif": true, "dng": true, "cr2": true, "nef": true,
	"arw": true, "orf": true, "rw2": true,
}

var previewImageExts = map[string]bool{
	"heic": true, "heif": true, "tif": true, "tiff": true,
	"dng": true, "cr2": true, "nef": true, "arw": true,
	"orf": true, "rw2": true,
}

var videoExts = map[string]bool{
	"mp4": true, "webm": true, "mov": true, "mkv": true,
	"m4v": true, "ogv": true, "avi": true, "3gp": true,
	"wmv": true, "flv": true, "ts": true, "m2ts": true,
	"mpeg": true, "mpg": true,
}

var transcodeVideoExts = map[string]bool{
	"mkv": true, "avi": true, "wmv": true, "flv": true,
	"ts": true, "m2ts": true, "mpeg": true, "mpg": true,
}

var archiveExts = map[string]bool{
	"zip": true, "cbz": true, "jar": true, "epub": true,
	"apk": true, "whl": true, "tar": true, "tgz": true,
}

var audioExts = map[string]bool{
	"mp3": true, "wav": true, "ogg": true, "flac": true,
	"m4a": true, "aac": true, "opus": true, "wma": true,
}

var markdownExts = map[string]bool{
	"md": true, "markdown": true, "mdx": true,
}

var textExts = map[string]bool{
	"txt": true, "log": true, "json": true, "jsonl": true,
	"yaml": true, "yml": true, "toml": true, "xml": true,
	"csv": true, "tsv": true, "ini": true, "conf": true,
	"cfg": true, "env": true, "sh": true, "bash": true,
	"zsh": true, "fish": true, "py": true, "js": true,
	"mjs": true, "cjs": true, "ts": true, "tsx": true,
	"jsx": true, "go": true, "rs": true, "c": true,
	"cpp": true, "cc": true, "h": true, "hpp": true,
	"java": true, "kt": true, "rb": true, "php": true,
	"html": true, "htm": true, "css": true, "scss": true,
	"less": true, "sql": true, "srt": true, "vtt": true,
	"nfo": true, "gitignore": true, "dockerignore": true,
	"editorconfig": true, "dockerfile": true, "makefile": true,
}

var knownTextNames = map[string]bool{
	"readme": true, "license": true, "makefile": true,
	"dockerfile": true, "changelog": true, "authors": true,
	"todo": true, "notes": true,
}

var fallbackMimes = map[string]string{
	"webp":     "image/webp",
	"avif":     "image/avif",
	"svg":      "image/svg+xml",
	"mkv":      "video/x-matroska",
	"mov":      "video/quicktime",
	"mp4":      "video/mp4",
	"webm":     "video/webm",
	"flac":     "audio/flac",
	"opus":     "audio/opus",
	"m4a":      "audio/mp4",
	"ogg":      "audio/ogg",
	"mp3":      "audio/mpeg",
	"wav":      "audio/wav",
	"md":       "text/markdown; charset=utf-8",
	"markdown": "text/markdown; charset=utf-8",
	"pdf":      "application/pdf",
}

func Classify(filename string) (category, ext, mimeType string) {
	lowerName := strings.ToLower(filename)
	rawExt := filepath.Ext(filename)
	ext = strings.ToLower(strings.TrimPrefix(rawExt, "."))

	if strings.HasSuffix(lowerName, ".tar.gz") {
		ext = "tar.gz"
	}

	switch {
	case imageExts[ext]:
		category = "image"
	case videoExts[ext]:
		category = "video"
	case audioExts[ext]:
		category = "audio"
	case ext == "pdf":
		category = "pdf"
	case ext == "tar.gz" || archiveExts[ext]:
		category = "archive"
	case markdownExts[ext]:
		category = "markdown"
	case textExts[ext] || (ext == "" && knownTextNames[lowerName]):
		category = "text"
	default:
		category = "other"
	}

	if m, ok := fallbackMimes[ext]; ok {
		mimeType = m
	} else if rawExt != "" {
		mimeType = mime.TypeByExtension(rawExt)
	}
	if mimeType == "" {
		if category == "text" || category == "markdown" {
			mimeType = "text/plain; charset=utf-8"
		} else if category == "archive" {
			mimeType = "application/octet-stream"
		} else {
			mimeType = "application/octet-stream"
		}
	}
	return category, ext, mimeType
}

func FilterBucket(category string) string {
	switch category {
	case "image", "video", "audio":
		return category
	case "pdf", "markdown", "text":
		return "doc"
	default:
		return "other"
	}
}

func NeedsImagePreview(category, ext string) bool {
	return category == "image" && previewImageExts[ext] && HasFfmpeg()
}

func NeedsVideoTranscode(category, ext string) bool {
	return category == "video" && transcodeVideoExts[ext] && HasFfmpeg()
}

func IsRotatable(ext string) bool {
	switch ext {
	case "jpg", "jpeg", "png", "gif":
		return true
	case "webp":
		return HasFfmpeg()
	default:
		return false
	}
}

func SupportsThumb(category, ext string) bool {
	if category == "image" {
		if previewImageExts[ext] {
			return HasFfmpeg()
		}
		return true
	}
	if category == "video" {
		return HasFfmpeg()
	}
	if category == "pdf" {
		return HasPdftoppm()
	}
	return false
}

var (
	ffmpegOnce   sync.Once
	ffmpegPath   string
	pdftoppmOnce sync.Once
	pdftoppmPath string
)

func HasFfmpeg() bool {
	ffmpegOnce.Do(func() {
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			ffmpegPath = p
		}
	})
	return ffmpegPath != ""
}

func HasPdftoppm() bool {
	pdftoppmOnce.Do(func() {
		if p, err := exec.LookPath("pdftoppm"); err == nil {
			pdftoppmPath = p
		}
	})
	return pdftoppmPath != ""
}

// Thumbnailer generates and caches JPEG thumbnails on disk with concurrency limits.
type Thumbnailer struct {
	cacheDir string
	sem      chan struct{}

	mu     sync.Mutex
	inLock map[string]*sync.Mutex
}

func NewThumbnailer(cacheDir string) *Thumbnailer {
	_ = os.MkdirAll(cacheDir, 0o755)
	return &Thumbnailer{
		cacheDir: cacheDir,
		sem:      make(chan struct{}, MaxThumbWorkers),
		inLock:   make(map[string]*sync.Mutex),
	}
}

func (t *Thumbnailer) lockFor(key string) *sync.Mutex {
	t.mu.Lock()
	defer t.mu.Unlock()
	if l, ok := t.inLock[key]; ok {
		return l
	}
	l := &sync.Mutex{}
	t.inLock[key] = l
	return l
}

const lruTouchInterval = 24 * time.Hour

func (t *Thumbnailer) thumbCachePath(absPath string, info os.FileInfo) (string, string) {
	keyHash := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", absPath, info.ModTime().UnixNano(), info.Size())))
	key := hex.EncodeToString(keyHash[:])
	subdir := filepath.Join(t.cacheDir, key[:2])
	return key, filepath.Join(subdir, key+".jpg")
}

func (t *Thumbnailer) previewCachePath(absPath string, info os.FileInfo) (string, string) {
	keyHash := sha256.Sum256([]byte(fmt.Sprintf("preview|%s|%d|%d", absPath, info.ModTime().UnixNano(), info.Size())))
	key := hex.EncodeToString(keyHash[:])
	subdir := filepath.Join(t.cacheDir, "previews", key[:2])
	return key, filepath.Join(subdir, key+".jpg")
}

// touchForLRU refreshes a cached thumbnail's mtime at most once per 24h so CachePruner
// evicts least-recently-viewed thumbnails (and orphaned files) without excessive SSD wear
// and without ever waking sleeping HDDs.
func touchForLRU(cachePath string, modTime time.Time) {
	if time.Since(modTime) > lruTouchInterval {
		now := time.Now()
		_ = os.Chtimes(cachePath, now, now)
	}
}

// Invalidate immediately removes any cached thumbnail and preview for a file that was
// deleted, trashed, moved, renamed, or rotated (zero background HDD polling needed).
func (t *Thumbnailer) Invalidate(absPath string, info os.FileInfo) {
	if t == nil || info == nil || info.IsDir() {
		return
	}
	_, thumbPath := t.thumbCachePath(absPath, info)
	_ = os.Remove(thumbPath)
	_, previewPath := t.previewCachePath(absPath, info)
	_ = os.Remove(previewPath)
}

// GetOrCreate returns the cached JPEG thumbnail path. For SVG images, it returns ("", true, nil)
// indicating the caller should serve the raw SVG directly.
func (t *Thumbnailer) GetOrCreate(ctx context.Context, absPath string, info os.FileInfo, category, ext string) (string, bool, error) {
	if category == "image" && ext == "svg" {
		return "", true, nil
	}
	if !SupportsThumb(category, ext) {
		return "", false, errors.New("thumbnail not supported for file type")
	}

	key, thumbPath := t.thumbCachePath(absPath, info)
	subdir := filepath.Dir(thumbPath)

	if st, err := os.Stat(thumbPath); err == nil && st.Size() > 0 {
		touchForLRU(thumbPath, st.ModTime())
		return thumbPath, false, nil
	}

	l := t.lockFor(key)
	l.Lock()
	defer l.Unlock()

	if st, err := os.Stat(thumbPath); err == nil && st.Size() > 0 {
		touchForLRU(thumbPath, st.ModTime())
		return thumbPath, false, nil
	}

	if err := os.MkdirAll(subdir, 0o755); err != nil {
		return "", false, err
	}

	select {
	case t.sem <- struct{}{}:
		defer func() { <-t.sem }()
	case <-ctx.Done():
		return "", false, ctx.Err()
	}

	tmpPath := thumbPath + ".tmp"
	var genErr error

	if category == "video" {
		genErr = generateVideoThumbFfmpeg(ctx, absPath, tmpPath)
	} else if category == "pdf" {
		genErr = generatePdfThumb(ctx, absPath, tmpPath)
	} else {
		switch ext {
		case "jpg", "jpeg", "png", "gif":
			genErr = generateNativeImageThumb(absPath, ext, tmpPath)
		default:
			genErr = generateImageThumbFfmpeg(ctx, absPath, tmpPath, MaxThumbDim)
		}
	}

	if genErr != nil {
		_ = os.Remove(tmpPath)
		return "", false, genErr
	}
	if err := os.Rename(tmpPath, thumbPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", false, err
	}
	return thumbPath, false, nil
}

// GetOrCreatePreview generates a high-resolution (up to 2048px) cached JPEG preview
// for browser-unfriendly image formats (HEIC, TIFF, RAW).
func (t *Thumbnailer) GetOrCreatePreview(ctx context.Context, absPath string, info os.FileInfo) (string, error) {
	if !HasFfmpeg() {
		return "", ErrNoFfmpeg
	}
	key, previewPath := t.previewCachePath(absPath, info)
	subdir := filepath.Dir(previewPath)

	if st, err := os.Stat(previewPath); err == nil && st.Size() > 0 {
		touchForLRU(previewPath, st.ModTime())
		return previewPath, nil
	}

	l := t.lockFor("preview:" + key)
	l.Lock()
	defer l.Unlock()

	if st, err := os.Stat(previewPath); err == nil && st.Size() > 0 {
		touchForLRU(previewPath, st.ModTime())
		return previewPath, nil
	}
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		return "", err
	}

	select {
	case t.sem <- struct{}{}:
		defer func() { <-t.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	tmpPath := previewPath + ".tmp"
	if err := generateImageThumbFfmpeg(ctx, absPath, tmpPath, MaxPreviewDim); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, previewPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return previewPath, nil
}

// StreamTranscodedVideo streams a browser-compatible fragmented MP4 for non-browser
// video containers (MKV, AVI, WMV, FLV, etc.) directly to w via ffmpeg.
func StreamTranscodedVideo(ctx context.Context, w http.ResponseWriter, absPath string) error {
	if !HasFfmpeg() {
		return ErrNoFfmpeg
	}
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-i", absPath,
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "23", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "frag_keyframe+empty_moov+faststart",
		"-f", "mp4",
		"pipe:1",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)

	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
	return nil
}

func generateNativeImageThumb(absPath, ext, outPath string) error {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}

	var img image.Image
	switch ext {
	case "jpg", "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(data))
		if err == nil {
			if orient := readExifOrientation(data); orient > 1 {
				img = applyOrientation(img, orient)
			}
		}
	case "png":
		img, err = png.Decode(bytes.NewReader(data))
	case "gif":
		img, err = gif.Decode(bytes.NewReader(data))
	default:
		img, _, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return err
	}

	resized := resizeFit(img, MaxThumbDim)

	out, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer out.Close()

	if err := jpeg.Encode(out, resized, &jpeg.Options{Quality: 82}); err != nil {
		return err
	}
	return out.Close()
}

func generateImageThumbFfmpeg(ctx context.Context, absPath, outPath string, maxDim int) error {
	if !HasFfmpeg() {
		return ErrNoFfmpeg
	}
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	vf := fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", maxDim, maxDim)
	cmd := exec.CommandContext(cctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", absPath,
		"-vf", vf,
		"-frames:v", "1",
		"-f", "mjpeg",
		"-q:v", "3",
		outPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg image thumb: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func generatePdfThumb(ctx context.Context, absPath, outPath string) error {
	if !HasPdftoppm() {
		return errors.New("pdftoppm is not available")
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	// pdftoppm appends ".jpg" to the output prefix
	prefix := outPath + "_pdf"
	cmd := exec.CommandContext(cctx, pdftoppmPath,
		"-jpeg", "-jpegopt", "quality=82",
		"-f", "1", "-l", "1",
		"-scale-to", fmt.Sprintf("%d", MaxThumbDim),
		"-singlefile",
		absPath,
		prefix,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(prefix + ".jpg")
		return fmt.Errorf("pdftoppm: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	genFile := prefix + ".jpg"
	st, err := os.Stat(genFile)
	if err != nil || st.Size() == 0 {
		_ = os.Remove(genFile)
		return errors.New("empty pdf thumbnail")
	}
	return os.Rename(genFile, outPath)
}

func generateVideoThumbFfmpeg(ctx context.Context, absPath, outPath string) error {
	if !HasFfmpeg() {
		return ErrNoFfmpeg
	}
	vf := fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", MaxThumbDim, MaxThumbDim)

	trySeek := func(ss string) error {
		cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		args := []string{"-hide_banner", "-loglevel", "error", "-y"}
		if ss != "" {
			args = append(args, "-ss", ss)
		}
		args = append(args,
			"-i", absPath,
			"-vf", vf,
			"-frames:v", "1",
			"-f", "mjpeg",
			"-q:v", "4",
			outPath,
		)
		cmd := exec.CommandContext(cctx, ffmpegPath, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ffmpeg video thumb: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		st, err := os.Stat(outPath)
		if err != nil || st.Size() == 0 {
			return errors.New("empty video thumbnail")
		}
		return nil
	}

	if err := trySeek("00:00:01"); err == nil {
		return nil
	}
	return trySeek("")
}

// RotateImageFile rotates an image on disk 90 degrees clockwise (cw=true) or counter-clockwise.
func RotateImageFile(absPath, ext string, cw bool) error {
	info, err := os.Stat(absPath)
	if err != nil {
		return err
	}
	mode := info.Mode().Perm()

	switch ext {
	case "jpg", "jpeg", "png", "gif":
		data, err := os.ReadFile(absPath)
		if err != nil {
			return err
		}
		var img image.Image
		switch ext {
		case "jpg", "jpeg":
			img, err = jpeg.Decode(bytes.NewReader(data))
			if err == nil {
				if orient := readExifOrientation(data); orient > 1 {
					img = applyOrientation(img, orient)
				}
			}
		case "png":
			img, err = png.Decode(bytes.NewReader(data))
		case "gif":
			img, err = gif.Decode(bytes.NewReader(data))
		}
		if err != nil {
			return err
		}

		rotated := rotate90(img, cw)

		tmpFile, err := os.CreateTemp(filepath.Dir(absPath), ".rotate-*."+ext)
		if err != nil {
			return err
		}
		tmpName := tmpFile.Name()
		cleanup := func() {
			_ = tmpFile.Close()
			_ = os.Remove(tmpName)
		}

		switch ext {
		case "jpg", "jpeg":
			err = jpeg.Encode(tmpFile, rotated, &jpeg.Options{Quality: 92})
		case "png":
			err = png.Encode(tmpFile, rotated)
		case "gif":
			err = gif.Encode(tmpFile, rotated, nil)
		}
		if err != nil {
			cleanup()
			return err
		}
		if err := tmpFile.Close(); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
		_ = os.Chmod(tmpName, mode)
		if err := os.Rename(tmpName, absPath); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
		return nil

	case "webp":
		if !HasFfmpeg() {
			return ErrNoFfmpeg
		}
		transpose := "transpose=2"
		if cw {
			transpose = "transpose=1"
		}
		tmpFile, err := os.CreateTemp(filepath.Dir(absPath), ".rotate-*.webp")
		if err != nil {
			return err
		}
		tmpName := tmpFile.Name()
		_ = tmpFile.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, ffmpegPath,
			"-hide_banner", "-loglevel", "error", "-y",
			"-i", absPath,
			"-vf", transpose,
			tmpName,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			_ = os.Remove(tmpName)
			return fmt.Errorf("ffmpeg rotate: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		_ = os.Chmod(tmpName, mode)
		if err := os.Rename(tmpName, absPath); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
		return nil

	default:
		return ErrUnsupportedRotate
	}
}

func rotate90(src image.Image, cw bool) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			if cw {
				dst.Set(h-1-y, x, c)
			} else {
				dst.Set(y, w-1-x, c)
			}
		}
	}
	return dst
}

func flipHorizontal(src image.Image) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(w-1-x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func rotate180(src image.Image) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func applyOrientation(src image.Image, orient int) image.Image {
	switch orient {
	case 2:
		return flipHorizontal(src)
	case 3:
		return rotate180(src)
	case 4:
		return flipHorizontal(rotate180(src))
	case 5:
		return flipHorizontal(rotate90(src, true))
	case 6:
		return rotate90(src, true)
	case 7:
		return flipHorizontal(rotate90(src, false))
	case 8:
		return rotate90(src, false)
	default:
		return src
	}
}

// resizeFit scales src down to fit within maxDim x maxDim using bilinear sampling
// (composited over dark neutral background for transparent PNG/GIF thumbnails).
func resizeFit(src image.Image, maxDim int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}

	dw, dh := sw, sh
	if sw > maxDim || sh > maxDim {
		if sw >= sh {
			dw = maxDim
			dh = int(float64(sh)*float64(maxDim)/float64(sw) + 0.5)
		} else {
			dh = maxDim
			dw = int(float64(sw)*float64(maxDim)/float64(sh) + 0.5)
		}
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	scaleX := float64(sw) / float64(dw)
	scaleY := float64(sh) / float64(dh)

	for dy := 0; dy < dh; dy++ {
		sy := (float64(dy)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		fy := sy - float64(y0)

		for dx := 0; dx < dw; dx++ {
			sx := (float64(dx)+0.5)*scaleX - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			fx := sx - float64(x0)

			c00 := toRGBA8(src.At(b.Min.X+x0, b.Min.Y+y0))
			c10 := toRGBA8(src.At(b.Min.X+x1, b.Min.Y+y0))
			c01 := toRGBA8(src.At(b.Min.X+x0, b.Min.Y+y1))
			c11 := toRGBA8(src.At(b.Min.X+x1, b.Min.Y+y1))

			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy

			r := uint8(float64(c00.R)*w00 + float64(c10.R)*w10 + float64(c01.R)*w01 + float64(c11.R)*w11 + 0.5)
			g := uint8(float64(c00.G)*w00 + float64(c10.G)*w10 + float64(c01.G)*w01 + float64(c11.G)*w11 + 0.5)
			bl := uint8(float64(c00.B)*w00 + float64(c10.B)*w10 + float64(c01.B)*w01 + float64(c11.B)*w11 + 0.5)
			a := uint8(float64(c00.A)*w00 + float64(c10.A)*w10 + float64(c01.A)*w01 + float64(c11.A)*w11 + 0.5)

			// Flatten alpha onto a dark neutral slate (#18181b) for clean JPEG thumbs.
			if a < 255 {
				alpha := float64(a) / 255.0
				inv := 1.0 - alpha
				r = uint8(float64(r)*alpha + 24.0*inv + 0.5)
				g = uint8(float64(g)*alpha + 24.0*inv + 0.5)
				bl = uint8(float64(bl)*alpha + 27.0*inv + 0.5)
			}

			dst.SetRGBA(dx, dy, color.RGBA{R: r, G: g, B: bl, A: 255})
		}
	}
	return dst
}

func toRGBA8(c color.Color) color.NRGBA {
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}

// readExifOrientation inspects JPEG APP1 EXIF headers to return orientation (1..8).
func readExifOrientation(data []byte) int {
	if len(data) < 12 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	pos := 2
	for pos+4 < len(data) {
		if data[pos] != 0xFF {
			return 1
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			return 1
		}
		marker := data[pos]
		pos++
		// SOS or EOI: stop scanning headers
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		if pos+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			return 1
		}
		seg := data[pos+2 : pos+segLen]
		pos += segLen

		if marker == 0xE1 && len(seg) >= 14 && string(seg[:6]) == "Exif\x00\x00" {
			tiff := seg[6:]
			var bo binary.ByteOrder
			switch string(tiff[:2]) {
			case "II":
				bo = binary.LittleEndian
			case "MM":
				bo = binary.BigEndian
			default:
				return 1
			}
			if bo.Uint16(tiff[2:4]) != 42 {
				return 1
			}
			ifdOffset := int(bo.Uint32(tiff[4:8]))
			if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
				return 1
			}
			numEntries := int(bo.Uint16(tiff[ifdOffset : ifdOffset+2]))
			entryPos := ifdOffset + 2
			for i := 0; i < numEntries; i++ {
				if entryPos+12 > len(tiff) {
					break
				}
				tag := bo.Uint16(tiff[entryPos : entryPos+2])
				if tag == 0x0112 {
					val := int(bo.Uint16(tiff[entryPos+8 : entryPos+10]))
					if val >= 1 && val <= 8 {
						return val
					}
					return 1
				}
				entryPos += 12
			}
		}
	}
	return 1
}

// ReadTextPreview reads up to maxBytes from a file for safe inline text/markdown previewing.
func ReadTextPreview(absPath string, maxBytes int64) (string, bool, int64, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return "", false, 0, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", false, 0, err
	}

	limit := maxBytes + 1
	buf, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return "", false, info.Size(), err
	}
	truncated := int64(len(buf)) > maxBytes
	if truncated {
		buf = buf[:maxBytes]
	}
	return string(buf), truncated, info.Size(), nil
}
