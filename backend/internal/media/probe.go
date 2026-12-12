package media

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type FileMetadata struct {
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	VideoCodec  string  `json:"videoCodec,omitempty"`
	AudioCodec  string  `json:"audioCodec,omitempty"`
	Bitrate     int64   `json:"bitrate,omitempty"`
	FPS         string  `json:"fps,omitempty"`
	CameraMake  string  `json:"cameraMake,omitempty"`
	CameraModel string  `json:"cameraModel,omitempty"`
	DateTaken   string  `json:"dateTaken,omitempty"`
	Orientation int     `json:"orientation,omitempty"`
	SHA256      string  `json:"sha256,omitempty"`
}

var (
	ffprobeOnce sync.Once
	ffprobePath string
)

func HasFfprobe() bool {
	ffprobeOnce.Do(func() {
		if p, err := exec.LookPath("ffprobe"); err == nil {
			ffprobePath = p
		}
	})
	return ffprobePath != ""
}

func ExtractMetadata(ctx context.Context, absPath, category, ext string, includeHash bool) FileMetadata {
	var meta FileMetadata

	switch category {
	case "image":
		if ext == "jpg" || ext == "jpeg" || ext == "png" || ext == "gif" {
			if f, err := os.Open(absPath); err == nil {
				if cfg, _, err := image.DecodeConfig(f); err == nil {
					meta.Width = cfg.Width
					meta.Height = cfg.Height
				}
				_ = f.Close()
			}
			if ext == "jpg" || ext == "jpeg" {
				// Read first 128 KB for EXIF headers
				if f, err := os.Open(absPath); err == nil {
					hdr := make([]byte, 128*1024)
					n, _ := io.ReadFull(f, hdr)
					_ = f.Close()
					if n > 0 {
						orient, makeStr, modelStr, dtStr := readExifDetails(hdr[:n])
						meta.Orientation = orient
						meta.CameraMake = makeStr
						meta.CameraModel = modelStr
						meta.DateTaken = dtStr
						if orient >= 5 && orient <= 8 {
							meta.Width, meta.Height = meta.Height, meta.Width
						}
					}
				}
			}
		}
		if (meta.Width == 0 || meta.Height == 0) && HasFfprobe() {
			probeMediaStreams(ctx, absPath, &meta)
		}

	case "video", "audio":
		if HasFfprobe() {
			probeMediaStreams(ctx, absPath, &meta)
		}
	}

	if includeHash {
		if h, err := ComputeSHA256(absPath); err == nil {
			meta.SHA256 = h
		}
	}
	return meta
}

func ComputeSHA256(absPath string) (string, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func probeMediaStreams(ctx context.Context, absPath string, meta *FileMetadata) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cctx, ffprobePath,
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		absPath,
	)
	out, err := cmd.Output()
	if err != nil {
		return
	}

	var parsed struct {
		Streams []struct {
			CodecType    string `json:"codec_type"`
			CodecName    string `json:"codec_name"`
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			AvgFrameRate string `json:"avg_frame_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
			BitRate  string `json:"bit_rate"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return
	}

	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && d > 0 {
		meta.DurationSec = d
	}
	if br, err := strconv.ParseInt(parsed.Format.BitRate, 10, 64); err == nil && br > 0 {
		meta.Bitrate = br
	}

	for _, st := range parsed.Streams {
		if st.CodecType == "video" && meta.VideoCodec == "" {
			meta.VideoCodec = st.CodecName
			if st.Width > 0 && st.Height > 0 {
				meta.Width = st.Width
				meta.Height = st.Height
			}
			if st.AvgFrameRate != "" && st.AvgFrameRate != "0/0" {
				meta.FPS = formatFPS(st.AvgFrameRate)
			}
		} else if st.CodecType == "audio" && meta.AudioCodec == "" {
			meta.AudioCodec = st.CodecName
		}
	}
}

func formatFPS(rate string) string {
	numStr, denStr, ok := strings.Cut(rate, "/")
	if !ok {
		return rate
	}
	num, err1 := strconv.ParseFloat(numStr, 64)
	den, err2 := strconv.ParseFloat(denStr, 64)
	if err1 != nil || err2 != nil || den <= 0 {
		return ""
	}
	fps := num / den
	if fps <= 0 || fps > 1000 {
		return ""
	}
	if fps == float64(int(fps)) {
		return strconv.Itoa(int(fps)) + " fps"
	}
	return strconv.FormatFloat(fps, 'f', 2, 64) + " fps"
}

func readExifDetails(data []byte) (orient int, makeStr, modelStr, dateTaken string) {
	orient = 1
	if len(data) < 12 || data[0] != 0xFF || data[1] != 0xD8 {
		return
	}
	pos := 2
	for pos+4 < len(data) {
		if data[pos] != 0xFF {
			return
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			return
		}
		marker := data[pos]
		pos++
		if marker == 0xDA || marker == 0xD9 {
			return
		}
		if pos+2 > len(data) {
			return
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			return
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
				return
			}
			if bo.Uint16(tiff[2:4]) != 42 {
				return
			}
			ifdOffset := int(bo.Uint32(tiff[4:8]))
			if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
				return
			}
			numEntries := int(bo.Uint16(tiff[ifdOffset : ifdOffset+2]))
			entryPos := ifdOffset + 2
			for i := 0; i < numEntries; i++ {
				if entryPos+12 > len(tiff) {
					break
				}
				tag := bo.Uint16(tiff[entryPos : entryPos+2])
				typ := bo.Uint16(tiff[entryPos+2 : entryPos+4])
				cnt := int(bo.Uint32(tiff[entryPos+4 : entryPos+8]))
				switch tag {
				case 0x0112: // Orientation
					val := int(bo.Uint16(tiff[entryPos+8 : entryPos+10]))
					if val >= 1 && val <= 8 {
						orient = val
					}
				case 0x010F: // Make
					if typ == 2 {
						makeStr = readExifASCII(tiff, bo, entryPos+8, cnt)
					}
				case 0x0110: // Model
					if typ == 2 {
						modelStr = readExifASCII(tiff, bo, entryPos+8, cnt)
					}
				case 0x0132: // DateTime
					if typ == 2 {
						dateTaken = readExifASCII(tiff, bo, entryPos+8, cnt)
					}
				}
				entryPos += 12
			}
			return
		}
	}
	return
}

func readExifASCII(tiff []byte, bo binary.ByteOrder, valOffset, count int) string {
	if count <= 0 || count > 256 {
		return ""
	}
	var raw []byte
	if count <= 4 {
		if valOffset+count > len(tiff) {
			return ""
		}
		raw = tiff[valOffset : valOffset+count]
	} else {
		if valOffset+4 > len(tiff) {
			return ""
		}
		off := int(bo.Uint32(tiff[valOffset : valOffset+4]))
		if off < 0 || off+count > len(tiff) {
			return ""
		}
		raw = tiff[off : off+count]
	}
	return strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
}
