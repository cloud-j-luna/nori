// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"iter"
	"reflect"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
)

type KindID string

const (
	Actors      KindID = "actors"
	Workers     KindID = "workers"
	Templates   KindID = "templates"
	Tags        KindID = "tags"
	Atespaces   KindID = "atespaces"
	WorkerPools KindID = "workerpools"
)

// Ref is a kind's ID tagged with its element type. Kinds join through refs
// rather than through each other's Def, so no Def initializer refers to
// another. Every ref is declared in this file, which must refer to no Def,
// and the registry checks each one.
type Ref[T any] struct{ id KindID }

var (
	ActorsRef      = declare[*ateapi.Actor](Actors)
	WorkersRef     = declare[*ateapi.Worker](Workers)
	TemplatesRef   = declare[*ateapi.ActorTemplate](Templates)
	TagsRef        = declare[*ateapi.Tag](Tags)
	AtespacesRef   = declare[*ateapi.Atespace](Atespaces)
	WorkerPoolsRef = declare[*atev1.WorkerPool](WorkerPools)
)

// ref is a Ref with its element type erased.
type ref struct {
	id   KindID
	elem reflect.Type
}

func (r Ref[T]) erase() ref { return ref{r.id, reflect.TypeFor[T]()} }

// declared is every ref declare made, which NewRegistry checks.
var declared []ref

func declare[T any](id KindID) Ref[T] {
	r := Ref[T]{id}
	declared = append(declared, r.erase())
	return r
}

// RowsOf yields the objects of r's kind that l holds.
func RowsOf[U any](l Lookup, r Ref[U]) iter.Seq[U] {
	return func(yield func(U) bool) {
		for _, row := range l.Rows(r.id) {
			if !yield(object[U](row)) {
				return
			}
		}
	}
}
