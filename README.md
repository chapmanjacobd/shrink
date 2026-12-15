# shrink

A high-performance media optimization tool written in Go. `shrink` automatically transcodes video, audio, images, and ebooks into modern, space-efficient formats like AV1, Opus, and AVIF. It can also recursively extract and process files within archives.

## Supported formats

- Video: Transcodes to AV1 (using SVT-AV1) in an MKV container.
- Audio: Transcodes to Opus.
- Images: Converts to AVIF (using ImageMagick). GeoTIFFs are recompressed to Cloud Optimized GeoTIFF (using GDAL) so their coordinate systems are preserved.
- Ebooks: Optimizes EPUB/PDF files by compressing internal images and cleaning CSS (using Calibre).
- Archives: Recursively extracts and processes contents of ZIP, RAR, 7z, and more (using unar).

## Features

- Smart Filtering: Only processes files if the estimated savings meet your configured thresholds.
- Parallelism: Concurrent processing of different media types.
- Database Support: Integrates with SQLite databases to track and manage media state.
- Video game / EXE mangler: This will help you cut down on your video game habit by mangling your EXE archives that contain video game resources in common formats by converting them into something that the video game doesn't expect and so it will probably crash!

## Installation

Ensure you have Go installed, then run:

```bash
go install -tags fts5 github.com/chapmanjacobd/shrink/cmd/shrink@latest
```

## External Dependencies

`shrink` relies on several industry-standard tools for media processing. Ensure these are installed and available in your `PATH`:

| Tool | Required For |
| :--- | :--- |
| FFmpeg | Video and Audio transcoding |
| ImageMagick | Image conversion (specifically `magick`) |
| GDAL | (Optional) GeoTIFF recompression (`gdal_translate`) |
| Calibre | Ebook conversion (`ebook-convert`) |
| unar | Archive extraction (`unar` and `lsar`) |
| ocrmypdf | (Optional) OCR for PDF files |

### OS-Specific Installation Notes

**Fedora/RHEL:**
- ImageMagick requires the `ImageMagick-heic` package for HEIC/AVIF support:
  ```bash
  sudo dnf install ImageMagick-heic
  ```

**macOS:**
- Calibre may require Rosetta 2 on Apple Silicon if the installed version is not yet native:
  ```bash
  softwareupdate --install-rosetta
  ```

**Ubuntu/Debian:**
- FFmpeg may need the `ffmpeg-extras` package for full codec support (e.g., H.265, AV1):
  ```bash
  sudo apt install ffmpeg-extras
  ```

## Quick Start

### Basic Usage

Shrink all media in a directory:

```bash
shrink .
```

### Advanced Examples

Process only video files and move successful transcodes to a specific directory:

```bash
shrink --video-only --move ./optimized_videos /path/to/media
```

Shrink files while requiring at least 20% space savings for video:

```bash
shrink --min-savings-video=20% /path/to/media
```

Dry run to see what would be processed:

```bash
shrink --simulate /path/to/media
```

Only transcode during specific hours (e.g., overnight 10pm-6am):

```bash
shrink --active-time 10pm-6am /path/to/media
```

Multiple active periods (lunch and evening):

```bash
shrink --active-time 12pm-1pm --active-time 6pm-11pm /path/to/media
```

## CLI Reference

### Global Flags

| Flag | Description | Default |
| :--- | :--- | :--- |
| -v, --verbose | Enable verbose logging | `false` |
| --simulate | Dry run; don't modify files or databases | `false` |
| -y, --no-confirm | Don't ask for confirmation before starting | `false` |
| --video-threads | Maximum concurrent video transcodes | `2` |
| --video-4k-threads | Maximum concurrent video transcodes for 4K+ resolution videos | `1` |
| --audio-threads | Maximum concurrent audio transcodes | `4` |
| --image-threads | Maximum concurrent image conversions | `8` |
| --text-threads | Maximum concurrent text conversions | `2` |
| --memory-limit | Maximum memory per subprocess (e.g. `4G`, `512M`; `0` disables) | `8G` |
| --tmp-size | Maximum size of each subprocess's private temp tmpfs | `4G` |
| --tmp-inodes | Maximum inodes in each subprocess's private temp tmpfs (`0` disables) | `100000` |

### Optimization Flags

| Flag | Description | Default |
| :--- | :--- | :--- |
| --min-savings-video | Minimum savings for video (e.g., "10%" or "50MB") | `5%` |
| --min-savings-audio | Minimum savings for audio | `10%` |
| --min-savings-image | Minimum savings for images | `15%` |
| --preset | SVT-AV1 preset (0-13, lower is slower/better) | `7` |
| --crf | CRF value for SVT-AV1 (0-63, lower is higher quality) | `40` |
| --max-video-height | Maximum video height | `960` |
| --max-video-width | Maximum video width | `1440` |
| --delete-larger | Keep the transcode only when it is not larger than the original; `--force-shrink` overrides | `true` |

### Image Flags

| Flag | Description | Default |
| :--- | :--- | :--- |
| --max-image-size | Skip non-geospatial images larger than this (`0` disables) | `200MiB` |
| --image-cache-limit | ImageMagick pixel cache limit per image for memory, map, and disk (`0` disables) | `1GiB` |
| --max-image-pixels | Keep the original when an image has more decoded pixels than this (`0` disables) | `100000000` |
| --geotiff-mode | `cog` recompresses GeoTIFFs to Cloud Optimized GeoTIFF, `skip` keeps them unchanged, `avif` converts them to AVIF and drops georeferencing | `cog` |

ImageMagick stores large pixel caches in `/tmp` by default. On systems where `/tmp` is tmpfs, an unbounded cache consumes RAM and can fill the filesystem, so `shrink` sets memory, map, and disk limits on each ImageMagick call.

Subprocesses wrapped with `systemd-run` also get a private temporary tmpfs mounted at `~/.cache/shrink/tmp` (created if needed), with `TMPDIR`, `CALIBRE_TEMP_DIR`, and `MAGICK_TEMPORARY_PATH` pointing at it. The tmpfs is removed when the subprocess exits and is capped by `--tmp-size` and `--tmp-inodes`, so Calibre or other tools cannot fill `/tmp` with temporary files. Set `--tmp-inodes=0` or `--disable-systemd` to turn this off.

### Filter Flags

| Flag | Description |
| :--- | :--- |
| --video-only | Only process video files |
| --audio-only | Only process audio files |
| --image-only | Only process image files |
| --text-only | Only process text/ebook files |
| -s, --include | Include paths matching a glob pattern (full path or file name) |
| -E, --exclude | Exclude paths matching a glob pattern (full path or file name) |
| --search | Only include paths containing all search terms (case-insensitive) |

### Schedule Flags

| Flag | Description |
| :--- | :--- |
| --active-time | Only transcode if estimated finish time falls within active period. Supports multiple time ranges. Accepts 12-hour (2pm, 8:30am) and 24-hour (14:00, 23:30) formats. |

#### Schedule Examples

Only process during evening/night hours:

```bash
shrink --active-time 6pm-8am /path/to/media
```

Process during lunch break and evening:

```bash
shrink --active-time 12pm-1pm --active-time 6pm-10pm /path/to/media
```

Using 24-hour format:

```bash
shrink --active-time 11:30-23:00 /path/to/media
```

## License

This project is licensed under the BSD 3-Clause License. See the [LICENSE](LICENSE) file for details.
