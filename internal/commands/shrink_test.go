package commands

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/chapmanjacobd/shrink/internal/db"
	"github.com/chapmanjacobd/shrink/internal/models"
	"github.com/chapmanjacobd/shrink/internal/testutils"
	"github.com/chapmanjacobd/shrink/internal/utils"
	_ "github.com/mattn/go-sqlite3"
)

func runShrinkCmd(dbPath, tempDir string, args []string) error {
	// Prepend dbPath to args since it's a positional argument
	fullArgs := append([]string{dbPath}, args...)

	// Configure default logger for tests (debug level for visibility)
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelDebug)
	logger := slog.New(&models.PlainHandler{
		Level: lv,
		Out:   os.Stderr,
	})
	slog.SetDefault(logger)

	cmd := &ShrinkCmd{}
	cmd.Verbose = 2
	parser, err := kong.New(cmd)
	if err != nil {
		return err
	}

	ctx, err := parser.Parse(fullArgs)
	if err != nil {
		return err
	}

	// We run it synchronously
	return cmd.Run(ctx)
}

// runShrinkCmdDir runs the shrink command with a directory path instead of database
func runShrinkCmdDir(dirPath, tempDir string, args []string) error {
	// Prepend dirPath to args since it's a positional argument
	fullArgs := append([]string{dirPath}, args...)

	// Configure default logger for tests
	models.LogLevel.Set(slog.LevelDebug)
	logger := slog.New(&models.PlainHandler{
		Level: models.LogLevel,
		Out:   os.Stderr,
	})
	slog.SetDefault(logger)

	cmd := &ShrinkCmd{}
	cmd.Verbose = 2
	parser, err := kong.New(cmd)
	if err != nil {
		return err
	}

	ctx, err := parser.Parse(fullArgs)
	if err != nil {
		return err
	}

	// We run it synchronously
	return cmd.Run(ctx)
}

func TestMoveToBrokenMountPoint(t *testing.T) {
	tempDir := t.TempDir()
	sourceFile := filepath.Join(tempDir, "corrupt.avi")
	_ = os.WriteFile(sourceFile, []byte("broken"), 0o644)

	absPath, _ := filepath.Abs(sourceFile)
	mountPoint, _ := utils.GetMountPoint(absPath)

	// Use tempDir as the target base, but make it relative to the mountpoint
	// so we can test the ":/" prefix functionality in a guaranteed writable location.
	targetBase := filepath.Join(tempDir, "broken_moved")
	relTarget, err := filepath.Rel(mountPoint, targetBase)
	if err != nil {
		t.Fatalf("failed to get relative target: %v", err)
	}

	cmd := &ShrinkCmd{}
	cmd.MoveBroken = ":/" + relTarget

	// Mocking MoveToBroken call
	cmd.MoveToBroken(absPath, nil)

	// The expected path is mountPoint + relTarget + (rel path of source to mountpoint)
	relSource, _ := filepath.Rel(mountPoint, absPath)
	expectedDest := filepath.Join(mountPoint, relTarget, utils.BrokenPath(relSource))

	if _, err := os.Stat(expectedDest); os.IsNotExist(err) {
		t.Errorf("expected broken file to be moved to %s", expectedDest)
	}
	if _, err := os.Stat(absPath); err == nil {
		t.Errorf("expected original broken file to be removed")
	}
}

func TestGetDestPath(t *testing.T) {
	cmd := &ShrinkCmd{}

	absPath, _ := filepath.Abs("shrink_test.go")
	mountPoint, err := utils.GetMountPoint(absPath)
	if err != nil {
		t.Fatalf("failed to get mount point: %v", err)
	}
	relPath, err := filepath.Rel(mountPoint, absPath)
	if err != nil {
		t.Fatalf("failed to get relative path: %v", err)
	}

	target := ":/processed"
	expected := filepath.Join(mountPoint, "processed", relPath)

	dest := cmd.getDestPath(absPath, target)
	if dest != expected {
		t.Errorf("expected %s, got %s", expected, dest)
	}

	// Test fallback for non-mountpoint-relative target
	// When mount point works, full relative path is preserved
	target2 := "/tmp/moved"
	dest2 := cmd.getDestPath(absPath, target2)
	// The path should be /tmp/moved + relative path from mount point
	relPath2, _ := filepath.Rel(mountPoint, absPath)
	expected2 := filepath.Join(target2, relPath2)
	if dest2 != expected2 {
		t.Errorf("expected %s, got %s", expected2, dest2)
	}
}

func TestGetDestPathKeepsFilesAlreadyInTarget(t *testing.T) {
	tempDir := t.TempDir()
	mountPoint, err := utils.GetMountPoint(tempDir)
	if err != nil {
		t.Fatalf("failed to get mount point: %v", err)
	}
	targetDir := filepath.Join(tempDir, "check")
	relTarget, err := filepath.Rel(mountPoint, targetDir)
	if err != nil {
		t.Fatalf("failed to get relative target: %v", err)
	}
	target := ":/" + relTarget

	cmd := &ShrinkCmd{}
	tests := []struct {
		name string
		path string
	}{
		{
			name: "file directly under destination",
			path: filepath.Join(targetDir, "video", "clip.mkv"),
		},
		{
			name: "file inside already nested destination",
			path: filepath.Join(targetDir, "check", "porn", "video", "dump", "porn", "video", "clip.mkv"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dest := cmd.getDestPath(tt.path, target)
			if dest != tt.path {
				t.Errorf("expected %s to stay at %s, got %s", tt.path, tt.path, dest)
			}
		})
	}
}

func TestMoveSkipsFilesAlreadyInTarget(t *testing.T) {
	tempDir := t.TempDir()
	mountPoint, err := utils.GetMountPoint(tempDir)
	if err != nil {
		t.Fatalf("failed to get mount point: %v", err)
	}
	targetDir := filepath.Join(tempDir, "check")
	relTarget, err := filepath.Rel(mountPoint, targetDir)
	if err != nil {
		t.Fatalf("failed to get relative target: %v", err)
	}
	target := ":/" + relTarget

	tests := []struct {
		name string
		move func(*ShrinkCmd, string)
	}{
		{
			name: "processed move",
			move: func(cmd *ShrinkCmd, path string) { cmd.MoveTo(path) },
		},
		{
			name: "skipped move",
			move: func(cmd *ShrinkCmd, path string) { cmd.MoveToSkipped(path, nil) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := filepath.Join(targetDir, "video", "clip.mkv")
			if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
				t.Fatal(err)
			}
			content := []byte("keep me")
			if err := os.WriteFile(source, content, 0o644); err != nil {
				t.Fatal(err)
			}

			cmd := &ShrinkCmd{}
			cmd.Move = target
			tt.move(cmd, source)

			if _, err := os.Stat(source); err != nil {
				t.Fatalf("source was moved out of destination: %v", err)
			}
			if err := os.Remove(source); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMoveToBrokenDestinations(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, tempDir, mountPoint string) (cmd *ShrinkCmd, source, want string)
	}{
		{
			name: "default renames in place",
			setup: func(t *testing.T, tempDir, _ string) (*ShrinkCmd, string, string) {
				srcDir := filepath.Join(tempDir, "src")
				source := filepath.Join(srcDir, "clip.mp4")
				if err := os.MkdirAll(srcDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(source, []byte("broken"), 0o644); err != nil {
					t.Fatal(err)
				}
				return &ShrinkCmd{}, source, filepath.Join(srcDir, "clip.broken.mp4")
			},
		},
		{
			name: "move without move-broken uses move folder",
			setup: func(t *testing.T, tempDir, mountPoint string) (*ShrinkCmd, string, string) {
				moveDir := filepath.Join(tempDir, "check")
				relMove, err := filepath.Rel(mountPoint, moveDir)
				if err != nil {
					t.Fatal(err)
				}
				source := filepath.Join(tempDir, "dump", "clip.mp4")
				if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(source, []byte("broken"), 0o644); err != nil {
					t.Fatal(err)
				}
				relSource, err := filepath.Rel(mountPoint, source)
				if err != nil {
					t.Fatal(err)
				}
				cmd := &ShrinkCmd{}
				cmd.Move = ":/" + relMove
				return cmd, source, filepath.Join(moveDir, utils.BrokenPath(relSource))
			},
		},
		{
			name: "move-broken overrides move",
			setup: func(t *testing.T, tempDir, mountPoint string) (*ShrinkCmd, string, string) {
				moveDir := filepath.Join(tempDir, "check")
				brokenDir := filepath.Join(tempDir, "broken")
				relMove, err := filepath.Rel(mountPoint, moveDir)
				if err != nil {
					t.Fatal(err)
				}
				relBroken, err := filepath.Rel(mountPoint, brokenDir)
				if err != nil {
					t.Fatal(err)
				}
				source := filepath.Join(tempDir, "dump", "clip.mp4")
				if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(source, []byte("broken"), 0o644); err != nil {
					t.Fatal(err)
				}
				relSource, err := filepath.Rel(mountPoint, source)
				if err != nil {
					t.Fatal(err)
				}
				cmd := &ShrinkCmd{}
				cmd.Move = ":/" + relMove
				cmd.MoveBroken = ":/" + relBroken
				return cmd, source, filepath.Join(brokenDir, utils.BrokenPath(relSource))
			},
		},
		{
			name: "file already in move folder is renamed without nesting",
			setup: func(t *testing.T, tempDir, mountPoint string) (*ShrinkCmd, string, string) {
				moveDir := filepath.Join(tempDir, "check")
				relMove, err := filepath.Rel(mountPoint, moveDir)
				if err != nil {
					t.Fatal(err)
				}
				source := filepath.Join(moveDir, "video", "clip.mkv")
				if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(source, []byte("broken"), 0o644); err != nil {
					t.Fatal(err)
				}
				cmd := &ShrinkCmd{}
				cmd.Move = ":/" + relMove
				return cmd, source, filepath.Join(moveDir, "video", "clip.broken.mkv")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tempDir := t.TempDir()
			mountPoint, err := utils.GetMountPoint(tempDir)
			if err != nil {
				t.Fatalf("failed to get mount point: %v", err)
			}
			cmd, source, want := tt.setup(t, tempDir, mountPoint)
			cmd.MoveToBroken(source, nil)

			if _, err := os.Stat(want); err != nil {
				t.Errorf("expected broken file at %s: %v", want, err)
			}
			if _, err := os.Stat(source); err == nil {
				t.Errorf("expected original source %s to be gone", source)
			}
			var files []string
			_ = filepath.Walk(tempDir, func(path string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() {
					files = append(files, path)
				}
				return nil
			})
			if len(files) != 1 || files[0] != want {
				t.Errorf("expected only %s, found %v", want, files)
			}
		})
	}
}

func TestShrinkVideo(t *testing.T) {
	scenario := testutils.Scenario{
		Description: "Shrinking a small video file replaces it with a smaller AV1 version",
		CLIArgs:     []string{"--no-confirm", "--preset=7", "--crf=40"},
		InputFiles: []testutils.TestFile{
			{
				Name:      "test_vid.avi",
				SrcPath:   "../testutils/testdata/tiny.avi",
				MediaType: "video/x-msvideo",
			},
		},
		ExpectFiles: []string{
			"test_vid.av1.mkv",
		},
		ExpectMissing: []string{
			"test_vid.avi",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test_vid.av1.mkv", TimeDeleted: 0, IsShrinked: 1},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func TestShrinkArchive(t *testing.T) {
	scenario := testutils.Scenario{
		Description: "Extracting an archive with a video shrinks the video and deletes the archive",
		CLIArgs:     []string{"--no-confirm"},
		Archives: []testutils.TestArchive{
			{
				Name:    "test_archive_simple.zip",
				SrcPath: "../testutils/testdata/test_archive_simple.zip",
			},
		},
		ExpectFiles: []string{
			"test_archive_simple.zip.extracted/tiny.av1.mkv",
			"test_archive_simple.zip.extracted/tiny.avif",
		},
		ExpectMissing: []string{
			"test_archive_simple.zip",
			"test_archive_simple.zip.extracted/tiny.avi",
			"test_archive_simple.zip.extracted/tiny.bmp",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test_archive_simple.zip", TimeDeleted: 1},
			{Path: "test_archive_simple.zip.extracted/tiny.av1.mkv", TimeDeleted: 0, IsShrinked: 1},
			{Path: "test_archive_simple.zip.extracted/tiny.avif", TimeDeleted: 0, IsShrinked: 1},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func TestShrinkText(t *testing.T) {
	scenario := testutils.Scenario{
		Description: "Converting an EPUB with BMP images converts images to AVIF and optimizes CSS",
		CLIArgs:     []string{"--no-confirm", "--min-savings-image=0", "--target-image-size=1KB"},
		InputFiles: []testutils.TestFile{
			{
				Name:      "test.epub",
				SrcPath:   "../testutils/testdata/test_large.epub",
				MediaType: "application/epub+zip",
			},
		},
		ExpectFiles: []string{
			"test.OEB.epub",
		},
		ExpectMissing: []string{
			"test.epub.OEB",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test.OEB.epub", TimeDeleted: 0, IsShrinked: 1},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func TestShrinkArchiveRelative(t *testing.T) {
	scenario := testutils.Scenario{
		Description: "Archive with relative wrapper folder flattens and processes media",
		CLIArgs:     []string{"--no-confirm", "--preset=7", "--crf=40"},
		Archives: []testutils.TestArchive{
			{
				Name:    "test_archive_relative.zip",
				SrcPath: "../testutils/testdata/test_archive_relative.zip",
			},
		},
		ExpectFiles: []string{
			"test_archive_relative.zip.extracted/1/tiny.av1.mkv",
			"test_archive_relative.zip.extracted/tiny.mka",
		},
		ExpectMissing: []string{
			"test_archive_relative.zip",
			"test_archive_relative.zip.extracted/1/tiny.avi",
			"test_archive_relative.zip.extracted/tiny.wav",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test_archive_relative.zip", TimeDeleted: 1},
			{Path: "test_archive_relative.zip.extracted/1/tiny.av1.mkv", TimeDeleted: 0, IsShrinked: 1},
			{Path: "test_archive_relative.zip.extracted/tiny.mka", TimeDeleted: 0, IsShrinked: 1},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func TestShrinkArchiveInArchive(t *testing.T) {
	// Test that archives inside archives are extracted and processed recursively
	scenario := testutils.Scenario{
		Description: "Archive containing nested archives extracts and processes all contents",
		CLIArgs:     []string{"--no-confirm", "--preset=7", "--crf=40"},
		Archives: []testutils.TestArchive{
			{
				Name:    "test_archive_nested.zip",
				SrcPath: "../testutils/testdata/test_archive_nested.zip",
			},
		},
		// Should process both nested archives recursively
		// Note: nested archives create subdirectories for their extracted contents
		// tiny.wav is converted to tiny.mka (Opus), tiny.avi is converted to tiny.av1.mkv
		ExpectFiles: []string{
			"test_archive_nested.zip.extracted/tiny.avi.zip.extracted/tiny.av1.mkv",
			"test_archive_nested.zip.extracted/tiny.wav.zip.extracted/tiny.mka",
		},
		ExpectMissing: []string{
			"test_archive_nested.zip",
			"test_archive_nested.zip.extracted/tiny.avi.zip",
			"test_archive_nested.zip.extracted/tiny.wav.zip",
			"test_archive_nested.zip.extracted/tiny.avi.zip.extracted/tiny.avi",
			"test_archive_nested.zip.extracted/tiny.wav.zip.extracted/tiny.wav",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test_archive_nested.zip", TimeDeleted: 1},
			{Path: "test_archive_nested.zip.extracted/tiny.avi.zip.extracted/tiny.av1.mkv", TimeDeleted: 0, IsShrinked: 1},
			{Path: "test_archive_nested.zip.extracted/tiny.wav.zip.extracted/tiny.mka", TimeDeleted: 0, IsShrinked: 1},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func TestShrinkArchiveNestedMultiPart(t *testing.T) {
	// Test that nested multi-part archives are properly handled
	// The outer archive contains all parts of an inner multi-part archive
	scenario := testutils.Scenario{
		Description: "Archive containing multi-part nested archive extracts and processes all parts",
		CLIArgs:     []string{"--no-confirm", "--preset=7", "--crf=40"},
		Archives: []testutils.TestArchive{
			{
				Name:    "test_archive_nested_multi.zip",
				SrcPath: "../testutils/testdata/test_archive_nested_multi.zip",
			},
		},
		// All 43 part files should be extracted, then the multi-part archive should be processed
		// The inner video should be transcoded to AV1
		ExpectFiles: []string{
			"test_archive_nested_multi.zip.extracted/temp_multi.zip.extracted/tiny.av1.mkv",
		},
		ExpectMissing: []string{
			"test_archive_nested_multi.zip",
			// All inner multi-part files should be deleted after extraction
			"test_archive_nested_multi.zip.extracted/temp_multi.z01",
			"test_archive_nested_multi.zip.extracted/temp_multi.zip",
			// Original video should be deleted after transcoding
			"test_archive_nested_multi.zip.extracted/temp_multi.zip.extracted/tiny.avi",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test_archive_nested_multi.zip", TimeDeleted: 1},
			{Path: "test_archive_nested_multi.zip.extracted/temp_multi.zip.extracted/tiny.av1.mkv", TimeDeleted: 0, IsShrinked: 1},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func TestShrinkDirectory(t *testing.T) {
	// Create a scenario that tests directory scanning instead of database
	tempDir := t.TempDir()

	// Copy test files to temp directory
	videoPath := filepath.Join(tempDir, "test_vid.avi")
	copyFile(t, "../testutils/testdata/tiny.avi", videoPath)

	// Run shrink command with directory path
	args := []string{"--no-confirm", "--preset=7", "--crf=40"}
	err := runShrinkCmdDir(tempDir, tempDir, args)
	if err != nil {
		t.Fatalf("command failed: %v", err)
	}

	// Check that the video was processed
	expectedOutput := filepath.Join(tempDir, "test_vid.av1.mkv")
	if _, err := os.Stat(expectedOutput); os.IsNotExist(err) {
		t.Errorf("expected output file missing: %s", expectedOutput)
	}

	// Check that the original was deleted
	if _, err := os.Stat(videoPath); err == nil {
		t.Errorf("expected original file to be deleted: %s", videoPath)
	}
}

func TestShrinkMultiPartArchive(t *testing.T) {
	tempDir := t.TempDir()

	// Create database
	dbPath := filepath.Join(tempDir, "test.db")
	db, _ := db.Connect(dbPath)
	_, _ = db.Exec(`CREATE TABLE media (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		path TEXT UNIQUE NOT NULL,
		size INTEGER,
		duration REAL,
		video_count INTEGER,
		audio_count INTEGER,
		video_codecs TEXT,
		audio_codecs TEXT,
		subtitle_codecs TEXT,
		media_type TEXT,
		time_deleted INTEGER DEFAULT 0,
		is_shrinked INTEGER DEFAULT 0,
		width INTEGER DEFAULT 0,
		height INTEGER DEFAULT 0
	)`)

	// Copy main zip
	zipPath := filepath.Join(tempDir, "test_archive_multi.zip")
	copyFile(t, "../testutils/testdata/test_archive_multi.zip", zipPath)
	info, _ := os.Stat(zipPath)
	_, _ = db.Exec(`INSERT INTO media (path, size, media_type) VALUES (?, ?, ?)`,
		zipPath, info.Size(), "archive")

	// Copy parts (side-files, not in DB)
	copyFile(t, "../testutils/testdata/test_archive_multi.z01", filepath.Join(tempDir, "test_archive_multi.z01"))
	copyFile(t, "../testutils/testdata/test_archive_multi.z02", filepath.Join(tempDir, "test_archive_multi.z02"))
	_ = db.Close()

	args := []string{"--no-confirm"}
	err := runShrinkCmd(dbPath, tempDir, args)
	if err != nil {
		t.Fatalf("command failed: %v", err)
	}

	// Verify the archive was processed and all parts were deleted
	expectedFiles := []string{
		filepath.Join(tempDir, "test_archive_multi.zip.extracted/tiny.av1.mkv"),
		filepath.Join(tempDir, "test_archive_multi.zip.extracted/tiny.avif"),
	}
	for _, f := range expectedFiles {
		if _, err := os.Stat(f); os.IsNotExist(err) {
			// Log folder contents for debugging
			dir := filepath.Dir(f)
			entries, _ := os.ReadDir(dir)
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Errorf("expected file missing: %s. Folder %s contains: %v", f, dir, names)
		}
	}

	missingFiles := []string{
		filepath.Join(tempDir, "test_archive_multi.zip"),
		filepath.Join(tempDir, "test_archive_multi.z01"),
		filepath.Join(tempDir, "test_archive_multi.z02"),
	}
	for _, f := range missingFiles {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("expected file to be deleted: %s", f)
		}
	}
}

func TestShrinkBrokenArchive(t *testing.T) {
	tests := []struct {
		name       string
		flag       string
		targetKind string
	}{
		{name: "move-broken directory", flag: "--move-broken", targetKind: "broken"},
		{name: "move fallback directory", flag: "--move", targetKind: "check"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test that broken/incomplete archives (lsar returns empty) are moved
			// to the broken target with .broken before the extension.
			tempDir := t.TempDir()
			moveBrokenDir := filepath.Join(tempDir, tt.targetKind)

			// Copy multi-part archive files but remove one part to make it broken
			copyFile(t, "../testutils/testdata/test_archive_multi.zip", filepath.Join(tempDir, "test_archive_multi.zip"))
			copyFile(t, "../testutils/testdata/test_archive_multi.z02", filepath.Join(tempDir, "test_archive_multi.z02"))
			// Intentionally NOT copying .z01 to make it broken

			// Create database
			dbPath := filepath.Join(tempDir, "test.db")
			db, err := db.Connect(dbPath)
			if err != nil {
				t.Fatalf("failed to open db: %v", err)
			}

			_, err = db.Exec(`CREATE TABLE media (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				path TEXT UNIQUE NOT NULL,
				size INTEGER,
				duration REAL,
				video_count INTEGER,
				audio_count INTEGER,
				video_codecs TEXT,
				audio_codecs TEXT,
				subtitle_codecs TEXT,
				media_type TEXT,
				time_deleted INTEGER DEFAULT 0,
				is_shrinked INTEGER DEFAULT 0,
				width INTEGER DEFAULT 0,
				height INTEGER DEFAULT 0
			)`)
			if err != nil {
				t.Fatalf("failed to create table: %v", err)
			}

			archivePath := filepath.Join(tempDir, "test_archive_multi.zip")
			info, _ := os.Stat(archivePath)
			_, err = db.Exec(`INSERT INTO media (path, size, media_type) VALUES (?, ?, ?)`,
				archivePath, info.Size(), "archive")
			if err != nil {
				t.Fatalf("failed to insert media: %v", err)
			}
			_ = db.Close()

			// Run shrink - extraction should fail due to missing part
			args := []string{"--no-confirm", tt.flag, moveBrokenDir}
			_ = runShrinkCmd(dbPath, tempDir, args)

			// Check that the archive was moved to broken directory (preserving full relative path)
			mountPoint, _ := utils.GetMountPoint(tempDir)
			relPathZip, _ := filepath.Rel(mountPoint, archivePath)
			relPathZ02, _ := filepath.Rel(mountPoint, filepath.Join(tempDir, "test_archive_multi.z02"))

			// The .zip and .z02 should be moved to broken
			parts := []struct {
				relPath string
				name    string
			}{
				{relPathZip, "test_archive_multi.broken.zip"},
				{relPathZ02, "test_archive_multi.broken.z02"},
			}
			for _, part := range parts {
				movedPath := filepath.Join(moveBrokenDir, utils.BrokenPath(part.relPath))
				if _, err := os.Stat(movedPath); os.IsNotExist(err) {
					t.Errorf("expected broken archive part in broken dir: %s", movedPath)
				}
				if filepath.Base(movedPath) != part.name {
					t.Errorf("expected broken filename %s, got %s", part.name, filepath.Base(movedPath))
				}
			}
		})
	}
}

func TestShrinkArchiveKeep(t *testing.T) {
	// Test that archives with no processable content are skipped (not moved to broken)
	tempDir := t.TempDir()
	moveBrokenDir := filepath.Join(tempDir, "broken")

	// Copy archive with non-media content
	copyFile(t, "../testutils/testdata/test_archive_keep.zip", filepath.Join(tempDir, "test_archive_keep.zip"))

	// Create database
	dbPath := filepath.Join(tempDir, "test.db")
	db, err := db.Connect(dbPath)
	if err != nil {
		t.Fatalf("failed to open db: %v", err)
	}

	_, err = db.Exec(`CREATE TABLE media (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		path TEXT UNIQUE NOT NULL,
		size INTEGER,
		duration REAL,
		video_count INTEGER,
		audio_count INTEGER,
		video_codecs TEXT,
		audio_codecs TEXT,
		subtitle_codecs TEXT,
		media_type TEXT,
		time_deleted INTEGER DEFAULT 0,
		is_shrinked INTEGER DEFAULT 0,
		width INTEGER DEFAULT 0,
		height INTEGER DEFAULT 0
	)`)
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	archivePath := filepath.Join(tempDir, "test_archive_keep.zip")
	info, _ := os.Stat(archivePath)
	_, err = db.Exec(`INSERT INTO media (path, size, media_type) VALUES (?, ?, ?)`,
		archivePath, info.Size(), "archive")
	if err != nil {
		t.Fatalf("failed to insert media: %v", err)
	}
	_ = db.Close()

	// Run shrink with --move-broken - archive should NOT be moved because it has content (just not processable)
	args := []string{"--no-confirm", "--move-broken", moveBrokenDir}
	_ = runShrinkCmd(dbPath, tempDir, args)

	// Archive should still exist in original location (not moved to broken)
	if _, err := os.Stat(archivePath); os.IsNotExist(err) {
		t.Errorf("archive should not be moved to broken: %s", archivePath)
	}

	// Broken directory should be empty or not exist
	if _, err := os.Stat(moveBrokenDir); err == nil {
		entries, _ := os.ReadDir(moveBrokenDir)
		if len(entries) > 0 {
			t.Errorf("move-broken dir should be empty but has: %v", entries)
		}
	}
}

func TestShrinkArchiveNoSavings(t *testing.T) {
	// Test that archives with already-optimized content are skipped
	// The archive contains an AVIF image which is already optimized
	scenario := testutils.Scenario{
		Description: "Archive with already-optimized content is skipped",
		CLIArgs:     []string{"--no-confirm"},
		InputFiles: []testutils.TestFile{
			{
				Name:      "test_archive_already_optimized.zip",
				SrcPath:   "../testutils/testdata/test_archive_already_optimized.zip",
				MediaType: "archive",
			},
		},
		// Archive should still exist (not processed because AVIF is already optimized)
		ExpectFiles: []string{
			"test_archive_already_optimized.zip",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test_archive_already_optimized.zip", TimeDeleted: 0, IsShrinked: 0},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func TestShrinkArchiveDoubleNestedNoSavings(t *testing.T) {
	// Test that double-nested archives with optimized content are handled correctly
	// Outer archive -> inner archive -> AVIF image
	// The nested AVIF is already optimized, so no transcoding occurs
	// But the archives are still extracted (nested archives are estimated by compressed size)
	scenario := testutils.Scenario{
		Description: "Double-nested archive extracts but inner AVIF is kept",
		CLIArgs:     []string{"--no-confirm"},
		InputFiles: []testutils.TestFile{
			{
				Name:      "test_archive_double_nested_optimized.zip",
				SrcPath:   "../testutils/testdata/test_archive_double_nested_optimized.zip",
				MediaType: "archive",
			},
		},
		// Outer and inner archives should be deleted after extraction
		// AVIF content is kept (already optimized)
		ExpectMissing: []string{
			"test_archive_double_nested_optimized.zip",
			"test_archive_double_nested_optimized.zip.extracted/inner_optimized.zip",
		},
		ExpectFiles: []string{
			// AVIF should remain (already optimized)
			"test_archive_double_nested_optimized.zip.extracted/inner_optimized.zip.extracted/tiny.avif",
		},
		ExpectDBState: []testutils.ExpectedDBRecord{
			{Path: "test_archive_double_nested_optimized.zip", TimeDeleted: 1},
			{Path: "test_archive_double_nested_optimized.zip.extracted/inner_optimized.zip.extracted/tiny.avif", TimeDeleted: 0, IsShrinked: 1},
		},
	}

	testutils.RunScenario(t, scenario, runShrinkCmd)
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(dst), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	_, err = io.Copy(out, in)
	if err != nil {
		t.Fatal(err)
	}
}

func TestShrinkSkipWithMove(t *testing.T) {
	tests := []struct {
		name        string
		srcArchive  string
		description string
	}{
		{
			name:        "NoSavings",
			srcArchive:  "../testutils/testdata/test_archive_keep.zip",
			description: "archive with no processable content",
		},
		{
			name:        "AlreadyOptimized",
			srcArchive:  "../testutils/testdata/test_archive_already_optimized.zip",
			description: "archive with already-optimized content",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tempDir := t.TempDir()
			moveDir := filepath.Join(tempDir, "moved")

			// Copy archive
			archiveName := filepath.Base(tt.srcArchive)
			copyFile(t, tt.srcArchive, filepath.Join(tempDir, archiveName))

			// Create database
			dbPath := filepath.Join(tempDir, "test.db")
			db, err := db.Connect(dbPath)
			if err != nil {
				t.Fatalf("failed to open db: %v", err)
			}

			_, err = db.Exec(`CREATE TABLE media (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				path TEXT UNIQUE NOT NULL,
				size INTEGER,
				duration REAL,
				video_count INTEGER,
				audio_count INTEGER,
				video_codecs TEXT,
				audio_codecs TEXT,
				subtitle_codecs TEXT,
				media_type TEXT,
				time_deleted INTEGER DEFAULT 0,
				is_shrinked INTEGER DEFAULT 0,
				width INTEGER DEFAULT 0,
				height INTEGER DEFAULT 0
			)`)
			if err != nil {
				t.Fatalf("failed to create table: %v", err)
			}

			archivePath := filepath.Join(tempDir, archiveName)
			info, _ := os.Stat(archivePath)
			_, err = db.Exec(`INSERT INTO media (path, size, media_type) VALUES (?, ?, ?)`,
				archivePath, info.Size(), "archive")
			if err != nil {
				t.Fatalf("failed to insert media: %v", err)
			}
			_ = db.Close()

			// Run shrink with --move
			args := []string{"--no-confirm", "--move", moveDir}
			_ = runShrinkCmd(dbPath, tempDir, args)

			// Check that the archive was moved (preserving full relative path from mount point)
			// Use the same logic as getDestPath
			mountPoint, _ := utils.GetMountPoint(archivePath)
			relPath, _ := filepath.Rel(mountPoint, archivePath)
			movedPath := filepath.Join(moveDir, relPath)
			if _, err := os.Stat(movedPath); os.IsNotExist(err) {
				t.Errorf("expected %s to be moved to: %s", tt.description, movedPath)
			}

			// Original should not exist
			if _, err := os.Stat(archivePath); err == nil {
				t.Errorf("expected original %s to be removed: %s", tt.description, archivePath)
			}
		})
	}
}
