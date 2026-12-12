package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	"viewer/internal/media"
)

const MaxEntries = 5000

var (
	ErrUnsupportedArchive = errors.New("unsupported archive format")
	ErrEntryNotFound      = errors.New("archive entry not found")
)

type Entry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	IsDir    bool   `json:"isDir"`
	ModTime  int64  `json:"modTime"`
	Category string `json:"category"`
	Ext      string `json:"ext"`
	Mime     string `json:"mime"`
}

func List(absPath, ext string) ([]Entry, bool, error) {
	switch ext {
	case "zip", "cbz", "jar", "epub", "apk", "whl":
		return listZip(absPath)
	case "tar":
		return listTar(absPath, false)
	case "tar.gz", "tgz":
		return listTar(absPath, true)
	default:
		return nil, false, ErrUnsupportedArchive
	}
}

func OpenEntry(absPath, ext, entryName string) (io.ReadCloser, Entry, error) {
	cleanTarget := cleanEntryName(entryName)
	if cleanTarget == "" {
		return nil, Entry{}, ErrEntryNotFound
	}
	switch ext {
	case "zip", "cbz", "jar", "epub", "apk", "whl":
		return openZipEntry(absPath, cleanTarget)
	case "tar":
		return openTarEntry(absPath, false, cleanTarget)
	case "tar.gz", "tgz":
		return openTarEntry(absPath, true, cleanTarget)
	default:
		return nil, Entry{}, ErrUnsupportedArchive
	}
}

func listZip(absPath string) ([]Entry, bool, error) {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return nil, false, err
	}
	defer zr.Close()

	entries := make([]Entry, 0, min(len(zr.File), MaxEntries))
	truncated := false
	for _, f := range zr.File {
		if len(entries) >= MaxEntries {
			truncated = true
			break
		}
		clean := cleanEntryName(f.Name)
		if clean == "" {
			continue
		}
		isDir := f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/")
		cat, ext, mimeType := "", "", ""
		if !isDir {
			cat, ext, mimeType = media.Classify(path.Base(clean))
		}
		entries = append(entries, Entry{
			Name:     clean,
			Size:     int64(f.UncompressedSize64),
			IsDir:    isDir,
			ModTime:  f.Modified.UnixMilli(),
			Category: cat,
			Ext:      ext,
			Mime:     mimeType,
		})
	}
	sortEntries(entries)
	return entries, truncated, nil
}

func listTar(absPath string, gzipped bool) ([]Entry, bool, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	var r io.Reader = f
	if gzipped {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, false, err
		}
		defer gz.Close()
		r = gz
	}

	tr := tar.NewReader(r)
	entries := make([]Entry, 0)
	truncated := false
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, err
		}
		if len(entries) >= MaxEntries {
			truncated = true
			break
		}
		clean := cleanEntryName(hdr.Name)
		if clean == "" {
			continue
		}
		isDir := hdr.Typeflag == tar.TypeDir
		cat, ext, mimeType := "", "", ""
		if !isDir {
			cat, ext, mimeType = media.Classify(path.Base(clean))
		}
		entries = append(entries, Entry{
			Name:     clean,
			Size:     hdr.Size,
			IsDir:    isDir,
			ModTime:  hdr.ModTime.UnixMilli(),
			Category: cat,
			Ext:      ext,
			Mime:     mimeType,
		})
	}
	sortEntries(entries)
	return entries, truncated, nil
}

type multiCloser struct {
	io.Reader
	closers []io.Closer
}

func (m *multiCloser) Close() error {
	var firstErr error
	for _, c := range m.closers {
		if err := c.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func openZipEntry(absPath, target string) (io.ReadCloser, Entry, error) {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return nil, Entry{}, err
	}
	for _, f := range zr.File {
		clean := cleanEntryName(f.Name)
		if clean != target || f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			_ = zr.Close()
			return nil, Entry{}, err
		}
		cat, ext, mimeType := media.Classify(path.Base(clean))
		entry := Entry{
			Name:     clean,
			Size:     int64(f.UncompressedSize64),
			IsDir:    false,
			ModTime:  f.Modified.UnixMilli(),
			Category: cat,
			Ext:      ext,
			Mime:     mimeType,
		}
		return &multiCloser{Reader: rc, closers: []io.Closer{rc, zr}}, entry, nil
	}
	_ = zr.Close()
	return nil, Entry{}, ErrEntryNotFound
}

func openTarEntry(absPath string, gzipped bool, target string) (io.ReadCloser, Entry, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return nil, Entry{}, err
	}
	closers := []io.Closer{f}
	var r io.Reader = f
	if gzipped {
		gz, err := gzip.NewReader(f)
		if err != nil {
			_ = f.Close()
			return nil, Entry{}, err
		}
		closers = append([]io.Closer{gz}, closers...)
		r = gz
	}

	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			for _, c := range closers {
				_ = c.Close()
			}
			return nil, Entry{}, err
		}
		clean := cleanEntryName(hdr.Name)
		if clean != target || hdr.Typeflag == tar.TypeDir {
			continue
		}
		cat, ext, mimeType := media.Classify(path.Base(clean))
		entry := Entry{
			Name:     clean,
			Size:     hdr.Size,
			IsDir:    false,
			ModTime:  hdr.ModTime.UnixMilli(),
			Category: cat,
			Ext:      ext,
			Mime:     mimeType,
		}
		return &multiCloser{Reader: tr, closers: closers}, entry, nil
	}
	for _, c := range closers {
		_ = c.Close()
	}
	return nil, Entry{}, ErrEntryNotFound
}

func cleanEntryName(name string) string {
	norm := strings.ReplaceAll(name, "\\", "/")
	clean := path.Clean("/" + norm)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "." || clean == "" {
		return ""
	}
	return clean
}

func sortEntries(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}
