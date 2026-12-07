// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned/fake"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
)

const endlessError = "did not end after 1000 pages"

func TestActorListStopsOnABadServer(t *testing.T) {
	actors, err := fakeate.LoadActors("kind/actor.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		opt  fakeate.Option
		want func(error) bool
	}{
		{"repeated token", fakeate.WithLoopingPages(), func(err error) bool { return errors.Is(err, errRepeatedPageToken) }},
		{"endless pages", fakeate.WithEndlessPages(), func(err error) bool { return err != nil && strings.Contains(err.Error(), endlessError) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, ctl := fakeate.Start(t, fakeate.Fixtures{Actors: actors}, fakeate.WithPageSize(1), tt.opt)
			got, err := ActorKind().List(t.Context(), &cluster.Clients{Control: ctl})
			if !tt.want(err) {
				t.Fatalf("List = %d actors, %v", len(got), err)
			}
		})
	}
}

func TestWorkerPoolListStopsOnABadServer(t *testing.T) {
	for _, tt := range []struct {
		name string
		next func(calls int) string
		want string
	}{
		{"repeated token", func(int) string { return "again" }, errRepeatedPageToken.Error()},
		{"endless pages", strconv.Itoa, endlessError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ate := fake.NewSimpleClientset()
			calls := 0
			ate.PrependReactor("list", "workerpools", func(k8stesting.Action) (bool, runtime.Object, error) {
				calls++
				list := &atev1.WorkerPoolList{Items: []atev1.WorkerPool{{}}}
				list.Continue = tt.next(calls)
				return true, list, nil
			})
			_, err := WorkerPoolKind().erase().List(t.Context(), &cluster.Clients{Ate: ate})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("List error = %v after %d calls, want %q", err, calls, tt.want)
			}
		})
	}
}

func TestCollectPagesCapsTotalRows(t *testing.T) {
	for _, tt := range []struct {
		name     string
		pageSize int
		pages    int
	}{
		{"many full pages", listPageSize, maxListRows/listPageSize + 1},
		{"one page larger than asked", maxListRows + 1, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			_, err := collectPages(func(string) ([]int, string, error) {
				calls++
				next := ""
				if calls < tt.pages {
					next = strconv.Itoa(calls)
				}
				return make([]int, tt.pageSize), next, nil
			})
			if err == nil || !strings.Contains(err.Error(), "more than 100000 objects") {
				t.Fatalf("collectPages error = %v after %d pages, want the row cap", err, calls)
			}
		})
	}
	got, err := collectPages(func(string) ([]int, string, error) { return make([]int, maxListRows), "", nil })
	if err != nil || len(got) != maxListRows {
		t.Fatalf("collectPages = %d rows, %v; want exactly the cap to pass", len(got), err)
	}
}
