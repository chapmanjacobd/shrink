// Package models defines the core data structures used throughout the application.
package models

import "strings"

// ProcessOutputFile represents a new file created by a processor
type ProcessOutputFile struct {
	Path string
	Size int64
}

// ProcessResult contains the comprehensive result of processing a media file
type ProcessResult struct {
	SourcePath string              // Original file being processed
	Outputs    []ProcessOutputFile // New files created
	PartFiles  []string            // Multi-part archive part files (for cleanup)
	Success    bool                // Whether the overall operation succeeded
	Error      error               // Error if the operation failed
	Output     string              // Full command output (e.g. from ffmpeg)
	StopAll    bool                // Whether to stop all processing (e.g. environment error)
}

// VideoConfig contains configuration for video processing
type VideoConfig struct {
	Preset               string
	CRF                  string
	SVTAV1Params         string
	TargetVideoBitrate   int64
	MinSavingsVideo      float64
	TranscodingVideoRate float64
	MaxVideoWidth        int
	MaxVideoHeight       int
	VideoOnly            bool
	Keyframes            bool
	NoPreserveVideo      bool
}

// AudioConfig contains configuration for audio processing
type AudioConfig struct {
	TargetAudioBitrate   int64
	MinSavingsAudio      float64
	TranscodingAudioRate float64
	SplitLongerThan      float64 // Parsed from string (seconds)
	MinSplitSegment      float64 // Parsed from string (seconds)
	AudioOnly            bool
	AlwaysSplit          bool
}

// ImageConfig contains configuration for image processing
type ImageConfig struct {
	TargetImageSize      int64
	MinSavingsImage      float64
	TranscodingImageTime float64
	MaxImageWidth        int
	MaxImageHeight       int
	MaxImageBytes        int64  // Skip larger non-geospatial images (0 = no limit)
	ImageCacheLimit      int64  // ImageMagick pixel cache limit per image (0 = no limit)
	MaxImagePixels       int64  // Maximum decoded pixels per image (0 = no limit)
	GeotiffMode          string // "cog", "skip", or "avif"
}

// TextConfig contains configuration for text/ebook processing
type TextConfig struct {
	SkipOCR  bool
	ForceOCR bool
	RedoOCR  bool
	NoOCR    bool
}

// CommonConfig contains general configuration for all processors
type CommonConfig struct {
	MoveBroken         string
	SourceAudioBitrate int64
	SourceVideoBitrate int64
	MaxWidthBuffer     float64
	MaxHeightBuffer    float64
	DeleteUnplayable   bool
	DeleteLarger       bool
	ForceShrink        bool
	VerboseFFmpeg      bool
	IncludeTimecode    bool
	// Memory monitoring via systemd-run (Linux only)
	MemoryLimit    int64 // Memory limit in bytes (0 = no limit)
	MemorySwapMax  int64 // Swap limit in bytes (0 = auto, -1 = disable swap)
	UseJournald    bool  // Use journald-compatible mode for systemd-run
	DisableSystemd bool  // Disable systemd-run wrapper even if available
	// Private per-command temp tmpfs via systemd-run (Linux only)
	TmpSize   int64 // Max bytes in private temp tmpfs (0 = unlimited)
	TmpInodes int64 // Max inodes in private temp tmpfs (0 = disabled)
	// Archive processing timeouts
	ArchiveAnalyzeTimeoutSec int64  // lsar analyze timeout in seconds
	ArchiveGlobTimeoutSec    int64  // glob operations timeout in seconds
	ArchiveGlobPath          string // path for glob timeout calculation
	ArchiveExtractTimeoutSec int64  // unar extraction timeout in seconds
}

// ProcessorConfig contains comprehensive configuration for all media processing
type ProcessorConfig struct {
	Video  VideoConfig
	Audio  AudioConfig
	Image  ImageConfig
	Text   TextConfig
	Common CommonConfig
}

// GetMinSavings returns the minimum savings threshold for a media category
func (c *ProcessorConfig) GetMinSavings(category string) float64 {
	switch strings.ToLower(category) {
	case "video":
		return c.Video.MinSavingsVideo
	case "audio":
		return c.Audio.MinSavingsAudio
	case "image", "text":
		return c.Image.MinSavingsImage
	default:
		return 0.05 // Default 5%
	}
}
