// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"errors"
	"fmt"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

const listPageSize = 1000

// maxListPages bounds how many pages one list follows, so a server that keeps
// handing out page tokens cannot hold a fetch forever.
const maxListPages = 1000

// maxListRows bounds the objects one list holds, whatever page sizes the
// server returns, since it may ignore the size asked for. It is a hundred full
// pages: far beyond any cluster a table refreshed every few seconds can show,
// and small enough that a hostile server cannot exhaust nori's memory.
const maxListRows = 100_000

var errRepeatedPageToken = errors.New("the server repeated a page token")

// listPages reads every ateapi page until the server returns no next token.
// An empty page that carries a token continues.
func listPages[T any](page func(*ateapi.ListOptions) ([]T, string, error)) ([]T, error) {
	return collectPages(func(tok string) ([]T, string, error) {
		return page(&ateapi.ListOptions{PageSize: listPageSize, PageToken: tok})
	})
}

// collectPages reads pages starting from the empty token until page returns
// no next token. It fails on a token it has already followed, which would
// loop, after maxListPages pages, and past maxListRows objects.
func collectPages[T any](page func(tok string) ([]T, string, error)) ([]T, error) {
	var out []T
	seen := map[string]bool{}
	tok := ""
	for range maxListPages {
		items, next, err := page(tok)
		if err != nil {
			return nil, err
		}
		if len(out)+len(items) > maxListRows {
			return nil, fmt.Errorf("the list returned more than %d objects", maxListRows)
		}
		out = append(out, items...)
		if next == "" {
			return out, nil
		}
		if seen[next] {
			return nil, errRepeatedPageToken
		}
		seen[next] = true
		tok = next
	}
	return nil, fmt.Errorf("the list did not end after %d pages", maxListPages)
}
