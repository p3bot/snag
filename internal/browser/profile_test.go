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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
)

func TestDefaultLaunchProfile_LinuxXDG(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux path rules")
	}

	t.Setenv("HOME", "/home/testuser")
	t.Setenv("XDG_STATE_HOME", "/custom/state")

	got, err := DefaultLaunchProfile()
	if err != nil {
		t.Fatal(err)
	}
	want := "/custom/state/snag/chrome"
	if got != want {
		t.Errorf("DefaultLaunchProfile() = %q, want %q", got, want)
	}
}

func TestDefaultLaunchProfile_LinuxEmptyAndRelativeXDG(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux path rules")
	}

	home := "/home/testuser"
	t.Setenv("HOME", home)
	want := filepath.Join(home, ".local", "state", "snag", "chrome")

	t.Setenv("XDG_STATE_HOME", "")
	got, err := DefaultLaunchProfile()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("empty XDG_STATE_HOME: got %q, want %q", got, want)
	}

	t.Setenv("XDG_STATE_HOME", "relative/state")
	got, err = DefaultLaunchProfile()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("relative XDG_STATE_HOME: got %q, want %q", got, want)
	}
}

func TestDefaultLaunchProfile_DarwinIgnoresXDG(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin path rules")
	}

	t.Setenv("HOME", "/Users/testuser")
	t.Setenv("XDG_STATE_HOME", "/custom/state")

	got, err := DefaultLaunchProfile()
	if err != nil {
		t.Fatal(err)
	}
	want := "/Users/testuser/Library/Application Support/snag/chrome"
	if got != want {
		t.Errorf("DefaultLaunchProfile() = %q, want %q", got, want)
	}
}

func TestDefaultLaunchProfile_DoesNotCreate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))

	path, err := DefaultLaunchProfile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("DefaultLaunchProfile must not create %s: %v", path, err)
	}
}

func TestResolveLaunchProfile_Temp(t *testing.T) {
	got, err := ResolveLaunchProfile("/some/path", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ephemeral {
		t.Error("temp profile should be ephemeral")
	}
	if got.Path != "" {
		t.Errorf("ephemeral path = %q, want empty", got.Path)
	}
	if got.Exists {
		t.Error("ephemeral profile should not report exists")
	}
}

func TestResolveLaunchProfile_OverrideStatOnly(t *testing.T) {
	dir := t.TempDir()
	got, err := ResolveLaunchProfile(dir, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != dir {
		t.Errorf("path = %q, want %q", got.Path, dir)
	}
	if !got.Exists {
		t.Error("existing directory should exist")
	}

	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	got, err = ResolveLaunchProfile(file, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Exists {
		t.Error("a file is not a launch profile directory")
	}

	missing := filepath.Join(dir, "missing")
	got, err = ResolveLaunchProfile(missing, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Exists {
		t.Error("missing path should not exist")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("ResolveLaunchProfile must not mkdir %s", missing)
	}
}

func TestResolveLaunchProfile_DefaultDoesNotCreate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))

	got, err := ResolveLaunchProfile("", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Ephemeral {
		t.Error("default profile is not ephemeral")
	}
	if got.Exists {
		t.Error("uncreated default profile should not exist")
	}
	if _, err := os.Stat(got.Path); !os.IsNotExist(err) {
		t.Fatalf("ResolveLaunchProfile must not create %s", got.Path)
	}
}

func TestResolveLaunchProfile_HeadlessDefaultIsEphemeral(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))

	got, err := ResolveLaunchProfile("", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ephemeral || got.Path != "" {
		t.Errorf("headless default = %+v, want ephemeral", got)
	}
}

func TestEnsureUserDataDir_CreatesOwnerOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snag", "chrome")
	if err := EnsureUserDataDir(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := info.Mode().Perm()
	if got != 0o700 {
		t.Errorf("profile dir mode = %04o, want 0700", got)
	}
}

// isolateProfileEnv points HOME, XDG_STATE_HOME, and TMPDIR at fresh
// directories and returns the temp dir ephemeral profiles are created in.
func isolateProfileEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	tmp := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("TMPDIR", tmp)
	return tmp
}

func assertEphemeralLaunch(t *testing.T, bm *BrowserManager, l *launcher.Launcher, tmp string) {
	t.Helper()
	dir := l.Get(flags.UserDataDir)
	if filepath.Dir(dir) != tmp || !strings.HasPrefix(filepath.Base(dir), ephemeralProfilePrefix) {
		t.Errorf("user-data-dir = %q, want %s* under %s", dir, ephemeralProfilePrefix, tmp)
	}
	if got := bm.ephemeralDir(); got != dir {
		t.Errorf("ephemeralDir() = %q, want %q so close deletes it", got, dir)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("ephemeral dir %q should exist with mode 0700: %v", dir, err)
	}
	def, err := DefaultLaunchProfile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(def); !os.IsNotExist(err) {
		t.Fatalf("ephemeral launch must not create %s", def)
	}
}

func TestApplyLaunchProfile_TempProfileIsEphemeral(t *testing.T) {
	tmp := isolateProfileEnv(t)
	bm := &BrowserManager{tempProfile: true}
	l, err := bm.applyLaunchProfile(launcher.New(), false)
	if err != nil {
		t.Fatal(err)
	}
	assertEphemeralLaunch(t, bm, l, tmp)
}

func TestApplyLaunchProfile_HeadlessDefaultIsEphemeral(t *testing.T) {
	tmp := isolateProfileEnv(t)
	bm := &BrowserManager{}
	l, err := bm.applyLaunchProfile(launcher.New(), true)
	if err != nil {
		t.Fatal(err)
	}
	assertEphemeralLaunch(t, bm, l, tmp)
	if bm.userDataDir != "" {
		t.Errorf("userDataDir input = %q, want unchanged empty", bm.userDataDir)
	}
}

func TestSweepEphemeralProfiles(t *testing.T) {
	tmp := isolateProfileEnv(t)
	host, err := os.Hostname()
	if err != nil {
		t.Skip(err)
	}
	old := time.Now().Add(-2 * abandonedProfileAge)

	mk := func(name, lockTarget string, mtime time.Time) string {
		dir := filepath.Join(tmp, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if lockTarget != "" {
			if err := os.Symlink(lockTarget, filepath.Join(dir, chromeSingletonLock)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(dir, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	live := fmt.Sprintf("%s-%d", host, os.Getpid())
	dead := fmt.Sprintf("%s-%d", host, deadPID(t))

	tests := []struct {
		name string
		dir  string
		keep bool
	}{
		{"stale lock", mk(ephemeralProfilePrefix+"stale", dead, time.Now()), false},
		{"unlocked and old", mk(ephemeralProfilePrefix+"closed", "", old), false},
		{"live lock", mk(ephemeralProfilePrefix+"live", live, old), true},
		{"unlocked and fresh", mk(ephemeralProfilePrefix+"launching", "", time.Now()), true},
		{"other host lock", mk(ephemeralProfilePrefix+"remote", "other-"+dead, old), true},
		{"not snag's", mk("rod-user-data", dead, old), true},
	}

	sweepEphemeralProfiles()

	for _, tt := range tests {
		_, err := os.Stat(tt.dir)
		if kept := err == nil; kept != tt.keep {
			t.Errorf("%s: kept = %v, want %v", tt.name, kept, tt.keep)
		}
	}
}

func TestDiscardFailedLaunch_RemovesEphemeralDir(t *testing.T) {
	isolateProfileEnv(t)
	bm := &BrowserManager{}
	l, err := bm.applyLaunchProfile(launcher.New(), true)
	if err != nil {
		t.Fatal(err)
	}
	dir := bm.ephemeralDir()
	bm.discardFailedLaunch(l)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("failed launch must remove %s", dir)
	}
	if got := bm.ephemeralDir(); got != "" {
		t.Errorf("ephemeralDir() = %q, want cleared", got)
	}
}

func TestLaunchPort(t *testing.T) {
	bm := &BrowserManager{port: 9333}
	if got := bm.launchPort(true); got != 0 {
		t.Errorf("headless launch port = %d, want 0 (Chrome picks a free port)", got)
	}
	if got := bm.launchPort(false); got != 9333 {
		t.Errorf("visible launch port = %d, want 9333", got)
	}
}

func TestApplyLaunchProfile_VisibleDefaultCreatesUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))

	want, err := DefaultLaunchProfile()
	if err != nil {
		t.Fatal(err)
	}

	bm := &BrowserManager{}
	l, err := bm.applyLaunchProfile(launcher.New(), false)
	if err != nil {
		t.Fatal(err)
	}
	if bm.profile.Path != want {
		t.Errorf("resolved profile = %q, want %q", bm.profile.Path, want)
	}
	if bm.userDataDir != "" {
		t.Errorf("userDataDir input = %q, want unchanged empty", bm.userDataDir)
	}
	if bm.ephemeralDir() != "" {
		t.Error("persistent profile must not be marked ephemeral (close would delete it)")
	}
	if got := l.Get(flags.UserDataDir); got != want {
		t.Errorf("launcher user-data-dir = %q, want %q", got, want)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("default profile should be created: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("default profile mode = %04o, want 0700", perm)
	}
}

func TestApplyLaunchProfile_CreatesMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing-profile")
	bm := &BrowserManager{userDataDir: dir}
	l, err := bm.applyLaunchProfile(launcher.New(), true)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("created profile mode = %04o, want 0700", perm)
	}
	if got := l.Get(flags.UserDataDir); got != dir {
		t.Errorf("launcher user-data-dir = %q, want %q", got, dir)
	}
	if bm.ephemeralDir() != "" {
		t.Error("--user-data-dir must not be marked ephemeral (close would delete it)")
	}
}

func TestEnsureUserDataDir_DoesNotChmodExisting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "existing")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EnsureUserDataDir(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := info.Mode().Perm()
	if got != 0o755 {
		t.Errorf("existing dir mode = %04o, want 0755 (unchanged)", got)
	}
}

func TestProfileLockPresent(t *testing.T) {
	if profileLockPresent("") {
		t.Fatal("empty dir must not look up SingletonLock in cwd")
	}
	dir := t.TempDir()
	if profileLockPresent(dir) {
		t.Fatal("missing lock should be false")
	}

	if err := os.WriteFile(filepath.Join(dir, chromeSingletonLock), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if !profileLockPresent(dir) {
		t.Fatal("regular SingletonLock file should count")
	}
}

func TestProfileLockPresent_DanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("missing-target", filepath.Join(dir, chromeSingletonLock)); err != nil {
		t.Fatal(err)
	}
	if !profileLockPresent(dir) {
		t.Fatal("unparsable SingletonLock symlink should count")
	}
}

func TestProfileLockPresent_LiveAndStale(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Skip(err)
	}
	tests := []struct {
		name   string
		target string
		want   bool
	}{
		{"live local pid", fmt.Sprintf("%s-%d", host, os.Getpid()), true},
		{"dead local pid", fmt.Sprintf("%s-%d", host, deadPID(t)), false},
		{"other host", fmt.Sprintf("not-%s-%d", host, deadPID(t)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Symlink(tt.target, filepath.Join(dir, chromeSingletonLock)); err != nil {
				t.Fatal(err)
			}
			if got := profileLockPresent(dir); got != tt.want {
				t.Errorf("profileLockPresent(%q) = %v, want %v", tt.target, got, tt.want)
			}
		})
	}
}

func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Skip(err)
	}
	return cmd.Process.Pid
}

func TestWrapLaunchError_ProfileLock(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, chromeSingletonLock), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	bm := &BrowserManager{profile: LaunchProfile{Path: dir, Exists: true}}
	err := bm.wrapLaunchError(errors.New("rod boom"))
	if !errors.Is(err, ErrProfileInUse) {
		t.Fatalf("got %v, want ErrProfileInUse", err)
	}
	if !strings.Contains(err.Error(), dir) {
		t.Errorf("error %q should name the profile dir", err)
	}
	if !strings.Contains(err.Error(), "rod boom") {
		t.Errorf("error %q should wrap the launch failure", err)
	}
}

func TestWrapLaunchError_NoLock(t *testing.T) {
	bm := &BrowserManager{profile: LaunchProfile{Path: t.TempDir(), Exists: true}}
	err := bm.wrapLaunchError(errors.New("rod boom"))
	if errors.Is(err, ErrProfileInUse) {
		t.Fatal("unlocked profile should not be ErrProfileInUse")
	}
}

func TestWrapLaunchError_EphemeralIgnoresLock(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, chromeSingletonLock), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	bm := &BrowserManager{profile: LaunchProfile{Path: dir, Ephemeral: true, Exists: true}}
	err := bm.wrapLaunchError(errors.New("rod boom"))
	if errors.Is(err, ErrProfileInUse) {
		t.Fatal("temp profile should not report in-use")
	}
}
