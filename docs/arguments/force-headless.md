# `--force-headless`

**Status:** Complete (2025-10-23)

#### Validation Rules

**Boolean Flag:**

- No value required (presence = enabled)
- No validation errors possible

**Multiple Flags:**

- Multiple `--force-headless` flags → **Silently ignored** (duplicate boolean)

#### Behavior

**Primary Purpose:**

- Override auto-detection to force launching a headless browser
- Useful for automation that requires consistent headless behavior

**When No Existing Browser:**

- Flag is **silently ignored** (headless is already default behavior)
- Browser launches in headless mode on a private port

**When Existing Browser Running:**

- snag does not attach to it and launches its own headless browser beside it
- The headless browser uses a private port chosen by Chrome and an ephemeral profile (unless `--user-data-dir` is set), so it does not conflict with the running browser

**Browser Mode Conflicts:**

- With `--open-browser`: **Error** - `"Cannot use both --force-headless and --open-browser (conflicting modes)"`

#### Interaction Matrix

**Content Source Interactions:**

| Combination                           | Behavior                 | Notes                                                                                             |
| ------------------------------------- | ------------------------ | ------------------------------------------------------------------------------------------------- |
| `--force-headless` + single `<url>`   | **Silently ignore** flag | Headless is default, not needed                                                                   |
| `--force-headless` + multiple `<url>` | **Silently ignore** flag | Headless is default, not needed                                                                   |
| `--force-headless` + `--url-file`     | **Silently ignore** flag | Headless is default, not needed                                                                   |
| `--force-headless` + `--tab`          | **Error**                | `"Cannot use --force-headless with --tab (--tab requires existing browser connection)"`           |
| `--force-headless` + `--all-tabs`     | **Error**                | `"Cannot use --force-headless with --all-tabs (--all-tabs requires existing browser connection)"` |
| `--force-headless` + `--list-tabs`    | `--list-tabs` overrides  | `--list-tabs` overrides all other options                                                         |
| `--force-headless` + `--doctor`       | **Flag ignored**         | Doctor overrides, diagnostics only                                                                |
| `--force-headless` + `--kill-browser` | **Flag ignored**         | No browser launch needed                                                                          |
| `--force-headless` + skill verb       | **Flag ignored**         | Skill modes do not launch a browser                                                               |

**Rationale for Tab Errors:**

- `--force-headless` implies launching a new browser
- Tab operations (`--tab`, `--all-tabs`) require existing browser with tabs
- These are fundamentally incompatible operations

**Browser Mode Interactions:**

| Combination                            | Behavior       | Notes                                            |
| -------------------------------------- | -------------- | ------------------------------------------------ |
| `--force-headless` + `--open-browser`  | **Error**      | Conflicting modes (open-browser implies visible) |
| `--force-headless` + `--user-data-dir` | Works normally | Launch headless with custom profile              |
| `--force-headless` + `--temp-profile`  | Works normally | Launch headless with an ephemeral profile        |

**Other Flag Interactions:**

| Combination                                          | Behavior       | Notes                                                                           |
| ---------------------------------------------------- | -------------- | ------------------------------------------------------------------------------- |
| `--force-headless` + `--close-tab`                   | **Warning**    | `"Warning: --close-tab is ignored in headless mode (tabs close automatically)"` |
| `--force-headless` + `--port`                        | **Warning**    | `"Warning: --port ignored with --force-headless (headless launches use a private port)"` |
| `--force-headless` + `--output` / `--output-dir`     | Works normally | Output control unaffected by browser mode                                       |
| `--force-headless` + `--format` (any)                | Works normally | Format conversion unaffected by browser mode                                    |
| `--force-headless` + `--timeout`                     | Works normally | Navigation timeout applies                                                      |
| `--force-headless` + `--wait-for`                    | Works normally | Selector wait applies                                                           |
| `--force-headless` + `--user-agent`                  | Works normally | User agent set for headless browser                                             |
| `--force-headless` + `--verbose`/`--debug`           | Works normally | Logging levels apply                                                            |

#### Examples

**Valid:**

```bash
# Force headless when browser might be open (silently ignored if none open)
snag --force-headless https://example.com

# Force headless with custom profile
snag --force-headless --user-data-dir /tmp/snag-profile https://example.com

# Force headless with output options
snag --force-headless https://example.com -o output.md
snag --force-headless https://example.com --format pdf
```

**Invalid (Errors):**

```bash
# ERROR: Conflicting modes
snag --force-headless --open-browser

# ERROR: Tab operations require existing browser
snag --force-headless --tab 1
snag --force-headless --all-tabs
snag --force-headless --list-tabs                    # --force-headless ignored, lists tabs from existing browser
```

**With Warnings:**

```bash
# ⚠️ Warning: redundant in headless mode
snag --force-headless --close-tab https://example.com
```

**Silently Ignored (Not Needed):**

```bash
# Headless is default behavior when no browser open
snag --force-headless https://example.com          # Flag ignored (no browser)
snag --force-headless url1 url2                    # Flag ignored (no browser)
snag --force-headless --url-file urls.txt          # Flag ignored (no browser)

# Multiple flags (duplicate boolean)
snag --force-headless --force-headless https://example.com
```

#### Implementation Details

**Location:**

- Flag definition: `internal/cli/root.go` (`init`)
- Browser launch logic: `internal/browser` (mode detection and launch)

**How it works:**

1. Check if `--force-headless` is set
2. If set with conflicting flags (`--open-browser`, tab operations) → Error
3. If set with `--close-tab` → Warning (redundant)
4. If no existing browser running → Silently ignore (default is headless)
5. If set with `--port` → Warning (headless launches use a private port)
6. Skip connecting and launch headless on a private port (`--remote-debugging-port=0`) with an ephemeral profile, or `--user-data-dir` when set. If Chrome holds a live `SingletonLock` on that directory, snag reports `launch profile is in use` and suggests `--temp-profile`.

**Error Messages:**

- Tab operation conflicts: `"Cannot use --force-headless with --tab (--tab requires existing browser connection)"`
- Profile already locked (`--user-data-dir` only): `"Launch profile is in use by another Chrome process"` with `Try: add --temp-profile, or close the browser using this profile`

**Warning Messages:**

- With `--close-tab`: `"Warning: --close-tab is ignored in headless mode (tabs close automatically)"`
- With `--port`: `"Warning: --port ignored with --force-headless (headless launches use a private port)"`

---
