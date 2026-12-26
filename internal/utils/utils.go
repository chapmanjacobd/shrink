package utils

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// FileExists checks if a file exists
func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// GetMountPoint returns the mount point for a given path.
// It works even if the file doesn't exist by walking up the directory tree
// to find an existing parent directory.
func GetMountPoint(path string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}

	// Protect system directories - return home directory instead
	if absPath == "/" || strings.HasPrefix(absPath, "/home/") || absPath == "/home" ||
		strings.HasPrefix(absPath, "/var/home/") || absPath == "/var/home" {
		return os.ExpandEnv("$HOME"), nil
	}

	// For Windows, use VolumeName
	if vol := filepath.VolumeName(absPath); vol != "" {
		// On Windows, VolumeName returns "C:" or "\\server\share"
		// Ensure it has a trailing separator for consistency
		if !strings.HasSuffix(vol, string(filepath.Separator)) {
			vol += string(filepath.Separator)
		}
		return vol, nil
	}

	// Try to stat the path directly first
	info, err := os.Stat(absPath)
	if err != nil {
		// File doesn't exist - walk up the directory tree to find an existing parent
		dir := absPath
		for {
			dir = filepath.Dir(dir)
			if dir == "/" || dir == "." {
				// Reached root, just return "/"
				return "/", nil
			}
			info, err = os.Stat(dir)
			if err == nil {
				// Found an existing directory, start from here
				break
			}
		}
		// Use the existing directory we found, not the original non-existent path
		absPath = dir
	}

	// If path was a file, get the directory
	if info != nil && !info.IsDir() {
		dir := filepath.Dir(absPath)
		info, err = os.Stat(dir)
		if err != nil {
			// Directory doesn't exist either, walk up
			for {
				dir = filepath.Dir(dir)
				if dir == "/" || dir == "." {
					return "/", nil
				}
				info, err = os.Stat(dir)
				if err == nil {
					break
				}
			}
		}
		absPath = dir
	}

	dev, ok := GetDeviceID(info)
	if !ok {
		// If we can't get device ID, just return root for Unix-like
		return string(filepath.Separator), nil
	}

	dir := absPath
	if !info.IsDir() {
		dir = filepath.Dir(absPath)
	}

	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir, nil
		}

		parentInfo, err := os.Stat(parent)
		if err != nil {
			return "", err
		}

		if parentDev, ok := GetDeviceID(parentInfo); ok {
			if parentDev != dev {
				return dir, nil
			}
		} else {
			return dir, nil
		}

		dir = parent
	}
}

// FolderSize calculates the total size of a folder
func FolderSize(path string) int64 {
	var size int64
	_ = filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		size += info.Size()
		return nil
	})
	return size
}

// MoveFile moves a file from source to destination, handling cross-filesystem moves.
// It refuses to overwrite an existing destination.
func MoveFile(src, dst string) error {
	if src == dst {
		return nil
	}
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("destination already exists: %s", dst)
	}
	// Capture source timestamps before any operations
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	atime := GetAccessTime(info)
	mtime := info.ModTime()

	// Try Rename first (fast on same filesystem)
	err = os.Rename(src, dst)
	if err == nil {
		return nil
	}

	// Ensure destination directory exists and retry rename
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	err = os.Rename(src, dst)
	if err == nil {
		return nil
	}

	// If rename fails (e.g. cross-filesystem), try copying
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err = io.Copy(out, in); err != nil {
		return err
	}

	// Sync to ensure data is written before deleting source
	if err := out.Sync(); err != nil {
		return err
	}

	// Close files before deleting source
	_ = in.Close()
	_ = out.Close()

	// Restore timestamps on destination
	_ = os.Chtimes(dst, atime, mtime)

	return os.Remove(src)
}

// FormatDuration formats seconds into human readable duration
// Prints max two units, skipping zero values (except 0 → "0s")
func FormatDuration(seconds float64) string {
	sInt := int(seconds)
	if sInt == 0 {
		return "0s"
	}
	y := sInt / 31536000
	d := (sInt % 31536000) / 86400
	h := (sInt % 86400) / 3600
	m := (sInt % 3600) / 60
	s := sInt % 60

	var parts []string
	if y > 0 {
		parts = append(parts, fmt.Sprintf("%dy", y))
	}
	if d > 0 {
		parts = append(parts, fmt.Sprintf("%dd", d))
	}
	if h > 0 {
		parts = append(parts, fmt.Sprintf("%dh", h))
	}
	if m > 0 {
		parts = append(parts, fmt.Sprintf("%dm", m))
	}
	if s > 0 {
		parts = append(parts, fmt.Sprintf("%ds", s))
	}

	// Return max two units
	if len(parts) > 2 {
		return parts[0] + " " + parts[1]
	}
	return strings.Join(parts, " ")
}

// FormatSize formats bytes into human readable size using base 1024
func FormatSize(bytes int64) string {
	if bytes == 0 {
		return "-"
	}
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	units := []byte("KMGTPE")
	for n := bytes / unit; n >= unit && exp < len(units); n /= unit {
		div *= unit
		exp++
	}
	// Safety: if we exceeded known units, use the largest unit
	if exp >= len(units) {
		exp = len(units) - 1
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), units[exp])
}

// ParseDurationString parses duration strings like "10s", "20m", "1h"
func ParseDurationString(s string) time.Duration {
	d, _ := ParseDurationStringStrict(s)
	return d
}

// ParseDurationStringStrict parses a duration and reports invalid input.
// Plain numbers are interpreted as minutes, and "min"/"mins" suffixes are
// accepted for compatibility with the CLI defaults.
func ParseDurationStringStrict(s string) (time.Duration, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, fmt.Errorf("duration is empty")
	}
	if d, err := time.ParseDuration(raw); err == nil {
		if d < 0 {
			return 0, fmt.Errorf("duration cannot be negative: %q", raw)
		}
		return d, nil
	}
	lower := strings.ToLower(raw)
	for _, suffix := range []string{"mins", "min"} {
		if before, ok := strings.CutSuffix(lower, suffix); ok {
			minutes, err := strconv.ParseFloat(strings.TrimSpace(before), 64)
			if err != nil || minutes < 0 {
				return 0, fmt.Errorf("invalid duration %q", raw)
			}
			return time.Duration(minutes * float64(time.Minute)), nil
		}
	}
	minutes, err := strconv.ParseFloat(raw, 64)
	if err != nil || minutes < 0 {
		return 0, fmt.Errorf("invalid duration %q", raw)
	}
	return time.Duration(minutes * float64(time.Minute)), nil
}

// ParseBitrate parses bitrate strings like "128kbps", "1Mbps", "1k", "1M"
func ParseBitrate(s string) int64 {
	value, _ := ParseBitrateStrict(s)
	return value
}

// ParseBitrateStrict parses a bitrate and reports invalid input.
func ParseBitrateStrict(s string) (int64, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, fmt.Errorf("bitrate is empty")
	}
	s = strings.ToLower(raw)
	multiplier := int64(1)
	if before, ok := strings.CutSuffix(s, "kbps"); ok {
		s = before
		multiplier = 1000
	} else if before, ok := strings.CutSuffix(s, "mbps"); ok {
		s = before
		multiplier = 1000000
	} else if before, ok := strings.CutSuffix(s, "bps"); ok {
		s = before
	} else if before, ok := strings.CutSuffix(s, "k"); ok {
		s = before
		multiplier = 1000
	} else if before, ok := strings.CutSuffix(s, "m"); ok {
		s = before
		multiplier = 1000000
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid bitrate %q", raw)
	}
	if n < 0 {
		return 0, fmt.Errorf("bitrate cannot be negative: %q", raw)
	}
	return n * multiplier, nil
}

// ParseSize parses size strings like "30KiB", "1MB", "1G"
func ParseSize(s string) int64 {
	value, _ := ParseSizeStrict(s)
	return value
}

// ParseSizeStrict parses a size and reports invalid input.
func ParseSizeStrict(s string) (int64, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, fmt.Errorf("size is empty")
	}
	s = raw
	multiplier := int64(1)
	// Check longer suffixes first to avoid partial matches
	if before, ok := strings.CutSuffix(s, "KiB"); ok {
		s = before
		multiplier = 1024
	} else if before, ok := strings.CutSuffix(s, "KB"); ok {
		s = before
		multiplier = 1024
	} else if before, ok := strings.CutSuffix(s, "MiB"); ok {
		s = before
		multiplier = 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "MB"); ok {
		s = before
		multiplier = 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "GiB"); ok {
		s = before
		multiplier = 1024 * 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "GB"); ok {
		s = before
		multiplier = 1024 * 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "k"); ok {
		s = before
		multiplier = 1024
	} else if before, ok := strings.CutSuffix(s, "K"); ok {
		s = before
		multiplier = 1024
	} else if before, ok := strings.CutSuffix(s, "m"); ok {
		s = before
		multiplier = 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "M"); ok {
		s = before
		multiplier = 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "g"); ok {
		s = before
		multiplier = 1024 * 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "G"); ok {
		s = before
		multiplier = 1024 * 1024 * 1024
	} else if before, ok := strings.CutSuffix(s, "B"); ok {
		s = before
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid size %q", raw)
	}
	if n < 0 {
		return 0, fmt.Errorf("size cannot be negative: %q", raw)
	}
	return n * multiplier, nil
}

// ParsePercentOrBytes parses percentage or byte values.
// Returns:
//   - For percentages (e.g., "5%"): returns decimal fraction (0.05)
//   - For size strings (e.g., "1MB", "100KB"): returns bytes as float64
//   - For plain numbers: returns the number as float64
//
// Note: The caller must know the expected type based on context.
// Values < 1.0 are typically percentages, values >= 1.0 are typically bytes.
func ParsePercentOrBytes(s string) float64 {
	value, _ := ParsePercentOrBytesStrict(s)
	return value
}

// ParsePercentOrBytesStrict parses a percentage or byte value and reports
// invalid input.
func ParsePercentOrBytesStrict(s string) (float64, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, fmt.Errorf("savings threshold is empty")
	}
	if before, ok := strings.CutSuffix(raw, "%"); ok {
		pct, err := strconv.ParseFloat(before, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid percentage %q", raw)
		}
		if pct < 0 {
			return 0, fmt.Errorf("percentage cannot be negative: %q", raw)
		}
		return pct / 100.0, nil
	}
	// Check if it's a size string (has non-digit suffix)
	if len(raw) > 0 && (raw[len(raw)-1] < '0' || raw[len(raw)-1] > '9') {
		value, err := ParseSizeStrict(raw)
		if err != nil {
			return 0, err
		}
		return float64(value), nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid savings threshold %q", raw)
	}
	if n < 0 {
		return 0, fmt.Errorf("savings threshold cannot be negative: %q", raw)
	}
	return n, nil
}

var OptimizedExtensions = []string{".av1.mkv", ".opus", ".mka", ".avif", ".oga", ".ogg", ".svg", ".svgz"}

// IsOptimized checks if a file extension is already optimized.
func IsOptimized(ext string) bool {
	return IsOptimizedPath(strings.ToLower(ext))
}

// IsOptimizedPath checks a full path so composite extensions such as
// "video.av1.mkv" are detected. filepath.Ext would only return ".mkv".
func IsOptimizedPath(path string) bool {
	path = strings.ToLower(path)
	for _, opt := range OptimizedExtensions {
		if strings.HasSuffix(path, opt) {
			return true
		}
	}
	return false
}

// BrokenPath inserts ".broken" before the original extension:
// "video.mp4" -> "video.broken.mp4". Paths already marked broken are returned
// unchanged.
func BrokenPath(path string) string {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	if IsBrokenPath(path) {
		return path
	}
	return stem + ".broken" + ext
}

// IsBrokenPath reports whether a filename already has the ".broken" marker.
func IsBrokenPath(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if strings.HasSuffix(base, ".broken") {
		return true
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	return strings.HasSuffix(stem, ".broken")
}

var SQLiteExtensions = []string{".sqlite", ".sqlite3", ".db", ".db3", ".s3db", ".sl3"}

var AudioExtensions = []string{
	"aa3", "aac", "ac3", "aif", "aiff", "ape", "caf", "dff", "dsf", "flac",
	"m2a", "m4a", "m4b", "m4r", "mka", "mp3", "mpga", "oga", "ogg", "opus",
	"pcm", "wav", "wma",
}

var VideoExtensions = []string{
	"264", "265", "302", "3g2", "3gp", "3gp2", "3gpp", "669", "722", "aa",
	"aax", "abc", "acm", "adf", "adp", "ads", "adx", "aea", "afc", "aix",
	"al", "amf", "ams", "ans", "apl", "aptx", "aptxhd", "aqt", "art", "asc",
	"asf", "ast", "avc", "avi", "avifs", "avr", "avs", "avs2", "avs3", "bcstm",
	"bfstm", "binka", "bit", "bmv", "brstm", "c2", "cdata", "cdg", "cdxl", "cgi",
	"cif", "dat", "daud", "dav", "dbm", "dif", "digi", "divx", "diz", "dmf",
	"dsm", "dss", "dtk", "dtm", "dts", "dtshd", "dv", "eac3", "f4v", "fap",
	"far", "flm", "flv", "fsb", "fwse", "g722", "g723_1", "g729", "gdm", "genh",
	"gif", "gifv", "gsm", "h261", "h264", "h265", "h26l", "hca", "heics", "hevc",
	"ice", "idf", "ifv", "imf", "imx", "ipu", "ircam", "ism", "isma", "ismv",
	"it", "itgz", "itr", "itz", "ivr", "j2b", "j2k", "kux", "lvf", "m15",
	"m2ts", "m4v", "mac", "mca", "mcc", "mdgz", "mdl", "mdr", "mdz", "med",
	"mj2", "mjpeg", "mjpg", "mk3d", "mkv", "mlp", "mmcmp", "mms", "mo3", "mod",
	"mods", "moflex", "mov", "mp2", "mp4", "mpa", "mpc", "mpeg", "mpg", "mpl2",
	"mpo", "mptm", "msbc", "msf", "mt2", "mtaf", "mtm", "mts", "musx", "mvi",
	"mxg", "nist", "nst", "nut", "obu", "ogm", "ogv", "okt", "oma", "omg",
	"paf", "pjs", "plm", "ppm", "psm", "psp", "pt36", "ptm", "pvf", "qcif",
	"rco", "rcv", "rgb", "rt", "rsd", "rmvb", "rm", "rsd", "rso", "rt", "s3gz", "s3m",
	"s3r", "s3z", "sami", "sb", "sbc", "sbg", "scc", "sdr2", "sds", "sdx",
	"ser", "sf", "sfx", "sfx2", "sga", "shn", "sln", "son", "sph", "ss2",
	"st26", "stk", "stl", "stm", "stp", "str", "sup", "svag", "svs", "sw",
	"tak", "tco", "thd", "tp", "ts", "tta", "ty", "ty+", "ub", "ul",
	"ult", "umx", "uw", "v", "v210", "vag", "vc1", "rcv", "vob", "viv",
	"vpk", "vqe", "vqf", "vql", "vt", "webm", "webp", "wmv", "wow", "wsd", "xl",
	"xm", "xmgz", "xmr", "xmv", "xmz", "xpk", "xvag", "y4m", "yop", "yuv",
	"yuv10",
}

var ImageExtensions = []string{
	"360", "3fr", "aai", "ai", "ait", "arq", "arw", "avif", "avs", "bmp",
	"bmp2", "bmp3", "bpg", "btf", "ciff", "cr2", "cr3", "crm", "crw", "cs1",
	"dcp", "dcr", "dng", "dvb", "dvr-ms", "eip", "emf", "eps", "epsf", "erf",
	"exif", "exv", "f4a", "f4b", "f4p", "farbfeld", "fax", "fff", "fits", "fl32",
	"fla", "flif", "fpx", "gpr", "hdp", "heic", "heif", "hif", "icc", "icm",
	"iiq", "insp", "insv", "inx", "j2c", "jbig", "jng", "jp2", "jpc", "jpe",
	"jpeg", "jpf", "jpg", "jpm", "jpx", "jxl", "jxr", "k25", "kdc", "la",
	"lrv", "m4p", "max", "mef", "mie", "mif", "miff", "mng", "mos", "mqv",
	"mrw", "nef", "nksc", "nrw", "ofr", "orf", "ori", "pac", "pbm", "pct",
	"pef", "pfm", "pgm", "phm", "pict", "png", "pnm", "ppm", "ps", "psb",
	"psd", "psdt", "pspimage", "ptif", "qif", "qoi", "qt", "qti", "qtif", "raf",
	"raw", "rif", "riff", "rw2", "rwl", "rwz", "sr2", "srf", "srw", "swf",
	"tga", "thm", "tif", "tiff", "vrd", "wdp", "webp", "wmf", "x3f", "xcf",
	"xmp",
}

var TextExtensions = []string{
	"azw", "azw3", "azw4", "cbc", "chm", "djv", "djvu", "doc", "docx", "dot",
	"epub", "fb2", "fbz", "htmlz", "lit", "lrf", "md",
	"mobi", "odt", "pdb", "pdf", "pml", "pot", "pps", "prc", "rb",
	"rtf", "snb", "tcr", "txtz", "vsd",
}

var ArchiveExtensions = []string{
	"7z", "Z", "ace", "alz", "alzip", "arc", "arj", "b5i", "b6i", "bin",
	"br", "bz2", "cab", "cb7", "cba", "cbr", "cbt", "cbz", "ccd", "cdr",
	"cif", "cpio", "daa", "deb", "dmg", "exe", "gi", "gz", "img", "iso",
	"lha", "lzh", "lzma", "lzo", "lzx", "mdf", "msi", "nrg", "nsi", "nsis",
	"p01", "pak", "pdi", "rar", "rpm", "sit", "sitx", "tar", "tar.bz2",
	"tar.gz", "tar.xz", "tar.zst", "taz", "tbz2", "tgz", "toast", "txz",
	"tz", "tzst", "udf", "uif", "vcd", "wim", "xar", "xz", "z", "zip",
	"zipx", "zoo", "zst", "zstd",
}

var (
	VideoExtensionMap   = make(map[string]bool)
	AudioExtensionMap   = make(map[string]bool)
	ImageExtensionMap   = make(map[string]bool)
	TextExtensionMap    = make(map[string]bool)
	ArchiveExtensionMap = make(map[string]bool)
	MediaExtensionMap   = make(map[string]bool)
)

func init() {
	for _, ext := range VideoExtensions {
		VideoExtensionMap["."+ext] = true
		MediaExtensionMap["."+ext] = true
	}
	for _, ext := range AudioExtensions {
		AudioExtensionMap["."+ext] = true
		MediaExtensionMap["."+ext] = true
	}
	for _, ext := range ImageExtensions {
		ImageExtensionMap["."+ext] = true
		MediaExtensionMap["."+ext] = true
	}
	for _, ext := range TextExtensions {
		TextExtensionMap["."+ext] = true
		MediaExtensionMap["."+ext] = true
	}
	for _, ext := range ArchiveExtensions {
		ArchiveExtensionMap["."+ext] = true
		MediaExtensionMap["."+ext] = true
	}
}

// UnreliableDurationFormats are formats known to have unreliable duration metadata
// (DVD, Blu-ray, camcorder formats, and older codecs)
// The int value is the estimated bitrate in bits per second for each format
var UnreliableDurationFormats = map[string]int{
	// DVD formats (lower bitrate, ~5-10 Mbps typical)
	".vob": 5000000, // DVD Video Object
	".ifo": 5000000, // DVD Information
	".vro": 5000000, // DVD Recording format

	// AVCHD / Camcorder formats (medium bitrate, ~10-20 Mbps typical)
	".m2t":  15000000, // MPEG-2 Transport Stream
	".m2ts": 15000000, // Blu-ray MPEG-2 Transport Stream
	".mts":  15000000, // AVCHD Video
	".mod":  10000000, // Canon/ JVC camcorder format
	".tod":  12000000, // JVC camcorder format

	// Older/lossy codecs (variable bitrate, ~2-8 Mbps typical)
	".divx": 4000000, // DivX codec
	".xvid": 4000000, // Xvid codec
	".rm":   2000000, // RealMedia
	".rmvb": 3000000, // RealMedia Variable Bitrate
	".wmv":  3000000, // Windows Media Video
	".asf":  3000000, // Advanced Systems Format

	// Blu-ray formats (high bitrate, ~20-40 Mbps typical)
	".avchd": 20000000, // AVCHD container
	".bdmv":  30000000, // Blu-ray Disc Movie
	".mpls":  30000000, // Blu-ray Playlist

	// Disc images (use average of contained formats)
	".iso": 8000000, // Disc image (average estimate)
}

// HasUnreliableDuration checks if a file extension is known to have unreliable duration metadata
func HasUnreliableDuration(ext string) bool {
	_, ok := UnreliableDurationFormats[strings.ToLower(ext)]
	return ok
}

// GetEstimatedBitrate returns the estimated bitrate for a format
// Returns 0 if the format is not in the unreliable formats map
func GetEstimatedBitrate(ext string) int {
	return UnreliableDurationFormats[strings.ToLower(ext)]
}

// Default bitrates for duration estimation (bits per second)
const (
	DefaultAudioBitrate = 256000  // 256 kbps
	DefaultVideoBitrate = 1500000 // 1500 kbps
)

// EstimateDurationFromSize estimates duration from file size and bitrate
// Returns duration in seconds
func EstimateDurationFromSize(size int64, isVideo bool) float64 {
	bitrate := DefaultAudioBitrate
	if isVideo {
		bitrate = DefaultVideoBitrate
	}
	return float64(size) / float64(bitrate) * 8
}

// EstimateDurationFromSizeWithFormat estimates duration from file size using format-specific bitrate
// Returns duration in seconds
func EstimateDurationFromSizeWithFormat(size int64, ext string) float64 {
	bitrate := GetEstimatedBitrate(ext)
	if bitrate <= 0 {
		// Fallback to default estimation
		return EstimateDurationFromSize(size, true)
	}
	return float64(size) / float64(bitrate) * 8
}

// GetDurationForTimeout returns a duration value suitable for timeout calculations.
// If the provided duration is valid (> 0), it returns it as-is.
// If duration is <= 0, it estimates from file size:
//   - For unreliable formats (DVD, Blu-ray, etc.), uses format-specific bitrate
//   - For other formats, uses default video bitrate
//
// Returns 0 if size is invalid (<= 0)
func GetDurationForTimeout(duration float64, size int64, ext string) float64 {
	if est, ok := ShouldOverrideDuration(duration, size, ext); ok {
		return est
	}
	if duration > 0 {
		return duration
	}
	if size <= 0 {
		return 0
	}
	return EstimateDurationFromSizeWithFormat(size, ext)
}

// ShouldOverrideDuration determines if reported duration should be overridden
// with an estimate based on file size. Returns true only when:
//   - File extension matches an unreliable format
//   - Reported duration is suspiciously low (< 2 minutes)
//   - Estimated duration is much higher (> 2 minutes)
func ShouldOverrideDuration(reportedDuration float64, size int64, ext string) (float64, bool) {
	if reportedDuration >= 120 {
		// Duration is >= 2 minutes, trust it
		return 0, false
	}
	if !HasUnreliableDuration(ext) {
		// Not an unreliable format, trust reported duration
		return 0, false
	}

	estimatedDuration := EstimateDurationFromSizeWithFormat(size, ext)
	if estimatedDuration <= 120 {
		// Estimated duration is also low, trust reported duration
		return 0, false
	}

	// Override with estimated duration
	return estimatedDuration, true
}

// PrintTable prints a formatted table with dynamic column widths
func PrintTable(headers []string, rows [][]string) {
	fmt.Print(PrintTableToString(headers, rows))
}

// PrintTableToString returns a formatted table string with dynamic column widths
func PrintTableToString(headers []string, rows [][]string) string {
	if len(headers) == 0 {
		return ""
	}

	numCols := len(headers)
	colWidths := make([]int, numCols)

	// Calculate max width for each column (headers)
	for i, h := range headers {
		if len(h) > colWidths[i] {
			colWidths[i] = len(h)
		}
	}

	// Calculate max width for each column (rows)
	for _, row := range rows {
		for i, cell := range row {
			if i < numCols && len(cell) > colWidths[i] {
				colWidths[i] = len(cell)
			}
		}
	}

	// Determine column alignment based on header names
	// Default is right-align for numbers; special-case text columns for left-align
	leftAlignHeaders := map[string]bool{
		"Media Type": true, "Type": true, "Name": true, "File": true,
		"Path": true, "Status": true, "Format": true, "Codec": true,
	}
	isNumericCol := make([]bool, numCols)
	for i, h := range headers {
		if !leftAlignHeaders[h] {
			isNumericCol[i] = true
		}
	}

	// Build format strings (add 1 extra space padding per column)
	// Use right-align for numeric columns, left-align for text
	var headerFormatParts []string
	for i, w := range colWidths {
		if isNumericCol[i] {
			headerFormatParts = append(headerFormatParts, fmt.Sprintf("%%%ds", w+1))
		} else {
			headerFormatParts = append(headerFormatParts, fmt.Sprintf("%%-%ds", w+1))
		}
	}
	headerFormat := strings.Join(headerFormatParts, " ") + "\n"

	var rowFormatParts []string
	for i, w := range colWidths {
		if isNumericCol[i] {
			rowFormatParts = append(rowFormatParts, fmt.Sprintf("%%%ds", w+1))
		} else {
			rowFormatParts = append(rowFormatParts, fmt.Sprintf("%%-%ds", w+1))
		}
	}
	rowFormat := strings.Join(rowFormatParts, " ") + "\n"

	var sb strings.Builder

	// Print headers
	headerArgs := make([]any, len(headers))
	for i, h := range headers {
		headerArgs[i] = h
	}
	fmt.Fprintf(&sb, headerFormat, headerArgs...)

	// Print rows
	for _, row := range rows {
		rowArgs := make([]any, numCols)
		for i := range numCols {
			if i < len(row) {
				rowArgs[i] = row[i]
			} else {
				rowArgs[i] = ""
			}
		}
		fmt.Fprintf(&sb, rowFormat, rowArgs...)
	}

	return sb.String()
}

// ============================================================================
// Schedule/Active Time Utilities
// ============================================================================

// TimeRange represents a time range like "2pm-8am" or "10am-1pm"
type TimeRange struct {
	Start time.Time
	End   time.Time
}

// ParseTime parses time strings like "2pm", "8am", "10:30am", "14:00"
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	// Try 24-hour format first (HH:MM or HH)
	if regexp.MustCompile(`^\d{1,2}(:\d{2})?$`).MatchString(s) {
		if strings.Contains(s, ":") {
			return time.Parse("15:04", s)
		}
		return time.Parse("15", s)
	}

	// Try 12-hour format with am/pm (2pm, 8am, 2:30pm, 10:30am)
	if regexp.MustCompile(`^\d{1,2}(:\d{2})?\s*(am|pm)$`).MatchString(s) {
		if strings.Contains(s, ":") {
			return time.Parse("3:04pm", s)
		}
		return time.Parse("3pm", s)
	}

	return time.Time{}, fmt.Errorf("invalid time format: %s (expected formats: 2pm, 8am, 10:30am, 14:00, etc.)", s)
}

// ParseTimeRange parses time range strings like "2pm-8am" or "10am-1pm"
func ParseTimeRange(s string) (*TimeRange, error) {
	parts := strings.Split(s, "-")
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid time range format: %s (expected format: 2pm-8am)", s)
	}

	start, err := ParseTime(strings.TrimSpace(parts[0]))
	if err != nil {
		return nil, err
	}

	end, err := ParseTime(strings.TrimSpace(parts[1]))
	if err != nil {
		return nil, err
	}

	return &TimeRange{Start: start, End: end}, nil
}

// ParseTimeRanges parses multiple time range strings
func ParseTimeRanges(ranges []string) ([]*TimeRange, error) {
	result := make([]*TimeRange, 0, len(ranges))
	for _, r := range ranges {
		tr, err := ParseTimeRange(r)
		if err != nil {
			return nil, err
		}
		result = append(result, tr)
	}
	return result, nil
}

// IsTimeInRange checks if a given time is within a time range.
// Handles overnight ranges (e.g., 10pm-6am).
func IsTimeInRange(t time.Time, tr *TimeRange) bool {
	// Normalize t to just the time component
	tTime := time.Date(0, 1, 1, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
	startTime := time.Date(0, 1, 1, tr.Start.Hour(), tr.Start.Minute(), 0, 0, t.Location())
	endTime := time.Date(0, 1, 1, tr.End.Hour(), tr.End.Minute(), 0, 0, t.Location())

	// Handle overnight ranges (e.g., 10pm-6am)
	if startTime.After(endTime) {
		// Range spans midnight: active if t >= start OR t <= end
		return !tTime.Before(startTime) || !tTime.After(endTime)
	}

	// Normal range: active if start <= t <= end
	return !tTime.Before(startTime) && !tTime.After(endTime)
}

// IsTimeInAnyRange checks if a given time is within any of the provided time ranges
func IsTimeInAnyRange(t time.Time, ranges []*TimeRange) bool {
	for _, tr := range ranges {
		if IsTimeInRange(t, tr) {
			return true
		}
	}
	return false
}

// CalculateWaitDuration calculates how long to wait until the next active time.
// Returns 0 if currently in an active period.
func CalculateWaitDuration(now time.Time, ranges []*TimeRange) time.Duration {
	if len(ranges) == 0 {
		return 0 // No schedule configured, no wait needed
	}

	// If currently in an active period, no wait needed
	if IsTimeInAnyRange(now, ranges) {
		return 0
	}

	// Find the next active time
	nowTime := time.Date(0, 1, 1, now.Hour(), now.Minute(), now.Second(), 0, now.Location())

	minWait := time.Duration(24 * time.Hour) // Max possible wait

	for _, tr := range ranges {
		startTime := time.Date(0, 1, 1, tr.Start.Hour(), tr.Start.Minute(), 0, 0, now.Location())
		endTime := time.Date(0, 1, 1, tr.End.Hour(), tr.End.Minute(), 0, 0, now.Location())

		var wait time.Duration

		if startTime.After(endTime) {
			// Overnight range (e.g., 10pm-6am)
			if nowTime.After(startTime) {
				// Past start time, next active is tomorrow's start
				wait = 24*time.Hour - nowTime.Sub(startTime)
			} else if nowTime.Before(endTime) {
				// Before end time but not in range (shouldn't happen, but handle it)
				wait = 0
			} else {
				// Between end and start, wait until next start
				wait = startTime.Sub(nowTime)
			}
		} else {
			// Normal range
			if nowTime.Before(startTime) {
				// Before start time, wait until start
				wait = startTime.Sub(nowTime)
			} else if nowTime.After(endTime) {
				// After end time, wait until tomorrow's start
				wait = 24*time.Hour - nowTime.Sub(startTime)
			} else {
				// In range (shouldn't happen as we checked above)
				wait = 0
			}
		}

		if wait < minWait {
			minWait = wait
		}
	}

	return minWait
}

// EstimateFinishTime calculates the estimated finish time given current time and processing duration
func EstimateFinishTime(now time.Time, processingDuration time.Duration) time.Time {
	return now.Add(processingDuration)
}

// WillFinishInActiveTime checks if processing started now would finish during an active period
func WillFinishInActiveTime(now time.Time, processingDuration time.Duration, ranges []*TimeRange) bool {
	if len(ranges) == 0 {
		return true // No schedule configured, always OK
	}

	finishTime := EstimateFinishTime(now, processingDuration)
	return IsTimeInAnyRange(finishTime, ranges)
}

// CalculateWaitDurationForFinish calculates how long to wait so that processing
// will finish during an active period.
// Returns 0 if starting now would already finish during an active period.
func CalculateWaitDurationForFinish(now time.Time, processingDuration time.Duration, ranges []*TimeRange) time.Duration {
	if len(ranges) == 0 {
		return 0 // No schedule configured, no wait needed
	}

	// Check if starting now would finish in an active period
	finishTime := now.Add(processingDuration)
	if IsTimeInAnyRange(finishTime, ranges) {
		return 0
	}

	// Need to find a start time such that start + duration falls within an active period
	// We'll check each active period and find the minimum wait time

	nowTime := time.Date(0, 1, 1, now.Hour(), now.Minute(), now.Second(), 0, now.Location())
	procDuration := processingDuration

	minWait := time.Duration(48 * time.Hour) // Max reasonable wait

	for _, tr := range ranges {
		startTime := time.Date(0, 1, 1, tr.Start.Hour(), tr.Start.Minute(), 0, 0, now.Location())
		endTime := time.Date(0, 1, 1, tr.End.Hour(), tr.End.Minute(), 0, 0, now.Location())

		// To finish after startTime (if we want to finish during the period),
		// we need to start at: startTime - processingDuration
		// But we actually want to finish DURING the period, so:
		// - Earliest finish: startTime (start at startTime - duration)
		// - Latest finish: endTime (start at endTime - duration)

		// We want to start such that we finish between startTime and endTime
		// So we need: startTime <= now + wait + duration <= endTime
		// Which means: startTime - duration - now <= wait <= endTime - duration - now

		// For overnight ranges, we need special handling
		if startTime.After(endTime) {
			// Overnight range (e.g., 10pm-6am)
			// Active period spans midnight, so we have two segments:
			// 1. From startTime to midnight (24:00)
			// 2. From midnight (00:00) to endTime

			// Segment 1: finish between startTime and 24:00
			// Need to start between (startTime - duration) and (24:00 - duration)
			midnight := time.Date(0, 1, 1, 24, 0, 0, 0, now.Location())

			// Check if we can finish in segment 1 (before midnight)
			latestStartSeg1 := midnight.Add(-procDuration)
			if !latestStartSeg1.Before(nowTime) {
				// Can start now or later and finish before midnight
				wait := latestStartSeg1.Sub(nowTime)
				if wait >= 0 && wait < minWait {
					minWait = wait
				}
			}

			// Check if we can finish in segment 2 (after midnight, before endTime)
			// This means starting tomorrow (or later)
			earliestFinishSeg2 := startTime
			latestFinishSeg2 := endTime

			// To finish at earliestFinishSeg2, need to start at earliestFinishSeg2 - duration
			targetStart := earliestFinishSeg2.Add(-procDuration)
			if targetStart.Before(nowTime) {
				// Need to wait until tomorrow
				targetStart = targetStart.Add(24 * time.Hour)
			}
			wait := targetStart.Sub(nowTime)
			if wait >= 0 && wait < minWait {
				// Verify this would finish in the active period
				testFinish := now.Add(wait).Add(procDuration)
				if IsTimeInRange(testFinish, tr) {
					minWait = wait
				}
			}

			// Also check if we can finish later in segment 2
			targetStart2 := latestFinishSeg2.Add(-procDuration)
			if targetStart2.Before(nowTime) {
				targetStart2 = targetStart2.Add(24 * time.Hour)
			}
			wait2 := targetStart2.Sub(nowTime)
			if wait2 >= 0 && wait2 < minWait {
				testFinish := now.Add(wait2).Add(procDuration)
				if IsTimeInRange(testFinish, tr) {
					minWait = wait2
				}
			}
		} else {
			// Normal range (doesn't span midnight)
			// Need to finish between startTime and endTime
			// So start between (startTime - duration) and (endTime - duration)

			// Try to finish at the end of the period (latest possible start)
			targetStart := endTime.Add(-procDuration)

			if targetStart.Before(nowTime) {
				// Target start is in the past, need to wait until tomorrow
				targetStart = targetStart.Add(24 * time.Hour)
			}

			wait := targetStart.Sub(nowTime)
			if wait >= 0 && wait < minWait {
				// Verify this would finish in the active period
				testFinish := now.Add(wait).Add(procDuration)
				if IsTimeInRange(testFinish, tr) {
					minWait = wait
				}
			}

			// Also try to finish at the start of the period (earliest possible start)
			// This might give a shorter wait if duration is long
			targetStart2 := startTime.Add(-procDuration)
			if targetStart2.Before(nowTime) {
				targetStart2 = targetStart2.Add(24 * time.Hour)
			}
			wait2 := targetStart2.Sub(nowTime)
			if wait2 >= 0 && wait2 < minWait {
				testFinish := now.Add(wait2).Add(procDuration)
				if IsTimeInRange(testFinish, tr) {
					minWait = wait2
				}
			}
		}
	}

	// If minWait is still very large, it means processing duration is longer than
	// any active period - in this case, we can't guarantee finishing during active time
	// Just return 0 and let it process anyway
	if minWait >= 48*time.Hour {
		slog.Warn("Schedule: processing duration exceeds active period length, processing anyway",
			"duration", processingDuration)
		return 0
	}

	return minWait
}
