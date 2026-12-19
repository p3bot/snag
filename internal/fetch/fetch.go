// Copyright (c) 2025 Grant Carthew
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package fetch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/p3bot/snag/internal/browser"
	"github.com/p3bot/snag/internal/logger"
)

const (
	stabilizeQuiet = 3 * time.Second
	// stabilizeLimit caps the settle wait. Settling is best effort: pages that
	// poll or stream never go quiet and still have useful content.
	stabilizeLimit = 10 * time.Second
)

type PageFetcher struct {
	page    *browser.Page
	timeout time.Duration
}

type FetchOptions struct {
	URL     string
	Timeout int
	WaitFor string
}

func NewPageFetcher(page *browser.Page, timeout int) *PageFetcher {
	if page == nil {
		logger.Warning("NewPageFetcher called with nil page")
	}
	return &PageFetcher{
		page:    page,
		timeout: time.Duration(timeout) * time.Second,
	}
}

func fetchCanceled(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func (pf *PageFetcher) begin(ctx context.Context) (context.Context, error) {
	if pf.page == nil {
		return ctx, fmt.Errorf("page is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ctx, err
	}
	return ctx, nil
}

// Fetch navigates to opts.URL, waits for the load to settle, then runs Ready.
func (pf *PageFetcher) Fetch(ctx context.Context, opts FetchOptions) error {
	ctx, err := pf.begin(ctx)
	if err != nil {
		return fmt.Errorf("cannot fetch: %w", err)
	}

	logger.Verbose("Fetching %s...", opts.URL)
	if err := pf.navigate(ctx, opts); err != nil {
		return err
	}
	if err := pf.waitStable(ctx); err != nil {
		return err
	}
	return pf.ready(ctx, opts)
}

// Ready prepares an already-loaded page (optional WaitFor, auth).
// Tab paths call this instead of navigating; they do not WaitStable.
func (pf *PageFetcher) Ready(ctx context.Context, opts FetchOptions) error {
	ctx, err := pf.begin(ctx)
	if err != nil {
		return fmt.Errorf("cannot prepare page: %w", err)
	}
	return pf.ready(ctx, opts)
}

func (pf *PageFetcher) navigate(ctx context.Context, opts FetchOptions) error {
	logger.Verbose("Navigating to %s (timeout: %ds)...", opts.URL, opts.Timeout)

	err := pf.page.NavigateTimeout(opts.URL, pf.timeout)
	if err != nil {
		if e := fetchCanceled(ctx, err); e != nil {
			return e
		}
		if errors.Is(err, context.DeadlineExceeded) {
			logger.Error("Page load timeout exceeded (%ds)", opts.Timeout)
			logger.ErrorWithSuggestion(
				"The page took too long to load",
				fmt.Sprintf("snag %s --timeout 60", opts.URL),
			)
			return ErrPageLoadTimeout
		}
		return fmt.Errorf("%w: %w", ErrNavigationFailed, err)
	}
	return nil
}

func (pf *PageFetcher) waitStable(ctx context.Context) error {
	limit := min(stabilizeLimit, pf.timeout)
	logger.Verbose("Waiting for page to stabilize (limit: %s)...", limit)
	err := pf.page.WaitStable(stabilizeQuiet, limit)
	if e := fetchCanceled(ctx, err); e != nil {
		return e
	}
	if errors.Is(err, context.DeadlineExceeded) {
		logger.Verbose("Page still active after %s, using current content", limit)
	} else if err != nil {
		logger.Warning("Page did not stabilize: %v", err)
	}
	return nil
}

func (pf *PageFetcher) ready(ctx context.Context, opts FetchOptions) error {
	if opts.WaitFor != "" {
		err := waitForSelector(ctx, pf.page, opts.WaitFor, pf.timeout)
		if err != nil {
			if e := fetchCanceled(ctx, err); e != nil {
				return e
			}
			if errors.Is(err, context.DeadlineExceeded) {
				hintURL := opts.URL
				if hintURL == "" {
					hintURL = pf.getURL()
				}
				logger.ErrorWithSuggestion(
					fmt.Sprintf("Selector not found within %ds", opts.Timeout),
					fmt.Sprintf("snag --wait-for '%s' --timeout 60 %s", opts.WaitFor, hintURL),
				)
			}
			return err
		}
	}

	if authErr := pf.detectAuth(); authErr != nil {
		return authErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	logger.Verbose("Fetched successfully")
	return nil
}

func (pf *PageFetcher) detectAuth() error {
	if pf.page == nil {
		return fmt.Errorf("cannot detect auth: page is nil")
	}

	status, err := pf.page.NavigationStatus()
	if err != nil {
		logger.Debug("Failed to get HTTP status via JavaScript: %v", err)
	} else if status > 0 {
		logger.Debug("HTTP status code: %d", status)

		if status == 401 || status == 403 {
			logger.Error("Authentication required (HTTP %d)", status)
			logger.ErrorWithSuggestion(
				"This page requires authentication",
				"snag --open-browser "+pf.getURL(),
			)
			return ErrAuthRequired
		}
	}

	hasLogin, err := pf.page.Has("input[type='password']")
	if err == nil && hasLogin {
		hasUsername, _ := pf.page.Has("input[type='text'], input[type='email'], input[name*='user'], input[name*='login']")
		hasSubmit, _ := pf.page.Has("button[type='submit'], input[type='submit']")

		if hasUsername && hasSubmit {
			logger.Debug("Detected login form on page")

			meta, err := pf.page.Meta()
			if err == nil && (strings.Contains(strings.ToLower(meta.Title), "login") ||
				strings.Contains(strings.ToLower(meta.Title), "sign in") ||
				strings.Contains(strings.ToLower(meta.URL), "/login") ||
				strings.Contains(strings.ToLower(meta.URL), "/signin") ||
				strings.Contains(strings.ToLower(meta.URL), "/auth")) {

				logger.Warning("This appears to be a login page")
				logger.ErrorWithSuggestion(
					"Authentication may be required",
					"snag --open-browser "+pf.getURL(),
				)
			}
		}
	}

	return nil
}

func (pf *PageFetcher) getURL() string {
	if pf.page == nil {
		logger.Warning("getURL called with nil page")
		return ""
	}
	meta, err := pf.page.Meta()
	if err != nil {
		return ""
	}
	return meta.URL
}

func waitForSelector(ctx context.Context, page *browser.Page, selector string, timeout time.Duration) error {
	if page == nil {
		return fmt.Errorf("cannot wait for selector: page is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	logger.Verbose("Waiting for selector: %s", selector)

	elem, err := page.Element(selector, timeout)
	if err != nil {
		if e := fetchCanceled(ctx, err); e != nil {
			return e
		}
		if errors.Is(err, context.DeadlineExceeded) {
			logger.Error("Timeout waiting for selector: %s", selector)
			return fmt.Errorf("timeout waiting for selector %s: %w", selector, err)
		}
		return fmt.Errorf("failed to find selector %s: %w", selector, err)
	}

	err = elem.WaitVisible()
	if err != nil {
		if e := fetchCanceled(ctx, err); e != nil {
			return e
		}
		if errors.Is(err, context.DeadlineExceeded) {
			logger.Error("Timeout waiting for selector to be visible: %s", selector)
			return fmt.Errorf("timeout waiting for selector %s to be visible: %w", selector, err)
		}
		return fmt.Errorf("selector %s not visible: %w", selector, err)
	}

	logger.Verbose("Selector found: %s", selector)
	return nil
}
