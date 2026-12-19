# `--temp-profile`

**Status:** Complete (2026-09-09)

#### Validation Rules

**Boolean Flag:**

- No value required (presence = enabled)
- Mutually exclusive with `--user-data-dir` (usage error, exit 1)

**Purpose:**

- Launch with a unique `snag-chrome-*` directory under `os.TempDir()` (`$TMPDIR`, usually `/tmp`)
- Headless close removes that directory
- Visible `--open-browser` leaves the process and the directory
- Main use: a visible browser without the persistent profile's logins, or a second visible browser while the persistent profile is in use
- Headless launches are already ephemeral, so the flag changes nothing there
- When a non-ephemeral launch fails and a live Chrome holds `SingletonLock` in the profile dir, snag reports `launch profile is in use` and suggests `--temp-profile`. A stale lock from a crashed Chrome does not count

**Default (flag absent):**

- Visible launches: persistent snag profile. Linux `$XDG_STATE_HOME/snag/chrome` when that variable is non-empty and absolute, otherwise `$HOME/.local/state/snag/chrome`; macOS `$HOME/Library/Application Support/snag/chrome`. Relative or empty `XDG_STATE_HOME` is ignored (Base Directory spec)
- Headless launches: ephemeral, same as `--temp-profile`

#### Interaction Matrix

**Profile flags:**

| Combination | Behavior | Notes |
| ----------- | -------- | ----- |
| `--temp-profile` + `--user-data-dir` | **Error** (exit 1) | Mutually exclusive |
| `--temp-profile` + existing CDP browser | **Warning**, ignore flag | Cannot change the running browser's profile |
| `--temp-profile` + `--force-headless` | Works normally | Redundant: headless launches are ephemeral by default |
| `--temp-profile` + `--open-browser` | Works normally | Visible ephemeral launch; process and dir left running |
| `--temp-profile` + `--kill-browser` | **Flag ignored** | Kill does not wipe profiles |
| `--temp-profile` + `--doctor` | Works normally | Doctor reports ephemeral launches; exit 0; no mkdir |
| `--temp-profile` + skill verb | **Flag ignored** | Skill modes do not launch a browser |
| `--temp-profile` + `--list-tabs` | **Warning**, ignored | Connects to existing browser |

**Warning message when connecting:**

- `"Warning: --temp-profile ignored when connecting to existing browser"` (CLI tab/list paths)
- `"Warning: --temp-profile ignored (browser already running with its own profile)"` (launch/connect path)

#### Examples

```bash
# Visible browser without saved logins
snag --open-browser --temp-profile

# Second visible browser while the persistent profile is in use
snag --open-browser
snag --open-browser --temp-profile --port 9223

# ERROR
snag --temp-profile --user-data-dir /tmp/snag https://example.com
```

## Implementation Details

**Location:**

- Flag definition: `internal/cli/root.go` (`init`, Cobra mutually exclusive with `--user-data-dir`)
- Launch and cleanup: `internal/browser` (`applyLaunchProfile`, `newEphemeralProfile`, `sweepEphemeralProfiles`, `abandonLauncher`, `discardFailedLaunch`, `Close`)
- Doctor: `internal/doctor` (`ResolveLaunchProfile`, stat only)

**How it works:**

1. Cobra rejects `--temp-profile` with `--user-data-dir`
2. `ResolveLaunchProfile` returns ephemeral for `--temp-profile` and for headless launches without `--user-data-dir`; snag creates a `snag-chrome-*` dir (0700) and passes it as `user-data-dir`
3. Headless `Close()` and failed-launch teardown delete that dir
4. A snag killed with SIGKILL cannot clean up. Each ephemeral launch first removes `snag-chrome-*` dirs no Chrome can be using: a `SingletonLock` naming a dead local process, or no lock and unchanged for over an hour (a closed visible `--temp-profile` browser). Live and freshly created dirs are never touched
5. Persistent XDG/darwin profile is never deleted
