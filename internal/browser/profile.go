// Copyright (c) 2025 Grant Carthew
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package browser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/p3bot/snag/internal/logger"
)

const (
	launchProfileApp    = "snag"
	launchProfileName   = "chrome"
	chromeSingletonLock = "SingletonLock"

	ephemeralProfilePrefix = "snag-chrome-"
	// abandonedProfileAge is how long an unlocked ephemeral profile must sit
	// unchanged before the sweep treats it as abandoned rather than mid-launch.
	abandonedProfileAge = time.Hour
	userDataDirPerm     = 0o700
)

// LaunchProfile describes the Chromium user-data-dir a snag launch would use.
// Path is empty for an ephemeral profile until a launch creates it.
type LaunchProfile struct {
	Path      string
	Ephemeral bool
	Exists    bool
}

// DefaultLaunchProfile is the persistent user-data-dir for visible launches.
// Linux: $XDG_STATE_HOME/snag/chrome when XDG_STATE_HOME is non-empty and
// absolute; otherwise $HOME/.local/state/snag/chrome.
// Darwin: $HOME/Library/Application Support/snag/chrome.
func DefaultLaunchProfile() (string, error) {
	switch runtime.GOOS {
	case "darwin":
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("failed to resolve application support directory: %w", err)
		}
		return filepath.Join(dir, launchProfileApp, launchProfileName), nil
	case "linux":
		state, err := linuxStateHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(state, launchProfileApp, launchProfileName), nil
	default:
		return "", fmt.Errorf("launch profile is not supported on %s", runtime.GOOS)
	}
}

// EnsureUserDataDir creates path and any missing parents at owner-only
// permission. These directories hold cookies and session state. It does not
// change the mode of a directory that already exists.
func EnsureUserDataDir(path string) error {
	if err := os.MkdirAll(path, userDataDirPerm); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}
	return nil
}

func linuxStateHome() (string, error) {
	xdg := os.Getenv("XDG_STATE_HOME")
	if xdg != "" && filepath.IsAbs(xdg) {
		return xdg, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state"), nil
}

// ResolveLaunchProfile returns the profile a launch would use. It does not
// create directories. An explicit userDataDir always wins. Otherwise visible
// launches use the persistent default and headless launches are ephemeral:
// bot-defence cookies (DataDome, HUMAN) persist a headless verdict and would
// block every later fetch from a shared profile.
func ResolveLaunchProfile(userDataDir string, tempProfile, headless bool) (LaunchProfile, error) {
	if tempProfile || (headless && userDataDir == "") {
		return LaunchProfile{Ephemeral: true}, nil
	}
	path := userDataDir
	if path == "" {
		var err error
		path, err = DefaultLaunchProfile()
		if err != nil {
			return LaunchProfile{}, err
		}
	}
	info, err := os.Stat(path)
	exists := err == nil && info.IsDir()
	return LaunchProfile{Path: path, Exists: exists}, nil
}

type lockState int

const (
	lockNone lockState = iota
	lockHeld
	lockStale
)

// profileLock reads Chrome's SingletonLock, a symlink to "<hostname>-<pid>"
// that a crashed Chrome leaves behind. A lock naming a dead local process is
// stale. Locks that cannot be verified (another host, unparsable target)
// count as held.
func profileLock(dir string) lockState {
	if dir == "" {
		return lockNone
	}
	lock := filepath.Join(dir, chromeSingletonLock)
	if _, err := os.Lstat(lock); err != nil {
		return lockNone
	}
	target, err := os.Readlink(lock)
	if err != nil {
		return lockHeld
	}
	i := strings.LastIndex(target, "-")
	if i < 0 {
		return lockHeld
	}
	pid, err := strconv.Atoi(target[i+1:])
	if err != nil || pid <= 0 {
		return lockHeld
	}
	host, err := os.Hostname()
	if err != nil || host != target[:i] {
		return lockHeld
	}
	if processAlive(pid) {
		return lockHeld
	}
	return lockStale
}

func profileLockPresent(dir string) bool {
	return profileLock(dir) == lockHeld
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// ephemeralProfileAbandoned reports whether no Chrome can be using dir.
func ephemeralProfileAbandoned(dir string) bool {
	switch profileLock(dir) {
	case lockStale:
		return true
	case lockNone:
		info, err := os.Stat(dir)
		return err == nil && time.Since(info.ModTime()) > abandonedProfileAge
	default:
		return false
	}
}

// newEphemeralProfile creates a private user-data-dir for one launch, first
// removing ones left by snag runs that were killed before they could clean up.
func newEphemeralProfile() (string, error) {
	sweepEphemeralProfiles()
	dir, err := os.MkdirTemp("", ephemeralProfilePrefix)
	if err != nil {
		return "", fmt.Errorf("failed to create ephemeral profile: %w", err)
	}
	return dir, nil
}

// sweepEphemeralProfiles removes profiles no Chrome can be using: a stale
// lock (Chrome died uncleanly) or no lock and long unchanged (a closed visible
// --temp-profile browser). Running Chrome always holds a live lock, and a
// profile mid-launch is unlocked but fresh, so concurrent runs are untouched.
func sweepEphemeralProfiles() {
	dirs, err := filepath.Glob(filepath.Join(os.TempDir(), ephemeralProfilePrefix+"*"))
	if err != nil {
		return
	}
	for _, dir := range dirs {
		if !ephemeralProfileAbandoned(dir) {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			logger.Debug("Failed to remove stale profile %s: %v", dir, err)
			continue
		}
		logger.Debug("Removed stale profile %s", dir)
	}
}
