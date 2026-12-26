// Package commands implements the CLI commands and orchestration logic for the shrink application.
package commands

import (
	"fmt"
	"strconv"
	"time"

	"github.com/chapmanjacobd/shrink/internal/models"
	"github.com/chapmanjacobd/shrink/internal/utils"
)

// Config contains all command-line flags and configuration for the shrink application
type Config struct {
	CoreFlags        `embed:""`
	PathFilterFlags  `embed:"" group:"PathFilter"`
	MediaFilterFlags `embed:"" group:"MediaFilter"`
	SavingsFlags     `embed:"" group:"Savings"`
	BitrateFlags     `embed:"" group:"Bitrate"`
	TranscodingFlags `embed:"" group:"Transcoding"`
	VideoFlags       `embed:"" group:"Video"`
	ImageFlags       `embed:"" group:"Image"`
	TextFlags        `embed:"" group:"Text"`
	ParallelFlags    `embed:"" group:"Parallel"`
	MemoryFlags      `embed:"" group:"Memory"`
	TimeoutFlags     `embed:"" group:"Timeout"`
	ScheduleFlags    `embed:"" group:"Schedule"`

	ContinueFrom string `help:"Skip media until specific file path is seen" env:"SHRINK_CONTINUE_FROM"`
	Move         string `help:"Directory to move successful files" env:"SHRINK_MOVE"`
	MoveBroken   string `help:"Directory to move broken files (defaults to --move, then rename in place)" env:"SHRINK_MOVE_BROKEN"`
	ForceShrink  bool   `help:"Force reprocessing of already shrinked files" env:"SHRINK_FORCE_SHRINK"`
}

type CoreFlags struct {
	Profile   string `default:"balance" help:"Profile preset: quality, speed, balance (default to balance preset 7 crf 40)" enum:"quality,speed,balance" env:"SHRINK_PROFILE"`
	Verbose   int    `short:"v" type:"counter" help:"Enable verbose logging (-v for info, -vv for debug)" env:"SHRINK_VERBOSE"`
	Simulate  bool   `help:"Dry run; don't modify files or databases" env:"SHRINK_SIMULATE"`
	NoConfirm bool   `short:"y" help:"Don't ask for confirmation" env:"SHRINK_NO_CONFIRM"`
}

type PathFilterFlags struct {
	Include []string `short:"s" help:"Include paths matching a glob pattern (matched against the full path and file name)" env:"SHRINK_INCLUDE"`
	Exclude []string `short:"E" help:"Exclude paths matching a glob pattern (matched against the full path and file name)" env:"SHRINK_EXCLUDE"`
	Search  []string `help:"Only include paths containing all search terms (case-insensitive)" env:"SHRINK_SEARCH"`
}

type MediaFilterFlags struct {
	VideoOnly  bool `help:"Only video files" env:"SHRINK_VIDEO_ONLY"`
	AudioOnly  bool `help:"Only audio files" env:"SHRINK_AUDIO_ONLY"`
	ImageOnly  bool `help:"Only image files" env:"SHRINK_IMAGE_ONLY"`
	TextOnly   bool `help:"Only text/ebook files" env:"SHRINK_TEXT_ONLY"`
	NoArchives bool `help:"Skip processing archive files" env:"SHRINK_NO_ARCHIVES"`
}

type SavingsFlags struct {
	MinSavingsVideo string `default:"5%" help:"Minimum savings for video (percentage or bytes)" env:"SHRINK_MIN_SAVINGS_VIDEO"`
	MinSavingsAudio string `default:"10%" help:"Minimum savings for audio (percentage or bytes)" env:"SHRINK_MIN_SAVINGS_AUDIO"`
	MinSavingsImage string `default:"15%" help:"Minimum savings for images (percentage or bytes)" env:"SHRINK_MIN_SAVINGS_IMAGE"`
}

type BitrateFlags struct {
	SourceAudioBitrate string `default:"256kbps" help:"Used to estimate duration when files are inside of archives or invalid" env:"SHRINK_SOURCE_AUDIO_BITRATE"`
	SourceVideoBitrate string `default:"1500kbps" help:"Used to estimate duration when files are inside of archives or invalid" env:"SHRINK_SOURCE_VIDEO_BITRATE"`
	TargetAudioBitrate string `default:"128kbps" help:"Target audio bitrate" env:"SHRINK_TARGET_AUDIO_BITRATE"`
	TargetVideoBitrate string `default:"800kbps" help:"Target video bitrate" env:"SHRINK_TARGET_VIDEO_BITRATE"`
}

type TranscodingFlags struct {
	TranscodingVideoRate float64 `default:"1.8" help:"Ratio of duration eg. 4x realtime speed" env:"SHRINK_TRANSCODING_VIDEO_RATE"`
	TranscodingAudioRate float64 `default:"150" help:"Ratio of duration eg. 100x realtime speed" env:"SHRINK_TRANSCODING_AUDIO_RATE"`
	TranscodingImageTime float64 `default:"1.5" help:"Seconds to process an image" env:"SHRINK_TRANSCODING_IMAGE_TIME"`
	VerboseFFmpeg        bool    `help:"Enable verbose FFmpeg logging" env:"SHRINK_VERBOSE_FFMPEG"`
}

type VideoFlags struct {
	Preset          string `help:"SVT-AV1 preset (0-13, lower is slower/better) (default depends on profile)" env:"SHRINK_PRESET"`
	CRF             string `help:"CRF value for SVT-AV1 (0-63, lower is better) (default depends on profile)" env:"SHRINK_CRF"`
	SVTAV1Params    string `name:"svt-av1-params" help:"Extra libsvtav1 parameters appended to tune=0:enable-overlays=1 (e.g. lp=4, a parallelism level in 0-6)" env:"SHRINK_SVT_AV1_PARAMS"`
	MaxVideoHeight  int    `default:"960" help:"Maximum video height" env:"SHRINK_MAX_VIDEO_HEIGHT"`
	MaxVideoWidth   int    `default:"1440" help:"Maximum video width" env:"SHRINK_MAX_VIDEO_WIDTH"`
	Keyframes       bool   `help:"Extract keyframes only" env:"SHRINK_KEYFRAMES"`
	NoPreserveVideo bool   `help:"Don't preserve video when audio-only" env:"SHRINK_NO_PRESERVE_VIDEO"`
	IncludeTimecode bool   `help:"Include timecode streams in output" env:"SHRINK_INCLUDE_TIMECODE"`
	// DeleteLarger defaults to true: keep the smaller file (usually the transcoded output)
	DeleteLarger bool `default:"true" help:"Keep the transcode only when it is not larger than the original (false: keep the transcode regardless of size; --force-shrink overrides)" env:"SHRINK_DELETE_LARGER"`
}

type ImageFlags struct {
	TargetImageSize string  `default:"30KiB" help:"Target image size" env:"SHRINK_TARGET_IMAGE_SIZE"`
	MaxImageHeight  int     `default:"2400" help:"Maximum image height" env:"SHRINK_MAX_IMAGE_HEIGHT"`
	MaxImageWidth   int     `default:"2400" help:"Maximum image width" env:"SHRINK_MAX_IMAGE_WIDTH"`
	MaxWidthBuffer  float64 `default:"0.05" help:"Buffer percentage for width upscaling" env:"SHRINK_MAX_WIDTH_BUFFER"`
	MaxHeightBuffer float64 `default:"0.05" help:"Buffer percentage for height upscaling" env:"SHRINK_MAX_HEIGHT_BUFFER"`
	MaxImageSize    string  `default:"200MiB" help:"Skip non-geospatial images larger than this (0 disables)" env:"SHRINK_MAX_IMAGE_SIZE"`
	ImageCacheLimit string  `default:"1GiB" help:"ImageMagick pixel cache limit per image (0 disables)" env:"SHRINK_IMAGE_CACHE_LIMIT"`
	MaxImagePixels  int64   `default:"100000000" help:"Maximum decoded pixels per image (0 disables)" env:"SHRINK_MAX_IMAGE_PIXELS"`
	GeotiffMode     string  `default:"cog" enum:"cog,skip,avif" help:"GeoTIFF handling: recompress to COG with GDAL, skip, or convert to AVIF" env:"SHRINK_GEOTIFF_MODE"`
}

type TextFlags struct {
	SkipOCR  bool `help:"Skip OCR for PDFs that already contain text" env:"SHRINK_SKIP_OCR"`
	ForceOCR bool `help:"Force OCR even on PDFs with text" env:"SHRINK_FORCE_OCR"`
	RedoOCR  bool `help:"Re-do OCR on PDFs that already have OCR" env:"SHRINK_REDO_OCR"`
	NoOCR    bool `help:"Skip OCR entirely" env:"SHRINK_NO_OCR"`
}

type ParallelFlags struct {
	VideoThreads    int `default:"2" help:"Maximum concurrent video transcodes" env:"SHRINK_VIDEO_THREADS"`
	Video4KThreads  int `default:"1" name:"video-4k-threads" help:"Maximum concurrent video transcodes for 4K+ resolution videos" env:"SHRINK_VIDEO_4K_THREADS"`
	AudioThreads    int `default:"4" help:"Maximum concurrent audio transcodes" env:"SHRINK_AUDIO_THREADS"`
	ImageThreads    int `default:"8" help:"Maximum concurrent image conversions" env:"SHRINK_IMAGE_THREADS"`
	TextThreads     int `default:"2" help:"Maximum concurrent text conversions" env:"SHRINK_TEXT_THREADS"`
	AnalysisThreads int `default:"0" help:"Maximum concurrent analysis workers (0: CPU count * 4)" env:"SHRINK_ANALYSIS_THREADS"`
}

type MemoryFlags struct {
	MemoryLimit    string `default:"" help:"Maximum memory usage per process (e.g., 4G, 512M). Default: 8GB. Set to 0 for no limit" env:"SHRINK_MEMORY_LIMIT"`
	MemorySwapMax  string `default:"" help:"Maximum swap usage per process (e.g., 2G, 0 to disable). Default: half of MemoryLimit" env:"SHRINK_MEMORY_SWAP_MAX"`
	UseJournald    bool   `help:"Use journald-compatible mode for systemd-run" env:"SHRINK_USE_JOURNALD"`
	DisableSystemd bool   `help:"Disable systemd-run wrapper even if available" env:"SHRINK_DISABLE_SYSTEMD"`
	TmpSize        string `default:"4G" help:"Maximum size of the private per-command temp tmpfs (e.g., 4G, 512M)" env:"SHRINK_TMP_SIZE"`
	TmpInodes      int64  `default:"100000" help:"Maximum inodes in the private per-command temp tmpfs. Set to 0 to disable the private tmpfs" env:"SHRINK_TMP_INODES"`
}

type TimeoutFlags struct {
	VideoTimeout          string  `default:"90m" help:"Video timeout when duration is unknown" env:"SHRINK_VIDEO_TIMEOUT"`
	AudioTimeout          string  `default:"10m" help:"Audio timeout when duration is unknown" env:"SHRINK_AUDIO_TIMEOUT"`
	ImageTimeout          string  `default:"10m" help:"Image timeout" env:"SHRINK_IMAGE_TIMEOUT"`
	TextTimeout           string  `default:"20m" help:"Text timeout" env:"SHRINK_TEXT_TIMEOUT"`
	ArchiveAnalyzeTimeout string  `default:"5m" help:"Archive analysis (lsar) timeout" env:"SHRINK_ARCHIVE_ANALYZE_TIMEOUT"`
	ArchiveGlobTimeout    string  `default:"2m" help:"Archive glob operations timeout" env:"SHRINK_ARCHIVE_GLOB_TIMEOUT"`
	ArchiveExtractTimeout string  `default:"30m" help:"Archive extraction (unar) timeout" env:"SHRINK_ARCHIVE_EXTRACT_TIMEOUT"`
	VideoTimeoutMult      float64 `default:"3.0" help:"Video timeout multiplier (timeout = duration * multiplier)" env:"SHRINK_VIDEO_TIMEOUT_MULT"`
	AudioTimeoutMult      float64 `default:"0.5" help:"Audio timeout multiplier (timeout = duration * multiplier)" env:"SHRINK_AUDIO_TIMEOUT_MULT"`
	SplitLongerThan       string  `default:"37m" help:"Split audio longer than this duration" env:"SHRINK_SPLIT_LONGER_THAN"`
	MinSplitSegment       string  `default:"90s" help:"Minimum split segment duration" env:"SHRINK_MIN_SPLIT_SEGMENT"`
	DeleteUnplayable      bool    `help:"Delete unplayable files" env:"SHRINK_DELETE_UNPLAYABLE"`
	AlwaysSplit           bool    `help:"Always split audio on silence" env:"SHRINK_ALWAYS_SPLIT"`
}

type ScheduleFlags struct {
	ActiveTime []string `name:"active-time" help:"Only transcode if estimated finish time falls within active period (e.g., 2pm-8am, 10am-1pm). Can be specified multiple times." env:"SHRINK_ACTIVE_TIME"`
}

func (c *Config) ApplyProfile() {
	preset := "7"
	crf := "40"
	switch c.Profile {
	case "quality":
		preset = "4"
		crf = "32"
	case "speed":
		preset = "10"
		crf = "45"
	case "balance":
		preset = "7"
		crf = "40"
	}
	if c.Preset == "" {
		c.Preset = preset
	}
	if c.CRF == "" {
		c.CRF = crf
	}
}

// Validate checks CLI values that are not constrained by Kong. It prevents
// silent fallbacks to zero (for example, an unparsable memory limit disabling
// the memory limit) and worker counts of zero, which would leave categories
// with queued work and no workers to process it.
func (c *Config) validateConfig() error {
	threadFlags := []struct {
		name  string
		value int
	}{
		{"--video-threads", c.VideoThreads},
		{"--video-4k-threads", c.Video4KThreads},
		{"--audio-threads", c.AudioThreads},
		{"--image-threads", c.ImageThreads},
		{"--text-threads", c.TextThreads},
	}
	for _, flag := range threadFlags {
		if flag.value < 1 {
			return fmt.Errorf("%s must be at least 1", flag.name)
		}
	}
	if c.AnalysisThreads < 0 {
		return fmt.Errorf("--analysis-threads must be zero (auto) or greater")
	}

	if err := validateSizeFlag("--memory-limit", c.MemoryLimit, true, false); err != nil {
		return err
	}
	if err := validateSizeFlag("--memory-swap-max", c.MemorySwapMax, true, false); err != nil {
		return err
	}
	if err := validateSizeFlag("--target-image-size", c.TargetImageSize, false, true); err != nil {
		return err
	}
	if err := validateSizeFlag("--max-image-size", c.MaxImageSize, false, false); err != nil {
		return err
	}
	if err := validateSizeFlag("--image-cache-limit", c.ImageCacheLimit, false, false); err != nil {
		return err
	}
	if err := validateSizeFlag("--tmp-size", c.TmpSize, true, false); err != nil {
		return err
	}
	if c.TmpInodes < 0 {
		return fmt.Errorf("--tmp-inodes cannot be negative")
	}
	if c.MaxImagePixels < 0 {
		return fmt.Errorf("--max-image-pixels cannot be negative")
	}

	bitrateFlags := []struct {
		name  string
		value string
	}{
		{"--source-audio-bitrate", c.SourceAudioBitrate},
		{"--source-video-bitrate", c.SourceVideoBitrate},
		{"--target-audio-bitrate", c.TargetAudioBitrate},
		{"--target-video-bitrate", c.TargetVideoBitrate},
	}
	for _, flag := range bitrateFlags {
		value, err := utils.ParseBitrateStrict(flag.value)
		if err != nil {
			return fmt.Errorf("invalid %s: %w", flag.name, err)
		}
		if value <= 0 {
			return fmt.Errorf("%s must be greater than zero", flag.name)
		}
	}

	savingsFlags := []struct {
		name  string
		value string
	}{
		{"--min-savings-video", c.MinSavingsVideo},
		{"--min-savings-audio", c.MinSavingsAudio},
		{"--min-savings-image", c.MinSavingsImage},
	}
	for _, flag := range savingsFlags {
		if _, err := utils.ParsePercentOrBytesStrict(flag.value); err != nil {
			return fmt.Errorf("invalid %s: %w", flag.name, err)
		}
	}

	durationFlags := []struct {
		name       string
		value      string
		allowEmpty bool
	}{
		{"--video-timeout", c.VideoTimeout, false},
		{"--audio-timeout", c.AudioTimeout, false},
		{"--image-timeout", c.ImageTimeout, false},
		{"--text-timeout", c.TextTimeout, false},
		{"--archive-analyze-timeout", c.ArchiveAnalyzeTimeout, false},
		{"--archive-glob-timeout", c.ArchiveGlobTimeout, false},
		{"--archive-extract-timeout", c.ArchiveExtractTimeout, false},
		{"--split-longer-than", c.SplitLongerThan, false},
		{"--min-split-segment", c.MinSplitSegment, false},
	}
	for _, flag := range durationFlags {
		if flag.value == "" && flag.allowEmpty {
			continue
		}
		if _, err := utils.ParseDurationStringStrict(flag.value); err != nil {
			return fmt.Errorf("invalid %s: %w", flag.name, err)
		}
	}

	if c.TranscodingVideoRate <= 0 {
		return fmt.Errorf("--transcoding-video-rate must be greater than zero")
	}
	if c.TranscodingAudioRate <= 0 {
		return fmt.Errorf("--transcoding-audio-rate must be greater than zero")
	}
	if c.TranscodingImageTime <= 0 {
		return fmt.Errorf("--transcoding-image-time must be greater than zero")
	}
	if c.MaxVideoWidth <= 0 || c.MaxVideoHeight <= 0 {
		return fmt.Errorf("--max-video-width and --max-video-height must be greater than zero")
	}
	if c.MaxImageWidth <= 0 || c.MaxImageHeight <= 0 {
		return fmt.Errorf("--max-image-width and --max-image-height must be greater than zero")
	}
	if c.MaxWidthBuffer < 0 || c.MaxHeightBuffer < 0 {
		return fmt.Errorf("--max-width-buffer and --max-height-buffer cannot be negative")
	}

	preset, err := strconv.Atoi(c.Preset)
	if err != nil || preset < 0 || preset > 13 {
		return fmt.Errorf("--preset must be an integer between 0 and 13")
	}
	crf, err := strconv.Atoi(c.CRF)
	if err != nil || crf < 0 || crf > 63 {
		return fmt.Errorf("--crf must be an integer between 0 and 63")
	}

	return nil
}

func validateSizeFlag(name, value string, allowEmpty, requirePositive bool) error {
	if value == "" {
		if allowEmpty {
			return nil
		}
		return fmt.Errorf("%s is required", name)
	}
	parsed, err := utils.ParseSizeStrict(value)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", name, err)
	}
	if requirePositive && parsed <= 0 {
		return fmt.Errorf("%s must be greater than zero", name)
	}
	return nil
}

func (c *Config) BuildProcessorConfig() *models.ProcessorConfig {
	return &models.ProcessorConfig{
		Common: c.buildCommonConfig(),
		Video:  c.buildVideoConfig(),
		Audio:  c.buildAudioConfig(),
		Image:  c.buildImageConfig(),
		Text:   c.buildTextConfig(),
	}
}

func (c *Config) buildCommonConfig() models.CommonConfig {
	// Parse memory limit - "0" means no limit, empty string uses default
	limit := utils.ParseSize(c.MemoryLimit)
	if c.MemoryLimit == "0" {
		limit = 0 // No memory limit
	} else if limit == 0 && c.MemoryLimit == "" {
		// Default to 8GB limit when not specified
		limit = 8 * 1024 * 1024 * 1024
	}

	// Parse swap limit - "0" means explicitly disable swap
	swapMax := utils.ParseSize(c.MemorySwapMax)
	if c.MemorySwapMax == "0" {
		swapMax = -1 // Explicitly disable swap
	}

	// Parse archive timeouts
	archiveAnalyzeTimeoutSec := int64(300)  // default 5m
	archiveGlobTimeoutSec := int64(120)     // default 2m
	archiveExtractTimeoutSec := int64(1800) // default 30m

	if c.ArchiveAnalyzeTimeout != "" {
		if d, err := time.ParseDuration(c.ArchiveAnalyzeTimeout); err == nil {
			archiveAnalyzeTimeoutSec = int64(d.Seconds())
		}
	}
	if c.ArchiveGlobTimeout != "" {
		if d, err := time.ParseDuration(c.ArchiveGlobTimeout); err == nil {
			archiveGlobTimeoutSec = int64(d.Seconds())
		}
	}
	if c.ArchiveExtractTimeout != "" {
		if d, err := time.ParseDuration(c.ArchiveExtractTimeout); err == nil {
			archiveExtractTimeoutSec = int64(d.Seconds())
		}
	}

	return models.CommonConfig{
		SourceAudioBitrate:       utils.ParseBitrate(c.SourceAudioBitrate),
		SourceVideoBitrate:       utils.ParseBitrate(c.SourceVideoBitrate),
		DeleteUnplayable:         c.DeleteUnplayable,
		DeleteLarger:             c.DeleteLarger,
		MoveBroken:               c.MoveBroken,
		ForceShrink:              c.ForceShrink,
		VerboseFFmpeg:            c.VerboseFFmpeg,
		IncludeTimecode:          c.IncludeTimecode,
		MaxWidthBuffer:           c.MaxWidthBuffer,
		MaxHeightBuffer:          c.MaxHeightBuffer,
		MemoryLimit:              limit,
		MemorySwapMax:            swapMax,
		UseJournald:              c.UseJournald,
		DisableSystemd:           c.DisableSystemd,
		TmpSize:                  utils.ParseSize(c.TmpSize),
		TmpInodes:                c.TmpInodes,
		ArchiveAnalyzeTimeoutSec: archiveAnalyzeTimeoutSec,
		ArchiveGlobTimeoutSec:    archiveGlobTimeoutSec,
		ArchiveExtractTimeoutSec: archiveExtractTimeoutSec,
	}
}

func (c *Config) buildVideoConfig() models.VideoConfig {
	return models.VideoConfig{
		TargetVideoBitrate:   utils.ParseBitrate(c.TargetVideoBitrate),
		MinSavingsVideo:      utils.ParsePercentOrBytes(c.MinSavingsVideo),
		TranscodingVideoRate: c.TranscodingVideoRate,
		Preset:               c.Preset,
		CRF:                  c.CRF,
		SVTAV1Params:         c.SVTAV1Params,
		MaxVideoWidth:        c.MaxVideoWidth,
		MaxVideoHeight:       c.MaxVideoHeight,
		VideoOnly:            c.VideoOnly,
		Keyframes:            c.Keyframes,
		NoPreserveVideo:      c.NoPreserveVideo,
	}
}

func (c *Config) buildAudioConfig() models.AudioConfig {
	return models.AudioConfig{
		TargetAudioBitrate:   utils.ParseBitrate(c.TargetAudioBitrate),
		MinSavingsAudio:      utils.ParsePercentOrBytes(c.MinSavingsAudio),
		TranscodingAudioRate: c.TranscodingAudioRate,
		AudioOnly:            c.AudioOnly,
		AlwaysSplit:          c.AlwaysSplit,
		SplitLongerThan:      utils.ParseDurationString(c.SplitLongerThan).Seconds(),
		MinSplitSegment:      utils.ParseDurationString(c.MinSplitSegment).Seconds(),
	}
}

func (c *Config) buildImageConfig() models.ImageConfig {
	return models.ImageConfig{
		TargetImageSize:      utils.ParseSize(c.TargetImageSize),
		MinSavingsImage:      utils.ParsePercentOrBytes(c.MinSavingsImage),
		TranscodingImageTime: c.TranscodingImageTime,
		MaxImageWidth:        c.MaxImageWidth,
		MaxImageHeight:       c.MaxImageHeight,
		MaxImageBytes:        utils.ParseSize(c.MaxImageSize),
		ImageCacheLimit:      utils.ParseSize(c.ImageCacheLimit),
		MaxImagePixels:       c.MaxImagePixels,
		GeotiffMode:          c.GeotiffMode,
	}
}

func (c *Config) buildTextConfig() models.TextConfig {
	return models.TextConfig{
		SkipOCR:  c.SkipOCR,
		ForceOCR: c.ForceOCR,
		RedoOCR:  c.RedoOCR,
		NoOCR:    c.NoOCR,
	}
}
