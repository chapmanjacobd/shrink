//go:build linux

package utils

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// SystemdRunConfig holds configuration for running commands via systemd-run.
type SystemdRunConfig struct {
	// MemoryLimit is the maximum memory allowed (in bytes).
	// If 0, no memory limit is set.
	MemoryLimit int64
	// MemorySwapMax is the maximum swap allowed (in bytes).
	// Default is MemoryLimit / 2. If 0 and MemoryLimit is set, swap is disabled.
	MemorySwapMax int64
	// Nice sets the process priority (-20 to 19).
	// Default: 0
	Nice int
	// UseJournald enables journald-compatible mode (--wait --pipe).
	// Default: false (uses --scope mode)
	UseJournald bool
	// Enabled controls whether systemd-run is used at all.
	// Default: true (use systemd-run if available)
	Enabled bool
	// Dir specifies the working directory for the command.
	// If empty, the current working directory is used.
	Dir string
	// TmpSize is the size limit in bytes for the private per-command temp tmpfs.
	TmpSize int64
	// TmpInodes is the inode limit for the private per-command temp tmpfs.
	// 0 disables the private temp tmpfs.
	TmpInodes int64
	// TmpDir is the mount point for the private temp tmpfs.
	// If empty, a directory under the user's cache directory is used.
	TmpDir string
}

func privateTmpEnabled(cfg SystemdRunConfig) bool {
	return cfg.TmpInodes > 0
}

func privateTmpDir(cfg SystemdRunConfig) (string, error) {
	if cfg.TmpDir != "" {
		return cfg.TmpDir, nil
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache directory: %w", err)
	}
	return filepath.Join(cacheDir, "shrink", "tmp"), nil
}

// RunCommandWithSystemd executes a command, optionally wrapping it with systemd-run
// for resource control. Returns the command's exit error and output.
//
// If systemd-run is available and MemoryLimit > 0, the command is wrapped with:
//   - systemd-run --scope -p MemoryMax=<limit> -p MemorySwapMax=<swap> --nice=<nice> -- ...
//
// If systemd-run is not available or Enabled is false, runs the command directly.
func RunCommandWithSystemd(ctx context.Context, exe string, args []string, cfg SystemdRunConfig) ([]byte, error) {
	if cfg.Enabled && privateTmpEnabled(cfg) && GetCommandPath("systemd-run") != "" {
		dir, err := privateTmpDir(cfg)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create private temp directory %s: %w", dir, err)
		}
	}

	cmd, err := buildSystemdCommand(ctx, exe, args, cfg)
	if err != nil {
		return nil, err
	}

	slog.Debug("Executing command", "cmd", cmd.String())
	return cmd.CombinedOutput()
}

// buildSystemdCommand builds an exec.Cmd, optionally wrapped with systemd-run.
func buildSystemdCommand(ctx context.Context, exe string, args []string, cfg SystemdRunConfig) (*exec.Cmd, error) {
	// Check if we should use systemd-run
	useSystemd := cfg.Enabled && (cfg.MemoryLimit > 0 || privateTmpEnabled(cfg))

	if !useSystemd {
		// Direct execution
		cmd := exec.CommandContext(ctx, exe, args...)
		SetupProcessGroup(cmd)
		if cfg.Dir != "" {
			cmd.Dir = cfg.Dir
		}
		return cmd, nil
	}

	// Check if systemd-run is available
	systemdRun := GetCommandPath("systemd-run")
	if systemdRun == "" {
		slog.Debug("systemd-run not found, running command directly", "command", exe)
		cmd := exec.CommandContext(ctx, exe, args...)
		SetupProcessGroup(cmd)
		if cfg.Dir != "" {
			cmd.Dir = cfg.Dir
		}
		return cmd, nil
	}

	// Build systemd-run command
	var systemdArgs []string

	// Check if running as user (not root)
	if os.Getenv("SUDO_UID") == "" {
		systemdArgs = append(systemdArgs, "--user")
	}

	// Add nice value if specified
	if cfg.Nice != 0 {
		systemdArgs = append(systemdArgs, "--nice="+strconv.Itoa(cfg.Nice))
	}

	// Add mode flags. Mount namespaces such as TemporaryFileSystem require a
	// service unit, not a scope unit.
	privateTmp := privateTmpEnabled(cfg)
	if cfg.UseJournald || privateTmp {
		systemdArgs = append(systemdArgs,
			"--service-type=exec",
			"--wait",
			"--pipe",
		)
		if cfg.UseJournald {
			systemdArgs = append(systemdArgs, "--pty")
		}
	} else {
		systemdArgs = append(systemdArgs, "--scope")
	}

	if privateTmp {
		dir, err := privateTmpDir(cfg)
		if err != nil {
			return nil, err
		}
		opts := []string{}
		if cfg.TmpSize > 0 {
			opts = append(opts, "size="+strconv.FormatInt(cfg.TmpSize, 10))
		}
		opts = append(opts, "nr_inodes="+strconv.FormatInt(cfg.TmpInodes, 10))
		systemdArgs = append(systemdArgs,
			"-p", "TemporaryFileSystem="+dir+":"+strings.Join(opts, ","),
		)
		for _, name := range []string{"TMPDIR", "TMP", "TEMP", "CALIBRE_TEMP_DIR", "MAGICK_TEMPORARY_PATH"} {
			systemdArgs = append(systemdArgs, "--setenv="+name+"="+dir)
		}
	}

	// Add working directory if specified
	if cfg.Dir == "" {
		systemdArgs = append(systemdArgs, "--same-dir")
	} else {
		systemdArgs = append(systemdArgs, "--working-directory="+cfg.Dir)
	}

	// Add memory limits
	if cfg.MemoryLimit > 0 {
		systemdArgs = append(systemdArgs,
			"-p", "MemoryMax="+strconv.FormatInt(cfg.MemoryLimit, 10),
		)
		// Set swap limit (default to half of memory limit if not specified)
		swapMax := cfg.MemorySwapMax
		if swapMax == 0 {
			swapMax = cfg.MemoryLimit / 2
		}
		if swapMax > 0 {
			systemdArgs = append(systemdArgs,
				"-p", "MemorySwapMax="+strconv.FormatInt(swapMax, 10),
			)
		} else {
			// Explicitly disable swap
			systemdArgs = append(systemdArgs,
				"-p", "MemorySwapMax=0",
			)
		}
	}

	// Add remaining systemd-run flags
	systemdArgs = append(systemdArgs,
		"--collect",
		"--quiet",
	)
	systemdArgs = append(systemdArgs, "--")

	// Append the actual command
	systemdArgs = append(systemdArgs, exe)
	systemdArgs = append(systemdArgs, args...)

	cmd := exec.CommandContext(ctx, systemdRun, systemdArgs...)
	// Don't setup process group for systemd-run, systemd manages the scope
	return cmd, nil
}
